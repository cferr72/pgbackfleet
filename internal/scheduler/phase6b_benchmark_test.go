package scheduler

import (
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

var phase6BAlgorithms = []Algorithm{EDF, CadenceEDF, BufferedCadenceEDF, DependencyBackward, FlexibleTarget, LocalRepair}

func TestPhase6BRecurringScenarioIsDeterministicAndUsesDependencyPlanner(t *testing.T) {
	a := phase6BPolicyScenario(10, 20261216)
	b := phase6BPolicyScenario(10, 20261216)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("recurring workload generation is nondeterministic")
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("generated workload is invalid: %v", err)
	}
	if len(a.Jobs) != 30 {
		t.Fatalf("recurring chain workload has %d jobs, want 30", len(a.Jobs))
	}
	for _, algorithm := range phase6BAlgorithms {
		plan, err := Schedule(a, algorithm)
		if err != nil {
			t.Fatalf("strategy %s: %v", algorithm, err)
		}
		findings := Validate(a, plan)
		if countCode(findings, "resource_capacity")+countCode(findings, "external_reservation_conflict")+countCode(findings, "dependency_violation") != 0 {
			t.Fatalf("strategy %s violated nominal hard constraints: %+v", algorithm, findings)
		}
	}
	first, second := phase6BDurations(a, 20261216), phase6BDurations(b, 20261216)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("duration perturbations are nondeterministic")
	}
}

func phase6BPolicyScenario(targets int, seed int64) Scenario {
	base := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	s := Scenario{Name: fmt.Sprintf("phase6b-recurring-%d", targets), GeneratedAt: base, Horizon: 72 * time.Hour, Seed: seed}
	fleetCapacity := maxInt(16, targets/4)
	s.Resources = append(s.Resources, Resource{ID: "fleet", Kind: "fleet", Capacity: fleetCapacity})
	hostCount, repoCount := minInt(maxInt(5, targets/10), 100), minInt(maxInt(3, targets/10), 100)
	for i := 0; i < hostCount; i++ {
		s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("host-%03d", i), Kind: "execution_host", Capacity: 4})
	}
	for i := 0; i < repoCount; i++ {
		s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("repo-%03d", i), Kind: "repository", Capacity: 4})
	}
	rng := rand.New(rand.NewSource(seed + int64(targets)*104729))
	for target := 0; target < targets; target++ {
		host, repo := fmt.Sprintf("host-%03d", target%hostCount), fmt.Sprintf("repo-%03d", target%repoCount)
		previous := base.Add(-time.Duration(1+rng.Intn(23*60+59)) * time.Minute)
		interval := 24 * time.Hour
		for occurrence := 1; ; occurrence++ {
			deadline := previous.Add(interval)
			if deadline.After(base.Add(s.Horizon)) {
				break
			}
			id := fmt.Sprintf("target-%04d/full/%02d", target, occurrence)
			job := Job{ID: id, ObligationID: fmt.Sprintf("target-%04d/full", target), Occurrence: occurrence, PreviousCompletionAt: previous,
				MaxCompletionInterval: interval, ClusterID: fmt.Sprintf("cluster-%04d", target), ExecutionHostID: host, Stanza: "main", RepositoryID: repo,
				Type: Full, Required: true, Priority: 50 + rng.Intn(51), Release: base, Deadline: deadline,
				Duration:     time.Duration(15+rng.Intn(61)) * time.Minute,
				Requirements: []Requirement{{ResourceID: "fleet", Units: 1}, {ResourceID: host, Units: 1}, {ResourceID: repo, Units: 1}}}
			if occurrence > 1 {
				job.PreviousCompletionAt = time.Time{}
				job.Dependencies = []string{fmt.Sprintf("target-%04d/full/%02d", target, occurrence-1)}
			}
			if target%19 == 0 {
				job.Windows = []Window{{Start: base, End: base.Add(36 * time.Hour)}, {Start: base.Add(40 * time.Hour), End: base.Add(s.Horizon)}}
			}
			if target%23 == 0 {
				start := base.Add(20 * time.Hour)
				if occurrence > 1 {
					start = base.Add(44 * time.Hour)
				}
				job.Blackouts = []Blackout{{Start: start, End: start.Add(90 * time.Minute), Reason: "synthetic repository maintenance"}}
			}
			s.Jobs = append(s.Jobs, job)
			previous = deadline
		}
	}
	// Known external reservations are part of the static planner's input.
	for repo := 0; repo < repoCount; repo++ {
		if repo%3 == 0 {
			id := fmt.Sprintf("repo-%03d", repo)
			start := base.Add(10*time.Hour + time.Duration(repo%4)*time.Hour)
			s.Reservations = append(s.Reservations, Reservation{ID: fmt.Sprintf("maintenance-%03d", repo), Start: start, End: start.Add(time.Hour), Requirements: []Requirement{{ResourceID: id, Units: 1}}, Source: "synthetic"})
		}
	}
	return s
}

