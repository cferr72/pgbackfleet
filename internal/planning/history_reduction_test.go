package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

var estimatorNames = []string{"last_successful", "rolling_median", "p75", "p80", "p90", "p95", "adaptive", "ewma", "size_adjusted"}

// storeRecords writes records straight into a history database, one metadata
// observation per record, so that cases Import cannot produce are reachable.
// A record without a BackupID is an empty inventory.
func storeRecords(t *testing.T, records []history.Record) *history.Store {
	t.Helper()
	s, err := history.Open(filepath.Join(t.TempDir(), "h.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func(v *time.Time) any {
		if v == nil {
			return nil
		}
		return v.UTC().Format(time.RFC3339Nano)
	}
	exec(`INSERT INTO fleets VALUES('fleet','x')`)
	for i, r := range records {
		id := fmt.Sprintf("obs-%04d", i)
		at := r.ObservedAt.UTC().Format(time.RFC3339Nano)
		state := r.CollectionState
		if state == "" {
			state = "VALUE"
		}
		exec(`INSERT INTO targets VALUES('fleet',?,?,'exec','main','12345') ON CONFLICT DO NOTHING`, r.TargetID, r.ClusterID)
		exec(`INSERT INTO repositories VALUES('fleet',?,'x') ON CONFLICT DO NOTHING`, r.RepositoryID)
		exec(`INSERT INTO metadata_observations VALUES(?,'fleet',?,?,1,?,?,?,?,?,?,'{}')`, id, r.TargetID, r.RepositoryID, at, at, r.Source, r.SourceID, id, state)
		if r.BackupID == "" {
			continue
		}
		var errorValue, duration any
		if r.ErrorValue != nil {
			errorValue = *r.ErrorValue
		}
		if r.Duration != 0 {
			duration = int64(r.Duration)
		}
		exec(`INSERT INTO cluster_generations VALUES('fleet',?,?,?,?) ON CONFLICT DO NOTHING`, r.ClusterID, r.SystemID, r.PGVersion, at)
		exec(`INSERT INTO backups VALUES('fleet',?,?,?,?,?,?,'label',?) ON CONFLICT DO NOTHING`, r.ClusterID, r.SystemID, r.PGVersion, r.RepositoryID, r.BackupID, r.BackupType, at)
		exec(`INSERT INTO backup_observations VALUES(?,'fleet',?,?,?,?,?,?,?,?,?,?,?,'VALUE',?,'observed_metadata',?)`, id, r.ClusterID, r.SystemID, r.PGVersion, r.RepositoryID, r.BackupID, at, stamp(r.StartedAt), stamp(r.CompletedAt), duration, r.SizeBytes, r.BackupType, errorValue, r.Warning)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}

// planningOutput serializes everything planning derives from history.
func planningOutput(t *testing.T, c config.Config, records []history.Record, asOf time.Time) string {
	t.Helper()
	type estimate struct {
		Value history.Estimate
		Error string
	}
	scenario, issues, err := Build(c, records, asOf, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	estimates := []estimate{}
	for _, target := range c.Targets {
		for _, repo := range target.Repositories {
			for _, typ := range []string{"full", "diff", "incr"} {
				for _, p := range c.Policies {
					v, err := estimateDuration(records, target, repo, typ, asOf, p)
					e := estimate{Value: v}
					if err != nil {
						e.Error = err.Error()
					}
					estimates = append(estimates, e)
				}
			}
		}
	}
	plans := []scheduler.Plan{}
	for _, alg := range []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF} {
		plan, err := scheduler.Schedule(scenario, alg)
		if err != nil {
			t.Fatal(err)
		}
		plans = append(plans, plan)
	}
	b, err := json.Marshal(struct {
		Scenario  scheduler.Scenario
		Issues    []Issue
		Estimates []estimate
		Plans     []scheduler.Plan
	}{scenario, issues, estimates, plans})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func assertReductionEquivalent(t *testing.T, name string, s *history.Store, c config.Config, asOf time.Time) (full, reduced []history.Record) {
	t.Helper()
	full, err := s.List(context.Background(), "fleet", "", "")
	if err != nil {
		t.Fatal(err)
	}
	reduced, err = s.ListForPlanning(context.Background(), "fleet", asOf)
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.ListForReview(context.Background(), "fleet", asOf)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range estimatorNames {
		p := c.Policies["daily"]
		p.Estimator = method
		c.Policies = map[string]config.Policy{"daily": p}
		// Plan metrics contain no wall-clock values, so outputs must match.
		if want, got := planningOutput(t, c, full, asOf), planningOutput(t, c, reduced, asOf); want != got {
			t.Fatalf("%s/%s: reduced history changes planning\nfull:    %s\nreduced: %s", name, method, want, got)
		} else if got := planningOutput(t, c, review, asOf); want != got {
			t.Fatalf("%s/%s: review history changes planning\nfull:   %s\nreview: %s", name, method, want, got)
		}
	}
	return full, reduced
}

// incrementalConfig exercises the paths baseConfig cannot reach: dependency
// evidence (needs ObservationMaxAge), a global obligation and two repositories.
func incrementalConfig() config.Config {
	c := baseConfig()
	c.Targets[0].Repositories = append(c.Targets[0].Repositories, config.Repository{ID: "west", Index: 2, ResourceGroups: []string{"storage"}})
	c.Policies["daily"] = config.Policy{FullMaxAge: "240h", DiffMaxAge: "24h", IncrMaxAge: "24h", LatestBackupMaxAge: "48h", FullSatisfiesLatest: true, DiffSatisfiesLatest: true, IncrSatisfiesLatest: true, ObservationMaxAge: "48h", FallbackDuration: "1h"}
	return c
}

func TestPlanningHistoryReductionEdgeCases(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	full := successfulRecord("east", "full", now.Add(-30*time.Hour), now.Add(-29*time.Hour))
	again := full
	again.ObservedAt = now.Add(-2 * time.Hour)
	incr := successfulRecord("east", "incr", now.Add(-3*time.Hour), now.Add(-2*time.Hour))
	empty := history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: "east", ObservedAt: now.Add(-time.Hour), Source: "operator-json", SourceID: "test-observation", CollectionState: "VALUE"}
	conflict := again
	conflict.Warning = "conflicting observation"
	upgraded := incr
	upgraded.PGVersion, upgraded.BackupID, upgraded.ObservedAt = "18", "after-upgrade", now.Add(-time.Hour)
	invalid := again
	failed := true
	invalid.ErrorValue, invalid.ObservedAt = &failed, now.Add(-time.Hour)
	incomplete := again
	incomplete.CompletedAt, incomplete.ObservedAt = nil, now.Add(-time.Hour)
	otherSource := again
	otherSource.SourceID, otherSource.ObservedAt = "second-collector", now.Add(-time.Hour)

	cases := map[string][]history.Record{
		"repeated":                 {full, again, incr},
		"recent-empty-inventory":   {full, again, incr, empty},
		"tied-conflict":            {full, again, conflict, incr},
		"generation-change":        {full, again, incr, upgraded},
		"invalid-after-valid":      {full, again, incr, invalid},
		"incomplete-after-valid":   {full, again, incr, incomplete},
		"source-change":            {full, again, incr, otherSource},
		"warning-before-full":      {conflict, full, incr},
		"full-after-warning-later": {full, incr, conflict},
		"missing":                  nil,
	}
	for name, records := range cases {
		s := storeRecords(t, records)
		for _, asOf := range []time.Time{now, now.Add(-90 * time.Minute), now.Add(-28 * time.Hour), now.Add(-40 * time.Hour)} {
			assertReductionEquivalent(t, name+"@"+asOf.Format(time.RFC3339), s, incrementalConfig(), asOf)
		}
	}
}

func TestPlanningHistoryReductionPhase7FFixtures(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for name, records := range phase7FFixtures(now) {
		s := storeRecords(t, records)
		full, reduced := assertReductionEquivalent(t, name, s, baseConfig(), now)
		// A positive target size reaches the size-adjusted path, which Build never does.
		for _, method := range estimatorNames {
			want := history.EstimateFromRecords(full, "cluster", "east", "full", now, history.Method(method), time.Hour, 5000)
			got := history.EstimateFromRecords(reduced, "cluster", "east", "full", now, history.Method(method), time.Hour, 5000)
			if want != got {
				t.Errorf("%s/%s: direct estimate differs: full %+v reduced %+v", name, method, want, got)
			}
		}
	}
}

func TestPlanningHistoryReductionRandomized(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	pick := func(r *rand.Rand, values ...string) string { return values[r.Intn(len(values))] }
	rare := func(r *rand.Rand) bool { return r.Intn(12) == 0 }
	var stats storyStats
	for seed := 0; seed < 100; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		records := []history.Record{}
		for i, n := 0, 5+r.Intn(60); i < n; i++ {
			observed := now.Add(time.Duration(r.Intn(14)-12) * 3 * time.Hour)
			if rare(r) {
				observed = observed.Add(500 * time.Millisecond)
			}
			x := history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: pick(r, "east", "west"), ObservedAt: observed, Source: "operator-json", SourceID: "collect", CollectionState: "VALUE"}
			if rare(r) {
				x.Source = "synthetic-demo"
			}
			if rare(r) {
				x.SourceID = pick(r, "second", "")
			}
			if rare(r) {
				records = append(records, x)
				continue
			}
			backup := r.Intn(8)
			x.BackupID = fmt.Sprintf("backup-%d", backup)
			x.BackupType = []string{"full", "full", "diff", "incr", "incr", "incr", "full", "diff"}[backup]
			if rare(r) {
				x.BackupType = pick(r, "full", "incr")
			}
			x.SystemID, x.PGVersion = "12345", "17"
			if rare(r) {
				x.SystemID = pick(r, "999", "")
			}
			if rare(r) {
				x.PGVersion = pick(r, "18", "17.2", "bad")
			}
			// Distinct per backup: the estimator does not order completion ties.
			completed := now.Add(-time.Duration(60-7*backup) * time.Hour)
			if !rare(r) {
				x.CompletedAt = &completed
			}
			ok := rare(r)
			if !rare(r) {
				x.ErrorValue = &ok
			}
			if rare(r) {
				x.Warning = "warning"
			}
			if rare(r) {
				x.CollectionState = "UNKNOWN"
			}
			x.Duration = time.Duration(backup+1) * time.Minute
			x.SizeBytes = int64(100 * (backup + 1))
			if rare(r) {
				x.Duration += time.Minute
			}
			records = append(records, x)
		}
		s := storeRecords(t, records)
		asOf := now.Add(-time.Duration(r.Intn(5)) * 7 * time.Hour)
		full, reduced := assertReductionEquivalent(t, fmt.Sprintf("seed %d", seed), s, incrementalConfig(), asOf)
		stats.add(t, full, reduced, asOf)
	}
	t.Logf("random rows: %+v", stats)
	// Guard against a vacuous comparison. Rows here have unrelated timestamps,
	// so this generator is adversarial and rarely yields a usable base.
	if stats.removed == 0 || stats.withJobs == 0 || stats.withBase == 0 || stats.withIssues == 0 {
		t.Fatalf("weak fixtures: %+v", stats)
	}
}

