//go:build unix

package greenci

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// isolateProcess puts the engine in its own process group and makes cancellation
// kill the whole group. Without this, killing a shell wrapper leaves the real
// parser (e.g. `sh -c "sleep 5"`) running and holding the output pipes open.
func isolateProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		// Negative pid targets the process group created above.
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		return nil
	}
	// Do not block forever on pipes held by a process that ignored the signal.
	cmd.WaitDelay = 2 * time.Second
}
