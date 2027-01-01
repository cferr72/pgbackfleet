package tui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
)

// The screens ask after every key press whether the plan still fits its input.
func TestInputFingerprintIsReusedUntilTheInputChanges(t *testing.T) {
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	record := d.Records
	d.Records = nil
	for i := range 20000 {
		d.Records = append(d.Records, history.Record{BackupID: fmt.Sprintf("backup-%05d", i)})
	}
	first := inputFingerprint(d)
	started := time.Now()
	for range 200 {
		if inputFingerprint(d) != first {
			t.Fatal("the fingerprint of the same input changed")
		}
	}
	// One full calculation takes tens of milliseconds, 200 take seconds.
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("200 comparisons with unchanged input took %s", elapsed)
	}

	seen := map[string]bool{first: true}
	for _, test := range []struct {
		name   string
		change func()
	}{
		{"time", func() { d.Now = d.Now.Add(time.Minute) }},
		{"added record", func() { d.Records = append(d.Records, history.Record{BackupID: "new"}) }},
		{"replaced record", func() { d.Records = append([]history.Record{{BackupID: "other"}}, d.Records[1:]...) }},
		{"other records", func() { d.Records = record }},
		{"targets", func() { d.Config.Targets = nil }},
	} {
		name := test.name
		test.change()
		got := inputFingerprint(d)
		if seen[got] {
			t.Fatalf("%s: the changed input has an old fingerprint", name)
		}
		seen[got] = true
		if fresh := (&Dataset{Config: d.Config, Records: d.Records, Now: d.Now}); inputFingerprint(fresh) != got {
			t.Fatalf("%s: the fingerprint differs from a new calculation", name)
		}
	}
}

func TestResourcePeaksCoverEveryResourceInOnePass(t *testing.T) {
	at := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	hour := func(n int) time.Time { return at.Add(time.Duration(n) * time.Hour) }
	need := func(id string, units int) []scheduler.Requirement {
		return []scheduler.Requirement{{ResourceID: id, Units: units}}
	}
	result := StrategyResult{
		Jobs: []scheduler.Job{{ID: "a", Requirements: need("san", 1)}, {ID: "b", Requirements: need("san", 2)}, {ID: "c", Requirements: need("host", 1)}, {ID: "d", Requirements: need("host", 5)}},
		Plan: scheduler.Plan{Decisions: []scheduler.Decision{
			{JobID: "a", Scheduled: true, Start: hour(0), Finish: hour(2)},
			{JobID: "b", Scheduled: true, Start: hour(1), Finish: hour(3)},
			{JobID: "c", Scheduled: true, Start: hour(0), Finish: hour(1)},
			{JobID: "d", Scheduled: false, Start: hour(0), Finish: hour(1)},
		}},
		Simulation: simulation.Result{Executions: []simulation.Execution{{JobID: "a", Start: hour(0), Finish: hour(1), Requirements: need("san", 1)}}},
	}
	m := Model{Schedule: &ScheduleSnapshot{Scenario: scheduler.Scenario{Reservations: []scheduler.Reservation{{ID: "r", Start: hour(1), End: hour(2), Requirements: need("san", 4)}}}}}
	peaks := resourcePeaks(m, result)
	want := map[string]resourcePeak{"san": {planned: 7, simulated: 1}, "host": {planned: 1}, "unused": {}}
	for id, peak := range want {
		if peaks[id] != peak {
			t.Errorf("%s: peaks %+v, want %+v", id, peaks[id], peak)
		}
	}
}

