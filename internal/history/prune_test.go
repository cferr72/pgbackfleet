package history

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func countRows(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pruneInto(t *testing.T, s *Store, fleet string, cutoff time.Time) (PruneResult, string) {
	t.Helper()
	backup := filepath.Join(t.TempDir(), "before.sqlite")
	result, err := s.Prune(context.Background(), fleet, cutoff, backup)
	if err != nil {
		t.Fatal(err)
	}
	return result, backup
}

func TestPruneRemovesOnlySupersededObservations(t *testing.T) {
	s, asOf := seedPlanningRows(t, 30)
	cutoff := asOf.Add(-10 * time.Hour) // collections 21..30 are observed at or after it
	preview, err := s.PrunePreview(context.Background(), "f", cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, "metadata_observations"); n != 60 {
		t.Fatalf("preview changed the history: %d observations left", n)
	}
	result, backup := pruneInto(t, s, "f", cutoff)
	// Per repository: 20 older collections, of which the newest stays.
	want := PruneResult{Observations: 60, Older: 40, Removed: 38}
	if preview != want || result != want {
		t.Fatalf("preview %+v, result %+v, want %+v", preview, result, want)
	}
	if m, b := countRows(t, s, "metadata_observations"), countRows(t, s, "backup_observations"); m != 22 || b != 11 {
		t.Fatalf("left %d metadata and %d backup observations, want 22 and 11", m, b)
	}
	if n := countRows(t, s, "backups"); n != 1 {
		t.Fatalf("backup identities left = %d, want 1", n)
	}
	copy, err := OpenReadOnly(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	if n := countRows(t, copy, "metadata_observations"); n != 60 {
		t.Fatalf("backup holds %d observations, want all 60", n)
	}
	again, _ := pruneInto(t, s, "f", cutoff)
	if again.Removed != 0 {
		t.Fatalf("second prune removed %d observations", again.Removed)
	}
}

func TestPruneKeepsOtherFleetsAndRemovesWarnings(t *testing.T) {
	s, asOf := seedPlanningRows(t, 5)
	if _, err := s.DB.Exec(`INSERT INTO data_quality_warnings VALUES('w0','r1-0','b','c','m','x'),('w4','r1-4','b','c','m','x')`); err != nil {
		t.Fatal(err)
	}
	if result, _ := pruneInto(t, s, "other", asOf); result != (PruneResult{}) {
		t.Fatalf("pruning another fleet = %+v", result)
	}
	pruneInto(t, s, "f", asOf)
	var id string
	if err := s.DB.QueryRow(`SELECT group_concat(warning_id) FROM data_quality_warnings`).Scan(&id); err != nil || id != "w4" {
		t.Fatalf("warnings left = %q (%v), want w4", id, err)
	}
	if check, err := s.IntegrityCheck(context.Background()); err != nil || strings.Join(check, "") != "ok" {
		t.Fatalf("integrity: %v %v", check, err)
	}
}

func TestPruneChangesNothingWithoutABackup(t *testing.T) {
	s, asOf := seedPlanningRows(t, 5)
	existing := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", existing, filepath.Join(t.TempDir(), "missing", "b.sqlite")} {
		if _, err := s.Prune(context.Background(), "f", asOf, path); err == nil {
			t.Errorf("backup path %q accepted", path)
		}
	}
	if n := countRows(t, s, "metadata_observations"); n != 10 {
		t.Fatalf("%d observations left, want all 10", n)
	}
	if b, _ := os.ReadFile(existing); string(b) != "keep" {
		t.Fatal("existing file overwritten")
	}
}

// Whether a backup that completes after the cutoff counts depends on the as-of
// time, so a newer observation without a completion does not replace it.
func TestPruneKeepsCompletionsAfterTheCutoff(t *testing.T) {
	cutoff := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	skewed := estimateRow("a", cutoff.Add(-2*time.Hour), cutoff.Add(time.Hour), 30)
	newer := skewed
	newer.ObservedAt, newer.CompletedAt = cutoff.Add(-time.Hour), nil
	s := storeEstimateRows(t, []Record{skewed, newer})
	if result, _ := pruneInto(t, s, "f", cutoff); result.Removed != 0 {
		t.Fatalf("removed %d observations, want none", result.Removed)
	}
}

// Every reader must return exactly the same rows before and after pruning, at
// any as-of time from the cutoff on.
func TestPruneKeepsWhatEveryReaderReturnsRandomized(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	const seeds = 30
	var results [seeds]PruneResult
	t.Run("seeds", func(t *testing.T) {
		for seed := range results {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				results[seed] = pruneRandomHistory(t, int64(seed), now)
			})
		}
	})
	total, removed := 0, 0
	for _, result := range results {
		total, removed = total+result.Observations, removed+result.Removed
	}
	t.Logf("removed %d of %d observations", removed, total)
	if removed < total/10 {
		t.Fatal("weak fixtures: almost nothing was pruned")
	}
}

