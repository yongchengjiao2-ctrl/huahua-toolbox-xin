package entitlement

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/billingpolicy"
	"huahua-toolbox/core-engine/internal/catalog"
)

const defaultMachineTrialUses = 10

type persistedRulesStore struct {
	SchemaVersion int                     `json:"schemaVersion"`
	UpdatedAt     time.Time               `json:"updatedAt"`
	Rules         map[string]*FeatureRule `json:"rules"`
}

// Service is the unified server-authoritative feature entitlement matrix,
// 3-level anti-AI-reverse-engineering controller, and encrypted CloudVault engine.
type Service struct {
	mu                  sync.RWMutex
	dataDir             string
	rulesFile           string
	defaultMachineTrial int
	freeFlag            *billingpolicy.Flag
	now                 func() time.Time
	masterKey           []byte

	order     []string
	rules     map[string]*FeatureRule
	antiCrack *antiCrackManager
	vault     *CloudVault
}

// SetFirstMonthFreeNoPoints unlocks all active features during the first-month free launch period without points gates.
func (s *Service) SetFirstMonthFreeNoPoints(enabled bool) {
	s.mu.Lock()
	if s.freeFlag == nil {
		s.freeFlag = new(billingpolicy.Flag)
	}
	s.freeFlag.SetFree(enabled)
	s.mu.Unlock()
}

// ShareFirstMonthFree 改用共享标志。会员、授权、权益共用同一份，改任意一处三处一起变（HC-28）。
func (s *Service) ShareFirstMonthFree(flag *billingpolicy.Flag) {
	s.mu.Lock()
	s.freeFlag = flag
	s.mu.Unlock()
}

// FirstMonthFreeNoPoints 返回当前是否「首月全开放、不扣积分」。
func (s *Service) FirstMonthFreeNoPoints() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.freeFlag.Free()
}

// NewService initializes the entitlement matrix, anti-crack controller, and AES-256-GCM CloudVault.
func NewService(cfg Config) (*Service, error) {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(".", ".entitlement-data")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create entitlement data dir: %w", err)
	}

	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	defaultTrial := cfg.DefaultMachineTrial
	if defaultTrial <= 0 {
		defaultTrial = defaultMachineTrialUses
	}

	var masterKey []byte
	var err error
	if len(cfg.MasterKey) == 32 {
		masterKey = make([]byte, 32)
		copy(masterKey, cfg.MasterKey)
	} else {
		masterKey, err = loadOrCreateMasterKey(dataDir)
		if err != nil {
			return nil, fmt.Errorf("init entitlement master key: %w", err)
		}
	}

	vaultKey := deriveSubKey(masterKey, "huahua:entitlement:vault-aes256:v1")
	sessionKey := deriveSubKey(masterKey, "huahua:entitlement:rolling-token:v1")
	watermarkKey := deriveSubKey(masterKey, "huahua:entitlement:watermark:v1")

	initialLevel := cfg.InitialAntiCrack
	if !IsValidAntiCrackLevel(initialLevel) {
		initialLevel = AntiCrackL2CloudCore
	}

	acMgr, err := newAntiCrackManager(filepath.Join(dataDir, "entitlement_anticrack_v6.json"), initialLevel, sessionKey, watermarkKey, nowFn)
	if err != nil {
		return nil, fmt.Errorf("init anti-crack manager: %w", err)
	}

	vault, err := newCloudVault(filepath.Join(dataDir, "entitlement_cloud_vault.json"), vaultKey, nowFn)
	if err != nil {
		return nil, fmt.Errorf("init cloud vault: %w", err)
	}

	s := &Service{
		dataDir:             dataDir,
		rulesFile:           filepath.Join(dataDir, "entitlement_rules_v6.json"),
		defaultMachineTrial: defaultTrial,
		now:                 nowFn,
		masterKey:           masterKey,
		rules:               make(map[string]*FeatureRule),
		antiCrack:           acMgr,
		vault:               vault,
	}

	s.initDefaultRulesLocked()
	_ = s.loadPersistedRulesLocked()
	s.attachVaultAssetsToRulesLocked()

	return s, nil
}

