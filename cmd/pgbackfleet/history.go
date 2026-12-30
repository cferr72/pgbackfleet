package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/pgbr"
)

func runHistory(args []string, stdout, stderr *os.File) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "usage: history import|list|inspect|export|backup|prune|check")
		return 1
	}
	if args[1] == "prune" {
		return runHistoryPrune(args[2:], stdout, stderr)
	}
	action := args[1]
	fs := flag.NewFlagSet("history "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("database", "pgbackfleet-history.db", "SQLite history database")
	cfgPath := fs.String("config", "", "fleet configuration for import")
	targetID := fs.String("target", "", "configured target id")
	file := fs.String("file", "", "pgBackRest info JSON file")
	observedRaw := fs.String("observed-at", "", "source snapshot time (RFC3339)")
	sourceID := fs.String("source-id", "operator-import", "stable source identifier")
	live := fs.Bool("live", false, "collect local read-only info from explicitly selected target")
	fleet := fs.String("fleet", "", "fleet id filter")
	cluster := fs.String("cluster", "", "cluster id filter")
	repo := fs.String("repository", "", "physical repository id filter")
	backupID := fs.String("backup-id", "", "backup record id")
	outPath := fs.String("output", "", "write export JSON to this file")
	jsonFlag := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args[2:]); err != nil {
		return 1
	}
	// Only an import may create or migrate the database.
	open := history.OpenReadOnly
	if action == "import" {
		open = history.Open
	}
	s, err := open(*dbPath)
	if err != nil {
		fmt.Fprintln(stderr, "history database:", err)
		return 1
	}
	defer s.Close()
	ctx := context.Background()
	switch action {
	case "import":
		if *cfgPath == "" || *targetID == "" {
			fmt.Fprintln(stderr, "history import requires --config and --target")
			return 1
		}
		c, e := config.Load(*cfgPath)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		var target *config.Target
		for i := range c.Targets {
			if c.Targets[i].ID == *targetID {
				t := c.Targets[i]
				target = &t
				break
			}
		}
		if target == nil {
			fmt.Fprintln(stderr, "target not found in config")
			return 1
		}
		if *repo != "" && !slices.ContainsFunc(target.Repositories, func(r config.Repository) bool { return r.ID == *repo }) {
			fmt.Fprintf(stderr, "repository %q is not configured for target %q\n", *repo, target.ID)
			return 1
		}
		var observed time.Time
		if *observedRaw != "" {
			observed, e = time.Parse(time.RFC3339, *observedRaw)
			if e != nil {
				fmt.Fprintln(stderr, "invalid --observed-at:", e)
				return 1
			}
		} else if !*live {
			fmt.Fprintln(stderr, "offline import requires --observed-at RFC3339")
			return 1
		} else {
			observed = time.Now().UTC()
		}
		inputs := []struct {
			data   []byte
			repo   *config.Repository
			source string
		}{}
		if *live {
			if *file != "" {
				fmt.Fprintln(stderr, "--file cannot be combined with --live")
				return 1
			}
			for i := range target.Repositories {
				r := target.Repositories[i]
				if *repo != "" && r.ID != *repo {
					continue
				}
				res, e := (pgbr.Adapter{}).Info(ctx, *target, r)
				if e != nil {
					fmt.Fprintln(stderr, "local pgBackRest info:", e)
					return 1
				}
				inputs = append(inputs, struct {
					data   []byte
					repo   *config.Repository
					source string
				}{res.Stdout, &r, "local-pgbackrest-info"})
			}
		} else {
			if *file == "" {
				fmt.Fprintln(stderr, "history import requires --file or --live")
				return 1
			}
			b, e := os.ReadFile(*file)
			if e != nil {
				fmt.Fprintln(stderr, e)
				return 1
			}
			// Reject input that cannot be read before looking at its repositories,
			// so the operator sees the actual reason.
			if _, e := metadata.Normalize(b, *target, observed); e != nil {
				fmt.Fprintln(stderr, "import failed:", e)
				return 1
			}
			answered, skipped, e := answeredRepositories(b, *target)
			if e != nil {
				fmt.Fprintln(stderr, "import failed:", e)
				return 1
			}
			if *repo != "" {
				if slices.Contains(skipped, *repo) {
					fmt.Fprintf(stderr, "import failed: the response does not cover repository %q\n", *repo)
					return 1
				}
				// The others were not asked for, so they are not reported either.
				answered = slices.DeleteFunc(answered, func(r config.Repository) bool { return r.ID != *repo })
				skipped = nil
			}
			if len(skipped) > 0 {
				fmt.Fprintln(stderr, "not in the response, left unchanged:", strings.Join(skipped, ", "))
			}
			target.Repositories = answered
			inputs = append(inputs, struct {
				data   []byte
				repo   *config.Repository
				source string
			}{b, nil, "operator-json"})
		}
		results := []history.ImportResult{}
		for _, in := range inputs {
			t := *target
			if in.repo != nil {
				t.Repositories = []config.Repository{*in.repo}
			}
			res, e := s.Import(ctx, history.ImportRequest{FleetID: c.Fleet.ID, Target: t, Data: in.data, ObservedAt: observed, IngestedAt: time.Now().UTC(), Source: in.source, SourceID: *sourceID, SourcePath: *file})
			if e != nil {
				fmt.Fprintln(stderr, "import failed:", e)
				return 1
			}
			results = append(results, res)
		}
		if *jsonFlag {
			_ = json.NewEncoder(stdout).Encode(results)
		} else {
			for _, r := range results {
				fmt.Fprintf(stdout, "Imported observations=%d backups=%d warnings=%d duplicate=%t\n", r.Observations, r.Backups, r.Warnings, r.Duplicate)
			}
		}
		return 0
	case "list", "inspect":
		rs, e := s.List(ctx, *fleet, *cluster, *repo)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		if action == "inspect" {
			if *backupID == "" {
				fmt.Fprintln(stderr, "history inspect requires --backup-id")
				return 1
			}
			filtered := rs[:0]
			for _, r := range rs {
				if r.BackupID == *backupID || r.Label == *backupID {
					filtered = append(filtered, r)
				}
			}
			rs = filtered
		}
		if *jsonFlag {
			_ = json.NewEncoder(stdout).Encode(rs)
		} else {
			for _, r := range rs {
				dur := "missing"
				if r.Duration > 0 {
					dur = r.Duration.Round(time.Second).String()
				}
				fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ClusterID, r.RepositoryID, r.BackupType, r.Label, dur, r.ObservedAt.Format(time.RFC3339), r.Provenance)
			}
		}
		return 0
	case "export":
		if *outPath != "" {
			out, e := os.OpenFile(*outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
			if e == nil {
				e = s.ExportTo(ctx, *fleet, out)
				closeErr := out.Close()
				if e == nil {
					e = closeErr
				}
			}
			if e != nil {
				fmt.Fprintln(stderr, e)
				return 1
			}
			fmt.Fprintln(stdout, "export written")
			return 0
		}
		if e := s.ExportTo(ctx, *fleet, stdout); e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		_, _ = fmt.Fprintln(stdout)
		return 0
	case "backup":
		if *outPath == "" {
			fmt.Fprintln(stderr, "history backup requires --output")
			return 1
		}
		if e := s.BackupTo(ctx, *outPath); e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		fmt.Fprintln(stdout, "consistent SQLite backup written")
		return 0
	case "check":
		check, e := s.IntegrityCheck(ctx)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		if len(check) != 1 || check[0] != "ok" {
			fmt.Fprintln(stderr, strings.Join(check, "; "))
			return 2
		}
		fmt.Fprintln(stdout, "SQLite integrity_check: ok")
		return 0
	default:
		fmt.Fprintln(stderr, "unknown history action:", action)
		return 1
	}
}

