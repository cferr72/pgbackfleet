package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
	"pgbackfleet/internal/version"
)

func renderModel(m Model) string {
	// The comparison reads the whole planning input, and one drawing asks for it
	// many times. m is a copy, so the answer lasts for this drawing only.
	current := scheduleIsCurrent(m)
	m.scheduleCurrent = &current
	width, height := m.Width, m.Height
	if width < 1 {
		width = 120
	}
	if height < 1 {
		height = 40
	}
	layout := calculateLayout(width, height)
	if layout.Width < 40 || layout.Height < 8 {
		lines := make([]string, layout.Height)
		if len(lines) > 0 {
			lines[0] = "Terminal too small · resize to at least 40×8"
		}
		return fitScreen(lines, layout.Width, layout.Height)
	}
	mode := "OFFLINE"
	if m.Dataset != nil && m.Dataset.Synthetic {
		mode = "SYNTHETIC DATA · READ ONLY"
	}
	if m.LiveEnabled {
		mode = "LIVE · READ ONLY"
	}
	head := []string{" pgBackFleet  v" + version.Version + "   " + mode, fleetSummary(m)}
	context := strings.ToUpper(m.Screen)
	if m.Screen == "Fleet" {
		context += "   group " + m.Group + " · sort " + m.Sort + " ↑"
	}
	if m.Screen == "Scheduler" || m.Screen == "Resources" {
		context += "   horizon " + m.Horizon + " · strategy " + selectedStrategy(m)
	}
	if filter := cleanFilter(*m.currentFilter()); filter != "" {
		context += "   / " + filter
	}
	if m.Refreshing {
		context += fmt.Sprintf("   · collecting %d/%d", m.RefreshCompleted, m.RefreshTotal)
	}
	if m.Calculating {
		context += "   · calculating schedule"
	}
	if m.RefreshError != "" {
		context += "   · " + m.RefreshError
	}
	if m.LiveEnabled && m.RefreshInterval > 0 {
		last, next := "never", "pending"
		if !m.LastRefreshAt.IsZero() {
			last = m.LastRefreshAt.Local().Format("15:04:05")
		}
		if !m.NextRefreshAt.IsZero() {
			next = m.NextRefreshAt.Local().Format("15:04:05")
		}
		context += "   · last refresh " + last + " · next refresh " + next
	}
	focus := focusLabels(m)
	if m.Focus >= 0 && m.Focus < len(focus) {
		context += "   · focus " + focus[m.Focus]
	}
	head = append(head, context)
	visible := fillViewport(renderScreenViewport(m, layout), layout.ViewportRows, width)
	keys := contextualKeys(m)
	if m.Help {
		keys = screenHelp(m.Screen)
	}
	if m.CalcError != "" {
		keys = "Schedule: " + m.CalcError
	}
	status := "READ ONLY · runtime admission is simulated only; no backup or restore orchestration runs"
	if m.LiveEnabled {
		status = "READ ONLY · live collection · retained observations may be STALE"
	}
	lines := append(head, visible...)
	lines = append(lines, navigationLines(m)...)
	lines = append(lines, keys, status)
	view := fitScreen(lines, layout.Width, layout.Height)
	if m.Color && m.Theme != "mono" {
		rows := strings.Split(view, "\n")
		for i := range rows {
			role := "text"
			switch i {
			case 0:
				role = "title"
			case 1:
				role = "muted"
			case 2:
				role = "active"
			case layout.Height - 2, layout.Height - 1:
				role = "muted"
			}
			if i < layout.HeaderRows || i >= layout.Height-2 {
				rows[i] = m.styleLine(rows[i], role, layout.Width)
			}
		}
		view = strings.Join(rows, "\n")
	}
	return view
}

func fleetSummary(m Model) string {
	targets, repos := map[string]bool{}, map[string]bool{}
	stateByTarget, staleByTarget := map[string]string{}, map[string]bool{}
	rank := map[string]int{"PASS": 1, "WARNING": 2, "FAIL": 3, "UNKNOWN": 4}
	for _, r := range m.Rows {
		targetID := r.TargetID
		if targetID == "" {
			targetID = r.Cluster
		}
		targets[targetID] = true
		repos[r.Repository] = true
		state := strings.ToUpper(r.Policy)
		if rank[state] == 0 {
			state = "UNKNOWN"
		}
		if rank[state] > rank[stateByTarget[targetID]] {
			stateByTarget[targetID] = state
		}
		if strings.Contains(strings.ToUpper(r.Freshness), "STALE") {
			staleByTarget[targetID] = true
		}
	}
	states := map[string]int{"PASS": 0, "WARNING": 0, "FAIL": 0, "UNKNOWN": 0, "STALE": len(staleByTarget)}
	for _, state := range stateByTarget {
		states[state]++
	}
	return fmt.Sprintf("Targets %d · Clusters %d · Repositories %d · Instances %d    PASS %d  WARN %d  FAIL %d  ? %d  STALE %d", len(targets), uniqueClusters(m.Rows), len(repos), len(m.Rows), states["PASS"], states["WARNING"], states["FAIL"], states["UNKNOWN"], states["STALE"])
}

func navigationLines(m Model) []string {
	labels := make([]string, len(navigationItems))
	compact := m.Width < 120
	for i, item := range navigationItems {
		name := item.label
		if compact {
			name = map[string]string{"Scheduler": "Sched", "Resources": "Res", "History": "Hist", "Diagnostics": "Diag"}[item.id]
			if name == "" {
				name = item.label
			}
		}
		label := item.key + " " + name
		activeScreen := m.Screen
		if activeScreen == "Detail" {
			activeScreen = "Fleet"
		}
		if item.id == activeScreen {
			label = "[" + label + "]"
			if m.Color && m.Theme != "mono" {
				label = m.styled(label, "active", true)
			}
		} else if m.Color && m.Theme != "mono" {
			label = m.styled(label, "muted", false)
		}
		labels[i] = label
	}
	if m.Width < 104 {
		return []string{strings.Join(labels[:4], "  "), strings.Join(labels[4:], "  ")}
	}
	return []string{strings.Join(labels, "  ")}
}

func contextualKeys(m Model) string {
	common := "Tab focus · ? help · T theme · q Quit"
	if m.LiveEnabled {
		common = "Tab focus · r refresh · ^C cancel · ? help · T theme · q Quit"
	}
	labels := focusLabels(m)
	focus := ""
	if m.Focus >= 0 && m.Focus < len(labels) {
		focus = labels[m.Focus]
	}
	var local string
	switch m.Screen {
	case "Fleet":
		if focus == "search" {
			local = "Type to filter · Enter apply · Esc clear"
		} else if focus == "target details" {
			local = "↑/↓ scroll details · Enter open target · Esc collapse"
		} else {
			local = "↑↓ select · PgUp/Dn · Home/End · Enter details · / search · s sort · g group"
		}
	case "Backups":
		if focus == "backup details" {
			local = "↑/↓ scroll evidence · ←/→ horizontal · Esc return Fleet"
		} else {
			local = "↑/↓ backup · PgUp/Dn page · Home/End · Enter details · Esc Fleet"
		}
	case "Scheduler":
		switch focus {
		case "strategy":
			local = "↑/↓ strategy · Tab jobs · h horizon · validation stays visible"
		case "selected job":
			local = "↑/↓ scroll selected explanation · Tab validation · dependencies and estimates"
		case "validation findings":
			local = "↑/↓ findings · PgUp/Dn page · Home/End · Tab strategy"
		default:
			local = "↑/↓ job · ←/→ timeline · PgUp/Dn page · Home/End · Tab selected job"
		}
	case "Resources":
		switch focus {
		case "strategy":
			local = "↑/↓ strategy · Tab resources · h horizon"
		case "related jobs":
			local = "↑/↓ related jobs · Enter open in Scheduler · Tab resources"
		default:
			local = "↑/↓ resource · ←/→ timeline · Enter related jobs · Tab strategy"
		}
	case "History":
		if focus == "search" {
			local = "Type to search · Enter apply · Esc clear · a scope · f type"
		} else if focus == "record details" {
			local = "↑/↓ scroll record · Tab table"
		} else {
			local = "↑/↓ record · PgUp/Dn page · Home/End · a scope · f type · / search"
		}
	case "Policy":
		local = "↑/↓ target · Tab policy evidence · PgUp/Dn scroll · observed state only"
	case "PITR":
		local = "↑/↓ target · Tab evidence · inspect metadata; recovery is not inferred"
	case "Diagnostics":
		switch focus {
		case "severity filter":
			local = "↑/↓ severity · Tab results"
		case "diagnostic results":
			local = "↑/↓ result · PgUp/Dn page · Home/End · Tab details · / search · v severity"
		case "search":
			local = "Type to search all diagnostic fields · Enter apply · Esc clear"
		default:
			local = "↑/↓ scroll full details · Tab results"
		}
	}
	if m.Width < 104 {
		compact := "↑↓ move Enter open · Tab focus ? help T theme q Quit"
		switch m.Screen {
		case "Fleet":
			compact = "↑↓ select Enter details / search s sort g group q Quit"
		case "Backups":
			compact = "↑↓ backup Enter details Esc Fleet Tab focus q Quit"
		case "Scheduler":
			compact = "↑↓ select ←→ timeline h horizon Tab focus q Quit"
		case "Resources":
			compact = "↑↓ resource ←→ timeline Enter jobs Tab focus q Quit"
		case "History":
			compact = "↑↓ record Enter detail / search a scope f type q Quit"
		case "Diagnostics":
			compact = "↑↓ results / search v severity Tab focus q Quit"
		}
		if m.LiveEnabled {
			compact = strings.TrimSuffix(compact, "q Quit") + "r refresh ^C cancel q Quit"
		}
		return ansi.Truncate(compact, m.Width, "")
	}
	if local == "" {
		return ansi.Truncate(common, m.Width, "")
	}
	separator := " · "
	local = ansi.Truncate(local, max(0, m.Width-ansi.StringWidth(separator+common)), "")
	return local + separator + common
}

func renderScreenViewport(m Model, layout screenLayout) []string {
	if layout.ViewportRows <= 0 {
		return nil
	}
	if m.Screen == "Fleet" {
		return renderFleetViewport(m, layout)
	}
	if m.Screen == "Backups" {
		return renderBackupsViewport(m, layout)
	}
	if m.Screen == "History" {
		return renderHistoryViewport(m, layout)
	}
	if m.Screen == "Scheduler" {
		return renderSchedulerViewport(m, layout)
	}
	if m.Screen == "Resources" {
		return renderResourcesViewport(m, layout)
	}
	if m.Screen == "Diagnostics" {
		return renderDiagnosticsViewport(m, layout)
	}
	var body strings.Builder
	switch m.Screen {
	case "Detail":
		renderDetail(&body, m)
	case "Backups":
		renderBackups(&body, m)
	case "Scheduler":
		renderScheduler(&body, m)
	case "Resources":
		renderResources(&body, m)
	case "History":
		renderHistory(&body, m)
	case "Policy":
		renderPolicy(&body, m)
	case "PITR":
		renderPITR(&body, m)
	case "Diagnostics":
		renderDiagnostics(&body, m)
	default:
		fmt.Fprintln(&body, "Unknown screen")
	}
	content := strings.Split(strings.TrimSuffix(sanitizeTerminal(body.String()), "\n"), "\n")
	if len(content) == 1 && content[0] == "" {
		content = nil
	}
	idx := screenIndex(m.Screen)
	fixed := fixedContentRows(m.Screen)
	offset := max(0, m.ScrollOffsets[idx])
	if m.Screen == "Backups" {
		offset = max(0, m.BackupOffset)
	} else if m.Screen == "History" {
		offset = max(0, m.HistoryOffset)
	} else if m.Screen == "Scheduler" && m.Focus == 2 {
		offset = max(0, m.ScrollOffsets[idx])
	}
	visible := viewportWindow(content, offset, layout.ViewportRows, fixed)
	if len(content) > layout.ViewportRows {
		first := min(len(content), fixed+offset+1)
		last := min(len(content), first+max(0, layout.ViewportRows-fixed)-1)
		if len(visible) > 0 {
			visible[len(visible)-1] = "↕ " + scrollIndicator(first, last, len(content))
		}
	}
	for i := range visible {
		visible[i] = horizontalView(visible[i], m.Offset, layout.Width)
	}
	return visible
}

func renderDiagnosticsViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	var summary []string
	if scheduleIsCurrent(m) && len(m.Schedule.Results) > 0 {
		result := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
		summary = schedulerOverviewLines(m, result, width)
	}
	rows := m.filteredDiagnostics()
	selected := min(max(0, m.DiagnosticCursor), max(0, len(rows)-1))
	if len(rows) > 0 && m.Focus == 2 && width < 120 {
		content := diagnosticDetailContent(m, rows[selected], width)
		offset := min(max(0, m.ScrollOffsets[screenIndex("Diagnostics")]), max(0, len(content)-height))
		return fillViewport(append(append([]string(nil), summary...), content[offset:]...), height, width)
	}
	if len(rows) == 0 {
		content := append(summary, sectionHeader("Diagnostics", width), "ERROR 0 · WARNING 0 · INFO 0", "No matching diagnostics. Search includes message and identities.")
		return fillViewport(content, height, width)
	}
	counts := map[string]int{}
	for _, d := range m.Diagnostics {
		counts[d.Severity]++
	}
	countsLine := fmt.Sprintf("ERROR %d · WARNING %d · INFO %d · filtered %d/%d · v cycles severity · / searches all fields", counts["ERROR"], counts["WARNING"], counts["INFO"], len(rows), len(m.Diagnostics))
	listHeader := "SEV      COMPONENT             CODE                     TARGET / CLUSTER       REPOSITORY"
	if width >= 120 {
		leftWidth := (width - 3) * 58 / 100
		rightWidth := width - leftWidth - 3
		listHeader = "SEV      COMPONENT       CODE / TARGET"
		contentRows := max(1, height-3-len(summary))
		listRows := make([]string, contentRows)
		listRows[0] = sectionHeader("Results · "+scrollIndicator(m.DiagnosticOffset+1, min(len(rows), m.DiagnosticOffset+contentRows-1), len(rows)), leftWidth)
		if contentRows > 1 {
			listRows[1] = ansi.Truncate(listHeader, leftWidth, "")
		}
		visibleCount := max(0, contentRows-2)
		start := max(0, min(m.DiagnosticOffset, max(0, len(rows)-visibleCount)))
		if selected < start {
			start = selected
		} else if selected >= start+visibleCount && visibleCount > 0 {
			start = selected - visibleCount + 1
		}
		for i := 0; i < visibleCount && start+i < len(rows); i++ {
			d := rows[start+i]
			line := fmt.Sprintf("%-8s %-14.14s %-18.18s %s", d.Severity, d.Source, d.Code, d.ClusterID)
			if start+i == selected {
				line = "› " + line
			}
			line = ansi.Truncate(line, leftWidth, "")
			listRows[i+2] = styleDiagnosticRow(m, line, d.Severity)
		}
		detail := diagnosticDetailLines(m, rows[selected], rightWidth, contentRows)
		out := append([]string(nil), summary...)
		out = append(out, sectionHeader("Diagnostics", width), ansi.Truncate(countsLine, width, ""), "")
		for i := 0; i < contentRows; i++ {
			left := listRows[i]
			right := ""
			if i < len(detail) {
				right = detail[i]
			}
			left = ansi.Truncate(left, leftWidth, "")
			left += strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(left)))
			out = append(out, left+" │ "+ansi.Truncate(right, rightWidth, ""))
		}
		return fillViewport(out, height, width)
	}
	availableHeight := max(1, height-len(summary))
	detailRows := min(7, max(0, availableHeight-4))
	listHeight := max(1, availableHeight-4-detailRows)
	start := max(0, min(m.DiagnosticOffset, max(0, len(rows)-listHeight)))
	if selected < start {
		start = selected
	} else if selected >= start+listHeight {
		start = selected - listHeight + 1
	}
	content := append([]string(nil), summary...)
	content = append(content, sectionHeader("Diagnostics", width), ansi.Truncate(countsLine, width, ""), listHeader)
	for i := 0; i < listHeight && start+i < len(rows); i++ {
		d := rows[start+i]
		line := fmt.Sprintf("%-7s %-18.18s %-22.22s %-18.18s %-12.12s", d.Severity, d.Source, d.Code, d.ClusterID, d.RepositoryID)
		if start+i == selected {
			line = "› " + line
		}
		content = append(content, styleDiagnosticRow(m, ansi.Truncate(line, width, ""), d.Severity))
	}
	content = append(content, "Results "+scrollIndicator(start+1, min(len(rows), start+listHeight), len(rows)))
	content = append(content, diagnosticDetailLines(m, rows[selected], width, detailRows)...)
	return fillViewport(content, height, width)
}

func styleDiagnosticRow(m Model, row, severity string) string {
	return m.styled(row, map[string]string{"ERROR": "fail", "WARNING": "warning", "INFO": "muted"}[severity], severity == "ERROR")
}

func diagnosticDetailContent(m Model, d Diagnostic, width int) []string {
	fields := []string{sectionHeader("Selected diagnostic", width), "Severity: " + ansi.Strip(m.statusBadge(d.Severity)), "Source: " + sanitizeTerminal(d.Source), "Code: " + sanitizeTerminal(d.Code), "Target: " + fallback(sanitizeTerminal(d.TargetID), "UNKNOWN"), "Cluster: " + fallback(sanitizeTerminal(d.ClusterID), "UNKNOWN"), "Repository: " + fallback(sanitizeTerminal(d.RepositoryID), "UNKNOWN"), "Message:"}
	fields = append(fields, wrapWords(sanitizeTerminal(d.Message), max(1, width-2))...)
	return fields
}

func diagnosticDetailLines(m Model, d Diagnostic, width, height int) []string {
	if height <= 0 {
		return nil
	}
	content := diagnosticDetailContent(m, d, width)
	offset := min(max(0, m.ScrollOffsets[screenIndex("Diagnostics")]), max(0, len(content)-height))
	return fillViewport(content[offset:], height, width)
}

func fixedContentRows(screen string) int {
	switch screen {
	case "Backups", "History", "Policy", "Scheduler", "Resources", "Diagnostics":
		return 1
	default:
		return 0
	}
}

func viewportWindow(content []string, offset, height, fixed int) []string {
	if height <= 0 {
		return nil
	}
	if fixed > len(content) {
		fixed = len(content)
	}
	bodyHeight := max(0, height-fixed)
	maxOffset := max(0, len(content)-fixed-bodyHeight)
	offset = min(max(0, offset), maxOffset)
	out := append([]string(nil), content[:fixed]...)
	end := min(len(content), fixed+offset+bodyHeight)
	out = append(out, content[fixed+offset:end]...)
	for len(out) < height {
		out = append(out, "")
	}
	return out
}

func renderFleetViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	rows := m.visibleRowIndexes()
	if width < 120 {
		return renderFleetTable(m, rows, width, height)
	}
	leftWidth := (width - 3) * 58 / 100
	rightWidth := width - leftWidth - 3
	left := renderFleetTable(m, rows, leftWidth, height)
	panel := fleetDetailsLines(m, rows, rightWidth, height)
	out := make([]string, height)
	for i := 0; i < height; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(panel) {
			r = panel[i]
		}
		l = ansi.Truncate(l, leftWidth, "")
		if n := ansi.StringWidth(l); n < leftWidth {
			l += strings.Repeat(" ", leftWidth-n)
		}
		out[i] = l + " │ " + ansi.Truncate(r, rightWidth, "")
	}
	return out
}

func renderFleetTable(m Model, rows []int, width, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(rows) == 0 {
		return fillViewport([]string{sectionHeader("Fleet", width), "No observations match the current filter.", "Missing evidence remains UNKNOWN."}, height, width)
	}
	header := "HOST       CLUSTER        REPOSITORY  FULL     DIFF     STATUS"
	if width >= 75 {
		header = "HOST       CLUSTER        REPOSITORY  FULL     DIFF     CHAIN      STATE    FRESH"
	}
	available := max(0, height-3) // two fixed headers and the row/count footer
	start := max(0, min(m.FleetOffset, len(rows)-1))
	selected := min(max(0, m.Cursor), len(rows)-1)
	var end int
	for {
		used, previous := 0, ""
		end = start
		for i := start; i < len(rows); i++ {
			group := sanitizeTerminal(groupValue(m.Rows[rows[i]], m.Group))
			if i == start || group != previous {
				used++
			}
			if used+1 > available {
				break
			}
			used++
			previous, end = group, i+1
		}
		if selected < start {
			start = selected
			continue
		}
		if selected >= end && start < selected {
			start++
			continue
		}
		break
	}
	content := []string{sectionHeader("Fleet · grouped target/repository instances", width), header}
	previous := ""
	for i := start; i < end; i++ {
		row := m.Rows[rows[i]]
		group := sanitizeTerminal(groupValue(row, m.Group))
		if i == start || group != previous {
			content = append(content, "· "+m.Group+": "+group)
		}
		mark := " "
		if i == selected {
			mark = "›"
		}
		full, diff := shortAge(m, row.LatestFull), shortAge(m, row.LatestDiff)
		chain, fresh := sanitizeTerminal(row.Chain), sanitizeTerminal(row.Freshness)
		host, cluster, repository := sanitizeTerminal(row.Host), sanitizeTerminal(row.Cluster), sanitizeTerminal(row.Repository)
		if width < 75 {
			content = append(content, fmt.Sprintf("%s %-8.8s %-12.12s %-8.8s %-7s %-7s %s", mark, host, cluster, repository, full, diff, m.statusBadge(row.Policy)))
		} else {
			if strings.EqualFold(fresh, "stale") {
				fresh = "STALE"
			}
			line := fmt.Sprintf("%s %-8.8s %-13.13s %-10.10s %-8s %-8s %-10s %-8s %-6s", mark, host, cluster, repository, full, diff, m.styled(chain, statusRole(chain), false), m.statusBadge(row.Policy), m.styled(fresh, statusRole(fresh), false))
			content = append(content, line)
		}
		previous = group
	}
	content = append(content, fmt.Sprintf("› %d instances · %d targets · %d clusters · %d repositories · rows %s", len(rows), uniqueTargetsAt(m, rows), uniqueClustersAt(m, rows), uniqueRepositoriesAt(m, rows), scrollIndicator(start+1, end, len(rows))))
	return fillViewport(content, height, width)
}

func fillViewport(lines []string, height, width int) []string {
	if len(lines) > height {
		lines = lines[:height]
	}
	out := make([]string, height)
	for i := range out {
		if i < len(lines) {
			out[i] = ansi.Truncate(lines[i], width, "")
		}
	}
	return out
}

func shortAge(m Model, s string) string {
	s = sanitizeTerminal(s)
	if s == "" || s == "UNKNOWN" {
		return "?"
	}
	if t, err := time.Parse("01-02 15:04", s); err == nil {
		if m.Dataset != nil && !m.Dataset.Now.IsZero() {
			now := m.Dataset.Now
			t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC)
			if t.After(now) {
				t = t.AddDate(-1, 0, 0)
			}
			return friendlyDuration(now.Sub(t))
		}
		return t.Format("01-02 15:04")
	}
	return s
}

func uniqueTargetsAt(m Model, indexes []int) int {
	seen := map[string]bool{}
	for _, i := range indexes {
		r := m.Rows[i]
		id := r.TargetID
		if id == "" {
			id = r.Cluster
		}
		seen[id] = true
	}
	return len(seen)
}
func uniqueClustersAt(m Model, indexes []int) int {
	seen := map[string]bool{}
	for _, i := range indexes {
		seen[m.Rows[i].Cluster] = true
	}
	return len(seen)
}
func uniqueRepositoriesAt(m Model, indexes []int) int {
	seen := map[string]bool{}
	for _, i := range indexes {
		seen[m.Rows[i].Repository] = true
	}
	return len(seen)
}

func uniqueTargets(rows []FleetRow) int {
	seen := map[string]bool{}
	for _, row := range rows {
		id := row.TargetID
		if id == "" {
			id = row.Cluster
		}
		seen[id] = true
	}
	return len(seen)
}

func uniqueRepositories(rows []FleetRow) int {
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.Repository] = true
	}
	return len(seen)
}

func renderBackupsViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	backups := selectedBackups(m)
	if len(backups) == 0 {
		return fillViewport([]string{sectionHeader("Backup inventory", width), "No backup metadata is available for the selected repository.", "Evidence remains UNKNOWN; no chain or recoverability claim is inferred."}, height, width)
	}
	if width >= 120 {
		leftWidth := (width - 3) * 56 / 100
		rightWidth := width - leftWidth - 3
		listRows := max(0, height-3)
		start := max(0, min(m.BackupOffset, max(0, len(backups)-max(1, listRows-3))))
		if m.BackupCursor < start {
			start = m.BackupCursor
		} else if m.BackupCursor >= start+max(1, listRows-3) {
			start = m.BackupCursor - max(1, listRows-3) + 1
		}
		row, _, _ := m.selectedObservation()
		left := []string{sectionHeader("Backup inventory", leftWidth), "Cluster " + sanitizeTerminal(row.Cluster) + " · repository " + sanitizeTerminal(row.Repository), "TYPE  LABEL                 COMPLETED          AGE    DURATION SIZE"}
		for i := 0; i < listRows-3 && start+i < len(backups); i++ {
			b := backups[start+i]
			line := backupTableRow(m, b)
			if start+i == m.BackupCursor {
				line = "› " + line
			}
			left = append(left, ansi.Truncate(line, leftWidth, ""))
		}
		left = append(left, "Rows "+scrollIndicator(start+1, min(len(backups), start+listRows-3), len(backups)))
		right := backupDetailsLines(m, backups, rightWidth, height)
		out := make([]string, height)
		for i := range out {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			l = ansi.Truncate(l, leftWidth, "")
			l += strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(l)))
			out[i] = l + " │ " + ansi.Truncate(r, rightWidth, "")
		}
		return out
	}
	row, _, _ := m.selectedObservation()
	listHeight := max(1, height-10)
	start := max(0, min(m.BackupOffset, max(0, len(backups)-listHeight)))
	if m.BackupCursor < start {
		start = m.BackupCursor
	} else if m.BackupCursor >= start+listHeight {
		start = m.BackupCursor - listHeight + 1
	}
	content := []string{sectionHeader("Backup inventory", width), "Cluster " + sanitizeTerminal(row.Cluster) + " · repository " + sanitizeTerminal(row.Repository) + " · target " + sanitizeTerminal(row.TargetID), "TYPE  LABEL                         COMPLETED          AGE    DURATION SIZE       CHAIN"}
	for i := 0; i < listHeight && start+i < len(backups); i++ {
		line := backupTableRow(m, backups[start+i])
		if start+i == m.BackupCursor {
			line = "› " + line
		}
		content = append(content, ansi.Truncate(line, width, ""))
	}
	content = append(content, "Rows "+scrollIndicator(start+1, min(len(backups), start+listHeight), len(backups)))
	content = append(content, backupDetailsLines(m, backups, width, min(6, height-listHeight-3))...)
	return fillViewport(content, height, width)
}

