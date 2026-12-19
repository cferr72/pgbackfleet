// Package simulation models runtime admission without executing external work.
package simulation

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"pgbackfleet/internal/scheduler"
)

type ExternalEvent struct {
	ID                string
	Arrival, Duration time.Duration
	Requirements      []scheduler.Requirement
}
type ResourceOutage struct {
	ResourceID string
	Start, End time.Time
}
type Options struct {
	Actual          map[string]time.Duration
	FailureAttempts map[string]int
	RetryDelay      time.Duration
	External        []ExternalEvent
	Outages         []ResourceOutage
	Adaptive        bool
	MaxReplans      int
}
type Event struct {
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	JobID      string    `json:"job_id"`
	Reason     string    `json:"reason,omitempty"`
	Attempt    int       `json:"attempt,omitempty"`
	External   bool      `json:"external,omitempty"`
	ResourceID string    `json:"resource_id,omitempty"`
}
type Execution struct {
	JobID        string                  `json:"job_id"`
	Start        time.Time               `json:"start"`
	Finish       time.Time               `json:"finish"`
	Attempt      int                     `json:"attempt"`
	External     bool                    `json:"external,omitempty"`
	Requirements []scheduler.Requirement `json:"requirements"`
}
type Result struct {
	Events          []Event       `json:"events"`
	Executions      []Execution   `json:"executions"`
	Replans         int           `json:"replans"`
	PlanningLatency time.Duration `json:"planning_latency_ns"`
	Missed          int           `json:"missed_obligations"`
	Waiting         time.Duration `json:"queue_wait_ns"`
	Churn           int           `json:"schedule_churn"`
	Validation      []Violation   `json:"validation,omitempty"`
}
type Violation struct {
	Code, JobID, ResourceID string
	At                      time.Time
	Message                 string
}
type running struct {
	Execution
	failed bool
}

// Dispatch atomically reserves every required resource and holds the reservation
// until the actual completion/termination timestamp, never the planned finish.
func Dispatch(s scheduler.Scenario, p scheduler.Plan, o Options) (Result, error) {
	return DispatchContext(context.Background(), s, p, o)
}

