package yingce

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

type BillingMode string

const (
	// BillingModeSmartDual charges 0 credits on local_synth sandbox (before backend connects API),
	// and automatically enforces full multi-rule credit deduction once routed to a real upstream API channel.
	BillingModeSmartDual BillingMode = "sandbox_free_prod_paid"
	// BillingModeEnforced strictly pre-freezes and settles credits according to model/parameter rules on all tasks.
	BillingModeEnforced BillingMode = "enforced"
	// BillingModePreviewFree waives credit charges (0 points deducted) while still displaying quotes & logging usage.
	BillingModePreviewFree BillingMode = "preview_free"
	// BillingModeFlatPerNode charges a flat fixed credit rate per node category regardless of resolution/duration.
	BillingModeFlatPerNode BillingMode = "flat_per_node"
)

type NodeDisplayPolicy string

const (
	// NodeDisplayAllWithBadge displays all enabled node types & models, badging unconnected ones as sandbox preview.
	NodeDisplayAllWithBadge NodeDisplayPolicy = "show_all_with_badge"
	// NodeDisplayConnectedOnly exposes only node types & models backed by active upstream API channels.
	NodeDisplayConnectedOnly NodeDisplayPolicy = "connected_only"
)

type FlatNodeRates struct {
	TextPoints  int64 `json:"textPoints"`
	ImagePoints int64 `json:"imagePoints"`
	VideoPoints int64 `json:"videoPoints"`
	AudioPoints int64 `json:"audioPoints"`
}

// ModelPricingRule defines Yingce-style multi-dimensional credit billing rules for a model or wildcard category.
type ModelPricingRule struct {
	PriceUnit        string             `json:"priceUnit,omitempty"`
	ModelID          string             `json:"modelId"`
	Label            string             `json:"label"`
	Capability       Capability         `json:"capability"` // text | image | video | audio
	ProviderID       string             `json:"providerId,omitempty"`
	Enabled          bool               `json:"enabled"`
	BasePoints       float64            `json:"basePoints"`                 // Base points (per call, per 1K image, per 5s 720p video, or per 100 chars audio)
	UnitLabel        string             `json:"unitLabel,omitempty"`        // e.g. "次", "张 (1K基准)", "5秒 (720P基准)", "100字基准"
	BaseDurationSec  int                `json:"baseDurationSec,omitempty"`  // Video base duration in seconds (default 5)
	PerExtraSecPts   float64            `json:"perExtraSecPts,omitempty"`   // Optional explicit points per extra second; if 0, scales proportionally by duration/baseDuration
	ResMultipliers   map[string]float64 `json:"resMultipliers,omitempty"`   // e.g. {"720p":1.0, "1080p":1.6, "2k":2.2} or {"1k":1.0, "2k":1.5, "4k":2.5}
	ModeSurcharges   map[string]float64 `json:"modeSurcharges,omitempty"`   // e.g. {"t2v":0, "i2v_first":2, "flf_control":4, "multi_ref":5, "storyboard_split":2, "character_sheet":2}
	QualityMults     map[string]float64 `json:"qualityMults,omitempty"`     // e.g. {"fast":0.7, "standard":1.0, "hd":1.3, "master":1.5}
	AudioSyncPoints  float64            `json:"audioSyncPoints,omitempty"`  // Extra points when native audio sync (generateAudio) is enabled on video
	MultiRefPoints   float64            `json:"multiRefPoints,omitempty"`   // Extra points when >=2 reference images are wired into generation
	FreeCharsLimit   int                `json:"freeCharsLimit,omitempty"`   // Characters included in BasePoints (e.g. 16000 for text, 100 for TTS)
	ExtraCharsStep   int                `json:"extraCharsStep,omitempty"`   // Step size for extra characters (e.g. 16000 for text, 100 for TTS)
	ExtraCharsPoints float64            `json:"extraCharsPoints,omitempty"` // Extra points per ExtraCharsStep
	MaxPointsCap     float64            `json:"maxPointsCap,omitempty"`     // Safety ceiling per single task (0 = default 500)
	Description      string             `json:"description,omitempty"`
}

type PricingConfig struct {
	BillingMode       BillingMode        `json:"billingMode"`
	NodeDisplayPolicy NodeDisplayPolicy  `json:"nodeDisplayPolicy"`
	EnabledNodeKinds  map[string]bool    `json:"enabledNodeKinds"`
	FlatRates         FlatNodeRates      `json:"flatRates"`
	CategoryFallbacks []ModelPricingRule `json:"categoryFallbacks"`
	ModelRules        []ModelPricingRule `json:"modelRules"`
	CurrencyUnitName  string             `json:"currencyUnitName"`
	// HC-07：花花画布模型上下架与默认模型（站长后台「花花画布」页维护，经 huahua-sync 下发）
	CanvasDelisted      []string          `json:"canvasDelisted,omitempty"`      // 已下架的模型 modelKey（小写比较）
	CanvasDefaultModels map[string]string `json:"canvasDefaultModels,omitempty"` // 能力 image/video/audio/text → modelKey
	CanvasImageInput    map[string]bool   `json:"canvasImageInput,omitempty"`    // HC-13：站长明确设定的「支持图片输入」，modelKey（小写）→ 是否支持
	UpdatedBy           string            `json:"updatedBy,omitempty"`
	UpdatedAt           time.Time         `json:"updatedAt"`
}

type NodeConnectionStatus struct {
	Kind                  string     `json:"kind"`
	Label                 string     `json:"label"`
	Capability            Capability `json:"capability"`
	Enabled               bool       `json:"enabled"`
	Visible               bool       `json:"visible"`
	APIConnected          bool       `json:"apiConnected"`
	ExecutionMode         string     `json:"executionMode"` // "upstream" | "local_synth"
	StatusBadge           string     `json:"statusBadge"`
	ConnectedChannelCount int        `json:"connectedChannelCount"`
	ChannelNames          []string   `json:"channelNames,omitempty"`
	AvailableModelCount   int        `json:"availableModelCount"`
	RecommendedModel      string     `json:"recommendedModel"`
}

type CanvasModelSpec struct {
	ModelID        string           `json:"modelId"`
	Label          string           `json:"label"`
	Capability     Capability       `json:"capability"`
	ProviderID     string           `json:"providerId"`
	BasePoints     float64          `json:"basePoints"`
	UnitLabel      string           `json:"unitLabel"`
	Description    string           `json:"description,omitempty"`
	APIConnected   bool             `json:"apiConnected"`
	ExecutionMode  string           `json:"executionMode"` // "upstream" | "local_synth"
	StatusBadge    string           `json:"statusBadge"`
	ChannelIDs     []string         `json:"channelIds,omitempty"`
	ChannelNames   []string         `json:"channelNames,omitempty"`
	RateMultiplier float64          `json:"rateMultiplier"`
	Rule           ModelPricingRule `json:"rule"`
}

type CanvasNodesMatrix struct {
	ConnectionStage      string                 `json:"connectionStage"` // "before_api" | "partial_api" | "full_api"
	StageSummary         string                 `json:"stageSummary"`
	UpstreamChannelCount int                    `json:"upstreamChannelCount"`
	ConnectedCaps        map[string]bool        `json:"connectedCaps"`
	BillingMode          BillingMode            `json:"billingMode"`
	NodeDisplayPolicy    NodeDisplayPolicy      `json:"nodeDisplayPolicy"`
	Nodes                []NodeConnectionStatus `json:"nodes"`
	Models               []CanvasModelSpec      `json:"models"`
}