func phase6BDurations(s Scenario, seed int64) map[string]time.Duration {
	rng := rand.New(rand.NewSource(seed*7919 + 37))
	actual := map[string]time.Duration{}
	repoFactor := map[string]float64{}
	mode := int(seed % 6)
	for _, job := range s.Jobs {
		factor := 1.0
		switch mode {
		case 1:
			factor = .9 + rng.Float64()*.2
		case 2:
			factor = .75 + rng.Float64()*.5
		case 3:
			factor = .5 + rng.Float64()
		case 4:
			factor = 1.25 // systematic underestimation
		case 5:
			if _, ok := repoFactor[job.RepositoryID]; !ok {
				repoFactor[job.RepositoryID] = 1
				if rng.Intn(100) < 40 {
					repoFactor[job.RepositoryID] = 1.5
				}
			}
			factor = repoFactor[job.RepositoryID]
			if rng.Intn(100) < 5 {
				factor *= 2.5
			} // long tail, correlated by repository
		}
		actual[job.ID] = time.Duration(float64(job.Duration) * factor)
	}
	return actual
}

func TestPhase6BStrategyCampaign(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_PHASE6B_BENCHMARK") != "1" {
		t.Skip("set PG_BACKFLEET_PHASE6B_BENCHMARK=1 to run reproducible 30-seed recurring workload campaign")
	}
	if testing.Short() {
		t.Skip("Phase 6B recurring workload campaign")
	}
	for _, targets := range []int{10, 50, 250, 1000} {
		type sample struct {
			policy, uncovered, maxAge, deadline, unscheduled, proven, unresolved, conflicts int
			runtime                                                                         time.Duration
			allocated                                                                       uint64
		}
		results := make(map[Algorithm][]sample)
		marginResults := make(map[int][]sample)
		for seed := int64(20261216); seed < 20261246; seed++ {
			scenario := phase6BPolicyScenario(targets, seed)
			actual := phase6BDurations(scenario, seed)
			for _, algorithm := range phase6BAlgorithms {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				started := time.Now()
				plan, err := Schedule(scenario, algorithm)
				duration := time.Since(started)
				runtime.ReadMemStats(&after)
				if err != nil {
					t.Fatalf("targets=%d seed=%d strategy=%s: %v", targets, seed, algorithm, err)
				}
				validation := Validate(scenario, plan)
				hardViolations := countCode(validation, "resource_capacity") + countCode(validation, "external_reservation_conflict") + countCode(validation, "dependency_violation")
				if hardViolations != 0 {
					t.Fatalf("nominal hard-constraint violation targets=%d seed=%d strategy=%s count=%d findings=%+v", targets, seed, algorithm, hardViolations, validation)
				}
				static := phase6BStaticPlan(scenario, plan, actual)
				staticFindings := Validate(scenario, static)
				gap, age := phase6APolicyGaps(scenario, static)
				proven, unresolved := 0, 0
				for _, decision := range plan.Decisions {
					if decision.Status == "INFEASIBLE" {
						proven++
					}
					if decision.Status == "HEURISTIC_UNSCHEDULED" || decision.Status == "DEPENDENCY_BLOCKED" {
						unresolved++
					}
				}
				results[algorithm] = append(results[algorithm], sample{policy: countCode(staticFindings, "projected_policy_interval"), uncovered: int(gap / time.Second), maxAge: int(age / time.Second), deadline: countCode(staticFindings, "deadline_violation"), unscheduled: countCode(staticFindings, "missing_required_job"), proven: proven, unresolved: unresolved, conflicts: countCode(staticFindings, "resource_capacity") + countCode(staticFindings, "external_reservation_conflict"), runtime: duration, allocated: after.TotalAlloc - before.TotalAlloc})
			}
			for _, marginPercent := range []int{0, 10, 25, 50} {
				marginScenario := scenario
				marginScenario.Jobs = append([]Job(nil), scenario.Jobs...)
				for i := range marginScenario.Jobs {
					job := &marginScenario.Jobs[i]
					job.CompletionSafetyMargin = job.Duration * time.Duration(marginPercent) / 100
					job.ReservedDuration = job.Duration + job.CompletionSafetyMargin
				}
				plan, err := Schedule(marginScenario, BufferedCadenceEDF)
				if err != nil {
					t.Fatalf("fixed margin=%d targets=%d seed=%d: %v", marginPercent, targets, seed, err)
				}
				static := phase6BStaticPlan(marginScenario, plan, actual)
				findings := Validate(marginScenario, static)
				gap, age := phase6APolicyGaps(marginScenario, static)
				proven, unresolved := 0, 0
				for _, d := range plan.Decisions {
					if d.Status == "INFEASIBLE" {
						proven++
					}
					if d.Status == "HEURISTIC_UNSCHEDULED" || d.Status == "DEPENDENCY_BLOCKED" {
						unresolved++
					}
				}
				marginResults[marginPercent] = append(marginResults[marginPercent], sample{policy: countCode(findings, "projected_policy_interval"), uncovered: int(gap / time.Second), maxAge: int(age / time.Second), deadline: countCode(findings, "deadline_violation"), unscheduled: countCode(findings, "missing_required_job"), proven: proven, unresolved: unresolved, conflicts: countCode(findings, "resource_capacity") + countCode(findings, "external_reservation_conflict")})
			}
		}
		for _, algorithm := range phase6BAlgorithms {
			xs := results[algorithm]
			values := func(f func(sample) int) []int {
				out := make([]int, 0, len(xs))
				for _, x := range xs {
					out = append(out, f(x))
				}
				sort.Ints(out)
				return out
			}
			policy := values(func(x sample) int { return x.policy })
			gap := values(func(x sample) int { return x.uncovered })
			age := values(func(x sample) int { return x.maxAge })
			miss := values(func(x sample) int { return x.deadline })
			resource := values(func(x sample) int { return x.conflicts })
			unscheduled := values(func(x sample) int { return x.unscheduled })
			proven := values(func(x sample) int { return x.proven })
			unresolved := values(func(x sample) int { return x.unresolved })
			runtimes := make([]time.Duration, 0, len(xs))
			allocations := make([]uint64, 0, len(xs))
			for _, x := range xs {
				runtimes = append(runtimes, x.runtime)
				allocations = append(allocations, x.allocated)
			}
			sort.Slice(runtimes, func(i, j int) bool { return runtimes[i] < runtimes[j] })
			sort.Slice(allocations, func(i, j int) bool { return allocations[i] < allocations[j] })
			planningMs := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
			runtimeP50, runtimeP90, runtimeP95, runtimeWorst := runtimes[(len(runtimes)-1)/2], runtimes[(9*len(runtimes)+9)/10-1], runtimes[(19*len(runtimes)+19)/20-1], runtimes[len(runtimes)-1]
			allocP50, allocP90, allocP95, allocWorst := allocations[(len(allocations)-1)/2], allocations[(9*len(allocations)+9)/10-1], allocations[(19*len(allocations)+19)/20-1], allocations[len(allocations)-1]
			t.Logf("phase6b targets=%d seeds=30 strategy=%s policy_p50_p90_p95_worst=%d/%d/%d/%d uncovered_seconds_p50_p90_p95_worst=%d/%d/%d/%d age_seconds_p50_p90_p95_worst=%d/%d/%d/%d deadline_misses_p50_p90_p95_worst=%d/%d/%d/%d unscheduled_p50_p90_p95_worst=%d/%d/%d/%d proven_infeasible_p50_p90_p95_worst=%d/%d/%d/%d heuristic_unresolved_p50_p90_p95_worst=%d/%d/%d/%d static_resource_events_p50_p90_p95_worst=%d/%d/%d/%d planning_ms_p50_p90_p95_worst=%.3f/%.3f/%.3f/%.3f allocated_bytes_p50_p90_p95_worst=%d/%d/%d/%d", targets, algorithm, q50(policy), q90(policy), q95(policy), last(policy), q50(gap), q90(gap), q95(gap), last(gap), q50(age), q90(age), q95(age), last(age), q50(miss), q90(miss), q95(miss), last(miss), q50(unscheduled), q90(unscheduled), q95(unscheduled), last(unscheduled), q50(proven), q90(proven), q95(proven), last(proven), q50(unresolved), q90(unresolved), q95(unresolved), last(unresolved), q50(resource), q90(resource), q95(resource), last(resource), planningMs(runtimeP50), planningMs(runtimeP90), planningMs(runtimeP95), planningMs(runtimeWorst), allocP50, allocP90, allocP95, allocWorst)
		}
		for _, marginPercent := range []int{0, 10, 25, 50} {
			xs := marginResults[marginPercent]
			selectMetric := func(f func(sample) int) []int {
				v := make([]int, len(xs))
				for i, s := range xs {
					v[i] = f(s)
				}
				sort.Ints(v)
				return []int{q50(v), q90(v), q95(v), last(v)}
			}
			policy := selectMetric(func(s sample) int { return s.policy })
			gap := selectMetric(func(s sample) int { return s.uncovered })
			misses := selectMetric(func(s sample) int { return s.deadline })
			unscheduled := selectMetric(func(s sample) int { return s.unscheduled })
			t.Logf("fixed_margin targets=%d seeds=30 percent=%d policy_p50_p90_p95_worst=%d/%d/%d/%d uncovered_seconds_p50_p90_p95_worst=%d/%d/%d/%d deadline_misses_p50_p90_p95_worst=%d/%d/%d/%d unscheduled_p50_p90_p95_worst=%d/%d/%d/%d", targets, marginPercent, policy[0], policy[1], policy[2], policy[3], gap[0], gap[1], gap[2], gap[3], misses[0], misses[1], misses[2], misses[3], unscheduled[0], unscheduled[1], unscheduled[2], unscheduled[3])
		}
	}
}

