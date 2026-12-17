package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"pgbackfleet/internal/scheduler"
)

func teaKey(m Model, key tea.KeyType) Model {
	updated, _ := m.Update(tea.KeyMsg{Type: key})
	return updated.(Model)
}

func TestPhase5U2AllScreensKeepNavigationAtSupportedWidths(t *testing.T) {
	screens := []string{"Fleet", "Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"}
	sizes := [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 50}, {200, 60}}
	for _, size := range sizes {
		for _, theme := range []string{"dark", "light", "mono"} {
			for index, screen := range screens {
				m := New(DemoRows(50))
				m.Color = theme != "mono"
				m.Theme = theme
				m.Width, m.Height, m.Screen = size[0], size[1], screen
				m.Diagnostics = []Diagnostic{{Severity: "ERROR", Source: "collector", Code: "offline", TargetID: "target-1", ClusterID: "cluster-1", RepositoryID: "repo-1", Message: "sample diagnostic"}}
				view := m.View()
				lines := strings.Split(view, "\n")
				if len(lines) != size[1] {
					t.Fatalf("%s at %dx%d rendered %d rows", screen, size[0], size[1], len(lines))
				}
				for row, line := range lines {
					if got := ansi.StringWidth(line); got > size[0] {
						t.Fatalf("%s at %dx%d row %d width=%d", screen, size[0], size[1], row, got)
					}
				}
				item := navigationItems[index]
				if !strings.Contains(view, "["+item.key+" ") {
					t.Fatalf("active navigation missing for %s at %dx%d", screen, size[0], size[1])
				}
			}
		}
	}
}

func TestPhase5U2SchedulerFocusSeparatesStrategyAndJobNavigation(t *testing.T) {
	m := New(nil)
	m.Screen = "Scheduler"
	m.Focus = 0
	m.Horizon = "24h"
	m.Generation = 1
	m.Dataset = &Dataset{}
	results := []StrategyResult{
		{Name: "one", Plan: scheduler.Plan{Decisions: []scheduler.Decision{{JobID: "job-1"}, {JobID: "job-2"}}}, Jobs: []scheduler.Job{{ID: "job-1"}, {ID: "job-2"}}},
		{Name: "two", Plan: scheduler.Plan{Decisions: []scheduler.Decision{{JobID: "job-1"}, {JobID: "job-2"}}}, Jobs: []scheduler.Job{{ID: "job-1"}, {ID: "job-2"}}},
	}
	m.Schedule = &ScheduleSnapshot{Horizon: 24 * time.Hour, Generation: 1, InputFingerprint: inputFingerprint(m.Dataset), Results: results, Selected: 0}
	m = teaKey(m, tea.KeyDown)
	if m.Schedule.Selected != 1 {
		t.Fatalf("strategy focus did not select next strategy: %d", m.Schedule.Selected)
	}
	m = teaKey(m, tea.KeyTab)
	if m.Focus != 1 {
		t.Fatalf("Tab did not focus job timeline: %d", m.Focus)
	}
	strategy := m.Schedule.Selected
	m.JobCursor = 0
	m = teaKey(m, tea.KeyDown)
	if m.Schedule.Selected != strategy {
		t.Fatal("job navigation changed the selected scheduler strategy")
	}
	if m.JobCursor != 1 {
		t.Fatalf("job focus did not advance its local cursor: %d", m.JobCursor)
	}
}

