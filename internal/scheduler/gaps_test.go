package scheduler

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"
)

// walkEarliestStart is the search that earliestStart replaced: it goes from one
// release of capacity to the next.
func walkEarliestStart(t *testing.T, e *engine, j Job, start, deadline time.Time, reserved time.Duration) (time.Time, bool, []string) {
	t.Helper()
	var blockedBy []string
	for !start.Add(reserved).After(deadline) {
		if next, ok := e.nextPolicyInterval(start, reserved, j.Windows, j.Blackouts); !ok {
			break
		} else if next.After(start) {
			start = next
			continue
		}
		if start.Add(reserved).After(e.end) {
			break
		}
		conflict, resource, next, err := e.conflict(start, start.Add(reserved), j.Requirements)
		if err != nil {
			t.Fatal(err)
		}
		if !conflict {
			return start, true, blockedBy
		}
		if !slices.Contains(blockedBy, resource) {
			blockedBy = append(blockedBy, resource)
		}
		if !next.After(start) {
			break
		}
		start = next
	}
	return time.Time{}, false, blockedBy
}

// scanLatestStart tries every minute, which is the grid of the test data.
func scanLatestStart(t *testing.T, e *engine, j Job, earliest, target time.Time, duration time.Duration) (time.Time, bool) {
	t.Helper()
	for at := target; !at.Before(earliest); at = at.Add(-time.Minute) {
		if !withinWindow(at, at.Add(duration), j.Windows) || overlapsBlackout(at, at.Add(duration), j.Blackouts) {
			continue
		}
		conflict, _, _, err := e.conflict(at, at.Add(duration), j.Requirements)
		if err != nil {
			t.Fatal(err)
		}
		if !conflict {
			return at, true
		}
	}
	return time.Time{}, false
}

func TestGapSearchMatchesExhaustiveSearch(t *testing.T) {
	minutes := func(n int) time.Duration { return time.Duration(n) * time.Minute }
	outcomes := map[string]int{}
	for seed := int64(0); seed < 150; seed++ {
		rng := rand.New(rand.NewSource(seed))
		e := &engine{ctx: context.Background(), resources: map[string]Resource{}, calendars: map[string]*calendar{}, end: testBase.Add(minutes(1100))}
		const resources = 4
		for r := 0; r < resources; r++ {
			id := fmt.Sprintf("r%d", r)
			e.resources[id] = Resource{ID: id, Capacity: 1 + rng.Intn(4)}
		}
		type placed struct {
			id         string
			start, end time.Time
			reqs       []Requirement
		}
		requirements := func() []Requirement {
			var reqs []Requirement
			for _, r := range rng.Perm(resources)[:1+rng.Intn(resources)] {
				id := fmt.Sprintf("r%d", r)
				reqs = append(reqs, Requirement{ResourceID: id, Units: 1 + rng.Intn(e.resources[id].Capacity)})
			}
			return reqs
		}
		var active []placed
		for step := 0; step < 120; step++ {
			// Reservations change between searches, also above the capacity.
			if len(active) > 25 && rng.Intn(3) == 0 {
				i := rng.Intn(len(active))
				e.release(active[i].id, active[i].start, active[i].end, active[i].reqs)
				active = slices.Delete(active, i, i+1)
			} else {
				start := testBase.Add(minutes(rng.Intn(1100) - 50))
				p := placed{id: fmt.Sprint(step), start: start, end: start.Add(minutes(1 + rng.Intn(60))), reqs: requirements()}
				e.reserve(p.id, p.start, p.end, p.reqs)
				active = append(active, p)
			}
			job := Job{ID: "job", Requirements: requirements()}
			if rng.Intn(3) == 0 {
				for day := 0; day < 3; day++ {
					start := testBase.Add(minutes(day*360 + rng.Intn(60)))
					job.Windows = append(job.Windows, Window{Start: start, End: start.Add(minutes(60 + rng.Intn(360)))})
				}
			}
			if rng.Intn(3) == 0 {
				for i := 0; i < 2; i++ {
					start := testBase.Add(minutes(rng.Intn(1000)))
					job.Blackouts = append(job.Blackouts, Blackout{Start: start, End: start.Add(minutes(1 + rng.Intn(120)))})
				}
			}
			from := testBase.Add(minutes(rng.Intn(500)))
			to := from.Add(minutes(rng.Intn(700)))
			length := minutes(1 + rng.Intn(90))

			got, gotOK, gotBlocked, err := e.earliestStart(job, from, to, length)
			if err != nil {
				t.Fatal(err)
			}
			want, wantOK, wantBlocked := walkEarliestStart(t, e, job, from, to, length)
			if gotOK != wantOK || !got.Equal(want) || !slices.Equal(gotBlocked, wantBlocked) {
				t.Fatalf("seed=%d step=%d earliest=(%s,%v,%v), want (%s,%v,%v)", seed, step, got, gotOK, gotBlocked, want, wantOK, wantBlocked)
			}
			outcomes[fmt.Sprintf("earliest ok=%v blocked=%v", wantOK, len(wantBlocked) > 0)]++
			got, gotOK, err = e.latestStart(job, from, to, length)
			if err != nil {
				t.Fatal(err)
			}
			want, wantOK = scanLatestStart(t, e, job, from, to, length)
			if gotOK != wantOK || !got.Equal(want) {
				t.Fatalf("seed=%d step=%d latest=(%s,%v), want (%s,%v)", seed, step, got, gotOK, want, wantOK)
			}
			outcomes[fmt.Sprintf("latest ok=%v moved=%v", wantOK, wantOK && !want.Equal(to))]++
		}
	}
	t.Log(outcomes)
	for _, outcome := range []string{"earliest ok=true blocked=true", "earliest ok=false blocked=true", "latest ok=true moved=true", "latest ok=false moved=false"} {
		if outcomes[outcome] < 100 {
			t.Errorf("outcome %q was tested only %d times", outcome, outcomes[outcome])
		}
	}
}

