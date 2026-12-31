package tui

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
)

// FleetRow is the presentation projection used by the TUI; it does not expose
// executable pgBackRest actions or infrastructure handles.
type FleetRow struct {
	Host, Site, Cluster, Stanza, Repository, PG, Latest, Chain, Policy, Freshness, Criticality string
	TargetID, LatestFull, LatestDiff, LatestIncr, NextBackup, Duration, DataQuality            string
	Target                                                                                     config.Target
	PolicyConfig                                                                               config.Policy
	Observations                                                                               []metadata.Observation
	Assessments                                                                                []policy.Assessment
}
type Model struct {
	Rows                                              []FleetRow
	Screen                                            string
	Cursor, Width, Height, Offset                     int
	FleetOffset                                       int
	JobOffset, BackupOffset                           int
	Filter, Sort, Group                               string
	Help, Quit, Color                                 bool
	Theme                                             string
	Focus                                             int
	ScreenFocus                                       [8]int
	Horizon                                           string
	Dataset                                           *Dataset
	Schedule                                          *ScheduleSnapshot
	Calculating                                       bool
	LiveEnabled                                       bool
	Refreshing                                        bool
	RefreshID                                         uint64
	RefreshTaskID                                     uint64
	RefreshCompleted                                  int
	RefreshTotal                                      int
	RefreshError                                      string
	RefreshInterval                                   time.Duration
	RefreshTimerID                                    uint64
	RefreshFailures                                   int
	LastRefreshAt, NextRefreshAt                      time.Time
	refreshEvents                                     chan app.Progress
	refreshContext                                    context.Context
	CalcError                                         string
	Generation                                        uint64
	ResourceCursor, ResourceJobCursor, ResourceOffset int
	HistoryCursor, HistoryOffset                      int
	PolicyCursor, PITRCursor                          int
	DiagnosticCursor, DiagnosticOffset                int
	DiagnosticFilter, DiagnosticSearch                string
	ScrollOffsets                                     [8]int
	TimelineOffsets                                   [8]int
	Diagnostics                                       []Diagnostic
	JobCursor                                         int
	BackupCursor                                      int
	HistoryAll                                        bool
	HistoryType                                       string
	HistoryFilter                                     string
	tasks                                             *taskRegistry
	scheduleCurrent                                   *bool // set only while a view is drawn
}

func New(rows []FleetRow) Model {
	return Model{Rows: append([]FleetRow(nil), rows...), tasks: newTaskRegistry(), Screen: "Fleet", Width: 120, Height: 40, Sort: "host", Group: "host", Horizon: "24h", Color: os.Getenv("NO_COLOR") == "", Theme: "dark", ScreenFocus: [8]int{0, 0, 0, 0, 0, 0, 0, 1}}
}
func (m Model) Visible() []FleetRow {
	indexes := m.visibleRowIndexes()
	rows := make([]FleetRow, 0, len(indexes))
	for _, index := range indexes {
		rows = append(rows, m.Rows[index])
	}
	return rows
}

func (m Model) visibleRowIndexes() []int {
	indexes := make([]int, 0, len(m.Rows))
	q := strings.ToLower(cleanFilter(m.Filter))
	for i, r := range m.Rows {
		if q == "" || strings.Contains(strings.ToLower(strings.Join([]string{r.Host, r.Site, r.Cluster, r.Stanza, r.Repository, r.Policy, r.Criticality, r.Chain, r.Freshness, r.DataQuality, r.Target.Policy}, " ")), q) {
			indexes = append(indexes, i)
		}
	}
	sort.SliceStable(indexes, func(i, j int) bool {
		a, b := m.Rows[indexes[i]], m.Rows[indexes[j]]
		ga, gb := groupValue(a, m.Group), groupValue(b, m.Group)
		if ga != gb {
			return ga < gb
		}
		switch m.Sort {
		case "cluster":
			return a.Cluster < b.Cluster
		case "repository":
			return a.Repository < b.Repository
		case "policy":
			return a.Policy < b.Policy
		default:
			return a.Host < b.Host
		}
	})
	return indexes
}

