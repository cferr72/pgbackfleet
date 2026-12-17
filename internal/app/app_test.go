package app

import (
	"context"
	"os"
	"path/filepath"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"strings"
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
