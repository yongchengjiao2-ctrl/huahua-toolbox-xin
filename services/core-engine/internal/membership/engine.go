package membership

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/billingpolicy"
)

// runtimeIsTesting indirection allows unit tests to deterministically verify non-test production behavior.
var runtimeIsTesting = testing.Testing

func shouldSeedDemoCodes() bool {
	if raw, ok := os.LookupEnv("HUAHUA_SEED_DEMO_CODES"); ok {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v != "" {
			return v == "true" || v == "1" || v == "yes"
		}
	}
	return runtimeIsTesting()
}

// MicrocreditScale = 1,000,000 microcredits per 1 display point, aligned with Yingce's models_finance.go
// so existing payment plugins (Alipay/WeChat/Epay/Xunhupay) integrate without conversion loss.
const MicrocreditScale int64 = 1_000_000

type PlanTier string

const (
	TierFree      PlanTier = "free"
	TierProMonth  PlanTier = "pro_monthly"
	TierProYear   PlanTier = "pro_yearly"
	TierStudioPro PlanTier = "studio_flagship"
)

type MembershipPlan struct {
	ID                 PlanTier `json:"id"`
	Name               string   `json:"name"`
	PriceFen           int64    `json:"priceFen"`
	DurationDays       int      `json:"durationDays"`
	GrantPoints        int64    `json:"grantPoints"`
	BonusPoints        int64    `json:"bonusPoints,omitempty"`
	BonusFen           int64    `json:"bonusFen,omitempty"` // 赠送金额（分），例如 3000 = 赠 ¥30.00
	DiscountBps        int64    `json:"discountBps"`        // 10000 = 100% (no discount), 8500 = 8.5折
	MaxConcurrentTasks int      `json:"maxConcurrentTasks"`
	MaxCollabEditors   int      `json:"maxCollabEditors"`
	Features           []string `json:"features"`
}

type TopupProduct struct {
	DurationDays int    `json:"durationDays"` // 0: permanent pack or inherit membership duration
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"` // "points_pack" | "membership"
	PlanID       string `json:"planId,omitempty"`
	AmountFen    int64  `json:"amountFen"`
	BonusFen     int64  `json:"bonusFen,omitempty"` // 赠送金额（分），例如 500 = 赠 ¥5.00
	Points       int64  `json:"points"`
	BonusPoints  int64  `json:"bonusPoints"`
	Badge        string `json:"badge,omitempty"`
	Enabled      bool   `json:"enabled"`
}

type CatalogSettings struct {
	AdminContact    string     `json:"adminContact,omitempty"`
	ManualEnabled   bool       `json:"manualEnabled"`
	WelcomePoints   int64      `json:"welcomePoints"`
	WelcomeBonusFen int64      `json:"welcomeBonusFen"`
	UpdatedBy       string     `json:"updatedBy,omitempty"`
	UpdatedAt       *time.Time `json:"updatedAt,omitempty"`
}

type BucketType string

const (
	BucketSubscription BucketType = "subscription" // Expiring membership grant (deducted first)
	BucketTopup        BucketType = "topup"        // Permanent purchased/redeemed points (deducted second)
)

