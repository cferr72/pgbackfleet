// Package planning turns explicit fleet configuration and repository-scoped
// successful observations into advisory scheduler scenarios.
package planning

import (
	"fmt"
	"sort"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

type Issue struct{ State, TargetID, RepositoryID, BackupType, Reason string }

func Build(c config.Config, records []history.Record, now time.Time, horizon time.Duration) (scheduler.Scenario, []Issue, error) {
	if horizon <= 0 || now.IsZero() {
		return scheduler.Scenario{}, nil, fmt.Errorf("planning requires an as-of time and positive horizon")
	}
	groups := map[string]config.ResourceGroup{}
	for _, g := range c.ResourceGroups {
		groups[g.ID] = g
	}
	for id, r := range c.Resources {
		cap := r.Capacity
		groups[id] = config.ResourceGroup{ID: id, Kind: r.Kind, Capacity: &cap, PhysicalID: r.PhysicalID}
	}
	resources := []scheduler.Resource{}
	for _, g := range c.ResourceGroups {
		if g.Capacity == nil {
			continue
		}
		resources = append(resources, scheduler.Resource{ID: g.ID, Kind: g.Kind, Capacity: *g.Capacity, PhysicalID: g.PhysicalID})
	}
	for id, r := range c.Resources {
		resources = append(resources, scheduler.Resource{ID: id, Kind: r.Kind, Capacity: r.Capacity, PhysicalID: r.PhysicalID})
	}
	s := scheduler.Scenario{Name: c.Fleet.ID + " configured fleet", GeneratedAt: now.UTC(), Horizon: horizon, Resources: resources}
	issues := []Issue{}
	for _, target := range c.Targets {
		policy := c.Policies[target.Policy]
		loc := time.UTC
		if policy.TimeZone != "" {
			var err error
			loc, err = time.LoadLocation(policy.TimeZone)
			if err != nil {
				return s, issues, fmt.Errorf("policy %q has invalid timezone: %w", target.Policy, err)
			}
		}
		for _, repo := range target.Repositories {
			types := []struct{ name, age string }{{"full", policy.FullMaxAge}, {"diff", policy.DiffMaxAge}, {"incr", policy.IncrMaxAge}}
			for _, typ := range types {
				if typ.age == "" {
					continue
				}
				maxAge, _ := time.ParseDuration(typ.age)
				completion, ok := latestSuccess(records, target, repo, typ.name, now)
				if !ok {
					completion, ok = substituteSuccess(records, target, repo, typ.name, policy, now)
				}
				if !ok {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, typ.name, "no qualifying successful repository-scoped backup timestamp"})
					continue
				}
				if policy.ObservationMaxAge != "" {
					age, _ := time.ParseDuration(policy.ObservationMaxAge)
					if now.Sub(completion.observed) > age {
						issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, typ.name, "latest qualifying backup evidence is stale"})
						continue
					}
				}
				duration, method, evidence, quality, err := estimateDuration(records, target, repo, typ.name, now, policy)
				if err != nil {
					issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, typ.name, err.Error()})
					continue
				}
				deadline := completion.completed.Add(maxAge).UTC()
				requirements, err := requirementsFor(c, target, repo, groups)
				if err != nil {
					return s, issues, err
				}
				if len(requirements) == 0 {
					issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, typ.name, "no explicit resource requirements are configured"})
					continue
				}
				windows := windowsFor(c.BackupWindows, target.Policy, loc, now, horizon)
				blackouts := blackoutsFor(c.Blackouts)
				job := scheduler.Job{ID: target.ID + "/" + repo.ID + "/" + typ.name, FleetID: c.Fleet.ID, SiteID: siteFor(c, target.HostID), ClusterID: target.ClusterID, ExecutionHostID: target.HostID, PostgresHostID: postgresHost(c, target.ClusterID), PostgreSQLMajor: completion.pgMajor, Stanza: target.Stanza, RepositoryID: repo.ID, Type: scheduler.BackupType(typ.name), PolicyID: target.Policy, Required: true, Priority: priority(policy.Criticality), Release: completion.completed.UTC(), Deadline: deadline, Duration: duration, EstimateMethod: method, EstimateEvidence: evidence, EstimateQuality: quality, Requirements: requirements, Windows: windows, Blackouts: blackouts}
				if schedule, found := existingSchedule(c, target.ID, repo.ID, typ.name); found {
					job.OriginalStart = nextLocalTime(now, loc, schedule.At)
				}
				s.Jobs = append(s.Jobs, job)
			}
		}
	}
	for _, r := range c.ExternalReservations {
		start, _ := time.Parse(time.RFC3339, r.Start)
		end, _ := time.Parse(time.RFC3339, r.End)
		for _, id := range r.ResourceGroups {
			if groups[id].Capacity == nil {
				return s, issues, fmt.Errorf("external reservation %q uses resource %q without explicit capacity", r.ID, id)
			}
		}
		reqs := []scheduler.Requirement{}
		for _, id := range r.ResourceGroups {
			reqs = append(reqs, scheduler.Requirement{ResourceID: id, Units: r.Units})
		}
		s.Reservations = append(s.Reservations, scheduler.Reservation{ID: r.ID, Start: start.UTC(), End: end.UTC(), Requirements: reqs, Source: "configured external reservation"})
	}
	for _, j := range s.Jobs {
		for _, q := range j.Requirements {
			if groups[q.ResourceID].Capacity == nil {
				return s, issues, fmt.Errorf("job %q requires resource %q without explicit capacity", j.ID, q.ResourceID)
			}
		}
	}
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].TargetID == issues[j].TargetID {
			if issues[i].RepositoryID == issues[j].RepositoryID {
				return issues[i].BackupType < issues[j].BackupType
			}
			return issues[i].RepositoryID < issues[j].RepositoryID
		}
		return issues[i].TargetID < issues[j].TargetID
	})
	return s, issues, nil
}