type storyStats struct {
	stories, rows, removed, withJobs, withBase, withIssues int
}

func (st *storyStats) add(t *testing.T, full, reduced []history.Record, asOf time.Time) {
	t.Helper()
	c := incrementalConfig()
	scenario, issues, err := Build(c, full, asOf, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st.stories++
	st.rows += len(full)
	st.removed += len(full) - len(reduced)
	if len(scenario.Jobs) > 0 {
		st.withJobs++
	}
	if len(issues) > 0 {
		st.withIssues++
	}
	for _, repo := range c.Targets[0].Repositories {
		if _, ok := currentSnapshotFull(full, c.Targets[0], repo, asOf, c.Policies["daily"]); ok {
			st.withBase++
			break
		}
	}
}

// inventoryStory imitates repeated collections: every snapshot lists all the
// backups a repository still holds, older fulls expire with their dependents,
// and some snapshots are empty, unreadable, warned about or synthetic.
func inventoryStory(seed int) ([]history.Record, time.Time) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	r := rand.New(rand.NewSource(int64(seed)))
	chance := func(n int) bool { return r.Intn(n) == 0 }
	records := []history.Record{}
	for _, repo := range []string{"east", "west"} {
		snapshots := 2 + r.Intn(7)
		step := time.Duration(4+r.Intn(21)) * time.Hour
		last := now.Add(-time.Duration(r.Intn(8)) * time.Hour)
		if chance(8) {
			last = now.Add(-time.Duration(49+r.Intn(48)) * time.Hour)
		}
		version := "17"
		held := []history.Record{}
		serial := 0
		take := func(typ string, completed time.Time) {
			serial++
			failed := chance(30)
			held = append(held, history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: repo, SystemID: "12345", PGVersion: version, BackupID: fmt.Sprintf("%s-%03d", typ, serial), BackupType: typ, CompletedAt: &completed, ErrorValue: &failed, Duration: time.Duration(1+r.Intn(50)) * time.Minute, SizeBytes: int64(100 + r.Intn(900))})
		}
		take("full", last.Add(-time.Duration(snapshots)*step-time.Hour))
		for i := snapshots - 1; i >= 0; i-- {
			observed := last.Add(-time.Duration(i) * step)
			if chance(25) {
				version = "18"
				held = nil
			}
			typ := []string{"full", "diff", "incr", "incr"}[r.Intn(4)]
			take(typ, observed.Add(-time.Hour-time.Duration(r.Intn(60))*time.Minute))
			// Expiry keeps the newest one or two fulls and what follows them.
			keep, fulls := 1+r.Intn(2), 0
			for j := len(held) - 1; j >= 0; j-- {
				if held[j].BackupType == "full" {
					if fulls++; fulls == keep {
						held = held[j:]
						break
					}
				}
			}
			source, sourceID := "operator-json", "collect"
			if chance(10) {
				source = "synthetic-demo"
			}
			if chance(20) {
				sourceID = "second"
			}
			state := "VALUE"
			if chance(25) {
				state = "UNKNOWN"
			}
			rows := append([]history.Record(nil), held...)
			if chance(12) {
				rows = []history.Record{{TargetID: "target", ClusterID: "cluster", RepositoryID: repo}}
			}
			for j := range rows {
				rows[j].ObservedAt, rows[j].Source, rows[j].SourceID, rows[j].CollectionState = observed, source, sourceID, state
				if chance(40) {
					rows[j].Warning = "warning"
				}
			}
			records = append(records, rows...)
			// A generated row next to a real inventory of the same instant: a full
			// the repository does not hold, sometimes with a warning. Its ID sorts
			// first, so a selection that accepts it meets it before the real rows.
			if chance(5) {
				done := observed.Add(-30 * time.Minute)
				ok := false
				extra := history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: repo, SystemID: "12345", PGVersion: version, BackupID: fmt.Sprintf("0-generated-%03d", serial), BackupType: "full", CompletedAt: &done, ErrorValue: &ok, Duration: time.Minute, SizeBytes: 100, ObservedAt: observed, Source: "synthetic-demo", SourceID: sourceID, CollectionState: "VALUE"}
				if chance(2) {
					extra.Warning = "warning"
				}
				records = append(records, extra)
			}
		}
	}
	return records, now.Add(-time.Duration(r.Intn(4)) * 5 * time.Hour)
}

