package pgbr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/config"
)

func TestSSHInfoUsesStrictReadOnlyAllowlistedRemoteCommand(t *testing.T) {
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	ssh := filepath.Join(bin, "ssh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsFile + "\"\nprintf '%s' '{\"ok\":true}'\n"
	if err := os.WriteFile(ssh, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	host := config.Host{ID: "exec-a", Address: "backup-a.example.invalid", User: "collector", Port: 2222, Transport: "ssh"}
	target := config.Target{ID: "target-a", Stanza: "stanza-a", ConfigPath: "/etc/pgbackrest/a.conf", Executable: "pgbackrest"}
	repo := config.Repository{ID: "repo-a", Index: 2}
	result, err := (SSHAdapter{Timeout: 2 * time.Second}).Info(context.Background(), host, target, repo)
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Stdout) != `{"ok":true}` {
		t.Fatalf("unexpected output %q", result.Stdout)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"StrictHostKeyChecking=yes", "BatchMode=yes", "ForwardAgent=no", "ControlMaster=no", "ControlPath=none", "ControlPersist=no", "backup-a.example.invalid", "collector@backup-a.example.invalid", "pgbackrest", "info", "--output=json", "--repo=2"} {
		if !strings.Contains(args, want) {
			t.Errorf("SSH args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "backup ") || strings.Contains(args, "restore") || strings.Contains(args, "stanza-create") {
		t.Fatalf("mutating command exposed: %s", args)
	}
}

func TestSSHRejectsHostAndUserParserMetacharacters(t *testing.T) {
	target := config.Target{ID: "target-a", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf"}
	for _, host := range []config.Host{
		{ID: "exec-a", Address: "user@host.invalid", User: "collector", Transport: "ssh"},
		{ID: "exec-a", Address: "host.invalid", User: "collector;touch", Transport: "ssh"},
		{ID: "exec-a", Address: "-oProxyCommand=evil", User: "collector", Transport: "ssh"},
	} {
		if _, err := (SSHAdapter{}).Info(context.Background(), host, target, config.Repository{Index: 1}); err == nil {
			t.Fatalf("unsafe SSH host/user accepted: %+v", host)
		}
	}
}

func TestSSHInfoQuotesRemoteArgumentsAndRejectsNonPgbackrestExecutable(t *testing.T) {
	got := shellQuote("/etc/pgbackrest/a';touch /tmp/pwn.conf")
	if got != `'/etc/pgbackrest/a'\'';touch /tmp/pwn.conf'` {
		t.Fatalf("shellQuote=%q", got)
	}
	host := config.Host{ID: "exec-a", Address: "host.invalid", User: "collector", Transport: "ssh"}
	target := config.Target{ID: "target-a", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf", Executable: "/tmp/evil"}
	if _, err := (SSHAdapter{}).Info(context.Background(), host, target, config.Repository{Index: 1}); err == nil {
		t.Fatal("non-pgBackRest executable accepted")
	}
}

func TestSSHInfoEnforcesTimeoutAndOutputLimit(t *testing.T) {
	bin := t.TempDir()
	ssh := filepath.Join(bin, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\ncase \"$SSH_MODE\" in slow) sleep 5 ;; large) printf '12345678901234567890' ;; esac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_MODE", "slow")
	host := config.Host{ID: "exec-a", Address: "host.invalid", User: "collector", Transport: "ssh"}
	target := config.Target{ID: "target-a", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf"}
	_, err := (SSHAdapter{Binary: ssh, Timeout: 40 * time.Millisecond}).Info(context.Background(), host, target, config.Repository{Index: 1})
	var commandErr *CommandError
	if !errors.As(err, &commandErr) || !commandErr.TimedOut {
		t.Fatalf("expected bounded timeout, got result error %v", err)
	}
	t.Setenv("SSH_MODE", "large")
	_, err = (SSHAdapter{Binary: ssh, Timeout: time.Second, OutputLimit: 8}).Info(context.Background(), host, target, config.Repository{Index: 1})
	if !errors.As(err, &commandErr) || !commandErr.OutputLimitExceeded {
		t.Fatalf("expected output cap error, got %v", err)
	}
}

// The messages are those of OpenSSH 10.2. A report must name the cause without
// repeating them, because they contain addresses, users and remote text.
func TestSSHFailuresNameTheCauseWithoutRepeatingStderr(t *testing.T) {
	const unclassified = "pgBackRest info exited with status 255"
	for _, test := range []struct {
		name, stderr string
		code         int
		want         string
	}{
		{"refused", "ssh: connect to host 10.9.8.7 port 2299: Connection refused", 255, "SSH connection failed: the host could not be reached"},
		{"name", "ssh: Could not resolve hostname secret.invalid: Name or service not known", 255, "SSH connection failed: the host name could not be resolved"},
		{"authentication", "secret@10.9.8.7: Permission denied (publickey).", 255, "SSH connection failed: authentication was refused"},
		{"unknown host key", "No ED25519 host key is known for [10.9.8.7]:2230 and you have requested strict checking.\r\nHost key verification failed.", 255, "SSH connection failed: the host key is unknown or has changed"},
		{"banner before the cause", "Welcome to secret\nsecret@10.9.8.7: Permission denied (publickey,password).", 255, "SSH connection failed: authentication was refused"},
		{"closed", "Connection closed by 10.9.8.7 port 22", 255, "SSH connection failed: the connection was closed"},
		{"unknown text", "secret remote text", 255, unclassified},
		{"no text", "", 255, unclassified},
		{"pgBackRest status wins over the text", "secret@10.9.8.7: Permission denied (publickey).", 32, "pgBackRest info exited with status 32"},
		{"not installed", "sh: 1: exec: pgbackrest: not found", 127, "pgBackRest was not found on the host"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			ssh, message := filepath.Join(dir, "ssh"), filepath.Join(dir, "message")
			if err := os.WriteFile(message, []byte(test.stderr+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf("#!/bin/sh\ncat '%s' >&2\nexit %d\n", message, test.code)
			if err := os.WriteFile(ssh, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			host := config.Host{ID: "exec-a", Address: "host.invalid", User: "collector", Transport: "ssh"}
			target := config.Target{ID: "target-a", Stanza: "main", ConfigPath: "/etc/pgbackrest.conf"}
			result, err := (SSHAdapter{Binary: ssh, Timeout: 5 * time.Second}).Info(context.Background(), host, target, config.Repository{Index: 1})
			var failure *CommandError
			if !errors.As(err, &failure) || failure.ExitCode != test.code {
				t.Fatalf("error=%v, want a command error with status %d", err, test.code)
			}
			if err.Error() != test.want {
				t.Fatalf("message=%q, want %q", err, test.want)
			}
			if strings.Contains(err.Error()+string(result.Stderr), "secret") || strings.Contains(err.Error(), "10.9.8.7") {
				t.Fatalf("stderr leaked: %q %q", err, result.Stderr)
			}
		})
	}
}