func backupTableRow(m Model, b metadata.Backup) string {
	completed := "UNKNOWN"
	if b.Stop != nil {
		completed = b.Stop.UTC().Format("01-02 15:04")
	}
	age := "UNKNOWN"
	if b.Stop != nil && m.Dataset != nil {
		age = friendlyDuration(m.Dataset.Now.Sub(*b.Stop))
	}
	duration := "UNKNOWN"
	if b.Start != nil && b.Stop != nil {
		duration = friendlyDuration(b.Stop.Sub(*b.Start))
	}
	typ := m.backupTypeBadge(b.Type)
	parents := make(map[string]string, len(selectedBackups(m)))
	backups := selectedBackups(m)
	for _, backup := range backups {
		parents[backup.Label] = backup.Prior
	}
	indent := treeIndent(b, parents, backups)
	backupSize := sizeText(b.Size)
	if b.RepositorySize != nil {
		backupSize += " / " + sizeText(b.RepositorySize)
	}
	state := backupResultBadge(m, b)
	return fmt.Sprintf("%-6s %s%-27.27s %-18s %-7s %-8s %-10s %s", typ, sanitizeTerminal(indent), sanitizeTerminal(b.Label), completed, age, duration, backupSize, state)
}

func backupDetailsLines(m Model, backups []metadata.Backup, width, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(backups) == 0 {
		return fillViewport([]string{"No selected backup"}, height, width)
	}
	b := backups[min(max(0, m.BackupCursor), len(backups)-1)]
	content := []string{sectionHeader("Selected backup", width), "Label: " + sanitizeTerminal(b.Label), "Type: " + strings.ToUpper(sanitizeTerminal(b.Type)), "Repository: " + fallback(sanitizeTerminal(m.selectedRepository()), "UNKNOWN"), "Completion: UNKNOWN", "Duration: UNKNOWN · Database size: " + sizeText(b.Size), "Repository size: " + sizeText(b.RepositorySize), "Backup status: " + backupResultBadge(m, b) + " · chain: " + m.statusBadge(b.ChainState)}
	if b.Stop != nil {
		content[4] = "Completion: " + b.Stop.UTC().Format(time.RFC3339) + " · age " + backupTableAge(m, b)
	}
	if b.Start != nil && b.Stop != nil {
		content[5] = "Duration: " + friendlyDuration(b.Stop.Sub(*b.Start)) + " · Database size: " + sizeText(b.Size)
	}
	if b.Prior != "" {
		content = append(content, "Parent backup: "+sanitizeTerminal(b.Prior))
		found := false
		for _, parent := range backups {
			if parent.Label == b.Prior {
				found = true
				break
			}
		}
		if !found {
			content = append(content, "Dependency evidence: UNKNOWN · referenced parent is not present in this inventory")
		}
	} else if strings.EqualFold(b.Type, "full") {
		content = append(content, "Dependency: none declared for this FULL")
	} else {
		content = append(content, "Dependency: UNKNOWN · no parent reference supplied")
	}
	content = append(content, "References: "+fallback(sanitizeTerminal(strings.Join(b.References, ", ")), "UNKNOWN"))
	content = append(content, "WAL: "+fallback(sanitizeTerminal(b.ArchiveStart), "UNKNOWN")+" .. "+fallback(sanitizeTerminal(b.ArchiveStop), "UNKNOWN"))
	if len(b.ChainIssues) > 0 {
		content = append(content, wrapWords("Chain issues: "+sanitizeTerminal(strings.Join(b.ChainIssues, "; ")), width)...)
	}
	content = append(content, "Metadata consistency does not establish repository integrity or recoverability.")
	wrapped := make([]string, 0, len(content))
	for _, line := range content {
		if ansi.StringWidth(line) > width {
			wrapped = append(wrapped, wrapWords(ansi.Strip(line), max(1, width))...)
		} else {
			wrapped = append(wrapped, line)
		}
	}
	content = wrapped
	offset := max(0, m.ScrollOffsets[screenIndex("Backups")])
	maxOffset := max(0, len(content)-height)
	offset = min(offset, maxOffset)
	return fillViewport(content[offset:], height, width)
}

func backupTableAge(m Model, b metadata.Backup) string {
	if b.Stop == nil || m.Dataset == nil {
		return "UNKNOWN"
	}
	return friendlyDuration(m.Dataset.Now.Sub(*b.Stop))
}

func backupResultBadge(m Model, b metadata.Backup) string {
	if b.Error == nil {
		return m.statusBadge("UNKNOWN")
	}
	if *b.Error {
		return m.statusBadge("FAIL")
	}
	return m.statusBadge("PASS")
}

func renderHistoryViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	rows := m.filteredHistory()
	if len(rows) == 0 {
		message := "No history rows match this scope and search."
		if m.Dataset == nil || len(m.Dataset.Records) == 0 {
			message = "History evidence is insufficient; no trend is fabricated."
		}
		return fillViewport([]string{sectionHeader("Backup history", width), message}, height, width)
	}
	selected := min(max(0, m.HistoryCursor), len(rows)-1)
	if width >= 120 {
		leftWidth := (width - 3) * 58 / 100
		rightWidth := width - leftWidth - 3
		listHeight := max(0, height-3)
		visibleCount := max(0, listHeight-3)
		start := max(0, min(m.HistoryOffset, max(0, len(rows)-visibleCount)))
		if selected < start {
			start = selected
		} else if selected >= start+visibleCount && visibleCount > 0 {
			start = selected - visibleCount + 1
		}
		left := []string{sectionHeader("Backup history", leftWidth), "TYPE  CLUSTER          REPOSITORY  COMPLETED          AGE    DURATION SIZE", "Scope: " + historyScope(m) + " · SQLite synthetic=" + fmt.Sprint(m.Dataset != nil && m.Dataset.Synthetic) + " · samples " + fmt.Sprint(len(rows))}
		for i := 0; i < visibleCount && start+i < len(rows); i++ {
			line := historyTableRow(m, rows[start+i])
			if start+i == selected {
				line = "› " + line
			}
			left = append(left, ansi.Truncate(line, leftWidth, ""))
		}
		left = append(left, "Rows "+scrollIndicator(start+1, min(len(rows), start+visibleCount), len(rows)))
		detail := historyDetailLines(m, rows[selected], rightWidth, height)
		out := make([]string, height)
		for i := range out {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(detail) {
				r = detail[i]
			}
			l = ansi.Truncate(l, leftWidth, "")
			l += strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(l)))
			out[i] = l + " │ " + ansi.Truncate(r, rightWidth, "")
		}
		return out
	}
	detailRows := min(6, max(0, height-5))
	listHeight := max(1, height-4-detailRows)
	start := max(0, min(m.HistoryOffset, max(0, len(rows)-listHeight)))
	if selected < start {
		start = selected
	} else if selected >= start+listHeight {
		start = selected - listHeight + 1
	}
	content := []string{sectionHeader("Backup history", width), "Scope: " + historyScope(m) + " · SQLite synthetic=" + fmt.Sprint(m.Dataset != nil && m.Dataset.Synthetic) + " · records " + fmt.Sprint(len(rows)) + " · selected " + fmt.Sprint(selected+1), "TYPE  CLUSTER        REPOSITORY COMPLETED       AGE    DURATION SIZE"}
	for i := 0; i < listHeight && start+i < len(rows); i++ {
		line := historyTableRow(m, rows[start+i])
		if start+i == selected {
			line = "› " + line
		}
		content = append(content, ansi.Truncate(line, width, ""))
	}
	content = append(content, "Rows "+scrollIndicator(start+1, min(len(rows), start+listHeight), len(rows)))
	content = append(content, historyDetailLines(m, rows[selected], width, detailRows)...)
	return fillViewport(content, height, width)
}

func historyScope(m Model) string {
	if m.HistoryAll {
		return "all clusters"
	}
	row, ok := m.selectedRow()
	if !ok {
		return "selected target/repository"
	}
	return row.Cluster + " / " + row.Repository
}

func historyTableRow(m Model, r history.Record) string {
	done := "UNKNOWN"
	age := "UNKNOWN"
	if r.CompletedAt != nil {
		done = r.CompletedAt.UTC().Format("01-02 15:04")
		if m.Dataset != nil {
			age = friendlyDuration(m.Dataset.Now.Sub(*r.CompletedAt))
		}
	}
	state := "UNKNOWN"
	if r.ErrorValue != nil {
		if *r.ErrorValue {
			state = "FAIL"
		} else {
			state = "PASS"
		}
	}
	duration, size := "UNKNOWN", "UNKNOWN"
	if r.Duration > 0 {
		duration = friendlyDuration(r.Duration)
	}
	if r.SizeBytes > 0 {
		size = sizeText(&r.SizeBytes)
	}
	return fmt.Sprintf("%-6s %-15.15s %-10.10s %-16s %-7s %-9s %-9s %s", m.backupTypeBadge(r.BackupType), sanitizeTerminal(r.ClusterID), sanitizeTerminal(r.RepositoryID), done, age, duration, size, m.statusBadge(state))
}

func historyDetailLines(m Model, r history.Record, width, height int) []string {
	if height <= 0 {
		return nil
	}
	content := historyDetailContent(m, r, width)
	offset := max(0, m.ScrollOffsets[screenIndex("History")])
	maxOffset := max(0, len(content)-height)
	offset = min(offset, maxOffset)
	return fillViewport(content[offset:], height, width)
}

func historyDetailContent(m Model, r history.Record, width int) []string {
	content := []string{sectionHeader("Selected history record", width), "Backup: " + sanitizeTerminal(r.Label), "Type: " + strings.ToUpper(sanitizeTerminal(r.BackupType)), "Target: " + sanitizeTerminal(r.TargetID), "Cluster: " + sanitizeTerminal(r.ClusterID), "Repository: " + sanitizeTerminal(r.RepositoryID), "Completed: UNKNOWN"}
	if r.CompletedAt != nil {
		content[6] = "Completed: " + r.CompletedAt.UTC().Format(time.RFC3339) + " · age " + historyTableAge(m, r)
	}
	content = append(content, "Duration: "+friendlyDuration(r.Duration)+" · size "+sizeText(&r.SizeBytes))
	content = append(content, "State: "+historyErrorBadge(m, r)+" · collection: "+sanitizeTerminal(r.CollectionState))
	content = append(content, "Provenance: "+sanitizeTerminal(r.Provenance)+" · source: "+sanitizeTerminal(r.Source)+" / "+sanitizeTerminal(r.SourceID))
	content = append(content, wrapWords("Quality: "+sanitizeTerminal(r.Warning), width)...)
	if m.Dataset != nil {
		if target, ok := historyTarget(m, r.TargetID); ok {
			for _, typ := range []string{"full", "diff", "incr"} {
				policy := m.Dataset.Config.Policies[target.Policy]
				estimate := history.EstimateFromRecords(m.Dataset.Records, r.ClusterID, r.RepositoryID, typ, m.Dataset.Now, history.P90, historyFallback(policy, typ), 0)
				content = append(content, fmt.Sprintf("estimate %s: %s · %d samples · %s", typ, friendlyDuration(estimate.Duration), estimate.Observations, fallback(string(estimate.Method), "UNKNOWN")))
			}
		}
	}
	for _, typ := range []string{"full", "diff", "incr"} {
		durations, sizes := historySeries(m, typ)
		content = append(content, fmt.Sprintf("%s duration (%d samples) %s", strings.ToUpper(typ), len(durations), sparkline(durations, max(2, width-35), m.Theme == "mono")))
		content = append(content, fmt.Sprintf("%s size (%d samples) %s", strings.ToUpper(typ), len(sizes), sparkline(sizes, max(2, width-35), m.Theme == "mono")))
	}
	wrapped := make([]string, 0, len(content))
	for _, line := range content {
		wrapped = append(wrapped, wrapWords(ansi.Strip(line), max(1, width))...)
	}
	return wrapped
}

func historyTarget(m Model, targetID string) (config.Target, bool) {
	if m.Dataset == nil {
		return config.Target{}, false
	}
	for _, target := range m.Dataset.Config.Targets {
		if target.ID == targetID {
			return target, true
		}
	}
	return config.Target{}, false
}

func historyFallback(p config.Policy, typ string) time.Duration {
	value := p.FallbackDuration
	_ = typ
	d, _ := time.ParseDuration(value)
	return d
}

func historyTableAge(m Model, r history.Record) string {
	if r.CompletedAt == nil || m.Dataset == nil {
		return "UNKNOWN"
	}
	return friendlyDuration(m.Dataset.Now.Sub(*r.CompletedAt))
}
func historyErrorBadge(m Model, r history.Record) string {
	if r.ErrorValue == nil {
		return m.statusBadge("UNKNOWN")
	}
	if *r.ErrorValue {
		return m.statusBadge("FAIL")
	}
	return m.statusBadge("PASS")
}

func historySeries(m Model, typ string) ([]float64, []float64) {
	if m.Dataset == nil {
		return nil, nil
	}
	durations, sizes := []float64{}, []float64{}
	selected, ok := m.selectedRow()
	for _, r := range m.Dataset.Records {
		if r.BackupType != typ || r.Duration <= 0 || r.SizeBytes <= 0 {
			continue
		}
		if !m.HistoryAll && ok && (r.ClusterID != selected.Cluster || r.RepositoryID != selected.Repository) {
			continue
		}
		durations = append(durations, float64(r.Duration.Seconds()))
		sizes = append(sizes, float64(r.SizeBytes))
	}
	return durations, sizes
}

