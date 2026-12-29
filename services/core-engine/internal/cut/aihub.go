package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

// AIService 是前端能看到的全部信息：没有厂商、Base URL、Key、模型串。
// 服务 → 真实渠道 的映射、上下架、价格都在后端（站长后台）控制。
type AIService struct {
	FeatureID string   `json:"featureId,omitempty"`
	Mode      string   `json:"mode,omitempty"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Tags      []string `json:"tags,omitempty"` // 推荐 / 快 / 省 / 高清 / 本地
	Price     float64  `json:"price"`          // 积分 / 单位，0 = 免费
	Unit      string   `json:"unit,omitempty"` // 次 / 分钟 / 千字 / 张
	ETA       string   `json:"eta,omitempty"`
	Local     bool     `json:"local,omitempty"` // 本机运行，离线可用
	Cloud     bool     `json:"cloud,omitempty"` // 云端已开通（来自云端目录）
	Available bool     `json:"available"`
	Default   bool     `json:"default,omitempty"`
	Reason    string   `json:"reason,omitempty"` // 不可用原因（短标注）
	Skill     string   `json:"skill,omitempty"`  // 由编程工具的 Skill 完成（AI 能力决定用什么模型）
	Prompt    string   `json:"prompt,omitempty"` // 复制到编程工具的指令
}

type AICapability struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Icon     string      `json:"icon"`  // 前端图标名
	Group    string      `json:"group"` // voice | caption | edit | visual | agent
	Services []AIService `json:"services"`
}

type AICatalog struct {
	RuntimeMode   string                 `json:"runtimeMode,omitempty"`
	RuntimeRev    int64                  `json:"runtimeRev,omitempty"`
	TestAccess    bool                   `json:"testAccess,omitempty"`
	ConfigOwner   string                 `json:"configOwner,omitempty"`
	Release       *catalog.ClientRelease `json:"release,omitempty"`
	Offline       bool                   `json:"configOffline,omitempty"`
	BillingLocked bool                   `json:"billingLocked,omitempty"`
	// AgentTurns：云端支持会看画面的多轮 Agent。旧云端没有这个字段，界面沿用单次改片
	AgentTurns   bool `json:"agentTurns,omitempty"`
	AgentToolset int  `json:"agentToolset,omitempty"`
	// SpeechMirror 是站长给的本机语音识别下载地址
	SpeechMirror string         `json:"speechMirror,omitempty"`
	Version      string         `json:"version"`
	Source       string         `json:"source"` // builtin | cloud | cache
	Groups       []AIGroup      `json:"groups"`
	Capabilities []AICapability `json:"capabilities"`
}

type AIGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AITask struct {
	ID         string          `json:"id"`
	ProjectID  string          `json:"projectId"`
	Capability string          `json:"capability"`
	ServiceID  string          `json:"serviceId"`
	Service    string          `json:"service,omitempty"` // 服务显示名
	Cloud      bool            `json:"cloud,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	Status     string          `json:"status"` // queued | running | done | failed | paused
	Progress   float64         `json:"progress"`
	Stage      string          `json:"stage,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	Cost       float64         `json:"cost"`              // 本次累计扣的积分
	Applied    []string        `json:"applied,omitempty"` // 生成后放进时间线的片段，重新生成时替换
	Runs       int             `json:"runs"`
	Seq        int64           `json:"seq"` // 每次变化递增，界面据此丢弃乱序到达的旧状态
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`

	ctx context.Context // 本机任务用：暂停时取消
}

// LocalRunner 是本机实现的服务（如本地 TTS、本地字幕识别、响度统一）。
type LocalRunner func(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error)

// cloudRun 是一次云端生成：调用网关（按次扣积分），再把结果放进时间线。
type cloudRun struct {
	h       *AIHub
	ctx     context.Context
	task    *AITask // 快照
	in      cloudInput
	charged float64
	stage   func(string, float64)
}

type CloudRunner func(r *cloudRun) (result any, applied []string, err error)

