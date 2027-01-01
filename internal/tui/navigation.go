package tui

import (
	"strings"

	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

type navItem struct{ id, label, key string }

var navigationItems = []navItem{
	{"Fleet", "Fleet", "F1"}, {"Backups", "Backups", "F2"},
	{"Scheduler", "Scheduler", "F3"}, {"Resources", "Resources", "F4"},
	{"History", "History", "F5"}, {"Policy", "Policy", "F6"},
	{"PITR", "PITR", "F7"}, {"Diagnostics", "Diagnostics", "F8"},
}

func screenIndex(screen string) int {
	for i, item := range navigationItems {
		if item.id == screen {
			return i
		}
	}
	return 0
}

func focusLabels(m Model) []string {
	switch m.Screen {
	case "Fleet":
		if m.Width >= 120 {
			return []string{"fleet table", "search", "target details"}
		}
		return []string{"fleet table", "search"}
	case "Backups":
		return []string{"backup inventory", "backup details"}
	case "Scheduler":
		return []string{"strategy", "job timeline", "selected job", "validation findings"}
	case "Resources":
		return []string{"resource list", "strategy", "related jobs"}
	case "History":
		return []string{"history table", "search", "record details"}
	case "Policy":
		return []string{"target list", "policy evidence"}
	case "PITR":
		return []string{"target list", "PITR evidence"}
	case "Diagnostics":
		return []string{"severity filter", "diagnostic results", "details", "search"}
	default:
		return []string{"content"}
	}
}

func (m *Model) switchScreen(screen string) {
	if screen == "" || m.Screen == screen {
		return
	}
	m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
	m.Screen = screen
	m.Focus = min(m.ScreenFocus[screenIndex(screen)], len(focusLabels(*m))-1)
	if m.Focus < 0 {
		m.Focus = 0
	}
}

func (m *Model) cycleFocus(delta int) {
	labels := focusLabels(*m)
	if len(labels) == 0 {
		m.Focus = 0
		return
	}
	m.Focus = (m.Focus + delta + len(labels)) % len(labels)
	m.ScreenFocus[screenIndex(m.Screen)] = m.Focus
}

func (m Model) activeCursor() int {
	switch m.Screen {
	case "History":
		return m.HistoryCursor
	case "Policy":
		return m.PolicyCursor
	case "PITR":
		return m.PITRCursor
	case "Diagnostics":
		if m.Focus == 0 {
			return diagnosticFilterIndex(m.DiagnosticFilter)
		}
		if m.Focus == 2 {
			return m.ScrollOffsets[screenIndex(m.Screen)]
		}
		return m.DiagnosticCursor
	case "Backups":
		if m.Focus == 1 {
			return m.ScrollOffsets[screenIndex(m.Screen)]
		}
		return m.BackupCursor
	case "Scheduler":
		if m.Focus == 0 && m.Schedule != nil {
			return m.Schedule.Selected
		}
		if m.Focus >= 2 {
			return m.ScrollOffsets[screenIndex(m.Screen)]
		}
		return m.JobCursor
	case "Resources":
		if m.Focus == 2 {
			return m.ResourceJobCursor
		}
		if m.Focus == 1 && m.Schedule != nil {
			return m.Schedule.Selected
		}
		if m.Focus == 2 {
			return m.ResourceJobCursor
		}
		return m.ResourceCursor
	default:
		return m.Cursor
	}
}

func (m *Model) setActiveCursor(cursor int) {
	count := m.activeItemCount()
	if count == 0 {
		cursor = 0
	} else {
		cursor = max(0, min(count-1, cursor))
	}
	switch m.Screen {
	case "History":
		m.HistoryCursor = cursor
	case "Policy":
		m.PolicyCursor = cursor
	case "PITR":
		m.PITRCursor = cursor
	case "Diagnostics":
		if m.Focus == 0 {
			m.DiagnosticFilter = []string{"", "ERROR", "WARNING", "INFO"}[cursor]
		} else if m.Focus == 2 {
			m.ScrollOffsets[screenIndex(m.Screen)] = cursor
		} else {
			m.DiagnosticCursor = cursor
		}
	case "Backups":
		if m.Focus == 1 {
			m.ScrollOffsets[screenIndex(m.Screen)] = cursor
		} else {
			m.BackupCursor = cursor
		}
	case "Scheduler":
		if m.Focus == 0 && m.Schedule != nil {
			m.Schedule.Selected = cursor
		} else if m.Focus >= 2 {
			m.ScrollOffsets[screenIndex(m.Screen)] = cursor
		} else {
			m.JobCursor = cursor
		}
	case "Resources":
		if m.Focus == 2 {
			m.ResourceJobCursor = cursor
		} else if m.Focus == 1 && m.Schedule != nil {
			m.Schedule.Selected = cursor
		} else if m.Focus == 2 {
			m.ResourceJobCursor = cursor
		} else {
			m.ResourceCursor = cursor
		}
	default:
		m.Cursor = cursor
	}
	m.keepActiveCursorVisible()
}

func diagnosticFilterIndex(filter string) int {
	for i, value := range []string{"", "ERROR", "WARNING", "INFO"} {
		if value == filter {
			return i
		}
	}
	return 0
}

func (m Model) activeItemCount() int {
	switch m.Screen {
	case "History":
		if m.Focus == 2 {
			rows := m.filteredHistory()
			if len(rows) == 0 {
				return 0
			}
			return len(historyDetailContent(m, rows[min(max(0, m.HistoryCursor), len(rows)-1)], max(1, m.Width/2-3)))
		}
		return len(m.filteredHistory())
	case "Fleet":
		if cleanFilter(m.Filter) == "" {
			return len(m.Rows)
		}
		return len(m.Visible())
	case "Policy", "PITR", "Detail":
		return len(m.Visible())
	case "Diagnostics":
		if m.Focus == 0 {
			return 4
		}
		if m.Focus == 1 {
			return len(m.filteredDiagnostics())
		}
		if m.Focus == 2 {
			rows := m.filteredDiagnostics()
			if len(rows) == 0 {
				return 0
			}
			selected := rows[min(max(0, m.DiagnosticCursor), len(rows)-1)]
			width := m.Width
			if width >= 120 {
				width = width - (width-3)*58/100 - 3
			}
			return len(diagnosticDetailContent(m, selected, width))
		}
		return 0
	case "Backups":
		if m.Focus == 1 {
			return len(wrapWords(m.selectedBackupDetails(), max(1, m.Width/2-3)))
		}
		return len(selectedBackups(m))
	case "Scheduler":
		if m.Focus == 0 && m.Schedule != nil {
			return len(m.Schedule.Results)
		}
		if m.Focus == 2 {
			if !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
				return 0
			}
			j, ok := schedulerSelectedJob(m, m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)], schedulerDecisions(m))
			if ok {
				return len(schedulerJobDetailLines(m, j, m.Width))
			}
			return 0
		}
		if m.Focus == 3 {
			return m.validationCount()
		}
		return len(schedulerDecisions(m))
	case "Resources":
		if !scheduleIsCurrent(m) {
			return 0
		}
		if m.Focus == 1 {
			return len(m.Schedule.Results)
		}
		if m.Focus == 2 {
			return len(m.selectedResourceJobs())
		}
		return len(m.Schedule.Scenario.Resources)
	}
	return 0
}

