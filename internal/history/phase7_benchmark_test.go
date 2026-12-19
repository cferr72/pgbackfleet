package history

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
)

func phase7ImportSeed(b testing.TB) ([]byte, config.Target, time.Time) {
	b.Helper()
	raw, err := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	if err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	target := config.Target{
		ID: "target-0000", ClusterID: "cluster-0000", HostID: "host-0000",
		Stanza: "demo", SystemID: "7719908104412958852",
		Repositories: []config.Repository{{ID: "repo-0000", Index: 1}},
	}
	if _, err = metadata.Normalize(raw, target, now); err != nil {
		b.Fatalf("baseline fixture cannot be normalized: %v", err)
	}
	return raw, target, now
}

func TestPhase7ImportBaselineFixture(t *testing.T) {
	raw, target, now := phase7ImportSeed(t)
	if len(raw) == 0 || target.Stanza != "demo" || now.IsZero() {
		t.Fatal("Phase 7 import fixture is incomplete")
	}
}

// BenchmarkPhase7Import1000 measures durable per-target imports of a committed
// multi-backup fixture. Run with -benchtime=1x for one fixed-size history seed.
func BenchmarkPhase7Import1000(b *testing.B) {
	raw, target, now := phase7ImportSeed(b)
	b.ReportAllocs()
	var dbBytes int64
	var elapsed time.Duration
	for iteration := 0; iteration < b.N; iteration++ {
		path := filepath.Join(b.TempDir(), fmt.Sprintf("phase7-%d.sqlite", iteration))
		store, err := Open(path)
		if err != nil {
			b.Fatal(err)
		}
		started := time.Now()
		for i := 0; i < 1000; i++ {
			target.ID = fmt.Sprintf("target-%04d", i)
			target.ClusterID = fmt.Sprintf("cluster-%04d", i)
			target.HostID = fmt.Sprintf("host-%04d", i)
			target.Repositories[0].ID = fmt.Sprintf("repo-%04d", i)
			_, err = store.Import(context.Background(), ImportRequest{
				FleetID: "phase7-probe", Target: target, Data: raw,
				ObservedAt: now, IngestedAt: now, Source: "synthetic",
				SourceID: "snapshot", SourcePath: "committed-fixture",
			})
			if err != nil {
				_ = store.Close()
				b.Fatal(err)
			}
		}
		elapsed += time.Since(started)
		if err = store.Close(); err != nil {
			b.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			b.Fatal(err)
		}
		dbBytes += info.Size()
	}
	b.ReportMetric(1000*float64(b.N)/elapsed.Seconds(), "imports/s")
	b.ReportMetric(float64(dbBytes)/float64(b.N), "db-bytes")
}
