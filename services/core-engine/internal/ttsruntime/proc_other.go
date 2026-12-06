//go:build !windows

package ttsruntime

import (
	"os"
	"os/exec"
	"syscall"
)

func applyHiddenProcessAttrs(cmd *exec.Cmd) {}

func applyDetachedBackgroundAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func findListeningPIDOnPort(port int) int {
	return 0
}

func terminateProcessTree(pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

func openFolderInOS(path string) error {
	cmd := exec.Command("xdg-open", path)
	return cmd.Start()
}
