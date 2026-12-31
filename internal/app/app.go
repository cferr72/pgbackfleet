package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/pgbr"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/walcheck"
	"strings"
	"time"
)

type CollectionError struct {
	TargetID     string        `json:"target_id"`
	RepositoryID string        `json:"repository_id"`
	Message      string        `json:"message"`
	ExitCode     int           `json:"exit_code"`
	StderrSHA256 string        `json:"stderr_sha256,omitempty"`
	StartedAt    time.Time     `json:"collection_started_at,omitempty"`
	CompletedAt  time.Time     `json:"collection_completed_at,omitempty"`
	Duration     time.Duration `json:"collection_duration_ns,omitempty"`
	SourceID     string        `json:"source_id,omitempty"`
	Outcome      string        `json:"collection_outcome,omitempty"`
}
type TargetReport struct {
	Target            config.Target          `json:"target"`
	Observations      []metadata.Observation `json:"observations"`
	Assessments       []policy.Assessment    `json:"assessments"`
	State             policy.State           `json:"state"`
	StaleRepositories []string               `json:"stale_repositories,omitempty"`
	// WALContinuity is set only when the check was requested.
	WALContinuity []walcheck.Report `json:"wal_continuity,omitempty"`
}
type Report struct {
	SchemaVersion    int               `json:"schema_version"`
	FleetID          string            `json:"fleet_id"`
	GeneratedAt      time.Time         `json:"generated_at"`
	Targets          []TargetReport    `json:"targets"`
	CollectionErrors []CollectionError `json:"collection_errors,omitempty"`
	State            policy.State      `json:"state"`
	Cancelled        bool              `json:"cancelled,omitempty"`
}
type Options struct {
	Fixture              string
	FixtureDir           string
	Fixtures             []string
	Live                 bool
	LiveTarget           string
	TargetID             string
	Host                 string
	Cluster              string
	Stanza               string
	Repository           string
	ObservedAtByTarget   map[string]time.Time
	MaxConcurrency       int
	PerHostConcurrency   int
	TargetTimeout        time.Duration
	Retries              int
	SSHBinary            string
	WALContinuity        bool // also list the WAL archive of each repository
	PreviousObservations map[string][]metadata.Observation
	OnProgress           func(Progress)
	OnCollected          func(context.Context, config.Target, config.Repository, []byte, time.Time) error
}

type Progress struct {
	Completed, Total       int
	TargetID, RepositoryID string
	Err                    error
}

func Build(c config.Config, opt Options, now time.Time) (Report, error) {
	return BuildContext(context.Background(), c, opt, now)
}

