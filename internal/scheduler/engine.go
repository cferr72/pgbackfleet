package scheduler

import (
	"container/heap"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

type allocation struct {
	start, end time.Time
	units      int
	id         string
}
type resourceEvent struct {
	t     time.Time
	delta int
}
type engine struct {
	ctx              context.Context
	targetPercent    int
	scenario         Scenario
	resources        map[string]Resource
	calendars        map[string]*calendar
	decisions        map[string]Decision
	latestCompletion map[string]time.Time
	end              time.Time
	overlapScratch   []allocation
	eventScratch     []resourceEvent
}

// Schedule is deterministic. Resource-constrained modes reserve the estimated
// interval; uncertainty is reported explicitly because overruns can still clash.
func Schedule(input Scenario, alg Algorithm) (Plan, error) {
	return ScheduleContext(context.Background(), input, alg)
}

// ScheduleContext is Schedule with cancellation checks between job placements.
func ScheduleContext(ctx context.Context, input Scenario, alg Algorithm) (Plan, error) {
	return scheduleContextWithTargetPercent(ctx, input, alg, 80)
}

func scheduleContextWithTargetPercent(ctx context.Context, input Scenario, alg Algorithm, targetPercent int) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if targetPercent < 0 || targetPercent > 100 {
		return Plan{}, fmt.Errorf("flexible target percentage must be between 0 and 100")
	}
	s := input.UTC()
	if alg == BufferedCadenceEDF {
		s.Jobs = append([]Job(nil), s.Jobs...)
		for i := range s.Jobs {
			if s.Jobs[i].ReservedDuration == 0 && s.Jobs[i].CompletionSafetyMargin == 0 {
				s.Jobs[i].CompletionSafetyMargin = (s.Jobs[i].Duration + 3) / 4
			}
		}
	}
	if err := s.Validate(); err != nil {
		return Plan{}, err
	}
	if alg != Cron && alg != StaggeredCron && alg != FIFO && alg != EDF && alg != CadenceEDF && alg != BufferedCadenceEDF && alg != DependencyBackward && alg != FlexibleTarget && alg != LocalRepair && alg != LeastSlack && alg != Weighted {
		return Plan{}, fmt.Errorf("unknown algorithm %q", alg)
	}
	if canUseLanePlanner(s, alg) {
		plan, err := scheduleLanesContext(ctx, s, alg)
		if err != nil {
			return Plan{}, err
		}
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		addCompletionExplanations(s, &plan, alg, targetPercent)
		plan.Validation = Validate(s, plan)
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		return plan, nil
	}
	e := &engine{ctx: ctx, targetPercent: targetPercent, scenario: s, resources: map[string]Resource{}, calendars: map[string]*calendar{}, decisions: map[string]Decision{}, end: horizonEnd(s)}
	e.latestCompletion = latestCompletionBounds(s.Jobs, e.end)
	for _, r := range s.Resources {
		e.resources[r.ID] = r
	}
	for _, r := range s.Reservations {
		e.reserve(r.ID, r.Start.UTC(), r.End.UTC(), r.Requirements)
	}
	planningAlg := alg
	if alg == LocalRepair || alg == FlexibleTarget {
		planningAlg = EDF
	}
	jobs := orderedJobs(s.Jobs, planningAlg)
	for index, j := range jobs {
		if index%32 == 0 {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
		}
		if err := e.place(j, index, planningAlg); err != nil {
			return Plan{}, err
		}
	}
	if alg == FlexibleTarget {
		if err := e.moveToTargets(jobs); err != nil {
			return Plan{}, err
		}
	}
	plan := Plan{Algorithm: alg, GeneratedAt: s.GeneratedAt, HorizonEnd: e.end}
	for _, j := range s.Jobs {
		plan.Decisions = append(plan.Decisions, e.decisions[j.ID])
	}
	sort.Slice(plan.Decisions, func(i, j int) bool { return plan.Decisions[i].JobID < plan.Decisions[j].JobID })
	if alg == LocalRepair {
		var err error
		plan, err = repairPolicySchedule(ctx, s, plan)
		if err != nil {
			return Plan{}, err
		}
	}
	addCompletionExplanations(s, &plan, alg, targetPercent)
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	plan.Validation = Validate(s, plan)
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

func addCompletionExplanations(s Scenario, plan *Plan, alg Algorithm, targetPercent int) {
	jobs := make(map[string]Job, len(s.Jobs))
	for _, job := range s.Jobs {
		jobs[job.ID] = job
	}
	for i := range plan.Decisions {
		decision := &plan.Decisions[i]
		job := jobs[decision.JobID]
		if !decision.Scheduled {
			continue
		}
		expected := decision.Start.Add(decision.EstimatedDuration)
		decision.Reasons = append(decision.Reasons,
			"estimated completion time (expected duration): "+expected.UTC().Format(time.RFC3339),
			"reserved completion time (resource release): "+decision.Finish.UTC().Format(time.RFC3339),
			"policy deadline: "+job.Deadline.UTC().Format(time.RFC3339),
		)
		if alg == FlexibleTarget && job.MaxCompletionInterval > 0 && targetPercent < 100 {
			anchor := job.PreviousCompletionAt.UTC()
			if anchor.IsZero() {
				anchor = job.Deadline.Add(-job.MaxCompletionInterval).UTC()
			}
			target := anchor.Add(job.MaxCompletionInterval * time.Duration(targetPercent) / 100)
			if target.Before(job.Deadline) {
				decision.Reasons = append(decision.Reasons, fmt.Sprintf("flexible target completion time (%d%% of policy interval): %s", targetPercent, target.UTC().Format(time.RFC3339)))
			}
		}
	}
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
	case BufferedCadenceEDF:
		if !x.Deadline.Equal(y.Deadline) {
			return x.Deadline.Before(y.Deadline)
		}
	case DependencyBackward:
		if !x.Deadline.Equal(y.Deadline) {
			return x.Deadline.Before(y.Deadline)
		}
	case FlexibleTarget, LocalRepair:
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

func reservationDuration(j Job) time.Duration {
	if j.ReservedDuration > 0 {
		return j.ReservedDuration
	}
	if j.CompletionSafetyMargin > 0 {
		return j.Duration + j.CompletionSafetyMargin
	}
	return j.Duration
}

// latestCompletionBounds computes an optimistic continuous-time upper bound
// for each job's completion that leaves enough reserved time for all dependent
// jobs. It is a target bound only; resource/window feasibility is still checked
// by normal placement and failure to meet it remains heuristic-unresolved.
func latestCompletionBounds(jobs []Job, horizon time.Time) map[string]time.Time {
	byID := make(map[string]Job, len(jobs))
	children := make(map[string][]string, len(jobs))
	for _, j := range jobs {
		byID[j.ID] = j
		for _, dep := range j.Dependencies {
			children[dep] = append(children[dep], j.ID)
		}
	}
	ordered := orderedJobs(jobs, EDF)
	bounds := make(map[string]time.Time, len(jobs))
	for _, j := range jobs {
		b := j.Deadline.UTC()
		if !b.After(horizon) && j.CatchUp && !b.After(j.Release) {
			b = horizon
		}
		if b.After(horizon) {
			b = horizon
		}
		bounds[j.ID] = b
	}
	for i := len(ordered) - 1; i >= 0; i-- {
		parent := ordered[i]
		for _, childID := range children[parent.ID] {
			child := byID[childID]
			childStartBound := bounds[childID].Add(-reservationDuration(child))
			if childStartBound.Before(bounds[parent.ID]) {
				bounds[parent.ID] = childStartBound
			}
		}
	}
	return bounds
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
func (e *engine) place(j Job, index int, alg Algorithm) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	reserved := reservationDuration(j)
	d := Decision{JobID: j.ID, ObligationID: j.ObligationID, Occurrence: j.Occurrence, AssumesPreviousSuccess: j.AssumesPreviousSuccess, OriginalStart: j.OriginalStart.UTC(), Release: j.Release.UTC(), Deadline: j.Deadline.UTC(), EstimatedDuration: j.Duration, ReservedDuration: reserved, CompletionSafetyMargin: j.CompletionSafetyMargin, HistoricalConfidence: j.HistoricalConfidence, EstimateMethod: j.EstimateMethod, EstimateEvidence: j.EstimateEvidence, EstimateQuality: j.EstimateQuality, Status: "UNSCHEDULED", Reasons: []string{}}
	for _, dep := range j.Dependencies {
		dd, ok := e.decisions[dep]
		if !ok || !dd.Scheduled {
			d.Status = "DEPENDENCY_BLOCKED"
			d.Reasons = append(d.Reasons, "dependency "+dep+" is not scheduled; dependent feasibility is unresolved")
			if ok && dd.Status == "INFEASIBLE" {
				d.Reasons = append(d.Reasons, "dependency "+dep+" is proven infeasible by its earliest-release bound")
			}
			e.decisions[j.ID] = d
			return nil
		}
		if dd.Finish.After(j.Release) {
			j.Release = dd.Finish
			d.Release = dd.Finish.UTC()
			d.Reasons = append(d.Reasons, dependencyStartReason(dep, dd.Finish))
		}
	}
	start := j.Release.UTC()
	cadenceShifted := false
	cadenceShiftReason := ""
	cadenceTargetFinish := time.Time{}
	backward := alg == DependencyBackward
	if backward || ((alg == CadenceEDF || alg == BufferedCadenceEDF) && j.MaxCompletionInterval > 0 && j.Occurrence > 0) {
		// Place as late as possible before the policy boundary. This leaves a
		// flexible window for resource conflicts, windows, and blackouts.
		targetDeadline := j.Deadline.UTC()
		if !targetDeadline.After(e.scenario.GeneratedAt) {
			targetDeadline = e.end
		}
		if targetDeadline.After(e.end) {
			targetDeadline = e.end
		}
		if bound := e.latestCompletion[j.ID]; !bound.IsZero() && bound.Before(targetDeadline) {
			targetDeadline = bound
		}
		cadenceTargetFinish = targetDeadline
		targetStart := targetDeadline.Add(-reserved).UTC()
		if targetStart.After(start) {
			conflict, resource, _, err := e.conflict(targetStart, targetStart.Add(reserved), j.Requirements)
			if err != nil {
				return err
			}
			if conflict {
				cadenceShiftReason = "resource capacity reached: " + resource
			} else if !withinWindow(targetStart, targetStart.Add(reserved), j.Windows) {
				cadenceShiftReason = "target falls outside configured backup windows"
			} else if overlapsBlackout(targetStart, targetStart.Add(reserved), j.Blackouts) {
				cadenceShiftReason = "target overlaps a configured blackout"
			}
			candidate, ok, err := e.latestCadenceStart(j, start, targetStart, reserved)
			if err != nil {
				return err
			}
			if ok {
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
		if !withinWindow(start, start.Add(reserved), j.Windows) || overlapsBlackout(start, start.Add(reserved), j.Blackouts) {
			d.Reasons = append(d.Reasons, "static start violates a hard policy window or blackout")
			e.decisions[j.ID] = d
			return nil
		}
		end := start.Add(reserved)
		d.Scheduled = true
		d.Start = start
		d.Finish = end
		d.Slack = j.Deadline.Sub(end)
		d.Status = "SCHEDULED"
		d.Reasons = append(d.Reasons, "existing static cron time retained")
		if d.Finish.After(j.Deadline) {
			d.Status = "OVERDUE"
			d.Reasons = append(d.Reasons, "safe catch-up placement; original missed deadline retained")
		}
		e.decisions[j.ID] = d
		return nil
	}
	if start.Before(e.scenario.GeneratedAt) {
		start = e.scenario.GeneratedAt
	}
	if j.Release.After(e.end) || start.After(e.end) {
		d.Reasons = append(d.Reasons, "release is outside planning horizon")
		e.decisions[j.ID] = d
		return nil
	}
	placementDeadline := j.Deadline
	if !placementDeadline.After(e.scenario.GeneratedAt) {
		placementDeadline = e.end
	}
	for start.Add(reserved).Equal(placementDeadline) || start.Add(reserved).Before(placementDeadline) {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		if end, ok := e.nextPolicyInterval(start, reserved, j.Windows, j.Blackouts); !ok {
			break
		} else if end.After(start) {
			start = end
			continue
		}
		if start.Add(reserved).After(e.end) {
			break
		}
		conflict, resource, next, err := e.conflict(start, start.Add(reserved), j.Requirements)
		if err != nil {
			return err
		}
		if !conflict {
			d.Scheduled = true
			d.Start = start
			d.Finish = start.Add(reserved)
			d.Slack = j.Deadline.Sub(d.Finish)
			d.Status = "SCHEDULED"
			d.Reasons = append(d.Reasons, "all configured resource capacities available for estimated interval")
			if backward || ((alg == CadenceEDF || alg == BufferedCadenceEDF) && j.MaxCompletionInterval > 0 && j.Occurrence > 0) {
				if cadenceShifted {
					d.Reasons = append(d.Reasons, "cadence target shifted earlier because "+cadenceShiftReason)
				} else if d.Finish.Equal(cadenceTargetFinish) {
					d.Reasons = append(d.Reasons, "policy deadline completion target reached; reserved completion is the planning finish")
				} else {
					d.Reasons = append(d.Reasons, "cadence target unresolved: earliest feasible placement does not reach the policy interval deadline")
				}
			}
			if !j.Deadline.After(e.scenario.GeneratedAt) {
				d.Reasons = append(d.Reasons, "safe catch-up placement; original missed deadline retained")
			}
			if alg == BufferedCadenceEDF && j.CompletionSafetyMargin > 0 {
				d.Reasons = append(d.Reasons, "reserved interval includes an explicit completion safety margin; this is not a guarantee")
			}
			if d.Finish.After(j.Deadline) {
				d.Status = "OVERDUE"
				d.Reasons = append(d.Reasons, "reserved finish exceeds deadline")
			}
			e.reserve(j.ID, d.Start, d.Finish, j.Requirements)
			e.decisions[j.ID] = d
			return nil
		}
		d.Reasons = appendUnique(d.Reasons, "resource capacity reached: "+resource)
		if !next.After(start) {
			break
		}
		start = next
	}
	d.Status = "HEURISTIC_UNSCHEDULED"
	d.Reasons = appendUnique(d.Reasons, "no feasible interval found by deterministic heuristic")
	if !j.Deadline.After(e.scenario.GeneratedAt) {
		d.Status = "OVERDUE_UNSCHEDULED"
		d.Reasons = append(d.Reasons, "policy completion deadline passed before planning horizon")
	} else if len(j.Dependencies) == 0 && j.Release.Add(j.Duration).After(j.Deadline) && j.Deadline.After(e.scenario.GeneratedAt) && reserved == j.Duration {
		d.Status = "INFEASIBLE"
		d.Reasons = append(d.Reasons, "proven: earliest possible start plus minimum expected execution duration exceeds deadline")
	} else if len(j.Dependencies) > 0 && j.Release.Add(j.Duration).After(j.Deadline) && j.Deadline.After(e.scenario.GeneratedAt) {
		d.Status = "HEURISTIC_UNSCHEDULED"
		d.Reasons = append(d.Reasons, "dependency-ready release plus minimum expected execution duration exceeds deadline under current predecessor placement; global feasibility is unresolved")
	} else if reserved > j.Deadline.Sub(maxTime(j.Release, e.scenario.GeneratedAt)) && j.Deadline.After(e.scenario.GeneratedAt) {
		d.Reasons = append(d.Reasons, "reserved completion exceeds deadline because of the configured safety margin; mathematical infeasibility is unproven")
	}
	if reserved > e.scenario.Horizon && j.Duration > e.scenario.Horizon {
		d.Status = "INFEASIBLE"
		d.Reasons = append(d.Reasons, "proven: minimum expected execution duration exceeds planning horizon")
	} else if reserved > e.scenario.Horizon {
		d.Reasons = append(d.Reasons, "reserved completion exceeds planning horizon because of the configured safety margin; mathematical infeasibility is unproven")
	}
	if !j.Required {
		d.Status = "OPTIONAL_UNSCHEDULED"
	}
	e.decisions[j.ID] = d
	return nil
}

// moveToTargets turns the EDF placement into the flexible-target plan. Going
// backwards through the jobs, it moves each one to the latest feasible start
// that completes by its target and before its dependents start. Going forwards,
// it then moves an occurrence earlier when the time since the previous
// completion exceeds the policy interval. A job without a feasible move stays
// where it is, so every job that EDF schedules stays scheduled.
func (e *engine) moveToTargets(ordered []Job) error {
	childStart := map[string]time.Time{}
	for i := len(ordered) - 1; i >= 0; i-- {
		job := ordered[i]
		d := e.decisions[job.ID]
		if !d.Scheduled {
			continue
		}
		finish := minTime(e.flexibleTarget(job), e.end)
		if start, ok := childStart[job.ID]; ok {
			finish = minTime(finish, start)
		}
		if finish.After(d.Finish) {
			if err := e.move(job, d.Start, finish); err != nil {
				return err
			}
		}
		for _, dependency := range job.Dependencies {
			start := e.decisions[job.ID].Start
			if current, ok := childStart[dependency]; !ok || start.Before(current) {
				childStart[dependency] = start
			}
		}
	}
	completed := map[string]time.Time{}
	for _, job := range ordered {
		d := e.decisions[job.ID]
		if !d.Scheduled {
			continue
		}
		release := job.Release.UTC()
		dependencyReasons := []string{}
		for _, dependency := range job.Dependencies {
			if finish := e.decisions[dependency].Finish; finish.After(release) {
				release = finish.UTC()
				dependencyReasons = append(dependencyReasons, dependencyStartReason(dependency, finish))
			}
		}
		if job.ObligationID != "" && job.MaxCompletionInterval > 0 {
			previous := job.PreviousCompletionAt.UTC()
			if previous.IsZero() {
				previous = completed[job.ObligationID]
			}
			if limit := previous.Add(job.MaxCompletionInterval); !previous.IsZero() && d.Finish.After(limit) {
				if err := e.move(job, maxTime(release, e.scenario.GeneratedAt), limit); err != nil {
					return err
				}
				d = e.decisions[job.ID]
			}
			completed[job.ObligationID] = d.Finish
		}
		// The dependencies may have moved since EDF placed this job.
		d.Release = release
		for _, reason := range d.Reasons {
			if !strings.HasPrefix(reason, "dependency ") {
				dependencyReasons = append(dependencyReasons, reason)
			}
		}
		d.Reasons = dependencyReasons
		switch target := e.flexibleTarget(job); {
		case d.Finish.Equal(target):
			d.Reasons = append(d.Reasons, "flexible target completion time reached; reserved completion is the planning finish")
		case d.Finish.Before(target):
			d.Reasons = append(d.Reasons, "completion placed before the flexible target because of the policy interval, dependencies, resource capacity, backup windows or blackouts")
		default:
			d.Reasons = append(d.Reasons, "flexible target not reachable; earliest feasible placement kept")
		}
		e.decisions[job.ID] = d
	}
	return nil
}

// move gives a scheduled job the latest feasible start that is not before
// earliest and completes by finish. Without one, the job keeps its placement.
func (e *engine) move(job Job, earliest, finish time.Time) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	d := e.decisions[job.ID]
	for _, q := range job.Requirements {
		e.calendars[q.ResourceID].remove(allocation{start: d.Start, end: d.Finish, units: q.Units, id: job.ID})
	}
	start, ok, err := e.latestCadenceStart(job, earliest, finish.Add(-d.ReservedDuration), d.ReservedDuration)
	if err != nil {
		return err
	}
	if ok {
		d.Start = start
		d.Finish = start.Add(d.ReservedDuration)
		d.Slack = job.Deadline.Sub(d.Finish)
		e.decisions[job.ID] = d
	}
	e.reserve(job.ID, d.Start, d.Finish, job.Requirements)
	return nil
}

// flexibleTarget is the completion time that flexible-target aims for: a
// percentage of the policy interval, or the deadline without a policy interval.
func (e *engine) flexibleTarget(j Job) time.Time {
	target := j.Deadline.UTC()
	if !target.After(e.scenario.GeneratedAt) {
		target = e.end
	}
	if j.MaxCompletionInterval > 0 {
		anchor := j.PreviousCompletionAt.UTC()
		if anchor.IsZero() {
			anchor = j.Deadline.Add(-j.MaxCompletionInterval).UTC()
		}
		target = minTime(target, anchor.Add(j.MaxCompletionInterval*time.Duration(e.targetPercent)/100))
	}
	return target
}

func dependencyStartReason(dependency string, finish time.Time) string {
	return "dependency " + dependency + " sets earliest legal start at " + finish.UTC().Format(time.RFC3339)
}

// repairPolicySchedule performs a deterministic reverse sweep over the EDF
// plan. It moves each feasible policy job to the latest position that preserves
// its direct dependency edges and all resource, window, blackout, and horizon
// constraints. A failed repair leaves the original EDF placement intact.
func repairPolicySchedule(ctx context.Context, s Scenario, plan Plan) (Plan, error) {
	jobs := make(map[string]Job, len(s.Jobs))
	decisions := make(map[string]Decision, len(plan.Decisions))
	children := make(map[string][]string, len(s.Jobs))
	for _, job := range s.Jobs {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		jobs[job.ID] = job
		for _, dependency := range job.Dependencies {
			children[dependency] = append(children[dependency], job.ID)
		}
	}
	for _, decision := range plan.Decisions {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		decisions[decision.JobID] = decision
	}
	ordered := orderedJobs(s.Jobs, EDF)
	calendarEngine := &engine{ctx: ctx, scenario: s, resources: map[string]Resource{}, calendars: map[string]*calendar{}, end: horizonEnd(s)}
	for _, resource := range s.Resources {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		calendarEngine.resources[resource.ID] = resource
	}
	for _, reservation := range s.Reservations {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		calendarEngine.reserve(reservation.ID, reservation.Start, reservation.End, reservation.Requirements)
	}
	for id, decision := range decisions {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		if decision.Scheduled {
			calendarEngine.reserve(id, decision.Start, decision.Finish, jobs[id].Requirements)
		}
	}
	for i := len(ordered) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		job := ordered[i]
		if job.ObligationID == "" || job.MaxCompletionInterval <= 0 || !decisions[job.ID].Scheduled {
			continue
		}
		current := decisions[job.ID]
		latestFinish := job.Deadline.UTC()
		end := horizonEnd(s)
		if !latestFinish.After(s.GeneratedAt) {
			latestFinish = end
		}
		if latestFinish.After(end) {
			latestFinish = end
		}
		for _, childID := range children[job.ID] {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
			child := decisions[childID]
			if child.Scheduled && child.Start.Before(latestFinish) {
				latestFinish = child.Start
			}
		}
		latestStart := latestFinish.Add(-reservationDuration(job))
		earliest := maxTime(job.Release.UTC(), s.GeneratedAt.UTC())
		for _, dependency := range job.Dependencies {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
			if parent := decisions[dependency]; parent.Scheduled {
				earliest = maxTime(earliest, parent.Finish)
			}
		}
		if latestStart.Before(earliest) || !latestStart.After(current.Start) {
			continue
		}
		for _, requirement := range job.Requirements {
			if err := ctx.Err(); err != nil {
				return Plan{}, err
			}
			if cal := calendarEngine.calendars[requirement.ResourceID]; cal != nil {
				cal.remove(allocation{start: current.Start, end: current.Finish, units: requirement.Units, id: job.ID})
			}
		}
		candidate, repaired, err := calendarEngine.latestRepairStart(job, earliest, latestStart, reservationDuration(job))
		if err != nil {
			return Plan{}, err
		}
		if repaired && candidate.After(current.Start) {
			current.Start = candidate
			current.Finish = candidate.Add(reservationDuration(job))
			current.Slack = job.Deadline.Sub(current.Finish)
			current.Status = "SCHEDULED"
			if current.Finish.After(job.Deadline) {
				current.Status = "OVERDUE"
			}
			current.Reasons = append(current.Reasons, "deterministic local repair moved the policy completion later while preserving hard constraints")
			decisions[job.ID] = current
		}
		calendarEngine.reserve(job.ID, current.Start, current.Finish, job.Requirements)
	}
	plan.Decisions = plan.Decisions[:0]
	for _, job := range s.Jobs {
		if err := ctx.Err(); err != nil {
			return Plan{}, err
		}
		plan.Decisions = append(plan.Decisions, decisions[job.ID])
	}
	sort.Slice(plan.Decisions, func(i, j int) bool { return plan.Decisions[i].JobID < plan.Decisions[j].JobID })
	return plan, nil
}

func (e *engine) latestRepairStart(job Job, earliest, target time.Time, duration time.Duration) (time.Time, bool, error) {
	lower := maxTime(earliest, target.Add(-2*duration))
	upperFinish := target.Add(duration)
	candidates := map[int64]time.Time{target.UnixNano(): target, lower.UnixNano(): lower}
	add := func(at time.Time) {
		if !at.Before(lower) && !at.After(target) {
			candidates[at.UnixNano()] = at
		}
	}
	for _, requirement := range job.Requirements {
		if err := e.ctx.Err(); err != nil {
			return time.Time{}, false, err
		}
		if cal := e.calendars[requirement.ResourceID]; cal != nil {
			allocations, err := cal.overlappingContext(e.ctx, lower, upperFinish, nil)
			if err != nil {
				return time.Time{}, false, err
			}
			for _, allocation := range allocations {
				add(allocation.start.Add(-duration))
				add(allocation.end)
			}
		}
	}
	for _, window := range job.Windows {
		add(window.Start.UTC())
		add(window.End.UTC().Add(-duration))
	}
	for _, blackout := range job.Blackouts {
		add(blackout.Start.UTC().Add(-duration))
		add(blackout.End.UTC())
	}
	ordered := make([]time.Time, 0, len(candidates))
	for _, candidate := range candidates {
		ordered = append(ordered, candidate)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].After(ordered[j]) })
	for _, candidate := range ordered {
		if err := e.ctx.Err(); err != nil {
			return time.Time{}, false, err
		}
		finish := candidate.Add(duration)
		if !withinWindow(candidate, finish, job.Windows) || overlapsBlackout(candidate, finish, job.Blackouts) {
			continue
		}
		conflict, _, _, err := e.conflict(candidate, finish, job.Requirements)
		if err != nil {
			return time.Time{}, false, err
		}
		if !conflict {
			return candidate, true, nil
		}
	}
	return time.Time{}, false, nil
}

