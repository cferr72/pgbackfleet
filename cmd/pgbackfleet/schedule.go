package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/planning"
	"pgbackfleet/internal/scheduler"
)

type comparison struct {
	Algorithm scheduler.Algorithm `json:"algorithm"`
	Metrics   scheduler.Metrics   `json:"metrics"`
	Plan      scheduler.Plan      `json:"plan"`
}
type simulationRow struct {
	Algorithm              scheduler.Algorithm `json:"algorithm"`
	ErrorPercent           int                 `json:"duration_error_percent"`
	Summary                scheduler.Aggregate `json:"summary"`
	ResourceViolationSeeds int                 `json:"seeds_with_resource_violations"`
	TotalSeeds             int                 `json:"total_seeds"`
}

func allAlgorithms() []scheduler.Algorithm {
	return []scheduler.Algorithm{scheduler.Cron, scheduler.StaggeredCron, scheduler.FIFO, scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair, scheduler.LeastSlack, scheduler.Weighted}
}

func containsAlgorithm(algorithms []scheduler.Algorithm, target scheduler.Algorithm) bool {
	for _, algorithm := range algorithms {
		if algorithm == target {
			return true
		}
	}
	return false
}

func runSimulation(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("simulate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("scenario", "medium", "small, medium, enterprise, or stress")
	horizonRaw := fs.String("horizon", "7d", "24h, 7d, or 30d")
	seed := fs.Int64("seed", 20261216, "first deterministic seed")
	seeds := fs.Int("seeds", 30, "number of deterministic workload seeds")
	errors := fs.Int("error-percent", 25, "symmetric duration estimate error (0, 25, 50, or 100)")
	shared := fs.Int("shared-slowdown-percent", 0, "chance of a correlated storage/network slowdown per shared group")
	algorithm := fs.String("algorithm", "all", "all or one: cron|staggered-cron|fifo|edf|cadence-edf|buffered-cadence-edf|dependency-backward|flexible-target|local-repair|least-slack|weighted")
	format := fs.String("format", "json", "json or text")
	jsonFlag := fs.Bool("json", false, "emit machine-readable JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return 1
	}
	if *jsonFlag {
		*format = "json"
	}
	if *seeds < 1 || *errors < 0 || *errors > 100 || *shared < 0 || *shared > 100 {
		fmt.Fprintln(stderr, "seeds must be positive and error percentages must be 0..100")
		return 1
	}
	h, e := parseHorizon(*horizonRaw)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	algs := allAlgorithms()
	if *algorithm != "all" {
		algs = []scheduler.Algorithm{scheduler.Algorithm(*algorithm)}
	}
	rows := []simulationRow{}
	for _, alg := range algs {
		ms := []scheduler.Metrics{}
		violations := 0
		for n := 0; n < *seeds; n++ {
			s, e := scheduler.SyntheticScenario(*name, *seed+int64(n), h)
			if e != nil {
				fmt.Fprintln(stderr, e)
				return 1
			}
			started := time.Now()
			p, e := scheduler.Schedule(s, alg)
			latency := time.Since(started)
			if e != nil {
				fmt.Fprintln(stderr, e)
				return 1
			}
			rng := rand.New(rand.NewSource(*seed + int64(n)*7919))
			actual := map[string]time.Duration{}
			groupFactor := map[string]float64{}
			for _, j := range s.Jobs {
				for _, q := range j.Requirements {
					if strings.HasPrefix(q.ResourceID, "storage-") || strings.HasPrefix(q.ResourceID, "network-") {
						if _, ok := groupFactor[q.ResourceID]; !ok {
							factor := 1.0
							if rng.Intn(100) < *shared {
								factor = 1.4
							}
							groupFactor[q.ResourceID] = factor
						}
					}
				}
			}
			for _, j := range s.Jobs {
				factor := 1 + (rng.Float64()*2-1)*float64(*errors)/100
				for _, q := range j.Requirements {
					if g, ok := groupFactor[q.ResourceID]; ok {
						factor *= g
					}
				}
				actual[j.ID] = time.Duration(float64(j.Duration) * factor)
			}
			m := scheduler.Measure(s, p, actual)
			m.PlanningLatency = latency
			ms = append(ms, m)
			if m.ResourceViolations > 0 {
				violations++
			}
		}
		rows = append(rows, simulationRow{alg, *errors, scheduler.Summarize(ms), violations, *seeds})
	}
	if *format == "json" {
		_ = json.NewEncoder(stdout).Encode(struct {
			Scenario       string          `json:"scenario"`
			Clusters       int             `json:"clusters"`
			Jobs           int             `json:"jobs"`
			Seeds          int             `json:"seeds"`
			SeedStart      int64           `json:"seed_start"`
			RuntimeError   int             `json:"runtime_error_percent"`
			SharedSlowdown int             `json:"shared_slowdown_percent"`
			Results        []simulationRow `json:"results"`
		}{*name, syntheticClusters(*name), syntheticJobs(*name), *seeds, *seed, *errors, *shared, rows})
		return 0
	}
	fmt.Fprintf(stdout, "Synthetic %s: %d clusters, %d jobs, %d seeds starting at %d, runtime estimate error ±%d%%, shared slowdown chance %d%%\n", *name, syntheticClusters(*name), syntheticJobs(*name), *seeds, *seed, *errors, *shared)
	for _, r := range rows {
		fmt.Fprintf(stdout, "%-17s median misses=%5.1f p90=%5.1f worst=%d median schedule=%s resource-violating seeds=%d/%d\n", r.Algorithm, r.Summary.MedianDeadlineViolations, r.Summary.P90DeadlineViolations, r.Summary.WorstDeadlineViolations, r.Summary.MedianPlanningLatency, r.ResourceViolationSeeds, r.TotalSeeds)
	}
	return 0
}
func syntheticClusters(name string) int {
	switch name {
	case "small":
		return 5
	case "medium":
		return 50
	case "enterprise":
		return 250
	case "stress":
		return 1000
	}
	return 0
}
func syntheticJobs(name string) int {
	switch name {
	case "small":
		return 5
	case "medium":
		return 150
	case "enterprise":
		return 2500
	case "stress":
		return 10000
	}
	return 0
}

func runSchedule(args []string, stdout, stderr *os.File) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "usage: pgbackfleet schedule recommend|compare|explain|validate --scenario NAME|FILE [--algorithm NAME] [--horizon 24h|7d|30d] [--json]")
		return 1
	}
	action := args[1]
	if action != "recommend" && action != "compare" && action != "explain" && action != "validate" {
		fmt.Fprintln(stderr, "unknown schedule action:", action)
		return 1
	}
	fs := flag.NewFlagSet("schedule "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("scenario", "medium", "synthetic scenario name or scenario JSON file")
	configPath := fs.String("config", "", "explicit configured fleet YAML; bypasses synthetic scenario construction")
	algRaw := fs.String("algorithm", "edf", "cron|staggered-cron|fifo|edf|cadence-edf|buffered-cadence-edf|dependency-backward|flexible-target|local-repair|least-slack|weighted")
	horizonRaw := fs.String("horizon", "24h", "24h, 7d, or 30d")
	seed := fs.Int64("seed", 20261216, "deterministic synthetic seed")
	format := fs.String("format", "text", "text, json, or csv")
	jsonFlag := fs.Bool("json", false, "emit machine-readable JSON")
	outPath := fs.String("output", "", "optional CSV output path")
	jobID := fs.String("job", "", "job id for explain")
	planPath := fs.String("plan", "", "schedule validate: optional plan JSON file")
	asOf := fs.String("as-of", "", "configured schedule: fixed RFC3339 as-of time")
	historyDB := fs.String("history", "", "optional SQLite evidence database for runtime estimates")
	fleetID := fs.String("fleet", "", "fleet identity used to select historical records")
	estimateMethod := fs.String("estimate-method", "p90", "historical estimate method: last_successful|rolling_median|p75|p80|p90|p95|adaptive|ewma|size_adjusted")
	fallback := fs.Duration("fallback", time.Hour, "fallback duration when no history qualifies")
	if err := fs.Parse(args[2:]); err != nil {
		return 1
	}
	if *jsonFlag {
		*format = "json"
	}
	if *configPath != "" {
		return configuredSchedule(action, *configPath, *historyDB, *fleetID, *horizonRaw, *algRaw, *format, *planPath, *asOf, stdout, stderr)
	}
	if *asOf != "" {
		fmt.Fprintln(stderr, "--as-of requires --config")
		return 1
	}
	h, err := parseHorizon(*horizonRaw)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	scenario, err := loadScenario(*name, *seed, h)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *historyDB != "" {
		if *fleetID == "" {
			fmt.Fprintln(stderr, "--fleet is required with --history to avoid mixing fleet identities")
			return 1
		}
		store, e := history.OpenReadOnly(*historyDB)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		at := scenario.GeneratedAt
		records, e := store.ListForEstimates(context.Background(), *fleetID, "", "", at)
		store.Close()
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		for i := range scenario.Jobs {
			j := &scenario.Jobs[i]
			est := history.EstimateFromRecords(records, j.ClusterID, j.RepositoryID, string(j.Type), at, history.Method(*estimateMethod), *fallback, j.DatabaseSizeBytes)
			j.Duration = est.Duration
			j.ReservedDuration = est.ReservedDuration
			j.CompletionSafetyMargin = est.SafetyMargin
			j.HistoricalConfidence = est.Confidence
			j.EstimateMethod = string(est.Method)
			j.EstimateEvidence = est.Observations
			j.EstimateQuality = est.Quality
		}
	}
	if action == "compare" {
		return compareCommand(scenario, *format, *outPath, stdout, stderr)
	}
	alg := scheduler.Algorithm(*algRaw)
	if action == "validate" && *planPath != "" {
		p, e := loadPlan(*planPath)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		return emitValidation(scenario, p, *format, stdout)
	}
	started := time.Now()
	p, err := scheduler.Schedule(scenario, alg)
	elapsed := time.Since(started)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	metrics := scheduler.Measure(scenario, p, nil)
	metrics.PlanningLatency = elapsed
	if action == "explain" {
		if *jobID == "" {
			fmt.Fprintln(stderr, "schedule explain requires --job")
			return 1
		}
		for _, d := range p.Decisions {
			if d.JobID == *jobID {
				if *format == "json" {
					_ = json.NewEncoder(stdout).Encode(d)
				} else {
					renderDecision(stdout, d)
				}
				return 0
			}
		}
		fmt.Fprintln(stderr, "job not found:", *jobID)
		return 1
	}
	if action == "validate" {
		return emitValidation(scenario, p, *format, stdout)
	}
	if *format == "json" {
		_ = json.NewEncoder(stdout).Encode(comparison{alg, metrics, p})
		return 0
	}
	if *format == "csv" {
		return writeComparisonCSV([]comparison{{alg, metrics, p}}, *outPath, stdout, stderr)
	}
	renderSummary(stdout, scenario, comparison{alg, metrics, p})
	renderTimeline(stdout, scenario, p)
	return 0
}

