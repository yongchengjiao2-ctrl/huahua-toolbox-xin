// Package cutgw 是花花剪辑的 AI 网关：OpenAI 兼容接口，背后接第三方按次付费 API，
// 每次调用按后台设定的单价从用户积分里扣（先冻结，成功结算，失败或取消全额退回）。
//
// 端点（前缀 /api/v1/cut）：
//
//	GET  /v1/models                   已开通的服务与单价
//	POST /v1/chat/completions         文案、标题、翻译、画面理解、对话改片（支持 stream；按「张」计价的服务按图片数扣；
//	                                  对话改片带 X-Huahua-Turn 时同一轮只扣一次）
//	POST /v1/images/generations       AI 图片 / 封面
//	POST /v1/audio/speech             配音
//	POST /v1/audio/transcriptions     识别字幕（multipart）
//	GET  /v1/balance                  积分余额
//	GET  /ai/catalog                  花花剪辑的服务目录（卡片上的「x 积分 / 次」）
//	GET|PUT /admin/routes, DELETE /admin/routes/{id}   后台录入第三方 API（仅管理员）
//
// 调用时 model 填服务 ID（如 tts.std）；不填则用该类的默认服务。上游地址、Key、真实模型名不会返回给客户端。
package cutgw

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/sfxseed"
)

const Prefix = "/api/v1/cut"

type RouteOptions struct {
	Locked       bool
	AllowMockSFX bool
	// Sound replaces the Seed Audio request in tests. Nil sends the real one.
	Sound   func(context.Context, sfxseed.Input) (sfxseed.Result, error)
	Preview bool
	// ResolveUser 从请求里认出登录用户（JWT）；admin 决定能否改后台路由。
	ResolveUser func(r *http.Request) (userID string, admin bool, ok bool)
	Billing     Billing
	Client      *http.Client
}

func (g *Gateway) MCPOnly() bool { return g != nil && g.mcpOnly }

// lockedReads 是云端锁定后站长后台仍可查看的历史配置。逐个核对过：GET 只读本地文件或内存，
// 不写盘、不解密、不返回密钥、不访问供应商，也不触发结算。后面照常走管理员鉴权。
// 新增路径前先确认同样成立；/admin/sfx/* 的 GET 会建立任务库，所以不在内。
var lockedReads = map[string]bool{
	"/admin-ui/":              true, // 静态页面，不含数据
	"/admin/channels":         true,
	"/admin/routes":           true,
	"/admin/route-health":     true, // GET 只列上次的检测结果；检测本身是 POST
	"/admin/workflows":        true,
	"/admin/edit-skills":      true,
	"/admin/skill-usage":      true,
	"/admin/speech":           true,
	"/admin/connectors":       true,
	"/admin/connectors/usage": true,
}

type Gateway struct {
	mcpOnly    bool
	dialogOnly bool
	runtime    *runtimeGate
	releases   *catalog.Registry
	skillUsage func(context.Context) ([]skillUsageItem, error)
	CanvasRows func() []json.RawMessage
	TaskRows   func() ([]json.RawMessage, error)
	// UserTasks lists one public receipt per published task of a single user.
	UserTasks func(userID string) []json.RawMessage
	reportMu  sync.Mutex
	sfx       sfxQueue
	store     *Store
	opt       RouteOptions
	client    *http.Client

	usageMu sync.Mutex
	turnMu  sync.Mutex
	turns   map[turnKey]*turnUse
}

// 「对话改片」按轮计费：一轮对话里模型可能要来回调用几次（读时间线、改计划），
// 客户端在同一轮的每次请求上带相同的 X-Huahua-Turn，只有第一次成功的调用扣费。
const (
	turnTTL      = 15 * time.Minute
	turnMaxCalls = 12
)

type turnKey struct{ user, team, route, turn string }
type turnUse struct {
	at      time.Time
	calls   int
	busy    chan struct{}
	pending bool
}

// Only the first billable request needs a gate. Waiters retry the eligibility
// check after a refund, or share the paid turn after confirmed settlement.
func (g *Gateway) beginTurn(ctx context.Context, key turnKey) (free bool, finish func(string), err error) {
	for {
		if err := ctx.Err(); err != nil {
			return false, nil, err
		}
		g.turnMu.Lock()
		u := g.turns[key]
		if u != nil && u.busy != nil {
			done := u.busy
			g.turnMu.Unlock()
			select {
			case <-ctx.Done():
				return false, nil, ctx.Err()
			case <-done:
				continue
			}
		}
		if u != nil && time.Since(u.at) <= turnTTL {
			if u.pending {
				g.turnMu.Unlock()
				return false, nil, errors.New("turn settlement pending")
			}
			if u.calls < turnMaxCalls {
				u.calls++
				g.turnMu.Unlock()
				return true, nil, nil
			}
		}
		if g.turns == nil {
			g.turns = make(map[turnKey]*turnUse)
		}
		for k, v := range g.turns {
			if v.busy == nil && time.Since(v.at) > turnTTL {
				delete(g.turns, k)
			}
		}
		u = &turnUse{busy: make(chan struct{})}
		g.turns[key] = u
		g.turnMu.Unlock()
		return false, func(status string) {
			g.turnMu.Lock()
			defer g.turnMu.Unlock()
			close(u.busy)
			u.busy = nil
			if status == "charged" || status == "pending" {
				u.at = time.Now()
				u.calls = 1
				u.pending = status == "pending"
			} else {
				delete(g.turns, key)
			}
		}, nil
	}
}

