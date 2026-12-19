package scheduler

import (
	"context"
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
				Type: Full, QualifyingBackupType: string(Full), EstimateBackupType: Full, PotentialEffectiveType: Full,
				Required: true, Priority: 50 + rng.Intn(51), Release: base, Deadline: deadline,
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

// TestPhase6BNominalAcceptance is a separately selectable, assertion-enabled
// cohort. Its checks intentionally reimplement the hard constraints rather
// than relying on scheduler.Validate, so the missing scale gate can be run
// without repeating uncertainty, margin, or smaller-target campaigns.
func TestPhase6BNominalAcceptance(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_PHASE6B_NOMINAL_ACCEPTANCE") != "1" {
		t.Skip("set PG_BACKFLEET_PHASE6B_NOMINAL_ACCEPTANCE=1 to run the independent nominal acceptance cohort")
	}
	targets := 1000
	if raw := os.Getenv("PG_BACKFLEET_PHASE6B_TARGETS"); raw != "" {
		if _, err := fmt.Sscanf(raw, "%d", &targets); err != nil || targets <= 0 {
			t.Fatalf("invalid target count %q", raw)
		}
	}
	seeds := []int64{20261220, 20261226, 20261232, 20261238, 20261244}
	if raw := os.Getenv("PG_BACKFLEET_PHASE6B_SEED"); raw != "" {
		var requested int64
		if _, err := fmt.Sscanf(raw, "%d", &requested); err != nil {
			t.Fatalf("invalid seed %q", raw)
		}
		seeds = []int64{requested}
	}
	for _, seed := range seeds {
		scenario := phase6BPolicyScenario(targets, seed)
		for _, algorithm := range phase6BAlgorithms {
			plan, err := Schedule(scenario, algorithm)
			if err != nil {
				t.Fatalf("targets=%d seed=%d strategy=%s: %v", targets, seed, algorithm, err)
			}
			if violations := independentNominalHardChecks(scenario, plan); len(violations) != 0 {
				t.Fatalf("independent hard-constraint violations targets=%d seed=%d strategy=%s: %v", targets, seed, algorithm, violations)
			}
			t.Logf("nominal_acceptance targets=%d seed=%d strategy=%s jobs=%d scheduled=%d independent_hard_violations=0", targets, seed, algorithm, len(scenario.Jobs), scheduledCount(plan))
		}
	}
}

func scheduledCount(plan Plan) int {
	count := 0
	for _, decision := range plan.Decisions {
		if decision.Scheduled {
			count++
		}
	}
	return count
}

