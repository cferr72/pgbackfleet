// Package planning turns explicit fleet configuration and repository-scoped
// successful observations into advisory scheduler scenarios.
package planning

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	policyrules "pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
)

type Issue struct{ State, TargetID, RepositoryID, BackupType, Reason string }

type historyIdentity struct{ target, cluster string }

// groupHistory preserves input order, including inventory sentinels and
// conflicting observations, while limiting each planning scan to its target.
func groupHistory(records []history.Record) map[historyIdentity][]history.Record {
	groups := make(map[historyIdentity][]history.Record)
	for _, record := range records {
		key := historyIdentity{record.TargetID, record.ClusterID}
		groups[key] = append(groups[key], record)
	}
	return groups
}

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
	historyByTarget := groupHistory(records)
	for _, configuredTarget := range c.Targets {
		target := configuredTarget
		records := historyByTarget[historyIdentity{target.ID, target.ClusterID}]
		for _, cluster := range c.Clusters {
			if cluster.ID != target.ClusterID {
				continue
			}
			if target.SystemID == "" {
				target.SystemID = cluster.SystemID
			}
			if target.ClusterCriticality == "" {
				target.ClusterCriticality = cluster.Criticality
			}
			break
		}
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
			if !requiredRepository(policy, repo.ID) {
				for _, requirement := range policyrules.BackupRequirements(policy) {
					if !requirement.Global {
						issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "optional repository obligations are unsupported; only required_repositories are planned"})
					}
				}
				continue
			}
			for _, requirement := range policyrules.BackupRequirements(policy) {
				if requirement.Global {
					continue
				}
				maxAge, _ := time.ParseDuration(requirement.MaxAge)
				completion, ok := newestEligible(records, target, repo, requirement.EligibleTypes, now)
				if !ok {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "no qualifying successful repository-scoped backup timestamp"})
					continue
				}
				if policy.ObservationMaxAge != "" {
					age, _ := time.ParseDuration(policy.ObservationMaxAge)
					if now.Sub(completion.observed) > age {
						issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "latest qualifying backup evidence is stale"})
						continue
					}
				}
				effectiveType, dependencyEvidence := resolveBackupType(records, target, repo, requirement.Type, requirement.EligibleTypes, now, policy)
				if effectiveType == "" {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "potential effective backup type does not satisfy the original policy; recommendation withheld"})
					continue
				}
				estimate, err := estimateDuration(records, target, repo, effectiveType, now, policy)
				if err != nil {
					issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, requirement.Type, err.Error()})
					continue
				}
				if effectiveType == "full" && estimate.Observations == 0 {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "pgBackRest may execute a full backup, but no measured full duration is available; recommendation withheld"})
					continue
				}
				deadline := completion.completed.Add(maxAge).UTC()
				requirements, err := requirementsFor(c, target, repo, groups)
				if err != nil {
					return s, issues, err
				}
				if len(requirements) == 0 {
					issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, requirement.Type, "no explicit resource requirements are configured"})
					continue
				}
				if calendar := c.IncompleteCalendar(target.Policy, now.Add(horizon-1).In(loc)); calendar != "" && !deadline.After(now.Add(horizon)) {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, fmt.Sprintf("calendar %q is complete only through %s, before the end of the horizon; recommendation withheld", calendar, c.Calendars[calendar].CompleteThrough)})
					continue
				}
				windows, err := windowsFor(c, target.Policy, loc, now, horizon)
				if err != nil {
					return s, issues, err
				}
				blackouts := blackoutsFor(c.Blackouts)
				jobType := requirement.Type
				job := scheduler.Job{ID: target.ID + "/" + repo.ID + "/" + requirement.Type, FleetID: c.Fleet.ID, SiteID: siteFor(c, target.HostID), ClusterID: target.ClusterID, ExecutionHostID: target.HostID, PostgresHostID: postgresHost(c, target.ClusterID), PostgreSQLMajor: completion.pgMajor, Stanza: target.Stanza, RepositoryID: repo.ID, Type: scheduler.BackupType(jobType), QualifyingBackupType: completion.backupType, EstimateBackupType: scheduler.BackupType(effectiveType), PotentialEffectiveType: scheduler.BackupType(effectiveType), DependencyEvidence: dependencyEvidence, PolicyID: target.Policy, Required: true, Priority: priority(policy.Criticality), Release: completion.completed.UTC(), PreviousCompletionAt: completion.completed.UTC(), MaxCompletionInterval: maxAge, Deadline: deadline, Duration: estimate.Duration, ReservedDuration: estimate.ReservedDuration, CompletionSafetyMargin: estimate.SafetyMargin, HistoricalConfidence: estimate.Confidence, EstimateMethod: string(estimate.Method), EstimateEvidence: estimate.Observations, EstimateQuality: estimate.Quality, Requirements: requirements, Windows: windows, Blackouts: blackouts}
				if schedule, found := existingSchedule(c, target.ID, repo.ID, jobType); found {
					scheduleLoc := loc
					if schedule.TimeZone != "" {
						scheduleLoc, err = time.LoadLocation(schedule.TimeZone)
						if err != nil {
							return s, issues, err
						}
					}
					job.OriginalStart, err = nextLocalTime(now, scheduleLoc, schedule.At)
					if err != nil {
						return s, issues, fmt.Errorf("existing schedule for target %q: %w", target.ID, err)
					}
				}
				appendRecurring(&s, job, maxAge, now, horizon)
			}
		}
		requiredRepos := make([]config.Repository, 0, len(target.Repositories))
		for _, repo := range target.Repositories {
			if requiredRepository(policy, repo.ID) {
				requiredRepos = append(requiredRepos, repo)
			}
		}
		for _, requirement := range policyrules.BackupRequirements(policy) {
			if !requirement.Global {
				continue
			}
			completion, repo, ok := newestAcrossRepositories(records, target, requiredRepos, requirement.EligibleTypes, now)
			if !ok {
				issues = append(issues, Issue{"UNKNOWN", target.ID, "", requirement.Type, "no qualifying successful backup timestamp across configured repositories"})
				continue
			}
			if policy.ObservationMaxAge != "" {
				age, _ := time.ParseDuration(policy.ObservationMaxAge)
				if now.Sub(completion.observed) > age {
					issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "latest qualifying backup evidence is stale"})
					continue
				}
			}
			maxAge, _ := time.ParseDuration(requirement.MaxAge)
			effectiveType, dependencyEvidence := resolveBackupType(records, target, repo, completion.backupType, requirement.EligibleTypes, now, policy)
			if effectiveType == "" {
				issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "potential effective backup type does not satisfy the original policy; recommendation withheld"})
				continue
			}
			estimate, err := estimateDuration(records, target, repo, effectiveType, now, policy)
			if err != nil {
				issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, requirement.Type, err.Error()})
				continue
			}
			if effectiveType == "full" && estimate.Observations == 0 {
				issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, "pgBackRest may execute a full backup, but no measured full duration is available; recommendation withheld"})
				continue
			}
			requirements, err := requirementsFor(c, target, repo, groups)
			if err != nil {
				return s, issues, err
			}
			if len(requirements) == 0 {
				issues = append(issues, Issue{"UNSCHEDULED", target.ID, repo.ID, requirement.Type, "no explicit resource requirements are configured"})
				continue
			}
			if calendar := c.IncompleteCalendar(target.Policy, now.Add(horizon-1).In(loc)); calendar != "" && !completion.completed.Add(maxAge).After(now.Add(horizon)) {
				issues = append(issues, Issue{"UNKNOWN", target.ID, repo.ID, requirement.Type, fmt.Sprintf("calendar %q is complete only through %s, before the end of the horizon; recommendation withheld", calendar, c.Calendars[calendar].CompleteThrough)})
				continue
			}
			windows, err := windowsFor(c, target.Policy, loc, now, horizon)
			if err != nil {
				return s, issues, err
			}
			job := scheduler.Job{ID: target.ID + "/latest", FleetID: c.Fleet.ID, SiteID: siteFor(c, target.HostID), ClusterID: target.ClusterID, ExecutionHostID: target.HostID, PostgresHostID: postgresHost(c, target.ClusterID), PostgreSQLMajor: completion.pgMajor, Stanza: target.Stanza, RepositoryID: repo.ID, Type: scheduler.BackupType(completion.backupType), QualifyingBackupType: completion.backupType, EstimateBackupType: scheduler.BackupType(effectiveType), PotentialEffectiveType: scheduler.BackupType(effectiveType), DependencyEvidence: dependencyEvidence, PolicyID: target.Policy, Required: true, Priority: priority(policy.Criticality), Release: completion.completed.UTC(), PreviousCompletionAt: completion.completed.UTC(), MaxCompletionInterval: maxAge, Deadline: completion.completed.Add(maxAge).UTC(), Duration: estimate.Duration, ReservedDuration: estimate.ReservedDuration, CompletionSafetyMargin: estimate.SafetyMargin, HistoricalConfidence: estimate.Confidence, EstimateMethod: string(estimate.Method), EstimateEvidence: estimate.Observations, EstimateQuality: estimate.Quality, Requirements: requirements, Windows: windows, Blackouts: blackoutsFor(c.Blackouts)}
			if schedule, found := existingSchedule(c, target.ID, repo.ID, effectiveType); found {
				scheduleLoc := loc
				if schedule.TimeZone != "" {
					scheduleLoc, err = time.LoadLocation(schedule.TimeZone)
					if err != nil {
						return s, issues, err
					}
				}
				job.OriginalStart, err = nextLocalTime(now, scheduleLoc, schedule.At)
				if err != nil {
					return s, issues, fmt.Errorf("existing schedule for target %q: %w", target.ID, err)
				}
			}
			appendRecurring(&s, job, maxAge, now, horizon)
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