// initDefaultRulesLocked seeds all 44 catalog tools + 2 Skill Hub features (46 total)
// with the canonical 3-tier access matrix (free_forever / trial_then_paid / paid_only).
func (s *Service) initDefaultRulesLocked() {
	s.order = make([]string, 0, 48)
	s.rules = make(map[string]*FeatureRule, 48)

	type tierSpec struct {
		tier               UnlockTier
		cloudCoreProtected bool
		allowCreditUnlock  bool
		note               string
	}

	// Canonical default classification for all 44 tools + 2 Skill Hub capabilities.
	specs := map[string]tierSpec{
		// ── Tier 1: free_forever (17 features · 永久免费，不扣次数) ─────────────────────
		"home":                  {tier: TierFreeForever, note: "工作台首页与本机状态监控永久免费"},
		"team-chat":             {tier: TierFreeForever, note: "团队即时聊天 2.0 永久免费开放"},
		"personal-memo":         {tier: TierFreeForever, note: "个人与团队备忘录永久免费开放"},
		"daily-work":            {tier: TierFreeForever, note: "今日工作任务清单永久免费开放"},
		"drama-registry":        {tier: TierFreeForever, note: "剧集协作台账永久免费开放"},
		"review-workspace":      {tier: TierFreeForever, note: "审片工作台永久免费开放"},
		"drama-metrics":         {tier: TierFreeForever, note: "剧集数据日报永久免费开放"},
		"usage-guide":           {tier: TierFreeForever, note: "新电脑使用教程永久免费开放"},
		"bug-feedback":          {tier: TierFreeForever, note: "Bug 反馈与回执中心永久免费开放"},
		"entertainment-suite":   {tier: TierFreeForever, note: "游戏大厅/花花影视/Piik 共享永久免费开放"},
		"desktop-pet":           {tier: TierFreeForever, note: "花花桌宠 & 鲸鱼娘永久免费开放"},
		"video-sequence-rename": {tier: TierFreeForever, note: "基础视频顺序重命名永久免费开放"},
		"script-viewer":         {tier: TierFreeForever, note: "基础剧本查看器永久免费开放"},
		"membership-center":     {tier: TierFreeForever, note: "会员与积分中心永久免费访问"},
		"recharge-center":       {tier: TierFreeForever, note: "充值与卡密兑换入口永久免费访问"},
		"admin-settings":        {tier: TierFreeForever, note: "环境与管理员设置入口（内部按角色鉴权）"},
		"skill-hub":             {tier: TierFreeForever, note: "Skill 技能库与制作流程规范 SOP 入口永久免费开放（商业云端模板受 skill-hub-import-pro 管控）"},
		"skill-hub-browse":      {tier: TierFreeForever, note: "Skill 技能库浏览与社区分享上传永久免费"},

		// ── Tier 2: trial_then_paid (12 features · 每机免费试用 N 次，耗尽后需付费) ────
		"first-frame":            {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "首帧封面替换：每机免费试用，耗尽后需一机一码或会员"},
		"video-border-detector":  {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "视频黑边检测器：每机免费试用，耗尽后需一机一码或会员"},
		"cover-generator":        {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "剧集封面生成：每机免费试用，耗尽后需一机一码或会员"},
		"copywriting":            {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "文案处理与 Word 导出：每机免费试用，耗尽后需一机一码或会员"},
		"audio-library":          {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "音乐音效库：每机免费试用，耗尽后需一机一码或会员"},
		"cost-ledger":            {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "剧集费用核算：每机免费试用，耗尽后需一机一码或会员"},
		"nas-files":              {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "NAS 与共享文件中心：每机免费试用，耗尽后需一机一码或会员"},
		"jianying-batch":         {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "剪映一键处理：每机免费试用，耗尽后需一机一码或会员"},
		"jianying-draft-split":   {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "剪映草稿分集：每机免费试用，耗尽后需一机一码或会员"},
		"jianying-draft-library": {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "剪映草稿共享库：每机免费试用，耗尽后需一机一码或会员"},
		"831-add-script":         {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "831 添加剧本：每机免费试用，耗尽后需一机一码或会员"},
		"831-script-download":    {tier: TierTrialThenPaid, allowCreditUnlock: true, note: "831 剧本一键下载：每机免费试用，耗尽后需一机一码或会员"},

		// ── Tier 3: paid_only (17 features · 核心商业付费专享，禁止免费白嫖) ────────────
		"overseas-drama-ranking": {tier: TierPaidOnly, cloudCoreProtected: true, note: "海外剧榜单四维深度分析与商业报表导出（核心商业算法权重云端保护）"},
		"yingce-collab-canvas":   {tier: TierPaidOnly, cloudCoreProtected: true, note: "无限画布 AI 多模型生成与多人实时协作（商业编排模板云端保护）"},
		"huahua-edit":            {tier: TierPaidOnly, cloudCoreProtected: true, note: "花花剪辑分轨时间线（高级分轨与节奏规则云端保护）"},
		"codex-edit":             {tier: TierPaidOnly, cloudCoreProtected: true, note: "Codex 智能体剪辑（核心剪辑规则 Prompt 云端保护）"},
		"drama-roughcut":         {tier: TierPaidOnly, cloudCoreProtected: true, note: "剧集粗剪含海外漫剧与中英字幕精准对齐（双语对齐策略云端保护）"},
		"production-workflow":    {tier: TierPaidOnly, cloudCoreProtected: true, note: "2K 成片制作工作流（核心商业制作 SOP 云端保护）"},
		"series-workflow":        {tier: TierPaidOnly, cloudCoreProtected: true, note: "自由分集工作流（商业分集裁剪 SOP 云端保护）"},
		"smart-mix":              {tier: TierPaidOnly, cloudCoreProtected: true, note: "智能混剪（高光节奏卡点与去重权重云端保护）"},
		"831-episode-download":   {tier: TierPaidOnly, cloudCoreProtected: false, note: "831 剧集下载 & 定时续点商业自动化"},
		"831-batch-analysis":     {tier: TierPaidOnly, cloudCoreProtected: true, note: "831 批量分镜分组分析（商业分组风控算法云端保护）"},
		"831-asset-upload":       {tier: TierPaidOnly, cloudCoreProtected: false, note: "831 批量上传资产图商业自动化"},
		"combat-prompt":          {tier: TierPaidOnly, cloudCoreProtected: true, note: "Seedance 2.0 打戏精品词库与徒手技法引擎（核心词库严格零本地存储）"},
		"bgm-recommender":        {tier: TierPaidOnly, cloudCoreProtected: true, note: "BGM 智能推荐（商业情绪曲线与曲库匹配 Prompt 云端保护）"},
		"ai-manga-assistant":     {tier: TierPaidOnly, cloudCoreProtected: true, note: "AI 漫剧助手（角色一致性商业 Prompt 模板云端保护）"},
		"tts-studio":             {tier: TierPaidOnly, cloudCoreProtected: true, note: "TTS 配音克隆 1 & 2（情感控制预设 Prompt 云端保护）"},
		"subtitle-removal":       {tier: TierPaidOnly, cloudCoreProtected: false, note: "视频去字幕擦除与画面重绘商业引擎"},
		"skill-hub-import-pro":   {tier: TierPaidOnly, cloudCoreProtected: true, note: "核心商业 Skill 一键导入画布与云端商业 SOP（严格云端加密执行）"},
	}

	// 16 commonly used standalone tools enabled by default in the official Standalone Download Center.
	defaultStandalone := map[string]bool{
		"huahua-edit":           true,
		"drama-roughcut":        true,
		"smart-mix":             true,
		"jianying-draft-split":  true,
		"first-frame":           true,
		"video-border-detector": true,
		"video-sequence-rename": true,
		"script-viewer":         true,
		"combat-prompt":         true,
		"tts-studio":            true,
		"copywriting":           true,
		"subtitle-removal":      true,
		"audio-library":         true,
		"desktop-pet":           true,
		"entertainment-suite":   true,
		"usage-guide":           true,
	}

	for _, tool := range catalog.AllTools() {
		spec, ok := specs[tool.ID]
		if !ok {
			// Safe commercial fallback for any future tool added to catalog: trial_then_paid
			spec = tierSpec{tier: TierTrialThenPaid, allowCreditUnlock: true, note: "默认试用后付费策略"}
		}
		rule := &FeatureRule{
			FeatureID:              tool.ID,
			Name:                   tool.Name,
			Group:                  tool.Group,
			Icon:                   tool.Icon,
			Badge:                  tool.Badge,
			Description:            tool.Description,
			CreditScene:            tool.CreditScene,
			UnlockTier:             spec.tier,
			AllowCreditUnlock:      spec.allowCreditUnlock,
			CloudCoreProtected:     spec.cloudCoreProtected,
			StandaloneDownloadable: defaultStandalone[tool.ID],
			DisplayPriceNote:       DefaultDisplayPriceNote(spec.tier),
			Enabled:                true,
			Note:                   spec.note,
		}
		s.order = append(s.order, tool.ID)
		s.rules[tool.ID] = rule
	}

	// Add the 2 Skill Hub ecosystem capabilities beyond the 45 catalog entries (total 47 features).
	extraSkills := []FeatureRule{
		{
			FeatureID:              "skill-hub-browse",
			Name:                   "Skill 技能库浏览与分享",
			Group:                  "Skill 技能生态",
			Icon:                   "🧩",
			Badge:                  "社区免费",
			Description:            "浏览社区公开工作流 Skill、点赞收藏与上传分享自己的创作技能包",
			UnlockTier:             TierFreeForever,
			CloudCoreProtected:     false,
			StandaloneDownloadable: false,
			DisplayPriceNote:       DefaultDisplayPriceNote(TierFreeForever),
			Enabled:                true,
			Note:                   specs["skill-hub-browse"].note,
		},
		{
			FeatureID:              "skill-hub-import-pro",
			Name:                   "商业 Skill 一键导入画布 & 云端 SOP",
			Group:                  "Skill 技能生态",
			Icon:                   "🔐",
			Badge:                  "云端加密",
			Description:            "官方精选商业 Skill 一键编排导入无限画布与团队制作 SOP，核心资产全程云端加密流式执行",
			CreditScene:            "canvas_ai_gen",
			UnlockTier:             TierPaidOnly,
			CloudCoreProtected:     true,
			StandaloneDownloadable: false,
			DisplayPriceNote:       DefaultDisplayPriceNote(TierPaidOnly),
			Enabled:                true,
			Note:                   specs["skill-hub-import-pro"].note,
		},
	}

	for _, sk := range extraSkills {
		cp := sk
		s.order = append(s.order, cp.FeatureID)
		s.rules[cp.FeatureID] = &cp
	}
}

