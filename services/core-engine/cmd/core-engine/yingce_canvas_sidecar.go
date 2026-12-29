package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/yingce"
)

type yingceSidecarManager struct {
	mu           sync.Mutex
	mode         string
	dataDir      string
	webDir       string
	authSvc      *auth.Service
	memberEngine *membership.Engine
	yingceReg    *yingce.Registry
	yingceCh     *yingce.ChannelStore
	yingcePrice  *yingce.PricingStore

	ssoSecret     string
	gatewaySecret string

	// HC-21：本机模式接云端时，官方网关要用操作者自己的云端登录令牌转发（只在内存，按账号记）。
	userTokenMu  sync.Mutex
	userTokens   map[string]canvasCloudSession
	catalogUser  string
	remoteURL    func() string   // 官方云端地址；空串表示纯本机
	officialURLs func() []string // 测试用；为空时取 officialCloudOrigins
	cloudMu      sync.Mutex
	cloudIDs     map[string]cloudIdentity // 令牌 SHA-256 → 云端账号，见 yingce_cloud_identity.go

	cmd        *exec.Cmd
	exited     chan struct{} // cmd.Wait 返回后关闭
	stopped    bool          // Stop 之后不再拉起
	targetURL  *url.URL
	proxy      *httputil.ReverseProxy
	lastSyncAt time.Time
	// HC-25：定期同步进行中。打开画布时几十个接口并发到达，没有这个标记会各自触发一次全量同步。
	autoSyncing bool
	binMissing  bool

	// HC-07：同步状态（站长后台「花花画布 · 同步」分区展示）
	syncMu    sync.Mutex
	syncState canvasSyncState
}

// canvasSyncState 记录最近一次向画布引擎下发 huahua-sync 的情况。
type canvasSyncState struct {
	LastAttemptAt  time.Time         `json:"lastAttemptAt"`
	LastSuccessAt  time.Time         `json:"lastSuccessAt"`
	LastResult     string            `json:"lastResult"` // ok | partial（送达但有模型失败）| failed | engine_not_running | ""（还没同步过）
	LastError      string            `json:"lastError,omitempty"`
	LastTrigger    string            `json:"lastTrigger,omitempty"` // startup | periodic | manual | auto
	LastModelCount int               `json:"lastModelCount"`
	LastDefaults   map[string]string `json:"lastDefaults,omitempty"`
	// HC-17：引擎返回的失败模型（数量与原因）
	LastFailedCount int                 `json:"lastFailedCount"`
	LastFailures    []canvasSyncFailure `json:"lastFailures,omitempty"`
}

// yingcePublicResourcePrefix 是引擎签名资源地址的根路径前缀（见 registerEmbeddedYingceCanvasRoutes）。
const yingcePublicResourcePrefix = "/api/public/resources/"

var (
	globalYingceSidecarMu sync.RWMutex
	globalYingceSidecar   *yingceSidecarManager
)

func randomHexSecret(numBytes int) string {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("hh_fallback_%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func newYingceSidecarManager(
	mode, dataDir, webDir string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	yingceReg *yingce.Registry,
	yingceCh *yingce.ChannelStore,
	yingcePrice *yingce.PricingStore,
) *yingceSidecarManager {
	mgr := &yingceSidecarManager{
		mode:          mode,
		dataDir:       dataDir,
		webDir:        webDir,
		authSvc:       authSvc,
		memberEngine:  memberEngine,
		yingceReg:     yingceReg,
		yingceCh:      yingceCh,
		yingcePrice:   yingcePrice,
		ssoSecret:     "hhsso_" + randomHexSecret(24),
		gatewaySecret: "hhgw_" + randomHexSecret(24),
	}
	globalYingceSidecarMu.Lock()
	globalYingceSidecar = mgr
	globalYingceSidecarMu.Unlock()
	return mgr
}

func resolveYingceEngineBinary() string {
	if envBin := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_ENGINE_BIN")); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			return envBin
		}
	}
	binName := "yingce-engine"
	if runtime.GOOS == "windows" {
		binName = "yingce-engine.exe"
	}
	var candidates []string
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, binName),
			filepath.Join(exeDir, "tools", "yingce-engine", binName),
			filepath.Join(exeDir, "..", "..", "tools", "yingce-engine", binName),
		)
	}
	candidates = append(candidates,
		filepath.Join(".", "tools", "yingce-engine", binName),
		filepath.Join("..", "..", "tools", "yingce-engine", binName),
		filepath.Join("..", "..", "..", "tools", "yingce-engine", binName),
		filepath.Join("..", "..", "..", "..", "tools", "yingce-engine", binName),
	)
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func pickFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		return 0, fmt.Errorf("failed to allocate loopback port")
	}
	return addr.Port, nil
}