type QuoteInput struct {
	canvasChannel         bool    // set by the server only for shared Huahua models
	NodeKind              string  `json:"nodeKind"`
	SelectedModel         string  `json:"selectedModel"`
	GenMode               string  `json:"genMode,omitempty"`     // t2v | i2v_first | flf_control | multi_ref | storyboard_split | character_sheet | ref2img | voice_clone
	Resolution            string  `json:"resolution,omitempty"`  // 720p | 1080p | 1k | 2k | 4k
	Quality               string  `json:"quality,omitempty"`     // fast | standard | hd | master
	AspectRatio           string  `json:"aspectRatio,omitempty"` // 16:9 | 9:16 | 1:1 | 3:4 | 2.35:1
	ImageCount            int     `json:"imageCount,omitempty"`
	DurationSec           int     `json:"durationSec,omitempty"`
	GenerateAudio         bool    `json:"generateAudio,omitempty"`
	PromptChars           int     `json:"promptChars,omitempty"`
	RefImageCount         int     `json:"refImageCount,omitempty"`
	ExecutionMode         string  `json:"executionMode,omitempty"` // "upstream" | "local_synth"
	ChannelRateMultiplier float64 `json:"channelRateMultiplier,omitempty"`
	DiscountBps           int64   `json:"discountBps,omitempty"`  // 10000 = 100% (no discount), 8000 = 80%
	AccountScope          string  `json:"accountScope,omitempty"` // "team" | "personal"
}

type QuoteLineItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type PriceQuote struct {
	PriceUnit        string          `json:"priceUnit,omitempty"`
	NeedsDuration    bool            `json:"needsDuration,omitempty"`
	ModelID          string          `json:"modelId"`
	Capability       Capability      `json:"capability"`
	BillingMode      BillingMode     `json:"billingMode"`
	ExecutionMode    string          `json:"executionMode"`
	APIConnected     bool            `json:"apiConnected"`
	FormalPoints     float64         `json:"formalPoints"`
	FormalMicros     int64           `json:"formalMicros"`
	DiscountBps      int64           `json:"discountBps"`
	DiscountedPoints float64         `json:"discountedPoints"`
	DiscountedMicros int64           `json:"discountedMicros"`
	PayablePoints    float64         `json:"payablePoints"`
	PayableMicros    int64           `json:"payableMicros"`
	Waived           bool            `json:"waived"`
	WaivedReason     string          `json:"waivedReason,omitempty"`
	AccountScope     string          `json:"accountScope"`
	RuleSummary      string          `json:"ruleSummary"`
	LineItems        []QuoteLineItem `json:"lineItems"`
}

type PricingStore struct {
	mu          sync.RWMutex
	storageFile string
	config      PricingConfig
	onRaise     func()
}

func DefaultPricingConfig() PricingConfig {
	return PricingConfig{
		BillingMode:       BillingModeSmartDual,
		NodeDisplayPolicy: NodeDisplayAllWithBadge,
		CurrencyUnitName:  "积分",
		EnabledNodeKinds: map[string]bool{
			"script":     true,
			"character":  true,
			"scene":      true,
			"image":      true,
			"storyboard": true,
			"video":      true,
			"audio":      true,
		},
		FlatRates: FlatNodeRates{
			TextPoints:  2,
			ImagePoints: 6,
			VideoPoints: 15,
			AudioPoints: 5,
		},
		CategoryFallbacks: []ModelPricingRule{
			{
				ModelID:          "*text",
				Label:            "通用文本/剧本大模型默认规则",
				Capability:       CapabilityText,
				Enabled:          true,
				BasePoints:       2,
				UnitLabel:        "次",
				ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 2, "combat_choreo": 1},
				FreeCharsLimit:   16000,
				ExtraCharsStep:   16000,
				ExtraCharsPoints: 1,
				Description:      "新接入文本模型兜底规则：基础 2 积分/次，超 1.6 万字每 1.6 万字 +1 分，一键拆场 +2 分",
			},
			{
				ModelID:        "*image",
				Label:          "通用生图/角色/场景默认规则",
				Capability:     CapabilityImage,
				Enabled:        true,
				BasePoints:     6,
				UnitLabel:      "张 (1K基准)",
				ResMultipliers: map[string]float64{"1k": 1.0, "1024x1024": 1.0, "2k": 1.5, "4k": 2.5},
				ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 2, "character_sheet": 2},
				QualityMults:   map[string]float64{"fast": 0.8, "standard": 1.0, "hd": 1.25, "master": 1.5},
				MultiRefPoints: 2,
				Description:    "新接入图像模型兜底规则：1K 基准 6 积分/张，2K×1.5、4K×2.5，按出图张数累计",
			},
			{
				ModelID:         "*video",
				Label:           "通用分镜/视频生成默认规则",
				Capability:      CapabilityVideo,
				Enabled:         true,
				BasePoints:      15,
				UnitLabel:       "5秒 (720P基准)",
				BaseDurationSec: 5,
				ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.6, "2k": 2.2, "4k": 3.0},
				ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 4, "multi_ref": 5},
				QualityMults:    map[string]float64{"fast": 0.7, "standard": 1.0, "hd": 1.25, "master": 1.5},
				AudioSyncPoints: 5,
				Description:     "新接入视频模型兜底规则：5秒 720P 基准 15 积分，按时长线性折算，1080P×1.6，首尾帧+4分，音画同出+5分",
			},
			{
				ModelID:          "*audio",
				Label:            "通用配音/TTS/音效默认规则",
				Capability:       CapabilityAudio,
				Enabled:          true,
				BasePoints:       5,
				UnitLabel:        "100字基准",
				ModeSurcharges:   map[string]float64{"standard": 0, "emotion_pro": 1, "voice_clone": 2},
				FreeCharsLimit:   120,
				ExtraCharsStep:   100,
				ExtraCharsPoints: 2,
				Description:      "新接入音频模型兜底规则：120 字内 5 积分，超出每 100 字 +2 分，音色克隆 +2 分",
			},
		},
		ModelRules: defaultModelRules(),
		UpdatedAt:  time.Now(),
	}
}

