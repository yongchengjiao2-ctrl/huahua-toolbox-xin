//go:build !windows

package main

import "os/exec"

func configureYingceSidecarProcess(_ *exec.Cmd) {}
