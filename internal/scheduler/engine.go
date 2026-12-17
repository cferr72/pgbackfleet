package scheduler

import (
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
	if alg != Cron && alg != StaggeredCron && alg != FIFO && alg != EDF && alg != LeastSlack && alg != Weighted {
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
	remaining := map[string]Job{}
	for _, j := range input {
		remaining[j.ID] = j
	}
	resolved := map[string]bool{}
	out := make([]Job, 0, len(input))
	for len(remaining) > 0 {
		ready := make([]Job, 0)
		for _, j := range remaining {
			ok := true
			for _, dep := range j.Dependencies {
				if !resolved[dep] {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, j)
			}
		}
		sort.Slice(ready, func(i, j int) bool { return before(alg, ready[i], ready[j]) })
		if len(ready) == 0 {
			break
		}
		j := ready[0]
		out = append(out, j)
		resolved[j.ID] = true
		delete(remaining, j.ID)
	}
	return out
}
func before(a Algorithm, x, y Job) bool {
	switch a {
	case FIFO:
		return lessTimeID(x.Release, x.ID, y.Release, y.ID)
	case EDF:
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
			d.Reasons = append(d.Reasons, "dependency "+dep+" is not scheduled")
			e.decisions[j.ID] = d
			return
		}
		if dd.Finish.After(j.Release) {
			j.Release = dd.Finish
		}
	}
	start := j.Release.UTC()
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
	} else if j.Release.Add(j.Duration).After(j.Deadline) && j.Deadline.After(e.scenario.GeneratedAt) {
		d.Status = "INFEASIBLE"
		d.Reasons = append(d.Reasons, "proven: earliest possible start plus duration exceeds deadline")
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
