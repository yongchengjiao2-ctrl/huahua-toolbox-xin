package siteadmin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cachedFileDigest struct {
	sizeBytes   int64
	modUnixNano int64
	sha256Hex   string
}

// Service orchestrates the unified website management engine:
// login audit & account risk control, payment destination routing & payout ledger,
// anti-bot human verification, and unified software release/download center.
type Service struct {
	store        *Store
	antibot      *antiBotEngine
	now          func() time.Time
	actionMu     sync.RWMutex
	onUserAction func(userID, action, reason string) error
	streams      streamCache
	digestMu     sync.Mutex
	digestCache  map[string]cachedFileDigest
}

// NewService constructs a durable SiteAdmin service backed by <DataDir>/site_admin_state.json.
func NewService(cfg Config) (*Service, error) {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	store, err := newStore(cfg, nowFn)
	if err != nil {
		return nil, err
	}
	ab := newAntiBotEngine(store, cfg.HTTPClient, nowFn)
	return &Service{
		store:        store,
		antibot:      ab,
		now:          nowFn,
		onUserAction: cfg.OnUserAction,
		digestCache:  make(map[string]cachedFileDigest),
	}, nil
}

// SetExternalSQLSyncHook registers a callback invoked with a fused snapshot after state mutations.
func (s *Service) SetExternalSQLSyncHook(hook ExternalSQLSyncHook) {
	s.store.SetExternalSQLSyncHook(hook)
}

// ExportStoreSnapshot returns a deep-cloned snapshot aligned with 002_fusion_*.sql tables.
func (s *Service) ExportStoreSnapshot() StoreSnapshot {
	return s.store.ExportSnapshot()
}

// SetOnUserAction registers the upstream auth.Service hook for revoke_sessions / ban / unban / bot sync.
func (s *Service) SetOnUserAction(fn func(userID, action, reason string) error) {
	s.actionMu.Lock()
	defer s.actionMu.Unlock()
	s.onUserAction = fn
}

func (s *Service) getOnUserAction() func(userID, action, reason string) error {
	s.actionMu.RLock()
	defer s.actionMu.RUnlock()
	return s.onUserAction
}

// =============================================================================
// Module 1: Unified Login Audit & Account Risk Control
// =============================================================================

func normalizeLoginMethod(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case LoginMethodPassword, LoginMethodSMS, LoginMethodWeChatQR, LoginMethodTokenRefresh:
		return strings.ToLower(strings.TrimSpace(m))
	default:
		return LoginMethodPassword
	}
}

func normalizeClientSurface(surface string) string {
	switch strings.ToLower(strings.TrimSpace(surface)) {
	case SurfaceWebsite, "web":
		return SurfaceWebsite
	case SurfaceDownloadCenter, "download":
		return SurfaceDownloadCenter
	case SurfaceDesktopApp, "app", "desktop":
		return SurfaceDesktopApp
	default:
		return SurfaceWebsite
	}
}

// RecordLoginEvent persists a login audit entry and updates user risk telemetry.
func (s *Service) RecordLoginEvent(ev LoginAuditEvent) (*LoginAuditEvent, error) {
	now := s.now()
	if strings.TrimSpace(ev.ID) == "" {
		ev.ID = "lg_" + randomHex(8)
	}
	ev.UserID = strings.TrimSpace(ev.UserID)
	ev.Username = strings.TrimSpace(ev.Username)
	ev.Phone = strings.TrimSpace(ev.Phone)
	ev.Method = normalizeLoginMethod(ev.Method)
	ev.ClientSurface = normalizeClientSurface(ev.ClientSurface)
	ev.IP = normalizeIP(ev.IP)
	ev.UserAgent = strings.TrimSpace(ev.UserAgent)
	ev.MachineID = strings.TrimSpace(ev.MachineID)
	ev.RiskReason = strings.TrimSpace(ev.RiskReason)
	ev.FailureReason = strings.TrimSpace(ev.FailureReason)
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = now
	}

	s.store.mu.Lock()
	// Enrich bot suspicion flag if user or IP is already flagged
	if ev.UserID != "" {
		ur := s.store.getOrCreateUserRiskLocked(ev.UserID, ev.Username)
		if ev.Username != "" {
			ur.Username = ev.Username
		}
		if ev.Phone != "" {
			ur.Phone = ev.Phone
		}
		if ev.Success {
			ts := ev.CreatedAt
			ur.LastLoginAt = &ts
			ur.LastLoginIP = ev.IP
			if ev.MachineID != "" {
				ur.LastMachineID = ev.MachineID
			}
			if ev.HumanVerified && ur.ForceHumanCheck {
				ur.ForceHumanCheck = false
			}
		}
		ur.UpdatedAt = now
		if ur.IsBot {
			ev.IsBotSuspect = true
			if ev.RiskReason == "" {
				ev.RiskReason = defaultNonEmpty(ur.BotReason, "账号已标记为机器人风险账号")
			}
		}
	}
	if botIP, exists := s.store.state.AutoFlaggedBotIPs[ev.IP]; exists && botIP != nil {
		ev.IsBotSuspect = true
		if ev.RiskReason == "" {
			ev.RiskReason = botIP.Reason
		}
	}
	if ipInList(ev.IP, s.store.state.AntiBotConfig.IPBlacklist) {
		ev.IsBotSuspect = true
		if ev.RiskReason == "" {
			ev.RiskReason = "登录来源 IP 位于黑名单"
		}
	}

	s.store.appendLoginAuditLocked(ev)
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存登录审计日志失败", nil)
	}
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "login_audit.recorded", hook, snap)
	cp := ev
	return &cp, nil
}

// ListLoginLogs queries login audit entries in reverse chronological order with filtering and pagination.
func (s *Service) ListLoginLogs(filter LoginLogFilter) LoginLogPage {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize, 20, 200)
	fUser := strings.ToLower(strings.TrimSpace(filter.Username))
	fUID := strings.TrimSpace(filter.UserID)
	fIP := strings.TrimSpace(filter.IP)
	fMach := strings.ToLower(strings.TrimSpace(filter.MachineID))
	fSurface := strings.ToLower(strings.TrimSpace(filter.ClientSurface))
	if fSurface == "web" {
		fSurface = SurfaceWebsite
	}

	s.store.mu.RLock()
	matched := make([]LoginAuditEvent, 0, len(s.store.state.LoginAuditLogs))
	for i := len(s.store.state.LoginAuditLogs) - 1; i >= 0; i-- {
		ev := s.store.state.LoginAuditLogs[i]
		if fUID != "" && ev.UserID != fUID {
			continue
		}
		if fUser != "" && !strings.Contains(strings.ToLower(ev.Username), fUser) {
			continue
		}
		if fIP != "" && !strings.Contains(ev.IP, fIP) {
			continue
		}
		if fMach != "" && !strings.Contains(strings.ToLower(ev.MachineID), fMach) {
			continue
		}
		if fSurface != "" && ev.ClientSurface != fSurface {
			continue
		}
		if filter.OnlyBotSuspect && !ev.IsBotSuspect {
			continue
		}
		if filter.OnlyFailed && ev.Success {
			continue
		}
		matched = append(matched, ev)
	}
	s.store.mu.RUnlock()

	total := len(matched)
	start, end := sliceBounds(total, page, pageSize)
	items := make([]LoginAuditEvent, end-start)
	copy(items, matched[start:end])

	return LoginLogPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}
}

// ListUserRisks lists risk/ban/bot control states for accounts.
func (s *Service) ListUserRisks(filter UserRiskFilter) UserRiskPage {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize, 20, 200)
	fUID := strings.TrimSpace(filter.UserID)
	fUser := strings.ToLower(strings.TrimSpace(filter.Username))

	s.store.mu.RLock()
	list := make([]UserRiskRecord, 0, len(s.store.state.UserRiskControls))
	for _, rec := range s.store.state.UserRiskControls {
		if fUID != "" && rec.UserID != fUID {
			continue
		}
		if fUser != "" && !strings.Contains(strings.ToLower(rec.Username), fUser) {
			continue
		}
		if filter.OnlyBot && !rec.IsBot {
			continue
		}
		if filter.OnlyBanned && !rec.Banned {
			continue
		}
		list = append(list, cloneUserRisk(*rec))
	}
	s.store.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if !list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].UpdatedAt.After(list[j].UpdatedAt)
		}
		return list[i].UserID < list[j].UserID
	})

	total := len(list)
	start, end := sliceBounds(total, page, pageSize)
	items := make([]UserRiskRecord, end-start)
	copy(items, list[start:end])

	return UserRiskPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}
}

// GetUserRisk fetches a single user's risk record if present.
func (s *Service) GetUserRisk(userID string) (*UserRiskRecord, bool) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, false
	}
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	rec, ok := s.store.state.UserRiskControls[uid]
	if !ok || rec == nil {
		return nil, false
	}
	cp := cloneUserRisk(*rec)
	return &cp, true
}

// AdminOperateUser performs administrative account operations and syncs with auth.Service via OnUserAction.
func (s *Service) AdminOperateUser(req AdminUserActionRequest) (*UserRiskRecord, error) {
	return s.adminOperateUserWithCallback(req, nil)
}

