package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeWorker replaces the Windows downloader with a script that answers one line per request.
func fakeWorker(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	exe := filepath.Join(t.TempDir(), "worker.sh")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nwhile read -r line; do\n"+script+"\ndone\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := workerExecutable
	workerExecutable = func() string { return exe }
	t.Cleanup(func() {
		workerExecutable = old
		if cmd := downloaderWorker.cmd; cmd != nil {
			downloaderWorker.input.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			downloaderWorker = videoWorker{}
		}
	})
}

const dramaLink = "https://www.tiktok.com/shortdrama/episode/7400000000000000001/1"

func saveTestLogin(t *testing.T, value string, expires float64) {
	t.Helper()
	if _, err := writeNetscapeCookies("tiktok", []videoCookie{{Name: "sessionid", Value: value, Domain: ".tiktok.com", Expires: expires}}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerFailuresAreActionable(t *testing.T) {
	for _, c := range []struct{ reply, code, text string }{
		{`{"code":"login_required","error":"x"}`, failLoginRequired, "登录"},
		{`{"code":"login_expired","error":"x"}`, failLoginExpired, "重新登录"},
		{`{"code":"login_apply","error":"x"}`, failLoginApply, "重试"},
		{`{"code":"region","error":"x"}`, failRegion, "代理设置"},
		{`{"code":"locked","error":"x"}`, failLocked, "解锁"},
		{`{"code":"unavailable","error":"x"}`, failUnavailable, "看不了"},
		{`{"code":"timeout","error":"x"}`, failTimeout, "超时"},
		{`{"error":"内置浏览器未登录美区 TikTok，请先在右侧美区面板登录账号，或切换为「常用浏览器直下」。"}`, failLoginRequired, "登录"},
		{`{"error":"boom secret-session end"}`, "", "boom *** end"},
	} {
		t.Run(c.code, func(t *testing.T) {
			accountsAPI(t)
			saveTestLogin(t, "secret-session", 0)
			fakeWorker(t, "echo '"+c.reply+"'")
			_, err := runVideoWorker(context.Background(), dramaLink, 1, t.TempDir(), false)
			if err == nil || videoFailCode(err) != c.code || !strings.Contains(err.Error(), c.text) {
				t.Fatalf("got %q %v", videoFailCode(err), err)
			}
			for _, banned := range []string{"面板", "常用浏览器直下", "secret-session"} {
				if strings.Contains(err.Error(), banned) {
					t.Fatalf("message contains %q: %v", banned, err)
				}
			}
		})
	}
}

// 平台不再接受的登录：页面随即显示过期；重新登录后恢复。
func TestRejectedLoginShowsExpired(t *testing.T) {
	accountsAPI(t)
	saveTestLogin(t, "dead-session", 0)
	fakeWorker(t, `echo '{"code":"login_expired"}'`)
	if videoLoginState("tiktok") != loginValid {
		t.Fatal("fixture")
	}
	_, _ = runVideoWorker(context.Background(), dramaLink, 1, t.TempDir(), false)
	if s := videoLoginState("tiktok"); s != loginExpired {
		t.Fatalf("state %s", s)
	}
	saveTestLogin(t, "new-session", 0)
	if s := videoLoginState("tiktok"); s != loginValid {
		t.Fatalf("state after login %s", s)
	}
	rejectLogin("tiktok", "dead-session") // 旧请求晚到，不影响新登录
	if s := videoLoginState("tiktok"); s != loginValid {
		t.Fatalf("late reply changed state to %s", s)
	}
}

func TestExpiredRecordAsksToLoginAgain(t *testing.T) {
	accountsAPI(t)
	saveTestLogin(t, "old", 1500000000)
	fakeWorker(t, `case "$line" in *sessionid*) echo '{"error":"expired cookie was sent"}';; *) echo '{"code":"login_required"}';; esac`)
	_, err := runVideoWorker(context.Background(), dramaLink, 1, t.TempDir(), false)
	if videoFailCode(err) != failLoginExpired {
		t.Fatalf("%v", err)
	}
	if err := needLoginErr("tiktok"); !strings.Contains(err.Error(), "过期") || videoFailCode(err) != failLoginExpired {
		t.Fatalf("scan: %v", err)
	}
}

func TestWorkerTimeoutMessage(t *testing.T) {
	accountsAPI(t)
	fakeWorker(t, "exec sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := runVideoWorker(ctx, dramaLink, 1, t.TempDir(), false)
	if videoFailCode(err) != failTimeout {
		t.Fatalf("%v", err)
	}
}
