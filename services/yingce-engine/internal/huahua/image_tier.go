package huahua

import (
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// HC-06（端到端发现）：上游 openai-image 预设（如 gpt-image-1）带 1K/2K/4K 三组尺寸，但「分辨率」字段关闭且没有 defaultTier，
// 引擎找不到可用的尺寸组，画布默认参数（1:1 · 自动）提交即报「当前比例与分辨率缺少明确的像素尺寸映射」，请求根本到不了花花网关。
// 花花官方渠道同步时给这类图片模型补上 defaultTier（优先 1k，与花花报价的 1K 基准一致）。

// capabilityConfigFor 返回同步用的能力参数：上游按协议给的默认预设 + 图片默认尺寸组。
func capabilityConfigFor(protocol, modelKey string) *service.ModelCapabilityConfig {
	cfg := service.DefaultModelCapabilityConfigForModel(protocol, modelKey)
	if cfg != nil && cfg.Image != nil && cfg.Image.Size.DefaultTier == "" && !cfg.Image.Resolution.Supported {
		cfg.Image.Size.DefaultTier = defaultImageTier(cfg.Image.Size.Presets)
	}
	if cfg != nil && cfg.Text != nil && textModelSeesImages(modelKey) {
		cfg.Text.References.MaxImages = visionMaxImages
		cfg.Text.References.MaxImageBytes = visionMaxImageBytes
	}
	return cfg
}

func defaultImageTier(presets []service.ImageSizePreset) string {
	tiers := map[string]bool{}
	first := ""
	for _, p := range presets {
		if first == "" {
			first = p.Tier
		}
		tiers[p.Tier] = true
	}
	if len(tiers) <= 1 {
		return ""
	}
	if tiers["1k"] {
		return "1k"
	}
	return first
}

// imageTierMissing：已同步过的图片模型缺 defaultTier 时，需要重新写一次能力参数（老数据目录升级）。
func imageTierMissing(current *model.ChannelModel) bool {
	if current == nil || current.Capability != "image" || current.CapabilityConfigJSON == "" {
		return false
	}
	var cfg service.ModelCapabilityConfig
	if json.Unmarshal([]byte(current.CapabilityConfigJSON), &cfg) != nil || cfg.Image == nil {
		return false
	}
	return cfg.Image.Size.DefaultTier == "" && !cfg.Image.Resolution.Supported && defaultImageTier(cfg.Image.Size.Presets) != ""
}