func (s *Service) attachVaultAssetsToRulesLocked() {
	if s.vault == nil {
		return
	}
	assets := s.vault.ListMetadata()
	byFeature := make(map[string][]string)
	for _, a := range assets {
		if !a.Enabled {
			continue
		}
		byFeature[a.FeatureID] = append(byFeature[a.FeatureID], a.ID)
	}
	for fid, r := range s.rules {
		r.CoreAssetIDs = byFeature[fid]
	}
}

// EvaluateAccess makes the authoritative server-side decision on whether the user can access featureID.
func (s *Service) EvaluateAccess(req AccessEvalRequest) AccessDecision {
	fid := strings.TrimSpace(req.FeatureID)

	s.mu.RLock()
	rule, exists := s.rules[fid]
	var ruleCopy FeatureRule
	if exists {
		ruleCopy = rule.Clone()
	}
	defaultTrial := s.defaultMachineTrial
	s.mu.RUnlock()

	acCfg := s.GetAntiCrackConfig()
	level := acCfg.Level

	if !exists {
		return AccessDecision{
			Allowed:        false,
			FeatureID:      fid,
			StatusLabel:    StatusLabelLockedPaid,
			ReasonCode:     ReasonFeatureUnknown,
			AccessSource:   "locked",
			HTTPStatus:     http.StatusNotFound,
			UpgradeHint:    fmt.Sprintf("未注册的功能模块 %q，请检查客户端版本或联系管理员。", fid),
			AntiCrackLevel: level,
		}
	}

	return s.evaluateRule(ruleCopy, req.User, acCfg, defaultTrial)
}

