package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
)

func TestSchedulerOverviewTreatsExactDeadlineAsOnTime(t *testing.T) {
	deadline := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	d := scheduler.Decision{Scheduled: true, Finish: deadline, Status: "SCHEDULED"}
	if decisionMissesDeadline(d, deadline) {
		t.Fatal("TUI marked an exact-deadline completion late")
	}
	d.Finish = deadline.Add(time.Nanosecond)
	if !decisionMissesDeadline(d, deadline) {
		t.Fatal("TUI did not mark a completion after the deadline late")
	}
}

func TestFleetCanNavigateAndRenderAll750Rows(t *testing.T) {
	m := New(DemoRows(750))
	m.Color = false
	m.Height = 24
	for i := 0; i < 749; i++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
	}
	if m.Cursor != 749 {
		t.Fatalf("cursor=%d, want 749", m.Cursor)
	}
	view := m.View()
	selected := m.Visible()[m.Cursor]
	want := fmt.Sprintf("› %-8.8s %-13.13s", selected.Host, selected.Cluster)
	if !strings.Contains(view, want) {
		t.Fatalf("selected off-screen row not rendered: %q", want)
	}
	if m.FleetOffset == 0 {
		t.Fatal("viewport did not scroll with selection")
	}
}

func TestSecondaryScreenCursorsAreBoundedAndViewportTracksSelection(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Screen = "Backups"
	m.Height = 24
	backups := selectedBackups(m)
	for i := 0; i < len(backups)+20; i++ {
		m.UpdateKey("down")
	}
	if m.BackupCursor != max(0, len(backups)-1) {
		t.Fatalf("backup cursor=%d rows=%d", m.BackupCursor, len(backups))
	}
	if len(backups) > 6 && m.BackupOffset == 0 {
		t.Fatal("backup viewport did not follow the selected backup")
	}
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	m.Screen = "Scheduler"
	m.Focus = 1 // navigate jobs, not the strategy selector
	m.Schedule = &snap
	jobs := schedulerDecisions(m)
	for i := 0; i < len(jobs)+20; i++ {
		m.UpdateKey("down")
	}
	if m.JobCursor != max(0, len(jobs)-1) {
		t.Fatalf("job cursor=%d rows=%d", m.JobCursor, len(jobs))
	}
	if len(jobs) > 4 && m.JobOffset == 0 {
		t.Fatal("scheduler viewport did not follow selected job")
	}
	m.Screen = "Resources"
	m.Focus = 0 // navigate the resource list
	for i := 0; i < len(snap.Scenario.Resources)+20; i++ {
		m.UpdateKey("down")
	}
	if m.ResourceCursor != len(snap.Scenario.Resources)-1 {
		t.Fatalf("resource cursor=%d resources=%d", m.ResourceCursor, len(snap.Scenario.Resources))
	}
}

func TestRepositoryLatestBackupTimestampIsNotBorrowed(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	tr := d.Report.Targets[0]
	tr.Observations = append([]metadata.Observation(nil), tr.Observations...)
	for i := range tr.Observations {
		stop := d.Now.Add(-time.Duration(i+2) * time.Hour)
		tr.Observations[i].Backups = []metadata.Backup{{Type: "full", Stop: &stop, Error: ptrBool(false)}}
	}
	foreign := d.Now.Add(-time.Hour)
	tr.Assessments = []policy.Assessment{{Metric: "latest_backup_age", RepositoryID: tr.Target.Repositories[1].ID, State: policy.Pass, EvidenceAt: &foreign, Required: "24h"}}
	changed := *d
	changed.Report = d.Report
	changed.Report.Targets = append([]app.TargetReport(nil), d.Report.Targets...)
	changed.Report.Targets[0] = tr
	rows := projectFleet(&changed)
	for _, row := range rows {
		if row.TargetID != tr.Target.ID || row.Repository != tr.Target.Repositories[0].ID {
			continue
		}
		want := formatTime(*tr.Observations[0].Backups[0].Stop)
		if row.Latest != want {
			t.Fatalf("repo %s latest=%q, want its own completion %q", row.Repository, row.Latest, want)
		}
		return
	}
	t.Fatal("repository row was not projected")
}

func ptrBool(v bool) *bool { return &v }