func friendlyDuration(d time.Duration) string {
	if d < 0 {
		return "in future"
	}
	days := int(d / (24 * time.Hour))
	d %= 24 * time.Hour
	hours := int(d / time.Hour)
	d %= time.Hour
	minutes := int(d / time.Minute)
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func fleetDetailsLines(m Model, rows []int, width, height int) []string {
	inner := max(1, width-4)
	focus := "Selected target"
	if m.Focus == 2 {
		focus = "Selected target · FOCUSED"
	}
	content := []string{sectionHeader(focus, inner)}
	var r FleetRow
	ok := len(rows) > 0 && m.Cursor >= 0 && m.Cursor < len(rows)
	if ok {
		r = m.Rows[rows[m.Cursor]]
	}
	if !ok {
		content = append(content, "No target selected")
	} else {
		content = append(content, wrapWords("Target: "+fallback(sanitizeTerminal(r.TargetID), "UNKNOWN"), inner)...)
		content = append(content, wrapWords("Cluster: "+fallback(sanitizeTerminal(r.Cluster), "UNKNOWN"), inner)...)
		content = append(content, wrapWords("Host/site: "+sanitizeTerminal(r.Host)+" / "+sanitizeTerminal(r.Site), inner)...)
		content = append(content, wrapWords("Repository: "+sanitizeTerminal(r.Repository)+" · stanza: "+sanitizeTerminal(r.Stanza), inner)...)
		content = append(content, fmt.Sprintf("PostgreSQL %s · %s", fallback(r.PG, "UNKNOWN"), r.Criticality))
		content = append(content, "Backups: FULL "+shortAge(m, r.LatestFull)+" · DIFF "+shortAge(m, r.LatestDiff)+" · INCR "+shortAge(m, r.LatestIncr))
		content = append(content, wrapWords("Next: "+friendlyNext(r.NextBackup), inner)...)
		content = append(content, "Policy: "+m.statusBadge(r.Policy)+" · chain: "+m.statusBadge(r.Chain))
		content = append(content, "Freshness: "+m.statusBadge(freshnessState(r.Freshness)))
		content = append(content, wrapWords("Metadata: "+fallback(sanitizeTerminal(r.DataQuality), "UNKNOWN"), inner)...)
		state := "idle"
		if m.Refreshing {
			state = fmt.Sprintf("collecting %d/%d", m.RefreshCompleted, m.RefreshTotal)
		}
		content = append(content, "Collection: "+state)
		for _, d := range m.Diagnostics {
			if d.TargetID == r.TargetID || d.ClusterID == r.Cluster {
				content = append(content, wrapWords("Diagnostic "+d.Severity+": "+d.Message, inner)...)
				break
			}
		}
	}
	panelHeight := max(0, height-2)
	if m.Focus == 2 {
		offset := max(0, m.ScrollOffsets[screenIndex("Fleet")])
		offset = min(offset, max(0, len(content)-panelHeight))
		content = content[offset:]
	}
	out := make([]string, height)
	if height == 0 {
		return nil
	}
	out[0] = "┌" + strings.Repeat("─", max(0, width-2)) + "┐"
	for i := 1; i < height-1; i++ {
		line := ""
		if i-1 < len(content) {
			line = content[i-1]
		}
		out[i] = "│ " + ansi.Truncate(line, inner, "") + strings.Repeat(" ", max(0, inner-ansi.StringWidth(ansi.Truncate(line, inner, "")))) + " │"
	}
	if height > 1 {
		out[height-1] = "└" + strings.Repeat("─", max(0, width-2)) + "┘"
	}
	return out
}

func fallback(value, empty string) string {
	if strings.TrimSpace(value) == "" {
		return empty
	}
	return value
}

func freshnessState(value string) string {
	if strings.Contains(strings.ToUpper(value), "STALE") {
		return "STALE"
	}
	if value == "" || value == "UNKNOWN" {
		return "UNKNOWN"
	}
	return "PASS"
}

func friendlyNext(value string) string {
	if strings.Contains(strings.ToLower(value), "overdue") {
		return "OVERDUE"
	}
	return value
}

func navigationBar(m Model) string {
	return strings.Join(navigationLines(m), "\n")
}

func lineRole(line string) string {
	return statusRole(line)
}

func selectedStrategy(m Model) string {
	if !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
		return "pending"
	}
	return m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)].Name
}

func fitScreen(lines []string, width, height int) string {
	if width < 1 || height < 1 {
		return ""
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
func sanitizeTerminal(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s)
}
func screenHelp(screen string) string {
	switch screen {
	case "Fleet":
		return "↑/↓ select row · Enter details · / search · s sort · g group · ←/→ horizontal scroll"
	case "Detail":
		return "Esc returns to Fleet · F2 opens selected row backups"
	case "Backups":
		return "↑/↓ select backup · F1 Fleet · F2 Backups · ←/→ horizontal scroll"
	case "Scheduler":
		return "↑/↓ job explanation · Tab compare strategy · h horizon · Ctrl-C cancel · / filter"
	case "Resources":
		return "↑/↓ select shared resource · Tab strategy · h horizon · Ctrl-C cancel"
	case "History":
		return "a all/selected scope · f backup type · / filter host/cluster/repository/source"
	case "Policy":
		return "↑/↓ select target · / filter · review requirement, evidence, state and due time"
	case "PITR":
		return "↑/↓ select target · inspect observed WAL endpoints and references; recovery is not inferred"
	case "Diagnostics":
		return "v severity filter · / text filter · ↑/↓ select target"
	default:
		return "1-8/F1-F8 screens · ? help · q quit"
	}
}
func horizontalView(s string, offset, width int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if offset >= ansi.StringWidth(line) {
			lines[i] = ""
			continue
		}
		lines[i] = ansi.Cut(line, offset, offset+width)
	}
	return strings.Join(lines, "\n")
}
func uniqueClusters(rows []FleetRow) int {
	s := map[string]bool{}
	for _, r := range rows {
		s[r.Cluster] = true
	}
	return len(s)
}
func renderDetail(b *strings.Builder, m Model) {
	r, ok := m.selectedRow()
	if !ok {
		fmt.Fprintln(b, "No selected cluster")
		return
	}
	fmt.Fprintf(b, "Target %s · host %s · site %s · cluster %s · stanza %s\nRepository %s · PostgreSQL %s · criticality %s\nLatest FULL %s · DIFF %s · INCR %s · next %s · P90 estimate %s\nChain %s · policy %s · observation %s · quality %s\n", r.TargetID, r.Host, r.Site, r.Cluster, r.Stanza, r.Repository, r.PG, r.Criticality, r.LatestFull, r.LatestDiff, r.LatestIncr, r.NextBackup, r.Duration, r.Chain, r.Policy, r.Freshness, r.DataQuality)
	fmt.Fprintln(b, "Press Esc to return; F2 opens this row's backup inventory.")
}
func renderBackups(b *strings.Builder, m Model) {
	r, o, ok := m.selectedObservation()
	if !ok {
		fmt.Fprintln(b, "Select a fleet row first.")
		return
	}
	fmt.Fprintf(b, "Cluster %s · repository %s · target %s\n", r.Cluster, r.Repository, r.TargetID)
	if o == nil {
		fmt.Fprintln(b, "Backup metadata: UNKNOWN (no observation)")
		return
	}
	fmt.Fprintf(b, "Observed %s · generation=%s · chain=%s\n", o.ObservedAt.Format(time.RFC3339), oGeneration(o), o.ChainState)
	backups := selectedBackups(m)
	parents := map[string]string{}
	for _, x := range backups {
		parents[x.Label] = x.Prior
	}
	startAt := min(max(0, m.BackupOffset), max(0, len(backups)-1))
	endAt := min(len(backups), startAt+max(1, m.Height-14))
	for i := startAt; i < endAt; i++ {
		x := backups[i]
		indent := treeIndent(x, parents, backups)
		start, stop := "UNKNOWN", "UNKNOWN"
		duration := "UNKNOWN"
		if x.Start != nil {
			start = x.Start.Format("2006-01-02 15:04")
		}
		if x.Stop != nil {
			stop = x.Stop.Format("2006-01-02 15:04")
		}
		if x.Start != nil && x.Stop != nil {
			duration = x.Stop.Sub(*x.Start).Round(time.Second).String()
		}
		mark := " "
		if i == m.BackupCursor {
			mark = ">"
		}
		fmt.Fprintf(b, "%s%s%s %-4s start=%s stop=%s duration=%s size=%s refs=%s archive=%s..%s\n", mark, indent, x.Label, strings.ToUpper(x.Type), start, stop, duration, sizeText(x.Size), strings.Join(x.References, ","), x.ArchiveStart, x.ArchiveStop)
		if x.ChainState != "CONSISTENT" || len(x.ChainIssues) > 0 {
			fmt.Fprintf(b, "%s  WARNING chain=%s %s\n", indent, x.ChainState, strings.Join(x.ChainIssues, "; "))
		}
	}
	fmt.Fprintf(b, "showing backups %d–%d of %d\n", startAt+1, endAt, len(backups))
	fmt.Fprintln(b, "Metadata consistency does not establish repository integrity or recoverability.")
}
func treeIndent(x metadata.Backup, parents map[string]string, all []metadata.Backup) string {
	if x.Type == "full" {
		return ""
	}
	depth := 0
	p := x.Prior
	seen := map[string]bool{}
	for p != "" && !seen[p] {
		seen[p] = true
		depth++
		p = parents[p]
	}
	if depth < 1 {
		depth = 1
	}
	return strings.Repeat("  ", depth) + "└─ "
}
func sizeText(v *int64) string {
	if v == nil {
		return "UNKNOWN"
	}
	return fmt.Sprintf("%.1f GiB", float64(*v)/(1<<30))
}
func renderSchedulerViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	if !scheduleIsCurrent(m) {
		message := "Schedule pending; no projection is displayed as evidence."
		if m.Calculating {
			message = "Calculating advisory schedule · navigation remains available · Ctrl-C cancels."
		}
		return fillViewport([]string{sectionHeader("Scheduler", width), "ADVISORY · no jobs are executed", message}, height, width)
	}
	if len(m.Schedule.Results) == 0 {
		return fillViewport([]string{sectionHeader("Scheduler", width), "No strategy results are available."}, height, width)
	}
	strategy := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	decisions := schedulerDecisions(m)
	findings := schedulerFindingLines(m, strategy)
	if m.Focus == 3 && width < 120 {
		content := schedulerFindingContent(findings, width)
		offset := min(max(0, m.ScrollOffsets[screenIndex("Scheduler")]), max(0, len(content)-height))
		return fillViewport(content[offset:], height, width)
	}
	base := m.Schedule.Scenario.GeneratedAt
	if m.Dataset != nil && !m.Dataset.Now.IsZero() {
		base = m.Dataset.Now
	}
	if width >= 120 {
		overview := schedulerOverviewLines(m, strategy, width)
		paneHeight := max(0, height-len(overview))
		leftWidth := (width - 3) * 60 / 100
		rightWidth := width - leftWidth - 3
		left := renderSchedulerTimeline(m, strategy, decisions, base, leftWidth, paneHeight)
		right := renderSchedulerPanel(m, strategy, decisions, findings, rightWidth, paneHeight)
		out := append([]string(nil), overview...)
		for i := 0; i < paneHeight; i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			l = ansi.Truncate(l, leftWidth, "")
			l += strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(l)))
			out = append(out, l+" │ "+ansi.Truncate(r, rightWidth, ""))
		}
		return out
	}
	if m.Focus == 2 {
		job, ok := schedulerSelectedJob(m, strategy, decisions)
		if !ok {
			return fillViewport([]string{sectionHeader("Selected job", width), "No job in selected cluster scope."}, height, width)
		}
		lines := append([]string{sectionHeader("Selected job", width)}, schedulerJobDetailLines(m, job, width)...)
		offset := max(0, m.ScrollOffsets[screenIndex("Scheduler")])
		offset = min(offset, max(0, len(lines)-height))
		return fillViewport(lines[offset:], height, width)
	}
	return renderSchedulerTimeline(m, strategy, decisions, base, width, height)
}

func schedulerOverviewLines(m Model, r StrategyResult, width int) []string {
	cluster := "all clusters"
	if selected, ok := m.selectedRow(); ok {
		cluster = sanitizeTerminal(selected.Cluster)
	}
	lines := []string{sectionHeader("Scheduler · advisory · no execution", width), "Selected cluster: " + cluster}
	var summary strings.Builder
	writeStrategySummary(&summary, m, r)
	lines = append(lines, strings.Split(strings.TrimSuffix(summary.String(), "\n"), "\n")...)
	lines = append(lines, fmt.Sprintf("Unresolved projected policy intervals=%d", unresolvedIntervals(m, r)))
	if job, ok := schedulerSelectedJob(m, r, schedulerDecisions(m)); ok {
		lines = append(lines, fmt.Sprintf("Selected job %s · requested=%s qualifying=%s potential-effective=%s estimate-type=%s", sanitizeTerminal(job.ID), strings.ToLower(string(job.Type)), strings.ToLower(fallback(job.QualifyingBackupType, "UNKNOWN")), strings.ToLower(fallback(string(job.PotentialEffectiveType), "UNKNOWN")), strings.ToLower(fallback(string(job.EstimateBackupType), "UNKNOWN"))))
	}
	return lines
}

