package tui

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/planning"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
)

var demoAt = time.Unix(1797435000, 0).UTC()

//go:embed testdata/default.json
var embeddedDefaultFixture []byte

type Diagnostic struct{ Severity, Source, Code, TargetID, ClusterID, RepositoryID, Message string }
type Dataset struct {
	Config        config.Config
	Report        app.Report
	Records       []history.Record
	PolicyHistory []history.PolicyAssessment
	Store         *history.Store
	Now           time.Time
	Synthetic     bool
	TempDir       string
	Diagnostics   []Diagnostic
	Scenario      scheduler.Scenario
	Close         func() error
	// HistoryIssues is the result of the integrity check of the history. The
	// check reads the whole database, so it is made once, in the background.
	HistoryIssues []string
	// HistoryCheckPending is true until that check has ended.
	HistoryCheckPending bool
	fingerprint         fingerprintCache
}

// fingerprintCache keeps the last fingerprint with the input it belongs to. Records
// and configuration are replaced as a whole and never edited in place, so the same
// slices and time mean the same input. Holding the slices keeps their memory from
// being used again for other data.
type fingerprintCache struct {
	targets  []config.Target
	clusters []config.Cluster
	records  []history.Record
	now      time.Time
	value    string
}

func sameSlice[T any](a, b []T) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

type StrategyResult struct {
	Name            string
	Algorithm       scheduler.Algorithm
	Experimental    bool
	Description     string
	Plan            scheduler.Plan
	Metrics         scheduler.Metrics
	Simulation      simulation.Result
	Simulated       bool
	Validation      []scheduler.Violation
	Jobs            []scheduler.Job
	SimulationBasis string
}
type ScheduleSnapshot struct {
	Horizon          time.Duration
	InputFingerprint string
	Generation       uint64
	Scenario         scheduler.Scenario
	Results          []StrategyResult
	Selected         int
	GeneratedAt      time.Time
	Err              string
	Issues           []planning.Issue
	use              *resourceUse
	attempts         *attemptCounts
}

type repoFixture struct {
	target     string
	path       string
	data       []byte
	observedAt time.Time
}