func (s *Service) adminOperateUserWithCallback(req AdminUserActionRequest, routeCallback func(userID, action, reason string) error) (*UserRiskRecord, error) {
	uid := strings.TrimSpace(req.UserID)
	if uid == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少目标账号 userId", nil)
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case ActionRevokeSessions, ActionBan, ActionUnban, ActionMarkBot, ActionUnmarkBot, ActionForceHumanCheck, ActionClearHumanCheck:
	default:
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"不支持的管理员操作类型（支持 revoke_sessions/ban/unban/mark_bot/unmark_bot/force_human_check/clear_human_check）", nil)
	}

	reason := strings.TrimSpace(req.Reason)
	actor := defaultNonEmpty(req.Actor, "admin")

	cb := routeCallback
	if cb == nil {
		cb = s.getOnUserAction()
	}
	// Invoke upstream auth.Service hook BEFORE mutating local risk state to preserve atomicity.
	if cb != nil {
		if err := cb(uid, action, reason); err != nil {
			return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
				fmt.Sprintf("联动账号中心执行 %s 失败: %v", action, err), nil)
		}
	}

	now := s.now()
	s.store.mu.Lock()
	rec := s.store.getOrCreateUserRiskLocked(uid, req.Username)
	if strings.TrimSpace(req.Username) != "" {
		rec.Username = strings.TrimSpace(req.Username)
	}

	switch action {
	case ActionRevokeSessions:
		ts := now
		rec.LastSessionRevokeAt = &ts
		rec.AuditNote = defaultNonEmpty(reason, "管理员强制踢下线并吊销所有 JWT 会话")
	case ActionBan:
		ts := now
		rec.Banned = true
		rec.BanReason = defaultNonEmpty(reason, "管理员封禁账号")
		rec.BannedAt = &ts
		rec.LastSessionRevokeAt = &ts
		rec.AuditNote = rec.BanReason
	case ActionUnban:
		rec.Banned = false
		rec.BanReason = ""
		rec.BannedAt = nil
		rec.AuditNote = defaultNonEmpty(reason, "管理员解除封禁")
	case ActionMarkBot:
		ts := now
		rec.IsBot = true
		rec.BotReason = defaultNonEmpty(reason, "管理员手动标记为机器人账号")
		rec.BotFlaggedAt = &ts
		rec.BotFlaggedBy = actor
		rec.AuditNote = rec.BotReason
	case ActionUnmarkBot:
		rec.IsBot = false
		rec.BotReason = ""
		rec.BotFlaggedAt = nil
		rec.BotFlaggedBy = ""
		rec.AuditNote = defaultNonEmpty(reason, "管理员解除机器人标记")
	case ActionForceHumanCheck:
		rec.ForceHumanCheck = true
		rec.AuditNote = defaultNonEmpty(reason, "管理员要求下次登录/下载强制完成人机校验")
	case ActionClearHumanCheck:
		rec.ForceHumanCheck = false
		rec.AuditNote = defaultNonEmpty(reason, "管理员取消强制人机校验要求")
	}

	rec.UpdatedBy = actor
	rec.UpdatedAt = now

	s.store.appendAdminActionLocked(AdminUserActionLog{
		ID:        "act_" + randomHex(8),
		UserID:    rec.UserID,
		Username:  rec.Username,
		Action:    action,
		Reason:    rec.AuditNote,
		Actor:     actor,
		CreatedAt: now,
	})

	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存账号风控操作失败", nil)
	}
	cp := cloneUserRisk(*rec)
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "user_risk."+action, hook, snap)
	return &cp, nil
}

// ClearUserForceHumanCheck clears a user's one-time ForceHumanCheck flag after a verified pass.
func (s *Service) ClearUserForceHumanCheck(userID string) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return
	}
	s.store.mu.Lock()
	if rec, ok := s.store.state.UserRiskControls[uid]; ok && rec != nil && rec.ForceHumanCheck {
		rec.ForceHumanCheck = false
		rec.UpdatedAt = s.now()
		_ = s.store.saveLocked()
	}
	s.store.mu.Unlock()
}

// IsUserBlockedOrBot performs pre-flight risk checking for register/login/download gates.
func (s *Service) IsUserBlockedOrBot(userID, clientIP string) UserBlockCheckResult {
	uid := strings.TrimSpace(userID)
	ip := normalizeIP(clientIP)

	s.store.mu.RLock()
	cfg := s.store.state.AntiBotConfig
	var ur *UserRiskRecord
	if uid != "" {
		ur = s.store.state.UserRiskControls[uid]
	}
	botIP := s.store.state.AutoFlaggedBotIPs[ip]
	s.store.mu.RUnlock()

	res := UserBlockCheckResult{}
	if ur != nil {
		res.ForceHumanCheck = ur.ForceHumanCheck
		if ur.Banned {
			res.Blocked = true
			res.IsBanned = true
			res.Reason = defaultNonEmpty(ur.BanReason, "该账号已被管理员封禁")
			return res
		}
		if ur.IsBot {
			res.IsBot = true
			if cfg.BlockFlaggedBots {
				res.Blocked = true
				res.Reason = defaultNonEmpty(ur.BotReason, "该账号已被标记为机器人账号并拦截")
				return res
			}
			res.Reason = defaultNonEmpty(ur.BotReason, "账号存在机器人风险标记")
		}
	}

	if ipInList(ip, cfg.IPWhitelist) {
		return res
	}
	if ipInList(ip, cfg.IPBlacklist) {
		res.Blocked = true
		res.IPBlacklisted = true
		res.IsBot = true
		res.Reason = "来源 IP 位于系统风控黑名单中"
		return res
	}
	if botIP != nil {
		res.IsBot = true
		if cfg.BlockFlaggedBots {
			res.Blocked = true
			res.Reason = defaultNonEmpty(botIP.Reason, "当前 IP 因频繁异常触发防机器人自动拦截")
		} else if res.Reason == "" {
			res.Reason = botIP.Reason
		}
	}
	return res
}

// =============================================================================
// Module 2: Payment Destinations ("Where Funds Settle") & Payout Ledger
// =============================================================================

func isValidPaymentChannel(ch string) bool {
	switch ch {
	case ChannelAlipay, ChannelWeChatNative:
		return true
	default:
		return false
	}
}

// ListPaymentDestinations returns all configured payout destinations with secrets strictly masked as "******".
func (s *Service) ListPaymentDestinations(channel string) []PaymentDestination {
	chFilter := strings.ToLower(strings.TrimSpace(channel))

	s.store.mu.RLock()
	out := make([]PaymentDestination, 0, len(s.store.state.PaymentDestinations))
	for _, d := range s.store.state.PaymentDestinations {
		if chFilter != "" && d.Channel != chFilter {
			continue
		}
		out = append(out, toMaskedPaymentDestination(d))
	}
	s.store.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Channel != out[j].Channel {
			return out[i].Channel < out[j].Channel
		}
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// UpsertPaymentDestination creates or updates a payment receiving account.
// Setting isDefault=true atomically clears isDefault on all other destinations of the same channel.
// SecretConfig values are AES-256-GCM encrypted at rest and never echoed in plaintext.
func (s *Service) UpsertPaymentDestination(in PaymentDestination) (*PaymentDestination, error) {
	ch := strings.ToLower(strings.TrimSpace(in.Channel))
	if !isValidPaymentChannel(ch) {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"不支持的支付渠道（仅支持 微信支付和支付宝）", nil)
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "收款位置名称 label 不能为空", nil)
	}
	env := strings.ToLower(strings.TrimSpace(in.Environment))
	if env == "" {
		env = EnvProduction
	}
	if env != EnvSandbox && env != EnvProduction {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "支付环境 environment 仅支持 sandbox 或 production", nil)
	}
	notifyURL, err := ValidateDownloadURL(in.NotifyURL, false)
	if err != nil {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL, "支付异步回调 notifyUrl 必须为合法 http:// 或 https:// 地址", nil)
	}

	now := s.now()
	s.store.mu.Lock()
	id := strings.TrimSpace(in.ID)
	var existing *PersistedPaymentDestination
	if id != "" {
		existing = s.store.state.PaymentDestinations[id]
	} else {
		id = "pdest_" + randomHex(8)
	}

	aad := paymentDestAADPrefix + id
	mergedSecrets := make(map[string]string)
	if existing != nil && strings.TrimSpace(existing.SecretConfigCipher) != "" {
		if prev, decErr := decryptSecretMap(s.store.masterKey, aad, existing.SecretConfigCipher); decErr == nil {
			for k, v := range prev {
				mergedSecrets[k] = v
			}
		}
	}
	for k, v := range in.SecretConfig {
		ck := strings.TrimSpace(k)
		cv := strings.TrimSpace(v)
		if ck == "" {
			continue
		}
		if cv == "" || cv == SecretMask {
			// Keep existing encrypted value for masked or empty keys
			continue
		}
		mergedSecrets[ck] = cv
	}

	cipherStr, secretKeys, encErr := encryptSecretMap(s.store.masterKey, aad, mergedSecrets)
	if encErr != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "加密收款账户密钥配置失败", nil)
	}

	// Enforce per-channel default mutual exclusivity!
	if in.IsDefault {
		for _, other := range s.store.state.PaymentDestinations {
			if other.Channel == ch && other.ID != id && other.IsDefault {
				other.IsDefault = false
				other.UpdatedAt = now
			}
		}
	}

	createdAt := now
	if existing != nil {
		createdAt = existing.CreatedAt
	}

	rec := &PersistedPaymentDestination{
		ID:                 id,
		Channel:            ch,
		Label:              label,
		BeneficiaryName:    strings.TrimSpace(in.BeneficiaryName),
		AccountMasked:      strings.TrimSpace(in.AccountMasked),
		SettlementTarget:   strings.TrimSpace(in.SettlementTarget),
		MerchantID:         strings.TrimSpace(in.MerchantID),
		NotifyURL:          notifyURL,
		Environment:        env,
		IsDefault:          in.IsDefault,
		Enabled:            in.Enabled,
		SecretConfigCipher: cipherStr,
		SecretKeys:         secretKeys,
		CreatedAt:          createdAt,
		UpdatedAt:          now,
	}
	s.store.state.PaymentDestinations[id] = rec
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存支付收款位置失败", nil)
	}
	masked := toMaskedPaymentDestination(rec)
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "payment_destination.upserted", hook, snap)
	return &masked, nil
}

