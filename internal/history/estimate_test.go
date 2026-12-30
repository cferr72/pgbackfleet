package history

import (
	"testing"
	"time"
)

func TestEstimateFromRecordsParsesPostgresVersionMajor(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	completed := now.Add(-time.Hour)
	ok := false
	r := Record{ClusterID: "c", RepositoryID: "r", BackupType: "full", BackupID: "b", SystemID: "sys", PGVersion: "17.10", Duration: 120 * time.Minute, CompletedAt: &completed, ObservedAt: now, ErrorValue: &ok}
	est := EstimateFromRecords([]Record{r}, "c", "r", "full", now, P90, 0, 0)
	if est.Observations != 1 || est.PlanningDuration != 120*time.Minute {
		t.Fatalf("patch-version evidence should be retained: %+v", est)
	}
}

func TestEstimateFromRecordsRejectsSameTimestampDurationConflict(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	completed := now.Add(-time.Hour)
	ok := false
	a := Record{ClusterID: "c", RepositoryID: "r", BackupType: "full", BackupID: "same", SystemID: "sys", PGVersion: "17", Duration: 120 * time.Minute, CompletedAt: &completed, ObservedAt: now, ErrorValue: &ok}
	b := a
	b.Duration = 5 * time.Minute
	est := EstimateFromRecords([]Record{a, b}, "c", "r", "full", now, P90, 0, 0)
	if est.Observations != 0 {
		t.Fatalf("conflicting same-time observations entered the estimate: %+v", est)
	}
}

func TestPercentileAndAdaptiveEstimatesSeparateExpectedAndReservedDuration(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	noError := false
	records := make([]Record, 20)
	for i := range records {
		completed := now.Add(-time.Duration(i+1) * time.Hour)
		records[i] = Record{ClusterID: "c", RepositoryID: "r", BackupType: "full", BackupID: string(rune('a' + i)), SystemID: "sys", PGVersion: "17", Duration: time.Duration(i+1) * time.Minute, CompletedAt: &completed, ObservedAt: now.Add(-time.Duration(i) * time.Minute), ErrorValue: &noError}
	}
	p80 := EstimateFromRecords(records, "c", "r", "full", now, P80, time.Hour, 0)
	p95 := EstimateFromRecords(records, "c", "r", "full", now, P95, time.Hour, 0)
	if p80.Duration != 16*time.Minute || p95.Duration != 19*time.Minute {
		t.Fatalf("wrong empirical percentile estimates: p80=%s p95=%s", p80.Duration, p95.Duration)
	}
	adaptive := EstimateFromRecords(records, "c", "r", "full", now, Adaptive, time.Hour, 0)
	if adaptive.Duration != 18*time.Minute || adaptive.ReservedDuration <= adaptive.Duration || adaptive.SafetyMargin <= 0 {
		t.Fatalf("adaptive reserve did not separate estimate and safety margin: %+v", adaptive)
	}
	if adaptive.Confidence <= 0 || adaptive.Confidence > 1 {
		t.Fatalf("invalid historical confidence: %v", adaptive.Confidence)
	}
}

func TestAdaptiveEstimateUsesConservativeFallbackWithInsufficientEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	completed := now.Add(-time.Hour)
	noError := false
	r := Record{ClusterID: "c", RepositoryID: "r", BackupType: "full", BackupID: "one", SystemID: "sys", PGVersion: "17", Duration: 3 * time.Hour, CompletedAt: &completed, ObservedAt: now, ErrorValue: &noError}
	est := EstimateFromRecords([]Record{r}, "c", "r", "full", now, Adaptive, time.Hour, 0)
	if est.Method != Fallback || est.Duration != 3*time.Hour || est.ReservedDuration != 3*time.Hour || est.Quality != "low" {
		t.Fatalf("insufficient history did not choose a conservative fallback: %+v", est)
	}
}

// Backups completed at the same time come out of a map in random order, so the
// estimate must order them itself. The longest counts as the last one.
func TestEstimateIsStableForBackupsCompletedTogether(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	records := []Record{}
	for i := 0; i < 8; i++ {
		records = append(records, estimateRow(string(rune('a'+i)), now.Add(-time.Duration(i+1)*time.Hour), now.Add(-9*time.Hour), 10*(i+1)))
	}
	for _, method := range allMethods {
		want := EstimateFromRecords(records, "c", "r", "full", now, method, time.Hour, 5000)
		if method == LastSuccessful && want.Duration != 80*time.Minute {
			t.Errorf("last_successful = %s, want the longest of the tied backups", want.Duration)
		}
		for i := 0; i < 50; i++ {
			if got := EstimateFromRecords(records, "c", "r", "full", now, method, time.Hour, 5000); got != want {
				t.Errorf("%s: the same history gave %+v and %+v", method, want, got)
				break
			}
		}
	}
}
