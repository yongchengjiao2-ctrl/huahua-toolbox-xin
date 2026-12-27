package yingce

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHC17RehearsalEcommerce(t *testing.T) {
	const contract = ` {"productSummary","visualStrategy","qualityChecks","images"} imageModel 固定为 gpt-image-1，ratio 固定为 1:1，resolution 固定为 2k，platform 固定为 taobao，language 固定为 zh-CN。`
	msg := func(text string) []any {
		return []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}, map[string]any{"type": "image_url"}}}}
	}
	if _, ok := rehearsalEcommerceJSON(msg("你好")); ok {
		t.Fatal("普通对话不该走电商占位")
	}
	raw, ok := rehearsalEcommerceJSON(msg("输出 brief 与 recommendations，每项含 visualSystem"))
	if !ok || strings.Count(raw, `"palette"`) != 4 {
		t.Fatalf("应有 4 套完整方向：%s", raw)
	}
	// 分批：后写的张数和起始 id 优先
	raw, _ = rehearsalEcommerceJSON(msg(`你正在执行电商 Agent 工作台策划。{"imageType":"detail"} images 必须恰好 9 项；【分批】images 必须恰好 3 项，id 依次为 image-4 至 image-6。` + contract))
	var plan struct {
		Images []struct{ ID, ImageType, Copy, SkuID, Platform, Ratio string }
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || len(plan.Images) != 3 || plan.Images[0].ID != "image-4" || plan.Images[2].ImageType != "detail" || plan.Images[0].Platform != "taobao" || plan.Images[0].Ratio != "1:1" {
		t.Fatalf("分批策划不对：%v %s", err, raw)
	}
	raw, _ = rehearsalEcommerceJSON(msg(`电商 Agent 工作台策划 {"imageType":"sku","skus":[{"id":"a","count":2},{"id":"b","count":1}]} images 必须恰好 3 项` + contract))
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || plan.Images[1].SkuID != "a" || plan.Images[2].SkuID != "b" {
		t.Fatalf("SKU 张数不对：%s", raw)
	}
}
