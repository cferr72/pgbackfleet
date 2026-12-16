package app

import (
	"pgbackfleet/internal/config"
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
func TestLiveRequiresExplicitTarget(t *testing.T) {
	c := config.Config{Fleet: config.Fleet{ID: "f"}, Hosts: []config.Host{{ID: "h"}}, Clusters: []config.Cluster{{ID: "c", HostID: "h"}}, Policies: map[string]config.Policy{"p": {}}, Targets: []config.Target{{ID: "t", HostID: "h", ClusterID: "c", Stanza: "main", Policy: "p", ConfigPath: "/etc/pgbackrest.conf", Repositories: []config.Repository{{ID: "r", Index: 1}}}}}
	if _, e := Build(c, Options{Live: true}, time.Now()); e == nil {
		t.Fatal("implicit live target accepted")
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
