package pgbr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/config"
)

func TestArchiveListUsesOneFixedCommand(t *testing.T) {
	root := t.TempDir()
	argsFile := filepath.Join(root, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsFile + "\"\nprintf '{}'\n"
	for _, name := range []string{"ssh", "pgbackrest"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	conf := filepath.Join(root, "pgbackrest.conf")
	if err := os.WriteFile(conf, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "conf.d"), 0700); err != nil {
		t.Fatal(err)
	}
	host := config.Host{ID: "h", Address: "host.invalid", User: "collector", Transport: "ssh"}
	target := config.Target{ID: "a", Stanza: "main", ConfigPath: conf}
	repo := config.Repository{ID: "r", Index: 2}
	ssh := SSHAdapter{Binary: filepath.Join(root, "ssh"), Timeout: 5 * time.Second}
	local := Adapter{Executable: filepath.Join(root, "pgbackrest"), Timeout: 5 * time.Second}

	if _, err := ssh.ListArchive(context.Background(), host, target, repo); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(argsFile)
	if want := "'--repo=2' '--log-level-file=off' '--log-level-console=off' 'repo-ls' 'archive/main' '--recurse' '--output=json'\n"; !strings.HasSuffix(string(args), want) {
		t.Errorf("SSH command: %s", args)
	}
	if _, err := local.ListArchive(context.Background(), target, repo); err != nil {
		t.Fatal(err)
	}
	args, _ = os.ReadFile(argsFile)
	if want := "--repo=2\n--log-level-file=off\n--log-level-console=off\nrepo-ls\narchive/main\n--recurse\n--output=json\n"; !strings.HasSuffix(string(args), want) {
		t.Errorf("local command: %s", args)
	}

	if err := os.Remove(argsFile); err != nil {
		t.Fatal(err)
	}
	for _, stanza := range []string{"", ".", "..", "../x", "a/b"} {
		target.Stanza = stanza
		if _, err := ssh.ListArchive(context.Background(), host, target, repo); err == nil {
			t.Errorf("SSH accepted stanza %q", stanza)
		}
		if _, err := local.ListArchive(context.Background(), target, repo); err == nil {
			t.Errorf("local accepted stanza %q", stanza)
		}
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Error("a command ran for a rejected stanza")
	}
}

func TestArchiveListErrorsNameTheCommand(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 0123456789\nexit 3\n"), 0700); err != nil {
		t.Fatal(err)
	}
	host := config.Host{ID: "h", Address: "host.invalid", User: "collector", Transport: "ssh"}
	target := config.Target{ID: "a", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf"}
	for limit, want := range map[int64]string{100: "pgBackRest repo-ls exited with status 3", 5: "pgBackRest repo-ls output exceeded the configured limit"} {
		_, err := (SSHAdapter{Binary: bin, OutputLimit: limit}).ListArchive(context.Background(), host, target, config.Repository{ID: "r", Index: 1})
		if err == nil || err.Error() != want {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
}
