package cut

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 引擎被强行结束时，正被暂停的后台进程也要跟着没。子进程扮引擎：开一个后台进程、暂停它，然后被直接结束。
func TestKilledEngineLeavesNothing(t *testing.T) {
	if os.Getenv("CUT_FAKE_ENGINE") == "1" {
		cmd := exec.Command("ping", "-n", "60", "127.0.0.1")
		hideWindow(cmd)
		if err := startQuiet(cmd); err != nil {
			t.Fatal(err)
		}
		if err := holdProcess(cmd.Process, true); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(os.Getenv("CUT_FAKE_PID"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
		time.Sleep(time.Minute)
		return
	}
	note := t.TempDir() + `\pid`
	engine := exec.Command(os.Args[0], "-test.run=^TestKilledEngineLeavesNothing$")
	engine.Env = append(os.Environ(), "CUT_FAKE_ENGINE=1", "CUT_FAKE_PID="+note)
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	var pid string
	for end := time.Now().Add(20 * time.Second); pid == "" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(note)
		pid = string(b)
	}
	_ = engine.Process.Kill()
	_ = engine.Wait()
	if pid == "" {
		t.Fatal("后台进程没有启动")
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		out, _ := exec.Command("tasklist", "/FI", "PID eq "+pid, "/NH").Output()
		if !strings.Contains(string(out), pid) {
			return
		}
		if time.Now().After(end) {
			t.Fatal("引擎没了，后台进程还在")
		}
	}
}
