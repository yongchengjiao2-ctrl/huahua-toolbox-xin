package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
)

// HC-17b：短剧日采的后台任务要随实例退出，并且只写自己的数据目录。
// 以前用不会取消的 context 和全局文件路径，实例关掉 90 秒后仍会往（别的实例的）数据目录写文件。
func TestHC17bDramaDailyCollectorStopsAndKeepsToItsOwnDir(t *testing.T) {
	oldDelay, oldClock := dramaDailyStartupDelay, dramaDailyClock
	dramaDailyStartupDelay = 50 * time.Millisecond
	noon := time.Date(2026, 12, 12, 12, 0, 0, 0, dramaDailyLocation())
	dramaDailyClock = func() time.Time { return noon }
	defer func() { dramaDailyStartupDelay, dramaDailyClock = oldDelay, oldClock }()

	dramaDailyMu.Lock()
	oldStat := dramaDailyStat
	dramaDailyStat = dramaDailyState{}
	dramaDailyMu.Unlock()
	defer func() {
		dramaDailyMu.Lock()
		dramaDailyStat = oldStat
		dramaDailyMu.Unlock()
	}()

	newSvc := func() *studio.Service {
		svc, err := studio.NewService(studio.Config{DataDir: t.TempDir(), Mode: "local"})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	exists := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "drama-daily-collect.json"))
		return err == nil
	}

	stopped, running := t.TempDir(), t.TempDir()
	stopA := startDramaDailyCollector(context.Background(), stopped, newSvc())
	stopB := startDramaDailyCollector(context.Background(), running, newSvc())
	stopA() // 还没到补采时间就关掉
	deadline := time.Now().Add(5 * time.Second)
	for !exists(running) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	stopB()
	if !exists(running) {
		t.Fatal("没关掉的实例应当补采并写自己的状态文件")
	}
	if exists(stopped) {
		t.Fatal("已关掉的实例不应再写数据目录")
	}
}