func New(store *Store, opt RouteOptions) *Gateway {
	c := opt.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Minute}
	}
	store.rejectMockSFX.Store(!opt.AllowMockSFX)
	return &Gateway{store: store, opt: opt, client: c}
}

func (g *Gateway) Store() *Store { return g.store }

// RegisterRoutes 挂到 core-engine 的 mux 上。
func (g *Gateway) RegisterRoutes(mux *http.ServeMux) { mux.Handle(Prefix+"/", g) }

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, Prefix)
	// Deny by default, including admin probes that can incur supplier costs.
	if g.MCPOnly() {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Huahua-Billing", "uncharged")
		if g.dialogOnly && (p == "/admin/runtime-mode" || p == "/admin/runtime-users") {
			g.serveAdmin(w, r, strings.TrimPrefix(p, "/admin"))
			return
		}
		if r.Method == "GET" {
			switch p {
			case "/ai/catalog":
				uid, _, ok := g.user(r)
				if !ok {
					uid = ""
				}
				stamp, allowed := g.DialogRuntime(uid)
				w.Header().Add("Vary", "Authorization")
				writeJSON(w, 200, map[string]any{"version": "mcp-only", "source": "cloud", "agentTurns": false, "billingLocked": true, "runtimeMode": stamp.Mode, "runtimeRev": stamp.Rev, "dialogOnly": g.dialogOnly, "testAccess": stamp.Mode == "test" && allowed, "capabilities": []any{}, "groups": []any{}})
				return
			case "/v1/balance", "/v1/models", "/v1/receipts", "/admin/operations", "/admin/runtime-mode":
			// Continue through the original authorization checks.
			default:
				if !lockedReads[p] {
					apiError(w, 403, "billing_locked", "旧版云端剪辑通道已关闭")
					return
				}
			}
		} else {
			apiError(w, 403, "billing_locked", "旧版云端剪辑通道已关闭，本次未扣费")
			return
		}
	}
	if p == "/admin-ui/" && r.Method == "GET" {
		Console(w, r)
		return
	}
	if p == "/edit-skills" && r.Method == http.MethodGet {
		g.editSkills(w, r, false)
		return
	}
	if p == "/ai/catalog" && r.Method == http.MethodGet {
		uid, _, ok := g.user(r)
		if !ok {
			uid = ""
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Authorization")
		writeJSON(w, 200, g.catalogFor(uid))
		return
	}
	if strings.HasPrefix(p, "/admin/") {
		g.serveAdmin(w, r, strings.TrimPrefix(p, "/admin"))
		return
	}
	if !strings.HasPrefix(p, "/v1/") {
		apiError(w, 404, "not_found", "没有这个接口")
		return
	}
	uid, _, ok := g.user(r)
	if !ok {
		apiError(w, 401, "unauthorized", "请先登录花花账号")
		return
	}
	if p == "/v1/receipts" && r.Method == http.MethodGet {
		g.receipts(w, uid)
		return
	}
	if g.legacyLocked() && p != "/v1/models" && p != "/v1/balance" {
		w.Header().Set("X-Huahua-Billing", "uncharged")
		apiError(w, 403, "billing_locked", "站长还没有开放收费功能，本次未扣费")
		return
	}
	team := strings.TrimSpace(r.Header.Get("X-Huahua-Team-Id"))
	switch p = strings.TrimPrefix(p, "/v1"); {
	case strings.HasPrefix(p, "/sfx/"):
		g.serveSFX(w, r, p, uid, team)
	case p == "/models" && r.Method == http.MethodGet:
		g.models(w)
	case p == "/balance" && r.Method == http.MethodGet:
		m, err := g.opt.Billing.Balance(uid)
		if err != nil {
			apiError(w, 500, "balance_error", err.Error())
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"userId": uid, "points": points(m), "micros": m})
	case p == "/chat/completions" && r.Method == http.MethodPost:
		g.chat(w, r, uid, team)
	case p == "/images/generations" && r.Method == http.MethodPost:
		g.images(w, r, uid, team)
	case p == "/audio/speech" && r.Method == http.MethodPost:
		g.speech(w, r, uid, team)
	case p == "/audio/transcriptions" && r.Method == http.MethodPost:
		g.transcribe(w, r, uid, team)
	default:
		apiError(w, 404, "unsupported_endpoint", "暂不支持："+p)
	}
}