// DeletePaymentDestination removes a payment destination by ID while preserving historical payout snapshots.
func (s *Service) DeletePaymentDestination(id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少收款位置 id", nil)
	}
	s.store.mu.Lock()
	if _, exists := s.store.state.PaymentDestinations[cleanID]; !exists {
		s.store.mu.Unlock()
		return newSiteError(http.StatusNotFound, ErrCodeNotFound, "指定的支付收款位置不存在", nil)
	}
	delete(s.store.state.PaymentDestinations, cleanID)
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return newSiteError(http.StatusInternalServerError, ErrCodeInternal, "删除支付收款位置失败", nil)
	}
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "payment_destination.deleted", hook, snap)
	return nil
}

// ResolveDestinationForChannel resolves the active receiving account snapshot for order creation.
// Prefers an enabled default destination for the channel, falling back to the earliest enabled destination.
func (s *Service) ResolveDestinationForChannel(channel string) (*PaymentDestination, bool) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		return nil, false
	}
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()

	var fallback *PersistedPaymentDestination
	for _, d := range s.store.state.PaymentDestinations {
		if d.Channel != ch || !d.Enabled {
			continue
		}
		if d.IsDefault {
			masked := toMaskedPaymentDestination(d)
			return &masked, true
		}
		if fallback == nil || d.CreatedAt.Before(fallback.CreatedAt) {
			fallback = d
		}
	}
	if fallback != nil {
		masked := toMaskedPaymentDestination(fallback)
		return &masked, true
	}
	return nil, false
}

// DecryptPaymentDestinationSecrets is for server-internal signing use ONLY (never exposed over HTTP).
func (s *Service) DecryptPaymentDestinationSecrets(id string) (map[string]string, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少收款位置 id", nil)
	}
	s.store.mu.RLock()
	d, exists := s.store.state.PaymentDestinations[cleanID]
	var cipherStr string
	if exists && d != nil {
		cipherStr = d.SecretConfigCipher
	}
	s.store.mu.RUnlock()

	if !exists || d == nil {
		return nil, newSiteError(http.StatusNotFound, ErrCodeNotFound, "指定的支付收款位置不存在", nil)
	}
	return decryptSecretMap(s.store.masterKey, paymentDestAADPrefix+cleanID, cipherStr)
}

// RecordOrderPayoutRouting records or updates an order's payout routing snapshot.
// The destination snapshot locked when the order is first created is immutable even if defaults change later.
func (s *Service) RecordOrderPayoutRouting(rec OrderPayoutRecord) (*OrderPayoutRecord, error) {
	orderNo := strings.TrimSpace(rec.OrderNo)
	if orderNo == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "订单号 orderNo 不能为空", nil)
	}
	channel := strings.ToLower(strings.TrimSpace(rec.Channel))
	if channel == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "支付渠道 channel 不能为空", nil)
	}
	if rec.AmountCents < 0 {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "订单金额 amountCents 不能为负数", nil)
	}
	status := strings.ToLower(strings.TrimSpace(rec.Status))
	if status == "" {
		status = PayoutStatusPending
	}
	switch status {
	case PayoutStatusPending, PayoutStatusPaid, PayoutStatusRefunded:
	default:
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "订单状态 status 仅支持 pending/paid/refunded", nil)
	}

	surface := normalizeClientSurface(rec.ClientSurface)
	if surface != SurfaceDesktopApp {
		surface = SurfaceWebsite
	}
	now := s.now()

	s.store.mu.Lock()
	existing := s.store.state.OrderPayoutRoutings[orderNo]
	if existing != nil {
		// Preserve immutable locked destination snapshot; update status & payment metadata cleanly!
		existing.Status = status
		if rec.AmountCents > 0 {
			existing.AmountCents = rec.AmountCents
		}
		if strings.TrimSpace(rec.Username) != "" {
			existing.Username = strings.TrimSpace(rec.Username)
		}
		if strings.TrimSpace(rec.MachineID) != "" {
			existing.MachineID = strings.TrimSpace(rec.MachineID)
		}
		if status == PayoutStatusPaid {
			if rec.PaidAt != nil {
				ts := *rec.PaidAt
				existing.PaidAt = &ts
			} else if existing.PaidAt == nil {
				ts := now
				existing.PaidAt = &ts
			}
		}
		existing.UpdatedAt = now
		if err := s.store.saveLocked(); err != nil {
			s.store.mu.Unlock()
			return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "更新订单收款路由快照失败", nil)
		}
		cp := cloneOrderPayout(*existing)
		hook, snap := s.store.prepareHookLocked()
		s.store.mu.Unlock()
		s.store.runSyncHook(context.Background(), "order_payout.updated", hook, snap)
		return &cp, nil
	}

	// Auto-resolve destination snapshot if not explicitly supplied
	destID := strings.TrimSpace(rec.DestinationID)
	destLabel := strings.TrimSpace(rec.DestinationLabel)
	settlement := strings.TrimSpace(rec.SettlementTarget)
	beneficiary := strings.TrimSpace(rec.BeneficiaryName)

	if destID != "" {
		if d := s.store.state.PaymentDestinations[destID]; d != nil {
			if destLabel == "" {
				destLabel = d.Label
			}
			if settlement == "" {
				settlement = d.SettlementTarget
			}
			if beneficiary == "" {
				beneficiary = d.BeneficiaryName
			}
		}
	} else {
		// Pick enabled default, else earliest enabled destination for this channel
		var chosen *PersistedPaymentDestination
		for _, d := range s.store.state.PaymentDestinations {
			if d.Channel != channel || !d.Enabled {
				continue
			}
			if d.IsDefault {
				chosen = d
				break
			}
			if chosen == nil || d.CreatedAt.Before(chosen.CreatedAt) {
				chosen = d
			}
		}
		if chosen != nil {
			destID = chosen.ID
			destLabel = chosen.Label
			settlement = chosen.SettlementTarget
			beneficiary = chosen.BeneficiaryName
		} else {
			destID = "unassigned_" + channel
			destLabel = defaultNonEmpty(destLabel, "未配置默认收款账户("+channel+")")
			settlement = defaultNonEmpty(settlement, "待绑定收款结算位置")
		}
	}

	createdAt := rec.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	var paidAt *time.Time
	if rec.PaidAt != nil {
		ts := *rec.PaidAt
		paidAt = &ts
	} else if status == PayoutStatusPaid {
		ts := createdAt
		paidAt = &ts
	}

	entry := &OrderPayoutRecord{
		ID:               defaultNonEmpty(rec.ID, "por_"+randomHex(8)),
		OrderNo:          orderNo,
		UserID:           strings.TrimSpace(rec.UserID),
		Username:         strings.TrimSpace(rec.Username),
		MachineID:        strings.TrimSpace(rec.MachineID),
		Channel:          channel,
		ClientSurface:    surface,
		AmountCents:      rec.AmountCents,
		Status:           status,
		DestinationID:    destID,
		DestinationLabel: destLabel,
		SettlementTarget: settlement,
		BeneficiaryName:  beneficiary,
		PaidAt:           paidAt,
		CreatedAt:        createdAt,
		UpdatedAt:        now,
	}
	s.store.state.OrderPayoutRoutings[orderNo] = entry
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存订单收款路由快照失败", nil)
	}
	cp := cloneOrderPayout(*entry)
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "order_payout.recorded", hook, snap)
	return &cp, nil
}

