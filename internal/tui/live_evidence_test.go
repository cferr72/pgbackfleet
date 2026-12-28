package tui

import (
	"context"
	"testing"
	"time"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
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

// liveFleet has one target with one repository and a stored full backup that is
// still inside the daily policy.
func liveFleet(now time.Time) (*Dataset, metadata.Backup) {
	capacity := 2
	c := config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "fleet"}, Hosts: []config.Host{{ID: "exec"}}, Clusters: []config.Cluster{{ID: "cluster", HostID: "exec"}}, Targets: []config.Target{{ID: "target", HostID: "exec", ClusterID: "cluster", SystemID: "sys", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "daily", Repositories: []config.Repository{{ID: "repo", Index: 1, ResourceGroups: []string{"storage"}}}}}, Policies: map[string]config.Policy{"daily": {FullMaxAge: "24h", FallbackDuration: "2h"}}, ResourceGroups: []config.ResourceGroup{{ID: "storage", Kind: "storage", Capacity: &capacity, PhysicalID: "san"}}}
	completed := now.Add(-3 * time.Hour)
	started := completed.Add(-time.Hour)
	noError := false
	stored := history.Record{FleetID: "fleet", TargetID: "target", ClusterID: "cluster", SystemID: "sys", PGVersion: "17", RepositoryID: "repo", BackupID: "backup-1", BackupType: "full", StartedAt: &started, CompletedAt: &completed, Duration: time.Hour, ObservedAt: now.Add(-time.Hour), ErrorValue: &noError, Source: "operator-json", SourceID: "stored", CollectionState: "VALUE"}
	backup := metadata.Backup{ID: "backup-1", Type: "full", Start: &started, Stop: &completed, Error: &noError, ErrorState: metadata.Value, SystemID: "sys", PGVersion: "17"}
	return &Dataset{Config: c, Now: now, Records: []history.Record{stored}}, backup
}

func liveReport(d *Dataset, id string, state metadata.FieldState, backups ...metadata.Backup) app.Report {
	obs := metadata.Observation{ID: id, TargetID: "target", ClusterID: "cluster", RepositoryID: "repo", ObservedAt: d.Now, Source: "pgbackrest-info-json", RawSHA256: "hash-" + id, BackupCollectionState: state, Backups: backups}
	return app.Report{FleetID: "fleet", GeneratedAt: d.Now, Targets: []app.TargetReport{{Target: d.Config.Targets[0], Observations: []metadata.Observation{obs}}}}
}

func TestLiveRefreshWithEmptyInventoryReplacesEarlierBackups(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, _ := liveFleet(now)
	before, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Scenario.Jobs) != 1 {
		t.Fatalf("stored full should produce one job: jobs=%+v issues=%+v", before.Scenario.Jobs, before.Issues)
	}
	report := liveReport(d, "live-empty", metadata.Value)
	d.Records = mergeLiveRecords(d.Records, report)
	after, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Scenario.Jobs) != 0 || len(after.Issues) != 1 || after.Issues[0].State != "UNKNOWN" {
		t.Fatalf("backup missing from the live inventory is still current: jobs=%+v issues=%+v", after.Scenario.Jobs, after.Issues)
	}
	if repeated := mergeLiveRecords(d.Records, report); len(repeated) != len(d.Records) {
		t.Fatalf("same empty inventory counted twice: %+v", repeated)
	}
}

func TestLiveRefreshInventoryIsUsableByPlanning(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	d.Records = mergeLiveRecords(d.Records, liveReport(d, "live-full", metadata.Value, backup))
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Scenario.Jobs) != 1 || len(snap.Issues) != 0 {
		t.Fatalf("full in the live inventory was not used: jobs=%+v issues=%+v", snap.Scenario.Jobs, snap.Issues)
	}
}

func TestEmptyInventoryIsNotBackupDurationEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, _ := liveFleet(now)
	d.Records = mergeLiveRecords(nil, liveReport(d, "live-empty", metadata.Value))
	for _, x := range collectDiagnostics(d, nil) {
		if x.Code == "missing_evidence" && x.TargetID == "target" {
			return
		}
	}
	t.Fatal("an empty inventory hid the missing evidence diagnostic")
}

func ptrTime(v time.Time) *time.Time { return &v }
