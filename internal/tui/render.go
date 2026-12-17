package tui

import (
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
	"sort"
	"strings"
	"time"
	"unicode"
)

func renderModel(m Model) string {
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
	head := []string{" pgBackFleet  v0.5.0-alpha.1   " + mode, fleetSummary(m)}
	filter := m.Filter
	if m.Screen == "History" {
		filter = m.HistoryFilter
	}
	context := strings.ToUpper(m.Screen)
	if m.Screen == "Fleet" {
		context += "   group " + m.Group + " · sort " + m.Sort + " ↑"
	}
	if m.Screen == "Scheduler" || m.Screen == "Resources" {
		context += "   horizon " + m.Horizon + " · strategy " + selectedStrategy(m)
	}
	if filter != "" {
		context += "   / " + strings.TrimPrefix(filter, "\x00")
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
	context += fmt.Sprintf("   · focus %d/3", m.Focus+1)
	head = append(head, context)
	var body strings.Builder
	switch m.Screen {
	case "Fleet":
		renderFleet(&body, m)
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
	visible := make([]string, 0, layout.ViewportRows)
	for i := 0; i < len(content) && len(visible) < layout.ViewportRows; i++ {
		visible = append(visible, horizontalView(content[i], m.Offset, layout.Width))
	}
	for len(visible) < layout.ViewportRows {
		visible = append(visible, "")
	}
	keys := "↑↓ PgUp/Dn Home/End Tab Enter / T theme ? q"
	if m.LiveEnabled {
		keys = "↑↓ PgUp/Dn Home/End Tab Enter / r refresh T theme ? q"
	}
	if m.Help {
		keys = screenHelp(m.Screen)
	}
	if m.CalcError != "" {
		keys = "Schedule: " + m.CalcError
	}
	status := "READ ONLY · offline · resource values are scheduling tokens, not measured CPU, bandwidth or IOPS"
	if m.LiveEnabled {
		status = "READ ONLY · live collection enabled · retained observations may be STALE"
	}
	if layout.Width < 112 {
		status = "READ ONLY · offline · capacity values are scheduling tokens"
		if m.LiveEnabled {
			status = "READ ONLY · live collection · retained evidence may be STALE"
		}
	}
	lines := append(head, visible...)
	lines = append(lines, navigationBar(m), keys, status)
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
			case layout.Height - 3:
				role = "active"
			case layout.Height - 2, layout.Height - 1:
				role = "muted"
			default:
				role = lineRole(rows[i])
			}
			rows[i] = m.styleLine(rows[i], role, layout.Width)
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
		targets[r.TargetID] = true
		repos[r.Repository] = true
		state := strings.ToUpper(r.Policy)
		if rank[state] == 0 {
			state = "UNKNOWN"
		}
		if rank[state] > rank[stateByTarget[r.TargetID]] {
			stateByTarget[r.TargetID] = state
		}
		if strings.Contains(strings.ToUpper(r.Freshness), "STALE") {
			staleByTarget[r.TargetID] = true
		}
	}
	states := map[string]int{"PASS": 0, "WARNING": 0, "FAIL": 0, "UNKNOWN": 0, "STALE": len(staleByTarget)}
	for _, state := range stateByTarget {
		states[state]++
	}
	return fmt.Sprintf("Targets %d · Repositories %d    PASS %d  WARN %d  FAIL %d  ? %d  STALE %d", len(targets), len(repos), states["PASS"], states["WARNING"], states["FAIL"], states["UNKNOWN"], states["STALE"])
}

