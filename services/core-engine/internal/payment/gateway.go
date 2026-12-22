package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// ProviderConfigRecord is immutable and versioned. Orders pin ProviderConfigVersion
// so subsequent key rotations never break signature verification of pending orders.
type ProviderConfigRecord struct {
	ID           string    `json:"id"`
	ProviderID   string    `json:"providerId"`
	Version      int64     `json:"version"`
	Enabled      bool      `json:"enabled"`
	ConfigCipher string    `json:"configCipher"`
	ConfigDigest string    `json:"configDigest"`
	CreatedBy    string    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

type ProviderPublicView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Badge        string `json:"badge"`
	CheckoutMode string `json:"checkoutMode"`
	Configured   bool   `json:"configured"`
	Enabled      bool   `json:"enabled"`
	Version      int64  `json:"version"`
}

type ProviderAdminView struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Badge        string            `json:"badge"`
	CheckoutMode string            `json:"checkoutMode"`
	Configured   bool              `json:"configured"`
	Enabled      bool              `json:"enabled"`
	Version      int64             `json:"version"`
	ConfigDigest string            `json:"configDigest,omitempty"`
	UpdatedBy    string            `json:"updatedBy,omitempty"`
	UpdatedAt    *time.Time        `json:"updatedAt,omitempty"`
	Fields       []FieldSpec       `json:"fields"`
	MaskedValues map[string]string `json:"maskedValues"`
	HasSecrets   map[string]bool   `json:"hasSecrets"`
}