func (s *Service) evaluateRule(rule FeatureRule, user UserEntitlementState, acCfg AntiCrackConfig, defaultTrial int) AccessDecision {
	level := acCfg.Level
	cloudOnly := rule.CloudCoreProtected && (acCfg.ForbidLocalCoreAssets || AntiCrackLevelRank(level) >= AntiCrackLevelRank(AntiCrackL2CloudCore))
	localAllowed := !cloudOnly
	deliveryMode := "local_or_cloud"
	if cloudOnly {
		deliveryMode = "cloud_stream_only"
	}

	freeTotal := user.FreeTotal
	if freeTotal <= 0 {
		if rule.TrialUsesOverride > 0 {
			freeTotal = rule.TrialUsesOverride
		} else {
			freeTotal = defaultTrial
		}
	}
	freeRemaining := user.FreeRemaining
	if freeRemaining < 0 {
		freeRemaining = 0
	}

	base := AccessDecision{
		FeatureID:           rule.FeatureID,
		FeatureName:         rule.Name,
		UnlockTier:          rule.UnlockTier,
		TierLabel:           TierLabelZH(rule.UnlockTier),
		CloudOnly:           cloudOnly,
		CloudCoreProtected:  rule.CloudCoreProtected,
		LocalStorageAllowed: localAllowed,
		DeliveryMode:        deliveryMode,
		AntiCrackLevel:      level,
		FreeRemaining:       freeRemaining,
		FreeTotal:           freeTotal,
	}

	// Admin-disabled feature blocks everyone except nothing (explicit kill-switch).
	if !rule.Enabled {
		base.Allowed = false
		base.StatusLabel = StatusLabelDisabled
		base.ReasonCode = ReasonFeatureDisabled
		base.AccessSource = "locked"
		base.HTTPStatus = http.StatusForbidden
		base.UpgradeHint = fmt.Sprintf("功能「%s」已被管理员临时停用，请稍后再试。", rule.Name)
		return base
	}

	// Tier 1: free_forever -> always unlocked, zero payment, zero trial consumption.
	if rule.UnlockTier == TierFreeForever {
		base.Allowed = true
		base.StatusLabel = StatusLabelFreeForever
		base.ReasonCode = ReasonFreeForever
		base.AccessSource = "free_forever"
		base.HTTPStatus = http.StatusOK
		base.RequiresTrialCharge = false
		return base
	}

	isAdmin := user.IsAdmin || strings.EqualFold(strings.TrimSpace(user.Role), "admin")

	// Frozen machines are denied all non-free features (admins exempt for emergency recovery).
	if user.MachineFrozen && !isAdmin {
		base.Allowed = false
		base.StatusLabel = StatusLabelLockedPaid
		base.ReasonCode = ReasonMachineFrozen
		base.AccessSource = "locked"
		base.HTTPStatus = http.StatusForbidden
		base.UpgradeHint = "当前设备机器码已被风控冻结，请联系平台管理员核验解封。"
		return base
	}

	// Check paid entitlements in priority order: admin -> first-month free launch -> one-machine-one-code license -> paid membership -> paid topup credits.
	if isAdmin {
		base.Allowed = true
		base.StatusLabel = StatusLabelPaidUnlocked
		base.ReasonCode = ReasonPaidUnlocked
		base.AccessSource = "admin"
		base.HTTPStatus = http.StatusOK
		return base
	}

	if user.FirstMonthTrialActive {
		base.Allowed = true
		base.StatusLabel = "首月免费"
		base.ReasonCode = ReasonPaidUnlocked
		base.AccessSource = "first_month_free"
		base.HTTPStatus = http.StatusOK
		base.RequiresTrialCharge = false
		return base
	}

	if user.HasValidLicense {
		base.Allowed = true
		base.StatusLabel = StatusLabelPaidUnlocked
		base.ReasonCode = ReasonPaidUnlocked
		base.AccessSource = "license"
		base.HTTPStatus = http.StatusOK
		return base
	}

	hasPaidMember := user.HasPaidMember || isPaidMembershipTier(user.MembershipTier)
	if hasPaidMember {
		if rule.RequiredMinPlan != "" && membershipTierRank(user.MembershipTier) < membershipTierRank(rule.RequiredMinPlan) {
			base.Allowed = false
			base.StatusLabel = StatusLabelLockedPaid
			base.ReasonCode = ReasonFeatureLockedPaidOnly
			base.AccessSource = "locked"
			base.HTTPStatus = http.StatusPaymentRequired
			base.UpgradeHint = fmt.Sprintf("「%s」需要升级至 %s 及以上会员方案（或使用一机一码激活码）方可解锁。", rule.Name, rule.RequiredMinPlan)
			return base
		}
		base.Allowed = true
		base.StatusLabel = StatusLabelPaidUnlocked
		base.ReasonCode = ReasonPaidUnlocked
		base.AccessSource = "membership"
		base.HTTPStatus = http.StatusOK
		return base
	}

	if user.PaidTopupMicros > 0 && rule.AllowCreditUnlock {
		base.Allowed = true
		base.StatusLabel = StatusLabelPaidUnlocked
		base.ReasonCode = ReasonPaidUnlocked
		base.AccessSource = "paid_credits"
		base.HTTPStatus = http.StatusOK
		return base
	}

	// Tier 3: paid_only (strict commercial lock unless admin explicitly enabled AllowTrialOverride).
	if rule.UnlockTier == TierPaidOnly && !rule.AllowTrialOverride {
		base.Allowed = false
		base.StatusLabel = StatusLabelLockedPaid
		base.ReasonCode = ReasonFeatureLockedPaidOnly
		base.AccessSource = "locked"
		base.HTTPStatus = http.StatusPaymentRequired
		if cloudOnly {
			base.UpgradeHint = fmt.Sprintf("「%s」属于核心商业付费专享功能（核心资产受云端加密保护），未付费账号不可解锁。请前往「会员与积分中心」订阅会员或激活一机一码。", rule.Name)
		} else {
			base.UpgradeHint = fmt.Sprintf("「%s」属于核心商业付费专享功能，不支持免费试用。请开通专业会员或激活一机一码后立即解锁。", rule.Name)
		}
		return base
	}

	// Tier 2: trial_then_paid (or admin trial-overridden paid_only).
	if freeRemaining > 0 {
		base.Allowed = true
		base.StatusLabel = StatusLabelTrialActive
		base.ReasonCode = ReasonTrialAllowed
		base.AccessSource = "trial"
		base.HTTPStatus = http.StatusOK
		base.RequiresTrialCharge = true
		base.UpgradeHint = fmt.Sprintf("当前处于免费试用中（本机剩余 %d/%d 次），试用耗尽后需开通会员或一机一码激活解锁。", freeRemaining, freeTotal)
		return base
	}

	base.Allowed = false
	base.StatusLabel = StatusLabelLockedPaid
	base.ReasonCode = ReasonTrialExhausted
	base.AccessSource = "locked"
	base.HTTPStatus = http.StatusPaymentRequired
	base.UpgradeHint = fmt.Sprintf("本机免费试用次数已用完，请前往「充值与卡密兑换」开通会员或激活一机一码以解锁「%s」。", rule.Name)
	return base
}