func defaultModelRules() []ModelPricingRule {
	return []ModelPricingRule{
		// ==================== VIDEO / STORYBOARD MODELS ====================
		{
			ModelID:         "doubao-seedance-2.0",
			Label:           "Seedance 2.0 (豆包电影级生视频)",
			Capability:      CapabilityVideo,
			ProviderID:      "a6api-seedance-video",
			Enabled:         true,
			BasePoints:      15,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.6, "2k": 2.2},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 4, "multi_ref": 5},
			QualityMults:    map[string]float64{"fast": 0.75, "standard": 1.0, "master": 1.35},
			AudioSyncPoints: 5,
			Description:     "电影级打戏与运镜衔接：5秒720P=15分，10秒=30分，1080P×1.6，首尾帧+4分，音画同出+5分",
		},
		{
			ModelID:         "doubao-seedance-2.0-fast",
			Label:           "Seedance 2.0 Fast (极速分镜预演)",
			Capability:      CapabilityVideo,
			ProviderID:      "a6api-seedance-video",
			Enabled:         true,
			BasePoints:      10,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.5, "2k": 2.0},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 1, "flf_control": 3, "multi_ref": 3},
			QualityMults:    map[string]float64{"fast": 1.0, "standard": 1.0, "master": 1.25},
			AudioSyncPoints: 4,
			Description:     "高速低成本动态分镜预演：5秒720P=10分，10秒=20分，1080P=15分",
		},
		{
			ModelID:         "kling-v2-master",
			Label:           "可灵 Kling V2 Master (大师版)",
			Capability:      CapabilityVideo,
			ProviderID:      "kling-video",
			Enabled:         true,
			BasePoints:      20,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.6, "2k": 2.4},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 5, "multi_ref": 6},
			QualityMults:    map[string]float64{"standard": 1.0, "master": 1.3},
			AudioSyncPoints: 6,
			Description:     "超强人物一致性与大幅动作：5秒720P=20分，10秒=40分，首尾帧精准控制+5分",
		},
		{
			ModelID:         "jimeng-video-3.0",
			Label:           "即梦视频 3.0 (火山引擎)",
			Capability:      CapabilityVideo,
			ProviderID:      "volcengine-jimeng-video",
			Enabled:         true,
			BasePoints:      15,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.5, "2k": 2.1},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 4, "multi_ref": 4},
			AudioSyncPoints: 5,
			Description:     "国风古装短剧与细腻人物神态：5秒720P=15分，1080P×1.5",
		},
		{
			ModelID:         "MiniMax-Hailuo-02",
			Label:           "海螺 MiniMax Hailuo 02 / H3",
			Capability:      CapabilityVideo,
			ProviderID:      "minimax-video",
			Enabled:         true,
			BasePoints:      18,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.55, "2k": 2.2},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 4, "multi_ref": 5},
			AudioSyncPoints: 4,
			Description:     "导演级镜头语言与情绪表演：5秒720P=18分，音画联动+4分",
		},
		{
			ModelID:         "vidu-q1",
			Label:           "Vidu Q1 多主体参考生视频",
			Capability:      CapabilityVideo,
			ProviderID:      "vidu-video",
			Enabled:         true,
			BasePoints:      14,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.5, "2k": 2.0},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 1, "flf_control": 3, "multi_ref": 4},
			AudioSyncPoints: 4,
			Description:     "动漫漫剧多角色同框一致性：5秒720P=14分，多主体参考+4分",
		},
		{
			ModelID:         "wan2.1-t2v-plus",
			Label:           "通义万相 Wan 2.1 Plus",
			Capability:      CapabilityVideo,
			ProviderID:      "dashscope-wan-video",
			Enabled:         true,
			BasePoints:      12,
			UnitLabel:       "5秒 / 720P",
			BaseDurationSec: 5,
			ResMultipliers:  map[string]float64{"720p": 1.0, "1080p": 1.5},
			ModeSurcharges:  map[string]float64{"t2v": 0, "i2v_first": 2, "flf_control": 3},
			AudioSyncPoints: 4,
			Description:     "高性价比宽画幅物理动态镜头：5秒720P=12分，1080P=18分",
		},

		// ==================== IMAGE / CHARACTER / SCENE MODELS ====================
		{
			ModelID:        "gpt-image-1",
			Label:          "OpenAI GPT-Image-1 (高精构图与设定)",
			Capability:     CapabilityImage,
			ProviderID:     "openai-image",
			Enabled:        true,
			BasePoints:     6,
			UnitLabel:      "张 / 1K",
			ResMultipliers: map[string]float64{"1k": 1.0, "1024x1024": 1.0, "2k": 1.5, "4k": 2.5},
			ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 2, "character_sheet": 2},
			QualityMults:   map[string]float64{"standard": 1.0, "hd": 1.3, "master": 1.5},
			MultiRefPoints: 2,
			Description:    "复杂指令理解与海报文字排版：1K=6分/张，2K=9分/张，4K=15分/张，多参考融合+2分",
		},
		{
			ModelID:        "jimeng-image-3.0",
			Label:          "即梦图片 3.0 (角色三视图/场景设定)",
			Capability:     CapabilityImage,
			ProviderID:     "volcengine-jimeng-image",
			Enabled:        true,
			BasePoints:     6,
			UnitLabel:      "张 / 1K",
			ResMultipliers: map[string]float64{"1k": 1.0, "2k": 1.4, "4k": 2.2},
			ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 1, "character_sheet": 2},
			QualityMults:   map[string]float64{"standard": 1.0, "hd": 1.25, "master": 1.4},
			MultiRefPoints: 1,
			Description:    "国风漫剧角色三视图与场景原画：1K=6分/张，三视图设定模式+2分",
		},
		{
			ModelID:        "flux-1.1-pro",
			Label:          "BFL FLUX 1.1 Pro (电影概念质感)",
			Capability:     CapabilityImage,
			ProviderID:     "bfl-flux",
			Enabled:        true,
			BasePoints:     6,
			UnitLabel:      "张 / 1K",
			ResMultipliers: map[string]float64{"1k": 1.0, "2k": 1.5, "4k": 2.4},
			ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 2, "character_sheet": 2},
			QualityMults:   map[string]float64{"standard": 1.0, "hd": 1.3, "master": 1.5},
			Description:    "电影级写实光影与宏大场景气氛图：1K=6分/张，2K=9分/张",
		},
		{
			ModelID:        "qwen-image-plus",
			Label:          "通义千问图像 Plus (批量分镜底图)",
			Capability:     CapabilityImage,
			ProviderID:     "dashscope-qwen-image",
			Enabled:        true,
			BasePoints:     4,
			UnitLabel:      "张 / 1K",
			ResMultipliers: map[string]float64{"1k": 1.0, "2k": 1.5, "4k": 2.25},
			ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 1, "character_sheet": 1},
			Description:    "高性价比大批量分镜抽卡：1K=4分/张，4张连抽仅16分",
		},
		{
			ModelID:        "kling-image",
			Label:          "可灵图像 Kling Image V2",
			Capability:     CapabilityImage,
			ProviderID:     "kling-image",
			Enabled:        true,
			BasePoints:     5,
			UnitLabel:      "张 / 1K",
			ResMultipliers: map[string]float64{"1k": 1.0, "2k": 1.5, "4k": 2.2},
			ModeSurcharges: map[string]float64{"txt2img": 0, "ref2img": 2, "character_sheet": 2},
			Description:    "与可灵视频无缝衔接的首尾帧关键帧出图：1K=5分/张",
		},

		// ==================== SCRIPT / TEXT / STORYBOARD BREAKDOWN MODELS ====================
		{
			ModelID:          "gpt-4.1",
			Label:            "OpenAI GPT-4.1 (剧本拆场与总导演)",
			Capability:       CapabilityText,
			ProviderID:       "chat-completion",
			Enabled:          true,
			BasePoints:       2,
			UnitLabel:        "次",
			ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 2, "combat_choreo": 1},
			FreeCharsLimit:   16000,
			ExtraCharsStep:   16000,
			ExtraCharsPoints: 1,
			Description:      "精准结构化剧本拆解与分镜表生成：基础2分/次，一键拆解分镜流+2分",
		},
		{
			ModelID:          "deepseek-chat",
			Label:            "DeepSeek V3 (短剧爽点扩写与提示词)",
			Capability:       CapabilityText,
			ProviderID:       "deepseek-chat",
			Enabled:          true,
			BasePoints:       2,
			UnitLabel:        "次",
			ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 1, "combat_choreo": 1},
			FreeCharsLimit:   16000,
			ExtraCharsStep:   16000,
			ExtraCharsPoints: 1,
			Description:      "网文漫剧钩子台词与打戏动作编排主力：基础2分/次",
		},
		{
			ModelID:          "claude-sonnet-4-20250514",
			Label:            "Claude Sonnet 4 (长篇人物弧光与对白)",
			Capability:       CapabilityText,
			ProviderID:       "claude-api",
			Enabled:          true,
			BasePoints:       3,
			UnitLabel:        "次",
			ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 2, "combat_choreo": 2},
			FreeCharsLimit:   16000,
			ExtraCharsStep:   16000,
			ExtraCharsPoints: 1,
			Description:      "细腻文学级人物小传与多线剧本精修：基础3分/次",
		},
		{
			ModelID:          "gemini-2.5-pro",
			Label:            "Gemini 2.5 Pro (超长剧本全局统筹)",
			Capability:       CapabilityText,
			ProviderID:       "google-gemini-generate-content",
			Enabled:          true,
			BasePoints:       3,
			UnitLabel:        "次",
			ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 2},
			FreeCharsLimit:   32000,
			ExtraCharsStep:   32000,
			ExtraCharsPoints: 1,
			Description:      "百万上下文整部百集剧本一致性统筹：基础3分/次",
		},
		{
			ModelID:          "glm-4-plus",
			Label:            "智谱 GLM-4-Plus (中文短剧台词助手)",
			Capability:       CapabilityText,
			ProviderID:       "zhipu-glm-chat",
			Enabled:          true,
			BasePoints:       2,
			UnitLabel:        "次",
			ModeSurcharges:   map[string]float64{"standard": 0, "storyboard_split": 1},
			FreeCharsLimit:   16000,
			ExtraCharsStep:   16000,
			ExtraCharsPoints: 1,
			Description:      "古风仙侠与都市逆袭短剧对白润色：基础2分/次",
		},

		// ==================== AUDIO / TTS / VOICE MODELS ====================
		{
			ModelID:          "gpt-4o-mini-tts",
			Label:            "OpenAI Audio Speech (自然情感配音)",
			Capability:       CapabilityAudio,
			ProviderID:       "openai-audio",
			Enabled:          true,
			BasePoints:       5,
			UnitLabel:        "120字基准",
			ModeSurcharges:   map[string]float64{"standard": 0, "emotion_pro": 1, "voice_clone": 2},
			FreeCharsLimit:   120,
			ExtraCharsStep:   100,
			ExtraCharsPoints: 2,
			Description:      "多角色旁白与对白合成：120字内5分，超出每100字+2分",
		},
		{
			ModelID:          "doubao-tts-emotion",
			Label:            "豆包高张力情感配音 TTS",
			Capability:       CapabilityAudio,
			ProviderID:       "doubao-streaming-tts",
			Enabled:          true,
			BasePoints:       5,
			UnitLabel:        "120字基准",
			ModeSurcharges:   map[string]float64{"standard": 0, "emotion_pro": 1, "voice_clone": 2},
			FreeCharsLimit:   120,
			ExtraCharsStep:   100,
			ExtraCharsPoints: 2,
			Description:      "短剧嘶吼、哭腔、冷笑等高戏剧张力配音：120字内5分",
		},
	}
}