func renderSchedulerTimeline(m Model, r StrategyResult, decisions []scheduler.Decision, base time.Time, width, height int) []string {
	content := []string{sectionHeader("Scheduler · advisory · no execution", width)}
	cluster := "all clusters"
	if selected, ok := m.selectedRow(); ok {
		cluster = sanitizeTerminal(selected.Cluster)
	}
	content = append(content, "Scope: selected cluster "+cluster+" · time origin "+base.Format("01-02 15:04"))
	content = append(content, fmt.Sprintf("Horizon %s · %d scoped jobs · %d unresolved intervals", m.Horizon, len(decisions), unresolvedIntervals(m, r)))
	if m.Width < 120 {
		var summary strings.Builder
		writeStrategySummary(&summary, m, r)
		content = append(content, strings.Split(strings.TrimSuffix(summary.String(), "\n"), "\n")...)
	}
	content = append(content, "F full · D diff · I incr · R external · ! deadline (S lowercase)")
	plotWidth := max(1, min(36, width-12))
	offset := min(max(0, m.TimelineOffsets[screenIndex("Scheduler")]), max(0, 48-plotWidth))
	content = append(content, schedulerTimeAxis(base, m.Schedule.Horizon, plotWidth, offset))
	content = append(content, "External R  "+schedulerReservationTrack(m.Schedule.Scenario, base, m.Schedule.Horizon, plotWidth, offset, m))
	if len(m.Schedule.Issues) > 0 {
		content = append(content, m.statusBadge("UNKNOWN")+fmt.Sprintf(" %d unresolved intervals · details in validation findings", len(m.Schedule.Issues)))
	}
	if len(decisions) == 0 {
		content = append(content, "No jobs in the selected cluster scope.")
	}
	capacity := max(0, (height-len(content)-1)/3)
	start := max(0, min(m.JobOffset, max(0, len(decisions)-capacity)))
	if m.JobCursor < start {
		start = m.JobCursor
	} else if m.JobCursor >= start+capacity && capacity > 0 {
		start = m.JobCursor - capacity + 1
	}
	for i := 0; i < capacity && start+i < len(decisions); i++ {
		d := decisions[start+i]
		job := jobByID(r.Jobs, d.JobID)
		label := fmt.Sprintf("%s %s / %s · %s · due %s", strings.ToUpper(string(job.Type)), job.ClusterID, job.RepositoryID, d.Status, job.Deadline.Format("01-02 15:04"))
		if start+i == m.JobCursor {
			label = "› " + label
		}
		if job.Required && decisionMissesDeadline(d, job.Deadline) {
			label += " !"
		}
		content = append(content, ansi.Truncate(sanitizeTerminal(label), width, ""))
		content = append(content, "Planned P   "+slicePlot(schedulerJobTrack(d, job, base, m.Schedule.Horizon, 48, m), offset, plotWidth))
		simulated := "N/A"
		if r.Simulated {
			simulated = slicePlot(schedulerExecutionTrack(r.Simulation, job, base, m.Schedule.Horizon, 48, m), offset, plotWidth)
		}
		content = append(content, "Simulated S "+simulated)
	}
	content = append(content, "Jobs "+scrollIndicator(start+1, min(len(decisions), start+capacity), len(decisions))+" · all findings "+fmt.Sprint(len(schedulerFindingLines(m, r))))
	return fillViewport(content, height, width)
}

func decisionMissesDeadline(d scheduler.Decision, deadline time.Time) bool {
	return !d.Scheduled || d.Finish.After(deadline)
}

func schedulerTimeAxis(base time.Time, horizon time.Duration, width, offset int) string {
	line := []rune(strings.Repeat("·", width))
	for _, tick := range []int{0, 12, 24, 36} {
		position := tick - offset
		if position < 0 || position >= width {
			continue
		}
		line[position] = '+'
		elapsed := (horizon * time.Duration(tick) / 48).Round(time.Minute)
		label := elapsed.String()
		if elapsed%time.Hour == 0 {
			label = fmt.Sprintf("%dh", elapsed/time.Hour)
		}
		if position+1+len(label) <= width {
			copy(line[position+1:], []rune(label))
		}
	}
	return "Time offset " + string(line)
}

func schedulerJobTrack(d scheduler.Decision, j scheduler.Job, base time.Time, horizon time.Duration, width int, m Model) string {
	cells := make([]rune, width)
	for i := range cells {
		cells[i] = '·'
	}
	if d.Scheduled {
		paintTimeline(cells, d.Start, d.Finish, base, horizon, backupGlyph(j.Type))
	}
	if p := timelinePosition(j.Deadline, base, horizon, width); p >= 0 && cells[p] == '·' {
		cells[p] = '!'
	}
	role := map[scheduler.BackupType]string{scheduler.Full: "title", scheduler.Differential: "warning", scheduler.Incremental: "active"}[j.Type]
	if role == "" {
		role = "unknown"
	}
	return m.styled(string(cells), role, false)
}

func schedulerExecutionTrack(result simulation.Result, j scheduler.Job, base time.Time, horizon time.Duration, width int, m Model) string {
	cells := make([]rune, width)
	for i := range cells {
		cells[i] = '·'
	}
	for _, execution := range result.Executions {
		if execution.JobID == j.ID {
			glyph := unicode.ToLower(backupGlyph(j.Type))
			if execution.External {
				glyph = 'R'
			}
			paintTimeline(cells, execution.Start, execution.Finish, base, horizon, glyph)
		}
	}
	role := map[scheduler.BackupType]string{scheduler.Full: "title", scheduler.Differential: "warning", scheduler.Incremental: "active"}[j.Type]
	if role == "" {
		role = "unknown"
	}
	return m.styled(string(cells), role, false)
}

func schedulerReservationTrack(s scheduler.Scenario, base time.Time, horizon time.Duration, width, offset int, m Model) string {
	cells := make([]rune, 48)
	for i := range cells {
		cells[i] = '·'
	}
	for _, reservation := range s.Reservations {
		paintTimeline(cells, reservation.Start, reservation.End, base, horizon, 'R')
	}
	return m.styled(slicePlot(string(cells), offset, width), "stale", false)
}

func backupGlyph(t scheduler.BackupType) rune {
	switch t {
	case scheduler.Full:
		return 'F'
	case scheduler.Differential:
		return 'D'
	case scheduler.Incremental:
		return 'I'
	}
	return '?'
}
func timelinePosition(t, base time.Time, horizon time.Duration, width int) int {
	if horizon <= 0 || t.Before(base) || !t.Before(base.Add(horizon)) {
		return -1
	}
	p := int(float64(t.Sub(base)) / float64(horizon) * float64(width))
	if p < 0 || p >= width {
		return -1
	}
	return p
}
func paintTimeline(cells []rune, start, end, base time.Time, horizon time.Duration, glyph rune) {
	if len(cells) == 0 || horizon <= 0 || !end.After(start) || !end.After(base) || !start.Before(base.Add(horizon)) {
		return
	}
	a := int(float64(start.Sub(base)) / float64(horizon) * float64(len(cells)))
	z := int(math.Ceil(float64(end.Sub(base)) / float64(horizon) * float64(len(cells))))
	a = max(0, min(len(cells)-1, a))
	z = max(a+1, min(len(cells), z))
	for i := a; i < z; i++ {
		cells[i] = glyph
	}
}
func slicePlot(plot string, offset, width int) string {
	offset = max(0, min(ansi.StringWidth(plot), offset))
	return ansi.Cut(plot, offset, offset+max(0, width))
}

func schedulerFindingLines(m Model, r StrategyResult) []string {
	lines := []string{}
	for _, issue := range m.Schedule.Issues {
		lines = append(lines, fmt.Sprintf("UNRESOLVED %s/%s/%s · %s", issue.TargetID, issue.RepositoryID, issue.BackupType, issue.Reason))
	}
	for _, finding := range r.Validation {
		lines = append(lines, fmt.Sprintf("SCHEDULE %s · job %s · resource %s · %s", finding.Code, finding.JobID, finding.ResourceID, finding.Message))
	}
	for _, finding := range r.Simulation.Validation {
		lines = append(lines, fmt.Sprintf("SIMULATION %s · job %s · resource %s · %s", finding.Code, finding.JobID, finding.ResourceID, finding.Message))
	}
	if len(lines) == 0 {
		lines = append(lines, "No validation findings in this snapshot; future compliance is not established.")
	}
	return lines
}

func schedulerFindingContent(findings []string, width int) []string {
	lines := []string{sectionHeader("All validation findings", width)}
	for _, finding := range findings {
		lines = append(lines, wrapWords(sanitizeTerminal(finding), max(1, width))...)
	}
	return lines
}