// BuildPayoutLedger aggregates real-time revenue and surface mix grouped by each payment destination.
func (s *Service) BuildPayoutLedger(filter PayoutLedgerFilter) PayoutLedgerReport {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize, 20, 200)
	fDest := strings.TrimSpace(filter.DestinationID)
	fChan := strings.ToLower(strings.TrimSpace(filter.Channel))
	fStatus := strings.ToLower(strings.TrimSpace(filter.Status))
	fSurface := strings.ToLower(strings.TrimSpace(filter.ClientSurface))
	if fSurface == "web" {
		fSurface = SurfaceWebsite
	}
	fUID := strings.TrimSpace(filter.UserID)
	fOrderNo := strings.ToLower(strings.TrimSpace(filter.OrderNo))

	now := s.now()
	ty, tm, td := now.Date()
	loc := now.Location()

	s.store.mu.RLock()
	destSummaries := make(map[string]*DestinationPayoutSummary)

	// Pre-seed configured destinations matching channel/destinationId filter so 0-order accounts are visible.
	for _, d := range s.store.state.PaymentDestinations {
		if fDest != "" && d.ID != fDest {
			continue
		}
		if fChan != "" && d.Channel != fChan {
			continue
		}
		destSummaries[d.ID] = &DestinationPayoutSummary{
			DestinationID:    d.ID,
			Channel:          d.Channel,
			DestinationLabel: d.Label,
			SettlementTarget: d.SettlementTarget,
			BeneficiaryName:  d.BeneficiaryName,
			AccountMasked:    d.AccountMasked,
		}
	}

	filteredOrders := make([]OrderPayoutRecord, 0, len(s.store.state.OrderPayoutRoutings))
	report := PayoutLedgerReport{
		GeneratedAt: now,
		Page:        page,
		PageSize:    pageSize,
	}

	for _, o := range s.store.state.OrderPayoutRoutings {
		if fDest != "" && o.DestinationID != fDest {
			continue
		}
		if fChan != "" && o.Channel != fChan {
			continue
		}
		if fStatus != "" && o.Status != fStatus {
			continue
		}
		if fSurface != "" && o.ClientSurface != fSurface {
			continue
		}
		if fUID != "" && o.UserID != fUID {
			continue
		}
		if fOrderNo != "" && !strings.Contains(strings.ToLower(o.OrderNo), fOrderNo) {
			continue
		}

		cp := cloneOrderPayout(*o)
		filteredOrders = append(filteredOrders, cp)

		sum, ok := destSummaries[o.DestinationID]
		if !ok {
			acctMask := ""
			if cfgDest := s.store.state.PaymentDestinations[o.DestinationID]; cfgDest != nil {
				acctMask = cfgDest.AccountMasked
			}
			sum = &DestinationPayoutSummary{
				DestinationID:    o.DestinationID,
				Channel:          o.Channel,
				DestinationLabel: o.DestinationLabel,
				SettlementTarget: o.SettlementTarget,
				BeneficiaryName:  o.BeneficiaryName,
				AccountMasked:    acctMask,
			}
			destSummaries[o.DestinationID] = sum
		}

		sum.TotalOrders++
		report.TotalOrders++

		isWeb := o.ClientSurface == SurfaceWebsite
		if isWeb {
			sum.WebsiteOrders++
			report.WebsiteOrders++
		} else {
			sum.DesktopOrders++
			report.DesktopOrders++
		}

		switch o.Status {
		case PayoutStatusPaid:
			sum.PaidOrders++
			sum.TotalPaidCents += o.AmountCents
			report.TotalPaidOrders++
			report.TotalPaidCents += o.AmountCents
			if isWeb {
				sum.WebsitePaidCents += o.AmountCents
			} else {
				sum.DesktopPaidCents += o.AmountCents
			}

			paidTS := o.CreatedAt
			if o.PaidAt != nil {
				paidTS = *o.PaidAt
			}
			py, pm, pd := paidTS.In(loc).Date()
			if py == ty && pm == tm && pd == td {
				sum.TodayPaidCents += o.AmountCents
				report.TodayPaidCents += o.AmountCents
			}
		case PayoutStatusRefunded:
			sum.RefundedOrders++
		}
	}
	s.store.mu.RUnlock()

	byDest := make([]DestinationPayoutSummary, 0, len(destSummaries))
	for _, sum := range destSummaries {
		sum.TotalPaidYuan = centsToYuan(sum.TotalPaidCents)
		sum.TodayPaidYuan = centsToYuan(sum.TodayPaidCents)
		if sum.WebsiteOrders+sum.DesktopOrders > 0 {
			denom := float64(sum.WebsiteOrders + sum.DesktopOrders)
			sum.WebsiteRatio = round4(float64(sum.WebsiteOrders) / denom)
			sum.DesktopRatio = round4(float64(sum.DesktopOrders) / denom)
		}
		if sum.TotalPaidCents > 0 {
			denom := float64(sum.TotalPaidCents)
			sum.WebsiteAmountRatio = round4(float64(sum.WebsitePaidCents) / denom)
			sum.DesktopAmountRatio = round4(float64(sum.DesktopPaidCents) / denom)
		}
		byDest = append(byDest, *sum)
	}
	sort.Slice(byDest, func(i, j int) bool {
		if byDest[i].TotalPaidCents != byDest[j].TotalPaidCents {
			return byDest[i].TotalPaidCents > byDest[j].TotalPaidCents
		}
		return byDest[i].DestinationID < byDest[j].DestinationID
	})

	sort.Slice(filteredOrders, func(i, j int) bool {
		if !filteredOrders[i].CreatedAt.Equal(filteredOrders[j].CreatedAt) {
			return filteredOrders[i].CreatedAt.After(filteredOrders[j].CreatedAt)
		}
		return filteredOrders[i].OrderNo > filteredOrders[j].OrderNo
	})

	totalItems := len(filteredOrders)
	start, end := sliceBounds(totalItems, page, pageSize)
	pageItems := make([]OrderPayoutRecord, end-start)
	copy(pageItems, filteredOrders[start:end])

	report.TotalPaidYuan = centsToYuan(report.TotalPaidCents)
	report.TodayPaidYuan = centsToYuan(report.TodayPaidCents)
	if report.WebsiteOrders+report.DesktopOrders > 0 {
		denom := float64(report.WebsiteOrders + report.DesktopOrders)
		report.WebsiteRatio = round4(float64(report.WebsiteOrders) / denom)
		report.DesktopRatio = round4(float64(report.DesktopOrders) / denom)
	}
	report.ByDestination = byDest
	report.Items = pageItems
	report.TotalItems = totalItems
	return report
}

// =============================================================================
// Module 3: Anti-Bot Config, Events & Challenge Delegation
// =============================================================================

// GetAntiBotConfig returns the current anti-bot settings with ProviderSecret strictly masked as "******".
func (s *Service) GetAntiBotConfig() AntiBotConfig {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	return toMaskedAntiBotConfig(s.store.state.AntiBotConfig)
}

// UpdateAntiBotConfig updates anti-bot settings and AES-256-GCM encrypts ProviderSecret at rest.
func (s *Service) UpdateAntiBotConfig(in AntiBotConfigUpdate, actor string) (AntiBotConfig, error) {
	now := s.now()
	s.store.mu.Lock()
	cfg := clonePersistedAntiBotConfig(s.store.state.AntiBotConfig)

	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	if in.Provider != nil {
		prov := strings.ToLower(strings.TrimSpace(*in.Provider))
		if !isValidAntiBotProvider(prov) {
			s.store.mu.Unlock()
			return AntiBotConfig{}, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
				"不支持的防机器人校验服务商（支持 builtin_challenge/cloudflare_turnstile/recaptcha_v3/aws_waf_captcha）", nil)
		}
		cfg.Provider = prov
	}
	if in.SiteKey != nil {
		cfg.SiteKey = strings.TrimSpace(*in.SiteKey)
	}
	if in.ClearProviderSecret {
		cfg.ProviderSecretCipher = ""
	} else if in.ProviderSecret != nil {
		rawSec := strings.TrimSpace(*in.ProviderSecret)
		if rawSec != "" && rawSec != SecretMask {
			cipherStr, err := EncryptAESGCM(s.store.masterKey, []byte(rawSec), []byte(antiBotSecretAAD))
			if err != nil {
				s.store.mu.Unlock()
				return AntiBotConfig{}, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "加密防机器人密钥失败", nil)
			}
			cfg.ProviderSecretCipher = cipherStr
		}
	}
	if in.RequireOnRegister != nil {
		cfg.RequireOnRegister = *in.RequireOnRegister
	}
	if in.RequireOnLogin != nil {
		cfg.RequireOnLogin = *in.RequireOnLogin
	}
	if in.RequireOnSms != nil {
		cfg.RequireOnSms = *in.RequireOnSms
	}
	if in.RequireOnWechatBind != nil {
		cfg.RequireOnWechatBind = *in.RequireOnWechatBind
	}
	if in.RequireOnDownload != nil {
		cfg.RequireOnDownload = *in.RequireOnDownload
	}
	if in.AutoFlagBotThreshold != nil {
		if *in.AutoFlagBotThreshold < 1 || *in.AutoFlagBotThreshold > 1000 {
			s.store.mu.Unlock()
			return AntiBotConfig{}, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "自动标记机器人阈值需在 1~1000 之间", nil)
		}
		cfg.AutoFlagBotThreshold = *in.AutoFlagBotThreshold
	}
	if in.BlockFlaggedBots != nil {
		cfg.BlockFlaggedBots = *in.BlockFlaggedBots
	}
	if in.IPWhitelist != nil {
		cfg.IPWhitelist = sanitizeIPList(*in.IPWhitelist)
	}
	if in.IPBlacklist != nil {
		cfg.IPBlacklist = sanitizeIPList(*in.IPBlacklist)
	}
	cfg.UpdatedBy = defaultNonEmpty(actor, "admin")
	cfg.UpdatedAt = now

	s.store.state.AntiBotConfig = cfg
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return AntiBotConfig{}, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存防机器人配置失败", nil)
	}
	masked := toMaskedAntiBotConfig(cfg)
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "antibot_config.updated", hook, snap)
	return masked, nil
}

// IssueChallenge delegates to antiBotEngine.IssueChallenge.
func (s *Service) IssueChallenge(scene, clientIP string) (*AntiBotChallengeResponse, error) {
	return s.antibot.IssueChallenge(scene, clientIP)
}

// VerifyChallenge delegates to antiBotEngine.VerifyChallenge.
func (s *Service) VerifyChallenge(ctx context.Context, req VerifyChallengeRequest, clientIP string) (*VerifyChallengeResponse, error) {
	return s.antibot.VerifyChallenge(ctx, req, clientIP)
}

// ConsumeHumanPassToken verifies and burns a one-time scene+IP-bound humanPassToken.
func (s *Service) ConsumeHumanPassToken(token, scene, clientIP string) error {
	return s.antibot.ConsumeHumanPassToken(token, scene, clientIP)
}

