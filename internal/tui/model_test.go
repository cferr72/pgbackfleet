package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"strings"
	"testing"
)

func TestSearchSortingGroupingAndNavigation(t *testing.T) {
	m := New(DemoRows(50))
	m.Filter = "cluster-0"
	if got := len(m.Visible()); got != 50 {
		t.Fatalf("filter results %d", got)
	}
	m.UpdateKey("s")
	if m.Sort != "cluster" {
		t.Fatalf("sort=%s", m.Sort)
	}
	m.UpdateKey("g")
	if m.Group != "site" {
		t.Fatalf("group=%s", m.Group)
	}
	m.UpdateKey("3")
	if m.Screen != "Scheduler" {
		t.Fatalf("screen=%s", m.Screen)
	}
	m.UpdateKey("h")
	if m.Horizon != "7d" {
		t.Fatalf("horizon=%s", m.Horizon)
	}
}
func TestUnknownEmptyAndPITRStates(t *testing.T) {
	m := New(nil)
	if !strings.Contains(m.View(), "No observations match") || !strings.Contains(m.View(), "UNKNOWN") {
		t.Fatal("empty view omitted explicit unknown evidence")
	}
	m.Screen = "PITR"
	for _, s := range []string{"WAL continuity: NOT EVALUATED", "Repository integrity: NOT VERIFIED", "Recovery demonstrated: NO", "PITR coverage: UNKNOWN"} {
		if !strings.Contains(m.View(), s) {
			t.Fatalf("PITR status missing: %s", s)
		}
	}
}
func TestResizeAndSearchKeyEvents(t *testing.T) {
	m := New(DemoRows(5))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(Model)
	if m.Width != 80 || m.Height != 24 {
		t.Fatal(m.Width, m.Height)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Filter != "d" {
		t.Fatalf("search=%q", m.Filter)
	}
}
func TestColorOptOutAndTerminalSizes(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if New(nil).Color {
		t.Fatal("NO_COLOR did not disable color")
	}
	m := New(DemoRows(250))
	m.Color = false
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}} {
		m.Width, m.Height = size[0], size[1]
		view := m.View()
		if strings.Contains(view, "\x1b[") {
			t.Fatal("NO_COLOR view emitted ANSI")
		}
		if len(strings.Split(view, "\n")) > size[1]+2 {
			t.Fatalf("render overflow at %dx%d", size[0], size[1])
		}
	}
}
func TestFleetGolden(t *testing.T) {
	m := New(DemoRows(2))
	m.Color = false
	m.Width = 100
	m.Height = 24
	got := m.View()
	p := "testdata/fleet.golden"
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(p, []byte(got), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("terminal output differs from %s", p)
	}
}
func BenchmarkFleetFilterAndRender(b *testing.B) {
	for _, n := range []int{5, 50, 250, 1000} {
		rows := DemoRows(n)
		b.Run(map[int]string{5: "5", 50: "50", 250: "250", 1000: "1000"}[n], func(b *testing.B) {
			m := New(rows)
			m.Height = 40
			m.Filter = "cluster-0"
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = m.Visible()
				_ = m.View()
			}
		})
	}
}

func TestFunctionKeysAndReadOnlyScreenActions(t *testing.T) {
	m := New(DemoRows(5))
	for i := 1; i <= 8; i++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyF1 + tea.KeyType(i-1)})
		m = updated.(Model)
	}
	for _, screen := range []string{"Fleet", "Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"} {
		m.Screen = screen
		view := strings.ToLower(m.View())
		for _, forbidden := range []string{"execute backup", "execute restore", "ssh ", "expire backup", "switch wal", "run pgbackrest check", "modify crontab"} {
			if strings.Contains(view, forbidden) {
				t.Fatalf("%s exposes operational action %q", screen, forbidden)
			}
		}
	}
}

func BenchmarkDemoStartup(b *testing.B) {
	for _, n := range []int{5, 50, 250, 1000} {
		b.Run(map[int]string{5: "5", 50: "50", 250: "250", 1000: "1000"}[n], func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = New(DemoRows(n))
			}
		})
	}
}
func BenchmarkFleetRenderOnly(b *testing.B) {
	for _, n := range []int{5, 50, 250, 1000} {
		b.Run(map[int]string{5: "5", 50: "50", 250: "250", 1000: "1000"}[n], func(b *testing.B) {
			m := New(DemoRows(n))
			m.Height = 40
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = m.View()
			}
		})
	}
}

func TestDetailNavigationAndStaleEvidence(t *testing.T) {
	m := New(DemoRows(5))
	m.Cursor = 0
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Screen != "Detail" {
		t.Fatalf("screen=%q", m.Screen)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != "Fleet" {
		t.Fatalf("screen=%q", m.Screen)
	}
	rows := DemoRows(50)
	if rows[0].Freshness != "STALE" || rows[0].Policy != "FAIL" || rows[0].Chain != "UNKNOWN" {
		t.Fatalf("synthetic negative evidence lost: %+v", rows[0])
	}
}