func LoadDemo(clusters int) (*Dataset, error) {
	if clusters != 50 && clusters != 250 {
		return nil, errors.New("demo clusters must be 50 or 250")
	}
	temp, err := os.MkdirTemp("", "pgbackfleet-demo-*")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	c := demoConfig(clusters)
	if err = c.Validate(); err != nil {
		cleanup()
		return nil, err
	}
	dbPath := filepath.Join(temp, "history.sqlite3")
	store, err := history.Open(dbPath)
	if err != nil {
		cleanup()
		return nil, err
	}
	fixtureDir := filepath.Join(temp, "fixtures")
	if err = os.MkdirAll(fixtureDir, 0700); err != nil {
		store.Close()
		cleanup()
		return nil, err
	}
	base := embeddedDefaultFixture
	fixtures := make([]string, 0, len(c.Targets))
	observed := map[string]time.Time{}
	importDiagnostics := []Diagnostic{}
	fixtureData := map[string][]byte{}
	for i, t := range c.Targets {
		if i%29 == 28 {
			fixtureData[t.ID] = []byte("{synthetic unavailable metadata")
		} else {
			snapshotDay := 0
			if i%17 == 0 {
				snapshotDay = 3
			}
			raw, e := syntheticSnapshot(base, i, snapshotDay)
			if e != nil {
				store.Close()
				cleanup()
				return nil, e
			}
			fixtureData[t.ID] = raw
		}
		p := filepath.Join(fixtureDir, t.ID+".json")
		if e := os.WriteFile(p, fixtureData[t.ID], 0600); e != nil {
			store.Close()
			cleanup()
			return nil, e
		}
		fixtures = append(fixtures, t.ID+"="+p)
		observed[t.ID] = demoAt
		if i%17 == 0 {
			observed[t.ID] = demoAt.Add(-72 * time.Hour)
		}
	}
	report, err := app.Build(c, app.Options{Fixtures: fixtures, ObservedAtByTarget: observed}, demoAt)
	if err != nil {
		store.Close()
		cleanup()
		return nil, err
	}
	for i, t := range c.Targets {
		if i%29 == 28 {
			continue
		}
		t.SystemID = c.Clusters[i].SystemID
		t.ClusterCriticality = c.Clusters[i].Criticality
		for day := 0; day < 3; day++ {
			snapshotDay := day
			if i%17 == 0 {
				snapshotDay += 3
			}
			raw, e := syntheticSnapshot(base, i, snapshotDay)
			if e != nil {
				store.Close()
				cleanup()
				return nil, e
			}
			obsAt := observed[t.ID].Add(-time.Duration(day) * 24 * time.Hour)
			_, e = store.Import(context.Background(), history.ImportRequest{FleetID: c.Fleet.ID, Target: t, Data: raw, ObservedAt: obsAt, IngestedAt: demoAt, Source: "synthetic-demo", SourceID: fmt.Sprintf("%s-snapshot-%02d", t.ID, day), SourcePath: "generated synthetic fixture"})
			if e != nil { // Keep the diagnostic and report partial evidence rather than hiding it.
				importDiagnostics = append(importDiagnostics, Diagnostic{"ERROR", "history-ingestion", "import_failed", t.ID, t.ClusterID, "", e.Error()})
				continue
			}
			observations, normalizeErr := metadata.Normalize(raw, t, obsAt)
			if normalizeErr != nil {
				importDiagnostics = append(importDiagnostics, Diagnostic{"ERROR", "history-ingestion", "normalize_failed", t.ID, t.ClusterID, "", normalizeErr.Error()})
				continue
			}
			assessments := policy.Evaluate(t, c.Policies[t.Policy], observations, obsAt)
			if e := store.RecordPolicyAssessment(context.Background(), fmt.Sprintf("%s-policy-%02d", t.ID, day), c.Fleet.ID, t.ID, t.Policy, obsAt, assessments); e != nil {
				importDiagnostics = append(importDiagnostics, Diagnostic{"ERROR", "history-ingestion", "policy_assessment_failed", t.ID, t.ClusterID, "", e.Error()})
			}
		}
	}
	records, err := store.List(context.Background(), c.Fleet.ID, "", "")
	if err != nil {
		store.Close()
		cleanup()
		return nil, err
	}
	policyHistory, err := store.ListPolicyAssessments(context.Background(), c.Fleet.ID, "")
	if err != nil {
		store.Close()
		cleanup()
		return nil, err
	}
	scenario, err := buildScenario(clusters, 24*time.Hour, records, demoAt)
	if err != nil {
		store.Close()
		cleanup()
		return nil, err
	}
	d := &Dataset{Config: c, Report: report, Records: records, PolicyHistory: policyHistory, Store: store, Now: demoAt, Synthetic: true, TempDir: temp, Scenario: scenario}
	d.Close = func() error { e := store.Close(); cleanup(); return e }
	d.HistoryIssues = historyIssues(context.Background(), d.Store)
	d.Diagnostics = collectDiagnostics(d, nil)
	d.Diagnostics = append(d.Diagnostics, importDiagnostics...)
	return d, nil
}

func LoadConfigured(path, fixtureDir, historyPath string) (*Dataset, error) {
	c, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	d := &Dataset{Config: c, Now: now}
	if fixtureDir != "" {
		r, err := app.Build(c, app.Options{FixtureDir: fixtureDir}, now)
		if err != nil {
			return nil, err
		}
		d.Report = r
	} else {
		d.Report = app.Report{SchemaVersion: 1, FleetID: c.Fleet.ID, GeneratedAt: now, State: policy.Unknown}
		for _, t := range c.Targets {
			assessments := policy.Evaluate(t, c.Policies[t.Policy], nil, now)
			d.Report.Targets = append(d.Report.Targets, app.TargetReport{Target: t, Assessments: assessments, State: policy.Unknown})
		}
	}
	if historyPath != "" {
		st, err := history.OpenReadOnly(historyPath)
		if err != nil {
			return nil, err
		}
		d.Store = st
		d.Close = st.Close
		d.Records, err = st.ListForReview(context.Background(), c.Fleet.ID, now)
		if err != nil {
			st.Close()
			return nil, err
		}
		d.PolicyHistory, err = st.ListPolicyAssessments(context.Background(), c.Fleet.ID, "")
		if err != nil {
			st.Close()
			return nil, err
		}
	}
	d.HistoryCheckPending = d.Store != nil
	d.Diagnostics = collectDiagnostics(d, nil)
	return d, nil
}

