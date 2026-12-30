package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pgbackfleet/internal/history"
)

// pgBackRest is queried with --repo=N, so one answer describes one repository.
// Storing it for the other configured repositories would record them as empty.
func TestCollectIngestStoresOnlyTheQueriedRepository(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.Mkdir(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
repo=1
case "$*" in *--repo=2*) repo=2 ;; esac
printf '[{"name":"main","db":[{"id":1,"repo-key":%s,"system-id":12345,"version":"17"}],"repo":[{"key":%s}],"backup":[{"label":"20261217-090000F","type":"full","error":false,"database":{"id":1,"repo-key":%s},"timestamp":{"start":1797498000,"stop":1797501600}}]}]' $repo $repo $repo
`
	if err := os.WriteFile(filepath.Join(binDir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := filepath.Join(root, "fleet.yaml")
	content := `schema_version: 2
fleet: {id: ingest-test}
hosts: [{id: host-a, address: host.invalid, transport: ssh, user: collector}]
clusters: [{id: cluster-a, host_id: host-a, system_id: "12345"}]
targets:
  - id: target-a
    execution_host: host-a
    cluster_id: cluster-a
    stanza: main
    config_path: /etc/pgbackrest.conf
    policy: p
    repositories: [{id: east, pgbackrest_index: 1}, {id: west, pgbackrest_index: 2}]
policies: {p: {}}
`
	if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(root, "history.sqlite")
	out, stderr := commandFiles(t)
	runContext(context.Background(), []string{"collect", "--config", cfg, "--ingest-history", "--history-db", db}, out, stderr)

	store, err := history.OpenReadOnly(db)
	if err != nil {
		t.Fatalf("%v: %s", err, readFile(t, stderr.Name()))
	}
	defer store.Close()
	records, err := store.List(context.Background(), "ingest-test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	backups := map[string]int{}
	for _, r := range records {
		if r.BackupID == "" {
			t.Errorf("empty inventory stored for %s, which returned a backup", r.RepositoryID)
			continue
		}
		backups[r.RepositoryID]++
	}
	if backups["east"] != 1 || backups["west"] != 1 {
		t.Fatalf("backups per repository=%v stderr=%s", backups, readFile(t, stderr.Name()))
	}
}

// A --file response obtained with --repo=N says nothing about the other
// repositories, so importing it must not record them as empty.
func TestHistoryImportFileStoresOnlyTheAnsweredRepositories(t *testing.T) {
	const backup = `{"label":"20261217-090000F","type":"full","error":false,"database":{"id":1,"repo-key":2},"timestamp":{"start":1797498000,"stop":1797501600}}`
	const db = `"db":[{"id":1,"repo-key":2,"system-id":12345,"version":"17"}]`
	two := `repositories: [{id: east, pgbackrest_index: 1}, {id: west, pgbackrest_index: 2}]`
	one := `repositories: [{id: east, pgbackrest_index: 1}]`
	tests := []struct {
		name, repositories, response string
		want                         []string // repository and backup label of every stored row
		code                         int
		repository                   string // --repository
	}{
		{"one of two", two, `[{"name":"main",` + db + `,"repo":[{"key":2}],"backup":[` + backup + `]}]`, []string{"west 20261217-090000F"}, 0, ""},
		{"all, one is empty", two, `[{"name":"main",` + db + `,"repo":[{"key":1},{"key":2}],"backup":[` + backup + `]}]`, []string{"west 20261217-090000F", "east "}, 0, ""},
		{"one of two, empty", two, `[{"name":"main","db":[],"repo":[{"key":1}],"backup":[]}]`, []string{"east "}, 0, ""},
		{"none configured", one, `[{"name":"main",` + db + `,"repo":[{"key":2}],"backup":[` + backup + `]}]`, nil, 1, ""},
		{"not stated, two configured", two, `[{"name":"main",` + db + `,"backup":[` + backup + `]}]`, nil, 1, ""},
		{"not stated, one configured", one, `[{"name":"main","db":[],"backup":[]}]`, []string{"east "}, 0, ""},
		{"selected of two", two, `[{"name":"main",` + db + `,"repo":[{"key":1},{"key":2}],"backup":[` + backup + `]}]`, []string{"west 20261217-090000F"}, 0, "west"},
		{"selected is empty", two, `[{"name":"main",` + db + `,"repo":[{"key":1},{"key":2}],"backup":[` + backup + `]}]`, []string{"east "}, 0, "east"},
		{"selected not in the response", two, `[{"name":"main",` + db + `,"repo":[{"key":2}],"backup":[` + backup + `]}]`, nil, 1, "east"},
		{"selected not configured", two, `[{"name":"main",` + db + `,"repo":[{"key":1},{"key":2}],"backup":[` + backup + `]}]`, nil, 1, "north"},
		{"selected, repositories not stated", two, `[{"name":"main",` + db + `,"backup":[` + backup + `]}]`, nil, 1, "west"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			cfg, file, dbPath := filepath.Join(root, "fleet.yaml"), filepath.Join(root, "info.json"), filepath.Join(root, "history.sqlite")
			content := `schema_version: 2
fleet: {id: ingest-test}
hosts: [{id: host-a, address: host.invalid, transport: ssh, user: collector}]
clusters: [{id: cluster-a, host_id: host-a, system_id: "12345"}]
targets:
  - id: target-a
    execution_host: host-a
    cluster_id: cluster-a
    stanza: main
    config_path: /etc/pgbackrest.conf
    policy: p
    ` + tt.repositories + `
policies: {p: {}}
`
			if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(tt.response), 0600); err != nil {
				t.Fatal(err)
			}
			out, stderr := commandFiles(t)
			code := run([]string{"history", "import", "--config", cfg, "--target", "target-a", "--file", file, "--observed-at", "2026-12-17T12:00:00Z", "--repository", tt.repository, "--database", dbPath}, out, stderr)
			if code != tt.code {
				t.Fatalf("exit code %d, want %d", code, tt.code)
			}
			store, err := history.OpenReadOnly(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			records, err := store.List(context.Background(), "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range records {
				got = append(got, r.RepositoryID+" "+r.Label)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("stored rows %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHistoryImportLiveRejectsUnknownRepository(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "fleet.yaml")
	content := `schema_version: 2
fleet: {id: ingest-test}
hosts: [{id: host-a, address: host.invalid, transport: ssh, user: collector}]
clusters: [{id: cluster-a, host_id: host-a, system_id: "12345"}]
targets: [{id: target-a, execution_host: host-a, cluster_id: cluster-a, stanza: main, config_path: /etc/pgbackrest.conf, policy: p, repositories: [{id: east, pgbackrest_index: 1}]}]
policies: {p: {}}
`
	if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr := commandFiles(t)
	if code := run([]string{"history", "import", "--config", cfg, "--target", "target-a", "--live", "--repository", "north", "--database", filepath.Join(root, "h.sqlite")}, out, stderr); code != 1 {
		t.Fatalf("exit code %d for a repository that is not configured, want 1", code)
	}
}
