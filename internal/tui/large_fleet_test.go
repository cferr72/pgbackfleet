package tui

import (
	"fmt"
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