func demoConfig(n int) config.Config {
	c := config.Config{SchemaVersion: 1, Fleet: config.Fleet{ID: "synthetic-fleet"}, Policies: map[string]config.Policy{}, ResourceGroups: []config.ResourceGroup{}}
	for s := 1; s <= 4; s++ {
		c.Sites = append(c.Sites, config.Site{ID: fmt.Sprintf("site-%02d", s), Name: fmt.Sprintf("Synthetic site %d", s)})
	}
	for h := 1; h <= 20; h++ {
		c.Hosts = append(c.Hosts, config.Host{ID: fmt.Sprintf("db%02d", h), SiteID: fmt.Sprintf("site-%02d", (h-1)%4+1), Kind: "postgresql-execution"})
		c.ResourceGroups = append(c.ResourceGroups, config.ResourceGroup{ID: fmt.Sprintf("db%02d", h), Kind: "host"}, config.ResourceGroup{ID: fmt.Sprintf("exec-db%02d", h), Kind: "host"})
	}
	for g := 0; g < 2; g++ {
		c.ResourceGroups = append(c.ResourceGroups, config.ResourceGroup{ID: fmt.Sprintf("storage-%02d", g), Kind: "storage"}, config.ResourceGroup{ID: fmt.Sprintf("network-%02d", g), Kind: "network"})
	}
	repos := []string{"repo-1", "repo-2", "repo-3"}
	for _, id := range repos {
		c.ResourceGroups = append(c.ResourceGroups, config.ResourceGroup{ID: id, Kind: "repository"})
	}
	c.Policies["standard"] = config.Policy{FullMaxAge: "168h", DiffMaxAge: "48h", IncrMaxAge: "24h", LatestBackupMaxAge: "24h", ObservationMaxAge: "24h", RequiredRepositories: repos, FullSatisfiesLatest: true, DiffSatisfiesLatest: true, IncrSatisfiesLatest: true}
	c.Policies["critical"] = config.Policy{FullMaxAge: "72h", DiffMaxAge: "24h", IncrMaxAge: "12h", LatestBackupMaxAge: "12h", ObservationMaxAge: "24h", RequiredRepositories: repos, Criticality: "critical", FullSatisfiesLatest: true, DiffSatisfiesLatest: true, IncrSatisfiesLatest: true}
	for i := 0; i < n; i++ {
		cluster := fmt.Sprintf("cluster-%03d", i+1)
		host := fmt.Sprintf("db%02d", i%20+1)
		criticality := "standard"
		pid := "standard"
		if i%13 == 0 {
			criticality = "critical"
			pid = "critical"
		}
		c.Clusters = append(c.Clusters, config.Cluster{ID: cluster, HostID: host, SystemID: fmt.Sprintf("77199342687341%04d", i), Criticality: criticality})
		rs := make([]config.Repository, 0, 3)
		rg := []string{host, "exec-" + host}
		for r := 0; r < 3; r++ {
			rs = append(rs, config.Repository{ID: repos[r], Index: r + 1, SharedID: repos[r], ResourceGroups: []string{repos[r], fmt.Sprintf("storage-%02d", r%2), fmt.Sprintf("network-%02d", r%2)}})
		}
		c.Targets = append(c.Targets, config.Target{ID: "target-" + cluster, HostID: host, ClusterID: cluster, Stanza: "main", ConfigPath: "/synthetic/pgbackrest.conf", Policy: pid, Repositories: rs, ResourceGroups: rg})
	}
	return c
}