// resolveBackupType gives both per-repository and global policy obligations the
// same conservative fallback and eligibility checks. A configured policy must
// allow the effective type as well as the historical type that qualified it.
func resolveBackupType(records []history.Record, target config.Target, repo config.Repository, requested string, eligible []string, now time.Time, policy config.Policy) (string, string) {
	effective := requested
	dependencyEvidence := ""
	if requested == "diff" || requested == "incr" {
		if backup, available := currentSnapshotFull(records, target, repo, now, policy); available {
			dependencyEvidence = backup
		} else {
			// pgBackRest can change diff/incr requests to full without a usable
			// base. Plan and reserve the full cost unless current evidence proves it.
			effective = "full"
		}
	}
	for _, typ := range eligible {
		if typ == effective {
			return effective, dependencyEvidence
		}
	}
	return "", ""
}

func requiredRepository(policy config.Policy, id string) bool {
	if len(policy.RequiredRepositories) == 0 {
		return true
	}
	for _, required := range policy.RequiredRepositories {
		if id == required {
			return true
		}
	}
	return false
}

func appendRecurring(s *scheduler.Scenario, base scheduler.Job, interval time.Duration, now time.Time, horizon time.Duration) {
	end := now.Add(horizon)
	firstDeadline := base.Deadline
	base.ObligationID = base.ID
	base.MaxCompletionInterval = interval
	if firstDeadline.After(end) {
		return
	}
	base.ID = base.ObligationID + "/01"
	base.Deadline = firstDeadline
	if !firstDeadline.After(now) {
		base.Release = now
		base.CatchUp = true
	} else {
		base.Release = now
	}
	base.Occurrence = 1
	s.Jobs = append(s.Jobs, base)
	nextDeadline := firstDeadline.Add(interval)
	if !firstDeadline.After(now) {
		nextDeadline = now.Add(base.Duration).Add(interval)
	}
	for occurrence := 2; !nextDeadline.After(end); occurrence++ {
		base.Release = now
		base.PreviousCompletionAt = time.Time{}
		base.Deadline = nextDeadline
		base.ID = fmt.Sprintf("%s/%02d", base.ObligationID, occurrence)
		base.Occurrence = occurrence
		base.AssumesPreviousSuccess = true
		base.Dependencies = []string{fmt.Sprintf("%s/%02d", base.ObligationID, occurrence-1)}
		s.Jobs = append(s.Jobs, base)
		nextDeadline = nextDeadline.Add(interval)
	}
}

