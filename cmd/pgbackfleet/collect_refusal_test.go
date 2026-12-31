package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgbackfleet/internal/app"
)

// A collection that is refused before pgBackRest runs must say why, without
// showing a path or a value from the pgBackRest configuration.
func TestCollectReportsWhyItWasRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		conf       string
		includeDir bool
		want       string
	}{
		"no config file":       {"", true, "pgBackRest config file is unavailable"},
		"no include directory": {"[main]\n", false, "pgBackRest config include directory is unavailable"},
		"remote host":          {"[global]\nrepo1-host=secret.invalid\n", true, "remote-host and helper-command pgBackRest settings are not permitted for live collection"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _ := walFleet(t, "")
			root := t.TempDir()
			conf := filepath.Join(root, "pgbackrest.conf")
			if tc.conf != "" {
				if err := os.WriteFile(conf, []byte(tc.conf), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.includeDir {
				if err := os.Mkdir(filepath.Join(root, "conf.d"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			content := strings.NewReplacer("transport: ssh, user: collector", "transport: local", "/etc/pgbackrest.conf", conf).Replace(readFile(t, cfg))
			if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			code, text, stderr := runCommand(t, "collect", "--config", cfg, "--json")
			var report app.Report
			if err := json.Unmarshal([]byte(text), &report); err != nil {
				t.Fatalf("%v: %s", err, stderr)
			}
			if code != 3 || len(report.CollectionErrors) != 1 {
				t.Fatalf("exit %d, errors %v", code, report.CollectionErrors)
			}
			got := report.CollectionErrors[0].Message
			if !strings.Contains(got, tc.want) {
				t.Errorf("message %q, want %q", got, tc.want)
			}
			if strings.Contains(got, root) || strings.Contains(got, "secret") {
				t.Errorf("message %q shows a path or a value", got)
			}
		})
	}
}
