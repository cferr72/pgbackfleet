package scheduler

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

type cancelAfterChecks struct {
	context.Context
	checks int
	limit  int
}

func (c *cancelAfterChecks) Err() error {
	c.checks++
	if c.checks > c.limit {
		return context.Canceled
	}
	return nil
}

func TestScheduleContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ScheduleContext(ctx, fixture(), EDF); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled schedule returned %v", err)
	}
}

func TestScheduleContextReturnsNoPartialPlanWhenCanceledDuringPlacement(t *testing.T) {
	s := fixture()
	ctx := &cancelAfterChecks{Context: context.Background(), limit: 3}
	plan, err := ScheduleContext(ctx, s, EDF)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("placement cancellation returned %v", err)
	}
	if len(plan.Decisions) != 0 {
		t.Fatalf("canceled scheduling returned a partial plan: %+v", plan)
	}
}

func TestCalendarConflictSearchPropagatesCancellation(t *testing.T) {
	ctx := &cancelAfterChecks{Context: context.Background(), limit: 3}
	cal := &calendar{}
	for i := 0; i < 1000; i++ {
		start := testBase.Add(time.Duration(i) * time.Minute)
		cal.insert(allocation{start: start, end: start.Add(30 * time.Minute), units: 1, id: fmt.Sprint(i)})
	}
	e := &engine{ctx: ctx, resources: map[string]Resource{"r": {ID: "r", Capacity: 2}}, calendars: map[string]*calendar{"r": cal}}
	if _, _, _, err := e.conflict(testBase, testBase.Add(24*time.Hour), []Requirement{{ResourceID: "r", Units: 1}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("calendar search returned %v", err)
	}
}

func TestCalendarCancellationResponsivenessAcrossLargeSearch(t *testing.T) {
	cal := &calendar{}
	for i := 0; i < 25000; i++ {
		start := testBase.Add(time.Duration(i) * time.Minute)
		cal.insert(allocation{start: start, end: start.Add(30 * time.Second), units: 1, id: fmt.Sprint(i)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Millisecond)
	defer cancel()
	e := &engine{ctx: ctx, resources: map[string]Resource{"r": {ID: "r", Capacity: 2}}, calendars: map[string]*calendar{"r": cal}}
	started := time.Now()
	_, _, _, err := e.conflict(testBase, testBase.Add(25_000*time.Minute), []Requirement{{ResourceID: "r", Units: 1}})
	elapsed := time.Since(started)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("large calendar search returned %v after %s", err, elapsed)
	}
	t.Logf("large calendar search cancellation latency=%s", elapsed)
	if elapsed > 250*time.Millisecond {
		t.Fatalf("calendar search cancellation latency exceeded 250ms: %s", elapsed)
	}
}

func TestLocalRepairReturnsNoPartialPlanWhenCanceledDuringSetup(t *testing.T) {
	s := fixture()
	plan, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &cancelAfterChecks{Context: context.Background(), limit: 2}
	got, err := repairPolicySchedule(ctx, s, plan)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("local repair cancellation returned %v", err)
	}
	if len(got.Decisions) != 0 {
		t.Fatalf("canceled local repair returned a partial plan: %+v", got)
	}
}

func TestShortJobSearchesLongPlanningHorizonWithoutTimeStepScanning(t *testing.T) {
	s := fixture()
	s.Horizon = 90 * 24 * time.Hour
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Duration = time.Second
	s.Jobs[0].ReservedDuration = time.Second
	s.Jobs[0].Deadline = s.GeneratedAt.Add(s.Horizon)
	s.Jobs[0].MaxCompletionInterval = 0
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	plan, err := ScheduleContext(ctx, s, EDF)
	if err != nil {
		t.Fatalf("short job search over long horizon: %v", err)
	}
	if !plan.Decisions[0].Scheduled {
		t.Fatalf("short job was not scheduled: %+v", plan.Decisions[0])
	}
}

func TestOverdueCatchUpAtPlanningInstantUsesConsistentStatus(t *testing.T) {
	s := fixture()
	s.Horizon = 4 * time.Hour
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].CatchUp = true
	s.Jobs[0].Deadline = testBase
	s.Jobs[0].Release = testBase
	for _, algorithm := range []Algorithm{Cron, EDF, CadenceEDF, FlexibleTarget, LocalRepair} {
		plan, err := Schedule(s, algorithm)
		if err != nil {
			t.Fatalf("%s: %v", algorithm, err)
		}
		decision := plan.Decisions[0]
		if !decision.Scheduled || decision.Status != "OVERDUE" || !strings.Contains(strings.Join(decision.Reasons, ";"), "safe catch-up placement") {
			t.Fatalf("%s mishandled a deadline equal to planning time: %+v", algorithm, decision)
		}
	}
}