type AIHub struct {
	release        *releaseCache
	deviceNonce    string
	requireRelease bool // explicit desktop sync, unlike standalone gateway consumers
	e              *Engine
	mu             sync.Mutex
	catalog        *AICatalog
	tasks          map[string]*AITask
	cancels        map[string]context.CancelFunc
	local          map[string]LocalRunner // key: serviceId
	cloudRun       map[string]CloudRunner // key: capability
	CloudURL       string                 // 云端网关地址
	CloudTok       string                 // 花花账号令牌
	cloudUser      *CloudUser
	dialogSession  soundSession // 仅工具箱本次登录交接，供独立对话改片接口使用
	toolboxUser    *CloudUser   // 工具箱同步过来的用户（本机模式下没有云端令牌时用于显示）
	synced         bool         // 本次运行收到过工具箱同步
	syncErr        string
	fetching       bool
	seq            int64
	client         *http.Client
	cloudClient    *http.Client
}

func NewAIHub(e *Engine) *AIHub {
	h := &AIHub{e: e, tasks: map[string]*AITask{}, cancels: map[string]context.CancelFunc{}, local: map[string]LocalRunner{},
		cloudRun: map[string]CloudRunner{}, client: &http.Client{Timeout: 6 * time.Second}, cloudClient: &http.Client{Timeout: 15 * time.Minute}}
	// The packaged desktop can receive MCP reads before the WebView subscribes.
	h.requireRelease = e.Version == cutClientVersion
	if h.e.cloudLocked() {
		h.toolboxIdentity()
		h.client.Transport = disabledCutTransport{}
		h.cloudClient.Transport = disabledCutTransport{}
		return h
	}
	h.loadSession()
	registerCloudRunners(h)
	return h
}

func (h *AIHub) RegisterLocal(serviceID string, r LocalRunner) {
	h.mu.Lock()
	h.local[serviceID] = r
	h.mu.Unlock()
}

func (h *AIHub) cachePath() string { return filepath.Join(h.e.DataDir, "ai-catalog.json") }

// Catalog：内置目录 + 云端开通的服务（云端目录在后台刷新并缓存，不阻塞界面）。
// 本机服务按是否已实现标注可用；云端服务未登录时置灰。
func (h *AIHub) Catalog(refresh bool) *AICatalog {
	if h.e.cloudLocked() {
		return h.localCatalog()
	}
	return h.syncedCatalog(refresh)
}

// The legacy release protocol is still exercised against a loopback fixture.
func (h *AIHub) syncedCatalog(refresh bool) *AICatalog {
	h.mu.Lock()
	h.requireRelease = h.requireRelease || refresh
	cur, managed := h.catalog, h.requireRelease
	h.mu.Unlock()
	if managed && (refresh || cur == nil) {
		h.refreshRelease()
	}
	if cur == nil {
		cur = BuiltinCatalog()
		if b, err := os.ReadFile(h.cachePath()); err == nil {
			var c AICatalog
			if json.Unmarshal(b, &c) == nil && c.RuntimeMode == "" && !c.TestAccess && (c.BillingLocked || len(c.Capabilities) > 0) {
				cur = mergeCatalog(BuiltinCatalog(), &c)
				cur.Source = "cache"
			}
		}
		h.mu.Lock()
		if h.catalog == nil {
			h.catalog = cur
		} else {
			cur = h.catalog
		}
		h.mu.Unlock()
		refresh = true
	}
	if refresh {
		h.refreshAsync(false)
	}
	return h.decorate(cur)
}

func (h *AIHub) watchCatalog(ctx context.Context, interval time.Duration) {
	if h == nil || h.e.cloudLocked() {
		return
	}
	h.refreshRelease()
	go h.watchRevisions(ctx)
	// Conditional reads of the small manifest are cheaper than fetching
	// the entire gateway catalog. Keep its lock check on the existing cadence.
	plans := time.NewTicker(3 * time.Second)
	defer plans.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-plans.C:
			h.refreshRelease()
		case <-ticker.C:
			h.mu.Lock()
			signedIn := h.CloudTok != ""
			h.mu.Unlock()
			if signedIn {
				h.refreshAsync(true)
			}
		}
	}
}