func navigationBar(m Model) string {
	names := []string{"Fleet", "Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"}
	if m.Width < 112 {
		names = []string{"Fleet", "Backups", "Sched", "Res", "Hist", "Policy", "PITR", "Diag"}
	}
	parts := make([]string, 0, len(names))
	for i, name := range names {
		label := fmt.Sprintf("F%d %s", i+1, name)
		if name == m.Screen {
			label = "[" + label + "]"
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "  ")
}

func lineRole(line string) string {
	if strings.HasPrefix(line, ">") {
		return "selected"
	}
	for _, token := range []string{"FAIL", "ERROR", "OVERDUE", "CONFLICT", "MISSED", "SATURATED", "OVERSUBSCRIBED"} {
		if strings.Contains(line, token) {
			return "fail"
		}
	}
	if strings.Contains(line, "WARNING") || strings.Contains(line, "EXTERNAL") {
		return "warning"
	}
	if strings.Contains(line, "STALE") {
		return "stale"
	}
	if strings.Contains(line, "PASS") {
		return "pass"
	}
	if strings.Contains(line, "UNKNOWN") || strings.Contains(line, "NOT VERIFIED") || strings.Contains(line, "NOT EVALUATED") {
		return "unknown"
	}
	return "text"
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
func renderFleet(b *strings.Builder, m Model) {
	rows := m.Visible()
	if len(rows) == 0 {
		fmt.Fprintln(b, "No observations match. Missing evidence is UNKNOWN, never healthy.")
		return
	}
	if m.Width < 112 {
		fmt.Fprintln(b, "HOST    CLUSTER    REPO  FULL      DIFF      INCR      LATEST   CHAIN   STATE")
	} else {
		fmt.Fprintln(b, "HOST     CLUSTER      REPOSITORY FULL        DIFF        INCR        LATEST      CHAIN      POLICY   FRESH")
	}
	lastGroup := ""
	limit := max(1, (m.Height-8)/2)
	start := min(max(0, m.FleetOffset), max(0, len(rows)-1))
	end := min(len(rows), start+limit)
	for i := start; i < end; i++ {
		r := rows[i]
		g := groupValue(r, m.Group)
		if g != lastGroup {
			fmt.Fprintf(b, "[%s: %s]\n", m.Group, g)
			lastGroup = g
		}
		mark := " "
		if i == m.Cursor {
			mark = ">"
		}
		next, duration := r.NextBackup, r.Duration
		if next == "" {
			next = "UNKNOWN"
		}
		if duration == "" {
			duration = "UNKNOWN"
		}
		if m.Width < 112 {
			fmt.Fprintf(b, "%s%-7.7s %-9.9s %-5.5s %-9.9s %-9.9s %-9.9s %-8.8s %-7.7s %-7.7s\n", mark, r.Host, r.Cluster, r.Repository, r.LatestFull, r.LatestDiff, r.LatestIncr, r.Latest, r.Chain, r.Policy)
		} else {
			fresh := r.Freshness
			if strings.HasPrefix(strings.ToUpper(fresh), "STALE") {
				fresh = "STALE"
			}
			fmt.Fprintf(b, "%s%-8.8s %-12.12s %-11.11s %-11.11s %-11.11s %-11.11s %-11.11s %-10.10s %-8.8s %-6.6s\n", mark, r.Host, r.Cluster, r.Repository, r.LatestFull, r.LatestDiff, r.LatestIncr, r.Latest, r.Chain, r.Policy, fresh)
		}
	}
	fmt.Fprintf(b, "%d target/repository rows · %d clusters · showing %d–%d · ↑/↓ select, Enter detail\n", len(rows), uniqueClusters(rows), start+1, end)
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
func renderScheduler(b *strings.Builder, m Model) {
	cluster := "all clusters"
	if selected, ok := m.selectedRow(); ok {
		cluster = selected.Cluster
	}
	mode := "configured advisory"
	if m.Dataset != nil && m.Dataset.Synthetic {
		mode = "synthetic simulation"
	}
	fmt.Fprintf(b, "ADVISORY · %s · horizon %s · selected cluster %s · no execution\n", mode, m.Horizon, cluster)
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
	writeOutcomeSummary(b, m.Schedule.Results[min(m.Schedule.Selected, len(m.Schedule.Results)-1)])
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
	fmt.Fprintln(b, "JOB                    PLANNED       ACTUAL        DELAY     ESTIMATE  COMPLETE      DEADLINE      STATUS / RESOURCES")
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
		fmt.Fprintf(b, "%-22s %-13s %-13s %-9s %-9s %-13s %-13s %s p=%d %v\n", d.JobID, planned, actual, delay, j.Duration.Round(time.Minute), complete, j.Deadline.Format("01-02 15:04"), d.Status, j.Priority, requirements(j.Requirements))
		if i == m.JobCursor {
			fmt.Fprintf(b, "  explanation: %s · requested=%s qualifying=%s potential-effective=%s estimate-type=%s dependencies=%s · estimate=%s samples=%d quality=%s\n", strings.Join(d.Reasons, "; "), j.Type, j.QualifyingBackupType, j.PotentialEffectiveType, j.EstimateBackupType, j.DependencyEvidence, j.EstimateMethod, j.EstimateEvidence, j.EstimateQuality)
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
	writeOutcomeSummary(b, result)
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
	fmt.Fprintf(b, "Intervals=%d · planned peak=%d/%d · simulated actual peak=%d/%d · saturated=%t\n", len(use), plannedPeak, res.Capacity, actualPeak, res.Capacity, plannedPeak >= res.Capacity || actualPeak >= res.Capacity)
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

func writeOutcomeSummary(b *strings.Builder, r StrategyResult) {
	fmt.Fprintf(b, "Planned scheduled jobs=%d · missed obligations=%d · unscheduled=%d · resource violations=%d\n", r.Metrics.Scheduled, r.Metrics.DeadlineViolations, r.Metrics.Unscheduled, r.Metrics.ResourceViolations)
	if !r.Simulated {
		fmt.Fprintln(b, "Simulated completed jobs=N/A · missed obligations=N/A")
		fmt.Fprintln(b, "Simulated scheduler-induced violations=N/A · external violations=N/A")
		return
	}
	completed := map[string]bool{}
	for _, x := range r.Simulation.Executions {
		if !x.External {
			completed[x.JobID] = true
		}
	}
	schedulerViolations, externalViolations := 0, 0
	for _, v := range r.Simulation.Validation {
		switch v.Code {
		case "scheduler_resource_oversubscription", "deadline_violation", "dependency_violation":
			schedulerViolations++
		case "external_resource_oversubscription":
			externalViolations++
		}
	}
	fmt.Fprintf(b, "Simulated completed jobs=%d · missed obligations=%d\n", len(completed), r.Simulation.Missed)
	fmt.Fprintf(b, "Simulated scheduler-induced violations=%d · external violations=%d\n", schedulerViolations, externalViolations)
}
func scheduleIsCurrent(m Model) bool {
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
		fmt.Fprintf(b, "%-22s %-10s %-14s %-25s %-25s due=%-13s %s\n", a.Metric, a.RepositoryID, a.State, observed, a.Required, due, a.Reason)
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