func (g *Gateway) user(r *http.Request) (string, bool, bool) {
	if g.opt.ResolveUser == nil {
		return "", false, false
	}
	uid, admin, ok := g.opt.ResolveUser(r)
	return uid, admin, ok && uid != ""
}

// ---------- 计费 ----------

type charge struct {
	g                         *Gateway
	uid                       string
	team                      string
	scene                     string
	id                        string
	base                      int64 // 未打折
	reserved                  int64 // 实际冻结（已打折）
	done                      bool
	status                    string
	billing, receipt, extraID string
	paid                      int64
	attempted, success        bool
	rt                        Route
	units                     float64
	header                    http.Header
}

// reserve 冻结 price × units；失败时已写好 402。
func (g *Gateway) reserve(w http.ResponseWriter, uid, team string, rt Route, units float64) (*charge, bool) {
	if g.legacyLocked() {
		apiError(w, 403, "billing_locked", "未开放直接调用，未扣费")
		return nil, false
	}
	estimate := math.Round(float64(rt.priceMicros()) * units)
	if math.IsNaN(estimate) || estimate < 0 || estimate >= float64(math.MaxInt64) {
		apiError(w, 400, "invalid_amount", "计费数量超出范围，未扣费")
		return nil, false
	}
	base := int64(estimate)
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		apiError(w, 500, "receipt_error", "无法创建回执，未扣费")
		return nil, false
	}
	c := &charge{g: g, uid: uid, team: team, scene: "cut_" + rt.Kind, base: base, rt: rt, units: units, receipt: hex.EncodeToString(key[:]), header: w.Header()}
	c.header.Set("X-Huahua-Receipt", c.receipt)
	c.header.Set("X-Huahua-Billing", "pending")
	if base > 0 {
		id, reserved, payer, err := reservePayer(g.opt.Billing, uid, team, c.scene, base)
		c.team = payer
		if err != nil {
			c.finish("uncharged", "未扣费")
			apiError(w, http.StatusPaymentRequired, "insufficient_quota", "积分不足或无法预授权，未扣费")
			return nil, false
		}
		c.id, c.reserved = id, reserved
	}
	c.attempted = true
	return c, true
}

func (c *charge) finish(billing, status string) {
	c.billing, c.status = billing, status
	c.header.Set("X-Huahua-Billing", billing)
	if c.paid > 0 {
		c.header.Set("X-Huahua-Charged", fmtPoints(c.paid))
	}
	if err := c.g.logUsage(c); err != nil {
		c.header.Set("X-Huahua-Receipt-Status", "unavailable")
		log.Printf("cutgw: receipt %s not saved: %v", c.receipt, err)
	}
}

// Actual consumption may exceed the original estimate. Keep confirmed and pending charges separate.
func (c *charge) settle(ratio float64) {
	if c == nil || c.done {
		return
	}
	c.done, c.success = true, true

	if ratio <= 0 {
		ratio = 1
	}
	c.units *= ratio
	if c.id == "" {
		c.finish("uncharged", "未扣费")
		return
	}
	actual := int64(math.Round(float64(c.reserved) * math.Min(1, ratio)))
	if err := c.g.opt.Billing.Settle(c.id, actual); err != nil {
		c.finish("pending", "结算待核对")
		return
	}
	c.paid = actual
	// HC-28：冻结额为 0 说明开始时不收费，中途打开收费也不补扣。
	if ratio > 1 && c.reserved > 0 {
		extra := int64(math.Round(float64(c.base) * (ratio - 1)))
		if extra > 0 {
			id, got, payer, err := reservePayer(c.g.opt.Billing, c.uid, c.team, c.scene, extra)
			if err != nil {
				c.finish("pending", "补扣失败，已扣部分待核对")
				return
			}
			c.extraID = id
			if payer != c.team {
				if c.g.opt.Billing.Refund(id, "补扣账户变更") != nil {
					c.finish("pending", "补扣账户变更，退款待核对")
				} else {
					c.finish("pending", "补扣账户变更，差额未扣")
				}
				return
			}
			c.reserved += got
			if err := c.g.opt.Billing.Settle(id, got); err != nil {
				c.finish("pending", "补扣结算待核对")
				return
			}
			c.paid += got
		}
	}
	if c.paid == 0 {
		c.finish("uncharged", "未扣费")
		return
	}
	c.finish("charged", "已结算")
}
func (c *charge) refund(reason string) {
	if c == nil || c.done {
		return
	}
	c.done = true
	if c.id == "" {
		c.finish("uncharged", "未扣费")
		return
	}
	if err := c.g.opt.Billing.Refund(c.id, reason); err != nil {
		c.finish("pending", "退款待核对")
		return
	}
	c.finish("refunded", "已退款")
}
func (c *charge) notice() string {
	if c.billing == "refunded" {
		return "积分已退回"
	}
	return c.status
}

func (g *Gateway) setBalance(w http.ResponseWriter, uid string) {
	if m, err := g.opt.Billing.Balance(uid); err == nil {
		w.Header().Set("X-Huahua-Balance", fmtPoints(m))
	}
}

