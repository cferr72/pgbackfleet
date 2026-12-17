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