func NewPricingStore(dataDir string) (*PricingStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	ps := &PricingStore{
		storageFile: filepath.Join(dataDir, "yingce_pricing_v6.json"),
		config:      DefaultPricingConfig(),
	}
	_ = ps.load()
	return ps, nil
}

func (ps *PricingStore) GetConfig() PricingConfig {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return clonePricingConfig(ps.config)
}

type UpdatePricingInput struct {
	ResetDefaults     bool               `json:"resetDefaults,omitempty"`
	BillingMode       BillingMode        `json:"billingMode,omitempty"`
	NodeDisplayPolicy NodeDisplayPolicy  `json:"nodeDisplayPolicy,omitempty"`
	EnabledNodeKinds  map[string]bool    `json:"enabledNodeKinds,omitempty"`
	FlatRates         *FlatNodeRates     `json:"flatRates,omitempty"`
	CategoryFallbacks []ModelPricingRule `json:"categoryFallbacks,omitempty"`
	ModelRules        []ModelPricingRule `json:"modelRules,omitempty"`
	CurrencyUnitName  string             `json:"currencyUnitName,omitempty"`
}

func (ps *PricingStore) UpdateConfig(in UpdatePricingInput, actor string) (PricingConfig, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	before := clonePricingConfig(ps.config)
	// Validate the whole batch before mutating the in-memory configuration.
	for _, r := range append(slices.Clone(in.ModelRules), in.CategoryFallbacks...) {
		if r.PriceUnit == "" {
			continue
		}
		cap := sanitizePricingRule(r).Capability
		if err := validateCanvasUnit(string(cap), r.PriceUnit); err != nil {
			return PricingConfig{}, err
		}
	}

	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}
	if in.ResetDefaults {
		// 恢复默认售价时保留画布模型的上下架与默认模型设置
		keepDelisted, keepDefaults, keepImageInput := ps.config.CanvasDelisted, ps.config.CanvasDefaultModels, ps.config.CanvasImageInput
		ps.config = DefaultPricingConfig()
		ps.config.CanvasDelisted, ps.config.CanvasDefaultModels, ps.config.CanvasImageInput = keepDelisted, keepDefaults, keepImageInput
		ps.config.UpdatedBy = actor
		ps.config.UpdatedAt = time.Now()
		if err := ps.saveLocked(); err != nil {
			return PricingConfig{}, err
		}
		ps.notifyRaiseLocked(before)
		return clonePricingConfig(ps.config), nil
	}

	if in.BillingMode != "" {
		switch in.BillingMode {
		case BillingModeSmartDual, BillingModeEnforced, BillingModePreviewFree, BillingModeFlatPerNode:
			ps.config.BillingMode = in.BillingMode
		default:
			return PricingConfig{}, fmt.Errorf("不支持的计费模式: %s", in.BillingMode)
		}
	}

	if in.NodeDisplayPolicy != "" {
		switch in.NodeDisplayPolicy {
		case NodeDisplayAllWithBadge, NodeDisplayConnectedOnly:
			ps.config.NodeDisplayPolicy = in.NodeDisplayPolicy
		default:
			return PricingConfig{}, fmt.Errorf("不支持的节点显示策略: %s", in.NodeDisplayPolicy)
		}
	}

	if len(in.EnabledNodeKinds) > 0 {
		if ps.config.EnabledNodeKinds == nil {
			ps.config.EnabledNodeKinds = make(map[string]bool)
		}
		for k, v := range in.EnabledNodeKinds {
			cleanK := strings.ToLower(strings.TrimSpace(k))
			if cleanK != "" {
				ps.config.EnabledNodeKinds[cleanK] = v
			}
		}
	}

	if in.FlatRates != nil {
		if in.FlatRates.TextPoints < 0 || in.FlatRates.ImagePoints < 0 || in.FlatRates.VideoPoints < 0 || in.FlatRates.AudioPoints < 0 {
			return PricingConfig{}, errors.New("一口价积分不能为负数")
		}
		ps.config.FlatRates = *in.FlatRates
	}

	if len(in.CategoryFallbacks) > 0 {
		cleaned := make([]ModelPricingRule, 0, len(in.CategoryFallbacks))
		for _, r := range in.CategoryFallbacks {
			if r.BasePoints < 0 {
				return PricingConfig{}, fmt.Errorf("分类兜底规则 %s 基准积分不能为负数", r.ModelID)
			}
			cleaned = append(cleaned, sanitizePricingRule(r))
		}
		ps.config.CategoryFallbacks = cleaned
	}

	if in.ModelRules != nil {
		cleaned := make([]ModelPricingRule, 0, len(in.ModelRules))
		seen := make(map[string]bool)
		for _, r := range in.ModelRules {
			sr := sanitizePricingRule(r)
			if sr.ModelID == "" {
				continue
			}
			if sr.BasePoints < 0 {
				return PricingConfig{}, fmt.Errorf("模型 [%s] 的基准积分不能为负数", sr.ModelID)
			}
			key := strings.ToLower(sr.ModelID)
			if seen[key] {
				continue
			}
			seen[key] = true
			cleaned = append(cleaned, sr)
		}
		ps.config.ModelRules = cleaned
	}

	if s := strings.TrimSpace(in.CurrencyUnitName); s != "" {
		ps.config.CurrencyUnitName = s
	}

	ps.config.UpdatedBy = actor
	ps.config.UpdatedAt = time.Now()
	if err := ps.saveLocked(); err != nil {
		return PricingConfig{}, err
	}
	ps.notifyRaiseLocked(before)
	return clonePricingConfig(ps.config), nil
}

