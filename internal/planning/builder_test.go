package planning

import (
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

func TestBuildUsesRepositoryScopedSuccessfulBackupDeadlines(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := baseConfig()
	c.Targets[0].Repositories = []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}, {ID: "west", Index: 2, ResourceGroups: []string{"storage"}}}
	east, west := now.Add(-3*time.Hour), now.Add(-7*time.Hour)
	records := []history.Record{successfulRecord("east", "full", east, now), successfulRecord("west", "full", west, now)}
	s, issues, err := Build(c, records, now, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 2 {
		t.Fatalf("issues=%+v jobs=%+v", issues, s.Jobs)
	}
	deadlines := map[string]time.Time{}
	for _, job := range s.Jobs {
		deadlines[job.RepositoryID] = job.Deadline
	}
	if !deadlines["east"].Equal(east.Add(24*time.Hour)) || !deadlines["west"].Equal(west.Add(24*time.Hour)) {
		t.Fatalf("deadlines=%v", deadlines)
	}
}

func TestBuildMarksMissingEvidenceAndDoesNotInventCapacity(t *testing.T) {
	now := time.Now().UTC()
	c := baseConfig()
	s, issues, err := Build(c, nil, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Jobs) != 0 || len(issues) != 1 || issues[0].State != "UNKNOWN" {
		t.Fatalf("missing evidence fabricated advice: jobs=%+v issues=%+v", s.Jobs, issues)
	}
	c.ResourceGroups[0].Capacity = nil
	_, _, err = Build(c, []history.Record{successfulRecord("east", "full", now.Add(-time.Hour), now)}, now, 24*time.Hour)
	if err == nil {
		t.Fatal("missing capacity silently accepted")
	}
}

func TestBuildAppliesCrossMidnightWindowInConfiguredTimezone(t *testing.T) {
	now := time.Date(2026, 12, 17, 22, 30, 0, 0, time.UTC)
	c := baseConfig()
	c.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h", TimeZone: "Europe/Vaduz"}
	c.BackupWindows = []config.BackupWindow{{Policy: "daily", Start: "22:00", End: "06:00"}}
	record := successfulRecord("east", "full", now.Add(-2*time.Hour), now)
	s, issues, err := Build(c, []history.Record{record}, now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(s.Jobs) != 1 {
		t.Fatalf("issues=%+v jobs=%d", issues, len(s.Jobs))
	}
	if len(s.Jobs[0].Windows) == 0 {
		t.Fatal("cross-midnight local backup window missing")
	}
	if !s.Jobs[0].Windows[0].Start.Before(s.Jobs[0].Windows[0].End) {
		t.Fatal("invalid local window interval")
	}
}

func baseConfig() config.Config {
	capacity := 2
	return config.Config{SchemaVersion: 2, Fleet: config.Fleet{ID: "fleet"}, Hosts: []config.Host{{ID: "exec"}}, Clusters: []config.Cluster{{ID: "cluster", HostID: "exec"}}, Targets: []config.Target{{ID: "target", HostID: "exec", ClusterID: "cluster", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Policy: "daily", Repositories: []config.Repository{{ID: "east", Index: 1, ResourceGroups: []string{"storage"}}}}}, Policies: map[string]config.Policy{"daily": {FullMaxAge: "24h", FallbackDuration: "1h"}}, ResourceGroups: []config.ResourceGroup{{ID: "storage", Kind: "storage", Capacity: &capacity, PhysicalID: "san"}}}
}

func successfulRecord(repo, typ string, completed, observed time.Time) history.Record {
	ok := false
	return history.Record{FleetID: "fleet", TargetID: "target", ClusterID: "cluster", RepositoryID: repo, BackupID: repo + "-backup", BackupType: typ, CompletedAt: &completed, StartedAt: ptr(completed.Add(-time.Hour)), Duration: time.Hour, ObservedAt: observed, ErrorValue: &ok}
}
func ptr(t time.Time) *time.Time { return &t }

var _ = scheduler.EDF
