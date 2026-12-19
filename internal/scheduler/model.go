// Package scheduler contains the offline, deterministic Phase 2 planning model.
// It has no pgBackRest command or CLI dependencies. All times are absolute UTC
// instants, all intervals are half-open [start,end), and all durations are Go
// time.Duration values. Resource capacities are integer concurrency tokens;
// they do not represent measured bandwidth or IOPS.
package scheduler

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type BackupType string

const (
	Full         BackupType = "full"
	Differential BackupType = "diff"
	Incremental  BackupType = "incr"
)

type Algorithm string

const (
	Cron               Algorithm = "cron"
	StaggeredCron      Algorithm = "staggered-cron"
	FIFO               Algorithm = "fifo"
	EDF                Algorithm = "edf"
	CadenceEDF         Algorithm = "cadence-edf"
	BufferedCadenceEDF Algorithm = "buffered-cadence-edf"
	DependencyBackward Algorithm = "dependency-backward"
	FlexibleTarget     Algorithm = "flexible-target"
	LocalRepair        Algorithm = "local-repair"
	LeastSlack         Algorithm = "least-slack"
	Weighted           Algorithm = "weighted"
)

type Resource struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Capacity   int    `json:"capacity"`
	PhysicalID string `json:"physical_id,omitempty"`
}
type Requirement struct {
	ResourceID string `json:"resource_id"`
	Units      int    `json:"units"`
}
type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}
type Blackout struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Reason string    `json:"reason,omitempty"`
}
type Observation struct {
	Type           BackupType    `json:"type"`
	RepositoryID   string        `json:"repository_id"`
	CompletedAt    time.Time     `json:"completed_at"`
	Duration       time.Duration `json:"duration_ns"`
	Success        bool          `json:"success"`
	SizeBytes      int64         `json:"size_bytes,omitempty"`
	Infrastructure string        `json:"infrastructure,omitempty"`
}
type Policy struct {
	ID                  string        `json:"id"`
	Type                BackupType    `json:"type"`
	MaxAge              time.Duration `json:"max_age_ns"`
	Required            bool          `json:"required"`
	Priority            int           `json:"priority"`
	FullSubstitutesDiff bool          `json:"full_substitutes_diff,omitempty"`
	Window              []Window      `json:"windows,omitempty"`
	Blackouts           []Blackout    `json:"blackouts,omitempty"`
	TimeZone            string        `json:"time_zone,omitempty"`
}
type Job struct {
	ID                     string        `json:"id"`
	ObligationID           string        `json:"obligation_id,omitempty"`
	Occurrence             int           `json:"occurrence,omitempty"`
	PreviousCompletionAt   time.Time     `json:"previous_completion_at,omitempty"`
	MaxCompletionInterval  time.Duration `json:"max_completion_interval_ns,omitempty"`
	AssumesPreviousSuccess bool          `json:"assumes_previous_success,omitempty"`
	CatchUp                bool          `json:"catch_up,omitempty"`
	FleetID                string        `json:"fleet_id,omitempty"`
	SiteID                 string        `json:"site_id,omitempty"`
	ClusterID              string        `json:"cluster_id"`
	ExecutionHostID        string        `json:"execution_host_id"`
	PostgresHostID         string        `json:"postgres_host_id,omitempty"`
	PostgreSQLMajor        int           `json:"postgresql_major,omitempty"`
	DatabaseSizeBytes      int64         `json:"database_size_bytes,omitempty"`
	Criticality            string        `json:"criticality,omitempty"`
	Stanza                 string        `json:"stanza"`
	RepositoryID           string        `json:"repository_id"`
	Type                   BackupType    `json:"type"`
	QualifyingBackupType   string        `json:"qualifying_backup_type,omitempty"`
	EstimateBackupType     BackupType    `json:"estimate_backup_type,omitempty"`
	PotentialEffectiveType BackupType    `json:"potential_effective_type,omitempty"`
	DependencyEvidence     string        `json:"dependency_evidence,omitempty"`
	PolicyID               string        `json:"policy_id,omitempty"`
	Required               bool          `json:"required"`
	Redundant              bool          `json:"redundant,omitempty"`
	Priority               int           `json:"priority"`
	Release                time.Time     `json:"release"`
	Deadline               time.Time     `json:"deadline"`
	Duration               time.Duration `json:"duration_ns"`
	ReservedDuration       time.Duration `json:"reserved_duration_ns,omitempty"`
	CompletionSafetyMargin time.Duration `json:"completion_safety_margin_ns,omitempty"`
	HistoricalConfidence   float64       `json:"historical_confidence,omitempty"`
	EstimateMethod         string        `json:"estimate_method,omitempty"`
	EstimateEvidence       int           `json:"estimate_evidence,omitempty"`
	EstimateQuality        string        `json:"estimate_quality,omitempty"`
	OriginalStart          time.Time     `json:"original_start,omitempty"`
	StaggeredStart         time.Time     `json:"staggered_start,omitempty"`
	Requirements           []Requirement `json:"requirements"`
	Dependencies           []string      `json:"dependencies,omitempty"`
	Windows                []Window      `json:"windows,omitempty"`
	Blackouts              []Blackout    `json:"blackouts,omitempty"`
	Preference             string        `json:"preference,omitempty"`
	Optional               bool          `json:"optional,omitempty"`
}
type Reservation struct {
	ID           string        `json:"id"`
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Requirements []Requirement `json:"requirements"`
	Uncertain    bool          `json:"uncertain,omitempty"`
	Source       string        `json:"source,omitempty"`
}
type Scenario struct {
	Name         string        `json:"name"`
	GeneratedAt  time.Time     `json:"generated_at"`
	Horizon      time.Duration `json:"horizon_ns"`
	Seed         int64         `json:"seed"`
	Resources    []Resource    `json:"resources"`
	Jobs         []Job         `json:"jobs"`
	Reservations []Reservation `json:"external_reservations,omitempty"`
	Observations []Observation `json:"observations,omitempty"`
}
type Decision struct {
	JobID                  string        `json:"job_id"`
	ObligationID           string        `json:"obligation_id,omitempty"`
	Occurrence             int           `json:"occurrence,omitempty"`
	AssumesPreviousSuccess bool          `json:"assumes_previous_success,omitempty"`
	OriginalStart          time.Time     `json:"original_start,omitempty"`
	Release                time.Time     `json:"release,omitempty"`
	Deadline               time.Time     `json:"deadline,omitempty"`
	EstimatedDuration      time.Duration `json:"estimated_duration_ns,omitempty"`
	ReservedDuration       time.Duration `json:"reserved_duration_ns,omitempty"`
	CompletionSafetyMargin time.Duration `json:"completion_safety_margin_ns,omitempty"`
	HistoricalConfidence   float64       `json:"historical_confidence,omitempty"`
	EstimateMethod         string        `json:"estimate_method,omitempty"`
	EstimateEvidence       int           `json:"estimate_evidence,omitempty"`
	EstimateQuality        string        `json:"estimate_quality,omitempty"`
	Scheduled              bool          `json:"scheduled"`
	Start                  time.Time     `json:"start,omitempty"`
	Finish                 time.Time     `json:"finish,omitempty"`
	Slack                  time.Duration `json:"slack_ns,omitempty"`
	Status                 string        `json:"status"`
	Reasons                []string      `json:"reasons"`
	Uncertainty            string        `json:"uncertainty,omitempty"`
}
type Plan struct {
	Algorithm   Algorithm   `json:"algorithm"`
	Decisions   []Decision  `json:"decisions"`
	GeneratedAt time.Time   `json:"generated_at"`
	HorizonEnd  time.Time   `json:"horizon_end"`
	Validation  []Violation `json:"validation,omitempty"`
}
type Violation struct {
	Code       string `json:"code"`
	JobID      string `json:"job_id,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	Message    string `json:"message"`
}

func (s Scenario) Validate() error {
	if s.GeneratedAt.IsZero() || s.Horizon <= 0 {
		return errors.New("scenario requires generated_at and positive horizon")
	}
	resources := map[string]Resource{}
	physical := map[string]string{}
	for _, r := range s.Resources {
		if r.ID == "" || r.Capacity <= 0 {
			return fmt.Errorf("resource %q has invalid identity or non-positive capacity", r.ID)
		}
		if _, ok := resources[r.ID]; ok {
			return fmt.Errorf("duplicate resource %q", r.ID)
		}
		resources[r.ID] = r
		if r.PhysicalID != "" {
			if old, ok := physical[r.PhysicalID]; ok && old != r.ID {
				return fmt.Errorf("physical resource %q is represented by both %q and %q; consolidate its capacity", r.PhysicalID, old, r.ID)
			}
			physical[r.PhysicalID] = r.ID
		}
	}
	ids := map[string]Job{}
	for _, j := range s.Jobs {
		if j.ID == "" {
			return errors.New("empty job id")
		}
		if _, ok := ids[j.ID]; ok {
			return fmt.Errorf("duplicate job %q", j.ID)
		}
		if !j.Type.valid() {
			return fmt.Errorf("job %q has invalid backup type %q", j.ID, j.Type)
		}
		validCatchUp := j.CatchUp && !j.Deadline.After(s.GeneratedAt) && !j.Release.Before(s.GeneratedAt)
		if j.Release.IsZero() || j.Deadline.IsZero() || j.Duration <= 0 || (!j.Deadline.After(j.Release) && !validCatchUp) {
			return fmt.Errorf("job %q has invalid timestamps or duration", j.ID)
		}
		if j.ReservedDuration < 0 || j.CompletionSafetyMargin < 0 || (j.ReservedDuration > 0 && j.ReservedDuration < j.Duration) || j.HistoricalConfidence < 0 || j.HistoricalConfidence > 1 {
			return fmt.Errorf("job %q has invalid duration reserve, safety margin or historical confidence", j.ID)
		}
		if j.Release.Location() != time.UTC || j.Deadline.Location() != time.UTC {
			return fmt.Errorf("job %q timestamps must be UTC", j.ID)
		}
		if len(j.Requirements) == 0 {
			return fmt.Errorf("job %q has no resource requirements", j.ID)
		}
		for _, w := range j.Windows {
			if w.Start.IsZero() || !w.End.After(w.Start) {
				return fmt.Errorf("job %q has invalid backup window", j.ID)
			}
		}
		for _, b := range j.Blackouts {
			if b.Start.IsZero() || !b.End.After(b.Start) {
				return fmt.Errorf("job %q has invalid blackout", j.ID)
			}
		}
		seen := map[string]bool{}
		for _, q := range j.Requirements {
			r, ok := resources[q.ResourceID]
			if !ok {
				return fmt.Errorf("job %q references unknown resource %q", j.ID, q.ResourceID)
			}
			if seen[q.ResourceID] || q.Units <= 0 || q.Units > r.Capacity {
				return fmt.Errorf("job %q has duplicate or invalid demand for %q", j.ID, q.ResourceID)
			}
			seen[q.ResourceID] = true
		}
		ids[j.ID] = j
	}
	for _, r := range s.Reservations {
		if r.ID == "" || r.Start.IsZero() || !r.End.After(r.Start) || r.Start.Location() != time.UTC || r.End.Location() != time.UTC {
			return fmt.Errorf("external reservation %q has invalid interval", r.ID)
		}
		for _, q := range r.Requirements {
			res, ok := resources[q.ResourceID]
			if !ok || q.Units <= 0 || q.Units > res.Capacity {
				return fmt.Errorf("external reservation %q has invalid demand for %q", r.ID, q.ResourceID)
			}
		}
	}
	for _, j := range s.Jobs {
		for _, d := range j.Dependencies {
			if _, ok := ids[d]; !ok {
				return fmt.Errorf("job %q references missing dependency %q", j.ID, d)
			}
		}
	}
	state := map[string]uint8{}
	var visit func(string) bool
	visit = func(id string) bool {
		if state[id] == 1 {
			return false
		}
		if state[id] == 2 {
			return true
		}
		state[id] = 1
		for _, d := range ids[id].Dependencies {
			if !visit(d) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	for id := range ids {
		if !visit(id) {
			return fmt.Errorf("dependency graph contains a cycle involving %q", id)
		}
	}
	return nil
}
func (t BackupType) valid() bool { return t == Full || t == Differential || t == Incremental }
func (s Scenario) UTC() Scenario {
	s.GeneratedAt = s.GeneratedAt.UTC()
	for i := range s.Jobs {
		s.Jobs[i].Release = s.Jobs[i].Release.UTC()
		s.Jobs[i].Deadline = s.Jobs[i].Deadline.UTC()
		s.Jobs[i].OriginalStart = s.Jobs[i].OriginalStart.UTC()
		s.Jobs[i].StaggeredStart = s.Jobs[i].StaggeredStart.UTC()
		for k := range s.Jobs[i].Windows {
			s.Jobs[i].Windows[k].Start = s.Jobs[i].Windows[k].Start.UTC()
			s.Jobs[i].Windows[k].End = s.Jobs[i].Windows[k].End.UTC()
		}
	}
	return s
}
func horizonEnd(s Scenario) time.Time { return s.GeneratedAt.UTC().Add(s.Horizon) }
func sortedIDs(m map[string]bool) []string {
	a := make([]string, 0, len(m))
	for k := range m {
		a = append(a, k)
	}
	sort.Strings(a)
	return a
}
