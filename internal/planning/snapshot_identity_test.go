package planning

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

// "pgbackfleet collect --ingest-history" stores every collection with the same
// source ID, so only observed_at tells one inventory from the next.
const collectSourceID = "pgbackfleet-collect"

func collected(typ string, completed, observed time.Time) history.Record {
	r := successfulRecord("east", typ, completed, observed)
	r.SourceID = collectSourceID
	return r
}

func TestExpiredFullFromEarlierCollectionIsNotABase(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{DiffMaxAge: "24h", FullSatisfiesDiff: true, ObservationMaxAge: "24h", FallbackDuration: "1m"}
	expired := collected("full", now.Add(-72*time.Hour), now.Add(-48*time.Hour))
	expired.Duration = 2 * time.Hour
	current := collected("diff", now.Add(-4*time.Hour), now)

	s, issues, err := Build(c, []history.Record{expired, current}, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) == 0 {
		t.Fatalf("full fallback should be schedulable: jobs=%+v issues=%+v", s.Jobs, issues)
	}
	if job := s.Jobs[0]; job.PotentialEffectiveType != scheduler.Full || job.DependencyEvidence != "" || job.Duration != 2*time.Hour {
		t.Fatalf("expired full was used as a base: type=%s evidence=%q duration=%s", job.PotentialEffectiveType, job.DependencyEvidence, job.Duration)
	}
}

// The inventory is empty after the last backup expired. Uses the real import and
// read path, so the empty inventory reaches Build as Store.List reports it.
func TestEmptyNewerCollectionWithdrawsEarlierBackups(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ingest := func(observed time.Time, backups []any) {
		t.Helper()
		raw, err := json.Marshal([]any{map[string]any{
			"name":   "main",
			"db":     []any{map[string]any{"id": 1, "repo-key": 1, "system-id": 12345, "version": "17"}},
			"repo":   []any{map[string]any{"key": 1}},
			"backup": backups,
		}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.Import(context.Background(), history.ImportRequest{FleetID: "fleet", Target: c.Targets[0], Data: raw, ObservedAt: observed, IngestedAt: observed, Source: "direct-live", SourceID: collectSourceID})
		if err != nil {
			t.Fatal(err)
		}
	}
	completed := now.Add(-3 * time.Hour)
	ingest(now.Add(-2*time.Hour), []any{map[string]any{
		"label": "20261217-090000F", "type": "full", "error": false,
		"database":  map[string]any{"id": 1, "repo-key": 1},
		"timestamp": map[string]any{"start": completed.Add(-time.Hour).Unix(), "stop": completed.Unix()},
	}})
	build := func() ([]scheduler.Job, []Issue) {
		t.Helper()
		records, err := store.List(context.Background(), "fleet", "", "")
		if err != nil {
			t.Fatal(err)
		}
		s, issues, err := Build(c, records, now, 48*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return s.Jobs, issues
	}
	if jobs, issues := build(); len(jobs) == 0 || len(issues) != 0 {
		t.Fatalf("setup: the collected full should be planned: jobs=%+v issues=%+v", jobs, issues)
	}

	ingest(now, []any{})
	if jobs, issues := build(); len(jobs) != 0 || len(issues) != 1 || issues[0].State != "UNKNOWN" {
		t.Fatalf("expired backup survived a newer empty inventory: jobs=%d issues=%+v", len(jobs), issues)
	}
}

func TestWarningFromEarlierCollectionDoesNotHideCurrentBase(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	old := collected("full", now.Add(-50*time.Hour), now.Add(-48*time.Hour))
	old.Warning = "missing dependency"
	clean := collected("full", now.Add(-50*time.Hour), now)

	if _, ok := currentSnapshotFull([]history.Record{old, clean}, c.Targets[0], c.Targets[0].Repositories[0], now, config.Policy{ObservationMaxAge: "24h"}); !ok {
		t.Fatal("warning from a superseded inventory hid the base in the current clean one")
	}
}

// Earlier releases stored each one-repository answer for every configured
// repository, leaving false empty inventories behind. One collection that stores
// only the queried repository must be enough to recover.
func TestNewCollectionRecoversHistoryWithFalseEmptyInventories(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ingest := func(repo int, observed time.Time, target config.Target) {
		t.Helper()
		completed := now.Add(-3 * time.Hour)
		raw, err := json.Marshal([]any{map[string]any{
			"name": "main",
			"db":   []any{map[string]any{"id": 1, "repo-key": repo, "system-id": 12345, "version": "17"}},
			"repo": []any{map[string]any{"key": repo}},
			"backup": []any{map[string]any{
				"label": "20261217-090000F", "type": "full", "error": false,
				"database":  map[string]any{"id": 1, "repo-key": repo},
				"timestamp": map[string]any{"start": completed.Add(-time.Hour).Unix(), "stop": completed.Unix()},
			}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Import(context.Background(), history.ImportRequest{FleetID: "fleet", Target: target, Data: raw, ObservedAt: observed, IngestedAt: observed, Source: "direct-live", SourceID: collectSourceID}); err != nil {
			t.Fatal(err)
		}
	}
	issuesNow := func() []Issue {
		t.Helper()
		records, err := store.List(context.Background(), "fleet", "", "")
		if err != nil {
			t.Fatal(err)
		}
		_, issues, err := Build(c, records, now, 48*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return issues
	}

	for _, repo := range []int{1, 2} {
		ingest(repo, now.Add(time.Duration(repo-20)*time.Minute), c.Targets[0])
	}
	if issues := issuesNow(); len(issues) != 1 || issues[0].RepositoryID != "east" || issues[0].State != "UNKNOWN" {
		t.Fatalf("an old history should leave the first repository unknown: %+v", issues)
	}
	for i, repo := range c.Targets[0].Repositories {
		narrowed := c.Targets[0]
		narrowed.Repositories = []config.Repository{repo}
		ingest(i+1, now.Add(time.Duration(i-10)*time.Minute), narrowed)
	}
	if issues := issuesNow(); len(issues) != 0 {
		t.Fatalf("a new collection did not recover both repositories: %+v", issues)
	}
}
