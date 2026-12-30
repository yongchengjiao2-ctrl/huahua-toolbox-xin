package yingce

// HC-07 · 花花画布模型目录
//
// 站长后台「花花画布」页维护：哪些模型同步给画布引擎（上下架）、每种能力的默认模型。
// 售价取价格规则（PricingConfig.ModelRules）的 BasePoints；没有规则的模型沿用来源自带的基准积分。
// 上下架与默认模型存在 PricingConfig.CanvasDelisted / CanvasDefaultModels，和售价同一个文件，
// 这样「恢复默认售价」之外的任何改动都不会丢失这些设置。
//
// BuildCanvasModelCatalog 的输出就是 sidecar 发给 yingce-engine `POST /api/internal/huahua-sync` 的 models 来源。

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// CanvasCapabilities 是画布支持的四种能力，顺序即后台展示顺序。
var CanvasCapabilities = []string{"image", "video", "audio", "text"}

// CanvasCatalogModel 是后台展示用的一行模型；Synced() 取出其中下发给画布的字段。
type CanvasCatalogModel struct {
	ModelKey                     string  `json:"modelKey"`
	DisplayName                  string  `json:"displayName"`
	Capability                   string  `json:"capability"` // image | video | audio | text
	BillingMode                  string  `json:"billingMode"`
	PriceUnit                    string  `json:"priceUnit"` // per_call 或 per_minute，画布下游只接收按次或折算后的每秒单价
	UnitPriceMicrocredits        int64   `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits  int64   `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits int64   `json:"outputTokenPriceMicrocredits"`
	BasePoints                   float64 `json:"basePoints"`          // 积分单价（后台展示用）
	UnitLabel                    string  `json:"unitLabel,omitempty"` // 单价对应的计量单位
	Source                       string  `json:"source"`              // channel | registry | pricing | builtin
	PriceSource                  string  `json:"priceSource"`         // pricing_rule | source_default
	Listed                       bool    `json:"listed"`              // 上架 = 同步给画布
	IsDefault                    bool    `json:"isDefault"`           // 该能力的默认模型（只会出现在上架模型上）
	ImageInput                   bool    `json:"imageInput"`          // 文本模型是否支持图片输入（画布 Agent 看图、按图生成预演台等）
	ImageInputPinned             bool    `json:"imageInputPinned"`    // true = 站长明确设定；false = 按型号自动识别
	DefaultPinned                bool    `json:"defaultPinned"`       // true = 站长指定；false = 自动取该能力第一个上架模型
}

// Synced 返回 huahua-sync 请求体 models[] 中的一项。
func (m CanvasCatalogModel) Synced() map[string]any {
	return map[string]any{
		"supportsImageInput":           m.ImageInput,
		"modelKey":                     m.ModelKey,
		"displayName":                  m.DisplayName,
		"capability":                   m.Capability,
		"billingMode":                  m.BillingMode,
		"unitPriceMicrocredits":        m.UnitPriceMicrocredits,
		"inputTokenPriceMicrocredits":  m.InputTokenPriceMicrocredits,
		"outputTokenPriceMicrocredits": m.OutputTokenPriceMicrocredits,
		"isDefault":                    m.IsDefault,
	}
}

// 兜底：保证四种能力在什么都没配时也各有可选模型（原 sidecar buildSyncedModels 的内置清单）。
var canvasBuiltinModels = []struct {
	key, label, capability string
	points                 float64
}{
	{"gpt-4.1", "GPT-4.1 官方旗舰文本", "text", 2},
	{"deepseek-v3", "DeepSeek-V3 剧本与分镜推理", "text", 1},
	{"gemini-2.5-pro", "Gemini 2.5 Pro 多模态导演", "text", 2},
	{"claude-sonnet-4-20250514", "Claude Sonnet 4 创作精修", "text", 3},
	{"gpt-image-1", "GPT-Image-1 影视分镜生图", "image", 4},
	{"doubao-seedance-2.0", "即梦 Seedance 2.0 动态视频", "video", 5},
	{"gpt-4o-mini-tts", "花花官方多情感配音 TTS", "audio", 2},
}