func TestResourcePeakUsesHalfOpenWeightedSweep(t *testing.T) {
	base := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	type use struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}
	xs := []use{
		{"A", base, base.Add(3 * time.Hour), true, 1},
		{"B", base, base.Add(time.Hour), true, 1},
		{"C", base.Add(2 * time.Hour), base.Add(3 * time.Hour), true, 1},
		{"touching", base.Add(3 * time.Hour), base.Add(4 * time.Hour), true, 2},
		{"actual", base, base.Add(4 * time.Hour), false, 3},
	}
	// Anonymous argument shape matches the presentation helper and keeps this
	// test independent of scheduler planner internals.
	input := make([]struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}, len(xs))
	for i, x := range xs {
		input[i] = struct {
			id         string
			start, end time.Time
			planned    bool
			units      int
		}(x)
	}
	if got := peakIntervals(input, true); got != 2 {
		t.Fatalf("planned peak=%d, want 2", got)
	}
	if got := peakIntervals(input, false); got != 3 {
		t.Fatalf("actual peak=%d, want 3", got)
	}
	windows := saturationWindows(input, 2, true)
	if len(windows) != 2 || !windows[0][0].Equal(base) || !windows[0][1].Equal(base.Add(time.Hour)) || !windows[1][0].Equal(base.Add(2*time.Hour)) || !windows[1][1].Equal(base.Add(4*time.Hour)) {
		t.Fatalf("weighted half-open saturation windows=%v", windows)
	}
}

func TestResourceSaturationMatchesIndependentPlanAndExecutionValidators(t *testing.T) {
	base := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	req := []scheduler.Requirement{{ResourceID: "shared", Units: 1}}
	jobs := []scheduler.Job{}
	decisions := []scheduler.Decision{}
	execs := []simulation.Execution{}
	events := []simulation.Event{}
	for i, interval := range [][2]time.Time{{base, base.Add(3 * time.Hour)}, {base, base.Add(time.Hour)}, {base.Add(2 * time.Hour), base.Add(3 * time.Hour)}} {
		id := string(rune('A' + i))
		jobs = append(jobs, scheduler.Job{ID: id, ClusterID: "c", ExecutionHostID: "h", RepositoryID: "r", Type: scheduler.Full, Required: true, Release: base, Deadline: base.Add(4 * time.Hour), Duration: interval[1].Sub(interval[0]), Requirements: req})
		decisions = append(decisions, scheduler.Decision{JobID: id, Scheduled: true, Start: interval[0], Finish: interval[1]})
		execs = append(execs, simulation.Execution{JobID: id, Start: interval[0], Finish: interval[1], Attempt: 1, Requirements: req})
		events = append(events, simulation.Event{At: interval[0], Kind: "started", JobID: id, Attempt: 1}, simulation.Event{At: interval[1], Kind: "completed", JobID: id, Attempt: 1})
	}
	scenario := scheduler.Scenario{GeneratedAt: base, Horizon: 4 * time.Hour, Resources: []scheduler.Resource{{ID: "shared", Capacity: 2}}, Jobs: jobs}
	plan := scheduler.Plan{Decisions: decisions}
	if violations := scheduler.Validate(scenario, plan); len(violations) != 0 {
		t.Fatalf("planner validator rejected intervals: %+v", violations)
	}
	if violations := simulation.ValidateExecutions(scenario, execs, events); len(violations) != 0 {
		t.Fatalf("execution validator rejected intervals: %+v", violations)
	}
	plannedUses := []struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}{}
	actualUses := []struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}{}
	for i, x := range execs {
		plannedUses = append(plannedUses, struct {
			id         string
			start, end time.Time
			planned    bool
			units      int
		}{decisions[i].JobID, decisions[i].Start, decisions[i].Finish, true, 1})
		actualUses = append(actualUses, struct {
			id         string
			start, end time.Time
			planned    bool
			units      int
		}{x.JobID, x.Start, x.Finish, false, 1})
	}
	if peak := peakIntervals(plannedUses, true); peak != 2 {
		t.Fatalf("TUI planned peak=%d, validators allow 2", peak)
	}
	if peak := peakIntervals(actualUses, false); peak != 2 {
		t.Fatalf("TUI actual peak=%d, validators allow 2", peak)
	}
}

