package huahua

import (
	"encoding/json"
	"regexp"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// HC-13：上游把文本模型的图片输入默认关掉，由管理员按真实能力逐个开启。花花官方渠道在画布后台是只读的，
// 没有人能开启，结果画布 Agent 永远拿不到看图工具（带图提问报「当前没有配置支持图片输入的文本模型」）。
// 同步时给公认支持图片输入的模型系列打开；认不出的型号保持关闭，不猜。

const (
	visionMaxImages     = 8
	visionMaxImageBytes = 10 << 20
)

var (
	visionModelRe = regexp.MustCompile(`^(gpt-4o|gpt-4\.1|gpt-4-turbo|gpt-5|chatgpt-4o|o3|o4-mini|claude-(3|opus|sonnet|haiku)|gemini-|grok-4|qwen(\d(\.\d)?)?-?vl|qvq-|glm-4(\.\d)?v|doubao-(1[.-]5-)?(vision|seed-1[.-]6)|doubao-1[.-]5-thinking-vision|llama-4|pixtral)`)
	// 同一系列里只收发文字或音频的型号。
	textOnlyModelRe = regexp.MustCompile(`(audio|realtime|transcribe|tts|search-preview|o3-mini|claude-3-5-haiku|embedding)`)
)

func textModelSeesImages(modelKey string) bool {
	key := strings.ToLower(strings.TrimSpace(modelKey))
	if i := strings.LastIndex(key, "/"); i >= 0 { // 聚合渠道常带厂商前缀：openai/gpt-4o
		key = key[i+1:]
	}
	return visionModelRe.MatchString(key) && !textOnlyModelRe.MatchString(key)
}

// textVisionMissing：已同步过的文本模型还是旧的「不看图」参数时，需要重新写一次（老数据目录升级）。
func textVisionMissing(current *model.ChannelModel) bool {
	if current == nil || current.Capability != "text" || !textModelSeesImages(current.ModelKey) {
		return false
	}
	var cfg service.ModelCapabilityConfig
	if json.Unmarshal([]byte(current.CapabilityConfigJSON), &cfg) != nil || cfg.Text == nil {
		return false
	}
	return cfg.Text.References.MaxImages == 0
}
