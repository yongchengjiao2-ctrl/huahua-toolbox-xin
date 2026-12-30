package huahua

// HC-06 · 积分统一（只用花花账本）。
//
// 做法：引擎内的上游积分保持关闭（feature_availability.creditsEnabled=false，见 lockdown.go），引擎不建计费单、
// 不扣上游积分；真实扣费只发生在 core-engine 的花花官方算力网关（冻结 → 成功结算 / 失败、取消退回）。
// 画布前端照常显示「我的积分 / 钱包 / 生成前报价」（前端策略把 creditsEnabled 当作打开），这些读接口在这里接管，
// 改为经 core-engine 读花花账本：
//
//	GET  /api/wallet                 → 花花余额 + 近期消耗（上游 WalletHistorySummary 形状）
//	POST /api/model-catalog/quote    → 花花报价（与网关扣费同源，官方渠道模型）
//	POST /api/models/:id/quote       → 同上（花花前台模型 huahua-<modelKey>）
//	POST /api/tasks                  → 提交前按同一报价检查余额，不足时 402 + 中文提示，不进入队列
//
// core-engine 接口（都在官方网关下，用同步下发的网关 Key 认证，X-Huahua-Acting-User 指明花花用户）：
//
//	GET  {gatewayBaseUrl}/huahua/wallet?limit=N
//	POST {gatewayBaseUrl}/huahua/quote     请求体字段同网关生成请求（kind/model/prompt/duration/resolution/quality/imageCount/...）
//
// /api/teams/credit-overview 与团队钱包由 HC-09 在 core-engine 侧直接读花花账本（个人余额 + 小组积分池）回答，不经过这里。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

const (
	// HeaderActingUser 告诉 core-engine 官方网关：这次账本读取/报价是哪个花花用户。
	HeaderActingUser = "X-Huahua-Acting-User"
	// HeaderActingTeam 指定从哪个花花小组的积分池扣（只有团队空间里的任务带）。
	HeaderActingTeam = "X-Huahua-Team-Id"
	// ReasonInsufficientCredits 是余额不足时返回的 reason，前端据此弹出「去充值」。
	ReasonInsufficientCredits = "huahua_insufficient_credits"
	// ReasonLedgerUnavailable 是暂时读不到花花账本时的 reason。
	ReasonLedgerUnavailable = "huahua_ledger_unavailable"
)

// ledgerClient 读写 core-engine 花花账本。地址与 Key 来自最近一次 huahua-sync。
type ledgerClient struct {
	base, key string
	http      *http.Client
}

func (b *Bridge) rememberLedger(baseURL, apiKey string) {
	b.ledgerMu.Lock()
	b.ledgerBase, b.ledgerKey = strings.TrimRight(baseURL, "/"), apiKey
	b.ledgerMu.Unlock()
}

func (b *Bridge) ledger() (*ledgerClient, bool) {
	b.ledgerMu.RLock()
	defer b.ledgerMu.RUnlock()
	if b.ledgerBase == "" || b.ledgerKey == "" {
		return nil, false
	}
	client := b.ledgerHTTP
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &ledgerClient{base: b.ledgerBase, key: b.ledgerKey, http: client}, true
}

func (l *ledgerClient) do(ctx context.Context, method, path, userID string, body any, out any) error {
	return l.doForTeam(ctx, method, path, userID, "", body, out)
}

// doForTeam 带上花花团队 ID：按该团队的积分池、折扣和成员额度读账本。
func (l *ledgerClient) doForTeam(ctx context.Context, method, path, userID, teamID string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+l.key)
	req.Header.Set(HeaderActingUser, userID)
	if teamID != "" {
		req.Header.Set(HeaderActingTeam, teamID)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := l.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return fmt.Errorf("花花账本接口返回 HTTP %d %s", resp.StatusCode, e.Error.Message)
	}
	return json.Unmarshal(raw, out)
}