func resolveCoreLoopbackOrigin(r *http.Request) string {
	if r != nil {
		if srvAddr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && srvAddr != nil {
			if tcpAddr, ok := srvAddr.(*net.TCPAddr); ok && tcpAddr.Port > 0 {
				return fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port)
			}
		}
		host := strings.TrimSpace(r.Host)
		if host != "" {
			if _, port, err := net.SplitHostPort(host); err == nil && port != "" {
				return "http://127.0.0.1:" + port
			}
		}
	}
	return coreLoopbackFallback()
}

func (m *yingceSidecarManager) ensureRunning(r *http.Request) (*httputil.ReverseProxy, error) {
	m.mu.Lock()
	if m.proxy != nil && m.cmd != nil && !m.engineExitedLocked() {
		target := m.targetURL
		needResync := target != nil && !m.autoSyncing && time.Since(m.lastSyncAt) > 20*time.Second
		if needResync {
			m.autoSyncing = true
		}
		proxy := m.proxy
		m.mu.Unlock()
		if needResync {
			go m.syncOfficialConfig(target.String(), resolveCoreLoopbackOrigin(r))
		}
		return proxy, nil
	}

	if m.binMissing {
		m.mu.Unlock()
		return nil, fmt.Errorf("yingce-engine binary not installed")
	}
	if m.stopped {
		m.mu.Unlock()
		return nil, fmt.Errorf("yingce-engine stopped: core-engine is shutting down")
	}

	binPath := resolveYingceEngineBinary()
	if binPath == "" {
		m.binMissing = true
		m.mu.Unlock()
		return nil, fmt.Errorf("yingce-engine binary not found")
	}

	port, err := pickFreeLoopbackPort()
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}

	sidecarDataDir := filepath.Join(m.dataDir, "yingce-canvas-engine")
	if strings.TrimSpace(m.dataDir) == "" {
		sidecarDataDir = filepath.Join(os.TempDir(), "huahua-yingce-canvas-engine")
	}
	_ = os.MkdirAll(sidecarDataDir, 0o755)

	// HC-05：官方插件目录指向 *.yingce-plugin 所在目录（安装包 tools/yingce-engine/plugin-packages，
	// 源码树 plugins/huahua-canvas-packages）。不再指向旧格式的 plugins/yingce-core，也不再兜底到
	// <数据目录>/plugin-packages（那是引擎自己的已安装插件仓库）。见 yingce_engine_layout.go。
	layout := resolveYingceEngineLayout(binPath)

	databaseEnv, _, err := yingceDatabaseEnv(os.Getenv) // HC-21：可选 PostgreSQL
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	cmd := exec.Command(binPath)
	if m.mode == "server" {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	}
	cmd.Dir = sidecarDataDir
	env := yingceEngineEnv(yingceEngineBaseEnv(os.Environ()), layout)
	env = append(env, databaseEnv...)
	env = append(env,
		"CANVAS_BACKEND_ADDR="+addr,
		"CANVAS_BACKEND_DATA_DIR="+sidecarDataDir,
		"CANVAS_AUTO_MIGRATE=true",
		// HC-14：只放行本机（官方算力网关、引擎素材地址），不再用 CANVAS_ALLOW_PRIVATE_UPSTREAMS 放开整个内网（SSRF）。
		// 站长确实要让引擎访问内网服务时，可在启动 core-engine 前自行设置该变量。
		"CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=127.0.0.1,localhost",
		"HUAHUA_YINGCE_SSO_SECRET="+m.ssoSecret,
		"HUAHUA_YINGCE_FAST_BOOT=1",
		// HC-11：引擎给 JSON 视频协议（图生视频首帧、参考图）签发素材地址时要有根地址，否则一律失败
		// 「服务器本地存储尚未配置服务器访问地址」。花花里取素材的是同机 core-engine 官方网关，给引擎自己的本机地址即可；
		// 网关转给真实上游前会把本机地址的素材内联成 data URL（official_gateway_huahua.go inlineLoopbackMedia）。
		// 只影响素材地址，不设 CANVAS_PUBLIC_BASE_URL（那个还影响 LibTV 回调、邮件链接等）。
		"HUAHUA_YINGCE_RESOURCE_BASE_URL=http://"+addr,
		"GIN_MODE=release",
	)
	cmd.Env = env
	// HC-11：网关只内联引擎签发的素材地址（引擎本机地址，或经 core-engine 转发的 /api/public/resources/）。
	yingce.SetTrustedMediaHosts(addr, strings.TrimPrefix(resolveCoreLoopbackOrigin(r), "http://"))
	configureYingceSidecarProcess(cmd)
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("start yingce-engine failed: %w", err)
	}
	attachYingceSidecarProcess(cmd)
	exitedCh := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exitedCh)
	}()

	target, _ := url.Parse("http://" + addr)
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = target.Host
	}
	proxy.FlushInterval = 50 * time.Millisecond
	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, proxyErr error) {
		log.Printf("[yingce-canvas] proxy error (%s): %v", req.URL.Path, proxyErr)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"code": http.StatusBadGateway,
			"data": nil,
			"msg":  "花花画布引擎正在初始化或连接中断，请稍后刷新重试",
		})
	}

	coreOrigin := resolveCoreLoopbackOrigin(r)
	// Keep m.mu held during initial startup so concurrent first-frame requests wait for readiness cleanly
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	deadline := time.Now().Add(m.startupTimeout())
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-exitedCh:
			m.mu.Unlock()
			return nil, fmt.Errorf("yingce-engine exited prematurely on %s", addr)
		default:
		}
		resp, pingErr := client.Get("http://" + addr + "/api/features")
		if pingErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode > 0 && resp.StatusCode < 500 {
				ready = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !ready {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-exitedCh
		m.mu.Unlock()
		return nil, fmt.Errorf("yingce-engine readiness timeout on %s", addr)
	}

	if m.doSyncOfficialConfig("http://"+addr, coreOrigin) {
		m.lastSyncAt = time.Now()
	}
	m.cmd = cmd
	m.exited = exitedCh
	m.targetURL = target
	m.proxy = proxy
	m.mu.Unlock()

	return proxy, nil
}

