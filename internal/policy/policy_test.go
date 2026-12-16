package policy

import (
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"testing"
	"time"
)

func TestMissingBackupEvidenceNeverPassesAndFullSubstitutionIsExplicit(t *testing.T) {
	now := time.Unix(10000, 0)
	target := config.Target{ID: "t", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	p := config.Policy{FullMaxAge: "1h", LatestBackupMaxAge: "1h"}
	zero := 0
	o := metadata.Observation{TargetID: "t", RepositoryID: "r", ObservedAt: now, ID: "o", RepositoryCode: &zero}
	a := Evaluate(target, p, []metadata.Observation{o}, now)
	for _, x := range a {
		if x.State == Pass {
			t.Fatalf("missing backup passed: %+v", x)
		}
	}
	b := metadata.Backup{Type: "full", Stop: func() *time.Time { x := now.Add(-time.Minute); return &x }(), Error: func() *bool { x := false; return &x }(), ChainState: "CONSISTENT"}
	o.Backups = []metadata.Backup{b}
	p.FullSatisfiesLatest = true
	a = Evaluate(target, p, []metadata.Observation{o}, now)
	found := false
	for _, x := range a {
		if x.Metric == "latest_backup_age" && x.State == Pass {
			found = true
		}
	}
	if !found {
		t.Fatal("explicit full substitution should pass generic latest objective")
	}
}
func TestStaleAndFutureObservation(t *testing.T) {
	target := config.Target{ID: "t", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	p := config.Policy{ObservationMaxAge: "1m"}
	now := time.Now()
	for _, tc := range []struct {
		at   time.Time
		want State
	}{{now.Add(-time.Hour), Fail}, {now.Add(time.Minute), Unknown}} {
		a := Evaluate(target, p, []metadata.Observation{{RepositoryID: "r", ID: "o", ObservedAt: tc.at}}, now)
		got := State("")
		for _, assessment := range a {
			if assessment.Metric == "observation_age" {
				got = assessment.State
			}
		}
		if got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
}
func TestPolicyBoundaryRequiredRepoAndCriticality(t *testing.T) {
	now := time.Unix(9000, 0)
	at := now.Add(-time.Hour)
	zero := 0
	target := config.Target{ID: "t", Policy: "p", ClusterCriticality: "critical", Repositories: []config.Repository{{ID: "east", Index: 1}}}
	p := config.Policy{FullMaxAge: "1h", Criticality: "critical", RequiredRepositories: []string{"east"}}
	obs := metadata.Observation{ID: "o", RepositoryID: "east", RepositoryCode: &zero, ObservedAt: now, Backups: []metadata.Backup{{Type: "full", Stop: &at, Error: boolPtr(false), ChainState: "CONSISTENT"}}}
	a := Evaluate(target, p, []metadata.Observation{obs}, now)
	for _, x := range a {
		if x.Metric == "full_age" && x.State != Pass {
			t.Fatalf("exact age boundary failed: %+v", x)
		}
		if x.Metric == "cluster_criticality" && x.State != Pass {
			t.Fatalf("criticality mismatch: %+v", x)
		}
	}
	p.Criticality = "standard"
	a = Evaluate(target, p, []metadata.Observation{obs}, now)
	for _, x := range a {
		if x.Metric == "cluster_criticality" && x.State != Fail {
			t.Fatalf("criticality mismatch not failed: %+v", x)
		}
	}
}
func boolPtr(v bool) *bool { return &v }
func TestStaleObservationCannotPassBackupAge(t *testing.T) {
	now := time.Unix(10000, 0)
	backupTime := now.Add(-time.Minute)
	zero := 0
	p := config.Policy{FullMaxAge: "1h", ObservationMaxAge: "1m"}
	target := config.Target{ID: "t", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	obs := metadata.Observation{ID: "o", RepositoryID: "r", RepositoryCode: &zero, ObservedAt: now.Add(-time.Hour), Backups: []metadata.Backup{{Type: "full", Stop: &backupTime, Error: boolPtr(false), ChainState: "CONSISTENT"}}}
	for _, a := range Evaluate(target, p, []metadata.Observation{obs}, now) {
		if a.Metric == "full_age" && a.State != Unknown {
			t.Fatalf("stale observation passed backup metric: %+v", a)
		}
	}
}
func TestRepositoryStatusFailureCannotPassRequiredRepository(t *testing.T) {
	target := config.Target{ID: "t", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	failed := 1
	p := config.Policy{RequiredRepositories: []string{"r"}}
	obs := metadata.Observation{ID: "o", RepositoryID: "r", RepositoryCode: &failed, RepositoryStatus: "error"}
	for _, a := range Evaluate(target, p, []metadata.Observation{obs}, time.Now()) {
		if a.Metric == "required_repository" && a.State != Fail {
			t.Fatalf("repository failure did not fail policy: %+v", a)
		}
	}
}