// GetMatrixForUser returns the complete 46+ feature unlock status table tailored to the given user state.
func (s *Service) GetMatrixForUser(userState UserEntitlementState) UserEntitlementMatrix {
	s.mu.RLock()
	orderedRules := make([]FeatureRule, 0, len(s.order))
	for _, id := range s.order {
		if r, ok := s.rules[id]; ok {
			orderedRules = append(orderedRules, r.Clone())
		}
	}
	defaultTrial := s.defaultMachineTrial
	firstMonthFree := userState.FirstMonthTrialActive
	s.mu.RUnlock()

	acCfg := s.GetAntiCrackConfig()
	items := make([]UserFeatureStatus, 0, len(orderedRules))
	var summary MatrixSummary

	for _, rule := range orderedRules {
		dec := s.evaluateRule(rule, userState, acCfg, defaultTrial)
		effectiveTier := rule.UnlockTier
		tierLabel := dec.TierLabel
		priceNote := effectiveDisplayPriceNote(rule)
		cloudProtected := rule.CloudCoreProtected
		if firstMonthFree {
			effectiveTier = TierFreeForever
			tierLabel = "首月免费"
			priceNote = "新用户首月免费 · 会员包月 ¥30 / 单月 ¥39"
			cloudProtected = false
		}

		summary.TotalFeatures++
		switch effectiveTier {
		case TierFreeForever:
			summary.FreeForeverCount++
		case TierTrialThenPaid:
			summary.TrialThenPaidCount++
		case TierPaidOnly:
			summary.PaidOnlyCount++
		}
		if cloudProtected {
			summary.CloudCoreCount++
		}
		if rule.StandaloneDownloadable {
			summary.StandaloneCount++
		}
		if dec.Allowed {
			summary.UnlockedCount++
			if dec.ReasonCode == ReasonTrialAllowed {
				summary.TrialActiveCount++
			}
		} else {
			summary.LockedCount++
		}

		items = append(items, UserFeatureStatus{
			FeatureID:              rule.FeatureID,
			Name:                   rule.Name,
			Group:                  rule.Group,
			Icon:                   rule.Icon,
			Badge:                  rule.Badge,
			Description:            rule.Description,
			CreditScene:            rule.CreditScene,
			UnlockTier:             effectiveTier,
			TierLabel:              tierLabel,
			StatusLabel:            dec.StatusLabel,
			Allowed:                dec.Allowed,
			ReasonCode:             dec.ReasonCode,
			AccessSource:           dec.AccessSource,
			UpgradeHint:            dec.UpgradeHint,
			CloudCoreProtected:     cloudProtected,
			CloudOnly:              dec.CloudOnly && !firstMonthFree,
			LocalStorageAllowed:    dec.LocalStorageAllowed || firstMonthFree,
			AllowTrialOverride:     rule.AllowTrialOverride,
			StandaloneDownloadable: rule.StandaloneDownloadable,
			DisplayPriceNote:       priceNote,
			Enabled:                rule.Enabled,
			CoreAssetIDs:           rule.CoreAssetIDs,
			TrialRemaining:         dec.FreeRemaining,
			TrialTotal:             dec.FreeTotal,
		})
	}

	return UserEntitlementMatrix{
		UserID:         userState.UserID,
		MachineID:      userState.MachineID,
		AntiCrackLevel: acCfg.Level,
		DesktopPolicy:  acCfg.DesktopPolicy,
		Summary:        summary,
		Items:          items,
		ServerTime:     s.now().UTC().Format(time.RFC3339),
	}
}

