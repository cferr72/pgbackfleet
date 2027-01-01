package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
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

func TestFinalReviewTimelineCells(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	horizon := 24 * time.Hour
	for _, theme := range []string{"dark", "light", "mono"} {
		t.Run(theme, func(t *testing.T) {
			m := New(nil)
			m.Theme, m.Color = theme, theme != "mono"
			job := scheduler.Job{ID: "short", Type: scheduler.Full, Deadline: base.Add(7 * time.Hour)}
			d := scheduler.Decision{Scheduled: true, Start: base.Add(6 * time.Hour), Finish: base.Add(6*time.Hour + time.Minute)}
			track := schedulerJobTrack(d, job, base, horizon, 48, m)
			got := slicePlot(track, 8, 24)
			if ansi.StringWidth(got) != 24 || []rune(ansi.Strip(got))[4] != 'F' {
				t.Fatalf("short job lost or misaligned: %q", got)
			}
			m.Screen, m.Focus = "Scheduler", 1
			m.handleHorizontalKey("right")
			if m.TimelineOffsets[screenIndex("Scheduler")] != 8 {
				t.Fatal("timeline did not advance")
			}
			if !strings.Contains(schedulerTimeAxis(base, horizon, 24, 8), "+6h") {
				t.Fatal("visible tick missing")
			}
			cells := []rune(strings.Repeat("·", 48))
			paintTimeline(cells, base.Add(-time.Minute), base, base, horizon, 'F')
			paintTimeline(cells, base.Add(horizon), base.Add(horizon+time.Minute), base, horizon, 'F')
			if strings.ContainsRune(string(cells), 'F') {
				t.Fatal("off-horizon interval painted")
			}
		})
	}
}

func TestFinalReviewResourceColumnsAndUnicode(t *testing.T) {
	row := resourceTableRow(52, "› ", "very-long-resource-identifier-東京", "123", "45", "N/A")
	if ansi.StringWidth(row) != 52 || !strings.HasSuffix(row, "     N/A") || !strings.Contains(row, "123") || !strings.Contains(row, "45") {
		t.Fatalf("bad resource row %q", row)
	}
	for _, line := range wrapWords("東京東京東京 long évidence", 5) {
		if ansi.StringWidth(line) > 5 {
			t.Fatalf("wide wrapped line %q", line)
		}
	}
}

func TestFinalReviewOutcomeCountsEvents(t *testing.T) {
	r := StrategyResult{Simulated: true, Simulation: simulation.Result{
		Executions: []simulation.Execution{{JobID: "retry", Attempt: 1}, {JobID: "retry", Attempt: 2}, {JobID: "unfinished", Attempt: 1}, {JobID: "external", External: true}},
		Events:     []simulation.Event{{JobID: "retry", Attempt: 1, Kind: "failed"}, {JobID: "retry", Attempt: 2, Kind: "completed"}, {JobID: "unfinished", Attempt: 1, Kind: "started"}},
		Missed:     1,
	}}
	var b strings.Builder
	writeOutcomeSummary(&b, Model{Schedule: &ScheduleSnapshot{}}, r)
	for _, want := range []string{"completed jobs=1", "missed obligations=1", "External reservations=1", "failed or incomplete attempts=2"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %s in %s", want, b.String())
		}
	}
	styled := "\x1b[31m··FFF··\x1b[0m"
	got := slicePlot(styled, 2, 3)
	if ansi.Strip(got) != "FFF" || !strings.HasSuffix(got, "\x1b[0m") {
		t.Fatalf("ANSI slice malformed: %q", got)
	}
}

func TestFinalReviewDiagnosticSequentialNavigation(t *testing.T) {
	m := New(nil)
	m.Width, m.Height = 120, 40
	for i := 0; i < 120; i++ {
		m.Diagnostics = append(m.Diagnostics, Diagnostic{Severity: "WARNING", Code: fmt.Sprintf("item-%03d", i)})
	}
	m.UpdateKey("8")
	for i := 0; i < 120; i++ {
		if m.DiagnosticCursor != i || !strings.Contains(m.View(), fmt.Sprintf("item-%03d", i)) {
			t.Fatalf("diagnostic %d not visible", i)
		}
		m = teaKey(m, tea.KeyDown)
	}
	m = teaKey(m, tea.KeyHome)
	if m.DiagnosticCursor != 0 {
		t.Fatal("Home did not return to first diagnostic")
	}
}

func TestFinalReviewUnavailableSimulation(t *testing.T) {
	m := New(nil)
	m.Width, m.Height, m.Horizon, m.Generation = 120, 40, "24h", 1
	m.Dataset = &Dataset{}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	job := scheduler.Job{ID: "short", Type: scheduler.Full, Requirements: []scheduler.Requirement{{ResourceID: "resource", Units: 1}}}
	r := StrategyResult{Jobs: []scheduler.Job{job}, Plan: scheduler.Plan{Decisions: []scheduler.Decision{{JobID: job.ID, Scheduled: true, Start: base, Finish: base.Add(time.Minute)}}}}
	m.Schedule = &ScheduleSnapshot{Generation: 1, Horizon: 24 * time.Hour, InputFingerprint: inputFingerprint(m.Dataset), Scenario: scheduler.Scenario{GeneratedAt: base, Resources: []scheduler.Resource{{ID: "resource", Capacity: 2}}}, Results: []StrategyResult{r}}
	m.Screen = "Scheduler"
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Simulated S N/A") || !strings.Contains(view, "Planned P   F") {
		t.Fatalf("missing tracks: %s", view)
	}
	m.Screen = "Resources"
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "Simulated peak: N/A") || !strings.Contains(view, "Simulated A N/A") {
		t.Fatalf("missing unavailable state: %s", view)
	}
	m.Width, m.Focus = 80, 2
	if !strings.Contains(m.View(), "Related jobs:") {
		t.Fatal("narrow related jobs inaccessible")
	}
}
