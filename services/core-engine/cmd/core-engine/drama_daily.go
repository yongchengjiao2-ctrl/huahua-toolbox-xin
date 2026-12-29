package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
)

// 剧集数据日报：每天早上 6 点（北京时间）统一采集一次全部在测剧集的红果热度与累计收藏。
// 引擎当时没在运行的话，下次启动时（6 点之后）立即补采当天的一次。

const dramaDailyHour = 6

type dramaDailyState struct {
	LastRunDate string            `json:"lastRunDate"`
	LastRunAt   string            `json:"lastRunAt"`
	ByOwner     map[string][2]int `json:"byOwner,omitempty"`
	Total       int               `json:"total"`
	Matched     int               `json:"matched"`
	Running     bool              `json:"running"`
	NextRunAt   string            `json:"nextRunAt"`
}

var (
	dramaDailyMu    sync.Mutex
	dramaDailyStat  dramaDailyState
	dramaDailyClock = time.Now
	// 启动后多久补采当天错过的一次
	dramaDailyStartupDelay = 90 * time.Second
)

func dramaDailyLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

// nextDramaDailyRun returns the next 06:00 strictly after now (in loc).
func nextDramaDailyRun(now time.Time, loc *time.Location) time.Time {
	n := now.In(loc)
	run := time.Date(n.Year(), n.Month(), n.Day(), dramaDailyHour, 0, 0, 0, loc)
	if !run.After(n) {
		run = run.AddDate(0, 0, 1)
	}
	return run
}

// dramaDailyDue reports whether today's 06:00 run has passed without having run yet.
func dramaDailyDue(now time.Time, loc *time.Location, lastRunDate string) bool {
	n := now.In(loc)
	today := n.Format("2006-01-02")
	return n.Hour() >= dramaDailyHour && lastRunDate != today
}

func saveDramaDailyStateLocked(file string) {
	b, _ := json.MarshalIndent(dramaDailyStat, "", "  ")
	if os.WriteFile(file+".tmp", b, 0o644) == nil {
		_ = os.Rename(file+".tmp", file)
	}
}

func runDramaDailyCollect(ctx context.Context, svc *studio.Service, loc *time.Location, file string) {
	dramaDailyMu.Lock()
	if dramaDailyStat.Running {
		dramaDailyMu.Unlock()
		return
	}
	dramaDailyStat.Running = true
	dramaDailyMu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	counts := map[string][2]int{}
	total, matched := 0, 0
	for _, id := range svc.DramaOwnerIDs() {
		if cctx.Err() != nil {
			break
		}
		res, n := svc.Reports(id).CollectAllRegisteredDramas(cctx)
		counts[id] = [2]int{len(res), n}
		total += len(res)
		matched += n
	}
	cancel()

	now := dramaDailyClock().In(loc)
	dramaDailyMu.Lock()
	dramaDailyStat.Running = false
	if ctx.Err() != nil {
		// 程序正在退出：这次没采完，不记成当天已采，也不再写数据目录
		dramaDailyMu.Unlock()
		return
	}
	dramaDailyStat.LastRunDate = now.Format("2006-01-02")
	dramaDailyStat.LastRunAt = now.Format(time.RFC3339)
	dramaDailyStat.ByOwner = counts
	dramaDailyStat.Total = total
	dramaDailyStat.Matched = matched
	dramaDailyStat.NextRunAt = nextDramaDailyRun(now, loc).Format(time.RFC3339)
	saveDramaDailyStateLocked(file)
	dramaDailyMu.Unlock()
	log.Printf("drama daily collect: %d/%d dramas updated", matched, total)
}

// startDramaDailyCollector 返回停止函数：取消后台采集并等它退出，之后不会再写数据目录。
// 状态文件路径跟着各自的采集任务走，不用全局变量，避免写进别的实例的数据目录。
func startDramaDailyCollector(ctx context.Context, dataDir string, svc *studio.Service) (stop func()) {
	if svc == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	file := filepath.Join(dataDir, "drama-daily-collect.json")
	loc := dramaDailyLocation()
	dramaDailyMu.Lock()
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &dramaDailyStat)
	}
	dramaDailyStat.Running = false
	dramaDailyStat.NextRunAt = nextDramaDailyRun(dramaDailyClock(), loc).Format(time.RFC3339)
	last := dramaDailyStat.LastRunDate
	dramaDailyMu.Unlock()

	go func() {
		defer close(done)
		// 启动后稍等网络就绪，再补采当天错过的一次
		select {
		case <-ctx.Done():
			return
		case <-time.After(dramaDailyStartupDelay):
		}
		if dramaDailyDue(dramaDailyClock(), loc, last) {
			runDramaDailyCollect(ctx, svc, loc, file)
		}
		for {
			wait := time.Until(nextDramaDailyRun(dramaDailyClock(), loc))
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
				runDramaDailyCollect(ctx, svc, loc, file)
			}
		}
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second): // 个别网络请求不理会取消时，不拖住退出
		}
	}
}

func registerDramaDailyRoutes(mux *http.ServeMux, mode string) {
	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/daily-status", func(w http.ResponseWriter, r *http.Request) {
		dramaDailyMu.Lock()
		st := dramaDailyStat
		c := st.ByOwner[studioActor(r, mode).UserID]
		st.Total, st.Matched = c[0], c[1]
		st.ByOwner = nil
		dramaDailyMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hour": dramaDailyHour, "status": st})
	})
}
