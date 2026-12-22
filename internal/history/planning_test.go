package history

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// seedPlanningRows inserts n collections, each with one backup observation of the
// same backup and one empty inventory of a second repository.
func seedPlanningRows(t *testing.T, n int) (*Store, time.Time) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "h.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := base.Format(time.RFC3339Nano)
	exec(`INSERT INTO fleets VALUES('f',?)`, at)
	exec(`INSERT INTO targets VALUES('f','t','c','h','main','1')`)
	exec(`INSERT INTO repositories VALUES('f','r1',?),('f','r2',?)`, at, at)
	exec(`INSERT INTO cluster_generations VALUES('f','c','1','17',?)`, at)
	exec(`INSERT INTO backups VALUES('f','c','1','17','r1','b','full','b',?)`, at)
	for i := 0; i < n; i++ {
		observed := base.Add(time.Duration(i+1) * time.Hour).Format(time.RFC3339Nano)
		for _, repo := range []string{"r1", "r2"} {
			id := fmt.Sprintf("%s-%d", repo, i)
			exec(`INSERT INTO metadata_observations VALUES(?,'f','t',?,1,?,?,'direct-live','collect',?,'VALUE','{}')`, id, repo, observed, observed, id)
		}
		exec(`INSERT INTO backup_observations VALUES(?,'f','c','1','17','r1','b',?,?,?,3600000000000,10,'full','VALUE',0,'observed_metadata','')`, fmt.Sprintf("r1-%d", i), observed, at, at)
	}
	return s, base.Add(time.Duration(n+1) * time.Hour)
}

func TestListForPlanningDoesNotGrowWithRepeatedObservations(t *testing.T) {
	var sizes []int
	for _, n := range []int{3, 30} {
		s, asOf := seedPlanningRows(t, n)
		all, err := s.List(context.Background(), "f", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 2*n {
			t.Fatalf("List returned %d records, want %d", len(all), 2*n)
		}
		got, err := s.ListForPlanning(context.Background(), "f", asOf)
		if err != nil {
			t.Fatal(err)
		}
		// Only the latest observation of each repository.
		sizes = append(sizes, len(got))
		for _, record := range got {
			if !record.ObservedAt.Equal(asOf.Add(-time.Hour)) {
				t.Fatalf("superseded observation retained: %+v", record)
			}
		}
		if last := got[len(got)-1]; last.RepositoryID != "r2" || !last.ObservedAt.Equal(asOf.Add(-time.Hour)) {
			t.Fatalf("latest empty inventory missing: %+v", last)
		}
	}
	if sizes[0] != 2 || sizes[1] != 2 {
		t.Fatalf("retained %v records, want 2 regardless of history length", sizes)
	}
}
