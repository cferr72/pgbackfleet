package scheduler

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// countingContext counts cancellation checks. The planner makes one for each
// step of a search, so the count measures its work without a clock.
type countingContext struct {
	context.Context
	checks int
}

func (c *countingContext) Err() error {
	c.checks++
	return nil
}

// saturatedScenario has recurring jobs that all need one single-slot resource,
// as targets that share a storage system do.
func saturatedScenario(targets int) Scenario {
	const occurrences = 4
	slot := 10 * time.Minute
	interval := time.Duration(targets) * slot * 5 / 4
	s := Scenario{Name: "saturated", GeneratedAt: testBase, Horizon: interval * (occurrences + 1), Resources: []Resource{{ID: "san", Kind: "storage", Capacity: 1}}}
	for target := 0; target < targets; target++ {
		for occurrence := 1; occurrence <= occurrences; occurrence++ {
			job := Job{ID: fmt.Sprintf("t%04d/%d", target, occurrence), ObligationID: fmt.Sprintf("t%04d", target), Occurrence: occurrence, MaxCompletionInterval: interval,
				ClusterID: fmt.Sprintf("t%04d", target), Type: Full, Required: true, Release: testBase, Deadline: testBase.Add(interval * time.Duration(occurrence)),
				Duration: slot, Requirements: []Requirement{{ResourceID: "san", Units: 1}}}
			if occurrence > 1 {
				job.Dependencies = []string{fmt.Sprintf("t%04d/%d", target, occurrence-1)}
			}
			s.Jobs = append(s.Jobs, job)
		}
	}
	return s
}

func TestPlanningWorkGrowsWithJobsNotTheirSquareOnASaturatedResource(t *testing.T) {
	for _, algorithm := range []Algorithm{FIFO, EDF, CadenceEDF, BufferedCadenceEDF, DependencyBackward, FlexibleTarget, LocalRepair, LeastSlack, Weighted} {
		work := func(targets int) int {
			ctx := &countingContext{Context: context.Background()}
			if _, err := ScheduleContext(ctx, saturatedScenario(targets), algorithm); err != nil {
				t.Fatal(err)
			}
			return ctx.checks
		}
		small, large := work(50), work(200)
		t.Logf("%s: %d checks at 200 jobs, %d at 800", algorithm, small, large)
		// Four times the jobs: about 4 when linear, 16 when quadratic.
		if large > 7*small {
			t.Errorf("%s: work grew %.1f times for 4 times the jobs", algorithm, float64(large)/float64(small))
		}
	}
}
