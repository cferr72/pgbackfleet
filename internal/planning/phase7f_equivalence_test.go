package planning

import (
	"encoding/json"
	"fmt"
	"os"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
	"testing"
	"time"
)

// phase7FFixtures is shared with the differential test of the planning reader.
func phase7FFixtures(now time.Time) map[string][]history.Record {
	original := successfulRecord("east", "full", now.Add(-3*time.Hour), now.Add(-time.Hour))
	other := original
	other.TargetID = "different"
	other.Duration = 10 * time.Hour
	conflict := original
	conflict.Warning = "conflicting observation"
	durationConflict := original
	durationConflict.Duration += time.Minute
	upgraded := original
	upgraded.PGVersion = "18"
	upgraded.BackupID = "upgrade"
	upgraded.ObservedAt = now
	upgraded.Duration = 2 * time.Hour
	generationConflict := upgraded
	generationConflict.PGVersion = "17"
	generationConflict.BackupID = "generation-conflict"
	fallback := original
	fallback.Duration = 0
	future := original
	future.ObservedAt = now.Add(time.Hour)
	future.BackupID = "future"
	future.Duration = 20 * time.Hour
	var rich []history.Record
	for i := 0; i < 7; i++ {
		x := original
		x.BackupID = fmt.Sprintf("backup-%d", i)
		x.Duration = time.Duration(i+1) * time.Minute
		x.SizeBytes = int64(1000 * (i + 1))
		x.ObservedAt = now.Add(-time.Duration(8-i) * time.Hour)
		completed := x.ObservedAt.Add(-time.Minute)
		x.CompletedAt = &completed
		rich = append(rich, x)
	}
	return map[string][]history.Record{
		"normal": {original, other}, "rich": rich, "conflict": {original, conflict, other}, "duration-conflict": {original, durationConflict}, "upgrade": {original, upgraded, other},
		"ambiguous-generation": {original, upgraded, generationConflict}, "missing": nil,
		"fallback": {fallback}, "future": {original, future},
	}
}

func TestPhase7FDifferentialFixtures(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	fixtures := phase7FFixtures(now)
	type item struct {
		Method, Case  string
		Scenario      scheduler.Scenario
		Issues        []Issue
		EDF, Cadence  scheduler.Plan
		Estimate      history.Estimate
		Direct        history.Estimate
		EstimateError string
	}
	var results []item
	for _, method := range []string{"last_successful", "rolling_median", "p75", "p80", "p90", "p95", "adaptive", "ewma", "size_adjusted"} {
		for _, name := range []string{"normal", "rich", "conflict", "duration-conflict", "upgrade", "ambiguous-generation", "missing", "fallback", "future"} {
			c := baseConfig()
			p := c.Policies["daily"]
			p.Estimator = method
			c.Policies["daily"] = p
			estimate, estimateErr := estimateDuration(fixtures[name], c.Targets[0], c.Targets[0].Repositories[0], "full", now, p)
			direct := history.EstimateFromRecords(fixtures[name], "cluster", "east", "full", now, history.Method(method), time.Hour, 5000)
			estimateError := ""
			if estimateErr != nil {
				estimateError = estimateErr.Error()
			}
			scenario, issues, err := Build(c, fixtures[name], now, 30*24*time.Hour)
			if err != nil {
				t.Fatalf("%s/%s: %v", method, name, err)
			}
			edf, err := scheduler.Schedule(scenario, scheduler.EDF)
			if err != nil {
				t.Fatal(err)
			}
			cadence, err := scheduler.Schedule(scenario, scheduler.CadenceEDF)
			if err != nil {
				t.Fatal(err)
			}
			if name == "normal" && len(scenario.Jobs) == 0 {
				t.Fatal("normal fixture empty")
			}
			if name == "missing" && len(issues) == 0 {
				t.Fatal("missing history did not produce issue")
			}
			if (name == "ambiguous-generation" || name == "duration-conflict") && len(issues) == 0 {
				t.Fatal("generation conflict did not produce issue")
			}
			if name == "upgrade" && (len(scenario.Jobs) == 0 || scenario.Jobs[0].PostgreSQLMajor != 18) {
				t.Fatal("new generation was not selected")
			}
			if name == "fallback" && estimate.Method != history.Fallback {
				t.Fatalf("%s/%s: expected fallback estimate %+v", method, name, estimate)
			}
			if name == "rich" && method == "size_adjusted" && direct.Method != history.SizeAdjusted {
				t.Fatalf("positive-size projection unexpectedly fell back: %+v", direct)
			}
			results = append(results, item{method, name, scenario, issues, edf, cadence, estimate, direct, estimateError})
		}
	}
	b, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("PHASE7F_EQ_OUTPUT"); path != "" {
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