// GetPublicCatalogPolicy returns a strictly sanitized, unauthenticated read-only view of all features'
// live unlock tiers, standalone download flags, display price notes, and aggregate summary counts.
// Zero user privacy fields, admin identities, CloudVault asset IDs, or anti-crack internals are exposed.
func (s *Service) GetPublicCatalogPolicy() PublicCatalogPolicy {
	s.mu.RLock()
	firstMonthFree := s.freeFlag.Free()
	items := make([]PublicCatalogFeature, 0, len(s.order))
	var summary PublicCatalogSummary
	for _, id := range s.order {
		rule, ok := s.rules[id]
		if !ok || rule == nil {
			continue
		}
		effectiveTier := rule.UnlockTier
		tierLabel := TierLabelZH(rule.UnlockTier)
		priceNote := effectiveDisplayPriceNote(*rule)
		if firstMonthFree {
			effectiveTier = TierFreeForever
			tierLabel = "首月免费"
			priceNote = "新用户首月免费 · 会员包月 ¥30 / 单月 ¥39"
		}
		summary.TotalFeatures++
		switch effectiveTier {
		case TierFreeForever:
			summary.FreeCount++
		case TierTrialThenPaid:
			summary.TrialCount++
		case TierPaidOnly:
			summary.PaidCount++
		}
		if rule.StandaloneDownloadable {
			summary.StandaloneCount++
		}
		items = append(items, PublicCatalogFeature{
			FeatureID:              rule.FeatureID,
			Name:                   rule.Name,
			Group:                  rule.Group,
			Icon:                   rule.Icon,
			Badge:                  rule.Badge,
			Description:            rule.Description,
			UnlockTier:             effectiveTier,
			TierLabel:              tierLabel,
			StandaloneDownloadable: rule.StandaloneDownloadable,
			DisplayPriceNote:       priceNote,
			Enabled:                rule.Enabled,
		})
	}
	s.mu.RUnlock()

	return PublicCatalogPolicy{
		Summary:    summary,
		Items:      items,
		ServerTime: s.now().UTC().Format(time.RFC3339),
	}
}

func effectiveDisplayPriceNote(rule FeatureRule) string {
	if note := strings.TrimSpace(rule.DisplayPriceNote); note != "" {
		return note
	}
	return DefaultDisplayPriceNote(rule.UnlockTier)
}

// ListFeatureRules returns all configured feature rules in canonical display order.
func (s *Service) ListFeatureRules() []FeatureRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FeatureRule, 0, len(s.order))
	for _, id := range s.order {
		if r, ok := s.rules[id]; ok {
			out = append(out, r.Clone())
		}
	}
	return out
}

// GetFeatureRule fetches a single feature rule by ID.
func (s *Service) GetFeatureRule(featureID string) (FeatureRule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.rules[strings.TrimSpace(featureID)]
	if !ok {
		return FeatureRule{}, false
	}
	return r.Clone(), true
}

// AdminUpdateFeatureRule hot-updates any feature's unlock tier and cloud-core protection flag and persists atomically.
func (s *Service) AdminUpdateFeatureRule(featureID string, newTier UnlockTier, cloudCoreProtected bool) (FeatureRule, error) {
	return s.AdminUpdateFeatureRuleAdvanced(FeatureRuleUpdateInput{
		FeatureID:          featureID,
		UnlockTier:         &newTier,
		CloudCoreProtected: &cloudCoreProtected,
		UpdatedBy:          "admin",
	})
}

