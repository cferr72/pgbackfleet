package pgbr

import (
	"context"
	"os"
	"path/filepath"
	"pgbackfleet/internal/config"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake")
	if e := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0700); e != nil {
		t.Fatal(e)
	}
	return p
}
func localTarget(t *testing.T, stanza string) config.Target {
	t.Helper()
	dir := t.TempDir()
	include := filepath.Join(dir, "conf.d")
	if err := os.Mkdir(include, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pgbackrest.conf")
	if err := os.WriteFile(path, []byte("[global]\nlog-level-file=off\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return config.Target{ID: "target", Stanza: stanza, ConfigPath: path, ConfigIncludePath: include}
}
func TestInfoUsesFixedArgvAndSeparateStreams(t *testing.T) {
	p := script(t, "printf '%s\\n' \"$@\"; printf 'password=%s\\n' 'synthetic-redaction-sentinel' >&2\n")
	a := Adapter{Executable: p}
	target := localTarget(t, "--bad;echo")
	target.ID = "id;touch /tmp/x"
	target.ConfigPath += ";touch x"
	if err := os.WriteFile(target.ConfigPath, []byte("[global]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, e := a.Info(context.Background(), target, config.Repository{ID: "r", Index: 2})
	if e != nil {
		t.Fatal(e)
	}
	got := string(r.Stdout)
	for _, want := range []string{"--config=" + target.ConfigPath, "--stanza=--bad;echo", "--repo=2", "info", "--output=json"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing argv %q in %q", want, got)
		}
	}
	if strings.Contains(string(r.Stderr), "synthetic-redaction-sentinel") {
		t.Fatal("secret leaked")
	}
}
func TestTimeoutExitAndOutputLimit(t *testing.T) {
	p := script(t, "sleep 2\n")
	_, e := (Adapter{Executable: p, Timeout: 20 * time.Millisecond}).Info(context.Background(), localTarget(t, "s"), config.Repository{Index: 1})
	if e == nil || !strings.Contains(e.Error(), "timed out") {
		t.Fatalf("timeout error: %v", e)
	}
	p = script(t, "echo fail >&2; exit 7\n")
	r, e := (Adapter{Executable: p}).Info(context.Background(), localTarget(t, "s"), config.Repository{Index: 1})
	if e == nil || r.ExitCode != 7 {
		t.Fatalf("exit result=%+v err=%v", r, e)
	}
	p = script(t, "head -c 100 /dev/zero\n")
	_, e = (Adapter{Executable: p, OutputLimit: 8}).Info(context.Background(), localTarget(t, "s"), config.Repository{Index: 1})
	if e == nil || !strings.Contains(e.Error(), "exceeded") {
		t.Fatalf("limit error: %v", e)
	}
}

func TestLiveRejectsRemoteAndHelperCommandSettings(t *testing.T) {
	for _, setting := range []string{"pg1-host=remote.example", "repo1-host=backup.example", "repo-s3-process-cmd=/tmp/helper"} {
		target := localTarget(t, "demo")
		if err := os.WriteFile(target.ConfigPath, []byte("[demo]\n"+setting+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := (Adapter{Executable: script(t, "exit 0")}).Info(context.Background(), target, config.Repository{Index: 1}); err == nil || !strings.Contains(err.Error(), "not permitted") {
			t.Fatalf("setting %s accepted: %v", setting, err)
		}
	}
}
func TestPgBackRestEnvironmentAndIncludedRemoteConfigAreRejected(t *testing.T) {
	t.Setenv("PGBACKREST_STANZA", "injected-stanza")
	target := localTarget(t, "demo")
	p := script(t, "printf '%s' \"${PGBACKREST_STANZA-unset}\"\n")
	res, e := (Adapter{Executable: p}).Info(context.Background(), target, config.Repository{Index: 1})
	if e != nil {
		t.Fatal(e)
	}
	if string(res.Stdout) != "unset" {
		t.Fatalf("PGBACKREST environment leaked to child: %q", res.Stdout)
	}
	if e = os.WriteFile(filepath.Join(target.ConfigIncludePath, "remote.conf"), []byte("[demo]\npg1-host=remote.example\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = (Adapter{Executable: p}).Info(context.Background(), target, config.Repository{Index: 1}); e == nil {
		t.Fatal("remote host setting in included config accepted")
	}
}
