package main

// HC-21 · 花花画布云端模式（core-engine --mode server）。
//
// 引擎仍由 core-engine 拉起，只监听本机回环地址；浏览器的请求（含 WebSocket）都经 core-engine 反代并注入花花身份。
// 与本机模式的不同：
//   - 数据库可选 PostgreSQL：设置 HUAHUA_CANVAS_DATABASE_URL 与 HUAHUA_CANVAS_REDIS_URL（上游要求 PostgreSQL 必须配 Redis，
//     用于限流、并发与熔断协调）；不设时用数据目录里的 SQLite；
//   - 服务启动就拉起引擎，并定时检查，引擎意外退出后自动重启（排队中的任务要有引擎才能继续）；
//   - 没登录的请求只能访问公开接口（只读分享、外观、功能开关），其余 401，不再共用一个「访客」账号；
//   - 引擎日志写到容器日志；引擎拿不到 core-engine 的主密钥、JWT 密钥、管理员密码等。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

const (
	envCanvasDatabaseURL = "HUAHUA_CANVAS_DATABASE_URL"
	envCanvasRedisURL    = "HUAHUA_CANVAS_REDIS_URL"
	envCanvasAutostart   = "HUAHUA_CANVAS_AUTOSTART"

	canvasGuestUserID     = "guest-creator"
	canvasHealthPath      = "/api/v1/yingce/canvas-health"
	canvasSuperviseEvery  = 15 * time.Second
	canvasServerStopGrace = 8 * time.Second
)

// coreListenPort 是 core-engine 实际监听的端口。没有请求可参考时（启动预热、定时检查）用它拼本机地址。
var coreListenPort atomic.Int32

// yingceDatabaseEnv 返回引擎的数据库环境变量。PostgreSQL 配置不完整时报错，不悄悄退回 SQLite（会看起来像丢了数据）。
func yingceDatabaseEnv(getenv func(string) string) ([]string, string, error) {
	dsn := strings.TrimSpace(getenv(envCanvasDatabaseURL))
	redisURL := strings.TrimSpace(getenv(envCanvasRedisURL))
	if dsn == "" {
		return []string{"CANVAS_DATABASE_DRIVER=sqlite", "DATABASE_URL=", "REDIS_URL=" + redisURL}, "sqlite", nil
	}
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return nil, "", errors.New(envCanvasDatabaseURL + " 只支持 postgres:// 地址")
	}
	if redisURL == "" {
		return nil, "", errors.New("画布使用 PostgreSQL 时必须同时设置 " + envCanvasRedisURL)
	}
	return []string{"CANVAS_DATABASE_DRIVER=postgres", "DATABASE_URL=" + dsn, "REDIS_URL=" + redisURL}, "postgres", nil
}

// yingceEngineBaseEnv 去掉引擎用不到的 core-engine 密钥。
func yingceEngineBaseEnv(base []string) []string {
	out := make([]string, 0, len(base))
	for _, kv := range base {
		key, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "HUAHUA_") && !strings.HasPrefix(upper, "HUAHUA_YINGCE_") {
			if key == envCanvasDatabaseURL || key == envCanvasRedisURL || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") || strings.HasSuffix(upper, "_KEY") {
				continue
			}
		}
		out = append(out, kv)
	}
	return out
}

func (m *yingceSidecarManager) startupTimeout() time.Duration {
	if m.mode == "server" { // 首次建库（尤其是 PostgreSQL）比本机慢
		return 120 * time.Second
	}
	return 30 * time.Second
}

// startCanvasSupervisor 在 server 模式下拉起画布引擎并保持运行。
func startCanvasSupervisor(ctx context.Context, mode string) {
	mgr := currentYingceSidecar()
	if mode != "server" || mgr == nil || strings.TrimSpace(os.Getenv(envCanvasAutostart)) == "0" {
		return
	}
	go func() {
		last := ""
		for {
			msg := ""
			if _, err := mgr.ensureRunning(nil); err != nil {
				msg = err.Error()
			}
			if msg != last && msg != "" {
				log.Printf("[yingce-canvas] 画布引擎没有运行：%s", msg)
			} else if msg != last {
				log.Printf("[yingce-canvas] 画布引擎已恢复运行")
			}
			last = msg
			select {
			case <-ctx.Done():
				return
			case <-time.After(canvasSuperviseEvery):
			}
		}
	}()
}

// allowAnonymousCanvasAPI：server 模式下没登录也能访问的画布接口（只读）。
func allowAnonymousCanvasAPI(method, apiSub string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	return apiSub == "/features" || strings.HasPrefix(apiSub, "/public/")
}

func isHTTPSRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https")
}

type canvasHealth struct {
	OK        bool   `json:"ok"`
	Installed bool   `json:"installed"` // 找到了引擎程序
	Running   bool   `json:"running"`   // 引擎进程在，且自检通过（含数据库）
	Synced    bool   `json:"synced"`    // 官方渠道与模型已下发
	Plugins   bool   `json:"plugins"`   // 模型协议插件目录
	Agent     bool   `json:"agent"`     // Agent 运行时与 Node
	Database  string `json:"database,omitempty"`
	Message   string `json:"message,omitempty"`
}

// canvasHealth 检查画布引擎。只返回是否正常，不含地址、路径等内部信息。
func (m *yingceSidecarManager) canvasHealth(ctx context.Context) canvasHealth {
	bin := resolveYingceEngineBinary()
	h := canvasHealth{Installed: bin != ""}
	if !h.Installed {
		h.Message = "没有安装画布引擎"
		return h
	}
	layout := resolveYingceEngineLayout(bin)
	h.Plugins = layout.OfficialPluginDir != ""
	if layout.PiRuntimeDir != "" && yingceFileExists(layout.PiRuntimeDir+"/node_modules/undici/package.json") {
		_, err := exec.LookPath("node")
		h.Agent = err == nil || layout.NodeDir != ""
	}
	_, driver, err := yingceDatabaseEnv(os.Getenv)
	if err != nil {
		h.Message = err.Error()
		return h
	}
	h.Database = driver
	// runningTarget 要拿 m.mu，引擎启动期间会等到启动结束；用独立协程避免把健康检查挂住。
	target := make(chan string, 1)
	go func() { target <- m.runningTarget() }()
	select {
	case base := <-target:
		if base != "" {
			reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/api/health/ready", nil)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				_ = resp.Body.Close()
				h.Running = resp.StatusCode == http.StatusOK
			}
		}
	case <-time.After(time.Second):
		h.Message = "画布引擎正在启动"
		return h
	}
	m.syncMu.Lock()
	h.Synced = !m.syncState.LastSuccessAt.IsZero()
	m.syncMu.Unlock()
	h.OK = h.Running && h.Synced && h.Plugins
	switch {
	case !h.Running:
		h.Message = "画布引擎没有运行"
	case !h.Synced:
		h.Message = "官方模型还没有同步到画布"
	case !h.Plugins:
		h.Message = "没有找到模型协议插件"
	case !h.Agent:
		h.Message = "画布可用，但缺少 Agent 运行时或 Node"
	}
	return h
}

func registerCanvasHealthRoute(mux *http.ServeMux, mgr *yingceSidecarManager) {
	mux.HandleFunc(canvasHealthPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		h := mgr.canvasHealth(r.Context())
		status := http.StatusOK
		if !h.OK {
			status = http.StatusServiceUnavailable
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, status, h)
	})
}

func coreLoopbackFallback() string {
	if port := coreListenPort.Load(); port > 0 {
		return fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	return "http://127.0.0.1:18321"
}
