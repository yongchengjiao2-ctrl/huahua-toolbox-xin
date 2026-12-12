//go:build windows

package creation

import (
	"os/exec"
	"syscall"
)

func applyVSRHiddenAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
