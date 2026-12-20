package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
)

func phase7Payload(tb testing.TB, size int) []byte {
	tb.Helper()
	raw, err := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	if err != nil {
		tb.Fatal(err)
	}
	var rows []map[string]any
	if err = json.Unmarshal(raw, &rows); err != nil {
		tb.Fatal(err)
	}
	rows[0]["phase7_padding"] = strings.Repeat("x", max(0, size-len(raw)-32))
	payload, err := json.Marshal(rows)
	if err != nil {
		tb.Fatal(err)
	}
	return payload
}

func phase7ProcessFleet(tb testing.TB, targetCount int, payload []byte) (config.Config, Options, time.Time) {
	tb.Helper()
	root := tb.TempDir()
	response := filepath.Join(root, "response.json")
	if err := os.WriteFile(response, payload, 0600); err != nil {
		tb.Fatal(err)
	}
	ssh := filepath.Join(root, "mock-ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\ncat "+response+"\n"), 0700); err != nil {
		tb.Fatal(err)
	}
	hosts := make([]config.Host, 8)
	for i := range hosts {
		hosts[i] = config.Host{ID: fmt.Sprintf("host-%02d", i), Transport: "ssh", Address: "127.0.0.1", User: "pgbackfleet", Port: 2222 + i}
	}
	c := config.Config{Fleet: config.Fleet{ID: "phase7-synthetic"}, Hosts: hosts, Policies: map[string]config.Policy{}}
	for i := 0; i < targetCount; i++ {
		host := hosts[i%len(hosts)]
		target := config.Target{
			ID: fmt.Sprintf("target-%04d", i), ClusterID: fmt.Sprintf("cluster-%04d", i), HostID: host.ID,
			Stanza: "demo", ConfigPath: "/etc/pgbackrest/pgbackrest.conf", Policy: "synthetic",
			SystemID: "7719908104412958852",
			Repositories: []config.Repository{
				{ID: fmt.Sprintf("repo-a-%04d", i), Index: 1, PhysicalID: "shared-repo-a"},
				{ID: fmt.Sprintf("repo-b-%04d", i), Index: 2, PhysicalID: "shared-repo-b"},
			},
		}
		c.Targets = append(c.Targets, target)
	}
	return c, Options{Live: true, MaxConcurrency: 16, PerHostConcurrency: 2, SSHBinary: ssh}, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
}

func peakRSSMiB(tb testing.TB) float64 {
	tb.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		tb.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			kib, parseErr := strconv.ParseFloat(fields[1], 64)
			if parseErr != nil {
				tb.Fatal(parseErr)
			}
			return kib / 1024
		}
	}
	tb.Fatal("VmHWM missing from /proc/self/status")
	return 0
}

func TestPhase7ProcessEmulatorFixture(t *testing.T) {
	payload := phase7Payload(t, 16<<10)
	c, opt, now := phase7ProcessFleet(t, 2, payload)
	for _, target := range c.Targets {
		for _, repo := range target.Repositories {
			withRepo := withRepository(target, repo)
			if _, err := metadata.Normalize(payload, withRepo, now); err != nil {
				t.Fatalf("emulated payload cannot normalize: %v", err)
			}
		}
	}
	if opt.MaxConcurrency != 16 || len(c.Hosts) != 8 {
		t.Fatal("synthetic process-emulator fixture did not configure the expected concurrency and hosts")
	}
}

// BenchmarkPhase7LiveCollectionProcessEmulator measures the collection path
// with subprocess-based fake SSH. It does not exercise SSH or PostgreSQL.
// Run with -benchtime=1x to measure one complete fixed-size fleet refresh.
func BenchmarkPhase7LiveCollectionProcessEmulator(b *testing.B) {
	for _, targetCount := range []int{50, 100, 250, 500, 1000} {
		for _, payloadSize := range []int{16 << 10, 64 << 10, 256 << 10} {
			b.Run(fmt.Sprintf("targets=%d/payload=%dKiB", targetCount, payloadSize>>10), func(b *testing.B) {
				payload := phase7Payload(b, payloadSize)
				c, opt, now := phase7ProcessFleet(b, targetCount, payload)
				b.ReportAllocs()
				b.SetBytes(int64(targetCount * len(c.Targets[0].Repositories) * len(payload)))
				var before runtime.MemStats
				runtime.ReadMemStats(&before)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := collectLive(context.Background(), c, c.Targets, opt, now); err != nil {
						b.Fatal(err)
					}
				}
				var after runtime.MemStats
				runtime.ReadMemStats(&after)
				b.ReportMetric(peakRSSMiB(b), "peak-RSS-MiB")
				b.ReportMetric(float64(after.NumGC-before.NumGC), "GC-cycles")
				b.ReportMetric(float64(after.PauseTotalNs-before.PauseTotalNs)/1e6, "GC-pause-ms")
			})
		}
	}
}
