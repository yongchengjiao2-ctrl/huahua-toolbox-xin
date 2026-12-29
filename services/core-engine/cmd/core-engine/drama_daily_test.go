package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
)

func TestDramaDailySchedule(t *testing.T) {
	loc := dramaDailyLocation()
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := nextDramaDailyRun(at("2026-12-12 05:59"), loc); !got.Equal(at("2026-12-12 06:00")) {
		t.Fatalf("before 6: %v", got)
	}
	if got := nextDramaDailyRun(at("2026-12-12 06:00"), loc); !got.Equal(at("2026-12-13 06:00")) {
		t.Fatalf("at 6: %v", got)
	}
	if dramaDailyDue(at("2026-12-12 05:30"), loc, "") {
		t.Fatal("not due before 6")
	}
	if !dramaDailyDue(at("2026-12-12 09:00"), loc, "2026-12-11") {
		t.Fatal("missed run should be due")
	}
	if dramaDailyDue(at("2026-12-12 09:00"), loc, "2026-12-12") {
		t.Fatal("already ran today")
	}
}

// 两个应用先后启动：各写各的目录；关闭以后不再写，被打断的采集不算今天采过。
func TestDramaDailyStops(t *testing.T) {
	loc := dramaDailyLocation()
	open := func() (string, *studio.Service) {
		dir := t.TempDir()
		svc, err := studio.NewService(studio.Config{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return dir, svc
	}
	one, first := open()
	two, second := open()
	stopOne, stopTwo := startDramaDailyCollector(t.Context(), one, first), startDramaDailyCollector(t.Context(), two, second)
	file := func(dir string) string { return filepath.Join(dir, "drama-daily-collect.json") }
	exists := func(dir string) bool { _, err := os.Stat(file(dir)); return err == nil }

	runDramaDailyCollect(t.Context(), first, loc, file(one))
	if !exists(one) || exists(two) {
		t.Fatal("写到了别的应用的目录")
	}
	if left, _ := filepath.Glob(file(one) + ".*"); len(left) != 0 {
		t.Fatal("临时文件没有换名", left)
	}
	dramaDailyMu.Lock()
	dramaDailyStat.LastRunDate = "昨天"
	dramaDailyMu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	runDramaDailyCollect(ctx, second, loc, file(two))
	dramaDailyMu.Lock()
	st := dramaDailyStat
	dramaDailyMu.Unlock()
	if exists(two) || st.Running || st.LastRunDate != "昨天" {
		t.Fatalf("被打断的采集记成了已完成 %+v", st)
	}
	begin := time.Now()
	stopOne()
	stopTwo()
	stopTwo() // 重复关闭也没关系
	if time.Since(begin) > time.Second {
		t.Fatal("关闭太慢")
	}
}