// ShouldRequireHumanCheck checks whether a scene/user/IP currently requires human verification.
func (s *Service) ShouldRequireHumanCheck(scene, userID, clientIP string) bool {
	scene = strings.ToLower(strings.TrimSpace(scene))
	ip := normalizeIP(clientIP)
	uid := strings.TrimSpace(userID)

	s.store.mu.RLock()
	cfg := s.store.state.AntiBotConfig
	var forceCheck bool
	if uid != "" {
		if ur := s.store.state.UserRiskControls[uid]; ur != nil {
			forceCheck = ur.ForceHumanCheck
		}
	}
	s.store.mu.RUnlock()

	if forceCheck {
		return true
	}
	if !cfg.Enabled {
		return false
	}
	if ipInList(ip, cfg.IPWhitelist) {
		return false
	}
	switch scene {
	case SceneRegister:
		return cfg.RequireOnRegister
	case SceneLogin:
		return cfg.RequireOnLogin
	case SceneSMS:
		return cfg.RequireOnSms
	case SceneWeChatBind:
		return cfg.RequireOnWechatBind
	case SceneDownload:
		return cfg.RequireOnDownload
	default:
		return false
	}
}

// ListAntiBotEvents queries anti-bot verification and interception logs in reverse chronological order.
func (s *Service) ListAntiBotEvents(filter AntiBotEventFilter) AntiBotEventPage {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize, 20, 200)
	fScene := strings.ToLower(strings.TrimSpace(filter.Scene))
	fIP := strings.TrimSpace(filter.IP)
	fUID := strings.TrimSpace(filter.UserID)
	fAction := strings.ToLower(strings.TrimSpace(filter.Action))

	s.store.mu.RLock()
	matched := make([]AntiBotEvent, 0, len(s.store.state.AntiBotEvents))
	for i := len(s.store.state.AntiBotEvents) - 1; i >= 0; i-- {
		ev := s.store.state.AntiBotEvents[i]
		if fScene != "" && ev.Scene != fScene {
			continue
		}
		if fIP != "" && !strings.Contains(ev.IP, fIP) {
			continue
		}
		if fUID != "" && ev.UserID != fUID {
			continue
		}
		if fAction != "" && ev.Action != fAction {
			continue
		}
		if filter.OnlySuspect && !ev.BotSuspect {
			continue
		}
		matched = append(matched, ev)
	}
	s.store.mu.RUnlock()

	total := len(matched)
	start, end := sliceBounds(total, page, pageSize)
	items := make([]AntiBotEvent, end-start)
	copy(items, matched[start:end])

	return AntiBotEventPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}
}

// =============================================================================
// Module 4: Unified Software Releases & Download Center
// =============================================================================

// ValidateDownloadURL strictly permits only http:// or https:// URLs with a non-empty host,
// rejecting javascript:, data:, file:, vbscript:, and control characters to eliminate XSS/SSRF hazards.
func ValidateDownloadURL(raw string, required bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if required {
			return "", newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL, "下载链接不能为空，且必须以 http:// 或 https:// 开头", nil)
		}
		return "", nil
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL, "下载链接包含非法控制字符", nil)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL, "下载链接 URL 格式无效", nil)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL,
			fmt.Sprintf("禁止不安全的链接协议 %q，仅允许 http:// 或 https://", u.Scheme), nil)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", newSiteError(http.StatusBadRequest, ErrCodeUnsafeURL, "下载链接缺少有效主机域名", nil)
	}
	return u.String(), nil
}

// ValidateReleaseFileName blocks path traversal and Content-Disposition header injection.
func ValidateReleaseFileName(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" || clean == "." || clean == ".." {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "安装包文件名 fileName 不能为空", nil)
	}
	if strings.Contains(clean, "..") || strings.ContainsAny(clean, `/\:"*?<>|`+"\r\n\x00") {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "安装包文件名包含非法路径或特殊字符", nil)
	}
	return clean, nil
}

// ValidateReleaseVersion rejects empty versions, path traversal tokens ("/", "\", ".."),
// filesystem reserved characters, and ASCII control characters.
func ValidateReleaseVersion(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || v == "." || v == ".." {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "版本号 version 不能为空或非法路径段", nil)
	}
	if len(v) > 64 {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "版本号长度不能超过 64 个字符", nil)
	}
	if strings.Contains(v, "..") || strings.ContainsAny(v, `/\:"*?<>|`) {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "版本号包含非法路径符号（严禁包含 /、\\、.. 等字符）", nil)
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "版本号包含非法控制字符", nil)
		}
	}
	return v, nil
}

// ListSoftwareReleases lists all releases sorted by active status and publish time descending.
func (s *Service) ListSoftwareReleases(channel string) []SoftwareRelease {
	chFilter := strings.ToLower(strings.TrimSpace(channel))
	s.store.mu.RLock()
	out := make([]SoftwareRelease, 0, len(s.store.state.SoftwareReleases))
	for _, r := range s.store.state.SoftwareReleases {
		if chFilter != "" && r.Channel != chFilter {
			continue
		}
		out = append(out, *r)
	}
	s.store.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsActive != out[j].IsActive {
			return out[i].IsActive
		}
		return out[i].PublishedAt.After(out[j].PublishedAt)
	})
	return out
}

// UpsertSoftwareRelease creates or updates a software release entry with strict URL & filename validation.
func (s *Service) UpsertSoftwareRelease(in SoftwareRelease) (*SoftwareRelease, error) {
	version, err := ValidateReleaseVersion(in.Version)
	if err != nil {
		return nil, err
	}
	ch := strings.ToLower(strings.TrimSpace(in.Channel))
	if ch == "" {
		ch = ReleaseChannelStable
	}
	if ch != ReleaseChannelStable && ch != ReleaseChannelBeta {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "发布通道 channel 仅支持 stable 或 beta", nil)
	}
	fileName, err := ValidateReleaseFileName(defaultNonEmpty(in.FileName, fmt.Sprintf("HuahuaToolbox-Setup-%s-x64.exe", version)))
	if err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(in.DownloadMode))
	if mode == "" {
		mode = DownloadModeLocalFile
	}
	if mode != DownloadModeLocalFile && mode != DownloadModeCDNRedirect {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "下载模式 downloadMode 仅支持 local_file 或 cdn_redirect", nil)
	}
	primaryURL, err := ValidateDownloadURL(in.PrimaryDownloadURL, mode == DownloadModeCDNRedirect)
	if err != nil {
		return nil, err
	}
	fallbackURL, err := ValidateDownloadURL(in.FallbackDownloadURL, false)
	if err != nil {
		return nil, err
	}

	managedFileName := strings.TrimSpace(in.ManagedFileName)
	if managedFileName != "" {
		safeManaged, mErr := ValidateReleaseFileName(managedFileName)
		if mErr != nil {
			return nil, mErr
		}
		managedFileName = safeManaged
	}

	now := s.now()
	s.store.mu.Lock()
	id := strings.TrimSpace(in.ID)
	var existing *SoftwareRelease
	if id != "" {
		existing = s.store.state.SoftwareReleases[id]
	} else {
		// Match existing by version+channel if ID omitted
		for _, r := range s.store.state.SoftwareReleases {
			if r.Version == version && r.Channel == ch {
				existing = r
				id = r.ID
				break
			}
		}
		if id == "" {
			id = "rel_" + randomHex(8)
		}
	}

	if existing != nil && existing.ManagedFileName != "" && managedFileName != "" && existing.Version == version && existing.SHA256 != "" && !strings.EqualFold(existing.SHA256, in.SHA256) {
		s.store.mu.Unlock()
		return nil, mismatch("同一版本已有不同内容的安装包，请使用新版本号")
	}
	if existing != nil && existing.ManagedFileName != "" && managedFileName == "" && mode == DownloadModeLocalFile {
		if version != existing.Version || in.SizeBytes != 0 && in.SizeBytes != existing.SizeBytes || in.SHA256 != "" && !strings.EqualFold(in.SHA256, existing.SHA256) {
			s.store.mu.Unlock()
			return nil, mismatch("托管安装包不可改标版本或摘要")
		}
		in.SizeBytes, in.SHA256 = existing.SizeBytes, existing.SHA256
	}
	var previous *SoftwareRelease
	if in.IsActive {
		if err := checkBinding(version, fileName); err != nil {
			s.store.mu.Unlock()
			return nil, err
		}
		if mode == DownloadModeCDNRedirect {
			u, _ := url.Parse(primaryURL)
			if err := checkBinding(version, u.Path); err != nil {
				s.store.mu.Unlock()
				return nil, err
			}
		}
		for _, other := range s.store.state.SoftwareReleases {
			if other.Channel == ch && other.ID != id && other.IsActive {
				old := *other
				previous = &old
				other.IsActive = false
				other.UpdatedAt = now
			}
		}
	}

	publishedAt := in.PublishedAt
	downloadCount := in.DownloadCount
	if existing != nil {
		if publishedAt.IsZero() {
			publishedAt = existing.PublishedAt
		}
		if downloadCount < existing.DownloadCount {
			downloadCount = existing.DownloadCount
		}
		if managedFileName == "" && mode == DownloadModeLocalFile {
			managedFileName = existing.ManagedFileName
		}
	}
	if publishedAt.IsZero() {
		publishedAt = now
	}

	rec := &SoftwareRelease{
		ID:                     id,
		Version:                version,
		Channel:                ch,
		FileName:               fileName,
		ManagedFileName:        managedFileName,
		SHA256:                 strings.ToLower(strings.TrimSpace(in.SHA256)),
		SizeBytes:              in.SizeBytes,
		ReleaseNotes:           strings.TrimSpace(in.ReleaseNotes),
		DownloadMode:           mode,
		PrimaryDownloadURL:     primaryURL,
		FallbackDownloadURL:    fallbackURL,
		Mandatory:              in.Mandatory,
		RequireLoginToDownload: in.RequireLoginToDownload,
		IsActive:               in.IsActive,
		PublishedAt:            publishedAt,
		UpdatedAt:              now,
		DownloadCount:          downloadCount,
	}
	s.store.state.SoftwareReleases[id] = rec
	if err := s.store.saveLocked(); err != nil {
		if previous != nil {
			s.store.state.SoftwareReleases[previous.ID] = previous
		}
		if existing != nil {
			s.store.state.SoftwareReleases[id] = existing
		} else {
			delete(s.store.state.SoftwareReleases, id)
		}
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存软件发布版本失败", nil)
	}
	cp := *rec
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "software_release.upserted", hook, snap)
	return &cp, nil
}