// ---------- 上游 ----------

func (g *Gateway) upstream(ctx context.Context, rt Route, key, path, ctype string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rt.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", ctype)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if rt.Provider == "a6" {
		if rt.BaseURL != a6Base || path != "/chat/completions" {
			return nil, errors.New("invalid provider")
		}
		if g.opt.Preview {
			return previewResponse(rt, body), nil
		}
		if key == "" {
			return nil, errors.New("missing provider credential")
		}
		client := a6Client()
		if g.opt.Client != nil {
			client.Transport = g.opt.Client.Transport
		}
		return client.Do(req)
	}
	client := *g.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

// upstreamFailed 退款并把上游错误转成不泄露地址 / Key 的提示。
func upstreamFailed(w http.ResponseWriter, c *charge, resp *http.Response, err error, key string) {
	if err != nil {
		c.refund("上游连接失败")
		if errors.Is(err, context.Canceled) {
			apiError(w, 499, "cancelled", "已取消，"+c.notice())
			return
		}
		apiError(w, 502, "upstream_network_error", "服务暂时连不上，"+c.notice())
		return
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	c.refund(fmt.Sprintf("上游 HTTP %d", resp.StatusCode))
	msg := ""
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		msg = e.Error.Message
	}
	low := strings.ToLower(msg)
	if msg == "" || strings.Contains(low, "http") || strings.Contains(low, "sk-") || (key != "" && strings.Contains(msg, key)) || strings.Contains(low, "api key") || strings.Contains(low, "apikey") {
		msg = "服务返回错误"
	}
	status := resp.StatusCode
	if status == 401 || status == 403 || status == 402 || status == 429 || status >= 500 {
		if status == 429 {
			msg = "服务繁忙，请稍后再试"
		}
		status = 502
	}
	apiError(w, status, "upstream_error", fmt.Sprintf("%s（HTTP %d），%s", msg, resp.StatusCode, c.notice()))
}

func (g *Gateway) resolve(w http.ResponseWriter, kind, model string) (Route, string, bool) {
	rt, key, err := g.store.pinRoute(kind, model)
	if err != nil {
		apiError(w, 404, "model_not_found", err.Error())
		return rt, "", false
	}
	return rt, key, true
}

func unitsByChars(rt Route, n int) float64 {
	if rt.Unit == UnitKChars {
		return math.Max(1, math.Ceil(float64(n)/1000))
	}
	return 1
}

// ---------- chat ----------

func (g *Gateway) chat(w http.ResponseWriter, r *http.Request, uid, team string) {
	var body map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&body); err != nil || body == nil {
		apiError(w, 400, "invalid_json", "请求 JSON 无效")
		return
	}
	model, _ := body["model"].(string)
	rt, key, ok := g.resolve(w, KindChat, model)
	if !ok {
		return
	}
	defer g.store.unpinRoute(rt.ID)
	msgs, _ := body["messages"].([]any)
	if rt.Provider == "a6" {
		if expected := r.Header.Get("X-Cut-Expected-Price"); expected != "" && expected != strconv.FormatInt(rt.priceMicros(), 10) {
			apiError(w, 409, "price_changed", "后台价格已变动，请重新报价")
			return
		}
		if !g.opt.Preview && key == "" {
			apiError(w, 503, "not_ready", "模型尚未配置密钥")
			return
		}
		if !allowedChat(rt, body, msgs) {
			apiError(w, 400, "invalid_chat", "模型能力或请求格式不匹配")
			return
		}
	}
	text := messagesText(msgs)
	if strings.TrimSpace(text) == "" {
		apiError(w, 400, "empty_messages", "messages 不能为空")
		return
	}
	body["model"] = rt.Model
	stream, _ := body["stream"].(bool)
	units := unitsByChars(rt, utf8.RuneCountInString(text))
	if rt.Unit == UnitImage { // 画面理解：按发来的图片张数计费
		units = math.Max(1, float64(messagesImages(msgs)))
	}
	var c *charge
	if turn := strings.TrimSpace(r.Header.Get("X-Huahua-Turn")); turn != "" && rt.Capability == "agent" && rt.Provider != "a6" {
		if len(turn) > 80 {
			turn = digest(turn)
		}
		free, finish, err := g.beginTurn(r.Context(), turnKey{uid, team, rt.ID, turn})
		if err != nil {
			if r.Context().Err() != nil {
				apiError(w, 499, "cancelled", "已取消")
			} else {
				apiError(w, 409, "billing_pending", "本轮账单待核对")
			}
			return
		}
		if free {
			units = 0
		} else {
			defer func() {
				status := ""
				if c != nil {
					status = c.billing
				}
				finish(status)
			}()
		}
	}
	c, ok = g.reserve(w, uid, team, rt, units)
	if !ok {
		return
	}
	payload, _ := json.Marshal(body)
	resp, err := g.upstream(r.Context(), rt, key, "/chat/completions", "application/json", payload)
	if err != nil || resp.StatusCode/100 != 2 {
		if resp != nil {
			defer resp.Body.Close()
		}
		if rt.Provider == "a6" {
			w.Header().Del("X-Huahua-Charged")
			c.refund("模型请求失败")
			apiError(w, 502, "a6_error", "模型请求失败，"+c.notice())
			return
		}
		upstreamFailed(w, c, resp, err, key)
		return
	}
	defer resp.Body.Close()
	if stream {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Trailer", "X-Huahua-Billing, X-Huahua-Charged")
		w.WriteHeader(200)
		fl, _ := w.(http.Flusher)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(nil, 4<<20)
		hasContent, complete := false, false
		for scanner.Scan() {
			line := scanner.Bytes()
			if bytes.HasPrefix(line, []byte("data:")) {
				payload := bytes.TrimSpace(line[5:])
				if string(payload) == "[DONE]" {
					complete = true
				} else {
					var event struct {
						Error   json.RawMessage
						Choices []struct {
							Delta struct {
								Content   string
								ToolCalls []json.RawMessage
							}
						}
					}
					if json.Unmarshal(payload, &event) != nil || len(event.Error) > 0 && string(event.Error) != "null" {
						c.refund("流式响应无效")
						return
					}
					for _, part := range event.Choices {
						if part.Delta.Content != "" || len(part.Delta.ToolCalls) > 0 {
							hasContent = true
						}
					}
					line = append([]byte("data: "), renameModel(payload, rt.ID)...)
				}
			}
			if _, err := w.Write(append(line, 10)); err != nil {
				c.refund("流式连接断开")
				return
			}
			if fl != nil && len(line) == 0 {
				fl.Flush()
			}
		}
		if scanner.Err() != nil || !hasContent || !complete {
			c.refund("流式响应未完成")
			return
		}
		c.settle(1)
		return
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		upstreamFailed(w, c, nil, err, key)
		return
	}
	if !validChatReply(out) {
		c.refund("模型响应无效")
		w.Header().Del("X-Huahua-Charged")
		apiError(w, 502, "invalid_answer", "模型未返回有效结果，"+c.notice())
		return
	}
	c.settle(1)
	g.setBalance(w, uid)
	writeRaw(w, "application/json; charset=utf-8", renameModel(out, rt.ID))
}

