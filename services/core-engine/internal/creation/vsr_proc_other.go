//go:build !windows

package creation

import "os/exec"

func applyVSRHiddenAttrs(cmd *exec.Cmd) {}