func schedulerSelectedJob(m Model, r StrategyResult, decisions []scheduler.Decision) (scheduler.Job, bool) {
	if len(decisions) == 0 {
		return scheduler.Job{}, false
	}
	d := decisions[min(max(0, m.JobCursor), len(decisions)-1)]
	return jobByID(r.Jobs, d.JobID), true
}
func schedulerJobDetailLines(m Model, j scheduler.Job, width int) []string {
	lines := []string{"Job: " + sanitizeTerminal(j.ID), "Cluster: " + sanitizeTerminal(j.ClusterID) + " · repository: " + sanitizeTerminal(j.RepositoryID), fmt.Sprintf("requested=%s qualifying=%s potential-effective=%s estimate-type=%s", strings.ToLower(string(j.Type)), strings.ToLower(fallback(j.QualifyingBackupType, "UNKNOWN")), strings.ToLower(fallback(string(j.PotentialEffectiveType), "UNKNOWN")), strings.ToLower(fallback(string(j.EstimateBackupType), "UNKNOWN"))), "Requested: " + strings.ToUpper(string(j.Type)) + " · qualifies as: " + fallback(strings.ToUpper(j.QualifyingBackupType), "UNKNOWN"), "Potentially effective: " + fallback(strings.ToUpper(string(j.PotentialEffectiveType)), "UNKNOWN"), "Estimate type: " + fallback(strings.ToUpper(string(j.EstimateBackupType)), "UNKNOWN"), "Deadline: " + j.Deadline.Format(time.RFC3339), "Duration estimate: " + j.Duration.Round(time.Minute).String() + " · samples: " + fmt.Sprint(j.EstimateEvidence), "Estimate method: " + fallback(j.EstimateMethod, "UNKNOWN"), "Dependencies: " + fallback(strings.Join(j.Dependencies, ", "), "none declared"), "Resource tokens: " + requirements(j.Requirements)}
	if scheduleIsCurrent(m) && len(m.Schedule.Results) > 0 {
		result := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
		for _, decision := range result.Plan.Decisions {
			if decision.JobID != j.ID {
				continue
			}
			lines = append(lines, "Strategy: "+result.Name)
			if result.Experimental {
				lines = append(lines, "Status: EXPERIMENTAL opt-in")
			}
			if decision.Scheduled {
				lines = append(lines,
					"Expected completion: "+decision.Start.Add(decision.EstimatedDuration).UTC().Format(time.RFC3339),
					"Reserved completion: "+decision.Finish.UTC().Format(time.RFC3339),
					"Policy deadline: "+decision.Deadline.UTC().Format(time.RFC3339),
					fmt.Sprintf("Safety reserve: %s · confidence: %.2f", maxDuration(0, decision.ReservedDuration-decision.EstimatedDuration).Round(time.Minute), decision.HistoricalConfidence),
				)
			}
			lines = append(lines, decision.Reasons...)
			break
		}
	}
	if j.AssumesPreviousSuccess {
		lines = append(lines, "Projected interval assumes previous required occurrences succeed; this is unverified.")
	}
	wrapped := make([]string, 0, len(lines))
	for _, line := range lines {
		wrapped = append(wrapped, wrapWords(sanitizeTerminal(line), max(1, width))...)
	}
	return wrapped
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
func renderSchedulerPanel(m Model, r StrategyResult, decisions []scheduler.Decision, findings []string, width, height int) []string {
	if m.Focus == 3 {
		lines := schedulerFindingContent(findings, width)
		offset := max(0, m.ScrollOffsets[screenIndex("Scheduler")])
		offset = min(offset, max(0, len(lines)-height))
		return fillViewport(lines[offset:], height, width)
	}
	job, ok := schedulerSelectedJob(m, r, decisions)
	if !ok {
		return fillViewport([]string{sectionHeader("Selected job", width), "No job in selected cluster scope."}, height, width)
	}
	lines := []string{sectionHeader("Selected job", width)}
	lines = append(lines, schedulerJobDetailLines(m, job, width)...)
	if m.Focus == 2 {
		offset := max(0, m.ScrollOffsets[screenIndex("Scheduler")])
		offset = min(offset, max(0, len(lines)-height))
		lines = lines[offset:]
	}
	return fillViewport(lines, height, width)
}

func renderScheduler(b *strings.Builder, m Model) {
	cluster := "all clusters"
	if selected, ok := m.selectedRow(); ok {
		cluster = selected.Cluster
	}
	mode := "configured advisory"
	if m.Dataset != nil && m.Dataset.Synthetic {
		mode = "synthetic simulation"
	}
	fmt.Fprintf(b, "ADVISORY · %s · horizon %s · selected cluster %s · no backup or restore execution\n", mode, m.Horizon, cluster)
	if !scheduleIsCurrent(m) {
		if m.Calculating {
			fmt.Fprintln(b, "Preparing schedule results…")
		}
		return
	}
	for _, issue := range m.Schedule.Issues {
		fmt.Fprintf(b, "%s %s/%s/%s: %s\n", issue.State, issue.TargetID, issue.RepositoryID, issue.BackupType, issue.Reason)
	}
	requiredScheduled := 0
	if len(m.Schedule.Results) > 0 {
		result := m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)]
		invalidPolicyIntervals := map[string]bool{}
		for _, finding := range result.Validation {
			if finding.Code == "projected_policy_interval" {
				invalidPolicyIntervals[finding.JobID] = true
			}
		}
		for _, decision := range result.Plan.Decisions {
			if j := jobByID(result.Jobs, decision.JobID); j.Required && decision.Scheduled && !invalidPolicyIntervals[j.ID] {
				requiredScheduled++
			}
		}
	}
	requiredTotal := len(m.Schedule.Scenario.Jobs) + len(m.Schedule.Issues)
	unresolved := requiredTotal - requiredScheduled
	if unresolved < 0 {
		unresolved = 0
	}
	fmt.Fprintf(b, "required obligations=%d · successfully scheduled jobs=%d · unresolved required obligations=%d\n", requiredTotal, requiredScheduled, unresolved)
	if len(m.Schedule.Results) == 0 {
		fmt.Fprintln(b, "No schedule results are available.")
		return
	}
	writeStrategySummary(b, m, m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)])
	fmt.Fprintf(b, "schedule request=%d input=%s generated=%s\n", m.Schedule.Generation, m.Schedule.InputFingerprint[:min(12, len(m.Schedule.InputFingerprint))], m.Schedule.GeneratedAt.Format(time.RFC3339))
	for i, r := range m.Schedule.Results {
		mark := " "
		if i == m.Schedule.Selected {
			mark = ">"
		}
		fmt.Fprintf(b, "%s%-38s scheduled=%d unscheduled=%d deadline misses=%d resource violations=%d peak=%d validator=%d\n", mark, r.Name, r.Metrics.Scheduled, r.Metrics.Unscheduled, r.Metrics.DeadlineViolations, r.Metrics.ResourceViolations, r.Metrics.PeakConcurrency, len(r.Validation))
	}
	if len(m.Schedule.Results) == 0 {
		return
	}
	sel := m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)]
	fmt.Fprintf(b, "\n%s · schedule validator=%d findings · execution validator=%d findings · planned starts vs simulated actual starts\n", sel.Name, len(sel.Validation), len(sel.Simulation.Validation))
	for i, v := range sel.Validation {
		if i >= 4 {
			break
		}
		fmt.Fprintf(b, "schedule validation %s job=%s resource=%s: %s\n", v.Code, v.JobID, v.ResourceID, v.Message)
	}
	for i, v := range sel.Simulation.Validation {
		if i >= 4 {
			break
		}
		fmt.Fprintf(b, "execution validation %s job=%s resource=%s: %s\n", v.Code, v.JobID, v.ResourceID, v.Message)
	}
	execs := map[string]simulation.Execution{}
	for _, x := range sel.Simulation.Executions {
		if !x.External {
			execs[x.JobID] = x
		}
	}
	dec := schedulerDecisions(m)
	fmt.Fprintln(b, "JOB                    PLANNED       SIM START     DELAY     EST/RES   SIM COMPLETE  POLICY DUE    STATUS / RESOURCES")
	startAt := min(max(0, m.JobOffset), max(0, len(dec)-1))
	endAt := min(len(dec), startAt+max(1, min(8, m.Height-20)))
	for i := startAt; i < endAt; i++ {
		d := dec[i]
		j := jobByID(sel.Jobs, d.JobID)
		actual := "—"
		complete := "—"
		delay := "—"
		if x, ok := execs[d.JobID]; ok {
			actual = x.Start.Format("01-02 15:04")
			complete = x.Finish.Format("01-02 15:04")
			if d.Scheduled {
				delay = x.Start.Sub(d.Start).Round(time.Minute).String()
			}
		}
		planned := "UNSCHEDULED"
		if d.Scheduled {
			planned = d.Start.Format("01-02 15:04")
		}
		duration := j.Duration.Round(time.Minute).String()
		if d.ReservedDuration > j.Duration {
			duration += "/" + d.ReservedDuration.Round(time.Minute).String()
		}
		fmt.Fprintf(b, "%-22s %-13s %-13s %-9s %-9s %-13s %-13s %s p=%d %v\n", d.JobID, planned, actual, delay, duration, complete, j.Deadline.Format("01-02 15:04"), d.Status, j.Priority, requirements(j.Requirements))
		if i == m.JobCursor {
			fmt.Fprintf(b, "  explanation: %s · requested=%s qualifying=%s potential-effective=%s estimate-type=%s dependencies=%s · estimate=%s samples=%d confidence=%.2f safety-margin=%s quality=%s\n", strings.Join(d.Reasons, "; "), j.Type, j.QualifyingBackupType, j.PotentialEffectiveType, j.EstimateBackupType, j.DependencyEvidence, j.EstimateMethod, j.EstimateEvidence, d.HistoricalConfidence, d.CompletionSafetyMargin.Round(time.Minute), j.EstimateQuality)
			if d.AssumesPreviousSuccess {
				fmt.Fprintln(b, "  projected compliance assumes every earlier scheduled occurrence succeeds; future outcomes are unknown")
			}
			fmt.Fprintf(b, "  timeline: %s\n", jobTimeline(d, execs[d.JobID], m.Schedule.Scenario.GeneratedAt, m.Schedule.Scenario.Horizon))
		}
	}
	fmt.Fprintf(b, "showing jobs %d–%d of %d\n", startAt+1, endAt, len(dec))
	fmt.Fprintln(b, "Tab selects strategy · h recalculates horizon · Ctrl-C cancels; 30d supported by synthetic scenario model")
}
func jobTimeline(d scheduler.Decision, execution simulation.Execution, base time.Time, horizon time.Duration) string {
	const width = 36
	line := []rune(strings.Repeat("·", width))
	paint := func(start, end time.Time, mark rune) {
		if start.IsZero() || end.IsZero() || horizon <= 0 {
			return
		}
		a := int(float64(start.Sub(base)) / float64(horizon) * width)
		z := int(float64(end.Sub(base)) / float64(horizon) * width)
		a = max(0, min(width, a))
		z = max(a, min(width, z))
		for i := a; i < z; i++ {
			line[i] = mark
		}
	}
	if d.Scheduled {
		paint(d.Start, d.Finish, 'P')
	}
	paint(execution.Start, execution.Finish, 'A')
	return "P=" + string(line) + " (planned P, simulated actual A)"
}
func jobByID(xs []scheduler.Job, id string) scheduler.Job {
	for _, x := range xs {
		if x.ID == id {
			return x
		}
	}
	return scheduler.Job{ID: id}
}
func requirements(xs []scheduler.Requirement) string {
	a := []string{}
	for _, x := range xs {
		a = append(a, fmt.Sprintf("%s:%d", x.ResourceID, x.Units))
	}
	return strings.Join(a, ",")
}
func renderResourcesViewport(m Model, layout screenLayout) []string {
	width, height := layout.Width, layout.ViewportRows
	if m.Dataset == nil || !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
		return fillViewport([]string{sectionHeader("Resources", width), "Resource results are unavailable until the advisory schedule is ready.", "Configured resource values are scheduling tokens, not measured utilization."}, height, width)
	}
	result := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	resources := m.Schedule.Scenario.Resources
	if len(resources) == 0 {
		return fillViewport([]string{sectionHeader("Resources", width), "No resource capacities are configured."}, height, width)
	}
	selected := min(max(0, m.ResourceCursor), len(resources)-1)
	peaks := resourceUseOf(m, result).peaks
	if width < 120 && m.Focus == 2 {
		return resourceDetailLines(m, result, resources[selected], peaks[resources[selected].ID], width, height)
	}
	if width >= 120 {
		var summary strings.Builder
		writeStrategySummary(&summary, m, result)
		overview := []string{sectionHeader("Resource plan · advisory", width)}
		overview = append(overview, strings.Split(strings.TrimSuffix(summary.String(), "\n"), "\n")...)
		overview = append(overview, fmt.Sprintf("Unresolved projected policy intervals=%d", unresolvedIntervals(m, result)))
		paneHeight := max(0, height-len(overview))
		leftWidth := (width - 3) * 45 / 100
		rightWidth := width - leftWidth - 3
		left := []string{sectionHeader("Resource capacity · configured tokens", leftWidth), resourceTableRow(leftWidth, "", "RESOURCE", "CAP", "PLAN", "SIM")}
		visibleResources := max(0, paneHeight-len(left)-2)
		resourceStart := max(0, min(m.ResourceOffset, max(0, len(resources)-visibleResources)))
		if selected < resourceStart {
			resourceStart = selected
		} else if selected >= resourceStart+visibleResources && visibleResources > 0 {
			resourceStart = selected - visibleResources + 1
		}
		for i := resourceStart; i < min(len(resources), resourceStart+visibleResources); i++ {
			res := resources[i]
			plan, sim := peaks[res.ID].planned, peaks[res.ID].simulated
			mark := "  "
			if i == selected {
				mark = "› "
			}
			left = append(left, resourceTableRow(leftWidth, mark, res.ID, fmt.Sprint(res.Capacity), fmt.Sprint(plan), simulatedValue(result, sim)))
		}
		left = append(left, "Resources "+scrollIndicator(resourceStart+1, min(len(resources), resourceStart+visibleResources), len(resources)))
		left = append(left, "Configured tokens · no measured utilization")
		right := resourceDetailLines(m, result, resources[selected], peaks[resources[selected].ID], rightWidth, paneHeight)
		out := append([]string(nil), overview...)
		for i := 0; i < paneHeight; i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			l = ansi.Truncate(l, leftWidth, "")
			l += strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(l)))
			out = append(out, l+" │ "+ansi.Truncate(r, rightWidth, ""))
		}
		return out
	}
	content := []string{sectionHeader("Resource capacity · configured scheduling tokens", width), fmt.Sprintf("Strategy %s · %d configured resources · values are not measured utilization", result.Name, len(resources)), resourceTableRow(width, "", "RESOURCE", "CAP", "PLAN", "SIM")}
	listRows := max(0, min(len(resources), height-7))
	resourceStart := max(0, min(m.ResourceOffset, max(0, len(resources)-listRows)))
	if selected < resourceStart {
		resourceStart = selected
	} else if selected >= resourceStart+listRows && listRows > 0 {
		resourceStart = selected - listRows + 1
	}
	for i := resourceStart; i < min(len(resources), resourceStart+listRows); i++ {
		res := resources[i]
		plan, sim := peaks[res.ID].planned, peaks[res.ID].simulated
		mark := " "
		if i == selected {
			mark = "› "
		}
		line := resourceTableRow(width, mark, res.ID, fmt.Sprint(res.Capacity), fmt.Sprint(plan), simulatedValue(result, sim))
		content = append(content, ansi.Truncate(line, width, ""))
	}
	content = append(content, "Resources "+scrollIndicator(resourceStart+1, min(len(resources), resourceStart+listRows), len(resources)))
	content = append(content, sectionHeader("Selected resource", width))
	detail := resourceDetailLines(m, result, resources[selected], peaks[resources[selected].ID], width, max(0, height-len(content)))
	content = append(content, detail...)
	return fillViewport(content, height, width)
}

func simulatedValue(result StrategyResult, value int) string {
	if !result.Simulated {
		return "N/A"
	}
	return fmt.Sprint(value)
}

func resourceTableRow(width int, mark, id, capacity, plan, sim string) string {
	if mark != "› " {
		mark = "  "
	}
	values := fmt.Sprintf(" %8s %8s %8s", capacity, plan, sim)
	idWidth := max(1, width-2-ansi.StringWidth(values))
	name := ansi.Truncate(sanitizeTerminal(id), idWidth, "…")
	return mark + name + strings.Repeat(" ", max(0, idWidth-ansi.StringWidth(name))) + values
}

// resourcePeak is the highest use of one resource, in tokens.
type resourcePeak struct{ planned, simulated int }

// resourceUse is what the Resources screen needs from a whole plan. It is kept
// with the snapshot, because every key press draws the screen again.
type resourceUse struct {
	jobs         []scheduler.Job
	decisions    []scheduler.Decision
	executions   []simulation.Execution
	reservations []scheduler.Reservation
	requirements map[string][]scheduler.Requirement
	peaks        map[string]resourcePeak
}

func resourceUseOf(m Model, result StrategyResult) *resourceUse {
	reservations := m.Schedule.Scenario.Reservations
	if last := m.Schedule.use; last != nil && sameSlice(last.jobs, result.Jobs) && sameSlice(last.decisions, result.Plan.Decisions) && sameSlice(last.executions, result.Simulation.Executions) && sameSlice(last.reservations, reservations) {
		return last
	}
	m.Schedule.use = &resourceUse{result.Jobs, result.Plan.Decisions, result.Simulation.Executions, reservations, jobRequirements(result), resourcePeaks(m, result)}
	return m.Schedule.use
}

func jobRequirements(result StrategyResult) map[string][]scheduler.Requirement {
	requirements := make(map[string][]scheduler.Requirement, len(result.Jobs))
	for i := range result.Jobs {
		requirements[result.Jobs[i].ID] = result.Jobs[i].Requirements
	}
	return requirements
}

// resourcePeaks reads the plan once for all resources: a large fleet has thousands
// of jobs, and the screen shows many resources after every key press.
func resourcePeaks(m Model, result StrategyResult) map[string]resourcePeak {
	type interval = struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}
	use := map[string][]interval{}
	add := func(id string, start, end time.Time, planned bool, requirements []scheduler.Requirement) {
		for _, req := range requirements {
			use[req.ResourceID] = append(use[req.ResourceID], interval{id, start, end, planned, req.Units})
		}
	}
	requirements := jobRequirements(result)
	for i := range result.Plan.Decisions {
		if decision := &result.Plan.Decisions[i]; decision.Scheduled {
			add(decision.JobID, decision.Start, decision.Finish, true, requirements[decision.JobID])
		}
	}
	for i := range result.Simulation.Executions {
		execution := &result.Simulation.Executions[i]
		add(execution.JobID, execution.Start, execution.Finish, false, execution.Requirements)
	}
	for _, reservation := range m.Schedule.Scenario.Reservations {
		add("reservation:"+reservation.ID, reservation.Start, reservation.End, true, reservation.Requirements)
	}
	// Keep the existing independent interval peak calculation as the source of the displayed numbers.
	peaks := make(map[string]resourcePeak, len(use))
	for id, intervals := range use {
		peaks[id] = resourcePeak{peakIntervals(intervals, true), peakIntervals(intervals, false)}
	}
	return peaks
}

