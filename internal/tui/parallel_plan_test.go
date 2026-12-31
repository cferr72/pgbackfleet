package tui

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"pgbackfleet/internal/scheduler"
)

func TestRunParallelOverlapsCallsAndStopsOnTheFirstError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Each call waits for the other one, so calls in sequence would time out.
	var both sync.WaitGroup
	both.Add(2)
	err := runParallel(ctx, 2, 2, func(ctx context.Context, _ int) error {
		both.Done()
		met := make(chan struct{})
		go func() { both.Wait(); close(met) }()
		select {
		case <-met:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil {
		t.Fatalf("calls did not overlap: %v", err)
	}

	failure := errors.New("failure")
	calls := 0
	err = runParallel(ctx, 5, 1, func(_ context.Context, i int) error {
		calls++
		if i == 1 {
			return failure
		}
		return nil
	})
	if !errors.Is(err, failure) || calls != 2 {
		t.Fatalf("error %v after %d calls, want %v after 2", err, calls, failure)
	}

	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := runParallel(stopped, 3, 2, func(context.Context, int) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run returned %v", err)
	}
}

func TestParallelStrategiesMatchSeparateCalculations(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Calculate(context.Background(), d, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := []scheduler.Algorithm{scheduler.Cron, scheduler.StaggeredCron, scheduler.FIFO, scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair, scheduler.LeastSlack, scheduler.Weighted}
	if len(snap.Results) != len(want) {
		t.Fatalf("%d strategies, want %d", len(snap.Results), len(want))
	}
	for i, algorithm := range want {
		result := snap.Results[i]
		if result.Algorithm != algorithm {
			t.Fatalf("strategy %d is %s, want %s", i, result.Algorithm, algorithm)
		}
		plan, err := scheduler.Schedule(snap.Scenario, algorithm)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(plan, result.Plan) {
			t.Fatalf("%s: the plan differs from a separate calculation", algorithm)
		}
		if result.Simulated != (algorithm == scheduler.EDF) {
			t.Fatalf("%s: simulated = %v", algorithm, result.Simulated)
		}
	}
}