func TestScheduleSnapshotsAreBoundToHorizonInputsAndGeneration(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Screen = "Scheduler"
	old, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	old.Generation = 3
	m.Generation = 3
	m.Schedule = &old
	if !scheduleIsCurrent(m) {
		t.Fatal("matching schedule was treated as stale")
	}
	m.Horizon = "7d"
	if scheduleIsCurrent(m) || strings.Contains(m.View(), "Overlapping cron") {
		t.Fatal("old horizon displayed as the current schedule")
	}
	m.Horizon = "24h"
	m.Calculating = true
	m.Generation = 4
	cmd := m.beginSchedule()
	if cmd == nil || m.Schedule != nil {
		t.Fatal("new calculation retained a previous result")
	}
	m.cancelSchedule()
	if m.Schedule != nil {
		t.Fatal("cancellation left an old schedule available as current")
	}
	_ = cmd()
}

func TestRapidHorizonChangesDiscardTheEarlierRequest(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	updated, first := m.Update(tea.KeyMsg{Type: tea.KeyF3})
	m = updated.(Model)
	if first == nil || !m.Calculating {
		t.Fatal("first horizon request did not start")
	}
	firstGeneration := m.Generation
	updated, second := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = updated.(Model)
	if second == nil || m.Horizon != "7d" || m.Generation == firstGeneration || m.Schedule != nil {
		t.Fatal("horizon change did not replace the current request and clear old results")
	}
	oldResult := first()
	updated, _ = m.Update(oldResult)
	m = updated.(Model)
	if m.Schedule != nil || !m.Calculating || !strings.Contains(m.View(), "horizon 7d") {
		t.Fatal("earlier 24h result appeared current after changing to 7d")
	}
	m.cancelSchedule()
	m.tasks.shutdown()
}

func TestExternalReservationsAppearInPlannedAndSimulatedResourceUse(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	reservation := snap.Scenario.Reservations[0]
	resourceID := reservation.Requirements[0].ResourceID
	if len(snap.Results[3].Simulation.Executions) == 0 {
		t.Fatal("simulation contains no execution intervals")
	}
	m := NewDatasetModel(d)
	m.Screen = "Resources"
	m.Schedule = &snap
	m.Height = 200
	for i, r := range snap.Scenario.Resources {
		if r.ID == resourceID {
			m.ResourceCursor = i
			break
		}
	}
	view := m.View()
	if !strings.Contains(view, "reservation:"+reservation.ID+" · planned") || !strings.Contains(view, "reservation:"+reservation.ID+" · simulated") {
		t.Fatalf("external reservation missing from planned or simulated use: %s", view)
	}
}

func TestPendingBubbleTeaCommandDoesNotBlockRegistryShutdown(t *testing.T) {
	r := newTaskRegistry()
	id, _, ok := r.start()
	if !ok {
		t.Fatal("task did not register")
	}
	done := make(chan struct{})
	go func() { r.shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown waited for a command Bubble Tea never started")
	}
	if r.begin(id) {
		t.Fatal("closed task registry started a pending command")
	}
	r.finish(id)
}

func TestExplicitTUILiveRefreshCanBeCancelledAndMarksRetainedDataStale(t *testing.T) {
	now := time.Now().UTC()
	old := metadata.Observation{TargetID: "target", RepositoryID: "repo", ObservedAt: now.Add(-time.Hour)}
	d := &Dataset{Config: config.Config{Fleet: config.Fleet{ID: "fleet"}, Targets: []config.Target{{ID: "target", Repositories: []config.Repository{{ID: "repo"}}}}}, Report: app.Report{Targets: []app.TargetReport{{Target: config.Target{ID: "target", Repositories: []config.Repository{{ID: "repo"}}}, Observations: []metadata.Observation{old}}}}, Now: now}
	m := NewDatasetModel(d)
	m.LiveEnabled = true
	if cmd := m.beginRefresh(); cmd == nil || !m.Refreshing {
		t.Fatal("explicit refresh did not start asynchronously")
	}
	m.cancelRefresh()
	if m.Refreshing || len(d.Report.Targets[0].StaleRepositories) != 1 || m.Rows[0].Freshness == "UNKNOWN" {
		t.Fatalf("cancel did not retain and mark prior observations stale: %+v %+v", m, d.Report.Targets)
	}
	m.tasks.shutdown()
}

