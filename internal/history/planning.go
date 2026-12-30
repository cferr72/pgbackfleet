package history

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"
)

// The queries and their ordering are those of List; the second has no cluster or
// repository filter. Planning resolves ties by row order, so keep them in step.
const (
	planningBackupQuery = `SELECT bo.fleet_id,bo.cluster_id,bo.system_id,bo.pg_version,bo.repository_id,bo.backup_id,bo.backup_type,b.label,bo.started_at,bo.completed_at,bo.duration_ns,bo.size_bytes,bo.observed_at,bo.provenance,bo.quality_warning,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,bo.error_state,bo.error_value,mo.collection_state FROM backup_observations bo JOIN backups b USING(fleet_id,cluster_id,system_id,pg_version,repository_id,backup_id) JOIN metadata_observations mo USING(observation_id) WHERE (?='' OR bo.fleet_id=?) AND (?='' OR bo.cluster_id=?) AND (?='' OR bo.repository_id=?) ORDER BY bo.observed_at,bo.backup_id`
	planningEmptyQuery  = `SELECT mo.fleet_id,t.cluster_id,t.configured_system_id,'',mo.repository_id,'','','',NULL,NULL,NULL,NULL,mo.observed_at,'',mo.collection_state,mo.target_id,mo.source,mo.source_id,mo.raw_sha256,'',NULL,mo.collection_state FROM metadata_observations mo JOIN targets t USING(fleet_id,target_id) WHERE (?='' OR mo.fleet_id=?) AND NOT EXISTS (SELECT 1 FROM backup_observations bo WHERE bo.observation_id=mo.observation_id) ORDER BY mo.observed_at`
)

// ListForPlanning returns the subset of List(ctx, fleet, "", "") from which
// planning.Build derives the same result as from the whole list, for this as-of
// time only. Rows are reduced while they are scanned, so memory follows the
// number of distinct backup identities, not of observations.
//
// The retention rules mirror the selections in internal/planning/builder.go.
// Changing what Build reads from history requires changing them too.
func (s *Store) ListForPlanning(ctx context.Context, fleet string, asOf time.Time) ([]Record, error) {
	reducer := newPlanningReducer(asOf)
	if err := s.scanHistory(ctx, fleet, reducer.add); err != nil {
		return nil, err
	}
	return reducer.records(), nil
}

// scanHistory passes the rows of List(ctx, fleet, "", "") to add, one at a time
// and in the same order.
func (s *Store) scanHistory(ctx context.Context, fleet string, add func(Record)) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []struct {
		text string
		args []any
	}{{planningBackupQuery, []any{fleet, fleet, "", "", "", ""}}, {planningEmptyQuery, []any{fleet, fleet}}} {
		rows, err := tx.QueryContext(ctx, query.text, query.args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			record, err := scanExportRecord(rows)
			if err != nil {
				rows.Close()
				return err
			}
			add(record)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// planningKey leaves the source out, because a source ID can be new at every
// collection. Planning reads it only within the newest snapshot, whose rows are
// all kept as ties, but skips rows without one: those must not hide the others.
type planningKey struct {
	target, cluster, repository, collectionState, systemID, pgVersion, backupType, backupID string
	sourced, synthetic                                                                      bool
}

func planningKeyOf(r Record) planningKey {
	return planningKey{r.TargetID, r.ClusterID, r.RepositoryID, r.CollectionState, r.SystemID, r.PGVersion, r.BackupType, r.BackupID, r.Source != "" && r.SourceID != "", strings.HasPrefix(strings.ToLower(r.Source), "synthetic")}
}

type planningRow struct {
	position int
	record   Record
}

type planningReducer struct {
	asOf     time.Time
	position int
	// Each map holds every row tied at the newest observation of its key.
	observed, completed map[planningKey][]*planningRow
}

func newPlanningReducer(asOf time.Time) *planningReducer {
	return &planningReducer{asOf: asOf, observed: map[planningKey][]*planningRow{}, completed: map[planningKey][]*planningRow{}}
}

func (p *planningReducer) add(r Record) {
	p.position++
	var row *planningRow
	keep := func() *planningRow {
		if row == nil {
			row = &planningRow{p.position, r}
		}
		return row
	}
	key := planningKeyOf(r)

	// Latest snapshot, current PostgreSQL generation and qualifying backups.
	if !key.synthetic && !r.ObservedAt.After(p.asOf) {
		newest := func(rows map[planningKey][]*planningRow) {
			old := rows[key]
			switch {
			case len(old) == 0 || r.ObservedAt.After(old[0].record.ObservedAt):
				rows[key] = append(old[:0], keep())
			case r.ObservedAt.Equal(old[0].record.ObservedAt):
				rows[key] = append(old, keep())
			}
		}
		newest(p.observed)
		// Duration estimates choose among completed observations only, so a
		// newer row without a completion must not hide an older one with it.
		if r.CompletedAt != nil && !r.CompletedAt.After(p.asOf) {
			newest(p.completed)
		}
	}
}

// records returns the retained rows once each, in the order they were scanned.
func (p *planningReducer) records() []Record {
	kept := map[*planningRow]bool{}
	for _, rows := range []map[planningKey][]*planningRow{p.observed, p.completed} {
		for _, tied := range rows {
			for _, row := range tied {
				kept[row] = true
			}
		}
	}
	ordered := make([]*planningRow, 0, len(kept))
	for row := range kept {
		ordered = append(ordered, row)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].position < ordered[j].position })
	out := make([]Record, len(ordered))
	for i, row := range ordered {
		out[i] = row.record
	}
	return out
}
