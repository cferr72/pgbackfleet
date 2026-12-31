package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
)

func NewDatasetModel(d *Dataset) Model {
	m := New(nil)
	m.Dataset = d
	if d == nil {
		return m
	}
	m.Rows = projectFleet(d)
	m.Diagnostics = append([]Diagnostic(nil), d.Diagnostics...)
	return m
}
func projectFleet(d *Dataset) []FleetRow {
	sites := map[string]string{}
	for _, s := range d.Config.Sites {
		sites[s.ID] = s.Name
		if sites[s.ID] == "" {
			sites[s.ID] = s.ID
		}
	}
	hosts := map[string]string{}
	for _, h := range d.Config.Hosts {
		hosts[h.ID] = sites[h.SiteID]
	}
	clusters := map[string]string{}
	for _, c := range d.Config.Clusters {
		clusters[c.ID] = c.Criticality
	}
	out := []FleetRow{}
	for _, tr := range d.Report.Targets {
		staleRepositories := map[string]bool{}
		for _, id := range tr.StaleRepositories {
			staleRepositories[id] = true
		}
		for _, repo := range tr.Target.Repositories {
			var obs *metadata.Observation
			for i := range tr.Observations {
				if tr.Observations[i].RepositoryID == repo.ID {
					obs = &tr.Observations[i]
					break
				}
			}
			assess := []policy.Assessment{}
			for _, a := range tr.Assessments {
				if a.RepositoryID == "" || a.RepositoryID == repo.ID {
					assess = append(assess, a)
				}
			}
			state := assessmentState(assess)
			fresh := "UNKNOWN"
			if staleRepositories[repo.ID] {
				fresh = "STALE (retained after failed refresh)"
			}
			if obs != nil {
				age := d.Now.Sub(obs.ObservedAt)
				if !staleRepositories[repo.ID] {
					fresh = age.Round(time.Hour).String()
				}
				maxAge, parseErr := time.ParseDuration(d.Config.Policies[tr.Target.Policy].ObservationMaxAge)
				if parseErr != nil {
					maxAge = 24 * time.Hour
				}
				if age < 0 || age > maxAge {
					fresh = "STALE"
				}
			}
			row := FleetRow{Host: tr.Target.HostID, Site: hosts[tr.Target.HostID], Cluster: tr.Target.ClusterID, Stanza: tr.Target.Stanza, Repository: repo.ID, PG: "UNKNOWN", Latest: "UNKNOWN", Chain: "UNKNOWN", Policy: string(state), Freshness: fresh, Criticality: clusters[tr.Target.ClusterID], TargetID: tr.Target.ID, Target: tr.Target, PolicyConfig: d.Config.Policies[tr.Target.Policy], Assessments: assess, DataQuality: "metadata unavailable"}
			if obs != nil {
				row.Observations = []metadata.Observation{*obs}
				row.Chain = obs.ChainState
				row.DataQuality = observationQuality(*obs)
				latest := map[string]time.Time{}
				for _, b := range obs.Backups {
					if b.Stop == nil || b.Error == nil || *b.Error {
						continue
					}
					if old, ok := latest[b.Type]; !ok || b.Stop.After(old) {
						latest[b.Type] = *b.Stop
					}
				}
				row.LatestFull = formatTime(latest["full"])
				row.LatestDiff = formatTime(latest["diff"])
				row.LatestIncr = formatTime(latest["incr"])
				var most time.Time
				for _, t := range latest {
					if t.After(most) {
						most = t
					}
				}
				row.Latest = formatTime(most)
				if len(obs.Backups) > 0 {
					b := obs.Backups[0]
					row.PG = b.PGVersion
				}
			}
			// Latest is repository-specific completion data from this observation.
			// The qualifying-backup policy assessment can come from another repo.
			est := history.EstimateFromRecords(d.Records, tr.Target.ClusterID, repo.ID, "full", d.Now, history.P90, 90*time.Minute, 0)
			row.Duration = est.PlanningDuration.Round(time.Minute).String()
			row.NextBackup = nextBackup(row, obs, d.Now)
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Cluster == out[j].Cluster {
			return out[i].Repository < out[j].Repository
		}
		return out[i].Cluster < out[j].Cluster
	})
	return out
}

