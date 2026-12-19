package simulation

import (
	"fmt"
	"math/rand"
	"os"
	"sort"
	"testing"
	"time"

	"pgbackfleet/internal/scheduler"
)

func admissionPolicyScenario(targets int, seed int64) scheduler.Scenario {
	base := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	hosts, repos := minInt(maxInt(5, targets/10), 100), minInt(maxInt(3, targets/10), 100)
	s := scheduler.Scenario{Name: fmt.Sprintf("phase6b-admission-%d", targets), GeneratedAt: base, Horizon: 72 * time.Hour, Seed: seed,
		Resources: []scheduler.Resource{{ID: "fleet", Kind: "fleet", Capacity: maxInt(16, targets/4)}}}
	for i := 0; i < hosts; i++ {
		s.Resources = append(s.Resources, scheduler.Resource{ID: fmt.Sprintf("host-%03d", i), Kind: "execution_host", Capacity: 4})
	}
	for i := 0; i < repos; i++ {
		s.Resources = append(s.Resources, scheduler.Resource{ID: fmt.Sprintf("repo-%03d", i), Kind: "repository", Capacity: 4})
	}
	rng := rand.New(rand.NewSource(seed + int64(targets)*104729))
	for target := 0; target < targets; target++ {
		host, repo := fmt.Sprintf("host-%03d", target%hosts), fmt.Sprintf("repo-%03d", target%repos)
		previous := base.Add(-time.Duration(1+rng.Intn(23*60+59)) * time.Minute)
		for occurrence := 1; occurrence <= 3; occurrence++ {
			deadline := previous.Add(24 * time.Hour)
			if deadline.After(base.Add(72 * time.Hour)) {
				break
			}
			id := fmt.Sprintf("target-%04d/daily/%02d", target, occurrence)
			job := scheduler.Job{ID: id, ObligationID: fmt.Sprintf("target-%04d/daily", target), Occurrence: occurrence, PreviousCompletionAt: previous, MaxCompletionInterval: 24 * time.Hour,
				ClusterID: fmt.Sprintf("cluster-%04d", target), ExecutionHostID: host, Stanza: "main", RepositoryID: repo, Type: scheduler.Incremental, Required: true, Priority: 50,
				Release: base, Deadline: deadline, Duration: time.Duration(15+rng.Intn(61)) * time.Minute,
				Requirements: []scheduler.Requirement{{ResourceID: "fleet", Units: 1}, {ResourceID: host, Units: 1}, {ResourceID: repo, Units: 1}}}
			if occurrence > 1 {
				job.PreviousCompletionAt = time.Time{}
				job.Dependencies = []string{fmt.Sprintf("target-%04d/daily/%02d", target, occurrence-1)}
			}
			if target%19 == 0 {
				job.Windows = []scheduler.Window{{Start: base, End: base.Add(36 * time.Hour)}, {Start: base.Add(40 * time.Hour), End: base.Add(72 * time.Hour)}}
			}
			if target%23 == 0 {
				start := base.Add(20 * time.Hour)
				if occurrence > 1 {
					start = base.Add(44 * time.Hour)
				}
				job.Blackouts = []scheduler.Blackout{{Start: start, End: start.Add(90 * time.Minute)}}
			}
			s.Jobs = append(s.Jobs, job)
			previous = deadline
		}
	}
	for repo := 0; repo < repos; repo++ {
		if repo%3 == 0 {
			id := fmt.Sprintf("repo-%03d", repo)
			start := base.Add(10*time.Hour + time.Duration(repo%4)*time.Hour)
			s.Reservations = append(s.Reservations, scheduler.Reservation{ID: fmt.Sprintf("maintenance-%03d", repo), Start: start, End: start.Add(time.Hour), Requirements: []scheduler.Requirement{{ResourceID: id, Units: 1}}})
		}
	}
	return s
}

func admissionPerturbations(s scheduler.Scenario, seed int64) (map[string]time.Duration, map[string]int, []ExternalEvent, []ResourceOutage) {
	rng := rand.New(rand.NewSource(seed*7919 + 37))
	mode := int(seed % 6)
	actual, failures := map[string]time.Duration{}, map[string]int{}
	correlated := map[string]float64{}
	for _, j := range s.Jobs {
		factor := 1.0
		switch mode {
		case 1:
			factor = .9 + rng.Float64()*.2
		case 2:
			factor = .75 + rng.Float64()*.5
		case 3:
			factor = .5 + rng.Float64()
		case 4:
			factor = 1.25
		case 5:
			if _, ok := correlated[j.RepositoryID]; !ok {
				correlated[j.RepositoryID] = 1
				if rng.Intn(100) < 40 {
					correlated[j.RepositoryID] = 1.5
				}
			}
			factor = correlated[j.RepositoryID]
			if rng.Intn(100) < 5 {
				factor *= 2.5
			}
		}
		actual[j.ID] = time.Duration(float64(j.Duration) * factor)
		if rng.Intn(100) < 3 {
			failures[j.ID] = 1
		}
	}
	var external []ExternalEvent
	if seed%4 == 0 {
		external = append(external, ExternalEvent{ID: fmt.Sprintf("unexpected-%d", seed), Arrival: 24 * time.Hour, Duration: 90 * time.Minute, Requirements: []scheduler.Requirement{{ResourceID: "fleet", Units: 1}}})
	}
	var outages []ResourceOutage
	if seed%5 == 0 {
		for _, r := range s.Resources {
			if r.Kind == "repository" {
				outages = append(outages, ResourceOutage{ResourceID: r.ID, Start: s.GeneratedAt.Add(30 * time.Hour), End: s.GeneratedAt.Add(32 * time.Hour)})
				break
			}
		}
	}
	return actual, failures, external, outages
}

