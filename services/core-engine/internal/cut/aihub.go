package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// AIService 是前端能看到的全部信息：没有厂商、Base URL、Key、模型串。
// 服务 → 真实渠道 的映射、上下架、价格都在后端（站长后台）控制。
type AIService struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Tags      []string `json:"tags,omitempty"` // 推荐 / 快 / 省 / 高清 / 本地
	Price     float64  `json:"price"`          // 花花币 / 单位，0 = 免费
	Unit      string   `json:"unit,omitempty"` // 次 / 分钟 / 千字
	ETA       string   `json:"eta,omitempty"`
	Local     bool     `json:"local,omitempty"` // 本机运行，离线可用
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
	Input      json.RawMessage `json:"input,omitempty"`
	Status     string          `json:"status"` // queued | running | done | failed
	Progress   float64         `json:"progress"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
}

// LocalRunner 是本机实现的服务（如本地 TTS、本地字幕识别、响度统一）。
type LocalRunner func(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error)

type AIHub struct {
	e        *Engine
	mu       sync.Mutex
	catalog  *AICatalog
	tasks    map[string]*AITask
	local    map[string]LocalRunner // key: serviceId
	CloudURL string                 // 云端 core-engine 地址（登录后由宿主注入）
	CloudTok string
	client   *http.Client
}

func NewAIHub(e *Engine) *AIHub {
	h := &AIHub{e: e, tasks: map[string]*AITask{}, local: map[string]LocalRunner{}, client: &http.Client{Timeout: 15 * time.Second}}
	h.CloudURL = strings.TrimRight(os.Getenv("HUAHUA_CUT_CLOUD_URL"), "/")
	h.CloudTok = os.Getenv("HUAHUA_CUT_CLOUD_TOKEN")
	return h
}

func (h *AIHub) RegisterLocal(serviceID string, r LocalRunner) {
	h.mu.Lock()
	h.local[serviceID] = r
	h.mu.Unlock()
}

func (h *AIHub) cachePath() string { return filepath.Join(h.e.DataDir, "ai-catalog.json") }

// Catalog：优先云端下发（并缓存），离线时用缓存，再退回内置目录。
// 本机服务按是否已实现标注可用；云端服务在未登录 / 离线时置灰。
func (h *AIHub) Catalog(refresh bool) *AICatalog {
	h.mu.Lock()
	cur := h.catalog
	h.mu.Unlock()
	if cur != nil && !refresh {
		return h.decorate(cur)
	}
	var cat *AICatalog
	if h.CloudURL != "" {
		if c, err := h.fetchCloud(); err == nil {
			cat = c
			cat.Source = "cloud"
			if b, err := json.MarshalIndent(c, "", "  "); err == nil {
				_ = os.WriteFile(h.cachePath(), b, 0o644)
			}
		}
	}
	if cat == nil {
		if b, err := os.ReadFile(h.cachePath()); err == nil {
			var c AICatalog
			if json.Unmarshal(b, &c) == nil && len(c.Capabilities) > 0 {
				c.Source = "cache"
				cat = &c
			}
		}
	}
	if cat == nil {
		cat = BuiltinCatalog()
	}
	h.mu.Lock()
	h.catalog = cat
	h.mu.Unlock()
	return h.decorate(cat)
}

func (h *AIHub) fetchCloud() (*AICatalog, error) {
	req, _ := http.NewRequest(http.MethodGet, h.CloudURL+"/api/v1/cut/ai/catalog", nil)
	if h.CloudTok != "" {
		req.Header.Set("Authorization", "Bearer "+h.CloudTok)
	}
	resp, err := h.client.Do(req)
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
	return &c, nil
}

func (h *AIHub) decorate(c *AICatalog) *AICatalog {
	b, _ := json.Marshal(c)
	var out AICatalog
	_ = json.Unmarshal(b, &out)
	h.mu.Lock()
	defer h.mu.Unlock()
	online := h.CloudURL != "" && out.Source == "cloud"
	for ci := range out.Capabilities {
		for si := range out.Capabilities[ci].Services {
			s := &out.Capabilities[ci].Services[si]
			if s.Skill != "" {
				s.Available = true
			} else if s.Local {
				_, ok := h.local[s.ID]
				s.Available = ok
				if !ok {
					s.Reason = "开发中"
				}
			} else if !online {
				s.Available = false
				s.Reason = "需登录"
			}
		}
	}
	return &out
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

// StartTask 创建任务：本机服务直接执行；云端服务转发到后端网关，由后端决定真实渠道与计费。
func (h *AIHub) StartTask(projectID, capID, svcID string, input json.RawMessage) (*AITask, error) {
	svc, err := h.findService(capID, svcID)
	if err != nil {
		return nil, err
	}
	if svc.Skill != "" {
		return nil, fmt.Errorf("「%s」由编程工具完成：在 Claude Code / Codex 中使用 %s skill（已连接花花剪辑 MCP 即可）", svc.Name, svc.Skill)
	}
	if !svc.Available {
		return nil, fmt.Errorf("服务暂不可用：%s", svc.Reason)
	}
	t := &AITask{ID: newID("ai"), ProjectID: h.e.resolveIDSafe(projectID), Capability: capID, ServiceID: svc.ID, Input: input, Status: "queued", CreatedAt: time.Now()}
	h.mu.Lock()
	h.tasks[t.ID] = t
	runner := h.local[svc.ID]
	h.mu.Unlock()
	go h.run(t, svc, runner)
	return h.Task(t.ID)
}

func (h *AIHub) update(t *AITask, fn func(*AITask)) {
	h.mu.Lock()
	fn(t)
	b, _ := json.Marshal(t)
	h.mu.Unlock()
	h.e.Hub.Publish(Event{Type: "ai.task", ProjectID: t.ProjectID, Data: json.RawMessage(b)})
}

func (h *AIHub) run(t *AITask, svc *AIService, runner LocalRunner) {
	h.update(t, func(t *AITask) { t.Status = "running" })
	var res json.RawMessage
	var err error
	if svc.Local && runner != nil {
		res, err = runner(h.e, t, func(p float64) { h.update(t, func(t *AITask) { t.Progress = p }) })
	} else {
		res, err = h.runCloud(t)
	}
	h.update(t, func(t *AITask) {
		if err != nil {
			t.Status, t.Error = "failed", err.Error()
			return
		}
		t.Status, t.Progress, t.Result = "done", 1, res
	})
}

func (h *AIHub) runCloud(t *AITask) (json.RawMessage, error) {
	if h.CloudURL == "" {
		return nil, errors.New("未连接花花云端")
	}
	body, _ := json.Marshal(map[string]any{"capability": t.Capability, "serviceId": t.ServiceID, "input": t.Input})
	req, _ := http.NewRequest(http.MethodPost, h.CloudURL+"/api/v1/cut/ai/run", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if h.CloudTok != "" {
		req.Header.Set("Authorization", "Bearer "+h.CloudTok)
	}
	cl := &http.Client{Timeout: 30 * time.Minute}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("云端返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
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
	return AIService{ID: id, Name: name, Skill: skillName, Prompt: prompt, Tags: []string{"Skill"}}
}

// BuiltinCatalog 是没有云端时的默认目录（与 AIYOUMOVIE 能力对齐，并加入花花已有能力；不含文生视频 / 图生视频）。
func BuiltinCatalog() *AICatalog {
	return &AICatalog{
		Version: "builtin-1",
		Source:  "builtin",
		Groups: []AIGroup{
			{"agent", "Agent"}, {"voice", "声音"}, {"caption", "字幕"}, {"edit", "剪辑"}, {"visual", "画面"},
		},
		Capabilities: []AICapability{
			// Agent：大模型 = 剪辑大脑（编程能力），驱动 MCP 工具出计划、多光标执行
			{ID: "agent", Name: "剪辑 Agent", Icon: "bot", Group: "agent", Services: []AIService{
				def(svc("agent.pro", "花花大脑 Pro", 2, "千字", "推荐")), svc("agent.fast", "花花大脑 极速", 0.5, "千字", "快"), svc("agent.long", "花花大脑 长文", 1, "千字", "长上下文"),
			}},
			{ID: "copywrite", Name: "文案", Icon: "pen-line", Group: "agent", Services: []AIService{def(svc("copy.std", "爆款文案", 0.5, "次", "推荐"))}},
			{ID: "title", Name: "标题", Icon: "heading", Group: "agent", Services: []AIService{def(svc("title.std", "标题生成", 0.2, "次"))}},

			{ID: "tts", Name: "配音", Icon: "mic", Group: "voice", Services: []AIService{
				def(skill("tts.skill", "Agent 配音", "huahua-cut-voiceover", "用 huahua-cut-voiceover skill，为花花剪辑当前草稿配音并生成同步字幕。文案：\n")), svc("tts.emotion", "情感配音", 1, "千字", "推荐"), svc("tts.multi", "多角色配音", 1.5, "千字"), svc("tts.clone", "声音复刻", 5, "次", "高清"),
			}},
			{ID: "bgm", Name: "配乐", Icon: "music", Group: "voice", Services: []AIService{def(local("bgm.library", "音乐库", "免费")), svc("bgm.recommend", "智能配乐", 0.2, "次", "推荐")}},
			{ID: "sfx", Name: "音效", Icon: "audio-waveform", Group: "voice", Services: []AIService{def(local("sfx.library", "音效库", "免费"))}},
			{ID: "loudness", Name: "响度统一", Icon: "gauge", Group: "voice", Services: []AIService{def(local("loudness.local", "响度统一", "免费"))}},
			{ID: "denoise", Name: "人声降噪", Icon: "ear", Group: "voice", Services: []AIService{def(local("denoise.local", "降噪", "免费")), svc("denoise.pro", "人声分离", 0.5, "分钟", "高清")}},

			{ID: "asr", Name: "识别字幕", Icon: "captions", Group: "caption", Services: []AIService{
				def(skill("asr.skill", "Agent 识别", "huahua-cut-captions", "用 huahua-cut-captions skill，识别花花剪辑当前草稿的人声并生成字幕。")), svc("asr.pro", "精准识别", 0.3, "分钟", "推荐"),
			}},
			{ID: "align", Name: "文稿匹配", Icon: "text-search", Group: "caption", Services: []AIService{def(skill("align.skill", "Agent 匹配", "huahua-cut-script-align", "用 huahua-cut-script-align skill，把下面的文稿按人声匹配成花花剪辑当前草稿的字幕。文稿：\n")), svc("align.pro", "精准匹配", 0.2, "分钟")}},
			{ID: "translate", Name: "字幕翻译", Icon: "languages", Group: "caption", Services: []AIService{def(svc("translate.std", "多语翻译", 0.2, "千字", "推荐"))}},

			{ID: "autocut", Name: "智能剪口播", Icon: "scissors", Group: "edit", Services: []AIService{def(local("autocut.local", "去停顿", "免费")), svc("autocut.pro", "去口误重复", 0.5, "分钟", "推荐")}},
			{ID: "highlights", Name: "高光片段", Icon: "sparkles", Group: "edit", Services: []AIService{def(svc("highlights.std", "高光提取", 0.5, "分钟", "推荐"))}},
			{ID: "beat", Name: "音乐卡点", Icon: "activity", Group: "edit", Services: []AIService{def(local("beat.local", "节拍卡点", "免费"))}},
			{ID: "scenes", Name: "镜头分割", Icon: "layout-grid", Group: "edit", Services: []AIService{def(local("scenes.local", "镜头分割", "免费")), svc("scenes.tag", "场景识别", 0.2, "分钟")}},
			{ID: "oneclick", Name: "一键成片", Icon: "wand", Group: "edit", Services: []AIService{def(svc("oneclick.std", "一键成片", 3, "次", "推荐"))}},

			{ID: "reframe", Name: "智能横转竖", Icon: "smartphone", Group: "visual", Services: []AIService{def(svc("reframe.std", "主体跟随", 0.5, "分钟", "推荐"))}},
			{ID: "zoom", Name: "智能运镜", Icon: "zoom-in", Group: "visual", Services: []AIService{def(local("zoom.local", "推拉运镜", "免费"))}},
			{ID: "grade", Name: "智能调色", Icon: "palette", Group: "visual", Services: []AIService{def(local("grade.local", "LUT 调色", "免费")), svc("grade.ai", "AI 匹配色调", 0.3, "次")}},
			{ID: "upscale", Name: "画质增强", Icon: "scan", Group: "visual", Services: []AIService{def(svc("upscale.2k", "超清 2K", 1, "分钟", "推荐")), svc("upscale.4k", "超清 4K", 2, "分钟", "高清")}},
			{ID: "matting", Name: "智能抠像", Icon: "user-round", Group: "visual", Services: []AIService{def(svc("matting.std", "人像抠像", 0.5, "分钟", "推荐"))}},
			{ID: "desub", Name: "去字幕", Icon: "eraser", Group: "visual", Services: []AIService{def(svc("desub.std", "去字幕", 1, "分钟", "推荐"))}},
			{ID: "cover", Name: "封面", Icon: "image", Group: "visual", Services: []AIService{def(svc("cover.std", "AI 封面", 0.5, "张", "推荐"))}},
		},
	}
}