// buildSyncedModels 只输出已上架的模型，每项带 isDefault（每种能力一个默认模型）。
// 目录的来源、售价与上下架规则见 internal/yingce/canvas_models.go。
func (m *yingceSidecarManager) buildSyncedModels() []map[string]any {
	return yingce.CanvasSyncedModels(yingce.BuildCanvasModelCatalog(m.yingcePrice, m.yingceCh, m.yingceReg))
}

// buildSyncPayload 组装 POST /api/internal/huahua-sync 的请求体。
func (m *yingceSidecarManager) buildSyncPayload(coreOrigin string) map[string]any {
	catalog := yingce.BuildCanvasModelCatalog(m.yingcePrice, m.yingceCh, m.yingceReg)
	models, defaults := yingce.CanvasSyncedModels(catalog), yingce.CanvasDefaultModelMap(catalog)
	if session := m.cloudSession(""); m.mode == "local" && session.server != "" {
		if published, remoteDefaults, err := m.fetchCanvasCatalog(session); err == nil {
			models, defaults = published, remoteDefaults
		} else {
			// Do not publish local demo models as cloud offerings on a network error.
			models, defaults = nil, nil
		}
	}
	return map[string]any{
		"channelName":    "花花官方统一算力网关",
		"gatewayBaseUrl": strings.TrimRight(coreOrigin, "/") + "/api/v1/yingce/official-gateway/v1",
		"gatewayApiKey":  m.gatewaySecret,
		"models":         models,
		"defaultModels":  defaults,
	}
}

func (m *yingceSidecarManager) doSyncOfficialConfig(sidecarBase, coreOrigin string) bool {
	ok, _ := m.postSync(sidecarBase, coreOrigin, "startup")
	return ok
}

