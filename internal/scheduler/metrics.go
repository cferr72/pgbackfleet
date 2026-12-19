package scheduler

import (
	"math"
	"sort"
	"time"
)

type Metrics struct {
	Required                   int           `json:"required_jobs"`
	Scheduled                  int           `json:"scheduled_jobs"`
	Unscheduled                int           `json:"unscheduled_jobs"`
	DeadlineViolations         int           `json:"deadline_violations"`
	WeightedDeadlineViolations int           `json:"weighted_deadline_violations"`
	MaximumLateness            time.Duration `json:"maximum_lateness_ns"`
	TotalLateness              time.Duration `json:"total_lateness_ns"`
	Completion                 time.Time     `json:"completion,omitempty"`
	PeakConcurrency            int           `json:"peak_concurrency"`
	ResourceViolations         int           `json:"resource_violations"`
	ExternalConflicts          int           `json:"external_conflicts"`
	Utilization                float64       `json:"fleet_utilization"`
	Starvation                 int           `json:"starvation_count"`
	PlanningLatency            time.Duration `json:"planning_latency_ns"`
}

func Measure(s Scenario, p Plan, actual map[string]time.Duration) Metrics {
	m := Metrics{}
	jobs := map[string]Job{}
	for _, j := range s.Jobs {
		jobs[j.ID] = j
		if j.Required {
			m.Required++
		}
	}
	totalBusy := time.Duration(0)
	span := time.Duration(0)
	events := map[int64]int{}
	type resourceEvent struct {
		t        time.Time
		delta    int
		external bool
	}
	resourceEvents := map[string][]resourceEvent{}
	resourceCaps := map[string]int{}
	for _, r := range s.Resources {
		resourceCaps[r.ID] = r.Capacity
	}
	for _, d := range p.Decisions {
		j, ok := jobs[d.JobID]
		if !ok {
			continue
		}
		if !d.Scheduled {
			if j.Required {
				m.Unscheduled++
				m.DeadlineViolations++
				m.WeightedDeadlineViolations += maxInt(1, j.Priority)
			}
			continue
		}
		m.Scheduled++
		dur := d.ReservedDuration
		if dur <= 0 {
			dur = reservationDuration(j)
		}
		if x, ok := actual[j.ID]; ok {
			dur = x
		}
		finish := d.Start.Add(dur)
		totalBusy += dur
		if finish.After(m.Completion) {
			m.Completion = finish
		}
		if !finish.After(j.Deadline) { /* on-time */
		} else {
			late := finish.Sub(j.Deadline)
			m.DeadlineViolations++
			m.WeightedDeadlineViolations += maxInt(1, j.Priority)
			m.TotalLateness += late
			if late > m.MaximumLateness {
				m.MaximumLateness = late
			}
		}
		if d.Start.Sub(j.Release) > 12*time.Hour {
			m.Starvation++
		}
		events[d.Start.UnixNano()]++
		events[finish.UnixNano()]--
		for _, q := range j.Requirements {
			resourceEvents[q.ResourceID] = append(resourceEvents[q.ResourceID], resourceEvent{d.Start, q.Units, false}, resourceEvent{finish, -q.Units, false})
		}
		if x := finish.Sub(s.GeneratedAt); x > span {
			span = x
		}
	}
	active := 0
	for _, t := range sortedInt64Keys(events) {
		active += events[t]
		if active > m.PeakConcurrency {
			m.PeakConcurrency = active
		}
	}
	cap := 0
	for _, r := range s.Resources {
		if r.ID == "fleet" {
			cap = r.Capacity
			break
		}
	}
	if span > 0 && cap > 0 {
		m.Utilization = float64(totalBusy) / float64(span*time.Duration(cap))
	}
	for _, r := range s.Reservations {
		for _, q := range r.Requirements {
			resourceEvents[q.ResourceID] = append(resourceEvents[q.ResourceID], resourceEvent{r.Start, q.Units, true}, resourceEvent{r.End, -q.Units, true})
		}
	}
	for id, es := range resourceEvents {
		sort.Slice(es, func(i, j int) bool {
			if es[i].t.Equal(es[j].t) {
				return es[i].delta < es[j].delta
			}
			return es[i].t.Before(es[j].t)
		})
		active, external := 0, 0
		for _, ev := range es {
			active += ev.delta
			if ev.external {
				external += ev.delta
			}
			if active > resourceCaps[id] {
				m.ResourceViolations++
				if external > 0 {
					m.ExternalConflicts++
				}
			}
		}
	}
	return m
}
func sortedInt64Keys(m map[int64]int) []int64 {
	k := make([]int64, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	sort.Slice(k, func(i, j int) bool { return k[i] < k[j] })
	return k
}

type Aggregate struct {
	Seeds                            int           `json:"seeds"`
	MedianDeadlineViolations         float64       `json:"median_deadline_violations"`
	P90DeadlineViolations            float64       `json:"p90_deadline_violations"`
	WorstDeadlineViolations          int           `json:"worst_deadline_violations"`
	MedianUnscheduled                float64       `json:"median_unscheduled"`
	MedianPlanningLatency            time.Duration `json:"median_planning_latency_ns"`
	P90PlanningLatency               time.Duration `json:"p90_planning_latency_ns"`
	WorstPlanningLatency             time.Duration `json:"worst_planning_latency_ns"`
	MedianResourceViolations         float64       `json:"median_resource_violations"`
	P90ResourceViolations            float64       `json:"p90_resource_violations"`
	WorstResourceViolations          int           `json:"worst_resource_violations"`
	MedianWeightedDeadlineViolations float64       `json:"median_weighted_deadline_violations"`
	MedianMaximumLateness            time.Duration `json:"median_maximum_lateness_ns"`
	WorstMaximumLateness             time.Duration `json:"worst_maximum_lateness_ns"`
	MedianFleetUtilization           float64       `json:"median_fleet_utilization"`
	P90FleetUtilization              float64       `json:"p90_fleet_utilization"`
	MaximumStarvation                int           `json:"maximum_starvation"`
}

func Summarize(ms []Metrics) Aggregate {
	a := Aggregate{Seeds: len(ms)}
	if len(ms) == 0 {
		return a
	}
	d, u, l, rv, wv, util, late := []float64{}, []float64{}, []int64{}, []float64{}, []float64{}, []float64{}, []int64{}
	for _, m := range ms {
		d = append(d, float64(m.DeadlineViolations))
		u = append(u, float64(m.Unscheduled))
		l = append(l, int64(m.PlanningLatency))
		rv = append(rv, float64(m.ResourceViolations))
		wv = append(wv, float64(m.WeightedDeadlineViolations))
		util = append(util, m.Utilization)
		late = append(late, int64(m.MaximumLateness))
		if m.DeadlineViolations > a.WorstDeadlineViolations {
			a.WorstDeadlineViolations = m.DeadlineViolations
		}
		if m.PlanningLatency > a.WorstPlanningLatency {
			a.WorstPlanningLatency = m.PlanningLatency
		}
		if m.ResourceViolations > a.WorstResourceViolations {
			a.WorstResourceViolations = m.ResourceViolations
		}
		if m.MaximumLateness > a.WorstMaximumLateness {
			a.WorstMaximumLateness = m.MaximumLateness
		}
		if m.Starvation > a.MaximumStarvation {
			a.MaximumStarvation = m.Starvation
		}
	}
	sort.Float64s(d)
	sort.Float64s(u)
	sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
	sort.Float64s(rv)
	sort.Float64s(wv)
	sort.Float64s(util)
	sort.Slice(late, func(i, j int) bool { return late[i] < late[j] })
	a.MedianDeadlineViolations = quantileFloat(d, .5)
	a.P90DeadlineViolations = quantileFloat(d, .9)
	a.MedianUnscheduled = quantileFloat(u, .5)
	a.MedianPlanningLatency = time.Duration(l[(len(l)-1)/2])
	a.P90PlanningLatency = time.Duration(l[int(math.Ceil(.9*float64(len(l)))-1)])
	a.MedianResourceViolations = quantileFloat(rv, .5)
	a.P90ResourceViolations = quantileFloat(rv, .9)
	a.MedianWeightedDeadlineViolations = quantileFloat(wv, .5)
	a.MedianFleetUtilization = quantileFloat(util, .5)
	a.P90FleetUtilization = quantileFloat(util, .9)
	a.MedianMaximumLateness = time.Duration(late[(len(late)-1)/2])
	return a
}
func quantileFloat(x []float64, q float64) float64 {
	if len(x) == 0 {
		return 0
	}
	i := int(math.Ceil(q*float64(len(x))) - 1)
	if i < 0 {
		i = 0
	}
	return x[i]
}
