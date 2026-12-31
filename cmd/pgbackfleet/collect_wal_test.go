package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgbackfleet/internal/app"
	"pgbackfleet/internal/walcheck"
)

// walFleet installs an ssh stand-in that answers info and repo-ls, and records
// the command names. The archive lacks the segment ...03.
func walFleet(t *testing.T, repoLS string) (cfg, calls string) {
	t.Helper()
	root := t.TempDir()
	calls = filepath.Join(root, "calls")
	hash := strings.Repeat("a", 40)
	list := `{".":{"type":"path"}`
	for _, segment := range []string{"000000010000000000000002", "000000010000000000000004"} {
		list += `,"17-1/0000000100000000/` + segment + `-` + hash + `.gz":{"type":"file"}`
	}
	list += `}`
	if repoLS == "" {
		repoLS = "printf '%s' '" + list + "'"
	}
	info := `[{"name":"main","archive":[{"database":{"id":1,"repo-key":1},"id":"17-1","min":"000000010000000000000002","max":"000000010000000000000004"}],` +
		`"db":[{"id":1,"repo-key":1,"system-id":12345,"version":"17"}],"repo":[{"key":1,"status":{"code":0,"message":"ok"}}],` +
		`"backup":[{"label":"20261217-090000F","type":"full","error":false,"database":{"id":1,"repo-key":1},` +
		`"archive":{"start":"000000010000000000000002","stop":"000000010000000000000004"},"timestamp":{"start":1797498000,"stop":1797501600}}]}]`
	script := "#!/bin/sh\ncase \"$*\" in\n*repo-ls*) echo repo-ls >>'" + calls + "'; " + repoLS + " ;;\n*) echo info >>'" + calls + "'; printf '%s' '" + info + "' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(root, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg = filepath.Join(root, "fleet.yaml")
	content := `schema_version: 2
fleet: {id: wal-test}
hosts: [{id: host-a, address: host.invalid, transport: ssh, user: collector}]
clusters: [{id: cluster-a, host_id: host-a, system_id: "12345"}]
targets:
  - id: target-a
    execution_host: host-a
    cluster_id: cluster-a
    stanza: main
    config_path: /etc/pgbackrest.conf
    policy: p
    repositories: [{id: east, pgbackrest_index: 1}]
policies: {p: {}}
`
	if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return cfg, calls
}

func runCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, stderr := commandFiles(t)
	code := runContext(context.Background(), args, out, stderr)
	return code, readFile(t, out.Name()), readFile(t, stderr.Name())
}

func TestCollectWALReportsAGapWithoutChangingStates(t *testing.T) {
	cfg, calls := walFleet(t, "")
	plainCode, plain, _ := runCommand(t, "collect", "--config", cfg, "--json")
	if got := readFile(t, calls); got != "info\n" {
		t.Fatalf("commands without --wal: %q", got)
	}
	if strings.Contains(plain, "wal_continuity") {
		t.Fatal("result present without --wal")
	}
	code, text, stderr := runCommand(t, "collect", "--config", cfg, "--wal", "--json")
	if got := readFile(t, calls); got != "info\ninfo\nrepo-ls\ninfo\n" {
		t.Fatalf("commands with --wal: %q", got)
	}
	var before, report app.Report
	if err := json.Unmarshal([]byte(plain), &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if code != plainCode || report.State != before.State || len(report.CollectionErrors) != 0 {
		t.Errorf("exit %d and state %s, want %d and %s", code, report.State, plainCode, before.State)
	}
	wal := report.Targets[0].WALContinuity
	if len(wal) != 1 || wal[0].RepositoryID != "east" || len(wal[0].Backups) != 1 {
		t.Fatalf("%+v", wal)
	}
	r := wal[0].Backups[0].BackupRange
	if r.State != walcheck.Gap || r.FirstMissing != "000000010000000000000003" || r.Missing != 1 {
		t.Errorf("%+v", r)
	}

	_, table, _ := runCommand(t, "collect", "--config", cfg)
	_, tableWAL, _ := runCommand(t, "collect", "--config", cfg, "--wal")
	if !strings.HasPrefix(tableWAL, table) || !strings.Contains(tableWAL, "first missing 000000010000000000000003, 1 missing") || strings.Contains(table, "WAL") {
		t.Errorf("text output:\n%s\n%s", table, tableWAL)
	}
}

func TestExplainWALKeepsPITRUnknown(t *testing.T) {
	cfg, _ := walFleet(t, "")
	args := []string{"explain", "--config", cfg, "--live", "--target", "target-a"}
	_, plain, _ := runCommand(t, args...)
	if !strings.Contains(plain, "Reason: WAL continuity was not evaluated") {
		t.Errorf("without --wal: %s", plain)
	}
	_, text, _ := runCommand(t, append(args, "--wal")...)
	for _, want := range []string{"Backup range: GAP", "PITR:\n  Status: UNKNOWN", "no restore was tested"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in: %s", want, text)
		}
	}
}

func TestFailedArchiveListIsUnknownAndNotACollectionError(t *testing.T) {
	cfg, _ := walFleet(t, "exit 31")
	code, text, _ := runCommand(t, "collect", "--config", cfg, "--wal", "--json")
	plainCode, _, _ := runCommand(t, "collect", "--config", cfg, "--json")
	var report app.Report
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		t.Fatal(err)
	}
	wal := report.Targets[0].WALContinuity
	if code != plainCode || len(report.CollectionErrors) != 0 || len(wal) != 1 {
		t.Fatalf("exit %d, %s", code, text)
	}
	if !strings.Contains(wal[0].Reason, "pgBackRest repo-ls exited with status 31") || wal[0].Backups[0].BackupRange.State != walcheck.Unknown {
		t.Errorf("%+v", wal[0])
	}
}

func TestWALFlagNeedsALiveCollection(t *testing.T) {
	cfg, calls := walFleet(t, "")
	for _, args := range [][]string{{"status", "--live"}, {"explain", "--target", "target-a"}, {"inventory"}} {
		code, _, stderr := runCommand(t, append(args, "--config", cfg, "--wal")...)
		if code != 1 || !strings.Contains(stderr, "--wal requires") {
			t.Errorf("%v: exit %d, %s", args, code, stderr)
		}
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Error("a host was contacted")
	}
}