// LedgerWallet 是 core-engine GET /huahua/wallet 的返回体。
type LedgerWallet struct {
	UserID           string        `json:"userId"`
	AvailableMicros  int64         `json:"availableMicros"`
	ReservedMicros   int64         `json:"reservedMicros"`
	PlanName         string        `json:"planName"`
	BillingEnabled   bool          `json:"billingEnabled"`
	CurrencyUnitName string        `json:"currencyUnitName"`
	RechargeURL      string        `json:"rechargeUrl"`
	Entries          []LedgerEntry `json:"entries"`
	Teams            []LedgerTeam  `json:"teams"`
}

type LedgerEntry struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	DeltaMicros int64     `json:"deltaMicros"`
	AfterMicros int64     `json:"availableAfterMicros"`
	Reserved    int64     `json:"reservedAfterMicros"`
	Scene       string    `json:"scene"`
	ReferenceID string    `json:"referenceId"`
	TeamID      string    `json:"teamId"`
	TeamName    string    `json:"teamName"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"createdAt"`
}

type LedgerTeam struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	MyRole              string `json:"myRole"`
	Active              bool   `json:"active"`
	PoolAvailableMicros int64  `json:"poolAvailableMicros"`
	PoolReservedMicros  int64  `json:"poolReservedMicros"`
}

// LedgerQuote 是 core-engine POST /huahua/quote 的返回体。
type LedgerQuote struct {
	PayableMicros   int64 `json:"payableMicros"`
	AvailableMicros int64 `json:"availableMicros"`
	Sufficient      bool  `json:"sufficient"`
	PriceAcked      *bool `json:"priceAcked"` // 旧版账本没有这个字段
	Quote           struct {
		PriceUnit    string `json:"priceUnit"`
		Waived       bool   `json:"waived"`
		WaivedReason string `json:"waivedReason"`
		RuleSummary  string `json:"ruleSummary"`
		Capability   string `json:"capability"`
	} `json:"quote"`
}