func normalizeCanvasCapability(key, capName string) string {
	c := strings.ToLower(strings.TrimSpace(capName))
	switch c {
	case "image", "video", "audio", "text":
		return c
	}
	lower := strings.ToLower(key)
	switch {
	case strings.Contains(lower, "image") || strings.Contains(lower, "flux"):
		return "image"
	case strings.Contains(lower, "video") || strings.Contains(lower, "seedance") || strings.Contains(lower, "veo") || strings.Contains(lower, "kling"):
		return "video"
	case strings.Contains(lower, "tts") || strings.Contains(lower, "audio") || strings.Contains(lower, "speech"):
		return "audio"
	}
	return "text"
}

func isCanvasCapability(c string) bool {
	for _, x := range CanvasCapabilities {
		if x == c {
			return true
		}
	}
	return false
}

// BuildCanvasModelCatalog 汇总将同步给画布的全部候选模型（含已下架的），并标出上架与默认。
// 来源顺序：已启用渠道的默认模型 → 插件推荐模型 → 已启用的价格规则 → 内置兜底。同一 modelKey 只取第一次出现。
func BuildCanvasModelCatalog(ps *PricingStore, channels *ChannelStore, reg *Registry) []CanvasCatalogModel {
	var cfg PricingConfig
	if ps != nil {
		cfg = ps.GetConfig()
	}
	rules := make(map[string]ModelPricingRule)
	for _, r := range cfg.ModelRules {
		if strings.HasPrefix(r.ModelID, "*") {
			continue
		}
		rules[strings.ToLower(strings.TrimSpace(r.ModelID))] = r
	}
	delisted := make(map[string]bool)
	for _, k := range cfg.CanvasDelisted {
		delisted[strings.ToLower(strings.TrimSpace(k))] = true
	}

	var out []CanvasCatalogModel
	seen := make(map[string]bool)
	add := func(key, label, capName string, points float64, source string) {
		key = strings.TrimSpace(key)
		lk := strings.ToLower(key)
		if key == "" || seen[lk] {
			return
		}
		seen[lk] = true
		capClean := normalizeCanvasCapability(key, capName)
		priceSource := "source_default"
		priceUnit := CanvasPerCall
		if rule, ok := rules[lk]; ok {
			if rule.BasePoints > 0 {
				points = rule.BasePoints
				priceSource = "pricing_rule"
			}
			if strings.TrimSpace(rule.Label) != "" && source != "channel" {
				label = rule.Label
			}
			if rule.PriceUnit == CanvasPerMinute && supportsCanvasMinutes(capClean) {
				priceUnit = CanvasPerMinute
			}
		}
		if strings.TrimSpace(label) == "" {
			label = key
		}
		if points <= 0 {
			points = 2
		}
		micros := int64(math.Round(points * float64(membership.MicrocreditScale)))
		m := CanvasCatalogModel{
			ModelKey:    key,
			DisplayName: label,
			Capability:  capClean,
			BasePoints:  points,
			PriceUnit:   priceUnit,
			Source:      source,
			PriceSource: priceSource,
			Listed:      !delisted[lk],
		}
		if capClean == "text" {
			m.ImageInput, m.ImageInputPinned = canvasImageInput(cfg.CanvasImageInput, key)
		}
		m.BillingMode = "fixed_request"
		m.UnitLabel = "次"
		m.UnitPriceMicrocredits = micros
		if priceUnit == CanvasPerMinute {
			m.UnitLabel = "分钟"
			m.BillingMode = "per_second"
			// The downstream model catalogue only accepts integer micros per
			// second. The ledger always multiplies before rounding the total.
			m.UnitPriceMicrocredits = max(int64(1), (micros+30)/60)
		}
		out = append(out, m)
	}

	managed := channels.hasCanvasA6()
	if channels != nil {
		for _, ch := range channels.ListVisibleChannels("admin", true) {
			if !ch.Enabled || (managed && ch.ExecutionMode != "upstream") {
				continue
			}
			models := append([]string{ch.DefaultModel}, ch.Models...)
			for _, id := range models {
				capability := ""
				label := ch.Name + " · " + id
				if ch.CanvasA6 {
					capability = canvasA6Capability(id)
					label = id
				}
				add(id, label, capability, 3, "channel")
			}
		}
	}
	if !managed {
		if reg != nil {
			for _, rec := range reg.RecommendedModels() {
				add(rec.ModelID, rec.Label, string(rec.Capability), float64(rec.BasePoints), "registry")
			}
		}
		for _, r := range cfg.ModelRules {
			if !r.Enabled || strings.HasPrefix(r.ModelID, "*") {
				continue
			}
			add(r.ModelID, r.Label, string(r.Capability), r.BasePoints, "pricing")
		}
		for _, b := range canvasBuiltinModels {
			add(b.key, b.label, b.capability, b.points, "builtin")
		}
	}

	// 默认模型：站长指定且仍上架的优先；否则取该能力第一个上架模型
	for _, capName := range CanvasCapabilities {
		pinned := strings.ToLower(strings.TrimSpace(cfg.CanvasDefaultModels[capName]))
		idx := -1
		if pinned != "" {
			for i := range out {
				if out[i].Capability == capName && out[i].Listed && strings.ToLower(out[i].ModelKey) == pinned {
					idx = i
					out[i].DefaultPinned = true
					break
				}
			}
		}
		if idx < 0 {
			for i := range out {
				if out[i].Capability == capName && out[i].Listed {
					idx = i
					break
				}
			}
		}
		if idx >= 0 {
			out[idx].IsDefault = true
		}
	}
	return out
}

