package history

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pgbackfleet/internal/config"
)

type testContext interface {
	Helper()
	TempDir() string
	Fatal(...any)
}

func fixtureRequest(t testContext, db string) (*Store, ImportRequest) {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), db))
	if e != nil {
		t.Fatal(e)
	}
	c, e := config.Load("../../docs/examples/pgbackfleet.example.yaml")
	if e != nil {
		t.Fatal(e)
	}
	target := c.Targets[0]
	target.Stanza = "demo"
	b, e := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	return s, ImportRequest{FleetID: c.Fleet.ID, Target: target, Data: b, ObservedAt: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), IngestedAt: now, Source: "fixture", SourceID: "snapshot-1", SourcePath: "fixture.json"}
}

func TestOpenReadOnlyDoesNotCreateOrMigrateDatabase(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.sqlite")
	if _, err := OpenReadOnly(missing); err == nil {
		t.Fatal("read-only open created a missing database")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("database appeared after read-only open: %v", err)
	}
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	blank, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = blank.Exec(`CREATE TABLE seed(id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err = blank.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.Migrate(context.Background()); err == nil {
		t.Fatal("read-only connection unexpectedly ran migrations")
	}
	if _, err = r.DB.Exec(`CREATE TABLE should_not_exist(id INTEGER)`); err == nil {
		t.Fatal("read-only connection allowed a schema write")
	}
}

func TestHistoryDatabaseUsesPrivateFileAndRejectsSymlinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "private.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("history database permissions=%o", info.Mode().Perm())
	}
	target := filepath.Join(dir, "target.sqlite")
	if err = os.WriteFile(target, []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.sqlite")
	if err = os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(link); err == nil {
		t.Fatal("writable open followed symlink")
	}
	if _, err = OpenReadOnly(link); err == nil {
		t.Fatal("read-only open followed symlink")
	}
}
func TestImportIsIdempotentAndPreservesRepeatObservations(t *testing.T) {
	ctx := context.Background()
	s, r := fixtureRequest(t, "history.db")
	defer s.Close()
	a, e := s.Import(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if a.Observations != 3 || a.Backups != 4 {
		t.Fatalf("first import: %+v", a)
	}
	b, e := s.Import(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if !b.Duplicate || b.Observations != 0 || b.Backups != 0 {
		t.Fatalf("duplicate import: %+v", b)
	}
	r.ObservedAt = r.ObservedAt.Add(time.Hour)
	r.IngestedAt = r.IngestedAt.Add(time.Hour)
	r.SourceID = "snapshot-2"
	c, e := s.Import(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if c.Backups != 4 {
		t.Fatalf("second observation: %+v", c)
	}
	r.ObservedAt = r.ObservedAt.Add(-2 * time.Hour)
	r.IngestedAt = r.IngestedAt.Add(time.Hour)
	r.SourceID = "snapshot-out-of-order"
	if _, e = s.Import(ctx, r); e != nil {
		t.Fatalf("out of order import: %v", e)
	}
	rows, e := s.List(ctx, r.FleetID, "cluster01", "repo-east")
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 9 {
		t.Fatalf("want 3 backups x 3 observations, got %d", len(rows))
	}
	var n int
	if e = s.DB.QueryRow(`SELECT count(*) FROM backups`).Scan(&n); e != nil {
		t.Fatal(e)
	}
	if n != 4 {
		t.Fatalf("underlying backup count=%d", n)
	}
	check, e := s.IntegrityCheck(ctx)
	if e != nil || len(check) != 1 || check[0] != "ok" {
		t.Fatalf("integrity: %v %v", check, e)
	}
}

func TestListPreservesNewerEmptyInventory(t *testing.T) {
	ctx := context.Background()
	s, r := fixtureRequest(t, "empty-inventory.db")
	defer s.Close()
	if _, err := s.Import(ctx, r); err != nil {
		t.Fatal(err)
	}
	var info []map[string]any
	if err := json.Unmarshal(r.Data, &info); err != nil {
		t.Fatal(err)
	}
	for i := range info {
		info[i]["backup"] = []any{}
	}
	r.Data, _ = json.Marshal(info)
	r.ObservedAt = r.ObservedAt.Add(time.Hour)
	r.IngestedAt = r.IngestedAt.Add(time.Hour)
	r.SourceID = "snapshot-empty"
	if _, err := s.Import(ctx, r); err != nil {
		t.Fatal(err)
	}
	rows, err := s.List(ctx, r.FleetID, "cluster01", "repo-east")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.SourceID == "snapshot-empty" {
			found = true
			if row.BackupID != "" || row.CollectionState != "VALUE" || !row.ObservedAt.Equal(r.ObservedAt) {
				t.Fatalf("empty inventory sentinel=%+v", row)
			}
		}
	}
	if !found {
		t.Fatal("newer empty inventory disappeared from history.List")
	}
}

func TestConsistentApplicationDatabaseBackup(t *testing.T) {
	s, r := fixtureRequest(t, "source.db")
	defer s.Close()
	if _, e := s.Import(context.Background(), r); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(t.TempDir(), "copy.db")
	if e := s.BackupTo(context.Background(), p); e != nil {
		t.Fatal(e)
	}
	copy, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer copy.Close()
	rows, e := copy.List(context.Background(), r.FleetID, "cluster01", "repo-east")
	if e != nil || len(rows) != 3 {
		t.Fatalf("backup records=%d err=%v", len(rows), e)
	}
}
func TestImportTransactionRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	s, r := fixtureRequest(t, "rollback.db")
	defer s.Close()
	_, e := s.DB.Exec(`CREATE TRIGGER reject_backup BEFORE INSERT ON backups BEGIN SELECT RAISE(ABORT,'test rollback'); END`)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Import(ctx, r); e == nil {
		t.Fatal("expected injected failure")
	}
	for _, table := range []string{"metadata_observations", "backups", "backup_observations", "repositories", "targets"} {
		var n int
		if e = s.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); e != nil {
			t.Fatal(e)
		}
		if n != 0 {
			t.Fatalf("transaction left %d rows in %s", n, table)
		}
	}
}
func TestCorruptDatabaseRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.db")
	if e := os.WriteFile(p, []byte("not sqlite"), 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(p)
	if e == nil {
		if s != nil {
			s.Close()
		}
		t.Fatal("corrupt database accepted")
	}
}
func TestEstimateUsesOnlyAsOfUniqueObservedBackups(t *testing.T) {
	now := time.Now().UTC()
	d1 := time.Minute
	d2 := 2 * time.Minute
	size := int64(100)
	done := now.Add(-time.Hour)
	ok := false
	records := []Record{{ClusterID: "c", SystemID: "sys", PGVersion: "17", RepositoryID: "r", BackupType: "full", BackupID: "a", CompletedAt: &done, Duration: d1, SizeBytes: size, ObservedAt: now.Add(-time.Minute), ErrorValue: &ok}, {ClusterID: "c", SystemID: "sys", PGVersion: "17", RepositoryID: "r", BackupType: "full", BackupID: "a", CompletedAt: &done, Duration: d1 * 10, SizeBytes: size, ObservedAt: now, ErrorValue: &ok}, {ClusterID: "c", SystemID: "sys", PGVersion: "17", RepositoryID: "r", BackupType: "full", BackupID: "future", CompletedAt: ptrTime(now.Add(time.Hour)), Duration: d2, ObservedAt: now, ErrorValue: &ok}}
	e := EstimateFromRecords(records, "c", "r", "full", now, RollingMedian, time.Hour, 0)
	if e.Observations != 1 || e.Duration != d1*10 {
		t.Fatalf("as-of/latest dedup: %+v", e)
	}
	f := EstimateFromRecords(nil, "c", "r", "full", now, P90, time.Hour, 0)
	if f.Quality != "none" || f.Method != Fallback || f.Duration != time.Hour {
		t.Fatalf("fallback: %+v", f)
	}
}

func TestEstimateRejectsUnknownFailedFutureAndObsoleteGenerationEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	completed := now.Add(-time.Hour)
	ok, failed := false, true
	base := Record{ClusterID: "c", SystemID: "sys", PGVersion: "17", RepositoryID: "r", BackupType: "full", BackupID: "b", CompletedAt: &completed, Duration: time.Hour, ObservedAt: now.Add(-time.Minute), ErrorValue: &ok}
	unknown := base
	unknown.BackupID, unknown.ErrorValue = "unknown", nil
	failedRecord := base
	failedRecord.BackupID, failedRecord.ErrorValue = "failed", &failed
	futureObserved := base
	futureObserved.BackupID, futureObserved.ObservedAt = "future-observed", now.Add(time.Minute)
	futureCompleted := base
	futureCompleted.BackupID, futureCompleted.CompletedAt = "future-completed", ptrTime(now)
	futureCompleted.ObservedAt = now.Add(-time.Minute)
	obsolete := base
	obsolete.BackupID, obsolete.PGVersion, obsolete.ObservedAt = "obsolete", "16", now.Add(-2*time.Minute)
	e := EstimateFromRecords([]Record{unknown, failedRecord, futureObserved, futureCompleted, obsolete}, "c", "r", "full", now, P90, 0, 0)
	if e.Observations != 0 || e.Method != Fallback {
		t.Fatalf("invalid evidence influenced duration estimate: %+v", e)
	}
}

func TestConflictingRepeatedBackupIdentityIsWarned(t *testing.T) {
	ctx := context.Background()
	s, r := fixtureRequest(t, "conflict.db")
	defer s.Close()
	if _, e := s.Import(ctx, r); e != nil {
		t.Fatal(e)
	}
	changed := bytes.Replace(r.Data, []byte(`"type":"full"`), []byte(`"type":"diff"`), 1)
	if bytes.Equal(changed, r.Data) {
		t.Fatal("fixture backup type not found")
	}
	r.Data = changed
	r.ObservedAt = r.ObservedAt.Add(time.Hour)
	r.IngestedAt = r.IngestedAt.Add(time.Hour)
	r.SourceID = "conflicting-snapshot"
	res, e := s.Import(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if res.Warnings == 0 {
		t.Fatalf("conflict not reported: %+v", res)
	}
	var n int
	if e = s.DB.QueryRow(`SELECT count(*) FROM data_quality_warnings WHERE code='conflicting_backup_observation'`).Scan(&n); e != nil || n == 0 {
		t.Fatalf("stored conflict warnings=%d err=%v", n, e)
	}
}

func TestWalkForwardChronologicalHoldout(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	records := []Record{}
	durations := []time.Duration{10, 20, 30, 40, 50, 60}
	for i, d := range durations {
		start := base.Add(time.Duration(i) * 24 * time.Hour)
		done := start.Add(d * time.Minute)
		observed := done.Add(time.Hour)
		ok := false
		records = append(records, Record{ClusterID: "c", SystemID: "sys", PGVersion: "17", RepositoryID: "r", BackupType: "full", BackupID: string(rune('a' + i)), StartedAt: &start, CompletedAt: &done, ObservedAt: observed, Duration: d * time.Minute, ErrorValue: &ok})
	}
	x := WalkForward(records, "c", "r", "full", 3, 45*time.Minute)
	if x.Predictions != 3 {
		t.Fatalf("walk-forward predictions: %+v", x)
	}
	if x.MAE <= 0 || x.P90Coverage < 0 || x.P90Coverage > 1 {
		t.Fatalf("invalid holdout metrics: %+v", x)
	}
	future := records[5]
	future.Duration = 10000 * time.Hour
	future.ObservedAt = base.Add(100 * 24 * time.Hour)
	records[5] = future
	y := WalkForward(records[:5], "c", "r", "full", 3, 45*time.Minute)
	if y.Predictions != 2 {
		t.Fatalf("future observation leaked or cutoff changed: %+v", y)
	}
}
func ptrTime(t time.Time) *time.Time { return &t }

func FuzzHistoryIngestion(f *testing.F) {
	seed, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
	f.Add([]byte(`{"bad":true}`))
	store, req := fixtureRequest(f, "fuzz.db")
	defer store.Close()
	f.Fuzz(func(t *testing.T, input []byte) {
		r := req
		r.Data = input
		r.SourceID = "fuzz-ingestion"
		r.ObservedAt = r.ObservedAt.Add(time.Duration(len(input)) * time.Nanosecond)
		_, _ = store.Import(context.Background(), r)
		if _, err := store.IntegrityCheck(context.Background()); err != nil {
			t.Fatalf("store integrity: %v", err)
		}
	})
}

func TestHistoricalPolicyAssessmentsCanBeListedByTarget(t *testing.T) {
	s, _ := fixtureRequest(t, "policy-history.db")
	defer s.Close()
	ctx := context.Background()
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.FixedZone("test", 3600))
	if err := s.RecordPolicyAssessment(ctx, "assessment-1", "fleet-1", "target-a", "daily", at, []string{"PASS", "UNKNOWN"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordPolicyAssessment(ctx, "assessment-2", "fleet-1", "target-b", "weekly", at.Add(time.Hour), []string{"FAIL"}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListPolicyAssessments(ctx, "fleet-1", "target-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].TargetID != "target-a" || rows[0].PolicyID != "daily" || string(rows[0].Result) != `["PASS","UNKNOWN"]` {
		t.Fatalf("unexpected policy assessment rows: %+v", rows)
	}
	if rows[0].AssessedAt.Location() != time.UTC || !rows[0].AssessedAt.Equal(at) {
		t.Fatalf("assessment timestamp lost UTC identity: %s", rows[0].AssessedAt)
	}
}