func (h *AIHub) refreshAsync(background bool) {
	h.mu.Lock()
	if h.fetching || h.CloudURL == "" {
		h.mu.Unlock()
		return
	}
	url, token, session := h.CloudURL, h.CloudTok, h.releaseLocked()
	h.fetching = true
	h.mu.Unlock()
	go func() {
		c, err := h.fetchCloud()
		h.mu.Lock()
		h.fetching = false
		if h.CloudURL != url || h.CloudTok != token || session != h.releaseLocked() {
			h.mu.Unlock()
			h.refreshAsync(true)
			return
		}
		if session != nil {
			changed := session.gatewayReady != (err == nil) || session.gatewayOffline != (err != nil)
			session.gatewayOffline = err != nil
			session.gatewayReady = err == nil
			if changed && h.requireRelease {
				background = false
				if err != nil && h.e.Hub != nil {
					h.e.Hub.Publish(Event{Type: "ai.catalog"})
				}
			}
		}
		if err != nil {
			h.mu.Unlock()
			return
		}
		// 后台轮询未发生变化时，保留当前报价和客户端选择。
		if background && h.catalog != nil && h.catalog.Source == "cloud" && c.Version != "" &&
			h.catalog.Version == c.Version && h.catalog.BillingLocked == c.BillingLocked &&
			h.catalog.RuntimeMode == c.RuntimeMode && h.catalog.RuntimeRev == c.RuntimeRev && h.catalog.TestAccess == c.TestAccess {
			h.mu.Unlock()
			return
		}
		merged := mergeCatalog(BuiltinCatalog(), c)
		merged.Source = "cloud"
		h.catalog = merged
		h.mu.Unlock()
		if b, err := json.MarshalIndent(c, "", "  "); err == nil && c.RuntimeMode == "" && !c.TestAccess {
			_ = os.WriteFile(h.cachePath(), b, 0o644)
		}
		h.e.Hub.Publish(Event{Type: "ai.catalog"})
	}()
}

func (h *AIHub) fetchCloud() (*AICatalog, error) {
	h.mu.Lock()
	base, tok := h.CloudURL, h.CloudTok
	h.mu.Unlock()
	req, err := http.NewRequest(http.MethodGet, base+gwPrefix+"/ai/catalog", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-store")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := *h.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("云端目录 %d", resp.StatusCode)
	}
	var c AICatalog
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&c); err != nil {
		return nil, err
	}
	if c.RuntimeMode != "" || c.TestAccess {
		c.TestAccess = c.RuntimeMode == "test" && c.RuntimeRev > 0 && tok != "" && c.TestAccess && !c.BillingLocked
		c.BillingLocked = c.BillingLocked || tok == "" || (c.RuntimeMode != "live" && !c.TestAccess)
	}
	return &c, nil
}

// mergeCatalog：云端开通的服务替换同一能力里内置的云端占位服务；本机和 Skill 服务保留。
// 云端目录里没有的占位服务标为「未开通」。
// hasRunner：引擎里有对应实现的云端能力（后台多配了别的也不显示，免得出现点了没反应的卡片）
func hasRunner(capID string) bool {
	switch capID {
	case "agent", "copywrite", "title", "tts", "asr", "translate", "cover", "vision", "sfx":
		return true
	}
	return false
}

func mergeCatalog(base, cloud *AICatalog) *AICatalog {
	base.BillingLocked, base.AgentTurns, base.AgentToolset, base.SpeechMirror = cloud.BillingLocked, cloud.AgentTurns, cloud.AgentToolset, cloud.SpeechMirror
	base.RuntimeRev, base.RuntimeMode, base.TestAccess = cloud.RuntimeRev, cloud.RuntimeMode, cloud.TestAccess
	byCap := map[string][]AIService{}
	order := []AICapability{}
	for _, c := range cloud.Capabilities {
		for _, s := range c.Services {
			s.Cloud, s.Local, s.Skill = true, false, ""
			byCap[c.ID] = append(byCap[c.ID], s)
		}
		order = append(order, c)
	}
	seen := map[string]bool{}
	for ci := range base.Capabilities {
		c := &base.Capabilities[ci]
		seen[c.ID] = true
		keep := []AIService{}
		for _, s := range c.Services {
			if s.Local || s.Skill != "" {
				keep = append(keep, s)
			} else if len(byCap[c.ID]) == 0 {
				s.Reason = "未开通"
				keep = append(keep, s)
			}
		}
		cloudSvcs := byCap[c.ID]
		hasDef := false
		for _, s := range cloudSvcs {
			hasDef = hasDef || s.Default
		}
		if len(cloudSvcs) > 0 {
			// 云端服务排前面并作为默认（一键生成），本机 / Skill 方案作为备选
			if !hasDef {
				cloudSvcs[0].Default = true
			}
			for i := range keep {
				keep[i].Default = false
			}
			keep = append(cloudSvcs, keep...)
		}
		c.Services = keep
	}
	for _, c := range order {
		if !seen[c.ID] && hasRunner(c.ID) {
			c.Services = byCap[c.ID]
			base.Capabilities = append(base.Capabilities, c)
		}
	}
	base.Version = cloud.Version
	return base
}

