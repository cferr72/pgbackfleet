package history

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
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

func historyPeakRSSMiB(tb testing.TB) float64 {
	tb.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		tb.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			var kib float64
			if _, err = fmt.Sscanf(strings.Fields(line)[1], "%f", &kib); err != nil {
				tb.Fatal(err)
			}
			return kib / 1024
		}
	}
	tb.Fatal("VmHWM missing from /proc/self/status")
	return 0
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

// BenchmarkPhase7LongHistoryReaders imports repeated, distinct snapshots for
// one target while an independent read-only connection queries that history.
// It reports transaction and reader tail latency, file growth, allocations,
// and process peak RSS for a realistic append-only history workload.
func BenchmarkPhase7LongHistoryReaders(b *testing.B) {
	raw, target, now := phase7ImportSeed(b)
	for _, snapshots := range []int{100, 1000} {
		b.Run(fmt.Sprintf("snapshots=%d", snapshots), func(b *testing.B) {
			for iteration := 0; iteration < b.N; iteration++ {
				path := filepath.Join(b.TempDir(), fmt.Sprintf("long-history-%d.sqlite", iteration))
				writer, err := Open(path)
				if err != nil {
					b.Fatal(err)
				}
				reader, err := OpenReadOnly(path)
				if err != nil {
					_ = writer.Close()
					b.Fatal(err)
				}
				var readDurations []time.Duration
				stopReader := make(chan struct{})
				readerDone := make(chan error, 1)
				go func() {
					for {
						select {
						case <-stopReader:
							readerDone <- nil
							return
						default:
							started := time.Now()
							if _, readErr := reader.List(context.Background(), "phase7-probe", target.ClusterID, target.Repositories[0].ID); readErr != nil {
								readerDone <- readErr
								return
							}
							readDurations = append(readDurations, time.Since(started))
						}
					}
				}()
				writeDurations := make([]time.Duration, 0, snapshots)
				startedAll := time.Now()
				for snapshot := 0; snapshot < snapshots; snapshot++ {
					request := ImportRequest{FleetID: "phase7-probe", Target: target, Data: raw, ObservedAt: now.Add(time.Duration(snapshot) * time.Minute), IngestedAt: now.Add(time.Duration(snapshot) * time.Minute), Source: "synthetic", SourceID: fmt.Sprintf("long-history-%05d", snapshot), SourcePath: "committed-fixture"}
					started := time.Now()
					if _, err = writer.Import(context.Background(), request); err != nil {
						b.Fatal(err)
					}
					writeDurations = append(writeDurations, time.Since(started))
				}
				close(stopReader)
				if err = <-readerDone; err != nil {
					b.Fatal(err)
				}
				if err = reader.Close(); err != nil {
					b.Fatal(err)
				}
				if err = writer.Close(); err != nil {
					b.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				sort.Slice(writeDurations, func(i, j int) bool { return writeDurations[i] < writeDurations[j] })
				sort.Slice(readDurations, func(i, j int) bool { return readDurations[i] < readDurations[j] })
				percentile := func(values []time.Duration, fraction float64) float64 {
					if len(values) == 0 {
						return 0
					}
					index := int(fraction * float64(len(values)-1))
					return float64(values[index]) / float64(time.Millisecond)
				}
				b.ReportMetric(float64(info.Size()), "db-bytes")
				b.ReportMetric(float64(snapshots)/time.Since(startedAll).Seconds(), "imports/s")
				b.ReportMetric(percentile(writeDurations, .50), "import-p50-ms")
				b.ReportMetric(percentile(writeDurations, .95), "import-p95-ms")
				b.ReportMetric(percentile(readDurations, .95), "reader-p95-ms")
				b.ReportMetric(historyPeakRSSMiB(b), "peak-RSS-MiB")
				var memory runtime.MemStats
				runtime.ReadMemStats(&memory)
				b.ReportMetric(float64(memory.NumGC), "GC-cycles-total")
			}
		})
	}
}
