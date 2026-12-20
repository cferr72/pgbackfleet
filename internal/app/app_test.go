package app

import (
	"context"
	"os"
	"path/filepath"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPartialFleetFixtureFailureRetained(t *testing.T) {
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h"}}, Clusters: []config.Cluster{{ID: "c", HostID: "h"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}}}
	r, e := Build(c, Options{Fixture: "/no/such/file"}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if len(r.CollectionErrors) != 1 || r.State != "UNKNOWN" {
		t.Fatalf("partial failure lost: %+v", r)
	}
}
func TestLiveUsesOnlyExplicitConfiguredFleetTargets(t *testing.T) {
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h"}}, Clusters: []config.Cluster{{ID: "c", HostID: "h"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", Policy: "p", ConfigPath: "/etc/pgbackrest.conf", Repositories: []config.Repository{{ID: "r", Index: 1}}}}}
	r, e := Build(c, Options{Live: true, Retries: 0}, time.Now())
	if e != nil || len(r.Targets) != 1 || len(r.CollectionErrors) != 1 {
		t.Fatalf("explicit live mode did not attempt only configured target: report=%+v err=%v", r, e)
	}
}

func TestConcurrentLiveRefreshRetainsFailedTargetAndReportsProgress(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	ssh := filepath.Join(binDir, "ssh")
	fixturePath := filepath.Join(t.TempDir(), "fixture.json")
	if err = os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$*\" in *bad.invalid*) echo credential-like-secret >&2; exit 255;; esac\ncat \"" + fixturePath + "\"\n"
	if err = os.WriteFile(ssh, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "good", Transport: "ssh", Address: "good.invalid", User: "collector"}, {ID: "bad", Transport: "ssh", Address: "bad.invalid", User: "collector"}}, Clusters: []config.Cluster{{ID: "cg", HostID: "good"}, {ID: "cb", HostID: "bad"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "tg", HostID: "good", ClusterID: "cg", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "rg", Index: 1}}}, {ID: "tb", HostID: "bad", ClusterID: "cb", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "rb", Index: 1}}}}}
	old := metadata.Observation{TargetID: "tb", RepositoryID: "rb", ObservedAt: time.Now().Add(-time.Hour)}
	progress := []Progress{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := BuildContext(ctx, c, Options{Live: true, MaxConcurrency: 2, PerHostConcurrency: 1, Retries: 0, SSHBinary: ssh, PreviousObservations: map[string][]metadata.Observation{"tb/rb": {old}}, OnProgress: func(p Progress) { progress = append(progress, p) }}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 2 || len(r.CollectionErrors) != 1 || len(r.Targets[0].Observations) == 0 {
		t.Fatalf("partial collection lost successful host: %+v", r)
	}
	if len(r.Targets[1].Observations) != 1 || len(r.Targets[1].StaleRepositories) != 1 || r.Targets[1].StaleRepositories[0] != "rb" {
		t.Fatalf("failed target not retained and marked stale: %+v", r.Targets[1])
	}
	if strings.Contains(r.CollectionErrors[0].Message, "credential-like-secret") {
		t.Fatal("remote stderr leaked into diagnostics")
	}
	if len(progress) != 2 || progress[1].Total != 2 || progress[0].Completed == 0 {
		t.Fatalf("collection progress missing: %+v", progress)
	}
	if r.Targets[0].Observations[0].CollectionStartedAt.IsZero() || r.Targets[0].Observations[0].CollectionCompletedAt.Before(r.Targets[0].Observations[0].CollectionStartedAt) || r.Targets[0].Observations[0].SourceID == "" || r.Targets[0].Observations[0].CollectionOutcome != "success" {
		t.Fatalf("per-command observation provenance missing: %+v", r.Targets[0].Observations[0])
	}
	if r.CollectionErrors[0].StartedAt.IsZero() || r.CollectionErrors[0].CompletedAt.Before(r.CollectionErrors[0].StartedAt) || r.CollectionErrors[0].SourceID == "" || r.CollectionErrors[0].Outcome != "error" {
		t.Fatalf("per-command failure provenance missing: %+v", r.CollectionErrors[0])
	}
}

func TestLiveStreamingIngestPreservesRawInputAndReportsIngestFailure(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fixturePath, ssh := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "ssh")
	if err = os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(ssh, []byte("#!/bin/sh\ncat \""+fixturePath+"\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h", Transport: "ssh", Address: "host.invalid", User: "collector"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "repo", Index: 1}}}}}
	called := false
	report, err := Build(c, Options{Live: true, SSHBinary: ssh, OnCollected: func(_ context.Context, target config.Target, repo config.Repository, raw []byte, observed time.Time) error {
		called = true
		if target.ID != "t" || repo.ID != "repo" || len(raw) != len(fixture) || observed.IsZero() {
			t.Errorf("streamed ingest input changed: target=%s repo=%s bytes=%d observed=%s", target.ID, repo.ID, len(raw), observed)
		}
		return os.ErrPermission
	}}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(report.Targets) != 1 || len(report.Targets[0].Observations) == 0 {
		t.Fatalf("successful response evidence lost during streamed ingest: called=%v report=%+v", called, report)
	}
	if len(report.CollectionErrors) != 1 || report.CollectionErrors[0].Message != "history ingestion failed" || report.State != "UNKNOWN" {
		t.Fatalf("ingestion failure was not reported as UNKNOWN: %+v", report)
	}
}