func (h *AIHub) decorate(c *AICatalog) *AICatalog {
	b, _ := json.Marshal(c)
	var out AICatalog
	_ = json.Unmarshal(b, &out)
	noSpeech := speechReason(h.e.Speech.Status()) // 它也要用 h.mu，先问好
	h.mu.Lock()
	defer h.mu.Unlock()
	logged := h.CloudTok != ""
	if (out.RuntimeRev > 0 || out.TestAccess || out.RuntimeMode == "test") && (c != h.catalog || !logged || h.cloudUser == nil || h.releaseLocked() == nil || !h.release.gatewayReady) {
		out.RuntimeMode, out.RuntimeRev, out.TestAccess, out.BillingLocked = "", 0, false, true
	}
	if out.RuntimeMode != "" {
		out.Version += fmt.Sprintf(":%s:%d:%t", out.RuntimeMode, out.RuntimeRev, out.TestAccess)
	}
	for ci := range out.Capabilities {
		capID := out.Capabilities[ci].ID
		for si := range out.Capabilities[ci].Services {
			s := &out.Capabilities[ci].Services[si]
			if s.FeatureID == "" {
				s.FeatureID = catalog.CutServiceFeatureID(capID, s.Mode, s.ID)
			}
			switch {
			case s.Skill != "":
				s.Available = true
			case s.Local:
				_, ok := h.local[s.ID]
				s.Available = ok
				if !ok {
					s.Reason = "开发中"
				} else if s.ID == localASR {
					s.Reason, s.Available = noSpeech, noSpeech == ""
				}
			case s.Cloud:
				_, ok := h.cloudRun[capID]
				ok = ok || capID == "sfx" || capID == "agent" // 对话改片不走任务，由剪辑台的对话面板调用
				s.Available = logged && ok
				switch {
				case !ok:
					s.Reason = "开发中"
				case !logged:
					s.Reason = "需登录"
				}
			default:
				s.Available = false
				if s.Reason == "" {
					s.Reason = "未开通"
					if !logged {
						s.Reason = "需登录"
					}
				}
			}
		}
	}
	h.applyRelease(&out)
	preferLocalSpeech(&out)
	return &out
}

// preferLocalSpeech：本机能识别时默认用本机，免费；云端识别仍可以选。
func preferLocalSpeech(c *AICatalog) {
	for i := range c.Capabilities {
		list := c.Capabilities[i].Services
		n := slices.IndexFunc(list, func(s AIService) bool { return s.ID == localASR && s.Available })
		if c.Capabilities[i].ID != "asr" || n < 0 {
			continue
		}
		for k := range list {
			list[k].Default = k == n
		}
	}
}

func (h *AIHub) findService(capID, svcID string) (*AIService, error) {
	cat := h.Catalog(false)
	for _, c := range cat.Capabilities {
		if c.ID != capID {
			continue
		}
		for _, s := range c.Services {
			if s.ID == svcID || (svcID == "" && s.Default) {
				cp := s
				return &cp, nil
			}
		}
		return nil, errors.New("该能力下没有这个服务")
	}
	return nil, errors.New("未知 AI 能力")
}