func TestPhase6BRuntimeAdmissionCampaign(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_PHASE6B_BENCHMARK") != "1" {
		t.Skip("set PG_BACKFLEET_PHASE6B_BENCHMARK=1 to run 30-seed runtime-admission campaign")
	}
	algorithms := []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair}
	targetSizes := []int{10, 50, 250, 1000}
	if os.Getenv("PG_BACKFLEET_PHASE6B_RUNTIME_1000_ONLY") == "1" {
		targetSizes = []int{1000}
	}
	for _, targets := range targetSizes {
		runtimeAlgorithms := algorithms
		if targets == 1000 {
			runtimeAlgorithms = []scheduler.Algorithm{scheduler.FlexibleTarget}
		}
		type sample struct{ staticConflicts, schedulerConflicts, environmentConflicts, staticPolicy, admissionPolicy, staticMisses, admissionMisses, admissionUnscheduled, churn, replans int }
		all := map[scheduler.Algorithm][]sample{}
		for seed := int64(20261216); seed < 20261246; seed++ {
			s := admissionPolicyScenario(targets, seed)
			if err := s.Validate(); err != nil {
				t.Fatalf("invalid workload: %v", err)
			}
			actual, failures, external, outages := admissionPerturbations(s, seed)
			for _, alg := range runtimeAlgorithms {
				plan, err := scheduler.Schedule(s, alg)
				if err != nil {
					t.Fatalf("schedule %s: %v", alg, err)
				}
				static := admissionStaticPlan(s, plan, actual)
				staticFindings := scheduler.Validate(s, static)
				runtime, err := Dispatch(s, plan, Options{Actual: actual, FailureAttempts: failures, RetryDelay: 15 * time.Minute, External: external, Outages: outages, Adaptive: true, MaxReplans: 1})
				if err != nil {
					t.Fatalf("dispatch %s: %v", alg, err)
				}
				runtimePlan := admissionExecutedPlan(s, plan, runtime)
				runtimeFindings := scheduler.Validate(s, runtimePlan)
				schedulerConflict, environmentConflict := 0, 0
				for _, v := range runtime.Validation {
					switch v.Code {
					case "scheduler_resource_oversubscription":
						schedulerConflict++
					case "external_resource_oversubscription", "infrastructure_capacity_reduction":
						environmentConflict++
					}
				}
				all[alg] = append(all[alg], sample{staticConflicts: countFindings(staticFindings, "resource_capacity") + countFindings(staticFindings, "external_reservation_conflict"), schedulerConflicts: schedulerConflict, environmentConflicts: environmentConflict, staticPolicy: countFindings(staticFindings, "projected_policy_interval"), admissionPolicy: countFindings(runtimeFindings, "projected_policy_interval"), staticMisses: countFindings(staticFindings, "deadline_violation"), admissionMisses: countFindings(runtimeFindings, "deadline_violation"), admissionUnscheduled: runtime.Missed, churn: runtime.Churn, replans: runtime.Replans})
			}
		}
		for _, alg := range runtimeAlgorithms {
			x := all[alg]
			field := func(f func(sample) int) (int, int, int, int) {
				v := make([]int, len(x))
				for i, s := range x {
					v[i] = f(s)
				}
				sort.Ints(v)
				return v[(len(v)-1)/2], v[(9*len(v)+9)/10-1], v[(19*len(v)+19)/20-1], v[len(v)-1]
			}
			sc50, sc90, sc95, scw := field(func(s sample) int { return s.staticConflicts })
			rc50, rc90, rc95, rcw := field(func(s sample) int { return s.schedulerConflicts })
			ec50, ec90, ec95, ecw := field(func(s sample) int { return s.environmentConflicts })
			sp50, sp90, sp95, spw := field(func(s sample) int { return s.staticPolicy })
			ap50, ap90, ap95, apw := field(func(s sample) int { return s.admissionPolicy })
			sm50, sm90, sm95, smw := field(func(s sample) int { return s.staticMisses })
			am50, am90, am95, amw := field(func(s sample) int { return s.admissionMisses })
			um50, um90, um95, umw := field(func(s sample) int { return s.admissionUnscheduled })
			ch50, ch90, ch95, chw := field(func(s sample) int { return s.churn })
			rp50, rp90, rp95, rpw := field(func(s sample) int { return s.replans })
			t.Logf("admission targets=%d seeds=30 strategy=%s static_conflicts_p50_p90_p95_worst=%d/%d/%d/%d admitted_scheduler_conflicts=%d/%d/%d/%d admitted_external_or_outage_conflicts=%d/%d/%d/%d policy_findings_static=%d/%d/%d/%d admitted=%d/%d/%d/%d deadline_misses_static=%d/%d/%d/%d admitted=%d/%d/%d/%d unscheduled_admitted=%d/%d/%d/%d churn=%d/%d/%d/%d replans=%d/%d/%d/%d", targets, alg, sc50, sc90, sc95, scw, rc50, rc90, rc95, rcw, ec50, ec90, ec95, ecw, sp50, sp90, sp95, spw, ap50, ap90, ap95, apw, sm50, sm90, sm95, smw, am50, am90, am95, amw, um50, um90, um95, umw, ch50, ch90, ch95, chw, rp50, rp90, rp95, rpw)
		}
	}
}

