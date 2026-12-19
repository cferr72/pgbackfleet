package scheduler

import (
	"container/heap"
	"context"
	"fmt"
	"slices"
	"sort"
	"time"
)

type allocation struct {
	start, end time.Time
	units      int
	id         string
}
type engine struct {
	scenario  Scenario
	resources map[string]Resource
	calendars map[string]*calendar
	decisions map[string]Decision
	end       time.Time
}

// Schedule is deterministic. Resource-constrained modes reserve the estimated
// interval; uncertainty is reported explicitly because overruns can still clash.
func Schedule(input Scenario, alg Algorithm) (Plan, error) {
	return ScheduleContext(context.Background(), input, alg)
}

// ScheduleContext is Schedule with cancellation checks between job placements.
func ScheduleContext(ctx context.Context, input Scenario, alg Algorithm) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	s := input.UTC()
	if err := s.Validate(); err != nil {
		return Plan{}, err
	}
	if alg != Cron && alg != StaggeredCron && alg != FIFO && alg != EDF && alg != CadenceEDF && alg != LeastSlack && alg != Weighted {
		return Plan{}, fmt.Errorf("unknown algorithm %q", alg)
	}
	if canUseLanePlanner(s, alg) {
		return scheduleLanesContext(ctx, s, alg)
	}
	e := &engine{scenario: s, resources: map[string]Resource{}, calendars: map[string]*calendar{}, decisions: map[string]Decision{}, end: horizonEnd(s)}
	for _, r := range s.Resources {
		e.resources[r.ID] = r
	}
	for _, r := range s.Reservations {
		e.reserve(r.ID, r.Start.UTC(), r.End.UTC(), r.Requirements)
	}
	jobs := orderedJobs(s.Jobs, alg)
	for index, j := range jobs {
		if index%32 == 0 {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
		}
		e.place(j, index, alg)
	}
	plan := Plan{Algorithm: alg, GeneratedAt: s.GeneratedAt, HorizonEnd: e.end}
	for _, j := range s.Jobs {
		plan.Decisions = append(plan.Decisions, e.decisions[j.ID])
	}
	sort.Slice(plan.Decisions, func(i, j int) bool { return plan.Decisions[i].JobID < plan.Decisions[j].JobID })
	plan.Validation = Validate(s, plan)
	return plan, nil
}

func orderedJobs(input []Job, alg Algorithm) []Job {
	hasDependencies := false
	for _, j := range input {
		if len(j.Dependencies) > 0 {
			hasDependencies = true
			break
		}
	}
	if !hasDependencies {
		out := append([]Job(nil), input...)
		sort.SliceStable(out, func(i, j int) bool { return before(alg, out[i], out[j]) })
		return out
	}
	jobs := map[string]Job{}
	indegree := map[string]int{}
	children := map[string][]string{}
	for _, j := range input {
		jobs[j.ID] = j
		indegree[j.ID] = len(j.Dependencies)
		for _, dependency := range j.Dependencies {
			children[dependency] = append(children[dependency], j.ID)
		}
	}
	ready := &jobHeap{algorithm: alg}
	heap.Init(ready)
	for _, job := range input {
		if indegree[job.ID] == 0 {
			heap.Push(ready, job)
		}
	}
	out := make([]Job, 0, len(input))
	for ready.Len() > 0 {
		j := heap.Pop(ready).(Job)
		out = append(out, j)
		for _, child := range children[j.ID] {
			indegree[child]--
			if indegree[child] == 0 {
				heap.Push(ready, jobs[child])
			}
		}
	}
	return out
}

type jobHeap struct {
	algorithm Algorithm
	jobs      []Job
}

