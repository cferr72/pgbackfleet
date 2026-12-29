package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/simulation"
	"pgbackfleet/internal/version"
)

func TestDemoDataFlowsThroughDomainAndScreens(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if got := len(d.Config.Clusters); got != 50 {
		t.Fatalf("demo clusters=%d", got)
	}
	if len(d.Records) == 0 || len(d.Report.Targets) == 0 {
		t.Fatal("demo did not load actual metadata/history")
	}
	if len(d.PolicyHistory) == 0 {
		t.Fatal("demo omitted stored historical policy assessments")
	}
	m := NewDatasetModel(d)
	if len(m.Rows) != 150 || !strings.Contains(m.View(), "pgBackFleet  v"+version.Version+"   SYNTHETIC DATA") {
		t.Fatalf("fleet projection missing domain rows: rows=%d", len(m.Rows))
	}
	for _, screen := range []string{"Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"} {
		m.Screen = screen
		if view := m.View(); strings.Contains(view, "placeholder") || strings.Contains(view, "implementation pending") {
			t.Fatalf("%s is still a placeholder: %s", screen, view)
		}
	}
}

func TestBackupTimestampChangesPolicyAndFleetStatus(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	tr := d.Report.Targets[0]
	tr.Observations = append([]metadata.Observation(nil), tr.Observations...)
	for i := range tr.Observations {
		tr.Observations[i].ObservedAt = d.Now
		tr.Observations[i].Backups = append([]metadata.Backup(nil), tr.Observations[i].Backups...)
		for j := range tr.Observations[i].Backups {
			b := &tr.Observations[i].Backups[j]
			if b.Stop != nil {
				stale := b.Stop.Add(-30 * 24 * time.Hour)
				b.Stop = &stale
			}
			if b.Start != nil {
				stale := b.Start.Add(-30 * 24 * time.Hour)
				b.Start = &stale
			}
		}
	}
	tr.Assessments = policy.Evaluate(tr.Target, d.Config.Policies[tr.Target.Policy], tr.Observations, d.Now)
	changed := *d
	changed.Report = d.Report
	changed.Report.Targets = append([]app.TargetReport(nil), d.Report.Targets...)
	changed.Report.Targets[0] = tr
	m := NewDatasetModel(&changed)
	if !strings.Contains(m.View(), "FAIL") {
		t.Fatal("updated full timestamp did not reach fleet policy status")
	}
	found := false
	for _, a := range tr.Assessments {
		if a.Metric == "full_age" && a.State == policy.Fail {
			found = true
		}
	}
	if !found {
		t.Fatal("policy engine did not flag the stale full backup")
	}
}

func TestNextBackupUsesPolicyEvidenceDeadline(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	evidence := now.Add(-2 * time.Hour)
	row := FleetRow{Assessments: []policy.Assessment{{Metric: "latest_backup_age", State: policy.Pass, Required: "12h", EvidenceAt: &evidence}}}
	got := nextBackup(row, &metadata.Observation{}, now)
	if !strings.Contains(got, "QUALIFYING BACKUP due") || !strings.Contains(got, evidence.Add(12*time.Hour).Format("01-02 15:04")) {
		t.Fatalf("recommendation is not derived from policy evidence: %q", got)
	}
}

func TestResourceCapacityChangesScheduleRecommendation(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	s := scheduler.Scenario{Name: "capacity-test", GeneratedAt: now, Horizon: 24 * time.Hour, Resources: []scheduler.Resource{{ID: "shared", Kind: "storage", Capacity: 1}}}
	for i := 0; i < 2; i++ {
		s.Jobs = append(s.Jobs, scheduler.Job{ID: string(rune('a' + i)), ClusterID: "cluster-001", RepositoryID: "repo-1", Type: scheduler.Full, Required: true, Priority: 50, Release: now, Deadline: now.Add(12 * time.Hour), Duration: time.Hour, Requirements: []scheduler.Requirement{{ResourceID: "shared", Units: 1}}})
	}
	serial, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	s.Resources[0].Capacity = 2
	parallel, err := scheduler.Schedule(s, scheduler.EDF)
	if err != nil {
		t.Fatal(err)
	}
	if serial.Decisions[0].Start.Equal(serial.Decisions[1].Start) || !parallel.Decisions[0].Start.Equal(parallel.Decisions[1].Start) {
		t.Fatalf("capacity change did not change recommendation: serial=%+v parallel=%+v", serial.Decisions, parallel.Decisions)
	}
}