// DispatchContext is Dispatch with cancellation checks in the event loop.
func DispatchContext(ctx context.Context, s scheduler.Scenario, p scheduler.Plan, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := s.Validate(); err != nil {
		return Result{}, err
	}
	if o.RetryDelay <= 0 {
		o.RetryDelay = time.Minute
	}
	if o.MaxReplans <= 0 {
		o.MaxReplans = 100
	}
	resourceIDs := map[string]bool{}
	for _, r := range s.Resources {
		resourceIDs[r.ID] = true
	}
	for _, x := range o.Outages {
		if x.ResourceID != "*" && !resourceIDs[x.ResourceID] {
			return Result{}, fmt.Errorf("outage references unknown resource %q", x.ResourceID)
		}
		if x.Start.IsZero() || !x.End.After(x.Start) {
			return Result{}, fmt.Errorf("invalid outage interval for %q", x.ResourceID)
		}
	}
	seenExternal := map[string]bool{}
	for _, x := range o.External {
		if x.ID == "" || seenExternal[x.ID] || x.Arrival < 0 || x.Duration <= 0 {
			return Result{}, fmt.Errorf("invalid or duplicate external event %q", x.ID)
		}
		seenExternal[x.ID] = true
	}
	jobs := map[string]scheduler.Job{}
	plans := map[string]scheduler.Decision{}
	for _, j := range s.Jobs {
		jobs[j.ID] = j
	}
	for _, d := range p.Decisions {
		plans[d.JobID] = d
	}
	var out Result
	now := s.GeneratedAt.UTC()
	horizon := now.Add(s.Horizon)
	queued := map[string]bool{}
	done := map[string]bool{}
	attempts := map[string]int{}
	finishes := map[string]time.Time{}
	for _, j := range s.Jobs {
		if d, ok := plans[j.ID]; ok && d.Scheduled {
			queued[j.ID] = true
		}
	}
	for _, d := range p.Decisions {
		if !d.Scheduled {
			if j, ok := jobs[d.JobID]; ok && j.Required {
				out.Missed++
				out.Events = append(out.Events, Event{At: now, Kind: "unscheduled", JobID: j.ID, Reason: d.Status})
			}
		}
	}
	for id, j := range jobs {
		if _, ok := plans[id]; !ok && j.Required {
			out.Missed++
			out.Events = append(out.Events, Event{At: now, Kind: "unscheduled", JobID: id, Reason: "missing planner decision"})
		}
	}
	queueOrder := []string{}
	rebuildOrder := func() {
		queueOrder = queueOrder[:0]
		for id := range queued {
			queueOrder = append(queueOrder, id)
		}
		sort.Slice(queueOrder, func(a, b int) bool {
			ja, jb := jobs[queueOrder[a]], jobs[queueOrder[b]]
			da, oka := plans[ja.ID]
			db, okb := plans[jb.ID]
			ta, tb := da.Start, db.Start
			if ja.Release.After(ta) {
				ta = ja.Release
			}
			if jb.Release.After(tb) {
				tb = jb.Release
			}
			if oka && okb && !ta.Equal(tb) {
				return ta.Before(tb)
			}
			if o.Adaptive && !ja.Deadline.Equal(jb.Deadline) {
				return ja.Deadline.Before(jb.Deadline)
			}
			return queueOrder[a] < queueOrder[b]
		})
	}
	rebuildOrder()
	active := map[string]running{}
	overrunNotified := map[string]bool{}
	shouldReplan := false
	lastReplan := time.Time{}
	usage := map[string]int{}
	externalActive := map[string]running{}
	externalStarted := map[string]bool{}
	for _, r := range s.Reservations {
		if r.End.After(now) && r.Start.Before(horizon) {
			eid := "reservation:" + r.ID
			ex := Execution{JobID: eid, Start: r.Start.UTC(), Finish: r.End.UTC(), Attempt: 1, External: true, Requirements: r.Requirements}
			externalActive[eid] = running{Execution: ex}
			externalStarted[eid] = false
		}
	}
	for _, x := range o.External {
		if x.Duration <= 0 || !now.Add(x.Arrival).Before(horizon) {
			continue
		}
		ex := Execution{JobID: "external:" + x.ID, Start: now.Add(x.Arrival), Finish: now.Add(x.Arrival + x.Duration), Attempt: 1, External: true, Requirements: x.Requirements}
		externalActive[ex.JobID] = running{Execution: ex}
		externalStarted[ex.JobID] = false
	}
	resourceAvail := func(id string, at time.Time) bool {
		for _, x := range o.Outages {
			if (x.ResourceID == id || x.ResourceID == "*") && !at.Before(x.Start) && at.Before(x.End) {
				return false
			}
		}
		return true
	}
	canAcquire := func(req []scheduler.Requirement, at time.Time) bool {
		for _, q := range req {
			cap := 0
			for _, r := range s.Resources {
				if r.ID == q.ResourceID {
					cap = r.Capacity
					break
				}
			}
			if !resourceAvail(q.ResourceID, at) || cap == 0 || usage[q.ResourceID]+q.Units > cap {
				return false
			}
		}
		return true
	}
	acquire := func(req []scheduler.Requirement, delta int) {
		for _, q := range req {
			usage[q.ResourceID] += delta * q.Units
		}
	}
	ready := func(j scheduler.Job) bool {
		if !queued[j.ID] || j.Release.After(now) {
			return false
		}
		for _, dep := range j.Dependencies {
			if !done[dep] {
				return false
			}
		}
		return true
	}
	waitingNotified := map[string]bool{}
	startEligible := func() {
		if !now.Before(horizon) {
			return
		}
		for _, id := range queueOrder {
			if !queued[id] {
				continue
			}
			d, hasPlan := plans[id]
			if hasPlan && !d.Scheduled {
				continue
			}
			if hasPlan && d.Scheduled && d.Start.After(now) {
				break
			}
			j := jobs[id]
			if !ready(j) {
				continue
			}
			if !canAcquire(j.Requirements, now) {
				if !waitingNotified[j.ID] {
					blockers := []string{}
					for _, q := range j.Requirements {
						cap := 0
						for _, res := range s.Resources {
							if res.ID == q.ResourceID {
								cap = res.Capacity
								break
							}
						}
						if !resourceAvail(q.ResourceID, now) || usage[q.ResourceID]+q.Units > cap {
							holder := "resource capacity exhausted"
							for id, run := range active {
								for _, rq := range run.Requirements {
									if rq.ResourceID == q.ResourceID {
										holder = "held by running job " + id + " (estimated completion " + run.Start.Add(jobs[id].Duration).Format(time.RFC3339) + ")"
									}
								}
							}
							blockers = append(blockers, q.ResourceID+": "+holder)
						}
					}
					out.Events = append(out.Events, Event{At: now, Kind: "waiting", JobID: j.ID, Reason: strings.Join(blockers, "; ")})
					waitingNotified[j.ID] = true
				}
				continue
			}
			attempts[j.ID]++
			attempt := attempts[j.ID]
			dur := j.Duration
			if x := o.Actual[j.ID]; x > 0 {
				dur = x
			}
			if dur <= 0 {
				dur = time.Hour
			}
			finish := now.Add(dur)
			acquire(j.Requirements, 1)
			ex := Execution{JobID: j.ID, Start: now, Finish: finish, Attempt: attempt, Requirements: j.Requirements}
			active[j.ID] = running{Execution: ex, failed: attempt <= o.FailureAttempts[j.ID]}
			out.Waiting += now.Sub(j.Release)
			out.Executions = append(out.Executions, ex)
			out.Events = append(out.Events, Event{At: now, Kind: "started", JobID: j.ID, Attempt: attempt})
			delete(queued, j.ID)
		}
	}
	// Initial fixed schedule only, then deterministic event progression.
	for steps := 0; steps < 200000; steps++ {
		if steps%64 == 0 {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
		}
		for id, x := range externalActive {
			if !externalStarted[id] && !x.Start.After(now) && x.Finish.After(now) {
				acquire(x.Requirements, 1)
				externalStarted[id] = true
				out.Executions = append(out.Executions, x.Execution)
				out.Events = append(out.Events, Event{At: now, Kind: "external_started", JobID: id, External: true})
				shouldReplan = true
			}
		}
		for _, x := range o.Outages {
			if now.Equal(x.Start) || now.Equal(x.End) {
				ids := []string{x.ResourceID}
				if x.ResourceID == "*" {
					ids = nil
					for _, res := range s.Resources {
						ids = append(ids, res.ID)
					}
				}
				for _, id := range ids {
					kind := "resource_unavailable"
					reason := "capacity reduced after job admission"
					if now.Equal(x.End) {
						kind = "resource_recovered"
						reason = ""
					}
					out.Events = append(out.Events, Event{At: now, Kind: kind, JobID: id, ResourceID: id, Reason: reason, External: true})
				}
			}
		}
		startEligible()
		if o.Adaptive && shouldReplan && out.Replans < o.MaxReplans && len(queued) > 0 && (lastReplan.IsZero() || now.Sub(lastReplan) >= 5*time.Minute) {
			sub := s
			sub.GeneratedAt = now
			sub.Horizon = horizon.Sub(now)
			sub.Jobs = nil
			for _, j := range s.Jobs {
				if queued[j.ID] {
					if j.Release.Before(now) {
						j.Release = now
					}
					j.Dependencies = nil
					sub.Jobs = append(sub.Jobs, j)
				}
			}
			if len(sub.Jobs) > 0 {
				st := time.Now()
				np, e := scheduler.ScheduleContext(ctx, sub, scheduler.EDF)
				out.PlanningLatency += time.Since(st)
				if e == nil {
					for _, d := range np.Decisions {
						old, hadOld := plans[d.JobID]
						if !d.Scheduled && hadOld && old.Scheduled {
							continue
						}
						if !hadOld || (old.Scheduled && d.Scheduled && !old.Start.Before(now) && !old.Start.Equal(d.Start)) {
							out.Churn++
						}
						plans[d.JobID] = d
					}
					rebuildOrder()
					out.Replans++
					lastReplan = now
					shouldReplan = false
				}
			}
		}
		if len(active) == 0 && len(queued) == 0 && len(externalActive) == 0 {
			break
		}
		next := time.Time{}
		consider := func(t time.Time) {
			if t.After(now) && (next.IsZero() || t.Before(next)) {
				next = t
			}
		}
		for _, r := range active {
			consider(r.Finish)
		}
		for id, r := range externalActive {
			if !externalStarted[id] {
				consider(r.Start)
			}
			if externalStarted[id] {
				consider(r.Finish)
			}
		}
		for _, x := range o.Outages {
			consider(x.Start)
			consider(x.End)
		}
		for _, id := range queueOrder {
			if !queued[id] {
				continue
			}
			d, ok := plans[id]
			if ok && !d.Scheduled {
				continue
			}
			if ok && d.Scheduled {
				if d.Start.After(now) {
					consider(d.Start)
					break
				}
				consider(d.Start)
			}
			j := jobs[id]
			consider(j.Release)
		}
		// Replanning tick exposes overruns while retaining all running reservations.
		if o.Adaptive {
			for _, r := range active {
				j := jobs[r.JobID]
				tick := r.Start.Add(j.Duration)
				consider(tick)
			}
		}
		if next.IsZero() {
			if !now.Before(horizon) {
				break
			}
			next = horizon
		}
		if !next.After(now) {
			break
		}
		now = next
		for id, r := range active {
			if !r.Finish.After(now) {
				acquire(r.Requirements, -1)
				delete(active, id)
				finishes[id] = now
				if r.failed && r.Attempt <= o.FailureAttempts[id] {
					shouldReplan = true
					out.Events = append(out.Events, Event{At: now, Kind: "failed", JobID: id, Attempt: r.Attempt, Reason: "simulated failure; termination confirmed"})
					jobs[id] = jobs[id]
					queued[id] = true
					j := jobs[id]
					j.Release = now.Add(o.RetryDelay)
					jobs[id] = j
					plans[id] = scheduler.Decision{JobID: id, Scheduled: true, Start: j.Release, Finish: j.Release.Add(j.Duration)}
					rebuildOrder()
				} else {
					shouldReplan = true
					done[id] = true
					out.Events = append(out.Events, Event{At: now, Kind: "completed", JobID: id, Attempt: r.Attempt})
				}
			}
		}
		if o.Adaptive {
			for id, r := range active {
				j := jobs[id]
				if !overrunNotified[id] && !now.Before(r.Start.Add(j.Duration)) && r.Finish.After(r.Start.Add(j.Duration)) {
					overrunNotified[id] = true
					shouldReplan = true
					out.Events = append(out.Events, Event{At: now, Kind: "runtime_overrun", JobID: id, Attempt: r.Attempt, Reason: "actual runtime exceeded planning estimate; reservation retained"})
				}
			}
		}
		for id, r := range externalActive {
			if externalStarted[id] && !r.Finish.After(now) {
				acquire(r.Requirements, -1)
				delete(externalActive, id)
				shouldReplan = true
				out.Events = append(out.Events, Event{At: now, Kind: "external_completed", JobID: id, External: true})
			}
		}
		for _, x := range o.Outages {
			if now.Equal(x.Start) || now.Equal(x.End) {
				shouldReplan = true
			}
		}
		if now.After(horizon) && len(active) == 0 {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	for id := range queued {
		j := jobs[id]
		if j.Required {
			out.Missed++
		}
		out.Events = append(out.Events, Event{At: now, Kind: "unscheduled", JobID: id, Reason: "horizon ended before admission"})
	}
	out.Missed = 0
	for _, j := range s.Jobs {
		if j.Required {
			finish, ok := finishes[j.ID]
			if !done[j.ID] || !ok || finish.After(j.Deadline) {
				out.Missed++
			}
		}
	}
	out.Validation = ValidateExecutions(s, out.Executions, out.Events)
	for _, v := range out.Validation {
		if v.Code != "external_resource_oversubscription" && v.Code != "infrastructure_capacity_reduction" && v.Code != "deadline_violation" {
			return out, fmt.Errorf("runtime validator found %s: %s", v.Code, v.Message)
		}
	}
	return out, nil
}