func BuildContext(ctx context.Context, c config.Config, opt Options, now time.Time) (Report, error) {
	selected := []config.Target{}
	for _, t := range c.Targets {
		if opt.TargetID != "" && t.ID != opt.TargetID {
			continue
		}
		if opt.LiveTarget != "" && t.ID != opt.LiveTarget {
			continue
		}
		if opt.Host != "" && t.HostID != opt.Host || opt.Cluster != "" && t.ClusterID != opt.Cluster || opt.Stanza != "" && t.Stanza != opt.Stanza {
			continue
		}
		if opt.Repository != "" {
			found := false
			for _, r := range t.Repositories {
				if r.ID == opt.Repository {
					found = true
				}
			}
			if !found {
				continue
			}
		}
		selected = append(selected, t)
	}
	if opt.Live {
		if opt.LiveTarget != "" && (len(selected) != 1 || selected[0].ID != opt.LiveTarget) {
			return Report{}, errors.New("live collection target must match exactly one configured target and active filters")
		}
	} else if opt.Fixture == "" && opt.FixtureDir == "" && len(opt.Fixtures) == 0 {
		return Report{}, errors.New("offline fixture input is required unless --live --target is specified")
	}
	if len(selected) == 0 {
		return Report{}, errors.New("filters selected no configured targets")
	}
	if opt.Live {
		return collectLive(ctx, c, selected, opt, now)
	}
	report := Report{SchemaVersion: 1, FleetID: c.Fleet.ID, GeneratedAt: now.UTC()}
	for _, t := range selected {
		for _, cl := range c.Clusters {
			if cl.ID == t.ClusterID {
				t.ClusterCriticality = cl.Criticality
				if t.SystemID == "" {
					t.SystemID = cl.SystemID
				}
				break
			}
		}
		tr := TargetReport{Target: t, State: policy.Unknown}
		fixture := fixtureFor(t, opt)
		for _, repo := range t.Repositories {
			if opt.Repository != "" && repo.ID != opt.Repository {
				continue
			}
			var raw []byte
			var err error
			stderrHash := ""
			if opt.Live {
				exe := t.Executable
				res, e := (pgbr.Adapter{Executable: exe}).Info(context.Background(), t, repo)
				err = e
				raw = res.Stdout
				stderrHash = res.StderrSHA256
			} else {
				if fixture == "" {
					err = fmt.Errorf("fixture missing for target %s", t.ID)
				} else {
					raw, err = os.ReadFile(fixture)
				}
			}
			if err != nil {
				ce := CollectionError{TargetID: t.ID, RepositoryID: repo.ID, Message: safeError(err)}
				var cmdErr *pgbr.CommandError
				if errors.As(err, &cmdErr) {
					ce.ExitCode = cmdErr.ExitCode
				}
				ce.StderrSHA256 = stderrHash
				report.CollectionErrors = append(report.CollectionErrors, ce)
				continue
			}
			observedAt := now
			if configured, ok := opt.ObservedAtByTarget[t.ID]; ok {
				observedAt = configured
			}
			obs, e := metadata.Normalize(raw, withRepository(t, repo), observedAt)
			if e != nil {
				report.CollectionErrors = append(report.CollectionErrors, CollectionError{TargetID: t.ID, RepositoryID: repo.ID, Message: safeError(e)})
				continue
			}
			for _, o := range obs {
				if o.RepositoryID == repo.ID {
					tr.Observations = append(tr.Observations, o)
				}
			}
		}
		p := c.Policies[t.Policy]
		tr.Assessments = policy.Evaluate(t, p, tr.Observations, now)
		tr.State = aggregate(tr.Assessments)
		report.Targets = append(report.Targets, tr)
	}
	report.State = policy.Pass
	for _, t := range report.Targets {
		if rank(t.State) > rank(report.State) {
			report.State = t.State
		}
	}
	if len(report.CollectionErrors) > 0 && report.State != policy.Fail {
		report.State = policy.Unknown
	}
	return report, nil
}
func withRepository(t config.Target, r config.Repository) config.Target {
	t.Repositories = []config.Repository{r}
	return t
}
func fixtureFor(t config.Target, o Options) string {
	for _, pair := range o.Fixtures {
		a, b, ok := strings.Cut(pair, "=")
		if ok && a == t.ID {
			return b
		}
	}
	if o.FixtureDir != "" {
		p := filepath.Join(o.FixtureDir, t.ID+".json")
		if _, e := os.Stat(p); e == nil {
			return p
		}
		fallback := filepath.Join(o.FixtureDir, "default.json")
		if _, e := os.Stat(fallback); e == nil {
			return fallback
		}
	}
	if o.Fixture != "" && len(o.Fixtures) == 0 && o.FixtureDir == "" {
		return o.Fixture
	}
	return ""
}
func aggregate(a []policy.Assessment) policy.State {
	if len(a) == 0 {
		return policy.Unknown
	}
	s := policy.Pass
	for _, x := range a {
		if rank(x.State) > rank(s) {
			s = x.State
		}
	}
	return s
}
func rank(s policy.State) int {
	switch s {
	case policy.Fail:
		return 4
	case policy.Unknown:
		return 3
	case policy.Warning:
		return 2
	case policy.Pass:
		return 1
	default:
		return 0
	}
}
func safeError(e error) string {
	var ce *pgbr.CommandError
	if errors.As(e, &ce) {
		return ce.Error()
	}
	var refused pgbr.RefusedError
	if errors.As(e, &refused) {
		return refused.Error()
	}
	return "collection or metadata normalization failed"
}
func JSON(r Report) ([]byte, error) { return json.MarshalIndent(r, "", "  ") }