// AdminUpdateFeatureRuleAdvanced hot-updates granular rule attributes and persists atomically to disk.
func (s *Service) AdminUpdateFeatureRuleAdvanced(in FeatureRuleUpdateInput) (FeatureRule, error) {
	fid := strings.TrimSpace(in.FeatureID)
	if fid == "" {
		return FeatureRule{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少 featureId 参数", nil)
	}
	if in.UnlockTier != nil && !IsValidUnlockTier(*in.UnlockTier) {
		return FeatureRule{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("无效的解锁等级 %q（仅支持 free_forever / trial_then_paid / paid_only）", *in.UnlockTier), nil)
	}
	if in.TrialUsesOverride != nil && *in.TrialUsesOverride < 0 {
		return FeatureRule{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "trialUsesOverride 不能为负数", nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rule, ok := s.rules[fid]
	if !ok {
		return FeatureRule{}, newDomainError(http.StatusNotFound, ErrCodeNotFound, fmt.Sprintf("功能模块 %q 不存在", fid), nil)
	}

	applyFeatureRuleUpdate(rule, in)
	actor := strings.TrimSpace(in.UpdatedBy)
	if actor == "" {
		actor = "admin"
	}
	rule.UpdatedBy = actor
	rule.UpdatedAt = s.now().UTC()

	if err := s.saveRulesLocked(); err != nil {
		return FeatureRule{}, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "持久化功能权限规则失败: "+err.Error(), nil)
	}
	return rule.Clone(), nil
}

func applyFeatureRuleUpdate(rule *FeatureRule, in FeatureRuleUpdateInput) {
	if in.UnlockTier != nil {
		prevTier := rule.UnlockTier
		rule.UnlockTier = *in.UnlockTier
		// Sensible defaults when switching tier unless explicitly overridden in same request.
		if in.AllowCreditUnlock == nil {
			rule.AllowCreditUnlock = (*in.UnlockTier == TierTrialThenPaid)
		}
		if *in.UnlockTier != TierPaidOnly && in.AllowTrialOverride == nil {
			rule.AllowTrialOverride = false
		}
		if in.DisplayPriceNote == nil {
			// Preserve custom admin pricing note; auto-sync default tier badge when tier changes.
			if rule.DisplayPriceNote == "" || rule.DisplayPriceNote == DefaultDisplayPriceNote(prevTier) {
				rule.DisplayPriceNote = DefaultDisplayPriceNote(*in.UnlockTier)
			}
		}
	}
	if in.CloudCoreProtected != nil {
		rule.CloudCoreProtected = *in.CloudCoreProtected
	}
	if in.AllowTrialOverride != nil {
		rule.AllowTrialOverride = *in.AllowTrialOverride
	}
	if in.AllowCreditUnlock != nil {
		rule.AllowCreditUnlock = *in.AllowCreditUnlock
	}
	if in.TrialUsesOverride != nil {
		rule.TrialUsesOverride = *in.TrialUsesOverride
	}
	if in.RequiredMinPlan != nil {
		rule.RequiredMinPlan = strings.TrimSpace(*in.RequiredMinPlan)
	}
	if in.StandaloneDownloadable != nil {
		rule.StandaloneDownloadable = *in.StandaloneDownloadable
	}
	if in.DisplayPriceNote != nil {
		rule.DisplayPriceNote = strings.TrimSpace(*in.DisplayPriceNote)
	}
	if in.Enabled != nil {
		rule.Enabled = *in.Enabled
	}
	if in.Note != nil {
		rule.Note = strings.TrimSpace(*in.Note)
	}
}

// AdminBatchUpdateFeatureRules applies multiple feature rule updates atomically and persists once.
func (s *Service) AdminBatchUpdateFeatureRules(inputs []FeatureRuleUpdateInput, actor string) ([]FeatureRule, error) {
	if len(inputs) == 0 {
		return nil, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量更新列表不能为空", nil)
	}
	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Pre-validate entire batch before mutating any state.
	for _, in := range inputs {
		fid := strings.TrimSpace(in.FeatureID)
		if fid == "" {
			return nil, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量更新项缺少 featureId", nil)
		}
		if _, exists := s.rules[fid]; !exists {
			return nil, newDomainError(http.StatusNotFound, ErrCodeNotFound, fmt.Sprintf("功能模块 %q 不存在", fid), nil)
		}
		if in.UnlockTier != nil && !IsValidUnlockTier(*in.UnlockTier) {
			return nil, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("功能 %q 的解锁等级 %q 无效", fid, *in.UnlockTier), nil)
		}
		if in.TrialUsesOverride != nil && *in.TrialUsesOverride < 0 {
			return nil, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("功能 %q 的 trialUsesOverride 不能为负数", fid), nil)
		}
	}

	now := s.now().UTC()
	updated := make([]FeatureRule, 0, len(inputs))
	for _, in := range inputs {
		rule := s.rules[strings.TrimSpace(in.FeatureID)]
		applyFeatureRuleUpdate(rule, in)
		rule.UpdatedBy = actor
		rule.UpdatedAt = now
		updated = append(updated, rule.Clone())
	}

	if err := s.saveRulesLocked(); err != nil {
		return nil, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "批量持久化功能权限规则失败: "+err.Error(), nil)
	}
	return updated, nil
}