type NotificationRecord struct {
	ID                    string     `json:"id"`
	ProviderID            string     `json:"providerId"`
	EventID               string     `json:"eventId"`
	ProviderConfigID      string     `json:"providerConfigId,omitempty"`
	ProviderConfigVersion int64      `json:"providerConfigVersion,omitempty"`
	MerchantOrderNo       string     `json:"merchantOrderNo,omitempty"`
	OrderID               string     `json:"orderId,omitempty"`
	ProviderTradeNo       string     `json:"providerTradeNo,omitempty"`
	AmountFen             int64      `json:"amountFen,omitempty"`
	PayloadDigest         string     `json:"payloadDigest"`
	PayloadCipher         string     `json:"payloadCipher,omitempty"`
	Status                string     `json:"status"` // processed | duplicate | rejected
	Error                 string     `json:"error,omitempty"`
	ProcessedAt           *time.Time `json:"processedAt,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
}

type gatewayPersistentState struct {
	AllowSandboxInServer bool                    `json:"allowSandboxInServer"`
	Configs              []*ProviderConfigRecord `json:"configs"`
	Notifications        []*NotificationRecord   `json:"notifications"`
}

type Gateway struct {
	mu           sync.Mutex
	mode         string // "local" | "server"
	storageFile  string
	masterKey    []byte
	memberEngine *membership.Engine
	providerList []string
	providers    map[string]Provider
	state        gatewayPersistentState

	scanTasks    *ScanTaskManager
	qrGenerator  func(content string, pixelSize int) string
	pollerMu     sync.Mutex
	pollerCancel context.CancelFunc
	pollInterval time.Duration
}

// NewToolboxGateway limits live checkout, configuration and diagnostics to direct payment channels.
func NewToolboxGateway(dataDir, mode string, memberEngine *membership.Engine, httpClient *http.Client) (*Gateway, error) {
	g, err := NewGateway(dataDir, mode, memberEngine, httpClient)
	if err != nil {
		return nil, err
	}
	g.providerList = []string{ProviderWeChatNative, ProviderAlipay}
	for id := range g.providers {
		if id != ProviderWeChatNative && id != ProviderAlipay {
			delete(g.providers, id)
		}
	}
	return g, nil
}

func NewGateway(dataDir, mode string, memberEngine *membership.Engine, httpClient *http.Client) (*Gateway, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	if mode != "server" {
		mode = "local"
	}
	masterKey, err := LoadOrCreateMasterKey(dataDir)
	if err != nil {
		return nil, err
	}

	wechat := NewWeChatNativeProvider(httpClient)
	alipay := NewAlipayProvider(httpClient)
	epay := NewEpayProvider(httpClient)
	xunhu := NewXunHuPayProvider(httpClient)
	zhifu := NewZhiFuFMProvider(httpClient)

	gw := &Gateway{
		mode:         mode,
		storageFile:  filepath.Join(dataDir, "payment_gateway_v6.json"),
		masterKey:    masterKey,
		memberEngine: memberEngine,
		providerList: []string{
			ProviderWeChatNative,
			ProviderAlipay,
			ProviderEpay,
			ProviderXunHuPay,
			ProviderZhiFuFM,
		},
		providers: map[string]Provider{
			ProviderWeChatNative: wechat,
			ProviderAlipay:       alipay,
			ProviderEpay:         epay,
			ProviderXunHuPay:     xunhu,
			ProviderZhiFuFM:      zhifu,
		},
		scanTasks:    NewScanTaskManager(),
		qrGenerator:  GenerateQRCodeSVG,
		pollInterval: 5 * time.Second,
	}
	_ = gw.load()
	return gw, nil
}

func (g *Gateway) IsSandboxAllowed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mode == "local" || g.state.AllowSandboxInServer
}

func (g *Gateway) SetAllowSandboxInServer(allow bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state.AllowSandboxInServer = allow
	return g.saveLocked()
}

func (g *Gateway) Provider(providerID string) (Provider, bool) {
	p, ok := g.providers[strings.TrimSpace(providerID)]
	return p, ok
}

// SaveProviderConfig validates, AES-256-GCM encrypts, and appends a new immutable version of a provider config.
func (g *Gateway) SaveProviderConfig(providerID string, incoming Config, enabled bool, actor string) (*ProviderAdminView, error) {
	providerID = strings.TrimSpace(providerID)
	plugin, ok := g.providers[providerID]
	if !ok {
		return nil, fmt.Errorf("不支持的支付渠道: %s", providerID)
	}
	desc := plugin.Descriptor()
	secretKeys := make(map[string]bool, len(desc.Fields))
	defaults := make(map[string]string, len(desc.Fields))
	for _, f := range desc.Fields {
		if f.Secret {
			secretKeys[f.Key] = true
		}
		if f.Default != "" {
			defaults[f.Key] = f.Default
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	latestRec := g.latestConfigLocked(providerID)
	var prevDecrypted Config
	if latestRec != nil {
		if dec, err := DecryptConfigMap(g.masterKey, providerID, latestRec.ConfigCipher); err == nil {
			prevDecrypted = dec
		}
	}

	merged := make(Config, len(incoming)+len(defaults))
	for k, d := range defaults {
		merged[k] = d
	}
	for k, v := range prevDecrypted {
		merged[k] = v
	}
	for k, v := range incoming {
		trimmed := strings.TrimSpace(v)
		if secretKeys[k] && (trimmed == "" || trimmed == KeepExistingSecretToken) {
			if prevVal := strings.TrimSpace(prevDecrypted[k]); prevVal != "" {
				merged[k] = prevVal
				continue
			}
			merged[k] = ""
			continue
		}
		merged[k] = trimmed
	}

	if err := plugin.ValidateConfig(merged); err != nil {
		return nil, err
	}

	cipherStr, digestHex, err := EncryptConfigMap(g.masterKey, providerID, merged)
	if err != nil {
		return nil, err
	}

	nextVer := int64(1)
	if latestRec != nil {
		nextVer = latestRec.Version + 1
	}
	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}
	rec := &ProviderConfigRecord{
		ID:           "pcfg_" + RandomHex(8),
		ProviderID:   providerID,
		Version:      nextVer,
		Enabled:      enabled,
		ConfigCipher: cipherStr,
		ConfigDigest: digestHex,
		CreatedBy:    actor,
		CreatedAt:    time.Now(),
	}
	g.state.Configs = append(g.state.Configs, rec)
	if err := g.saveLocked(); err != nil {
		return nil, err
	}

	view := g.buildAdminViewLocked(plugin, rec, merged)
	return &view, nil
}

func (g *Gateway) ListProvidersPublic() []ProviderPublicView {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := make([]ProviderPublicView, 0, len(g.providerList)+1)
	for _, id := range g.providerList {
		p := g.providers[id]
		desc := p.Descriptor()
		latest := g.latestConfigLocked(id)
		view := ProviderPublicView{
			ID:           desc.ID,
			Name:         desc.Name,
			Badge:        desc.Badge,
			CheckoutMode: desc.CheckoutMode,
		}
		if latest != nil {
			cfg, err := DecryptConfigMap(g.masterKey, id, latest.ConfigCipher)
			view.Configured = err == nil && p.ValidateConfig(cfg) == nil
			view.Enabled = view.Configured && latest.Enabled
			view.Version = latest.Version
		}
		out = append(out, view)
	}
	if g.mode == "local" || g.state.AllowSandboxInServer {
		out = append(out, ProviderPublicView{
			ID:           ProviderLocalSandbox,
			Name:         "本机沙盒演练通道 (仅离线/测试开关可用)",
			Badge:        "本地免签体验",
			CheckoutMode: "sandbox",
			Configured:   true,
			Enabled:      true,
			Version:      1,
		})
	}
	return out
}

func (g *Gateway) ListProvidersAdmin() []ProviderAdminView {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := make([]ProviderAdminView, 0, len(g.providerList))
	for _, id := range g.providerList {
		p := g.providers[id]
		latest := g.latestConfigLocked(id)
		var dec Config
		if latest != nil {
			dec, _ = DecryptConfigMap(g.masterKey, id, latest.ConfigCipher)
		}
		out = append(out, g.buildAdminViewLocked(p, latest, dec))
	}
	return out
}

func (g *Gateway) CreateOrder(ctx context.Context, userID, productID, providerID, publicOrigin string) (*membership.RechargeOrder, error) {
	return g.CreateOrderForTarget(ctx, userID, productID, providerID, publicOrigin, "")
}

func (g *Gateway) CreateOrderForTarget(ctx context.Context, userID, productID, providerID, publicOrigin, targetTeamID string) (*membership.RechargeOrder, error) {
	outcome, err := g.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       userID,
		TargetTeamID: targetTeamID,
		ProductID:    productID,
		ProviderID:   providerID,
		PublicOrigin: publicOrigin,
	})
	if err != nil {
		return nil, err
	}
	return outcome.Order, nil
}

// ConfirmLocalSandbox allows unsigned confirmation ONLY for local_sandbox orders when sandbox is enabled.
func (g *Gateway) ConfirmLocalSandbox(orderID string, isAdmin bool) (*membership.RechargeOrder, *membership.UserMembershipState, error) {
	if !g.IsSandboxAllowed() {
		return nil, nil, errors.New("当前生产服务器模式已严禁无签名模拟入账，必须通过真实支付渠道回调验签入账")
	}
	if g.mode == "server" && !isAdmin {
		return nil, nil, errors.New("服务器测试开关下仅管理员可执行沙盒入账演练")
	}
	ord, ok := g.memberEngine.GetOrder(orderID)
	if !ok {
		return nil, nil, errors.New("充值订单不存在")
	}
	if ord.Provider != ProviderLocalSandbox {
		return nil, nil, errors.New("真实支付渠道订单不允许跳过签名直接入账")
	}
	updatedOrd, st, err := g.memberEngine.ConfirmPaymentCallback(orderID, "SANDBOX-"+strings.ToUpper(RandomHex(5)))
	if err == nil && updatedOrd != nil && g.scanTasks != nil {
		g.scanTasks.Update(updatedOrd.ID, func(t *ScanTask) {
			t.Status = ScanStatusCredited
			t.CreditedAt = updatedOrd.CreditedAt
			t.LastUpstreamState = "SANDBOX_CONFIRMED"
			t.LastError = ""
		})
	}
	return updatedOrd, st, err
}

// HandleCallback verifies provider cryptographic signatures against the order's pinned config version,
// checks exact fen amount, persists to the notification inbox, and credits membership/points idempotently.
func (g *Gateway) HandleCallback(ctx context.Context, providerID string, headers http.Header, rawBody []byte) (NotificationHTTPResponse, *NotificationRecord, error) {
	providerID = strings.TrimSpace(providerID)
	plugin, ok := g.providers[providerID]
	if !ok {
		return NotificationHTTPResponse{Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: "unknown provider"}, nil, errors.New("不支持的回调渠道")
	}
	desc := plugin.Descriptor()

	candidateOrderNo := peekUnencryptedOrderNo(rawBody)
	var pinnedOrder *membership.RechargeOrder
	if candidateOrderNo != "" {
		if ord, found := g.memberEngine.GetOrderByMerchantNo(candidateOrderNo); found {
			pinnedOrder = ord
		}
	}

	candidates := g.resolveCandidateConfigs(providerID, pinnedOrder)
	if len(candidates) == 0 {
		rec := g.recordNotification(providerID, "", nil, candidateOrderNo, "", "", 0, rawBody, "rejected", "渠道未配置密钥")
		return desc.FailureResponse, rec, errors.New("支付渠道未配置")
	}

	var verified VerifiedNotification
	var usedRec *ProviderConfigRecord
	var lastVerifyErr error

	for _, rec := range candidates {
		cfg, decErr := DecryptConfigMap(g.masterKey, providerID, rec.ConfigCipher)
		if decErr != nil {
			lastVerifyErr = decErr
			continue
		}
		v, vErr := plugin.VerifyNotification(ctx, cfg, headers, rawBody)
		if vErr == nil {
			verified = v
			usedRec = rec
			lastVerifyErr = nil
			break
		}
		lastVerifyErr = vErr
	}

	if lastVerifyErr != nil || usedRec == nil {
		errMsg := "回调验签失败"
		if lastVerifyErr != nil {
			errMsg = lastVerifyErr.Error()
		}
		rec := g.recordNotification(providerID, "", nil, candidateOrderNo, "", "", 0, rawBody, "rejected", errMsg)
		return desc.FailureResponse, rec, errors.New(errMsg)
	}

	ord, found := g.memberEngine.GetOrderByMerchantNo(verified.MerchantOrderNo)
	if !found {
		errMsg := fmt.Sprintf("订单不存在: %s", verified.MerchantOrderNo)
		rec := g.recordNotification(providerID, verified.EventID, usedRec, verified.MerchantOrderNo, "", verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
		return desc.FailureResponse, rec, errors.New(errMsg)
	}

	if ord.Provider != providerID {
		errMsg := fmt.Sprintf("订单所属渠道不匹配: 订单渠道=%s, 回调渠道=%s", ord.Provider, providerID)
		rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
		return desc.FailureResponse, rec, errors.New(errMsg)
	}

	// Enforce pinned config version match when order pinned a specific version (important for encrypted callbacks like WeChat v3)
	if ord.ProviderConfigVersion > 0 && usedRec.Version != ord.ProviderConfigVersion {
		pinnedRec := g.findConfigByVersion(providerID, ord.ProviderConfigVersion)
		if pinnedRec == nil {
			errMsg := fmt.Sprintf("未找到订单锁定的密钥版本 v%d", ord.ProviderConfigVersion)
			rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
			return desc.FailureResponse, rec, errors.New(errMsg)
		}
		pinnedCfg, decErr := DecryptConfigMap(g.masterKey, providerID, pinnedRec.ConfigCipher)
		if decErr != nil {
			rec := g.recordNotification(providerID, verified.EventID, pinnedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", decErr.Error())
			return desc.FailureResponse, rec, decErr
		}
		reverified, vErr := plugin.VerifyNotification(ctx, pinnedCfg, headers, rawBody)
		if vErr != nil {
			errMsg := fmt.Sprintf("订单锁定密钥版本 v%d 验签未通过: %v", ord.ProviderConfigVersion, vErr)
			rec := g.recordNotification(providerID, verified.EventID, pinnedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
			return desc.FailureResponse, rec, errors.New(errMsg)
		}
		verified = reverified
		usedRec = pinnedRec
	}

	if verified.AmountFen != ord.AmountFen {
		errMsg := fmt.Sprintf("回调金额与订单应付金额不一致: 期望 %d 分, 实收 %d 分", ord.AmountFen, verified.AmountFen)
		rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
		return desc.FailureResponse, rec, errors.New(errMsg)
	}
	if !verified.Paid {
		errMsg := "回调状态未支付"
		rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", errMsg)
		return desc.FailureResponse, rec, errors.New(errMsg)
	}

	if g.isEventProcessed(providerID, verified.EventID) && ord.Status != "credited" {
		// A concurrent callback may have completed since the initial order lookup.
		ord, _ = g.memberEngine.GetOrder(ord.ID)
		if ord == nil || ord.Status != "credited" {
			return desc.FailureResponse, nil, errors.New("回调事件与订单不匹配")
		}
	}
	if ord.Status == "credited" {
		if g.scanTasks != nil {
			g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.Status = ScanStatusCredited
				t.CreditedAt = ord.CreditedAt
				t.LastUpstreamState = verified.ProviderStatus
				t.LastError = ""
			})
		}
		rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "duplicate", "")
		return desc.SuccessResponse, rec, nil
	}

	creditedOrd, _, err := g.memberEngine.ConfirmPaymentCallback(ord.ID, verified.ProviderTradeNo)
	if err != nil {
		rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "rejected", err.Error())
		return desc.FailureResponse, rec, err
	}
	if g.scanTasks != nil && creditedOrd != nil {
		g.scanTasks.Update(creditedOrd.ID, func(t *ScanTask) {
			t.Status = ScanStatusCredited
			t.CreditedAt = creditedOrd.CreditedAt
			t.LastUpstreamState = verified.ProviderStatus
			t.LastError = ""
		})
	}

	rec := g.recordNotification(providerID, verified.EventID, usedRec, ord.MerchantOrderNo, ord.ID, verified.ProviderTradeNo, verified.AmountFen, rawBody, "processed", "")
	return desc.SuccessResponse, rec, nil
}

func (g *Gateway) ListNotifications(limit int) []NotificationRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	out := make([]NotificationRecord, 0, limit)
	for i := len(g.state.Notifications) - 1; i >= 0 && len(out) < limit; i-- {
		cp := *g.state.Notifications[i]
		cp.PayloadCipher = "" // Never expose encrypted raw payload in list view
		out = append(out, cp)
	}
	return out
}

func (g *Gateway) resolveCandidateConfigs(providerID string, pinnedOrder *membership.RechargeOrder) []*ProviderConfigRecord {
	g.mu.Lock()
	defer g.mu.Unlock()

	if pinnedOrder != nil && pinnedOrder.Provider == providerID && pinnedOrder.ProviderConfigVersion > 0 {
		for _, r := range g.state.Configs {
			if r.ProviderID == providerID && r.Version == pinnedOrder.ProviderConfigVersion {
				return []*ProviderConfigRecord{r}
			}
		}
	}

	var list []*ProviderConfigRecord
	for _, r := range g.state.Configs {
		if r.ProviderID == providerID {
			list = append(list, r)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Version > list[j].Version })
	return list
}

func (g *Gateway) findConfigByVersion(providerID string, version int64) *ProviderConfigRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range g.state.Configs {
		if r.ProviderID == providerID && r.Version == version {
			return r
		}
	}
	return nil
}

func (g *Gateway) isEventProcessed(providerID, eventID string) bool {
	if eventID == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, n := range g.state.Notifications {
		if n.ProviderID == providerID && n.EventID == eventID && (n.Status == "processed" || n.Status == "duplicate") {
			return true
		}
	}
	return false
}

func (g *Gateway) recordNotification(providerID, eventID string, cfgRec *ProviderConfigRecord, merchantOrderNo, orderID, tradeNo string, amountFen int64, rawBody []byte, status, errMsg string) *NotificationRecord {
	g.mu.Lock()
	defer g.mu.Unlock()

	sum := sha256.Sum256(rawBody)
	cipherPayload, _ := EncryptAESGCM(g.masterKey, rawBody, []byte("notify:"+providerID))
	now := time.Now()
	rec := &NotificationRecord{
		ID:              "ntf_" + RandomHex(8),
		ProviderID:      providerID,
		EventID:         eventID,
		MerchantOrderNo: merchantOrderNo,
		OrderID:         orderID,
		ProviderTradeNo: tradeNo,
		AmountFen:       amountFen,
		PayloadDigest:   hex.EncodeToString(sum[:]),
		PayloadCipher:   cipherPayload,
		Status:          status,
		Error:           errMsg,
		CreatedAt:       now,
	}
	if cfgRec != nil {
		rec.ProviderConfigID = cfgRec.ID
		rec.ProviderConfigVersion = cfgRec.Version
	}
	if status == "processed" || status == "duplicate" {
		rec.ProcessedAt = &now
	}
	g.state.Notifications = append(g.state.Notifications, rec)
	if len(g.state.Notifications) > 1000 {
		g.state.Notifications = g.state.Notifications[len(g.state.Notifications)-1000:]
	}
	_ = g.saveLocked()
	cp := *rec
	cp.PayloadCipher = ""
	return &cp
}

func (g *Gateway) latestConfigLocked(providerID string) *ProviderConfigRecord {
	var best *ProviderConfigRecord
	for _, r := range g.state.Configs {
		if r.ProviderID == providerID && (best == nil || r.Version > best.Version) {
			best = r
		}
	}
	return best
}

func (g *Gateway) buildAdminViewLocked(plugin Provider, rec *ProviderConfigRecord, decrypted Config) ProviderAdminView {
	desc := plugin.Descriptor()
	masked := make(map[string]string, len(desc.Fields))
	hasSec := make(map[string]bool, len(desc.Fields))
	for _, f := range desc.Fields {
		val := strings.TrimSpace(decrypted[f.Key])
		if val == "" && f.Default != "" && rec == nil {
			val = f.Default
		}
		if f.Secret {
			hasSec[f.Key] = val != ""
			masked[f.Key] = MaskSecretValue(val)
		} else {
			masked[f.Key] = val
		}
	}
	view := ProviderAdminView{
		ID:           desc.ID,
		Name:         desc.Name,
		Badge:        desc.Badge,
		CheckoutMode: desc.CheckoutMode,
		Fields:       desc.Fields,
		MaskedValues: masked,
		HasSecrets:   hasSec,
	}
	if rec != nil {
		view.Configured = decrypted != nil && plugin.ValidateConfig(decrypted) == nil
		view.Enabled = view.Configured && rec.Enabled
		view.Version = rec.Version
		view.ConfigDigest = rec.ConfigDigest
		view.UpdatedBy = rec.CreatedBy
		ts := rec.CreatedAt
		view.UpdatedAt = &ts
	}
	return view
}

func peekUnencryptedOrderNo(rawBody []byte) string {
	vals, err := ParseFormOrJSONParams(rawBody)
	if err != nil {
		return ""
	}
	return FirstNonEmpty(vals.Get("out_trade_no"), vals.Get("trade_order_id"), vals.Get("out_trade_order"), vals.Get("orderNo"))
}

func (g *Gateway) load() error {
	raw, err := os.ReadFile(g.storageFile)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &g.state)
}

func (g *Gateway) saveLocked() error {
	raw, err := json.MarshalIndent(g.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := g.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.storageFile)
}
