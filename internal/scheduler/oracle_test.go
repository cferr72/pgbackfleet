package scheduler

import (
	"fmt"
	"sort"
	"testing"
	"time"
)

// exactPolicyOracle is a deliberately small finite-grid search. Feasibility
// and policy scoring below are independently implemented and do not call the
// production validator or placement engine.
func exactPolicyOracle(s Scenario, quantum time.Duration) (int, Plan) {
	best := int(^uint(0) >> 1)
	var bestPlan Plan
	oracleHorizonEnd := s.GeneratedAt.Add(s.Horizon)
	candidate := Plan{GeneratedAt: s.GeneratedAt, HorizonEnd: oracleHorizonEnd}
	jobs := append([]Job(nil), s.Jobs...)
	var search func(int)
	search = func(index int) {
		if index == len(jobs) {
			ok, findings := oracleCheck(s, candidate)
			if ok && findings < best {
				best = findings
				bestPlan = Plan{GeneratedAt: candidate.GeneratedAt, HorizonEnd: candidate.HorizonEnd, Decisions: append([]Decision(nil), candidate.Decisions...)}
			}
			return
		}
		job := jobs[index]
		earliest := maxTime(job.Release, s.GeneratedAt)
		for _, dependency := range job.Dependencies {
			found := false
			for _, decision := range candidate.Decisions {
				if decision.JobID == dependency {
					earliest = maxTime(earliest, decision.Finish)
					found = true
					break
				}
			}
			if !found {
				return
			}
		}
		latestFinish := job.Deadline
		if job.CatchUp && !latestFinish.After(s.GeneratedAt) {
			latestFinish = oracleHorizonEnd
		}
		if latestFinish.After(oracleHorizonEnd) {
			latestFinish = oracleHorizonEnd
		}
		latestStart := latestFinish.Add(-job.Duration)
		for start := earliest; !start.After(latestStart); start = start.Add(quantum) {
			finish := start.Add(job.Duration)
			candidate.Decisions = append(candidate.Decisions, Decision{JobID: job.ID, Scheduled: true, Start: start, Finish: finish, Status: "SCHEDULED"})
			search(index + 1)
			candidate.Decisions = candidate.Decisions[:len(candidate.Decisions)-1]
			if best == 0 {
				return
			}
		}
	}
	search(0)
	return best, bestPlan
}

func oracleCheck(s Scenario, p Plan) (bool, int) {
	decisions := make(map[string]Decision, len(p.Decisions))
	resources := make(map[string]Resource, len(s.Resources))
	for _, d := range p.Decisions {
		decisions[d.JobID] = d
	}
	for _, r := range s.Resources {
		resources[r.ID] = r
	}
	type event struct {
		at    time.Time
		delta int
	}
	uses := map[string][]event{}
	for _, job := range s.Jobs {
		d, ok := decisions[job.ID]
		if !ok || !d.Scheduled || !d.Finish.After(d.Start) || d.Start.Before(job.Release) || d.Start.Before(s.GeneratedAt) || d.Finish.After(s.GeneratedAt.Add(s.Horizon)) {
			return false, 0
		}
		if !job.CatchUp && d.Finish.After(job.Deadline) {
			return false, 0
		}
		if !oracleWithinWindow(d.Start, d.Finish, job.Windows) || oracleOverlapsBlackout(d.Start, d.Finish, job.Blackouts) {
			return false, 0
		}
		for _, dep := range job.Dependencies {
			parent, ok := decisions[dep]
			if !ok || !parent.Scheduled || d.Start.Before(parent.Finish) {
				return false, 0
			}
		}
		for _, q := range job.Requirements {
			uses[q.ResourceID] = append(uses[q.ResourceID], event{d.Start, q.Units}, event{d.Finish, -q.Units})
		}
	}
	for _, reservation := range s.Reservations {
		for _, q := range reservation.Requirements {
			uses[q.ResourceID] = append(uses[q.ResourceID], event{reservation.Start, q.Units}, event{reservation.End, -q.Units})
		}
	}
	for id, events := range uses {
		sort.Slice(events, func(i, j int) bool {
			if events[i].at.Equal(events[j].at) {
				return events[i].delta < events[j].delta
			}
			return events[i].at.Before(events[j].at)
		})
		active := 0
		for _, e := range events {
			active += e.delta
			if active > resources[id].Capacity {
				return false, 0
			}
		}
	}
	chains := map[string][]Job{}
	for _, job := range s.Jobs {
		if job.ObligationID != "" && job.MaxCompletionInterval > 0 {
			chains[job.ObligationID] = append(chains[job.ObligationID], job)
		}
	}
	findings := 0
	for _, chain := range chains {
		sort.Slice(chain, func(i, j int) bool { return chain[i].Occurrence < chain[j].Occurrence })
		anchor := chain[0].PreviousCompletionAt
		for i, job := range chain {
			d := decisions[job.ID]
			if i > 0 {
				anchor = decisions[chain[i-1].ID].Finish
			}
			if !anchor.IsZero() && d.Finish.Sub(anchor) > job.MaxCompletionInterval {
				findings++
			}
		}
		last := chain[len(chain)-1]
		if gap := s.GeneratedAt.Add(s.Horizon).Sub(decisions[last.ID].Finish); gap > last.MaxCompletionInterval {
			findings++
		}
	}
	return true, findings
}

