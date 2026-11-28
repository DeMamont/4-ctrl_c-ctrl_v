//go:build !unix

package greenci

import (
	"os/exec"
	"time"
)

func isolateProcess(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
