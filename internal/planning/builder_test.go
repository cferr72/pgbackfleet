package planning

import (
	"reflect"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

func TestGroupHistoryPreservesTargetEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	target, repo := c.Targets[0], c.Targets[0].Repositories[0]
	first := successfulRecord(repo.ID, "full", now.Add(-3*time.Hour), now)
	conflict := first
	conflict.Duration += time.Minute
	other := first
	other.TargetID = "another-target"
	sentinel := history.Record{TargetID: target.ID, ClusterID: target.ClusterID, RepositoryID: repo.ID, Source: "operator-json", SourceID: "inventory", ObservedAt: now}
	records := []history.Record{other, first, conflict, sentinel}
	grouped := groupHistory(records)[historyIdentity{target.ID, target.ClusterID}]
	if !reflect.DeepEqual(grouped, records[1:]) {
		t.Fatalf("grouping changed observation order or dropped evidence: %+v", grouped)
	}
	for _, method := range []string{"last_successful", "rolling_median", "p75", "p80", "p90", "p95", "adaptive", "ewma", "size_adjusted"} {
		policy := c.Policies[target.Policy]
		policy.Estimator = method
		a, aErr := estimateDuration(records, target, repo, "full", now, policy)
		b, bErr := estimateDuration(grouped, target, repo, "full", now, policy)
		if !reflect.DeepEqual(a, b) || (aErr == nil) != (bErr == nil) || (aErr != nil && aErr.Error() != bErr.Error()) {
			t.Fatalf("%s: full=%+v %v grouped=%+v %v", method, a, aErr, b, bErr)
		}
	}
}

func hasProjectedIntervalViolation(violations []scheduler.Violation) bool {
	for _, violation := range violations {
		if violation.Code == "projected_policy_interval" {
			return true
		}
	}
	return false
}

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