func sanitizePricingRule(r ModelPricingRule) ModelPricingRule {
	r.ModelID = SanitizeInputText(r.ModelID)
	r.Label = strings.TrimSpace(r.Label)
	if r.Label == "" {
		r.Label = r.ModelID
	}
	if r.Capability == "" {
		r.Capability = inferModelCapability(r.ModelID)
	}
	if r.Capability == CapabilityVideo && r.BaseDurationSec <= 0 {
		r.BaseDurationSec = 5
	}
	if r.PriceUnit == CanvasPerMinute {
		r.UnitLabel = "分钟"
	} else if r.PriceUnit == CanvasPerCall {
		r.UnitLabel = "次"
	}
	if r.UnitLabel == "" {
		switch r.Capability {
		case CapabilityVideo:
			r.UnitLabel = fmt.Sprintf("%d秒 / 720P", r.BaseDurationSec)
		case CapabilityImage:
			r.UnitLabel = "张 / 1K"
		case CapabilityAudio:
			r.UnitLabel = "120字基准"
		default:
			r.UnitLabel = "次"
		}
	}
	return r
}

func inferModelCapability(modelID string) Capability {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case strings.Contains(lower, "video") || strings.Contains(lower, "seedance") || strings.Contains(lower, "kling-v") ||
		strings.Contains(lower, "hailuo") || strings.Contains(lower, "vidu") || strings.Contains(lower, "wan") ||
		strings.Contains(lower, "veo") || strings.Contains(lower, "sora") || strings.Contains(lower, "runway"):
		return CapabilityVideo
	case strings.Contains(lower, "image") || strings.Contains(lower, "flux") || strings.Contains(lower, "seedream") ||
		strings.Contains(lower, "midjourney") || strings.Contains(lower, "sdxl") || strings.Contains(lower, "dall"):
		return CapabilityImage
	case strings.Contains(lower, "tts") || strings.Contains(lower, "audio") || strings.Contains(lower, "voice") ||
		strings.Contains(lower, "speech") || strings.Contains(lower, "voxcpm"):
		return CapabilityAudio
	default:
		return CapabilityText
	}
}

func (ps *PricingStore) findRuleLocked(modelID string, capKind Capability) ModelPricingRule {
	cleanID := strings.TrimSpace(modelID)
	if idx := strings.LastIndex(cleanID, "::"); idx >= 0 {
		cleanID = cleanID[idx+2:]
	}
	for _, r := range ps.config.ModelRules {
		if strings.EqualFold(r.ModelID, cleanID) {
			return r
		}
	}
	for _, fb := range ps.config.CategoryFallbacks {
		if fb.Capability == capKind {
			cp := fb
			if cleanID != "" {
				cp.ModelID = cleanID
				cp.Label = cleanID
			}
			return cp
		}
	}
	defPts := float64(6)
	switch capKind {
	case CapabilityText:
		defPts = 2
	case CapabilityVideo:
		defPts = 15
	case CapabilityAudio:
		defPts = 5
	}
	return ModelPricingRule{
		ModelID:         defaultStr(cleanID, string(capKind)),
		Label:           defaultStr(cleanID, string(capKind)),
		Capability:      capKind,
		Enabled:         true,
		BasePoints:      defPts,
		BaseDurationSec: 5,
	}
}