func independentNominalHardChecks(s Scenario, plan Plan) []string {
	var failures []string
	resources := map[string]Resource{}
	for _, resource := range s.Resources {
		resources[resource.ID] = resource
	}
	jobs := map[string]Job{}
	decisions := map[string]Decision{}
	for _, job := range s.Jobs {
		jobs[job.ID] = job
	}
	for _, decision := range plan.Decisions {
		decisions[decision.JobID] = decision
	}
	for id, decision := range decisions {
		job, ok := jobs[id]
		if !ok || !decision.Scheduled {
			continue
		}
		if decision.Start.Before(job.Release) {
			failures = append(failures, id+":release")
		}
		if decision.Start.Before(s.GeneratedAt) || decision.Finish.After(s.GeneratedAt.Add(s.Horizon)) {
			failures = append(failures, id+":horizon")
		}
		if job.RepositoryID == "" || !hasRepositoryRequirement(job, resources) {
			failures = append(failures, id+":repository-eligibility")
		}
		if job.PotentialEffectiveType != job.Type || job.EstimateBackupType != job.PotentialEffectiveType || job.QualifyingBackupType != string(job.Type) {
			failures = append(failures, id+":effective-backup-type")
		}
		if len(job.Windows) > 0 {
			inWindow := false
			for _, window := range job.Windows {
				if !decision.Start.Before(window.Start) && !decision.Finish.After(window.End) {
					inWindow = true
					break
				}
			}
			if !inWindow {
				failures = append(failures, id+":backup-window")
			}
		}
		for _, blackout := range job.Blackouts {
			if decision.Start.Before(blackout.End) && blackout.Start.Before(decision.Finish) {
				failures = append(failures, id+":blackout")
				break
			}
		}
		for _, dependency := range job.Dependencies {
			parent, exists := decisions[dependency]
			if !exists || !parent.Scheduled || decision.Start.Before(parent.Finish) {
				failures = append(failures, id+":dependency-order")
			}
		}
	}
	for resourceID, resource := range resources {
		type event struct {
			at    time.Time
			units int
		}
		events := []event{}
		for id, decision := range decisions {
			job, ok := jobs[id]
			if !ok || !decision.Scheduled {
				continue
			}
			for _, requirement := range job.Requirements {
				if requirement.ResourceID == resourceID {
					events = append(events, event{decision.Start, requirement.Units}, event{decision.Finish, -requirement.Units})
				}
			}
		}
		for _, reservation := range s.Reservations {
			for _, requirement := range reservation.Requirements {
				if requirement.ResourceID == resourceID {
					events = append(events, event{reservation.Start, requirement.Units}, event{reservation.End, -requirement.Units})
				}
			}
		}
		sort.Slice(events, func(i, j int) bool {
			if events[i].at.Equal(events[j].at) {
				return events[i].units < events[j].units
			}
			return events[i].at.Before(events[j].at)
		})
		used := 0
		for _, item := range events {
			used += item.units
			if used > resource.Capacity {
				failures = append(failures, resourceID+":capacity")
				break
			}
		}
	}
	return failures
}

