package history

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func walSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path + "-wal")
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// holdSnapshot starts a read transaction, as a long history export does.
func holdSnapshot(t *testing.T, s *Store) *sql.Tx {
	t.Helper()
	tx, err := s.DB.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = tx.QueryRow(`SELECT count(*) FROM metadata_observations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return tx
}

// writeWAL adds about 20 MiB to the write-ahead log.
func writeWAL(t *testing.T, s *Store) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS test_filler(data BLOB)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<20) INSERT INTO test_filler SELECT randomblob(1048576) FROM n`,
	} {
		if _, err := s.DB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

// Each cycle of a fleet collects while an export reads, and the export ends
// last. The log must not keep the data of every cycle.
func TestWALIsReclaimedWhenAReaderOutlivesEveryWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	for cycle := 1; cycle <= 3; cycle++ {
		reader, err := OpenReadOnly(path)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := holdSnapshot(t, reader)
		writer, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		writeWAL(t, writer)
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err = snapshot.Rollback(); err != nil {
			t.Fatal(err)
		}
		if err = reader.Close(); err != nil {
			t.Fatal(err)
		}
		if size := walSize(t, path); size != 0 {
			t.Fatalf("cycle %d left a write-ahead log of %d bytes", cycle, size)
		}
	}
	check, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var rows int
	if err = check.DB.QueryRow(`SELECT count(*) FROM test_filler`).Scan(&rows); err != nil || rows != 60 {
		t.Fatalf("rows after reclaiming the log=%d err=%v, want 60", rows, err)
	}
}

func TestCloseDoesNotDisturbAnotherReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	long, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer long.Close()
	snapshot := holdSnapshot(t, long)
	defer snapshot.Rollback()
	writeWAL(t, writer)
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	short, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = short.Close(); err != nil {
		t.Fatal(err)
	}
	var tables int
	if err = snapshot.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='test_filler'`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("the open snapshot changed: tables=%d err=%v", tables, err)
	}
}
