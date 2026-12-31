package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/version"
	"pgbackfleet/internal/walcheck"
)

const compatibilityVersion = "0.1.0-phase1"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := runContext(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
func run(args []string, stdout, stderr *os.File) int {
	return runContext(context.Background(), args, stdout, stderr)
}
func runContext(ctx context.Context, args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		usage(stderr)
		return 1
	}
	if args[0] == "version" {
		if len(args) > 1 && args[1] == "--compat" {
			fmt.Fprintln(stdout, compatibilityVersion)
			return 0
		}
		if len(args) > 1 && args[1] == "--details" {
			fmt.Fprintf(stdout, "{\"version\":\"%s\",\"compatibility_version\":\"%s\",\"implemented_phase\":6,\"module_go_version\":\"1.26.12\"}\n", version.Version, compatibilityVersion)
			return 0
		}
		fmt.Fprintln(stdout, version.Version)
		return 0
	}
	if args[0] == "tui" {
		return runTUI(args[1:], stdout, stderr)
	}
	if args[0] == "history" {
		return runHistory(args, stdout, stderr)
	}
	if args[0] == "estimate" {
		return runEstimate(args, stdout, stderr)
	}
	if args[0] == "schedule" {
		return runSchedule(args, stdout, stderr)
	}
	if args[0] == "simulate" {
		if len(args) > 1 && args[1] == "adaptive" {
			return runAdaptiveSimulation(args[1:], stdout, stderr)
		}
		return runSimulation(args, stdout, stderr)
	}
	cmd := args[0]
	if cmd != "config" && cmd != "status" && cmd != "explain" && cmd != "inventory" && cmd != "collect" {
		usage(stderr)
		return 1
	}
	if cmd == "config" {
		if len(args) < 2 || args[1] != "validate" {
			usage(stderr)
			return 1
		}
		cmd = "config validate"
		args = args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "versioned YAML fleet configuration")
	jsonOut := fs.Bool("json", false, "emit structured JSON")
	fixture := fs.String("fixture", "", "offline JSON fixture (single target)")
	fixtureDir := fs.String("fixture-dir", "", "directory containing <target-id>.json fixtures")
	var fixtures stringsFlag
	fs.Var(&fixtures, "fixture-target", "offline mapping target-id=path (repeatable)")
	live := fs.Bool("live", false, "run local allow-listed pgBackRest info collection")
	wal := fs.Bool("wal", false, "also list the WAL archive and report missing segment names")
	ingestHistory := fs.Bool("ingest-history", false, "explicitly ingest successful live metadata into SQLite history")
	historyDB := fs.String("history-db", "", "SQLite history database (required with --ingest-history)")
	maxConcurrency := fs.Int("max-concurrency", 4, "maximum concurrent target/repository collections")
	perHostConcurrency := fs.Int("per-host-concurrency", 1, "maximum concurrent collections per execution host")
	targetTimeout := fs.Duration("target-timeout", 30*time.Second, "per-target collection timeout")
	targetID := fs.String("target", "", "explicit target id for explain or live collection")
	host := fs.String("host", "", "filter by execution host id")
	cluster := fs.String("cluster", "", "filter by cluster id")
	stanza := fs.String("stanza", "", "filter by stanza name")
	repo := fs.String("repository", "", "filter by configured repository id")
	if err := fs.Parse(args[1:]); err != nil {
		return 1
	}
	if *wal && cmd != "collect" && !(cmd == "explain" && *live) {
		fmt.Fprintln(stderr, "--wal requires collect, or explain with --live")
		return 1
	}
	if cmd == "config validate" && *configPath == "" {
		fmt.Fprintln(stderr, "--config is required")
		return 1
	}
	if cmd != "config validate" && *configPath == "" {
		fmt.Fprintln(stderr, "--config is required")
		return 1
	}
	c, e := config.Load(*configPath)
	if e != nil {
		fmt.Fprintln(stderr, "configuration invalid:", e)
		return 1
	}
	if cmd == "config validate" {
		fmt.Fprintln(stdout, "configuration valid")
		return 0
	}
	if cmd == "inventory" {
		targets := filterTargets(c.Targets, *host, *cluster, *stanza, *repo)
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(struct {
				SchemaVersion int             `json:"schema_version"`
				Fleet         config.Fleet    `json:"fleet"`
				Targets       []config.Target `json:"targets"`
			}{1, c.Fleet, targets})
		} else {
			for _, t := range targets {
				for _, r := range t.Repositories {
					if *repo != "" && r.ID != *repo {
						continue
					}
					fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%s\t%d\n", t.ID, t.HostID, t.ClusterID, t.Stanza, r.ID, r.Index)
				}
			}
		}
		return 0
	}
	if *ingestHistory && (!*live && cmd != "collect" || *historyDB == "") {
		fmt.Fprintln(stderr, "--ingest-history requires live collection and --history-db")
		return 1
	}
	if *historyDB != "" && !*ingestHistory {
		fmt.Fprintln(stderr, "--history-db requires --ingest-history")
		return 1
	}
	var store *history.Store
	if *ingestHistory {
		store, e = history.Open(*historyDB)
		if e != nil {
			fmt.Fprintln(stderr, "history database unavailable:", e)
			return 1
		}
		defer store.Close()
	}
	opt := app.Options{Fixture: *fixture, FixtureDir: *fixtureDir, Fixtures: fixtures, Live: *live || cmd == "collect", LiveTarget: *targetID, TargetID: *targetID, Host: *host, Cluster: *cluster, Stanza: *stanza, Repository: *repo, MaxConcurrency: *maxConcurrency, PerHostConcurrency: *perHostConcurrency, TargetTimeout: *targetTimeout, WALContinuity: *wal}
	if store != nil {
		opt.OnCollected = func(ctx context.Context, target config.Target, repo config.Repository, raw []byte, observed time.Time) error {
			// raw answers a --repo query. Importing it for the other configured
			// repositories would record them as empty.
			target.Repositories = []config.Repository{repo}
			_, err := store.Import(ctx, history.ImportRequest{FleetID: c.Fleet.ID, Target: target, Data: raw, ObservedAt: observed, IngestedAt: time.Now().UTC(), Source: "direct-live", SourceID: "pgbackfleet-collect"})
			return err
		}
	}
	now := time.Now().UTC()
	report, e := app.BuildContext(ctx, c, opt, now)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	if cmd == "explain" {
		if *targetID == "" {
			fmt.Fprintln(stderr, "explain requires --target")
			return 1
		}
		found := false
		for _, t := range report.Targets {
			if t.Target.ID == *targetID {
				found = true
			}
		}
		if !found {
			fmt.Fprintln(stderr, "target is not selected by the active filters")
			return 1
		}
		filtered := report.Targets[:0]
		for _, tr := range report.Targets {
			if tr.Target.ID == *targetID {
				filtered = append(filtered, tr)
			}
		}
		report.Targets = filtered
	}
	if *jsonOut {
		b, _ := app.JSON(report)
		fmt.Fprintln(stdout, string(b))
	} else if cmd == "explain" {
		printExplain(stdout, report)
	} else {
		printStatus(stdout, report)
		printWAL(stdout, report)
	}
	return exitCode(report)
}