func TestSafetyMarginDoesNotProveMathematicalInfeasibility(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Deadline = testBase.Add(90 * time.Minute)
	s.Jobs[0].Duration = time.Hour
	s.Jobs[0].ReservedDuration = 2 * time.Hour
	plan, err := Schedule(s, FlexibleTarget)
	if err != nil {
		t.Fatal(err)
	}
	decision := plan.Decisions[0]
	if decision.Status == "INFEASIBLE" || !strings.Contains(strings.Join(decision.Reasons, ";"), "mathematical infeasibility is unproven") {
		t.Fatalf("discretionary reserve was reported as mathematical infeasibility: %+v", decision)
	}
}

func TestFlexibleTargetExplainsPolicyAndCompletionTimesSeparately(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:1]
	job := &s.Jobs[0]
	job.PreviousCompletionAt = testBase
	job.MaxCompletionInterval = 24 * time.Hour
	job.Deadline = testBase.Add(24 * time.Hour)
	job.Duration = time.Hour
	job.ReservedDuration = 2 * time.Hour
	plan, err := Schedule(s, FlexibleTarget)
	if err != nil {
		t.Fatal(err)
	}
	decision := plan.Decisions[0]
	reasons := strings.Join(decision.Reasons, "; ")
	for _, phrase := range []string{"flexible target completion time (80%", "estimated completion time (expected duration)", "reserved completion time (resource release)", "policy deadline:"} {
		if !strings.Contains(reasons, phrase) {
			t.Fatalf("missing distinct explanation %q: %+v", phrase, decision.Reasons)
		}
	}
	if decision.Finish.Sub(decision.Start) != 2*time.Hour {
		t.Fatalf("reserved finish used expected duration instead of reservation: %+v", decision)
	}
}

func TestRepeatedPlansAreDeterministicAcrossStrategies(t *testing.T) {
	s := fixture()
	for _, algorithm := range []Algorithm{Cron, StaggeredCron, FIFO, EDF, CadenceEDF, BufferedCadenceEDF, DependencyBackward, FlexibleTarget, LocalRepair, LeastSlack, Weighted} {
		first, err := Schedule(s, algorithm)
		if err != nil {
			t.Fatalf("%s first plan: %v", algorithm, err)
		}
		second, err := Schedule(s, algorithm)
		if err != nil {
			t.Fatalf("%s second plan: %v", algorithm, err)
		}
		if !reflect.DeepEqual(first, second) {
			for i := range first.Decisions {
				if !reflect.DeepEqual(first.Decisions[i], second.Decisions[i]) {
					t.Fatalf("%s produced different repeated plans at decision %s: first=%+v second=%+v", algorithm, first.Decisions[i].JobID, first.Decisions[i], second.Decisions[i])
				}
			}
			t.Fatalf("%s produced different repeated plans: first=%+v second=%+v", algorithm, first.Validation, second.Validation)
		}
	}
}

