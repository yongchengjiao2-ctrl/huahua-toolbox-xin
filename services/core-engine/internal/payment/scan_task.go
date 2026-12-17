package payment

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

const (
	ScanStatusPending  = "pending"
	ScanStatusCredited = "credited"
	ScanStatusExpired  = "expired"
	ScanStatusClosed   = "closed"
	ScanStatusFailed   = "failed"
)

const (
	// Direct QR payload byte limit above which we automatically encode the compact /api/v1/payment/go/ short URL
	// so phone cameras always scan crisply and QR payloads never exceed 420 bytes.
	compactQRDirectByteLimit = 280
	maxRetainedScanTasks     = 500
)

type ScanTask struct {
	TaskID            string     `json:"taskId"`
	OrderID           string     `json:"orderId"`
	MerchantOrderNo   string     `json:"merchantOrderNo"`
	UserID            string     `json:"userId"`
	Provider          string     `json:"provider"`
	SubPayType        string     `json:"subPayType,omitempty"`
	AmountFen         int64      `json:"amountFen"`
	ProductName       string     `json:"productName"`
	CheckoutMode      string     `json:"checkoutMode"`
	PayCodeURL        string     `json:"payCodeUrl"`
	QRImageURL        string     `json:"qrImageUrl,omitempty"`
	ScanShortURL      string     `json:"scanShortUrl"`
	QRContent         string     `json:"qrContent"`
	QRSvg             string     `json:"qrSvg,omitempty"`
	Status            string     `json:"status"` // pending | credited | expired | closed | failed
	PollCount         int        `json:"pollCount"`
	LastPolledAt      *time.Time `json:"lastPolledAt,omitempty"`
	LastUpstreamState string     `json:"lastUpstreamState,omitempty"`
	LastError         string     `json:"lastError,omitempty"`
	ExpiresAt         *time.Time `json:"expiresAt,omitempty"`
	CreditedAt        *time.Time `json:"creditedAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type CreateOrderOptions struct {
	UserID       string
	TargetTeamID string
	ProductID    string
	ProviderID   string
	SubPayType   string
	PublicOrigin string
}

type CreateOrderOutcome struct {
	Order        *membership.RechargeOrder `json:"order"`
	ScanTask     *ScanTask                 `json:"scanTask"`
	QRSvg        string                    `json:"qrSvg,omitempty"`
	ScanShortURL string                    `json:"scanShortUrl,omitempty"`
}

// ScanTaskManager tracks every order's QR code generation, short checkout link, and active upstream polling lifecycle.
type ScanTaskManager struct {
	mu        sync.RWMutex
	byOrderID map[string]*ScanTask
	byOrderNo map[string]string // merchantOrderNo -> orderID
	byTaskID  map[string]string // taskID -> orderID
	orderSeq  []string          // oldest -> newest orderIDs for bounded retention
}

func NewScanTaskManager() *ScanTaskManager {
	return &ScanTaskManager{
		byOrderID: make(map[string]*ScanTask),
		byOrderNo: make(map[string]string),
		byTaskID:  make(map[string]string),
	}
}

func cloneScanTask(t *ScanTask, includeSVG bool) *ScanTask {
	if t == nil {
		return nil
	}
	cp := *t
	if t.LastPolledAt != nil {
		v := *t.LastPolledAt
		cp.LastPolledAt = &v
	}
	if t.ExpiresAt != nil {
		v := *t.ExpiresAt
		cp.ExpiresAt = &v
	}
	if t.CreditedAt != nil {
		v := *t.CreditedAt
		cp.CreditedAt = &v
	}
	if !includeSVG {
		cp.QRSvg = ""
	}
	return &cp
}

func (m *ScanTaskManager) Register(task *ScanTask) *ScanTask {
	if m == nil || task == nil || strings.TrimSpace(task.OrderID) == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	cp := cloneScanTask(task, true)
	if _, existed := m.byOrderID[cp.OrderID]; !existed {
		m.orderSeq = append(m.orderSeq, cp.OrderID)
	}
	m.byOrderID[cp.OrderID] = cp
	if cp.MerchantOrderNo != "" {
		m.byOrderNo[cp.MerchantOrderNo] = cp.OrderID
	}
	if cp.TaskID != "" {
		m.byTaskID[cp.TaskID] = cp.OrderID
	}
	for len(m.orderSeq) > maxRetainedScanTasks {
		evictID := m.orderSeq[0]
		m.orderSeq = m.orderSeq[1:]
		if old, ok := m.byOrderID[evictID]; ok {
			delete(m.byOrderNo, old.MerchantOrderNo)
			delete(m.byTaskID, old.TaskID)
			delete(m.byOrderID, evictID)
		}
	}
	return cloneScanTask(cp, true)
}

func (m *ScanTaskManager) GetByOrderID(orderID string) (*ScanTask, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.byOrderID[strings.TrimSpace(orderID)]
	if !ok {
		return nil, false
	}
	return cloneScanTask(t, true), true
}

func (m *ScanTaskManager) GetByMerchantOrderNo(orderNo string) (*ScanTask, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	oid, ok := m.byOrderNo[strings.TrimSpace(orderNo)]
	if !ok {
		return nil, false
	}
	t, ok := m.byOrderID[oid]
	if !ok {
		return nil, false
	}
	return cloneScanTask(t, true), true
}

func (m *ScanTaskManager) Get(idOrOrderNo string) (*ScanTask, bool) {
	if m == nil {
		return nil, false
	}
	key := strings.TrimSpace(idOrOrderNo)
	if key == "" {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if t, ok := m.byOrderID[key]; ok {
		return cloneScanTask(t, true), true
	}
	if oid, ok := m.byOrderNo[key]; ok {
		if t, found := m.byOrderID[oid]; found {
			return cloneScanTask(t, true), true
		}
	}
	if oid, ok := m.byTaskID[key]; ok {
		if t, found := m.byOrderID[oid]; found {
			return cloneScanTask(t, true), true
		}
	}
	return nil, false
}

func (m *ScanTaskManager) Update(orderID string, fn func(t *ScanTask)) (*ScanTask, bool) {
	if m == nil || fn == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byOrderID[strings.TrimSpace(orderID)]
	if !ok {
		return nil, false
	}
	fn(t)
	return cloneScanTask(t, true), true
}

func (m *ScanTaskManager) List(userID string, isAdmin bool, limit int) []*ScanTask {
	if m == nil {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	m.mu.RLock()
	out := make([]*ScanTask, 0, len(m.byOrderID))
	for _, t := range m.byOrderID {
		if !isAdmin && userID != "" && t.UserID != userID {
			continue
		}
		out = append(out, cloneScanTask(t, false))
	}
	m.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *ScanTaskManager) ListPendingForPoll(limit int, minPollGap time.Duration, now time.Time) []*ScanTask {
	if m == nil {
		return nil
	}
	if limit <= 0 {
		limit = 10
	}
	m.mu.RLock()
	var candidates []*ScanTask
	for _, t := range m.byOrderID {
		if t.Status != ScanStatusPending {
			continue
		}
		isExpired := t.ExpiresAt != nil && now.After(*t.ExpiresAt)
		if t.LastPolledAt != nil && now.Sub(*t.LastPolledAt) < minPollGap {
			continue
		}
		if t.LastPolledAt == nil && !isExpired && now.Sub(t.CreatedAt) < minPollGap {
			continue
		}
		candidates = append(candidates, cloneScanTask(t, false))
	}
	m.mu.RUnlock()

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].LastPolledAt == nil && candidates[j].LastPolledAt != nil {
			return true
		}
		if candidates[i].LastPolledAt != nil && candidates[j].LastPolledAt == nil {
			return false
		}
		if candidates[i].LastPolledAt != nil && candidates[j].LastPolledAt != nil {
			return candidates[i].LastPolledAt.Before(*candidates[j].LastPolledAt)
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// SelectCompactQRContent keeps direct payment QR strings (e.g. weixin://..., https://qr.alipay.com/...)
// when <= 280 bytes and not an image URL, and falls back to the compact /api/v1/payment/go/{orderNo} short URL
// when the upstream checkout link is long (e.g. Alipay page pay, Epay submit.php) or is an image URL.
func SelectCompactQRContent(payCodeURL, scanShortURL string) string {
	direct := strings.TrimSpace(payCodeURL)
	shortURL := strings.TrimSpace(scanShortURL)
	if direct != "" && len([]byte(direct)) <= compactQRDirectByteLimit && !isLikelyQRImageURL(direct) {
		return direct
	}
	if shortURL != "" {
		return shortURL
	}
	return direct
}

func (g *Gateway) SetQRGenerator(fn func(content string, pixelSize int) string) {
	if fn == nil {
		return
	}
	g.mu.Lock()
	g.qrGenerator = fn
	g.mu.Unlock()
}

func (g *Gateway) RenderQRCodeSVG(content string, pixelSize int) string {
	g.mu.Lock()
	fn := g.qrGenerator
	g.mu.Unlock()
	if fn == nil {
		fn = GenerateQRCodeSVG
	}
	if strings.TrimSpace(content) == "" {
		return ""
	}
	return fn(content, pixelSize)
}

func (g *Gateway) BuildScanShortURL(publicOrigin, merchantOrderNo string) string {
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}
	return origin + "/api/v1/payment/go/" + strings.TrimSpace(merchantOrderNo)
}

func (g *Gateway) GetScanTask(idOrOrderNo string) (*ScanTask, bool) {
	if g.scanTasks == nil {
		return nil, false
	}
	return g.scanTasks.Get(idOrOrderNo)
}

func (g *Gateway) ListScanTasks(userID string, isAdmin bool, limit int) []*ScanTask {
	if g.scanTasks == nil {
		return []*ScanTask{}
	}
	tasks := g.scanTasks.List(userID, isAdmin, limit)
	if tasks == nil {
		return []*ScanTask{}
	}
	return tasks
}

// EnsureScanTaskForOrder returns the existing ScanTask or lazily builds one for persisted orders created before restart.
func (g *Gateway) EnsureScanTaskForOrder(ord *membership.RechargeOrder, publicOrigin string) *ScanTask {
	if ord == nil || ord.Provider == membership.ManualProvider {
		return nil
	}
	if existing, ok := g.scanTasks.GetByOrderID(ord.ID); ok {
		// Sync terminal order states from membership engine if changed out-of-band
		if ord.Status == "credited" && existing.Status != ScanStatusCredited {
			if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.Status = ScanStatusCredited
				t.CreditedAt = ord.CreditedAt
			}); ok2 {
				return updated
			}
		}
		return existing
	}

	shortURL := g.BuildScanShortURL(publicOrigin, ord.MerchantOrderNo)
	qrImageURL := ""
	if isLikelyQRImageURL(ord.PayCodeURL) {
		qrImageURL = ord.PayCodeURL
	}
	qrContent := SelectCompactQRContent(ord.PayCodeURL, shortURL)
	status := mapOrderToScanStatus(ord)
	task := &ScanTask{
		TaskID:          "scan_" + RandomHex(8),
		OrderID:         ord.ID,
		MerchantOrderNo: ord.MerchantOrderNo,
		UserID:          ord.UserID,
		Provider:        ord.Provider,
		AmountFen:       ord.AmountFen,
		ProductName:     ord.ProductName,
		CheckoutMode:    FirstNonEmpty(ord.CheckoutMode, "qr_code"),
		PayCodeURL:      ord.PayCodeURL,
		QRImageURL:      qrImageURL,
		ScanShortURL:    shortURL,
		QRContent:       qrContent,
		QRSvg:           g.RenderQRCodeSVG(qrContent, 220),
		Status:          status,
		LastError:       ord.LastError,
		ExpiresAt:       ord.ExpiresAt,
		CreditedAt:      ord.CreditedAt,
		CreatedAt:       ord.CreatedAt,
	}
	return g.scanTasks.Register(task)
}

func mapOrderToScanStatus(ord *membership.RechargeOrder) string {
	if ord == nil {
		return ScanStatusFailed
	}
	switch ord.Status {
	case "credited":
		return ScanStatusCredited
	case "closed":
		return ScanStatusClosed
	case "create_failed":
		return ScanStatusFailed
	default:
		if ord.ExpiresAt != nil && time.Now().After(*ord.ExpiresAt) {
			return ScanStatusExpired
		}
		return ScanStatusPending
	}
}

// CreateOrderWithOptions creates a payment order, invokes the provider, generates compact QR + SVG,
// and registers a live ScanTask for active polling and mobile short-URL checkout.
func (g *Gateway) CreateOrderWithOptions(ctx context.Context, opts CreateOrderOptions) (*CreateOrderOutcome, error) {
	providerID := strings.TrimSpace(opts.ProviderID)
	if providerID == "" {
		providerID = ProviderWeChatNative
	}
	subPayType := strings.TrimSpace(opts.SubPayType)
	origin := strings.TrimRight(strings.TrimSpace(opts.PublicOrigin), "/")
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}

	if providerID == ProviderLocalSandbox {
		if !g.IsSandboxAllowed() {
			return nil, errors.New("当前生产服务器模式已禁用无签名沙盒渠道，请选择真实支付渠道充值")
		}
		ord, err := g.memberEngine.CreateRechargeOrderForTarget(opts.UserID, opts.ProductID, ProviderLocalSandbox, "", opts.TargetTeamID)
		if err != nil {
			return nil, err
		}
		exp := time.Now().Add(30 * time.Minute)
		ord, err = g.memberEngine.AttachOrderCheckout(
			ord.ID,
			"sandbox-local",
			1,
			"sandbox",
			fmt.Sprintf("sandbox://confirm?order=%s&fen=%d", ord.MerchantOrderNo, ord.AmountFen),
			exp,
		)
		if err != nil {
			return nil, err
		}
		shortURL := g.BuildScanShortURL(origin, ord.MerchantOrderNo)
		qrContent := SelectCompactQRContent(ord.PayCodeURL, shortURL)
		qrSvg := g.RenderQRCodeSVG(qrContent, 220)
		task := g.scanTasks.Register(&ScanTask{
			TaskID:          "scan_" + RandomHex(8),
			OrderID:         ord.ID,
			MerchantOrderNo: ord.MerchantOrderNo,
			UserID:          ord.UserID,
			Provider:        ord.Provider,
			SubPayType:      subPayType,
			AmountFen:       ord.AmountFen,
			ProductName:     ord.ProductName,
			CheckoutMode:    ord.CheckoutMode,
			PayCodeURL:      ord.PayCodeURL,
			ScanShortURL:    shortURL,
			QRContent:       qrContent,
			QRSvg:           qrSvg,
			Status:          ScanStatusPending,
			ExpiresAt:       ord.ExpiresAt,
			CreatedAt:       ord.CreatedAt,
		})
		return &CreateOrderOutcome{
			Order:        ord,
			ScanTask:     task,
			QRSvg:        qrSvg,
			ScanShortURL: shortURL,
		}, nil
	}

	plugin, ok := g.providers[providerID]
	if !ok {
		return nil, fmt.Errorf("未知的支付渠道: %s", providerID)
	}

	g.mu.Lock()
	latestRec := g.latestConfigLocked(providerID)
	var decryptedCfg Config
	if latestRec != nil && latestRec.Enabled {
		var err error
		decryptedCfg, err = DecryptConfigMap(g.masterKey, providerID, latestRec.ConfigCipher)
		if err != nil {
			g.mu.Unlock()
			return nil, fmt.Errorf("解密渠道配置失败: %w", err)
		}
	}
	g.mu.Unlock()

	if latestRec == nil || !latestRec.Enabled {
		return nil, fmt.Errorf("支付渠道【%s】尚未在后台配置或未启用，请管理员前往「⚙ 管理员后台 & 环境设置」配置密钥", plugin.Descriptor().Name)
	}

	if err := plugin.ValidateConfig(decryptedCfg); err != nil {
		return nil, fmt.Errorf("支付渠道配置不可用")
	}
	ord, err := g.memberEngine.CreateRechargeOrderForTarget(opts.UserID, opts.ProductID, providerID, "", opts.TargetTeamID)
	if err != nil {
		return nil, err
	}

	notifyURL := origin + "/api/v1/payment/notify/" + providerID
	returnURL := origin + "/?paid_order=" + ord.MerchantOrderNo
	expiresAt := time.Now().Add(15 * time.Minute)
	shortURL := g.BuildScanShortURL(origin, ord.MerchantOrderNo)

	checkout, err := plugin.CreateOrder(ctx, decryptedCfg, CreateOrderRequest{
		MerchantOrderNo: ord.MerchantOrderNo,
		Description:     ord.ProductName,
		AmountFen:       ord.AmountFen,
		Currency:        "CNY",
		NotifyURL:       notifyURL,
		ReturnURL:       returnURL,
		SubPayType:      subPayType,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		g.memberEngine.MarkOrderCreateFailed(ord.ID, err.Error())
		g.scanTasks.Register(&ScanTask{
			TaskID:          "scan_" + RandomHex(8),
			OrderID:         ord.ID,
			MerchantOrderNo: ord.MerchantOrderNo,
			UserID:          ord.UserID,
			Provider:        ord.Provider,
			SubPayType:      subPayType,
			AmountFen:       ord.AmountFen,
			ProductName:     ord.ProductName,
			CheckoutMode:    plugin.Descriptor().CheckoutMode,
			ScanShortURL:    shortURL,
			Status:          ScanStatusFailed,
			LastError:       err.Error(),
			CreatedAt:       ord.CreatedAt,
		})
		return nil, err
	}

	ord, err = g.memberEngine.AttachOrderCheckout(
		ord.ID,
		latestRec.ID,
		latestRec.Version,
		checkout.Mode,
		checkout.Value,
		checkout.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}

	qrContent := SelectCompactQRContent(ord.PayCodeURL, shortURL)
	qrSvg := g.RenderQRCodeSVG(qrContent, 220)
	task := g.scanTasks.Register(&ScanTask{
		TaskID:          "scan_" + RandomHex(8),
		OrderID:         ord.ID,
		MerchantOrderNo: ord.MerchantOrderNo,
		UserID:          ord.UserID,
		Provider:        ord.Provider,
		SubPayType:      subPayType,
		AmountFen:       ord.AmountFen,
		ProductName:     ord.ProductName,
		CheckoutMode:    ord.CheckoutMode,
		PayCodeURL:      ord.PayCodeURL,
		QRImageURL:      checkout.QRImageURL,
		ScanShortURL:    shortURL,
		QRContent:       qrContent,
		QRSvg:           qrSvg,
		Status:          ScanStatusPending,
		ExpiresAt:       ord.ExpiresAt,
		CreatedAt:       ord.CreatedAt,
	})

	return &CreateOrderOutcome{
		Order:        ord,
		ScanTask:     task,
		QRSvg:        qrSvg,
		ScanShortURL: shortURL,
	}, nil
}

// SyncOrder actively queries the upstream provider on the order's pinned config version,
// verifies exact fen amount, credits membership/points idempotently if paid, and updates ScanTask state.
func (g *Gateway) SyncOrder(ctx context.Context, orderID string) (*membership.RechargeOrder, *ScanTask, error) {
	ord, ok := g.memberEngine.GetOrder(orderID)
	if !ok {
		ord, ok = g.memberEngine.GetOrderByMerchantNo(orderID)
	}
	if !ok {
		return nil, nil, errors.New("充值订单不存在")
	}

	task := g.EnsureScanTaskForOrder(ord, "")

	if ord.Status == "credited" {
		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.Status = ScanStatusCredited
			t.CreditedAt = ord.CreditedAt
			t.LastError = ""
		}); ok2 {
			task = updated
		}
		return ord, task, nil
	}
	if ord.Status != "pending" {
		st := mapOrderToScanStatus(ord)
		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.Status = st
		}); ok2 {
			task = updated
		}
		return ord, task, nil
	}

	now := time.Now()
	isExpired := ord.ExpiresAt != nil && now.After(*ord.ExpiresAt)

	if ord.Provider == ProviderLocalSandbox {
		if isExpired {
			if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.Status = ScanStatusExpired
				t.LastUpstreamState = "EXPIRED"
			}); ok2 {
				task = updated
			}
		}
		return ord, task, nil
	}

	plugin, ok := g.providers[ord.Provider]
	if !ok {
		return ord, task, fmt.Errorf("未知的支付渠道: %s", ord.Provider)
	}
	querier, ok := plugin.(OrderQuerier)
	if !ok {
		return ord, task, nil
	}

	var cfgRec *ProviderConfigRecord
	if ord.ProviderConfigVersion > 0 {
		cfgRec = g.findConfigByVersion(ord.Provider, ord.ProviderConfigVersion)
	}
	if cfgRec == nil {
		g.mu.Lock()
		cfgRec = g.latestConfigLocked(ord.Provider)
		g.mu.Unlock()
	}
	if cfgRec == nil {
		err := fmt.Errorf("未找到渠道 %s 对应的密钥配置", ord.Provider)
		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.PollCount++
			ts := time.Now()
			t.LastPolledAt = &ts
			t.LastError = err.Error()
			if isExpired {
				t.Status = ScanStatusExpired
			}
		}); ok2 {
			task = updated
		}
		return ord, task, err
	}

	cfg, decErr := DecryptConfigMap(g.masterKey, ord.Provider, cfgRec.ConfigCipher)
	if decErr != nil {
		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.PollCount++
			ts := time.Now()
			t.LastPolledAt = &ts
			t.LastError = decErr.Error()
		}); ok2 {
			task = updated
		}
		return ord, task, decErr
	}

	res, qErr := querier.QueryOrder(ctx, cfg, QueryOrderRequest{
		MerchantOrderNo: ord.MerchantOrderNo,
		ProviderTradeNo: ord.ProviderTradeNo,
	})
	pollTime := time.Now()
	if qErr != nil {
		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.PollCount++
			t.LastPolledAt = &pollTime
			t.LastError = qErr.Error()
			if isExpired {
				t.Status = ScanStatusExpired
				t.LastUpstreamState = "EXPIRED"
			}
		}); ok2 {
			task = updated
		}
		return ord, task, qErr
	}

	if res.Paid {
		// Strict fen-level amount verification before crediting!
		if res.AmountFen > 0 && res.AmountFen != ord.AmountFen {
			amtErr := fmt.Errorf("主动查单金额与订单应付金额不一致: 期望 %d 分, 上游返回 %d 分", ord.AmountFen, res.AmountFen)
			if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.PollCount++
				t.LastPolledAt = &pollTime
				t.LastUpstreamState = res.ProviderStatus
				t.LastError = amtErr.Error()
			}); ok2 {
				task = updated
			}
			return ord, task, amtErr
		}
		if res.AmountFen <= 0 && ord.Provider != ProviderXunHuPay {
			amtErr := errors.New("主动查单缺少上游实付金额，拒绝自动入账")
			if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.PollCount++
				t.LastPolledAt = &pollTime
				t.LastUpstreamState = res.ProviderStatus
				t.LastError = amtErr.Error()
			}); ok2 {
				task = updated
			}
			return ord, task, amtErr
		}

		tradeNo := FirstNonEmpty(res.ProviderTradeNo, "QUERY-"+ord.MerchantOrderNo)
		updatedOrd, _, cErr := g.memberEngine.ConfirmPaymentCallback(ord.ID, tradeNo)
		if cErr != nil {
			if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
				t.PollCount++
				t.LastPolledAt = &pollTime
				t.LastUpstreamState = res.ProviderStatus
				t.LastError = cErr.Error()
			}); ok2 {
				task = updated
			}
			return ord, task, cErr
		}

		// Audit the active query credit idempotently in notification inbox
		eventID := "query:" + tradeNo
		if !g.isEventProcessed(ord.Provider, eventID) {
			g.recordNotification(
				ord.Provider,
				eventID,
				cfgRec,
				ord.MerchantOrderNo,
				ord.ID,
				tradeNo,
				ord.AmountFen,
				[]byte(fmt.Sprintf(`{"source":"active_query","status":%q,"tradeNo":%q}`, res.ProviderStatus, tradeNo)),
				"processed",
				"",
			)
		}

		if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
			t.PollCount++
			t.LastPolledAt = &pollTime
			t.LastUpstreamState = res.ProviderStatus
			t.LastError = ""
			t.Status = ScanStatusCredited
			t.CreditedAt = updatedOrd.CreditedAt
		}); ok2 {
			task = updated
		}
		return updatedOrd, task, nil
	}

	nextStatus := ScanStatusPending
	upstreamState := res.ProviderStatus
	if res.Closed {
		nextStatus = ScanStatusClosed
	} else if isExpired {
		nextStatus = ScanStatusExpired
		if upstreamState == "" {
			upstreamState = "EXPIRED"
		}
	}
	if updated, ok2 := g.scanTasks.Update(ord.ID, func(t *ScanTask) {
		t.PollCount++
		t.LastPolledAt = &pollTime
		t.LastUpstreamState = upstreamState
		t.LastError = ""
		t.Status = nextStatus
	}); ok2 {
		task = updated
	}
	return ord, task, nil
}

// SetScanPollInterval overrides the background poller interval (primarily for deterministic tests).
func (g *Gateway) SetScanPollInterval(d time.Duration) {
	if d <= 0 {
		return
	}
	g.pollerMu.Lock()
	g.pollInterval = d
	g.pollerMu.Unlock()
}

// StartScanPoller starts the background goroutine that actively polls up to 10 pending real-provider orders every 5s.
func (g *Gateway) StartScanPoller(ctx context.Context) {
	g.pollerMu.Lock()
	if g.pollerCancel != nil {
		g.pollerMu.Unlock()
		return
	}
	interval := g.pollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	pollCtx, cancel := context.WithCancel(ctx)
	g.pollerCancel = cancel
	g.pollerMu.Unlock()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				g.PollPendingScanTasks(pollCtx)
			}
		}
	}()
}

// StopScanPoller stops the background scan poller if running.
func (g *Gateway) StopScanPoller() {
	g.pollerMu.Lock()
	cancel := g.pollerCancel
	g.pollerCancel = nil
	g.pollerMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PollPendingScanTasks polls up to 10 pending orders concurrently (skipping orders polled < pollInterval ago and closing expired tasks).
func (g *Gateway) PollPendingScanTasks(ctx context.Context) int {
	g.pollerMu.Lock()
	minGap := g.pollInterval
	g.pollerMu.Unlock()
	if minGap <= 0 {
		minGap = 5 * time.Second
	}

	now := time.Now()
	tasks := g.scanTasks.ListPendingForPoll(10, minGap, now)
	var wg sync.WaitGroup
	var polledMu sync.Mutex
	polled := 0
	for _, t := range tasks {
		if ctx.Err() != nil {
			break
		}
		if t.Provider == ProviderLocalSandbox {
			if t.ExpiresAt != nil && now.After(*t.ExpiresAt) {
				g.scanTasks.Update(t.OrderID, func(st *ScanTask) {
					st.Status = ScanStatusExpired
					st.LastUpstreamState = "EXPIRED"
				})
			}
			continue
		}
		orderID := t.OrderID
		wg.Add(1)
		go func() {
			defer wg.Done()
			callCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			_, _, _ = g.SyncOrder(callCtx, orderID)
			polledMu.Lock()
			polled++
			polledMu.Unlock()
		}()
	}
	wg.Wait()
	return polled
}

// =============================================================================
// Pure-Go ISO/IEC 18004 QR Code SVG Generator (Versions 1..14, Level L)
// Zero-dependency implementation so internal/payment can produce real scannable
// QR SVGs independently without circular imports on usportal.
// =============================================================================

type qrVersionSpec struct {
	version       int
	size          int
	totalCodeword int
	ecPerBlock    int
	blocksG1      int
	dataPerG1     int
	blocksG2      int
	dataPerG2     int
	alignments    []int
}

var paymentQRVersionsL = []qrVersionSpec{
	{1, 21, 26, 7, 1, 19, 0, 0, nil},
	{2, 25, 44, 10, 1, 34, 0, 0, []int{6, 18}},
	{3, 29, 70, 15, 1, 55, 0, 0, []int{6, 22}},
	{4, 33, 100, 20, 1, 80, 0, 0, []int{6, 26}},
	{5, 37, 134, 26, 1, 108, 0, 0, []int{6, 30}},
	{6, 41, 172, 18, 2, 68, 0, 0, []int{6, 34}},
	{7, 45, 196, 20, 2, 78, 0, 0, []int{6, 22, 38}},
	{8, 49, 242, 24, 2, 97, 0, 0, []int{6, 24, 42}},
	{9, 53, 292, 30, 2, 116, 0, 0, []int{6, 26, 46}},
	{10, 57, 346, 18, 2, 68, 2, 69, []int{6, 28, 50}},
	{11, 61, 404, 20, 4, 81, 0, 0, []int{6, 30, 54}},
	{12, 65, 466, 24, 2, 92, 2, 93, []int{6, 32, 58}},
	{13, 69, 532, 26, 4, 107, 0, 0, []int{6, 34, 62}},
	{14, 73, 581, 30, 3, 115, 1, 116, []int{6, 26, 46, 66}},
}

// GenerateQRCodeSVG encodes content into a real scannable ISO/IEC 18004 QR code SVG string.
func GenerateQRCodeSVG(content string, pixelSize int) string {
	if pixelSize <= 0 {
		pixelSize = 220
	}
	matrix, ok := encodePaymentQRMatrix([]byte(content))
	if !ok {
		if len(content) > 455 {
			matrix, ok = encodePaymentQRMatrix([]byte(content[:455]))
		}
		if !ok {
			return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 21 21"><rect width="21" height="21" fill="#fff"/></svg>`, pixelSize, pixelSize)
		}
	}

	n := len(matrix)
	quiet := 4
	total := n + quiet*2
	var b strings.Builder
	b.Grow(n * n * 16)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, pixelSize, pixelSize, total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, total, total)
	b.WriteString(`<path fill="#111827" d="`)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if matrix[y][x] {
				fmt.Fprintf(&b, "M%d,%dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

func encodePaymentQRMatrix(payload []byte) ([][]bool, bool) {
	var spec *qrVersionSpec
	for i := range paymentQRVersionsL {
		v := &paymentQRVersionsL[i]
		dataCap := v.blocksG1*v.dataPerG1 + v.blocksG2*v.dataPerG2
		headerBits := 4 + 8
		if v.version >= 10 {
			headerBits = 4 + 16
		}
		neededBytes := (headerBits + len(payload)*8 + 7) / 8
		if neededBytes <= dataCap {
			spec = v
			break
		}
	}
	if spec == nil {
		return nil, false
	}

	dataCap := spec.blocksG1*spec.dataPerG1 + spec.blocksG2*spec.dataPerG2
	bits := make([]bool, 0, dataCap*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, ((val>>i)&1) == 1)
		}
	}

	appendBits(0b0100, 4)
	if spec.version >= 10 {
		appendBits(len(payload), 16)
	} else {
		appendBits(len(payload), 8)
	}
	for _, by := range payload {
		appendBits(int(by), 8)
	}
	rem := dataCap*8 - len(bits)
	if rem > 4 {
		rem = 4
	}
	appendBits(0, rem)
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	dataCodewords := make([]byte, len(bits)/8)
	for i := range dataCodewords {
		var by byte
		for bit := 0; bit < 8; bit++ {
			if bits[i*8+bit] {
				by |= 1 << (7 - bit)
			}
		}
		dataCodewords[i] = by
	}
	padBytes := []byte{0xEC, 0x11}
	for i := 0; len(dataCodewords) < dataCap; i++ {
		dataCodewords = append(dataCodewords, padBytes[i%2])
	}

	numBlocks := spec.blocksG1 + spec.blocksG2
	dataBlocks := make([][]byte, 0, numBlocks)
	ecBlocks := make([][]byte, 0, numBlocks)
	offset := 0
	genPoly := payRSGeneratorPoly(spec.ecPerBlock)
	for i := 0; i < spec.blocksG1; i++ {
		blk := dataCodewords[offset : offset+spec.dataPerG1]
		offset += spec.dataPerG1
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, payRSComputeRemainder(blk, genPoly))
	}
	for i := 0; i < spec.blocksG2; i++ {
		blk := dataCodewords[offset : offset+spec.dataPerG2]
		offset += spec.dataPerG2
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, payRSComputeRemainder(blk, genPoly))
	}

	finalCodewords := make([]byte, 0, spec.totalCodeword)
	maxDataLen := spec.dataPerG1
	if spec.dataPerG2 > maxDataLen {
		maxDataLen = spec.dataPerG2
	}
	for i := 0; i < maxDataLen; i++ {
		for _, blk := range dataBlocks {
			if i < len(blk) {
				finalCodewords = append(finalCodewords, blk[i])
			}
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for _, ec := range ecBlocks {
			finalCodewords = append(finalCodewords, ec[i])
		}
	}

	n := spec.size
	baseMod := make([][]bool, n)
	isFunc := make([][]bool, n)
	for i := 0; i < n; i++ {
		baseMod[i] = make([]bool, n)
		isFunc[i] = make([]bool, n)
	}
	setFunc := func(x, y int, dark bool) {
		if x >= 0 && x < n && y >= 0 && y < n {
			baseMod[y][x] = dark
			isFunc[y][x] = true
		}
	}

	drawFinder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || x >= n || y < 0 || y >= n {
					continue
				}
				adx, ady := dx, dy
				if adx < 0 {
					adx = -adx
				}
				if ady < 0 {
					ady = -ady
				}
				dist := adx
				if ady > dist {
					dist = ady
				}
				setFunc(x, y, dist != 2 && dist != 4)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(n-4, 3)
	drawFinder(3, n-4)

	if len(spec.alignments) > 0 {
		for _, ay := range spec.alignments {
			for _, ax := range spec.alignments {
				if (ax == 6 && ay == 6) || (ax == 6 && ay == n-7) || (ax == n-7 && ay == 6) {
					continue
				}
				for dy := -2; dy <= 2; dy++ {
					for dx := -2; dx <= 2; dx++ {
						adx, ady := dx, dy
						if adx < 0 {
							adx = -adx
						}
						if ady < 0 {
							ady = -ady
						}
						dist := adx
						if ady > dist {
							dist = ady
						}
						setFunc(ax+dx, ay+dy, dist != 1)
					}
				}
			}
		}
	}

	for i := 0; i < n; i++ {
		if !isFunc[6][i] {
			setFunc(i, 6, i%2 == 0)
		}
		if !isFunc[i][6] {
			setFunc(6, i, i%2 == 0)
		}
	}

	setFunc(8, n-8, true)
	for i := 0; i <= 8; i++ {
		if i != 6 {
			setFunc(8, i, false)
			setFunc(i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		setFunc(n-1-i, 8, false)
	}
	for i := 0; i < 7; i++ {
		setFunc(8, n-1-i, false)
	}

	if spec.version >= 7 {
		vBits := payQRVersionInfoBits(spec.version)
		for i := 0; i < 18; i++ {
			bit := ((vBits >> i) & 1) == 1
			a := n - 11 + i%3
			b := i / 3
			setFunc(a, b, bit)
			setFunc(b, a, bit)
		}
	}

	bitIdx := 0
	totalBits := len(finalCodewords) * 8
	upward := true
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < n; vert++ {
			y := vert
			if upward {
				y = n - 1 - vert
			}
			for j := 0; j < 2; j++ {
				x := right - j
				if !isFunc[y][x] {
					dark := false
					if bitIdx < totalBits {
						dark = ((finalCodewords[bitIdx/8] >> (7 - bitIdx%8)) & 1) == 1
					}
					baseMod[y][x] = dark
					bitIdx++
				}
			}
		}
		upward = !upward
	}

	bestPenalty := int(^uint(0) >> 1)
	var bestMatrix [][]bool
	for mask := 0; mask < 8; mask++ {
		cand := make([][]bool, n)
		for y := 0; y < n; y++ {
			cand[y] = make([]bool, n)
			copy(cand[y], baseMod[y])
			for x := 0; x < n; x++ {
				if !isFunc[y][x] && payQRMaskCondition(mask, x, y) {
					cand[y][x] = !cand[y][x]
				}
			}
		}
		payQRApplyFormatBits(cand, mask)
		p := payQRComputePenalty(cand)
		if p < bestPenalty {
			bestPenalty = p
			bestMatrix = cand
		}
	}
	return bestMatrix, true
}

func payQRMaskCondition(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return (x*y)%2+(x*y)%3 == 0
	case 6:
		return ((x*y)%2+(x*y)%3)%2 == 0
	case 7:
		return ((x+y)%2+(x*y)%3)%2 == 0
	default:
		return false
	}
}

