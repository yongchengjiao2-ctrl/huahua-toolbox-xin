package huahua

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestHC13TextModelVision(t *testing.T) {
	for key, want := range map[string]bool{
		"gpt-4.1": true, "openai/gpt-4o-mini": true, "gpt-5": true, "claude-sonnet-4-20250514": true, "claude-3-7-sonnet": true, "gemini-2.5-pro": true, "qwen2.5-vl-72b": true, "qwen-vl-max": true, "glm-4v-plus": true, "o3": true,
		"deepseek-chat": false, "deepseek-v3": false, "glm-4-plus": false, "qwen-max": false, "o3-mini": false, "gpt-4o-audio-preview": false, "gpt-3.5-turbo": false, "claude-3-5-haiku-20241022": false, "": false,
	} {
		if got := textModelSeesImages(key); got != want {
			t.Errorf("textModelSeesImages(%q)=%v，应为 %v", key, got, want)
		}
	}
	cfg := capabilityConfigFor(string(ProtocolForCapability("text")), "gpt-4.1")
	if cfg.Text.References.MaxImages != visionMaxImages || cfg.Text.References.MaxImageBytes != visionMaxImageBytes {
		t.Fatalf("看图参数没写进能力配置：%+v", cfg.Text.References)
	}
	if capabilityConfigFor(string(ProtocolForCapability("text")), "deepseek-chat").Text.References.MaxImages != 0 {
		t.Fatal("不认识的文本模型不该打开看图")
	}
	old := &model.ChannelModel{ModelKey: "gpt-4.1", Capability: "text", CapabilityConfigJSON: `{"version":1,"text":{"references":{"maxImages":0}}}`}
	if !textVisionMissing(old) {
		t.Fatal("老数据应触发重写")
	}
	old.CapabilityConfigJSON = `{"version":1,"text":{"references":{"maxImages":8}}}`
	if textVisionMissing(old) {
		t.Fatal("已写过的不应反复重写")
	}
}