// StartTask 创建任务：本机服务直接执行；云端服务经网关按次扣积分生成，结果直接放进时间线（可撤销、可改、可重新生成）。
func (h *AIHub) StartTask(projectID, capID, svcID string, input json.RawMessage) (*AITask, error) {
	if capID == "sfx" {
		return nil, errors.New("请通过音效面板确认报价后生成")
	}
	svc, err := h.findService(capID, svcID)
	if h.e.cloudLocked() && (err != nil || !svc.Local || svc.Cloud || svc.Skill != "") {
		return nil, errMCPOnly
	}
	if err != nil {
		return nil, err
	}
	if svc.Skill != "" {
		return nil, fmt.Errorf("「%s」由编程工具完成：在已连接花花剪辑 MCP 的 Claude Code / Codex 中发送「复制指令」的内容", svc.Name)
	}
	if !svc.Available {
		if svc.Reason == "需登录" {
			return nil, ErrNeedLogin
		}
		return nil, fmt.Errorf("服务暂不可用：%s", svc.Reason)
	}
	now := time.Now()
	h.mu.Lock()
	h.seq++
	seq := h.seq
	h.mu.Unlock()
	t := &AITask{ID: newID("ai"), Seq: seq, ProjectID: h.e.resolveIDSafe(projectID), Capability: capID, ServiceID: svc.ID, Service: svc.Name,
		Cloud: svc.Cloud, Input: input, Status: "queued", CreatedAt: now, UpdatedAt: now}
	h.mu.Lock()
	h.tasks[t.ID] = t
	h.mu.Unlock()
	h.launch(t)
	return h.Task(t.ID)
}

// launch 开始（或重新开始）一次执行；旧的那次如果还在跑，结果会被丢弃。
func (h *AIHub) launch(t *AITask) {
	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	if c := h.cancels[t.ID]; c != nil {
		c()
	}
	h.cancels[t.ID] = cancel
	t.Runs++
	run := t.Runs
	t.Status, t.Error, t.Progress, t.Stage, t.UpdatedAt = "queued", "", 0, "", time.Now()
	h.seq++
	t.Seq = h.seq
	local := h.local[t.ServiceID]
	runner := h.cloudRun[t.Capability]
	snap := *t
	h.mu.Unlock()
	go h.run(ctx, cancel, t, run, snap, local, runner)
}

// update 只在 run 仍是当前那次执行时生效。
func (h *AIHub) update(t *AITask, run int, fn func(*AITask)) bool {
	unlock := holdLock(&h.mu)
	defer unlock()
	if t.Runs != run || h.tasks[t.ID] != t {
		unlock()
		return false
	}
	fn(t)
	t.UpdatedAt = time.Now()
	h.seq++
	t.Seq = h.seq
	b, _ := json.Marshal(t)
	unlock()
	h.e.Hub.Publish(Event{Type: "ai.task", ProjectID: t.ProjectID, Data: json.RawMessage(b)})
	return true
}

func (h *AIHub) run(ctx context.Context, cancel context.CancelFunc, t *AITask, run int, snap AITask, local LocalRunner, runner CloudRunner) {
	defer cancel()
	h.update(t, run, func(t *AITask) { t.Status = "running" })
	var res json.RawMessage
	var applied []string
	var charged float64
	var err error
	if !snap.Cloud {
		if local == nil {
			err = errors.New("本机服务未实现")
		} else {
			snap.ctx = ctx
			res, err = local(h.e, &snap, func(p float64) { h.update(t, run, func(t *AITask) { t.Progress = p }) })
		}
	} else {
		cr := &cloudRun{h: h, ctx: ctx, task: &snap, stage: func(s string, p float64) {
			h.update(t, run, func(t *AITask) { t.Stage, t.Progress = s, p })
		}}
		_ = json.Unmarshal(snap.Input, &cr.in)
		var out any
		out, applied, err = runner(cr)
		charged = cr.charged
		if err == nil {
			res, _ = json.Marshal(out)
		}
	}
	if ctx.Err() != nil && err != nil {
		// 暂停：网关会把这次冻结的积分全额退回
		h.update(t, run, func(t *AITask) { t.Cost += charged; t.Status, t.Stage = "paused", "已暂停" })
		return
	}
	h.update(t, run, func(t *AITask) {
		t.Cost += charged
		if err != nil {
			t.Status, t.Error, t.Stage = "failed", err.Error(), ""
			return
		}
		t.Status, t.Progress, t.Result, t.Stage = "done", 1, res, ""
		if snap.Cloud {
			t.Applied = applied
		} else {
			t.Applied = snap.Applied
		}
	})
	if snap.Cloud {
		h.mu.Lock()
		delete(h.cancels, t.ID)
		h.mu.Unlock()
	}
}