func (m *Model) keepActiveCursorVisible() {
	l := calculateLayout(m.Width, m.Height)
	visible := max(1, l.ViewportRows-2)
	cursor := m.activeCursor()
	var offset *int
	switch m.Screen {
	case "Fleet", "Detail":
		offset = &m.FleetOffset
	case "Backups":
		offset = &m.BackupOffset
	case "Scheduler":
		offset = &m.JobOffset
	case "History":
		offset = &m.HistoryOffset
	case "Diagnostics":
		offset = &m.DiagnosticOffset
	case "Resources":
		if m.Focus == 0 {
			offset = &m.ResourceOffset
		}
	}
	if offset == nil || !m.isTableFocus() {
		return
	}
	if cursor < *offset {
		*offset = cursor
	} else if cursor >= *offset+visible {
		*offset = cursor - visible + 1
	}
	if *offset < 0 {
		*offset = 0
	}
}

func (m *Model) currentFilter() *string {
	switch m.Screen {
	case "History":
		return &m.HistoryFilter
	case "Diagnostics":
		return &m.DiagnosticSearch
	default:
		return &m.Filter
	}
}

func cleanFilter(s string) string { return strings.TrimPrefix(s, "\x00") }

func (m *Model) handleNavigationKey(key string) {
	if m.isDetailsFocus() {
		i := screenIndex(m.Screen)
		maxOffset := m.detailScrollMax()
		switch key {
		case "home":
			m.ScrollOffsets[i] = 0
		case "end":
			m.ScrollOffsets[i] = maxOffset
		case "up", "k":
			m.ScrollOffsets[i] = max(0, min(maxOffset, m.ScrollOffsets[i])-1)
		case "down", "j":
			m.ScrollOffsets[i] = min(maxOffset, m.ScrollOffsets[i]+1)
		case "pageup":
			m.ScrollOffsets[i] = max(0, min(maxOffset, m.ScrollOffsets[i])-max(1, calculateLayout(m.Width, m.Height).ViewportRows-2))
		case "pagedown":
			m.ScrollOffsets[i] = min(maxOffset, m.ScrollOffsets[i]+max(1, calculateLayout(m.Width, m.Height).ViewportRows-2))
		}
		return
	}
	delta := 0
	switch key {
	case "up", "k":
		delta = -1
	case "down", "j":
		delta = 1
	case "pageup":
		delta = -max(1, calculateLayout(m.Width, m.Height).ViewportRows-2)
	case "pagedown":
		delta = max(1, calculateLayout(m.Width, m.Height).ViewportRows-2)
	case "home":
		delta = -m.activeCursor()
	case "end":
		delta = m.activeItemCount() - 1 - m.activeCursor()
	}
	if delta == 0 {
		return
	}
	if (m.Screen == "Scheduler" && m.Focus == 0) || (m.Screen == "Resources" && m.Focus == 1) {
		if m.Schedule != nil && len(m.Schedule.Results) > 0 {
			m.Schedule.Selected = (m.Schedule.Selected + delta + len(m.Schedule.Results)) % len(m.Schedule.Results)
		}
		return
	}
	m.setActiveCursor(m.activeCursor() + delta)
}