// largePlanModel shows the plan of 1,000 targets with 8,000 jobs.
func largePlanModel() Model {
	at := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, _ := liveFleet(at)
	m := NewDatasetModel(d)
	m.Width, m.Height = 160, 45
	var resources []scheduler.Resource
	for i := range 20 {
		resources = append(resources, scheduler.Resource{ID: fmt.Sprintf("resource-%02d", i), Capacity: 4})
	}
	result := StrategyResult{Name: "edf", Algorithm: scheduler.EDF, Simulated: true}
	for i := range 8000 {
		id := fmt.Sprintf("job-%04d", i)
		start := at.Add(time.Duration(i) * 5 * time.Minute)
		need := []scheduler.Requirement{{ResourceID: resources[i%4].ID, Units: 1}, {ResourceID: resources[4+i%16].ID, Units: 1}}
		result.Jobs = append(result.Jobs, scheduler.Job{ID: id, Requirements: need})
		result.Plan.Decisions = append(result.Plan.Decisions, scheduler.Decision{JobID: id, Scheduled: true, Start: start, Finish: start.Add(30 * time.Minute)})
		result.Simulation.Executions = append(result.Simulation.Executions, simulation.Execution{JobID: id, Attempt: 1, Start: start, Finish: start.Add(20 * time.Minute), Requirements: need})
		result.Simulation.Events = append(result.Simulation.Events, simulation.Event{Kind: "completed", JobID: id, Attempt: 1})
	}
	m.Schedule = &ScheduleSnapshot{Horizon: horizonDuration(m.Horizon), InputFingerprint: inputFingerprint(d), Generation: m.Generation, GeneratedAt: at, Scenario: scheduler.Scenario{GeneratedAt: at, Resources: resources}, Results: []StrategyResult{result}}
	return m
}

func BenchmarkResourcesViewOnALargePlan(b *testing.B) {
	m := largePlanModel()
	m.Screen = "Resources"
	for b.Loop() {
		_ = m.View()
	}
}

func TestResourceUseIsReadAgainForAnotherPlan(t *testing.T) {
	m := largePlanModel()
	result := m.Schedule.Results[0]
	use := resourceUseOf(m, result)
	if again := resourceUseOf(m, result); again != use {
		t.Fatal("the use of the same plan was calculated again")
	}
	if want := resourcePeaks(m, result); len(want) != 20 || !reflect.DeepEqual(use.peaks, want) {
		t.Fatalf("peaks %v, want %v", use.peaks, want)
	}
	first := result.Jobs[0].Requirements[0].ResourceID
	other := result
	other.Plan.Decisions = append([]scheduler.Decision(nil), result.Plan.Decisions[1:2]...)
	other.Simulation.Executions = nil
	if peak := resourceUseOf(m, other).peaks[first]; peak != (resourcePeak{}) {
		t.Fatalf("another plan shows the old peak %+v", peak)
	}
	m.Schedule.Scenario.Reservations = []scheduler.Reservation{{ID: "r", Start: m.Schedule.GeneratedAt, End: m.Schedule.GeneratedAt.Add(time.Hour), Requirements: []scheduler.Requirement{{ResourceID: first, Units: 9}}}}
	if peak := resourceUseOf(m, other).peaks[first]; peak.planned != 9 {
		t.Fatalf("a new reservation is not in the peak %+v", peak)
	}
	m.Schedule = &ScheduleSnapshot{Scenario: m.Schedule.Scenario}
	if resourceUseOf(m, result) == use {
		t.Fatal("another snapshot shows the use of the old one")
	}
}

func TestAttemptCountsFollowTheSimulation(t *testing.T) {
	m := largePlanModel()
	result := m.Schedule.Results[0]
	counts := attemptCountsOf(m, result)
	if counts.completed != 8000 || counts.external != 0 || counts.incomplete != 0 {
		t.Fatalf("counts %d/%d/%d, want 8000/0/0", counts.completed, counts.external, counts.incomplete)
	}
	if attemptCountsOf(m, result) != counts {
		t.Fatal("the same simulation was counted again")
	}
	result.Simulation.Events = append([]simulation.Event{{Kind: "completed", JobID: "r", External: true}}, result.Simulation.Events[1:]...)
	result.Simulation.Executions = append([]simulation.Execution{{JobID: "r", External: true}}, result.Simulation.Executions...)
	if counts = attemptCountsOf(m, result); counts.completed != 7999 || counts.external != 1 || counts.incomplete != 1 {
		t.Fatalf("counts %d/%d/%d, want 7999/1/1", counts.completed, counts.external, counts.incomplete)
	}
}
