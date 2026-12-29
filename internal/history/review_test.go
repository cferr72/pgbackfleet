package history

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestReviewAndPlanningIgnoreTheNumberOfSourceIDs(t *testing.T) {
	for _, n := range []int{3, 30} {
		s, asOf := seedPlanningRows(t, n)
		if _, err := s.DB.Exec(`UPDATE metadata_observations SET source_id=observation_id`); err != nil {
			t.Fatal(err)
		}
		for name, list := range map[string]func(context.Context, string, time.Time) ([]Record, error){"ListForPlanning": s.ListForPlanning, "ListForReview": s.ListForReview} {
			got, err := list(context.Background(), "f", asOf)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Errorf("%s: %d collections retained %d records, want the backup and the empty inventory", name, n, len(got))
			}
		}
	}
}

func TestListForReviewKeepsEveryBackupVisible(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	old := estimateRow("a", now.Add(-5*time.Hour), now.Add(-9*time.Hour), 30)
	repeated := old
	repeated.ObservedAt = now.Add(-time.Hour)
	synthetic := estimateRow("synthetic", now.Add(-4*time.Hour), now.Add(-9*time.Hour), 30)
	synthetic.Source, synthetic.Duration = "synthetic-demo", 0
	future := estimateRow("future", now.Add(time.Hour), now.Add(-9*time.Hour), 30)
	s := storeEstimateRows(t, []Record{old, synthetic, repeated, future})
	got, err := s.ListForReview(context.Background(), "f", now)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, r := range got {
		ids = append(ids, r.BackupID)
	}
	if want := []string{"synthetic", "a", "future"}; !reflect.DeepEqual(ids, want) || !got[1].ObservedAt.Equal(repeated.ObservedAt) {
		t.Fatalf("review rows = %v, want the newest observation of %v in list order", ids, want)
	}
	all, err := s.List(context.Background(), "f", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if reduced := ReduceForReview(all, now); !reflect.DeepEqual(reduced, got) {
		t.Fatalf("ReduceForReview = %+v, ListForReview = %+v", reduced, got)
	}
}