func TestPhase5U2DiagnosticCursorReachesThousandsOfResults(t *testing.T) {
	m := New(nil)
	m.Color = false
	m.Width, m.Height = 100, 30
	m.Diagnostics = make([]Diagnostic, 5000)
	for i := range m.Diagnostics {
		m.Diagnostics[i] = Diagnostic{Severity: "WARNING", Source: "collector", Code: fmt.Sprintf("diagnostic-%04d", i), TargetID: fmt.Sprintf("target-%04d", i), ClusterID: "cluster-x", RepositoryID: "repo-x", Message: "evidence " + strings.Repeat("long message ", 240) + fmt.Sprintf("end-%04d", i)}
	}
	m.UpdateKey("8")
	m = teaKey(m, tea.KeyEnd)
	if m.DiagnosticCursor != 4999 || m.DiagnosticOffset == 0 {
		t.Fatalf("diagnostics End lost result: cursor=%d offset=%d", m.DiagnosticCursor, m.DiagnosticOffset)
	}
	if !strings.Contains(m.View(), "diagnostic-4999") {
		t.Fatal("last diagnostic is not visible after End")
	}
	m = teaKey(m, tea.KeyTab)
	m = teaKey(m, tea.KeyDown)
	if m.ScrollOffsets[screenIndex("Diagnostics")] == 0 {
		t.Fatal("diagnostic details focus did not scroll independently")
	}
}

func TestPhase5U2UpdateResizePreservesSelectionAndFixedShell(t *testing.T) {
	m := New(DemoRows(750))
	m.Color = false
	m.Width, m.Height = 80, 24
	m = teaKey(m, tea.KeyEnd)
	selected := m.Cursor
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = updated.(Model)
	if m.Cursor != selected {
		t.Fatalf("resize changed selected row: got %d want %d", m.Cursor, selected)
	}
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 40 || !strings.Contains(lines[0], "pgBackFleet") || !strings.Contains(strings.Join(lines[36:38], " "), "F1 Fleet") || !strings.Contains(lines[39], "READ ONLY") {
		t.Fatalf("resize moved fixed shell regions: %q", lines)
	}
}

func TestPhase5U2SearchFocusEnterAndEscapeUseScreenLocalState(t *testing.T) {
	m := New(nil)
	m.Color = false
	m.Diagnostics = []Diagnostic{
		{Severity: "WARNING", Source: "collector", Code: "slow", TargetID: "t1", Message: "warning evidence"},
		{Severity: "ERROR", Source: "policy", Code: "failed", TargetID: "t2", Message: "error evidence"},
	}
	m.UpdateKey("8")
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = updated.(Model)
	for _, r := range "WARNING" {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = updated.(Model)
	}
	m = teaKey(m, tea.KeyEnter)
	if m.Focus != 1 || len(m.filteredDiagnostics()) != 1 || m.filteredDiagnostics()[0].Code != "slow" {
		t.Fatalf("search did not return focus to filtered results: focus=%d rows=%+v", m.Focus, m.filteredDiagnostics())
	}
	m = teaKey(m, tea.KeyEnter)
	if m.Focus != 2 {
		t.Fatalf("Enter did not open selected diagnostic details: focus=%d", m.Focus)
	}
	m = teaKey(m, tea.KeyEsc)
	if m.Screen != "Fleet" {
		t.Fatalf("Escape did not return from diagnostics: %s", m.Screen)
	}
}

func TestPhase5U2SchedulerValidationFindingsRemainScrollable(t *testing.T) {
	m := New(nil)
	m.Color = false
	m.Screen, m.Focus, m.Width, m.Height = "Scheduler", 3, 120, 40
	m.Horizon, m.Generation = "24h", 1
	m.Dataset = &Dataset{}
	result := StrategyResult{Name: "test", Plan: scheduler.Plan{}, Validation: make([]scheduler.Violation, 80)}
	for i := range result.Validation {
		result.Validation[i] = scheduler.Violation{Code: fmt.Sprintf("finding-%02d", i), Message: strings.Repeat("validation evidence ", 8)}
	}
	m.Schedule = &ScheduleSnapshot{Horizon: 24 * time.Hour, Generation: 1, InputFingerprint: inputFingerprint(m.Dataset), Results: []StrategyResult{result}}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = updated.(Model)
	if m.ScrollOffsets[screenIndex("Scheduler")] == 0 || !strings.Contains(m.View(), "finding-79") {
		t.Fatal("End did not reach the final scheduler validation finding")
	}
}
