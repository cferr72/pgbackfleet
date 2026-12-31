package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/scheduler"
)

// A plan for a real fleet has thousands of jobs, and the screens that show it
// are drawn again after every key press.
func TestSchedulerDecisionsStayFastOnALargePlan(t *testing.T) {
	const jobs = 20000
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Report = liveReport(d, "live-1", metadata.Value, backup)
	m := NewDatasetModel(d)
	row, ok := m.selectedRow()
	if !ok {
		t.Fatal("fixture has no selected row")
	}
	result := StrategyResult{Name: "EDF"}
	want := []string{}
	for i := 0; i < jobs; i++ {
		id, cluster := fmt.Sprintf("job-%05d", i), "other"
		if i%1000 == 7 {
			cluster = row.Cluster
			want = append(want, id)
		}
		result.Jobs = append(result.Jobs, scheduler.Job{ID: id, ClusterID: cluster})
		result.Plan.Decisions = append(result.Plan.Decisions, scheduler.Decision{JobID: id, Scheduled: true, Start: now.Add(time.Duration(i) * time.Minute)})
	}
	m.Schedule = &ScheduleSnapshot{Horizon: horizonDuration(m.Horizon), InputFingerprint: inputFingerprint(d), Generation: m.Generation, Results: []StrategyResult{result}}

	started := time.Now()
	got := schedulerDecisions(m)
	elapsed := time.Since(started)

	ids := []string{}
	for _, decision := range got {
		ids = append(ids, decision.JobID)
	}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("decisions of the selected cluster = %v, want %v", ids, want)
	}
	// Linear work takes a few milliseconds; a job lookup per decision takes seconds.
	if elapsed > 500*time.Millisecond {
		t.Fatalf("selecting the decisions of one cluster among %d jobs took %s", jobs, elapsed)
	}
}

func openTestHistory(t *testing.T) *history.Store {
	t.Helper()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func integrityDiagnostics(rows []Diagnostic) []Diagnostic {
	out := []Diagnostic{}
	for _, row := range rows {
		if row.Source == "history" && row.Code == "integrity" {
			out = append(out, row)
		}
	}
	return out
}

func TestDamagedHistoryIsReportedInDiagnostics(t *testing.T) {
	store := openTestHistory(t)
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	d.Store = store
	d.HistoryIssues = historyIssues(context.Background(), store)
	if rows := integrityDiagnostics(collectDiagnostics(d, nil)); len(rows) != 0 {
		t.Fatalf("healthy history reported as damaged: %+v", rows)
	}
	// SQLite reports damage in the result rows of the check, not as an error.
	store.DB.SetMaxOpenConns(1)
	for _, statement := range []string{
		`CREATE TABLE damaged(a)`,
		`INSERT INTO damaged VALUES (NULL)`,
		`PRAGMA writable_schema=ON`,
		`UPDATE sqlite_schema SET sql='CREATE TABLE damaged(a NOT NULL)' WHERE name='damaged'`,
		`PRAGMA writable_schema=RESET`,
	} {
		if _, err := store.DB.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	d.HistoryIssues = historyIssues(context.Background(), store)
	rows := integrityDiagnostics(collectDiagnostics(d, nil))
	if len(rows) != 1 || rows[0].Severity != "ERROR" || !strings.Contains(rows[0].Message, "damaged.a") {
		t.Fatalf("damaged history diagnostics = %+v, want one ERROR that names damaged.a", rows)
	}
}

// Update runs on the event loop: a check that reads the whole database there
// stops the keyboard for seconds on a large history.
func TestLiveRefreshDoesNotReadTheHistoryAgain(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Store = openTestHistory(t)
	d.Diagnostics = collectDiagnostics(d, nil)
	m := NewDatasetModel(d)
	m.LiveEnabled, m.Refreshing, m.RefreshID = true, true, 9
	if err := d.Store.Close(); err != nil { // any further query now fails
		t.Fatal(err)
	}
	next, _ := m.Update(liveRefreshResultMsg{id: 9, report: liveReport(d, "live-1", metadata.Value, backup)})
	if rows := integrityDiagnostics(next.(Model).Diagnostics); len(rows) != 0 {
		t.Fatalf("the refresh queried the history database: %+v", rows)
	}
}

// One drawing compares the plan with its input once, and the next drawing
// compares again: a plan for older input must not stay on the screen.
func TestDrawingKeepsNoAnswerAboutTheScheduleInput(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Report = liveReport(d, "live-1", metadata.Value, backup)
	m := NewDatasetModel(d)
	snapshot, err := Calculate(context.Background(), d, horizonDuration(m.Horizon))
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Generation = m.Generation
	m.Schedule = &snapshot
	m.UpdateKey("3")
	if view := m.View(); strings.Contains(view, "strategy pending") {
		t.Fatalf("current plan is not shown:\n%s", view)
	}
	d.Now = d.Now.Add(time.Minute)
	if view := m.View(); !strings.Contains(view, "strategy pending") {
		t.Fatalf("plan for older input is still shown:\n%s", view)
	}
}

func BenchmarkSchedulerViewOnALargeHistory(b *testing.B) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Report = liveReport(d, "live-1", metadata.Value, backup)
	m := NewDatasetModel(d)
	snapshot, err := Calculate(context.Background(), d, horizonDuration(m.Horizon))
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 2000; i++ {
		record := d.Records[0]
		record.BackupID = fmt.Sprintf("backup-%04d", i)
		d.Records = append(d.Records, record)
	}
	snapshot.Generation, snapshot.InputFingerprint = m.Generation, inputFingerprint(d)
	m.Schedule = &snapshot
	m.UpdateKey("3")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}
