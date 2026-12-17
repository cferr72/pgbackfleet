package policy

import (
	"fmt"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"sort"
	"time"
)

type State string

const (
	Pass          State = "PASS"
	Warning       State = "WARNING"
	Fail          State = "FAIL"
	Unknown       State = "UNKNOWN"
	NotApplicable State = "NOT_APPLICABLE"
)

type Assessment struct {
	PolicyID      string     `json:"policy_id"`
	TargetID      string     `json:"target_id"`
	RepositoryID  string     `json:"repository_id,omitempty"`
	Metric        string     `json:"metric"`
	State         State      `json:"state"`
	Observed      string     `json:"observed"`
	Required      string     `json:"required"`
	EvidenceAt    *time.Time `json:"evidence_timestamp,omitempty"`
	Reason        string     `json:"reason"`
	ObservationID string     `json:"source_observation"`
}

type BackupRequirement struct {
	Metric        string
	Type          string
	MaxAge        string
	EligibleTypes []string
	Global        bool
}

// BackupRequirements is the shared definition used by evaluation and planning.
// Latest freshness is target-wide; the other requirements apply per repository.
func BackupRequirements(p config.Policy) []BackupRequirement {
	out := []BackupRequirement{}
	add := func(metric, typ, age string, eligible []string, global bool) {
		if age != "" {
			out = append(out, BackupRequirement{Metric: metric, Type: typ, MaxAge: age, EligibleTypes: eligible, Global: global})
		}
	}
	add("full_age", "full", p.FullMaxAge, []string{"full"}, false)
	diff := []string{"diff"}
	if p.FullSatisfiesDiff {
		diff = append(diff, "full")
	}
	add("differential_age", "diff", p.DiffMaxAge, diff, false)
	incr := []string{"incr"}
	if p.FullSatisfiesIncr {
		incr = append(incr, "full")
	}
	if p.DiffSatisfiesIncr {
		incr = append(incr, "diff")
	}
	add("incremental_age", "incr", p.IncrMaxAge, incr, false)
	latest := []string{}
	if p.FullSatisfiesLatest {
		latest = append(latest, "full")
	}
	if p.DiffSatisfiesLatest {
		latest = append(latest, "diff")
	}
	if p.IncrSatisfiesLatest {
		latest = append(latest, "incr")
	}
	add("latest_backup_age", "latest", p.LatestBackupMaxAge, latest, true)
	return out
}

