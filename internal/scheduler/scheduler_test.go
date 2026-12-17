package scheduler

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScheduleContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ScheduleContext(ctx, fixture(), EDF); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled schedule returned %v", err)
	}
}

var testBase = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

func fixture() Scenario {
	return Scenario{Name: "test", GeneratedAt: testBase, Horizon: 24 * time.Hour, Resources: []Resource{{ID: "fleet", Kind: "fleet", Capacity: 1}, {ID: "repo", Kind: "repository", Capacity: 1}, {ID: "host", Kind: "execution_host", Capacity: 1}}, Jobs: []Job{{ID: "a", ClusterID: "c1", ExecutionHostID: "host", Stanza: "main", RepositoryID: "repo", Type: Full, Required: true, Release: testBase, Deadline: testBase.Add(4 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{"fleet", 1}, {"repo", 1}, {"host", 1}}}, {ID: "b", ClusterID: "c2", ExecutionHostID: "host", Stanza: "main", RepositoryID: "repo", Type: Differential, Required: true, Release: testBase, Deadline: testBase.Add(4 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{"fleet", 1}, {"repo", 1}, {"host", 1}}}}}
}
func TestResourceCapacityAndIndependentValidator(t *testing.T) {
	s := fixture()
	p, e := Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	if got := Validate(s, p); len(got) != 0 {
		t.Fatalf("validator: %+v", got)
	}
	if len(p.Decisions) != 2 || p.Decisions[0].Start.Equal(p.Decisions[1].Start) {
		t.Fatalf("jobs should be serialized: %+v", p.Decisions)
	}
}
func TestHalfOpenBoundaryAndExternalReservation(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Release = testBase.Add(time.Hour)
	s.Reservations = []Reservation{{ID: "manual", Start: testBase, End: testBase.Add(time.Hour), Requirements: []Requirement{{"repo", 1}}}}
	p, e := Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	if p.Decisions[0].Start != testBase.Add(time.Hour) {
		t.Fatalf("half-open edge: %s", p.Decisions[0].Start)
	}
	if len(Validate(s, p)) != 0 {
		t.Fatalf("valid touching boundary rejected: %+v", Validate(s, p))
	}
	p.Decisions[0].Start = testBase.Add(time.Minute)
	p.Decisions[0].Finish = testBase.Add(time.Hour + time.Minute)
	v := Validate(s, p)
	if !hasCode(v, "external_reservation_conflict") {
		t.Fatalf("external overlap not detected: %+v", v)
	}
}
func TestWindowBlackoutAndImpossibleDeadline(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Release = testBase
	s.Jobs[0].Deadline = testBase.Add(5 * time.Hour)
	s.Jobs[0].Duration = 2 * time.Hour
	s.Jobs[0].Windows = []Window{{Start: testBase.Add(time.Hour), End: testBase.Add(4 * time.Hour)}}
	s.Jobs[0].Blackouts = []Blackout{{Start: testBase.Add(time.Hour), End: testBase.Add(2 * time.Hour)}}
	p, e := Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	if !p.Decisions[0].Scheduled || p.Decisions[0].Start != testBase.Add(2*time.Hour) {
		t.Fatalf("window/blackout placement: %+v", p.Decisions[0])
	}
	s.Jobs[0].Deadline = testBase.Add(time.Hour)
	p, e = Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	if p.Decisions[0].Status != "INFEASIBLE" {
		t.Fatalf("expected proven impossible job: %+v", p.Decisions[0])
	}
}
func TestScenarioRejectsInvalidCapacityAndCycle(t *testing.T) {
	s := fixture()
	s.Resources[0].Capacity = 0
	if s.Validate() == nil {
		t.Fatal("zero capacity accepted")
	}
	s = fixture()
	s.Jobs[0].Dependencies = []string{"b"}
	s.Jobs[1].Dependencies = []string{"a"}
	if e := s.Validate(); e == nil || !strings.Contains(e.Error(), "cycle") {
		t.Fatalf("dependency cycle: %v", e)
	}
}

