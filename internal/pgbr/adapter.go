package pgbr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pgbackfleet/internal/config"
	"regexp"
	"strings"
	"sync"
	"time"
)

const DefaultTimeout = 30 * time.Second
const DefaultOutputLimit int64 = 16 << 20

var ErrOutputLimit = errors.New("pgBackRest output exceeds configured limit")

type Result struct {
	Stdout       []byte
	Stderr       []byte
	ExitCode     int
	Duration     time.Duration
	StdoutSHA256 string
	StderrSHA256 string
}
type Adapter struct {
	Executable  string
	Timeout     time.Duration
	OutputLimit int64
}

// RefusedError says why a command was not started. Its text is shown in reports,
// so it is always a constant, without paths or values from a configuration.
type RefusedError string

func (e RefusedError) Error() string { return string(e) }

type CommandError struct {
	Command             string
	ExitCode            int
	TimedOut            bool
	OutputLimitExceeded bool
	// Reason is a constant text for a failure before pgBackRest started. Like
	// every text of this error it is shown in reports.
	Reason string
	Cause  error
}

func (e *CommandError) Error() string {
	switch {
	case e.TimedOut:
		return "pgBackRest " + e.command() + " command timed out"
	case e.OutputLimitExceeded:
		return "pgBackRest " + e.command() + " output exceeded the configured limit"
	case e.Reason != "":
		return e.Reason
	default:
		return fmt.Sprintf("pgBackRest %s exited with status %d", e.command(), e.ExitCode)
	}
}
func (e *CommandError) command() string {
	if e.Command == "" {
		return "info"
	}
	return e.Command
}
func (e *CommandError) Unwrap() error { return e.Cause }

var remoteHostKey = regexp.MustCompile(`^(pg[0-9]+|repo[0-9]+|pg|repo)-host$`)

func validateLocalConfig(configPath, includePath string) error {
	for i, path := range []string{configPath, includePath} {
		info, err := os.Lstat(path)
		if err != nil && i == 0 {
			return RefusedError("the pgBackRest config file is unavailable")
		}
		if err != nil {
			return RefusedError("the pgBackRest config include directory is unavailable; without config_include_path it is conf.d beside the config file")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return RefusedError("symlinked pgBackRest config paths are not supported for live collection")
		}
	}
	info, err := os.Stat(includePath)
	if err != nil || !info.IsDir() {
		return RefusedError("pgBackRest config include path must be a readable local directory")
	}
	files := []string{configPath}
	entries, err := os.ReadDir(includePath)
	if err != nil {
		return RefusedError("pgBackRest config include path is not readable")
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".conf" {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return RefusedError("non-regular pgBackRest include is not supported")
		}
		files = append(files, filepath.Join(includePath, entry.Name()))
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return RefusedError("pgBackRest config could not be inspected")
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			key, _, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			if remoteHostKey.MatchString(key) || strings.HasSuffix(key, "-cmd") {
				return RefusedError("remote-host and helper-command pgBackRest settings are not permitted for live collection")
			}
		}
	}
	return nil
}

func filteredEnvironment(env []string) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		if !strings.HasPrefix(item, "PGBACKREST_") {
			out = append(out, item)
		}
	}
	return out
}

// infoCommand and archiveListCommand build the only two pgBackRest commands that
// the adapters run. Both read from the repository and change nothing in it.
func infoCommand() []string { return []string{"info", "--output=json"} }

func archiveListCommand(t config.Target) ([]string, error) {
	if !config.ValidID(t.Stanza) || t.Stanza == "." || t.Stanza == ".." {
		return nil, RefusedError("the stanza name cannot be used in an archive path")
	}
	return []string{"repo-ls", "archive/" + t.Stanza, "--recurse", "--output=json"}, nil
}

func (a Adapter) Info(ctx context.Context, t config.Target, r config.Repository) (Result, error) {
	return a.run(ctx, t, r, infoCommand())
}

// ListArchive returns the names of all files in the WAL archive of the stanza.
func (a Adapter) ListArchive(ctx context.Context, t config.Target, r config.Repository) (Result, error) {
	command, err := archiveListCommand(t)
	if err != nil {
		return Result{}, err
	}
	return a.run(ctx, t, r, command)
}

func (a Adapter) run(ctx context.Context, t config.Target, r config.Repository, command []string) (Result, error) {
	if t.ID == "" || t.Stanza == "" || t.ConfigPath == "" || r.Index < 1 {
		return Result{}, RefusedError("explicit target, stanza, config path, and positive repository index are required")
	}
	includePath := t.ConfigIncludePath
	if strings.Contains(includePath, string(os.PathListSeparator)) {
		return Result{}, RefusedError("multiple pgBackRest include paths are not supported for live collection")
	}
	if includePath == "" {
		includePath = filepath.Join(filepath.Dir(t.ConfigPath), "conf.d")
	}
	if err := validateLocalConfig(t.ConfigPath, includePath); err != nil {
		return Result{}, err
	}
	exe := a.Executable
	if exe == "" {
		exe = t.Executable
	}
	if exe == "" {
		exe = "pgbackrest"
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
	args := []string{"--config=" + t.ConfigPath, "--config-include-path=" + includePath, "--stanza=" + t.Stanza, fmt.Sprintf("--repo=%d", r.Index), "--log-level-file=off", "--log-level-console=off"}
	args = append(args, command...)
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = processGroupAttributes()
	cmd.Cancel = func() error { return terminateProcessGroup(cmd.Process) }
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Env = filteredEnvironment(os.Environ())
	out := newCappedBuffer(limit)
	errout := newCappedBuffer(limit)
	cmd.Stdout = out
	cmd.Stderr = errout
	start := time.Now()
	e := cmd.Run()
	dur := time.Since(start)
	rc := 0
	if e != nil {
		rc = 1
		var x *exec.ExitError
		if errors.As(e, &x) {
			rc = x.ExitCode()
		}
		if ctx.Err() != nil {
			e = ctx.Err()
		}
	}
	o := out.Bytes()
	rawErr := errout.Bytes()
	er := []byte(nil)
	if len(rawErr) > 0 {
		er = []byte("[stderr redacted]")
	}
	oh := sha256.Sum256(o)
	eh := sha256.Sum256(rawErr)
	res := Result{Stdout: o, Stderr: er, ExitCode: rc, Duration: dur, StdoutSHA256: hex.EncodeToString(oh[:]), StderrSHA256: hex.EncodeToString(eh[:])}
	if out.Overflow || errout.Overflow {
		return res, &CommandError{Command: command[0], ExitCode: rc, OutputLimitExceeded: true, Cause: ErrOutputLimit}
	}
	if e != nil {
		return res, &CommandError{Command: command[0], ExitCode: rc, TimedOut: errors.Is(e, context.DeadlineExceeded), Cause: e}
	}
	return res, nil
}

type cappedBuffer struct {
	mu       sync.Mutex
	max      int64
	b        []byte
	Overflow bool
}

func newCappedBuffer(n int64) *cappedBuffer { return &cappedBuffer{max: n} }
func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remain := b.max - int64(len(b.b))
	if remain > 0 {
		if int64(len(p)) > remain {
			b.b = append(b.b, p[:remain]...)
		} else {
			b.b = append(b.b, p...)
		}
	}
	if int64(len(p)) > remain {
		b.Overflow = true
	}
	return len(p), nil
}
func (b *cappedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.b...)
}

var _ io.Writer = (*cappedBuffer)(nil)