func TestLiveIngestionCallbacksFollowResponseCompletionAndStaySerialized(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fixturePath, ssh := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "ssh")
	if err = os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(ssh, []byte("#!/bin/sh\ncase \"$*\" in *slow.invalid*) sleep 0.2;; esac\ncat \""+fixturePath+"\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{
		Fleet: config.Fleet{ID: "f"},
		Hosts: []config.Host{
			{ID: "slow", Transport: "ssh", Address: "slow.invalid", User: "collector"},
			{ID: "fast", Transport: "ssh", Address: "fast.invalid", User: "collector"},
		},
		Policies: map[string]config.Policy{"p": {}},
		Targets: []config.Target{
			{ID: "slow-target", HostID: "slow", ClusterID: "slow-cluster", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "slow-repo", Index: 1}}},
			{ID: "fast-target", HostID: "fast", ClusterID: "fast-cluster", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "fast-repo", Index: 1}}},
		},
	}
	var mu sync.Mutex
	active, maxActive := 0, 0
	var order []string
	_, err = Build(c, Options{Live: true, MaxConcurrency: 2, PerHostConcurrency: 1, SSHBinary: ssh, OnCollected: func(_ context.Context, target config.Target, _ config.Repository, _ []byte, _ time.Time) error {
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		order = append(order, target.ID)
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		active--
		mu.Unlock()
		return nil
	}}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "fast-target" || order[1] != "slow-target" {
		t.Fatalf("ingestion callback order=%v; want SSH response completion order", order)
	}
	if maxActive != 1 {
		t.Fatalf("ingestion callbacks overlapped: maximum active=%d", maxActive)
	}
}

func TestLiveCancellationInterruptsContextAwareIngestionAndKeepsPartialSnapshotMarked(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fixturePath, ssh := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "ssh")
	if err = os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(ssh, []byte("#!/bin/sh\ncat "+fixturePath+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{
		Fleet:    config.Fleet{ID: "f"},
		Hosts:    []config.Host{{ID: "h", Transport: "ssh", Address: "host.invalid", User: "collector"}},
		Policies: map[string]config.Policy{"p": {}},
		Targets: []config.Target{
			{ID: "t1", HostID: "h", ClusterID: "c1", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "r1", Index: 1}}},
			{ID: "t2", HostID: "h", ClusterID: "c2", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "r2", Index: 1}}},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	result := make(chan struct {
		report Report
		err    error
	}, 1)
	go func() {
		report, buildErr := BuildContext(ctx, c, Options{Live: true, MaxConcurrency: 1, PerHostConcurrency: 1, SSHBinary: ssh, OnCollected: func(ingestCtx context.Context, _ config.Target, _ config.Repository, _ []byte, _ time.Time) error {
			close(entered)
			<-ingestCtx.Done()
			return ingestCtx.Err()
		}}, time.Now().UTC())
		result <- struct {
			report Report
			err    error
		}{report, buildErr}
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collection never entered synchronous history ingestion")
	}
	cancel()
	select {
	case completed := <-result:
		if completed.err != nil || !completed.report.Cancelled {
			t.Fatalf("cancelled ingestion snapshot=%+v err=%v", completed.report, completed.err)
		}
		if len(completed.report.Targets) != 2 || len(completed.report.CollectionErrors) != 2 {
			t.Fatalf("partial snapshot did not classify interrupted and undispatched targets: %+v", completed.report)
		}
		if completed.report.CollectionErrors[1].TargetID != "t2" || len(completed.report.Targets[1].Observations) != 0 {
			t.Fatalf("undispatched target was not represented as absent evidence: %+v", completed.report)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("context-aware ingestion did not unblock the dispatcher after cancellation")
	}
}