func observationQuality(o metadata.Observation) string {
	warnings := append([]string(nil), o.ChainIssues...)
	for _, x := range []struct {
		name  string
		state metadata.FieldState
	}{{"repository collection", o.RepositoryCollectionState}, {"database collection", o.DatabaseCollectionState}, {"backup collection", o.BackupCollectionState}, {"stanza status", o.StanzaStatusState}} {
		if x.state != metadata.Value {
			warnings = append(warnings, x.name+" state="+string(x.state))
		}
	}
	if o.RepositoryCode == nil {
		warnings = append(warnings, "repository status code is missing")
	} else if *o.RepositoryCode != 0 {
		warnings = append(warnings, fmt.Sprintf("repository status code=%d", *o.RepositoryCode))
	}
	for _, b := range o.Backups {
		for _, x := range []struct {
			name  string
			state metadata.FieldState
		}{{"type", b.TypeState}, {"label", b.LabelState}, {"start", b.StartState}, {"stop", b.StopState}, {"size", b.SizeState}, {"references", b.ReferencesState}} {
			if x.state == metadata.Missing || x.state == metadata.Invalid {
				warnings = append(warnings, b.Label+" "+x.name+"="+string(x.state))
			}
		}
	}
	if len(warnings) == 0 {
		return "normalized fields present"
	}
	return strings.Join(warnings, "; ")
}
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "UNKNOWN"
	}
	return t.UTC().Format("01-02 15:04")
}
func assessmentState(as []policy.Assessment) policy.State {
	rank := map[policy.State]int{policy.Fail: 5, policy.Unknown: 4, policy.Warning: 3, policy.Pass: 2, policy.NotApplicable: 1}
	s := policy.NotApplicable
	for _, a := range as {
		if rank[a.State] > rank[s] {
			s = a.State
		}
	}
	if len(as) == 0 {
		return policy.Unknown
	}
	return s
}
func nextBackup(r FleetRow, o *metadata.Observation, now time.Time) string {
	var due time.Time
	typ := ""
	for _, a := range r.Assessments {
		if a.State == policy.Fail || a.State == policy.Unknown {
			switch a.Metric {
			case "full_age":
				return "FULL overdue/unknown"
			case "differential_age":
				return "DIFF overdue/unknown"
			case "incremental_age":
				return "INCR overdue/unknown"
			case "latest_backup_age":
				return "Required backup overdue/unknown"
			}
		}
		if a.EvidenceAt == nil {
			continue
		}
		d, err := time.ParseDuration(a.Required)
		if err != nil {
			continue
		}
		kind := map[string]string{"full_age": "full", "differential_age": "differential", "incremental_age": "incremental", "latest_backup_age": "qualifying backup"}[a.Metric]
		if kind == "" {
			continue
		}
		candidate := a.EvidenceAt.Add(d)
		if due.IsZero() || candidate.Before(due) {
			due = candidate
			typ = kind
		}
	}
	if o == nil {
		return "UNKNOWN: no observation"
	}
	if !due.IsZero() {
		if due.Before(now) {
			return fmt.Sprintf("%s overdue since %s", strings.ToUpper(typ), due.UTC().Format("01-02 15:04"))
		}
		return fmt.Sprintf("%s due %s", strings.ToUpper(typ), due.UTC().Format("01-02 15:04"))
	}
	return "No policy deadline available"
}
func groupValue(r FleetRow, g string) string {
	switch g {
	case "site":
		return r.Site
	case "cluster":
		return r.Cluster
	case "repository":
		return r.Repository
	case "policy":
		return r.Target.Policy
	case "criticality":
		return r.Criticality
	case "resource group":
		if len(r.Target.ResourceGroups) > 0 {
			return r.Target.ResourceGroups[0]
		}
		return "(none)"
	default:
		return r.Host
	}
}
func (m Model) selectedRow() (FleetRow, bool) {
	rows := m.Visible()
	if len(rows) == 0 {
		return FleetRow{}, false
	}
	i := m.Cursor
	switch m.Screen {
	case "Policy":
		i = m.PolicyCursor
	case "PITR":
		i = m.PITRCursor
	}
	if i < 0 {
		i = 0
	}
	if i >= len(rows) {
		i = len(rows) - 1
	}
	return rows[i], true
}
func (m Model) selectedObservation() (FleetRow, *metadata.Observation, bool) {
	r, ok := m.selectedRow()
	if !ok {
		return r, nil, false
	}
	if len(r.Observations) == 0 {
		return r, nil, true
	}
	return r, &r.Observations[0], true
}