func TestGapSearchHandlesReservationsOutsideTheNanosecondRange(t *testing.T) {
	e := &engine{ctx: context.Background(), resources: map[string]Resource{"r": {ID: "r", Capacity: 1}}, calendars: map[string]*calendar{}, end: testBase.Add(24 * time.Hour)}
	job := Job{ID: "job", Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	e.reserve("forever", testBase.Add(2*time.Hour), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), job.Requirements)
	if got, ok, _, err := e.earliestStart(job, testBase, e.end, time.Hour); err != nil || !ok || !got.Equal(testBase) {
		t.Fatalf("earliest=(%s,%v,%v)", got, ok, err)
	}
	if _, ok, blocked, err := e.earliestStart(job, testBase.Add(90*time.Minute), e.end, time.Hour); err != nil || ok || !slices.Equal(blocked, []string{"r"}) {
		t.Fatalf("start after a reservation without end: ok=%v blocked=%v err=%v", ok, blocked, err)
	}
	if got, ok, err := e.latestStart(job, testBase, e.end, time.Hour); err != nil || !ok || !got.Equal(testBase.Add(time.Hour)) {
		t.Fatalf("latest=(%s,%v,%v)", got, ok, err)
	}
}

func TestGapSearchPropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := &engine{ctx: ctx, resources: map[string]Resource{"r": {ID: "r", Capacity: 1}}, calendars: map[string]*calendar{}, end: testBase.Add(24 * time.Hour)}
	job := Job{ID: "job", Requirements: []Requirement{{ResourceID: "r", Units: 1}}}
	if _, _, _, err := e.earliestStart(job, testBase, e.end, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("earliest returned %v", err)
	}
	if _, _, err := e.latestStart(job, testBase, e.end, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("latest returned %v", err)
	}
}
