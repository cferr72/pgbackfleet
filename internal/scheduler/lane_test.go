package scheduler

import (
	"testing"
	"time"
)

func TestLanePlannerRespectsSharedResourceAndValidator(t *testing.T) {
	s := fixture()
	p, e := scheduleLanes(s, EDF)
	if e != nil {
		t.Fatal(e)
	}
	if v := Validate(s, p); len(v) != 0 {
		t.Fatalf("lane plan invalid: %+v decisions=%+v", v, p.Decisions)
	}
	if p.Decisions[0].Start.Equal(p.Decisions[1].Start) {
		t.Fatalf("shared one-token resource overlapped: %+v", p.Decisions)
	}
}
func TestLaneHeapStableEarliestAvailability(t *testing.T) {
	h := laneHeap{}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h.push(laneEntry{base.Add(time.Hour), 1})
	h.push(laneEntry{base, 2})
	h.push(laneEntry{base, 1})
	if a, b := h.pop(), h.pop(); a.index != 1 || b.index != 2 {
		t.Fatalf("unstable heap order: %+v %+v", a, b)
	}
}
