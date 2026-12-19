package scheduler

import (
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

func BenchmarkPhase6ASyntheticSchedulerScale(b *testing.B) {
	cases := []struct {
		name, scenario string
		targets        int
	}{
		{name: "10_targets", scenario: "medium", targets: 10},
		{name: "50_targets", scenario: "medium", targets: 50},
		{name: "250_targets", scenario: "enterprise", targets: 250},
		{name: "1000_targets", scenario: "stress", targets: 1000},
	}
	for _, test := range cases {
		scenario, err := SyntheticScenario(test.scenario, 20261216, 7*24*time.Hour)
		if err != nil {
			b.Fatal(err)
		}
		if test.targets < 50 {
			keep := map[string]bool{}
			for cluster := 0; cluster < test.targets; cluster++ {
				keep[fmt.Sprintf("cluster-%04d", cluster)] = true
			}
			jobs := scenario.Jobs[:0]
			for _, job := range scenario.Jobs {
				if keep[job.ClusterID] {
					jobs = append(jobs, job)
				}
			}
			scenario.Jobs = jobs
		}
		for _, algorithm := range []Algorithm{EDF, CadenceEDF} {
			b.Run(fmt.Sprintf("%s/%s", test.name, strings.ReplaceAll(string(algorithm), "-", "_")), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := Schedule(scenario, algorithm); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestPhase6ADeterministicPolicySeedCampaign(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_PHASE6A_BENCHMARK") != "1" {
		t.Skip("set PG_BACKFLEET_PHASE6A_BENCHMARK=1 to run the 30-seed scale campaign")
	}
	if testing.Short() {
		t.Skip("deterministic 30-seed policy workload campaign")
	}
	uncertainties := []int{10, 25, 50}
	for _, targets := range []int{10, 50, 250} {
		type metrics struct {
			violations, actualViolations, nominalCapacity, actualCapacity, deadlines, unscheduled, churn []int
			provenInfeasible, heuristicUnresolved                                                        []int
			uncovered, maxAge, actualUncovered, actualMaxAge                                             []int64
			runtime                                                                                      time.Duration
		}
		results := make([][]metrics, len(uncertainties))
		for i := range results {
			results[i] = make([]metrics, 2)
		}
		for seed := int64(0); seed < 30; seed++ {
			scenario := phase6APolicyScenario(targets, seed)
			plans := make([]Plan, 2)
			baselineStart := time.Now()
			var err error
			plans[0], err = Schedule(scenario, EDF)
			if err != nil {
				t.Fatalf("edf targets=%d seed=%d: %v", targets, seed, err)
			}
			baselineRuntime := time.Since(baselineStart)
			cadenceStart := time.Now()
			plans[1], err = Schedule(scenario, CadenceEDF)
			cadenceRuntime := time.Since(cadenceStart)
			if err != nil {
				t.Fatalf("cadence-edf targets=%d seed=%d: %v", targets, seed, err)
			}
			for algorithmIndex, plan := range plans {
				nominalFindings := Validate(scenario, plan)
				policyCount := countCode(nominalFindings, "projected_policy_interval")
				capacityCount := countCode(nominalFindings, "resource_capacity") + countCode(nominalFindings, "external_reservation_conflict")
				if capacityCount != 0 || countCode(nominalFindings, "dependency_violation") != 0 {
					t.Fatalf("nominal hard-constraint violation targets=%d seed=%d strategy=%s: %+v", targets, seed, plan.Algorithm, nominalFindings)
				}
				gap, age := phase6APolicyGaps(scenario, plan)
				unscheduledCount := Measure(scenario, plan, nil).Unscheduled
				provenCount, unresolvedCount := 0, 0
				for _, decision := range plan.Decisions {
					switch decision.Status {
					case "INFEASIBLE":
						provenCount++
					case "HEURISTIC_UNSCHEDULED":
						unresolvedCount++
					}
				}
				churnCount := phase6AChurn(plans[0], plan)
				planningTime := baselineRuntime
				if algorithmIndex == 1 {
					planningTime = cadenceRuntime
				}
				for uncertaintyIndex, uncertainty := range uncertainties {
					actual := phase6AUncertainPlan(scenario, plan, seed+int64(targets*1000), uncertainty)
					findings := Validate(scenario, actual)
					actualGap, actualAge := phase6APolicyGaps(scenario, actual)
					aggregate := &results[uncertaintyIndex][algorithmIndex]
					aggregate.violations = append(aggregate.violations, policyCount)
					aggregate.actualViolations = append(aggregate.actualViolations, countCode(findings, "projected_policy_interval"))
					aggregate.nominalCapacity = append(aggregate.nominalCapacity, capacityCount)
					aggregate.actualCapacity = append(aggregate.actualCapacity, countCode(findings, "resource_capacity")+countCode(findings, "external_reservation_conflict"))
					aggregate.deadlines = append(aggregate.deadlines, countCode(findings, "deadline_violation"))
					aggregate.unscheduled = append(aggregate.unscheduled, unscheduledCount)
					aggregate.provenInfeasible = append(aggregate.provenInfeasible, provenCount)
					aggregate.heuristicUnresolved = append(aggregate.heuristicUnresolved, unresolvedCount)
					aggregate.churn = append(aggregate.churn, churnCount)
					aggregate.uncovered = append(aggregate.uncovered, int64(gap/time.Second))
					aggregate.maxAge = append(aggregate.maxAge, int64(age/time.Second))
					aggregate.actualUncovered = append(aggregate.actualUncovered, int64(actualGap/time.Second))
					aggregate.actualMaxAge = append(aggregate.actualMaxAge, int64(actualAge/time.Second))
					aggregate.runtime = planningTime
				}
			}
		}
		for uncertaintyIndex, uncertainty := range uncertainties {
			for algorithmIndex, algorithm := range []Algorithm{EDF, CadenceEDF} {
				m := results[uncertaintyIndex][algorithmIndex]
				t.Logf("matrix targets=%d seeds=30 uncertainty=±%d%% strategy=%s p50_nominal_policy_findings=%d p90_nominal_uncovered_seconds=%d p90_nominal_max_age_seconds=%d p50_realized_policy_findings=%d p50_nominal_capacity=%d p50_realized_capacity=%d p50_realized_deadline=%d p50_unscheduled=%d p50_proven_infeasible=%d p50_heuristic_unresolved=%d p50_churn=%d mean_runtime_ms=%.3f",
					targets, uncertainty, algorithm, medianInt(m.violations), percentileInt64(m.uncovered, .90), percentileInt64(m.maxAge, .90), medianInt(m.actualViolations), medianInt(m.nominalCapacity), medianInt(m.actualCapacity), medianInt(m.deadlines), medianInt(m.unscheduled), medianInt(m.provenInfeasible), medianInt(m.heuristicUnresolved), medianInt(m.churn), float64(m.runtime.Microseconds())/30_000)
			}
		}
	}
}

func phase6APolicyScenario(targets int, seed int64) Scenario {
	base := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	horizon := 72 * time.Hour
	fleetCapacity := maxInt(8, targets/5)
	s := Scenario{Name: fmt.Sprintf("phase6a-policy-%d", targets), GeneratedAt: base, Horizon: horizon, Seed: seed,
		Resources: []Resource{{ID: "fleet", Kind: "fleet", Capacity: fleetCapacity}}}
	rng := rand.New(rand.NewSource(seed + int64(targets)*7919))
	for target := 0; target < targets; target++ {
		host, repo := fmt.Sprintf("host-%04d", target), fmt.Sprintf("repo-%04d", target)
		s.Resources = append(s.Resources, Resource{ID: host, Kind: "execution_host", Capacity: 1}, Resource{ID: repo, Kind: "repository", Capacity: 1})
		previous := base.Add(-time.Duration(1+rng.Intn(23*60+59)) * time.Minute)
		interval := 24 * time.Hour
		for occurrence := 1; ; occurrence++ {
			deadline := previous.Add(interval)
			if deadline.After(base.Add(horizon)) {
				break
			}
			id := fmt.Sprintf("target-%04d/daily/%02d", target, occurrence)
			job := Job{ID: id, ObligationID: fmt.Sprintf("target-%04d/daily", target), Occurrence: occurrence,
				PreviousCompletionAt: previous, MaxCompletionInterval: interval, ClusterID: fmt.Sprintf("cluster-%04d", target),
				ExecutionHostID: host, Stanza: "main", RepositoryID: repo, Type: Incremental, Required: true,
				Release: base, Deadline: deadline, Duration: time.Duration(15+rng.Intn(31)) * time.Minute,
				Requirements: []Requirement{{"fleet", 1}, {host, 1}, {repo, 1}}}
			if occurrence > 1 {
				job.PreviousCompletionAt = time.Time{}
				job.Dependencies = []string{fmt.Sprintf("target-%04d/daily/%02d", target, occurrence-1)}
			}
			s.Jobs = append(s.Jobs, job)
			previous = deadline
		}
	}
	return s
}

func phase6AUncertainPlan(s Scenario, plan Plan, seed int64, uncertainty int) Plan {
	rng := rand.New(rand.NewSource(seed))
	jobs := map[string]Job{}
	for _, job := range s.Jobs {
		jobs[job.ID] = job
	}
	decisions := map[string]Decision{}
	for _, decision := range plan.Decisions {
		decisions[decision.JobID] = decision
	}
	finishes := map[string]time.Time{}
	actual := Plan{Algorithm: plan.Algorithm, GeneratedAt: plan.GeneratedAt, HorizonEnd: plan.HorizonEnd}
	for _, job := range s.Jobs {
		decision := decisions[job.ID]
		if !decision.Scheduled {
			actual.Decisions = append(actual.Decisions, decision)
			continue
		}
		for _, dependency := range job.Dependencies {
			if finishes[dependency].After(decision.Start) {
				decision.Start = finishes[dependency]
			}
		}
		factor := 1 + (rng.Float64()*2-1)*float64(uncertainty)/100
		decision.Finish = decision.Start.Add(time.Duration(float64(job.Duration) * factor))
		finishes[job.ID] = decision.Finish
		actual.Decisions = append(actual.Decisions, decision)
	}
	return actual
}

func phase6APolicyGaps(s Scenario, plan Plan) (time.Duration, time.Duration) {
	byObligation := map[string][]Job{}
	for _, job := range s.Jobs {
		byObligation[job.ObligationID] = append(byObligation[job.ObligationID], job)
	}
	finishes := map[string]time.Time{}
	for _, decision := range plan.Decisions {
		if decision.Scheduled {
			finishes[decision.JobID] = decision.Finish
		}
	}
	var totalUncovered, maximumAge time.Duration
	for _, occurrences := range byObligation {
		sort.Slice(occurrences, func(i, j int) bool { return occurrences[i].Occurrence < occurrences[j].Occurrence })
		anchor := occurrences[0].PreviousCompletionAt
		for _, job := range occurrences {
			finish := finishes[job.ID]
			if finish.IsZero() {
				continue
			}
			if gap := finish.Sub(anchor); gap > job.MaxCompletionInterval {
				totalUncovered += gap - job.MaxCompletionInterval
			}
			if finish.Sub(anchor) > maximumAge {
				maximumAge = finish.Sub(anchor)
			}
			anchor = finish
		}
		if last := occurrences[len(occurrences)-1]; !anchor.IsZero() {
			gap := horizonEnd(s).Sub(anchor)
			if gap > last.MaxCompletionInterval {
				totalUncovered += gap - last.MaxCompletionInterval
			}
			if gap > maximumAge {
				maximumAge = gap
			}
		}
	}
	return totalUncovered, maximumAge
}

func phase6AChurn(baseline, plan Plan) int {
	starts := map[string]time.Time{}
	for _, decision := range baseline.Decisions {
		starts[decision.JobID] = decision.Start
	}
	churn := 0
	for _, decision := range plan.Decisions {
		if !decision.Start.Equal(starts[decision.JobID]) {
			churn++
		}
	}
	return churn
}

func medianInt(values []int) int {
	sort.Ints(values)
	return values[len(values)/2]
}

func percentileInt64(values []int64, percentile float64) int64 {
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	index := int(float64(len(values)-1) * percentile)
	return values[index]
}
