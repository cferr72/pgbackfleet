package config

import (
	"strings"
	"testing"
)

const valid = `schema_version: 1
fleet: {id: fleet-a}
sites: [{id: site-a}]
hosts: [{id: host-a, site_id: site-a},{id: host-b, site_id: site-a}]
clusters: [{id: c-a, host_id: host-a, system_id: "42", criticality: critical},{id: c-b, host_id: host-b}]
targets:
 - {id: t-a, execution_host: host-a, cluster_id: c-a, stanza: main, config_path: /tmp/pg.conf, policy: critical, repositories: [{id: east, pgbackrest_index: 1}]}
 - {id: t-b, execution_host: host-b, cluster_id: c-b, stanza: main, config_path: /tmp/pg.conf, policy: critical, repositories: [{id: east, pgbackrest_index: 2}]}
policies: {critical: {full_max_age: 168h}}
resource_groups: [{id: shared, kind: storage}]
`

func TestDecodeAllowsDuplicateStanzaAcrossHosts(t *testing.T) {
	c, e := Decode(strings.NewReader(valid))
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Targets) != 2 || c.Targets[0].Stanza != c.Targets[1].Stanza {
		t.Fatal("same stanza should be valid on distinct targets")
	}
}
func TestDecodeRejectsUnknownFieldsAndDuplicateRepoIndexes(t *testing.T) {
	for _, s := range []string{valid + "unexpected: true\n", strings.Replace(valid, "repositories: [{id: east, pgbackrest_index: 1}]", "repositories: [{id: east, pgbackrest_index: 1},{id: west, pgbackrest_index: 1}]", 1)} {
		if _, e := Decode(strings.NewReader(s)); e == nil {
			t.Fatal("expected validation error")
		}
	}
}
func TestIDRejectsOptionInjection(t *testing.T) {
	if validID("--config=/tmp/x;touch /tmp/y") {
		t.Fatal("accepted unsafe id")
	}
}
func FuzzConfigDecode(f *testing.F) {
	f.Add(valid)
	f.Add("schema_version: 999")
	f.Fuzz(func(t *testing.T, input string) { _, _ = Decode(strings.NewReader(input)) })
}
func TestDecodeRejectsClusterHostConflictAndUnknownRepositoryResourceGroup(t *testing.T) {
	for _, cfg := range []string{strings.Replace(valid, "cluster_id: c-a", "cluster_id: c-b", 1), strings.Replace(valid, "pgbackrest_index: 1}]", "pgbackrest_index: 1, resource_groups: [missing] }]", 1)} {
		if _, err := Decode(strings.NewReader(cfg)); err == nil {
			t.Fatal("conflicting identity or resource group accepted")
		}
	}
}

func TestDecodeValidatesExplicitFleetResourceAndTransportIdentities(t *testing.T) {
	base := `schema_version: 2
fleet: {id: fleet-a}
sites: [{id: site-a}]
hosts:
 - {id: exec-a, site_id: site-a, kind: execution, address: backup-a.example.invalid, transport: ssh, user: collector, resource_groups: [network-a]}
 - {id: pg-a, site_id: site-a, kind: postgres}
clusters: [{id: cluster-a, host_id: exec-a, postgres_host_id: pg-a}]
targets:
 - {id: target-a, execution_host: exec-a, cluster_id: cluster-a, stanza: main, config_path: /etc/pgbackrest/pgbackrest.conf, policy: daily, repositories: [{id: repo-a, pgbackrest_index: 1, physical_id: san-a, resource_groups: [storage-a]}]}
policies: {daily: {full_max_age: 168h, time_zone: Europe/Vaduz, estimator: p90, fallback_duration: 2h}}
resource_groups:
 - {id: network-a, kind: network, physical_id: network-a, capacity: 2}
 - {id: storage-a, kind: storage, physical_id: san-a, capacity: 3}
backup_windows: [{policy: daily, start: "22:00", end: "06:00"}]
blackouts: [{start: "2026-12-24T00:00:00Z", end: "2026-12-26T00:00:00Z", reason: holiday}]
existing_schedules: [{target: target-a, repository: repo-a, backup_type: full, at: "01:00", time_zone: Europe/Vaduz}]
external_reservations: [{id: other-system, resource_groups: [storage-a], start: "2026-12-17T00:00:00Z", end: "2026-12-17T01:00:00Z", units: 1}]
`
	if _, err := Decode(strings.NewReader(base)); err != nil {
		t.Fatalf("valid explicit fleet config rejected: %v", err)
	}
	for _, invalid := range []string{
		strings.Replace(base, "capacity: 3", "capacity: 0", 1),
		strings.Replace(base, "physical_id: san-a, capacity: 3", "physical_id: network-a, capacity: 3", 1),
		strings.Replace(base, "resource_groups: [storage-a]", "resource_groups: [missing]", 1),
		strings.Replace(base, "transport: ssh", "transport: telnet", 1),
	} {
		if _, err := Decode(strings.NewReader(invalid)); err == nil {
			t.Fatalf("invalid fleet identity/config accepted: %s", invalid)
		}
	}
}

