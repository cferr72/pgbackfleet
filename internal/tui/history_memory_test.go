package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
)

// configuredWithCollections writes a one-target configuration and a history in
// which the same inventory was collected n times, each under its own source ID.
func configuredWithCollections(t *testing.T, n int) (configPath, historyPath string) {
	t.Helper()
	c := demoConfig(1)
	dir := t.TempDir()
	configPath, historyPath = filepath.Join(dir, "fleet.json"), filepath.Join(dir, "history.sqlite3")
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := history.Open(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target := c.Targets[0]
	target.SystemID = c.Clusters[0].SystemID
	snapshot, err := syntheticSnapshot(embeddedDefaultFixture, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := store.Import(context.Background(), history.ImportRequest{FleetID: c.Fleet.ID, Target: target, Data: snapshot, ObservedAt: demoAt.Add(time.Duration(i) * time.Minute), IngestedAt: demoAt, Source: "operator-json", SourceID: fmt.Sprintf("import-%03d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	return configPath, historyPath
}

func TestConfiguredHistoryDoesNotGrowWithRepeatedObservations(t *testing.T) {
	sizes := []int{}
	for _, n := range []int{1, 3, 30} {
		configPath, historyPath := configuredWithCollections(t, n)
		d, err := LoadConfigured(configPath, "", historyPath)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(d.Records))
		latest := demoAt.Add(time.Duration(n-1) * time.Minute)
		for _, r := range d.Records {
			if !r.ObservedAt.Equal(latest) {
				t.Errorf("%d collections: superseded observation loaded: %+v", n, r)
				break
			}
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if sizes[0] == 0 || sizes[1] != sizes[0] || sizes[2] != sizes[0] {
		t.Fatalf("records loaded after 1, 3 and 30 collections of one inventory = %v, want the same number", sizes)
	}
}

func TestRepeatedLiveRefreshDoesNotGrowHistory(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	d, backup := liveFleet(now)
	for i := 0; i < 20; i++ {
		d.Now = now.Add(time.Duration(i) * time.Minute)
		d.Records = mergeLiveRecords(d.Records, liveReport(d, fmt.Sprintf("live-%02d", i), metadata.Value, backup))
	}
	if len(d.Records) != 1 || !d.Records[0].ObservedAt.Equal(d.Now) {
		t.Fatalf("20 refreshes of one backup left %d records, want its latest observation", len(d.Records))
	}
	// The backup expires: it stays duration evidence, next to one empty
	// inventory however often that is observed.
	for i := 20; i < 40; i++ {
		d.Now = now.Add(time.Duration(i) * time.Minute)
		d.Records = mergeLiveRecords(d.Records, liveReport(d, fmt.Sprintf("live-%02d", i), metadata.Value))
	}
	if len(d.Records) != 2 {
		t.Fatalf("20 empty refreshes left %d records, want the backup and the latest inventory", len(d.Records))
	}
	snap, err := Calculate(context.Background(), d, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Scenario.Jobs) != 0 || len(snap.Issues) != 1 {
		t.Fatalf("expired backup is still current: jobs=%+v issues=%+v", snap.Scenario.Jobs, snap.Issues)
	}
}
