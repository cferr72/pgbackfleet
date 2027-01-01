package history

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const recoveryHolderEnv = "PGBACKFLEET_TEST_RECOVERY_SHM"

// TestHoldRecoveryLock is not a test. It is the other process of
// TestOpenWaitsForALongWALRecovery: it holds the locks that SQLite holds while
// it rebuilds the index of a large write-ahead log.
func TestHoldRecoveryLock(t *testing.T) {
	path := os.Getenv(recoveryHolderEnv)
	if path == "" {
		t.Skip("helper process")
	}
	shm, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer shm.Close()
	if err = shm.Truncate(32768); err != nil {
		t.Fatal(err)
	}
	// Bytes 120 to 122 are the write, checkpoint and recovery locks. Byte 128
	// shows that a process uses the index.
	for _, lock := range []syscall.Flock_t{
		{Type: syscall.F_WRLCK, Whence: io.SeekStart, Start: 120, Len: 3},
		{Type: syscall.F_RDLCK, Whence: io.SeekStart, Start: 128, Len: 1},
	} {
		if err = syscall.FcntlFlock(shm.Fd(), syscall.F_SETLK, &lock); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("locked")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestOpenWaitsForALongWALRecovery(t *testing.T) {
	openers := map[string]func(string) (*Store, error){"writer": Open, "reader": OpenReadOnly}
	for name, open := range openers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "history.db")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			helper := exec.Command(os.Args[0], "-test.run=^TestHoldRecoveryLock$")
			helper.Env = append(os.Environ(), recoveryHolderEnv+"="+path+"-shm")
			stdin, err := helper.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := helper.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = helper.Start(); err != nil {
				t.Fatal(err)
			}
			if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "locked\n" {
				t.Fatalf("helper=%q err=%v", line, err)
			}
			// Longer than the busy timeout of 5 s.
			release := time.AfterFunc(6500*time.Millisecond, func() { _ = stdin.Close() })
			defer func() {
				release.Stop()
				_ = stdin.Close()
				_ = helper.Wait()
			}()
			started := time.Now()
			s, err = open(path)
			if err != nil {
				t.Fatalf("open failed after %s: %v", time.Since(started), err)
			}
			defer s.Close()
			if check, err := s.IntegrityCheck(context.Background()); err != nil || len(check) != 1 || check[0] != "ok" {
				t.Fatalf("integrity=%v err=%v", check, err)
			}
			if elapsed := time.Since(started); elapsed < 6*time.Second {
				t.Fatalf("open did not wait for the recovery: %s", elapsed)
			}
		})
	}
}