// Pause 停下正在跑的任务（云端这次的积分全额退回），之后可以「继续」或改参数重新生成。
func (h *AIHub) Pause(id string) (*AITask, error) {
	h.mu.Lock()
	t, ok := h.tasks[id]
	if !ok {
		h.mu.Unlock()
		return nil, errors.New("任务不存在")
	}
	if t.Status != "running" && t.Status != "queued" {
		h.mu.Unlock()
		return nil, errors.New("任务没有在运行")
	}
	if c := h.cancels[id]; c != nil {
		c()
		delete(h.cancels, id)
	}
	t.Runs++ // 丢弃这次执行的结果
	t.Status, t.Stage, t.UpdatedAt = "paused", "已暂停", time.Now()
	h.seq++
	t.Seq = h.seq
	b, _ := json.Marshal(t)
	h.mu.Unlock()
	h.e.Hub.Publish(Event{Type: "ai.task", ProjectID: t.ProjectID, Data: json.RawMessage(b)})
	return h.Task(id)
}

// Rerun 继续 / 重新生成：input 不为空时用新参数（哪里不对改哪里）；上次放进时间线的片段会被新结果替换。
func (h *AIHub) Rerun(id string, input json.RawMessage) (*AITask, error) {
	h.mu.Lock()
	t, ok := h.tasks[id]
	if ok && len(input) > 0 && string(input) != "null" {
		t.Input = input
	}
	h.mu.Unlock()
	if !ok {
		return nil, errors.New("任务不存在")
	}
	if t.Cloud && !h.loggedIn() {
		return nil, ErrNeedLogin
	}
	h.launch(t)
	return h.Task(id)
}

// Dismiss 从列表里移除（正在跑的先停下）。
func (h *AIHub) Dismiss(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tasks[id]
	if !ok {
		return errors.New("任务不存在")
	}
	if c := h.cancels[id]; c != nil {
		c()
		delete(h.cancels, id)
	}
	t.Runs++
	delete(h.tasks, id)
	return nil
}