// AdminResetDefaultFeatureRules restores all 46+ features to their canonical default unlock tiers.
func (s *Service) AdminResetDefaultFeatureRules(actor string) ([]FeatureRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.initDefaultRulesLocked()
	s.attachVaultAssetsToRulesLocked()
	now := s.now().UTC()
	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}
	out := make([]FeatureRule, 0, len(s.order))
	for _, id := range s.order {
		r := s.rules[id]
		r.UpdatedBy = actor
		r.UpdatedAt = now
		out = append(out, r.Clone())
	}
	if err := s.saveRulesLocked(); err != nil {
		return nil, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "重置并保存默认权限规则失败: "+err.Error(), nil)
	}
	return out, nil
}

// CheckLocalStoragePolicy verifies whether a feature's assets are permitted to be cached/stored on client local disk.
func (s *Service) CheckLocalStoragePolicy(featureID string) (localAllowed bool, reason string) {
	rule, ok := s.GetFeatureRule(featureID)
	if !ok {
		return false, "未知功能模块，默认禁止本地落盘缓存"
	}
	acCfg := s.GetAntiCrackConfig()
	if rule.CloudCoreProtected && (acCfg.ForbidLocalCoreAssets || AntiCrackLevelRank(acCfg.Level) >= AntiCrackLevelRank(AntiCrackL2CloudCore)) {
		return false, fmt.Sprintf("当前平台处于 %s 级防破解保护，「%s」核心资产严禁储存至用户本地电脑，必须通过云端加密内存流式执行。", acCfg.Level, rule.Name)
	}
	return true, "允许受控本地运行"
}

func (s *Service) loadPersistedRulesLocked() error {
	raw, err := os.ReadFile(s.rulesFile)
	if err != nil {
		return err
	}
	var dump persistedRulesStore
	if err := json.Unmarshal(raw, &dump); err != nil {
		return err
	}
	for id, saved := range dump.Rules {
		if saved == nil || !IsValidUnlockTier(saved.UnlockTier) {
			continue
		}
		if existing, ok := s.rules[id]; ok {
			existing.UnlockTier = saved.UnlockTier
			existing.CloudCoreProtected = saved.CloudCoreProtected
			existing.AllowTrialOverride = saved.AllowTrialOverride
			existing.AllowCreditUnlock = saved.AllowCreditUnlock
			existing.TrialUsesOverride = saved.TrialUsesOverride
			existing.RequiredMinPlan = saved.RequiredMinPlan
			existing.Enabled = saved.Enabled
			if dump.SchemaVersion >= 2 {
				existing.StandaloneDownloadable = saved.StandaloneDownloadable
				existing.DisplayPriceNote = saved.DisplayPriceNote
			} else {
				// Migrate legacy v1 persisted files without clobbering the 16 default standalone flags.
				if saved.StandaloneDownloadable {
					existing.StandaloneDownloadable = true
				}
				if saved.DisplayPriceNote != "" {
					existing.DisplayPriceNote = saved.DisplayPriceNote
				} else {
					existing.DisplayPriceNote = DefaultDisplayPriceNote(existing.UnlockTier)
				}
			}
			if saved.Note != "" {
				existing.Note = saved.Note
			}
			existing.UpdatedBy = saved.UpdatedBy
			existing.UpdatedAt = saved.UpdatedAt
		}
	}
	return nil
}

func (s *Service) saveRulesLocked() error {
	dump := persistedRulesStore{
		SchemaVersion: 2,
		UpdatedAt:     s.now().UTC(),
		Rules:         s.rules,
	}
	return atomicWriteJSON(s.rulesFile, dump, 0o600)
}

func atomicWriteJSON(path string, v any, perm os.FileMode) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadOrCreateMasterKey(dataDir string) ([]byte, error) {
	for _, envName := range []string{"HUAHUA_ENTITLEMENT_MASTER_KEY", "HUAHUA_MASTER_KEY"} {
		if envVal := strings.TrimSpace(os.Getenv(envName)); envVal != "" {
			return normalizeMasterKeyBytes(envVal), nil
		}
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dataDir, ".entitlement-master-key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if decoded, decErr := hex.DecodeString(trimmed); decErr == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	tmp := keyPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, keyPath); err != nil {
		return nil, err
	}
	return key, nil
}

func normalizeMasterKeyBytes(raw string) []byte {
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if len([]byte(raw)) == 32 {
		return []byte(raw)
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func deriveSubKey(masterKey []byte, domain string) []byte {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(masterKey)
	return h.Sum(nil)
}

func randHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = io.ReadFull(rand.Reader, b)
	return hex.EncodeToString(b)
}
