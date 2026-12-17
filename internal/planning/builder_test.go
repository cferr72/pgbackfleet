package planning

import (
	"sort"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

func TestBuildUsesRepositoryScopedSuccessfulBackupDeadlines(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	east, west := now.Add(-3*time.Hour), now.Add(-7*time.Hour)
	records := []history.Record{successfulRecord("east", "full", east, now), successfulRecord("west", "full", west, now)}
	s, issues, err := Build(c, records, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 4 {
		t.Fatalf("issues=%+v jobs=%+v", issues, s.Jobs)
	}
	deadlines := map[string]time.Time{}
	for _, job := range s.Jobs {
		if job.Occurrence == 1 {
			deadlines[job.RepositoryID] = job.Deadline
		}
	}
	if !deadlines["east"].Equal(east.Add(24*time.Hour)) || !deadlines["west"].Equal(west.Add(24*time.Hour)) {
		t.Fatalf("deadlines=%v", deadlines)
	}
}

func TestBuildMarksMissingEvidenceAndDoesNotInventCapacity(t *testing.T) {
	now := time.Now().UTC()
	c := baseConfig()
	s, issues, err := Build(c, nil, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) != 0 || len(issues) != 1 || issues[0].State != "UNKNOWN" {
		t.Fatalf("missing evidence fabricated advice: jobs=%+v issues=%+v", s.Jobs, issues)
	}
	c.ResourceGroups[0].Capacity = nil
	_, _, err = Build(c, []history.Record{successfulRecord("east", "full", now.Add(-time.Hour), now)}, now, 24*time.Hour)
	if err == nil {
		t.Fatal("missing capacity silently accepted")
	}
}

func TestBuildCreatesObligationForLatestBackupOnlyPolicy(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", FullSatisfiesLatest: true, FallbackDuration: "1h"}
	record := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	s, issues, err := Build(c, []history.Record{record}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) != 1 || len(issues) != 0 {
		t.Fatalf("latest-only policy obligation disappeared: jobs=%+v issues=%+v", s.Jobs, issues)
	}
}

func TestLatestPolicyCreatesOneTargetWideJobFromNewestEligibleRepository(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", FullSatisfiesLatest: true, DiffSatisfiesLatest: true, IncrSatisfiesLatest: true, FallbackDuration: "1h"}
	older := successfulRecord("east", "full", now.Add(-5*time.Hour), now)
	newer := successfulRecord("west", "incr", now.Add(-time.Hour), now)
	s, issues, err := Build(c, []history.Record{older, newer}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 1 || s.Jobs[0].RepositoryID != "west" || s.Jobs[0].Type != scheduler.Incremental {
		t.Fatalf("latest target-wide obligation used stale or duplicate evidence: jobs=%+v issues=%+v", s.Jobs, issues)
	}
}

func TestLatestSuccessRequiresKnownSuccessfulCurrentGenerationEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].SystemID = "configured-system"
	unknownError := successfulRecord("east", "full", now.Add(-time.Hour), now)
	unknownError.ErrorValue = nil
	unknownSystem := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	unknownSystem.SystemID = ""
	wrongSystem := successfulRecord("east", "full", now.Add(-3*time.Hour), now)
	wrongSystem.SystemID = "other-system"
	if _, ok := latestSuccess([]history.Record{unknownError, unknownSystem, wrongSystem}, c.Targets[0], c.Targets[0].Repositories[0], "full", now); ok {
		t.Fatal("unknown or mismatched evidence was treated as successful current-generation evidence")
	}
}

func TestLatestSuccessRejectsFutureCompletionConflictingEvidenceAndOlderPostgresGeneration(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	valid := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	future := successfulRecord("east", "full", now.Add(time.Hour), now.Add(time.Minute))
	future.BackupID = "future"
	oldGeneration := successfulRecord("east", "full", now.Add(-time.Minute), now.Add(-2*time.Hour))
	oldGeneration.BackupID, oldGeneration.PGVersion = "old-gen", "16"
	if _, ok := latestSuccess([]history.Record{future, oldGeneration}, c.Targets[0], c.Targets[0].Repositories[0], "full", now); ok {
		t.Fatal("future or obsolete-generation backup became qualifying evidence")
	}
	if got, ok := latestSuccess([]history.Record{valid, future, oldGeneration}, c.Targets[0], c.Targets[0].Repositories[0], "full", now); !ok || !got.completed.Equal(*valid.CompletedAt) {
		t.Fatalf("valid current-generation evidence was not isolated: evidence=%+v ok=%v", got, ok)
	}
	conflict := valid
	conflict.CompletedAt = ptr(now.Add(-3 * time.Hour))
	if _, ok := latestSuccess([]history.Record{valid, conflict}, c.Targets[0], c.Targets[0].Repositories[0], "full", now); ok {
		t.Fatal("conflicting same-time observations were resolved optimistically")
	}
}

func TestSubstitutionSelectsNewestPermittedSuccessfulBackup(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	p := config.Policy{IncrMaxAge: "12h", FullSatisfiesIncr: true}
	olderIncr := successfulRecord("east", "incr", now.Add(-8*time.Hour), now)
	newerFull := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	e, ok := substituteSuccess([]history.Record{olderIncr, newerFull}, c.Targets[0], c.Targets[0].Repositories[0], "incr", p, now)
	if !ok || !e.completed.Equal(*newerFull.CompletedAt) {
		t.Fatalf("substitution did not choose newest eligible backup: evidence=%+v ok=%v", e, ok)
	}
}

func TestLatestSuccessUsesNewestObservationForRepeatedBackup(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	backup := successfulRecord("east", "full", now.Add(-2*time.Hour), now.Add(-time.Hour))
	backup.BackupID = "same-backup"
	newerObservation := backup
	newerObservation.ObservedAt = now
	newerObservation.Duration = 2 * time.Hour
	e, ok := latestSuccess([]history.Record{backup, newerObservation}, c.Targets[0], c.Targets[0].Repositories[0], "full", now)
	if !ok || !e.observed.Equal(now) {
		t.Fatalf("latest observation for repeated backup not selected: evidence=%+v ok=%v", e, ok)
	}
}

func TestBuildRecursWeeklyDailyAndTwelveHourObligationsThroughHorizon(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name, typ, age string
		completedAgo   time.Duration
		horizon        time.Duration
		want           int
	}{
		{"weekly full", "full", "168h", 24 * time.Hour, 30 * 24 * time.Hour, 4},
		{"daily differential", "diff", "24h", 12 * time.Hour, 7 * 24 * time.Hour, 7},
		{"twelve-hour incremental", "incr", "12h", time.Hour, 24 * time.Hour, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := baseConfig()
			c.Policies["daily"] = config.Policy{FallbackDuration: "1h"}
			switch tt.typ {
			case "full":
				c.Policies["daily"] = config.Policy{FullMaxAge: tt.age, FallbackDuration: "1h"}
			case "diff":
				c.Policies["daily"] = config.Policy{DiffMaxAge: tt.age, FallbackDuration: "1h"}
			case "incr":
				c.Policies["daily"] = config.Policy{IncrMaxAge: tt.age, FallbackDuration: "1h"}
			}
			r := successfulRecord("east", tt.typ, now.Add(-tt.completedAgo), now)
			s, issues, err := Build(c, []history.Record{r}, now, tt.horizon)
			if err != nil {
				t.Fatal(err)
			}
			if len(issues) != 0 || len(s.Jobs) != tt.want {
				t.Fatalf("recurring obligations: jobs=%d want=%d issues=%+v", len(s.Jobs), tt.want, issues)
			}
			for i, j := range s.Jobs {
				if j.Occurrence != i+1 || j.ObligationID == "" || (i > 0 && (!j.AssumesPreviousSuccess || len(j.Dependencies) != 1)) {
					t.Fatalf("occurrence lacks projection/dependency metadata: %+v", j)
				}
			}
			plan, err := scheduler.Schedule(s, scheduler.EDF)
			if err != nil {
				t.Fatal(err)
			}
			validateProjectedPolicyCoverage(t, s, plan, tt.want, mustDuration(t, tt.age))
		})
	}
}