func Evaluate(t config.Target, p config.Policy, observations []metadata.Observation, now time.Time) []Assessment {
	out := []Assessment{}
	if p.Criticality == "" {
		out = append(out, assessment(t, p, "", "cluster_criticality", NotApplicable, t.ClusterCriticality, "not configured by policy", nil, "policy does not constrain cluster criticality", ""))
	} else if t.ClusterCriticality == "" {
		out = append(out, assessment(t, p, "", "cluster_criticality", Unknown, "missing", p.Criticality, nil, "cluster criticality is not configured", ""))
	} else if t.ClusterCriticality != p.Criticality {
		out = append(out, assessment(t, p, "", "cluster_criticality", Fail, t.ClusterCriticality, p.Criticality, nil, "cluster criticality does not match policy", ""))
	} else {
		out = append(out, assessment(t, p, "", "cluster_criticality", Pass, t.ClusterCriticality, p.Criticality, nil, "cluster criticality matches policy", ""))
	}
	obsByRepo := map[string]metadata.Observation{}
	for _, o := range observations {
		old, ok := obsByRepo[o.RepositoryID]
		if !ok || o.ObservedAt.After(old.ObservedAt) {
			obsByRepo[o.RepositoryID] = o
		}
	}
	for _, r := range t.Repositories {
		o, ok := obsByRepo[r.ID]
		if p.ObservationMaxAge != "" {
			if !ok {
				out = append(out, assessment(t, p, r.ID, "observation_age", Unknown, "missing", "maximum age "+p.ObservationMaxAge, nil, "no source observation", ""))
			} else {
				age := now.Sub(o.ObservedAt)
				state := Pass
				reason := "observation is within the allowed age"
				if age < 0 {
					state = Unknown
					reason = "observation timestamp is in the future (clock skew)"
				} else if d, _ := time.ParseDuration(p.ObservationMaxAge); age > d {
					state = Fail
					reason = "observation is stale"
				}
				ts := o.ObservedAt
				out = append(out, assessment(t, p, r.ID, "observation_age", state, age.Round(time.Second).String(), p.ObservationMaxAge, &ts, reason, o.ID))
			}
		}
		for _, rule := range BackupRequirements(p) {
			if rule.Global {
				continue
			}
			if !ok {
				out = append(out, assessment(t, p, r.ID, rule.Metric, Unknown, "missing", rule.MaxAge, nil, "repository observation is missing", ""))
				continue
			}
			out = append(out, evaluateType(t, p, o, rule, now))
		}
	}
	// A full may satisfy the generic freshness objective only when policy explicitly opts in.
	if p.LatestBackupMaxAge != "" {
		candidate := latestCandidate{}
		var eligible []string
		for _, rule := range BackupRequirements(p) {
			if rule.Global {
				eligible = rule.EligibleTypes
				break
			}
		}
		eligibleSet := map[string]bool{}
		for _, typ := range eligible {
			eligibleSet[typ] = true
		}
		for _, o := range obsByRepo {
			if o.RepositoryCode == nil || *o.RepositoryCode != 0 || !observationFresh(o, p, now) {
				continue
			}
			for _, b := range o.Backups {
				if !eligibleSet[b.Type] || b.Error == nil || *b.Error || b.Stop == nil || b.Stop.After(o.ObservedAt) {
					continue
				}
				if b.ChainState != "CONSISTENT" {
					continue
				}
				if o.TargetID != t.ID || o.ClusterID != t.ClusterID || t.SystemID == "" || b.SystemID != t.SystemID {
					continue
				}
				if candidate.at == nil || b.Stop.After(*candidate.at) {
					v := *b.Stop
					candidate = latestCandidate{at: &v, obs: o, backup: b}
				}
			}
		}
		if candidate.at == nil {
			out = append(out, assessment(t, p, "", "latest_backup_age", Unknown, "missing", p.LatestBackupMaxAge, nil, "no successful qualifying backup evidence", ""))
		} else {
			age := now.Sub(*candidate.at)
			state := Pass
			reason := "latest qualifying backup is within the allowed age"
			if age < 0 {
				state = Unknown
				reason = "backup timestamp is in the future (clock skew)"
			} else if d, _ := time.ParseDuration(p.LatestBackupMaxAge); age > d {
				state = Fail
				reason = "latest qualifying backup is overdue"
			}
			ts := *candidate.at
			out = append(out, assessment(t, p, candidate.obs.RepositoryID, "latest_backup_age", state, age.Round(time.Second).String(), p.LatestBackupMaxAge, &ts, reason, candidate.obs.ID))
		}
	}
	for _, id := range p.RequiredRepositories {
		found := false
		for _, r := range t.Repositories {
			if r.ID == id {
				found = true
			}
		}
		if !found {
			out = append(out, assessment(t, p, id, "required_repository", Fail, "not configured", "configured", nil, "required repository is not configured on target", ""))
		} else if _, ok := obsByRepo[id]; !ok {
			out = append(out, assessment(t, p, id, "required_repository", Unknown, "not observed", "available", nil, "required repository observation is missing", ""))
		} else if obsByRepo[id].RepositoryCode == nil {
			o := obsByRepo[id]
			out = append(out, assessment(t, p, id, "required_repository", Unknown, o.RepositoryStatus, "available", &o.ObservedAt, "repository status code is missing", o.ID))
		} else if *obsByRepo[id].RepositoryCode != 0 {
			o := obsByRepo[id]
			out = append(out, assessment(t, p, id, "required_repository", Fail, o.RepositoryStatus, "available", &o.ObservedAt, "pgBackRest reports repository status failure", o.ID))
		} else {
			o := obsByRepo[id]
			ts := o.ObservedAt
			out = append(out, assessment(t, p, id, "required_repository", Pass, "observed", "available", &ts, "required repository has a source observation", o.ID))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Metric == out[j].Metric {
			return out[i].RepositoryID < out[j].RepositoryID
		}
		return out[i].Metric < out[j].Metric
	})
	return out
}

