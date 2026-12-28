//go:build !windows

package cut

import "os/exec"

func hideWindow(cmd *exec.Cmd)   {}
func quietProcess(cmd *exec.Cmd) {}
