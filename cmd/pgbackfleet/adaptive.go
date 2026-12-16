package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
)

type adaptiveRow struct {
	Algorithm             string        `json:"algorithm"`
	Seeds                 int           `json:"seeds"`
	MissedP50             int           `json:"missed_p50"`
	MissedP90             int           `json:"missed_p90"`
	ResourceViolationsP50 int           `json:"resource_violations_p50"`
	ExternalViolationsP50 int           `json:"external_violations_p50"`
	QueueWaitP50          time.Duration `json:"queue_wait_p50_ns"`
	UtilizationP50        float64       `json:"utilization_p50"`
	ReplansP50            int           `json:"replans_p50"`
	ChurnP50              int           `json:"churn_p50"`
	PlanningP50           time.Duration `json:"planning_p50_ns"`
}
type adaptiveSample struct {
	Missed      int           `json:"missed_obligations"`
	Controlled  int           `json:"scheduler_resource_violations"`
	External    int           `json:"external_or_infrastructure_violations"`
	Replans     int           `json:"replans"`
	Churn       int           `json:"changed_job_starts"`
	Starvation  int           `json:"starved_jobs"`
	Wait        time.Duration `json:"total_queue_wait_ns"`
	Planning    time.Duration `json:"total_planning_latency_ns"`
	Utilization float64       `json:"resource_token_utilization"`
}

