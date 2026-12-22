package catalog

// CanvasContract describes planning metadata only. It is deliberately absent
// from Features, tool entitlements and the client execution registry.
type CanvasContract struct {
	ID                  string   `json:"featureId"`
	Name                string   `json:"name"`
	Inputs              []string `json:"inputs"`
	Outputs             []string `json:"outputs"`
	RequiredClientFlags []string `json:"requiredClientFlags"`
	PriceSource         string   `json:"priceSource,omitempty"`
}

func CanvasContracts() []CanvasContract {
	return []CanvasContract{
		{"canvas.text", "文本生成", []string{"text"}, []string{"text"}, []string{"node.text"}, "cut.copywrite"},
		{"canvas.image", "图片生成", []string{"text", "image?"}, []string{"image"}, []string{"node.image", "asset.image"}, ""},
		{"canvas.video", "视频生成", []string{"text", "image?", "video?"}, []string{"video"}, []string{"node.video", "asset.video", "task.async"}, ""},
		{"canvas.audio", "音频合成", []string{"text"}, []string{"audio"}, []string{"node.audio", "asset.audio"}, "cut.tts"},
		{"canvas.multimodal", "多模态理解", []string{"text", "image|video"}, []string{"text"}, []string{"node.multimodal", "asset.image", "asset.video"}, ""},
		{"canvas.graph", "多节点工作流", []string{"nodes[]", "edges[]", "inputs"}, []string{"nodeResults", "outputs"}, []string{"graph.dag", "graph.typedPorts", "task.async"}, ""},
	}
}

// CanvasPriceSource permits reuse of compatible route metadata only.
// The result is never used for dispatch or to read another app's draft.
func CanvasPriceSource(id string) string {
	for _, c := range CanvasContracts() {
		if c.ID == id {
			return c.PriceSource
		}
	}
	return ""
}
