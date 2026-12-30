package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A mistyped path must be an error, not a new empty history that checks as ok.
func TestHistoryReadersRequireAnExistingDatabase(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "typo.db")
	for _, args := range [][]string{
		{"history", "list"},
		{"history", "inspect", "--backup-id", "x"},
		{"history", "export"},
		{"history", "backup", "--output", filepath.Join(dir, "copy.db")},
		{"history", "check"},
		{"history", "unknown"},
		{"estimate", "--cluster", "c", "--repository", "r"},
	} {
		out, stderr := commandFiles(t)
		code := run(append(args, "--database", missing), out, stderr)
		if message := readFile(t, stderr.Name()); code != 1 || message == "" {
			t.Errorf("%s: exit %d, %q", strings.Join(args, " "), code, message)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s created %s", strings.Join(args, " "), entries[0].Name())
			_ = os.RemoveAll(missing)
			_ = os.RemoveAll(filepath.Join(dir, "copy.db"))
		}
	}
}

func TestHistoryBackupAndExportFromReadOnlyDatabase(t *testing.T) {
	dir := t.TempDir()
	db, backup := filepath.Join(dir, "history.db"), filepath.Join(dir, "copy.db")
	for _, args := range [][]string{
		{"history", "import", "--database", db, "--config", "../../docs/examples/pgbackfleet.example.yaml", "--target", "demo-main", "--file", "../../testdata/fixtures/default.json", "--observed-at", "2026-12-16T15:00:00Z"},
		{"history", "backup", "--database", db, "--output", backup},
		{"history", "check", "--database", backup},
		{"history", "export", "--database", backup, "--output", filepath.Join(dir, "export.json")},
	} {
		out, stderr := commandFiles(t)
		if code := run(args, out, stderr); code != 0 {
			t.Fatalf("%v: exit %d, %s", args[:2], code, readFile(t, stderr.Name()))
		}
	}
}
