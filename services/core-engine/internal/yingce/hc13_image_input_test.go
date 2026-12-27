package yingce

import (
	"path/filepath"
	"testing"
)

func TestHC13ModelSeesImages(t *testing.T) {
	for key, want := range map[string]bool{
		"gpt-4.1": true, "openai/gpt-4o-mini": true, "gpt-5": true, "claude-sonnet-4-20250514": true, "claude-3-7-sonnet": true, "gemini-2.5-pro": true, "qwen2.5-vl-72b": true, "qwen-vl-max": true, "glm-4v-plus": true, "o3": true,
		"deepseek-chat": false, "deepseek-v3": false, "glm-4-plus": false, "qwen-max": false, "o3-mini": false, "gpt-4o-audio-preview": false, "gpt-3.5-turbo": false, "claude-3-5-haiku-20241022": false, "": false,
	} {
		if got := modelSeemsToSeeImages(key); got != want {
			t.Errorf("modelSeemsToSeeImages(%q)=%v，应为 %v", key, got, want)
		}
	}
}

func TestHC13ImageInputIsSyncedAndAdminWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pricing.json")
	ps, err := NewPricingStore(path)
	if err != nil {
		t.Fatal(err)
	}
	synced := func(key string) any {
		for _, m := range CanvasSyncedModels(BuildCanvasModelCatalog(ps, nil, nil)) {
			if m["modelKey"] == key {
				return m["supportsImageInput"]
			}
		}
		t.Fatalf("目录里没有 %s", key)
		return nil
	}
	if synced("gpt-4.1") != true || synced("deepseek-v3") != false || synced("gpt-image-1") != false {
		t.Fatal("自动识别结果没有按型号下发")
	}
	catalog := BuildCanvasModelCatalog(ps, nil, nil)
	yes, no := true, false
	if err := ps.SetCanvasImageInput(catalog, "gpt-4.1", &no, "t"); err != nil || synced("gpt-4.1") != false {
		t.Fatalf("站长关闭后应下发 false：%v", err)
	}
	if err := ps.SetCanvasImageInput(catalog, "deepseek-v3", &yes, "t"); err != nil || synced("deepseek-v3") != true {
		t.Fatalf("站长打开后应下发 true：%v", err)
	}
	if _, err := ps.UpdateConfig(UpdatePricingInput{ResetDefaults: true}, "t"); err != nil || synced("deepseek-v3") != true {
		t.Fatalf("恢复默认售价不应丢掉该设定：%v", err)
	}
	if err := ps.SetCanvasImageInput(catalog, "gpt-4.1", nil, "t"); err != nil || synced("gpt-4.1") != true {
		t.Fatalf("恢复自动识别：%v", err)
	}
	if ps.SetCanvasImageInput(catalog, "gpt-image-1", &yes, "t") == nil {
		t.Fatal("非文本模型不该接受该设定")
	}
}