func (m *Model) handleHorizontalKey(key string) {
	delta := -8
	if key == "right" {
		delta = 8
	}
	if (m.Screen == "Scheduler" && m.Focus == 1) || (m.Screen == "Resources" && m.Focus == 0) {
		idx := screenIndex(m.Screen)
		maxOffset := max(0, maxScreenLineWidth(*m)-m.Width)
		if m.Screen == "Scheduler" || m.Screen == "Resources" {
			maxOffset = 12
		}
		m.TimelineOffsets[idx] = max(0, min(maxOffset, m.TimelineOffsets[idx]+delta))
		return
	}
	if m.isDetailsFocus() {
		idx := screenIndex(m.Screen)
		m.ScrollOffsets[idx] = max(0, min(m.detailScrollMax(), m.ScrollOffsets[idx]+delta))
		return
	}
	maxOffset := max(0, maxScreenLineWidth(*m)-m.Width)
	m.Offset = max(0, min(maxOffset, m.Offset+delta))
}

func (m Model) detailScrollMax() int {
	visible := max(1, calculateLayout(m.Width, m.Height).ViewportRows-2)
	switch m.Screen {
	case "Fleet":
		return max(0, len(m.selectedFleetDetailLines())-max(1, calculateLayout(m.Width, m.Height).ViewportRows-2))
	case "Diagnostics":
		rows := m.filteredDiagnostics()
		if len(rows) == 0 {
			return 0
		}
		selected := rows[min(max(0, m.DiagnosticCursor), len(rows)-1)]
		width := m.Width
		available := calculateLayout(m.Width, m.Height).ViewportRows
		if width >= 120 {
			leftWidth := (width - 3) * 58 / 100
			width = width - leftWidth - 3
			available = max(1, available-3)
		}
		return max(0, len(diagnosticDetailContent(m, selected, width))-available)
	case "Backups":
		width := m.Width
		available := visible
		if width >= 120 {
			width = (width - 3) * 44 / 100
			available = max(1, calculateLayout(m.Width, m.Height).ViewportRows-2)
		}
		return max(0, len(wrapWords(m.selectedBackupDetails(), max(1, width-4)))-available)
	case "Scheduler":
		if m.Focus == 3 {
			if scheduleIsCurrent(m) && len(m.Schedule.Results) > 0 {
				width, available := m.Width, calculateLayout(m.Width, m.Height).ViewportRows
				if width >= 120 {
					left := (width - 3) * 60 / 100
					width = width - left - 3
					available = max(1, available-len(schedulerOverviewLines(m, m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)], m.Width)))
				}
				findings := schedulerFindingLines(m, m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)])
				return max(0, len(schedulerFindingContent(findings, width))-available)
			}
			return 0
		}
		if scheduleIsCurrent(m) && len(m.Schedule.Results) > 0 {
			job, ok := schedulerSelectedJob(m, m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)], schedulerDecisions(m))
			if ok {
				available := calculateLayout(m.Width, m.Height).ViewportRows
				width := m.Width
				if m.Width >= 120 {
					width = m.Width - (m.Width-3)*60/100 - 3
					available = max(1, available-len(schedulerOverviewLines(m, m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)], m.Width)))
				}
				return max(0, 1+len(schedulerJobDetailLines(m, job, width))-available)
			}
		}
		return 0
	case "History":
		rows := m.filteredHistory()
		if len(rows) == 0 {
			return 0
		}
		return max(0, m.activeItemCount()-visible)
	case "Policy", "PITR":
		lines := m.screenBodyLines()
		return max(0, len(lines)-visible)
	case "Resources":
		if scheduleIsCurrent(m) && len(m.Schedule.Scenario.Resources) > 0 {
			return max(0, 8+len(m.selectedResourceJobs())-visible)
		}
	}
	return 0
}

