package scheduler

import (
	"context"
	"sort"
	"strings"
	"time"
)

// laneHeap is the high-volume, no-window/no-dependency fast path. Each heap
// entry is one concurrency token with its next free instant. It uses the same
// priority order and job model as Schedule; its output is still independently
// checked by Validate. Complex windows, dependencies and external reservations
// use the interval calendar planner.
type laneEntry struct {
	free  time.Time
	index int
}
type laneHeap []laneEntry

func (h *laneHeap) pop() laneEntry {
	x := (*h)[0]
	last := (*h)[len(*h)-1]
	*h = (*h)[:len(*h)-1]
	if len(*h) > 0 {
		(*h)[0] = last
		for i := 0; ; {
			l := 2*i + 1
			if l >= len(*h) {
				break
			}
			r := l + 1
			k := l
			if r < len(*h) && laneBefore((*h)[r], (*h)[l]) {
				k = r
			}
			if !laneBefore((*h)[k], (*h)[i]) {
				break
			}
			(*h)[i], (*h)[k] = (*h)[k], (*h)[i]
			i = k
		}
	}
	return x
}
func (h *laneHeap) push(x laneEntry) {
	*h = append(*h, x)
	for i := len(*h) - 1; i > 0; {
		p := (i - 1) / 2
		if !laneBefore((*h)[i], (*h)[p]) {
			break
		}
		(*h)[i], (*h)[p] = (*h)[p], (*h)[i]
		i = p
	}
}
func laneBefore(a, b laneEntry) bool {
	if !a.free.Equal(b.free) {
		return a.free.Before(b.free)
	}
	return a.index < b.index
}
func canUseLanePlanner(s Scenario, a Algorithm) bool {
	if len(s.Jobs) < 2000 || a == Cron || a == StaggeredCron {
		return false
	}
	for _, j := range s.Jobs {
		if len(j.Dependencies) > 0 || len(j.Windows) > 0 || len(j.Blackouts) > 0 || !j.Deadline.After(s.GeneratedAt) || j.MaxCompletionInterval > 0 || j.ReservedDuration > 0 || j.CompletionSafetyMargin > 0 {
			return false
		}
	}
	return true
}
func scheduleLanes(s Scenario, a Algorithm) (Plan, error) {
	return scheduleLanesContext(context.Background(), s, a)
}

func scheduleLanesContext(ctx context.Context, s Scenario, a Algorithm) (Plan, error) {
	heaps := map[string]laneHeap{}
	for _, r := range s.Resources {
		h := make(laneHeap, r.Capacity)
		for i := range h {
			h[i] = laneEntry{free: s.GeneratedAt, index: i}
		}
		heaps[r.ID] = h
	}
	reservations := append([]Reservation(nil), s.Reservations...)
	sort.Slice(reservations, func(i, j int) bool {
		if reservations[i].Start.Equal(reservations[j].Start) {
			return reservations[i].ID < reservations[j].ID
		}
		return reservations[i].Start.Before(reservations[j].Start)
	})
	for _, r := range reservations {
		for _, q := range r.Requirements {
			h := heaps[q.ResourceID]
			for n := 0; n < q.Units; n++ {
				x := h.pop()
				if x.free.Before(r.Start) {
					x.free = r.End
				}
				h.push(x)
			}
			heaps[q.ResourceID] = h
		}
	}
	jobs := orderedJobs(s.Jobs, a)
	decisions := map[string]Decision{}
	end := horizonEnd(s)
	for i, j := range jobs {
		if i%32 == 0 {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
		}
		reserved := reservationDuration(j)
		d := Decision{JobID: j.ID, ObligationID: j.ObligationID, Occurrence: j.Occurrence, AssumesPreviousSuccess: j.AssumesPreviousSuccess, OriginalStart: j.OriginalStart.UTC(), Release: j.Release.UTC(), Deadline: j.Deadline.UTC(), EstimatedDuration: j.Duration, ReservedDuration: reserved, CompletionSafetyMargin: j.CompletionSafetyMargin, HistoricalConfidence: j.HistoricalConfidence, EstimateMethod: j.EstimateMethod, EstimateEvidence: j.EstimateEvidence, EstimateQuality: j.EstimateQuality, Status: "UNSCHEDULED", Reasons: []string{}}
		start := j.Release.UTC()
		if start.Before(s.GeneratedAt) {
			start = s.GeneratedAt
		}
		selected := map[string][]laneEntry{}
		blocked := map[string]bool{}
		for _, q := range j.Requirements {
			h := heaps[q.ResourceID]
			for n := 0; n < q.Units; n++ {
				x := h.pop()
				selected[q.ResourceID] = append(selected[q.ResourceID], x)
				if x.free.After(j.Release.UTC()) {
					blocked[q.ResourceID] = true
				}
				if x.free.After(start) {
					start = x.free
				}
			}
			heaps[q.ResourceID] = h
		}
		finish := start.Add(reserved)
		placementDeadline := j.Deadline
		if !placementDeadline.After(s.GeneratedAt) {
			placementDeadline = end
		}
		if !finish.After(placementDeadline) && !finish.After(end) {
			for id, xs := range selected {
				h := heaps[id]
				for _, x := range xs {
					x.free = finish
					h.push(x)
				}
				heaps[id] = h
			}
			d.Scheduled = true
			d.Start = start
			d.Finish = finish
			d.Slack = j.Deadline.Sub(finish)
			d.Status = "SCHEDULED"
			d.Reasons = append(d.Reasons, "earliest available concurrency tokens across all required resources")
			if finish.After(j.Deadline) {
				d.Status = "OVERDUE"
				d.Reasons = append(d.Reasons, "safe catch-up placement; original missed deadline retained")
			}
			if ids := sortedIDs(blocked); len(ids) > 0 {
				d.Reasons = append(d.Reasons, "resource capacity delayed placement: "+strings.Join(ids, ", "))
			}
		} else {
			for id, xs := range selected {
				h := heaps[id]
				for _, x := range xs {
					h.push(x)
				}
				heaps[id] = h
			}
			d.Status = "HEURISTIC_UNSCHEDULED"
			d.Reasons = append(d.Reasons, "no token-lane placement before deadline or horizon")
			if ids := sortedIDs(blocked); len(ids) > 0 {
				d.Reasons = append(d.Reasons, "blocking resource capacities: "+strings.Join(ids, ", "))
			}
			if !j.Deadline.After(s.GeneratedAt) {
				d.Status = "OVERDUE_UNSCHEDULED"
			}
			if j.Deadline.After(s.GeneratedAt) && j.Release.Add(j.Duration).After(j.Deadline) && reserved == j.Duration {
				d.Status = "INFEASIBLE"
				d.Reasons = append(d.Reasons, "proven: earliest possible start plus minimum expected execution duration exceeds deadline")
			} else if j.Deadline.After(s.GeneratedAt) && reserved > j.Deadline.Sub(maxTime(j.Release, s.GeneratedAt)) {
				d.Reasons = append(d.Reasons, "reserved completion exceeds deadline because of the configured safety margin; mathematical infeasibility is unproven")
			}
			if !j.Required {
				d.Status = "OPTIONAL_UNSCHEDULED"
			}
		}
		decisions[j.ID] = d
	}
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	p := Plan{Algorithm: a, GeneratedAt: s.GeneratedAt, HorizonEnd: end}
	for _, j := range s.Jobs {
		p.Decisions = append(p.Decisions, decisions[j.ID])
	}
	sort.Slice(p.Decisions, func(i, j int) bool { return p.Decisions[i].JobID < p.Decisions[j].JobID })
	p.Validation = Validate(s, p)
	return p, nil
}
