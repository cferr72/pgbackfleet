package simulation

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"pgbackfleet/internal/scheduler"
)

func TestDispatchContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := DispatchContext(ctx, dispatchFixture(), scheduler.Plan{}, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled dispatch returned %v", err)
	}
}

func dispatchFixture() scheduler.Scenario {
	t := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	req := []scheduler.Requirement{{ResourceID: "fleet", Units: 1}, {ResourceID: "repo", Units: 1}}
	return scheduler.Scenario{Name: "dispatch-test", GeneratedAt: t, Horizon: 12 * time.Hour, Resources: []scheduler.Resource{{ID: "fleet", Kind: "fleet", Capacity: 1}, {ID: "repo", Kind: "repository", Capacity: 1}}, Jobs: []scheduler.Job{{ID: "a", ClusterID: "c1", ExecutionHostID: "h1", Stanza: "s", RepositoryID: "repo", Type: scheduler.Full, Required: true, Release: t, Deadline: t.Add(8 * time.Hour), Duration: time.Hour, Requirements: req}, {ID: "b", ClusterID: "c2", ExecutionHostID: "h2", Stanza: "s", RepositoryID: "repo", Type: scheduler.Full, Required: true, Release: t, Deadline: t.Add(8 * time.Hour), Duration: time.Hour, Requirements: req}}}
}
func TestActualRuntimeRetainsAtomicResources(t *testing.T) {
	s := dispatchFixture()
	p, e := scheduler.Schedule(s, scheduler.EDF)
	if e != nil {
		t.Fatal(e)
	}
	r, e := Dispatch(s, p, Options{Actual: map[string]time.Duration{"a": 3 * time.Hour, "b": time.Hour}})
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Executions) != 2 {
		t.Fatalf("executions=%d", len(r.Executions))
	}
	var a, b Execution
	for _, x := range r.Executions {
		if x.JobID == "a" {
			a = x
		} else {
			b = x
		}
	}
	if b.Start.Before(a.Finish) {
		t.Fatalf("resource released before actual completion: a=%+v b=%+v", a, b)
	}
	if len(r.Validation) > 0 {
		t.Fatalf("validator: %+v", r.Validation)
	}
}