type evidence struct {
	completed, observed time.Time
	pgMajor             int
	backupType          string
}

func latestSuccess(rs []history.Record, t config.Target, r config.Repository, typ string, asOf time.Time) (evidence, bool) {
	return newestEligible(rs, t, r, []string{typ}, asOf)
}

func newestAcrossRepositories(rs []history.Record, t config.Target, repos []config.Repository, types []string, asOf time.Time) (evidence, config.Repository, bool) {
	var best evidence
	var selected config.Repository
	for _, repo := range repos {
		candidate, ok := newestEligible(rs, t, repo, types, asOf)
		if ok && (candidate.completed.After(best.completed) || (candidate.completed.Equal(best.completed) && candidate.observed.After(best.observed))) {
			best, selected = candidate, repo
		}
	}
	return best, selected, !best.completed.IsZero()
}
func substituteSuccess(rs []history.Record, t config.Target, r config.Repository, typ string, p config.Policy, asOf time.Time) (evidence, bool) {
	return newestEligible(rs, t, r, substituteTypes(typ, p), asOf)
}

func qualifyingSuccess(rs []history.Record, t config.Target, r config.Repository, typ string, p config.Policy, asOf time.Time) (evidence, bool) {
	for _, requirement := range policyrules.BackupRequirements(p) {
		if requirement.Type == typ {
			return newestEligible(rs, t, r, requirement.EligibleTypes, asOf)
		}
	}
	return evidence{}, false
}

