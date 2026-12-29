//go:build !windows && !linux

package main

import "os/exec"

// macOS 等没有 Pdeathsig，靠 Stop 和引擎侧的父进程监视。
func setYingceParentDeathSignal(_ *exec.Cmd) {}