func resourceDetailLines(m Model, result StrategyResult, res scheduler.Resource, peak resourcePeak, width, height int) []string {
	if height <= 0 {
		return nil
	}
	plan, sim := peak.planned, peak.simulated
	state := "PASS"
	if !result.Simulated {
		state = "UNKNOWN"
	}
	if plan > res.Capacity || (result.Simulated && sim > res.Capacity) {
		state = "OVERSUBSCRIBED"
	} else if plan >= res.Capacity || (result.Simulated && sim >= res.Capacity) {
		state = "SATURATED"
	}
	lines := []string{sectionHeader("Selected resource", width), "Kind: " + sanitizeTerminal(res.Kind) + " · source: configured scheduling capacity", "Capacity: " + fmt.Sprint(res.Capacity) + " tokens · status: " + m.statusBadge(state), "Planned peak: " + fmt.Sprintf("%d/%d %s", plan, res.Capacity, progressBar(plan, res.Capacity, 20)), "Simulated peak: " + simulatedValue(result, sim) + " tokens", "Timeline origin: " + m.Schedule.Scenario.GeneratedAt.Format("01-02 15:04") + " · R external", "Time "}
	plotWidth := max(1, min(36, width-12))
	plotOffset := min(max(0, m.TimelineOffsets[screenIndex("Resources")]), max(0, 48-plotWidth))
	planned, simulated := resourceTracks(m, result, res.ID)

	lines[6] = schedulerTimeAxis(m.Schedule.Scenario.GeneratedAt, m.Schedule.Horizon, plotWidth, plotOffset)
	simTrack := "N/A"
	if result.Simulated {
		simTrack = slicePlot(simulated, plotOffset, plotWidth)
	}
	lines = append(lines, "Planned P   "+slicePlot(planned, plotOffset, plotWidth), "Simulated A "+simTrack)
	lines = append(lines[:1], append(wrapWords("Resource: "+sanitizeTerminal(res.ID), width), lines[1:]...)...)
	lines = append(lines, "External reservations:")
	for _, reservation := range m.Schedule.Scenario.Reservations {
		if !hasResource(reservation.Requirements, res.ID) {
			continue
		}
		name := "reservation:" + sanitizeTerminal(reservation.ID)
		lines = append(lines, fmt.Sprintf("%s · planned · %s..%s", name, reservation.Start.Format("01-02 15:04"), reservation.End.Format("01-02 15:04")))
		found := false
		for _, execution := range result.Simulation.Executions {
			if execution.JobID == "reservation:"+reservation.ID && execution.External {
				lines = append(lines, fmt.Sprintf("%s · simulated · %s..%s", name, execution.Start.Format("01-02 15:04"), execution.Finish.Format("01-02 15:04")))
				found = true
			}
		}
		if !found {
			lines = append(lines, name+" · simulated evidence unavailable")
		}
	}
	jobs := m.selectedResourceJobs()
	if len(jobs) == 0 {
		lines = append(lines, "Related jobs: none in this strategy")
	} else {
		lines = append(lines, "Related jobs:")
		available := max(1, height-len(lines)-2)
		start := 0
		if m.Focus == 2 {
			start = max(0, min(m.ResourceJobCursor, len(jobs)-1))
		}
		for i := start; i < min(len(jobs), start+available); i++ {
			job := jobs[i]
			mark := "  "
			if m.Focus == 2 && i == m.ResourceJobCursor {
				mark = "› "
			}
			line := mark + sanitizeTerminal(job.ID) + " · " + strings.ToUpper(string(job.Type)) + " · " + sanitizeTerminal(job.ClusterID) + " / " + sanitizeTerminal(job.RepositoryID)
			if ansi.StringWidth(line) > width {
				lines = append(lines, wrapWords(ansi.Strip(line), width)...)
			} else {
				lines = append(lines, line)
			}
		}
		lines = append(lines, "Related jobs "+scrollIndicator(start+1, min(len(jobs), start+available), len(jobs)))
	}
	lines = append(lines, "Configured tokens · no measured utilization.")
	offset := max(0, m.ScrollOffsets[screenIndex("Resources")])
	offset = min(offset, max(0, len(lines)-height))
	return fillViewport(lines[offset:], height, width)
}

func resourceTracks(m Model, result StrategyResult, resourceID string) (string, string) {
	planned, simulated := make([]rune, 48), make([]rune, 48)
	for i := range planned {
		planned[i] = '·'
		simulated[i] = '·'
	}
	requirements := resourceUseOf(m, result).requirements
	base, horizon := m.Schedule.Scenario.GeneratedAt, m.Schedule.Horizon
	for i := range result.Plan.Decisions {
		d := &result.Plan.Decisions[i]
		if d.Scheduled && hasResource(requirements[d.JobID], resourceID) {
			paintTimeline(planned, d.Start, d.Finish, base, horizon, 'P')
		}
	}
	for i := range result.Simulation.Executions {
		x := &result.Simulation.Executions[i]
		if hasResource(x.Requirements, resourceID) {
			mark := 'A'
			if x.External {
				mark = 'R'
			}
			paintTimeline(simulated, x.Start, x.Finish, base, horizon, mark)
		}
	}
	for _, reservation := range m.Schedule.Scenario.Reservations {
		if hasResource(reservation.Requirements, resourceID) {
			paintTimeline(planned, reservation.Start, reservation.End, base, horizon, 'R')
		}
	}
	return string(planned), string(simulated)
}

func renderResources(b *strings.Builder, m Model) {
	if m.Dataset == nil {
		fmt.Fprintln(b, "No configured resource scenario.")
		return
	}
	if !scheduleIsCurrent(m) {
		fmt.Fprintln(b, "Resource use is populated after scheduler calculation.")
		return
	}
	if len(m.Schedule.Results) == 0 {
		fmt.Fprintln(b, "No scheduler results are available.")
		return
	}
	result := m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)]
	writeStrategySummary(b, m, result)
	if result.Simulated && result.SimulationBasis != "" {
		fmt.Fprintf(b, "Simulation basis: %s\n", result.SimulationBasis)
	}
	fmt.Fprintf(b, "simulation snapshot request=%d horizon=%s input=%s generated=%s\n", m.Schedule.Generation, m.Schedule.Horizon, m.Schedule.InputFingerprint[:min(12, len(m.Schedule.InputFingerprint))], m.Schedule.GeneratedAt.Format(time.RFC3339))
	resources := m.Schedule.Scenario.Resources
	if len(resources) == 0 {
		fmt.Fprintln(b, "No resource capacities configured.")
		return
	}
	idx := m.ResourceCursor % len(resources)
	res := resources[idx]
	capacitySource := "configured"
	if m.Dataset.Synthetic {
		capacitySource = "synthetic scenario"
	}
	fmt.Fprintf(b, "Resource %s · kind=%s · %s capacity=%d concurrency tokens (not measured throughput)\n", res.ID, res.Kind, capacitySource, res.Capacity)
	r := result
	use := []struct {
		id         string
		start, end time.Time
		planned    bool
		units      int
	}{}
	jobs := map[string]scheduler.Job{}
	for _, j := range r.Jobs {
		jobs[j.ID] = j
	}
	for _, d := range r.Plan.Decisions {
		if !d.Scheduled {
			continue
		}
		j := jobs[d.JobID]
		for _, q := range j.Requirements {
			if q.ResourceID == res.ID {
				use = append(use, struct {
					id         string
					start, end time.Time
					planned    bool
					units      int
				}{j.ID, d.Start, d.Finish, true, q.Units})
			}
		}
	}
	for _, x := range r.Simulation.Executions {
		for _, q := range x.Requirements {
			if q.ResourceID == res.ID {
				use = append(use, struct {
					id         string
					start, end time.Time
					planned    bool
					units      int
				}{x.JobID, x.Start, x.Finish, false, q.Units})
			}
		}
	}
	for _, rv := range m.Schedule.Scenario.Reservations {
		for _, q := range rv.Requirements {
			if q.ResourceID == res.ID {
				use = append(use, struct {
					id         string
					start, end time.Time
					planned    bool
					units      int
				}{"reservation:" + rv.ID, rv.Start, rv.End, true, q.Units})
			}
		}
	}
	plannedPeak := peakIntervals(use, true)
	actualPeak := peakIntervals(use, false)
	fmt.Fprintf(b, "Intervals=%d · planned peak=%d/%d · simulated actual peak=%s · saturated=%t\n", len(use), plannedPeak, res.Capacity, func() string {
		if !result.Simulated {
			return "N/A"
		}
		return fmt.Sprintf("%d/%d", actualPeak, res.Capacity)
	}(), plannedPeak >= res.Capacity || (result.Simulated && actualPeak >= res.Capacity))
	for _, window := range saturationWindows(use, res.Capacity, true) {
		fmt.Fprintf(b, "planned saturated %s..%s\n", window[0].Format("01-02 15:04"), window[1].Format("01-02 15:04"))
	}
	for _, window := range saturationWindows(use, res.Capacity, false) {
		fmt.Fprintf(b, "simulated actual saturated %s..%s\n", window[0].Format("01-02 15:04"), window[1].Format("01-02 15:04"))
	}
	fmt.Fprintln(b, "TIMELINE (planned P, simulated actual A)")
	fmt.Fprintln(b, resourceTimeline(use, m.Dataset.Now, m.Schedule.Horizon))
	fmt.Fprintln(b, "Consuming jobs:")
	for i, x := range use {
		if i >= max(1, m.Height-12) {
			break
		}
		kind := "planned"
		if !x.planned {
			kind = "actual"
		}
		fmt.Fprintf(b, "%-22s %-7s %s..%s\n", x.id, kind, x.start.Format("01-02 15:04"), x.end.Format("01-02 15:04"))
	}
	fmt.Fprintln(b, "↑/↓ selects the resource · Tab selects strategy · Enter opens a consuming job in Scheduler.")
}

func unresolvedIntervals(m Model, r StrategyResult) int {
	count := len(m.Schedule.Issues)
	for _, finding := range r.Validation {
		if finding.Code == "projected_policy_interval" {
			count++
		}
	}
	return count
}

// attemptCounts summarizes a simulation. It is kept with the snapshot for the same
// reason as resourceUse.
type attemptCounts struct {
	events                          []simulation.Event
	executions                      []simulation.Execution
	completed, external, incomplete int
}

func attemptCountsOf(m Model, r StrategyResult) *attemptCounts {
	if last := m.Schedule.attempts; last != nil && sameSlice(last.events, r.Simulation.Events) && sameSlice(last.executions, r.Simulation.Executions) {
		return last
	}
	m.Schedule.attempts = countAttempts(r.Simulation)
	return m.Schedule.attempts
}

func countAttempts(simulated simulation.Result) *attemptCounts {
	completed := map[string]bool{}
	type attempt struct {
		job    string
		number int
	}
	success := map[attempt]bool{}
	for i := range simulated.Events {
		event := &simulated.Events[i]
		if event.Kind == "completed" && !event.External {
			completed[event.JobID] = true
			success[attempt{event.JobID, event.Attempt}] = true
		}
	}
	external, incomplete := 0, 0
	for i := range simulated.Executions {
		x := &simulated.Executions[i]
		if x.External {
			external++
		} else if !success[attempt{x.JobID, x.Attempt}] {
			incomplete++
		}
	}
	return &attemptCounts{simulated.Events, simulated.Executions, len(completed), external, incomplete}
}

func writeOutcomeSummary(b *strings.Builder, m Model, r StrategyResult) {
	fmt.Fprintf(b, "Planned scheduled jobs=%d · projected policy findings=%d\n", r.Metrics.Scheduled, countSchedulerCode(r.Validation, "projected_policy_interval"))
	fmt.Fprintf(b, "Planned deadline misses=%d · unscheduled obligations=%d · resource conflicts=%d\n", countSchedulerCode(r.Validation, "deadline_violation"), countSchedulerCode(r.Validation, "missing_required_job"), countSchedulerCode(r.Validation, "resource_capacity")+countSchedulerCode(r.Validation, "external_reservation_conflict"))
	if !r.Simulated {
		fmt.Fprintln(b, "Simulated completed jobs=N/A · missed obligations=N/A")
		fmt.Fprintln(b, "Simulated scheduler conflicts=N/A · external/outage conflicts=N/A")
		fmt.Fprintln(b, "External reservations=N/A · failed or incomplete attempts=N/A")
		return
	}
	counts := attemptCountsOf(m, r)
	schedulerViolations, externalViolations := 0, 0
	for _, v := range r.Simulation.Validation {
		switch v.Code {
		case "scheduler_resource_oversubscription", "deadline_violation", "dependency_violation":
			schedulerViolations++
		case "external_resource_oversubscription", "repository_outage":
			externalViolations++
		}
	}
	fmt.Fprintf(b, "Simulated completed jobs=%d · simulated missed obligations=%d\n", counts.completed, r.Simulation.Missed)
	fmt.Fprintf(b, "Simulated scheduler conflicts=%d · external/outage conflicts=%d\n", schedulerViolations, externalViolations)
	fmt.Fprintf(b, "External reservations=%d · failed or incomplete attempts=%d\n", counts.external, counts.incomplete)
}

func writeSelectedStrategySummary(b *strings.Builder, m Model) {
	if !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
		return
	}
	r := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	writeStrategySummary(b, m, r)
}