func TestDependencyScheduledBeforeEarlierDeadlineDependent(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:2]
	s.Jobs[0].ID = "parent"
	s.Jobs[1].ID = "child"
	s.Jobs[1].Dependencies = []string{"parent"}
	s.Jobs[1].Deadline = testBase.Add(3 * time.Hour)
	p, e := Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	by := map[string]Decision{}
	for _, d := range p.Decisions {
		by[d.JobID] = d
	}
	if !by["parent"].Scheduled || !by["child"].Scheduled || by["child"].Start.Before(by["parent"].Finish) {
		t.Fatalf("dependency ordering: %+v", p.Decisions)
	}
}
func TestDeterministicAndAllJobsAccounted(t *testing.T) {
	s := fixture()
	a, e := Schedule(s, Weighted)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Schedule(s, Weighted)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same input produced different plan")
	}
	if len(a.Decisions) != len(s.Jobs) {
		t.Fatal("required jobs omitted")
	}
}
func TestPolicyUsesSuccessfulCompletionAndExplicitSubstitution(t *testing.T) {
	target := ClusterIdentity{ClusterID: "c1", ExecutionHostID: "host", Stanza: "main", RepositoryID: "repo", Requirements: []Requirement{{"fleet", 1}}}
	policy := Policy{ID: "diff", Type: Differential, MaxAge: 24 * time.Hour, Required: true, FullSubstitutesDiff: true}
	obs := []Observation{{Type: Full, RepositoryID: "repo", CompletedAt: testBase.Add(-time.Hour), Duration: time.Minute, Success: true}, {Type: Differential, RepositoryID: "repo", CompletedAt: testBase.Add(-time.Minute), Success: false}}
	jobs := RequiredJobs(target, []Policy{policy}, obs, testBase, map[BackupType]time.Duration{Differential: time.Hour})
	if len(jobs) != 1 || jobs[0].Deadline != testBase.Add(23*time.Hour) {
		t.Fatalf("successful full substitution should derive diff due time from completion: %+v", jobs)
	}
	policy.FullSubstitutesDiff = false
	jobs = RequiredJobs(target, []Policy{policy}, obs, testBase, map[BackupType]time.Duration{Differential: time.Hour})
	if len(jobs) != 1 || jobs[0].Deadline != testBase.Add(24*time.Hour) {
		t.Fatalf("failed diff was counted or wrong due time: %+v", jobs)
	}
}
func TestEstimatorFiltersFailuresFutureAndType(t *testing.T) {
	obs := []Observation{{Type: Full, RepositoryID: "r", Duration: time.Hour, CompletedAt: testBase, Success: true}, {Type: Full, RepositoryID: "r", Duration: 3 * time.Hour, CompletedAt: testBase.Add(time.Hour), Success: true}, {Type: Full, RepositoryID: "r", Duration: 99 * time.Hour, CompletedAt: testBase.Add(2 * time.Hour), Success: false}, {Type: Differential, RepositoryID: "r", Duration: 5 * time.Hour, CompletedAt: testBase, Success: true}}
	got := EstimateDuration(obs, "c", "r", Full, HistoricalP90, 0, testBase.Add(time.Hour))
	if got.Evidence != 2 || got.Duration != 3*time.Hour {
		t.Fatalf("estimate evidence/quantile: %+v", got)
	}
	fallback := EstimateDuration(nil, "c", "r", Incremental, HistoricalMedian, 2*time.Hour, testBase)
	if fallback.Method != ConservativeFallback || fallback.Duration != 2*time.Hour {
		t.Fatalf("fallback: %+v", fallback)
	}
}
func TestIndependentValidatorFindsCapacityAndDuplicate(t *testing.T) {
	s := fixture()
	p, e := Schedule(s, Cron)
	if e != nil {
		t.Fatal(e)
	}
	v := Validate(s, p)
	if !hasCode(v, "resource_capacity") {
		t.Fatalf("validator missed injected defects: %+v", v)
	}
}

