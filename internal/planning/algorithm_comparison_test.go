package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

// comparedAlgorithms are the candidates named by OP-8 in docs/open-points.md.
var comparedAlgorithms = []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF, scheduler.FlexibleTarget}

var comparedOverruns = []int{0, 10, 25, 50}

// comparisonRow describes one plan replayed with every backup running
// OverrunPercent longer than its estimate. Starts stay where the plan put them,
// except that a backup never starts before the previous one has finished.
type comparisonRow struct {
	Algorithm         scheduler.Algorithm `json:"algorithm"`
	OverrunPercent    int                 `json:"overrun_percent"`
	Required          int                 `json:"required"`
	Unscheduled       int                 `json:"unscheduled"`
	DeadlineMisses    int                 `json:"deadline_misses"`
	PolicyFindings    int                 `json:"policy_findings"`
	UncoveredSeconds  int64               `json:"uncovered_seconds"`
	ResourceConflicts int                 `json:"resource_conflicts"`
	OtherFindings     map[string]int      `json:"other_findings,omitempty"`
}

func replayWithOverrun(s scheduler.Scenario, plan scheduler.Plan, percent int) scheduler.Plan {
	decisions := make(map[string]scheduler.Decision, len(plan.Decisions))
	for _, d := range plan.Decisions {
		decisions[d.JobID] = d
	}
	out := scheduler.Plan{Algorithm: plan.Algorithm, GeneratedAt: plan.GeneratedAt, HorizonEnd: plan.HorizonEnd}
	finishes := map[string]time.Time{}
	// Build appends the occurrences of an obligation in order, so each
	// dependency comes before its dependent.
	for _, job := range s.Jobs {
		d, ok := decisions[job.ID]
		if !ok {
			continue
		}
		if d.Scheduled {
			for _, dependency := range job.Dependencies {
				if finishes[dependency].After(d.Start) {
					d.Start = finishes[dependency]
				}
			}
			d.Finish = d.Start.Add(job.Duration * time.Duration(100+percent) / 100)
			finishes[job.ID] = d.Finish
		}
		out.Decisions = append(out.Decisions, d)
	}
	return out
}

// uncoveredTime adds up the time in which an obligation has no completion
// newer than its policy interval, including the tail up to the horizon.
func uncoveredTime(s scheduler.Scenario, plan scheduler.Plan) time.Duration {
	finishes := map[string]time.Time{}
	for _, d := range plan.Decisions {
		if d.Scheduled {
			finishes[d.JobID] = d.Finish
		}
	}
	type state struct {
		anchor   time.Time
		interval time.Duration
	}
	obligations := map[string]state{}
	var total time.Duration
	for _, job := range s.Jobs {
		current, seen := obligations[job.ObligationID]
		if !seen {
			current = state{job.PreviousCompletionAt, job.MaxCompletionInterval}
		}
		if finish, ok := finishes[job.ID]; ok {
			if gap := finish.Sub(current.anchor) - current.interval; gap > 0 {
				total += gap
			}
			current.anchor = finish
		}
		obligations[job.ObligationID] = current
	}
	end := s.GeneratedAt.Add(s.Horizon)
	for _, current := range obligations {
		if gap := end.Sub(current.anchor) - current.interval; gap > 0 {
			total += gap
		}
	}
	return total
}