func phase6BStaticPlan(s Scenario, plan Plan, actual map[string]time.Duration) Plan {
	decisions := make(map[string]Decision, len(plan.Decisions))
	for _, d := range plan.Decisions {
		decisions[d.JobID] = d
	}
	finishes := make(map[string]time.Time, len(plan.Decisions))
	out := Plan{Algorithm: plan.Algorithm, GeneratedAt: plan.GeneratedAt, HorizonEnd: plan.HorizonEnd}
	for _, job := range orderedJobs(s.Jobs, EDF) {
		d := decisions[job.ID]
		if d.Scheduled {
			for _, dependency := range job.Dependencies {
				if finishes[dependency].After(d.Start) {
					d.Start = finishes[dependency]
				}
			}
			duration := job.Duration
			if value := actual[job.ID]; value > 0 {
				duration = value
			}
			d.Finish = d.Start.Add(duration)
			finishes[job.ID] = d.Finish
		}
		out.Decisions = append(out.Decisions, d)
	}
	return out
}
func q50(v []int) int {
	if len(v) == 0 {
		return 0
	}
	return v[(len(v)-1)/2]
}
func q90(v []int) int {
	if len(v) == 0 {
		return 0
	}
	return v[(9*len(v)+9)/10-1]
}
func q95(v []int) int {
	if len(v) == 0 {
		return 0
	}
	return v[(19*len(v)+19)/20-1]
}
func last(v []int) int {
	if len(v) == 0 {
		return 0
	}
	return v[len(v)-1]
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func BenchmarkPhase6BRecurringDependencyScale(b *testing.B) {
	for _, targets := range []int{10, 50, 250, 1000} {
		s := phase6BPolicyScenario(targets, 20261216)
		for _, algorithm := range phase6BAlgorithms {
			b.Run(fmt.Sprintf("%d_targets/%s", targets, strings.ReplaceAll(string(algorithm), "-", "_")), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := Schedule(s, algorithm); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