// EstimateQuote computes the exact Yingce-style multi-dimensional credit breakdown and payable micros.
func (ps *PricingStore) EstimateQuote(in QuoteInput) PriceQuote {
	ps.mu.RLock()
	cfg := clonePricingConfig(ps.config)
	capKind, _, _ := inferCapabilityAndScene(in.NodeKind)
	if in.NodeKind == "" && in.SelectedModel != "" {
		capKind = inferModelCapability(in.SelectedModel)
	}
	rule := ps.findRuleLocked(in.SelectedModel, capKind)
	if in.canvasChannel {
		// A newly bound channel starts at the same price shown in the catalog.
		// Category fallback prices belong to the legacy estimator.
		rule.BasePoints = 3
		for _, configured := range cfg.ModelRules {
			if strings.EqualFold(configured.ModelID, rule.ModelID) && configured.BasePoints > 0 {
				rule = configured
				break
			}
		}
		if rule.PriceUnit == "" {
			rule.PriceUnit = CanvasPerCall
		}
	}
	ps.mu.RUnlock()

	execMode := strings.ToLower(strings.TrimSpace(in.ExecutionMode))
	if execMode == "" {
		execMode = "upstream"
	}
	apiConnected := execMode != "local_synth"

	var items []QuoteLineItem
	points := float64(0)

	unit := rule.PriceUnit
	needsDuration := false
	if cfg.BillingMode == BillingModeFlatPerNode {
		unit = CanvasPerCall
		switch capKind {
		case CapabilityText:
			points = float64(cfg.FlatRates.TextPoints)
		case CapabilityImage:
			points = float64(cfg.FlatRates.ImagePoints)
		case CapabilityVideo:
			points = float64(cfg.FlatRates.VideoPoints)
		case CapabilityAudio:
			points = float64(cfg.FlatRates.AudioPoints)
		}
		items = append(items, QuoteLineItem{
			Label:  "按节点一口价模式",
			Detail: fmt.Sprintf("%s 节点固定 %s %s", capKind, fmtPtsFloat(points), cfg.CurrencyUnitName),
		})
	} else if unit != "" {
		points = rule.BasePoints
		if unit == CanvasPerMinute && supportsCanvasMinutes(string(capKind)) {
			if in.DurationSec <= 0 || rule.BasePoints*float64(in.DurationSec)/60 > float64(math.MaxInt64/10000)/float64(membership.MicrocreditScale) {
				needsDuration = true
				points = 0
			} else {
				points = rule.BasePoints * float64(in.DurationSec) / 60
				items = append(items, QuoteLineItem{Label: "按分钟计价，按秒折算", Detail: fmt.Sprintf("%s %s/分钟 × %d 秒 ÷ 60", fmtPtsFloat(rule.BasePoints), cfg.CurrencyUnitName, in.DurationSec)})
			}
		} else {
			unit = CanvasPerCall
			items = append(items, QuoteLineItem{Label: "按次计价", Detail: fmt.Sprintf("1 次 × %s %s", fmtPtsFloat(rule.BasePoints), cfg.CurrencyUnitName)})
		}
	} else {
		points = rule.BasePoints
		items = append(items, QuoteLineItem{
			Label:  fmt.Sprintf("模型基准价 (%s)", rule.Label),
			Detail: fmt.Sprintf("%s %s / %s", fmtPtsFloat(rule.BasePoints), cfg.CurrencyUnitName, defaultStr(rule.UnitLabel, "次")),
		})

		// 1. Video duration scaling（HC-06：视频单价 = 5 秒 / 720P 基准价，按 时长/5 线性折算）
		if capKind == CapabilityVideo {
			dur := in.DurationSec
			if dur <= 0 {
				dur = VideoBaseDurationSec
			}
			if dur != VideoBaseDurationSec {
				ratio := float64(dur) / float64(VideoBaseDurationSec)
				prev := points
				points = points * ratio
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("视频时长折算 (%d秒 / %d秒基准 ×%.3g)", dur, VideoBaseDurationSec, ratio),
					Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
				})
			}
		}

		// 2. Resolution multiplier（视频用代码常量 VideoResolutionCoefficients；图片仍按规则 1K/2K/4K 倍率）
		if capKind == CapabilityVideo {
			if resKey, mult := VideoResolutionCoefficient(in.Resolution); math.Abs(mult-1.0) > 1e-6 {
				prev := points
				points = points * mult
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("分辨率系数 (%s ×%.2g)", strings.ToUpper(resKey), mult),
					Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
				})
			}
		} else if resKey := normalizeResKey(in.Resolution); resKey != "" && len(rule.ResMultipliers) > 0 {
			if mult, ok := lookupCaseInsensitiveFloat(rule.ResMultipliers, resKey); ok && mult > 0 && math.Abs(mult-1.0) > 1e-6 {
				prev := points
				points = points * mult
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("清晰度倍率 (%s ×%.2g)", strings.ToUpper(resKey), mult),
					Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
				})
			}
		}

		// 3. Quality multiplier (fast / standard / hd / master)
		if qKey := strings.ToLower(strings.TrimSpace(in.Quality)); qKey != "" && len(rule.QualityMults) > 0 {
			if mult, ok := lookupCaseInsensitiveFloat(rule.QualityMults, qKey); ok && mult > 0 && math.Abs(mult-1.0) > 1e-6 {
				prev := points
				points = points * mult
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("质量档位 (%s ×%.2g)", qKey, mult),
					Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
				})
			}
		}

		// 4. Generation Mode surcharge (e.g. flf_control 首尾帧, multi_ref 多参考, storyboard_split 智能拆场, character_sheet 三视图, voice_clone 音色克隆)
		if modeKey := strings.ToLower(strings.TrimSpace(in.GenMode)); modeKey != "" && len(rule.ModeSurcharges) > 0 {
			if add, ok := lookupCaseInsensitiveFloat(rule.ModeSurcharges, modeKey); ok && add > 0 {
				points += add
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("生成模式加成 (%s)", humanizeGenMode(modeKey)),
					Detail: fmt.Sprintf("+%s %s", fmtPtsFloat(add), cfg.CurrencyUnitName),
				})
			}
		}

		// 5. Multi-reference image fusion surcharge (when not already covered by multi_ref / ref2img mode)
		modeLower := strings.ToLower(strings.TrimSpace(in.GenMode))
		if in.RefImageCount >= 2 && rule.MultiRefPoints > 0 && modeLower != "multi_ref" && modeLower != "ref2img" {
			points += rule.MultiRefPoints
			items = append(items, QuoteLineItem{
				Label:  fmt.Sprintf("多参考图一致性融合 (%d张参考)", in.RefImageCount),
				Detail: fmt.Sprintf("+%s %s", fmtPtsFloat(rule.MultiRefPoints), cfg.CurrencyUnitName),
			})
		}

		// 6. Native Audio Sync on Video
		if capKind == CapabilityVideo && in.GenerateAudio && rule.AudioSyncPoints > 0 {
			points += rule.AudioSyncPoints
			items = append(items, QuoteLineItem{
				Label:  "原生音画同出 (对白/音效)",
				Detail: fmt.Sprintf("+%s %s", fmtPtsFloat(rule.AudioSyncPoints), cfg.CurrencyUnitName),
			})
		}

		// 7. Character length tier for Text / Audio
		if (capKind == CapabilityText || capKind == CapabilityAudio) && rule.ExtraCharsStep > 0 && rule.ExtraCharsPoints > 0 {
			limit := rule.FreeCharsLimit
			if limit <= 0 {
				limit = rule.ExtraCharsStep
			}
			if in.PromptChars > limit {
				steps := (in.PromptChars - limit + rule.ExtraCharsStep - 1) / rule.ExtraCharsStep
				if steps > 15 {
					steps = 15
				}
				extra := float64(steps) * rule.ExtraCharsPoints
				points += extra
				items = append(items, QuoteLineItem{
					Label:  fmt.Sprintf("长文本/台词阶梯 (%d 字)", in.PromptChars),
					Detail: fmt.Sprintf("+%s %s", fmtPtsFloat(extra), cfg.CurrencyUnitName),
				})
			}
		}

		// 8. Batch Image Count multiplier
		if capKind == CapabilityImage && in.ImageCount > 1 {
			cnt := in.ImageCount
			if cnt > 8 {
				cnt = 8
			}
			prev := points
			points = points * float64(cnt)
			items = append(items, QuoteLineItem{
				Label:  fmt.Sprintf("批量出图张数 (×%d 张)", cnt),
				Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
			})
		}

		// 9. Channel rate multiplier (e.g. discounted line 0.8x or high-priority line 1.2x)
		if in.ChannelRateMultiplier > 0 && math.Abs(in.ChannelRateMultiplier-1.0) > 1e-6 {
			prev := points
			points = points * in.ChannelRateMultiplier
			items = append(items, QuoteLineItem{
				Label:  fmt.Sprintf("API 线路倍率 (×%.2g)", in.ChannelRateMultiplier),
				Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(prev), fmtPtsFloat(points), cfg.CurrencyUnitName),
			})
		}
	}

	capMax := rule.MaxPointsCap
	if capMax <= 0 {
		capMax = 500
	}
	if unit == "" && points > capMax {
		points = capMax
	}
	if points < 0 {
		points = 0
	}

	formalMicros := int64(math.Round(points * float64(membership.MicrocreditScale)))
	if points > 0 && formalMicros == 0 {
		formalMicros = 1
	}
	formalPoints := float64(formalMicros) / float64(membership.MicrocreditScale)

	discBps := in.DiscountBps
	if discBps <= 0 || discBps > 10000 {
		discBps = 10000
	}
	discountedMicros := (formalMicros * discBps) / 10000
	if formalMicros > 0 && discountedMicros <= 0 {
		discountedMicros = 1
	}
	discountedPoints := float64(discountedMicros) / float64(membership.MicrocreditScale)
	if discBps < 10000 {
		items = append(items, QuoteLineItem{
			Label:  fmt.Sprintf("会员/团队算力折扣 (%.1f 折)", float64(discBps)/1000.0),
			Detail: fmt.Sprintf("%s → %s %s", fmtPtsFloat(formalPoints), fmtPtsFloat(discountedPoints), cfg.CurrencyUnitName),
		})
	}

	waived := false
	waivedReason := ""
	payableMicros := discountedMicros
	payablePoints := discountedPoints

	switch cfg.BillingMode {
	case BillingModePreviewFree:
		waived = true
		waivedReason = "当前处于「全开放体验免扣模式」，本次生成免扣积分"
		payableMicros = 0
		payablePoints = 0
	case BillingModeSmartDual:
		if !apiConnected {
			waived = true
			waivedReason = "后台尚未连接该模态真实 API（当前为本地沙盒预演，0 积分免扣体验）"
			payableMicros = 0
			payablePoints = 0
		}
	}

	scope := in.AccountScope
	if scope == "" {
		scope = "personal"
	}

	summary := fmt.Sprintf("实扣 %s %s", fmtPtsFloat(payablePoints), cfg.CurrencyUnitName)
	if waived {
		summary = fmt.Sprintf("本次免扣 0 %s（正式接入价 %s %s）", cfg.CurrencyUnitName, fmtPtsFloat(discountedPoints), cfg.CurrencyUnitName)
	}

	if needsDuration {
		summary = "按分钟计价需要有效的时长（秒）"
	}
	return PriceQuote{
		PriceUnit: unit, NeedsDuration: needsDuration,
		ModelID:          rule.ModelID,
		Capability:       capKind,
		BillingMode:      cfg.BillingMode,
		ExecutionMode:    execMode,
		APIConnected:     apiConnected,
		FormalPoints:     formalPoints,
		FormalMicros:     formalMicros,
		DiscountBps:      discBps,
		DiscountedPoints: discountedPoints,
		DiscountedMicros: discountedMicros,
		PayablePoints:    payablePoints,
		PayableMicros:    payableMicros,
		Waived:           waived,
		WaivedReason:     waivedReason,
		AccountScope:     scope,
		RuleSummary:      summary,
		LineItems:        items,
	}
}

