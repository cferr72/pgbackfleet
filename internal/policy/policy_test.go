package policy

import (
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"testing"
	"time"
)

func TestMissingBackupEvidenceNeverPassesAndFullSubstitutionIsExplicit(t *testing.T) {
	now := time.Unix(10000, 0)
	target := config.Target{ID: "t", ClusterID: "c", SystemID: "sys", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	p := config.Policy{FullMaxAge: "1h", LatestBackupMaxAge: "1h"}
	zero := 0
	o := metadata.Observation{TargetID: "t", ClusterID: "c", RepositoryID: "r", ObservedAt: now, ID: "o", RepositoryCode: &zero}
	a := Evaluate(target, p, []metadata.Observation{o}, now)
	for _, x := range a {
		if x.State == Pass {
			t.Fatalf("missing backup passed: %+v", x)
		}
	}
	b := metadata.Backup{Type: "full", SystemID: "sys", Stop: func() *time.Time { x := now.Add(-time.Minute); return &x }(), Error: func() *bool { x := false; return &x }(), ChainState: "CONSISTENT"}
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

func TestLatestBackupUsesNewestObservationAndRejectsUnknownIdentityOrFutureCompletion(t *testing.T) {
	now := time.Unix(20000, 0)
	zero := 0
	falseValue, trueValue := false, true
	target := config.Target{ID: "t", ClusterID: "c", SystemID: "sys", Policy: "p", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	p := config.Policy{LatestBackupMaxAge: "1h", FullSatisfiesLatest: true}
	oldStop := now.Add(-time.Minute)
	old := metadata.Observation{ID: "old", TargetID: "t", ClusterID: "c", RepositoryID: "r", RepositoryCode: &zero, ObservedAt: now.Add(-time.Minute), Backups: []metadata.Backup{{ID: "b", Type: "full", SystemID: "sys", Stop: &oldStop, Error: &falseValue, ChainState: "CONSISTENT"}}}
	newStop := now.Add(-30 * time.Second)
	newest := metadata.Observation{ID: "new", TargetID: "t", ClusterID: "c", RepositoryID: "r", RepositoryCode: &zero, ObservedAt: now, Backups: []metadata.Backup{{ID: "b", Type: "full", SystemID: "sys", Stop: &newStop, Error: &trueValue, ChainState: "INCONSISTENT"}}}
	for _, observations := range [][]metadata.Observation{{old, newest}, {newest, old}} {
		for _, a := range Evaluate(target, p, observations, now) {
			if a.Metric == "latest_backup_age" && a.State == Pass {
				t.Fatalf("older conflicting success overrode current failed evidence: %+v", a)
			}
		}
	}
	unknown := newest
	unknown.ID = "unknown-system"
	unknown.Backups = []metadata.Backup{{ID: "b2", Type: "full", Stop: &oldStop, Error: &falseValue, ChainState: "CONSISTENT"}}
	future := newest
	future.ID = "future"
	future.Backups = []metadata.Backup{{ID: "b3", Type: "full", SystemID: "sys", Stop: func() *time.Time { v := now.Add(time.Minute); return &v }(), Error: &falseValue, ChainState: "CONSISTENT"}}
	for _, a := range Evaluate(target, p, []metadata.Observation{unknown, future}, now) {
		if a.Metric == "latest_backup_age" && a.State == Pass {
			t.Fatalf("unknown identity or completion after observation passed: %+v", a)
		}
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
	target := config.Target{ID: "t", ClusterID: "c", SystemID: "sys", Policy: "p", ClusterCriticality: "critical", Repositories: []config.Repository{{ID: "east", Index: 1}}}
	p := config.Policy{FullMaxAge: "1h", Criticality: "critical", RequiredRepositories: []string{"east"}}
	obs := metadata.Observation{ID: "o", TargetID: "t", ClusterID: "c", RepositoryID: "east", RepositoryCode: &zero, ObservedAt: now, Backups: []metadata.Backup{{Type: "full", SystemID: "sys", Stop: &at, Error: boolPtr(false), ChainState: "CONSISTENT"}}}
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