func TestBuildSeparatesFreshnessEvidenceFromRequestedDurationAndFallbackCost(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{DiffMaxAge: "24h", FullSatisfiesDiff: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	full := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	full.Duration = 120 * time.Minute
	diff := successfulRecord("east", "diff", now.Add(-4*time.Hour), now)
	diff.Duration = 20 * time.Minute
	incr := successfulRecord("east", "incr", now.Add(-6*time.Hour), now)
	incr.Duration = 5 * time.Minute
	full.BackupID, diff.BackupID, incr.BackupID = "full", "diff", "incr"
	s, issues, err := Build(c, []history.Record{full, diff, incr}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) == 0 {
		t.Fatalf("fresh full base should permit a differential recommendation: jobs=%+v issues=%+v", s.Jobs, issues)
	}
	if got := s.Jobs[0].Duration; got != 20*time.Minute || s.Jobs[0].Type != scheduler.Differential || s.Jobs[0].PotentialEffectiveType != scheduler.Differential || s.Jobs[0].DependencyEvidence == "" {
		t.Fatalf("freshness evidence was confused with the requested backup estimate: job=%+v", s.Jobs[0])
	}
	c.Policies["daily"] = config.Policy{IncrMaxAge: "24h", FullSatisfiesIncr: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	s, issues, err = Build(c, []history.Record{full, diff, incr}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) == 0 || s.Jobs[0].Duration != 5*time.Minute || s.Jobs[0].PotentialEffectiveType != scheduler.Incremental {
		t.Fatalf("incremental request did not use its own estimate with fresh base evidence: jobs=%+v issues=%+v", s.Jobs, issues)
	}

	// A newer snapshot without a full means the old full is historical evidence
	// only; it may have expired. The request can become full, so reserve 120m.
	c.Policies["daily"] = config.Policy{DiffMaxAge: "24h", FullSatisfiesDiff: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	expiredFull := full
	expiredFull.ObservedAt = now.Add(-48 * time.Hour)
	expiredFull.CompletedAt = ptr(now.Add(-72 * time.Hour))
	expiredFull.SourceID = "old-snapshot"
	currentDiff := diff
	currentDiff.ObservedAt = now
	currentDiff.SourceID = "current-snapshot"
	s, issues, err = Build(c, []history.Record{expiredFull, currentDiff}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) == 0 {
		t.Fatalf("measured full fallback should be schedulable: jobs=%+v issues=%+v", s.Jobs, issues)
	}
	job := s.Jobs[0]
	if job.Duration != 120*time.Minute || job.Type != scheduler.Differential || job.PotentialEffectiveType != scheduler.Full || job.DependencyEvidence != "" {
		t.Fatalf("expired historical base did not produce conservative full cost: %+v", job)
	}
	emptyLatest := history.Record{FleetID: expiredFull.FleetID, TargetID: expiredFull.TargetID, ClusterID: expiredFull.ClusterID, SystemID: expiredFull.SystemID, RepositoryID: expiredFull.RepositoryID, ObservedAt: now, Source: "operator-json", SourceID: "empty-current-inventory", CollectionState: "VALUE"}
	s, issues, err = Build(c, []history.Record{expiredFull, emptyLatest}, now, 48*time.Hour)
	if err != nil || len(issues) == 0 || len(s.Jobs) != 0 || issues[0].State != "UNKNOWN" {
		t.Fatalf("newer empty repository inventory did not invalidate historical base: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
	}
	plan, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	for _, decision := range plan.Decisions {
		if decision.JobID == job.ID && decision.Scheduled && decision.Finish.Sub(decision.Start) != 120*time.Minute {
			t.Fatalf("resource reservation did not use full duration: job=%+v decision=%+v", job, decision)
		}
	}

	c.Policies["daily"] = config.Policy{IncrMaxAge: "24h", FullSatisfiesIncr: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	currentIncr := incr
	currentIncr.ObservedAt = now
	currentIncr.SourceID = "current-incremental-snapshot"
	s, issues, err = Build(c, []history.Record{expiredFull, currentIncr}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) == 0 || s.Jobs[0].Duration != 120*time.Minute || s.Jobs[0].PotentialEffectiveType != scheduler.Full {
		t.Fatalf("incremental request without a current base must reserve full cost: jobs=%+v issues=%+v", s.Jobs, issues)
	}
}

func TestBuildKeepsOptionalRepositoryObligationsExplicitlyUnknown(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	c.Policies["daily"] = config.Policy{FullMaxAge: "24h", RequiredRepositories: []string{"east"}, FallbackDuration: "1h"}
	records := []history.Record{successfulRecord("east", "full", now.Add(-time.Hour), now), successfulRecord("west", "full", now.Add(-time.Hour), now)}
	s, issues, err := Build(c, records, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) != 1 || s.Jobs[0].RepositoryID != "east" || len(issues) != 1 || issues[0].RepositoryID != "west" || issues[0].State != "UNKNOWN" {
		t.Fatalf("optional repository obligation disappeared or became required: jobs=%+v issues=%+v", s.Jobs, issues)
	}
}

func TestCurrentSnapshotFullRequiresFreshConsistentRepositoryGenerationEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	target, repo := c.Targets[0], c.Targets[0].Repositories[0]
	policy := config.Policy{ObservationMaxAge: "24h"}
	full := successfulRecord("east", "full", now.Add(-time.Hour), now)
	flagged := successfulRecord("east", "diff", now.Add(-30*time.Minute), now)
	flagged.SourceID = full.SourceID
	flagged.Warning = "missing dependency"
	diff := flagged
	diff.Warning = ""
	syntheticFull := full
	syntheticFull.Source = "synthetic-demo"
	syntheticWarning := flagged
	syntheticWarning.Source = "Synthetic-demo"
	tests := []struct {
		name    string
		records []history.Record
		want    bool
	}{
		{"current base", []history.Record{full}, true},
		{"different repository", []history.Record{func() history.Record { x := full; x.RepositoryID = "west"; return x }()}, false},
		{"stale observation", []history.Record{func() history.Record { x := full; x.ObservedAt = now.Add(-48 * time.Hour); return x }()}, false},
		{"ambiguous snapshot identity", []history.Record{full, func() history.Record { x := full; x.SourceID = "other"; return x }()}, false},
		{"inconsistent metadata", []history.Record{func() history.Record { x := full; x.Warning = "missing dependency"; return x }()}, false},
		{"warning on a row before the base", []history.Record{flagged, full}, false},
		{"warning on a row after the base", []history.Record{full, flagged}, false},
		{"synthetic full in a collected snapshot", []history.Record{diff, syntheticFull}, false},
		{"synthetic warning before the base", []history.Record{syntheticWarning, full}, true},
		{"synthetic warning after the base", []history.Record{full, syntheticWarning}, true},
		{"generation conflict", []history.Record{full, func() history.Record { x := full; x.BackupID = "new-generation"; x.PGVersion = "18"; return x }()}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := currentSnapshotFull(tt.records, target, repo, now, policy)
			if ok != tt.want {
				t.Fatalf("current dependency availability=%t want %t", ok, tt.want)
			}
		})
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

func TestBuildUsesClusterConfiguredPostgreSQLGenerationIdentity(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].SystemID = ""
	c.Clusters[0].SystemID = "12345"
	c.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h"}
	s, issues, err := Build(c, []history.Record{successfulRecord("east", "full", now.Add(-time.Hour), now)}, now, 24*time.Hour)
	if err != nil || len(issues) != 0 || len(s.Jobs) != 1 || s.Jobs[0].PostgreSQLMajor != 17 {
		t.Fatalf("cluster-configured generation identity was not used by planning: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
	}
}

func TestLatestPolicyCreatesOneTargetWideJobFromNewestEligibleRepository(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", FullSatisfiesLatest: true, DiffSatisfiesLatest: true, IncrSatisfiesLatest: true, ObservationMaxAge: "24h", FallbackDuration: "1h"}
	older := successfulRecord("east", "full", now.Add(-5*time.Hour), now)
	newer := successfulRecord("west", "incr", now.Add(-time.Hour), now)
	olderWestFull := successfulRecord("west", "full", now.Add(-30*time.Hour), now.Add(-30*time.Hour))
	olderWestFull.SourceID = "older-full-snapshot"
	s, issues, err := Build(c, []history.Record{older, newer, olderWestFull}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 1 || s.Jobs[0].RepositoryID != "west" || s.Jobs[0].Type != scheduler.Incremental || s.Jobs[0].PotentialEffectiveType != scheduler.Full || s.Jobs[0].Duration != time.Hour {
		t.Fatalf("latest target-wide obligation used stale or duplicate evidence: jobs=%+v issues=%+v", s.Jobs, issues)
	}
}

func TestLatestOnlyPolicyUsesIncrementalEvidenceAndSharedFallbackRules(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", IncrSatisfiesLatest: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	incr := successfulRecord("east", "incr", now.Add(-2*time.Hour), now)
	incr.Duration = 5 * time.Minute
	full := successfulRecord("east", "full", now.Add(-4*time.Hour), now)
	full.Duration = 120 * time.Minute
	s, issues, err := Build(c, []history.Record{full, incr}, now, 24*time.Hour)
	if err != nil || len(issues) != 0 || len(s.Jobs) != 1 {
		t.Fatalf("latest-only incremental evidence was not planned: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
	}
	if s.Jobs[0].QualifyingBackupType != "incr" || s.Jobs[0].EstimateBackupType != scheduler.Incremental || s.Jobs[0].Duration != 5*time.Minute {
		t.Fatalf("latest-only policy did not use qualifying incremental evidence: %+v", s.Jobs[0])
	}

	// A current incremental with only an expired full base can become a full.
	// When policy permits full, reserve its measured duration and resources.
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", IncrSatisfiesLatest: true, FullSatisfiesLatest: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	oldFull := full
	oldFull.ObservedAt = now.Add(-48 * time.Hour)
	oldFull.CompletedAt = ptr(now.Add(-72 * time.Hour))
	oldFull.StartedAt = ptr(now.Add(-74 * time.Hour))
	oldFull.SourceID = "old-full-snapshot"
	currentIncr := incr
	currentIncr.SourceID = "current-incr-snapshot"
	s, issues, err = Build(c, []history.Record{oldFull, currentIncr}, now, 24*time.Hour)
	if err != nil || len(issues) != 0 || len(s.Jobs) != 1 {
		t.Fatalf("eligible full fallback was not planned: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
	}
	job := s.Jobs[0]
	if job.QualifyingBackupType != "incr" || job.PotentialEffectiveType != scheduler.Full || job.EstimateBackupType != scheduler.Full || job.Duration != 120*time.Minute || job.DependencyEvidence != "" || len(job.Requirements) != 1 || job.Requirements[0].Units != 1 {
		t.Fatalf("global fallback type, full duration or resource reservation is wrong: %+v", job)
	}
	plan, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Decisions) != 1 || !plan.Decisions[0].Scheduled || plan.Decisions[0].Finish.Sub(plan.Decisions[0].Start) != 120*time.Minute {
		t.Fatalf("fallback reservation did not use the full estimate: %+v", plan.Decisions)
	}

	// The same fallback cannot claim compliance when full is excluded from the
	// original eligible types, even though the historical incremental qualifies.
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", IncrSatisfiesLatest: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	s, issues, err = Build(c, []history.Record{oldFull, currentIncr}, now, 24*time.Hour)
	if err != nil || len(s.Jobs) != 0 || len(issues) != 1 || issues[0].State != "UNKNOWN" {
		t.Fatalf("ineligible full fallback was projected as policy success: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
	}

	// A configured fallback duration is not measured evidence for a possible full.
	c.Policies["daily"] = config.Policy{LatestBackupMaxAge: "24h", IncrSatisfiesLatest: true, FullSatisfiesLatest: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	fullWithoutDuration := oldFull
	fullWithoutDuration.Duration = 0
	fullWithoutDuration.StartedAt = nil
	s, issues, err = Build(c, []history.Record{fullWithoutDuration, currentIncr}, now, 24*time.Hour)
	if err != nil || len(s.Jobs) != 0 || len(issues) != 1 || issues[0].State != "UNKNOWN" {
		t.Fatalf("missing full duration evidence did not withhold fallback: jobs=%+v issues=%+v err=%v", s.Jobs, issues, err)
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
			c.Policies["daily"] = config.Policy{FallbackDuration: "1h", ObservationMaxAge: "48h"}
			switch tt.typ {
			case "full":
				c.Policies["daily"] = config.Policy{FullMaxAge: tt.age, FallbackDuration: "1h"}
			case "diff":
				c.Policies["daily"] = config.Policy{DiffMaxAge: tt.age, FullSatisfiesDiff: true, FallbackDuration: "1h"}
			case "incr":
				c.Policies["daily"] = config.Policy{IncrMaxAge: tt.age, FullSatisfiesIncr: true, FallbackDuration: "1h"}
			}
			r := successfulRecord("east", tt.typ, now.Add(-tt.completedAgo), now)
			records := []history.Record{r}
			if tt.typ == "diff" || tt.typ == "incr" {
				full := successfulRecord("east", "full", now.Add(-48*time.Hour), now)
				full.BackupID = "base-full"
				records = append(records, full)
			}
			s, issues, err := Build(c, records, now, tt.horizon)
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
			if len(plan.Decisions) != tt.want {
				t.Fatalf("recommendation lost required occurrences: decisions=%+v", plan.Decisions)
			}
			if violations := scheduler.Validate(s, plan); !hasProjectedIntervalViolation(violations) {
				t.Fatalf("early clustered recurring jobs left the horizon uncovered but validator accepted them: %+v", violations)
			}
		})
	}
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

// The scheduler reads an empty window list as "no restriction", so a policy
// whose windows all fall outside the horizon must still carry one.
func TestBuildKeepsWindowRestrictionWhenNoWindowFallsInsideHorizon(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		policy config.Policy
	}{
		{"repository job", config.Policy{FullMaxAge: "24h", FallbackDuration: "10m", TimeZone: "UTC"}},
		{"latest job", config.Policy{LatestBackupMaxAge: "24h", FullSatisfiesLatest: true, FallbackDuration: "10m", TimeZone: "UTC"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := baseConfig()
			c.Policies["daily"] = tc.policy
			c.BackupWindows = []config.BackupWindow{{Policy: "daily", Start: "22:00", End: "06:00"}}
			record := successfulRecord("east", "full", now.Add(-23*time.Hour), now)
			s, issues, err := Build(c, []history.Record{record}, now, 2*time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if len(issues) != 0 || len(s.Jobs) == 0 {
				t.Fatalf("issues=%+v jobs=%d", issues, len(s.Jobs))
			}
			want := scheduler.Window{Start: time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 18, 6, 0, 0, 0, time.UTC)}
			for _, job := range s.Jobs {
				if len(job.Windows) != 1 || job.Windows[0] != want {
					t.Errorf("job %s windows = %+v, want the next window %+v", job.ID, job.Windows, want)
				}
			}
			for _, algorithm := range []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF, scheduler.FlexibleTarget} {
				plan, err := scheduler.Schedule(s, algorithm)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range plan.Decisions {
					if d.Scheduled {
						t.Errorf("%s placed %s at %s, outside the 22:00-06:00 window", algorithm, d.JobID, d.Start)
					}
				}
			}
		})
	}
}

func baseConfig() config.Config {
	capacity := 2
	return config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "fleet"}, Hosts: []config.Host{{ID: "exec"}}, Clusters: []config.Cluster{{ID: "cluster", HostID: "exec"}}, Targets: []config.Target{{ID: "target", HostID: "exec", ClusterID: "cluster", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "daily", SystemID: "12345", Repositories: []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}}}}, Policies: map[string]config.Policy{"daily": {FullMaxAge: "24h", FallbackDuration: "1h"}}, ResourceGroups: []config.ResourceGroup{{ID: "storage", Kind: "storage", Capacity: &capacity, PhysicalID: "san"}}}
}

func successfulRecord(repo, typ string, completed, observed time.Time) history.Record {
	ok := false
	return history.Record{FleetID: "fleet", TargetID: "target", ClusterID: "cluster", SystemID: "12345", PGVersion: "17", RepositoryID: repo, BackupID: repo + "-" + typ + "-backup", BackupType: typ, CompletedAt: &completed, StartedAt: ptr(completed.Add(-time.Hour)), Duration: time.Hour, ObservedAt: observed, ErrorValue: &ok, Source: "operator-json", SourceID: "test-observation", CollectionState: "VALUE"}
}
func ptr(t time.Time) *time.Time { return &t }

var _ = scheduler.EDF