func TestLiveMalformedMetadataRetainsPreviousEvidenceAsStale(t *testing.T) {
	dir := t.TempDir()
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nprintf '{malformed'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h", Transport: "ssh", Address: "host.invalid", User: "collector"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "repo", Index: 1}}}}}
	previous := metadata.Observation{TargetID: "t", RepositoryID: "repo", ObservedAt: time.Now().Add(-time.Hour)}
	report, err := Build(c, Options{Live: true, SSHBinary: ssh, PreviousObservations: map[string][]metadata.Observation{"t/repo": {previous}}}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if report.State != "UNKNOWN" || len(report.CollectionErrors) != 1 || len(report.Targets[0].Observations) != 1 || len(report.Targets[0].StaleRepositories) != 1 {
		t.Fatalf("malformed response did not preserve stale UNKNOWN evidence: %+v", report)
	}
}

func TestLiveCollectionCancellationReturnsWithinOneSecond(t *testing.T) {
	dir := t.TempDir()
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h", Transport: "ssh", Address: "host.invalid", User: "collector"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "repo", Index: 1}}}}}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan struct {
		report Report
		err    error
	}, 1)
	go func() {
		report, err := BuildContext(ctx, c, Options{Live: true, SSHBinary: ssh}, time.Now().UTC())
		result <- struct {
			report Report
			err    error
		}{report, err}
	}()
	time.Sleep(100 * time.Millisecond)
	started := time.Now()
	cancel()
	select {
	case completed := <-result:
		if completed.err != nil || !completed.report.Cancelled {
			t.Fatalf("cancelled collection result=%+v err=%v", completed.report, completed.err)
		}
		if elapsed := time.Since(started); elapsed >= time.Second {
			t.Fatalf("cancellation response took %s", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("collection did not respond to cancellation within one second")
	}
}

func TestLiveDispatcherLetsIndependentHostsProgressPastOneBusyHost(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/fixtures/default.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fixturePath, ssh := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "ssh")
	if err := os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$*\" in *a.invalid*--repo=1*) sleep 0.5;; esac\ncat \"" + fixturePath + "\"\n"
	if err := os.WriteFile(ssh, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "a", Transport: "ssh", Address: "a.invalid", User: "collector"}, {ID: "b", Transport: "ssh", Address: "b.invalid", User: "collector"}}, Clusters: []config.Cluster{{ID: "ca", HostID: "a"}, {ID: "cb", HostID: "b"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "ta", HostID: "a", ClusterID: "ca", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "a1", Index: 1}, {ID: "a2", Index: 2}}}, {ID: "tb", HostID: "b", ClusterID: "cb", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "p", Repositories: []config.Repository{{ID: "b1", Index: 1}}}}}
	order := []string{}
	r, err := Build(c, Options{Live: true, MaxConcurrency: 2, PerHostConcurrency: 1, Retries: 0, SSHBinary: ssh, OnProgress: func(p Progress) { order = append(order, p.TargetID+"/"+p.RepositoryID) }}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.CollectionErrors) != 0 {
		t.Fatalf("collection failed: %+v", r.CollectionErrors)
	}
	index := map[string]int{}
	for i, key := range order {
		index[key] = i
	}
	if index["tb/b1"] >= index["ta/a1"] {
		t.Fatalf("busy host blocked independent host: completion order=%v", order)
	}
}
func TestFixtureDirectoryUsesSharedSyntheticFallback(t *testing.T) {
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h"}}, Clusters: []config.Cluster{{ID: "c", HostID: "h"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}}}
	r, e := Build(c, Options{FixtureDir: "../../testdata/fixtures"}, time.Unix(1797431200, 0))
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Targets) != 1 || len(r.Targets[0].Observations) != 1 {
		t.Fatalf("shared fixture was not loaded: %+v", r)
	}
}
func TestReportJSONIsDeterministicForSameEvidenceAndClock(t *testing.T) {
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Sites: []config.Site{{ID: "s"}}, Hosts: []config.Host{{ID: "h", SiteID: "s"}}, Clusters: []config.Cluster{{ID: "c", HostID: "h", Criticality: "critical"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}}}
	opt := Options{FixtureDir: "../../testdata/fixtures"}
	now := time.Unix(1797431200, 0)
	a, e := Build(c, opt, now)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Build(c, opt, now)
	if e != nil {
		t.Fatal(e)
	}
	ja, _ := JSON(a)
	jb, _ := JSON(b)
	if string(ja) != string(jb) {
		t.Fatal("same evidence and injected clock produced different report JSON")
	}
}