// GetLatestSoftwareRelease resolves the active release for the requested channel.
func (s *Service) GetLatestSoftwareRelease(channel string) (*SoftwareRelease, bool) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = ReleaseChannelStable
	}
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()

	for _, r := range s.store.state.SoftwareReleases {
		if r.Channel == ch && r.IsActive {
			cp := *r
			return &cp, true
		}
	}
	return nil, false
}

// EnsureMinimumRelease ensures the active stable software release is at least minVersion.
// Only an explicit desktop manifest may advance this pointer.
func (s *Service) EnsureMinimumRelease(minVersion, localInstallerPath, cdnDownloadURL, sha256Hex string, sizeBytes int64, notes string) {
	ver := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(minVersion, "v"), "V"))
	if ver == "" {
		return
	}

	managedName := ""
	safeVer := sanitizeVersionForFileName(ver)
	if safeVer != "" {
		candManaged := filepath.Join(s.ManagedReleasesDir(), fmt.Sprintf("%s-HuahuaToolbox-Setup-x64.exe", safeVer))
		if info, err := os.Stat(candManaged); err == nil && !info.IsDir() && info.Size() > 0 {
			managedName = filepath.Base(candManaged)
			if sizeBytes <= 0 {
				sizeBytes = info.Size()
			}
			if strings.TrimSpace(sha256Hex) == "" {
				if f, err := os.Open(candManaged); err == nil {
					h := sha256.New()
					if _, err := io.Copy(h, f); err == nil {
						sha256Hex = hex.EncodeToString(h.Sum(nil))
					}
					_ = f.Close()
				}
			}
		}
	}

	cur, found := s.GetLatestSoftwareRelease(ReleaseChannelStable)
	if found && cur != nil && CompareSemver(cur.Version, ver) >= 0 {
		if CompareSemver(cur.Version, ver) == 0 {
			changed := false
			if managedName != "" && (cur.ManagedFileName != managedName || cur.DownloadMode != DownloadModeLocalFile) {
				cur.ManagedFileName = managedName
				cur.DownloadMode = DownloadModeLocalFile
				changed = true
			}
			if cur.SHA256 == "" && strings.TrimSpace(sha256Hex) != "" {
				cur.SHA256 = strings.ToLower(strings.TrimSpace(sha256Hex))
				changed = true
			}
			if sizeBytes > 0 && cur.SizeBytes <= 0 {
				cur.SizeBytes = sizeBytes
				changed = true
			}
			if changed {
				_, _ = s.UpsertSoftwareRelease(*cur)
			}
		}
		return
	}

	mode := DownloadModeLocalFile
	primaryURL := ""
	hasLocal := managedName != ""
	if !hasLocal && strings.TrimSpace(localInstallerPath) != "" {
		if info, err := os.Stat(localInstallerPath); err == nil && !info.IsDir() {
			hasLocal = true
		}
	}
	if !hasLocal && strings.TrimSpace(cdnDownloadURL) != "" {
		mode = DownloadModeCDNRedirect
		primaryURL = strings.TrimSpace(cdnDownloadURL)
	}

	relNotes := strings.TrimSpace(notes)
	if relNotes == "" {
		relNotes = fmt.Sprintf("花花工具箱 v%s 正式版：官网与桌面端版本实时同步、首月全功能免费开放（无积分制）、内置 1019+ 爆款拉片与 333 动画视觉提示词及实战 Skills 库。", ver)
	}

	_, _ = s.UpsertSoftwareRelease(SoftwareRelease{
		Version:                ver,
		Channel:                ReleaseChannelStable,
		FileName:               "HuahuaToolbox-Setup-x64.exe",
		ManagedFileName:        managedName,
		SHA256:                 strings.ToLower(strings.TrimSpace(sha256Hex)),
		SizeBytes:              sizeBytes,
		ReleaseNotes:           relNotes,
		DownloadMode:           mode,
		PrimaryDownloadURL:     primaryURL,
		FallbackDownloadURL:    strings.TrimSpace(cdnDownloadURL),
		Mandatory:              os.Getenv("HUAHUA_SITE_MANDATORY") == "1",
		RequireLoginToDownload: false,
		IsActive:               true,
	})
}

// RecordDownload persists a download audit entry and atomically increments the release download counter.
func (s *Service) RecordDownload(log DownloadLog) (*DownloadLog, error) {
	now := s.now()
	if strings.TrimSpace(log.ID) == "" {
		log.ID = "dl_" + randomHex(8)
	}
	log.IP = normalizeIP(log.IP)
	log.ClientSurface = normalizeClientSurface(defaultNonEmpty(log.ClientSurface, SurfaceDownloadCenter))
	if log.CreatedAt.IsZero() {
		log.CreatedAt = now
	}

	s.store.mu.Lock()
	if rel := s.store.state.SoftwareReleases[log.ReleaseID]; rel != nil {
		rel.DownloadCount++
		rel.UpdatedAt = now
	}
	s.store.appendDownloadLogLocked(log)
	if err := s.store.saveLocked(); err != nil {
		s.store.mu.Unlock()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存下载日志失败", nil)
	}
	hook, snap := s.store.prepareHookLocked()
	s.store.mu.Unlock()

	s.store.runSyncHook(context.Background(), "download.recorded", hook, snap)
	cp := log
	return &cp, nil
}

// ListDownloadLogs queries download logs in reverse chronological order.
func (s *Service) ListDownloadLogs(filter DownloadLogFilter) DownloadLogPage {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize, 20, 200)
	fVer := strings.TrimSpace(filter.Version)
	fUID := strings.TrimSpace(filter.UserID)
	fIP := strings.TrimSpace(filter.IP)

	s.store.mu.RLock()
	matched := make([]DownloadLog, 0, len(s.store.state.DownloadLogs))
	for i := len(s.store.state.DownloadLogs) - 1; i >= 0; i-- {
		ev := s.store.state.DownloadLogs[i]
		if fVer != "" && ev.Version != fVer {
			continue
		}
		if fUID != "" && ev.UserID != fUID {
			continue
		}
		if fIP != "" && !strings.Contains(ev.IP, fIP) {
			continue
		}
		matched = append(matched, ev)
	}
	s.store.mu.RUnlock()

	total := len(matched)
	start, end := sliceBounds(total, page, pageSize)
	items := make([]DownloadLog, end-start)
	copy(items, matched[start:end])

	return DownloadLogPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}
}

// GetPublicSiteInfo builds the unauthenticated public storefront & download center payload.
// Guarantees ZERO secret leakage (no providerSecret, no payment keys, no IP lists, no disk paths).
func (s *Service) GetPublicSiteInfo(localInstallerPath string) PublicSiteInfo {
	rel, verifyErr := s.VerifiedRelease(ReleaseChannelStable, localInstallerPath, false)
	abCfg := s.GetAntiBotConfig()

	info := PublicSiteInfo{
		ProductName:          "花花工具箱",
		Tagline:              "一站式 AI 漫剧与多媒体创作者工作台",
		Description:          "集 32+ 项本地与云端创作工具、无限画布协同、831 批量生产助手与一机一码企业级授权于一体。",
		UnifiedAccountNotice: "全站统一通行证：仅需在官网注册一次账号，即可直接登录花花工具箱客户端与统一下载中心。",
		Highlights: []string{
			"一次注册，官网下载中心与桌面客户端全端通行",
			"一机一码硬件指纹安全授权 + 免费试用体验",
			"多渠道实时收银台与云端/离线权益无缝同步",
			"内置真人验证风控体系，防刷防盗号保障创作资产",
		},
		AntiBot: PublicAntiBotPolicy{
			Enabled:             abCfg.Enabled,
			Provider:            abCfg.Provider,
			SiteKey:             abCfg.SiteKey,
			RequireOnRegister:   abCfg.RequireOnRegister,
			RequireOnLogin:      abCfg.RequireOnLogin,
			RequireOnSms:        abCfg.RequireOnSms,
			RequireOnWechatBind: abCfg.RequireOnWechatBind,
			RequireOnDownload:   abCfg.RequireOnDownload,
		},
		ServerTime: s.now(),
	}

	if verifyErr == nil && rel != nil {
		sizeBytes, shaHex := rel.SizeBytes, rel.SHA256
		info.RequireLoginToDownload = rel.RequireLoginToDownload
		info.LatestRelease = &PublicReleaseInfo{
			Version:                rel.Version,
			Channel:                rel.Channel,
			FileName:               rel.FileName,
			SHA256:                 shaHex,
			SizeBytes:              sizeBytes,
			ReleaseNotes:           rel.ReleaseNotes,
			DownloadMode:           rel.DownloadMode,
			DownloadEndpoint:       pinnedDownload(rel, "website"),
			RequireLoginToDownload: rel.RequireLoginToDownload,
			PublishedAt:            rel.PublishedAt,
			DownloadCount:          rel.DownloadCount,
		}
	}

	return info
}