func (h jobHeap) Len() int { return len(h.jobs) }
func (h jobHeap) Less(i, j int) bool {
	return before(h.algorithm, h.jobs[i], h.jobs[j])
}
func (h jobHeap) Swap(i, j int)   { h.jobs[i], h.jobs[j] = h.jobs[j], h.jobs[i] }
func (h *jobHeap) Push(value any) { h.jobs = append(h.jobs, value.(Job)) }
func (h *jobHeap) Pop() any {
	last := len(h.jobs) - 1
	job := h.jobs[last]
	h.jobs = h.jobs[:last]
	return job
}
func before(a Algorithm, x, y Job) bool {
	switch a {
	case FIFO:
		return lessTimeID(x.Release, x.ID, y.Release, y.ID)
	case EDF:
		if !x.Deadline.Equal(y.Deadline) {
			return x.Deadline.Before(y.Deadline)
		}
	case CadenceEDF:
		if !x.Deadline.Equal(y.Deadline) {
			return x.Deadline.Before(y.Deadline)
		}
	case LeastSlack:
		sx, sy := x.Deadline.Sub(x.Release)-x.Duration, y.Deadline.Sub(y.Release)-y.Duration
		if sx != sy {
			return sx < sy
		}
	case Weighted: // priority is capped at 100; least slack breaks ties.
		px, py := x.Priority, y.Priority
		if px > 100 {
			px = 100
		}
		if py > 100 {
			py = 100
		}
		if px != py {
			return px > py
		}
		sx, sy := x.Deadline.Sub(x.Release)-x.Duration, y.Deadline.Sub(y.Release)-y.Duration
		if sx != sy {
			return sx < sy
		}
	case Cron, StaggeredCron:
		xs, ys := x.OriginalStart, y.OriginalStart
		if a == StaggeredCron {
			if !x.StaggeredStart.IsZero() {
				xs = x.StaggeredStart
			}
			if !y.StaggeredStart.IsZero() {
				ys = y.StaggeredStart
			}
		}
		if !xs.Equal(ys) {
			return xs.Before(ys)
		}
	}
	return lessTimeID(x.Release, x.ID, y.Release, y.ID)
}
func lessTimeID(a time.Time, ai string, b time.Time, bi string) bool {
	if !a.Equal(b) {
		return a.Before(b)
	}
	return ai < bi
}
func (e *engine) reserve(id string, start, end time.Time, reqs []Requirement) {
	for _, q := range reqs {
		cal := e.calendars[q.ResourceID]
		if cal == nil {
			cal = &calendar{}
			e.calendars[q.ResourceID] = cal
		}
		cal.insert(allocation{start.UTC(), end.UTC(), q.Units, id})
	}
}
func (e *engine) place(j Job, index int, alg Algorithm) {
	d := Decision{JobID: j.ID, ObligationID: j.ObligationID, Occurrence: j.Occurrence, AssumesPreviousSuccess: j.AssumesPreviousSuccess, OriginalStart: j.OriginalStart.UTC(), Release: j.Release.UTC(), Deadline: j.Deadline.UTC(), EstimatedDuration: j.Duration, EstimateMethod: j.EstimateMethod, EstimateEvidence: j.EstimateEvidence, EstimateQuality: j.EstimateQuality, Status: "UNSCHEDULED", Reasons: []string{}}
	for _, dep := range j.Dependencies {
		dd, ok := e.decisions[dep]
		if !ok || !dd.Scheduled {
			d.Status = "DEPENDENCY_BLOCKED"
			d.Reasons = append(d.Reasons, "dependency "+dep+" is not scheduled; dependent feasibility is unresolved")
			if ok && dd.Status == "INFEASIBLE" {
				d.Reasons = append(d.Reasons, "dependency "+dep+" is proven infeasible by its earliest-release bound")
			}
			e.decisions[j.ID] = d
			return
		}
		if dd.Finish.After(j.Release) {
			j.Release = dd.Finish
			d.Release = dd.Finish.UTC()
			d.Reasons = append(d.Reasons, "dependency "+dep+" sets earliest legal start at "+dd.Finish.UTC().Format(time.RFC3339))
		}
	}
	start := j.Release.UTC()
	cadenceShifted := false
	cadenceShiftReason := ""
	if alg == CadenceEDF && j.MaxCompletionInterval > 0 && j.Occurrence > 0 {
		// Place as late as possible before the policy boundary. This leaves a
		// flexible window for resource conflicts, windows, and blackouts.
		targetStart := j.Deadline.Add(-j.Duration).UTC()
		if targetStart.After(start) {
			if conflict, resource, _ := e.conflict(targetStart, targetStart.Add(j.Duration), j.Requirements); conflict {
				cadenceShiftReason = "resource capacity reached: " + resource
			} else if !withinWindow(targetStart, targetStart.Add(j.Duration), j.Windows) {
				cadenceShiftReason = "target falls outside configured backup windows"
			} else if overlapsBlackout(targetStart, targetStart.Add(j.Duration), j.Blackouts) {
				cadenceShiftReason = "target overlaps a configured blackout"
			}
			if candidate, ok := e.latestCadenceStart(j, start, targetStart); ok {
				start = candidate
				cadenceShifted = !candidate.Equal(targetStart)
			}
		}
	}
	if alg == Cron || alg == StaggeredCron {
		if !j.OriginalStart.IsZero() {
			start = j.OriginalStart.UTC()
		}
		if alg == StaggeredCron {
			if !j.StaggeredStart.IsZero() {
				start = j.StaggeredStart.UTC()
			} else {
				start = start.Add(time.Duration(index%8) * 15 * time.Minute)
			}
		}
		if !withinWindow(start, start.Add(j.Duration), j.Windows) || overlapsBlackout(start, start.Add(j.Duration), j.Blackouts) {
			d.Reasons = append(d.Reasons, "static start violates a hard policy window or blackout")
			e.decisions[j.ID] = d
			return
		}
		end := start.Add(j.Duration)
		d.Scheduled = true
		d.Start = start
		d.Finish = end
		d.Slack = j.Deadline.Sub(end)
		d.Status = "SCHEDULED"
		d.Reasons = append(d.Reasons, "existing static cron time retained")
		e.decisions[j.ID] = d
		return
	}
	if start.Before(e.scenario.GeneratedAt) {
		start = e.scenario.GeneratedAt
	}
	if j.Release.After(e.end) || start.After(e.end) {
		d.Reasons = append(d.Reasons, "release is outside planning horizon")
		e.decisions[j.ID] = d
		return
	}
	placementDeadline := j.Deadline
	if !placementDeadline.After(e.scenario.GeneratedAt) {
		placementDeadline = e.end
	}
	for start.Add(j.Duration).Equal(placementDeadline) || start.Add(j.Duration).Before(placementDeadline) {
		if end, ok := e.nextPolicyInterval(start, j.Duration, j.Windows, j.Blackouts); !ok {
			break
		} else if end.After(start) {
			start = end
			continue
		}
		if start.Add(j.Duration).After(e.end) {
			break
		}
		conflict, resource, next := e.conflict(start, start.Add(j.Duration), j.Requirements)
		if !conflict {
			d.Scheduled = true
			d.Start = start
			d.Finish = start.Add(j.Duration)
			d.Slack = j.Deadline.Sub(d.Finish)
			d.Status = "SCHEDULED"
			d.Reasons = append(d.Reasons, "all configured resource capacities available for estimated interval")
			if alg == CadenceEDF && j.MaxCompletionInterval > 0 && j.Occurrence > 0 {
				if cadenceShifted {
					d.Reasons = append(d.Reasons, "cadence target shifted earlier because "+cadenceShiftReason)
				} else if d.Finish.Equal(j.Deadline) {
					d.Reasons = append(d.Reasons, "cadence target: placed to complete at the policy interval deadline")
				} else {
					d.Reasons = append(d.Reasons, "cadence target unresolved: earliest feasible placement does not reach the policy interval deadline")
				}
			}
			if !j.Deadline.After(e.scenario.GeneratedAt) {
				d.Reasons = append(d.Reasons, "earliest safe catch-up recommendation; original missed deadline retained")
			}
			if !j.Deadline.After(d.Finish) {
				d.Status = "OVERDUE"
				d.Reasons = append(d.Reasons, "estimated finish meets or exceeds deadline")
			}
			e.reserve(j.ID, d.Start, d.Finish, j.Requirements)
			e.decisions[j.ID] = d
			return
		}
		d.Reasons = appendUnique(d.Reasons, "resource capacity reached: "+resource)
		if !next.After(start) {
			break
		}
		start = next
	}
	d.Status = "HEURISTIC_UNSCHEDULED"
	d.Reasons = appendUnique(d.Reasons, "no feasible interval found by deterministic heuristic")
	if j.Deadline.Before(e.scenario.GeneratedAt) {
		d.Status = "OVERDUE_UNSCHEDULED"
		d.Reasons = append(d.Reasons, "policy completion deadline passed before planning horizon")
	} else if len(j.Dependencies) == 0 && j.Release.Add(j.Duration).After(j.Deadline) && j.Deadline.After(e.scenario.GeneratedAt) {
		d.Status = "INFEASIBLE"
		d.Reasons = append(d.Reasons, "proven: earliest possible start plus duration exceeds deadline")
	} else if len(j.Dependencies) > 0 && j.Release.Add(j.Duration).After(j.Deadline) && j.Deadline.After(e.scenario.GeneratedAt) {
		d.Status = "HEURISTIC_UNSCHEDULED"
		d.Reasons = append(d.Reasons, "dependency-ready release plus duration exceeds deadline under current predecessor placement; global feasibility is unresolved")
	}
	if j.Duration > e.scenario.Horizon {
		d.Status = "INFEASIBLE"
		d.Reasons = append(d.Reasons, "proven: duration exceeds planning horizon")
	}
	if !j.Required {
		d.Status = "OPTIONAL_UNSCHEDULED"
	}
	e.decisions[j.ID] = d
}