func TestHistoryImportChangesHistoryScreenAndEstimate(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	cluster := d.Config.Clusters[0]
	target := d.Config.Targets[0]
	target.SystemID = cluster.SystemID
	target.ClusterCriticality = cluster.Criticality
	fixture := append([]byte(nil), embeddedDefaultFixture...)
	before, err := d.Store.List(context.Background(), d.Config.Fleet.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	old := history.EstimateFromRecords(before, target.ClusterID, "repo-1", "full", d.Now, history.P90, 90*time.Minute, 0)
	if len(before) == 0 || old.Observations == 0 {
		t.Fatal("demo SQLite store has no usable duration evidence")
	}
	_, err = d.Store.Import(context.Background(), history.ImportRequest{FleetID: d.Config.Fleet.ID, Target: target, Data: fixture, ObservedAt: d.Now.Add(-time.Hour), IngestedAt: d.Now, Source: "integration-test", SourceID: "added-observation", SourcePath: "synthetic fixture"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := d.Store.List(context.Background(), d.Config.Fleet.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	newEstimate := history.EstimateFromRecords(after, target.ClusterID, "repo-1", "full", d.Now, history.P90, 90*time.Minute, 0)
	if len(after) <= len(before) || newEstimate.Observations <= old.Observations {
		t.Fatalf("new import not reflected: records=%d/%d samples=%d/%d", len(before), len(after), old.Observations, newEstimate.Observations)
	}
	d.Records = after
	m := NewDatasetModel(d)
	m.Screen = "History"
	view := m.View()
	if !strings.Contains(view, "estimate full") {
		t.Fatal("history screen did not display updated duration estimate")
	}
	m.HistoryAll = true
	m.HistoryFilter = "added-observation"
	m.Focus = 2 // record details are an independent scrollable component
	m.UpdateKey("end")
	if !strings.Contains(m.View(), "added-observation") {
		t.Fatal("history source identifier is not available through horizontal scrolling")
	}
}

func TestHorizonSelectionRecalculatesDomainSchedule(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	short, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	long, err := Calculate(context.Background(), d, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if short.Horizon == long.Horizon || short.Results[3].Plan.HorizonEnd.Equal(long.Results[3].Plan.HorizonEnd) {
		t.Fatal("horizon did not recalculate scheduler plan")
	}
	if err := short.Scenario.Validate(); err != nil {
		t.Fatalf("integrated scheduler scenario invalid: %v", err)
	}
	if len(short.Results) != 11 || !short.Results[3].Simulated || len(short.Results[3].Simulation.Executions) == 0 {
		t.Fatal("scheduler strategies or simulated executions missing")
	}
	wantAlgorithms := []scheduler.Algorithm{scheduler.Cron, scheduler.StaggeredCron, scheduler.FIFO, scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair, scheduler.LeastSlack, scheduler.Weighted}
	for i, algorithm := range wantAlgorithms {
		if short.Results[i].Algorithm != algorithm {
			t.Fatalf("strategy %d is %s, want %s", i, short.Results[i].Algorithm, algorithm)
		}
	}
	if !short.Results[7].Experimental || !strings.Contains(short.Results[7].Description, "80%") {
		t.Fatalf("flexible-target profile is not described as an experimental opt-in: %+v", short.Results[7])
	}
	m.Schedule = &long
	m.Horizon = "7d"
	m.Screen = "Scheduler"
	if !strings.Contains(m.View(), "horizon 7d") {
		t.Fatal("scheduler screen omitted selected recalculated horizon")
	}
}

func TestClusterSelectionScopesBackupHistoryAndScheduler(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Cursor = 0
	selected, _ := m.selectedRow()
	m.Screen = "Backups"
	if !strings.Contains(m.View(), "Cluster "+selected.Cluster) {
		t.Fatal("backup view does not use selected fleet cluster")
	}
	m.Screen = "History"
	for _, x := range m.selectedHistory() {
		if x.ClusterID != selected.Cluster || x.RepositoryID != selected.Repository {
			t.Fatalf("history scope leaked another cluster/repository: %+v", x)
		}
	}
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	m.Schedule = &snap
	m.Screen = "Scheduler"
	if !strings.Contains(m.View(), "selected cluster "+selected.Cluster) {
		t.Fatal("scheduler did not show selected cluster scope")
	}
	m.Screen = "Resources"
	m.ResourceCursor = 0
	m.openResourceJobs()
	if m.Screen != "Scheduler" {
		t.Fatal("resource selection did not navigate to a consuming job")
	}
}

func TestEnterpriseDemoBuildsConsistentDomainRows(t *testing.T) {
	d, err := LoadDemo(250)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if len(d.Config.Clusters) != 250 || len(d.Report.Targets) != 250 || len(d.Records) == 0 {
		t.Fatalf("enterprise demo incomplete: clusters=%d reports=%d records=%d", len(d.Config.Clusters), len(d.Report.Targets), len(d.Records))
	}
	if err := d.Scenario.Validate(); err != nil {
		t.Fatalf("enterprise scenario invalid: %v", err)
	}
	for _, j := range d.Scenario.Jobs {
		if !strings.HasPrefix(j.ClusterID, "cluster-") || !strings.HasPrefix(j.RepositoryID, "repo-") {
			t.Fatalf("scheduler identity not mapped to demo fleet: %+v", j)
		}
	}
}

func TestInvalidMetadataProducesDiagnosticAndGroupingChangesOrder(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	found := false
	repoFailure := false
	for _, x := range d.Diagnostics {
		if x.Source == "metadata" && x.Code == "collection_failed" {
			found = true
		}
		if x.Code == "repository_metadata_error" {
			repoFailure = true
		}
	}
	if !found || !repoFailure {
		t.Fatalf("expected collection and repository diagnostics; collection=%t repository=%t", found, repoFailure)
	}
	if obs := d.Report.Targets[36].Observations; len(obs) > 0 && strings.Contains(observationQuality(obs[0]), "repository status code=1") == false {
		t.Fatal("failed repository status did not reach fleet data-quality warning")
	}
	m := NewDatasetModel(d)
	m.Screen = "Diagnostics"
	m.Filter = "collection_failed"
	if !strings.Contains(m.View(), "collection_failed") {
		t.Fatal("diagnostics screen did not render the metadata collection error")
	}
	m.Filter = ""
	previous := m.Visible()
	m.Group = "site"
	rows := m.Visible()
	for i := 1; i < len(rows); i++ {
		if groupValue(rows[i-1], "site") > groupValue(rows[i], "site") {
			t.Fatal("site group order is not applied")
		}
	}
	if len(previous) != len(rows) {
		t.Fatal("grouping changed row population")
	}
}

func TestCancelledScheduleCannotOverwriteNewerView(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	m.Screen = "Scheduler"
	cmd := m.beginSchedule()
	oldGeneration := m.Generation
	m.cancelSchedule()
	if cmd == nil || m.Generation == oldGeneration {
		t.Fatal("schedule request was not cancellable")
	}
	msg := cmd()
	updated, _ := m.Update(msg)
	result := updated.(Model)
	if result.Schedule != nil {
		t.Fatal("obsolete schedule result overwrote current view")
	}
	result.tasks.shutdown()
}

func TestPITRUnknownEvidenceAndReadOnlyNavigation(t *testing.T) {
	d, err := LoadDemo(50)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	m := NewDatasetModel(d)
	for _, screen := range []string{"Fleet", "Backups", "Scheduler", "Resources", "History", "Policy", "PITR", "Diagnostics"} {
		m.Screen = screen
		view := strings.ToLower(m.View())
		for _, forbidden := range []string{"execute backup", "execute restore", "expire backup", "switch wal", "run pgbackrest check", "modify crontab", "ssh ", "remote command"} {
			if strings.Contains(view, forbidden) {
				t.Fatalf("%s exposes operation %q", screen, forbidden)
			}
		}
	}
	m.Screen = "PITR"
	view := m.View()
	for _, state := range []string{"WAL continuity: NOT EVALUATED", "Repository integrity: NOT VERIFIED", "Recovery demonstrated: NO", "PITR coverage: UNKNOWN"} {
		if !strings.Contains(view, state) {
			t.Fatalf("PITR boundary missing %q", state)
		}
	}
}

func BenchmarkIntegratedDemoStartup50(b *testing.B)  { benchmarkDemoStartup(b, 50) }
func BenchmarkIntegratedDemoStartup250(b *testing.B) { benchmarkDemoStartup(b, 250) }
func benchmarkDemoStartup(b *testing.B, clusters int) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		d, err := LoadDemo(clusters)
		if err != nil {
			b.Fatal(err)
		}
		_ = d.Close()
	}
}

func BenchmarkIntegratedFleetRender50(b *testing.B)  { benchmarkIntegratedFleet(b, 50) }
func BenchmarkIntegratedFleetRender250(b *testing.B) { benchmarkIntegratedFleet(b, 250) }
func benchmarkIntegratedFleet(b *testing.B, clusters int) {
	d, err := LoadDemo(clusters)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	m := NewDatasetModel(d)
	m.Height = 40
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkIntegratedFleetFilterSort50(b *testing.B)  { benchmarkIntegratedFleetFilterSort(b, 50) }
func BenchmarkIntegratedFleetFilterSort250(b *testing.B) { benchmarkIntegratedFleetFilterSort(b, 250) }
func benchmarkIntegratedFleetFilterSort(b *testing.B, clusters int) {
	d, err := LoadDemo(clusters)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	m := NewDatasetModel(d)
	m.Height = 40
	m.Filter = "db01"
	m.Group = "site"
	m.Sort = "cluster"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.Visible()
		_ = m.View()
	}
}

func BenchmarkIntegratedSchedulerResultRender50(b *testing.B) {
	benchmarkSchedulerResultRender(b, 50)
}
func BenchmarkIntegratedSchedulerResultRender250(b *testing.B) {
	benchmarkSchedulerResultRender(b, 250)
}
func benchmarkSchedulerResultRender(b *testing.B, clusters int) {
	d, err := LoadDemo(clusters)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	snapshot, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		b.Fatal(err)
	}
	m := NewDatasetModel(d)
	m.Screen = "Scheduler"
	m.Schedule = &snapshot
	m.Height = 40
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkIntegratedSchedulerCalculation50(b *testing.B)  { benchmarkIntegratedScheduler(b, 50) }
func BenchmarkIntegratedSchedulerCalculation250(b *testing.B) { benchmarkIntegratedScheduler(b, 250) }
func benchmarkIntegratedScheduler(b *testing.B, clusters int) {
	d, err := LoadDemo(clusters)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	b.ReportAllocs()
	b.ResetTimer()
	b.ReportMetric(float64(len(d.Config.Targets)), "targets")
	b.ReportMetric(float64(len(d.Records)), "history")
	b.ReportMetric(24, "horizon_h")
	b.ReportMetric(4, "strategies")
	for i := 0; i < b.N; i++ {
		snapshot, err := Calculate(context.Background(), d, 24*time.Hour)
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(snapshot.Scenario.Jobs)), "jobs")
	}
}

func BenchmarkIntegratedHistoryQuery50(b *testing.B)  { benchmarkHistoryQuery(b, 50) }
func BenchmarkIntegratedHistoryQuery250(b *testing.B) { benchmarkHistoryQuery(b, 250) }
func benchmarkHistoryQuery(b *testing.B, clusters int) {
	d, err := LoadDemo(clusters)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := d.Store.List(context.Background(), d.Config.Fleet.ID, "", ""); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSchedulerSummarySeparatesPlannedAndSimulatedOutcomes(t *testing.T) {
	m := Model{Screen: "Scheduler", Width: 120, Height: 40, Horizon: "24h", Generation: 1, Dataset: &Dataset{Now: time.Now()}}
	m.Schedule = &ScheduleSnapshot{Horizon: 24 * time.Hour, Generation: 1, InputFingerprint: inputFingerprint(m.Dataset), GeneratedAt: time.Now(), Scenario: scheduler.Scenario{GeneratedAt: time.Now(), Horizon: 24 * time.Hour, Resources: []scheduler.Resource{{ID: "r", Capacity: 1}}}, Results: []StrategyResult{{
		Name: "Flexible target · experimental · recommended opt-in", Algorithm: scheduler.FlexibleTarget, Experimental: true, Description: "80% policy interval target",
		Plan: scheduler.Plan{Decisions: []scheduler.Decision{{JobID: "job-a", Scheduled: true}}},
		Validation: []scheduler.Violation{{Code: "projected_policy_interval"}, {Code: "deadline_violation"}, {Code: "missing_required_job"}, {Code: "resource_capacity"}, {Code: "external_reservation_conflict"}},
		Metrics:    scheduler.Metrics{Scheduled: 1, Unscheduled: 2, DeadlineViolations: 5, ResourceViolations: 3},
		Simulation: simulation.Result{Events: []simulation.Event{{JobID: "job-a", Kind: "completed"}}, Executions: []simulation.Execution{{JobID: "job-a", Start: time.Now(), Finish: time.Now().Add(time.Minute)}}, Missed: 4, Validation: []simulation.Violation{{Code: "scheduler_resource_oversubscription"}, {Code: "external_resource_oversubscription"}}},
		Simulated:  true, Jobs: []scheduler.Job{{ID: "job-a", Type: scheduler.Differential, QualifyingBackupType: "full", PotentialEffectiveType: scheduler.Full, EstimateBackupType: scheduler.Full, Duration: time.Minute}},
	}}}
	m.Screen = "Scheduler"
	view := m.View()
	for _, want := range []string{"Planned scheduled jobs=1 · projected policy findings=1", "Planned deadline misses=1 · unscheduled obligations=1 · resource conflicts=2", "Simulated completed jobs=1 · simulated missed obligations=4", "Simulated scheduler conflicts=1 · external/outage conflicts=1", "requested=diff qualifying=full potential-effective=full estimate-type=full"} {
		if !strings.Contains(view, want) {
			t.Errorf("scheduler summary missing %q:\n%s", want, view)
		}
	}
	for _, screen := range []string{"Scheduler", "Resources", "Policy", "Diagnostics"} {
		m.Screen = screen
		view := m.View()
		for _, want := range []string{"Flexible target", "EXPERIMENTAL opt-in", "Duration estimation=", "Projected policy findings=", "Runtime admission is simulated only"} {
			if !strings.Contains(view, want) {
				t.Errorf("%s screen omitted strategy evidence %q:\n%s", screen, want, view)
			}
		}
	}
	m.Schedule.Results[0].Simulated = false
	m.Screen = "Resources"
	view = m.View()
	for _, want := range []string{"Simulated completed jobs=N/A · missed obligations=N/A", "Simulated scheduler conflicts=N/A · external/outage conflicts=N/A"} {
		if !strings.Contains(view, want) {
			t.Errorf("resources summary missing %q:\n%s", want, view)
		}
	}
}

func TestProjectedPolicyIntervalFindingsRemainUnresolvedInMetrics(t *testing.T) {
	metrics := scheduler.Metrics{Scheduled: 1}
	applyPolicyIntervalFindings(&metrics, []scheduler.Violation{{Code: "projected_policy_interval", JobID: "daily/02"}})
	if metrics.Scheduled != 0 || metrics.Unscheduled != 1 || metrics.DeadlineViolations != 1 {
		t.Fatalf("invalid projected recurrence disappeared from summary metrics: %+v", metrics)
	}
}

func TestConfiguredFleetSchedulingUsesConfiguredPolicyAndHistory(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	capacity := 2
	c := config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "real-fleet"}, Hosts: []config.Host{{ID: "exec"}}, Clusters: []config.Cluster{{ID: "cluster", HostID: "exec"}}, Targets: []config.Target{{ID: "target", HostID: "exec", ClusterID: "cluster", SystemID: "sys", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "daily", Repositories: []config.Repository{{ID: "repo", Index: 1, ResourceGroups: []string{"storage"}}}}}, Policies: map[string]config.Policy{"daily": {FullMaxAge: "24h", FallbackDuration: "2h"}}, ResourceGroups: []config.ResourceGroup{{ID: "storage", Kind: "storage", Capacity: &capacity, PhysicalID: "san"}}}
	completed := now.Add(-3 * time.Hour)
	ok := false
	d := &Dataset{Config: c, Now: now, Records: []history.Record{{FleetID: "real-fleet", TargetID: "target", ClusterID: "cluster", SystemID: "sys", PGVersion: "17", RepositoryID: "repo", BackupID: "backup-1", BackupType: "full", CompletedAt: &completed, Duration: time.Hour, ObservedAt: now, ErrorValue: &ok, Source: "operator-json", SourceID: "obs-1", CollectionState: "VALUE"}}}
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Scenario.Jobs) != 1 || snap.Scenario.Jobs[0].Deadline != completed.Add(24*time.Hour) {
		t.Fatalf("configured policy/history not reflected: %+v", snap.Scenario.Jobs)
	}
	if !snap.Results[3].Simulated || snap.Results[3].SimulationBasis != "configured duration estimates; not measured execution" {
		t.Fatalf("simulation provenance missing: %+v", snap.Results[3])
	}
}