func selectedBackups(m Model) []metadata.Backup {
	_, o, ok := m.selectedObservation()
	if !ok || o == nil {
		return nil
	}
	backups := append([]metadata.Backup(nil), o.Backups...)
	sort.SliceStable(backups, func(i, j int) bool {
		if backups[i].Start == nil {
			return false
		}
		if backups[j].Start == nil {
			return true
		}
		return backups[i].Start.Before(*backups[j].Start)
	})
	return backups
}

func schedulerDecisions(m Model) []scheduler.Decision {
	if !scheduleIsCurrent(m) || len(m.Schedule.Results) == 0 {
		return nil
	}
	r := m.Schedule.Results[min(max(0, m.Schedule.Selected), len(m.Schedule.Results)-1)]
	cluster := "all clusters"
	if row, ok := m.selectedRow(); ok {
		cluster = row.Cluster
	}
	inCluster := map[string]bool{}
	for i := range r.Jobs {
		if r.Jobs[i].ClusterID == cluster {
			inCluster[r.Jobs[i].ID] = true
		}
	}
	out := []scheduler.Decision{}
	for _, d := range r.Plan.Decisions {
		if d.JobID == "" {
			continue
		}
		if cluster != "all clusters" && !inCluster[d.JobID] {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start.Equal(out[j].Start) {
			return out[i].JobID < out[j].JobID
		}
		return out[i].Start.Before(out[j].Start)
	})
	return out
}
func (m Model) selectedHistory() []history.Record {
	if m.Dataset == nil {
		return nil
	}
	r, ok := m.selectedRow()
	out := []history.Record{}
	for _, x := range m.Dataset.Records {
		if !m.HistoryAll && ok && x.ClusterID != r.Cluster {
			continue
		}
		if !m.HistoryAll && ok && x.RepositoryID != r.Repository {
			continue
		}
		if q := strings.ToLower(cleanFilter(m.HistoryFilter)); q != "" {
			host := ""
			for _, target := range m.Dataset.Config.Targets {
				if target.ClusterID == x.ClusterID {
					host = target.HostID
					break
				}
			}
			if !strings.Contains(strings.ToLower(host+" "+x.ClusterID+" "+x.RepositoryID+" "+x.BackupType+" "+x.Source+" "+x.SourceID), q) {
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

func (m *Model) openResourceJobs() {
	if m.Schedule == nil || len(m.Schedule.Scenario.Resources) == 0 || len(m.Schedule.Results) == 0 {
		return
	}
	resource := m.Schedule.Scenario.Resources[m.ResourceCursor%len(m.Schedule.Scenario.Resources)].ID
	selected := min(m.Schedule.Selected, len(m.Schedule.Results)-1)
	result := m.Schedule.Results[selected]
	if m.Focus == 2 {
		jobs := m.selectedResourceJobs()
		if len(jobs) == 0 {
			return
		}
		job := jobs[min(max(0, m.ResourceJobCursor), len(jobs)-1)]
		for i, row := range m.Visible() {
			if row.Cluster == job.ClusterID && row.Repository == job.RepositoryID {
				m.Cursor = i
				break
			}
		}
		for i, decision := range schedulerDecisions(*m) {
			if decision.JobID == job.ID {
				m.JobCursor = i
				break
			}
		}
		m.switchScreen("Scheduler")
		return
	}
	decisions := append([]scheduler.Decision(nil), result.Plan.Decisions...)
	sort.Slice(decisions, func(i, j int) bool {
		if decisions[i].Start.Equal(decisions[j].Start) {
			return decisions[i].JobID < decisions[j].JobID
		}
		return decisions[i].Start.Before(decisions[j].Start)
	})
	for _, d := range decisions {
		job := jobByID(result.Jobs, d.JobID)
		if !hasResource(job.Requirements, resource) {
			continue
		}
		for i, row := range m.Visible() {
			if row.Cluster == job.ClusterID && row.Repository == job.RepositoryID {
				m.Cursor = i
				m.JobCursor = 0
				for _, candidate := range decisions {
					j := jobByID(result.Jobs, candidate.JobID)
					if j.ClusterID != job.ClusterID {
						continue
					}
					if candidate.JobID == d.JobID {
						break
					}
					m.JobCursor++
				}
				m.switchScreen("Scheduler")
				return
			}
		}
	}
}

func hasResource(requirements []scheduler.Requirement, id string) bool {
	for _, r := range requirements {
		if r.ResourceID == id {
			return true
		}
	}
	return false
}