func oracleWithinWindow(start, finish time.Time, windows []Window) bool {
	if len(windows) == 0 {
		return true
	}
	for _, window := range windows {
		if !start.Before(window.Start) && !finish.After(window.End) {
			return true
		}
	}
	return false
}

func oracleOverlapsBlackout(start, finish time.Time, blackouts []Blackout) bool {
	for _, blackout := range blackouts {
		if start.Before(blackout.End) && blackout.Start.Before(finish) {
			return true
		}
	}
	return false
}

func TestExactOracleFindsZeroViolationPlacementMissedByEDF(t *testing.T) {
	s := fixture()
	s.Horizon = 7 * time.Hour
	first := s.Jobs[0]
	first.ID, first.ObligationID, first.Occurrence = "daily/01", "daily", 1
	first.PreviousCompletionAt = testBase.Add(-3 * time.Hour)
	first.MaxCompletionInterval = 4 * time.Hour
	first.Deadline = testBase.Add(time.Hour)
	first.Duration = time.Hour
	second := first
	second.ID, second.Occurrence = "daily/02", 2
	second.PreviousCompletionAt = time.Time{}
	second.Dependencies = []string{first.ID}
	second.Deadline = testBase.Add(5 * time.Hour)
	s.Jobs = []Job{first, second}
	baseline, err := Schedule(s, EDF)
	if err != nil {
		t.Fatal(err)
	}
	if countCode(Validate(s, baseline), "projected_policy_interval") == 0 {
		t.Fatal("EDF unexpectedly found the exact policy-feasible placement")
	}
	optimal, plan := exactPolicyOracle(s, 30*time.Minute)
	t.Logf("30-minute finite-grid oracle: minimum projected policy findings=%d; EDF findings=%d", optimal, countCode(Validate(s, baseline), "projected_policy_interval"))
	if optimal != 0 {
		t.Fatalf("finite-grid oracle minimum projected interval findings=%d, want 0", optimal)
	}
	ok, independentFindings := oracleCheck(s, plan)
	if !ok || independentFindings != optimal {
		t.Fatalf("independent oracle rejected its result: feasible=%v findings=%d", ok, independentFindings)
	}
	if got := countCode(Validate(s, plan), "projected_policy_interval"); got != optimal {
		t.Fatalf("shared validator findings=%d, independent score=%d", got, optimal)
	}
}

