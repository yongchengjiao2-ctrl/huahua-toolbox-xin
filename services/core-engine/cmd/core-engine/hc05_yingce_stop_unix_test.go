//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func hc05StartFakeEngine(t *testing.T, script string) (*yingceSidecarManager, *exec.Cmd, chan struct{}) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	configureYingceSidecarProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start sh: %v", err)
	}
	attachYingceSidecarProcess(cmd)
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	mgr := &yingceSidecarManager{mode: "local", cmd: cmd, exited: exited}
	return mgr, cmd, exited
}

func hc05Alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// core-engine 退出时 Stop：引擎收到 SIGTERM 正常退出；之后不再拉起。
func TestHC05StopTerminatesEngine(t *testing.T) {
	mgr, cmd, exited := hc05StartFakeEngine(t, "trap 'exit 0' TERM; while :; do sleep 0.1; done")
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	mgr.Stop(3 * time.Second)
	select {
	case <-exited:
	default:
		t.Fatal("engine still running after Stop")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("graceful stop took %v", took)
	}
	if hc05Alive(cmd.Process.Pid) {
		t.Fatal("pid still alive")
	}
	if _, err := mgr.ensureRunning(nil); err == nil {
		t.Fatal("ensureRunning should refuse after Stop")
	}
}

// 引擎不理 SIGTERM：grace 到期后强制结束。
func TestHC05StopKillsStuckEngine(t *testing.T) {
	mgr, cmd, exited := hc05StartFakeEngine(t, "trap '' TERM; while :; do sleep 0.1; done")
	time.Sleep(100 * time.Millisecond)
	mgr.Stop(300 * time.Millisecond)
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("stuck engine not killed")
	}
	if hc05Alive(cmd.Process.Pid) {
		t.Fatal("pid still alive")
	}
}

// 没拉起过引擎时 Stop 不出错；重复 Stop 也不出错。
func TestHC05StopWithoutEngine(t *testing.T) {
	mgr := &yingceSidecarManager{mode: "local"}
	mgr.Stop(time.Second)
	mgr.Stop(time.Second)
	var nilMgr *yingceSidecarManager
	nilMgr.Stop(time.Second)
}
