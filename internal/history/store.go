// Package history stores append-only, inspectable pgBackRest metadata evidence.
// The database contains no credentials and never invokes pgBackRest.
package history

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
)

const SchemaVersion = 1

type Store struct {
	DB   *sql.DB
	path string
}

type PolicyAssessment struct {
	ID, TargetID, PolicyID string
	AssessedAt             time.Time
	Result                 json.RawMessage
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = secureWritablePath(abs); err != nil {
		return nil, err
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String() + "?mode=rw&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// WAL lets a long, consistent read transaction coexist with ingestion from
	// another process. Without it SQLite's rollback journal would hold writers
	// behind a full-history export.
	if err = waitForRecovery(func() error {
		_, e := db.ExecContext(context.Background(), `PRAGMA journal_mode=WAL`)
		return e
	}); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable SQLite WAL for concurrent history readers: %w", err)
	}
	s := &Store{DB: db, path: abs}
	if err = s.Migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// OpenReadOnly opens an existing history database without migrations or file creation.
func OpenReadOnly(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, errors.New("history database must already exist")
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("history database must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("history database permissions must be private (0600 or stricter)")
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String() + "?mode=ro&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// The first read of the file recovers the write-ahead log, or waits for it.
	if err = waitForRecovery(func() error {
		var version int
		return db.QueryRowContext(context.Background(), `PRAGMA schema_version`).Scan(&version)
	}); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{DB: db, path: abs}, nil
}

func secureWritablePath(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		f, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if createErr != nil {
			return createErr
		}
		return f.Close()
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("history database must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("history database permissions must be private (0600 or stricter)")
	}
	return nil
}

// Close closes the database and returns the space of a large write-ahead log.
func (s *Store) Close() error {
	if err := s.DB.Close(); err != nil {
		return err
	}
	reclaimWAL(s.path)
	return nil
}

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	var version int
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&version)
	if err != nil {
		return err
	}
	if version > SchemaVersion {
		return fmt.Errorf("database schema %d is newer than supported %d", version, SchemaVersion)
	}
	if version == 0 {
		stmts := []string{
			`CREATE TABLE fleets(fleet_id TEXT PRIMARY KEY, created_at TEXT NOT NULL)`,
			`CREATE TABLE targets(fleet_id TEXT NOT NULL, target_id TEXT NOT NULL, cluster_id TEXT NOT NULL, host_id TEXT NOT NULL, stanza TEXT NOT NULL, configured_system_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(fleet_id,target_id), FOREIGN KEY(fleet_id) REFERENCES fleets(fleet_id))`,
			`CREATE TABLE cluster_generations(fleet_id TEXT NOT NULL, cluster_id TEXT NOT NULL, system_id TEXT NOT NULL, pg_version TEXT NOT NULL, first_seen TEXT NOT NULL, PRIMARY KEY(fleet_id,cluster_id,system_id,pg_version))`,
			`CREATE TABLE repositories(fleet_id TEXT NOT NULL, repository_id TEXT NOT NULL, first_seen TEXT NOT NULL, PRIMARY KEY(fleet_id,repository_id), FOREIGN KEY(fleet_id) REFERENCES fleets(fleet_id))`,
			`CREATE TABLE metadata_observations(observation_id TEXT PRIMARY KEY, fleet_id TEXT NOT NULL, target_id TEXT NOT NULL, repository_id TEXT NOT NULL, repo_index INTEGER NOT NULL, observed_at TEXT NOT NULL, ingested_at TEXT NOT NULL, source TEXT NOT NULL, source_id TEXT NOT NULL, raw_sha256 TEXT NOT NULL, collection_state TEXT NOT NULL, payload_json TEXT NOT NULL, FOREIGN KEY(fleet_id,target_id) REFERENCES targets(fleet_id,target_id), FOREIGN KEY(fleet_id,repository_id) REFERENCES repositories(fleet_id,repository_id), UNIQUE(fleet_id,target_id,repository_id,observed_at,raw_sha256,source_id))`,
			`CREATE TABLE backups(fleet_id TEXT NOT NULL, cluster_id TEXT NOT NULL, system_id TEXT NOT NULL, pg_version TEXT NOT NULL, repository_id TEXT NOT NULL, backup_id TEXT NOT NULL, backup_type TEXT NOT NULL, label TEXT NOT NULL, first_observed_at TEXT NOT NULL, PRIMARY KEY(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id), FOREIGN KEY(fleet_id,cluster_id,system_id,pg_version) REFERENCES cluster_generations(fleet_id,cluster_id,system_id,pg_version), FOREIGN KEY(fleet_id,repository_id) REFERENCES repositories(fleet_id,repository_id))`,
			`CREATE TABLE backup_observations(observation_id TEXT NOT NULL, fleet_id TEXT NOT NULL, cluster_id TEXT NOT NULL, system_id TEXT NOT NULL, pg_version TEXT NOT NULL, repository_id TEXT NOT NULL, backup_id TEXT NOT NULL, observed_at TEXT NOT NULL, started_at TEXT, completed_at TEXT, duration_ns INTEGER, size_bytes INTEGER, backup_type TEXT NOT NULL, error_state TEXT NOT NULL, error_value INTEGER, provenance TEXT NOT NULL, quality_warning TEXT NOT NULL DEFAULT '', PRIMARY KEY(observation_id,backup_id), FOREIGN KEY(observation_id) REFERENCES metadata_observations(observation_id), FOREIGN KEY(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id) REFERENCES backups(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id))`,
			`CREATE TABLE policy_assessments(assessment_id TEXT PRIMARY KEY, fleet_id TEXT NOT NULL, target_id TEXT NOT NULL, assessed_at TEXT NOT NULL, policy_id TEXT NOT NULL, result_json TEXT NOT NULL)`,
			`CREATE TABLE import_history(import_id TEXT PRIMARY KEY, fleet_id TEXT NOT NULL, source_path TEXT NOT NULL, source_id TEXT NOT NULL, imported_at TEXT NOT NULL, observations INTEGER NOT NULL, backups INTEGER NOT NULL, warnings INTEGER NOT NULL, result TEXT NOT NULL)`,
			`CREATE TABLE data_quality_warnings(warning_id TEXT PRIMARY KEY, observation_id TEXT NOT NULL, backup_id TEXT NOT NULL DEFAULT '', code TEXT NOT NULL, message TEXT NOT NULL, created_at TEXT NOT NULL, FOREIGN KEY(observation_id) REFERENCES metadata_observations(observation_id))`,
			`CREATE INDEX backup_obs_lookup ON backup_observations(fleet_id,cluster_id,repository_id,backup_type,completed_at)`,
			`CREATE INDEX metadata_obs_lookup ON metadata_observations(fleet_id,target_id,observed_at)`,
			`INSERT INTO schema_migrations(version,applied_at) VALUES(1,datetime('now'))`,
		}
		for _, q := range stmts {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("migration 1: %w", err)
			}
		}
	}
	return tx.Commit()
}