// latestCadenceStart returns the latest feasible start no later than the
// requested cadence target. Resource calendar endpoints form the finite set of
// points at which feasibility can change for a non-preemptive interval.
func (e *engine) latestCadenceStart(j Job, earliest, target time.Time, duration time.Duration) (time.Time, bool, error) {
	for bound := target; !bound.Before(earliest); {
		if err := e.ctx.Err(); err != nil {
			return time.Time{}, false, err
		}
		finishBound := bound.Add(duration)
		lower := maxTime(earliest, bound.Add(-duration))
		candidates := map[int64]time.Time{lower.UnixNano(): lower, bound.UnixNano(): bound}
		add := func(t time.Time) {
			if !t.Before(lower) && !t.After(bound) {
				candidates[t.UnixNano()] = t
			}
		}
		for _, requirement := range j.Requirements {
			if err := e.ctx.Err(); err != nil {
				return time.Time{}, false, err
			}
			if cal := e.calendars[requirement.ResourceID]; cal != nil {
				allocations, err := cal.overlappingContext(e.ctx, lower, finishBound, nil)
				if err != nil {
					return time.Time{}, false, err
				}
				for _, allocation := range allocations {
					add(allocation.start.Add(-duration))
					add(allocation.end)
				}
			}
		}
		for _, window := range j.Windows {
			add(window.Start.UTC())
			add(window.End.UTC().Add(-duration))
		}
		for _, blackout := range j.Blackouts {
			add(blackout.Start.UTC().Add(-duration))
			add(blackout.End.UTC())
		}
		ordered := make([]time.Time, 0, len(candidates))
		for _, candidate := range candidates {
			ordered = append(ordered, candidate)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].After(ordered[j]) })
		for _, candidate := range ordered {
			if err := e.ctx.Err(); err != nil {
				return time.Time{}, false, err
			}
			finish := candidate.Add(duration)
			if !withinWindow(candidate, finish, j.Windows) || overlapsBlackout(candidate, finish, j.Blackouts) {
				continue
			}
			conflict, _, _, err := e.conflict(candidate, finish, j.Requirements)
			if err != nil {
				return time.Time{}, false, err
			}
			if !conflict {
				return candidate, true, nil
			}
		}
		if lower.Equal(earliest) {
			break
		}
		bound = lower
	}
	return time.Time{}, false, nil
}