func messagesText(msgs []any) string {
	var sb strings.Builder
	for _, it := range msgs {
		m, _ := it.(map[string]any)
		switch c := m["content"].(type) {
		case string:
			sb.WriteString(c)
		case []any:
			for _, b := range c {
				if bm, ok := b.(map[string]any); ok {
					if t, ok := bm["text"].(string); ok {
						sb.WriteString(t)
					}
				}
			}
		}
	}
	return sb.String()
}

// messagesImages 数 messages 里 image_url 的张数。
func messagesImages(msgs []any) int {
	n := 0
	for _, it := range msgs {
		m, _ := it.(map[string]any)
		if c, ok := m["content"].([]any); ok {
			for _, b := range c {
				if bm, ok := b.(map[string]any); ok && bm["type"] == "image_url" {
					n++
				}
			}
		}
	}
	return n
}

func renameModel(b []byte, id string) []byte {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return b
	}
	if _, ok := m["model"]; ok {
		m["model"] = id
	}
	out, err := json.Marshal(m)
	if err != nil {
		return b
	}
	return out
}

// ---------- images ----------

func (g *Gateway) images(w http.ResponseWriter, r *http.Request, uid, team string) {
	var body map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&body); err != nil || body == nil {
		apiError(w, 400, "invalid_json", "请求 JSON 无效")
		return
	}
	model, _ := body["model"].(string)
	rt, key, ok := g.resolve(w, KindImage, model)
	if !ok {
		return
	}
	defer g.store.unpinRoute(rt.ID)
	if p, _ := body["prompt"].(string); strings.TrimSpace(p) == "" {
		apiError(w, 400, "empty_prompt", "prompt 不能为空")
		return
	}
	n := 1
	if f, ok := body["n"].(float64); ok && f >= 1 {
		n = int(math.Min(f, 4))
	}
	body["n"] = n
	body["model"] = rt.Model
	units := 1.0
	if rt.Unit == UnitImage {
		units = float64(n)
	}
	c, ok := g.reserve(w, uid, team, rt, units)
	if !ok {
		return
	}
	payload, _ := json.Marshal(body)
	resp, err := g.upstream(r.Context(), rt, key, "/images/generations", "application/json", payload)
	if err != nil || resp.StatusCode/100 != 2 {
		if resp != nil {
			defer resp.Body.Close()
		}
		upstreamFailed(w, c, resp, err, key)
		return
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	var pictures struct{ Data []json.RawMessage }
	if err != nil || json.Unmarshal(out, &pictures) != nil || len(pictures.Data) == 0 {
		c.refund("图片响应无效")
		apiError(w, 502, "invalid_answer", "图片响应无效，"+c.notice())
		return
	}
	c.settle(1)
	g.setBalance(w, uid)
	writeRaw(w, "application/json; charset=utf-8", out)
}

