package history

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"pgbackfleet/internal/config"
)

// TestPhase7HistoryExportMeasurement is an opt-in, process-isolated scale
// harness. HISTORY_EXPORT_MODE=seed creates a disposable database; run mode
// is baseline or stream. It reports process peak RSS and Go allocation/GC
// deltas so each invocation can be run as a separate repetition.
func TestPhase7HistoryExportMeasurement(t *testing.T) {
	mode := os.Getenv("HISTORY_EXPORT_MODE")
	if mode == "" {
		t.Skip("opt-in Phase 7 history export measurement")
	}
	db := os.Getenv("HISTORY_EXPORT_DB")
	if db == "" {
		t.Fatal("HISTORY_EXPORT_DB is required")
	}
	n := 100000
	if raw := os.Getenv("HISTORY_EXPORT_RECORDS"); raw != "" {
		if _, err := fmt.Sscan(raw, &n); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "seed" {
		seedExportDatabase(t, db, n)
		return
	}
	store, err := OpenReadOnly(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	writer, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	raw, target, now := phase7ImportSeed(t)
	target.ID, target.ClusterID, target.HostID = "target-0001", "cluster-0001", "host-0001"
	target.Repositories = []config.Repository{{ID: "repo-0001", Index: 1}}
	request := ImportRequest{FleetID: "phase7-export", Target: target, Data: raw, ObservedAt: now.Add(24 * time.Hour), IngestedAt: now.Add(24 * time.Hour), Source: "phase7-measure", SourceID: fmt.Sprintf("export-ingest-%d", time.Now().UnixNano())}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	started := time.Now()
	var ingestLatency time.Duration
	if mode == "stream" {
		method := reflect.ValueOf(store).MethodByName("ExportTo")
		if !method.IsValid() {
			t.Fatal("streaming export method is not present")
		}
		startedIngest := make(chan struct{})
		resume := make(chan struct{})
		w := &measureExportWriter{started: startedIngest, resume: resume}
		exportDone := make(chan error, 1)
		go func() {
			result := method.Call([]reflect.Value{reflect.ValueOf(context.Background()), reflect.ValueOf("phase7-export"), reflect.ValueOf(w)})
			if !result[0].IsNil() {
				exportDone <- result[0].Interface().(error)
				return
			}
			exportDone <- nil
		}()
		<-startedIngest
		writeAt := time.Now()
		if _, err = writer.Import(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		ingestLatency = time.Since(writeAt)
		close(resume)
		if err = <-exportDone; err != nil {
			t.Fatal(err)
		}
	} else if mode == "baseline" {
		ready := make(chan struct{})
		writeDone := make(chan error, 1)
		go func() {
			close(ready)
			_, writeErr := writer.Import(context.Background(), request)
			writeDone <- writeErr
		}()
		<-ready
		writeAt := time.Now()
		if _, err = store.Export(context.Background(), "phase7-export"); err != nil {
			t.Fatal(err)
		}
		if err = <-writeDone; err != nil {
			t.Fatal(err)
		}
		ingestLatency = time.Since(writeAt)
	} else {
		t.Fatalf("unknown HISTORY_EXPORT_MODE %q", mode)
	}
	if err = removeMeasuredImport(writer, request.SourceID); err != nil {
		t.Fatal(err)
	}
	duration := time.Since(started)
	runtime.ReadMemStats(&after)
	if profilePath := os.Getenv("HISTORY_EXPORT_ALLOC_PROFILE"); profilePath != "" {
		f, profileErr := os.Create(profilePath)
		if profileErr != nil {
			t.Fatal(profileErr)
		}
		if profileErr = pprof.Lookup("allocs").WriteTo(f, 1); profileErr != nil {
			t.Fatal(profileErr)
		}
		if profileErr = f.Close(); profileErr != nil {
			t.Fatal(profileErr)
		}
	}
	var peak float64
	if data, e := os.ReadFile("/proc/self/status"); e == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "VmHWM:") {
				var kib float64
				_, _ = fmt.Sscanf(strings.Fields(line)[1], "%f", &kib)
				peak = kib / 1024
				break
			}
		}
	}
	fmt.Printf("PHASE7_EXPORT_METRICS mode=%s records=%d elapsed_ms=%d total_alloc_bytes=%d mallocs=%d gc_cycles=%d gc_pause_ns=%d heap_alloc_delta=%d peak_rss_mib=%.1f concurrent_ingest_ms=%d\n", mode, n, duration.Milliseconds(), after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs, after.NumGC-before.NumGC, after.PauseTotalNs-before.PauseTotalNs, int64(after.HeapAlloc)-int64(before.HeapAlloc), peak, ingestLatency.Milliseconds())
}

func removeMeasuredImport(store *Store, sourceID string) error {
	rows, err := store.DB.Query(`SELECT observation_id FROM metadata_observations WHERE fleet_id=? AND source_id=?`, "phase7-export", sourceID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	tx, err := store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err = tx.Exec(`DELETE FROM backup_observations WHERE observation_id=?`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(`DELETE FROM data_quality_warnings WHERE observation_id=?`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(`DELETE FROM metadata_observations WHERE observation_id=?`, id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`DELETE FROM import_history WHERE fleet_id=? AND source_id=?`, "phase7-export", sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

func seedExportDatabase(t *testing.T, path string, n int) {
	t.Helper()
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	if err = s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO fleets VALUES('phase7-export','2026-12-20T00:00:00Z')`,
		`INSERT INTO targets VALUES('phase7-export','target-0001','cluster-0001','host-0001','demo','system-0001')`,
		`INSERT INTO repositories VALUES('phase7-export','repo-0001','2026-12-20T00:00:00Z')`,
	}
	for _, q := range statements {
		if _, err = tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	obs, err := tx.Prepare(`INSERT INTO metadata_observations VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	backups, err := tx.Prepare(`INSERT INTO backups VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	bo, err := tx.Prepare(`INSERT INTO backup_observations VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"backup":[{"name":"20261220-000000F","type":"full","timestamp":{"start":"2026-12-20 00:00:00","stop":"2026-12-20 00:01:00"},"info":{"size":1048576}}]}`
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("observation-%07d", i)
		backupID := fmt.Sprintf("backup-%07d", i)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano)
		if _, err = obs.Exec(id, "phase7-export", "target-0001", "repo-0001", 1, at, at, "synthetic", id, strings.Repeat("a", 64), "VALUE", payload); err != nil {
			t.Fatal(err)
		}
		if _, err = backups.Exec("phase7-export", "cluster-0001", "system-0001", "17", "repo-0001", backupID, "full", backupID, at); err != nil {
			t.Fatal(err)
		}
		if _, err = bo.Exec(id, "phase7-export", "cluster-0001", "system-0001", "17", "repo-0001", backupID, at, at, at, int64(time.Minute), int64(1048576), "full", "FALSE", nil, "observed_metadata", ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []*sql.Stmt{obs, backups, bo} {
		_ = stmt.Close()
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
}

type measureExportWriter struct {
	once    sync.Once
	started chan struct{}
	resume  <-chan struct{}
}

func (w *measureExportWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(`"fleet_id"`)) {
		w.once.Do(func() { close(w.started); <-w.resume })
	}
	return len(p), nil
}