// CompareSemver compares two semantic version strings (supporting optional "v" prefix,
// 3- or 4-part numeric cores such as "6.0.0.1", and SemVer 2.0.0 prerelease tags such as "6.1.0-beta.1").
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)

	maxCore := len(pa.core)
	if len(pb.core) > maxCore {
		maxCore = len(pb.core)
	}
	for i := 0; i < maxCore; i++ {
		var va, vb int
		if i < len(pa.core) {
			va = pa.core[i]
		}
		if i < len(pb.core) {
			vb = pb.core[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}

	// Identical numeric core: release (no prerelease) > prerelease.
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0
	}
	if len(pa.pre) == 0 {
		return 1
	}
	if len(pb.pre) == 0 {
		return -1
	}

	minPre := len(pa.pre)
	if len(pb.pre) < minPre {
		minPre = len(pb.pre)
	}
	for i := 0; i < minPre; i++ {
		sa, sb := pa.pre[i], pb.pre[i]
		if sa == sb {
			continue
		}
		na, errA := strconv.Atoi(sa)
		nb, errB := strconv.Atoi(sb)
		if errA == nil && errB == nil {
			if na < nb {
				return -1
			}
			return 1
		}
		// SemVer 2.0.0: numeric identifiers always have lower precedence than non-numeric identifiers.
		if errA == nil && errB != nil {
			return -1
		}
		if errA != nil && errB == nil {
			return 1
		}
		if strings.ToLower(sa) < strings.ToLower(sb) {
			return -1
		}
		if strings.ToLower(sa) > strings.ToLower(sb) {
			return 1
		}
	}
	if len(pa.pre) < len(pb.pre) {
		return -1
	}
	if len(pa.pre) > len(pb.pre) {
		return 1
	}
	return 0
}

type parsedSemver struct {
	core []int
	pre  []string
}

func parseSemver(raw string) parsedSemver {
	s := strings.TrimSpace(raw)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = strings.TrimSpace(s[1:])
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	corePart := s
	var prePart string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		corePart = s[:idx]
		prePart = strings.TrimSpace(s[idx+1:])
	}

	var core []int
	if corePart != "" {
		segs := strings.Split(corePart, ".")
		core = make([]int, 0, len(segs))
		for _, seg := range segs {
			seg = strings.TrimSpace(seg)
			if seg == "" {
				core = append(core, 0)
				continue
			}
			if n, err := strconv.Atoi(seg); err == nil {
				core = append(core, n)
				continue
			}
			// Extract leading numeric digits if malformed suffix exists.
			i := 0
			for i < len(seg) && seg[i] >= '0' && seg[i] <= '9' {
				i++
			}
			if i > 0 {
				n, _ := strconv.Atoi(seg[:i])
				core = append(core, n)
			} else {
				core = append(core, 0)
			}
		}
	}
	var pre []string
	if prePart != "" {
		for _, p := range strings.Split(prePart, ".") {
			p = strings.TrimSpace(p)
			if p != "" {
				pre = append(pre, p)
			}
		}
	}
	return parsedSemver{core: core, pre: pre}
}

// ManagedReleasesDir returns the controlled directory where admin-uploaded installer binaries are stored.
func (s *Service) ManagedReleasesDir() string {
	return filepath.Join(s.store.dataDir, "releases")
}

// CheckSoftwareUpdate evaluates the latest release on the requested channel against currentVersion.
func (s *Service) CheckSoftwareUpdate(currentVersion, channel, localInstallerPath string) (*UpdateCheckResult, error) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = ReleaseChannelStable
	}
	if ch != ReleaseChannelStable && ch != ReleaseChannelBeta {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "更新通道 channel 仅支持 stable 或 beta", nil)
	}

	// An empty installation can still acknowledge client version telemetry.
	// Do not advertise the store's bootstrap row as a downloadable update.
	if localInstallerPath == "" {
		if seed, ok := s.GetLatestSoftwareRelease(ch); ok && seed.ID == "rel_6_0_0_stable" && seed.DownloadMode == DownloadModeLocalFile && seed.ManagedFileName == "" && seed.SHA256 == "" && seed.SizeBytes == 0 {
			return &UpdateCheckResult{OK: true, Authoritative: true, CurrentVersion: strings.TrimSpace(currentVersion), Channel: ch}, nil
		}
	}
	rel, err := s.VerifiedRelease(ch, localInstallerPath, false)
	if err != nil {
		return nil, err
	}
	sizeBytes, shaHex := rel.SizeBytes, rel.SHA256
	downloadURL := pinnedDownload(rel, SurfaceDesktopApp)
	if rel.DownloadMode == DownloadModeCDNRedirect {
		safeURL, err := ValidateDownloadURL(rel.PrimaryDownloadURL, true)
		if err != nil {
			return nil, err
		}
		// Legacy CDN records lack a digest. Keep their old response shape.
		if rel.SizeBytes <= 0 || rel.SHA256 == "" {
			downloadURL = safeURL
		}
	}

	curVer := strings.TrimSpace(currentVersion)
	hasUpdate := false
	if curVer != "" {
		hasUpdate = CompareSemver(curVer, rel.Version) < 0
	}

	return &UpdateCheckResult{
		Authoritative:          true,
		OK:                     true,
		CurrentVersion:         curVer,
		LatestVersion:          rel.Version,
		HasUpdate:              hasUpdate,
		Mandatory:              rel.Mandatory,
		Channel:                rel.Channel,
		ReleaseNotes:           rel.ReleaseNotes,
		PublishedAt:            rel.PublishedAt,
		FileName:               rel.FileName,
		FileSizeBytes:          sizeBytes,
		SHA256:                 shaHex,
		DownloadMode:           rel.DownloadMode,
		DownloadURL:            downloadURL,
		RequireLoginToDownload: rel.RequireLoginToDownload,
	}, nil
}

// SaveUploadedRelease validates an uploaded Windows PE (.exe) installer stream, writes it safely
// to an independent managed path per upload while computing exact size and SHA-256,
// and activates it via UpsertSoftwareRelease.
func (s *Service) SaveUploadedRelease(in UploadReleaseInput, r io.Reader) (*SoftwareRelease, error) {
	if r == nil {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少安装包上传文件流", nil)
	}
	version, err := ValidateReleaseVersion(in.Version)
	if err != nil {
		return nil, err
	}
	ch := strings.ToLower(strings.TrimSpace(in.Channel))
	if ch == "" {
		ch = ReleaseChannelStable
	}
	if ch != ReleaseChannelStable && ch != ReleaseChannelBeta {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "发布通道 channel 仅支持 stable 或 beta", nil)
	}

	origName := strings.TrimSpace(in.OriginalFileName)
	if origName == "" || !strings.EqualFold(filepath.Ext(origName), ".exe") {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "仅允许上传 .exe 格式的安装包文件", nil)
	}
	if err := checkBinding(version, origName); err != nil {
		return nil, err
	}
	safeVer := sanitizeVersionForFileName(version)
	if safeVer == "" {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "版本号包含非法字符，无法生成受控发布文件名", nil)
	}

	// Verify Windows PE "MZ" magic header before creating any file on disk.
	var magic [2]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "安装包文件不完整或为空", nil)
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "上传文件不是合法的 Windows 可执行安装包（缺少 PE MZ 文件头）", nil)
	}

	releasesDir := s.ManagedReleasesDir()
	if err := os.MkdirAll(releasesDir, 0o755); err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "无法创建受控发布目录", nil)
	}
	managedName := fmt.Sprintf("%s-HuahuaToolbox-%s-%s.exe", safeVer, ch, randomHex(6))
	if _, err := ValidateReleaseFileName(managedName); err != nil {
		return nil, err
	}

	absReleasesDir, err := filepath.Abs(releasesDir)
	if err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "解析发布目录路径失败", nil)
	}
	destPath := filepath.Join(absReleasesDir, managedName)
	relCheck, err := filepath.Rel(absReleasesDir, destPath)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "非法的受管安装包存储路径", nil)
	}

	tmpPath := destPath + ".part." + randomHex(6)
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "创建安装包临时文件失败", nil)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	if _, err := outFile.Write(magic[:]); err != nil {
		_ = outFile.Close()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "写入安装包文件头失败", nil)
	}
	_, _ = hasher.Write(magic[:])

	buf := make([]byte, 256*1024)
	copied, err := io.CopyBuffer(io.MultiWriter(outFile, hasher), r, buf)
	if err != nil {
		_ = outFile.Close()
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "流式写入安装包失败: "+err.Error(), nil)
	}
	if err := outFile.Close(); err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "关闭安装包文件失败", nil)
	}

	totalSize := int64(len(magic)) + copied
	shaHex := hex.EncodeToString(hasher.Sum(nil))

	if err := replaceFileAtomically(tmpPath, destPath); err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "保存正式安装包文件失败: "+err.Error(), nil)
	}
	cleanupTmp = false

	// Refresh digest cache immediately for the newly uploaded binary.
	if st, statErr := os.Stat(destPath); statErr == nil {
		s.digestMu.Lock()
		s.digestCache[destPath] = cachedFileDigest{
			sizeBytes:   st.Size(),
			modUnixNano: st.ModTime().UnixNano(),
			sha256Hex:   shaHex,
		}
		s.digestMu.Unlock()
	}

	rel, err := s.UpsertSoftwareRelease(SoftwareRelease{
		Version:                version,
		Channel:                ch,
		FileName:               "HuahuaToolbox-Setup-x64.exe",
		ManagedFileName:        managedName,
		SHA256:                 shaHex,
		SizeBytes:              totalSize,
		ReleaseNotes:           in.ReleaseNotes,
		DownloadMode:           DownloadModeLocalFile,
		Mandatory:              in.Mandatory,
		RequireLoginToDownload: in.RequireLoginToDownload,
		IsActive:               true,
		PublishedAt:            s.now(),
	})
	if err != nil {
		// This upload has a unique path and never replaced the active file.
		_ = os.Remove(destPath)
		s.digestMu.Lock()
		delete(s.digestCache, destPath)
		s.digestMu.Unlock()
		return nil, err
	}
	return rel, nil
}