type latestCandidate struct {
	at     *time.Time
	obs    metadata.Observation
	backup metadata.Backup
}

func evaluateType(t config.Target, p config.Policy, o metadata.Observation, rule BackupRequirement, now time.Time) Assessment {
	if o.TargetID != t.ID || o.ClusterID != t.ClusterID || o.RepositoryID == "" {
		return assessment(t, p, o.RepositoryID, rule.Metric, Unknown, "identity mismatch", rule.MaxAge, &o.ObservedAt, "observation target, cluster or repository identity does not match configuration", o.ID)
	}
	if o.RepositoryCode == nil || *o.RepositoryCode != 0 {
		return assessment(t, p, o.RepositoryID, rule.Metric, Unknown, o.RepositoryStatus, rule.MaxAge, &o.ObservedAt, "repository status is missing or failed", o.ID)
	}
	if !observationFresh(o, p, now) {
		return assessment(t, p, o.RepositoryID, rule.Metric, Unknown, o.ObservedAt.UTC().Format(time.RFC3339), p.ObservationMaxAge, &o.ObservedAt, "source observation is stale or has a future timestamp", o.ID)
	}
	var latest *time.Time
	eligible := map[string]bool{}
	for _, typ := range rule.EligibleTypes {
		eligible[typ] = true
	}
	for _, b := range o.Backups {
		if !eligible[b.Type] || b.Error == nil || *b.Error || b.Stop == nil || b.Stop.After(o.ObservedAt) || b.ChainState != "CONSISTENT" || t.SystemID == "" || b.SystemID != t.SystemID {
			continue
		}
		if latest == nil || b.Stop.After(*latest) {
			v := *b.Stop
			latest = &v
		}
	}
	if latest == nil {
		return assessment(t, p, o.RepositoryID, rule.Metric, Unknown, "missing successful "+rule.Type+" backup", rule.MaxAge, nil, "no qualifying backup metadata; absence does not imply a failed attempt", o.ID)
	}
	age := now.Sub(*latest)
	s := Pass
	reason := "qualifying backup is within the allowed age"
	if age < 0 {
		s = Unknown
		reason = "backup timestamp is in the future (clock skew)"
	} else if d, _ := time.ParseDuration(rule.MaxAge); age > d {
		s = Fail
		reason = fmt.Sprintf("%s backup overdue by %s", rule.Type, (age - d).Round(time.Second))
	}
	return assessment(t, p, o.RepositoryID, rule.Metric, s, age.Round(time.Second).String(), rule.MaxAge, latest, reason, o.ID)
}
func observationFresh(o metadata.Observation, p config.Policy, now time.Time) bool {
	if p.ObservationMaxAge == "" {
		return true
	}
	limit, err := time.ParseDuration(p.ObservationMaxAge)
	if err != nil {
		return false
	}
	age := now.Sub(o.ObservedAt)
	return age >= 0 && age <= limit
}
func assessment(t config.Target, p config.Policy, repo, metric string, s State, observed, required string, at *time.Time, reason, obs string) Assessment {
	return Assessment{PolicyID: t.Policy, TargetID: t.ID, RepositoryID: repo, Metric: metric, State: s, Observed: observed, Required: required, EvidenceAt: at, Reason: reason, ObservationID: obs}
}