func syntheticSnapshot(raw []byte, cluster, day int) ([]byte, error) {
	var root []map[string]any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	if len(root) == 0 {
		return nil, errors.New("synthetic fixture has no stanza")
	}
	stanza := root[0]
	stanza["name"] = "main"
	if dbs, ok := stanza["db"].([]any); ok {
		id := json.Number(fmt.Sprintf("77199342687341%04d", cluster))
		for _, v := range dbs {
			if db, ok := v.(map[string]any); ok {
				db["system-id"] = id
			}
		}
	}
	backups, _ := stanza["backup"].([]any)
	remap := map[string]string{}
	for bi, bv := range backups {
		b, ok := bv.(map[string]any)
		if !ok {
			continue
		}
		old, _ := b["label"].(string)
		newLabel := shiftLabel(old, day)
		if old != "" {
			remap[old] = newLabel
			b["label"] = newLabel
		}
		ts, _ := b["timestamp"].(map[string]any)
		if ts != nil {
			stop := jsonNumber(ts["stop"])
			ageDays := day
			if cluster%11 == 10 {
				ageDays += 10
			}
			stop -= int64(ageDays * 86400)
			duration := int64(20+(cluster+bi*19)%100) * 60
			ts["stop"] = stop
			ts["start"] = stop - duration
			if info, ok := b["info"].(map[string]any); ok {
				size := int64(20+(cluster*7+day*3+bi)%180) * (1 << 30)
				info["size"] = size
				info["delta"] = size / int64(8+bi)
				if repository, ok := info["repository"].(map[string]any); ok {
					repository["size"] = size / int64(8)
					repository["delta"] = size / int64(20+bi)
				}
			}
		}
		if b["type"] == "incr" && cluster%31 == 30 && day == 0 {
			b["prior"] = "missing-parent"
			b["reference"] = []any{"missing-parent"}
		}
	}
	for _, bv := range backups {
		b, ok := bv.(map[string]any)
		if !ok {
			continue
		}
		if p, ok := b["prior"].(string); ok {
			if n, yes := remap[p]; yes {
				b["prior"] = n
			}
		}
		if refs, ok := b["reference"].([]any); ok {
			for i, r := range refs {
				if old, yes := r.(string); yes {
					if n, found := remap[old]; found {
						refs[i] = n
					}
				}
			}
		}
	}
	if cluster%37 == 36 && day == 0 {
		repos, _ := stanza["repo"].([]any)
		if len(repos) > 0 {
			if r, ok := repos[0].(map[string]any); ok {
				r["status"] = map[string]any{"code": 1, "message": "synthetic repository metadata unavailable"}
			}
		}
	}
	return json.Marshal(root)
}
func jsonNumber(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}
func shiftLabel(label string, days int) string {
	if days == 0 {
		return label
	}
	parts := strings.Split(label, "_")
	for i, p := range parts {
		if len(p) < 16 {
			continue
		}
		suffix := p[len(p)-1:]
		t, e := time.Parse("20060102-150405", p[:15])
		if e == nil {
			parts[i] = t.Add(-time.Duration(days)*24*time.Hour).Format("20060102-150405") + suffix
		}
	}
	return strings.Join(parts, "_")
}