func (s *Service) resolveReleaseFilePath(rel *SoftwareRelease, localInstallerPath string) (string, error) {
	if rel != nil && strings.TrimSpace(rel.ManagedFileName) != "" {
		// Generated managed releases are direct children, never arbitrary local
		// paths. Validate relative to the open directory, including on Windows
		// where resolving every ancestor can require extra permissions.
		leaf, e := ValidateReleaseFileName(rel.ManagedFileName)
		if e != nil {
			return "", e
		}
		dir := s.ManagedReleasesDir()
		root, e := os.OpenRoot(dir)
		if e != nil {
			return "", newSiteError(404, ErrCodeDownloadNotFound, "受管目录不可访问", nil)
		}
		defer root.Close()
		fi, e := root.Lstat(leaf)
		if e != nil || !fi.Mode().IsRegular() {
			return "", newSiteError(404, ErrCodeDownloadNotFound, "受管文件缺失或不是普通文件", nil)
		}
		return filepath.Join(dir, leaf), nil
	}
	fileName := ""
	if rel != nil {
		fileName = rel.FileName
	}
	return resolveLocalInstallerFile(localInstallerPath, fileName)
}

func (s *Service) inspectLocalFileDigestCached(path string) (int64, string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, "", err
	}
	if !st.Mode().IsRegular() {
		return 0, "", fmt.Errorf("not a regular file")
	}
	absPath, absErr := filepath.Abs(path)
	if absErr != nil {
		absPath = filepath.Clean(path)
	}
	modNano := st.ModTime().UnixNano()
	sz := st.Size()

	s.digestMu.Lock()
	if s.digestCache != nil {
		if cached, ok := s.digestCache[absPath]; ok && cached.sizeBytes == sz && cached.modUnixNano == modNano && cached.sha256Hex != "" {
			s.digestMu.Unlock()
			return cached.sizeBytes, cached.sha256Hex, nil
		}
	}
	s.digestMu.Unlock()

	computedSize, computedSha, err := inspectLocalFileDigest(absPath)
	if err != nil {
		return 0, "", err
	}

	s.digestMu.Lock()
	if s.digestCache == nil {
		s.digestCache = make(map[string]cachedFileDigest)
	}
	s.digestCache[absPath] = cachedFileDigest{
		sizeBytes:   computedSize,
		modUnixNano: modNano,
		sha256Hex:   computedSha,
	}
	s.digestMu.Unlock()
	return computedSize, computedSha, nil
}

func sanitizeVersionForFileName(version string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(version) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", ".")
	}
	out = strings.Trim(out, "._-")
	return out
}

func replaceFileAtomically(srcPath, dstPath string) error {
	if err := os.Rename(srcPath, dstPath); err == nil {
		return nil
	}
	// On Windows, os.Rename may fail if destination already exists; remove then rename.
	_ = os.Remove(dstPath)
	return os.Rename(srcPath, dstPath)
}

// GetOverview computes the unified administrative dashboard overview.
func (s *Service) GetOverview(ext ExternalOverviewStats) SiteAdminOverview {
	now := s.now()
	ty, tm, td := now.Date()
	loc := now.Location()
	ledger := s.BuildPayoutLedger(PayoutLedgerFilter{Page: 1, PageSize: 1})

	s.store.mu.RLock()
	loginStats := OverviewLoginStats{
		BySurface: map[string]int{
			SurfaceWebsite:        0,
			SurfaceDownloadCenter: 0,
			SurfaceDesktopApp:     0,
		},
	}
	for _, ev := range s.store.state.LoginAuditLogs {
		loginStats.TotalLogins++
		loginStats.BySurface[ev.ClientSurface]++
		if !ev.Success {
			loginStats.FailedLogins++
		}
		if ev.IsBotSuspect {
			loginStats.BotSuspectLogins++
		}
		ey, em, ed := ev.CreatedAt.In(loc).Date()
		if ey == ty && em == tm && ed == td {
			loginStats.TodayLogins++
		}
	}

	riskStats := OverviewRiskStats{
		FlaggedBotIPs: len(s.store.state.AutoFlaggedBotIPs),
	}
	for _, u := range s.store.state.UserRiskControls {
		if u.Banned {
			riskStats.BannedUsers++
		}
		if u.IsBot {
			riskStats.FlaggedBotUsers++
		}
		if u.ForceHumanCheck {
			riskStats.ForceHumanCheckUsers++
		}
	}

	totalDests := len(s.store.state.PaymentDestinations)
	enabledDests := 0
	for _, d := range s.store.state.PaymentDestinations {
		if d.Enabled {
			enabledDests++
		}
	}

	abStats := OverviewAntiBotStats{
		Enabled:     s.store.state.AntiBotConfig.Enabled,
		Provider:    s.store.state.AntiBotConfig.Provider,
		TotalEvents: len(s.store.state.AntiBotEvents),
	}
	for _, ev := range s.store.state.AntiBotEvents {
		switch ev.Action {
		case "challenge_passed":
			abStats.ChallengesPassed++
		case "challenge_failed":
			abStats.ChallengesFailed++
		case "auto_flagged_bot":
			abStats.AutoFlaggedCount++
		case "blocked_bot", "blocked_blacklist", "token_rejected":
			abStats.BlockedCount++
		}
	}

	relStats := OverviewReleaseStats{
		TotalReleases: len(s.store.state.SoftwareReleases),
	}
	for _, r := range s.store.state.SoftwareReleases {
		relStats.TotalDownloads += r.DownloadCount
		if r.Channel == ReleaseChannelStable && r.IsActive {
			relStats.LatestStableVersion = r.Version
		}
	}
	for _, dl := range s.store.state.DownloadLogs {
		dy, dm, dd := dl.CreatedAt.In(loc).Date()
		if dy == ty && dm == tm && dd == td {
			relStats.TodayDownloads++
		}
	}
	s.store.mu.RUnlock()

	return SiteAdminOverview{
		External:   ext,
		LoginStats: loginStats,
		RiskStats:  riskStats,
		PaymentStats: OverviewPaymentStats{
			TotalDestinations:   totalDests,
			EnabledDestinations: enabledDests,
			TotalOrders:         ledger.TotalOrders,
			PaidOrders:          ledger.TotalPaidOrders,
			TotalPaidCents:      ledger.TotalPaidCents,
			TotalPaidYuan:       ledger.TotalPaidYuan,
			TodayPaidCents:      ledger.TodayPaidCents,
			TodayPaidYuan:       ledger.TodayPaidYuan,
			ByDestination:       ledger.ByDestination,
		},
		AntiBotStats: abStats,
		ReleaseStats: relStats,
		GeneratedAt:  now,
	}
}

// =============================================================================
// Shared Utility Helpers
// =============================================================================

func resolveLocalInstallerFile(configuredPath, releaseFileName string) (string, error) {
	base := strings.TrimSpace(configuredPath)
	if base == "" {
		return "", newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "服务器尚未配置本地安装包托管路径", nil)
	}
	cleanBase := filepath.Clean(base)
	info, err := os.Stat(cleanBase)
	if err != nil {
		return "", newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "本地安装包文件不存在，请先上传安装包或切换 CDN 直链", nil)
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() {
			return "", newSiteError(http.StatusForbidden, ErrCodeDownloadNotFound, "安装包目标不是常规文件", nil)
		}
		return cleanBase, nil
	}

	safeName, err := ValidateReleaseFileName(releaseFileName)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(cleanBase, safeName)
	rel, err := filepath.Rel(cleanBase, candidate)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "非法的安装包路径", nil)
	}
	// Resolve symlinks to prevent symlink escape out of hosted directory
	absBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		return "", newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "无法解析托管目录", nil)
	}
	absCand, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "托管目录中未找到对应版本的安装包文件", nil)
	}
	relReal, err := filepath.Rel(absBase, absCand)
	if err != nil || strings.HasPrefix(relReal, "..") || filepath.IsAbs(relReal) {
		return "", newSiteError(http.StatusForbidden, ErrCodeForbidden, "禁止访问托管目录之外的文件", nil)
	}
	st, err := os.Stat(absCand)
	if err != nil || !st.Mode().IsRegular() {
		return "", newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "安装包文件不可读取", nil)
	}
	return absCand, nil
}

func inspectLocalFileDigest(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func sanitizeIPList(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		v := strings.TrimSpace(entry)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func normalizePagination(page, pageSize, defaultSize, maxSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultSize
	}
	if pageSize > maxSize {
		pageSize = maxSize
	}
	return page, pageSize
}

func sliceBounds(total, page, pageSize int) (int, int) {
	start := (page - 1) * pageSize
	if start >= total {
		return total, total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return start, end
}

func centsToYuan(cents int64) float64 {
	return math.Round(float64(cents)) / 100.0
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func defaultNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

// LoginLogsSnapshot 返回全部登录审计记录的副本（从新到旧）。
func (s *Service) LoginLogsSnapshot() []LoginAuditEvent {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	n := len(s.store.state.LoginAuditLogs)
	out := make([]LoginAuditEvent, 0, n)
	for i := n - 1; i >= 0; i-- {
		out = append(out, s.store.state.LoginAuditLogs[i])
	}
	return out
}

// DownloadsSince avoids combining separate pages while downloads are arriving.
func (s *Service) DownloadsSince(start time.Time) []DownloadLog {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	var out []DownloadLog
	for _, row := range s.store.state.DownloadLogs {
		if !row.CreatedAt.Before(start) {
			out = append(out, row)
		}
	}
	return out
}