func TestPhase6BRollingHorizonReplanning(t *testing.T) {
	var churn, replans []int
	for seed := int64(20261216); seed < 20261246; seed++ {
		s := admissionPolicyScenario(10, seed)
		actual, failures, external, outages := admissionPerturbations(s, seed)
		plan, err := scheduler.Schedule(s, scheduler.FlexibleTarget)
		if err != nil {
			t.Fatalf("schedule seed=%d: %v", seed, err)
		}
		result, err := Dispatch(s, plan, Options{Actual: actual, FailureAttempts: failures, RetryDelay: 15 * time.Minute, External: external, Outages: outages, Adaptive: true, MaxReplans: 12})
		if err != nil {
			t.Fatalf("dispatch seed=%d: %v", seed, err)
		}
		churn = append(churn, result.Churn)
		replans = append(replans, result.Replans)
	}
	sort.Ints(churn)
	sort.Ints(replans)
	if replans[(len(replans)-1)/2] == 0 {
		t.Fatal("rolling-horizon cohort did not replan")
	}
	t.Logf("rolling_replan targets=10 seeds=30 strategy=flexible-target churn_p50_p90_worst=%d/%d/%d replans_p50_p90_worst=%d/%d/%d", churn[(len(churn)-1)/2], churn[(9*len(churn)+9)/10-1], churn[len(churn)-1], replans[(len(replans)-1)/2], replans[(9*len(replans)+9)/10-1], replans[len(replans)-1])
}

func admissionStaticPlan(s scheduler.Scenario, p scheduler.Plan, actual map[string]time.Duration) scheduler.Plan {
	byID := map[string]scheduler.Decision{}
	for _, d := range p.Decisions {
		byID[d.JobID] = d
	}
	finish := map[string]time.Time{}
	out := scheduler.Plan{Algorithm: p.Algorithm, GeneratedAt: p.GeneratedAt, HorizonEnd: p.HorizonEnd}
	for _, j := range s.Jobs {
		d := byID[j.ID]
		if d.Scheduled {
			for _, dep := range j.Dependencies {
				if finish[dep].After(d.Start) {
					d.Start = finish[dep]
				}
			}
			duration := actual[j.ID]
			if duration <= 0 {
				duration = j.Duration
			}
			d.Finish = d.Start.Add(duration)
			finish[j.ID] = d.Finish
		}
		out.Decisions = append(out.Decisions, d)
	}
	return out
}
func admissionExecutedPlan(s scheduler.Scenario, p scheduler.Plan, r Result) scheduler.Plan {
	jobs := map[string]scheduler.Job{}
	for _, j := range s.Jobs {
		jobs[j.ID] = j
	}
	completion := map[string]time.Time{}
	for _, e := range r.Events {
		if e.Kind == "completed" {
			completion[e.JobID] = e.At
		}
	}
	execution := map[string]Execution{}
	for _, e := range r.Executions {
		if finish, ok := completion[e.JobID]; ok && e.Finish.Equal(finish) {
			execution[e.JobID] = e
		}
	}
	out := scheduler.Plan{Algorithm: p.Algorithm, GeneratedAt: p.GeneratedAt, HorizonEnd: p.HorizonEnd}
	for _, old := range p.Decisions {
		d := old
		if x, ok := execution[d.JobID]; ok {
			d.Start = x.Start
			d.Finish = x.Finish
			d.Scheduled = true
		} else {
			d.Scheduled = false
		}
		out.Decisions = append(out.Decisions, d)
	}
	_ = jobs
	return out
}
func countFindings(v []scheduler.Violation, code string) int {
	n := 0
	for _, x := range v {
		if x.Code == code {
			n++
		}
	}
	return n
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
