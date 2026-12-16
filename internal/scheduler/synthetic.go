package scheduler

import (
	"fmt"
	"math/rand"
	"time"
)

// SyntheticScenario creates fully synthetic repeatable workloads. No fleet
// inventory, host configuration, or production data is read.
func SyntheticScenario(name string, seed int64, horizon time.Duration) (Scenario, error) {
	clusters, hosts, repos := 0, 0, 0
	switch name {
	case "small":
		clusters, hosts, repos = 5, 3, 1
	case "medium":
		clusters, hosts, repos = 50, 20, 3
	case "enterprise":
		clusters, hosts, repos = 250, 100, 10
	case "stress":
		clusters, hosts, repos = 1000, 200, 10
	default:
		return Scenario{}, fmt.Errorf("unknown synthetic scenario %q", name)
	}
	if horizon <= 0 {
		horizon = 24 * time.Hour
	}
	fleetCap, storageCap, networkCap, repoCap := 8, 4, 3, 3
	if name == "enterprise" {
		fleetCap, storageCap, networkCap, repoCap = 48, 10, 20, 5
	}
	if name == "stress" {
		fleetCap, storageCap, networkCap, repoCap = 256, 48, 48, 16
	}
	base := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	sites := 2
	if name == "small" {
		sites = 1
	}
	if name == "enterprise" {
		sites = 4
	}
	if name == "stress" {
		sites = 10
	}
	end := base.Add(horizon)
	s := Scenario{Name: name, GeneratedAt: base, Horizon: horizon, Seed: seed}
	s.Resources = append(s.Resources, Resource{ID: "fleet", Kind: "fleet", Capacity: fleetCap})
	for h := 0; h < hosts; h++ {
		s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("exec-%03d", h), Kind: "execution_host", Capacity: 1})
	}
	for c := 0; c < clusters; c++ {
		s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("cluster-%04d", c), Kind: "cluster", Capacity: 1})
		if c < hosts {
			s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("pg-%04d", c), Kind: "postgres_host", Capacity: 1})
		}
	}
	for r := 0; r < repos; r++ {
		s.Resources = append(s.Resources, Resource{ID: fmt.Sprintf("repo-%02d", r), Kind: "repository", Capacity: repoCap, PhysicalID: fmt.Sprintf("physical-repo-%02d", r)}, Resource{ID: fmt.Sprintf("storage-%02d", r%maxInt(1, (repos+1)/2)), Kind: "storage", Capacity: storageCap}, Resource{ID: fmt.Sprintf("network-%02d", r%maxInt(1, (repos+2)/3)), Kind: "network", Capacity: networkCap})
	}
	// Add shared groups once (repositories above may map to the same group).
	unique := map[string]bool{}
	out := s.Resources[:0]
	for _, r := range s.Resources {
		if r.Kind == "storage" || r.Kind == "network" {
			if unique[r.ID] {
				continue
			}
			unique[r.ID] = true
		}
		out = append(out, r)
	}
	s.Resources = out
	rng := rand.New(rand.NewSource(seed))
	perCluster := repos
	if name == "stress" {
		perCluster = 10
	}
	types := []BackupType{Full, Differential, Incremental}
	for c := 0; c < clusters; c++ {
		critical := c%13 == 0
		for k := 0; k < perCluster; k++ {
			r := k % repos
			typ := types[(c+k)%len(types)]
			dur := time.Duration(20+rng.Intn(80)) * time.Minute
			sizeBytes := int64(10+rng.Intn(190)) * int64(1<<30)
			dur += time.Duration(sizeBytes/(10*int64(1<<30))) * time.Minute
			if typ == Full {
				dur += 25 * time.Minute
			}
			release := base.Add(time.Duration(rng.Intn(30)) * time.Minute)
			if horizon > 7*24*time.Hour {
				release = base.Add(time.Duration(rng.Int63n(int64(horizon / 2))))
			}
			start := base.Add(time.Hour + time.Duration(c%5)*5*time.Minute)
			staggered := base.Add(time.Hour + time.Duration((c*193+k*59)%maxInt(1, int(horizon*65/100/time.Minute)))*time.Minute)
			deadline := base.Add(horizon * 3 / 4)
			if horizon >= 7*24*time.Hour {
				deadline = base.Add(horizon * 7 / 8)
			}
			if critical {
				deadline = base.Add(horizon / 2)
				staggered = base.Add(time.Hour + time.Duration((c*193+k*59)%maxInt(1, int(horizon*35/100/time.Minute)))*time.Minute)
			}
			priority := 50
			policy := "standard-7d"
			criticality := "standard"
			if critical {
				priority = 90
				policy = "critical-24h"
				criticality = "critical"
			}
			j := Job{ID: fmt.Sprintf("c%04d-%s-%s", c, fmt.Sprintf("repo%02d", r), typ), SiteID: fmt.Sprintf("site-%02d", (c%hosts)%sites), ClusterID: fmt.Sprintf("cluster-%04d", c), ExecutionHostID: fmt.Sprintf("exec-%03d", c%hosts), PostgresHostID: fmt.Sprintf("pg-%04d", c%hosts), PostgreSQLMajor: 14 + c%6, DatabaseSizeBytes: sizeBytes, Criticality: criticality, Stanza: "main", RepositoryID: fmt.Sprintf("repo-%02d", r), Type: typ, PolicyID: policy, Required: true, Priority: priority, Release: release, Deadline: deadline, Duration: dur, OriginalStart: start, StaggeredStart: staggered, Requirements: []Requirement{{"fleet", 1}, {fmt.Sprintf("exec-%03d", c%hosts), 1}, {fmt.Sprintf("cluster-%04d", c), 1}, {fmt.Sprintf("pg-%04d", c%hosts), 1}, {fmt.Sprintf("repo-%02d", r), 1}, {fmt.Sprintf("storage-%02d", r%maxInt(1, (repos+1)/2)), 1}, {fmt.Sprintf("network-%02d", r%maxInt(1, (repos+2)/3)), 1}}}
			if critical {
				j.Priority = 90
			}
			s.Jobs = append(s.Jobs, j)
		}
	}
	// A small explicit unresolved external reservation demonstrates that an
	// advisory plan only coordinates activity supplied to its input.
	if name == "medium" || name == "enterprise" {
		s.Reservations = append(s.Reservations, Reservation{ID: "unknown-maintenance-001", Start: base.Add(2 * time.Hour), End: base.Add(3 * time.Hour), Requirements: []Requirement{{"storage-00", 1}}, Uncertain: true, Source: "synthetic uncertain maintenance reservation"})
	}
	_ = end
	return s, nil
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