func payQRFormatInfoBits(mask int) int {
	data := (0b01 << 3) | (mask & 0x07)
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	return ((data << 10) | rem) ^ 0x5412
}

func payQRApplyFormatBits(m [][]bool, mask int) {
	bits := payQRFormatInfoBits(mask)
	n := len(m)
	bitAt := func(b int) bool { return ((bits >> b) & 1) == 1 }
	for col := 0; col <= 5; col++ {
		m[8][col] = bitAt(14 - col)
	}
	m[8][7] = bitAt(8)
	m[8][8] = bitAt(7)
	m[7][8] = bitAt(6)
	for row := 5; row >= 0; row-- {
		m[row][8] = bitAt(row)
	}
	for i := 0; i < 7; i++ {
		m[n-1-i][8] = bitAt(14 - i)
	}
	m[n-8][8] = true
	for i := 0; i < 8; i++ {
		m[8][n-8+i] = bitAt(7 - i)
	}
}

func payQRVersionInfoBits(ver int) int {
	rem := ver
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	return (ver << 12) | rem
}

func payQRComputePenalty(m [][]bool) int {
	n := len(m)
	penalty := 0
	for y := 0; y < n; y++ {
		runColor := m[y][0]
		runLen := 1
		for x := 1; x < n; x++ {
			if m[y][x] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					penalty += 3 + (runLen - 5)
				}
				runColor = m[y][x]
				runLen = 1
			}
		}
		if runLen >= 5 {
			penalty += 3 + (runLen - 5)
		}
	}
	for x := 0; x < n; x++ {
		runColor := m[0][x]
		runLen := 1
		for y := 1; y < n; y++ {
			if m[y][x] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					penalty += 3 + (runLen - 5)
				}
				runColor = m[y][x]
				runLen = 1
			}
		}
		if runLen >= 5 {
			penalty += 3 + (runLen - 5)
		}
	}
	for y := 0; y < n-1; y++ {
		for x := 0; x < n-1; x++ {
			c := m[y][x]
			if c == m[y][x+1] && c == m[y+1][x] && c == m[y+1][x+1] {
				penalty += 3
			}
		}
	}
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if m[y][x] {
				dark++
			}
		}
	}
	total := n * n
	k := dark*20 - total*10
	if k < 0 {
		k = -k
	}
	penalty += (k / total) * 10
	return penalty
}

func payGFMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		if (z & 0x80) != 0 {
			z = (z << 1) ^ 0x1D
		} else {
			z <<= 1
		}
		if ((y >> i) & 1) != 0 {
			z ^= x
		}
	}
	return z
}

func payRSGeneratorPoly(degree int) []byte {
	poly := make([]byte, degree)
	poly[degree-1] = 1
	var root byte = 1
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			poly[j] = payGFMul(poly[j], root)
			if j+1 < degree {
				poly[j] ^= poly[j+1]
			}
		}
		root = payGFMul(root, 0x02)
	}
	return poly
}

func payRSComputeRemainder(data, gen []byte) []byte {
	rem := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, g := range gen {
			rem[i] ^= payGFMul(g, factor)
		}
	}
	return rem
}