// latestCadenceStart returns the latest feasible start no later than the
// requested cadence target. Resource calendar endpoints form the finite set of
// points at which feasibility can change for a non-preemptive interval.
func (e *engine) latestCadenceStart(j Job, earliest, target time.Time) (time.Time, bool) {
	end := target.Add(j.Duration)
	if withinWindow(target, end, j.Windows) && !overlapsBlackout(target, end, j.Blackouts) {
		if conflict, _, _ := e.conflict(target, end, j.Requirements); !conflict {
			return target, true
		}
	}
	candidates := map[int64]time.Time{earliest.UnixNano(): earliest, target.UnixNano(): target}
	add := func(t time.Time) {
		if !t.Before(earliest) && !t.After(target) {
			candidates[t.UnixNano()] = t
		}
	}
	for _, requirement := range j.Requirements {
		if cal := e.calendars[requirement.ResourceID]; cal != nil {
			for _, allocation := range cal.overlapping(earliest, end, nil) {
				add(allocation.start.Add(-j.Duration))
				add(allocation.end)
			}
		}
	}
	for _, window := range j.Windows {
		add(window.Start.UTC())
		add(window.End.UTC().Add(-j.Duration))
	}
	for _, blackout := range j.Blackouts {
		add(blackout.Start.UTC().Add(-j.Duration))
		add(blackout.End.UTC())
	}
	ordered := make([]time.Time, 0, len(candidates))
	for _, candidate := range candidates {
		ordered = append(ordered, candidate)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].After(ordered[j]) })
	for _, candidate := range ordered {
		finish := candidate.Add(j.Duration)
		if !withinWindow(candidate, finish, j.Windows) || overlapsBlackout(candidate, finish, j.Blackouts) {
			continue
		}
		if conflict, _, _ := e.conflict(candidate, finish, j.Requirements); !conflict {
			return candidate, true
		}
	}
	return time.Time{}, false
}