type CreditLot struct {
	SourceOrderID     string     `json:"sourceOrderId,omitempty"`
	ID                string     `json:"id"`
	Bucket            BucketType `json:"bucket"`
	InitialMicros     int64      `json:"initialMicros"`
	RemainingMicros   int64      `json:"remainingMicros"`
	ExpiresAt         *time.Time `json:"expiresAt,omitempty"`
	SourceLicenseCode string     `json:"sourceLicenseCode,omitempty"`
	SourceNote        string     `json:"sourceNote"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type UserMembershipState struct {
	UserID                string              `json:"userId"`
	DisplayName           string              `json:"displayName"`
	CurrentTier           PlanTier            `json:"currentTier"`
	TierExpiresAt         *time.Time          `json:"tierExpiresAt,omitempty"`
	TierSourceLicenseCode string              `json:"tierSourceLicenseCode,omitempty"`
	PaidTier              PlanTier            `json:"paidTier,omitempty"`
	PaidTierExpiresAt     *time.Time          `json:"paidTierExpiresAt,omitempty"`
	TrialStartedAt        *time.Time          `json:"trialStartedAt,omitempty"` // 首月免费：账号首次使用时开始计时
	TrialEndsAt           *time.Time          `json:"trialEndsAt,omitempty"`
	ActiveOfflineLease    *SignedOfflineLease `json:"activeOfflineLease,omitempty"`
	SubAvailableMicros    int64               `json:"subAvailableMicros"`
	TopupAvailableMicros  int64               `json:"topupAvailableMicros"`
	ReservedMicros        int64               `json:"reservedMicros"`
	GiftBalanceFen        int64               `json:"giftBalanceFen"`              // 累计/当前可用赠送金额（分）
	BYOKModeEnabled       bool                `json:"byokModeEnabled"`             // Locked false under Official-API-Only policy
	ActiveTeamID          string              `json:"activeTeamId,omitempty"`      // 当前默认扣费/协作关联的小组 ID
	BillingPreference     string              `json:"billingPreference,omitempty"` // "team_first" | "team_only" | "personal_only"
	Version               int64               `json:"version"`
	Lots                  []*CreditLot        `json:"lots"`
	UpdatedAt             time.Time           `json:"updatedAt"`
}

func (u *UserMembershipState) TotalAvailableMicros() int64 {
	return u.SubAvailableMicros + u.TopupAvailableMicros
}

type LedgerEntry struct {
	Posting
	ID              string    `json:"id"`
	UserID          string    `json:"userId"`
	AccountScope    string    `json:"accountScope,omitempty"` // "personal" | "team"
	TeamID          string    `json:"teamId,omitempty"`
	TeamName        string    `json:"teamName,omitempty"`
	Type            string    `json:"type"` // grant_sub | topup | redeem | admin_grant | reserve | settle | refund | team_reserve | team_settle | team_refund | team_transfer_out
	DeltaMicros     int64     `json:"deltaMicros"`
	TeamDeltaMicros int64     `json:"teamDeltaMicros,omitempty"`
	DeltaBonusFen   int64     `json:"deltaBonusFen,omitempty"`
	SubAfterMicros  int64     `json:"subAfterMicros"`
	TopupAfterMicro int64     `json:"topupAfterMicros"`
	ReservedAfter   int64     `json:"reservedAfterMicros"`
	BonusFenAfter   int64     `json:"bonusFenAfter,omitempty"`
	ClientChannel   string    `json:"clientChannel,omitempty"` // web | desktop_app | system
	Scene           string    `json:"scene,omitempty"`
	ReferenceID     string    `json:"referenceId,omitempty"`
	Note            string    `json:"note"`
	CreatedAt       time.Time `json:"createdAt"`
}

type ReservationStatus string

const (
	ReservationActive   ReservationStatus = "reserved"
	ReservationSettled  ReservationStatus = "settled"
	ReservationRefunded ReservationStatus = "refunded"
)

type LotAllocation struct {
	LotID  string     `json:"lotId"`
	Bucket BucketType `json:"bucket"`
	Micros int64      `json:"micros"`
}

type BillingReservation struct {
	AppID            string            `json:"appId,omitempty"`
	ID               string            `json:"id"`
	UserID           string            `json:"userId"`
	AccountScope     string            `json:"accountScope,omitempty"` // "personal" | "team"
	TeamID           string            `json:"teamId,omitempty"`
	TeamName         string            `json:"teamName,omitempty"`
	ReservedDayKey   string            `json:"reservedDayKey,omitempty"`
	ReservedMonthKey string            `json:"reservedMonthKey,omitempty"`
	IdempotencyKey   string            `json:"idempotencyKey"`
	Scene            string            `json:"scene"`
	BaseMicros       int64             `json:"baseMicros"`
	DiscountBps      int64             `json:"discountBps"`
	ReservedMicros   int64             `json:"reservedMicros"`
	SettledMicros    int64             `json:"settledMicros"`
	RefundedMicros   int64             `json:"refundedMicros"`
	Allocations      []LotAllocation   `json:"allocations"`
	Status           ReservationStatus `json:"status"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

type RechargeOrder struct {
	ReceiptChannel        string        `json:"receiptChannel,omitempty"`
	RejectionReason       string        `json:"rejectionReason,omitempty"`
	RequestID             string        `json:"requestId,omitempty"`
	ReportedAt            *time.Time    `json:"reportedAt,omitempty"`
	CancelledAt           *time.Time    `json:"cancelledAt,omitempty"`
	ProductSnapshot       *TopupProduct `json:"productSnapshot,omitempty"`
	AdminContact          string        `json:"adminContact,omitempty"`
	GiftMicros            int64         `json:"giftMicros,omitempty"`
	ID                    string        `json:"id"`
	MerchantOrderNo       string        `json:"merchantOrderNo"`
	UserID                string        `json:"userId"`
	TargetTeamID          string        `json:"targetTeamId,omitempty"` // When set, order credits directly into the TeamGroup shared pool!
	TargetTeamName        string        `json:"targetTeamName,omitempty"`
	ProductID             string        `json:"productId"`
	ProductName           string        `json:"productName"`
	Provider              string        `json:"provider"` // alipay | wechat_native | epay | xunhupay | zhifufm | local_sandbox
	ProviderConfigID      string        `json:"providerConfigId,omitempty"`
	ProviderConfigVersion int64         `json:"providerConfigVersion,omitempty"`
	CheckoutMode          string        `json:"checkoutMode,omitempty"`  // qr_code | redirect | sandbox
	ClientChannel         string        `json:"clientChannel,omitempty"` // web | desktop_app
	AmountFen             int64         `json:"amountFen"`
	BonusFen              int64         `json:"bonusFen,omitempty"`
	GrantMicros           int64         `json:"grantMicros"`
	PlanID                string        `json:"planId,omitempty"`
	Status                string        `json:"status"` // pending | credited | closed | create_failed
	PayCodeURL            string        `json:"payCodeUrl"`
	ProviderTradeNo       string        `json:"providerTradeNo,omitempty"`
	LastError             string        `json:"lastError,omitempty"`
	ExpiresAt             *time.Time    `json:"expiresAt,omitempty"`
	CreditedAt            *time.Time    `json:"creditedAt,omitempty"`
	CreatedAt             time.Time     `json:"createdAt"`
}

type RedeemCard struct {
	CodeHash    string     `json:"codeHash"`
	CodePreview string     `json:"codePreview"`
	Points      int64      `json:"points"`
	PlanID      string     `json:"planId,omitempty"`
	Note        string     `json:"note"`
	RedeemedBy  string     `json:"redeemedBy,omitempty"`
	RedeemedAt  *time.Time `json:"redeemedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type persistentSnapshot struct {
	CutTasks               map[string]CutTaskBinding       `json:"cutTasks,omitempty"`
	WalletRecords          map[string]WalletRecord         `json:"walletRecords,omitempty"`
	ManualReviews          map[string]ManualReview         `json:"manualReviews,omitempty"`
	Cutover                *LedgerCutover                  `json:"ledgerCutover,omitempty"`
	Users                  map[string]*UserMembershipState `json:"users"`
	Teams                  map[string]*TeamGroup           `json:"teams,omitempty"`
	Reservations           map[string]*BillingReservation  `json:"reservations"`
	Orders                 map[string]*RechargeOrder       `json:"orders"`
	RedeemCards            map[string]*RedeemCard          `json:"redeemCards"`
	Ledgers                []LedgerEntry                   `json:"ledgers"`
	TeamLedgers            []TeamLedgerEntry               `json:"teamLedgers,omitempty"`
	TrustedLeasePublicKey  string                          `json:"trustedLeasePublicKey,omitempty"`
	TrustedLeasePublicKeys []string                        `json:"trustedLeasePublicKeys,omitempty"`
	TrustedIssuerKeys      map[string]string               `json:"trustedIssuerKeys,omitempty"`
	LeaseHighWaterUnix     int64                           `json:"leaseHighWaterUnix,omitempty"`
	CustomPlans            map[PlanTier]MembershipPlan     `json:"customPlans,omitempty"`
	CustomProducts         map[string]TopupProduct         `json:"customProducts,omitempty"`
	ProductOrder           []string                        `json:"productOrder,omitempty"`
	CatalogSettings        *CatalogSettings                `json:"catalogSettings,omitempty"`
	ScenePricing           map[string]int64                `json:"scenePricing,omitempty"` // integer credit points per operation
}

type ScenePricingItem struct {
	Scene         string `json:"scene"`
	Label         string `json:"label"`
	Category      string `json:"category"`
	Points        int64  `json:"points"`
	Micros        int64  `json:"micros"`
	DefaultPoints int64  `json:"defaultPoints"`
	Description   string `json:"description,omitempty"`
}

type sceneMetaSpec struct {
	Scene         string
	Label         string
	Category      string
	DefaultPoints int64
	Description   string
}

var builtinSceneSpecs = []sceneMetaSpec{
	{Scene: "canvas_ai_gen", Label: "AI 画布生成", Category: "画布创作", DefaultPoints: 10, Description: "无限画布多模态节点单次生成"},
	{Scene: "831_video_gen", Label: "831 批量生视频", Category: "画布创作", DefaultPoints: 25, Description: "831 短剧工作流单镜头视频生成"},
	{Scene: "ai_roughcut", Label: "AI 剧本粗剪", Category: "智能剪辑", DefaultPoints: 15, Description: "国内/海外短剧人声对齐粗剪"},
	{Scene: "codex_mcp_edit", Label: "Codex 自然语言精剪", Category: "智能剪辑", DefaultPoints: 8, Description: "Codex MCP 时间轴自动剪辑指令"},
	{Scene: "tts_synth", Label: "云端配音合成", Category: "语音音频", DefaultPoints: 5, Description: "平台云端 TTS 语音合成单次调用"},
	{Scene: "video_inpaint", Label: "视频去字幕/重绘", Category: "画面增强", DefaultPoints: 20, Description: "视频画面修复与局部重绘"},
	{Scene: "llm_prompt", Label: "文案脚本大模型", Category: "文本创作", DefaultPoints: 2, Description: "短剧脚本拆解与爆款文案生成"},
	{Scene: "image_gen", Label: "分镜图像生成", Category: "画布创作", DefaultPoints: 6, Description: "角色资产与分镜画面单张生成"},
	{Scene: "manga_gen", Label: "漫剧分镜合成", Category: "画布创作", DefaultPoints: 12, Description: "海外/国内动态漫剧单镜生成"},
	{Scene: "pet_llm_chat", Label: "桌宠 AI 对话调度", Category: "花花桌宠", DefaultPoints: 0, Description: "桌宠智能助手单轮官方大模型对话"},
	{Scene: "pet_voice_asr", Label: "桌宠语音识别 (ASR)", Category: "花花桌宠", DefaultPoints: 0, Description: "桌宠麦克风语音转文字单次调用"},
	{Scene: "pet_voice_tts", Label: "桌宠语音播报 (TTS)", Category: "花花桌宠", DefaultPoints: 0, Description: "桌宠回复语音播报合成单次调用"},
}

func defaultScenePricingPoints() map[string]int64 {
	m := make(map[string]int64, len(builtinSceneSpecs))
	for _, sp := range builtinSceneSpecs {
		m[sp.Scene] = sp.DefaultPoints
	}
	return m
}

type Engine struct {
	mu                  sync.Mutex
	storageFile         string
	plans               map[PlanTier]MembershipPlan
	products            map[string]TopupProduct
	scenePricing        map[string]int64 // base points per invocation in microcredits
	leasePrivKey        ed25519.PrivateKey
	leasePubKey         ed25519.PublicKey
	trustedLeasePubKey  ed25519.PublicKey
	trustedLeasePubKeys map[string]ed25519.PublicKey
	envPinnedPubKey     bool
	leaseSharedSecret   []byte
	localMachineID      string
	freeFlag            *billingpolicy.Flag
	spendObserver       SpendObserver
	now                 func() time.Time
	data                persistentSnapshot
}

// SetFirstMonthFreeNoPoints enables the "First-Month All-Access Free & Zero-Points" policy:
// all tools waive credit charges (0 points deducted) and accounts within their 30-day launch window receive full access.
func (e *Engine) SetFirstMonthFreeNoPoints(enabled bool) {
	e.mu.Lock()
	if e.freeFlag == nil {
		e.freeFlag = new(billingpolicy.Flag)
	}
	e.freeFlag.SetFree(enabled)
	e.mu.Unlock()
}

// ShareFirstMonthFree 改用共享标志。会员、授权、权益共用同一份，改任意一处三处一起变（HC-28）。
func (e *Engine) ShareFirstMonthFree(flag *billingpolicy.Flag) {
	e.mu.Lock()
	e.freeFlag = flag
	e.mu.Unlock()
}

// FirstMonthFreeNoPoints 返回当前是否「首月全开放、不扣积分」。
func (e *Engine) FirstMonthFreeNoPoints() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.freeFlag.Free()
}

func NewEngine(dataDir string) (*Engine, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	privKey, pubKey, err := loadOrCreateLeaseKeyPair(dataDir)
	if err != nil {
		return nil, fmt.Errorf("init offline lease keypair: %w", err)
	}
	initSceneMicros := make(map[string]int64, len(builtinSceneSpecs))
	for k, pts := range defaultScenePricingPoints() {
		initSceneMicros[k] = pts * MicrocreditScale
	}
	e := &Engine{
		storageFile:         filepath.Join(dataDir, "membership_ledger_v6.json"),
		plans:               defaultPlans(),
		products:            defaultProducts(),
		leasePrivKey:        privKey,
		leasePubKey:         pubKey,
		trustedLeasePubKeys: make(map[string]ed25519.PublicKey),
		now:                 time.Now,
		scenePricing:        initSceneMicros,
		data: persistentSnapshot{
			Users:             make(map[string]*UserMembershipState),
			Teams:             make(map[string]*TeamGroup),
			Reservations:      make(map[string]*BillingReservation),
			Orders:            make(map[string]*RechargeOrder),
			RedeemCards:       make(map[string]*RedeemCard),
			Ledgers:           make([]LedgerEntry, 0, 128),
			TeamLedgers:       make([]TeamLedgerEntry, 0, 64),
			TrustedIssuerKeys: make(map[string]string),
			ScenePricing:      defaultScenePricingPoints(),
		},
	}
	if err := e.load(); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("load membership ledger: %w", err)
	}
	e.ensureTeamMapsLocked()
	e.hydrateCatalogFromDataLocked()
	e.hydrateScenePricingLocked()
	if e.data.TrustedIssuerKeys == nil {
		e.data.TrustedIssuerKeys = make(map[string]string)
	}
	// Load explicitly persisted trusted Ed25519 public key set (may be overridden/locked below by compiled-in official keys or env vars).
	for _, persistedPub := range e.data.TrustedLeasePublicKeys {
		if pub, normHex, decErr := parseEd25519PubKeyHex(persistedPub); decErr == nil {
			e.trustedLeasePubKeys[normHex] = pub
			if len(e.trustedLeasePubKey) == 0 {
				e.trustedLeasePubKey = pub
			}
		}
	}
	if persistedPub := strings.TrimSpace(e.data.TrustedLeasePublicKey); persistedPub != "" {
		if pub, normHex, decErr := parseEd25519PubKeyHex(persistedPub); decErr == nil {
			e.trustedLeasePubKeys[normHex] = pub
			e.trustedLeasePubKey = pub
		}
	}
	// Compiled-in official Ed25519 public keys (-ldflags) pin and lock the trust root against runtime tampering.
	if officialRaw := strings.TrimSpace(OfficialLeasePublicKeysHex); officialRaw != "" {
		keys, firstKey, parseErr := parseEd25519PubKeyList(officialRaw)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid OfficialLeasePublicKeysHex: %w", parseErr)
		}
		e.trustedLeasePubKeys = keys
		e.trustedLeasePubKey = firstKey
		e.envPinnedPubKey = true
	}
	// Environment variable HUAHUA_LEASE_PUBLIC_KEY / HUAHUA_LEASE_PUBLIC_KEYS pins and locks the trust root.
	envPubRaw := strings.TrimSpace(os.Getenv("HUAHUA_LEASE_PUBLIC_KEY"))
	envPubsRaw := strings.TrimSpace(os.Getenv("HUAHUA_LEASE_PUBLIC_KEYS"))
	if envPubRaw != "" || envPubsRaw != "" {
		combined := strings.Trim(strings.Join([]string{envPubRaw, envPubsRaw}, ","), ",")
		keys, firstKey, parseErr := parseEd25519PubKeyList(combined)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid HUAHUA_LEASE_PUBLIC_KEY (expected 64-char hex Ed25519 public key)")
		}
		e.trustedLeasePubKeys = keys
		e.trustedLeasePubKey = firstKey
		e.envPinnedPubKey = true
	}
	if envSecret := strings.TrimSpace(os.Getenv("HUAHUA_LEASE_SECRET")); envSecret != "" {
		e.leaseSharedSecret = []byte(envSecret)
	}
	if err := e.migrateLedger(); err != nil {
		return nil, err
	}
	e.ensureDefaultLocalUser()
	return e, nil
}

func defaultPlans() map[PlanTier]MembershipPlan {
	return map[PlanTier]MembershipPlan{
		TierFree: {
			ID: TierFree, Name: "首月免费", PriceFen: 0, DurationDays: 3650,
			GrantPoints: 100, DiscountBps: 10000, MaxConcurrentTasks: 2, MaxCollabEditors: 2,
			Features: []string{"首次使用起 30 天内全部非 AI 工具免费使用", "注册赠送 100 体验积分（用于 AI 服务）", "到期后开通包月或单月会员继续使用"},
		},
		TierProMonth: {
			ID: TierProMonth, Name: "月度会员", PriceFen: 3900, DurationDays: 30,
			GrantPoints: 1000, DiscountBps: 9000, MaxConcurrentTasks: 6, MaxCollabEditors: 8,
			Features: []string{"全部非 AI 工具不限次使用", "连续包月 ¥30 / 单月 ¥39", "每月发放 1,000 积分用于 AI 服务", "AI 算力享 9.0 折"},
		},
		TierProYear: {
			ID: TierProYear, Name: "个人专业年卡会员", PriceFen: 32900, DurationDays: 365,
			GrantPoints: 15000, BonusFen: 3000, DiscountBps: 8000, MaxConcurrentTasks: 12, MaxCollabEditors: 16,
			Features: []string{"立享15,000年度会员积分池", "额外赠送 ¥30 赠金福利", "全平台AI算力享 8.0 折", "16人实时画布协作房间与30天离线租约"},
		},
		TierStudioPro: {
			ID: TierStudioPro, Name: "团队旗舰工作室版", PriceFen: 99900, DurationDays: 365,
			GrantPoints: 60000, BonusFen: 10000, DiscountBps: 7500, MaxConcurrentTasks: 32, MaxCollabEditors: 50,
			Features: []string{"共享60,000团队算力积分池", "额外赠送 ¥100 团队赠金", "全平台AI算力享 7.5 折", "50人实时协同与统一对账后台"},
		},
	}
}

func defaultProducts() map[string]TopupProduct {
	return map[string]TopupProduct{
		"pack_30":        {ID: "pack_30", Name: "300 永久积分加油包", Kind: "points_pack", AmountFen: 3000, BonusFen: 300, Points: 300, BonusPoints: 30, Badge: "加赠¥3/30分", Enabled: true},
		"pack_98":        {ID: "pack_98", Name: "1,000 永久积分加油包", Kind: "points_pack", AmountFen: 9800, BonusFen: 1800, Points: 1000, BonusPoints: 180, Badge: "热门·赠¥18", Enabled: true},
		"pack_298":       {ID: "pack_298", Name: "3,200 永久积分加油包", Kind: "points_pack", AmountFen: 29800, BonusFen: 8000, Points: 3200, BonusPoints: 800, Badge: "超值·赠¥80", Enabled: true},
		"sub_pro_m_auto": {ID: "sub_pro_m_auto", Name: "连续包月会员", Kind: "membership", PlanID: string(TierProMonth), AmountFen: 3000, BonusFen: 0, Points: 1000, BonusPoints: 0, Badge: "包月 ¥30", Enabled: true},
		"sub_pro_m":      {ID: "sub_pro_m", Name: "单月会员", Kind: "membership", PlanID: string(TierProMonth), AmountFen: 3900, BonusFen: 0, Points: 1000, BonusPoints: 0, Badge: "单月 ¥39", Enabled: true},
		"sub_pro_y":      {ID: "sub_pro_y", Name: "开通个人专业年卡 (含15000积分)", Kind: "membership", PlanID: string(TierProYear), AmountFen: 32900, BonusFen: 3000, Points: 15000, BonusPoints: 0, Badge: "8折·赠¥30", Enabled: false},
		"sub_studio":     {ID: "sub_studio", Name: "开通团队旗舰版 (含60000积分)", Kind: "membership", PlanID: string(TierStudioPro), AmountFen: 99900, BonusFen: 10000, Points: 60000, BonusPoints: 0, Badge: "7.5折·赠¥100", Enabled: false},
	}
}

func (e *Engine) ensureDefaultLocalUser() {
	e.mu.Lock()
	defer e.mu.Unlock()
	changed := false
	now := e.now()
	if _, ok := e.data.Users["local-admin"]; !ok {
		exp := now.Add(30 * 24 * time.Hour)
		welcomeMicros := 100 * MicrocreditScale
		u := &UserMembershipState{
			UserID:             "local-admin",
			DisplayName:        "本机创作者 (管理员)",
			CurrentTier:        TierFree,
			SubAvailableMicros: welcomeMicros,
			Version:            1,
			Lots: []*CreditLot{
				{
					ID:              newID("lot"),
					Bucket:          BucketSubscription,
					InitialMicros:   welcomeMicros,
					RemainingMicros: welcomeMicros,
					ExpiresAt:       &exp,
					SourceNote:      "本机初始化体验积分",
					CreatedAt:       now,
				},
			},
			UpdatedAt: now,
		}
		e.data.Users[u.UserID] = u
		e.appendLedgerLocked(u, "grant_sub", welcomeMicros, "init", "welcome", "初始化赠送 100 体验积分")
		changed = true
	}
	// Security P0-04: NEVER seed built-in free VIP redeem codes in production binaries unless explicitly opted in via HUAHUA_SEED_DEMO_CODES=true (or running under `go test`).
	if shouldSeedDemoCodes() {
		hash := hashCode("HUAHUA-VIP-2026")
		if _, exists := e.data.RedeemCards[hash]; !exists {
			e.data.RedeemCards[hash] = &RedeemCard{
				CodeHash:    hash,
				CodePreview: "HUAHUA-****-2026",
				Points:      500,
				Note:        "内置本地验收测试卡密 (500永久积分)",
				CreatedAt:   now,
			}
			changed = true
		}
	}
	if changed {
		_ = e.saveLocked()
	}
}

// Plans lists the plans currently on sale: 首月免费 + 月度会员 (连续包月 ¥30 / 单月 ¥39).
// 年卡与团队旗舰仍保留定义，供已开通的老用户、管理员赠送与离线租约使用，但不再对外展示。
func (e *Engine) Plans() []MembershipPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return []MembershipPlan{
		e.plans[TierFree],
		e.plans[TierProMonth],
	}
}

func (e *Engine) Products() []TopupProduct {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.orderedProductsLocked(false)
}

func (e *Engine) AllProductsAdmin() []TopupProduct {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.orderedProductsLocked(true)
}

func (e *Engine) GetState(userID string) (*UserMembershipState, MembershipPlan, []LedgerEntry, []*RechargeOrder) {
	return e.accountState(userID, true)
}

// ExistingState keeps dashboard reads from creating an empty wallet.
func (e *Engine) ExistingState(userID string) (*UserMembershipState, MembershipPlan, []LedgerEntry, []*RechargeOrder) {
	return e.accountState(userID, false)
}

func (e *Engine) accountState(userID string, create bool) (*UserMembershipState, MembershipPlan, []LedgerEntry, []*RechargeOrder) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.accountStateLocked(userID, create, false)
}

// BillingState reads wallet, full history and reconciliation at the same version.
func (e *Engine) BillingState(userID string) (*UserMembershipState, MembershipPlan, []LedgerEntry, []*RechargeOrder, LedgerReport) {
	e.mu.Lock()
	defer e.mu.Unlock()
	u, plan, rows, orders := e.accountStateLocked(userID, true, true)
	return u, plan, rows, orders, e.reconcileLocked(u)
}

func (e *Engine) accountStateLocked(userID string, create, full bool) (*UserMembershipState, MembershipPlan, []LedgerEntry, []*RechargeOrder) {
	now := e.now()
	u := e.data.Users[userID]
	if create {
		u = e.getOrCreateUserLocked(userID)
	}
	if u == nil {
		return nil, e.plans[TierFree], nil, nil
	}
	e.purgeExpiredLotsLocked(u, now)

	plan, activeLease := e.effectivePlanForUserLocked(u, now)
	var recent []LedgerEntry
	for i := len(e.data.Ledgers) - 1; i >= 0 && (full || len(recent) < 30); i-- {
		if e.data.Ledgers[i].UserID == userID {
			recent = append(recent, e.data.Ledgers[i])
		}
	}
	var orders []*RechargeOrder
	for _, o := range e.data.Orders {
		if o.UserID == userID {
			orders = append(orders, o)
		}
	}
	sort.Slice(orders, func(i, j int) bool { return orders[i].CreatedAt.After(orders[j].CreatedAt) })
	// The portal has no duplicate store for manual orders. Keep their full
	// history, including outstanding actions older than the recent online page.
	if !full && len(orders) > 20 {
		recentOrders := orders[:20]
		for _, o := range orders[20:] {
			if o.Provider == ManualProvider {
				recentOrders = append(recentOrders, o)
			}
		}
		orders = recentOrders
	}
	for i, o := range orders {
		orders[i] = cloneOrder(o)
	}
	return cloneUserWithLease(u, plan, activeLease), plan, recent, orders
}

// SetBYOKMode permanently locks BYOKModeEnabled to false under the Official-API-Only security policy.
func (e *Engine) SetBYOKMode(userID string, _ bool) *UserMembershipState {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.getOrCreateUserLocked(userID)
	if u.BYOKModeEnabled {
		u.BYOKModeEnabled = false
		u.Version++
		u.UpdatedAt = time.Now()
		_ = e.saveLocked()
	}
	return cloneUser(u)
}

// CreateRechargeOrder creates an immutable server-priced payment order.
// Clients only pass productId + provider and can never tamper with amountFen or points.
func (e *Engine) CreateRechargeOrder(userID, productID, provider string) (*RechargeOrder, error) {
	return e.CreateRechargeOrderForTarget(userID, productID, provider, "", "")
}

func (e *Engine) CreateRechargeOrderForChannel(userID, productID, provider, clientChannel string) (*RechargeOrder, error) {
	return e.CreateRechargeOrderForTarget(userID, productID, provider, clientChannel, "")
}

// CreateRechargeOrderForTarget creates a server-priced order for either a user's personal account or a TeamGroup shared pool (leader only).
func (e *Engine) CreateRechargeOrderForTarget(userID, productID, provider, clientChannel, targetTeamID string) (*RechargeOrder, error) {
	return e.createOrder(userID, productID, provider, clientChannel, targetTeamID, "")
}

func (e *Engine) createOrder(userID, productID, provider, clientChannel, targetTeamID, requestID string) (*RechargeOrder, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()

	if provider == ManualProvider {
		if strings.TrimSpace(userID) == "" || targetTeamID != "" || len(requestID) > 128 {
			return nil, errors.New("人工充值参数无效，仅支持个人账户")
		}
		if requestID != "" {
			for _, o := range e.data.Orders {
				if o.Provider == ManualProvider && o.UserID == userID && o.RequestID == requestID {
					if o.ProductID != productID {
						return nil, errors.New("同一请求不能更换套餐")
					}
					return cloneOrder(o), nil
				}
			}
		}
	}
	prod, ok := e.products[productID]
	if !ok {
		return nil, fmt.Errorf("无效的充值商品: %s", productID)
	}
	prod = e.effectiveProductLocked(prod)
	if !prod.Enabled || prod.AmountFen <= 0 {
		return nil, fmt.Errorf("该充值商品已下架: %s", prod.Name)
	}
	contact := ""
	if cfg := e.data.CatalogSettings; cfg != nil {
		contact = cfg.AdminContact
	}
	if provider == ManualProvider && (contact == "" || !e.data.CatalogSettings.ManualEnabled) {
		return nil, errors.New("人工收款未启用")
	}
	if provider == "" {
		provider = "wechat_native"
	}
	_ = e.getOrCreateUserLocked(userID)

	cleanTeamID := strings.TrimSpace(targetTeamID)
	var targetTeamName string
	if cleanTeamID != "" {
		team, tExists := e.data.Teams[cleanTeamID]
		if !tExists || team == nil {
			return nil, ErrTeamNotFound
		}
		if team.Status != TeamStatusActive {
			return nil, ErrTeamSuspended
		}
		if team.LeaderUserID != userID {
			return nil, errors.New("仅小组统一负责人可直接为小组共享资金池创建充值订单")
		}
		targetTeamName = team.Name
	}

	order, err := e.buildOrderLocked(userID, prod, provider, clientChannel, cleanTeamID, targetTeamName, requestID, contact)
	if err != nil {
		return nil, err
	}
	e.data.Orders[order.ID] = order
	if err := e.saveLocked(); err != nil {
		delete(e.data.Orders, order.ID)
		return nil, err
	}
	return cloneOrder(order), nil
}

func (e *Engine) buildOrderLocked(userID string, prod TopupProduct, provider, clientChannel, cleanTeamID, targetTeamName, requestID, contact string) (*RechargeOrder, error) {
	orderNo := fmt.Sprintf("HH%s%s", time.Now().Format("20060102150405"), strings.ToUpper(newID("")[:6]))
	totalPoints := prod.Points + prod.BonusPoints
	prodDisplayName := prod.Name
	if targetTeamName != "" {
		prodDisplayName = fmt.Sprintf("【小组池·%s】%s", targetTeamName, prod.Name)
	}
	order := &RechargeOrder{
		ProductSnapshot: &prod,
		AdminContact:    contact,
		ID:              newID("ord"),
		MerchantOrderNo: orderNo,
		UserID:          userID,
		TargetTeamID:    cleanTeamID,
		TargetTeamName:  targetTeamName,
		ProductID:       prod.ID,
		ProductName:     prodDisplayName,
		Provider:        provider,
		ClientChannel:   strings.TrimSpace(clientChannel),
		AmountFen:       prod.AmountFen,
		BonusFen:        prod.BonusFen,
		GiftMicros:      prod.BonusPoints * MicrocreditScale,
		GrantMicros:     totalPoints * MicrocreditScale,
		PlanID:          prod.PlanID,
		Status:          "pending",
		CreatedAt:       e.now(),
	}
	// Only a successful gateway checkout can supply a payment URL.
	if provider == ManualProvider {
		order.RequestID = requestID
		order.CheckoutMode = ManualProvider
		order.MerchantOrderNo = "HHM" + strings.ToUpper(newID(""))
		for _, o := range e.data.Orders {
			if o.MerchantOrderNo == order.MerchantOrderNo {
				return nil, errors.New("订单编号冲突，请重试")
			}
		}
	}
	if e.data.Orders[order.ID] != nil {
		return nil, errors.New("订单编号冲突，请重试")
	}
	return order, nil
}

// EnsureUserAccount initializes a newly registered account with welcome experience credits & bonus amount if not yet present.
// FirstMonthTrialDays 是每个账号首次使用后的默认免费期天数（可用环境变量 HUAHUA_FIRST_MONTH_TRIAL_DAYS 调整，0 表示关闭）。
const FirstMonthTrialDays = 30

func trialDays() int {
	if v := strings.TrimSpace(os.Getenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return FirstMonthTrialDays
}

func trialActiveAt(u *UserMembershipState, now time.Time) bool {
	return u != nil && u.TrialEndsAt != nil && now.Before(*u.TrialEndsAt)
}

// startTrialIfNeededLocked 在账号第一次使用时开始首月免费计时（只开始一次，之后不会重置）。
func (e *Engine) startTrialIfNeededLocked(u *UserMembershipState, now time.Time) bool {
	if u == nil || u.TrialStartedAt != nil || strings.TrimSpace(u.UserID) == "" {
		return false
	}
	days := trialDays()
	if days <= 0 {
		return false
	}
	start := now
	end := now.Add(time.Duration(days) * 24 * time.Hour)
	u.TrialStartedAt = &start
	u.TrialEndsAt = &end
	u.UpdatedAt = now
	return true
}

// TrialStatus 返回账号首月免费期的开始/结束时间与是否仍在有效期内（首次调用即开始计时）。
func (e *Engine) TrialStatus(userID string) (start, end *time.Time, active bool) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	if e.startTrialIfNeededLocked(u, now) {
		_ = e.saveLocked()
	}
	return u.TrialStartedAt, u.TrialEndsAt, trialActiveAt(u, now)
}

// EndTrialNow 立即结束账号的首月免费期（管理员手动结束试用，或测试使用）。
func (e *Engine) EndTrialNow(userID string) {
	if strings.TrimSpace(userID) == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	if u.TrialStartedAt == nil {
		u.TrialStartedAt = &now
	}
	u.TrialEndsAt = &now
	u.UpdatedAt = now
	_ = e.saveLocked()
}

func (e *Engine) EnsureUserAccount(userID, displayName string) *UserMembershipState {
	e.mu.Lock()
	defer e.mu.Unlock()
	if u, ok := e.data.Users[userID]; ok {
		changed := e.startTrialIfNeededLocked(u, e.now())
		if displayName != "" && u.DisplayName != displayName {
			u.DisplayName = displayName
			changed = true
		}
		if changed {
			_ = e.saveLocked()
		}
		return cloneUser(u)
	}
	now := time.Now()
	exp := now.Add(30 * 24 * time.Hour)
	welcomePts, welcomeBonusFen := e.welcomeBenefitsLocked()
	welcomeMicros := welcomePts * MicrocreditScale
	if displayName == "" {
		displayName = userID
	}
	u := &UserMembershipState{
		UserID:             userID,
		DisplayName:        displayName,
		CurrentTier:        TierFree,
		SubAvailableMicros: welcomeMicros,
		GiftBalanceFen:     welcomeBonusFen,
		Version:            1,
		UpdatedAt:          now,
	}
	if welcomeMicros > 0 {
		u.Lots = []*CreditLot{
			{
				ID:              newID("lot"),
				Bucket:          BucketSubscription,
				InitialMicros:   welcomeMicros,
				RemainingMicros: welcomeMicros,
				ExpiresAt:       &exp,
				SourceNote:      "账号注册赠送体验积分",
				CreatedAt:       now,
			},
		}
	}
	e.startTrialIfNeededLocked(u, now)
	e.data.Users[userID] = u
	note := fmt.Sprintf("注册账号赠送 %d 体验积分", welcomePts)
	if welcomeBonusFen > 0 {
		note += fmt.Sprintf(" + 赠金 ¥%.2f", float64(welcomeBonusFen)/100.0)
	}
	e.appendLedgerFullLocked(u, "grant_sub", welcomeMicros, welcomeBonusFen, "system", "register", "welcome", note)
	_ = e.saveLocked()
	return cloneUser(u)
}

func (e *Engine) GetOrder(orderID string) (*RechargeOrder, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ord, ok := e.data.Orders[orderID]
	if !ok {
		return nil, false
	}
	return cloneOrder(ord), true
}

func (e *Engine) GetOrderByMerchantNo(merchantOrderNo string) (*RechargeOrder, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	target := strings.TrimSpace(merchantOrderNo)
	if target == "" {
		return nil, false
	}
	for _, ord := range e.data.Orders {
		if ord.MerchantOrderNo == target {
			return cloneOrder(ord), true
		}
	}
	return nil, false
}

func (e *Engine) AttachOrderCheckout(orderID, configID string, configVersion int64, checkoutMode, payCodeURL string, expiresAt time.Time) (*RechargeOrder, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ord, ok := e.data.Orders[orderID]
	if !ok {
		return nil, errors.New("充值订单不存在")
	}
	ord.ProviderConfigID = configID
	ord.ProviderConfigVersion = configVersion
	ord.CheckoutMode = checkoutMode
	ord.PayCodeURL = payCodeURL
	if !expiresAt.IsZero() {
		expCopy := expiresAt
		ord.ExpiresAt = &expCopy
	}
	_ = e.saveLocked()
	return cloneOrder(ord), nil
}

func (e *Engine) MarkOrderCreateFailed(orderID, reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ord, ok := e.data.Orders[orderID]; ok && ord.Status == "pending" {
		ord.Status = "create_failed"
		ord.LastError = reason
		_ = e.saveLocked()
	}
}

func cloneOrder(o *RechargeOrder) *RechargeOrder {
	raw, _ := json.Marshal(o)
	var cp RechargeOrder
	_ = json.Unmarshal(raw, &cp)
	return &cp
}

// ConfirmPaymentCallback processes verified payment gateway callbacks idempotently.
func (e *Engine) ConfirmPaymentCallback(orderID, providerTradeNo string) (*RechargeOrder, *UserMembershipState, error) {
	var postNotify func()
	defer func() {
		if postNotify != nil {
			postNotify()
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()

	order, ok := e.data.Orders[orderID]
	if !ok {
		return nil, nil, errors.New("充值订单不存在")
	}
	if order.Provider == ManualProvider {
		return nil, nil, errors.New("人工充值需管理员核实")
	}
	providerTradeNo = strings.TrimSpace(providerTradeNo)
	if order.Status == "credited" {
		// Idempotent replay safety: never double-credit!
		return cloneOrder(order), cloneUser(e.data.Users[order.UserID]), nil
	}
	if order.Status != "pending" {
		return nil, nil, fmt.Errorf("订单当前状态不可入账: %s", order.Status)
	}

	return e.creditLocked(cloneOrder(order), providerTradeNo, &postNotify)
}

// creditLocked is shared by verified gateway payments and manual reviews.
// Stage account changes and publish the observer only after the snapshot is durable.
func (e *Engine) creditLocked(order *RechargeOrder, providerTradeNo string, postNotify *func()) (_ *RechargeOrder, _ *UserMembershipState, err error) {
	if providerTradeNo == "" {
		return nil, nil, errors.New("缺少外部流水号")
	}
	if e.tradeOwnerLocked(receiptChannel(order), providerTradeNo) != nil {
		return nil, nil, errors.New("此渠道流水号已入账")
	}
	oldOrder, oldUser, oldTeam := e.data.Orders[order.ID], e.data.Users[order.UserID], e.data.Teams[order.TargetTeamID]
	ledgerLen, teamLen := len(e.data.Ledgers), len(e.data.TeamLedgers)
	if order.TargetTeamID != "" {
		if oldTeam == nil {
			return nil, nil, errors.New("充值小组不存在")
		}
		team := *oldTeam
		team.Lots = make([]*CreditLot, len(oldTeam.Lots))
		for i, l := range oldTeam.Lots {
			if l != nil {
				lot := *l
				team.Lots[i] = &lot
			}
		}
		e.data.Teams[order.TargetTeamID] = &team
	}
	if oldUser != nil {
		e.data.Users[order.UserID] = cloneUser(oldUser)
	}
	e.data.Orders[order.ID] = order
	defer func() {
		if err == nil {
			return
		}
		if oldOrder == nil {
			delete(e.data.Orders, order.ID)
		} else {
			e.data.Orders[order.ID] = oldOrder
		}
		if oldUser == nil {
			delete(e.data.Users, order.UserID)
		} else {
			e.data.Users[order.UserID] = oldUser
		}
		if oldTeam != nil {
			e.data.Teams[order.TargetTeamID] = oldTeam
		}
		e.data.Ledgers = e.data.Ledgers[:ledgerLen]
		e.data.TeamLedgers = e.data.TeamLedgers[:teamLen]
	}()
	u := e.getOrCreateUserLocked(order.UserID)
	now := e.now()
	order.Status = "credited"
	order.ProviderTradeNo = providerTradeNo
	order.CreditedAt = &now

	// Legacy orders predate SKU duration snapshots.
	days := e.plans[PlanTier(order.PlanID)].DurationDays
	if order.ProductSnapshot != nil {
		days = order.ProductSnapshot.DurationDays
	}
	var packExpiry *time.Time
	if order.PlanID == "" && days > 0 {
		exp := now.Add(time.Duration(days) * 24 * time.Hour)
		packExpiry = &exp
	}

	// Direct Team Shared Pool recharge when TargetTeamID is set (and team still exists)
	if strings.TrimSpace(order.TargetTeamID) != "" {
		if team, tOk := e.data.Teams[strings.TrimSpace(order.TargetTeamID)]; tOk && team != nil {
			lotExp := packExpiry
			bucket := BucketTopup
			if order.PlanID != "" {
				tier := PlanTier(order.PlanID)
				if plan, pOk := e.plans[tier]; pOk {
					exp := now.Add(time.Duration(days) * 24 * time.Hour)
					lotExp = &exp
					bucket = BucketSubscription
					if plan.DiscountBps > 0 && (team.DiscountBps <= 0 || plan.DiscountBps < team.DiscountBps) {
						team.DiscountBps = plan.DiscountBps
					}
				}
			}
			team.Lots = append(team.Lots, &CreditLot{
				ID:              newID("tlot"),
				Bucket:          bucket,
				InitialMicros:   order.GrantMicros,
				RemainingMicros: order.GrantMicros,
				ExpiresAt:       lotExp,
				SourceNote:      order.ProductName,
				CreatedAt:       now,
			})
			if order.BonusFen > 0 {
				team.GiftBalanceFen += order.BonusFen
			}
			team.TotalRechargedMicros += order.GrantMicros
			e.recomputeTeamBalancesLocked(team, now)
			team.Version++
			team.UpdatedAt = now

			note := fmt.Sprintf("小组资金池充值【%s】到账 %d 积分", order.ProductName, order.GrantMicros/MicrocreditScale)
			if order.BonusFen > 0 {
				note += fmt.Sprintf(" + 赠金 ¥%.2f", float64(order.BonusFen)/100.0)
			}
			e.appendTeamLedgerLocked(team, u.UserID, u.DisplayName, "recharge", order.GrantMicros, order.BonusFen, "team_recharge", order.MerchantOrderNo, note, now)
			e.appendLedgerWithTeamLocked(u, "team_recharge", 0, order.GrantMicros, team.ID, team.Name, "team_recharge", order.MerchantOrderNo, note)
			e.data.Ledgers[len(e.data.Ledgers)-1].attachReceipt(order)
			u.Version++
			u.UpdatedAt = now
			if err := e.saveLocked(); err != nil {
				return nil, nil, err
			}
			if obs := e.spendObserver; obs != nil {
				ev := SpendEvent{
					UserID:             order.UserID,
					EventType:          "topup",
					Scene:              "team_recharge",
					ReferenceID:        "mem_order_" + order.MerchantOrderNo,
					PointsMicros:       order.GrantMicros,
					AmountFen:          order.AmountFen,
					BalanceAfterMicros: u.TotalAvailableMicros(),
					Note:               note,
					OccurredAt:         now,
				}
				*postNotify = func() { obs(ev) }
			}
			return cloneOrder(order), cloneUser(u), nil
		}
	}

	scene := "points_recharge"
	if order.PlanID != "" {
		scene = "membership_purchase"
		tier := PlanTier(order.PlanID)
		plan, exists := e.plans[tier]
		if !exists {
			return nil, nil, fmt.Errorf("未知的会员等级: %s", order.PlanID)
		}
		base := now
		if u.PaidTier == tier && u.PaidTierExpiresAt != nil && u.PaidTierExpiresAt.After(now) {
			base = *u.PaidTierExpiresAt
		} else if u.TierSourceLicenseCode == "" && u.CurrentTier == tier && u.TierExpiresAt != nil && u.TierExpiresAt.After(now) {
			base = *u.TierExpiresAt
		}
		exp := base.Add(time.Duration(days) * 24 * time.Hour)
		u.PaidTier = tier
		u.PaidTierExpiresAt = &exp
		u.CurrentTier = tier
		u.TierExpiresAt = &exp
		u.TierSourceLicenseCode = ""
		u.Lots = append(u.Lots, &CreditLot{
			SourceOrderID:   order.ID,
			ID:              newID("lot"),
			Bucket:          BucketSubscription,
			InitialMicros:   order.GrantMicros,
			RemainingMicros: order.GrantMicros,
			ExpiresAt:       &exp,
			SourceNote:      order.ProductName,
			CreatedAt:       now,
		})
		if order.BonusFen > 0 {
			u.GiftBalanceFen += order.BonusFen
		}
		e.recomputeBalancesLocked(u)
		note := fmt.Sprintf("开通/续费【%s】到账 %d 会员积分", plan.Name, order.GrantMicros/MicrocreditScale)
		if order.BonusFen > 0 {
			note += fmt.Sprintf(" + 赠金 ¥%.2f", float64(order.BonusFen)/100.0)
		}
		e.appendLedgerFullLocked(u, "grant_sub", order.GrantMicros, order.BonusFen, order.ClientChannel, "membership_purchase", order.MerchantOrderNo, note)
	} else {
		u.Lots = append(u.Lots, &CreditLot{
			SourceOrderID:   order.ID,
			ID:              newID("lot"),
			Bucket:          BucketTopup,
			InitialMicros:   order.GrantMicros,
			RemainingMicros: order.GrantMicros,
			ExpiresAt:       packExpiry,
			SourceNote:      order.ProductName,
			CreatedAt:       now,
		})
		if order.BonusFen > 0 {
			u.GiftBalanceFen += order.BonusFen
		}
		e.recomputeBalancesLocked(u)
		note := fmt.Sprintf("充值【%s】到账 %d 积分", order.ProductName, order.GrantMicros/MicrocreditScale)
		if order.BonusFen > 0 {
			note += fmt.Sprintf(" + 赠金 ¥%.2f", float64(order.BonusFen)/100.0)
		}
		e.appendLedgerFullLocked(u, "topup", order.GrantMicros, order.BonusFen, order.ClientChannel, "points_recharge", order.MerchantOrderNo, note)
	}
	e.data.Ledgers[len(e.data.Ledgers)-1].attachReceipt(order)

	u.Version++
	u.UpdatedAt = now
	if err := e.saveLocked(); err != nil {
		return nil, nil, err
	}
	if obs := e.spendObserver; obs != nil {
		ev := SpendEvent{
			UserID:             order.UserID,
			EventType:          "topup",
			Scene:              scene,
			ReferenceID:        "mem_order_" + order.MerchantOrderNo,
			PointsMicros:       order.GrantMicros,
			AmountFen:          order.AmountFen,
			BalanceAfterMicros: u.TotalAvailableMicros(),
			Note:               fmt.Sprintf("充值到账【%s】¥%.2f", order.ProductName, float64(order.AmountFen)/100.0),
			OccurredAt:         now,
		}
		*postNotify = func() { obs(ev) }
	}
	return cloneOrder(order), cloneUser(u), nil
}

func (e *Engine) GenerateRedeemCode(points int64, planID, note string) (string, *RedeemCard, error) {
	if points <= 0 && planID == "" {
		return "", nil, errors.New("卡密必须包含积分或会员等级")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	raw := fmt.Sprintf("HH6-%s-%s", strings.ToUpper(newID("")[:4]), strings.ToUpper(newID("")[:4]))
	hash := hashCode(raw)
	card := &RedeemCard{
		CodeHash:    hash,
		CodePreview: raw[:4] + "****" + raw[len(raw)-4:],
		Points:      points,
		PlanID:      planID,
		Note:        note,
		CreatedAt:   time.Now(),
	}
	e.data.RedeemCards[hash] = card
	_ = e.saveLocked()
	return raw, card, nil
}

func (e *Engine) Redeem(userID, rawCode string) (*UserMembershipState, int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	clean := strings.ToUpper(strings.TrimSpace(rawCode))
	hash := hashCode(clean)
	card, ok := e.data.RedeemCards[hash]
	if !ok {
		return nil, 0, errors.New("兑换码无效或不存在")
	}
	if card.RedeemedAt != nil {
		return nil, 0, errors.New("该兑换码已被使用")
	}
	now := time.Now()
	card.RedeemedBy = userID
	card.RedeemedAt = &now

	u := e.getOrCreateUserLocked(userID)
	grantMicros := card.Points * MicrocreditScale
	if card.PlanID != "" {
		tier := PlanTier(card.PlanID)
		if plan, exists := e.plans[tier]; exists {
			exp := now.Add(time.Duration(plan.DurationDays) * 24 * time.Hour)
			u.PaidTier = tier
			u.PaidTierExpiresAt = &exp
			u.CurrentTier = tier
			u.TierExpiresAt = &exp
			u.TierSourceLicenseCode = ""
		}
	}
	if grantMicros > 0 {
		u.Lots = append(u.Lots, &CreditLot{
			ID:              newID("lot"),
			Bucket:          BucketTopup,
			InitialMicros:   grantMicros,
			RemainingMicros: grantMicros,
			ExpiresAt:       nil,
			SourceNote:      "卡密兑换: " + card.CodePreview,
			CreatedAt:       now,
		})
	}
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now
	e.appendLedgerLocked(u, "redeem", grantMicros, "redeem_code", card.CodePreview,
		fmt.Sprintf("卡密兑换成功 (+%d 永久积分)", card.Points))
	_ = e.saveLocked()
	return cloneUser(u), grantMicros, nil
}

func (e *Engine) GetUserPlan(userID string) MembershipPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	e.purgeExpiredLotsLocked(u, now)
	plan, _ := e.effectivePlanForUserLocked(u, now)
	return plan
}

// HasPaidEntitlement checks whether userID holds an INDEPENDENT paid membership tier
// (from real payment orders, non-license redeem cards, or verified non-free OfflineLease)
// or genuine independent paid Topup credits (excluding any credits attached to a HHCODE license).
func (e *Engine) HasPaidEntitlement(userID string) (bool, string) {
	if strings.TrimSpace(userID) == "" {
		return false, ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	e.purgeExpiredLotsLocked(u, now)

	if trialActiveAt(u, now) {
		return true, "first_month_trial"
	}

	if u.PaidTier != "" && u.PaidTier != TierFree {
		return true, string(u.PaidTier)
	}
	if strings.TrimSpace(u.TierSourceLicenseCode) == "" && u.CurrentTier != "" && u.CurrentTier != TierFree {
		return true, string(u.CurrentTier)
	}
	if activeLease := e.activeValidOfflineLeaseLocked(u, now); activeLease != nil &&
		activeLease.Tier != "" && activeLease.Tier != TierFree {
		return true, string(activeLease.Tier)
	}

	var independentTopupMicros int64
	for _, lot := range u.Lots {
		if lot.Bucket == BucketTopup && lot.RemainingMicros > 0 && strings.TrimSpace(lot.SourceLicenseCode) == "" {
			independentTopupMicros += lot.RemainingMicros
		}
	}
	if independentTopupMicros > 0 {
		return true, "topup_credits"
	}
	return false, ""
}

// GrantLicenseBenefits awards optional machine-bound membership tier and/or points tagged with sourceLicenseCode.
// These benefits never qualify as multi-machine independent HasPaidEntitlement and are reclaimed upon Unbind/Revoke.
func (e *Engine) GrantLicenseBenefits(userID, licenseCode, codePreview, grantTier string, grantPoints int64, durationDays int) *UserMembershipState {
	cleanCode := strings.ToUpper(strings.TrimSpace(licenseCode))
	if strings.TrimSpace(userID) == "" || cleanCode == "" || (grantPoints <= 0 && strings.TrimSpace(grantTier) == "") {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	e.purgeExpiredLotsLocked(u, now)

	var lotExpiresAt *time.Time
	if durationDays > 0 {
		exp := now.Add(time.Duration(durationDays) * 24 * time.Hour)
		lotExpiresAt = &exp
	}

	rawTier := strings.ToLower(strings.TrimSpace(grantTier))
	var resolvedTier PlanTier
	switch rawTier {
	case "pro", "pro_monthly":
		resolvedTier = TierProMonth
	case "pro_yearly":
		resolvedTier = TierProYear
	case "studio", "enterprise", "studio_flagship":
		resolvedTier = TierStudioPro
	default:
		resolvedTier = PlanTier(rawTier)
	}
	if plan, exists := e.plans[resolvedTier]; exists && resolvedTier != TierFree {
		days := durationDays
		if days <= 0 {
			days = plan.DurationDays
		}
		exp := now.Add(time.Duration(days) * 24 * time.Hour)
		// Only set CurrentTier from license if user doesn't already hold an equal/higher independent PaidTier
		if u.PaidTier == "" || u.PaidTier == TierFree || tierRank(resolvedTier) > tierRank(u.PaidTier) {
			u.CurrentTier = resolvedTier
			u.TierExpiresAt = &exp
			u.TierSourceLicenseCode = cleanCode
		}
	}

	grantMicros := grantPoints * MicrocreditScale
	if grantMicros > 0 {
		u.Lots = append(u.Lots, &CreditLot{
			ID:                newID("lot"),
			Bucket:            BucketTopup,
			InitialMicros:     grantMicros,
			RemainingMicros:   grantMicros,
			ExpiresAt:         lotExpiresAt,
			SourceLicenseCode: cleanCode,
			SourceNote:        "一机一码随码权益: " + codePreview,
			CreatedAt:         now,
		})
	}
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now
	e.appendLedgerLocked(u, "redeem", grantMicros, "license_activate", codePreview,
		fmt.Sprintf("一机一码激活附赠入账 (+%d 积分, 等级=%s)", grantPoints, defaultTierStr(string(resolvedTier))))
	_ = e.saveLocked()
	return cloneUser(u)
}

// RevokeLicenseBenefits reclaims any unconsumed credits and tier attached to licenseCode upon Unbind or Revoke,
// returning the integer number of unconsumed whole points reclaimed.
func (e *Engine) RevokeLicenseBenefits(userID, licenseCode, reason string) int64 {
	cleanCode := strings.ToUpper(strings.TrimSpace(licenseCode))
	if strings.TrimSpace(userID) == "" || cleanCode == "" {
		return 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	u, exists := e.data.Users[userID]
	if !exists || u == nil {
		return 0
	}
	now := e.now()
	e.purgeExpiredLotsLocked(u, now)

	var reclaimedMicros int64
	for _, lot := range u.Lots {
		if lot.RemainingMicros > 0 && strings.EqualFold(strings.TrimSpace(lot.SourceLicenseCode), cleanCode) {
			reclaimedMicros += lot.RemainingMicros
			lot.RemainingMicros = 0
		}
	}

	tierReverted := false
	if strings.EqualFold(strings.TrimSpace(u.TierSourceLicenseCode), cleanCode) {
		tierReverted = true
		u.TierSourceLicenseCode = ""
		if u.PaidTier != "" && u.PaidTier != TierFree && (u.PaidTierExpiresAt == nil || now.Before(*u.PaidTierExpiresAt)) {
			u.CurrentTier = u.PaidTier
			u.TierExpiresAt = u.PaidTierExpiresAt
		} else {
			u.CurrentTier = TierFree
			u.TierExpiresAt = nil
		}
	}

	if reclaimedMicros > 0 || tierReverted {
		e.recomputeBalancesLocked(u)
		u.Version++
		u.UpdatedAt = now
		e.appendLedgerLocked(u, "revoke_license", -reclaimedMicros, "license_unbind", cleanCode,
			fmt.Sprintf("一机一码解绑/吊销回收随码权益 (%s)", defaultTierStr(reason)))
		_ = e.saveLocked()
	}
	return reclaimedMicros / MicrocreditScale
}

func defaultTierStr(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}

// CalculateCharge quotes the exact platform credit charge (in microcredits) and discount bps for an invocation.
// Security P0-02: Global u.BYOKModeEnabled NEVER waives system channel charges; zero-credit waiver ONLY applies
// when the caller explicitly routes to a server-verified private user BYOK channel (byokChannel == true).
func (e *Engine) CalculateCharge(userID, scene string, customBaseMicros int64, byokChannel bool) (baseMicros int64, requiredMicros int64, discountBps int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.getOrCreateUserLocked(userID)
	now := e.now()
	e.purgeExpiredLotsLocked(u, now)
	return e.calculateChargeLocked(u, now, scene, customBaseMicros, byokChannel)
}

func (e *Engine) hydrateScenePricingLocked() {
	merged := defaultScenePricingPoints()
	for k, pts := range e.data.ScenePricing {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		if pts < 0 {
			pts = 0
		}
		merged[cleanKey] = pts
	}
	e.data.ScenePricing = merged
	if e.scenePricing == nil {
		e.scenePricing = make(map[string]int64, len(merged))
	}
	for k, pts := range merged {
		e.scenePricing[k] = pts * MicrocreditScale
	}
}

// GetScenePrice returns the configured integer credit points for a scene (0 if free, 5 default if unknown).
func (e *Engine) GetScenePrice(scene string) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := strings.TrimSpace(scene)
	if micros, exists := e.scenePricing[key]; exists {
		return micros / MicrocreditScale
	}
	return 5
}

// GetScenePricingMap returns a copy of all configured scene prices in integer credit points.
func (e *Engine) GetScenePricingMap() map[string]int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hydrateScenePricingLocked()
	out := make(map[string]int64, len(e.data.ScenePricing))
	for k, v := range e.data.ScenePricing {
		out[k] = v
	}
	return out
}

// GetScenePricingList returns all built-in + custom operation credit cost entries in stable UI display order.
func (e *Engine) GetScenePricingList() []ScenePricingItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hydrateScenePricingLocked()

	seen := make(map[string]bool, len(e.data.ScenePricing))
	items := make([]ScenePricingItem, 0, len(e.data.ScenePricing))
	for _, sp := range builtinSceneSpecs {
		pts := e.data.ScenePricing[sp.Scene]
		items = append(items, ScenePricingItem{
			Scene:         sp.Scene,
			Label:         sp.Label,
			Category:      sp.Category,
			Points:        pts,
			Micros:        pts * MicrocreditScale,
			DefaultPoints: sp.DefaultPoints,
			Description:   sp.Description,
		})
		seen[sp.Scene] = true
	}

	var extraKeys []string
	for k := range e.data.ScenePricing {
		if !seen[k] {
			extraKeys = append(extraKeys, k)
		}
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		pts := e.data.ScenePricing[k]
		items = append(items, ScenePricingItem{
			Scene:         k,
			Label:         k,
			Category:      "自定义操作",
			Points:        pts,
			Micros:        pts * MicrocreditScale,
			DefaultPoints: pts,
		})
	}
	return items
}

// UpdateScenePricing updates one or more per-operation credit point costs and saves atomically to membership_ledger_v6.json.
func (e *Engine) UpdateScenePricing(updates map[string]int64) error {
	if len(updates) == 0 {
		return errors.New("请提供至少一项要更新的操作积分单价")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hydrateScenePricingLocked()

	for rawKey, pts := range updates {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		if pts < 0 || pts > 1_000_000 {
			return fmt.Errorf("操作 [%s] 的积分单价必须在 0 ~ 1000000 之间（收到 %d）", key, pts)
		}
		e.data.ScenePricing[key] = pts
		e.scenePricing[key] = pts * MicrocreditScale
	}
	return e.saveLocked()
}

func (e *Engine) calculateChargeLocked(u *UserMembershipState, now time.Time, scene string, customBaseMicros int64, byokChannel bool) (baseMicros int64, requiredMicros int64, discountBps int64) {
	if e.freeFlag.Free() {
		return 0, 0, 10000
	}
	base := customBaseMicros
	if base <= 0 {
		if configured, exists := e.scenePricing[scene]; exists {
			base = configured
		} else {
			base = 5 * MicrocreditScale
		}
	}

	plan, _ := e.effectivePlanForUserLocked(u, now)
	discountBps = plan.DiscountBps
	if discountBps <= 0 {
		discountBps = 10000
	}

	if base == 0 {
		return 0, 0, discountBps
	}

	// Security P0-02: NEVER waive platform credits based on global u.BYOKModeEnabled!
	// Only an explicit per-invocation verified private BYOK channel (byokChannel == true) is exempt.
	if byokChannel {
		return base, 0, discountBps
	}
	return base, DiscountedMicros(base, discountBps), discountBps
}

// ReserveCredits freezes credits BEFORE dispatching an AI/tool job on platform/system channels.
// Deduction priority: 1) Soonest-expiring Subscription bucket -> 2) Oldest Permanent Topup bucket.
func (e *Engine) ReserveCredits(userID, scene, idempotencyKey string, customBaseMicros int64) (*BillingReservation, error) {
	return e.ReserveCreditsForChannel(userID, scene, idempotencyKey, customBaseMicros, false)
}

// ReserveCreditsForChannel freezes credits like ReserveCredits, supporting automatic TeamGroup shared pool deduction
// (subject to unified leader's daily/monthly/total caps & member enable switch) or personal wallet deduction.
func (e *Engine) ReserveCreditsForChannel(userID, scene, idempotencyKey string, customBaseMicros int64, byokChannel bool) (*BillingReservation, error) {
	return e.ReserveCreditsWithTeam(userID, "", scene, idempotencyKey, customBaseMicros, byokChannel)
}

// ReserveCreditsWithTeam freezes credits with optional explicitTeamID override.
func (e *Engine) ReserveCreditsWithTeam(userID, explicitTeamID, scene, idempotencyKey string, customBaseMicros int64, byokChannel bool) (*BillingReservation, error) {
	return e.ReserveForApp("toolbox", userID, explicitTeamID, scene, idempotencyKey, customBaseMicros, byokChannel)
}

// ReserveForApp records a service-assigned origin. Wallet selection and idempotency stay account-wide.
func (e *Engine) ReserveForApp(appID, userID, explicitTeamID, scene, idempotencyKey string, customBaseMicros int64, byokChannel bool) (*BillingReservation, error) {
	if appID == "" {
		return nil, errors.New("missing application")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()

	if idempotencyKey != "" {
		for _, r := range e.data.Reservations {
			if r.UserID == userID && r.IdempotencyKey == idempotencyKey {
				if r.AppID != "" && r.AppID != appID {
					return nil, errors.New("reservation belongs to another application")
				}
				return cloneReservation(r), nil
			}
		}
	}

	u := e.getOrCreateUserLocked(userID)
	now := e.now()
	e.purgeExpiredLotsLocked(u, now)

	// Resolve whether this call should deduct from a TeamGroup shared pool first
	if !byokChannel {
		pref := strings.ToLower(strings.TrimSpace(u.BillingPreference))
		if pref == "" {
			pref = BillingPrefTeamFirst
		}
		targetTeamID := strings.TrimSpace(explicitTeamID)
		if targetTeamID == "" && pref != BillingPrefPersonalOnly {
			targetTeamID = strings.TrimSpace(u.ActiveTeamID)
		}

		if targetTeamID != "" {
			team := e.data.Teams[targetTeamID]
			if team != nil && team.Members[u.UserID] != nil {
				teamRes, teamErr := e.tryReserveFromTeamLocked(u, team, appID, scene, idempotencyKey, customBaseMicros, now)
				if teamErr == nil {
					return teamRes, nil
				}
				// If caller explicitly specified teamId, or user selected team_only, or personal balance cannot cover charge, return exact team quota/pool error!
				_, reqPersonal, _ := e.calculateChargeLocked(u, now, scene, customBaseMicros, false)
				if strings.TrimSpace(explicitTeamID) != "" || pref == BillingPrefTeamOnly || u.TotalAvailableMicros() < reqPersonal {
					return nil, teamErr
				}
			} else if strings.TrimSpace(explicitTeamID) != "" || pref == BillingPrefTeamOnly {
				if team == nil {
					return nil, ErrTeamNotFound
				}
				return nil, ErrTeamMemberMissing
			}
		} else if pref == BillingPrefTeamOnly {
			return nil, errors.New("当前扣费模式设为「仅扣小组算力池」，但尚未加入任何有效小组")
		}
	}

	base, required, discountBps := e.calculateChargeLocked(u, now, scene, customBaseMicros, byokChannel)

	if u.TotalAvailableMicros() < required {
		return nil, fmt.Errorf("积分余额不足（需要 %.2f 积分，当前可用 %.2f 积分），请前往充值中心充值或联系小组统一负责人分配团队算力",
			float64(required)/float64(MicrocreditScale),
			float64(u.TotalAvailableMicros())/float64(MicrocreditScale))
	}

	allocs, _ := allocatePersonal(u, required)
	u.ReservedMicros += required
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now

	res := &BillingReservation{
		AppID:          appID,
		ID:             newID("res"),
		UserID:         userID,
		AccountScope:   AccountScopePersonal,
		IdempotencyKey: idempotencyKey,
		Scene:          scene,
		BaseMicros:     base,
		DiscountBps:    discountBps,
		ReservedMicros: required,
		Allocations:    allocs,
		Status:         ReservationActive,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	e.data.Reservations[res.ID] = res
	ledgerNote := fmt.Sprintf("任务预冻结 [%s] (官方通道 · 会员折扣 %.1f折)", scene, float64(discountBps)/1000.0)
	if byokChannel {
		ledgerNote = fmt.Sprintf("任务预冻结 [%s] (已验证专用通道)", scene)
	}
	e.appendLedgerLocked(u, "reserve", -required, scene, res.ID, ledgerNote)
	_ = e.saveLocked()
	return cloneReservation(res), nil
}

func allocatePersonal(u *UserMembershipState, required int64) ([]LotAllocation, int64) {
	// Sort candidate lots: subscription lots ordered by earliest expiry first, then permanent topup lots FIFO.
	candidates := make([]*CreditLot, 0, len(u.Lots))
	for _, lot := range u.Lots {
		if lot.RemainingMicros > 0 {
			candidates = append(candidates, lot)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Bucket != b.Bucket {
			return a.Bucket == BucketSubscription
		}
		if a.ExpiresAt != nil && b.ExpiresAt != nil {
			return a.ExpiresAt.Before(*b.ExpiresAt)
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})

	remainingToFreeze := required
	var allocs []LotAllocation
	for _, lot := range candidates {
		if remainingToFreeze == 0 {
			break
		}
		take := lot.RemainingMicros
		if take > remainingToFreeze {
			take = remainingToFreeze
		}
		lot.RemainingMicros -= take
		remainingToFreeze -= take
		allocs = append(allocs, LotAllocation{
			LotID:  lot.ID,
			Bucket: lot.Bucket,
			Micros: take,
		})
	}

	return allocs, remainingToFreeze
}

// SettleReservation finalizes an active reservation with actual usage (<= reserved) and refunds any unused surplus.
func (e *Engine) SettleReservation(reservationID string, actualMicros int64) (*BillingReservation, *UserMembershipState, error) {
	return e.settleReservation(context.Background(), reservationID, actualMicros)
}

func (e *Engine) settleReservation(ctx context.Context, reservationID string, actualMicros int64) (*BillingReservation, *UserMembershipState, error) {
	var postNotify func()
	defer func() {
		if postNotify != nil {
			postNotify()
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()

	res, ok := e.data.Reservations[reservationID]
	if !ok {
		return nil, nil, errors.New("预授权记录不存在")
	}
	if e.boundCutLocked(res) {
		return nil, nil, ErrCutConflict
	}
	u := e.getOrCreateUserLocked(res.UserID)
	if res.Status == ReservationSettled {
		return cloneReservation(res), cloneUser(u), nil
	}
	if res.Status != ReservationActive {
		return nil, nil, fmt.Errorf("预授权当前状态无法结算: %s", res.Status)
	}
	if actualMicros < 0 || actualMicros > res.ReservedMicros {
		actualMicros = res.ReservedMicros
	}
	surplus := res.ReservedMicros - actualMicros
	now := e.now()

	if res.AccountScope == AccountScopeTeam && res.TeamID != "" {
		team := e.data.Teams[res.TeamID]
		if team != nil {
			if surplus > 0 {
				e.returnToTeamLotsLocked(team, res.Allocations, surplus, now)
			}
			team.PoolReservedMicros -= res.ReservedMicros
			if team.PoolReservedMicros < 0 {
				team.PoolReservedMicros = 0
			}
			team.TotalConsumedMicros += actualMicros
			e.recomputeTeamBalancesLocked(team, now)
			team.Version++
			team.UpdatedAt = now

			actorName := u.DisplayName
			if mem := team.Members[res.UserID]; mem != nil {
				e.rolloverMemberPeriodsLocked(mem, now)
				if mem.DisplayName != "" {
					actorName = mem.DisplayName
				}
				dKey, mKey := dayMonthKeys(now)
				if res.ReservedDayKey == "" || res.ReservedDayKey == dKey {
					mem.DailyReservedMicros -= res.ReservedMicros
					if mem.DailyReservedMicros < 0 {
						mem.DailyReservedMicros = 0
					}
					mem.DailyUsedMicros += actualMicros
				}
				if res.ReservedMonthKey == "" || res.ReservedMonthKey == mKey {
					mem.MonthlyReservedMicros -= res.ReservedMicros
					if mem.MonthlyReservedMicros < 0 {
						mem.MonthlyReservedMicros = 0
					}
					mem.MonthlyUsedMicros += actualMicros
				}
				mem.TotalReservedMicros -= res.ReservedMicros
				if mem.TotalReservedMicros < 0 {
					mem.TotalReservedMicros = 0
				}
				mem.TotalUsedMicros += actualMicros
				mem.UpdatedAt = now
			}

			note := fmt.Sprintf("小组算力结算完成 [%s] · 小组【%s】：实扣 %.2f 积分，退回小组池 %.2f 积分",
				res.Scene, team.Name, float64(actualMicros)/float64(MicrocreditScale), float64(surplus)/float64(MicrocreditScale))
			e.appendTeamLedgerLocked(team, res.UserID, actorName, "settle", surplus, 0, res.Scene, res.ID, note, now)
			e.appendLedgerWithTeamLocked(u, "team_settle", 0, surplus, team.ID, team.Name, res.Scene, res.ID, note)
		}
		res.SettledMicros = actualMicros
		res.RefundedMicros = surplus
		res.Status = ReservationSettled
		res.UpdatedAt = now
		u.Version++
		u.UpdatedAt = now
		_ = e.saveLocked()
		return cloneReservation(res), cloneUser(u), nil
	}

	if surplus > 0 {
		e.returnToLotsLocked(u, res.Allocations, surplus)
	}

	u.ReservedMicros -= res.ReservedMicros
	if u.ReservedMicros < 0 {
		u.ReservedMicros = 0
	}
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now

	res.SettledMicros = actualMicros
	res.RefundedMicros = surplus
	res.Status = ReservationSettled
	res.UpdatedAt = now

	e.appendLedgerLocked(u, "settle", surplus, res.Scene, res.ID,
		fmt.Sprintf("任务结算完成 [%s]：实扣 %.2f 积分，退回余量 %.2f 积分",
			res.Scene, float64(actualMicros)/float64(MicrocreditScale), float64(surplus)/float64(MicrocreditScale)))
	_ = e.saveLocked()
	if obs := e.spendObserver; obs != nil && actualMicros > 0 {
		ev := SpendEvent{
			Context:            ctx,
			UserID:             res.UserID,
			EventType:          "spend",
			Scene:              res.Scene,
			ReferenceID:        "mem_settle_" + res.ID,
			PointsMicros:       actualMicros,
			BalanceAfterMicros: u.TotalAvailableMicros(),
			Note: fmt.Sprintf("任务结算 [%s] 实扣 %.2f 积分",
				res.Scene, float64(actualMicros)/float64(MicrocreditScale)),
			OccurredAt: now,
		}
		postNotify = func() { obs(ev) }
	}
	return cloneReservation(res), cloneUser(u), nil
}

// RefundReservation rolls back 100% of frozen credits back to their original buckets on task error/cancel.
func (e *Engine) RefundReservation(reservationID, reason string) (*BillingReservation, *UserMembershipState, error) {
	return e.refundReservation(context.Background(), reservationID, reason)
}

func (e *Engine) refundReservation(ctx context.Context, reservationID, reason string) (*BillingReservation, *UserMembershipState, error) {
	var postNotify func()
	defer func() {
		if postNotify != nil {
			postNotify()
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()

	res, ok := e.data.Reservations[reservationID]
	if !ok {
		return nil, nil, errors.New("预授权记录不存在")
	}
	if e.boundCutLocked(res) {
		return nil, nil, ErrCutConflict
	}
	u := e.getOrCreateUserLocked(res.UserID)
	if res.Status == ReservationRefunded {
		return cloneReservation(res), cloneUser(u), nil
	}
	if res.Status != ReservationActive {
		return nil, nil, fmt.Errorf("预授权状态不可退回: %s", res.Status)
	}
	now := e.now()

	if res.AccountScope == AccountScopeTeam && res.TeamID != "" {
		team := e.data.Teams[res.TeamID]
		if team != nil {
			e.returnToTeamLotsLocked(team, res.Allocations, res.ReservedMicros, now)
			team.PoolReservedMicros -= res.ReservedMicros
			if team.PoolReservedMicros < 0 {
				team.PoolReservedMicros = 0
			}
			e.recomputeTeamBalancesLocked(team, now)
			team.Version++
			team.UpdatedAt = now

			actorName := u.DisplayName
			if mem := team.Members[res.UserID]; mem != nil {
				e.rolloverMemberPeriodsLocked(mem, now)
				if mem.DisplayName != "" {
					actorName = mem.DisplayName
				}
				dKey, mKey := dayMonthKeys(now)
				if res.ReservedDayKey == "" || res.ReservedDayKey == dKey {
					mem.DailyReservedMicros -= res.ReservedMicros
					if mem.DailyReservedMicros < 0 {
						mem.DailyReservedMicros = 0
					}
				}
				if res.ReservedMonthKey == "" || res.ReservedMonthKey == mKey {
					mem.MonthlyReservedMicros -= res.ReservedMicros
					if mem.MonthlyReservedMicros < 0 {
						mem.MonthlyReservedMicros = 0
					}
				}
				mem.TotalReservedMicros -= res.ReservedMicros
				if mem.TotalReservedMicros < 0 {
					mem.TotalReservedMicros = 0
				}
				mem.UpdatedAt = now
			}
			note := fmt.Sprintf("任务失败/取消退回小组算力池 [%s] · 小组【%s】: %s", res.Scene, team.Name, reason)
			e.appendTeamLedgerLocked(team, res.UserID, actorName, "refund", res.ReservedMicros, 0, res.Scene, res.ID, note, now)
			e.appendLedgerWithTeamLocked(u, "team_refund", 0, res.ReservedMicros, team.ID, team.Name, res.Scene, res.ID, note)
		}
		res.RefundedMicros = res.ReservedMicros
		res.Status = ReservationRefunded
		res.UpdatedAt = now
		u.Version++
		u.UpdatedAt = now
		_ = e.saveLocked()
		return cloneReservation(res), cloneUser(u), nil
	}

	e.returnToLotsLocked(u, res.Allocations, res.ReservedMicros)
	u.ReservedMicros -= res.ReservedMicros
	if u.ReservedMicros < 0 {
		u.ReservedMicros = 0
	}
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now

	res.RefundedMicros = res.ReservedMicros
	res.Status = ReservationRefunded
	res.UpdatedAt = now

	e.appendLedgerLocked(u, "refund", res.ReservedMicros, res.Scene, res.ID,
		fmt.Sprintf("任务失败/取消原路退回 [%s]: %s", res.Scene, reason))
	_ = e.saveLocked()
	if obs := e.spendObserver; obs != nil && res.ReservedMicros > 0 {
		ev := SpendEvent{
			Context:            ctx,
			UserID:             res.UserID,
			EventType:          "refund",
			Scene:              res.Scene,
			ReferenceID:        "mem_refund_" + res.ID,
			PointsMicros:       res.ReservedMicros,
			BalanceAfterMicros: u.TotalAvailableMicros(),
			Note:               fmt.Sprintf("任务退回 [%s]: %s", res.Scene, reason),
			OccurredAt:         now,
		}
		postNotify = func() { obs(ev) }
	}
	return cloneReservation(res), cloneUser(u), nil
}

func (e *Engine) returnToLotsLocked(u *UserMembershipState, allocs []LotAllocation, amount int64) {
	rem := amount
	// Return to permanent topup lots first when partial surplus is refunded so user retains longest-lived value!
	for i := len(allocs) - 1; i >= 0 && rem > 0; i-- {
		give := allocs[i].Micros
		if give > rem {
			give = rem
		}
		matched := false
		for _, lot := range u.Lots {
			if lot.ID == allocs[i].LotID {
				lot.RemainingMicros += give
				matched = true
				break
			}
		}
		if !matched {
			u.Lots = append(u.Lots, &CreditLot{
				ID:              newID("lot"),
				Bucket:          allocs[i].Bucket,
				InitialMicros:   give,
				RemainingMicros: give,
				SourceNote:      "预冻结冲正退回",
				CreatedAt:       time.Now(),
			})
		}
		rem -= give
	}
}

func expireTiers(u *UserMembershipState, now time.Time) bool {
	changed := false
	if u.PaidTier != "" && u.PaidTier != TierFree && u.PaidTierExpiresAt != nil && !now.Before(*u.PaidTierExpiresAt) {
		u.PaidTier = TierFree
		u.PaidTierExpiresAt = nil
		changed = true
	}
	if u.CurrentTier != TierFree && u.TierExpiresAt != nil && !now.Before(*u.TierExpiresAt) {
		u.TierSourceLicenseCode = ""
		if u.PaidTier != "" && u.PaidTier != TierFree {
			u.CurrentTier = u.PaidTier
			u.TierExpiresAt = u.PaidTierExpiresAt
		} else {
			u.CurrentTier = TierFree
			u.TierExpiresAt = nil
		}
		changed = true
	}
	return changed
}

func (e *Engine) purgeExpiredLotsLocked(u *UserMembershipState, now time.Time) {
	changed := expireTiers(u, now)
	for _, lot := range u.Lots {
		if lot.ExpiresAt != nil && now.After(*lot.ExpiresAt) && lot.RemainingMicros > 0 {
			lot.RemainingMicros = 0
			changed = true
		}
	}
	if changed {
		before := u.TotalAvailableMicros()
		e.recomputeBalancesLocked(u)
		if delta := u.TotalAvailableMicros() - before; delta != 0 {
			e.appendLedgerLocked(u, "expire", delta, "expiration", "", "积分批次到期")
		}
		_ = e.saveLocked()
	}
}

func (e *Engine) recomputeBalancesLocked(u *UserMembershipState) {
	var sub, topup int64
	for _, lot := range u.Lots {
		if lot.RemainingMicros <= 0 {
			continue
		}
		if lot.Bucket == BucketSubscription {
			sub += lot.RemainingMicros
		} else {
			topup += lot.RemainingMicros
		}
	}
	u.SubAvailableMicros = sub
	u.TopupAvailableMicros = topup
}

func (e *Engine) getOrCreateUserLocked(userID string) *UserMembershipState {
	if userID == "" {
		userID = "local-admin"
	}
	if u, ok := e.data.Users[userID]; ok {
		return u
	}
	now := time.Now()
	u := &UserMembershipState{
		UserID:      userID,
		DisplayName: userID,
		CurrentTier: TierFree,
		Version:     1,
		UpdatedAt:   now,
	}
	e.data.Users[userID] = u
	return u
}

func (e *Engine) appendLedgerLocked(u *UserMembershipState, entryType string, delta int64, scene, ref, note string) {
	e.appendLedgerFullLocked(u, entryType, delta, 0, "", scene, ref, note)
}

func (e *Engine) appendLedgerWithTeamLocked(u *UserMembershipState, entryType string, personalDelta, teamDelta int64, teamID, teamName, scene, ref, note string) {
	e.data.Ledgers = append(e.data.Ledgers, LedgerEntry{
		ID:              newID("led"),
		UserID:          u.UserID,
		AccountScope:    AccountScopeTeam,
		TeamID:          teamID,
		TeamName:        teamName,
		Type:            entryType,
		DeltaMicros:     personalDelta,
		TeamDeltaMicros: teamDelta,
		SubAfterMicros:  u.SubAvailableMicros,
		TopupAfterMicro: u.TopupAvailableMicros,
		ReservedAfter:   u.ReservedMicros,
		BonusFenAfter:   u.GiftBalanceFen,
		Scene:           scene,
		ReferenceID:     ref,
		Note:            note,
		CreatedAt:       e.now(),
	})
}

func (e *Engine) appendLedgerFullLocked(u *UserMembershipState, entryType string, deltaMicros, deltaBonusFen int64, clientChannel, scene, ref, note string) {
	e.data.Ledgers = append(e.data.Ledgers, LedgerEntry{
		ID:              newID("led"),
		UserID:          u.UserID,
		Posting:         e.postingLocked(u.UserID, entryType, deltaMicros, ref),
		AccountScope:    AccountScopePersonal,
		Type:            entryType,
		DeltaMicros:     deltaMicros,
		DeltaBonusFen:   deltaBonusFen,
		SubAfterMicros:  u.SubAvailableMicros,
		TopupAfterMicro: u.TopupAvailableMicros,
		ReservedAfter:   u.ReservedMicros,
		BonusFenAfter:   u.GiftBalanceFen,
		ClientChannel:   strings.TrimSpace(clientChannel),
		Scene:           scene,
		ReferenceID:     ref,
		Note:            note,
		CreatedAt:       e.now(),
	})
}

func (e *Engine) load() error {
	raw, err := os.ReadFile(e.storageFile)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &e.data)
}

func (e *Engine) saveLocked() error {
	raw, err := json.MarshalIndent(e.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.storageFile)
}

func cloneUser(u *UserMembershipState) *UserMembershipState {
	raw, _ := json.Marshal(u)
	var copyObj UserMembershipState
	_ = json.Unmarshal(raw, &copyObj)
	return &copyObj
}

func cloneReservation(r *BillingReservation) *BillingReservation {
	if r == nil {
		return nil
	}
	cp := *r
	if len(r.Allocations) > 0 {
		cp.Allocations = make([]LotAllocation, len(r.Allocations))
		copy(cp.Allocations, r.Allocations)
	}
	return &cp
}

func hashCode(s string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(s))))
	return hex.EncodeToString(sum[:])
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	if prefix == "" {
		return hex.EncodeToString(b)
	}
	return prefix + "_" + hex.EncodeToString(b)
}
