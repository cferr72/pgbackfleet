package pgbr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pgbackfleet/internal/config"
)

// SSHAdapter invokes the system OpenSSH client for one explicit host and only
// constructs the two read-only pgBackRest commands. OpenSSH still uses a
// remote shell, so each remote token is POSIX single-quoted before joining.
type SSHAdapter struct {
	Binary      string
	Timeout     time.Duration
	OutputLimit int64
}

func (a SSHAdapter) Info(ctx context.Context, host config.Host, target config.Target, repo config.Repository) (Result, error) {
	return a.run(ctx, host, target, repo, infoCommand())
}

// ListArchive returns the names of all files in the WAL archive of the stanza.
func (a SSHAdapter) ListArchive(ctx context.Context, host config.Host, target config.Target, repo config.Repository) (Result, error) {
	command, err := archiveListCommand(target)
	if err != nil {
		return Result{}, err
	}
	return a.run(ctx, host, target, repo, command)
}

func (a SSHAdapter) run(ctx context.Context, host config.Host, target config.Target, repo config.Repository, command []string) (Result, error) {
	if host.Transport != "ssh" || !config.ValidID(host.ID) || !safeSSHAddress(host.Address) || !safeSSHUser(host.User) {
		return Result{}, RefusedError("explicit SSH execution host is required")
	}
	if !safeRemoteToken(host.Address) || !safeRemoteToken(host.User) || target.ID == "" || target.Stanza == "" || !config.ValidID(target.Stanza) || target.ConfigPath == "" || strings.ContainsAny(target.ConfigPath, "\x00\r\n") || repo.Index < 1 {
		return Result{}, RefusedError("explicit target, stanza, config path, and positive repository index are required")
	}
	exe := target.Executable
	if exe == "" {
		exe = "pgbackrest"
	}
	if exe != "pgbackrest" {
		return Result{}, RefusedError("remote executable must be pgbackrest")
	}
	args := []string{"--config=" + target.ConfigPath}
	include := target.ConfigIncludePath
	if include == "" {
		include = filepath.Join(filepath.Dir(target.ConfigPath), "conf.d")
	}
	if strings.ContainsAny(include, "\x00\r\n") {
		return Result{}, RefusedError("invalid remote config include path")
	}
	args = append(args, "--config-include-path="+include, "--stanza="+target.Stanza, fmt.Sprintf("--repo=%d", repo.Index), "--log-level-file=off", "--log-level-console=off")
	args = append(args, command...)
	remote := "exec " + shellQuote(exe)
	for _, arg := range args {
		remote += " " + shellQuote(arg)
	}
	sshArgs := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "RequestTTY=no", "-o", "PermitLocalCommand=no", "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ControlPersist=no", "-o", "ConnectTimeout=10"}
	if host.KnownHostsFile != "" {
		if strings.ContainsAny(host.KnownHostsFile, "\x00\r\n") {
			return Result{}, RefusedError("invalid known-hosts path")
		}
		sshArgs = append(sshArgs, "-o", "UserKnownHostsFile="+host.KnownHostsFile, "-o", "GlobalKnownHostsFile=/dev/null")
	}
	if host.Port > 0 {
		sshArgs = append(sshArgs, "-p", fmt.Sprint(host.Port))
	}
	sshArgs = append(sshArgs, "--", host.User+"@"+host.Address, remote)
	binary := a.Binary
	if binary == "" {
		binary = "ssh"
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	limit := a.OutputLimit
	if limit <= 0 {
		limit = DefaultOutputLimit
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, sshArgs...)
	cmd.WaitDelay = 250 * time.Millisecond
	out, errout := newCappedBuffer(limit), newCappedBuffer(limit)
	cmd.Stdout, cmd.Stderr = out, errout
	start := time.Now()
	err := cmd.Run()
	dur := time.Since(start)
	code := 0
	if err != nil {
		code = 1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}
	rawOut, rawErr := out.Bytes(), errout.Bytes()
	redactedErr := []byte(nil)
	if len(rawErr) > 0 {
		redactedErr = []byte("[stderr redacted]")
	}
	outHash, errHash := sha256.Sum256(rawOut), sha256.Sum256(rawErr)
	result := Result{Stdout: rawOut, Stderr: redactedErr, ExitCode: code, Duration: dur, StdoutSHA256: hex.EncodeToString(outHash[:]), StderrSHA256: hex.EncodeToString(errHash[:])}
	if out.Overflow || errout.Overflow {
		return result, &CommandError{Command: command[0], ExitCode: code, OutputLimitExceeded: true, Cause: ErrOutputLimit}
	}
	if err != nil {
		return result, &CommandError{Command: command[0], ExitCode: code, TimedOut: errors.Is(err, context.DeadlineExceeded), Reason: sshFailure(code, rawErr), Cause: err}
	}
	return result, nil
}

// sshFailure names the cause of a failure before pgBackRest started, or returns
// an empty text when it is not known. The result never contains text from
// stderr, which can hold addresses, users and remote messages. The cause is a
// hint for the operator: a remote command can also end with these statuses.
func sshFailure(code int, stderr []byte) string {
	switch code {
	case 127: // the status of a POSIX shell that does not find the command
		return "pgBackRest was not found on the host"
	case 255: // the status of ssh for its own errors
	default:
		return ""
	}
	// The cause is the last message, after banners and details.
	lines := strings.Split(string(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(line, "ssh: connect to host "):
			return "SSH connection failed: the host could not be reached"
		case strings.HasPrefix(line, "ssh: Could not resolve hostname "):
			return "SSH connection failed: the host name could not be resolved"
		case line == "Host key verification failed.":
			return "SSH connection failed: the host key is unknown or has changed"
		case strings.Contains(line, ": Permission denied ("), strings.HasSuffix(line, "Too many authentication failures"):
			return "SSH connection failed: authentication was refused"
		case strings.HasPrefix(line, "Connection closed by "), strings.HasPrefix(line, "Connection reset by "):
			return "SSH connection failed: the connection was closed"
		}
	}
	return ""
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func safeRemoteToken(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\x00\r\n \t")
}

func safeSSHUser(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			return false
		}
	}
	return true
}

func safeSSHAddress(s string) bool {
	if s == "" || strings.ContainsAny(s, "\x00\r\n \t@%") || strings.HasPrefix(s, "-") {
		return false
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return net.ParseIP(strings.Trim(s, "[]")) != nil
	}
	if net.ParseIP(s) != nil {
		return true
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(".-", r)) {
			return false
		}
	}
	return true
}

var _ io.Writer = (*cappedBuffer)(nil)