func TestPlanningHistoryReductionInventories(t *testing.T) {
	const stories = 100
	var stats storyStats
	for seed := 0; seed < stories; seed++ {
		records, asOf := inventoryStory(seed)
		s := storeRecords(t, records)
		full, reduced := assertReductionEquivalent(t, fmt.Sprintf("inventory seed %d", seed), s, incrementalConfig(), asOf)
		stats.add(t, full, reduced, asOf)
	}
	t.Logf("inventories: %+v", stats)
	if stats.removed == 0 || stats.withJobs < stories/2 || stats.withBase < stories/3 || stats.withIssues < stories/4 {
		t.Fatalf("unrepresentative fixtures: %+v", stats)
	}
}

// A full observed earlier is no proof of a base once a newer inventory from the
// same source is empty: pgBackRest may have expired it.
func TestEarlierFullIsNotBaseAfterEmptyInventory(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	full := successfulRecord("east", "full", now.Add(-30*time.Hour), now.Add(-29*time.Hour))
	empty := history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: "east", ObservedAt: now.Add(-time.Hour), Source: "operator-json", SourceID: "test-observation", CollectionState: "VALUE"}
	s := storeRecords(t, []history.Record{full, empty})
	c := incrementalConfig()
	all, reduced := assertReductionEquivalent(t, "empty-after-full", s, c, now)
	for name, records := range map[string][]history.Record{"List": all, "ListForPlanning": reduced} {
		if evidence, ok := currentSnapshotFull(records, c.Targets[0], c.Targets[0].Repositories[0], now, c.Policies["daily"]); ok {
			t.Errorf("%s: expired full still proves a base: %q", name, evidence)
		}
	}
}

