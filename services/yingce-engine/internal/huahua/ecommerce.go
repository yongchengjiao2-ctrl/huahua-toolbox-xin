package huahua

import (
	"encoding/json"
	"log/slog"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// ecommerceStagesKey 是上游「电商 Agent 阶段模型」的设置键（internal/app/ecommerce_orchestration_setting.go）。
const ecommerceStagesKey = "ecommerce_agent_orchestration_v1"

// ensureEcommerceStages（HC-17）在站长还没选过电商阶段模型时，用已同步的看图文本模型自动填好
// （默认文本模型优先）；站长保存过之后不再动。没有看图模型时不写，电商页会提示未配置。
func (b *Bridge) ensureEcommerceStages(actor *model.User, synced []model.ChannelModel) {
	var count int64
	if err := b.db.Model(&model.SystemSetting{}).Where(&model.SystemSetting{Key: ecommerceStagesKey}).Count(&count).Error; err != nil || count > 0 {
		return
	}
	var pick, backup *model.ChannelModel
	for i := range synced {
		item := &synced[i]
		if !item.Enabled || !seesImages(item) {
			continue
		}
		switch {
		case pick == nil:
			pick = item
		case item.SortOrder < pick.SortOrder:
			pick, backup = item, pick
		case backup == nil || item.SortOrder < backup.SortOrder:
			backup = item
		}
	}
	if pick == nil {
		return
	}
	var setting service.EcommerceOrchestrationSetting
	setting.Version = 1
	setting.Vision.Model.ChannelModelID = pick.ID
	if backup != nil {
		setting.Vision.Fallback.ChannelModelID = backup.ID
	}
	setting.Director = setting.Vision
	if _, err := b.svc.UpdateEcommerceOrchestrationSetting(actor, setting); err != nil {
		slog.Warn("huahua ecommerce stage defaults failed", "model", pick.ModelKey, "error", err)
	}
}

// seesImages 判断文本模型是否开启了图片输入。
func seesImages(item *model.ChannelModel) bool {
	if item.Capability != "text" {
		return false
	}
	var cfg service.ModelCapabilityConfig
	return json.Unmarshal([]byte(item.CapabilityConfigJSON), &cfg) == nil && cfg.Text != nil && cfg.Text.References.MaxImages > 0
}