func hasRepositoryRequirement(job Job, resources map[string]Resource) bool {
	for _, requirement := range job.Requirements {
		resource, ok := resources[requirement.ResourceID]
		if ok && resource.Kind == "repository" && requirement.ResourceID == job.RepositoryID {
			return true
		}
	}
	return false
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

func phase6BHeterogeneousScenario(targets int, seed int64) Scenario {
	s := phase6BPolicyScenario(targets, seed)
	intervals := []time.Duration{12 * time.Hour, 18 * time.Hour, 24 * time.Hour, 36 * time.Hour}
	first := map[int]Job{}
	for _, job := range s.Jobs {
		var target, occurrence int
		if _, err := fmt.Sscanf(job.ID, "target-%04d/full/%02d", &target, &occurrence); err == nil && occurrence == 1 {
			first[target] = job
		}
	}
	jobs := make([]Job, 0, targets*4)
	for target := 0; target < targets; target++ {
		base := first[target]
		interval := intervals[target%len(intervals)]
		anchor := base.PreviousCompletionAt
		for occurrence := 1; ; occurrence++ {
			deadline := anchor.Add(interval * time.Duration(occurrence))
			if deadline.After(s.GeneratedAt.Add(s.Horizon)) {
				break
			}
			job := base
			job.ID = fmt.Sprintf("target-%04d/full/%02d", target, occurrence)
			job.ObligationID = fmt.Sprintf("target-%04d/full", target)
			job.Occurrence = occurrence
			job.PreviousCompletionAt = anchor
			job.MaxCompletionInterval = interval
			job.Deadline = deadline
			job.CatchUp = !deadline.After(s.GeneratedAt)
			job.Duration += time.Duration(target%5) * 15 * time.Minute
			job.Dependencies = nil
			if occurrence > 1 {
				job.PreviousCompletionAt = time.Time{}
				job.Dependencies = []string{fmt.Sprintf("target-%04d/full/%02d", target, occurrence-1)}
			}
			if occurrence == 2 && target > 0 && target%13 == 0 {
				job.Dependencies = append(job.Dependencies, fmt.Sprintf("target-%04d/full/01", target-1))
			}
			jobs = append(jobs, job)
		}
	}
	s.Jobs = jobs
	capacity := 8 + int(seed%17)
	for i := range s.Resources {
		switch s.Resources[i].Kind {
		case "fleet":
			s.Resources[i].Capacity = capacity
		case "execution_host":
			s.Resources[i].Capacity = 2 + int(seed%5)
		case "repository":
			s.Resources[i].Capacity = 2 + int((seed/3)%5)
		}
	}
	return s
}

func TestPhase6BFlexibleTargetCalibration(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_PHASE6B_CALIBRATION") != "1" {
		t.Skip("set PG_BACKFLEET_PHASE6B_CALIBRATION=1 to evaluate target fractions on separate calibration and holdout seeds")
	}
	const targets = 50
	fractions := []int{60, 70, 80, 90, 95, 100}
	for _, cohort := range []struct {
		name  string
		start int64
	}{
		{name: "calibration", start: 20300100},
		{name: "holdout", start: 20310100},
	} {
		type sample struct{ findings, uncovered, maxAge, misses, unscheduled, conflicts, churn int }
		results := map[int][]sample{}
		for seed := cohort.start; seed < cohort.start+24; seed++ {
			scenario := phase6BHeterogeneousScenario(targets, seed)
			baseline, err := Schedule(scenario, EDF)
			if err != nil {
				t.Fatalf("%s seed=%d EDF: %v", cohort.name, seed, err)
			}
			baselineStarts := map[string]time.Time{}
			for _, decision := range baseline.Decisions {
				if decision.Scheduled {
					baselineStarts[decision.JobID] = decision.Start
				}
			}
			actual := phase6BDurations(scenario, seed)
			for _, percent := range fractions {
				plan, err := scheduleContextWithTargetPercent(context.Background(), scenario, FlexibleTarget, percent)
				if err != nil {
					t.Fatalf("%s seed=%d target=%d%%: %v", cohort.name, seed, percent, err)
				}
				static := phase6BStaticPlan(scenario, plan, actual)
				findings := Validate(scenario, static)
				uncovered, age := phase6APolicyGaps(scenario, static)
				churn := 0
				for _, decision := range plan.Decisions {
					if start, ok := baselineStarts[decision.JobID]; ok && (!decision.Scheduled || !decision.Start.Equal(start)) {
						churn++
					}
				}
				results[percent] = append(results[percent], sample{
					findings: countCode(findings, "projected_policy_interval"), uncovered: int(uncovered / time.Second), maxAge: int(age / time.Second),
					misses: countCode(findings, "deadline_violation"), unscheduled: countCode(findings, "missing_required_job"),
					conflicts: countCode(findings, "resource_capacity") + countCode(findings, "external_reservation_conflict"), churn: churn,
				})
			}
		}
		for _, percent := range fractions {
			xs := results[percent]
			metric := func(get func(sample) int) [3]int {
				values := make([]int, len(xs))
				for i, x := range xs {
					values[i] = get(x)
				}
				sort.Ints(values)
				return [3]int{q50(values), q90(values), last(values)}
			}
			findings := metric(func(x sample) int { return x.findings })
			uncovered := metric(func(x sample) int { return x.uncovered })
			maxAge := metric(func(x sample) int { return x.maxAge })
			misses := metric(func(x sample) int { return x.misses })
			unscheduled := metric(func(x sample) int { return x.unscheduled })
			conflicts := metric(func(x sample) int { return x.conflicts })
			churn := metric(func(x sample) int { return x.churn })
			t.Logf("target_calibration cohort=%s seeds=24 targets=%d fraction=%d findings_p50_p90_worst=%v uncovered_seconds_p50_p90_worst=%v max_age_seconds_p50_p90_worst=%v deadline_misses_p50_p90_worst=%v unscheduled_p50_p90_worst=%v resource_conflicts_p50_p90_worst=%v churn_p50_p90_worst=%v", cohort.name, targets, percent, findings, uncovered, maxAge, misses, unscheduled, conflicts, churn)
		}
	}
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
