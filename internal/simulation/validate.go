package simulation

import (
	"sort"
	"time"

	"pgbackfleet/internal/scheduler"
)

// ValidateExecutions reconstructs transitions and half-open resource occupancy
// independently from the planner and dispatcher internals.
func ValidateExecutions(s scheduler.Scenario, xs []Execution, events []Event) []Violation {
	violations := []Violation{}
	jobs := map[string]scheduler.Job{}
	caps := map[string]int{}
	for _, j := range s.Jobs {
		jobs[j.ID] = j
	}
	for _, r := range s.Resources {
		caps[r.ID] = r.Capacity
	}
	type key struct {
		id      string
		attempt int
	}
	started := map[key]time.Time{}
	terminal := map[key]string{}
	terminalAt := map[key]time.Time{}
	externalStarted := map[string]bool{}
	externalTerminal := map[string]bool{}
	counts := map[string]int{}
	success := map[string]time.Time{}
	accounted := map[string]bool{}
	resourceOutages := map[string][][2]time.Time{}
	sort.Slice(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	for _, e := range events {
		if e.JobID == "" || e.At.IsZero() {
			violations = append(violations, Violation{Code: "invalid_event", JobID: e.JobID, At: e.At, Message: "event identity or timestamp is missing"})
			continue
		}
		k := key{e.JobID, e.Attempt}
		switch e.Kind {
		case "started":
			if _, ok := started[k]; ok || e.Attempt <= 0 {
				violations = append(violations, Violation{Code: "duplicate_execution", JobID: e.JobID, At: e.At, Message: "duplicate or invalid start attempt"})
			} else {
				started[k] = e.At
				counts[e.JobID]++
			}
		case "completed", "failed":
			if _, ok := started[k]; !ok || terminal[k] != "" {
				violations = append(violations, Violation{Code: "invalid_state_transition", JobID: e.JobID, At: e.At, Message: "terminal event without exactly one running attempt"})
			} else {
				terminal[k] = e.Kind
				terminalAt[k] = e.At
				if e.Kind == "completed" {
					success[e.JobID] = e.At
					accounted[e.JobID] = true
				}
			}
		case "unscheduled":
			accounted[e.JobID] = true
		case "resource_unavailable":
			resourceOutages[e.ResourceID] = append(resourceOutages[e.ResourceID], [2]time.Time{e.At, time.Time{}})
		case "resource_recovered":
			xs := resourceOutages[e.ResourceID]
			if len(xs) > 0 {
				xs[len(xs)-1][1] = e.At
				resourceOutages[e.ResourceID] = xs
			}
		case "external_started":
			if externalStarted[e.JobID] {
				violations = append(violations, Violation{Code: "invalid_state_transition", JobID: e.JobID, At: e.At, Message: "external activity started twice"})
			}
			externalStarted[e.JobID] = true
		case "external_completed":
			if !externalStarted[e.JobID] || externalTerminal[e.JobID] {
				violations = append(violations, Violation{Code: "invalid_state_transition", JobID: e.JobID, At: e.At, Message: "external completion without active reservation"})
			}
			externalTerminal[e.JobID] = true
		case "runtime_overrun":
			if started[k].IsZero() || terminal[k] != "" {
				violations = append(violations, Violation{Code: "invalid_state_transition", JobID: e.JobID, At: e.At, Message: "overrun event outside running attempt"})
			}
		case "waiting":
		default:
			violations = append(violations, Violation{Code: "invalid_state_transition", JobID: e.JobID, At: e.At, Message: "unknown event kind"})
		}
	}
	byRes := map[string][]struct {
		t        time.Time
		delta    int
		external bool
		job      string
	}{}
	perJob := map[string][]Execution{}
	seenExec := map[key]bool{}
	for _, x := range xs {
		if x.JobID == "" || x.Start.IsZero() || !x.Finish.After(x.Start) {
			violations = append(violations, Violation{Code: "invalid_interval", JobID: x.JobID, At: x.Start, Message: "execution interval must be a nonempty half-open interval"})
			continue
		}
		if x.External {
			if !externalStarted[x.JobID] {
				violations = append(violations, Violation{Code: "invalid_state_transition", JobID: x.JobID, At: x.Start, Message: "external execution interval has no arrival event"})
			}
			if !externalTerminal[x.JobID] {
				violations = append(violations, Violation{Code: "premature_resource_release", JobID: x.JobID, At: x.Finish, Message: "external reservation ended without completion event"})
			}
		} else {
			k := key{x.JobID, x.Attempt}
			if seenExec[k] {
				violations = append(violations, Violation{Code: "duplicate_execution", JobID: x.JobID, At: x.Start, Message: "more than one interval for one attempt"})
			}
			seenExec[k] = true
			st, ok := started[k]
			if !ok || !st.Equal(x.Start) {
				violations = append(violations, Violation{Code: "execution_event_mismatch", JobID: x.JobID, At: x.Start, Message: "execution interval has no matching start event"})
			}
			term := terminal[k]
			if term == "" {
				violations = append(violations, Violation{Code: "premature_resource_release", JobID: x.JobID, At: x.Finish, Message: "execution interval ended without confirmed completion or termination"})
			}
			if term != "" {
				if !terminalAt[k].Equal(x.Finish) {
					violations = append(violations, Violation{Code: "premature_resource_release", JobID: x.JobID, At: x.Finish, Message: "resource release does not match confirmed terminal event"})
				}
			}
			perJob[x.JobID] = append(perJob[x.JobID], x)
		}
		for _, q := range x.Requirements {
			if _, ok := caps[q.ResourceID]; !ok || q.Units <= 0 {
				violations = append(violations, Violation{Code: "invalid_requirement", JobID: x.JobID, ResourceID: q.ResourceID, At: x.Start, Message: "unknown resource or nonpositive demand"})
				continue
			}
			byRes[q.ResourceID] = append(byRes[q.ResourceID], struct {
				t        time.Time
				delta    int
				external bool
				job      string
			}{x.Start, q.Units, x.External, x.JobID}, struct {
				t        time.Time
				delta    int
				external bool
				job      string
			}{x.Finish, -q.Units, x.External, x.JobID})
		}
	}
	for _, e := range events {
		if e.Kind == "resource_unavailable" || e.Kind == "resource_recovered" {
			if _, ok := caps[e.ResourceID]; ok {
				byRes[e.ResourceID] = append(byRes[e.ResourceID], struct {
					t        time.Time
					delta    int
					external bool
					job      string
				}{e.At, 0, true, e.ResourceID})
			}
		}
	}
	for id, es := range byRes {
		sort.Slice(es, func(i, j int) bool {
			if es[i].t.Equal(es[j].t) {
				return es[i].delta < es[j].delta
			}
			return es[i].t.Before(es[j].t)
		})
		active, ext := 0, 0
		for _, e := range es {
			active += e.delta
			if e.external {
				ext += e.delta
			}
			cap := caps[id]
			for _, o := range resourceOutages[id] {
				if !e.t.Before(o[0]) && (o[1].IsZero() || e.t.Before(o[1])) {
					cap = 0
				}
			}
			if active > cap {
				code := "scheduler_resource_oversubscription"
				if ext > 0 {
					code = "external_resource_oversubscription"
				}
				if cap == 0 && caps[id] > 0 {
					code = "infrastructure_capacity_reduction"
				}
				violations = append(violations, Violation{Code: code, JobID: e.job, ResourceID: id, At: e.t, Message: "actual execution demand exceeds available concurrency capacity"})
			}
		}
	}
	for id, j := range jobs {
		if j.Required && !accounted[id] {
			violations = append(violations, Violation{Code: "missing_required_job", JobID: id, Message: "required job is neither completed nor explicitly unscheduled"})
		}
		if j.Required {
			runs := perJob[id]
			sort.Slice(runs, func(a, b int) bool { return runs[a].Attempt < runs[b].Attempt })
			for i, x := range runs {
				if x.Attempt != i+1 {
					violations = append(violations, Violation{Code: "invalid_retry", JobID: id, At: x.Start, Message: "attempt numbers must be consecutive"})
				}
				if i > 0 {
					prev := runs[i-1]
					if terminal[key{id, prev.Attempt}] != "failed" || x.Start.Before(prev.Finish) {
						violations = append(violations, Violation{Code: "invalid_retry", JobID: id, At: x.Start, Message: "retry started before prior failure termination"})
					}
				}
				if x.Attempt > 1 && counts[id] < x.Attempt {
					violations = append(violations, Violation{Code: "invalid_retry", JobID: id, At: x.Start, Message: "retry attempt has no preceding attempt"})
				}
			}
			if end, ok := success[id]; ok && end.After(j.Deadline) {
				violations = append(violations, Violation{Code: "deadline_violation", JobID: id, At: end, Message: "actual completion exceeded policy deadline"})
			}
			for _, dep := range j.Dependencies {
				if depEnd, ok := success[dep]; ok {
					for _, x := range runs {
						if x.Start.Before(depEnd) {
							violations = append(violations, Violation{Code: "dependency_violation", JobID: id, At: x.Start, Message: "job started before dependency completed"})
						}
					}
				} else if len(runs) > 0 {
					violations = append(violations, Violation{Code: "dependency_violation", JobID: id, At: runs[0].Start, Message: "dependency did not complete successfully before dependent execution"})
				}
			}
		}
	}
	return violations
}
