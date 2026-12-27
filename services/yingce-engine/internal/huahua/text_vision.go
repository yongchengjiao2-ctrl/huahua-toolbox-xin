package huahua

import (
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// HC-13：上游把文本模型的图片输入默认关掉，由管理员按真实能力逐个开启。花花官方渠道在画布后台是只读的，
// 能力由 core-engine 判断后随 huahua-sync 下发（supportsImageInput），这里只负责写进模型能力参数。

const (
	visionMaxImages     = 8
	visionMaxImageBytes = 10 << 20
)

// textVisionStale：已同步的文本模型与下发的标记不一致时，需要重新写一次能力参数（老数据目录升级、站长改了设定）。
func textVisionStale(current *model.ChannelModel, imageInput bool) bool {
	if current == nil || current.Capability != "text" {
		return false
	}
	var cfg service.ModelCapabilityConfig
	if json.Unmarshal([]byte(current.CapabilityConfigJSON), &cfg) != nil || cfg.Text == nil {
		return false
	}
	return (cfg.Text.References.MaxImages > 0) != imageInput
}