// ComputeCanvasNodesMatrix evaluates real-time BEFORE vs AFTER backend API connection states for all nodes & models.
func (ps *PricingStore) ComputeCanvasNodesMatrix(channels *ChannelStore, reg *Registry) CanvasNodesMatrix {
	cfg := ps.GetConfig()
	var activeChans []*ChannelRecord
	if channels != nil {
		activeChans = channels.ListActiveUpstreamChannels()
	}

	connectedCaps := map[string]bool{
		string(CapabilityText):  false,
		string(CapabilityImage): false,
		string(CapabilityVideo): false,
		string(CapabilityAudio): false,
	}

	type chanBinding struct {
		id       string
		name     string
		rateMult float64
	}
	modelBindings := make(map[string][]chanBinding)
	capBindings := make(map[Capability][]chanBinding)

	resolveChanCaps := func(rec *ChannelRecord) []Capability {
		if len(rec.Capabilities) > 0 {
			return rec.Capabilities
		}
		if rec.ProviderID == "*" {
			return []Capability{CapabilityText, CapabilityImage, CapabilityVideo, CapabilityAudio}
		}
		if reg != nil {
			if desc, ok := reg.FindProvider(rec.ProviderID); ok && len(desc.Provider.Capabilities) > 0 {
				return desc.Provider.Capabilities
			}
		}
		if isOpenAICompatibleRelayProvider(rec.ProviderID) {
			return []Capability{CapabilityText}
		}
		return []Capability{inferModelCapability(rec.DefaultModel)}
	}

	for _, ch := range activeChans {
		rm := ch.RateMultiplier
		if rm <= 0 {
			rm = 1.0
		}
		cb := chanBinding{id: ch.ID, name: ch.Name, rateMult: rm}
		caps := resolveChanCaps(ch)
		for _, c := range caps {
			connectedCaps[string(c)] = true
			capBindings[c] = append(capBindings[c], cb)
		}
		for _, mdl := range ch.Models {
			key := strings.ToLower(strings.TrimSpace(mdl))
			if key != "" {
				modelBindings[key] = append(modelBindings[key], cb)
				mCap := inferModelCapability(mdl)
				connectedCaps[string(mCap)] = true
			}
		}
	}

	// Build unified model list from Registry + PricingRules + Channel-discovered models
	type rawModelEntry struct {
		modelID     string
		label       string
		capKind     Capability
		providerID  string
		description string
	}
	var ordered []rawModelEntry
	seenModels := make(map[string]bool)
	addModel := func(e rawModelEntry) {
		k := strings.ToLower(strings.TrimSpace(e.modelID))
		if k == "" || strings.HasPrefix(k, "*") || seenModels[k] {
			return
		}
		seenModels[k] = true
		ordered = append(ordered, e)
	}

	// 1) Models explicitly bound on connected upstream API channels appear first!
	for _, ch := range activeChans {
		for _, mdl := range ch.Models {
			mCap := inferModelCapability(mdl)
			lbl := mdl
			desc := fmt.Sprintf("由后台官方 API 节点「%s」实时接入提供", ch.Name)
			prov := ch.ProviderID
			for _, r := range cfg.ModelRules {
				if strings.EqualFold(r.ModelID, mdl) {
					if !r.Enabled {
						continue
					}
					mCap = r.Capability
					lbl = r.Label
					if r.Description != "" {
						desc = r.Description
					}
					if r.ProviderID != "" {
						prov = r.ProviderID
					}
					break
				}
			}
			addModel(rawModelEntry{
				modelID:     mdl,
				label:       lbl,
				capKind:     mCap,
				providerID:  prov,
				description: desc,
			})
		}
	}

	// 2) Pricing config model rules
	for _, r := range cfg.ModelRules {
		if !r.Enabled {
			continue
		}
		addModel(rawModelEntry{
			modelID:     r.ModelID,
			label:       r.Label,
			capKind:     r.Capability,
			providerID:  r.ProviderID,
			description: r.Description,
		})
	}

	// 3) Registry presets
	if reg != nil {
		for _, m := range reg.RecommendedModels() {
			addModel(rawModelEntry{
				modelID:     m.ModelID,
				label:       m.Label,
				capKind:     m.Capability,
				providerID:  m.ProviderID,
				description: m.Description,
			})
		}
	}

	ps.mu.RLock()
	modelsOut := make([]CanvasModelSpec, 0, len(ordered))
	for _, item := range ordered {
		rule := ps.findRuleLocked(item.modelID, item.capKind)
		if !rule.Enabled {
			continue
		}
		key := strings.ToLower(item.modelID)
		binds := modelBindings[key]
		// If no explicit model list match, match active upstream channels by ProviderID or Capability relay
		if len(binds) == 0 {
			for _, ch := range activeChans {
				rm := ch.RateMultiplier
				if rm <= 0 {
					rm = 1.0
				}
				if ch.ProviderID == "*" ||
					(item.providerID != "" && strings.EqualFold(ch.ProviderID, item.providerID)) ||
					(reg != nil && item.providerID != "" && reg.CanonicalProviderID(ch.ProviderID) == reg.CanonicalProviderID(item.providerID)) ||
					(item.capKind == CapabilityText && isOpenAICompatibleRelayProvider(ch.ProviderID)) {
					binds = append(binds, chanBinding{id: ch.ID, name: ch.Name, rateMult: rm})
				}
			}
		}

		apiConn := len(binds) > 0
		if cfg.NodeDisplayPolicy == NodeDisplayConnectedOnly && !apiConn {
			continue
		}

		var chIDs, chNames []string
		rateMult := 1.0
		seenCh := make(map[string]bool)
		for _, b := range binds {
			if !seenCh[b.id] {
				seenCh[b.id] = true
				chIDs = append(chIDs, b.id)
				chNames = append(chNames, b.name)
			}
		}
		if len(binds) > 0 && binds[0].rateMult > 0 {
			rateMult = binds[0].rateMult
		}

		execMode := "local_synth"
		badge := "待接入API · 沙盒预演"
		if apiConn {
			execMode = "upstream"
			badge = "官方API在线"
		}

		modelsOut = append(modelsOut, CanvasModelSpec{
			ModelID:        item.modelID,
			Label:          defaultStr(item.label, rule.Label),
			Capability:     item.capKind,
			ProviderID:     defaultStr(item.providerID, rule.ProviderID),
			BasePoints:     rule.BasePoints,
			UnitLabel:      rule.UnitLabel,
			Description:    defaultStr(item.description, rule.Description),
			APIConnected:   apiConn,
			ExecutionMode:  execMode,
			StatusBadge:    badge,
			ChannelIDs:     chIDs,
			ChannelNames:   chNames,
			RateMultiplier: rateMult,
			Rule:           rule,
		})
	}
	ps.mu.RUnlock()

	// Sort models so API-connected models always surface above unconnected sandbox models within each capability
	sort.SliceStable(modelsOut, func(i, j int) bool {
		if modelsOut[i].APIConnected != modelsOut[j].APIConnected {
			return modelsOut[i].APIConnected
		}
		return false
	})

	nodeDefs := []struct {
		kind  string
		label string
		cap   Capability
		defM  string
	}{
		{"script", "剧本 / 拆场", CapabilityText, "deepseek-chat"},
		{"character", "角色设定", CapabilityImage, "jimeng-image-3.0"},
		{"scene", "场景原画", CapabilityImage, "flux-1.1-pro"},
		{"image", "关键帧生图", CapabilityImage, "gpt-image-1"},
		{"storyboard", "分镜动态", CapabilityVideo, "doubao-seedance-2.0"},
		{"video", "视频成片", CapabilityVideo, "kling-v2-master"},
		{"audio", "配音 / 音效", CapabilityAudio, "gpt-4o-mini-tts"},
	}

	nodesOut := make([]NodeConnectionStatus, 0, len(nodeDefs))
	for _, nd := range nodeDefs {
		enabled := true
		if cfg.EnabledNodeKinds != nil {
			if v, exists := cfg.EnabledNodeKinds[nd.kind]; exists {
				enabled = v
			}
		}
		cBinds := capBindings[nd.cap]
		apiConn := len(cBinds) > 0
		var chNames []string
		seenName := make(map[string]bool)
		for _, b := range cBinds {
			if !seenName[b.name] {
				seenName[b.name] = true
				chNames = append(chNames, b.name)
			}
		}
		availCount := 0
		recModel := nd.defM
		pickedRec := false
		for _, m := range modelsOut {
			if m.Capability == nd.cap {
				availCount++
				if !pickedRec && m.APIConnected {
					recModel = m.ModelID
					pickedRec = true
				}
			}
		}

		visible := enabled
		if cfg.NodeDisplayPolicy == NodeDisplayConnectedOnly && !apiConn {
			visible = false
		}
		execMode := "local_synth"
		badge := "沙盒预演 (待后台接API)"
		if apiConn {
			execMode = "upstream"
			badge = fmt.Sprintf("API已连接 (%d节点)", len(cBinds))
		}

		nodesOut = append(nodesOut, NodeConnectionStatus{
			Kind:                  nd.kind,
			Label:                 nd.label,
			Capability:            nd.cap,
			Enabled:               enabled,
			Visible:               visible,
			APIConnected:          apiConn,
			ExecutionMode:         execMode,
			StatusBadge:           badge,
			ConnectedChannelCount: len(cBinds),
			ChannelNames:          chNames,
			AvailableModelCount:   availCount,
			RecommendedModel:      recModel,
		})
	}

	connCapCount := 0
	for _, ok := range connectedCaps {
		if ok {
			connCapCount++
		}
	}
	stage := "before_api"
	summary := "后台尚未接入真实大模型 API，当前所有画布节点运行于「本地沙盒预演模式」"
	if len(activeChans) > 0 {
		if connCapCount >= 4 {
			stage = "full_api"
			summary = fmt.Sprintf("官方算力网关已全量打通 %d 个在线 API 节点（文本/图像/视频/配音全模态在线）", len(activeChans))
		} else {
			stage = "partial_api"
			summary = fmt.Sprintf("官方算力网关已连接 %d 个在线 API 节点（已打通 %d/4 创作模态，其余模态沙盒兜底）", len(activeChans), connCapCount)
		}
	}

	return CanvasNodesMatrix{
		ConnectionStage:      stage,
		StageSummary:         summary,
		UpstreamChannelCount: len(activeChans),
		ConnectedCaps:        connectedCaps,
		BillingMode:          cfg.BillingMode,
		NodeDisplayPolicy:    cfg.NodeDisplayPolicy,
		Nodes:                nodesOut,
		Models:               modelsOut,
	}
}