func (h *AIHub) Tasks(projectID string) []*AITask {
	projectID = h.e.resolveIDSafe(projectID)
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []*AITask{}
	for _, t := range h.tasks {
		if projectID == "" || t.ProjectID == projectID {
			cp := *t
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (h *AIHub) Task(id string) (*AITask, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tasks[id]
	if !ok {
		return nil, errors.New("任务不存在")
	}
	cp := *t
	return &cp, nil
}

func (e *Engine) resolveIDSafe(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resolveID(id)
}

func svc(id, name string, price float64, unit string, tags ...string) AIService {
	return AIService{ID: id, Name: name, Price: price, Unit: unit, Tags: tags}
}

func local(id, name string, tags ...string) AIService {
	s := AIService{ID: id, Name: name, Local: true, Tags: append([]string{"本地"}, tags...)}
	return s
}

func def(s AIService) AIService { s.Default = true; return s }

// skill：由连接到花花剪辑 MCP 的编程工具按 Skill 完成。
func skill(id, name, skillName, prompt string) AIService {
	return AIService{ID: id, Name: name, Skill: skillName, Prompt: prompt, Tags: []string{"Agent"}}
}

// BuiltinCatalog 是没有云端时的默认目录。只列真正有实现的能力：
//   - 本机（免费，引擎里直接跑 FFmpeg）：去停顿、镜头分割、音乐卡点、降噪、响度统一、推拉运镜、LUT 调色
//   - 云端（按次扣积分，具体模型由后台「花花剪辑 AI 路由」配置；后台没配的显示「未开通」）：
//     文案、标题、配音、识别字幕、字幕翻译、AI 封面、画面理解；对话改片 / 粗剪在右侧 AI 对话里
//
// 以前目录里还有配乐、音效、高光、横转竖、画质增强、抠像、去字幕、文稿匹配等，后面没有实现（或只是复制一段指令给外部编程工具），已经去掉；
// 配乐和音效改为左侧「音乐音效」（工具箱音乐音效库 + 洛雪音乐）。
func BuiltinCatalog() *AICatalog {
	return &AICatalog{
		Version: "builtin-2",
		Source:  "builtin",
		Groups: []AIGroup{
			{"agent", "文案"}, {"voice", "声音"}, {"caption", "字幕"}, {"edit", "剪辑"}, {"visual", "画面"}, {"roughcut", "粗剪"},
		},
		Capabilities: []AICapability{
			// 对话改片：剪辑台右侧的 AI 对话（不在左侧 AI 栏显示），每轮按次扣
			{ID: "agent", Name: "对话改片", Icon: "bot", Group: "agent", Services: []AIService{
				def(svc("agent.pro", "花花大脑", 1, "次", "推荐")), svc("agent.fast", "花花大脑 极速", 0.3, "次", "快"),
			}},
			{ID: "copywrite", Name: "文案", Icon: "pen-line", Group: "agent", Services: []AIService{def(svc("copy.std", "爆款文案", 0.5, "次", "推荐"))}},
			{ID: "title", Name: "标题", Icon: "heading", Group: "agent", Services: []AIService{def(svc("title.std", "标题生成", 0.2, "次"))}},

			{ID: "tts", Name: "配音", Icon: "mic", Group: "voice", Services: []AIService{def(svc("tts.emotion", "情感配音", 1, "千字", "推荐")), svc("tts.multi", "多角色配音", 1.5, "千字")}},
			{ID: "loudness", Name: "响度统一", Icon: "gauge", Group: "voice", Services: []AIService{def(local("loudness.local", "响度统一", "免费"))}},
			{ID: "denoise", Name: "人声降噪", Icon: "ear", Group: "voice", Services: []AIService{def(local("denoise.local", "降噪", "免费"))}},

			{ID: "asr", Name: "识别字幕", Icon: "captions", Group: "caption", Services: []AIService{def(local(localASR, "本机识别", "免费")), svc("asr.pro", "云端识别", 0.3, "分钟")}},
			{ID: "translate", Name: "字幕翻译", Icon: "languages", Group: "caption", Services: []AIService{def(svc("translate.std", "多语翻译", 0.2, "千字", "推荐"))}},

			{ID: "autocut", Name: "去停顿", Icon: "scissors", Group: "edit", Services: []AIService{def(local("autocut.local", "去停顿", "免费"))}},
			{ID: "beat", Name: "音乐卡点", Icon: "activity", Group: "edit", Services: []AIService{def(local("beat.local", "节拍卡点", "免费"))}},
			{ID: "scenes", Name: "镜头分割", Icon: "layout-grid", Group: "edit", Services: []AIService{def(local("scenes.local", "镜头分割", "免费"))}},

			{ID: "zoom", Name: "智能运镜", Icon: "zoom-in", Group: "visual", Services: []AIService{def(local("zoom.local", "推拉运镜", "免费"))}},
			{ID: "grade", Name: "智能调色", Icon: "palette", Group: "visual", Services: []AIService{def(local("grade.local", "LUT 调色", "免费"))}},
			{ID: "vision", Name: "画面理解", Icon: "eye", Group: "visual", Services: []AIService{def(svc("vision.std", "镜头描述", 0.05, "张", "推荐"))}},
			{ID: "cover", Name: "封面", Icon: "image", Group: "visual", Services: []AIService{def(svc("cover.std", "AI 封面", 0.5, "张", "推荐"))}},
			// 粗剪的剪法：在右侧 AI 对话 →「粗剪」里显示，不在左侧 AI 栏。背后是内置 Skill（对应关系见 roughcut_skills.go），
			// 目前本机运行、测试期不收费；正式价格由后台目录下发（服务 ID 不变）。
			{ID: "roughcut", Name: "粗剪", Icon: "wand", Group: "roughcut", Services: []AIService{
				def(local("rc.quickcut", "花花快剪", "测试")), local("rc.polish", "声音精修", "测试"),
				local("rc.subs", "逐字字幕", "测试"), local("rc.check", "成片体检", "测试")}},
		},
	}
}