func TestCompletionExactlyAtDeadlineIsOnTimeInRuntimeSimulation(t *testing.T) {
	s := dispatchFixture()
	s.Jobs = s.Jobs[:1]
	s.Horizon = time.Hour
	s.Jobs[0].Duration = time.Hour
	s.Jobs[0].Deadline = s.GeneratedAt.Add(time.Hour)
	p, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Dispatch(s, p, Options{Actual: map[string]time.Duration{"a": time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Missed != 0 || len(result.Executions) != 1 || !result.Executions[0].Finish.Equal(s.Jobs[0].Deadline) {
		t.Fatalf("exact-deadline completion was not admitted as on time: %+v", result)
	}
	for _, violation := range result.Validation {
		if violation.Code == "deadline_violation" {
			t.Fatalf("runtime validator rejected exact-deadline completion: %+v", violation)
		}
	}
}

func TestRuntimeAdmissionPreventsOverrunConflictsWithoutHidingDeadlineImpact(t *testing.T) {
	s := dispatchFixture()
	p, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]time.Duration{"a": 3 * time.Hour, "b": 3 * time.Hour}
	static := scheduler.Plan{Algorithm: p.Algorithm, GeneratedAt: p.GeneratedAt, HorizonEnd: p.HorizonEnd}
	for _, d := range p.Decisions {
		if d.Scheduled {
			d.Finish = d.Start.Add(actual[d.JobID])
		}
		static.Decisions = append(static.Decisions, d)
	}
	staticMetrics := scheduler.Measure(s, static, actual)
	if staticMetrics.ResourceViolations == 0 {
		t.Fatal("static schedule should expose the overrun resource overlap")
	}
	runtime, err := Dispatch(s, p, Options{Actual: actual})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Missed != 0 {
		t.Fatalf("admission unexpectedly discarded jobs: %+v", runtime)
	}
	if len(runtime.Validation) != 0 {
		t.Fatalf("runtime admission allowed resource overcommit: %+v", runtime.Validation)
	}
	var priorFinish time.Time
	for _, execution := range runtime.Executions {
		if execution.Start.Before(priorFinish) {
			t.Fatalf("runtime admission overlapped execution: %+v", runtime.Executions)
		}
		priorFinish = execution.Finish
	}
	if priorFinish.After(s.Jobs[0].Deadline) {
		t.Fatalf("runtime delay impact was not reflected in completion: %+v", runtime.Executions)
	}
}
func TestFailureRetryAfterTermination(t *testing.T) {
	s := dispatchFixture()
	s.Jobs = s.Jobs[:1]
	p, e := scheduler.Schedule(s, scheduler.EDF)
	if e != nil {
		t.Fatal(e)
	}
	r, e := Dispatch(s, p, Options{FailureAttempts: map[string]int{"a": 1}, RetryDelay: 10 * time.Minute})
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Executions) != 2 || r.Executions[1].Start.Before(r.Executions[0].Finish.Add(10*time.Minute)) {
		t.Fatalf("retry timing: %+v", r.Executions)
	}
}

func TestExternalLoadAndInfrastructureOutageAreDistinct(t *testing.T) {
	s := dispatchFixture()
	s.Jobs = s.Jobs[:1]
	p, _ := scheduler.Schedule(s, scheduler.EDF)
	req := []scheduler.Requirement{{ResourceID: "fleet", Units: 1}, {ResourceID: "repo", Units: 1}}
	r, e := Dispatch(s, p, Options{Actual: map[string]time.Duration{"a": 3 * time.Hour}, External: []ExternalEvent{{ID: "manual", Arrival: time.Hour, Duration: 3 * time.Hour, Requirements: req}}})
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, v := range r.Validation {
		if v.Code == "external_resource_oversubscription" {
			found = true
		}
	}
	if !found {
		t.Fatalf("external conflict not distinguished: %+v", r.Validation)
	}
	outage := Options{Actual: map[string]time.Duration{"a": 3 * time.Hour}, Outages: []ResourceOutage{{ResourceID: "fleet", Start: s.GeneratedAt.Add(time.Hour), End: s.GeneratedAt.Add(2 * time.Hour)}}}
	r, e = Dispatch(s, p, outage)
	if e != nil {
		t.Fatal(e)
	}
	found = false
	for _, v := range r.Validation {
		if v.Code == "infrastructure_capacity_reduction" {
			found = true
		}
	}
	if !found {
		t.Fatalf("infrastructure reduction not distinguished: %+v", r.Validation)
	}
	if r.Executions[0].Finish.Sub(r.Executions[0].Start) != 3*time.Hour {
		t.Fatal("outage terminated the running job")
	}
}
func TestIndependentValidatorDetectsPrematureRelease(t *testing.T) {
	s := dispatchFixture()
	s.Jobs = s.Jobs[:1]
	p, _ := scheduler.Schedule(s, scheduler.EDF)
	r, e := Dispatch(s, p, Options{})
	if e != nil {
		t.Fatal(e)
	}
	r.Executions[0].Finish = r.Executions[0].Start.Add(time.Minute)
	v := ValidateExecutions(s, r.Executions, r.Events)
	found := false
	for _, x := range v {
		if x.Code == "premature_resource_release" {
			found = true
		}
	}
	if !found {
		t.Fatalf("premature release not reported: %+v", v)
	}
}

func TestRuntimeAdmissionConfirmsCompletionAfterPlanningHorizon(t *testing.T) {
	s := dispatchFixture()
	s.Horizon = 2 * time.Hour
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Release = s.GeneratedAt
	s.Jobs[0].Deadline = s.GeneratedAt.Add(time.Hour)
	s.Jobs[0].Duration = time.Hour
	p, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Dispatch(s, p, Options{Actual: map[string]time.Duration{s.Jobs[0].ID: 3 * time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Executions) != 1 || !r.Executions[0].Finish.Equal(s.GeneratedAt.Add(3*time.Hour)) {
		t.Fatalf("runtime simulation truncated a running job at the planning horizon: %+v", r.Executions)
	}
	if len(r.Validation) != 1 || r.Validation[0].Code != "deadline_violation" {
		t.Fatalf("expected only the realized late-completion finding after confirmed termination: %+v", r.Validation)
	}
}
func TestDeterministicRuntimeSimulation(t *testing.T) {
	s := dispatchFixture()
	p, _ := scheduler.Schedule(s, scheduler.EDF)
	a, e := Dispatch(s, p, Options{Actual: map[string]time.Duration{"a": 90 * time.Minute}})
	if e != nil {
		t.Fatal(e)
	}
	b, e := Dispatch(s, p, Options{Actual: map[string]time.Duration{"a": 90 * time.Minute}})
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Events) != len(b.Events) || len(a.Executions) != len(b.Executions) {
		t.Fatalf("not deterministic: %+v %+v", a, b)
	}
	for i := range a.Executions {
		if !reflect.DeepEqual(a.Executions[i], b.Executions[i]) {
			t.Fatalf("execution differs")
		}
	}
}
func FuzzAtomicAdmission(f *testing.F) {
	f.Add(uint8(1), uint8(1), uint8(3))
	f.Add(uint8(4), uint8(3), uint8(2))
	f.Fuzz(func(t *testing.T, capacity, demanda, demandb uint8) {
		cap := int(capacity%8) + 1
		da := int(demanda%8) + 1
		db := int(demandb%8) + 1
		if da > cap {
			da = cap
		}
		if db > cap {
			db = cap
		}
		base := dispatchFixture()
		base.Resources[0].Capacity = cap
		base.Jobs[0].Requirements[0].Units = da
		base.Jobs[1].Requirements[0].Units = db
		p, e := scheduler.Schedule(base, scheduler.EDF)
		if e != nil {
			return
		}
		r, e := Dispatch(base, p, Options{Actual: map[string]time.Duration{"a": 2 * time.Hour, "b": 2 * time.Hour}})
		if e != nil {
			t.Fatalf("admission invariant failed: %v %+v", e, r.Validation)
		}
		if len(r.Validation) > 0 {
			t.Fatalf("violations: %+v", r.Validation)
		}
	})
}