// ---------- speech ----------

func (g *Gateway) speech(w http.ResponseWriter, r *http.Request, uid, team string) {
	var body map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&body); err != nil || body == nil {
		apiError(w, 400, "invalid_json", "请求 JSON 无效")
		return
	}
	model, _ := body["model"].(string)
	rt, key, ok := g.resolve(w, KindSpeech, model)
	if !ok {
		return
	}
	defer g.store.unpinRoute(rt.ID)
	input, _ := body["input"].(string)
	if strings.TrimSpace(input) == "" {
		apiError(w, 400, "empty_input", "input 不能为空")
		return
	}
	body["model"] = rt.Model
	if v, _ := body["voice"].(string); v == "" && rt.Voice != "" {
		body["voice"] = rt.Voice
	}
	c, ok := g.reserve(w, uid, team, rt, unitsByChars(rt, utf8.RuneCountInString(input)))
	if !ok {
		return
	}
	payload, _ := json.Marshal(body)
	resp, err := g.upstream(r.Context(), rt, key, "/audio/speech", "application/json", payload)
	if err != nil || resp.StatusCode/100 != 2 {
		if resp != nil {
			defer resp.Body.Close()
		}
		upstreamFailed(w, c, resp, err, key)
		return
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil || len(out) == 0 {
		upstreamFailed(w, c, nil, errors.New("空音频"), key)
		return
	}
	c.settle(1)
	g.setBalance(w, uid)
	writeRaw(w, defaultStr(resp.Header.Get("Content-Type"), "audio/mpeg"), out)
}

func validTranscription(b []byte) bool {
	var v struct{ Text *string }
	return json.Unmarshal(b, &v) == nil && v.Text != nil
}

// ---------- transcriptions ----------

func (g *Gateway) transcribe(w http.ResponseWriter, r *http.Request, uid, team string) {
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		apiError(w, 400, "invalid_form", "需要 multipart/form-data，且文件不超过 200MB")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		apiError(w, 400, "missing_file", "缺少 file")
		return
	}
	defer file.Close()
	rt, key, ok := g.resolve(w, KindTranscription, r.FormValue("model"))
	if !ok {
		return
	}
	defer g.store.unpinRoute(rt.ID)
	want := strings.ToLower(defaultStr(r.FormValue("response_format"), "json"))
	upFmt := want
	units := 1.0
	if rt.Unit == UnitMinute {
		// 按时长计费：先按客户端给的时长冻结，再按上游返回的实际时长结算。
		if s, err := strconv.ParseFloat(r.FormValue("duration"), 64); err == nil && s > 0 && !math.IsInf(s, 0) {
			units = math.Ceil(s / 60)
		}
		if want == "json" || want == "text" {
			upFmt = "verbose_json"
		}
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", defaultStr(hdr.Filename, "audio.wav"))
	if _, err := io.Copy(fw, file); err != nil {
		apiError(w, 400, "read_file", "读取文件失败")
		return
	}
	_ = mw.WriteField("model", rt.Model)
	_ = mw.WriteField("response_format", upFmt)
	for _, k := range []string{"language", "prompt", "temperature"} {
		if v := r.FormValue(k); v != "" {
			_ = mw.WriteField(k, v)
		}
	}
	for _, v := range r.MultipartForm.Value["timestamp_granularities[]"] {
		_ = mw.WriteField("timestamp_granularities[]", v)
	}
	_ = mw.Close()

	c, ok := g.reserve(w, uid, team, rt, units)
	if !ok {
		return
	}
	resp, err := g.upstream(r.Context(), rt, key, "/audio/transcriptions", mw.FormDataContentType(), buf.Bytes())
	if err != nil || resp.StatusCode/100 != 2 {
		if resp != nil {
			defer resp.Body.Close()
		}
		upstreamFailed(w, c, resp, err, key)
		return
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		upstreamFailed(w, c, nil, err, key)
		return
	}
	if len(out) == 0 || (upFmt == "json" || upFmt == "verbose_json") && !validTranscription(out) {
		c.refund("转写响应无效")
		apiError(w, 502, "invalid_answer", "转写响应无效，"+c.notice())
		return
	}
	ratio := 1.0
	ctype := defaultStr(resp.Header.Get("Content-Type"), "application/json")
	if upFmt == "verbose_json" {
		var v struct {
			Text     string  `json:"text"`
			Duration float64 `json:"duration"`
		}
		if json.Unmarshal(out, &v) == nil {
			if rt.Unit == UnitMinute && v.Duration > 0 {
				ratio = math.Max(1, math.Ceil(v.Duration/60)) / units
			}
			switch want {
			case "json":
				out, _ = json.Marshal(map[string]string{"text": v.Text})
				ctype = "application/json"
			case "text":
				out, ctype = []byte(v.Text), "text/plain; charset=utf-8"
			}
		}
	}
	c.settle(ratio)
	g.setBalance(w, uid)
	writeRaw(w, ctype, out)
}