func (m *Model) UpdateKey(key string) {
	switch key {
	case "q":
		m.Quit = true
	case "?":
		m.Help = !m.Help
	case "1", "F1":
		m.switchScreen("Fleet")
	case "2", "F2":
		m.switchScreen("Backups")
	case "3", "F3":
		m.switchScreen("Scheduler")
	case "4", "F4":
		m.switchScreen("Resources")
	case "5", "F5":
		m.switchScreen("History")
	case "6", "F6":
		m.switchScreen("Policy")
	case "7", "F7":
		m.switchScreen("PITR")
	case "8", "F8":
		m.switchScreen("Diagnostics")
	case "tab":
		m.cycleFocus(1)
		return
	case "shift+tab":
		m.cycleFocus(-1)
		return
	case "up", "k", "down", "j", "pageup", "pagedown", "home", "end":
		m.handleNavigationKey(key)
		return
	case "left", "right":
		m.handleHorizontalKey(key)
		return
	case "s":
		if m.Screen != "Fleet" || m.Focus != 0 {
			return
		}
		switch m.Sort {
		case "host":
			m.Sort = "cluster"
		case "cluster":
			m.Sort = "repository"
		case "repository":
			m.Sort = "policy"
		default:
			m.Sort = "host"
		}
		m.Cursor = 0
	case "g":
		if m.Screen != "Fleet" || m.Focus != 0 {
			return
		}
		switch m.Group {
		case "host":
			m.Group = "site"
		case "site":
			m.Group = "cluster"
		case "cluster":
			m.Group = "repository"
		case "repository":
			m.Group = "policy"
		case "policy":
			m.Group = "criticality"
		case "criticality":
			m.Group = "resource group"
		default:
			m.Group = "host"
		}
	case "a":
		if m.Screen != "History" {
			return
		}
		m.HistoryAll = !m.HistoryAll
	case "f":
		if m.Screen != "History" {
			return
		}
		switch m.HistoryType {
		case "":
			m.HistoryType = "full"
		case "full":
			m.HistoryType = "diff"
		case "diff":
			m.HistoryType = "incr"
		default:
			m.HistoryType = ""
		}
	case "v":
		if m.Screen != "Diagnostics" {
			return
		}
		switch m.DiagnosticFilter {
		case "":
			m.DiagnosticFilter = "ERROR"
		case "ERROR":
			m.DiagnosticFilter = "WARNING"
		case "WARNING":
			m.DiagnosticFilter = "INFO"
		default:
			m.DiagnosticFilter = ""
		}
	case "h":
		if m.Screen != "Scheduler" && m.Screen != "Resources" {
			return
		}
		switch m.Horizon {
		case "24h":
			m.Horizon = "7d"
		case "7d":
			m.Horizon = "30d"
		default:
			m.Horizon = "24h"
		}
	case "T", "shift+t":
		switch m.Theme {
		case "dark":
			m.Theme = "light"
		case "light":
			m.Theme = "mono"
		default:
			m.Theme = "dark"
		}
	}
}

func (m *Model) moveSelection(delta int) {
	m.setActiveCursor(m.activeCursor() + delta)
}
func (m *Model) moveSelectionTo(index int) {
	m.setActiveCursor(index)
}
func (m *Model) keepFleetCursorVisible() {
	limit := max(1, calculateLayout(m.Width, m.Height).ViewportRows-2)
	if m.Cursor < m.FleetOffset {
		m.FleetOffset = m.Cursor
	} else if m.Cursor >= m.FleetOffset+limit {
		m.FleetOffset = m.Cursor - limit + 1
	}
}
func (m Model) View() string { return renderModel(m) }

func DemoRows(n int) []FleetRow {
	rows := make([]FleetRow, n)
	for i := range rows {
		freshness := "fresh"
		chain := "CONSISTENT"
		policy := "PASS"
		if i%17 == 0 {
			freshness = "STALE"
		}
		if i%23 == 0 {
			chain = "UNKNOWN"
		}
		if i%19 == 0 {
			policy = "FAIL"
		}
		rows[i] = FleetRow{Host: fmt.Sprintf("db%02d", i%20+1), Site: fmt.Sprintf("site-%d", i%4+1), Cluster: fmt.Sprintf("cluster-%03d", i+1), Stanza: fmt.Sprintf("pg-%03d", i+1), Repository: fmt.Sprintf("repo-%d", i%3+1), PG: fmt.Sprintf("%d", 15+i%5), Latest: fmt.Sprintf("%dh", (i%72)+1), Chain: chain, Policy: policy, Freshness: freshness, Criticality: []string{"high", "medium", "low"}[i%3]}
	}
	return rows
}
