package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pgbackfleet/internal/app"
)

// --repository must limit which repositories are contacted, not only which
// targets are selected.
func TestLiveRepositoryFilterContactsOnlyThatRepository(t *testing.T) {
	cfg, calls := walFleet(t, "")
	content := strings.Replace(readFile(t, cfg), "{id: east, pgbackrest_index: 1}", "{id: east, pgbackrest_index: 1}, {id: west, pgbackrest_index: 2}", 1)
	if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"collect"}, {"status", "--live"}, {"explain", "--live", "--target", "target-a"}} {
		if err := os.WriteFile(calls, nil, 0600); err != nil {
			t.Fatal(err)
		}
		_, text, stderr := runCommand(t, append(args, "--config", cfg, "--repository", "east", "--json")...)
		if got := readFile(t, calls); got != "info\n" {
			t.Errorf("%v: commands %q, want one info", args, got)
		}
		var report app.Report
		if err := json.Unmarshal([]byte(text), &report); err != nil {
			t.Fatalf("%v: %s", err, stderr)
		}
		if n := len(report.Targets[0].Observations); n != 1 || report.Targets[0].Observations[0].RepositoryID != "east" || len(report.CollectionErrors) != 0 {
			t.Errorf("%v: %d observations, errors %v", args, n, report.CollectionErrors)
		}
	}
}
