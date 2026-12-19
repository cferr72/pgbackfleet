package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestFixedShellFitsAndAnchorsNavigationAtBottom(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 50}, {200, 60}} {
		m := New(DemoRows(50))
		m.Color = false
		m.Width, m.Height = size[0], size[1]
		view := m.View()
		lines := strings.Split(view, "\n")
		if len(lines) != size[1] {
			t.Fatalf("%dx%d rendered %d rows", size[0], size[1], len(lines))
		}
		for row, line := range lines {
			if got := ansi.StringWidth(line); got > size[0] {
				t.Fatalf("%dx%d row %d has width %d", size[0], size[1], row, got)
			}
		}
		layout := calculateLayout(size[0], size[1])
		navStart := size[1] - layout.FooterRows
		navText := strings.Join(lines[navStart:navStart+layout.NavigationRows], " ")
		if !strings.Contains(navText, "F1") || !strings.Contains(lines[len(lines)-2], "q") || !strings.Contains(lines[len(lines)-1], "READ ONLY") {
			t.Fatalf("navigation footer not anchored for %dx%d: nav=%q footer=%q layout=%+v", size[0], size[1], navText, lines[len(lines)-2:], layout)
		}
	}
}

func TestHeaderFooterRemainFixedWhenFleetSelectionScrolls(t *testing.T) {
	m := New(DemoRows(750))
	m.Color = false
	m.Width, m.Height = 100, 30
	before := strings.Split(m.View(), "\n")
	m.UpdateKey("end")
	after := strings.Split(m.View(), "\n")
	if before[0] != after[0] || before[1] != after[1] || before[len(before)-2] != after[len(after)-2] || before[len(before)-1] != after[len(after)-1] {
		t.Fatal("selection scrolling moved the fixed header or footer")
	}
	if m.Cursor != len(m.Visible())-1 || !strings.Contains(strings.Join(after[len(after)-4:len(after)-2], " "), "F1") {
		t.Fatal("end navigation lost the selected row or footer")
	}
}

func TestLayoutReservesFixedRegionsAndHandlesSmallTerminals(t *testing.T) {
	l := calculateLayout(80, 24)
	if l.HeaderRows != 2 || l.ToolbarRows != 1 || l.FooterRows != 4 || l.ViewportRows != 17 {
		t.Fatalf("unexpected 80x24 layout: %+v", l)
	}
	m := New(nil)
	m.Color = false
	m.Width, m.Height = 32, 6
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 6 || !strings.Contains(lines[0], "Terminal too small") {
		t.Fatalf("small terminal response does not fit: %q", lines)
	}
}

func TestNavigationFocusThemesAndSelectionPersistence(t *testing.T) {
	m := New(DemoRows(50))
	m.Color = false
	m.UpdateKey("j")
	selected := m.Cursor
	for i, screen := range []string{"Fleet", "Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"} {
		m.UpdateKey(string(rune('1' + i)))
		display := screen
		if m.Width < 112 {
			display = map[string]string{"Scheduler": "Sched", "Resources": "Res", "History": "Hist", "Diagnostics": "Diag"}[screen]
			if display == "" {
				display = screen
			}
		}
		if m.Screen != screen || !strings.Contains(m.View(), "[F"+string(rune('1'+i))+" "+display+"]") {
			t.Fatalf("navigation failed for %s", screen)
		}
	}
	if m.Cursor != selected {
		t.Fatalf("fleet selection changed across screens: got %d want %d", m.Cursor, selected)
	}
	m.UpdateKey("tab")
	if m.Focus != 2 {
		t.Fatalf("Tab focus=%d", m.Focus)
	}
	m.UpdateKey("shift+tab")
	if m.Focus != 1 {
		t.Fatalf("Shift-Tab focus=%d", m.Focus)
	}
	for _, want := range []string{"light", "mono", "dark"} {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'T'}})
		m = updated.(Model)
		if m.Theme != want {
			t.Fatalf("theme=%s, want %s", m.Theme, want)
		}
	}
}

func TestUnicodeWidthAndImportedEscapeSanitization(t *testing.T) {
	m := New(DemoRows(1))
	m.Color = false
	m.Width, m.Height = 80, 24
	m.Rows[0].Host = "db界\x1b[31m"
	view := m.View()
	if strings.Contains(view, "\x1b") {
		t.Fatal("imported control sequence reached terminal output")
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > m.Width {
			t.Fatalf("wide character overflow: %q", line)
		}
	}
}

func TestThemeColorsAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if New(nil).Color {
		t.Fatal("NO_COLOR did not disable semantic colors")
	}
	t.Setenv("NO_COLOR", "")
	m := New(DemoRows(1))
	m.Color = false
	if strings.Contains(m.View(), "\x1b[") {
		t.Fatal("NO_COLOR-style rendering emitted ANSI")
	}
	m.Color = true
	t.Setenv("NO_COLOR", "")
	lipgloss.SetColorProfile(termenv.TrueColor)
	if !strings.Contains(m.View(), "\x1b[") {
		t.Fatal("dark theme did not style the shell")
	}
	m.Theme = "light"
	if !strings.Contains(m.View(), "\x1b[") {
		t.Fatal("light theme did not style the shell")
	}
	m.Theme = "mono"
	if strings.Contains(m.View(), "\x1b[") {
		t.Fatal("monochrome theme emitted ANSI")
	}
}

func TestDiagnosticSeverityUsesSemanticThemeRoles(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	lipgloss.SetColorProfile(termenv.ANSI256)
	if role := statusRole("ERROR"); role != "fail" {
		t.Fatalf("ERROR row role=%q", role)
	}
	if role := statusRole("WARNING"); role != "warning" {
		t.Fatalf("WARNING state role=%q", role)
	}
	if role := statusRole("db-ERROR-01"); role != "text" {
		t.Fatalf("hostname substring was classified as state: %q", role)
	}
	if role := statusRole("STALE"); role != "stale" {
		t.Fatalf("STALE row role=%q", role)
	}
	if role := statusRole("UNKNOWN"); role != "unknown" {
		t.Fatalf("UNKNOWN row role=%q", role)
	}
	m := New(nil)
	m.Color, m.Theme = true, "light"
	if got := m.styleLine("ERROR", "fail", 20); !strings.Contains(got, "38;5;167") {
		t.Fatalf("light ERROR did not use a visible ANSI256 red: %q", got)
	}
}