func substituteTypes(typ string, p config.Policy) []string {
	for _, requirement := range policyrules.BackupRequirements(p) {
		if requirement.Type == typ {
			return requirement.EligibleTypes
		}
	}
	return []string{typ}
}

// newestEligible collapses repeated observations by stable backup identity before
// selecting evidence. A later observation supersedes earlier metadata for the
// same backup, including an explicit failed status.
func newestEligible(rs []history.Record, t config.Target, r config.Repository, types []string, asOf time.Time) (evidence, bool) {
	currentSource, latestObserved, snapshotKnown := latestRepositorySnapshot(rs, t, r, asOf)
	if !snapshotKnown {
		return evidence{}, false
	}
	eligible := map[string]bool{}
	for _, typ := range types {
		eligible[typ] = true
	}
	currentMajor, generationKnown := currentGenerationMajor(rs, t, r, asOf)
	if !generationKnown {
		return evidence{}, false
	}
	byBackup := map[string]history.Record{}
	conflicted := map[string]bool{}
	for _, x := range rs {
		if x.TargetID != t.ID || x.ClusterID != t.ClusterID || x.RepositoryID != r.ID || x.SourceID != currentSource || !x.ObservedAt.Equal(latestObserved) || !eligible[x.BackupType] || x.BackupID == "" || x.Source == "" || x.SourceID == "" || x.ObservedAt.IsZero() || x.ObservedAt.After(asOf) || x.CollectionState != "VALUE" || strings.HasPrefix(strings.ToLower(x.Source), "synthetic") {
			continue
		}
		old, ok := byBackup[x.BackupID]
		if !ok || x.ObservedAt.After(old.ObservedAt) {
			byBackup[x.BackupID] = x
			delete(conflicted, x.BackupID)
		} else if x.ObservedAt.Equal(old.ObservedAt) && !sameEvidence(old, x) {
			conflicted[x.BackupID] = true
		}
	}
	var latest evidence
	for id, x := range byBackup {
		if conflicted[id] {
			continue
		}
		major := 0
		if _, err := fmt.Sscanf(x.PGVersion, "%d", &major); err != nil || major != currentMajor || x.ErrorValue == nil || *x.ErrorValue || x.Warning != "" || x.SystemID == "" || t.SystemID == "" || x.SystemID != t.SystemID || x.CompletedAt == nil || x.CompletedAt.After(asOf) || x.CompletedAt.After(x.ObservedAt) {
			continue
		}
		if x.CompletedAt.After(latest.completed) || (x.CompletedAt.Equal(latest.completed) && x.ObservedAt.After(latest.observed)) {
			latest = evidence{completed: *x.CompletedAt, observed: x.ObservedAt, pgMajor: major, backupType: x.BackupType}
		}
	}
	return latest, !latest.completed.IsZero()
}

