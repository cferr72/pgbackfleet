package history

import (
	"context"
	"sort"
	"time"
)

// ListForReview returns the subset of List(ctx, fleet, "", "") that an
// interactive session needs at this as-of time: what ListForPlanning and
// ListForEstimates keep, and the newest observation of every backup and empty
// inventory whatever its source or time, so that none disappears from view.
// Memory follows the number of distinct backups, not of observations.
func (s *Store) ListForReview(ctx context.Context, fleet string, asOf time.Time) ([]Record, error) {
	reducer := newReviewReducer(asOf)
	if err := s.scanHistory(ctx, fleet, reducer.add); err != nil {
		return nil, err
	}
	return reducer.records(), nil
}

// ReduceForReview applies the rules of ListForReview to records in memory and
// keeps their order.
func ReduceForReview(records []Record, asOf time.Time) []Record {
	reducer := newReviewReducer(asOf)
	for _, r := range records {
		reducer.add(r)
	}
	return reducer.records()
}

type reviewReducer struct {
	position int
	planning *planningReducer
	estimate *estimateReducer
	// Every row tied at the newest observation of its key.
	newest map[planningKey][]*planningRow
}

func newReviewReducer(asOf time.Time) *reviewReducer {
	return &reviewReducer{planning: newPlanningReducer(asOf), estimate: &estimateReducer{asOf: asOf, newest: map[estimateKey][]*planningRow{}}, newest: map[planningKey][]*planningRow{}}
}

func (v *reviewReducer) add(r Record) {
	// The three count rows alike, so a position names the same row in each.
	v.position++
	v.planning.add(r)
	v.estimate.add(r)
	key := planningKeyOf(r)
	old := v.newest[key]
	switch {
	case len(old) == 0 || r.ObservedAt.After(old[0].record.ObservedAt):
		v.newest[key] = []*planningRow{{v.position, r}}
	case r.ObservedAt.Equal(old[0].record.ObservedAt):
		v.newest[key] = append(old, &planningRow{v.position, r})
	}
}

// records returns the retained rows once each, in the order they were added.
func (v *reviewReducer) records() []Record {
	kept := map[int]Record{}
	collect := func(tied []*planningRow) {
		for _, row := range tied {
			kept[row.position] = row.record
		}
	}
	for _, tied := range v.planning.observed {
		collect(tied)
	}
	for _, tied := range v.planning.completed {
		collect(tied)
	}
	for _, tied := range v.estimate.newest {
		collect(tied)
	}
	for _, tied := range v.newest {
		collect(tied)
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
