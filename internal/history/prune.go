package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// pruneBatch bounds how long one transaction holds the write lock, so that a
// collection running at the same time stays within its busy timeout.
const pruneBatch = 500

// PruneResult counts metadata observations, each with its backup rows.
type PruneResult struct {
	Observations int `json:"observations"` // in the selected fleet
	Older        int `json:"older_than_cutoff"`
	Removed      int `json:"removed"` // removable, in a preview
}

// PrunePreview reports what Prune would remove and changes nothing.
func (s *Store) PrunePreview(ctx context.Context, fleet string, cutoff time.Time) (PruneResult, error) {
	_, result, err := s.superseded(ctx, fleet, cutoff)
	return result, err
}

// Prune removes the observations made before cutoff that no reader needs at any
// as-of time from cutoff on: ListForPlanning, ListForEstimates and ListForReview
// return the same rows as before. Every backup keeps its newest observation.
//
// It first writes a complete backup to backupPath and chooses the observations
// from that verified copy, so nothing is removed that the backup does not hold.
// Rows are removed in batches. An interrupted run leaves a valid history, and
// running it again removes the rest.
func (s *Store) Prune(ctx context.Context, fleet string, cutoff time.Time, backupPath string) (PruneResult, error) {
	if err := s.BackupTo(ctx, backupPath); err != nil {
		return PruneResult{}, fmt.Errorf("back up the history before pruning: %w", err)
	}
	ids, result, err := supersededInBackup(ctx, backupPath, fleet, cutoff)
	if err != nil {
		return PruneResult{}, err
	}
	result.Removed = 0
	if len(ids) == 0 {
		return result, nil
	}
	// Removing an observation looks up its warnings, which have no index in
	// schema version 1. The index is additive: earlier versions ignore it.
	if _, err := s.DB.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS data_quality_warnings_observation ON data_quality_warnings(observation_id)`); err != nil {
		return result, err
	}
	for len(ids) > 0 {
		n := min(pruneBatch, len(ids))
		removed, err := s.removeObservations(ctx, ids[:n])
		if err != nil {
			return result, err
		}
		result.Removed += removed
		ids = ids[n:]
	}
	return result, nil
}

// Compact returns the space of removed rows to the file system.
func (s *Store) Compact(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `VACUUM`); err != nil {
		return err
	}
	var busy, logged, checkpointed int
	if err := s.DB.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logged, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("the database is in use")
	}
	return nil
}

func supersededInBackup(ctx context.Context, path, fleet string, cutoff time.Time) ([]string, PruneResult, error) {
	backup, err := OpenReadOnly(path)
	if err != nil {
		return nil, PruneResult{}, fmt.Errorf("open the backup: %w", err)
	}
	defer backup.Close()
	check, err := backup.IntegrityCheck(ctx)
	if err != nil {
		return nil, PruneResult{}, fmt.Errorf("check the backup: %w", err)
	}
	if len(check) != 1 || check[0] != "ok" {
		return nil, PruneResult{}, fmt.Errorf("the backup is damaged: %s", strings.Join(check, "; "))
	}
	return backup.superseded(ctx, fleet, cutoff)
}

func (s *Store) removeObservations(ctx context.Context, ids []string) (int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	removed := 0
	for _, id := range ids {
		for _, q := range []string{`DELETE FROM data_quality_warnings WHERE observation_id=?`, `DELETE FROM backup_observations WHERE observation_id=?`} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return 0, err
			}
		}
		done, err := tx.ExecContext(ctx, `DELETE FROM metadata_observations WHERE observation_id=?`, id)
		if err != nil {
			return 0, err
		}
		n, err := done.RowsAffected()
		if err != nil {
			return 0, err
		}
		removed += int(n)
	}
	return removed, tx.Commit()
}

// observationKey is the UNIQUE key of metadata_observations.
type observationKey struct {
	fleet, target, repository, sha, sourceID string
	observed                                 int64
}

// superseded lists the observations that Prune may remove.
//
// For an as-of time from cutoff on, a reader takes the newest row of each of its
// keys. That row is either observed from cutoff on, or it is the newest one
// before cutoff, which the review reducer selects. The exception is a backup
// that completes after cutoff although it was observed before (clock skew): whether it
// counts depends on the as-of time, so such observations always stay.
func (s *Store) superseded(ctx context.Context, fleet string, cutoff time.Time) ([]string, PruneResult, error) {
	keep := map[observationKey]bool{}
	keepRecord := func(r Record) {
		keep[observationKey{r.FleetID, r.TargetID, r.RepositoryID, r.RawSHA256, r.SourceID, r.ObservedAt.UnixNano()}] = true
	}
	// The reducers do not separate fleets, because readers usually select one.
	reducers := map[string]*reviewReducer{}
	err := s.scanHistory(ctx, fleet, func(r Record) {
		if !r.ObservedAt.Before(cutoff) {
			return
		}
		if reducers[r.FleetID] == nil {
			reducers[r.FleetID] = newReviewReducer(cutoff)
		}
		reducers[r.FleetID].add(r)
		if r.CompletedAt != nil && r.CompletedAt.After(cutoff) {
			keepRecord(r)
		}
	})
	if err != nil {
		return nil, PruneResult{}, err
	}
	for _, reducer := range reducers {
		for _, r := range reducer.records() {
			keepRecord(r)
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT observation_id,fleet_id,target_id,repository_id,raw_sha256,source_id,observed_at FROM metadata_observations WHERE (?='' OR fleet_id=?)`, fleet, fleet)
	if err != nil {
		return nil, PruneResult{}, err
	}
	defer rows.Close()
	var ids []string
	var result PruneResult
	for rows.Next() {
		var id, observed sql.RawBytes
		var key observationKey
		if err := rows.Scan(&id, &key.fleet, &key.target, &key.repository, &key.sha, &key.sourceID, &observed); err != nil {
			return nil, PruneResult{}, err
		}
		at, err := time.Parse(time.RFC3339Nano, string(observed))
		if err != nil {
			return nil, PruneResult{}, err
		}
		result.Observations++
		if !at.Before(cutoff) {
			continue
		}
		result.Older++
		key.observed = at.UnixNano()
		if !keep[key] {
			ids = append(ids, string(id))
		}
	}
	result.Removed = len(ids)
	return ids, result, rows.Err()
}
