package tui

import (
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestConcurrentRefreshScheduleHorizonNavigationCancellationAndShutdown(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.LiveEnabled = true
	m.Screen = "Scheduler"
	m.RefreshID = 17
	m.Refreshing = true

	var wg sync.WaitGroup
	run := func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		wg.Add(1)
		go func() { defer wg.Done(); _ = cmd() }()
	}
	run(m.beginSchedule())

	refreshed := d.Report
	refreshed.GeneratedAt = d.Now.Add(time.Minute)
	updated, recalc := m.Update(liveRefreshResultMsg{id: 17, report: refreshed})
	m = updated.(Model)
	run(recalc)

	updated, horizonCalc := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = updated.(Model)
	run(horizonCalc)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = updated.(Model)
	if m.Screen != "Fleet" {
		t.Fatalf("navigation did not leave scheduler: %s", m.Screen)
	}
	m.tasks.shutdown()
	wg.Wait()
}