func TestConflictHeapSweepMatchesSortedEventReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	e := &engine{ctx: context.Background(), resources: map[string]Resource{}, calendars: map[string]*calendar{}}
	for resource := 0; resource < 3; resource++ {
		id := fmt.Sprintf("r%d", resource)
		e.resources[id] = Resource{ID: id, Capacity: 1 + rng.Intn(4)}
		cal := &calendar{}
		for i := 0; i < 250; i++ {
			start := testBase.Add(time.Duration(rng.Intn(480)-120) * time.Minute)
			finish := start.Add(time.Duration(1+rng.Intn(120)) * time.Minute)
			cal.insert(allocation{start: start, end: finish, units: 1 + rng.Intn(2), id: fmt.Sprintf("%s-%03d", id, i)})
		}
		e.calendars[id] = cal
	}
	for iteration := 0; iteration < 1000; iteration++ {
		start := testBase.Add(time.Duration(rng.Intn(360)) * time.Minute)
		finish := start.Add(time.Duration(1+rng.Intn(180)) * time.Minute)
		requirements := []Requirement{{ResourceID: fmt.Sprintf("r%d", rng.Intn(3)), Units: 1 + rng.Intn(2)}}
		if iteration%3 == 0 {
			requirements = append(requirements, Requirement{ResourceID: fmt.Sprintf("r%d", rng.Intn(3)), Units: 1})
		}
		gotConflict, gotResource, gotNext, err := e.conflict(start, finish, requirements)
		if err != nil {
			t.Fatal(err)
		}
		wantConflict, wantResource, wantNext := sortedEventConflict(e, start, finish, requirements)
		if gotConflict != wantConflict || gotResource != wantResource || !gotNext.Equal(wantNext) {
			t.Fatalf("iteration=%d optimized=(%v,%q,%s) reference=(%v,%q,%s)", iteration, gotConflict, gotResource, gotNext, wantConflict, wantResource, wantNext)
		}
	}
}

func sortedEventConflict(e *engine, start, finish time.Time, requirements []Requirement) (bool, string, time.Time) {
	next := time.Time{}
	name := ""
	type event struct {
		at    time.Time
		delta int
	}
	for _, requirement := range requirements {
		events := []event{}
		for _, allocation := range e.calendars[requirement.ResourceID].overlapping(start, finish, nil) {
			if allocation.start.Before(finish) && start.Before(allocation.end) {
				events = append(events, event{maxTime(start, allocation.start), allocation.units}, event{minTime(finish, allocation.end), -allocation.units})
			}
		}
		sort.Slice(events, func(i, j int) bool {
			if events[i].at.Equal(events[j].at) {
				return events[i].delta < events[j].delta
			}
			return events[i].at.Before(events[j].at)
		})
		used, conflicted := requirement.Units, false
		var freeAt time.Time
		for i := 0; i < len(events); {
			instant, delta := events[i].at, 0
			for i < len(events) && events[i].at.Equal(instant) {
				delta += events[i].delta
				i++
			}
			used += delta
			if used > e.resources[requirement.ResourceID].Capacity {
				conflicted = true
			} else if conflicted {
				freeAt = instant
				break
			}
		}
		if conflicted {
			if name == "" || requirement.ResourceID < name {
				name = requirement.ResourceID
			}
			if freeAt.IsZero() || !freeAt.Before(finish) {
				for _, allocation := range e.calendars[requirement.ResourceID].overlapping(start, finish, nil) {
					if allocation.end.After(start) && (freeAt.IsZero() || allocation.end.Before(freeAt)) {
						freeAt = allocation.end
					}
				}
			}
			if !freeAt.IsZero() && (next.IsZero() || freeAt.Before(next)) {
				next = freeAt
			}
		}
	}
	return name != "", name, next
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
	if !by["child"].Release.Equal(by["parent"].Finish) || !strings.Contains(strings.Join(by["child"].Reasons, ";"), "dependency parent sets earliest legal start") {
		t.Fatalf("dependency release explanation missing: %+v", by["child"])
	}
}

func TestDependentOnProvenInfeasibleJobRemainsExplicitlyUnresolved(t *testing.T) {
	s := fixture()
	s.Jobs[0].ID = "parent"
	s.Jobs[0].Deadline = testBase.Add(30 * time.Minute)
	s.Jobs[0].Duration = time.Hour
	s.Jobs[1].ID = "child"
	s.Jobs[1].Dependencies = []string{"parent"}
	p, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Decision{}
	for _, decision := range p.Decisions {
		by[decision.JobID] = decision
	}
	if by["parent"].Status != "INFEASIBLE" {
		t.Fatalf("parent should carry the proven release bound: %+v", by["parent"])
	}
	if by["child"].Status != "DEPENDENCY_BLOCKED" || !strings.Contains(strings.Join(by["child"].Reasons, ";"), "dependent feasibility is unresolved") {
		t.Fatalf("dependent job should remain unresolved: %+v", by["child"])
	}
}

