package history

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestExportToMatchesExportAndPreservesEvidence(t *testing.T) {
	s, r := fixtureRequest(t, "stream-export.db")
	defer s.Close()
	if _, err := s.Import(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	var streamed bytes.Buffer
	if err := s.ExportTo(context.Background(), r.FleetID, &streamed); err != nil {
		t.Fatal(err)
	}
	buffered, err := s.Export(context.Background(), r.FleetID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(streamed.Bytes(), buffered) {
		t.Fatal("streaming export differs from byte-returning export")
	}
	var got struct {
		Records   []Record `json:"records"`
		Snapshots []struct {
			SourceID string          `json:"source_id"`
			Payload  json.RawMessage `json:"normalized_payload"`
		} `json:"snapshots"`
	}
	if err = json.Unmarshal(streamed.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantRecords, err := s.List(context.Background(), r.FleetID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Records) != len(wantRecords) || len(got.Snapshots) != 3 {
		t.Fatalf("records=%d want=%d snapshots=%d", len(got.Records), len(wantRecords), len(got.Snapshots))
	}
	for _, snapshot := range got.Snapshots {
		if snapshot.SourceID != r.SourceID || len(snapshot.Payload) == 0 || !json.Valid(snapshot.Payload) {
			t.Fatalf("snapshot evidence was not preserved: %+v", snapshot)
		}
	}
}

type exportFailWriter struct{ err error }

func (w exportFailWriter) Write([]byte) (int, error) { return 0, w.err }

func TestExportToPropagatesWriterErrors(t *testing.T) {
	s, _ := fixtureRequest(t, "stream-export-error.db")
	defer s.Close()
	want := errors.New("injected export write failure")
	if err := s.ExportTo(context.Background(), "", exportFailWriter{want}); !errors.Is(err, want) {
		t.Fatalf("ExportTo error=%v, want %v", err, want)
	}
}

type pauseExportWriter struct {
	started chan struct{}
	resume  <-chan struct{}
	once    sync.Once
	buf     bytes.Buffer
}

func (w *pauseExportWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	if bytes.Contains(p, []byte(`"fleet_id"`)) {
		w.once.Do(func() { close(w.started); <-w.resume })
	}
	return len(p), nil
}

func TestExportSnapshotAllowsConcurrentIngestion(t *testing.T) {
	s, r := fixtureRequest(t, "stream-export-concurrent.db")
	defer s.Close()
	if _, err := s.Import(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	s.DB.SetMaxOpenConns(2)
	resume := make(chan struct{})
	w := &pauseExportWriter{started: make(chan struct{}), resume: resume}
	exportDone := make(chan error, 1)
	go func() { exportDone <- s.ExportTo(context.Background(), r.FleetID, w) }()
	<-w.started
	r.ObservedAt = r.ObservedAt.Add(time.Hour)
	r.IngestedAt = r.IngestedAt.Add(time.Hour)
	r.SourceID = "concurrent-ingestion"
	writeDone := make(chan error, 1)
	go func() { _, writeErr := s.Import(context.Background(), r); writeDone <- writeErr }()
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		close(resume)
		<-exportDone
		t.Fatal("concurrent ingestion blocked behind history export")
	}
	close(resume)
	if err := <-exportDone; err != nil {
		t.Fatal(err)
	}
	var got struct {
		Snapshots []json.RawMessage `json:"snapshots"`
	}
	if err := json.Unmarshal(w.buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Snapshots) != 3 {
		t.Fatalf("export snapshot included concurrent ingestion: %d snapshots", len(got.Snapshots))
	}
	var count int
	if err := s.DB.QueryRow(`SELECT count(*) FROM metadata_observations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 6 {
		t.Fatalf("concurrent ingestion count=%d, want 6", count)
	}
}

func TestSQLiteOpenUsesWALAndFiveSecondBusyTimeout(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "wal-settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var journalMode string
	if err := s.DB.QueryRow(`PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "wal" {
		t.Fatalf("journal_mode=%q, want wal", journalMode)
	}

	var busyTimeout int
	if err := s.DB.QueryRow(`PRAGMA busy_timeout`).Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout=%d, want 5000", busyTimeout)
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

func TestSQLiteFullRollsBackImportAndPreservesHistoricalEvidence(t *testing.T) {
	s, request := fixtureRequest(t, "disk-full.db")
	defer s.Close()
	if _, err := s.Import(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	var pageCount int
	if err := s.DB.QueryRow(`PRAGMA page_count`).Scan(&pageCount); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(fmt.Sprintf(`PRAGMA max_page_count=%d`, pageCount)); err != nil {
		t.Fatal(err)
	}
	request.ObservedAt = request.ObservedAt.Add(time.Hour)
	request.IngestedAt = request.IngestedAt.Add(time.Hour)
	request.SourceID = "disk-full-second-snapshot"
	if _, err := s.Import(context.Background(), request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "full") {
		t.Fatalf("bounded disposable database did not reject the growing import: %v", err)
	}
	var imports, backups int
	if err := s.DB.QueryRow(`SELECT count(*) FROM import_history`).Scan(&imports); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(`SELECT count(*) FROM backup_observations`).Scan(&backups); err != nil {
		t.Fatal(err)
	}
	if imports != 1 || backups != 4 {
		t.Fatalf("failed full-database transaction changed prior evidence: imports=%d backups=%d", imports, backups)
	}
	check, err := s.IntegrityCheck(context.Background())
	if err != nil || len(check) != 1 || check[0] != "ok" {
		t.Fatalf("integrity after SQLITE_FULL=%v err=%v", check, err)
	}
}

func TestConcurrentHistoryReadersAndWriterRetainConsistentEvidence(t *testing.T) {
	writer, request := fixtureRequest(t, "concurrent-history.db")
	defer writer.Close()
	if _, err := writer.Import(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	readers := make([]*Store, 4)
	for index := range readers {
		var err error
		readers[index], err = OpenReadOnly(databasePath(t, writer.DB))
		if err != nil {
			t.Fatal(err)
		}
		defer readers[index].Close()
	}
	var group sync.WaitGroup
	readerErrors := make(chan error, len(readers)*8)
	for _, reader := range readers {
		group.Add(1)
		go func(store *Store) {
			defer group.Done()
			for iteration := 0; iteration < 8; iteration++ {
				rows, err := store.List(context.Background(), request.FleetID, "cluster01", "repo-east")
				if err != nil || len(rows) < 3 {
					readerErrors <- fmt.Errorf("concurrent reader lost evidence rows=%d err=%v", len(rows), err)
					return
				}
			}
		}(reader)
	}
	for iteration := 0; iteration < 5; iteration++ {
		next := request
		next.ObservedAt = request.ObservedAt.Add(time.Duration(iteration+1) * time.Minute)
		next.IngestedAt = request.IngestedAt.Add(time.Duration(iteration+1) * time.Minute)
		next.SourceID = fmt.Sprintf("concurrent-%02d", iteration)
		if _, err := writer.Import(context.Background(), next); err != nil {
			t.Fatal(err)
		}
	}
	group.Wait()
	close(readerErrors)
	for err := range readerErrors {
		t.Error(err)
	}
	check, err := writer.IntegrityCheck(context.Background())
	if err != nil || len(check) != 1 || check[0] != "ok" {
		t.Fatalf("concurrent reader/writer integrity=%v err=%v", check, err)
	}
}

func TestSQLiteBusyTimeoutPreservesExistingSnapshot(t *testing.T) {
	writer, request := fixtureRequest(t, "busy-timeout.db")
	defer writer.Close()
	if _, err := writer.Import(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	path := databasePath(t, writer.DB)
	if _, err := writer.DB.Exec(`PRAGMA busy_timeout=100`); err != nil {
		t.Fatal(err)
	}
	lockDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer lockDB.Close()
	lock, err := lockDB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err = lock.ExecContext(context.Background(), `BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	next := request
	next.ObservedAt = request.ObservedAt.Add(time.Hour)
	next.SourceID = "blocked-by-exclusive-lock"
	// A signal, such as the one the Go runtime sends to preempt a goroutine, ends
	// a sleep of SQLite's busy handler early, so a single attempt can wait less
	// than the timeout. One full wait shows that the timeout is in effect.
	const attempts = 10
	var longest time.Duration
	for attempt := 0; attempt < attempts && longest < 75*time.Millisecond; attempt++ {
		started := time.Now()
		_, err = writer.Import(context.Background(), next)
		elapsed := time.Since(started)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "locked") {
			t.Fatalf("exclusive writer lock did not fail at SQLite busy timeout: %v", err)
		}
		if elapsed > time.Second {
			t.Fatalf("busy timeout elapsed=%s, want about 100ms", elapsed)
		}
		longest = max(longest, elapsed)
	}
	if longest < 75*time.Millisecond {
		t.Fatalf("longest busy timeout of %d attempts=%s, want about 100ms", attempts, longest)
	}
	if _, err = lock.ExecContext(context.Background(), `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	check, err := writer.IntegrityCheck(context.Background())
	if err != nil || len(check) != 1 || check[0] != "ok" {
		t.Fatalf("integrity after lock contention=%v err=%v", check, err)
	}
}

func databasePath(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`PRAGMA database_list`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var sequence int
		var name, path string
		if err := rows.Scan(&sequence, &name, &path); err != nil {
			t.Fatal(err)
		}
		if name == "main" {
			return path
		}
	}
	t.Fatal("SQLite main database path missing")
	return ""
}

func TestImportAbruptTerminationHelper(t *testing.T) {
	if os.Getenv("PG_BACKFLEET_CRASH_HELPER") != "1" {
		return
	}
	database, marker := os.Getenv("PG_BACKFLEET_CRASH_DATABASE"), os.Getenv("PG_BACKFLEET_CRASH_MARKER")
	s, err := Open(database)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`PRAGMA cache_size=1`); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 2000; index++ {
		_, err = tx.Exec(`INSERT INTO import_history VALUES(?,?,?,?,?,?,?,?,?)`, fmt.Sprintf("crash-%04d", index), "pgbackfleet-example", strings.Repeat("x", 1024), "killed-process", time.Now().UTC().Format(time.RFC3339Nano), 1, 4, 0, "uncommitted")
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(marker, []byte("uncommitted transaction open"), 0600); err != nil {
		t.Fatal(err)
	}
	select {}
}

func TestImportAbruptTerminationRecoversCommittedEvidence(t *testing.T) {
	seed, request := fixtureRequest(t, "unused-seed.db")
	_ = seed.Close()
	path := filepath.Join(t.TempDir(), "abrupt-process-death.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Import(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	marker := path + ".transaction-open"
	command := exec.Command(os.Args[0], "-test.run=^TestImportAbruptTerminationHelper$")
	command.Env = append(os.Environ(), "PG_BACKFLEET_CRASH_HELPER=1", "PG_BACKFLEET_CRASH_DATABASE="+path, "PG_BACKFLEET_CRASH_MARKER="+marker)
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(marker); err == nil {
			break
		}
		if command.ProcessState != nil {
			t.Fatalf("crash helper exited before opening transaction: %v", command.ProcessState)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = os.Stat(marker); err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatalf("helper never opened the uncommitted transaction: %v", err)
	}
	if err = command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	recovered, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	check, err := recovered.IntegrityCheck(context.Background())
	if err != nil || len(check) != 1 || check[0] != "ok" {
		t.Fatalf("recovery integrity=%v err=%v", check, err)
	}
	var uncommitted int
	if err = recovered.DB.QueryRow(`SELECT count(*) FROM import_history WHERE import_id LIKE 'crash-%'`).Scan(&uncommitted); err != nil {
		t.Fatal(err)
	}
	if uncommitted != 0 {
		t.Fatalf("abrupt process death exposed %d uncommitted imports", uncommitted)
	}
	rows, err := recovered.List(context.Background(), request.FleetID, "cluster01", "repo-east")
	if err != nil || len(rows) != 3 {
		t.Fatalf("committed evidence after restart records=%d err=%v", len(rows), err)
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