type ImportRequest struct {
	FleetID    string
	Target     config.Target
	Data       []byte
	ObservedAt time.Time
	IngestedAt time.Time
	Source     string
	SourceID   string
	SourcePath string
}
type ImportResult struct {
	Observations, Backups, Warnings int
	Duplicate                       bool
}

func (s *Store) Import(ctx context.Context, r ImportRequest) (ImportResult, error) {
	if r.FleetID == "" || r.Target.ID == "" || r.ObservedAt.IsZero() {
		return ImportResult{}, errors.New("fleet, target and source observation timestamp are required")
	}
	if r.IngestedAt.IsZero() {
		r.IngestedAt = time.Now().UTC()
	}
	r.IngestedAt = r.IngestedAt.UTC()
	r.ObservedAt = r.ObservedAt.UTC()
	if r.Source == "" {
		r.Source = "operator-json"
	}
	if r.SourceID == "" {
		r.SourceID = r.Source
	}
	obs, err := metadata.Normalize(r.Data, r.Target, r.ObservedAt)
	if err != nil {
		return ImportResult{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO fleets VALUES(?,?) ON CONFLICT DO NOTHING`, r.FleetID, r.IngestedAt.Format(time.RFC3339Nano)); err != nil {
		return ImportResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO targets(fleet_id,target_id,cluster_id,host_id,stanza,configured_system_id) VALUES(?,?,?,?,?,?) ON CONFLICT(fleet_id,target_id) DO UPDATE SET cluster_id=excluded.cluster_id,host_id=excluded.host_id,stanza=excluded.stanza,configured_system_id=excluded.configured_system_id`, r.FleetID, r.Target.ID, r.Target.ClusterID, r.Target.HostID, r.Target.Stanza, r.Target.SystemID); err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{}
	for _, o := range obs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO repositories VALUES(?,?,?) ON CONFLICT DO NOTHING`, r.FleetID, o.RepositoryID, o.ObservedAt.Format(time.RFC3339Nano)); err != nil {
			return res, err
		}
		payload, _ := json.Marshal(o)
		_, err = tx.ExecContext(ctx, `INSERT INTO metadata_observations VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, o.ID, r.FleetID, o.TargetID, o.RepositoryID, o.RepoIndex, o.ObservedAt.Format(time.RFC3339Nano), r.IngestedAt.Format(time.RFC3339Nano), r.Source, r.SourceID, o.RawSHA256, string(o.BackupCollectionState), string(payload))
		if err != nil {
			return res, err
		}
		var inserted int
		if err = tx.QueryRowContext(ctx, `SELECT changes()`).Scan(&inserted); err != nil {
			return res, err
		}
		if inserted == 0 {
			res.Duplicate = true
			continue
		}
		res.Observations++
		for _, b := range o.Backups {
			if b.SystemID == "" || b.PGVersion == "" {
				res.Warnings++
				continue
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO cluster_generations VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, r.FleetID, o.ClusterID, b.SystemID, b.PGVersion, o.ObservedAt.Format(time.RFC3339Nano)); err != nil {
				return res, err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO backups VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, r.FleetID, o.ClusterID, b.SystemID, b.PGVersion, o.RepositoryID, b.ID, b.Type, b.Label, o.ObservedAt.Format(time.RFC3339Nano))
			if err != nil {
				return res, err
			}
			var start, stop any
			var duration any
			warning := ""
			code := ""
			if b.Start != nil {
				start = b.Start.UTC().Format(time.RFC3339Nano)
			}
			if b.Stop != nil {
				stop = b.Stop.UTC().Format(time.RFC3339Nano)
			}
			if b.Start != nil && b.Stop != nil {
				d := b.Stop.Sub(*b.Start)
				if d > 0 {
					duration = int64(d)
				} else {
					warning = "completion is not after start"
					code = "invalid_duration"
					res.Warnings++
				}
			}
			if b.Stop != nil && b.Stop.After(r.IngestedAt.Add(5*time.Minute)) {
				warning = "completion timestamp is in the future"
				code = "future_completion"
				res.Warnings++
			}
			var size any
			if b.Size != nil && *b.Size >= 0 {
				size = *b.Size
			} else if b.Size != nil {
				warning = "negative backup size"
				code = "invalid_size"
				res.Warnings++
			}
			if (b.Start != nil && b.Start.Year() < 2000) || (b.Stop != nil && b.Stop.Year() < 2000) {
				warning = "backup timestamp predates 2000"
				code = "suspicious_timestamp"
				res.Warnings++
			}
			var existingType, existingLabel string
			e2 := tx.QueryRowContext(ctx, `SELECT backup_type,label FROM backups WHERE fleet_id=? AND cluster_id=? AND system_id=? AND pg_version=? AND repository_id=? AND backup_id=?`, r.FleetID, o.ClusterID, b.SystemID, b.PGVersion, o.RepositoryID, b.ID).Scan(&existingType, &existingLabel)
			if e2 != nil && !errors.Is(e2, sql.ErrNoRows) {
				return res, e2
			}
			if e2 == nil && (existingType != b.Type || existingLabel != b.Label) {
				warning = "repeated backup identity has conflicting type or label"
				code = "conflicting_backup_observation"
				res.Warnings++
			}
			var errorVal any
			if b.Error != nil {
				if *b.Error {
					errorVal = 1
				} else {
					errorVal = 0
				}
			}
			provenance := "observed_metadata"
			if warning != "" {
				provenance = "observed_metadata_with_warning"
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO backup_observations(observation_id,fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id,observed_at,started_at,completed_at,duration_ns,size_bytes,backup_type,error_state,error_value,provenance,quality_warning) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, o.ID, r.FleetID, o.ClusterID, b.SystemID, b.PGVersion, o.RepositoryID, b.ID, o.ObservedAt.Format(time.RFC3339Nano), start, stop, duration, size, b.Type, string(b.ErrorState), errorVal, provenance, warning)
			if err != nil {
				return res, err
			}
			res.Backups++
			if warning != "" {
				wid := shortID(o.ID + b.ID + code + warning)
				if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO data_quality_warnings VALUES(?,?,?,?,?,?)`, wid, o.ID, b.ID, code, warning, r.IngestedAt.Format(time.RFC3339Nano)); err != nil {
					return res, err
				}
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO import_history VALUES(?,?,?,?,?,?,?,?,?)`, shortID(r.FleetID+r.Target.ID+r.ObservedAt.String()+r.SourceID+r.SourcePath+r.IngestedAt.String()), r.FleetID, r.SourcePath, r.SourceID, r.IngestedAt.Format(time.RFC3339Nano), res.Observations, res.Backups, res.Warnings, "committed"); err != nil {
		return res, err
	}
	if err = tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func shortID(s string) string { h := sha256.Sum256([]byte(s)); return fmt.Sprintf("%x", h[:16]) }

type Record struct {
	FleetID         string        `json:"fleet_id"`
	TargetID        string        `json:"target_id"`
	ClusterID       string        `json:"cluster_id"`
	SystemID        string        `json:"system_id"`
	PGVersion       string        `json:"pg_version"`
	RepositoryID    string        `json:"repository_id"`
	BackupID        string        `json:"backup_id"`
	BackupType      string        `json:"backup_type"`
	Label           string        `json:"label"`
	StartedAt       *time.Time    `json:"started_at,omitempty"`
	CompletedAt     *time.Time    `json:"completed_at,omitempty"`
	Duration        time.Duration `json:"duration_ns,omitempty"`
	SizeBytes       int64         `json:"size_bytes,omitempty"`
	ObservedAt      time.Time     `json:"observed_at"`
	Provenance      string        `json:"provenance"`
	Warning         string        `json:"quality_warning,omitempty"`
	CollectionState string        `json:"collection_state,omitempty"`
	Source          string        `json:"source"`
	SourceID        string        `json:"source_id"`
	RawSHA256       string        `json:"raw_sha256"`
	ErrorState      string        `json:"error_state"`
	ErrorValue      *bool         `json:"error_value,omitempty"`
}

func (s *Store) List(ctx context.Context, fleet, cluster, repo string) ([]Record, error) {
	q := `SELECT bo.fleet_id,bo.cluster_id,bo.system_id,bo.pg_version,bo.repository_id,bo.backup_id,bo.backup_type,b.label,bo.started_at,bo.completed_at,bo.duration_ns,bo.size_bytes,bo.observed_at,bo.provenance,bo.quality_warning,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,bo.error_state,bo.error_value,mo.collection_state FROM backup_observations bo JOIN backups b USING(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id) JOIN metadata_observations mo USING(observation_id) WHERE (?='' OR bo.fleet_id=?) AND (?='' OR bo.cluster_id=?) AND (?='' OR bo.repository_id=?) ORDER BY bo.observed_at,bo.backup_id`
	rows, err := s.DB.QueryContext(ctx, q, fleet, fleet, cluster, cluster, repo, repo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var x Record
		var start, stop sql.NullString
		var dur, size, errorVal sql.NullInt64
		var observed string
		if err = rows.Scan(&x.FleetID, &x.ClusterID, &x.SystemID, &x.PGVersion, &x.RepositoryID, &x.BackupID, &x.BackupType, &x.Label, &start, &stop, &dur, &size, &observed, &x.Provenance, &x.Warning, &x.TargetID, &x.Source, &x.SourceID, &x.RawSHA256, &x.ErrorState, &errorVal, &x.CollectionState); err != nil {
			return nil, err
		}
		if start.Valid {
			t, e := time.Parse(time.RFC3339Nano, start.String)
			if e != nil {
				return nil, e
			}
			x.StartedAt = &t
		}
		if stop.Valid {
			t, e := time.Parse(time.RFC3339Nano, stop.String)
			if e != nil {
				return nil, e
			}
			x.CompletedAt = &t
		}
		if dur.Valid {
			x.Duration = time.Duration(dur.Int64)
		}
		if size.Valid {
			x.SizeBytes = size.Int64
		}
		if errorVal.Valid {
			v := errorVal.Int64 != 0
			x.ErrorValue = &v
		}
		if x.ObservedAt, err = time.Parse(time.RFC3339Nano, observed); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Keep metadata-only observations visible. Without these sentinels, an
	// empty newer inventory vanishes from List and older backup rows can
	// incorrectly prove that an expired base is still present.
	emptyQuery := `SELECT mo.fleet_id,t.cluster_id,t.configured_system_id,'',mo.repository_id,'','','',NULL,NULL,NULL,NULL,mo.observed_at,'',mo.collection_state,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,'',NULL,mo.collection_state FROM metadata_observations mo JOIN targets t USING(fleet_id,target_id) WHERE (?='' OR mo.fleet_id=?) AND (?='' OR t.cluster_id=?) AND (?='' OR mo.repository_id=?) AND NOT EXISTS (SELECT 1 FROM backup_observations bo WHERE bo.observation_id=mo.observation_id) ORDER BY mo.observed_at`
	rows, err = s.DB.QueryContext(ctx, emptyQuery, fleet, fleet, cluster, cluster, repo, repo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x Record
		var start, stop sql.NullString
		var dur, size, errorVal sql.NullInt64
		var observed string
		if err = rows.Scan(&x.FleetID, &x.ClusterID, &x.SystemID, &x.PGVersion, &x.RepositoryID, &x.BackupID, &x.BackupType, &x.Label, &start, &stop, &dur, &size, &observed, &x.Provenance, &x.Warning, &x.TargetID, &x.Source, &x.SourceID, &x.RawSHA256, &x.ErrorState, &errorVal, &x.CollectionState); err != nil {
			return nil, err
		}
		if x.ObservedAt, err = time.Parse(time.RFC3339Nano, observed); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Export retains the historical byte-returning API. Call ExportTo when the
// caller can stream to a file or other writer and wants bounded memory use.
func (s *Store) Export(ctx context.Context, fleet string) ([]byte, error) {
	var out bytes.Buffer
	if err := s.ExportTo(ctx, fleet, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ExportTo writes the logical history export incrementally. All sections are
// read through one SQLite transaction so the exported evidence is a single
// consistent snapshot while other connections may continue ingesting in WAL
// mode. The writer is not closed by this method.
func (s *Store) ExportTo(ctx context.Context, fleet string, w io.Writer) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	buffered := bufio.NewWriterSize(w, 64*1024)
	type Snapshot struct {
		ID           string          `json:"observation_id"`
		TargetID     string          `json:"target_id"`
		RepositoryID string          `json:"repository_id"`
		ObservedAt   string          `json:"observed_at"`
		IngestedAt   string          `json:"ingested_at"`
		Source       string          `json:"source"`
		SourceID     string          `json:"source_id"`
		RawSHA256    string          `json:"raw_sha256"`
		Payload      json.RawMessage `json:"normalized_payload"`
	}
	write := func(v string) error { _, e := io.WriteString(buffered, v); return e }
	if err = write("{\n  \"schema_version\": 1,\n  \"records\": ["); err != nil {
		return err
	}
	first := true
	var itemBuffer bytes.Buffer
	itemEncoder := json.NewEncoder(&itemBuffer)
	itemEncoder.SetIndent("    ", "  ")
	writeItem := func(v any) error {
		itemBuffer.Reset()
		if e := itemEncoder.Encode(v); e != nil {
			return e
		}
		b := itemBuffer.Bytes()
		b = b[:len(b)-1]
		if !first {
			if e := write(",\n"); e != nil {
				return e
			}
		} else if e := write("\n"); e != nil {
			return e
		}
		if e := write("    "); e != nil {
			return e
		}
		first = false
		_, e := buffered.Write(b)
		return e
	}
	closeItems := func() error {
		if first {
			return write("]")
		}
		return write("\n  ]")
	}
	rows, err := tx.QueryContext(ctx, `SELECT bo.fleet_id,bo.cluster_id,bo.system_id,bo.pg_version,bo.repository_id,bo.backup_id,bo.backup_type,b.label,bo.started_at,bo.completed_at,bo.duration_ns,bo.size_bytes,bo.observed_at,bo.provenance,bo.quality_warning,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,bo.error_state,bo.error_value,mo.collection_state FROM backup_observations bo JOIN backups b USING(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id) JOIN metadata_observations mo USING(observation_id) WHERE (?='' OR bo.fleet_id=?) ORDER BY bo.observed_at,bo.backup_id`, fleet, fleet)
	if err != nil {
		return err
	}
	for rows.Next() {
		x, scanErr := scanExportRecord(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		if err = writeItem(x); err != nil {
			rows.Close()
			return err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	// Match List's established ordering: backup observations first, then
	// metadata-only sentinels in their observed-at order.
	rows, err = tx.QueryContext(ctx, `SELECT mo.fleet_id,t.cluster_id,t.configured_system_id,'',mo.repository_id,'','','',NULL,NULL,NULL,NULL,mo.observed_at,'',mo.collection_state,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,'',NULL,mo.collection_state FROM metadata_observations mo JOIN targets t USING(fleet_id,target_id) WHERE (?='' OR mo.fleet_id=?) AND NOT EXISTS (SELECT 1 FROM backup_observations bo WHERE bo.observation_id=mo.observation_id) ORDER BY mo.observed_at`, fleet, fleet)
	if err != nil {
		return err
	}
	for rows.Next() {
		x, scanErr := scanExportRecord(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		if err = writeItem(x); err != nil {
			rows.Close()
			return err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = closeItems(); err != nil {
		return err
	}
	if err = write(",\n  \"snapshots\": ["); err != nil {
		return err
	}
	first = true
	rows, err = tx.QueryContext(ctx, `SELECT observation_id,target_id,repository_id,observed_at,ingested_at,source,source_id,raw_sha256,payload_json FROM metadata_observations WHERE (?='' OR fleet_id=?) ORDER BY observed_at`, fleet, fleet)
	if err != nil {
		return err
	}
	for rows.Next() {
		var x Snapshot
		var payload string
		if err = rows.Scan(&x.ID, &x.TargetID, &x.RepositoryID, &x.ObservedAt, &x.IngestedAt, &x.Source, &x.SourceID, &x.RawSHA256, &payload); err != nil {
			rows.Close()
			return err
		}
		x.Payload = json.RawMessage(payload)
		if err = writeItem(x); err != nil {
			rows.Close()
			return err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = closeItems(); err != nil {
		return err
	}
	if err = write(",\n  \"import_history\": ["); err != nil {
		return err
	}
	first = true
	type Ledger struct {
		ID           string `json:"import_id"`
		SourcePath   string `json:"source_path"`
		SourceID     string `json:"source_id"`
		ImportedAt   string `json:"imported_at"`
		Observations int    `json:"observations"`
		Backups      int    `json:"backups"`
		Warnings     int    `json:"warnings"`
		Result       string `json:"result"`
	}
	lrs, err := tx.QueryContext(ctx, `SELECT import_id,source_path,source_id,imported_at,observations,backups,warnings,result FROM import_history WHERE (?='' OR fleet_id=?) ORDER BY imported_at`, fleet, fleet)
	if err != nil {
		return err
	}
	for lrs.Next() {
		var x Ledger
		if err = lrs.Scan(&x.ID, &x.SourcePath, &x.SourceID, &x.ImportedAt, &x.Observations, &x.Backups, &x.Warnings, &x.Result); err != nil {
			lrs.Close()
			return err
		}
		if err = writeItem(x); err != nil {
			lrs.Close()
			return err
		}
	}
	if err = lrs.Err(); err != nil {
		lrs.Close()
		return err
	}
	if err = lrs.Close(); err != nil {
		return err
	}
	if err = closeItems(); err != nil {
		return err
	}
	if err = write(",\n  \"data_quality_warnings\": ["); err != nil {
		return err
	}
	first = true
	type Warning struct {
		ID            string `json:"warning_id"`
		ObservationID string `json:"observation_id"`
		BackupID      string `json:"backup_id"`
		Code          string `json:"code"`
		Message       string `json:"message"`
		CreatedAt     string `json:"created_at"`
	}
	wrs, err := tx.QueryContext(ctx, `SELECT w.warning_id,w.observation_id,w.backup_id,w.code,w.message,w.created_at FROM data_quality_warnings w JOIN metadata_observations m USING(observation_id) WHERE (?='' OR m.fleet_id=?)`, fleet, fleet)
	if err != nil {
		return err
	}
	for wrs.Next() {
		var x Warning
		if err = wrs.Scan(&x.ID, &x.ObservationID, &x.BackupID, &x.Code, &x.Message, &x.CreatedAt); err != nil {
			wrs.Close()
			return err
		}
		if err = writeItem(x); err != nil {
			wrs.Close()
			return err
		}
	}
	if err = wrs.Err(); err != nil {
		wrs.Close()
		return err
	}
	if err = wrs.Close(); err != nil {
		return err
	}
	if err = closeItems(); err != nil {
		return err
	}
	if err = write("\n}"); err != nil {
		return err
	}
	if err = buffered.Flush(); err != nil {
		return err
	}
	return tx.Commit()
}

func scanExportRecord(rows *sql.Rows) (Record, error) {
	var x Record
	var start, stop sql.NullString
	var dur, size, errorVal sql.NullInt64
	var observed string
	err := rows.Scan(&x.FleetID, &x.ClusterID, &x.SystemID, &x.PGVersion, &x.RepositoryID, &x.BackupID, &x.BackupType, &x.Label, &start, &stop, &dur, &size, &observed, &x.Provenance, &x.Warning, &x.TargetID, &x.Source, &x.SourceID, &x.RawSHA256, &x.ErrorState, &errorVal, &x.CollectionState)
	if err != nil {
		return Record{}, err
	}
	if start.Valid {
		t, e := time.Parse(time.RFC3339Nano, start.String)
		if e != nil {
			return Record{}, e
		}
		x.StartedAt = &t
	}
	if stop.Valid {
		t, e := time.Parse(time.RFC3339Nano, stop.String)
		if e != nil {
			return Record{}, e
		}
		x.CompletedAt = &t
	}
	if dur.Valid {
		x.Duration = time.Duration(dur.Int64)
	}
	if size.Valid {
		x.SizeBytes = size.Int64
	}
	if errorVal.Valid {
		v := errorVal.Int64 != 0
		x.ErrorValue = &v
	}
	x.ObservedAt, err = time.Parse(time.RFC3339Nano, observed)
	return x, err
}

func (s *Store) RecordPolicyAssessment(ctx context.Context, id, fleet, target, policy string, at time.Time, result any) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO policy_assessments VALUES(?,?,?,?,?,?)`, id, fleet, target, at.UTC().Format(time.RFC3339Nano), policy, string(b))
	return err
}

func (s *Store) ListPolicyAssessments(ctx context.Context, fleet, target string) ([]PolicyAssessment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT assessment_id,target_id,policy_id,assessed_at,result_json FROM policy_assessments WHERE fleet_id=? AND (?='' OR target_id=?) ORDER BY assessed_at,assessment_id`, fleet, target, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyAssessment{}
	for rows.Next() {
		var x PolicyAssessment
		var at string
		var result string
		if err := rows.Scan(&x.ID, &x.TargetID, &x.PolicyID, &at, &result); err != nil {
			return nil, err
		}
		x.Result = json.RawMessage(result)
		x.AssessedAt, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, fmt.Errorf("parse historical policy assessment timestamp: %w", err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// BackupTo creates a consistent, standalone SQLite snapshot using VACUUM INTO.
func (s *Store) BackupTo(ctx context.Context, path string) error {
	if path == "" {
		return errors.New("backup output path is required")
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("backup output already exists")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(abs), ".pgbackfleet-history-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "snapshot.sqlite")
	escaped := strings.ReplaceAll(tmp, "'", "''")
	if _, err = s.DB.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0600); err != nil {
		return err
	}
	if err = os.Link(tmp, abs); err != nil {
		return fmt.Errorf("create private history snapshot: %w", err)
	}
	return nil
}
