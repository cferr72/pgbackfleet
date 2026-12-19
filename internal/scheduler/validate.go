package scheduler

import (
	"fmt"
	"sort"
	"time"
)

// Validate independently audits an output plan. Equal endpoints do not
// overlap: execution intervals use [start,finish), so a job may begin exactly
// when another finishes.
func Validate(s Scenario, p Plan) []Violation {
	var v []Violation
	resources := map[string]Resource{}
	for _, r := range s.Resources {
		resources[r.ID] = r
	}
	jobs := map[string]Job{}
	for _, j := range s.Jobs {
		if _, ok := jobs[j.ID]; ok {
			v = append(v, Violation{Code: "duplicate_job_identity", JobID: j.ID, Message: "scenario contains duplicate identity"})
		}
		jobs[j.ID] = j
	}
	seen := map[string]Decision{}
	counts := map[string]int{}
	for _, d := range p.Decisions {
		seen[d.JobID] = d
	}
	for _, d := range p.Decisions {
		counts[d.JobID]++
		j, known := jobs[d.JobID]
		if !known {
			v = append(v, Violation{Code: "unknown_job", JobID: d.JobID, Message: "decision has no corresponding input job"})
			continue
		}
		if counts[d.JobID] > 1 {
			v = append(v, Violation{Code: "duplicate_scheduling", JobID: d.JobID, Message: "job appears more than once"})
		}
		if !d.Scheduled {
			if j.Required {
				v = append(v, Violation{Code: "missing_required_job", JobID: j.ID, Message: "required obligation is explicitly unscheduled"})
			}
			continue
		}
		if d.Start.IsZero() || d.Finish.IsZero() || !d.Finish.After(d.Start) {
			v = append(v, Violation{Code: "invalid_timestamps", JobID: j.ID, Message: "scheduled interval must have positive duration"})
			continue
		}
		if d.Start.Location() != time.UTC || d.Finish.Location() != time.UTC {
			v = append(v, Violation{Code: "non_utc", JobID: j.ID, Message: "schedule timestamps must be UTC"})
		}
		if d.Start.Before(j.Release) {
			v = append(v, Violation{Code: "release_violation", JobID: j.ID, Message: "job starts before release time"})
		}
		if d.Start.Before(s.GeneratedAt.UTC()) || d.Finish.After(horizonEnd(s)) {
			v = append(v, Violation{Code: "horizon_violation", JobID: j.ID, Message: "execution interval is outside planning horizon"})
		}
		if !withinWindow(d.Start, d.Finish, j.Windows) {
			v = append(v, Violation{Code: "window_violation", JobID: j.ID, Message: "execution interval is outside allowed windows"})
		}
		if overlapsBlackout(d.Start, d.Finish, j.Blackouts) {
			v = append(v, Violation{Code: "blackout_violation", JobID: j.ID, Message: "execution interval overlaps blackout"})
		}
		if d.Finish.After(j.Deadline) {
			v = append(v, Violation{Code: "deadline_violation", JobID: j.ID, Message: "estimated completion exceeds deadline"})
		}
		for _, q := range j.Requirements {
			if _, ok := resources[q.ResourceID]; !ok {
				v = append(v, Violation{Code: "unknown_resource", JobID: j.ID, ResourceID: q.ResourceID, Message: "job references unknown resource"})
			}
		}
		for _, dep := range j.Dependencies {
			dd, ok := seen[dep]
			if !ok || !dd.Scheduled || d.Start.Before(dd.Finish) {
				v = append(v, Violation{Code: "dependency_violation", JobID: j.ID, Message: "dependency is absent, unscheduled or finishes after dependent starts"})
			}
		}
	}
	for _, j := range s.Jobs {
		if j.Required {
			if _, ok := seen[j.ID]; !ok {
				v = append(v, Violation{Code: "missing_required_job", JobID: j.ID, Message: "required input job has no decision"})
			}
		}
	}
	byObligation := map[string][]Job{}
	for _, j := range s.Jobs {
		if j.ObligationID != "" && j.MaxCompletionInterval > 0 {
			byObligation[j.ObligationID] = append(byObligation[j.ObligationID], j)
		}
	}
	obligationIDs := make([]string, 0, len(byObligation))
	for id := range byObligation {
		obligationIDs = append(obligationIDs, id)
	}
	sort.Strings(obligationIDs)
	for _, id := range obligationIDs {
		occurrences := byObligation[id]
		sort.Slice(occurrences, func(i, j int) bool {
			if occurrences[i].Occurrence != occurrences[j].Occurrence {
				return occurrences[i].Occurrence < occurrences[j].Occurrence
			}
			return occurrences[i].ID < occurrences[j].ID
		})
		var previousFinish time.Time
		for i, j := range occurrences {
			if i > 0 && j.Occurrence != occurrences[i-1].Occurrence+1 {
				v = append(v, Violation{Code: "projected_policy_interval", JobID: j.ID, Message: "projected occurrence sequence has a missing obligation"})
			}
			d, ok := seen[j.ID]
			if !ok || !d.Scheduled {
				v = append(v, Violation{Code: "projected_policy_interval", JobID: j.ID, Message: "required projected occurrence is missing, unscheduled or unresolved"})
				previousFinish = time.Time{}
				continue
			}
			anchor := j.PreviousCompletionAt
			if i > 0 {
				anchor = previousFinish
			}
			if !anchor.IsZero() && d.Finish.Sub(anchor) > j.MaxCompletionInterval {
				v = append(v, Violation{Code: "projected_policy_interval", JobID: j.ID, Message: "projected completion-to-completion gap exceeds the policy interval"})
			}
			if i > 0 && anchor.IsZero() {
				v = append(v, Violation{Code: "projected_policy_interval", JobID: j.ID, Message: "projected completion depends on an unresolved prior occurrence"})
			}
			previousFinish = d.Finish
		}
		if len(occurrences) > 0 && !previousFinish.IsZero() {
			last := occurrences[len(occurrences)-1]
			if horizonEnd(s).Sub(previousFinish) > last.MaxCompletionInterval {
				v = append(v, Violation{Code: "projected_policy_interval", JobID: last.ID, Message: "projected policy interval remains uncovered at the planning horizon"})
			}
		}
	}
	type use struct {
		start, end time.Time
		units      int
		job        string
	}
	by := map[string][]use{}
	for id, d := range seen {
		if !d.Scheduled {
			continue
		}
		j := jobs[id]
		for _, q := range j.Requirements {
			by[q.ResourceID] = append(by[q.ResourceID], use{d.Start, d.Finish, q.Units, id})
		}
	}
	for _, r := range s.Reservations {
		for _, q := range r.Requirements {
			by[q.ResourceID] = append(by[q.ResourceID], use{r.Start.UTC(), r.End.UTC(), q.Units, "external:" + r.ID})
		}
	}
	for id, uses := range by {
		cap, ok := resources[id]
		if !ok {
			continue
		}
		points := []struct {
			t     time.Time
			delta int
			job   string
		}{}
		for _, u := range uses {
			points = append(points, struct {
				t     time.Time
				delta int
				job   string
			}{u.start, u.units, u.job}, struct {
				t     time.Time
				delta int
				job   string
			}{u.end, -u.units, u.job})
		}
		sort.Slice(points, func(i, j int) bool {
			if points[i].t.Equal(points[j].t) {
				if points[i].delta != points[j].delta {
					return points[i].delta < points[j].delta
				}
				return points[i].job < points[j].job
			}
			return points[i].t.Before(points[j].t)
		})
		active, external := 0, 0
		lastJob := ""
		for _, x := range points {
			active += x.delta
			if len(x.job) >= 9 && x.job[:9] == "external:" {
				external += x.delta
			}
			lastJob = x.job
			if active > cap.Capacity {
				code := "resource_capacity"
				if external > 0 {
					code = "external_reservation_conflict"
				}
				v = append(v, Violation{Code: code, JobID: lastJob, ResourceID: id, Message: fmt.Sprintf("%d units active over capacity %d", active, cap.Capacity)})
			}
		}
	}
	sort.Slice(v, func(i, j int) bool {
		if v[i].Code != v[j].Code {
			return v[i].Code < v[j].Code
		}
		if v[i].JobID != v[j].JobID {
			return v[i].JobID < v[j].JobID
		}
		if v[i].ResourceID != v[j].ResourceID {
			return v[i].ResourceID < v[j].ResourceID
		}
		return v[i].Message < v[j].Message
	})
	return v
}