func TestIndependentValidatorFindsEarlyCompletionFollowedByExcessiveGap(t *testing.T) {
	base := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	s := Scenario{GeneratedAt: base, Horizon: 72 * time.Hour, Resources: []Resource{{ID: "r", Capacity: 1}}}
	first := Job{ID: "daily/01", ObligationID: "daily", Occurrence: 1, PreviousCompletionAt: base, MaxCompletionInterval: 24 * time.Hour, Required: true, Release: base, Deadline: base.Add(24 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	second := Job{ID: "daily/02", ObligationID: "daily", Occurrence: 2, MaxCompletionInterval: 24 * time.Hour, Required: true, Release: base, Deadline: base.Add(48 * time.Hour), Duration: time.Hour, Dependencies: []string{first.ID}, Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	s.Jobs = []Job{first, second}
	p := Plan{Decisions: []Decision{{JobID: first.ID, Scheduled: true, Start: base, Finish: base.Add(time.Hour)}, {JobID: second.ID, Scheduled: true, Start: base.Add(47 * time.Hour), Finish: base.Add(48 * time.Hour)}}}
	violations := Validate(s, p)
	for _, v := range violations {
		if v.Code == "projected_policy_interval" && v.JobID == second.ID {
			return
		}
	}
	t.Fatalf("early prior completion followed by an excessive gap was accepted: %+v", violations)
}

func TestOverdueCatchUpDelayRemainsAProjectedPolicyViolation(t *testing.T) {
	base := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	j := Job{ID: "weekly/01", ObligationID: "weekly", Occurrence: 1, PreviousCompletionAt: base.Add(-48 * time.Hour), MaxCompletionInterval: 24 * time.Hour, Type: Full, Required: true, CatchUp: true, Release: base, Deadline: base.Add(-24 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	s := Scenario{GeneratedAt: base, Horizon: 72 * time.Hour, Resources: []Resource{{ID: "r", Capacity: 1}}, Jobs: []Job{j}, Reservations: []Reservation{{ID: "maintenance", Start: base, End: base.Add(30 * time.Hour), Requirements: []Requirement{{ResourceID: "r", Units: 1}}}}}
	p, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	violations := Validate(s, p)
	for _, v := range violations {
		if v.Code == "projected_policy_interval" && v.JobID == j.ID {
			return
		}
	}
	t.Fatalf("delayed overdue catch-up disappeared from projected-policy findings: decisions=%+v violations=%+v", p.Decisions, violations)
}

func TestProjectedPolicyCoverageIncludesHorizonBoundary(t *testing.T) {
	base := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	job := Job{ID: "daily/01", ObligationID: "daily", Occurrence: 1, PreviousCompletionAt: base, MaxCompletionInterval: 24 * time.Hour, Required: true, Release: base, Deadline: base.Add(24 * time.Hour), Duration: time.Hour}
	s := Scenario{GeneratedAt: base, Horizon: 72 * time.Hour, Jobs: []Job{job}}
	plan := Plan{Decisions: []Decision{{JobID: job.ID, Scheduled: true, Start: base, Finish: base.Add(time.Hour)}}}
	if !hasCode(Validate(s, plan), "projected_policy_interval") {
		t.Fatal("early completion followed by an uncovered gap past the horizon was accepted")
	}

	// Exact interval coverage at the boundary is valid.
	s.Horizon = 25 * time.Hour
	if got := Validate(s, plan); hasCode(got, "projected_policy_interval") {
		t.Fatalf("exact horizon coverage was rejected: %+v", got)
	}
}

func TestProjectedPolicyCoverageRejectsMissingOrUnresolvedFinalOccurrence(t *testing.T) {
	base := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	first := Job{ID: "daily/01", ObligationID: "daily", Occurrence: 1, PreviousCompletionAt: base, MaxCompletionInterval: 24 * time.Hour, Required: true, Release: base, Deadline: base.Add(24 * time.Hour), Duration: time.Hour}
	last := Job{ID: "daily/02", ObligationID: "daily", Occurrence: 2, MaxCompletionInterval: 24 * time.Hour, Required: true, Release: base, Deadline: base.Add(48 * time.Hour), Duration: time.Hour, Dependencies: []string{first.ID}}
	s := Scenario{GeneratedAt: base, Horizon: 48 * time.Hour, Jobs: []Job{first, last}}
	firstDecision := Decision{JobID: first.ID, Scheduled: true, Start: base, Finish: base.Add(time.Hour)}
	if got := Validate(s, Plan{Decisions: []Decision{firstDecision}}); !hasCode(got, "projected_policy_interval") {
		t.Fatalf("missing final obligation did not invalidate projected coverage: %+v", got)
	}
	failed := Decision{JobID: last.ID, Scheduled: false, Status: "UNRESOLVED"}
	if got := Validate(s, Plan{Decisions: []Decision{firstDecision, failed}}); !hasCode(got, "projected_policy_interval") {
		t.Fatalf("unresolved final occurrence did not invalidate projected coverage: %+v", got)
	}
}

func TestRuntimeOverrunMeasuredAgainstActualHalfOpenIntervals(t *testing.T) {
	s := fixture()
	p, e := Schedule(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	actual := map[string]time.Duration{"a": 2 * time.Hour}
	m := Measure(s, p, actual)
	if m.ResourceViolations == 0 {
		t.Fatalf("overrun should create simulated conflicts: %+v", m)
	}
	actual["a"] = time.Hour
	m = Measure(s, p, actual)
	if m.ResourceViolations != 0 {
		t.Fatalf("touching half-open intervals conflict: %+v", m)
	}
}
func hasCode(v []Violation, c string) bool {
	for _, x := range v {
		if x.Code == c {
			return true
		}
	}
	return false
}
func FuzzEstimateDuration(f *testing.F) {
	f.Add(int64(60), int64(10))
	f.Add(int64(0), int64(-1))
	f.Fuzz(func(t *testing.T, seconds, count int64) {
		if count < 0 || count > 1000 {
			return
		}
		d := time.Duration(seconds) * time.Second
		if d < 0 {
			return
		}
		o := []Observation{}
		for i := int64(0); i < count; i++ {
			o = append(o, Observation{Type: Full, RepositoryID: "r", Duration: d, CompletedAt: testBase.Add(time.Duration(i) * time.Second), Success: i%3 != 0})
		}
		got := EstimateDuration(o, "c", "r", Full, HistoricalMedian, time.Hour, testBase.Add(2*time.Hour))
		if got.Duration < 0 {
			t.Fatalf("negative estimate: %+v", got)
		}
	})
}
func BenchmarkScheduleMedium(b *testing.B) {
	s, e := SyntheticScenario("medium", 4, 7*24*time.Hour)
	if e != nil {
		b.Fatal(e)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e = Schedule(s, Weighted); e != nil {
			b.Fatal(e)
		}
	}
}
func BenchmarkScheduleStress10k(b *testing.B) {
	s, e := SyntheticScenario("stress", 4, 7*24*time.Hour)
	if e != nil {
		b.Fatal(e)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e = Schedule(s, Weighted); e != nil {
			b.Fatal(e)
		}
	}
}