// postSync 发送一次 huahua-sync 并记录结果。调用方可能持有 m.mu，所以这里用独立的 syncMu 记录状态。
func (m *yingceSidecarManager) postSync(sidecarBase, coreOrigin, trigger string) (bool, error) {
	payload := m.buildSyncPayload(coreOrigin)
	models, _ := payload["models"].([]map[string]any)
	defaults, _ := payload["defaultModels"].(map[string]string)
	if models == nil && defaults == nil {
		return false, fmt.Errorf("云端模型目录暂不可用，已保留现有模型")
	}
	body, _ := json.Marshal(payload)
	var failures []canvasSyncFailure
	failedCount := 0
	err := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(sidecarBase, "/")+"/api/internal/huahua-sync", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Huahua-SSO-Secret", m.ssoSecret)
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, canvasSyncResponseLimit))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("画布引擎返回 HTTP %d：%s", resp.StatusCode, clampBytes(strings.TrimSpace(string(respBody)), 4<<10))
		}
		failures, failedCount, err = parseCanvasSyncFailures(respBody)
		return err
	}()
	now := time.Now()
	m.syncMu.Lock()
	m.syncState.LastAttemptAt = now
	m.syncState.LastTrigger = trigger
	m.syncState.LastModelCount = len(models)
	m.syncState.LastDefaults = defaults
	m.syncState.LastFailedCount = failedCount
	m.syncState.LastFailures = failures
	if err != nil {
		m.syncState.LastResult = "failed"
		m.syncState.LastError = err.Error()
	} else if failedCount > 0 {
		m.syncState.LastResult = "partial"
		m.syncState.LastError = ""
	} else {
		m.syncState.LastResult = "ok"
		m.syncState.LastError = ""
		m.syncState.LastSuccessAt = now
	}
	m.syncMu.Unlock()
	return err == nil, err
}

func (m *yingceSidecarManager) syncOfficialConfig(sidecarBase, coreOrigin string) {
	ok, _ := m.postSync(sidecarBase, coreOrigin, "periodic")
	m.mu.Lock()
	m.autoSyncing = false // 失败时不更新 lastSyncAt，下一个请求会再试
	if ok {
		m.lastSyncAt = time.Now()
	}
	m.mu.Unlock()
}

// errCanvasEngineNotRunning：引擎没有在运行，配置会在它下次启动时自动下发。
var errCanvasEngineNotRunning = fmt.Errorf("引擎未启动，下次启动时自动同步")

// engineExitedLocked 判断引擎进程是否已结束。不能用 ProcessState.Exited()：被信号杀掉（崩溃、内存不足）时它返回 false，
// 会一直以为引擎还在，不再重启（HC-21）。
func (m *yingceSidecarManager) engineExitedLocked() bool {
	select {
	case <-m.exited: // 没启动过时是 nil，永远不就绪
		return true
	default:
		return false
	}
}

// runningTarget 返回正在运行的引擎地址；没在运行返回空串。
func (m *yingceSidecarManager) runningTarget() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proxy == nil || m.cmd == nil || m.targetURL == nil || m.engineExitedLocked() {
		return ""
	}
	return m.targetURL.String()
}

// TriggerSync 立即向正在运行的引擎下发一次配置（站长后台「立即同步」与改模型/售价后的自动同步）。
// 引擎未运行时不拉起它，只记录 engine_not_running 并返回 errCanvasEngineNotRunning。
func (m *yingceSidecarManager) TriggerSync(coreOrigin, trigger string) error {
	target := m.runningTarget()
	if target == "" {
		m.syncMu.Lock()
		m.syncState.LastAttemptAt = time.Now()
		m.syncState.LastTrigger = trigger
		m.syncState.LastResult = "engine_not_running"
		m.syncState.LastError = errCanvasEngineNotRunning.Error()
		m.syncMu.Unlock()
		return errCanvasEngineNotRunning
	}
	ok, err := m.postSync(target, coreOrigin, trigger)
	if ok {
		m.mu.Lock()
		m.lastSyncAt = time.Now()
		m.mu.Unlock()
	}
	return err
}

// SyncStatus 返回同步状态快照与引擎是否在运行。
func (m *yingceSidecarManager) SyncStatus() (canvasSyncState, bool) {
	running := m.runningTarget() != ""
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	st := m.syncState
	if st.LastDefaults != nil {
		cp := make(map[string]string, len(st.LastDefaults))
		for k, v := range st.LastDefaults {
			cp[k] = v
		}
		st.LastDefaults = cp
	}
	return st, running
}

// currentYingceSidecar 返回本进程的 sidecar 管理器（没注册时为 nil）。
func currentYingceSidecar() *yingceSidecarManager {
	globalYingceSidecarMu.RLock()
	defer globalYingceSidecarMu.RUnlock()
	return globalYingceSidecar
}

func decodeCookieVal(r *http.Request, name string) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(name)
	if err != nil || c == nil {
		return ""
	}
	val := strings.TrimSpace(c.Value)
	if val == "" {
		return ""
	}
	if unesc, uErr := url.QueryUnescape(val); uErr == nil && strings.TrimSpace(unesc) != "" {
		return strings.TrimSpace(unesc)
	}
	return val
}