func TestCadenceTargetLeavesDownstreamTimeAndDoesNotClaimInfeasibility(t *testing.T) {
	s := fixture()
	s.Jobs[0].ID = "parent"
	s.Jobs[0].ObligationID = "daily"
	s.Jobs[0].Occurrence = 1
	s.Jobs[0].PreviousCompletionAt = testBase
	s.Jobs[0].MaxCompletionInterval = 6 * time.Hour
	s.Jobs[0].Deadline = testBase.Add(6 * time.Hour)
	s.Jobs[1].ID = "child"
	s.Jobs[1].Dependencies = []string{"parent"}
	s.Jobs[1].Deadline = testBase.Add(6*time.Hour + 30*time.Minute)
	p, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Decision{}
	for _, decision := range p.Decisions {
		by[decision.JobID] = decision
	}
	if !by["parent"].Scheduled || !by["child"].Scheduled || by["parent"].Finish.After(by["child"].Start) {
		t.Fatalf("cadence placement did not leave downstream execution time: %+v", p.Decisions)
	}
	if by["child"].Status == "INFEASIBLE" {
		t.Fatalf("child was incorrectly reported as proven infeasible: %+v", by["child"])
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

func TestCadenceEDFSpreadsRecurringCompletionsAcrossPolicyIntervals(t *testing.T) {
	s := fixture()
	s.Horizon = 24 * time.Hour
	s.Jobs = []Job{}
	previous := testBase.Add(-time.Hour)
	for occurrence := 1; occurrence <= 3; occurrence++ {
		id := fmt.Sprintf("daily/%02d", occurrence)
		j := Job{ID: id, ObligationID: "daily", Occurrence: occurrence, PreviousCompletionAt: previous,
			MaxCompletionInterval: 8 * time.Hour, ClusterID: "c1", ExecutionHostID: "host", Stanza: "main",
			RepositoryID: "repo", Type: Incremental, Required: true, Release: testBase,
			Deadline: previous.Add(8 * time.Hour), Duration: time.Hour,
			Requirements: []Requirement{{"fleet", 1}, {"repo", 1}, {"host", 1}}}
		if occurrence > 1 {
			j.PreviousCompletionAt = time.Time{}
			j.Dependencies = []string{fmt.Sprintf("daily/%02d", occurrence-1)}
		}
		s.Jobs = append(s.Jobs, j)
		previous = j.Deadline
	}
	baseline, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	if got := countCode(Validate(s, baseline), "projected_policy_interval"); got == 0 {
		t.Fatal("earliest-fit EDF should reproduce the horizon coverage gap")
	}
	plan, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	if got := countCode(Validate(s, plan), "projected_policy_interval"); got != 0 {
		t.Fatalf("cadence EDF has projected interval findings: %+v", plan.Validation)
	}
	for _, decision := range plan.Decisions {
		if !decision.Finish.Equal(decision.Deadline) {
			t.Fatalf("job %s did not meet its cadence target: %+v", decision.JobID, decision)
		}
	}
}

func TestCadenceEDFPlacesBeforeExternalReservationAndExplainsShift(t *testing.T) {
	s := fixture()
	s.Jobs = s.Jobs[:1]
	s.Horizon = 4 * time.Hour
	j := &s.Jobs[0]
	j.ObligationID, j.Occurrence = "daily", 1
	j.PreviousCompletionAt = testBase
	j.MaxCompletionInterval = 4 * time.Hour
	j.Release = testBase
	j.Deadline = testBase.Add(4 * time.Hour)
	j.Duration = time.Hour
	s.Reservations = []Reservation{{ID: "maintenance", Start: testBase.Add(2 * time.Hour), End: testBase.Add(4 * time.Hour), Requirements: []Requirement{{"repo", 1}}}}
	plan, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	decision := plan.Decisions[0]
	if !decision.Scheduled || decision.Finish.After(s.Reservations[0].Start) {
		t.Fatalf("cadence placement did not move before the reservation: %+v", decision)
	}
	if !strings.Contains(strings.Join(decision.Reasons, ";"), "resource capacity reached: repo") {
		t.Fatalf("placement did not explain the limiting resource: %+v", decision.Reasons)
	}
	if got := Validate(s, plan); len(got) != 0 {
		t.Fatalf("validator rejected shifted cadence placement: %+v", got)
	}
}

func TestCadenceEDFRepairsDocumented196Job49FindingShape(t *testing.T) {
	s := Scenario{Name: "phase6a-49-policy-obligations", GeneratedAt: testBase, Horizon: 96 * time.Hour,
		Resources: []Resource{{ID: "fleet", Kind: "fleet", Capacity: 49}}}
	// One execution host and repository per obligation isolate cadence effects.
	for obligation := 0; obligation < 49; obligation++ {
		host, repo := fmt.Sprintf("host-%02d", obligation), fmt.Sprintf("repo-%02d", obligation)
		s.Resources = append(s.Resources, Resource{ID: host, Kind: "execution_host", Capacity: 1}, Resource{ID: repo, Kind: "repository", Capacity: 1})
		previous := testBase.Add(-23 * time.Hour)
		for occurrence := 1; occurrence <= 4; occurrence++ {
			id := fmt.Sprintf("target-%02d/daily/%02d", obligation, occurrence)
			j := Job{ID: id, ObligationID: fmt.Sprintf("target-%02d/daily", obligation), Occurrence: occurrence,
				PreviousCompletionAt: previous, MaxCompletionInterval: 24 * time.Hour, ClusterID: fmt.Sprintf("cluster-%02d", obligation),
				ExecutionHostID: host, Stanza: "main", RepositoryID: repo, Type: Incremental, Required: true,
				Release: testBase, Deadline: previous.Add(24 * time.Hour), Duration: 30 * time.Minute,
				Requirements: []Requirement{{"fleet", 1}, {host, 1}, {repo, 1}}}
			if occurrence > 1 {
				j.PreviousCompletionAt = time.Time{}
				j.Dependencies = []string{fmt.Sprintf("target-%02d/daily/%02d", obligation, occurrence-1)}
			}
			s.Jobs = append(s.Jobs, j)
			previous = j.Deadline
		}
	}
	if len(s.Jobs) != 196 {
		t.Fatalf("fixture has %d jobs, want 196", len(s.Jobs))
	}
	baseline, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	baselineMetrics := Measure(s, baseline, nil)
	baselineUncovered, baselineAge := phase6APolicyGaps(s, baseline)
	t.Logf("alpha.2-shaped EDF baseline: jobs=%d scheduled=%d policy_interval_findings=%d total_uncovered=%s maximum_age=%s deadline_violations=%d capacity_violations=%d", len(s.Jobs), baselineMetrics.Scheduled, countCode(Validate(s, baseline), "projected_policy_interval"), baselineUncovered, baselineAge, baselineMetrics.DeadlineViolations, baselineMetrics.ResourceViolations)
	if baselineMetrics.Scheduled != 196 || baselineMetrics.DeadlineViolations != 0 || baselineMetrics.ResourceViolations != 0 {
		t.Fatalf("baseline aggregate differs from reported scenario: %+v", baselineMetrics)
	}
	if got := countCode(Validate(s, baseline), "projected_policy_interval"); got != 49 {
		t.Fatalf("baseline produced %d cadence findings, want 49", got)
	}
	plan, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	metrics := Measure(s, plan, nil)
	uncovered, maxAge := phase6APolicyGaps(s, plan)
	t.Logf("cadence-edf result: jobs=%d scheduled=%d policy_interval_findings=%d total_uncovered=%s maximum_age=%s deadline_violations=%d capacity_violations=%d", len(s.Jobs), metrics.Scheduled, countCode(Validate(s, plan), "projected_policy_interval"), uncovered, maxAge, metrics.DeadlineViolations, metrics.ResourceViolations)
	if metrics.Scheduled != 196 || metrics.DeadlineViolations != 0 || metrics.ResourceViolations != 0 {
		t.Fatalf("cadence plan violates baseline hard metrics: %+v", metrics)
	}
	if got := countCode(Validate(s, plan), "projected_policy_interval"); got != 0 {
		t.Fatalf("cadence plan has %d projected interval findings", got)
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

func TestExactDeadlineFinishIsOnTimeAcrossPlannerValidatorAndMetrics(t *testing.T) {
	s := fixture()
	s.Horizon = time.Hour
	j := s.Jobs[0]
	j.Release = testBase
	j.Duration = time.Hour
	j.Deadline = testBase.Add(time.Hour)
	s.Jobs = []Job{j}
	p, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	d := p.Decisions[0]
	if d.Status != "SCHEDULED" || !d.Finish.Equal(d.Deadline) {
		t.Fatalf("exact-deadline completion classified incorrectly: %+v", d)
	}
	if got := Validate(s, p); hasCode(got, "deadline_violation") {
		t.Fatalf("validator rejected exact-deadline completion: %+v", got)
	}
	if got := Measure(s, p, nil); got.DeadlineViolations != 0 {
		t.Fatalf("metrics counted exact-deadline completion as late: %+v", got)
	}
}

func TestReservedDurationControlsResourcesAndDependencyRelease(t *testing.T) {
	s := fixture()
	s.Horizon = 5 * time.Hour
	parent := s.Jobs[0]
	parent.ID = "reserved-parent"
	parent.Duration = time.Hour
	parent.ReservedDuration = 90 * time.Minute
	parent.Deadline = testBase.Add(2 * time.Hour)
	child := parent
	child.ID = "reserved-child"
	child.Dependencies = []string{parent.ID}
	child.ReservedDuration = 0
	child.CompletionSafetyMargin = 0
	child.Deadline = testBase.Add(4 * time.Hour)
	s.Jobs = []Job{parent, child}
	p, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[string]Decision{}
	for _, d := range p.Decisions {
		decisions[d.JobID] = d
	}
	if !decisions[parent.ID].Finish.Equal(decisions[parent.ID].Start.Add(90 * time.Minute)) {
		t.Fatalf("reserved duration not applied: %+v", decisions[parent.ID])
	}
	if !decisions[child.ID].Start.Equal(decisions[parent.ID].Finish) {
		t.Fatalf("dependency did not use reserved completion: %+v", decisions)
	}
	if decisions[parent.ID].EstimatedDuration != time.Hour || decisions[parent.ID].ReservedDuration != 90*time.Minute {
		t.Fatalf("estimate and reservation were conflated: %+v", decisions[parent.ID])
	}
}

func TestConfiguredFixedSafetyMarginsAreReservedWithoutChangingExpectedDuration(t *testing.T) {
	for _, percent := range []int{0, 10, 25, 50} {
		t.Run(fmt.Sprintf("margin_%d_percent", percent), func(t *testing.T) {
			s := fixture()
			s.Jobs = s.Jobs[:1]
			s.Horizon = 8 * time.Hour
			s.Jobs[0].Duration = time.Hour
			s.Jobs[0].CompletionSafetyMargin = time.Duration(percent) * time.Minute * 60 / 100
			s.Jobs[0].ReservedDuration = s.Jobs[0].Duration + s.Jobs[0].CompletionSafetyMargin
			s.Jobs[0].Deadline = testBase.Add(4 * time.Hour)
			plan, err := Schedule(s, BufferedCadenceEDF)
			if err != nil {
				t.Fatal(err)
			}
			decision := plan.Decisions[0]
			want := time.Hour + s.Jobs[0].CompletionSafetyMargin
			if decision.EstimatedDuration != time.Hour || decision.ReservedDuration != want || decision.Finish.Sub(decision.Start) != want {
				t.Fatalf("expected estimate/reserve separation for %d%%: %+v", percent, decision)
			}
		})
	}
}

func TestLocalRepairMovesWholePolicyChainLaterDeterministically(t *testing.T) {
	s := fixture()
	s.Horizon = 16 * time.Hour
	first := s.Jobs[0]
	first.ID, first.ObligationID, first.Occurrence = "repair/1", "repair", 1
	first.PreviousCompletionAt = testBase
	first.MaxCompletionInterval = 8 * time.Hour
	first.Deadline = testBase.Add(8 * time.Hour)
	second := first
	second.ID, second.Occurrence = "repair/2", 2
	second.PreviousCompletionAt = time.Time{}
	second.Dependencies = []string{first.ID}
	second.Deadline = testBase.Add(16 * time.Hour)
	s.Jobs = []Job{first, second}
	baseline, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Schedule(s, LocalRepair)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Schedule(s, LocalRepair)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("local repair produced nondeterministic output")
	}
	baseByID, repairedByID := map[string]Decision{}, map[string]Decision{}
	for _, d := range baseline.Decisions {
		baseByID[d.JobID] = d
	}
	for _, d := range a.Decisions {
		repairedByID[d.JobID] = d
	}
	if !repairedByID[first.ID].Finish.After(baseByID[first.ID].Finish) || !repairedByID[second.ID].Finish.After(baseByID[second.ID].Finish) {
		t.Fatalf("local repair did not move the policy chain later: baseline=%+v repaired=%+v", baseline.Decisions, a.Decisions)
	}
	if got := Validate(s, a); len(got) != 0 {
		t.Fatalf("local repair broke hard constraints or policy coverage: %+v", got)
	}
}

func TestBackwardCadenceLeavesDownstreamDependencyTime(t *testing.T) {
	s := fixture()
	s.Horizon = 8 * time.Hour
	first := s.Jobs[0]
	first.ID, first.ObligationID, first.Occurrence = "chain/1", "chain", 1
	first.PreviousCompletionAt = testBase
	first.MaxCompletionInterval = 8 * time.Hour
	first.Deadline = testBase.Add(8 * time.Hour)
	first.Duration = time.Hour
	second := first
	second.ID, second.Occurrence = "chain/2", 2
	second.PreviousCompletionAt = time.Time{}
	second.Dependencies = []string{first.ID}
	second.Deadline = testBase.Add(8 * time.Hour)
	s.Jobs = []Job{first, second}
	p, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	d := map[string]Decision{}
	for _, x := range p.Decisions {
		d[x.JobID] = x
	}
	if !d[first.ID].Scheduled || !d[second.ID].Scheduled || d[first.ID].Finish.After(d[second.ID].Start) {
		t.Fatalf("downstream job did not retain its required execution time: %+v", p.Decisions)
	}
	if d[second.ID].Finish.After(second.Deadline) {
		t.Fatalf("downstream deadline was missed: %+v", p.Decisions)
	}
}

func TestBackwardPlacementRespectsHorizonBoundary(t *testing.T) {
	s := fixture()
	s.Horizon = time.Hour
	j := s.Jobs[0]
	j.Release = testBase
	j.Deadline = testBase.Add(8 * time.Hour)
	j.Duration = time.Hour
	s.Jobs = []Job{j}
	p, err := Schedule(s, DependencyBackward)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Decisions[0].Scheduled || !p.Decisions[0].Finish.Equal(horizonEnd(s)) {
		t.Fatalf("exact horizon-boundary placement should be feasible: %+v", p.Decisions[0])
	}
	j.Duration++
	s.Jobs[0] = j
	p, err = Schedule(s, DependencyBackward)
	if err != nil {
		t.Fatal(err)
	}
	if p.Decisions[0].Scheduled || hasCode(Validate(s, p), "horizon_violation") {
		t.Fatalf("backward placement crossed the planning horizon: %+v %+v", p.Decisions[0], p.Validation)
	}
}

func TestGreedyDependencyBlockIsNotProvenInfeasible(t *testing.T) {
	s := fixture()
	s.Horizon = 4 * time.Hour
	parent := s.Jobs[0]
	parent.ID = "parent"
	parent.Release = testBase
	parent.Deadline = testBase.Add(4 * time.Hour)
	parent.Duration = time.Hour
	child := parent
	child.ID = "child"
	child.Dependencies = []string{parent.ID}
	child.Release = testBase
	child.Deadline = testBase.Add(time.Hour)
	child.Duration = time.Hour
	s.Jobs = []Job{parent, child}
	p, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range p.Decisions {
		if d.JobID == child.ID && d.Status == "INFEASIBLE" {
			t.Fatalf("heuristic predecessor placement was reported as a proof: %+v", d)
		}
	}
}

func TestOverdueCatchUpPlacementPreservesFuturePolicyWindow(t *testing.T) {
	s := fixture()
	s.Horizon = 48 * time.Hour
	first := s.Jobs[0]
	first.ID, first.ObligationID, first.Occurrence = "daily/catchup", "daily", 1
	first.CatchUp = true
	first.PreviousCompletionAt = testBase.Add(-48 * time.Hour)
	first.MaxCompletionInterval = 24 * time.Hour
	first.Release = testBase
	first.Deadline = testBase.Add(-24 * time.Hour)
	first.Duration = time.Hour
	second := first
	second.ID, second.Occurrence = "daily/next", 2
	second.CatchUp = false
	second.PreviousCompletionAt = time.Time{}
	second.Dependencies = []string{first.ID}
	second.Deadline = testBase.Add(24 * time.Hour)
	s.Jobs = []Job{first, second}
	p, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[string]Decision{}
	for _, d := range p.Decisions {
		decisions[d.JobID] = d
	}
	if !decisions[first.ID].Scheduled || !decisions[second.ID].Scheduled || decisions[second.ID].Finish.After(second.Deadline) {
		t.Fatalf("catch-up recovery unnecessarily blocked future coverage: %+v", p.Decisions)
	}
	if !strings.Contains(strings.Join(decisions[first.ID].Reasons, ";"), "safe catch-up placement") {
		t.Fatalf("catch-up recommendation does not explain its recovery placement: %+v", decisions[first.ID])
	}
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

func countCode(v []Violation, c string) int {
	n := 0
	for _, x := range v {
		if x.Code == c {
			n++
		}
	}
	return n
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

// An early job placed near its target must not take the only gap that is long
// enough for a later job: EDF runs both, so flexible-target has to as well.
func TestFlexibleTargetSchedulesEveryJobThatEDFSchedules(t *testing.T) {
	base := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	hour := func(n int) time.Time { return base.Add(time.Duration(n) * time.Hour) }
	job := func(id string, previous, deadline, duration int) Job {
		return Job{ID: id + "/01", ObligationID: id, Occurrence: 1, ClusterID: id, ExecutionHostID: "host", Stanza: "main", RepositoryID: "repo", Type: Full,
			Required: true, Priority: 50, Release: base, PreviousCompletionAt: hour(previous), MaxCompletionInterval: time.Duration(deadline-previous) * time.Hour,
			Deadline: hour(deadline), Duration: time.Duration(duration) * time.Hour, Requirements: []Requirement{{ResourceID: "host", Units: 1}}}
	}
	s := Scenario{Name: "fragmented", GeneratedAt: base, Horizon: 10 * time.Hour, Resources: []Resource{{ID: "host", Kind: "host", Capacity: 1}},
		Jobs: []Job{job("short", -1, 9, 2), job("long", 0, 10, 6)}}
	for _, algorithm := range []Algorithm{EDF, FlexibleTarget} {
		plan, err := Schedule(s, algorithm)
		if err != nil {
			t.Fatal(err)
		}
		if got := scheduledCount(plan); got != 2 {
			t.Errorf("%s scheduled %d of 2 jobs: %+v", algorithm, got, plan.Decisions)
		}
		if countCode(plan.Validation, "resource_capacity") != 0 {
			t.Errorf("%s exceeds capacity: %+v", algorithm, plan.Validation)
		}
	}
}

func TestFlexibleTargetKeepsHardConstraintsAndEveryEDFJob(t *testing.T) {
	for seed := int64(20261216); seed < 20261226; seed++ {
		for name, s := range map[string]Scenario{"recurring": phase6BPolicyScenario(50, seed), "heterogeneous": phase6BHeterogeneousScenario(50, seed)} {
			edf, err := Schedule(s, EDF)
			if err != nil {
				t.Fatal(err)
			}
			flexible, err := Schedule(s, FlexibleTarget)
			if err != nil {
				t.Fatal(err)
			}
			if violations := independentNominalHardChecks(s, flexible); len(violations) != 0 {
				t.Fatalf("%s seed=%d: hard-constraint violations: %v", name, seed, violations)
			}
			finishes := map[string]time.Time{}
			for _, d := range flexible.Decisions {
				finishes[d.JobID] = d.Finish
			}
			jobs := map[string]Job{}
			for _, job := range s.Jobs {
				jobs[job.ID] = job
			}
			for i, d := range flexible.Decisions {
				if d.Scheduled != edf.Decisions[i].Scheduled {
					t.Fatalf("%s seed=%d job=%s: scheduled=%t, EDF %t", name, seed, d.JobID, d.Scheduled, edf.Decisions[i].Scheduled)
				}
				if !d.Scheduled {
					continue
				}
				release := jobs[d.JobID].Release
				for _, dependency := range jobs[d.JobID].Dependencies {
					release = maxTime(release, finishes[dependency])
				}
				if !d.Release.Equal(release) || d.Slack != d.Deadline.Sub(d.Finish) {
					t.Fatalf("%s seed=%d job=%s: release or slack does not match the final placement: %+v", name, seed, d.JobID, d)
				}
			}
		}
	}
}
