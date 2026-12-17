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
	Rows                          []FleetRow
	Screen                        string
	Cursor, Width, Height, Offset int
	FleetOffset                   int
	JobOffset, BackupOffset       int
	Filter, Sort, Group           string
	Help, Quit, Color             bool
	Theme                         string
	Focus                         int
	Horizon                       string
	Dataset                       *Dataset
	Schedule                      *ScheduleSnapshot
	Calculating                   bool
	LiveEnabled                   bool
	Refreshing                    bool
	RefreshID                     uint64
	RefreshTaskID                 uint64
	RefreshCompleted              int
	RefreshTotal                  int
	RefreshError                  string
	RefreshInterval               time.Duration
	RefreshTimerID                uint64
	RefreshFailures               int
	LastRefreshAt, NextRefreshAt  time.Time
	refreshEvents                 chan app.Progress
	refreshContext                context.Context
	CalcError                     string
	Generation                    uint64
	ResourceCursor                int
	DiagnosticFilter              string
	Diagnostics                   []Diagnostic
	JobCursor                     int
	BackupCursor                  int
	HistoryAll                    bool
	HistoryType                   string
	HistoryFilter                 string
	tasks                         *taskRegistry
}

func New(rows []FleetRow) Model {
	return Model{Rows: append([]FleetRow(nil), rows...), tasks: newTaskRegistry(), Screen: "Fleet", Width: 120, Height: 40, Sort: "host", Group: "host", Horizon: "24h", Color: os.Getenv("NO_COLOR") == "", Theme: "dark"}
}
func (m Model) Visible() []FleetRow {
	rows := make([]FleetRow, 0, len(m.Rows))
	q := strings.ToLower(m.Filter)
	for _, r := range m.Rows {
		if q == "" || strings.Contains(strings.ToLower(strings.Join([]string{r.Host, r.Site, r.Cluster, r.Stanza, r.Repository, r.Policy, r.Criticality, r.Chain, r.Freshness, r.DataQuality, r.Target.Policy}, " ")), q) {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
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
	return rows
}
func (m *Model) UpdateKey(key string) {
	if key == "j" || key == "down" || key == "k" || key == "up" {
		delta := 1
		if key == "k" || key == "up" {
			delta = -1
		}
		switch m.Screen {
		case "Scheduler":
			rows := schedulerDecisions(*m)
			m.JobCursor = max(0, min(max(0, len(rows)-1), m.JobCursor+delta))
			limit := max(1, min(8, m.Height-20))
			if m.JobCursor < m.JobOffset {
				m.JobOffset = m.JobCursor
			} else if m.JobCursor >= m.JobOffset+limit {
				m.JobOffset = m.JobCursor - limit + 1
			}
			return
		case "Resources":
			count := 0
			if scheduleIsCurrent(*m) {
				count = len(m.Schedule.Scenario.Resources)
			}
			m.ResourceCursor = max(0, min(max(0, count-1), m.ResourceCursor+delta))
			return
		case "Backups":
			backups := selectedBackups(*m)
			m.BackupCursor = max(0, min(max(0, len(backups)-1), m.BackupCursor+delta))
			limit := max(1, m.Height-14)
			if m.BackupCursor < m.BackupOffset {
				m.BackupOffset = m.BackupCursor
			} else if m.BackupCursor >= m.BackupOffset+limit {
				m.BackupOffset = m.BackupCursor - limit + 1
			}
			return
		}
		if m.Screen == "Fleet" || m.Screen == "Detail" || m.Screen == "Policy" || m.Screen == "PITR" || m.Screen == "Diagnostics" || m.Screen == "History" {
			m.Cursor = max(0, min(max(0, len(m.Visible())-1), m.Cursor+delta))
			m.keepFleetCursorVisible()
			return
		}
	}
	switch key {
	case "q":
		m.Quit = true
	case "?":
		m.Help = !m.Help
	case "right":
		m.Offset += 12
	case "left":
		if m.Offset > 0 {
			m.Offset -= 12
		}
	case "1", "F1":
		m.Screen = "Fleet"
	case "2", "F2":
		m.Screen = "Backups"
	case "3", "F3":
		m.Screen = "Scheduler"
	case "4", "F4":
		m.Screen = "Resources"
	case "5", "F5":
		m.Screen = "History"
	case "6", "F6":
		m.Screen = "Policy"
	case "7", "F7":
		m.Screen = "PITR"
	case "8", "F8":
		m.Screen = "Diagnostics"
	case "s":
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
		m.HistoryAll = !m.HistoryAll
	case "f":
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
	case "tab":
		m.Focus = (m.Focus + 1) % 3
	case "shift+tab":
		m.Focus = (m.Focus + 2) % 3
	case "pageup":
		m.moveSelection(-max(1, m.Height-8))
	case "pagedown":
		m.moveSelection(max(1, m.Height-8))
	case "home":
		m.moveSelectionTo(0)
	case "end":
		m.moveSelectionTo(len(m.Visible()) - 1)
	}
	rows := m.Visible()
	if m.Cursor >= len(rows) {
		m.Cursor = max(0, len(rows)-1)
	}
}

func (m *Model) moveSelection(delta int) {
	switch m.Screen {
	case "Scheduler":
		count := 0
		if scheduleIsCurrent(*m) {
			count = len(schedulerDecisions(*m))
		}
		m.JobCursor = max(0, min(max(0, count-1), m.JobCursor+delta))
		limit := max(1, m.Height-10)
		if m.JobCursor < m.JobOffset {
			m.JobOffset = m.JobCursor
		} else if m.JobCursor >= m.JobOffset+limit {
			m.JobOffset = m.JobCursor - limit + 1
		}
	case "Backups":
		count := len(selectedBackups(*m))
		m.BackupCursor = max(0, min(max(0, count-1), m.BackupCursor+delta))
		limit := max(1, m.Height-10)
		if m.BackupCursor < m.BackupOffset {
			m.BackupOffset = m.BackupCursor
		} else if m.BackupCursor >= m.BackupOffset+limit {
			m.BackupOffset = m.BackupCursor - limit + 1
		}
	case "Resources":
		count := 0
		if scheduleIsCurrent(*m) {
			count = len(m.Schedule.Scenario.Resources)
		}
		m.ResourceCursor = max(0, min(max(0, count-1), m.ResourceCursor+delta))
	case "Fleet", "Detail", "Policy", "PITR", "Diagnostics", "History":
		m.Cursor = max(0, min(max(0, len(m.Visible())-1), m.Cursor+delta))
		m.keepFleetCursorVisible()
	}
}
func (m *Model) moveSelectionTo(index int) {
	if m.Screen == "Scheduler" || m.Screen == "Backups" || m.Screen == "Resources" {
		m.moveSelection(index - map[string]int{"Scheduler": m.JobCursor, "Backups": m.BackupCursor, "Resources": m.ResourceCursor}[m.Screen])
		return
	}
	m.Cursor = max(0, min(max(0, len(m.Visible())-1), index))
	m.keepFleetCursorVisible()
}
func (m *Model) keepFleetCursorVisible() {
	limit := max(1, (m.Height-8)/2)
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
