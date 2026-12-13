//go:build !windows

package cut

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