func writeStrategySummary(b *strings.Builder, m Model, r StrategyResult) {
	status := "standard profile"
	if r.Experimental {
		status = "EXPERIMENTAL opt-in"
	}
	fmt.Fprintf(b, "Selected strategy: %s · %s\n", r.Name, status)
	if r.Description != "" {
		fmt.Fprintf(b, "Profile: %s\n", r.Description)
	}
	methods := map[string]bool{}
	minConfidence, maxConfidence := 1.0, 0.0
	var safetyReserve time.Duration
	for _, decision := range r.Plan.Decisions {
		if decision.EstimateMethod != "" {
			methods[decision.EstimateMethod] = true
		}
		if decision.HistoricalConfidence > 0 {
			minConfidence = math.Min(minConfidence, decision.HistoricalConfidence)
			maxConfidence = math.Max(maxConfidence, decision.HistoricalConfidence)
		}
		if decision.ReservedDuration > decision.EstimatedDuration {
			safetyReserve += decision.ReservedDuration - decision.EstimatedDuration
		}
	}
	methodNames := make([]string, 0, len(methods))
	for method := range methods {
		methodNames = append(methodNames, method)
	}
	sort.Strings(methodNames)
	confidence := "unavailable"
	if maxConfidence > 0 {
		confidence = fmt.Sprintf("%.2f–%.2f", minConfidence, maxConfidence)
	}
	fmt.Fprintf(b, "Duration estimation=%s · confidence=%s · aggregate safety reserve=%s\n", fallback(strings.Join(methodNames, ", "), "scenario-provided durations"), confidence, safetyReserve.Round(time.Minute))
	proven, unresolved := 0, 0
	for _, decision := range r.Plan.Decisions {
		if decision.Status == "INFEASIBLE" {
			proven++
		}
		if decision.Status == "HEURISTIC_UNSCHEDULED" || decision.Status == "DEPENDENCY_BLOCKED" || decision.Status == "OVERDUE_UNSCHEDULED" || decision.Status == "UNSCHEDULED" {
			unresolved++
		}
	}
	fmt.Fprintf(b, "Projected policy findings=%d · unresolved obligations=%d · proven infeasible=%d\n", countSchedulerCode(r.Validation, "projected_policy_interval"), unresolved, proven)
	if len(r.Plan.Decisions) > 0 {
		index := min(max(0, m.JobCursor), len(r.Plan.Decisions)-1)
		decision := r.Plan.Decisions[index]
		if decision.Scheduled {
			fmt.Fprintf(b, "Selected job expected completion=%s · reserved completion=%s · policy deadline=%s\n", decision.Start.Add(decision.EstimatedDuration).UTC().Format("01-02 15:04"), decision.Finish.UTC().Format("01-02 15:04"), decision.Deadline.UTC().Format("01-02 15:04"))
		}
	}
	writeOutcomeSummary(b, m, r)
	if r.Simulated && r.SimulationBasis != "" {
		fmt.Fprintf(b, "Simulation basis: %s\n", r.SimulationBasis)
	}
	fmt.Fprintln(b, "Runtime admission is simulated only; this console does not execute backups or restores.")
}

func countSchedulerCode(findings []scheduler.Violation, code string) int {
	count := 0
	for _, finding := range findings {
		if finding.Code == code {
			count++
		}
	}
	return count
}
func scheduleIsCurrent(m Model) bool {
	if m.scheduleCurrent != nil {
		return *m.scheduleCurrent
	}
	return m.Schedule != nil && m.Schedule.Horizon == horizonDuration(m.Horizon) && m.Schedule.InputFingerprint == inputFingerprint(m.Dataset) && m.Schedule.Generation == m.Generation
}
func peakIntervals(xs []struct {
	id         string
	start, end time.Time
	planned    bool
	units      int
}, planned bool) int {
	type event struct {
		at    time.Time
		delta int
	}
	events := []event{}
	for _, x := range xs {
		if x.planned != planned || !x.end.After(x.start) {
			continue
		}
		units := x.units
		if units <= 0 {
			units = 1
		}
		events = append(events, event{x.start, units}, event{x.end, -units})
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].at.Equal(events[j].at) {
			return events[i].delta < events[j].delta
		}
		return events[i].at.Before(events[j].at)
	})
	active, peak := 0, 0
	for _, e := range events {
		active += e.delta
		if active > peak {
			peak = active
		}
	}
	return peak
}
func saturationWindows(xs []struct {
	id         string
	start, end time.Time
	planned    bool
	units      int
}, capacity int, planned bool) [][2]time.Time {
	points := []time.Time{}
	for _, x := range xs {
		if x.planned == planned {
			points = append(points, x.start, x.end)
		}
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Before(points[j]) })
	unique := points[:0]
	for _, p := range points {
		if len(unique) == 0 || !unique[len(unique)-1].Equal(p) {
			unique = append(unique, p)
		}
	}
	out := [][2]time.Time{}
	for i := 0; i+1 < len(unique); i++ {
		start, end := unique[i], unique[i+1]
		active := 0
		for _, x := range xs {
			if x.planned == planned && !x.start.After(start) && x.end.After(start) {
				units := x.units
				if units <= 0 {
					units = 1
				}
				active += units
			}
		}
		if active < capacity || !end.After(start) {
			continue
		}
		if len(out) > 0 && out[len(out)-1][1].Equal(start) {
			out[len(out)-1][1] = end
		} else {
			out = append(out, [2]time.Time{start, end})
		}
	}
	return out
}
func resourceTimeline(xs []struct {
	id         string
	start, end time.Time
	planned    bool
	units      int
}, base time.Time, horizon time.Duration) string {
	const w = 48
	line := []rune(strings.Repeat("·", w))
	for _, x := range xs {
		start := int(float64(x.start.Sub(base)) / float64(horizon) * w)
		end := int(float64(x.end.Sub(base)) / float64(horizon) * w)
		if start < 0 {
			start = 0
		}
		if end > w {
			end = w
		}
		ch := 'P'
		if !x.planned {
			ch = 'A'
		}
		for i := start; i < end; i++ {
			line[i] = ch
		}
	}
	return string(line)
}
func renderHistory(b *strings.Builder, m Model) {
	if m.Dataset == nil {
		fmt.Fprintln(b, "SQLite observations · UNKNOWN: history store is not configured")
		return
	}
	rows := m.selectedHistory()
	if m.HistoryType != "" {
		out := rows[:0]
		for _, x := range rows {
			if x.BackupType == m.HistoryType {
				out = append(out, x)
			}
		}
		rows = out
	}
	fmt.Fprintf(b, "SQLite observations · synthetic=%t · scope=%s type=%s search=%s records=%d\n", m.Dataset != nil && m.Dataset.Synthetic, map[bool]string{true: "all clusters", false: "selected cluster/repository"}[m.HistoryAll], m.HistoryType, m.HistoryFilter, len(rows))
	fmt.Fprintln(b, "CLUSTER       REPOSITORY TYPE LABEL                               COMPLETED          DURATION SIZE PROVENANCE              QUALITY SOURCE          OBSERVED SOURCE ID")
	for i, x := range rows {
		if i >= max(1, m.Height-14) {
			break
		}
		done := "UNKNOWN"
		if x.CompletedAt != nil {
			done = x.CompletedAt.Format("01-02 15:04")
		}
		fmt.Fprintf(b, "%-13s %-10s %-4s %-35s %-18s %-8s %-5s %-24s %-20s %-15s %-18s %s\n", x.ClusterID, x.RepositoryID, x.BackupType, x.Label, done, x.Duration.Round(time.Second), sizeText(&x.SizeBytes), x.Provenance, x.Warning, x.Source, x.ObservedAt.Format("01-02 15:04"), x.SourceID)
	}
	if r, ok := m.selectedRow(); ok {
		for _, typ := range []string{"full", "diff", "incr"} {
			e := history.EstimateFromRecords(m.Dataset.Records, r.Cluster, r.Repository, typ, m.Dataset.Now, history.P90, 90*time.Minute, 0)
			fmt.Fprintf(b, "estimate %-4s %s conservative=%s method=%s samples=%d p75=%s p90=%s freshness=%s quality=%s\n", typ, e.Duration.Round(time.Minute), e.PlanningDuration.Round(time.Minute), e.Method, e.Observations, e.P75.Round(time.Minute), e.P90.Round(time.Minute), e.Freshness.Round(time.Hour), e.Quality)
		}
		fmt.Fprintln(b, "Historical policy assessments:")
		for _, h := range m.Dataset.PolicyHistory {
			if h.TargetID != r.TargetID {
				continue
			}
			var assessments []policy.Assessment
			if err := json.Unmarshal(h.Result, &assessments); err != nil {
				fmt.Fprintf(b, "%s %s assessment data invalid: %v\n", h.AssessedAt.Format("01-02 15:04"), h.PolicyID, err)
				continue
			}
			state := assessmentState(assessments)
			fmt.Fprintf(b, "%s policy=%s state=%s metrics=%d\n", h.AssessedAt.Format("01-02 15:04"), h.PolicyID, state, len(assessments))
		}
	}
	fmt.Fprintln(b, "`a` toggles selected/all fleet; `f` cycles backup type; search filters host/cluster/repository/type/source.")
}
func renderPolicy(b *strings.Builder, m Model) {
	writeSelectedStrategySummary(b, m)
	r, ok := m.selectedRow()
	if !ok {
		fmt.Fprintln(b, "Select a target to inspect policy evidence.")
		return
	}
	fmt.Fprintf(b, "Target %s · configured policy %s · required repositories %s\n", r.TargetID, r.Target.Policy, strings.Join(r.PolicyConfig.RequiredRepositories, ","))
	fmt.Fprintln(b, "METRIC                 REPOSITORY STATE           OBSERVED                  REQUIRED                  REASON")
	for _, a := range r.Assessments {
		observed := a.Observed
		due := ""
		if a.EvidenceAt != nil {
			observed += " @ " + a.EvidenceAt.Format("01-02 15:04")
			if duration, err := time.ParseDuration(a.Required); err == nil {
				due = a.EvidenceAt.Add(duration).Format("01-02 15:04")
			}
		}
		fmt.Fprintf(b, "%-22s %-10s %-14s %-25s %-25s due=%-13s %s\n", a.Metric, a.RepositoryID, m.statusBadge(string(a.State)), observed, a.Required, due, a.Reason)
	}
	fmt.Fprintln(b, "Substitution applies only through the configured full/diff/incr-satisfies-latest flags.")
	if m.Dataset != nil {
		count := 0
		for _, h := range m.Dataset.PolicyHistory {
			if h.TargetID == r.TargetID {
				count++
			}
		}
		fmt.Fprintf(b, "Historical policy assessments stored: %d\n", count)
	}
}
func renderPITR(b *strings.Builder, m Model) {
	r, o, ok := m.selectedObservation()
	if !ok || o == nil {
		fmt.Fprintln(b, "Select a target to inspect PITR evidence.")
		fmt.Fprintln(b, "WAL continuity: NOT EVALUATED\nRepository integrity: NOT VERIFIED\nRecovery demonstrated: NO\nPITR coverage: UNKNOWN")
		return
	}
	fmt.Fprintf(b, "Target %s · cluster %s · repository %s · PostgreSQL generation %s\n", r.TargetID, r.Cluster, r.Repository, oGeneration(o))
	fmt.Fprintf(b, "Observation timestamp: %s · source: %s · observation id: %s\n", o.ObservedAt.Format(time.RFC3339), o.Source, o.ID)
	for _, x := range o.Backups {
		fmt.Fprintf(b, "backup %s refs=%s WAL range=%s..%s\n", x.Label, strings.Join(x.References, ","), x.ArchiveStart, x.ArchiveStop)
	}
	timelines := map[string]bool{}
	for _, x := range o.Backups {
		for _, wal := range []string{x.ArchiveStart, x.ArchiveStop} {
			if len(wal) >= 8 {
				timelines[wal[:8]] = true
			}
		}
	}
	ids := make([]string, 0, len(timelines))
	for id := range timelines {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fmt.Fprintf(b, "Timeline identifiers observed in WAL endpoints: %s\n", strings.Join(ids, ", "))
	fmt.Fprintln(b, "WAL continuity: NOT EVALUATED\nRepository integrity: NOT VERIFIED\nRecovery demonstrated: NO\nPITR coverage: UNKNOWN")
}
func oGeneration(o *metadata.Observation) string {
	if len(o.Backups) == 0 {
		return "UNKNOWN"
	}
	return o.Backups[0].SystemID + " / PG " + o.Backups[0].PGVersion
}
func renderDiagnostics(b *strings.Builder, m Model) {
	writeSelectedStrategySummary(b, m)
	rows := m.Diagnostics
	if m.DiagnosticFilter != "" {
		out := make([]Diagnostic, 0, len(rows))
		for _, d := range rows {
			if d.Severity == m.DiagnosticFilter {
				out = append(out, d)
			}
		}
		rows = out
	}
	if m.Filter != "" && !strings.HasPrefix(m.Filter, "\x00") {
		q := strings.ToLower(m.Filter)
		out := make([]Diagnostic, 0, len(rows))
		for _, d := range rows {
			if strings.Contains(strings.ToLower(d.Severity+" "+d.Source+" "+d.Code+" "+d.ClusterID+" "+d.Message), q) {
				out = append(out, d)
			}
		}
		rows = out
	}
	fmt.Fprintf(b, "Diagnostics: %d · severity=%s · sourced from metadata, chain, policy, history, scheduler and independent validators\n", len(rows), map[bool]string{true: "all", false: m.DiagnosticFilter}[m.DiagnosticFilter == ""])
	for i, d := range rows {
		if i >= max(1, m.Height-10) {
			break
		}
		fmt.Fprintf(b, "%-7s %-22s %-24s %-15s %s\n", d.Severity, d.Source, d.Code, d.ClusterID, d.Message)
	}
	if len(rows) == 0 {
		fmt.Fprintln(b, "No diagnostics available from current evidence. No log entries are fabricated.")
	}
}
