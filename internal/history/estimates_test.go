package history

import (
	"context"
	"fmt"
	"math/rand"
	"path/filepath"
	"testing"
	"time"
)

var allMethods = []Method{LastSuccessful, RollingMedian, P75, P80, P90, P95, Adaptive, EWMA, SizeAdjusted}

func TestListForEstimatesDoesNotGrowWithRepeatedObservations(t *testing.T) {
	for _, n := range []int{3, 30} {
		s, asOf := seedPlanningRows(t, n)
		// One source ID per import must not keep one row per import either.
		if _, err := s.DB.Exec(`UPDATE metadata_observations SET source_id=observation_id`); err != nil {
			t.Fatal(err)
		}
		got, err := s.ListForEstimates(context.Background(), "f", "", "", asOf)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !got[0].ObservedAt.Equal(asOf.Add(-time.Hour)) {
			t.Fatalf("%d collections: retained %d records, want only the latest observation of the backup", n, len(got))
		}
	}
}

// storeEstimateRows writes one metadata observation per record, so that
// combinations Import cannot produce are reachable.
func storeEstimateRows(t *testing.T, records []Record) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "h.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range records {
		id := fmt.Sprintf("obs-%04d", i)
		at := r.ObservedAt.Format(time.RFC3339Nano)
		var completed, duration, errorValue any
		if r.CompletedAt != nil {
			completed = r.CompletedAt.Format(time.RFC3339Nano)
		}
		if r.Duration != 0 {
			duration = int64(r.Duration)
		}
		if r.ErrorValue != nil {
			errorValue = *r.ErrorValue
		}
		target := r.ClusterID + "-target"
		exec(`INSERT INTO fleets VALUES(?,'x') ON CONFLICT DO NOTHING`, r.FleetID)
		exec(`INSERT INTO targets VALUES(?,?,?,'h','main','1') ON CONFLICT DO NOTHING`, r.FleetID, target, r.ClusterID)
		exec(`INSERT INTO repositories VALUES(?,?,'x') ON CONFLICT DO NOTHING`, r.FleetID, r.RepositoryID)
		exec(`INSERT INTO metadata_observations VALUES(?,?,?,?,1,?,?,?,?,?,'VALUE','{}')`, id, r.FleetID, target, r.RepositoryID, at, at, r.Source, id, id)
		exec(`INSERT INTO cluster_generations VALUES(?,?,?,?,'x') ON CONFLICT DO NOTHING`, r.FleetID, r.ClusterID, r.SystemID, r.PGVersion)
		exec(`INSERT INTO backups VALUES(?,?,?,?,?,?,?,'label','x') ON CONFLICT DO NOTHING`, r.FleetID, r.ClusterID, r.SystemID, r.PGVersion, r.RepositoryID, r.BackupID, r.BackupType)
		exec(`INSERT INTO backup_observations VALUES(?,?,?,?,?,?,?,?,NULL,?,?,?,?,'VALUE',?,'observed_metadata',?)`, id, r.FleetID, r.ClusterID, r.SystemID, r.PGVersion, r.RepositoryID, r.BackupID, at, completed, duration, r.SizeBytes, r.BackupType, errorValue, r.Warning)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}

func estimateRow(id string, observed, completed time.Time, minutes int) Record {
	ok := false
	return Record{FleetID: "f", ClusterID: "c", RepositoryID: "r", SystemID: "1", PGVersion: "17", BackupID: id, BackupType: "full", ObservedAt: observed, CompletedAt: &completed, Duration: time.Duration(minutes) * time.Minute, SizeBytes: int64(100 * minutes), ErrorValue: &ok, Source: "operator-json"}
}

// assertSameEstimates requires every estimate from the reduced rows to equal
// the one from the complete history. It returns both sizes and the number of
// estimates that had evidence.
func assertSameEstimates(t *testing.T, s *Store, asOf time.Time) (full, reduced, withEvidence int) {
	t.Helper()
	all, err := s.List(context.Background(), "f", "", "")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := s.ListForEstimates(context.Background(), "f", "", "", asOf)
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.ListForReview(context.Background(), "f", asOf)
	if err != nil {
		t.Fatal(err)
	}
	for _, cluster := range []string{"c", "d"} {
		for _, repo := range []string{"r", "q"} {
			one, err := s.ListForEstimates(context.Background(), "f", cluster, repo, asOf)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range one {
				if r.ClusterID != cluster || r.RepositoryID != repo {
					t.Fatalf("%s/%s: filter returned %+v", cluster, repo, r)
				}
			}
			for _, typ := range []string{"full", "diff", "incr"} {
				for _, method := range allMethods {
					want := EstimateFromRecords(all, cluster, repo, typ, asOf, method, 7*time.Hour, 5000)
					got := EstimateFromRecords(kept, cluster, repo, typ, asOf, method, 7*time.Hour, 5000)
					if want != got {
						t.Fatalf("%s/%s/%s/%s: complete history %+v, reduced %+v", cluster, repo, typ, method, want, got)
					}
					if got := EstimateFromRecords(review, cluster, repo, typ, asOf, method, 7*time.Hour, 5000); want != got {
						t.Fatalf("%s/%s/%s/%s: complete history %+v, review %+v", cluster, repo, typ, method, want, got)
					}
					if got := EstimateFromRecords(one, cluster, repo, typ, asOf, method, 7*time.Hour, 5000); want != got {
						t.Fatalf("%s/%s/%s/%s: complete history %+v, one repository %+v", cluster, repo, typ, method, want, got)
					}
					if want.Observations > 0 {
						withEvidence++
					}
				}
			}
		}
	}
	return len(all), len(kept), withEvidence
}