func appendUnique(a []string, v string) []string {
	for _, x := range a {
		if x == v {
			return a
		}
	}
	return append(a, v)
}
func (e *engine) conflict(start, end time.Time, reqs []Requirement) (bool, string, time.Time, error) {
	next := time.Time{}
	name := ""
	for _, q := range reqs {
		if err := e.ctx.Err(); err != nil {
			return false, "", time.Time{}, err
		}
		cal := e.calendars[q.ResourceID]
		e.overlapScratch = e.overlapScratch[:0]
		if cal != nil {
			var err error
			e.overlapScratch, err = cal.overlappingContext(e.ctx, start, end, e.overlapScratch)
			if err != nil {
				return false, "", time.Time{}, err
			}
		}
		e.eventScratch = e.eventScratch[:0]
		used := q.Units
		resourceConflict := false
		var freeAt time.Time
		startIndex := 0
		for startIndex < len(e.overlapScratch) || len(e.eventScratch) > 0 {
			if err := e.ctx.Err(); err != nil {
				return false, "", time.Time{}, err
			}
			var nextStart, nextEnd time.Time
			if startIndex < len(e.overlapScratch) {
				nextStart = maxTime(start, e.overlapScratch[startIndex].start)
			}
			if len(e.eventScratch) > 0 {
				nextEnd = e.eventScratch[0].t
			}
			instant := nextStart
			if instant.IsZero() || (!nextEnd.IsZero() && nextEnd.Before(instant)) {
				instant = nextEnd
			}
			// Half-open intervals release capacity before another interval starts
			// at the same instant.
			for len(e.eventScratch) > 0 && e.eventScratch[0].t.Equal(instant) {
				used += heapPopEnd(&e.eventScratch)
			}
			for startIndex < len(e.overlapScratch) && maxTime(start, e.overlapScratch[startIndex].start).Equal(instant) {
				a := e.overlapScratch[startIndex]
				finish := minTime(end, a.end)
				used += a.units
				heapPushEnd(&e.eventScratch, resourceEvent{t: finish, delta: -a.units})
				startIndex++
			}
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
				for _, a := range e.overlapScratch {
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
	return name != "", name, next, nil
}

func heapPushEnd(h *[]resourceEvent, value resourceEvent) {
	*h = append(*h, value)
	items := *h
	for child := len(items) - 1; child > 0; {
		parent := (child - 1) / 2
		if !items[child].t.Before(items[parent].t) {
			break
		}
		items[child], items[parent] = items[parent], items[child]
		child = parent
	}
}

func heapPopEnd(h *[]resourceEvent) int {
	items := *h
	root := items[0]
	last := len(items) - 1
	items[0] = items[last]
	*h = items[:last]
	items = *h
	for parent := 0; ; {
		left := parent*2 + 1
		if left >= len(items) {
			break
		}
		child := left
		right := left + 1
		if right < len(items) && items[right].t.Before(items[left].t) {
			child = right
		}
		if !items[child].t.Before(items[parent].t) {
			break
		}
		items[parent], items[child] = items[child], items[parent]
		parent = child
	}
	return root.delta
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