func appendUnique(a []string, v string) []string {
	for _, x := range a {
		if x == v {
			return a
		}
	}
	return append(a, v)
}
func (e *engine) conflict(start, end time.Time, reqs []Requirement) (bool, string, time.Time) {
	next := time.Time{}
	name := ""
	for _, q := range reqs {
		cal := e.calendars[q.ResourceID]
		var overlapping []allocation
		if cal != nil {
			overlapping = cal.overlapping(start, end, nil)
		}
		type event struct {
			t     time.Time
			delta int
		}
		var fixed [64]event
		events := fixed[:0]
		for _, a := range overlapping {
			if a.start.Before(end) && start.Before(a.end) {
				events = append(events, event{maxTime(start, a.start), a.units}, event{minTime(end, a.end), -a.units})
			}
		}
		slices.SortFunc(events, func(a, b event) int {
			if a.t.Before(b.t) {
				return -1
			}
			if a.t.After(b.t) {
				return 1
			}
			if a.delta < b.delta {
				return -1
			}
			if a.delta > b.delta {
				return 1
			}
			return 0
		})
		used := q.Units
		resourceConflict := false
		var freeAt time.Time
		for i := 0; i < len(events); {
			instant := events[i].t
			delta := 0
			for i < len(events) && events[i].t.Equal(instant) {
				delta += events[i].delta
				i++
			}
			used += delta
			if used > e.resources[q.ResourceID].Capacity {
				resourceConflict = true
			} else if resourceConflict {
				freeAt = instant
				break
			}
		}
		if resourceConflict {
			if name == "" || q.ResourceID < name {
				name = q.ResourceID
			}
			if freeAt.IsZero() || !freeAt.Before(end) {
				for _, a := range overlapping {
					if a.end.After(start) && (freeAt.IsZero() || a.end.Before(freeAt)) {
						freeAt = a.end
					}
				}
			}
			if !freeAt.IsZero() && (next.IsZero() || freeAt.Before(next)) {
				next = freeAt
			}
		}
	}
	return name != "", name, next
}
func (e *engine) nextPolicyInterval(s time.Time, d time.Duration, w []Window, b []Blackout) (time.Time, bool) {
	if len(w) > 0 {
		ok := false
		var next time.Time
		for _, x := range w {
			a, z := maxTime(s, x.Start.UTC()), x.End.UTC()
			if !z.Before(a.Add(d)) && (next.IsZero() || a.Before(next)) {
				next = a
				ok = true
			}
		}
		if !ok {
			return time.Time{}, false
		}
		s = next
	}
	for _, x := range b {
		a, z := x.Start.UTC(), x.End.UTC()
		if s.Before(z) && s.Add(d).After(a) {
			return z, true
		}
	}
	return s, true
}
func withinWindow(s, e time.Time, w []Window) bool {
	if len(w) == 0 {
		return true
	}
	for _, x := range w {
		if !s.Before(x.Start.UTC()) && !e.After(x.End.UTC()) {
			return true
		}
	}
	return false
}
func overlapsBlackout(s, e time.Time, b []Blackout) bool {
	for _, x := range b {
		if s.Before(x.End.UTC()) && x.Start.UTC().Before(e) {
			return true
		}
	}
	return false
}
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// RequiredJobs derives the next due completion obligation from successful
// completion evidence. It never promotes failed/incomplete attempts to success.
func RequiredJobs(target ClusterIdentity, policies []Policy, obs []Observation, now time.Time, duration map[BackupType]time.Duration) []Job {
	var out []Job
	for _, p := range policies {
		var latest time.Time
		for _, o := range obs {
			if o.Success && o.RepositoryID == target.RepositoryID && (o.Type == p.Type || (p.Type == Differential && p.FullSubstitutesDiff && o.Type == Full)) && o.CompletedAt.After(latest) {
				latest = o.CompletedAt
			}
		}
		deadline := now.UTC().Add(p.MaxAge)
		if !latest.IsZero() {
			deadline = latest.UTC().Add(p.MaxAge)
		}
		if !deadline.Before(now.UTC()) && !deadline.After(now.UTC().Add(30*24*time.Hour)) {
			typ := p.Type
			if typ == "" {
				typ = Full
			}
			id := fmt.Sprintf("%s/%s/%s/%s", target.ClusterID, target.Stanza, target.RepositoryID, typ)
			dur := duration[typ]
			if dur <= 0 {
				dur = time.Hour
			}
			out = append(out, Job{ID: id, ClusterID: target.ClusterID, ExecutionHostID: target.ExecutionHostID, PostgresHostID: target.PostgresHostID, Stanza: target.Stanza, RepositoryID: target.RepositoryID, Type: typ, PolicyID: p.ID, Required: p.Required, Priority: p.Priority, Release: now.UTC(), Deadline: deadline, Duration: dur, Requirements: append([]Requirement(nil), target.Requirements...), Windows: p.Window, Blackouts: p.Blackouts})
		}
	}
	return out
}

type ClusterIdentity struct {
	ClusterID, ExecutionHostID, PostgresHostID, Stanza, RepositoryID string
	Requirements                                                     []Requirement
}