func (m *yingceSidecarManager) resolveHuahuaActor(r *http.Request) (uid, uname, disp, role string, isAdmin bool) {
	if p := currentPrincipal(r); p != nil {
		isAdmin = p.Role == auth.RoleAdmin && (m.mode == "server" || (auth.ExtractTokenFromRequest(r) != "" && p.ID != "local-admin"))
		rStr := "user"
		if isAdmin {
			rStr = "admin"
		}
		return p.ID, p.Username, p.DisplayName, rStr, isAdmin
	}

	// 1. 能在本机验证的工具箱令牌优先（EmbeddedYingceCanvasHost 传 ?hh_token=，本路由把它写成 HttpOnly Cookie）。
	//    角色只取账号本身的角色。
	if m.authSvc != nil && r != nil {
		if tok := m.canvasTokenFromRequest(r); tok != "" {
			clone := r.Clone(r.Context())
			clone.Header.Set("Authorization", "Bearer "+tok)
			if u, aErr := m.authSvc.AuthenticateRequest(clone); aErr == nil && u != nil && u.ID != "local-admin" {
				isAdmin = u.Role == auth.RoleAdmin
				rStr := "user"
				if isAdmin {
					rStr = "admin"
				}
				return u.ID, u.Username, u.DisplayName, rStr, isAdmin
			}
		}
		if auth.ExtractTokenFromRequest(r) != "" {
			if u, err := m.authSvc.AuthenticateRequest(r); err == nil && u != nil && u.ID != "local-admin" {
				isAdmin = u.Role == auth.RoleAdmin
				rStr := "user"
				if isAdmin {
					rStr = "admin"
				}
				return u.ID, u.Username, u.DisplayName, rStr, isAdmin
			}
		}
	}

	// 2. 本机模式下工具箱登录的是云端账号：由云端确认令牌属于谁，身份以云端返回的为准。
	//    hh_uid / hh_uname 谁都能写进地址栏或 Cookie，不能证明身份；这条路一律当普通用户，hh_role=admin 不给站长权限。
	//    站长要用画布运维，用本机能验证的站长账号登录，或在云端（server 模式）打开。
	if m.mode != "server" && r != nil {
		cUID := strings.TrimSpace(r.URL.Query().Get("hh_uid"))
		if cUID == "" {
			cUID = decodeCookieVal(r, "huahua_canvas_uid")
		}
		cUname := strings.TrimSpace(r.URL.Query().Get("hh_uname"))
		if cUname == "" {
			cUname = decodeCookieVal(r, "huahua_canvas_uname")
		}
		if id, ok := m.verifyCanvasToken(m.canvasTokenFromRequest(r), m.isLocalAccount(cUID)); ok {
			return id.UserID, defaultStr(id.Username, id.UserID), defaultStr(id.DisplayName, defaultStr(id.Username, id.UserID)), "user", false
		}
		// 自称某个账号却拿不出能证明它的令牌：不认，返回空 uid，接口据此回 401 让宿主重新登录。
		// 即使只给普通权限，也会读到对方在这台电脑上的画布和素材。没登录任何账号（local-admin）走下面的兜底。
		if (cUID != "" || cUname != "") && cUID != "local-admin" {
			return "", "", "", "user", false
		}
	}

	// 3. 兜底：沿用原来的认证（本机模式无令牌时是 local-admin，不算站长）。
	if m.authSvc != nil && r != nil {
		if u, err := m.authSvc.AuthenticateRequest(r); err == nil && u != nil {
			isAdmin = u.Role == auth.RoleAdmin && (m.mode == "server" || (auth.ExtractTokenFromRequest(r) != "" && u.ID != "local-admin"))
			rStr := "user"
			if isAdmin {
				rStr = "admin"
			}
			return u.ID, u.Username, u.DisplayName, rStr, isAdmin
		}
	}
	if m.mode != "server" {
		return "local-admin", "huahua_creator", "花花创作者", "user", false
	}
	return canvasGuestUserID, "huahua_guest", "访客创作者", "user", false
}

func (m *yingceSidecarManager) isLocalAccount(idOrName string) bool {
	if m.authSvc == nil || idOrName == "" {
		return false
	}
	_, ok := m.authSvc.FindUser(idOrName)
	return ok
}