func (m Model) screenBodyLines() []string {
	var b strings.Builder
	switch m.Screen {
	case "Policy":
		renderPolicy(&b, m)
	case "PITR":
		renderPITR(&b, m)
	case "Detail":
		renderDetail(&b, m)
	}
	if b.Len() == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(sanitizeTerminal(b.String()), "\n"), "\n")
}

func (m Model) selectedFleetDetailLines() []string {
	r, ok := m.selectedRow()
	if !ok {
		return nil
	}
	inner := max(1, m.Width/2-5)
	lines := []string{"Target: " + r.TargetID, "Cluster: " + r.Cluster, "Host/site: " + r.Host + " / " + r.Site, "Repository: " + r.Repository + " · stanza: " + r.Stanza, "PostgreSQL " + r.PG + " · " + r.Criticality, "Backups FULL " + r.LatestFull + " · DIFF " + r.LatestDiff + " · INCR " + r.LatestIncr, "Next: " + friendlyNext(r.NextBackup), "Policy: " + r.Policy + " · chain: " + r.Chain, "Freshness: " + r.Freshness, "Metadata: " + r.DataQuality}
	out := []string{}
	for _, line := range lines {
		out = append(out, wrapWords(line, inner)...)
	}
	return out
}

func (m Model) isTableFocus() bool {
	switch m.Screen {
	case "Fleet", "Detail", "Backups", "History", "Policy", "PITR":
		return m.Focus == 0
	case "Scheduler":
		return m.Focus == 1
	case "Resources":
		return m.Focus == 0 || m.Focus == 2
	case "Diagnostics":
		return m.Focus == 1
	}
	return false
}