func sameEvidence(a, b history.Record) bool {
	if a.BackupType != b.BackupType || a.SystemID != b.SystemID || a.PGVersion != b.PGVersion || a.Warning != b.Warning || (a.ErrorValue == nil) != (b.ErrorValue == nil) {
		return false
	}
	if a.ErrorValue != nil && *a.ErrorValue != *b.ErrorValue {
		return false
	}
	if (a.CompletedAt == nil) != (b.CompletedAt == nil) {
		return false
	}
	return a.CompletedAt == nil || a.CompletedAt.Equal(*b.CompletedAt)
}

// currentSnapshotFull requires a fresh, unambiguous latest observation to
// contain a successful full from the configured PostgreSQL generation. Old
// history may remain in SQLite after pgBackRest expiration, so it cannot prove
// that a base is currently available.
func currentSnapshotFull(rs []history.Record, t config.Target, repo config.Repository, asOf time.Time, p config.Policy) (string, bool) {
	if p.ObservationMaxAge == "" {
		return "", false
	}
	maxAge, err := time.ParseDuration(p.ObservationMaxAge)
	if err != nil || maxAge <= 0 {
		return "", false
	}
	sourceID, latest, snapshotKnown := latestRepositorySnapshot(rs, t, repo, asOf)
	if !snapshotKnown || asOf.Sub(latest) > maxAge {
		return "", false
	}
	major, generationKnown := currentGenerationMajor(rs, t, repo, asOf)
	if !generationKnown {
		return "", false
	}
	// A warning can follow the full in row order, so read the whole snapshot
	// before accepting a base.
	evidence := ""
	for _, r := range rs {
		inLatest := r.TargetID == t.ID && r.ClusterID == t.ClusterID && r.RepositoryID == repo.ID && r.SourceID == sourceID && r.ObservedAt.Equal(latest) && !strings.HasPrefix(strings.ToLower(r.Source), "synthetic")
		if inLatest && r.Warning != "" {
			return "", false
		}
		backupMajor, ok := postgresMajor(r.PGVersion)
		if evidence == "" && inLatest && r.BackupType == "full" && r.CollectionState == "VALUE" && r.SystemID == t.SystemID && ok && backupMajor == major && r.ErrorValue != nil && !*r.ErrorValue && r.Warning == "" && r.CompletedAt != nil && !r.CompletedAt.After(asOf) && !r.CompletedAt.After(r.ObservedAt) {
			evidence = fmt.Sprintf("full backup %s observed at %s", r.BackupID, r.ObservedAt.UTC().Format(time.RFC3339))
		}
	}
	return evidence, evidence != ""
}

// latestRepositorySnapshot identifies the newest inventory by source ID and
// observation time. A source ID alone is not enough: direct collection uses the
// same one every time.
func latestRepositorySnapshot(rs []history.Record, t config.Target, repo config.Repository, asOf time.Time) (string, time.Time, bool) {
	var latest time.Time
	sourceID := ""
	ambiguous := false
	for _, r := range rs {
		if r.TargetID != t.ID || r.ClusterID != t.ClusterID || r.RepositoryID != repo.ID || r.SourceID == "" || r.Source == "" || strings.HasPrefix(strings.ToLower(r.Source), "synthetic") || r.ObservedAt.IsZero() || r.ObservedAt.After(asOf) {
			continue
		}
		if r.ObservedAt.After(latest) {
			latest, sourceID, ambiguous = r.ObservedAt, r.SourceID, false
		} else if r.ObservedAt.Equal(latest) && r.SourceID != sourceID {
			ambiguous = true
		}
	}
	return sourceID, latest, !latest.IsZero() && !ambiguous
}