func TestListForEstimatesKeepsTheEvidenceOfEachRule(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	old := estimateRow("a", now.Add(-5*time.Hour), now.Add(-9*time.Hour), 30)
	change := func(edit func(*Record)) Record {
		r := old
		r.ObservedAt = now.Add(-time.Hour)
		edit(&r)
		return r
	}
	failed := true
	cases := map[string]struct {
		newer Record
		want  int // observations in the estimate at now
	}{
		"repeated":            {change(func(r *Record) {}), 1},
		"no duration":         {change(func(r *Record) { r.Duration = 0 }), 1},
		"no completion":       {change(func(r *Record) { r.CompletedAt = nil }), 1},
		"failed":              {change(func(r *Record) { r.ErrorValue = &failed }), 0},
		"warning":             {change(func(r *Record) { r.Warning = "warning" }), 0},
		"tied conflict":       {change(func(r *Record) { r.ObservedAt, r.Duration = old.ObservedAt, time.Minute }), 0},
		"new major":           {change(func(r *Record) { r.PGVersion, r.BackupID = "18", "b" }), 1},
		"new major, no usage": {change(func(r *Record) { r.PGVersion, r.BackupID, r.CompletedAt = "18", "b", nil }), 0},
		"new minor":           {change(func(r *Record) { r.PGVersion = "17.2" }), 1},
		"tied majors":         {change(func(r *Record) { r.ObservedAt, r.PGVersion, r.BackupID = old.ObservedAt, "18", "b" }), 0},
		"unreadable major":    {change(func(r *Record) { r.PGVersion, r.BackupID = "bad", "b" }), 1},
		"no system":           {change(func(r *Record) { r.SystemID, r.BackupID = "", "b" }), 1},
		"synthetic source":    {change(func(r *Record) { r.Source, r.BackupID = "synthetic-demo", "b" }), 2},
		"observed later":      {change(func(r *Record) { r.ObservedAt, r.ErrorValue = now.Add(time.Hour), &failed }), 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Distinct completions, so that every method sees two samples in order.
			if tc.newer.BackupID != old.BackupID && tc.newer.CompletedAt != nil {
				later := now.Add(-8 * time.Hour)
				tc.newer.CompletedAt = &later
			}
			s := storeEstimateRows(t, []Record{old, tc.newer})
			for _, asOf := range []time.Time{now, now.Add(-2 * time.Hour), now.Add(-20 * time.Hour)} {
				assertSameEstimates(t, s, asOf)
			}
			kept, err := s.ListForEstimates(context.Background(), "f", "", "", now)
			if err != nil {
				t.Fatal(err)
			}
			if got := EstimateFromRecords(kept, "c", "r", "full", now, P90, time.Hour, 0).Observations; got != tc.want {
				t.Fatalf("estimate used %d observations, want %d", got, tc.want)
			}
		})
	}
}

func TestListForEstimatesMatchesCompleteHistoryRandomized(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	full, reduced, evidence := 0, 0, 0
	for seed := int64(0); seed < 60; seed++ {
		r := rand.New(rand.NewSource(seed))
		rare := func() bool { return r.Intn(15) == 0 }
		records := []Record{}
		for i := 0; i < 150; i++ {
			backup := r.Intn(12)
			x := estimateRow(fmt.Sprintf("b%02d", backup), now.Add(time.Duration(r.Intn(20)-18)*time.Hour), now.Add(-time.Duration(40-3*backup)*time.Hour), backup+1)
			x.BackupType = []string{"full", "full", "diff", "incr"}[backup%4]
			x.ClusterID = []string{"c", "c", "d"}[r.Intn(3)]
			x.RepositoryID = []string{"r", "r", "q"}[r.Intn(3)]
			if rare() {
				x.FleetID = "other"
			}
			if rare() {
				x.PGVersion = []string{"16", "17.2", "bad", ""}[r.Intn(4)]
			}
			if rare() {
				x.SystemID = []string{"", "2"}[r.Intn(2)]
			}
			if rare() {
				x.Source = "synthetic-demo"
			}
			if rare() {
				x.CompletedAt = nil
			}
			if rare() {
				x.Duration = 0
			}
			if rare() {
				x.Duration += time.Minute
			}
			if rare() {
				x.ErrorValue = nil
			}
			if rare() {
				x.Warning = "warning"
			}
			records = append(records, x)
		}
		a, b, c := assertSameEstimates(t, storeEstimateRows(t, records), now.Add(-time.Duration(r.Intn(3))*5*time.Hour))
		full, reduced, evidence = full+a, reduced+b, evidence+c
	}
	t.Logf("rows %d, retained %d, estimates with evidence %d", full, reduced, evidence)
	if reduced >= full || evidence == 0 {
		t.Fatal("weak fixtures: nothing was reduced or no estimate had evidence")
	}
}