type stringsFlag []string

func (s *stringsFlag) String() string { return strings.Join(*s, ",") }
func (s *stringsFlag) Set(v string) error {
	if !strings.Contains(v, "=") {
		return errors.New("expected target-id=path")
	}
	*s = append(*s, v)
	return nil
}
func usage(w *os.File) {
	fmt.Fprintln(w, "pgbackfleet version [--details|--compat] | tui [--demo [--clusters N] | --config FILE] | config validate --config FILE | collect --config FILE [--wal] [--ingest-history --history-db FILE] | status|explain|inventory --config FILE [--fixture FILE | --fixture-dir DIR | --live] [--json] | history import|list|inspect|export|backup|prune|check | estimate | schedule recommend|compare|explain|validate --scenario NAME|FILE | simulate [adaptive] --scenario NAME")
}
func filterTargets(in []config.Target, host, cluster, stanza, repo string) []config.Target {
	out := []config.Target{}
	for _, t := range in {
		if host != "" && host != t.HostID || cluster != "" && cluster != t.ClusterID || stanza != "" && stanza != t.Stanza {
			continue
		}
		if repo != "" {
			yes := false
			for _, r := range t.Repositories {
				if r.ID == repo {
					yes = true
				}
			}
			if !yes {
				continue
			}
		}
		if repo != "" {
			repos := []config.Repository{}
			for _, r := range t.Repositories {
				if r.ID == repo {
					repos = append(repos, r)
				}
			}
			t.Repositories = repos
		}
		out = append(out, t)
	}
	return out
}
func printStatus(w *os.File, r app.Report) {
	fmt.Fprintln(w, "HOST\tSTANZA\tREPO\tFULL\tLATEST\tCHAIN\tPOLICY")
	for _, t := range r.Targets {
		for _, o := range t.Observations {
			full := "?"
			latest := "?"
			for _, b := range o.Backups {
				if b.Stop == nil || b.Error == nil || *b.Error {
					continue
				}
				age := r.GeneratedAt.Sub(*b.Stop).Round(time.Hour).String()
				if b.Type == "full" && (full == "?" || b.Stop.After(parseBackupTime(o.Backups, "full"))) {
					full = age
				}
				if latest == "?" || b.Stop.After(parseBackupTime(o.Backups, "any")) {
					latest = age
				}
			}
			chain := o.ChainState
			if chain == "CONSISTENT" {
				chain = "OK (metadata)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.Target.HostID, t.Target.Stanza, o.RepositoryID, full, latest, chain, t.State)
		}
	}
	for _, e := range r.CollectionErrors {
		fmt.Fprintf(w, "%s\t%s\t%s\t?\t?\t?\tUNKNOWN (%s)\n", e.TargetID, "?", e.RepositoryID, e.Message)
	}
}
func parseBackupTime(bs []metadata.Backup, typ string) time.Time {
	var t time.Time
	for _, b := range bs {
		if b.Stop != nil && (typ == "any" || b.Type == typ) && (t.IsZero() || b.Stop.After(t)) {
			t = *b.Stop
		}
	}
	return t
}
func printExplain(w *os.File, r app.Report) {
	for _, t := range r.Targets {
		fmt.Fprintf(w, "Target: %s/%s\n", t.Target.HostID, t.Target.Stanza)
		for _, a := range t.Assessments {
			fmt.Fprintf(w, "\n%s (%s):\n  Required: %s\n  Observed: %s\n  Result: %s\n  Evidence: %s\n  Reason: %s\n", a.Metric, a.RepositoryID, a.Required, a.Observed, a.State, a.ObservationID, a.Reason)
		}
		if len(t.WALContinuity) == 0 {
			fmt.Fprintln(w, "\nPITR:\n  Status: UNKNOWN\n  Reason: WAL continuity was not evaluated")
			continue
		}
		printWAL(w, app.Report{Targets: []app.TargetReport{t}})
		fmt.Fprintln(w, "\nPITR:\n  Status: UNKNOWN\n  Reason: only the names of WAL segments were checked; no restore was tested")
	}
	for _, e := range r.CollectionErrors {
		fmt.Fprintf(w, "\nCollection error %s/%s: %s\n", e.TargetID, e.RepositoryID, e.Message)
	}
}

// printWAL prints nothing when the check was not requested.
func printWAL(w *os.File, r app.Report) {
	for _, t := range r.Targets {
		for _, repo := range t.WALContinuity {
			fmt.Fprintf(w, "\nWAL segment names %s/%s (names only; content and recovery are not checked):\n", t.Target.ID, repo.RepositoryID)
			if len(repo.Backups) == 0 {
				fmt.Fprintf(w, "  %s\n", cmp.Or(repo.Reason, "no backups"))
			}
			for _, b := range repo.Backups {
				fmt.Fprintf(w, "  %s\n    Backup range: %s\n    Following range: %s\n", b.Label, describeRange(b.BackupRange), describeRange(b.FollowingRange))
				if b.NewerTimeline {
					fmt.Fprintln(w, "    A newer timeline exists and is not followed.")
				}
			}
		}
	}
}

func describeRange(r walcheck.Range) string {
	text := string(r.State)
	if r.First != "" && r.Last != "" {
		text += " " + r.First + ".." + r.Last
	}
	if r.State == walcheck.Gap {
		text += fmt.Sprintf(", first missing %s, %d missing", r.FirstMissing, r.Missing)
	}
	if r.Reason != "" {
		text += " (" + r.Reason + ")"
	}
	return text
}
func exitCode(r app.Report) int {
	for _, t := range r.Targets {
		if t.State == policy.Fail {
			return 2
		}
	}
	if r.State == policy.Unknown {
		return 3
	}
	return 0
}