func normalizeResKey(res string) string {
	s := strings.ToLower(strings.TrimSpace(res))
	switch {
	case s == "" || s == "auto":
		return ""
	case strings.Contains(s, "4k") || strings.Contains(s, "4096") || strings.Contains(s, "2160"):
		return "4k"
	case strings.Contains(s, "2k") || strings.Contains(s, "2048") || strings.Contains(s, "1440"):
		return "2k"
	case strings.Contains(s, "1080"):
		return "1080p"
	case strings.Contains(s, "720"):
		return "720p"
	case strings.Contains(s, "480"):
		return "480p"
	case strings.Contains(s, "1k") || strings.Contains(s, "1024"):
		return "1k"
	default:
		return s
	}
}

func lookupCaseInsensitiveFloat(m map[string]float64, key string) (float64, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return 0, false
}

func humanizeGenMode(mode string) string {
	switch mode {
	case "t2v":
		return "文生视频"
	case "i2v_first":
		return "首帧图生视频"
	case "flf_control":
		return "首尾帧精准控制"
	case "multi_ref":
		return "多主体一致性参考"
	case "storyboard_split":
		return "智能拆场生成分镜流"
	case "combat_choreo":
		return "打戏镜头动作编排"
	case "character_sheet":
		return "角色三视图设定卡"
	case "ref2img":
		return "多图参考垫图"
	case "voice_clone":
		return "参考音色克隆"
	case "emotion_pro":
		return "高张力多情绪控制"
	default:
		return mode
	}
}

func fmtPtsFloat(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.6f", v), "0"), ".")
}

func clonePricingConfig(in PricingConfig) PricingConfig {
	raw, _ := json.Marshal(in)
	var out PricingConfig
	_ = json.Unmarshal(raw, &out)
	return out
}

func (ps *PricingStore) load() error {
	raw, err := os.ReadFile(ps.storageFile)
	if err != nil {
		return err
	}
	var loaded PricingConfig
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.BillingMode == "" {
		loaded.BillingMode = BillingModeSmartDual
	}
	if loaded.NodeDisplayPolicy == "" {
		loaded.NodeDisplayPolicy = NodeDisplayAllWithBadge
	}
	if len(loaded.EnabledNodeKinds) == 0 {
		loaded.EnabledNodeKinds = DefaultPricingConfig().EnabledNodeKinds
	}
	if len(loaded.CategoryFallbacks) == 0 {
		loaded.CategoryFallbacks = DefaultPricingConfig().CategoryFallbacks
	}
	if len(loaded.ModelRules) == 0 {
		loaded.ModelRules = defaultModelRules()
	}
	if loaded.CurrencyUnitName == "" {
		loaded.CurrencyUnitName = "积分"
	}
	ps.config = loaded
	return nil
}

func (ps *PricingStore) saveLocked() error {
	raw, err := json.MarshalIndent(ps.config, "", "  ")
	if err != nil {
		return err
	}
	tmp := ps.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ps.storageFile)
}