// CanvasSyncedModels 只返回上架模型（huahua-sync 的 models 字段）。
func CanvasSyncedModels(catalog []CanvasCatalogModel) []map[string]any {
	models := make([]map[string]any, 0, len(catalog))
	for _, m := range catalog {
		if m.Listed {
			models = append(models, m.Synced())
		}
	}
	return models
}

// CanvasDefaultModelMap 返回 能力 → 默认 modelKey（huahua-sync 的 defaultModels 字段）。
func CanvasDefaultModelMap(catalog []CanvasCatalogModel) map[string]string {
	out := make(map[string]string)
	for _, m := range catalog {
		if m.IsDefault {
			out[m.Capability] = m.ModelKey
		}
	}
	return out
}

func findCatalogModel(catalog []CanvasCatalogModel, key string) (CanvasCatalogModel, bool) {
	lk := strings.ToLower(strings.TrimSpace(key))
	for _, m := range catalog {
		if strings.ToLower(m.ModelKey) == lk {
			return m, true
		}
	}
	return CanvasCatalogModel{}, false
}

// ErrCanvasModelNotFound 表示目录里没有这个模型。
var ErrCanvasModelNotFound = errors.New("花花画布模型目录里没有这个模型")

// SetCanvasModelListed 上架或下架一个模型。下架后，如果它是站长指定的默认模型，清掉该能力的默认设置（回到自动）。
func (ps *PricingStore) SetCanvasModelListed(catalog []CanvasCatalogModel, modelKey string, listed bool, actor string) error {
	m, ok := findCatalogModel(catalog, modelKey)
	if !ok {
		return ErrCanvasModelNotFound
	}
	lk := strings.ToLower(m.ModelKey)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	next := make([]string, 0, len(ps.config.CanvasDelisted)+1)
	for _, k := range ps.config.CanvasDelisted {
		if strings.ToLower(strings.TrimSpace(k)) != lk {
			next = append(next, k)
		}
	}
	if !listed {
		next = append(next, m.ModelKey)
		if strings.EqualFold(ps.config.CanvasDefaultModels[m.Capability], m.ModelKey) {
			delete(ps.config.CanvasDefaultModels, m.Capability)
		}
	}
	ps.config.CanvasDelisted = next
	return ps.touchLocked(actor)
}