func runAdaptiveSimulation(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("simulate adaptive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	scenario := fs.String("scenario", "medium", "small|medium|enterprise|stress")
	horizonRaw := fs.String("horizon", "7d", "24h|7d|30d")
	seed := fs.Int64("seed", 20261216, "first deterministic seed")
	seeds := fs.Int("seeds", 30, "deterministic seeds")
	errPct := fs.Int("runtime-error", 25, "symmetric duration error percent")
	shared := fs.Int("shared-slowdown-percent", 0, "chance per shared storage group")
	network := fs.Int("network-degradation-percent", 0, "chance per shared network group")
	external := fs.Int("external-arrival-percent", 0, "chance of unexpected external load per seed")
	outage := fs.Int("repository-outage-percent", 0, "chance of a repository outage per seed")
	failure := fs.Int("failure-percent", 0, "chance per job of one simulated failed attempt and retry")
	mode := fs.String("mode", "all", "all or cron-unconstrained|cron-admitted|staggered-admitted|buffered-edf|edf-admitted|adaptive-edf")
	maxReplans := fs.Int("max-replans", 12, "bounded adaptive replans per simulated workload")
	jsonOut := fs.Bool("json", false, "emit JSON")
	if e := fs.Parse(args[1:]); e != nil {
		return 1
	}
	if *seeds < 1 || *errPct < 0 || *errPct > 100 {
		fmt.Fprintln(stderr, "invalid seed count or runtime error")
		return 1
	}
	h, e := parseHorizon(*horizonRaw)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	names := []string{"cron-unconstrained", "cron-admitted", "staggered-admitted", "buffered-edf", "edf-unconstrained", "edf-admitted", "adaptive-edf"}
	if *mode != "all" {
		found := false
		for _, n := range names {
			if n == *mode {
				found = true
			}
		}
		if !found {
			fmt.Fprintln(stderr, "unknown simulation mode:", *mode)
			return 1
		}
		names = []string{*mode}
	}
	all := map[string][]adaptiveSample{}
	for _, n := range names {
		all[n] = nil
	}
	for i := 0; i < *seeds; i++ {
		seedN := *seed + int64(i)
		s, e := scheduler.SyntheticScenario(*scenario, seedN, h)
		if e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		rng := rand.New(rand.NewSource(seedN*7919 + 23))
		actual := map[string]time.Duration{}
		slow := map[string]float64{}
		for _, r := range s.Resources {
			if strings.HasPrefix(r.ID, "storage-") && rng.Intn(100) < *shared {
				slow[r.ID] = 1.4
			}
			if strings.HasPrefix(r.ID, "network-") && rng.Intn(100) < *network {
				slow[r.ID] = 1.5
			}
		}
		failures := map[string]int{}
		for _, j := range s.Jobs {
			factor := 1 + (rng.Float64()*2-1)*float64(*errPct)/100
			for _, q := range j.Requirements {
				if groupFactor, ok := slow[q.ResourceID]; ok {
					factor *= groupFactor
				}
			}
			actual[j.ID] = time.Duration(float64(j.Duration) * factor)
			if rng.Intn(100) < *failure {
				failures[j.ID] = 1
			}
		}
		opt := simulation.Options{Actual: actual, FailureAttempts: failures, RetryDelay: 15 * time.Minute, MaxReplans: *maxReplans}
		if rng.Intn(100) < *external {
			var req []scheduler.Requirement
			for _, r := range s.Resources {
				if r.Kind == "fleet" || r.Kind == "repository" {
					req = append(req, scheduler.Requirement{ResourceID: r.ID, Units: 1})
					if r.Kind == "repository" {
						break
					}
				}
			}
			if len(req) > 0 {
				opt.External = []simulation.ExternalEvent{{ID: fmt.Sprintf("arrival-%d", seedN), Arrival: h / 4, Duration: 2 * time.Hour, Requirements: req}}
			}
		}
		if rng.Intn(100) < *outage {
			for _, r := range s.Resources {
				if r.Kind == "repository" {
					start := s.GeneratedAt.Add(h / 3)
					opt.Outages = append(opt.Outages, simulation.ResourceOutage{ResourceID: r.ID, Start: start, End: start.Add(90 * time.Minute)})
					break
				}
			}
		}
		plans := map[string]scheduler.Plan{}
		schedules := map[string]scheduler.Scenario{}
		planLatency := map[string]time.Duration{}
		for _, n := range names {
			ss := s
			algorithm := scheduler.EDF
			switch n {
			case "cron-admitted", "cron-unconstrained":
				algorithm = scheduler.Cron
			case "edf-unconstrained":
				algorithm = scheduler.EDF
			case "staggered-admitted":
				algorithm = scheduler.StaggeredCron
			case "buffered-edf":
				ss.Jobs = append([]scheduler.Job(nil), s.Jobs...)
				for k := range ss.Jobs {
					ss.Jobs[k].Duration = ss.Jobs[k].Duration * 125 / 100
				}
				algorithm = scheduler.EDF
			}
			started := time.Now()
			p, e := scheduler.Schedule(ss, algorithm)
			planLatency[n] = time.Since(started)
			if e != nil {
				fmt.Fprintln(stderr, e)
				return 1
			}
			plans[n] = p
			schedules[n] = ss
		}
		for _, n := range names {
			if n == "cron-unconstrained" || n == "edf-unconstrained" {
				m := scheduler.Measure(s, plans[n], actual)
				missed := m.Unscheduled + m.DeadlineViolations
				execs := plannedExecutions(s, plans[n], actual)
				all[n] = append(all[n], adaptiveSample{Missed: missed, Controlled: m.ResourceViolations, External: m.ExternalConflicts, Starvation: m.Starvation, Planning: planLatency[n], Utilization: tokenUtil(execs, s.Resources, h)})
				continue
			}
			runOpt := opt
			runOpt.Adaptive = n == "adaptive-edf"
			r, e := simulation.Dispatch(schedules[n], plans[n], runOpt)
			if e != nil {
				fmt.Fprintln(stderr, "simulation:", e)
				return 1
			}
			sample := adaptiveSample{Missed: r.Missed, Replans: r.Replans, Churn: r.Churn, Wait: r.Waiting, Planning: r.PlanningLatency + planLatency[n]}
			jobByID := map[string]scheduler.Job{}
			for _, j := range s.Jobs {
				jobByID[j.ID] = j
			}
			starved := map[string]bool{}
			for _, x := range r.Executions {
				if !x.External && x.Attempt == 1 && x.Start.Sub(jobByID[x.JobID].Release) > 12*time.Hour {
					starved[x.JobID] = true
				}
			}
			sample.Starvation = len(starved)
			for _, v := range r.Validation {
				if strings.Contains(v.Code, "external") || strings.Contains(v.Code, "infrastructure") {
					sample.External++
				} else if strings.Contains(v.Code, "resource") {
					sample.Controlled++
				}
			}
			sample.Utilization = tokenUtil(r.Executions, s.Resources, h)
			all[n] = append(all[n], sample)
		}
	}
	rows := []adaptiveRow{}
	for _, n := range names {
		xs := all[n]
		sort.Slice(xs, func(i, j int) bool { return xs[i].Missed < xs[j].Missed })
		p50 := func(f func(adaptiveSample) int) int {
			v := []int{}
			for _, x := range xs {
				v = append(v, f(x))
			}
			sort.Ints(v)
			return v[(len(v)-1)/2]
		}
		p90 := func(f func(adaptiveSample) int) int {
			v := []int{}
			for _, x := range xs {
				v = append(v, f(x))
			}
			sort.Ints(v)
			return v[int(float64(len(v)-1)*.9)]
		}
		dur := func(f func(adaptiveSample) time.Duration) time.Duration {
			v := []time.Duration{}
			for _, x := range xs {
				v = append(v, f(x))
			}
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
			return v[(len(v)-1)/2]
		}
		util := []float64{}
		for _, x := range xs {
			util = append(util, x.Utilization)
		}
		sort.Float64s(util)
		rows = append(rows, adaptiveRow{Algorithm: n, Seeds: len(xs), MissedP50: p50(func(x adaptiveSample) int { return x.Missed }), MissedP90: p90(func(x adaptiveSample) int { return x.Missed }), ResourceViolationsP50: p50(func(x adaptiveSample) int { return x.Controlled }), ExternalViolationsP50: p50(func(x adaptiveSample) int { return x.External }), QueueWaitP50: dur(func(x adaptiveSample) time.Duration { return x.Wait }), UtilizationP50: util[(len(util)-1)/2], ReplansP50: p50(func(x adaptiveSample) int { return x.Replans }), ChurnP50: p50(func(x adaptiveSample) int { return x.Churn }), PlanningP50: dur(func(x adaptiveSample) time.Duration { return x.Planning })})
	}
	if *jsonOut {
		_ = json.NewEncoder(stdout).Encode(struct {
			Scenario     string                      `json:"scenario"`
			Clusters     int                         `json:"clusters"`
			Jobs         int                         `json:"jobs"`
			Seeds        int                         `json:"seeds"`
			SeedStart    int64                       `json:"seed_start"`
			RuntimeError int                         `json:"runtime_error_percent"`
			Results      []adaptiveRow               `json:"results"`
			SeedResults  map[string][]adaptiveSample `json:"seed_results"`
		}{*scenario, syntheticClusters(*scenario), syntheticJobs(*scenario), *seeds, *seed, *errPct, rows, all})
		return 0
	}
	fmt.Fprintf(stdout, "ADVISORY SIMULATION — NO JOBS EXECUTED\nScenario: %s | clusters: %d | jobs: %d | seeds: %d from %d | runtime error: ±%d%%\n", *scenario, syntheticClusters(*scenario), syntheticJobs(*scenario), *seeds, *seed, *errPct)
	for _, r := range rows {
		fmt.Fprintf(stdout, "%-20s missed p50/p90=%d/%d scheduler violations=%d external/infrastructure=%d wait=%s util=%.1f%% replans=%d churn=%d planning=%s\n", r.Algorithm, r.MissedP50, r.MissedP90, r.ResourceViolationsP50, r.ExternalViolationsP50, r.QueueWaitP50.Round(time.Second), r.UtilizationP50*100, r.ReplansP50, r.ChurnP50, r.PlanningP50.Round(time.Millisecond))
	}
	return 0
}

func plannedExecutions(s scheduler.Scenario, p scheduler.Plan, actual map[string]time.Duration) []simulation.Execution {
	jobs := map[string]scheduler.Job{}
	for _, j := range s.Jobs {
		jobs[j.ID] = j
	}
	xs := []simulation.Execution{}
	for _, d := range p.Decisions {
		if !d.Scheduled {
			continue
		}
		j := jobs[d.JobID]
		dur := j.Duration
		if x := actual[j.ID]; x > 0 {
			dur = x
		}
		xs = append(xs, simulation.Execution{JobID: j.ID, Start: d.Start, Finish: d.Start.Add(dur), Attempt: 1, Requirements: j.Requirements})
	}
	for _, r := range s.Reservations {
		xs = append(xs, simulation.Execution{JobID: "reservation:" + r.ID, Start: r.Start, Finish: r.End, Attempt: 1, External: true, Requirements: r.Requirements})
	}
	return xs
}
func tokenUtil(xs []simulation.Execution, resources []scheduler.Resource, h time.Duration) float64 {
	busy := time.Duration(0)
	capTime := time.Duration(0)
	for _, x := range xs {
		for _, q := range x.Requirements {
			busy += time.Duration(q.Units) * x.Finish.Sub(x.Start)
		}
	}
	for _, r := range resources {
		capTime += time.Duration(r.Capacity) * h
	}
	if capTime == 0 {
		return 0
	}
	return float64(busy) / float64(capTime)
}
