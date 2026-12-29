package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"pgbackfleet/internal/app"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
	"pgbackfleet/internal/version"
	"strings"
	"testing"
	"time"
)

func commandFiles(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	out, e := os.CreateTemp(t.TempDir(), "out")
	if e != nil {
		t.Fatal(e)
	}
	err, e := os.CreateTemp(t.TempDir(), "err")
	if e != nil {
		t.Fatal(e)
	}
	return out, err
}

func TestScheduleCLIDisplaysExactDeadlinePlannerStatus(t *testing.T) {
	out, _ := commandFiles(t)
	deadline := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	renderDecision(out, scheduler.Decision{JobID: "exact", Status: "SCHEDULED", Scheduled: true, Start: deadline.Add(-time.Hour), Finish: deadline, Deadline: deadline})
	out.Seek(0, 0)
	text, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "Status: SCHEDULED") || strings.Contains(string(text), "OVERDUE") {
		t.Fatalf("CLI changed the planner's exact-deadline status: %s", text)
	}
}
func TestVersionAndFixtureStatusJSON(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"version"}, out, err); code != 0 {
		t.Fatalf("version exit %d", code)
	}
	out.Seek(0, 0)
	buf, _ := os.ReadFile(out.Name())
	if strings.TrimSpace(string(buf)) != version.Version {
		t.Fatalf("version output %q", buf)
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "fleet.yaml")
	content := `schema_version: 1
fleet: {id: fleet}
sites: [{id: site}]
hosts: [{id: host, site_id: site}]
clusters: [{id: cluster, host_id: host, system_id: "7719908104412958852", criticality: critical}]
targets:
 - id: target
   execution_host: host
   cluster_id: cluster
   stanza: demo
   config_path: /synthetic/pgbackrest.conf
   policy: critical
   repositories: [{id: east, pgbackrest_index: 1}]
policies:
 critical: {full_max_age: 999999h, latest_backup_max_age: 999999h, required_repositories: [east], criticality: critical, full_satisfies_latest: true}
`
	if e := os.WriteFile(cfg, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
	fixture := "../../testdata/fixtures/pgbackrest-2.60.1-info-all.json"
	out, err = commandFiles(t)
	if code := run([]string{"status", "--config", cfg, "--fixture", fixture, "--json"}, out, err); code != 0 {
		t.Fatalf("status exit %d: %s", code, readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var report app.Report
	if e := json.NewDecoder(out).Decode(&report); e != nil {
		t.Fatal(e)
	}
	if len(report.Targets) != 1 || report.Targets[0].State != "PASS" {
		t.Fatalf("unexpected status report: %+v", report.Targets)
	}
}

func TestCollectContextCancellationReturnsPromptUnknownReport(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.Mkdir(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	ssh := filepath.Join(binDir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nsleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := filepath.Join(root, "fleet.yaml")
	config := `schema_version: 2
fleet: {id: cancel-test}
hosts: [{id: host-a, address: host.invalid, transport: ssh, user: collector}]
clusters: [{id: cluster-a, host_id: host-a}]
targets:
  - id: target-a
    execution_host: host-a
    cluster_id: cluster-a
    stanza: main
    config_path: /etc/pgbackrest.conf
    policy: p
    repositories: [{id: repo-a, pgbackrest_index: 1}]
policies: {p: {}}
`
	if err := os.WriteFile(cfg, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr := commandFiles(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	started := time.Now()
	go func() {
		done <- runContext(ctx, []string{"collect", "--config", cfg, "--json", "--target-timeout", "20s"}, out, stderr)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	var code int
	select {
	case code = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("collection did not stop promptly after cancellation")
	}
	if elapsed := time.Since(started); elapsed >= 2*time.Second {
		t.Fatalf("cancellation latency was excessive: %s", elapsed)
	}
	if code != 3 {
		t.Fatalf("cancelled incomplete collection should return UNKNOWN (3), got %d", code)
	}
	if _, err := out.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var report app.Report
	if err := json.NewDecoder(out).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if !report.Cancelled || len(report.CollectionErrors) == 0 {
		t.Fatalf("cancelled collection lost its unresolved report: %+v", report)
	}
}

func TestPeriodicRefreshRequiresLiveModeAndPositiveInterval(t *testing.T) {
	for _, args := range [][]string{{"--refresh-interval", "1m"}, {"--live", "--config", "ignored.yaml", "--refresh-interval", "0s"}, {"--live", "--config", "ignored.yaml", "--refresh-interval", "invalid"}} {
		out, errOut := commandFiles(t)
		if code := runTUI(args, out, errOut); code == 0 {
			t.Fatalf("invalid periodic refresh args accepted: %v", args)
		}
	}
}

func TestPhaseAwareVersionPreservesLegacyOutput(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"version"}, out, err); code != 0 {
		t.Fatal(code)
	}
	out.Seek(0, 0)
	legacy, _ := os.ReadFile(out.Name())
	if strings.TrimSpace(string(legacy)) != version.Version {
		t.Fatalf("legacy output changed: %s", legacy)
	}
	out, err = commandFiles(t)
	compatOut, compatErr := commandFiles(t)
	if code := run([]string{"version", "--compat"}, compatOut, compatErr); code != 0 {
		t.Fatal(code)
	}
	compatOut.Seek(0, 0)
	compat, _ := os.ReadFile(compatOut.Name())
	if strings.TrimSpace(string(compat)) != "0.1.0-phase1" {
		t.Fatalf("compatibility version: %s", compat)
	}
	out, err = commandFiles(t)
	if code := run([]string{"version", "--details"}, out, err); code != 0 {
		t.Fatal(code)
	}
	out.Seek(0, 0)
	var details map[string]any
	if e := json.NewDecoder(out).Decode(&details); e != nil {
		t.Fatal(e)
	}
	if details["implemented_phase"] != float64(6) {
		t.Fatalf("phase details: %v", details)
	}
	if details["module_go_version"] != "1.26.12" {
		t.Fatalf("module Go minimum details: %v", details)
	}
}

func TestHistoryImportEstimateAndCheckCLI(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "history.db")
	base := []string{"history", "import", "--database", db, "--config", "../../docs/examples/pgbackfleet.example.yaml", "--target", "demo-main", "--file", "../../testdata/fixtures/default.json", "--observed-at", "2026-12-16T15:00:00Z"}
	out, err := commandFiles(t)
	if code := run(base, out, err); code != 0 {
		t.Fatalf("import: %s", readFile(t, err.Name()))
	}
	out, err = commandFiles(t)
	if code := run([]string{"history", "list", "--database", db, "--cluster", "cluster01", "--repository", "repo-east", "--json"}, out, err); code != 0 {
		t.Fatalf("list: %s", readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var rows []map[string]any
	if e := json.NewDecoder(out).Decode(&rows); e != nil {
		t.Fatal(e)
	}
	if len(rows) == 0 {
		t.Fatal("history list empty")
	}
	out, err = commandFiles(t)
	if code := run([]string{"estimate", "--database", db, "--fleet", "lab-fleet", "--cluster", "cluster01", "--repository", "repo-east", "--type", "full", "--json"}, out, err); code != 0 {
		t.Fatalf("estimate: %s", readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var estimate map[string]any
	if e := json.NewDecoder(out).Decode(&estimate); e != nil {
		t.Fatal(e)
	}
	if estimate["evidence_quality"] == "none" {
		t.Fatalf("imported data not used: %v", estimate)
	}
	for _, method := range []string{"p80", "p90", "p95", "adaptive"} {
		out, err = commandFiles(t)
		args := []string{"estimate", "--database", db, "--fleet", "lab-fleet", "--cluster", "cluster01", "--repository", "repo-east", "--type", "full", "--method", method, "--json"}
		if code := run(args, out, err); code != 0 {
			t.Fatalf("estimate method %s: %s", method, readFile(t, err.Name()))
		}
		out.Seek(0, 0)
		var result map[string]any
		if e := json.NewDecoder(out).Decode(&result); e != nil {
			t.Fatal(e)
		}
		if result["method"] != method && !(method == "adaptive" && result["method"] == "conservative_fallback") {
			t.Fatalf("estimate method %s was not applied: %v", method, result)
		}
		if result["reserved_duration_ns"] == nil || result["duration_ns"] == nil {
			t.Fatalf("estimate method %s omitted expected/reserved duration fields: %v", method, result)
		}
	}
	out, err = commandFiles(t)
	if code := run([]string{"history", "check", "--database", db}, out, err); code != 0 {
		t.Fatalf("integrity check: %s", readFile(t, err.Name()))
	}
}

// Without --config, schedule takes the durations of a scenario from the history.
func TestScheduleScenarioUsesHistoryEstimates(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "history.db")
	for _, observed := range []string{"2026-12-16T15:00:00Z", "2026-12-16T16:00:00Z"} {
		out, err := commandFiles(t)
		if code := run([]string{"history", "import", "--database", db, "--config", "../../docs/examples/pgbackfleet.example.yaml", "--target", "demo-main", "--file", "../../testdata/fixtures/default.json", "--observed-at", observed}, out, err); code != 0 {
			t.Fatalf("import: %s", readFile(t, err.Name()))
		}
	}
	at := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	raw, e := json.Marshal(scheduler.Scenario{Name: "history", GeneratedAt: at, Horizon: 24 * time.Hour,
		Resources: []scheduler.Resource{{ID: "pool", Kind: "repository", Capacity: 1}},
		Jobs:      []scheduler.Job{{ID: "job", ClusterID: "cluster01", ExecutionHostID: "host", Stanza: "main", RepositoryID: "repo-east", Type: scheduler.Full, Release: at, Deadline: at.Add(23 * time.Hour), Duration: 9 * time.Hour, Requirements: []scheduler.Requirement{{ResourceID: "pool", Units: 1}}}}})
	if e != nil {
		t.Fatal(e)
	}
	scenario := filepath.Join(dir, "scenario.json")
	if e := os.WriteFile(scenario, raw, 0600); e != nil {
		t.Fatal(e)
	}
	decode := func(args []string, value any) {
		t.Helper()
		out, err := commandFiles(t)
		if code := run(args, out, err); code != 0 {
			t.Fatalf("%v: %s", args, readFile(t, err.Name()))
		}
		if e := json.Unmarshal([]byte(readFile(t, out.Name())), value); e != nil {
			t.Fatal(e)
		}
	}
	var want history.Estimate
	decode([]string{"estimate", "--database", db, "--fleet", "lab-fleet", "--cluster", "cluster01", "--repository", "repo-east", "--type", "full", "--as-of", at.Format(time.RFC3339), "--json"}, &want)
	var got comparison
	decode([]string{"schedule", "recommend", "--scenario", scenario, "--history", db, "--fleet", "lab-fleet", "--json"}, &got)
	if want.Observations == 0 || len(got.Plan.Decisions) != 1 {
		t.Fatalf("weak fixture: estimate %+v, plan %+v", want, got.Plan)
	}
	if d := got.Plan.Decisions[0]; d.EstimatedDuration != want.Duration || d.EstimateEvidence != want.Observations {
		t.Fatalf("schedule used %s from %d observations, estimate gives %s from %d", d.EstimatedDuration, d.EstimateEvidence, want.Duration, want.Observations)
	}
}

func TestAdaptiveUnconstrainedCronMeasuresRuntimeConflicts(t *testing.T) {
	s, e := loadScenario("medium", 20261216, 7*24*time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	p, e := scheduler.Schedule(s, scheduler.Cron)
	if e != nil {
		t.Fatal(e)
	}
	m := scheduler.Measure(s, p, nil)
	if m.ResourceViolations == 0 {
		t.Fatalf("overlapping cron baseline unexpectedly has no violations: %+v", m)
	}
}

func TestAdaptiveSimulationUsesNonzeroActualDurations(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"simulate", "adaptive", "--scenario", "medium", "--seeds", "1", "--runtime-error", "25", "--json"}, out, err); code != 0 {
		t.Fatalf("simulate: %s", readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var result struct {
		Results []struct {
			Algorithm          string `json:"algorithm"`
			ResourceViolations int    `json:"resource_violations_p50"`
		} `json:"results"`
	}
	if e := json.NewDecoder(out).Decode(&result); e != nil {
		t.Fatal(e)
	}
	var cron, edf int
	for _, r := range result.Results {
		if r.Algorithm == "cron-unconstrained" {
			cron = r.ResourceViolations
		}
		if r.Algorithm == "edf-admitted" {
			edf = r.ResourceViolations
		}
	}
	if cron == 0 || edf != 0 {
		t.Fatalf("runtime admission comparison: %+v", result.Results)
	}
}
func TestLiveStatusWithoutTargetUsesOnlyConfiguredFleet(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"status", "--config", "../../docs/examples/pgbackfleet.example.yaml", "--live"}, out, err); code == 0 {
		t.Fatal("unavailable configured live targets unexpectedly succeeded")
	}
	if strings.Contains(readFile(t, err.Name()), "explicit --target selection") {
		t.Fatalf("configured fleet refresh still requires a single-target selector: %s", readFile(t, err.Name()))
	}
}

func TestScheduleCompareIsAdvisoryAndMachineReadable(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"schedule", "compare", "--scenario", "small", "--horizon", "7d", "--json"}, out, err); code != 0 {
		t.Fatalf("schedule compare exit %d: %s", code, readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var result struct {
		Scenario string `json:"scenario"`
		Results  []struct {
			Algorithm string `json:"algorithm"`
			Plan      struct {
				Decisions []struct {
					Scheduled bool `json:"scheduled"`
				} `json:"decisions"`
			} `json:"plan"`
		} `json:"results"`
	}
	if e := json.NewDecoder(out).Decode(&result); e != nil {
		t.Fatal(e)
	}
	if result.Scenario != "small" || len(result.Results) != len(allAlgorithms()) {
		t.Fatalf("unexpected compare output: %+v", result)
	}
	for _, plan := range result.Results {
		if len(plan.Plan.Decisions) != 5 {
			t.Fatalf("job accounting missing from %s", plan.Algorithm)
		}
	}
}

func TestScheduleRecommendUsesConfiguredFleetAndDoesNotCreateHistoryDB(t *testing.T) {
	out, err := commandFiles(t)
	db := filepath.Join(t.TempDir(), "missing.sqlite")
	code := run([]string{"schedule", "recommend", "--config", "../../docs/examples/real-fleet.example.yaml", "--history", db, "--json"}, out, err)
	if code == 0 {
		t.Fatal("missing read-only history database silently created")
	}
	if _, e := os.Stat(db); !os.IsNotExist(e) {
		t.Fatalf("schedule created history database: %v", e)
	}
	if strings.Contains(readFile(t, err.Name()), "history database unavailable") == false {
		t.Fatalf("unexpected error: %s", readFile(t, err.Name()))
	}
	out, err = commandFiles(t)
	if code = run([]string{"schedule", "recommend", "--config", "../../docs/examples/real-fleet.example.yaml", "--json"}, out, err); code != 0 {
		t.Fatalf("configured advisory schedule exit=%d: %s", code, readFile(t, err.Name()))
	}
	if _, e := out.Seek(0, 0); e != nil {
		t.Fatal(e)
	}
	var result struct {
		Results []struct {
			Fleet  string `json:"fleet_id"`
			Issues []struct {
				State string `json:"state"`
			} `json:"issues"`
		} `json:"results"`
	}
	if e := json.NewDecoder(out).Decode(&result); e != nil {
		t.Fatal(e)
	}
	if len(result.Results) != 1 || result.Results[0].Fleet != "example-fleet" || len(result.Results[0].Issues) == 0 || result.Results[0].Issues[0].State != "UNKNOWN" {
		t.Fatalf("configured history uncertainty not explicit: %+v", result)
	}
	textOut, textErr := commandFiles(t)
	if code = run([]string{"schedule", "recommend", "--config", "../../docs/examples/real-fleet.example.yaml"}, textOut, textErr); code != 0 {
		t.Fatalf("configured text recommendation exit=%d: %s", code, readFile(t, textErr.Name()))
	}
	if !strings.Contains(readFile(t, textOut.Name()), "schedule validator findings=") {
		t.Fatalf("configured advisory text omitted independent validator status: %s", readFile(t, textOut.Name()))
	}
}

func TestConfiguredScheduleValidationRejectsMissingPlanAndEvidence(t *testing.T) {
	config := "../../docs/examples/real-fleet.example.yaml"
	out, errOut := commandFiles(t)
	if code := run([]string{"schedule", "validate", "--config", config, "--json"}, out, errOut); code == 0 || !strings.Contains(readFile(t, errOut.Name()), "requires --plan") {
		t.Fatalf("missing plan accepted: exit=%d stderr=%s", code, readFile(t, errOut.Name()))
	}
	plan := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(plan, []byte(`{"generated_at":"2026-12-21T00:00:00Z","decisions":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, errOut = commandFiles(t)
	if code := run([]string{"schedule", "validate", "--config", config, "--plan", plan, "--json"}, out, errOut); code == 0 || !strings.Contains(readFile(t, errOut.Name()), "unresolved planning evidence") {
		t.Fatalf("unresolved evidence accepted: exit=%d stderr=%s", code, readFile(t, errOut.Name()))
	}
}

func TestConfiguredScheduleFixedAsOf(t *testing.T) {
	config := "../../docs/examples/real-fleet.example.yaml"
	out, errOut := commandFiles(t)
	const asOf = "2026-12-21T00:00:00Z"
	if code := run([]string{"schedule", "recommend", "--config", config, "--as-of", asOf, "--json"}, out, errOut); code != 0 {
		t.Fatalf("fixed as-of failed: %s", readFile(t, errOut.Name()))
	}
	var report struct {
		Results []struct {
			GeneratedAt time.Time `json:"generated_at"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(readFile(t, out.Name())), &report); err != nil || len(report.Results) != 1 || report.Results[0].GeneratedAt.Format(time.RFC3339) != asOf {
		t.Fatalf("fixed as-of was not retained: %+v %v", report, err)
	}
	out, errOut = commandFiles(t)
	if code := run([]string{"schedule", "recommend", "--config", config, "--as-of", "invalid", "--json"}, out, errOut); code == 0 {
		t.Fatal("invalid as-of was accepted")
	}
	out, errOut = commandFiles(t)
	if code := run([]string{"schedule", "recommend", "--as-of", asOf}, out, errOut); code == 0 {
		t.Fatal("synthetic as-of was silently ignored")
	}
}

func TestPhaseOneCommandStillRequiresConfig(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"status"}, out, err); code == 0 {
		t.Fatal("status without config unexpectedly succeeded")
	}
	if !strings.Contains(readFile(t, err.Name()), "--config is required") {
		t.Fatalf("unexpected Phase 1 behavior: %s", readFile(t, err.Name()))
	}
}

func TestSimulationReportsSeedForReproduction(t *testing.T) {
	out, err := commandFiles(t)
	if code := run([]string{"simulate", "--scenario", "small", "--seeds", "1", "--seed", "42", "--json"}, out, err); code != 0 {
		t.Fatalf("simulation exit %d: %s", code, readFile(t, err.Name()))
	}
	out.Seek(0, 0)
	var got struct {
		Seed  int64 `json:"seed_start"`
		Seeds int   `json:"seeds"`
	}
	if e := json.NewDecoder(out).Decode(&got); e != nil {
		t.Fatal(e)
	}
	if got.Seed != 42 || got.Seeds != 1 {
		t.Fatalf("seed is not reproducible: %+v", got)
	}
}
func readFile(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func TestTUIInvalidConfigFailsWithoutCollection(t *testing.T) {
	out, errOut := commandFiles(t)
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	if code := runTUI([]string{"--config", missing}, out, errOut); code != 1 {
		t.Fatalf("invalid config exit=%d", code)
	}
	if got := readFile(t, errOut.Name()); !strings.Contains(got, "configuration invalid") {
		t.Fatalf("clear TUI error missing: %s", got)
	}
}