// QuoteRequest 是发给 core-engine 的报价请求（字段名与网关生成请求、core-engine SubmitTaskInput 一致）。
type QuoteRequest struct {
	Kind          string `json:"kind"`
	Model         string `json:"model"`
	Prompt        string `json:"prompt,omitempty"`
	Duration      int    `json:"duration,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
	Quality       string `json:"quality,omitempty"`
	AspectRatio   string `json:"aspectRatio,omitempty"`
	ImageCount    int    `json:"imageCount,omitempty"`
	GenerateAudio bool   `json:"generateAudio,omitempty"`
	Images        []any  `json:"images,omitempty"`
}

// handleCredits 接管积分相关读接口。返回 true 表示已处理。
func (b *Bridge) handleCredits(c *gin.Context, ident Identity) bool {
	path, method := c.Request.URL.Path, c.Request.Method
	switch {
	case method == http.MethodGet && path == "/api/wallet":
		b.serveWallet(c, ident)
	case method == http.MethodPost && path == "/api/model-catalog/quote":
		return b.serveChannelQuote(c, ident)
	case method == http.MethodPost && strings.HasPrefix(path, "/api/models/") && strings.HasSuffix(path, "/quote"):
		return b.serveLogicalQuote(c, ident, strings.TrimSuffix(strings.TrimPrefix(path, "/api/models/"), "/quote"))
	case method == http.MethodPost && path == "/api/tasks":
		return b.precheckTask(c, ident)
	case method == http.MethodPost && taskRetryPath.MatchString(path):
		return b.precheckRetry(c, ident, taskRetryPath.FindStringSubmatch(path)[1])
	case method == http.MethodGet && path == "/api/huahua/price-state":
		b.servePriceState(c, ident)
	case method == http.MethodPost && path == "/api/huahua/price-ack":
		b.servePriceAck(c, ident)
	case method == http.MethodPost && isGenerationStart(path):
		return b.precheckStart(c, ident)
	default:
		return false
	}
	return true
}

func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": data, "msg": "ok"})
	c.Abort()
}

func (b *Bridge) readWallet(c *gin.Context, ident Identity, limit int) (*LedgerWallet, bool) {
	l, ready := b.ledger()
	if !ready {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": http.StatusServiceUnavailable, "data": nil, "msg": "花花积分账户暂未就绪，请稍后再试", "reason": ReasonLedgerUnavailable})
		return nil, false
	}
	var w LedgerWallet
	if err := l.do(c.Request.Context(), http.MethodGet, "/huahua/wallet?limit="+strconv.Itoa(limit), ident.UserID, nil, &w); err != nil {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"code": http.StatusBadGateway, "data": nil, "msg": "读取花花积分账户失败，请稍后再试", "reason": ReasonLedgerUnavailable})
		return nil, false
	}
	return &w, true
}

// walletEntryType 把花花账本类型映射成上游钱包明细类型（前端按这些类型显示收入/支出图标）。
func walletEntryType(t string, delta int64) string {
	switch t {
	case "reserve", "team_reserve":
		return "consume"
	case "refund", "team_refund":
		return "refund"
	case "topup":
		return "payment_topup"
	case "redeem":
		return "redeem"
	case "admin_grant":
		return "admin_grant"
	case "grant_sub":
		return "membership_bonus"
	}
	if delta < 0 {
		return "consume"
	}
	return "admin_adjustment"
}

func walletTypeMatches(filter, t string, delta int64) bool {
	switch filter {
	case "", "all":
		return true
	case "income":
		return delta > 0
	case "expenses":
		return delta < 0
	default:
		return filter == t
	}
}

// serveWallet：GET /api/wallet → 上游 WalletHistorySummary 形状，数据来自花花账本。
func (b *Bridge) serveWallet(c *gin.Context, ident Identity) {
	w, ready := b.readWallet(c, ident, 30)
	if !ready {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("pageSize"))
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 30
	}
	filter := strings.TrimSpace(c.Query("type"))
	entries := make([]gin.H, 0, len(w.Entries))
	for _, e := range w.Entries {
		if e.DeltaMicros == 0 { // 结算行（冻结已在 reserve 行扣过）只记账不显示，避免同一笔消耗出现两次
			continue
		}
		t := walletEntryType(e.Type, e.DeltaMicros)
		if !walletTypeMatches(filter, t, e.DeltaMicros) {
			continue
		}
		note := e.Note
		if e.TeamName != "" {
			note = "【" + e.TeamName + "】" + note
		}
		entries = append(entries, gin.H{"id": e.ID, "type": t, "amountMicrocredits": e.DeltaMicros, "scene": e.Scene, "note": note, "createdAt": e.CreatedAt})
	}
	total := len(entries)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	now := b.now()
	ok(c, gin.H{
		"account": gin.H{
			"userId": ident.UserID, "availableMicrocredits": w.AvailableMicros, "reservedMicrocredits": w.ReservedMicros,
			"version": now.Unix(), "createdAt": now, "updatedAt": now,
		},
		"entries": entries[start:end], "total": total, "page": page, "pageSize": size,
		"policy": gin.H{"signupBonusMicrocredits": 0, "checkinBonusMicrocredits": 0, "checkedInToday": true},
		// 花花扩展字段：前端钱包页据此显示「花花积分」与充值入口
		"huahua": gin.H{"planName": w.PlanName, "billingEnabled": w.BillingEnabled, "rechargeUrl": w.RechargeURL, "teams": w.Teams, "source": "huahua-ledger"},
	})
}

// intentQuoteRequest 把上游 ModelRequestIntent 换成花花报价请求。
func intentQuoteRequest(capability, modelKey string, options map[string]any, inputs map[string]int) QuoteRequest {
	q := QuoteRequest{Kind: capability, Model: modelKey}
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := options[k]; ok && v != nil {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "auto" && s != "<nil>" {
					return s
				}
			}
		}
		return ""
	}
	num := func(keys ...string) int {
		s := str(keys...)
		f, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(s), "s"), 64)
		if err != nil {
			return 0
		}
		return int(math.Round(f))
	}
	switch capability {
	case "audio":
		q.Duration = num("audioSeconds", "audioDuration", "duration", "durationSec", "seconds")
	case "video":
		q.Duration = num("videoSeconds", "duration", "durationSec", "seconds")
		q.Resolution = str("vquality", "videoResolution", "resolution")
		q.AspectRatio = str("size", "aspectRatio")
		q.GenerateAudio = str("videoGenerateAudio", "generateAudio") == "true"
	case "image":
		q.Resolution = str("imageResolution", "resolution")
		if q.Resolution == "" {
			if s := str("size"); strings.Contains(s, "x") {
				q.Resolution = s
			}
		}
		q.Quality = str("quality")
		q.ImageCount = num("count", "imageCount", "n")
	}
	if n := inputs["image"]; n > 0 {
		q.Images = make([]any, n)
		for i := range q.Images {
			q.Images[i] = map[string]any{}
		}
	}
	return q
}

func (b *Bridge) quoteResponse(c *gin.Context, ident Identity, logicalID, billingMode string, req QuoteRequest) {
	l, ready := b.ledger()
	if !ready {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": http.StatusServiceUnavailable, "data": nil, "msg": "花花积分报价暂未就绪，请稍后再试", "reason": ReasonLedgerUnavailable})
		return
	}
	var q LedgerQuote
	if err := l.do(c.Request.Context(), http.MethodPost, "/huahua/quote", ident.UserID, req, &q); err != nil {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"code": http.StatusBadGateway, "data": nil, "msg": "花花积分报价失败：" + err.Error(), "reason": ReasonLedgerUnavailable})
		return
	}
	quantity := 1
	if q.Quote.PriceUnit == "per_minute" && req.Duration > 0 {
		billingMode = "per_second"
		quantity = req.Duration
	} else if q.Quote.PriceUnit == "per_call" {
		billingMode = "fixed_request"
	}
	ok(c, gin.H{"quote": gin.H{
		"logicalModelId":     logicalID,
		"billingMode":        billingMode,
		"quantity":           quantity,
		"amountMicrocredits": q.PayableMicros,
		// Older gateways may still quote by character count.
		"estimated": req.Kind == "text" && q.Quote.PriceUnit == "",
		// 花花扩展字段
		"huahuaAvailableMicrocredits": q.AvailableMicros,
		"huahuaSufficient":            q.Sufficient,
		"huahuaWaived":                q.Quote.Waived,
		"huahuaWaivedReason":          q.Quote.WaivedReason,
		"huahuaRuleSummary":           q.Quote.RuleSummary,
		"huahuaQuoteKey":              quoteKey(ident.UserID, req),
	}})
}

type intentBody struct {
	Capability string         `json:"capability"`
	Operation  string         `json:"operation"`
	Inputs     map[string]int `json:"inputs"`
	Options    map[string]any `json:"options"`
}

func readJSONBody(c *gin.Context, out any) ([]byte, bool) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20))
	if err != nil {
		return nil, false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, json.Unmarshal(raw, out) == nil
}

// serveChannelQuote：官方渠道模型走花花报价；其他渠道（站长自建的上游渠道）交还上游。
func (b *Bridge) serveChannelQuote(c *gin.Context, ident Identity) bool {
	var req struct {
		ChannelID string     `json:"channelId"`
		ModelKey  string     `json:"modelKey"`
		Intent    intentBody `json:"intent"`
	}
	if _, parsed := readJSONBody(c, &req); !parsed {
		return false
	}
	officialID, err := b.officialChannelID()
	if err != nil || officialID == "" || req.ChannelID != officialID {
		return false
	}
	b.quoteResponse(c, ident, "", quoteBillingMode(req.Intent.Capability), intentQuoteRequest(req.Intent.Capability, req.ModelKey, req.Intent.Options, req.Intent.Inputs))
	return true
}

// serveLogicalQuote：花花前台模型（code = huahua-<modelKey>）走花花报价。
func (b *Bridge) serveLogicalQuote(c *gin.Context, ident Identity, id string) bool {
	var row struct {
		Code       string
		Capability string
		ModelKey   string
	}
	err := b.db.Table("logical_models AS lm").Select("lm.code, lm.capability, cm.model_key").
		Joins("LEFT JOIN channel_models cm ON cm.id = lm.source_channel_model_id").
		Where("lm.id = ? OR lm.code = ?", id, id).Limit(1).Scan(&row).Error
	if err != nil || !strings.HasPrefix(row.Code, LogicalModelCode("")) {
		return false
	}
	modelKey := defaultString(row.ModelKey, strings.TrimPrefix(row.Code, LogicalModelCode("")))
	var intent intentBody
	if _, parsed := readJSONBody(c, &intent); !parsed {
		return false
	}
	capability := defaultString(intent.Capability, row.Capability)
	b.quoteResponse(c, ident, id, quoteBillingMode(capability), intentQuoteRequest(capability, modelKey, intent.Options, intent.Inputs))
	return true
}

func quoteBillingMode(capability string) string {
	switch capability {
	case "text":
		return "token"
	default:
		return "fixed_request"
	}
}

func defaultString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// taskQuoteRequest 从 POST /api/tasks 的请求体推出报价请求；不是花花官方渠道的任务返回 false。
func (b *Bridge) taskQuoteRequest(raw []byte) (QuoteRequest, bool) {
	var body struct {
		Type   string         `json:"type"`
		Prompt string         `json:"prompt"`
		Model  string         `json:"model"`
		Input  map[string]any `json:"input"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Input == nil {
		return QuoteRequest{}, false
	}
	config, _ := body.Input["config"].(map[string]any)
	if config == nil {
		return QuoteRequest{}, false
	}
	officialID, err := b.officialChannelID()
	channelID, _ := config["channelId"].(string)
	if err != nil || officialID == "" || channelID != officialID {
		return QuoteRequest{}, false
	}
	mode, _ := body.Input["mode"].(string)
	if mode != "image" && mode != "video" && mode != "audio" && mode != "text" {
		return QuoteRequest{}, false
	}
	modelKey, _ := config["model"].(string)
	if modelKey == "" {
		if i := strings.LastIndex(body.Model, "::"); i >= 0 {
			modelKey = body.Model[i+2:]
		}
	}
	options := map[string]any{}
	for k, v := range config {
		options[k] = v
	}
	if params, ok := config["imageParameters"].(map[string]any); ok && mode == "image" {
		for k, v := range params {
			options[k] = v
		}
	}
	inputs := map[string]int{}
	if refs, ok := body.Input["referenceImages"].([]any); ok {
		inputs["image"] = len(refs)
	}
	q := intentQuoteRequest(mode, modelKey, options, inputs)
	q.Prompt = body.Prompt
	if p, ok := body.Input["prompt"].(string); ok && p != "" {
		q.Prompt = p
	}
	return q, true
}

