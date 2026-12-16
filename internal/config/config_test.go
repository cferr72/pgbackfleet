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