type configuredRecommendation struct {
	FleetID     string              `json:"fleet_id"`
	Horizon     time.Duration       `json:"horizon_ns"`
	GeneratedAt time.Time           `json:"generated_at"`
	Algorithm   scheduler.Algorithm `json:"algorithm"`
	Plan        scheduler.Plan      `json:"plan"`
	Metrics     scheduler.Metrics   `json:"metrics"`
	Issues      []planning.Issue    `json:"issues,omitempty"`
}

func configuredSchedule(action, path, historyPath, fleetID, horizonRaw, algorithm, format, planPath, asOf string, out, errOut *os.File) int {
	if action != "recommend" && action != "compare" && action != "validate" {
		fmt.Fprintln(errOut, "configured schedule supports recommend, compare and validate")
		return 1
	}
	var suppliedPlan scheduler.Plan
	if action == "validate" {
		if asOf != "" {
			fmt.Fprintln(errOut, "configured validation takes its as-of time from the plan")
			return 1
		}
		if planPath == "" {
			fmt.Fprintln(errOut, "configured validation requires --plan")
			return 1
		}
		var e error
		suppliedPlan, e = loadPlan(planPath)
		if e != nil || suppliedPlan.GeneratedAt.IsZero() {
			fmt.Fprintln(errOut, "configured validation requires a readable plan with generated_at")
			return 1
		}
	}
	h, err := parseHorizon(horizonRaw)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	c, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(errOut, "configuration invalid:", err)
		return 1
	}
	if fleetID != "" && fleetID != c.Fleet.ID {
		fmt.Fprintln(errOut, "--fleet does not match configured fleet identity")
		return 1
	}
	now := time.Now().UTC()
	if action == "validate" {
		now = suppliedPlan.GeneratedAt.UTC()
	} else if asOf != "" {
		now, err = time.Parse(time.RFC3339Nano, asOf)
		if err != nil {
			fmt.Fprintln(errOut, "invalid as-of time:", err)
			return 1
		}
		now = now.UTC()
	}
	records := []history.Record{}
	if historyPath != "" {
		store, e := history.OpenReadOnly(historyPath)
		if e != nil {
			fmt.Fprintln(errOut, "history database unavailable:", e)
			return 1
		}
		records, e = store.ListForPlanning(context.Background(), c.Fleet.ID, now)
		_ = store.Close()
		if e != nil {
			fmt.Fprintln(errOut, e)
			return 1
		}
	}
	scenario, issues, err := planning.Build(c, records, now, h)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	if action == "validate" {
		if len(issues) > 0 {
			fmt.Fprintln(errOut, "configured validation has unresolved planning evidence")
			return 1
		}
		return emitValidation(scenario, suppliedPlan, format, out)
	}
	algorithms := []scheduler.Algorithm{scheduler.Algorithm(algorithm)}
	if action == "compare" {
		algorithms = []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair, scheduler.FIFO, scheduler.LeastSlack}
	}
	results := []configuredRecommendation{}
	for _, alg := range algorithms {
		if !containsAlgorithm(allAlgorithms(), alg) {
			fmt.Fprintln(errOut, "configured scheduling algorithm is unsupported")
			return 1
		}
		plan, e := scheduler.ScheduleContext(context.Background(), scenario, alg)
		if e != nil {
			fmt.Fprintln(errOut, e)
			return 1
		}
		results = append(results, configuredRecommendation{c.Fleet.ID, h, now, alg, plan, scheduler.Measure(scenario, plan, nil), issues})
	}
	if format == "json" || format == "csv" {
		if format == "csv" {
			fmt.Fprintln(errOut, "configured schedule CSV is not supported; use --json or text")
			return 1
		}
		_ = json.NewEncoder(out).Encode(struct {
			SchemaVersion int                        `json:"schema_version"`
			Results       []configuredRecommendation `json:"results"`
		}{2, results})
		return 0
	}
	for _, r := range results {
		fmt.Fprintf(out, "Configured fleet %s · %s · horizon %s\n", r.FleetID, r.Algorithm, r.Horizon)
		fmt.Fprintf(out, "Planned scheduled=%d missed obligations=%d resource violations=%d · schedule validator findings=%d\n", r.Metrics.Scheduled, r.Metrics.DeadlineViolations, r.Metrics.ResourceViolations, len(r.Plan.Validation))
		for _, finding := range r.Plan.Validation {
			fmt.Fprintf(out, "VALIDATOR %s job=%s: %s\n", finding.Code, finding.JobID, finding.Message)
		}
		for _, issue := range r.Issues {
			fmt.Fprintf(out, "%s %s/%s/%s: %s\n", issue.State, issue.TargetID, issue.RepositoryID, issue.BackupType, issue.Reason)
		}
		for _, d := range r.Plan.Decisions {
			fmt.Fprintf(out, "%-42s %-20s %s\n", d.JobID, d.Status, strings.Join(d.Reasons, "; "))
		}
	}
	return 0
}
func parseHorizon(raw string) (time.Duration, error) {
	switch raw {
	case "24h", "1d":
		return 24 * time.Hour, nil
	case "7d":
		return 7 * 24 * time.Hour, nil
	case "30d":
		return 30 * 24 * time.Hour, nil
	}
	d, e := time.ParseDuration(raw)
	if e != nil || d <= 0 {
		return 0, errors.New("horizon must be 24h, 7d, 30d, or a positive Go duration")
	}
	return d, nil
}
func loadScenario(name string, seed int64, h time.Duration) (scheduler.Scenario, error) {
	if strings.HasSuffix(strings.ToLower(name), ".json") {
		f, e := os.Open(name)
		if e != nil {
			return scheduler.Scenario{}, e
		}
		defer f.Close()
		var s scheduler.Scenario
		e = json.NewDecoder(f).Decode(&s)
		return s, e
	}
	return scheduler.SyntheticScenario(name, seed, h)
}
func loadPlan(path string) (scheduler.Plan, error) {
	f, e := os.Open(path)
	if e != nil {
		return scheduler.Plan{}, e
	}
	defer f.Close()
	var p scheduler.Plan
	e = json.NewDecoder(f).Decode(&p)
	return p, e
}
func emitValidation(s scheduler.Scenario, p scheduler.Plan, format string, out *os.File) int {
	v := scheduler.Validate(s, p)
	if format == "json" {
		_ = json.NewEncoder(out).Encode(struct {
			Valid      bool                  `json:"valid"`
			Violations []scheduler.Violation `json:"violations"`
		}{len(v) == 0, v})
		if len(v) > 0 {
			return 2
		}
		return 0
	}
	if len(v) == 0 {
		fmt.Fprintln(out, "independent validator: PASS (0 violations)")
		return 0
	}
	fmt.Fprintf(out, "independent validator: FAIL (%d violations)\n", len(v))
	for _, x := range v {
		fmt.Fprintf(out, "%s job=%s resource=%s: %s\n", x.Code, x.JobID, x.ResourceID, x.Message)
	}
	return 2
}
func compareCommand(s scheduler.Scenario, format, path string, out, stderr *os.File) int {
	algs := allAlgorithms()
	results := make([]comparison, 0, len(algs))
	for _, a := range algs {
		start := time.Now()
		p, e := scheduler.Schedule(s, a)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		m := scheduler.Measure(s, p, nil)
		m.PlanningLatency = time.Since(start)
		results = append(results, comparison{a, m, p})
	}
	if format == "json" {
		_ = json.NewEncoder(out).Encode(struct {
			Scenario string        `json:"scenario"`
			Seed     int64         `json:"seed"`
			Horizon  time.Duration `json:"horizon_ns"`
			Results  []comparison  `json:"results"`
		}{s.Name, s.Seed, s.Horizon, results})
		return 0
	}
	if format == "csv" {
		return writeComparisonCSV(results, path, out, stderr)
	}
	fmt.Fprintln(out, "ADVISORY MODE — NO JOBS WILL BE EXECUTED")
	fmt.Fprintf(out, "Scenario: %s | clusters: %d | jobs: %d | resources: %d | horizon: %s | seed: %d\n\n", s.Name, clusterCount(s), len(s.Jobs), len(s.Resources), s.Horizon, s.Seed)
	fmt.Fprintf(out, "%-17s %7s %8s %9s %9s %9s %10s\n", "Algorithm", "missed", "unsched", "peak", "resource", "external", "latency")
	for _, r := range results {
		fmt.Fprintf(out, "%-17s %7d %8d %9d %9d %9d %8.2fms\n", r.Algorithm, r.Metrics.DeadlineViolations, r.Metrics.Unscheduled, r.Metrics.PeakConcurrency, r.Metrics.ResourceViolations, r.Metrics.ExternalConflicts, float64(r.Metrics.PlanningLatency.Microseconds())/1000)
	}
	fmt.Fprintln(out, "")
	renderTimeline(out, s, results[len(results)-1].Plan)
	return 0
}
func clusterCount(s scheduler.Scenario) int {
	m := map[string]bool{}
	for _, j := range s.Jobs {
		m[j.ClusterID] = true
	}
	return len(m)
}
func renderSummary(w *os.File, s scheduler.Scenario, c comparison) {
	fmt.Fprintln(w, "ADVISORY MODE — NO JOBS WILL BE EXECUTED")
	fmt.Fprintf(w, "Scenario: %s | clusters: %d | jobs: %d | repositories: %d | horizon: %s | algorithm: %s\n", s.Name, clusterCount(s), len(s.Jobs), repositoryCount(s), s.Horizon, c.Algorithm)
	fmt.Fprintf(w, "Scheduled: %d | unscheduled: %d | deadline misses: %d | resource violations: %d | external conflicts: %d | planning: %s\n", c.Metrics.Scheduled, c.Metrics.Unscheduled, c.Metrics.DeadlineViolations, c.Metrics.ResourceViolations, c.Metrics.ExternalConflicts, c.Metrics.PlanningLatency)
}
func repositoryCount(s scheduler.Scenario) int {
	m := map[string]bool{}
	for _, j := range s.Jobs {
		m[j.RepositoryID] = true
	}
	return len(m)
}
func renderTimeline(w *os.File, s scheduler.Scenario, p scheduler.Plan) {
	fmt.Fprintf(w, "Resource utilization timeline (%s across 24 bins; X=at capacity, #=busy, .=idle, ?=uncertain external)\n", s.Horizon)
	step := s.Horizon / 24
	if step < time.Minute {
		step = time.Minute
	}
	ids := []string{"fleet"}
	for _, r := range s.Resources {
		if r.Kind == "storage" && r.ID == "storage-00" {
			ids = append(ids, r.ID)
		}
		if r.Kind == "repository" && r.ID == "repo-00" {
			ids = append(ids, r.ID)
		}
	}
	for _, id := range ids {
		cap := 1
		for _, r := range s.Resources {
			if r.ID == id {
				cap = r.Capacity
			}
		}
		fmt.Fprintf(w, "%-12s", id)
		for slot := 0; slot < 24; slot++ {
			a := s.GeneratedAt.Add(time.Duration(slot) * step)
			z := a.Add(step)
			used := 0
			unknown := false
			for _, d := range p.Decisions {
				if !d.Scheduled || !d.Start.Before(z) || !d.Finish.After(a) {
					continue
				}
				for _, j := range s.Jobs {
					if j.ID == d.JobID {
						for _, q := range j.Requirements {
							if q.ResourceID == id {
								used += q.Units
							}
						}
						break
					}
				}
			}
			for _, x := range s.Reservations {
				if a.Before(x.End) && x.Start.Before(z) {
					for _, q := range x.Requirements {
						if q.ResourceID == id {
							used += q.Units
							unknown = unknown || x.Uncertain
						}
					}
				}
			}
			ch := '.'
			if used > 0 {
				ch = '#'
			}
			if used >= cap {
				ch = 'X'
			}
			if unknown {
				ch = '?'
			}
			fmt.Fprintf(w, "%c", ch)
		}
		fmt.Fprintln(w)
	}
	if len(s.Reservations) > 0 {
		fmt.Fprintln(w, "Unknown external activity beyond supplied reservations is not represented.")
	}
}
func renderDecision(w *os.File, d scheduler.Decision) {
	fmt.Fprintf(w, "Job: %s\nStatus: %s\n", d.JobID, d.Status)
	if !d.OriginalStart.IsZero() {
		fmt.Fprintf(w, "Original start: %s\n", d.OriginalStart.UTC().Format(time.RFC3339))
	}
	if !d.Release.IsZero() {
		fmt.Fprintf(w, "Release: %s\n", d.Release.UTC().Format(time.RFC3339))
	}
	if !d.Deadline.IsZero() {
		fmt.Fprintf(w, "Completion deadline: %s\n", d.Deadline.UTC().Format(time.RFC3339))
	}
	if d.EstimatedDuration > 0 {
		fmt.Fprintf(w, "Estimated duration: %s\n", d.EstimatedDuration)
	}
	if d.ReservedDuration > 0 {
		fmt.Fprintf(w, "Reserved resource duration: %s (safety margin %s; historical confidence %.2f)\n", d.ReservedDuration, d.CompletionSafetyMargin, d.HistoricalConfidence)
	}
	if d.Scheduled {
		fmt.Fprintf(w, "Recommended start: %s\nExpected completion: %s\nReserved completion: %s\nEstimated slack: %s\n", d.Start.UTC().Format(time.RFC3339), d.Start.Add(d.EstimatedDuration).UTC().Format(time.RFC3339), d.Finish.UTC().Format(time.RFC3339), d.Slack)
	}
	fmt.Fprintln(w, "Reasons:")
	for _, r := range d.Reasons {
		fmt.Fprintf(w, "- %s\n", r)
	}
}
func writeComparisonCSV(rs []comparison, path string, out, stderr *os.File) int {
	w := csv.NewWriter(out)
	if path != "" {
		f, e := os.Create(path)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		defer f.Close()
		w = csv.NewWriter(f)
	}
	_ = w.Write([]string{"algorithm", "required", "scheduled", "unscheduled", "deadline_violations", "weighted_deadline_violations", "max_lateness_seconds", "total_lateness_seconds", "resource_violations", "external_conflicts", "peak_concurrency", "fleet_utilization", "planning_latency_ms"})
	for _, r := range rs {
		m := r.Metrics
		_ = w.Write([]string{string(r.Algorithm), fmt.Sprint(m.Required), fmt.Sprint(m.Scheduled), fmt.Sprint(m.Unscheduled), fmt.Sprint(m.DeadlineViolations), fmt.Sprint(m.WeightedDeadlineViolations), fmt.Sprint(m.MaximumLateness.Seconds()), fmt.Sprint(m.TotalLateness.Seconds()), fmt.Sprint(m.ResourceViolations), fmt.Sprint(m.ExternalConflicts), fmt.Sprint(m.PeakConcurrency), fmt.Sprintf("%.6f", m.Utilization), fmt.Sprintf("%.3f", float64(m.PlanningLatency.Microseconds())/1000)})
	}
	w.Flush()
	if e := w.Error(); e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	return 0
}