func postgresMajor(version string) (int, bool) {
	major := version
	if head, _, found := strings.Cut(version, "."); found {
		major = head
	}
	n, err := strconv.Atoi(strings.TrimSpace(major))
	return n, err == nil && n > 0
}

func currentGenerationMajor(rs []history.Record, t config.Target, r config.Repository, asOf time.Time) (int, bool) {
	var observed time.Time
	major := 0
	conflict := false
	for _, x := range rs {
		if x.TargetID != t.ID || x.ClusterID != t.ClusterID || x.RepositoryID != r.ID || x.SystemID == "" || t.SystemID == "" || x.SystemID != t.SystemID || x.PGVersion == "" || x.Source == "" || x.SourceID == "" || strings.HasPrefix(strings.ToLower(x.Source), "synthetic") || x.ObservedAt.IsZero() || x.ObservedAt.After(asOf) {
			continue
		}
		candidate, ok := postgresMajor(x.PGVersion)
		if !ok {
			continue
		}
		if x.ObservedAt.After(observed) {
			observed, major, conflict = x.ObservedAt, candidate, false
		} else if x.ObservedAt.Equal(observed) && candidate != major {
			conflict = true
		}
	}
	return major, major > 0 && !conflict
}
func estimateDuration(rs []history.Record, t config.Target, r config.Repository, typ string, now time.Time, p config.Policy) (history.Estimate, error) {
	var method history.Method
	switch p.Estimator {
	case "last_successful":
		method = history.LastSuccessful
	case "rolling_median":
		method = history.RollingMedian
	case "p75":
		method = history.P75
	case "p80":
		method = history.P80
	case "p95":
		method = history.P95
	case "adaptive":
		method = history.Adaptive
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
	currentMajor, generationKnown := currentGenerationMajor(rs, t, r, now)
	if !generationKnown {
		return history.Estimate{}, fmt.Errorf("no unambiguous current PostgreSQL generation evidence")
	}
	latestByID := map[string]history.Record{}
	conflicted := map[string]bool{}
	for _, x := range rs {
		if x.TargetID != t.ID || x.ClusterID != t.ClusterID || x.RepositoryID != r.ID || x.BackupType != typ || x.BackupID == "" || x.SystemID == "" || t.SystemID == "" || x.SystemID != t.SystemID || x.CompletedAt == nil || x.CompletedAt.After(now) || x.ObservedAt.After(now) || strings.HasPrefix(strings.ToLower(x.Source), "synthetic") {
			continue
		}
		major, validMajor := postgresMajor(x.PGVersion)
		if !validMajor || major != currentMajor {
			continue
		}
		old, ok := latestByID[x.BackupID]
		if !ok || x.ObservedAt.After(old.ObservedAt) {
			latestByID[x.BackupID] = x
			delete(conflicted, x.BackupID)
		} else if x.ObservedAt.Equal(old.ObservedAt) && (x.Duration != old.Duration || x.SizeBytes != old.SizeBytes || (x.CompletedAt == nil) != (old.CompletedAt == nil) || (x.CompletedAt != nil && !x.CompletedAt.Equal(*old.CompletedAt))) {
			conflicted[x.BackupID] = true
		}
	}
	valid := make([]history.Record, 0, len(latestByID))
	for id, x := range latestByID {
		if conflicted[id] {
			continue
		}
		if x.ErrorValue == nil || *x.ErrorValue || x.Warning != "" || x.CompletedAt.After(x.ObservedAt) {
			continue
		}
		valid = append(valid, x)
	}
	est := history.EstimateFromRecords(valid, t.ClusterID, r.ID, typ, now, method, fallback, 0)
	if est.Observations == 0 && fallback <= 0 {
		return history.Estimate{}, fmt.Errorf("no successful duration evidence and no configured fallback")
	}
	if est.Duration <= 0 {
		return history.Estimate{}, fmt.Errorf("duration estimate is unavailable")
	}
	return est, nil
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

// windowsFor expands the windows of a policy that intersect the horizon. The
// scheduler reads an empty list as "no restriction", so when the policy has
// windows but none intersects, one after the horizon is returned instead.
func windowsFor(c config.Config, policy string, loc *time.Location, now time.Time, h time.Duration) ([]scheduler.Window, error) {
	out := []scheduler.Window{}
	var next scheduler.Window
	restricted := false
	for _, w := range c.BackupWindows {
		if w.Policy != policy {
			continue
		}
		restricted = true
		sh, _ := time.Parse("15:04", w.Start)
		eh, _ := time.Parse("15:04", w.End)
		local := now.In(loc)
		for day := -1; time.Duration(day)*24*time.Hour <= h+24*time.Hour; day++ {
			// Noon exists on every date, so a time change cannot move the date.
			d := time.Date(local.Year(), local.Month(), local.Day()+day, 12, 0, 0, 0, loc)
			if !c.WindowStartsOn(w, d) {
				continue
			}
			start, err := resolveCivilTime(d.Year(), d.Month(), d.Day(), sh.Hour(), sh.Minute(), loc)
			if err != nil {
				return nil, fmt.Errorf("backup window %q start: %w", w.Policy, err)
			}
			endDate := d
			if w.End <= w.Start {
				endDate = d.AddDate(0, 0, 1)
			}
			end, err := resolveCivilTime(endDate.Year(), endDate.Month(), endDate.Day(), eh.Hour(), eh.Minute(), loc)
			if err != nil {
				return nil, fmt.Errorf("backup window %q end: %w", w.Policy, err)
			}
			if !end.After(now) {
				continue
			}
			window := scheduler.Window{Start: start.UTC(), End: end.UTC()}
			if start.Before(now.Add(h)) {
				out = append(out, window)
			} else if next.Start.IsZero() || window.Start.Before(next.Start) {
				next = window
			}
		}
	}
	if len(out) == 0 && restricted {
		if next.Start.IsZero() {
			// No window starts within a day after the horizon either. Nothing
			// can finish inside the horizon in an interval that starts at its end.
			end := now.Add(h).UTC()
			next = scheduler.Window{Start: end, End: end.Add(time.Minute)}
		}
		out = append(out, next)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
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
func nextLocalTime(now time.Time, loc *time.Location, clock string) (time.Time, error) {
	h, _ := time.Parse("15:04", clock)
	n := now.In(loc)
	x, err := resolveCivilTime(n.Year(), n.Month(), n.Day(), h.Hour(), h.Minute(), loc)
	if err != nil {
		return time.Time{}, err
	}
	if !x.After(now) {
		d := n.AddDate(0, 0, 1)
		x, err = resolveCivilTime(d.Year(), d.Month(), d.Day(), h.Hour(), h.Minute(), loc)
		if err != nil {
			return time.Time{}, err
		}
	}
	return x.UTC(), nil
}

func resolveCivilTime(year int, month time.Month, day, hour, minute int, loc *time.Location) (time.Time, error) {
	local := time.Date(year, month, day, hour, minute, 0, 0, loc)
	if y, m, d := local.Date(); y != year || m != month || d != day || local.Hour() != hour || local.Minute() != minute {
		return time.Time{}, fmt.Errorf("local time %04d-%02d-%02d %02d:%02d does not exist in %s", year, month, day, hour, minute, loc)
	}
	matches := 0
	for delta := -4 * time.Hour; delta <= 4*time.Hour; delta += 15 * time.Minute {
		candidate := local.Add(delta)
		y, m, d := candidate.In(loc).Date()
		if y == year && m == month && d == day && candidate.In(loc).Hour() == hour && candidate.In(loc).Minute() == minute {
			matches++
		}
	}
	if matches != 1 {
		return time.Time{}, fmt.Errorf("local time %04d-%02d-%02d %02d:%02d is ambiguous in %s", year, month, day, hour, minute, loc)
	}
	return local, nil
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