// precheckTask：提交生成前核对用户看到的价格（HC-28，见 price_guard.go）和余额。不通过就不进队列、不调用网关；读不到账本时放行，由网关最终把关。
func (b *Bridge) precheckTask(c *gin.Context, ident Identity) bool {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 32<<20))
	if err != nil {
		return false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	req, isOfficial := b.taskQuoteRequest(raw)
	if !isOfficial {
		return false
	}
	l, ready := b.ledger()
	if !ready {
		return false
	}
	var q LedgerQuote
	if err := l.do(c.Request.Context(), http.MethodPost, "/huahua/quote", ident.UserID, req, &q); err != nil {
		return false
	}
	cap, rejected := b.checkSeenPrice(c, ident.UserID, req, q)
	if rejected {
		return true
	}
	if err := setTaskMaxCharge(c, raw, cap); err != nil {
		return false
	}
	if q.Sufficient || req.Kind == "text" {
		return false
	}
	c.AbortWithStatusJSON(http.StatusPaymentRequired, gin.H{
		"code": http.StatusPaymentRequired,
		"data": gin.H{"requiredMicrocredits": q.PayableMicros, "availableMicrocredits": q.AvailableMicros},
		"msg": fmt.Sprintf("花花积分不足：本次生成需要 %s 积分，当前可用 %s 积分。请到花花工具箱「充值中心」充值后再生成",
			formatPoints(q.PayableMicros), formatPoints(q.AvailableMicros)),
		"reason": ReasonInsufficientCredits,
	})
	return true
}

func formatPoints(micros int64) string {
	return strconv.FormatFloat(float64(micros)/1_000_000, 'f', -1, 64)
}
