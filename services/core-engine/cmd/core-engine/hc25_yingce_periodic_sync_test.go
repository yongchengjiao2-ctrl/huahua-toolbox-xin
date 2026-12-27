package main

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// HC-25：打开画布时几十个接口并发到达，距上次同步超过 20 秒也只能触发一次定期同步；失败后仍会再试。
func TestPeriodicSyncIsSingleFlight(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusInternalServerError)
	release := make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	}))
	defer engine.Close()
	target, _ := url.Parse(engine.URL)
	mgr := &yingceSidecarManager{
		mode: "local", cmd: &exec.Cmd{}, exited: make(chan struct{}),
		targetURL: target, proxy: httputil.NewSingleHostReverseProxy(target),
		lastSyncAt: time.Now().Add(-time.Minute),
	}
	burst := func() {
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := mgr.ensureRunning(nil); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("等待超时：%s", what)
			}
		}
	}
	idle := func() bool {
		mgr.mu.Lock()
		defer mgr.mu.Unlock()
		return !mgr.autoSyncing
	}

	burst()
	waitFor("第一次同步到达引擎", func() bool { return calls.Load() >= 1 })
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 1 {
		t.Fatalf("50 个并发请求触发了 %d 次同步，应为 1 次", n)
	}
	close(release)
	waitFor("第一次同步结束", idle)

	// 第一次返回 500：下一批请求要再试一次，成功后 20 秒内不再同步
	status.Store(http.StatusOK)
	burst()
	waitFor("失败后重试", func() bool { return calls.Load() >= 2 })
	waitFor("重试结束", idle)
	done := calls.Load()
	burst()
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != done {
		t.Fatalf("刚同步成功又触发了同步：%d → %d", done, n)
	}
}
