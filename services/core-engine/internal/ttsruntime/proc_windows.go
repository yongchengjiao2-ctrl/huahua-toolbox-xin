//go:build windows

package ttsruntime

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

func applyHiddenProcessAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

func applyDetachedBackgroundAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNewProcessGroup | createNoWindow,
	}
}

// findListeningPIDOnPort queries netstat -ano -p tcp to locate the PID listening on 127.0.0.1:<port> or 0.0.0.0:<port>.
func findListeningPIDOnPort(port int) int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "netstat.exe", "-ano", "-p", "tcp")
	applyHiddenProcessAttrs(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return 0
	}
	needle := fmt.Sprintf(":%d", port)
	selfPID := os.Getpid()
	for _, raw := range strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if !strings.Contains(strings.ToUpper(line), "LISTENING") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		localAddr := fields[1]
		if !strings.HasSuffix(localAddr, needle) {
			continue
		}
		pid, err := strconv.Atoi(fields[len(fields)-1])
		if err == nil && pid > 0 && pid != selfPID {
			return pid
		}
	}
	return 0
}

// terminateProcessTree kills a process and its child tree cleanly on Windows.
func terminateProcessTree(pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill.exe", "/PID", strconv.Itoa(pid), "/T", "/F")
	applyHiddenProcessAttrs(cmd)
	_ = cmd.Run()
	return nil
}

func openFolderInOS(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}
