package huahua

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestHC13TextModelVision(t *testing.T) {
	protocol := string(ProtocolForCapability("text"))
	if refs := capabilityConfigFor(protocol, "gpt-4.1", true).Text.References; refs.MaxImages != visionMaxImages || refs.MaxImageBytes != visionMaxImageBytes {
		t.Fatalf("看图参数没写进能力配置：%+v", refs)
	}
	if capabilityConfigFor(protocol, "gpt-4.1", false).Text.References.MaxImages != 0 {
		t.Fatal("没有下发标记时不该自行打开")
	}
	off := &model.ChannelModel{Capability: "text", CapabilityConfigJSON: `{"version":1,"text":{"references":{"maxImages":0}}}`}
	on := &model.ChannelModel{Capability: "text", CapabilityConfigJSON: `{"version":1,"text":{"references":{"maxImages":8}}}`}
	if !textVisionStale(off, true) || !textVisionStale(on, false) || textVisionStale(on, true) || textVisionStale(off, false) {
		t.Fatal("标记变化时应重写，未变化时不应反复重写")
	}
}
