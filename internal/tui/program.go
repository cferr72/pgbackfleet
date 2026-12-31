package tui

import (
	"context"
	"errors"
	tea "github.com/charmbracelet/bubbletea"
	"pgbackfleet/internal/app"
	"strings"
	"time"
)

func (m Model) Init() tea.Cmd {
	check := m.checkHistory()
	if m.LiveEnabled {
		cmds := []tea.Cmd{check, func() tea.Msg { return startLiveRefreshMsg{} }}
		if m.RefreshInterval > 0 {
			delay := m.RefreshInterval
			if !m.NextRefreshAt.IsZero() {
				delay = time.Until(m.NextRefreshAt)
			}
			if delay <= 0 {
				delay = m.RefreshInterval
			}
			id := m.RefreshTimerID
			cmds = append(cmds, tea.Tick(delay, func(time.Time) tea.Msg { return periodicRefreshMsg{id: id} }))
		}
		return tea.Batch(cmds...)
	}
	return check
}
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case historyCheckResultMsg:
		m.Dataset.HistoryIssues, m.Dataset.HistoryCheckPending = v.issues, false
		previous := m.Diagnostics
		m.updateDiagnostics()
		for _, row := range previous {
			if row.Code == "calculation_failed" {
				m.Diagnostics = append(m.Diagnostics, row)
			}
		}
		return m, nil
	case startLiveRefreshMsg:
		return m, m.beginRefresh()
	case periodicRefreshMsg:
		if !m.LiveEnabled || m.RefreshInterval <= 0 || v.id != m.RefreshTimerID {
			return m, nil
		}
		if m.Refreshing {
			return m, m.schedulePeriodicRefresh()
		}
		refresh := m.beginRefresh()
		timer := m.schedulePeriodicRefresh()
		return m, tea.Batch(refresh, timer)
	case liveRefreshProgressMsg:
		if v.id != m.RefreshID || !m.Refreshing {
			return m, nil
		}
		m.RefreshCompleted, m.RefreshTotal = v.progress.Completed, v.progress.Total
		if m.refreshContext != nil && m.refreshContext.Err() == nil {
			return m, watchLiveProgress(v.id, m.refreshContext, m.refreshEvents)
		}
		return m, nil
	case liveRefreshResultMsg:
		if v.id != m.RefreshID {
			return m, nil
		}
		m.Refreshing = false
		m.RefreshTaskID = 0
		m.LastRefreshAt = time.Now().UTC()
		if v.err != nil {
			m.RefreshError = "live refresh failed"
			m.RefreshFailures++
			return m, m.schedulePeriodicRefresh()
		}
		if refreshReportFailed(v.report) {
			m.RefreshFailures++
		} else {
			m.RefreshFailures = 0
		}
		m.cancelSchedule()
		m.Dataset.Records = mergeLiveRecords(m.Dataset.Records, v.report)
		m.Dataset.Report = v.report
		m.Dataset.Now = v.report.GeneratedAt
		m.Schedule = nil
		m.Rows = projectFleet(m.Dataset)
		m.Cursor = min(m.Cursor, max(0, len(m.Visible())-1))
		m.keepFleetCursorVisible()
		if v.report.Cancelled {
			m.RefreshError = "live refresh cancelled; retained observations are marked stale"
		}
		m.updateDiagnostics()
		if m.Screen == "Scheduler" || m.Screen == "Resources" {
			return m, tea.Batch(m.beginSchedule(), m.schedulePeriodicRefresh())
		}
		return m, m.schedulePeriodicRefresh()
	case tea.WindowSizeMsg:
		m.Width = v.Width
		m.Height = v.Height
		m.keepFleetCursorVisible()
	case scheduleResultMsg:
		if v.id != m.Generation {
			return m, nil
		}
		m.Calculating = false
		if v.err != nil {
			if !errors.Is(v.err, context.Canceled) {
				m.CalcError = v.err.Error()
				m.Diagnostics = append(m.Diagnostics, Diagnostic{"WARNING", "scheduling", "calculation_failed", "", "", "", v.err.Error()})
			}
			return m, nil
		}
		if v.snapshot.Horizon != horizonDuration(m.Horizon) || v.snapshot.InputFingerprint != inputFingerprint(m.Dataset) {
			return m, nil
		}
		m.Schedule = &v.snapshot
		m.Diagnostics = append([]Diagnostic(nil), m.Dataset.Diagnostics...)
		m.Diagnostics = append(m.Diagnostics, collectDiagnostics(nil, m.Schedule)...)
	case tea.KeyMsg:
		key := v.String()
		filter := m.currentFilter()
		if strings.HasPrefix(*filter, "\x00") {
			if key == "enter" {
				*filter = (*filter)[1:]
				switch m.Screen {
				case "Fleet", "History":
					m.Focus = 0
				case "Diagnostics":
					m.Focus = 1
				}
				m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
				m.setActiveCursor(m.activeCursor())
				m.keepActiveCursorVisible()
			} else if key == "esc" {
				*filter = ""
				switch m.Screen {
				case "Fleet", "History":
					m.Focus = 0
				case "Diagnostics":
					m.Focus = 1
				}
				m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
			} else if key == "backspace" || key == "ctrl+h" {
				if len(*filter) > 1 {
					*filter = (*filter)[:len(*filter)-1]
				}
			} else if len(key) == 1 {
				*filter += key
			}
			return m, nil
		}
		if key == "/" {
			if m.Screen == "Fleet" || m.Screen == "History" {
				m.Focus = 1
			} else if m.Screen == "Diagnostics" {
				m.Focus = 3
			} else {
				return m, nil
			}
			m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
			*filter = "\x00"
			return m, nil
		}
		if key == "enter" {
			switch m.Screen {
			case "Fleet":
				if len(m.Visible()) == 0 {
					return m, nil
				}
				if m.Focus == 1 {
					m.Focus = 0
					m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
					return m, nil
				}
				m.Screen = "Detail"
			case "Backups":
				if m.Focus == 0 {
					m.Focus = 1
				}
			case "History":
				if m.Focus == 0 {
					m.Focus = 2
				}
			case "Diagnostics":
				if m.Focus == 1 {
					m.Focus = 2
				} else if m.Focus == 0 {
					m.Focus = 1
				}
			case "Policy", "PITR":
				if m.Focus == 0 {
					m.Focus = 1
				}
			case "Scheduler":
				if m.Focus == 1 {
					m.Focus = 2
				}
			case "Resources":
				if m.Focus == 0 {
					m.Focus = 2
				} else if m.Focus == 2 && m.Schedule != nil {
					m.openResourceJobs()
				}
			}
			m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
			return m, nil
		}
		if key == "esc" && m.Screen == "Detail" {
			m.switchScreen("Fleet")
			return m, nil
		}
		if key == "esc" && m.Screen == "Fleet" && m.Focus == 2 {
			m.Focus = 0
			m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
			return m, nil
		}
		if key == "esc" && m.Screen != "Fleet" {
			if m.Screen == "Scheduler" || m.Screen == "Resources" {
				m.cancelSchedule()
			}
			m.switchScreen("Fleet")
			return m, nil
		}
		if key == "ctrl+c" && m.Refreshing {
			m.cancelRefresh()
			m.RefreshError = "live refresh cancelled; retained observations are marked stale"
			return m, nil
		}
		if key == "ctrl+c" && m.Calculating {
			m.cancelSchedule()
			m.CalcError = "calculation cancelled"
			return m, nil
		}
		oldScreen, oldHorizon := m.Screen, m.Horizon
		if key == "r" && m.LiveEnabled {
			return m, m.beginRefresh()
		}
		switch key {
		case "f1":
			key = "1"
		case "f2":
			key = "2"
		case "f3":
			key = "3"
		case "f4":
			key = "4"
		case "f5":
			key = "5"
		case "f6":
			key = "6"
		case "f7":
			key = "7"
		case "f8":
			key = "8"
		}
		m.UpdateKey(key)
		if m.Quit {
			return m, tea.Quit
		}
		if !showsPlan(m.Screen) {
			if showsPlan(oldScreen) {
				m.cancelSchedule()
			}
			return m, nil
		}
		if oldHorizon != m.Horizon {
			return m, m.beginSchedule()
		}
		// A plan that is current, or already being calculated, is kept.
		if oldScreen != m.Screen && !m.Calculating && !scheduleIsCurrent(m) {
			return m, m.beginSchedule()
		}
	}
	return m, nil
}

func showsPlan(screen string) bool { return screen == "Scheduler" || screen == "Resources" }

func refreshReportFailed(report app.Report) bool {
	return report.Cancelled || len(report.CollectionErrors) > 0
}

func Run(m Model) error {
	p := tea.NewProgram(m, tea.WithAltScreen())
	final, err := p.Run()
	if last, ok := final.(Model); ok {
		if last.tasks != nil {
			last.tasks.shutdown()
		}
		if last.Dataset != nil && last.Dataset.Close != nil {
			_ = last.Dataset.Close()
		}
	}
	return err
}