func TestHistoryAllAndLocalSearchPreserveFleetSelectionAndEstimates(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Screen = "History"
	m.Cursor = 0
	selected, _ := m.selectedRow()
	m.HistoryAll = true
	all := m.selectedHistory()
	if len(all) <= 0 {
		t.Fatal("all-fleet history is empty")
	}
	m.HistoryAll = false
	scoped := m.selectedHistory()
	if len(all) <= len(scoped) {
		t.Fatalf("HistoryAll did not broaden scope: all=%d selected=%d", len(all), len(scoped))
	}
	m.HistoryAll = true
	before := m.View()
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	if m.Cursor != 0 {
		t.Fatalf("history search moved fleet selection to %d", m.Cursor)
	}
	selectedAfter, ok := m.selectedRow()
	if !ok || selectedAfter.Cluster != selected.Cluster || selectedAfter.Repository != selected.Repository {
		t.Fatalf("history screen-local search changed fleet target: before=%+v after=%+v", selected, selectedAfter)
	}
	after := m.View()
	if !strings.Contains(before, "estimate full") || !strings.Contains(after, "estimate full") {
		t.Fatal("history view lost estimates under screen-local search")
	}
	if strings.Contains(before, "estimate full") && strings.Contains(after, "estimate full") {
		beforeLine, afterLine := lineWith(before, "estimate full"), lineWith(after, "estimate full")
		if beforeLine != afterLine {
			t.Fatalf("presentation filter changed evidence-based estimate:\n%s\n%s", beforeLine, afterLine)
		}
	}
}

func TestHistoryShowsSyntheticOriginAlongsideMetadataQuality(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Screen = "History"
	m.Width = 2000
	view := m.View()
	if !strings.Contains(view, "synthetic=true") || !strings.Contains(view, "observed_metadata") || !strings.Contains(view, "synthetic-demo") {
		t.Fatalf("history provenance did not distinguish synthetic origin from metadata quality: %s", view)
	}
}

func lineWith(s, prefix string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, prefix) {
			return line
		}
	}
	return ""
}

func TestEmptyNonNilBackupSliceAndTerminalControlSanitization(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	tr := d.Report.Targets[0]
	tr.Observations = append([]metadata.Observation(nil), tr.Observations...)
	tr.Observations[0].Backups = make([]metadata.Backup, 0)
	changed := *d
	changed.Report = d.Report
	changed.Report.Targets = append([]app.TargetReport(nil), d.Report.Targets...)
	changed.Report.Targets[0] = tr
	rows := projectFleet(&changed)
	if rows[0].PG != "UNKNOWN" {
		t.Fatalf("empty backup metadata produced PG=%q", rows[0].PG)
	}
	m := New([]FleetRow{{Host: "db\x1b[2J\x07evil", Cluster: "c"}})
	m.Color = false
	if strings.Contains(m.View(), "\x1b") || strings.Contains(m.View(), "\x07") {
		t.Fatal("imported control characters reached terminal output")
	}
}

func TestEmbeddedDemoFixtureWorksFromUnrelatedWorkingDirectory(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err = os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatalf("embedded demo failed outside source tree: %v", err)
	}
	_ = d.Close()
}

func TestSyntheticScenarioUsesDisplayedPolicyIdentityAndBackupDeadlines(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	for _, job := range d.Scenario.Jobs {
		var target config.Target
		for _, candidate := range d.Config.Targets {
			if candidate.ClusterID == job.ClusterID {
				target = candidate
				break
			}
		}
		if target.ID == "" {
			t.Fatalf("scenario job references non-demo cluster %s", job.ClusterID)
		}
		if job.PolicyID != target.Policy {
			t.Fatalf("job %s policy=%q, fleet displays %q", job.ID, job.PolicyID, target.Policy)
		}
		deadlineOffset := d.Scenario.Horizon * 3 / 4
		if d.Scenario.Horizon >= 7*24*time.Hour {
			deadlineOffset = d.Scenario.Horizon * 7 / 8
		}
		if target.Policy == "critical" {
			deadlineOffset = d.Scenario.Horizon / 2
		}
		if !job.Deadline.Equal(d.Now.Add(deadlineOffset)) {
			t.Fatalf("job %s deadline=%s, want explicit synthetic scenario deadline %s", job.ID, job.Deadline, d.Now.Add(deadlineOffset))
		}
	}
}
