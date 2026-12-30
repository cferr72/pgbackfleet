package history

import (
	"context"
	"sort"
	"time"
)

// ListForEstimates returns the subset of List(ctx, fleet, cluster, repo) from which
// EstimateFromRecords derives the same estimate as from the whole list, for
// every listed cluster, repository, backup type and method, at this as-of time only.
// Rows are reduced while they are scanned, so memory follows the number of
// distinct backups, not of observations.
//
// ListForPlanning does not fit here: it drops synthetic sources, which
// EstimateFromRecords accepts.
func (s *Store) ListForEstimates(ctx context.Context, fleet, cluster, repo string, asOf time.Time) ([]Record, error) {
	// Empty inventories carry no PostgreSQL version, so they are never evidence
	// for an estimate and only the backup rows are read.
	rows, err := s.DB.QueryContext(ctx, planningBackupQuery, fleet, fleet, cluster, cluster, repo, repo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reducer := estimateReducer{asOf: asOf, newest: map[estimateKey][]*planningRow{}}
	for rows.Next() {
		record, err := scanExportRecord(rows)
		if err != nil {
			return nil, err
		}
		reducer.add(record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return reducer.records(), nil
}

// estimateKey names one selection of EstimateFromRecords. The current
// generation is chosen per cluster and repository, and leaves the other fields
// empty; a duration is chosen per backup within a major version.
type estimateKey struct {
	cluster, repository, backupType, backupID string
	major                                     int
}

type estimateReducer struct {
	asOf     time.Time
	position int
	// Every row tied at the newest observation of its key, because ties decide
	// whether the evidence conflicts.
	newest map[estimateKey][]*planningRow
}

func (e *estimateReducer) add(r Record) {
	e.position++
	major, ok := generationEvidence(r, e.asOf)
	if !ok {
		return
	}
	row := &planningRow{e.position, r}
	e.keep(estimateKey{cluster: r.ClusterID, repository: r.RepositoryID}, row)
	if durationEvidence(r, e.asOf) {
		e.keep(estimateKey{r.ClusterID, r.RepositoryID, r.BackupType, r.BackupID, major}, row)
	}
}

func (e *estimateReducer) keep(key estimateKey, row *planningRow) {
	old := e.newest[key]
	switch {
	case len(old) == 0 || row.record.ObservedAt.After(old[0].record.ObservedAt):
		e.newest[key] = []*planningRow{row}
	case row.record.ObservedAt.Equal(old[0].record.ObservedAt):
		e.newest[key] = append(old, row)
	}
}

// records returns the retained rows once each, in the order they were scanned.
func (e *estimateReducer) records() []Record {
	kept := map[int]Record{}
	for _, tied := range e.newest {
		for _, row := range tied {
			kept[row.position] = row.record
		}
	}
	positions := make([]int, 0, len(kept))
	for position := range kept {
		positions = append(positions, position)
	}
	sort.Ints(positions)
	out := make([]Record, len(positions))
	for i, position := range positions {
		out[i] = kept[position]
	}
	return out
}
