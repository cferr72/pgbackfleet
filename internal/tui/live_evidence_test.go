package tui

import (
	"testing"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
)

func TestLiveRefreshFeedsInMemoryPlanningEvidenceWithoutPersistence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	completed := now.Add(-time.Hour)
	noError := false
	obs := metadata.Observation{ID: "obs-1", TargetID: "target", ClusterID: "cluster", RepositoryID: "repo", ObservedAt: now, Source: "pgbackrest-info-json", RawSHA256: "hash", Backups: []metadata.Backup{{ID: "backup-1", Type: "full", Start: ptrTime(completed.Add(-time.Hour)), Stop: &completed, Error: &noError, ErrorState: metadata.Value, SystemID: "system", PGVersion: "17"}}}
	report := app.Report{FleetID: "fleet", GeneratedAt: now, Targets: []app.TargetReport{{Target: config.Target{ID: "target", ClusterID: "cluster"}, Observations: []metadata.Observation{obs}}}}
	records := mergeLiveRecords(nil, report)
	if len(records) != 1 || records[0].CompletedAt == nil || !records[0].CompletedAt.Equal(completed) || records[0].SourceID != "obs-1" {
		t.Fatalf("live evidence not normalized into in-memory history: %+v", records)
	}
	repeated := mergeLiveRecords(records, report)
	if len(repeated) != 1 {
		t.Fatalf("same live observation counted twice: %+v", repeated)
	}
	if records[0].Provenance != "live-in-memory" || records[0].Source == "synthetic-demo" {
		t.Fatalf("live provenance was lost or mixed with synthetic evidence: %+v", records[0])
	}
}

func ptrTime(v time.Time) *time.Time { return &v }