type evidence struct {
	completed, observed time.Time
	pgMajor             int
}

func latestSuccess(rs []history.Record, t config.Target, r config.Repository, typ string, asOf time.Time) (evidence, bool) {
	var latest evidence
	for _, x := range rs {
		if x.TargetID != t.ID || x.ClusterID != t.ClusterID || x.RepositoryID != r.ID || x.BackupType != typ || x.CompletedAt == nil || x.CompletedAt.After(asOf) || x.ObservedAt.After(asOf) || (x.ErrorValue != nil && *x.ErrorValue) {
			continue
		}
		if t.SystemID != "" && x.SystemID != "" && x.SystemID != t.SystemID {
			continue
		}
		if x.CompletedAt.After(latest.completed) {
			major := 0
			fmt.Sscanf(x.PGVersion, "%d", &major)
			latest = evidence{*x.CompletedAt, x.ObservedAt, major}
		}
	}
	return latest, !latest.completed.IsZero()
}
func substituteSuccess(rs []history.Record, t config.Target, r config.Repository, typ string, p config.Policy, asOf time.Time) (evidence, bool) {
	switch typ {
	case "diff":
		if p.FullSatisfiesDiff {
			return latestSuccess(rs, t, r, "full", asOf)
		}
	case "incr":
		if p.FullSatisfiesIncr {
			if e, ok := latestSuccess(rs, t, r, "full", asOf); ok {
				return e, true
			}
		}
		if p.DiffSatisfiesIncr {
			return latestSuccess(rs, t, r, "diff", asOf)
		}
	}
	return evidence{}, false
}
func estimateDuration(rs []history.Record, t config.Target, r config.Repository, typ string, now time.Time, p config.Policy) (time.Duration, string, int, string, error) {
	var method history.Method
	switch p.Estimator {
	case "last_successful":
		method = history.LastSuccessful
	case "rolling_median":
		method = history.RollingMedian
	case "p75":
		method = history.P75
	case "ewma":
		method = history.EWMA
	case "size_adjusted":
		method = history.SizeAdjusted
	default:
		method = history.P90
	}
	var fallback time.Duration
	if p.FallbackDuration != "" {
		fallback, _ = time.ParseDuration(p.FallbackDuration)
	}
	est := history.EstimateFromRecords(rs, t.ClusterID, r.ID, typ, now, method, fallback, 0)
	if est.Observations == 0 && fallback <= 0 {
		return 0, "", 0, "", fmt.Errorf("no successful duration evidence and no configured fallback")
	}
	if est.Duration <= 0 {
		return 0, "", 0, "", fmt.Errorf("duration estimate is unavailable")
	}
	return est.PlanningDuration, string(est.Method), est.Observations, est.Quality, nil
}
func requirementsFor(c config.Config, t config.Target, r config.Repository, groups map[string]config.ResourceGroup) ([]scheduler.Requirement, error) {
	ids := map[string]bool{}
	for _, id := range t.ResourceGroups {
		ids[id] = true
	}
	for _, id := range r.ResourceGroups {
		ids[id] = true
	}
	for _, h := range c.Hosts {
		if h.ID == t.HostID {
			for _, id := range h.ResourceGroups {
				ids[id] = true
			}
		}
	}
	if cl := clusterFor(c, t.ClusterID); cl.PostgresHostID != "" {
		for _, h := range c.Hosts {
			if h.ID == cl.PostgresHostID {
				for _, id := range h.ResourceGroups {
					ids[id] = true
				}
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	out := []scheduler.Requirement{}
	for id := range ids {
		g, ok := groups[id]
		if !ok {
			return nil, fmt.Errorf("target %q references unresolved resource group %q", t.ID, id)
		}
		if g.Capacity == nil {
			return nil, fmt.Errorf("resource group %q has no explicit capacity", id)
		}
		out = append(out, scheduler.Requirement{ResourceID: id, Units: 1})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ResourceID < out[j].ResourceID })
	return out, nil
}
func windowsFor(ws []config.BackupWindow, policy string, loc *time.Location, now time.Time, h time.Duration) []scheduler.Window {
	out := []scheduler.Window{}
	for _, w := range ws {
		if w.Policy != policy {
			continue
		}
		sh, _ := time.Parse("15:04", w.Start)
		eh, _ := time.Parse("15:04", w.End)
		local := now.In(loc)
		for day := -1; time.Duration(day)*24*time.Hour <= h+24*time.Hour; day++ {
			d := local.AddDate(0, 0, day)
			start := time.Date(d.Year(), d.Month(), d.Day(), sh.Hour(), sh.Minute(), 0, 0, loc)
			end := time.Date(d.Year(), d.Month(), d.Day(), eh.Hour(), eh.Minute(), 0, 0, loc)
			if !end.After(start) {
				end = end.AddDate(0, 0, 1)
			}
			if end.After(now) && start.Before(now.Add(h)) {
				out = append(out, scheduler.Window{Start: start.UTC(), End: end.UTC()})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}
func blackoutsFor(bs []config.Blackout) []scheduler.Blackout {
	out := []scheduler.Blackout{}
	for _, b := range bs {
		s, _ := time.Parse(time.RFC3339, b.Start)
		e, _ := time.Parse(time.RFC3339, b.End)
		out = append(out, scheduler.Blackout{Start: s.UTC(), End: e.UTC(), Reason: b.Reason})
	}
	return out
}
func existingSchedule(c config.Config, target, repo, typ string) (config.ExistingSchedule, bool) {
	for _, x := range c.ExistingSchedules {
		if x.Target == target && x.Repository == repo && x.BackupType == typ {
			return x, true
		}
	}
	return config.ExistingSchedule{}, false
}
func nextLocalTime(now time.Time, loc *time.Location, clock string) time.Time {
	h, _ := time.Parse("15:04", clock)
	n := now.In(loc)
	x := time.Date(n.Year(), n.Month(), n.Day(), h.Hour(), h.Minute(), 0, 0, loc)
	if !x.After(now) {
		x = x.AddDate(0, 0, 1)
	}
	return x.UTC()
}
func siteFor(c config.Config, host string) string {
	for _, h := range c.Hosts {
		if h.ID == host {
			return h.SiteID
		}
	}
	return ""
}
func postgresHost(c config.Config, cluster string) string {
	return clusterFor(c, cluster).PostgresHostID
}
func clusterFor(c config.Config, id string) config.Cluster {
	for _, x := range c.Clusters {
		if x.ID == id {
			return x
		}
	}
	return config.Cluster{}
}
func priority(c string) int {
	switch c {
	case "critical":
		return 90
	case "high":
		return 70
	case "medium":
		return 50
	case "low":
		return 30
	default:
		return 50
	}
}