func pruneRandomHistory(t *testing.T, seed int64, now time.Time) PruneResult {
	t.Helper()
	r := rand.New(rand.NewSource(seed))
	rare := func() bool { return r.Intn(15) == 0 }
	records := []Record{}
	for i := 0; i < 150; i++ {
		backup := r.Intn(8)
		// Whole and fractional seconds: their text does not sort by time.
		observed := now.Add(time.Duration(r.Intn(40)-38)*time.Hour + time.Duration(r.Intn(2))*500*time.Millisecond)
		x := estimateRow(fmt.Sprintf("b%02d", backup), observed, now.Add(-time.Duration(60-5*backup)*time.Hour), backup+1)
		x.BackupType = []string{"full", "diff", "incr"}[backup%3]
		x.RepositoryID = []string{"r", "r", "q"}[r.Intn(3)]
		if rare() {
			x.FleetID = "other"
		}
		if rare() {
			x.PGVersion = []string{"16", "17.2", "bad"}[r.Intn(3)]
		}
		if rare() {
			x.Source = "synthetic-demo"
		}
		if rare() {
			x.CompletedAt = nil
		}
		if rare() {
			// A clock ahead of the collector: completed after observed.
			later := observed.Add(time.Duration(r.Intn(20)) * time.Hour)
			x.CompletedAt = &later
		}
		if rare() {
			x.Duration = 0
		}
		if rare() {
			x.ErrorValue = nil
		}
		if rare() {
			x.Warning = "warning"
		}
		records = append(records, x)
	}
	s := storeEstimateRows(t, records)
	// Some inventories without backups.
	if _, err := s.DB.Exec(`DELETE FROM backup_observations WHERE observation_id LIKE '%7'`); err != nil {
		t.Fatal(err)
	}
	cutoff := now.Add(-time.Duration(r.Intn(20)) * time.Hour)
	// The cutoff itself, and other times from it on.
	hours := []int{0, 1 + r.Intn(5), 6 + r.Intn(6), 12 + r.Intn(12), 24}
	// The readers scan the rows of List in the same order and only reduce them,
	// so one scan serves every as-of time.
	read := func() map[string][]Record {
		t.Helper()
		out := map[string][]Record{}
		for _, fleet := range []string{"f", "other", ""} {
			rows, err := s.List(context.Background(), fleet, "", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range hours {
				asOf := cutoff.Add(time.Duration(h) * time.Hour)
				planning := newPlanningReducer(asOf)
				estimates := estimateReducer{asOf: asOf, newest: map[estimateKey][]*planningRow{}}
				for _, r := range rows {
					planning.add(r)
					estimates.add(r)
				}
				key := fmt.Sprintf("%s+%dh ", fleet, h)
				out[key+"planning"], out[key+"estimates"], out[key+"review"] = planning.records(), estimates.records(), ReduceForReview(rows, asOf)
			}
		}
		return out
	}
	before := read()
	result, _ := pruneInto(t, s, "", cutoff)
	for name, got := range read() {
		if !reflect.DeepEqual(got, before[name]) {
			t.Fatalf("seed %d, %s: %d rows before pruning, %d after, or different rows", seed, name, len(before[name]), len(got))
		}
	}
	return result
}