// canvasTokenFromRequest 取宿主交给画布的工具箱令牌：Cookie huahua_canvas_token，或首个请求地址里的 hh_token。
func (m *yingceSidecarManager) canvasTokenFromRequest(r *http.Request) string {
	if c, err := r.Cookie("huahua_canvas_token"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return strings.TrimSpace(r.URL.Query().Get("hh_token"))
}

func (m *yingceSidecarManager) serveFallbackAPI(w http.ResponseWriter, r *http.Request, apiSubpath string) {
	uid, uname, disp, role, _ := m.resolveHuahuaActor(r)
	switch {
	case apiSubpath == "/features":
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 0,
			"msg":  "ok",
			"data": map[string]any{
				"welcomeEnabled":              false,
				"shortDramaEnabled":           true,
				"taskCenterEnabled":           true,
				"creditsEnabled":              false,
				"customChannelsEnabled":       false,
				"frontendModelsEnabled":       false,
				"pluginCenterEnabled":         true,
				"systemPluginsVisibleToUsers": true,
			},
		})
	case apiSubpath == "/auth/session":
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 0,
			"msg":  "ok",
			"data": map[string]any{
				"user": map[string]any{
					"id":          uid,
					"username":    uname,
					"displayName": disp,
					"role":        role,
					"status":      "active",
				},
				"features": map[string]any{
					"welcomeEnabled":        false,
					"shortDramaEnabled":     true,
					"taskCenterEnabled":     true,
					"creditsEnabled":        false,
					"customChannelsEnabled": false,
					"frontendModelsEnabled": false,
				},
			},
		})
	case apiSubpath == "/public/appearance" || apiSubpath == "/appearance":
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 0,
			"msg":  "ok",
			"data": map[string]any{
				"brandName":   "花花画布",
				"brandSlug":   "huahua-canvas",
				"logoUrl":     "/brand/huahua-face-128.png",
				"darkLogoUrl": "/brand/huahua-face-128.png",
				"seoTitle":    "花花画布",
				"configured":  false,
			},
		})
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"code": http.StatusServiceUnavailable,
			"data": nil,
			"msg":  "花花画布本地引擎组件 (yingce-engine) 未就绪",
		})
	}
}

