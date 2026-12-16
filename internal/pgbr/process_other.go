//go:build !linux && !darwin && !freebsd

package pgbr

import (
	"os"
	"syscall"
)

func processGroupAttributes() *syscall.SysProcAttr { return nil }
func terminateProcessGroup(p *os.Process) error {
	if p == nil {
		return os.ErrProcessDone
	}
	return p.Kill()
}
