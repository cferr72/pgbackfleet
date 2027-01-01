package history

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

const (
	// maxIdleWAL is the size of the write-ahead log above which a closing store
	// returns its space.
	maxIdleWAL = 16 << 20
	// recoveryWait bounds the wait for another process that rebuilds the index
	// of the write-ahead log. That takes about 5 s for 10 GB.
	recoveryWait = time.Minute
	// sqliteBusyRecovery is SQLITE_BUSY_RECOVERY.
	sqliteBusyRecovery = 261
)

// waitForRecovery repeats an operation that fails only because another process
// is still recovering the write-ahead log. Each attempt waits for the busy
// timeout of the connection.
func waitForRecovery(operation func() error) error {
	deadline := time.Now().Add(recoveryWait)
	for {
		err := operation()
		var failure *sqlite.Error
		if !errors.As(err, &failure) || failure.Code() != sqliteBusyRecovery || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// reclaimWAL copies a large write-ahead log into the database and empties it.
// SQLite does this only when the last connection to close can write. A
// collection usually closes before a long export does, so without this step the
// log keeps the data of every collection, and each later open reads all of it.
//
// It is best effort: with another reader or writer active, or without write
// permission, the log stays and a later close tries again. The stored evidence
// is the same in each case.
func reclaimWAL(path string) {
	if path == "" {
		return
	}
	info, err := os.Stat(path + "-wal")
	if err != nil || info.Size() <= maxIdleWAL {
		return
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() + "?mode=rw&_pragma=busy_timeout(0)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// The passive step does the long copy without blocking writers.
	for _, mode := range []string{"PASSIVE", "TRUNCATE"} {
		if _, err = db.Exec(`PRAGMA wal_checkpoint(` + mode + `)`); err != nil {
			return
		}
	}
}