// Synthetic rows are not evidence: they can neither prove a base backup nor veto
// one. The first two cases are the minimized histories of the random seeds 405
// and 50, pinned as records so that changing the generator cannot lose them.
func TestSyntheticRowsAreNotBaseEvidence(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	row := func(source, id, typ string, observed, completed time.Time) history.Record {
		ok := false
		return history.Record{TargetID: "target", ClusterID: "cluster", RepositoryID: "east", SystemID: "12345", PGVersion: "17", BackupID: id, BackupType: typ, ObservedAt: observed, CompletedAt: &completed, ErrorValue: &ok, Duration: 3 * time.Minute, Source: source, SourceID: "collect", CollectionState: "VALUE"}
	}
	fullDone := time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC)
	syntheticWarning := row("synthetic-demo", "backup-1", "full", now, fullDone)
	syntheticWarning.Warning = "warning"
	cases := []struct {
		name    string
		records []history.Record
		base    bool
	}{
		{"seed-405", []history.Record{
			row("operator-json", "backup-2", "diff", now, fullDone.Add(7*time.Hour)),
			row("operator-json", "backup-1", "full", now.Add(-9*time.Hour), fullDone),
			row("synthetic-demo", "backup-1", "full", now, fullDone),
		}, false},
		{"seed-50", []history.Record{
			row("synthetic-demo", "backup-1", "full", now.Add(-6*time.Hour), fullDone),
			row("operator-json", "backup-3", "incr", now.Add(-6*time.Hour), fullDone.Add(14*time.Hour)),
		}, false},
		{"synthetic-warning-over-real-full", []history.Record{
			syntheticWarning,
			row("operator-json", "backup-1", "full", now, fullDone),
		}, true},
	}
	c := incrementalConfig()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := storeRecords(t, tc.records)
			full, err := s.List(context.Background(), "fleet", "", "")
			if err != nil {
				t.Fatal(err)
			}
			reduced, err := s.ListForPlanning(context.Background(), "fleet", now)
			if err != nil {
				t.Fatal(err)
			}
			for name, records := range map[string][]history.Record{"List": full, "ListForPlanning": reduced} {
				evidence, ok := currentSnapshotFull(records, c.Targets[0], c.Targets[0].Repositories[0], now, c.Policies["daily"])
				if ok != tc.base {
					t.Errorf("%s: base available = %v (%q), want %v", name, ok, evidence, tc.base)
				}
			}
			assertReductionEquivalent(t, tc.name, s, c, now)
		})
	}
}