func compareAlgorithms(t *testing.T, s scheduler.Scenario) []comparisonRow {
	t.Helper()
	rows := []comparisonRow{}
	for _, algorithm := range comparedAlgorithms {
		plan, err := scheduler.ScheduleContext(context.Background(), s, algorithm)
		if err != nil {
			t.Fatalf("%s: %v", algorithm, err)
		}
		for _, percent := range comparedOverruns {
			replayed := replayWithOverrun(s, plan, percent)
			row := comparisonRow{Algorithm: algorithm, OverrunPercent: percent, UncoveredSeconds: int64(uncoveredTime(s, replayed) / time.Second), OtherFindings: map[string]int{}}
			for _, job := range s.Jobs {
				if job.Required {
					row.Required++
				}
			}
			for _, finding := range scheduler.Validate(s, replayed) {
				switch finding.Code {
				case "missing_required_job":
					row.Unscheduled++
				case "deadline_violation":
					row.DeadlineMisses++
				case "projected_policy_interval":
					row.PolicyFindings++
				case "resource_capacity", "external_reservation_conflict":
					row.ResourceConflicts++
				default:
					row.OtherFindings[finding.Code]++
				}
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// variedFleet builds a configured fleet and a generated history with mixed
// policy intervals and durations. It is not collected evidence: it exercises
// the configured planning path where the lab history is too uniform.
//
// maxAge is the largest age of the latest backup, as a fraction of its policy
// interval. With 1, a few first deadlines are too close for any algorithm.
func variedFleet(targets int, seed int64, asOf time.Time, maxAge float64) (config.Config, []history.Record) {
	rng := rand.New(rand.NewSource(seed))
	hosts, repos := maxOf(2, targets/10), maxOf(2, targets/25)
	c := config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "fleet"}, Resources: map[string]config.ResourceCapacity{}, Policies: map[string]config.Policy{}}
	intervals := []time.Duration{24 * time.Hour, 48 * time.Hour, 72 * time.Hour, 168 * time.Hour}
	for _, interval := range intervals {
		c.Policies[interval.String()] = config.Policy{FullMaxAge: interval.String(), ObservationMaxAge: "48h", TimeZone: "UTC", Estimator: "p90", FallbackDuration: "1h"}
	}
	// Weekly backups may only run at night.
	c.BackupWindows = []config.BackupWindow{{Policy: intervals[3].String(), Start: "20:00", End: "08:00"}}
	for i := 0; i < hosts; i++ {
		id := fmt.Sprintf("host-%03d", i)
		c.Hosts = append(c.Hosts, config.Host{ID: id, ResourceGroups: []string{id}})
		c.Resources[id] = config.ResourceCapacity{Capacity: 1, Kind: "host", PhysicalID: id}
	}
	for i := 0; i < repos; i++ {
		id := fmt.Sprintf("repo-%03d", i)
		c.Resources[id] = config.ResourceCapacity{Capacity: 2, Kind: "storage", PhysicalID: id}
	}
	records := []history.Record{}
	for i := 0; i < targets; i++ {
		id, cluster := fmt.Sprintf("target-%04d", i), fmt.Sprintf("cluster-%04d", i)
		host, repo := fmt.Sprintf("host-%03d", i%hosts), fmt.Sprintf("repo-%03d", rng.Intn(repos))
		interval := intervals[rng.Intn(len(intervals))]
		c.Clusters = append(c.Clusters, config.Cluster{ID: cluster, HostID: host, SystemID: "12345"})
		c.Targets = append(c.Targets, config.Target{ID: id, HostID: host, ClusterID: cluster, Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: interval.String(), SystemID: "12345", Repositories: []config.Repository{{ID: repo, Index: 1, ResourceGroups: []string{repo}}}})
		// Log-normal typical duration: median 40 minutes, from 5 minutes to 6 hours.
		typical := math.Min(360, math.Max(5, 40*math.Exp(rng.NormFloat64())))
		completed := asOf.Add(-time.Duration(rng.Float64() * maxAge * float64(interval))).Truncate(time.Second)
		for n := 0; n < 8; n++ {
			at := completed.Add(-time.Duration(n) * interval)
			duration := time.Duration(typical * (0.75 + rng.Float64()/2) * float64(time.Minute)).Truncate(time.Second)
			record := successfulRecord(repo, "full", at, asOf)
			record.TargetID, record.ClusterID, record.Duration = id, cluster, duration
			record.StartedAt = ptr(at.Add(-duration))
			record.BackupID = fmt.Sprintf("%s-full-%02d", id, n)
			records = append(records, record)
		}
	}
	return c, records
}

func maxOf(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func mustBuild(t *testing.T, c config.Config, records []history.Record, asOf time.Time) scheduler.Scenario {
	t.Helper()
	s, issues, err := Build(c, records, asOf, 30*24*time.Hour)
	if err != nil || len(issues) != 0 || len(s.Jobs) == 0 {
		t.Fatalf("scenario is not usable: jobs=%d issues=%d first=%+v err=%v", len(s.Jobs), len(issues), firstIssue(issues), err)
	}
	return s
}

func firstIssue(issues []Issue) Issue {
	if len(issues) == 0 {
		return Issue{}
	}
	return issues[0]
}

func TestReplayWithOverrunDelaysDependentsAndMeasuresGaps(t *testing.T) {
	base := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	job := scheduler.Job{ID: "a/01", ObligationID: "a", Occurrence: 1, PreviousCompletionAt: base, MaxCompletionInterval: 10 * time.Hour, Required: true, Release: base, Deadline: base.Add(10 * time.Hour), Duration: 2 * time.Hour}
	next := job
	next.ID, next.Occurrence, next.PreviousCompletionAt, next.Deadline, next.Dependencies = "a/02", 2, time.Time{}, base.Add(20*time.Hour), []string{"a/01"}
	s := scheduler.Scenario{GeneratedAt: base, Horizon: 24 * time.Hour, Jobs: []scheduler.Job{job, next}}
	plan := scheduler.Plan{Decisions: []scheduler.Decision{
		{JobID: "a/01", Scheduled: true, Start: base.Add(8 * time.Hour), Finish: base.Add(10 * time.Hour)},
		{JobID: "a/02", Scheduled: true, Start: base.Add(10 * time.Hour), Finish: base.Add(12 * time.Hour)},
	}}
	// Nominal: only the tail is uncovered, from hour 22 to hour 24.
	if got := uncoveredTime(s, replayWithOverrun(s, plan, 0)); got != 2*time.Hour {
		t.Fatalf("nominal uncovered time = %s, want 2h", got)
	}
	replayed := replayWithOverrun(s, plan, 50)
	if got := replayed.Decisions[1].Start; !got.Equal(base.Add(11 * time.Hour)) {
		t.Fatalf("dependent starts at %s, want hour 11", got)
	}
	// Overrun: the first backup ends one hour late, the second ends at hour 14.
	if got := uncoveredTime(s, replayed); got != time.Hour {
		t.Fatalf("overrun uncovered time = %s, want 1h", got)
	}
}

func TestComparedAlgorithmsOnVariedConfiguredHistory(t *testing.T) {
	asOf := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	c, records := variedFleet(24, 20261230, asOf, 0.7)
	s := mustBuild(t, c, records, asOf)
	intervals, durations := map[time.Duration]bool{}, map[time.Duration]bool{}
	for _, job := range s.Jobs {
		intervals[job.MaxCompletionInterval], durations[job.Duration] = true, true
	}
	if len(intervals) < 3 || len(durations) < 12 {
		t.Fatalf("history is not varied: %d intervals, %d durations", len(intervals), len(durations))
	}
	rows := compareAlgorithms(t, s)
	for _, row := range rows {
		if row.OverrunPercent == 0 && (row.ResourceConflicts != 0 || len(row.OtherFindings) != 0) {
			t.Errorf("%s breaks hard constraints without overruns: %+v", row.Algorithm, row)
		}
	}
	// ADR 0012: flexible-target may not be worse than EDF.
	for i := range comparedOverruns {
		edf, flexible := rows[i], rows[2*len(comparedOverruns)+i]
		if edf.Algorithm != scheduler.EDF || flexible.Algorithm != scheduler.FlexibleTarget {
			t.Fatalf("unexpected row order: %s, %s", edf.Algorithm, flexible.Algorithm)
		}
		if flexible.Unscheduled > edf.Unscheduled || flexible.DeadlineMisses > edf.DeadlineMisses || flexible.PolicyFindings > edf.PolicyFindings || flexible.UncoveredSeconds >= edf.UncoveredSeconds {
			t.Errorf("flexible-target is worse than EDF at +%d%%:\n%+v\n%+v", edf.OverrunPercent, flexible, edf)
		}
	}
	again := compareAlgorithms(t, mustBuild(t, c, records, asOf))
	if a, b := mustJSON(t, rows), mustJSON(t, again); a != b {
		t.Fatalf("comparison is not repeatable:\n%s\n%s", a, b)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestOP8ConfiguredHistoryReport prints the OP-8 comparison as JSON lines. It
// opens the history read-only; give it a copy and not a live database.
func TestOP8ConfiguredHistoryReport(t *testing.T) {
	configPath, historyPath, rawAsOf := os.Getenv("PG_BACKFLEET_OP8_CONFIG"), os.Getenv("PG_BACKFLEET_OP8_HISTORY"), os.Getenv("PG_BACKFLEET_OP8_AS_OF")
	if configPath == "" || historyPath == "" || rawAsOf == "" {
		t.Skip("set PG_BACKFLEET_OP8_CONFIG, PG_BACKFLEET_OP8_HISTORY and PG_BACKFLEET_OP8_AS_OF to compare algorithms on a collected history")
	}
	asOf, err := time.Parse(time.RFC3339, rawAsOf)
	if err != nil {
		t.Fatal(err)
	}
	asOf = asOf.UTC()
	c, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := history.OpenReadOnly(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	records, err := store.ListForPlanning(context.Background(), c.Fleet.ID, asOf)
	_ = store.Close()
	if err != nil {
		t.Fatal(err)
	}
	report := func(source string, s scheduler.Scenario) {
		for _, row := range compareAlgorithms(t, s) {
			fmt.Println(mustJSON(t, struct {
				Source string `json:"source"`
				comparisonRow
			}{source, row}))
		}
	}
	report("collected", mustBuild(t, c, records, asOf))
	for _, maxAge := range []float64{1, 0.7} {
		for seed := int64(20261230); seed < 20261240; seed++ {
			c, records := variedFleet(250, seed, asOf, maxAge)
			report(fmt.Sprintf("generated-age%.1f-%d", maxAge, seed), mustBuild(t, c, records, asOf))
		}
	}
}
