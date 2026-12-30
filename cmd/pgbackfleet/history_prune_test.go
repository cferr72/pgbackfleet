package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/history"
)

func TestHistoryPruneCLI(t *testing.T) {
	dir := t.TempDir()
	db, backup := filepath.Join(dir, "history.db"), filepath.Join(dir, "before.db")
	for _, at := range []string{"2026-12-16T15:00:00Z", "2026-12-16T16:00:00Z", "2026-12-16T17:00:00Z"} {
		out, stderr := commandFiles(t)
		if code := run([]string{"history", "import", "--database", db, "--config", "../../docs/examples/pgbackfleet.example.yaml", "--target", "demo-main", "--file", "../../testdata/fixtures/default.json", "--observed-at", at}, out, stderr); code != 0 {
			t.Fatalf("import: %s", readFile(t, stderr.Name()))
		}
	}
	count := func(path string) (n int) {
		t.Helper()
		s, err := history.OpenReadOnly(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.DB.QueryRow(`SELECT count(*) FROM metadata_observations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	prune := func(args ...string) (report pruneReport) {
		t.Helper()
		out, stderr := commandFiles(t)
		if code := run(append([]string{"history", "prune", "--database", db, "--older-than", "1h", "--json"}, args...), out, stderr); code != 0 {
			t.Fatalf("prune %v: %s", args, readFile(t, stderr.Name()))
		}
		if err := json.Unmarshal([]byte(readFile(t, out.Name())), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	total := count(db)
	preview := prune()
	if preview.Applied || preview.Removed != total*2/3 || count(db) != total {
		t.Fatalf("preview of %d observations: %+v, %d left", total, preview, count(db))
	}
	applied := prune("--apply", "--backup", backup)
	if !applied.Applied || applied.Removed != preview.Removed || count(db) != total/3 || count(backup) != total {
		t.Fatalf("applied %+v: %d left, %d in the backup", applied, count(db), count(backup))
	}
}

func TestHistoryPruneRejectsUnsafeOptions(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no age":           {nil, "--older-than"},
		"negative age":     {[]string{"--older-than", "-1d"}, "--older-than"},
		"overflowing age":  {[]string{"--older-than", "2000000000d"}, "--older-than"},
		"no backup":        {[]string{"--older-than", "1d", "--apply"}, "together"},
		"no apply":         {[]string{"--older-than", "1d", "--backup", filepath.Join(dir, "b.db")}, "together"},
		"missing database": {[]string{"--older-than", "1d"}, "history database"},
		"stray argument":   {[]string{"--older-than", "1d", "apply"}, "unexpected"},
	} {
		out, stderr := commandFiles(t)
		code := run(append([]string{"history", "prune", "--database", missing}, tc.args...), out, stderr)
		if message := readFile(t, stderr.Name()); code != 1 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: exit %d, %q", name, code, message)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("rejected commands created files: %v", entries)
	}
}

func TestParseAge(t *testing.T) {
	for raw, want := range map[string]time.Duration{"90d": 90 * 24 * time.Hour, "36h": 36 * time.Hour, "": 0, "d": 0, "0d": 0, "1.5d": 0, "-3h": 0} {
		got, err := parseAge(raw)
		if got != want || (err != nil) != (want == 0) {
			t.Errorf("parseAge(%q) = %v, %v", raw, got, err)
		}
	}
}