func TestExactOracleCrossChecksBottleneckWindowsAndReservations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Scenario)
	}{
		{"shared_bottleneck", func(s *Scenario) { s.Resources[0].Capacity = 1 }},
		{"window_blackout", func(s *Scenario) {
			s.Jobs[0].Windows = []Window{{Start: testBase, End: testBase.Add(4 * time.Hour)}}
			s.Jobs[0].Blackouts = []Blackout{{Start: testBase, End: testBase.Add(time.Hour)}}
		}},
		{"external_reservation", func(s *Scenario) {
			s.Reservations = []Reservation{{ID: "external", Start: testBase, End: testBase.Add(time.Hour), Requirements: []Requirement{{ResourceID: "fleet", Units: 1}}}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture()
			s.Horizon = 6 * time.Hour
			s.Jobs = s.Jobs[:2]
			for i := range s.Jobs {
				s.Jobs[i].Release = testBase
				s.Jobs[i].Deadline = testBase.Add(6 * time.Hour)
				s.Jobs[i].Duration = time.Hour
			}
			if tc.name != "shared_bottleneck" {
				s.Jobs[1].Dependencies = []string{s.Jobs[0].ID}
			}
			tc.mutate(&s)
			best, plan := exactPolicyOracle(s, time.Hour)
			if best == int(^uint(0)>>1) {
				t.Fatal("finite-grid oracle found no feasible placement")
			}
			if ok, findings := oracleCheck(s, plan); !ok || findings != best {
				t.Fatalf("independent feasibility mismatch: %v %d != %d", ok, findings, best)
			}
			if got := Validate(s, plan); len(got) != 0 {
				t.Fatalf("shared validator disagreed with independent oracle: %+v", got)
			}
			if tc.name == "shared_bottleneck" {
				// The jobs have no dependency edge and share the only fleet token.
				// Force an overlap to verify the independent resource sweep rejects it.
				bad := plan
				bad.Decisions = append([]Decision(nil), plan.Decisions...)
				bad.Decisions[1].Start = bad.Decisions[0].Start
				bad.Decisions[1].Finish = bad.Decisions[1].Start.Add(time.Hour)
				if feasible, _ := oracleCheck(s, bad); feasible {
					t.Fatal("independent oracle accepted overlapping jobs on a capacity-one shared resource")
				}
				if got := Validate(s, bad); countCode(got, "resource_capacity") == 0 {
					t.Fatalf("shared validator accepted the same bottleneck violation: %+v", got)
				}
			}
		})
	}
}

func TestExactOracleFindsGlobalSolutionMissedByGreedyLatestPlacement(t *testing.T) {
	s := Scenario{GeneratedAt: testBase, Horizon: 4 * time.Hour, Resources: []Resource{{ID: "shared", Capacity: 1}}}
	flexible := Job{ID: "flexible", ObligationID: "flexible", Occurrence: 1, PreviousCompletionAt: testBase, MaxCompletionInterval: 4 * time.Hour, Type: Incremental, Required: true, Release: testBase, Deadline: testBase.Add(3 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "shared", Units: 1}}}
	windowed := Job{ID: "windowed", ObligationID: "windowed", Occurrence: 1, PreviousCompletionAt: testBase, MaxCompletionInterval: 4 * time.Hour, Type: Incremental, Required: true, Release: testBase, Deadline: testBase.Add(4 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "shared", Units: 1}}, Windows: []Window{{Start: testBase.Add(2 * time.Hour), End: testBase.Add(3 * time.Hour)}}}
	s.Jobs = []Job{flexible, windowed}
	optimal, oraclePlan := exactPolicyOracle(s, time.Hour)
	if optimal != 0 {
		t.Fatalf("finite-grid global solution has %d projected policy findings, want 0", optimal)
	}
	if feasible, findings := oracleCheck(s, oraclePlan); !feasible || findings != 0 {
		t.Fatalf("independent oracle rejected its own global solution: feasible=%v findings=%d", feasible, findings)
	}
	greedy, err := Schedule(s, CadenceEDF)
	if err != nil {
		t.Fatal(err)
	}
	findings := Validate(s, greedy)
	missed := countCode(findings, "missing_required_job")
	t.Logf("finite-grid latest-placement trap: cadence-edf scheduled=%d/%d missing_required=%d; exhaustive optimum findings=%d", scheduledCount(greedy), len(s.Jobs), missed, optimal)
	if missed == 0 {
		t.Fatalf("greedy latest placement unexpectedly scheduled the windowed job: %+v", greedy.Decisions)
	}
}