// ---------- 目录与模型 ----------

func (g *Gateway) models(w http.ResponseWriter) {
	data := []map[string]any{}
	for _, rt := range g.store.Routes() {
		if g.legacyLocked() || rt.CredentialBlocked || !rt.Enabled || rt.Provider == "a6" && !g.opt.Preview && !rt.HasKey || rt.Kind == KindSFX && (!g.availableSFX(rt) || !rt.HasKey) {
			continue
		}
		data = append(data, map[string]any{"id": rt.ID, "object": "model", "owned_by": "huahua", "name": rt.Name,
			"featureId": catalog.CutFeatureID(defaultStr(rt.Capability, defaultCap(rt.Kind)), rt.Mode), "kind": rt.Kind, "mode": rt.Mode, "capability": rt.Capability, "price": rt.Price, "unit": rt.Unit})
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": data})
}

type capMeta struct{ ID, Name, Icon, Group, Kind string }

// 能力表与花花剪辑内置目录一致（ID / 图标 / 分组），云端只补「服务」。
var capMetas = []capMeta{
	{"copywrite", "文案", "pen-line", "agent", KindChat},
	{"title", "标题", "heading", "agent", KindChat},
	{"sfx", "音效", "audio-lines", "voice", KindSFX},
	{"tts", "配音", "mic", "voice", KindSpeech},
	{"asr", "识别字幕", "captions", "caption", KindTranscription},
	{"translate", "字幕翻译", "languages", "caption", KindChat},
	{"cover", "AI 图片", "image", "visual", KindImage},
	{"vision", "画面理解", "eye", "visual", KindChat},
	{"agent", "对话改片", "bot", "agent", KindChat},
}

func defaultCap(kind string) string {
	switch kind {
	case KindSFX:
		return "sfx"
	case KindSpeech:
		return "tts"
	case KindTranscription:
		return "asr"
	case KindImage:
		return "cover"
	}
	return "copywrite"
}

// Catalog 的 JSON 结构与花花剪辑引擎的 AICatalog 相同。
func (g *Gateway) Catalog() map[string]any { return g.catalogFor("") }
func (g *Gateway) catalogFor(uid string) map[string]any {
	stamp, allowed := g.RuntimeFor(uid)
	locked := g.opt.Locked
	if g.managedRuntime() {
		locked = !allowed
	}
	routes := g.store.Routes()
	h := sha1.New()
	caps := []map[string]any{}
	byCap := map[string][]map[string]any{}
	for _, rt := range routes {
		if locked || g.managedRuntime() || rt.CredentialBlocked || !rt.Enabled || rt.Provider == "a6" && !g.opt.Preview && !rt.HasKey {
			continue
		}
		if rt.Kind == KindSFX && (!g.availableSFX(rt) || !rt.HasKey) {
			continue
		}
		cp := defaultStr(rt.Capability, defaultCap(rt.Kind))
		fmt.Fprintf(h, "%s|%s|%s|%v|", cp, rt.Kind, rt.Mode, rt.Tags)
		fmt.Fprintf(h, "%s|%s|%v|%s|%v;", rt.ID, rt.Name, rt.Price, rt.Unit, rt.Default)
		byCap[cp] = append(byCap[cp], map[string]any{"featureId": catalog.CutFeatureID(cp, rt.Mode), "id": rt.ID, "name": rt.Name, "tags": rt.Tags, "price": rt.Price,
			"unit": rt.Unit, "available": true, "default": rt.Default, "kind": rt.Kind, "mode": rt.Mode})
	}
	seen := map[string]bool{}
	for _, m := range capMetas {
		seen[m.ID] = true
		if s := byCap[m.ID]; len(s) > 0 {
			caps = append(caps, map[string]any{"id": m.ID, "name": m.Name, "icon": m.Icon, "group": m.Group, "kind": m.Kind, "services": s})
		}
	}
	for id, s := range byCap {
		if !seen[id] {
			caps = append(caps, map[string]any{"id": id, "name": id, "icon": "sparkles", "group": "agent", "services": s})
		}
	}
	mirror := g.speechMirror()
	fmt.Fprintf(h, "/%s/%d/%t/%s", stamp.Mode, stamp.Rev, locked, mirror)
	return map[string]any{"speechMirror": mirror, "version": "cloud-" + hex.EncodeToString(h.Sum(nil))[:10], "source": "cloud", "agentTurns": true, "agentToolset": cutjob.AgentToolset, "billingLocked": locked, "runtimeMode": stamp.Mode, "runtimeRev": stamp.Rev, "testAccess": allowed && stamp.Mode == "test",
		"groups":       []map[string]string{{"id": "agent", "name": "Agent"}, {"id": "voice", "name": "声音"}, {"id": "caption", "name": "字幕"}, {"id": "edit", "name": "剪辑"}, {"id": "visual", "name": "画面"}},
		"capabilities": caps}
}

// ---------- 后台 ----------

func (g *Gateway) serveAdmin(w http.ResponseWriter, r *http.Request, p string) {
	uid, admin, ok := g.user(r)
	if !ok || !admin {
		apiError(w, 403, "forbidden", "仅管理员可操作")
		return
	}
	if p == "/runtime-mode" || p == "/runtime-users" {
		g.runtimeAdmin(w, r, p, uid)
		return
	}
	if p == "/speech" {
		g.speechAdmin(w, r)
		return
	}
	if p == "/route-health" {
		g.routeHealth(w, r, uid)
		return
	}
	if p == "/connection-test" && r.Method == "POST" {
		testModelEndpoint(w, r)
		return
	}
	legacyDelete := r.Method == http.MethodDelete && (strings.HasPrefix(p, "/routes/") || strings.HasPrefix(p, "/connectors/"))
	if (p == "/legacy-routes/delete" || legacyDelete) && adminaccess.Granted(r, uid) {
		apiError(w, 403, "forbidden", "仅超级管理员可以归档服务")
		return
	}
	if p == "/legacy-routes/delete" {
		g.deleteLegacyRoute(w, r)
		return
	}
	if p == "/model-binding" {
		g.bindModel(w, r)
		return
	}
	if p == "/workflows" {
		g.workflows(w, r)
		return
	}
	if p == "/skill-usage" {
		g.serveSkillUsage(w, r)
		return
	}
	if p == "/edit-skills" {
		g.editSkills(w, r, true)
		return
	}
	if p == "/operations" {
		g.operations(w, r)
		return
	}
	if p == "/channels" || strings.HasPrefix(p, "/channels/") {
		g.channels(w, r, p)
		return
	}
	if g.legacyLocked() && !strings.HasPrefix(p, "/connectors") && p != "/routes" {
		apiError(w, 403, "billing_locked", "站长还没有开放收费功能，本次未扣费")
		return
	}
	if g.opt.Locked && p == "/routes" && r.Method != "GET" && r.Method != "PUT" {
		apiError(w, 403, "billing_locked", "站长还没有开放收费功能，本次未扣费")
		return
	}
	switch {
	case strings.HasPrefix(p, "/connectors"):
		g.connectors(w, r, p)
	case strings.HasPrefix(p, "/sfx/"):
		g.adminSFX(w, r, p)
	case p == "/routes" && r.Method == http.MethodGet:
		type linkedRoute struct {
			Route
			FeatureID string `json:"featureId,omitempty"`
		}
		routes := []linkedRoute{}
		for _, r := range g.store.Routes() {
			routes = append(routes, linkedRoute{r, catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode)})
		}
		writeJSON(w, 200, map[string]any{"routes": routes, "locked": g.opt.Locked, "readOnly": g.MCPOnly()})
	case p == "/routes" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var in Route
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			apiError(w, 400, "invalid_json", "请求 JSON 无效")
			return
		}
		if g.opt.Locked && (!strings.HasPrefix(in.BaseURL, "https://") || (in.Enabled && !externalChannel(in.BaseURL))) {
			apiError(w, 400, "invalid_route", "启用服务需要外部 HTTPS 地址")
			return
		}
		if strings.EqualFold(strings.TrimSpace(in.Provider), "a6") {
			apiError(w, 400, "use_connector", "请使用模型连接管控接口")
			return
		}
		if in.Kind == KindSFX && !g.opt.AllowMockSFX && strings.TrimRight(strings.TrimSpace(in.BaseURL), "/") == mockURL {
			apiError(w, 400, "invalid_route", "生产网关禁用模拟音效")
			return
		}
		if g.opt.Locked && in.Enabled && (!a6Name.MatchString(in.Model) || in.Price <= 0) {
			apiError(w, 400, "invalid_route", "请配置有效的模型和单价")
			return
		}
		out, err := g.store.saveAdminRoute(in, g.opt.Locked)
		if err != nil {
			apiError(w, 400, "invalid_route", err.Error())
			return
		}
		writeJSON(w, 200, out)
	case strings.HasPrefix(p, "/routes/") && r.Method == http.MethodDelete:
		if err := g.archiveRoute(strings.TrimPrefix(p, "/routes/")); err != nil {
			apiError(w, 404, "not_found", err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		apiError(w, 404, "not_found", "没有这个接口")
	}
}

// ---------- 工具 ----------

func points(m int64) float64   { return float64(m) / float64(Scale) }
func fmtPoints(m int64) string { return strconv.FormatFloat(points(m), 'f', -1, 64) }
func defaultStr(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRaw(w http.ResponseWriter, ctype string, b []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(200)
	_, _ = w.Write(b)
}

func apiError(w http.ResponseWriter, code int, typ, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "huahua_cut_gateway_error", "code": typ}})
}