// answeredRepositories splits the configured repositories of a target into those
// that a pgBackRest response covers and the IDs of the others. Importing the
// response for a repository it does not cover would record that one as empty.
func answeredRepositories(data []byte, t config.Target) (answered []config.Repository, skipped []string, err error) {
	keys := metadata.RepositoryKeys(data, t.Stanza)
	if len(keys) == 0 {
		if len(t.Repositories) > 1 {
			return nil, nil, fmt.Errorf("the response does not state its repositories and target %q has more than one", t.ID)
		}
		return t.Repositories, nil, nil
	}
	for _, r := range t.Repositories {
		if keys[r.Index] {
			answered = append(answered, r)
		} else {
			skipped = append(skipped, r.ID)
		}
	}
	if len(answered) == 0 {
		return nil, nil, fmt.Errorf("the response covers no configured repository of target %q", t.ID)
	}
	return answered, skipped, nil
}

func runEstimate(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("estimate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("database", "pgbackfleet-history.db", "SQLite history database")
	fleet := fs.String("fleet", "", "fleet id")
	cluster := fs.String("cluster", "", "cluster id")
	repo := fs.String("repository", "", "physical repository id")
	typ := fs.String("type", "full", "full|diff|incr")
	method := fs.String("method", "p90", "last_successful|rolling_median|p75|p80|p90|p95|adaptive|ewma|size_adjusted")
	asof := fs.String("as-of", "", "RFC3339 cutoff; defaults to current UTC")
	fallback := fs.Duration("fallback", time.Hour, "fallback when qualifying history is absent")
	size := fs.Int64("target-size", 0, "target database size bytes for size adjustment")
	jsonFlag := fs.Bool("json", false, "emit JSON")
	if e := fs.Parse(args[1:]); e != nil {
		return 1
	}
	if *cluster == "" || *repo == "" {
		fmt.Fprintln(stderr, "estimate requires --cluster and --repository")
		return 1
	}
	at := time.Now().UTC()
	if *asof != "" {
		var e error
		at, e = time.Parse(time.RFC3339, *asof)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
	}
	s, e := history.OpenReadOnly(*dbPath)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	defer s.Close()
	records, e := s.ListForEstimates(context.Background(), *fleet, *cluster, *repo, at)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	est := history.EstimateFromRecords(records, *cluster, *repo, *typ, at, history.Method(*method), *fallback, *size)
	if *jsonFlag {
		_ = json.NewEncoder(stdout).Encode(est)
	} else {
		fmt.Fprintf(stdout, "Cluster: %s\nRepository: %s\nBackup type: %s\nHistorical observations: %d\nEstimate: %s\nResource reservation: %s\nSafety margin: %s\nHistorical confidence: %.2f\nEmpirical P80/P90/P95: %s/%s/%s\nMethod: %s\nEvidence quality: %s\n", *cluster, *repo, *typ, est.Observations, est.Duration.Round(time.Second), est.ReservedDuration.Round(time.Second), est.SafetyMargin.Round(time.Second), est.Confidence, est.P80.Round(time.Second), est.P90.Round(time.Second), est.P95.Round(time.Second), est.Method, est.Quality)
		if est.FallbackReason != "" {
			fmt.Fprintf(stdout, "Fallback: %s\n", est.FallbackReason)
		}
	}
	return 0
}