func buildScenario(clusters int, horizon time.Duration, records []history.Record, now time.Time) (scheduler.Scenario, error) {
	name := "medium"
	if clusters == 250 {
		name = "enterprise"
	}
	scenario, err := scheduler.SyntheticScenario(name, 20261216, horizon)
	if err != nil {
		return scenario, err
	}
	scenario.GeneratedAt = now
	scenario.Horizon = horizon
	configForScenario := demoConfig(clusters)
	clusterTargets := map[string]config.Target{}
	for _, target := range configForScenario.Targets {
		clusterTargets[target.ClusterID] = target
	}
	remapResource := func(id string) string {
		if strings.HasPrefix(id, "cluster-") {
			n, e := strconv.Atoi(strings.TrimPrefix(id, "cluster-"))
			if e == nil {
				return fmt.Sprintf("cluster-%03d", n+1)
			}
		}
		if strings.HasPrefix(id, "repo-") {
			n, e := strconv.Atoi(strings.TrimPrefix(id, "repo-"))
			if e == nil {
				return fmt.Sprintf("repo-%d", n%3+1)
			}
		}
		if strings.HasPrefix(id, "exec-") {
			n, e := strconv.Atoi(strings.TrimPrefix(id, "exec-"))
			if e == nil {
				return fmt.Sprintf("exec-db%02d", n%20+1)
			}
		}
		if strings.HasPrefix(id, "pg-") {
			n, e := strconv.Atoi(strings.TrimPrefix(id, "pg-"))
			if e == nil {
				return fmt.Sprintf("db%02d", n%20+1)
			}
		}
		if strings.HasPrefix(id, "storage-") || strings.HasPrefix(id, "network-") {
			prefix := "storage-"
			n := strings.TrimPrefix(id, prefix)
			if strings.HasPrefix(id, "network-") {
				prefix = "network-"
				n = strings.TrimPrefix(id, prefix)
			}
			if i, e := strconv.Atoi(n); e == nil {
				return fmt.Sprintf("%s%02d", prefix, i%2)
			}
		}
		return id
	}
	resourceIndex := map[string]int{}
	resources := make([]scheduler.Resource, 0, len(scenario.Resources))
	for _, resource := range scenario.Resources {
		resource.ID = remapResource(resource.ID)
		if i, ok := resourceIndex[resource.ID]; ok {
			if resource.Capacity > resources[i].Capacity {
				resources[i].Capacity = resource.Capacity
			}
			continue
		}
		resourceIndex[resource.ID] = len(resources)
		resources = append(resources, resource)
	}
	scenario.Resources = resources
	type estimateKey struct{ cluster, repository, backupType string }
	estimates := make(map[estimateKey]history.Estimate, len(scenario.Jobs))
	for i := range scenario.Jobs {
		j := &scenario.Jobs[i]
		j.PostgreSQLMajor = 19
		idx, e := strconv.Atoi(strings.TrimPrefix(j.ClusterID, "cluster-"))
		if e == nil {
			j.ClusterID = fmt.Sprintf("cluster-%03d", idx+1)
			j.SiteID = fmt.Sprintf("site-%02d", (idx%20)%4+1)
		}
		if target, ok := clusterTargets[j.ClusterID]; ok {
			j.PolicyID = target.Policy
		}
		if rid, e := strconv.Atoi(strings.TrimPrefix(j.RepositoryID, "repo-")); e == nil {
			j.RepositoryID = fmt.Sprintf("repo-%d", rid%3+1)
		}
		if hid, e := strconv.Atoi(strings.TrimPrefix(j.ExecutionHostID, "exec-")); e == nil {
			j.ExecutionHostID = fmt.Sprintf("exec-db%02d", hid%20+1)
		}
		if hid, e := strconv.Atoi(strings.TrimPrefix(j.PostgresHostID, "pg-")); e == nil {
			j.PostgresHostID = fmt.Sprintf("db%02d", hid%20+1)
		}
		for qi := range j.Requirements {
			q := &j.Requirements[qi]
			q.ResourceID = remapResource(q.ResourceID)
		}
		key := estimateKey{j.ClusterID, j.RepositoryID, string(j.Type)}
		est, cached := estimates[key]
		if !cached {
			est = history.EstimateFromRecords(records, j.ClusterID, j.RepositoryID, string(j.Type), now, history.P90, 90*time.Minute, j.DatabaseSizeBytes)
			estimates[key] = est
		}
		j.Duration = est.Duration
		j.ReservedDuration = est.ReservedDuration
		j.CompletionSafetyMargin = est.SafetyMargin
		j.HistoricalConfidence = est.Confidence
		j.EstimateMethod = string(est.Method)
		j.EstimateEvidence = est.Observations
		j.EstimateQuality = est.Quality
		j.Release = now.Add(j.Release.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
		j.Deadline = now.Add(j.Deadline.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
		j.OriginalStart = now.Add(j.OriginalStart.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
		j.StaggeredStart = now.Add(j.StaggeredStart.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
	}
	for i := range scenario.Reservations {
		r := &scenario.Reservations[i]
		for qi := range r.Requirements {
			r.Requirements[qi].ResourceID = remapResource(r.Requirements[qi].ResourceID)
		}
		r.Start = r.Start.Add(now.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
		r.End = r.End.Add(now.Sub(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)))
	}
	for _, r := range records {
		if r.CompletedAt == nil {
			continue
		}
		scenario.Observations = append(scenario.Observations, scheduler.Observation{Type: scheduler.BackupType(r.BackupType), RepositoryID: r.RepositoryID, CompletedAt: *r.CompletedAt, Duration: r.Duration, Success: r.ErrorValue == nil || !*r.ErrorValue, SizeBytes: r.SizeBytes, Infrastructure: r.ClusterID})
	}
	return scenario, nil
}

func Calculate(ctx context.Context, d *Dataset, horizon time.Duration) (ScheduleSnapshot, error) {
	snap := ScheduleSnapshot{Horizon: horizon, InputFingerprint: inputFingerprint(d), GeneratedAt: d.Now, Selected: 3}
	var s scheduler.Scenario
	var err error
	if d.Synthetic {
		s, err = buildScenario(len(d.Config.Clusters), horizon, d.Records, d.Now)
	} else {
		s, snap.Issues, err = planning.Build(d.Config, d.Records, d.Now, horizon)
	}
	if err != nil {
		return snap, err
	}
	snap.Scenario = s
	algs := []struct {
		name, description string
		alg               scheduler.Algorithm
		experimental      bool
	}{
		{"Overlapping cron", "Preserve each configured static cron start.", scheduler.Cron, false},
		{"Staggered cron", "Apply deterministic offsets to configured cron starts.", scheduler.StaggeredCron, false},
		{"FIFO", "Schedule by release time and job identity.", scheduler.FIFO, false},
		{"EDF · default", "Earliest deadline first; retained compatibility default.", scheduler.EDF, false},
		{"Cadence EDF · experimental", "Place recurring jobs toward their policy completion deadline.", scheduler.CadenceEDF, true},
		{"Buffered cadence EDF · experimental", "Reserve an explicit safety margin while targeting policy deadlines.", scheduler.BufferedCadenceEDF, true},
		{"Dependency backward · experimental", "Place jobs backward while preserving dependency completion order.", scheduler.DependencyBackward, true},
		{"Flexible target · experimental · recommended opt-in", "Target completion at 80% of the policy interval as an experimental coverage and deadline-risk compromise.", scheduler.FlexibleTarget, true},
		{"Local repair · experimental", "Start with EDF and deterministically move feasible recurring jobs later.", scheduler.LocalRepair, true},
		{"Least slack", "Schedule the job with the least remaining deadline slack first.", scheduler.LeastSlack, false},
		{"Weighted priority", "Order by configured priority and then deadline slack.", scheduler.Weighted, false},
	}
	results := make([]StrategyResult, len(algs))
	jobs := s.Jobs
	err = runParallel(ctx, len(algs), planningWorkers(), func(ctx context.Context, i int) error {
		x, s := algs[i], ownJobs(s)
		start := time.Now()
		var p scheduler.Plan
		var validation []scheduler.Violation
		var m scheduler.Metrics
		var err error
		p, err = scheduler.ScheduleContext(ctx, s, x.alg)
		if err != nil {
			return err
		}
		validation = scheduler.Validate(s, p)
		m = scheduler.Measure(s, p, nil)
		applyPolicyIntervalFindings(&m, validation)
		m.PlanningLatency = time.Since(start)
		r := StrategyResult{Name: x.name, Algorithm: x.alg, Experimental: x.experimental, Description: x.description, Plan: p, Metrics: m, Validation: validation, Jobs: jobs}
		if x.alg == scheduler.EDF {
			actual := map[string]time.Duration{}
			for k, j := range s.Jobs {
				actual[j.ID] = j.Duration
				if d.Synthetic && k%19 == 0 {
					actual[j.ID] = j.Duration * 3 / 2
				}
			}
			simStart := time.Now()
			res, e := simulation.DispatchContext(ctx, s, p, simulation.Options{Actual: actual})
			if e != nil {
				return e
			}
			res.PlanningLatency = time.Since(simStart)
			if err := ctx.Err(); err != nil {
				return err
			}
			res.Validation = simulation.ValidateExecutions(s, res.Executions, res.Events)
			r.Simulation = res
			r.Simulated = true
			if d.Synthetic {
				r.SimulationBasis = "synthetic runtime perturbation"
			} else {
				r.SimulationBasis = "configured duration estimates; not measured execution"
			}
		}
		results[i] = r
		return nil
	})
	if err != nil {
		return snap, err
	}
	snap.Results = results
	return snap, nil
}

// planningWorkers leaves processors free, so that keys keep working while a plan is calculated.
func planningWorkers() int { return max(1, runtime.GOMAXPROCS(0)/2) }

// ownJobs copies the parts of a scenario that the scheduler normalizes in place.
func ownJobs(s scheduler.Scenario) scheduler.Scenario {
	s.Jobs = slices.Clone(s.Jobs)
	for i := range s.Jobs {
		s.Jobs[i].Windows = slices.Clone(s.Jobs[i].Windows)
	}
	return s
}

// runParallel calls run for 0 to count-1 with at most workers calls at a time.
// The first error cancels the other calls and is returned.
func runParallel(ctx context.Context, count, workers int, run func(context.Context, int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var next atomic.Int64
	var group sync.WaitGroup
	for range min(count, workers) {
		group.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= count || ctx.Err() != nil {
					return
				}
				if err := run(ctx, i); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	group.Wait()
	return context.Cause(ctx)
}

func applyPolicyIntervalFindings(metrics *scheduler.Metrics, validation []scheduler.Violation) {
	for _, finding := range validation {
		if finding.Code == "projected_policy_interval" {
			metrics.Scheduled--
			metrics.Unscheduled++
			metrics.DeadlineViolations++
		}
	}
}

// mergeLiveRecords adds the observations of a live refresh and drops those they
// supersede. Every refresh observes the whole inventory again, so without the
// reduction a session that refreshes periodically would grow without limit.
func mergeLiveRecords(existing []history.Record, report app.Report) []history.Record {
	out := append([]history.Record(nil), existing...)
	seen := make(map[string]bool, len(out))
	for _, r := range out {
		seen[r.TargetID+"\x00"+r.RepositoryID+"\x00"+r.BackupID+"\x00"+r.SourceID] = true
	}
	for _, tr := range report.Targets {
		for _, o := range tr.Observations {
			// Like Store.List, keep an empty inventory visible. Without this row
			// the backups of an earlier inventory would still count as current.
			if len(o.Backups) == 0 {
				key := tr.Target.ID + "\x00" + o.RepositoryID + "\x00\x00" + o.ID
				if !seen[key] {
					seen[key] = true
					out = append(out, history.Record{FleetID: report.FleetID, TargetID: tr.Target.ID, ClusterID: tr.Target.ClusterID, SystemID: tr.Target.SystemID, RepositoryID: o.RepositoryID, ObservedAt: o.ObservedAt, Provenance: "live-in-memory", CollectionState: string(o.BackupCollectionState), Source: "live-refresh:" + o.Source, SourceID: o.ID, RawSHA256: o.RawSHA256})
				}
				continue
			}
			for _, b := range o.Backups {
				key := tr.Target.ID + "\x00" + o.RepositoryID + "\x00" + b.ID + "\x00" + o.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				r := history.Record{FleetID: report.FleetID, TargetID: tr.Target.ID, ClusterID: tr.Target.ClusterID, SystemID: b.SystemID, PGVersion: b.PGVersion, RepositoryID: o.RepositoryID, BackupID: b.ID, BackupType: b.Type, Label: b.Label, ObservedAt: o.ObservedAt, Provenance: "live-in-memory", CollectionState: string(o.BackupCollectionState), Source: "live-refresh:" + o.Source, SourceID: o.ID, RawSHA256: o.RawSHA256, ErrorState: string(b.ErrorState), Warning: strings.Join(b.ChainIssues, "; ")}
				if b.Start != nil {
					x := *b.Start
					r.StartedAt = &x
				}
				if b.Stop != nil {
					x := *b.Stop
					r.CompletedAt = &x
				}
				if b.Start != nil && b.Stop != nil {
					r.Duration = b.Stop.Sub(*b.Start)
				}
				if b.Size != nil {
					r.SizeBytes = *b.Size
				}
				if b.Error != nil {
					x := *b.Error
					r.ErrorValue = &x
				}
				out = append(out, r)
			}
		}
	}
	return history.ReduceForReview(out, report.GeneratedAt)
}

func inputFingerprint(d *Dataset) string {
	if d == nil {
		return ""
	}
	last := &d.fingerprint
	if last.value != "" && last.now == d.Now && sameSlice(last.records, d.Records) && sameSlice(last.targets, d.Config.Targets) && sameSlice(last.clusters, d.Config.Clusters) {
		return last.value
	}
	b, _ := json.Marshal(struct {
		Config  any
		Records any
		Now     time.Time
	}{d.Config, d.Records, d.Now})
	h := sha256.Sum256(b)
	*last = fingerprintCache{d.Config.Targets, d.Config.Clusters, d.Records, d.Now, fmt.Sprintf("%x", h[:])}
	return last.value
}

// historyIssues checks the history database. SQLite reports damage in the result
// rows; a healthy database gives the single row "ok".
func historyIssues(ctx context.Context, store *history.Store) []string {
	if store == nil {
		return nil
	}
	rows, err := store.IntegrityCheck(ctx)
	if err != nil {
		return []string{err.Error()}
	}
	if len(rows) == 1 && rows[0] == "ok" {
		return nil
	}
	if len(rows) == 0 {
		return []string{"the integrity check returned no result"}
	}
	return rows
}

func collectDiagnostics(d *Dataset, snap *ScheduleSnapshot) []Diagnostic {
	out := []Diagnostic{}
	if d != nil {
		for _, e := range d.Report.CollectionErrors {
			out = append(out, Diagnostic{"ERROR", "metadata", "collection_failed", e.TargetID, "", "", e.Message})
		}
		for _, tr := range d.Report.Targets {
			for _, o := range tr.Observations {
				if o.ChainState != "CONSISTENT" {
					out = append(out, Diagnostic{"WARNING", "metadata-chain", "chain_" + strings.ToLower(o.ChainState), tr.Target.ID, tr.Target.ClusterID, o.RepositoryID, strings.Join(o.ChainIssues, "; ")})
				}
				if o.RepositoryCode == nil || *o.RepositoryCode != 0 {
					message := "repository status code is missing"
					if o.RepositoryCode != nil {
						message = fmt.Sprintf("repository status code=%d: %s", *o.RepositoryCode, o.RepositoryStatus)
					}
					out = append(out, Diagnostic{"WARNING", "metadata", "repository_metadata_error", tr.Target.ID, tr.Target.ClusterID, o.RepositoryID, message})
				}
			}
			for _, a := range tr.Assessments {
				if a.State == policy.Fail || a.State == policy.Unknown {
					sev := "WARNING"
					if a.State == policy.Fail {
						sev = "ERROR"
					}
					out = append(out, Diagnostic{sev, "policy", string(a.State), tr.Target.ID, tr.Target.ClusterID, a.RepositoryID, a.Metric + ": " + a.Reason})
				}
			}
		}
		if d.HistoryCheckPending {
			out = append(out, Diagnostic{"INFO", "history", "integrity_check_running", "", "", "", "the integrity check of the history database has not ended yet"})
		}
		if len(d.HistoryIssues) > 0 {
			out = append(out, Diagnostic{"ERROR", "history", "integrity", "", "", "", strings.Join(d.HistoryIssues, "; ")})
		}
		historyClusters := map[string]bool{}
		for _, record := range d.Records {
			if record.BackupID != "" {
				historyClusters[record.ClusterID] = true
			}
		}
		for _, target := range d.Config.Targets {
			if !historyClusters[target.ClusterID] {
				out = append(out, Diagnostic{"WARNING", "history", "missing_evidence", target.ID, target.ClusterID, "", "no imported backup duration evidence"})
			}
		}
	}
	if snap != nil {
		for _, r := range snap.Results {
			if r.Metrics.Unscheduled > 0 || r.Simulation.Missed > 0 {
				out = append(out, Diagnostic{"WARNING", "scheduling", "missed_obligations", "", "", "", fmt.Sprintf("%s: unscheduled=%d simulated missed=%d", r.Name, r.Metrics.Unscheduled, r.Simulation.Missed)})
			}
			for _, v := range r.Validation {
				out = append(out, Diagnostic{"ERROR", "scheduler-validator", v.Code, v.JobID, "", v.ResourceID, v.Message})
			}
			for _, v := range r.Simulation.Validation {
				out = append(out, Diagnostic{"ERROR", "execution-validator", v.Code, v.JobID, "", v.ResourceID, v.Message})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Severity != out[j].Severity {
			return out[i].Severity < out[j].Severity
		}
		return out[i].Source < out[j].Source
	})
	return out
}