// validateProjectedPolicyCoverage is deliberately test-local and recomputes
// the cadence invariants independently of appendRecurring.
func validateProjectedPolicyCoverage(t *testing.T, scenario scheduler.Scenario, plan scheduler.Plan, want int, interval time.Duration) {
	t.Helper()
	if len(scenario.Jobs) != want || len(plan.Decisions) != want {
		t.Fatalf("validator horizon coverage jobs=%d decisions=%d want=%d", len(scenario.Jobs), len(plan.Decisions), want)
	}
	decisions := map[string]scheduler.Decision{}
	for _, d := range plan.Decisions {
		decisions[d.JobID] = d
	}
	jobs := append([]scheduler.Job(nil), scenario.Jobs...)
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Occurrence < jobs[j].Occurrence })
	for i, job := range jobs {
		if job.Occurrence != i+1 || !job.Required {
			t.Fatalf("required occurrence missing or reordered: %+v", job)
		}
		d, ok := decisions[job.ID]
		if !ok || !d.Scheduled {
			t.Fatalf("required obligation not successfully scheduled: job=%+v decision=%+v", job, d)
		}
		if d.Finish.After(job.Deadline) {
			t.Fatalf("projected completion misses deadline: job=%+v decision=%+v", job, d)
		}
		if i > 0 {
			prev := jobs[i-1]
			if !job.Deadline.Equal(prev.Deadline.Add(interval)) || !job.AssumesPreviousSuccess || len(job.Dependencies) != 1 || job.Dependencies[0] != prev.ID || d.Start.Before(decisions[prev.ID].Finish) {
				t.Fatalf("recurring coverage projection invalid: previous=%+v current=%+v decision=%+v", prev, job, d)
			}
		}
	}
}

