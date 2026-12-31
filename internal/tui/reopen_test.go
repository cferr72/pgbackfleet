package tui

import (
	"context"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"pgbackfleet/internal/app"
	"pgbackfleet/internal/metadata"
)

func pressKey(t *testing.T, m Model, key string) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return next.(Model), cmd
}

func deliver(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command to run")
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

// Planning a large fleet takes seconds, so a plan that still matches its input
// is shown again instead of being calculated again.
func TestReopeningAPlanScreenKeepsTheCurrentPlan(t *testing.T) {
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	m := NewDatasetModel(d)
	m, cmd := pressKey(t, m, "3")
	m = deliver(t, m, cmd)
	plan := m.Schedule
	if plan == nil {
		t.Fatal("no plan after the first calculation")
	}
	for _, key := range []string{"4", "1", "3"} {
		m, cmd = pressKey(t, m, key)
		if cmd != nil || m.Calculating || m.Schedule != plan {
			t.Fatalf("key %s calculated the current plan again", key)
		}
	}
	m, cmd = pressKey(t, m, "h")
	if cmd == nil || m.Schedule != nil {
		t.Fatal("a new horizon did not start a new calculation")
	}
	m = deliver(t, m, cmd)
	m, _ = pressKey(t, m, "1")
	d.Now = d.Now.Add(time.Minute)
	m, cmd = pressKey(t, m, "3")
	if cmd == nil || !m.Calculating || m.Schedule != nil {
		t.Fatal("a plan for older input was kept")
	}
	m.cancelSchedule()
}

func TestSwitchingBetweenPlanScreensKeepsTheRunningCalculation(t *testing.T) {
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	m := NewDatasetModel(d)
	m, cmd := pressKey(t, m, "3")
	m, second := pressKey(t, m, "4")
	if second != nil || !m.Calculating {
		t.Fatal("moving to Resources restarted the calculation")
	}
	m = deliver(t, m, cmd)
	if m.Schedule == nil || !scheduleIsCurrent(m) {
		t.Fatal("the running calculation was lost")
	}
}

func TestPlanResultKeepsTheDiagnosticsOfTheLastRefresh(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Diagnostics = collectDiagnostics(d, nil)
	m := NewDatasetModel(d)
	m.LiveEnabled, m.Refreshing, m.RefreshID, m.Screen = true, true, 9, "Scheduler"
	report := liveReport(d, "live-1", metadata.Value, backup)
	report.CollectionErrors = []app.CollectionError{{TargetID: d.Config.Targets[0].ID, Message: "host unreachable"}}
	next, _ := m.Update(liveRefreshResultMsg{id: 9, report: report})
	m = next.(Model)
	has := func() bool {
		for _, row := range m.Diagnostics {
			if row.Code == "collection_failed" {
				return true
			}
		}
		return false
	}
	if !has() {
		t.Fatal("the refresh error is not in Diagnostics")
	}
	snapshot, err := Calculate(context.Background(), m.Dataset, horizonDuration(m.Horizon))
	if err != nil {
		t.Fatal(err)
	}
	next, _ = m.Update(scheduleResultMsg{id: m.Generation, snapshot: snapshot})
	m = next.(Model)
	if m.Schedule == nil {
		t.Fatal("plan was not accepted")
	}
	if !has() {
		t.Fatal("the plan result removed the refresh error from Diagnostics")
	}
	m.cancelSchedule()
}

// The integrity check reads the whole database. It must not delay the first
// screen, and Diagnostics must say that its result is not known yet.
func TestHistoryIsCheckedAfterTheFirstScreen(t *testing.T) {
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	d.Store, d.HistoryCheckPending = openTestHistory(t), true
	d.Diagnostics = collectDiagnostics(d, nil)
	m := NewDatasetModel(d)
	codes := func() map[string]bool {
		out := map[string]bool{}
		for _, row := range m.Diagnostics {
			if row.Source == "history" {
				out[row.Code] = true
			}
		}
		return out
	}
	if !codes()["integrity_check_running"] {
		t.Fatal("Diagnostics does not show that the check is running")
	}
	m = deliver(t, m, m.Init())
	if got := codes(); d.HistoryCheckPending || got["integrity_check_running"] || got["integrity"] {
		t.Fatalf("healthy history after the check: pending=%v codes=%v", d.HistoryCheckPending, got)
	}

	next, _ := m.Update(historyCheckResultMsg{issues: []string{"row 1 missing from index"}})
	m = next.(Model)
	if !codes()["integrity"] {
		t.Fatal("damage found by the check is not in Diagnostics")
	}
}

func TestQuittingStopsTheHistoryCheck(t *testing.T) {
	d, _ := liveFleet(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	d.Store, d.HistoryCheckPending = openTestHistory(t), true
	m := NewDatasetModel(d)
	check := m.Init()
	m.tasks.shutdown()
	if msg := check(); msg != nil {
		t.Fatalf("a check started after quitting: %+v", msg)
	}
}

func TestLoadConfiguredLeavesTheHistoryCheckPending(t *testing.T) {
	config, path := configuredWithCollections(t, 1)
	d, err := LoadConfigured(config, "", path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !d.HistoryCheckPending || d.HistoryIssues != nil {
		t.Fatalf("pending=%v issues=%v", d.HistoryCheckPending, d.HistoryIssues)
	}
}