// SetCanvasDefaultModel 指定某能力的默认模型；modelKey 为空表示恢复自动（取第一个上架模型）。
func (ps *PricingStore) SetCanvasDefaultModel(catalog []CanvasCatalogModel, capability, modelKey, actor string) error {
	capName := strings.ToLower(strings.TrimSpace(capability))
	if !isCanvasCapability(capName) {
		return fmt.Errorf("不支持的能力: %s（只能是 image / video / audio / text）", capability)
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.config.CanvasDefaultModels == nil {
		ps.config.CanvasDefaultModels = make(map[string]string)
	}
	if strings.TrimSpace(modelKey) == "" {
		delete(ps.config.CanvasDefaultModels, capName)
		return ps.touchLocked(actor)
	}
	m, ok := findCatalogModel(catalog, modelKey)
	if !ok {
		return ErrCanvasModelNotFound
	}
	if m.Capability != capName {
		return fmt.Errorf("模型 %s 的能力是 %s，不能设为 %s 的默认模型", m.ModelKey, m.Capability, capName)
	}
	if !m.Listed {
		return fmt.Errorf("模型 %s 已下架，先上架再设为默认", m.ModelKey)
	}
	ps.config.CanvasDefaultModels[capName] = m.ModelKey
	return ps.touchLocked(actor)
}

func (ps *PricingStore) touchLocked(actor string) error {
	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}
	ps.config.UpdatedBy = actor
	ps.config.UpdatedAt = time.Now()
	return ps.saveLocked()
}

const (
	CanvasPerCall   = "per_call"
	CanvasPerMinute = "per_minute"
)

var ErrCanvasDuration = errors.New("该模型按分钟计价，请提供有效的音视频秒数")

func supportsCanvasMinutes(cap string) bool { return cap == "audio" || cap == "video" }
func validateCanvasUnit(cap, unit string) error {
	if unit == CanvasPerCall || unit == CanvasPerMinute && supportsCanvasMinutes(cap) {
		return nil
	}
	return errors.New("文本和图片只能按次，音频和视频可选按次或按分钟")
}

// Retain the selected unit when a client that predates priceUnit edits a rate.
func (ps *PricingStore) SetCanvasModelPrice(catalog []CanvasCatalogModel, modelKey string, basePoints float64, actor string) error {
	return ps.SetCanvasModelRate(catalog, modelKey, basePoints, "", actor)
}

func (ps *PricingStore) SetCanvasModelRate(catalog []CanvasCatalogModel, modelKey string, basePoints float64, unit, actor string) error {
	m, ok := findCatalogModel(catalog, modelKey)
	if !ok {
		return ErrCanvasModelNotFound
	}
	if basePoints < 0.000001 || math.IsNaN(basePoints) || math.IsInf(basePoints, 0) || basePoints > 100000 {
		return errors.New("积分单价须在 0.000001 到 100000 之间")
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if unit == "" {
		unit = CanvasPerCall
		for _, rule := range ps.config.ModelRules {
			if strings.EqualFold(rule.ModelID, m.ModelKey) && rule.PriceUnit != "" {
				unit = rule.PriceUnit
				break
			}
		}
	}
	if err := validateCanvasUnit(m.Capability, unit); err != nil {
		return err
	}
	label := "次"
	if unit == CanvasPerMinute {
		label = "分钟"
	}
	basePoints = math.Round(basePoints*float64(membership.MicrocreditScale)) / float64(membership.MicrocreditScale)
	before := clonePricingConfig(ps.config)
	found := false
	for i := range ps.config.ModelRules {
		if strings.EqualFold(ps.config.ModelRules[i].ModelID, m.ModelKey) {
			ps.config.ModelRules[i].BasePoints = basePoints
			ps.config.ModelRules[i].Capability = Capability(m.Capability)
			ps.config.ModelRules[i].UnitLabel = label
			ps.config.ModelRules[i].PriceUnit = unit
			found = true
			break
		}
	}
	if !found {
		ps.config.ModelRules = append(ps.config.ModelRules, sanitizePricingRule(ModelPricingRule{
			ModelID:    m.ModelKey,
			Label:      m.DisplayName,
			Capability: Capability(m.Capability),
			Enabled:    true,
			BasePoints: basePoints,
			PriceUnit:  unit,
			UnitLabel:  label,
		}))
	}
	if err := ps.touchLocked(actor); err != nil {
		ps.config = before
		return err
	}
	ps.notifyRaiseLocked(before)
	return nil
}