func (m Model) isDetailsFocus() bool {
	switch m.Screen {
	case "Fleet":
		return m.Width >= 120 && m.Focus == 2
	case "Backups":
		return m.Focus == 1
	case "Scheduler":
		return m.Focus >= 2
	case "Resources":
		return false
	case "History":
		return m.Focus == 2
	case "Policy", "PITR":
		return m.Focus == 1
	case "Diagnostics":
		return m.Focus == 2
	}
	return false
}

func (m Model) searchFocused() bool {
	return ((m.Screen == "Fleet" || m.Screen == "History") && m.Focus == 1) || (m.Screen == "Diagnostics" && m.Focus == 3)
}

func (m Model) filteredHistory() []history.Record {
	rows := m.selectedHistory()
	if m.HistoryType != "" {
		out := rows[:0]
		for _, row := range rows {
			if row.BackupType == m.HistoryType {
				out = append(out, row)
			}
		}
		rows = out
	}
	return rows
}

func (m Model) filteredDiagnostics() []Diagnostic {
	rows := make([]Diagnostic, 0, len(m.Diagnostics))
	query := strings.ToLower(cleanFilter(m.DiagnosticSearch))
	for _, row := range m.Diagnostics {
		if m.DiagnosticFilter != "" && row.Severity != m.DiagnosticFilter {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{row.Severity, row.Source, row.Code, row.TargetID, row.ClusterID, row.RepositoryID, row.Message}, " ")), query) {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func (m Model) selectedDiagnosticText() string {
	rows := m.filteredDiagnostics()
	if len(rows) == 0 {
		return "No matching diagnostics"
	}
	d := rows[min(max(0, m.DiagnosticCursor), len(rows)-1)]
	return strings.Join([]string{"Severity: " + d.Severity, "Source: " + d.Source, "Code: " + d.Code, "Target: " + d.TargetID, "Cluster: " + d.ClusterID, "Repository: " + d.RepositoryID, "Message: " + d.Message}, "\n")
}

func (m Model) selectedBackupDetails() string {
	rows := selectedBackups(m)
	if len(rows) == 0 {
		return "No backup metadata is available"
	}
	b := rows[min(max(0, m.BackupCursor), len(rows)-1)]
	return strings.Join([]string{"Label: " + b.Label, "Type: " + strings.ToUpper(b.Type), "Repository: " + m.selectedRepository(), "Chain: " + b.ChainState, "Parent: " + b.Prior, "References: " + strings.Join(b.References, ", "), "Issues: " + strings.Join(b.ChainIssues, "; ")}, "\n")
}

func (m Model) selectedRepository() string {
	row, ok := m.selectedRow()
	if !ok {
		return "UNKNOWN"
	}
	return row.Repository
}

func (m Model) selectedResourceJobs() []scheduler.Job {
	if !scheduleIsCurrent(m) || len(m.Schedule.Scenario.Resources) == 0 || len(m.Schedule.Results) == 0 {
		return nil
	}
	resource := m.Schedule.Scenario.Resources[min(max(0, m.ResourceCursor), len(m.Schedule.Scenario.Resources)-1)].ID
	result := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	out := make([]scheduler.Job, 0)
	for i := range result.Jobs {
		if hasResource(result.Jobs[i].Requirements, resource) {
			out = append(out, result.Jobs[i])
		}
	}
	return out
}

func (m Model) validationCount() int {
	if !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
		return 0
	}
	r := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	return len(schedulerFindingLines(m, r))
}

func maxScreenLineWidth(m Model) int {
	width := m.Width
	check := func(values ...string) {
		for _, value := range values {
			width = max(width, len([]rune(value)))
		}
	}
	for _, r := range m.Rows {
		check(r.TargetID, r.Host, r.Site, r.Cluster, r.Stanza, r.Repository, r.NextBackup, r.DataQuality)
	}
	for _, d := range m.Diagnostics {
		check(d.TargetID, d.ClusterID, d.RepositoryID, d.Message)
	}
	for _, r := range m.selectedHistory() {
		check(r.SourceID, r.Provenance, r.Warning)
	}
	return width
}