func TestExactOracleRetainsImpossibleCatchUpFinding(t *testing.T) {
	s := Scenario{GeneratedAt: testBase, Horizon: 24 * time.Hour, Resources: []Resource{{ID: "r", Capacity: 1}}}
	j := Job{ID: "catchup", ObligationID: "daily", Occurrence: 1, PreviousCompletionAt: testBase.Add(-48 * time.Hour), MaxCompletionInterval: 24 * time.Hour, CatchUp: true, Required: true, Release: testBase, Deadline: testBase.Add(-24 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	s.Jobs = []Job{j}
	best, plan := exactPolicyOracle(s, time.Hour)
	if best != 1 {
		t.Fatalf("overdue catch-up should retain one unavoidable policy finding, got %d", best)
	}
	if ok, findings := oracleCheck(s, plan); !ok || findings != best {
		t.Fatalf("independent catch-up result mismatch: feasible=%v findings=%d", ok, findings)
	}
}

func TestPolicyHeuristicOptimalityGapsOnFiniteGrid(t *testing.T) {
	s := Scenario{GeneratedAt: testBase, Horizon: 8 * time.Hour, Resources: []Resource{{ID: "fleet", Capacity: 1}, {ID: "host-a", Capacity: 1}, {ID: "repo-a", Capacity: 1}, {ID: "host-b", Capacity: 1}, {ID: "repo-b", Capacity: 1}}}
	for target := 0; target < 2; target++ {
		previous := testBase
		host, repo := fmt.Sprintf("host-%c", 'a'+target), fmt.Sprintf("repo-%c", 'a'+target)
		for occurrence := 1; occurrence <= 2; occurrence++ {
			id := fmt.Sprintf("target-%d/%d", target, occurrence)
			job := Job{ID: id, ObligationID: fmt.Sprintf("target-%d", target), Occurrence: occurrence, PreviousCompletionAt: previous, MaxCompletionInterval: 4 * time.Hour, Type: Full, Required: true, Release: testBase, Deadline: previous.Add(4 * time.Hour), Duration: time.Hour, Requirements: []Requirement{{ResourceID: "fleet", Units: 1}, {ResourceID: host, Units: 1}, {ResourceID: repo, Units: 1}}}
			if occurrence > 1 {
				job.PreviousCompletionAt = time.Time{}
				job.Dependencies = []string{fmt.Sprintf("target-%d/1", target)}
			}
			s.Jobs = append(s.Jobs, job)
			previous = job.Deadline
		}
	}
	optimal, oraclePlan := exactPolicyOracle(s, 30*time.Minute)
	if optimal != 0 {
		t.Fatalf("finite-grid optimum=%d, want a feasible zero-finding schedule", optimal)
	}
	if ok, score := oracleCheck(s, oraclePlan); !ok || score != optimal {
		t.Fatalf("independent oracle score mismatch feasible=%v score=%d", ok, score)
	}
	for _, algorithm := range []Algorithm{EDF, CadenceEDF, BufferedCadenceEDF, DependencyBackward, FlexibleTarget, LocalRepair} {
		plan, err := Schedule(s, algorithm)
		if err != nil {
			t.Fatal(err)
		}
		hard, score := oracleCheck(s, plan)
		if !hard {
			t.Fatalf("%s violates independent hard constraints", algorithm)
		}
		gap := score - optimal
		if gap < 0 {
			t.Fatalf("%s outperformed exhaustive finite-grid score unexpectedly: gap=%d", algorithm, gap)
		}
		t.Logf("finite-grid heuristic gap strategy=%s findings=%d optimum=%d gap=%d", algorithm, score, optimal, gap)
	}
}