func registerEmbeddedYingceCanvasRoutes(
	mux *http.ServeMux,
	mode, dataDir, webDir string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	yingceReg *yingce.Registry,
	yingceCh *yingce.ChannelStore,
	yingcePrice *yingce.PricingStore,
) {
	mgr := newYingceSidecarManager(mode, dataDir, webDir, authSvc, memberEngine, yingceReg, yingceCh, yingcePrice)

	registerCanvasHealthRoute(mux, mgr) // HC-21

	// Only pre-warm yingce-engine on startup when explicitly opted in via HUAHUA_PREWARM_YINGCE=1
	if flag.Lookup("test.v") == nil && os.Getenv("HUAHUA_PREWARM_YINGCE") == "1" {
		go func() {
			time.Sleep(350 * time.Millisecond)
			_, _ = mgr.ensureRunning(nil)
		}()
	}

	resources := newCanvasResourceStore(webDir, dataDir) // HC-19
	mux.HandleFunc(canvasResourceStatusPath, resources.serveStatus)

	mux.HandleFunc("/yingce-canvas", func(w http.ResponseWriter, r *http.Request) {
		target := "/yingce-canvas/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
	})

	// 引擎签名的资源地址是根路径 /api/public/resources/<id>/file?expires=&signature=（上游前后端同源部署的约定），
	// 画布前端原样拿去播放、下载、拆帧和本机导出；花花把引擎挂在 /yingce-canvas/api 下，不转发的话这些请求全是 404
	// （HC-15：成片剪辑里的分段视频、原声波形、缩略图都读不到）。这类地址自带签名和有效期，引擎自己校验，
	// 这里只转发 GET/HEAD，不注入任何花花身份头。
	mux.HandleFunc(yingcePublicResourcePrefix, yingcePublicResourceHandler(mgr.ensureRunning))
	registerYingceBridgeRoutes(mux, mgr.ensureRunning, mgr.ssoSecret) // HC-23：「本地连接」桌面客户端

	mux.HandleFunc("/yingce-canvas/", func(w http.ResponseWriter, r *http.Request) {
		// 0. Handoff cookies so all iframe fetch requests authenticate seamlessly with the user's Huahua Toolbox account
		q := r.URL.Query()
		if r.URL.Path == canvasSessionPath {
			mgr.serveCanvasSession(w, r)
			return
		}
		if r.URL.Path == canvasLogoutPath {
			mgr.serveCanvasLogout(w, r)
			return
		}
		if hhTok := strings.TrimSpace(q.Get("hh_token")); hhTok != "" {
			if old, err := r.Cookie("huahua_canvas_token"); err == nil && strings.TrimSpace(old.Value) != hhTok {
				mgr.forgetUserToken(strings.TrimSpace(old.Value)) // 切换账号或换了新令牌
			}
			http.SetCookie(w, &http.Cookie{
				Name:     "huahua_canvas_token",
				Value:    hhTok,
				Path:     "/yingce-canvas",
				HttpOnly: true,
				Secure:   isHTTPSRequest(r),
				SameSite: http.SameSiteLaxMode,
			})
		}
		for _, pair := range [][2]string{
			{"hh_uid", "huahua_canvas_uid"},
			{"hh_uname", "huahua_canvas_uname"},
			{"hh_disp", "huahua_canvas_disp"},
			{"hh_role", "huahua_canvas_role"},
		} {
			if v := strings.TrimSpace(q.Get(pair[0])); v != "" {
				http.SetCookie(w, &http.Cookie{
					Name:     pair[1],
					Value:    url.QueryEscape(v),
					Path:     "/yingce-canvas",
					HttpOnly: true,
					Secure:   isHTTPSRequest(r),
					SameSite: http.SameSiteLaxMode,
				})
			}
		}

		// 1. Reverse proxy /yingce-canvas/api/* -> Yingce backend /api/*
		if strings.HasPrefix(r.URL.Path, "/yingce-canvas/api/") || r.URL.Path == "/yingce-canvas/api" {
			apiSub := strings.TrimPrefix(r.URL.Path, "/yingce-canvas/api")
			if apiSub == "" {
				apiSub = "/"
			}
			uid, uname, disp, role, isAdmin := mgr.resolveHuahuaActor(r)

			// HC-17：引擎内部接口（huahua-sync 等）只凭 SSO 密钥放行，而下面的反代会替所有人带上密钥，
			// 所以绝不能从用户侧转发，否则任何登录用户都能改写官方渠道。站长也只能走 core-engine 自己的同步接口。
			if apiSub == "/internal" || strings.HasPrefix(apiSub, "/internal/") {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"code": http.StatusForbidden,
					"data": nil,
					"msg":  "这是花花工具箱的内部接口，不对外开放",
				})
				return
			}

			if (uid == "" || (mode == "server" && uid == canvasGuestUserID)) && r.Method == http.MethodGet && apiSub == "/auth/session" {
				// 与上游约定一致：没登录时会话为空，前端据此显示「请从花花工具箱打开」。
				writeCanvasEnvelope(w, http.StatusOK, map[string]any{"user": nil}, "")
				return
			}
			// HC-21：云端必须登录；没登录的只放行只读公开接口，不共用访客账号。
			if mode == "server" && uid == canvasGuestUserID && !allowAnonymousCanvasAPI(r.Method, apiSub) {
				writeCanvasEnvelope(w, http.StatusUnauthorized, nil, "请先登录花花工具箱，再打开花花画布")
				return
			}

			// Enforce admin-only channel management: users select preferred models, never raw API channels
			if !isAdmin {
				if apiSub == "/admin" || strings.HasPrefix(apiSub, "/admin/") ||
					(strings.HasPrefix(apiSub, "/channels") && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions) {
					writeJSON(w, http.StatusForbidden, map[string]any{
						"code": http.StatusForbidden,
						"data": nil,
						"msg":  "模型通道与密钥由花花总控后台统一配置，用户端仅需选择常用模型",
					})
					return
				}
			}

			if uid == "" {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"code": http.StatusUnauthorized,
					"data": nil,
					"msg":  "登录已失效，请在花花工具箱重新登录后再打开画布",
				})
				return
			}

			// HC-17：「画布运维」里的模型同步状态（只有站长能走到这里）。
			if isAdmin && mgr.serveCanvasOpsSync(w, r, apiSub) {
				return
			}

			mgr.rememberUserToken(uid, mgr.canvasTokenFromRequest(r)) // HC-21

			// HC-09：团队钱包读花花小组积分池，由 core-engine 直接回答。
			if mgr.serveHuahuaTeamAPI(w, r, apiSub, uid) {
				return
			}

			proxy, err := mgr.ensureRunning(r)
			if err != nil || proxy == nil {
				mgr.serveFallbackAPI(w, r, apiSub)
				return
			}

			outReq := r.Clone(r.Context())
			outReq.URL.Path = "/api" + apiSub
			outReq.URL.RawPath = ""
			outReq.RequestURI = ""
			// HC-21：引擎按 Origin 是否等于访问域名判断跨域（含 WebSocket），反代后 Host 是本机地址，要把原域名带过去。
			outReq.Header.Set("X-Forwarded-Host", r.Host)
			outReq.Header.Del(headerActingUser) // HC-21：操作者只由引擎按任务归属填写，浏览器带来的一律丢弃
			outReq.Header.Del(headerActingTeam)
			outReq.Header.Set("X-Huahua-SSO-Secret", mgr.ssoSecret)
			outReq.Header.Set("X-Huahua-User-ID", uid)
			outReq.Header.Set("X-Huahua-Username", url.QueryEscape(uname))
			outReq.Header.Set("X-Huahua-Display-Name", url.QueryEscape(disp))
			outReq.Header.Set("X-Huahua-Role", role)
			outReq.Header.Set(huahuaTeamsHeader, mgr.huahuaTeamsHeaderValue(uid)) // HC-09：所在花花团队与角色
			// Prevent stale guest expected-user header from tripping account switch check
			if exp := strings.TrimSpace(outReq.Header.Get("X-Canvas-Expected-User")); exp == "guest" || exp != uid {
				outReq.Header.Del("X-Canvas-Expected-User")
			}
			proxy.ServeHTTP(w, outReq)
			return
		}

		// 2. Serve static files or SPA index.html from <webDir>/yingce-canvas/
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.TrimSpace(webDir) == "" {
			http.NotFound(w, r)
			return
		}
		canvasRoot := filepath.Join(webDir, "yingce-canvas")
		rel := strings.TrimPrefix(r.URL.Path, "/yingce-canvas/")
		rel = filepath.FromSlash(strings.TrimLeft(rel, "/"))
		if rel != "" && !strings.Contains(rel, "..") {
			candidate := filepath.Join(canvasRoot, rel)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/yingce-canvas/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, r, candidate)
				return
			}
		}
		if resources.serve(w, r) { // HC-19：精简安装包里按需下载的大文件
			return
		}
		indexFile := filepath.Join(canvasRoot, "index.html")
		if info, err := os.Stat(indexFile); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexFile)
	})
}