func TestLegacySchemaRemainsLoadableWithoutInventedCapacity(t *testing.T) {
	c, err := Decode(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.ResourceGroups[0].Capacity != nil {
		t.Fatal("legacy resource capacity was silently synthesized")
	}
}

func TestNamedResourcesSupportExplicitGlobalCapacity(t *testing.T) {
	cfg := `schema_version: 2
fleet: {id: fleet-a}
hosts: [{id: exec, resource_groups: [global]}]
clusters: [{id: c, host_id: exec}]
targets: [{id: t, execution_host: exec, cluster_id: c, stanza: main, config_path: /etc/pgbackrest.conf, policy: p, resource_groups: [global], repositories: [{id: repo, pgbackrest_index: 1}]}]
policies: {p: {full_max_age: 24h}}
resources: {global: {capacity: 8, physical_id: fleet-concurrency}}
`
	c, err := Decode(strings.NewReader(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if c.Resources["global"].Capacity != 8 {
		t.Fatalf("global capacity=%d", c.Resources["global"].Capacity)
	}
	for _, bad := range []string{strings.Replace(cfg, "capacity: 8", "capacity: 0", 1), strings.Replace(cfg, "global: {capacity: 8, physical_id: fleet-concurrency}", "global: {capacity: 8, physical_id: fleet-concurrency}\nresource_groups: [{id: duplicate, kind: storage, physical_id: fleet-concurrency}]", 1)} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid named resource accepted")
		}
	}
}

func TestDecodeValidatesWindowDays(t *testing.T) {
	base := `schema_version: 2
fleet: {id: fleet-a}
hosts: [{id: exec}]
clusters: [{id: c, host_id: exec}]
targets: [{id: t, execution_host: exec, cluster_id: c, stanza: main, config_path: /etc/pgbackrest.conf, policy: p, repositories: [{id: repo, pgbackrest_index: 1}]}]
policies: {p: {full_max_age: 24h}}
calendars: {holidays: {dates: [2027-01-01, "2027-01-06"], complete_through: 2027-12-31}}
backup_windows: [{policy: p, start: "22:00", end: "06:00", days: [mon, fri], except: [holidays]}, {policy: p, start: "08:00", end: "20:00", only: [holidays]}]
`
	c, err := Decode(strings.NewReader(base))
	if err != nil {
		t.Fatalf("valid calendar config rejected: %v", err)
	}
	if got := c.Calendars["holidays"]; len(got.Dates) != 2 || got.Dates[0] != "2027-01-01" || got.CompleteThrough != "2027-12-31" {
		t.Fatalf("dates changed while decoding: %+v", got)
	}
	for _, tc := range []struct{ name, old, new, want string }{
		{"unknown weekday", "[mon, fri]", "[monday]", "unknown weekday"},
		{"empty weekdays", "[mon, fri]", "[]", "days must not be empty"},
		{"repeated weekday", "[mon, fri]", "[mon, mon]", "twice"},
		{"unknown except calendar", "except: [holidays]", "except: [other]", "unknown calendar"},
		{"unknown only calendar", "only: [holidays]", "only: [other]", "unknown calendar"},
		{"empty only", "only: [holidays]", "only: []", "only must not be empty"},
		{"invalid date", "2027-01-01", "2027-02-30", "must be YYYY-MM-DD"},
		{"repeated date", "2027-01-01", "2027-01-06", "listed twice"},
		{"date not covered", "2027-01-01", "2028-01-01", "after complete_through"},
		{"missing coverage", ", complete_through: 2027-12-31", "", "complete_through must be"},
		{"invalid calendar id", "{holidays: {dates", "{\"a b\": {dates: [], complete_through: 2027-12-31}, holidays: {dates", "invalid calendar id"},
		{"old schema", "schema_version: 2", "schema_version: 1", "require schema_version 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(base, tc.old, tc.new, 1)
			if changed == base {
				t.Fatal("test case did not change the configuration")
			}
			if _, err := Decode(strings.NewReader(changed)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