func mustDuration(t *testing.T, value string) time.Duration {
	t.Helper()
	d, err := time.ParseDuration(value)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestBuildPreservesOverdueDeadlineAndRecommendsCatchUp(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	r := successfulRecord("east", "full", now.Add(-48*time.Hour), now)
	s, issues, err := Build(c, []history.Record{r}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 1 {
		t.Fatalf("jobs=%+v issues=%+v", s.Jobs, issues)
	}
	missed := r.CompletedAt.Add(24 * time.Hour)
	if !s.Jobs[0].Deadline.Equal(missed) || !s.Jobs[0].Release.Equal(now) {
		t.Fatalf("original overdue deadline or catch-up release lost: %+v", s.Jobs[0])
	}
	p, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Decisions) != 1 || !p.Decisions[0].Scheduled || p.Decisions[0].Status != "OVERDUE" || !p.Decisions[0].Start.Equal(now) {
		t.Fatalf("earliest catch-up not recommended: %+v", p.Decisions)
	}
}

func TestBuildOmitsObligationsWhoseDueTimeIsOutsideHorizonAndKeepsStaticTime(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.ExistingSchedules = []config.ExistingSchedule{{Target: "target", Repository: "east", BackupType: "full", At: "04:30", TimeZone: "Europe/Vaduz"}}
	r := successfulRecord("east", "full", now, now)
	s, _, err := Build(c, []history.Record{r}, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) != 0 {
		t.Fatalf("future obligation outside horizon included: %+v", s.Jobs)
	}
	s, _, err = Build(c, []history.Record{successfulRecord("east", "full", now.Add(-23*time.Hour), now)}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) == 0 || !s.Jobs[0].OriginalStart.Equal(time.Date(2026, 12, 18, 3, 30, 0, 0, time.UTC)) {
		t.Fatalf("existing local schedule time not preserved: %+v", s.Jobs)
	}
}

func TestBuildRejectsNonexistentAndAmbiguousDailyLocalWindowTimes(t *testing.T) {
	for _, tc := range []struct {
		name, zone string
		now        time.Time
	}{
		{"spring gap Vaduz", "Europe/Vaduz", time.Date(2026, 3, 27, 12, 0, 0, 0, time.UTC)},
		{"autumn fold Zurich", "Europe/Zurich", time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := baseConfig()
			c.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h", TimeZone: tc.zone}
			c.BackupWindows = []config.BackupWindow{{Policy: "daily", Start: "02:30", End: "03:30"}}
			r := successfulRecord("east", "full", tc.now.Add(-time.Hour), tc.now)
			if _, _, err := Build(c, []history.Record{r}, tc.now, 48*time.Hour); err == nil {
				t.Fatal("unsafe DST local window was silently shifted or disambiguated")
			}
		})
	}
	utc := baseConfig()
	utc.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h", TimeZone: "UTC"}
	utc.BackupWindows = []config.BackupWindow{{Policy: "daily", Start: "02:30", End: "03:30"}}
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	if _, _, err := Build(utc, []history.Record{successfulRecord("east", "full", now.Add(-time.Hour), now)}, now, 48*time.Hour); err != nil {
		t.Fatalf("UTC daily window rejected: %v", err)
	}
}

func TestBuildAppliesCrossMidnightWindowInConfiguredTimezone(t *testing.T) {
	now := time.Date(2026, 12, 17, 22, 30, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h", TimeZone: "Europe/Vaduz"}
	c.BackupWindows = []config.BackupWindow{{Policy: "daily", Start: "22:00", End: "06:00"}}
	record := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	s, issues, err := Build(c, []history.Record{record}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 1 {
		t.Fatalf("issues=%+v jobs=%d", issues, len(s.Jobs))
	}
	if len(s.Jobs[0].Windows) == 0 {
		t.Fatal("cross-midnight local backup window missing")
	}
	if !s.Jobs[0].Windows[0].Start.Before(s.Jobs[0].Windows[0].End) {
		t.Fatal("invalid local window interval")
	}
}

func baseConfig() config.Config {
	capacity := 2
	return config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "fleet"}, Hosts: []config.Host{{ID: "exec"}}, Clusters: []config.Cluster{{ID: "cluster", HostID: "exec"}}, Targets: []config.Target{{ID: "target", HostID: "exec", ClusterID: "cluster", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "daily", SystemID: "12345", Repositories: []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}}}}, Policies: map[string]config.Policy{"daily": {FullMaxAge: "24h", FallbackDuration: "1h"}}, ResourceGroups: []config.ResourceGroup{{ID: "storage", Kind: "storage", Capacity: &capacity, PhysicalID: "san"}}}
}

func successfulRecord(repo, typ string, completed, observed time.Time) history.Record {
	ok := false
	return history.Record{FleetID: "fleet", TargetID: "target", ClusterID: "cluster", SystemID: "12345", PGVersion: "17", RepositoryID: repo, BackupID: repo + "-" + typ + "-backup", BackupType: typ, CompletedAt: &completed, StartedAt: ptr(completed.Add(-time.Hour)), Duration: time.Hour, ObservedAt: observed, ErrorValue: &ok, Source: "operator-json", SourceID: "test-observation"}
}
func ptr(t time.Time) *time.Time { return &t }

var _ = scheduler.EDF