// Stop 结束 yingce-engine 子进程（core-engine 退出时由 AppComponents.Shutdown 调用），之后不再拉起。
// 先请求优雅退出（Unix 发 SIGTERM，引擎走上游原有停机流程），grace 内没退出就强制结束。
// 另外两道兜底：Linux 用 Pdeathsig、Windows 用作业对象（core-engine 被强杀也能带走引擎）；
// 引擎侧 huahua_parent_watch 发现父进程没了也会自己退出。
func (m *yingceSidecarManager) Stop(grace time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.stopped = true
	cmd, exited := m.cmd, m.exited
	m.cmd, m.exited, m.proxy, m.targetURL = nil, nil, nil, nil
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil || exited == nil {
		return
	}
	select {
	case <-exited:
		return
	default:
	}
	if err := requestYingceSidecarExit(cmd); err == nil && grace > 0 {
		select {
		case <-exited:
			log.Printf("[yingce-canvas] yingce-engine (pid %d) 已退出", cmd.Process.Pid)
			return
		case <-time.After(grace):
		}
	}
	_ = cmd.Process.Kill()
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
	}
	log.Printf("[yingce-canvas] yingce-engine (pid %d) 已强制结束", cmd.Process.Pid)
}

// stopYingceSidecar 结束当前 core-engine 拉起的画布引擎（没有拉起过则什么都不做）。
func stopYingceSidecar() {
	if mgr := currentYingceSidecar(); mgr != nil {
		grace := 1500 * time.Millisecond
		if mgr.mode == "server" {
			grace = canvasServerStopGrace
		}
		mgr.Stop(grace)
	}
}

// yingcePublicResourceHandler 转发引擎签名的根路径资源地址（/api/public/resources/…）。
// 地址自带签名和有效期，由引擎校验；这里只放行 GET/HEAD，并去掉身份相关的请求头。
func yingcePublicResourceHandler(ensure func(*http.Request) (*httputil.ReverseProxy, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		proxy, err := ensure(r)
		if err != nil || proxy == nil {
			http.Error(w, "花花画布本地引擎组件 (yingce-engine) 未就绪", http.StatusServiceUnavailable)
			return
		}
		outReq := r.Clone(r.Context())
		outReq.RequestURI = ""
		for _, h := range []string{"Authorization", "Cookie", "X-Huahua-SSO-Secret", "X-Huahua-User-ID", "X-Huahua-Username", "X-Huahua-Display-Name", "X-Huahua-Role"} {
			outReq.Header.Del(h)
		}
		proxy.ServeHTTP(w, outReq)
	}
}
