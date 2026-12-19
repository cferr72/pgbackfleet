package scheduler

import (
	"testing"
	"time"
)

// exactPolicyOracle enumerates start times on a fixed grid. It is deliberately
// test-only and independent of the production placement engine; it is suitable
// only for tiny scenarios. The shared validator scores complete candidates.
func exactPolicyOracle(s Scenario, quantum time.Duration) (int, Plan) {
	best := int(^uint(0) >> 1)
	var bestPlan Plan
	candidate := Plan{GeneratedAt: s.GeneratedAt, HorizonEnd: horizonEnd(s)}
	var search func(int)
	search = func(index int) {
		if index == len(s.Jobs) {
			findings := Validate(s, candidate)
			violations := 0
			for _, finding := range findings {
				if finding.Code == "projected_policy_interval" {
					violations++
				} else {
					return
				}
			}
			if violations < best {
				best = violations
				bestPlan = Plan{GeneratedAt: candidate.GeneratedAt, HorizonEnd: candidate.HorizonEnd, Decisions: append([]Decision(nil), candidate.Decisions...)}
			}
			return
		}
		job := s.Jobs[index]
		depFinish := job.Release
		for _, dependency := range job.Dependencies {
			found := false
			for _, decision := range candidate.Decisions {
				if decision.JobID == dependency {
					depFinish = maxTime(depFinish, decision.Finish)
					found = true
					break
				}
			}
			if !found {
				return
			}
		}
		latestStart := job.Deadline.Add(-job.Duration)
		for start := depFinish; !start.After(latestStart); start = start.Add(quantum) {
			candidate.Decisions = append(candidate.Decisions, Decision{JobID: job.ID, Scheduled: true, Start: start, Finish: start.Add(job.Duration), Status: "SCHEDULED"})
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
	t.Logf("30-minute exact oracle: minimum projected policy findings=%d; EDF findings=%d", optimal, countCode(Validate(s, baseline), "projected_policy_interval"))
	if optimal != 0 {
		t.Fatalf("exact oracle minimum projected interval findings=%d, want 0", optimal)
	}
	if got := countCode(Validate(s, plan), "projected_policy_interval"); got != optimal {
		t.Fatalf("oracle plan findings=%d, score=%d", got, optimal)
	}
}
