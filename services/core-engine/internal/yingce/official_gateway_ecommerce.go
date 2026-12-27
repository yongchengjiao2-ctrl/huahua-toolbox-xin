package yingce

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ===== HC-17：演练网关的电商 Agent =====
//
// 电商页依次要：商品理解 → 4 套创意方向 → 整套策划，都要求固定结构的 JSON。演练网关原来只回一句回声，
// 无外网时电商流程第一步就失败。这里按提示词识别阶段，回结构完整的占位内容；只在 local_synth 渠道生效，真实上游原样透传。

var (
	ecommerceCountRe = regexp.MustCompile(`images 必须恰好 (\d+) 项(?:，id 依次为 image-(\d+))?`)
	ecommerceTypeRe  = regexp.MustCompile(`"imageType":\s*"([a-z0-9-]+)"|英文枚举值 ([a-z0-9-]+)`)
	ecommerceFixedRe = regexp.MustCompile(`(imageModel|ratio|resolution|platform|language) 固定为 ([^，。；\s]+)`)
	ecommerceSKURe   = regexp.MustCompile(`"skus":\s*(\[[^\]]*\])`)
)

// rehearsalEcommerceJSON 返回电商阶段的占位 JSON；不是电商请求时返回 false。
func rehearsalEcommerceJSON(msgs []any) (string, bool) {
	var all strings.Builder
	for _, item := range msgs {
		msg, _ := item.(map[string]any)
		all.WriteString(rehearsalEcommerceText(msg["content"]))
		all.WriteByte('\n')
	}
	prompt := all.String()
	var doc any
	switch {
	case strings.Contains(prompt, "qualityChecks") && strings.Contains(prompt, "visualStrategy") && strings.Contains(prompt, "images"):
		doc = rehearsalEcommercePlan(prompt)
	case strings.Contains(prompt, "visualSystem") && strings.Contains(prompt, "recommendations"):
		doc = map[string]any{"brief": rehearsalEcommerceBrief(), "recommendations": rehearsalEcommerceDirections()}
	case strings.Contains(prompt, "只输出 category 和 visibleDescription"):
		doc = map[string]any{"category": "日用百货", "visibleDescription": "演练网关生成的占位描述：主体居中，外形完整，表面平整。"}
	default:
		return "", false
	}
	raw, _ := json.Marshal(doc)
	return string(raw), true
}

func rehearsalEcommerceText(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case []any:
		var parts []string
		for _, item := range value {
			part, _ := item.(map[string]any)
			if text, ok := part["text"].(string); ok {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func rehearsalEcommerceBrief() map[string]any {
	return map[string]any{
		"category": "日用百货", "confidence": 0.9, "material": []string{}, "structure": []string{"主体"}, "colorway": []string{"原色"},
		"surface": "平整", "craft": []string{}, "keywordsZh": []string{"日用"}, "keywordsEn": []string{"daily"}, "targetUser": "日常家用",
		"usageScenes": []string{"居家"}, "painPoints": []string{}, "visualRisks": []string{}, "textOnImage": "", "sellingPoints": []string{"外形简洁", "主体完整"},
	}
}

func rehearsalEcommerceDirections() []map[string]any {
	styles := [][4]string{
		{"清晨自然光", "浅米色台面，侧面柔光", "#F4EFE6", "#8A6F4E"},
		{"干净棚拍", "纯色背景，均匀布光", "#FFFFFF", "#2B2B2B"},
		{"居家场景", "木质桌面，暖色环境", "#E9D8C3", "#5B4636"},
		{"清爽撞色", "单色背景，图形点缀", "#DDEBF7", "#1F4E79"},
	}
	out := make([]map[string]any, 0, len(styles))
	for i, s := range styles {
		out = append(out, map[string]any{
			"id": fmt.Sprintf("direction-%d", i+1), "label": s[0], "style": "演练风格：" + s[1], "why": "演练网关生成的占位理由",
			"aspectRatio": "1:1", "pages": 1, "needText": true, "previewPrompt": "商品置于画面中央，" + s[1],
			"visualSystem": map[string]any{
				"palette": []string{s[2], s[3]}, "typography": "无衬线字体，标题加粗", "layout": "主体居中，上方留标题区", "graphics": "细线分隔",
				"scene": s[1], "lighting": "柔和主光", "narrative": "先看整体再看细节", "camera": "平视中景", "props": "少量道具", "colorGrade": "自然",
			},
		})
	}
	return out
}

func rehearsalEcommercePlan(prompt string) map[string]any {
	count, start := 1, 1
	// 分批策划的张数写在提示词最后，以最后一处为准。
	if all := ecommerceCountRe.FindAllStringSubmatch(prompt, -1); len(all) > 0 {
		last := all[len(all)-1]
		count, _ = strconv.Atoi(last[1])
		if last[2] != "" {
			start, _ = strconv.Atoi(last[2])
		}
	}
	count = min(max(count, 1), 30)
	imageType := "main"
	if m := ecommerceTypeRe.FindStringSubmatch(prompt); m != nil {
		imageType = m[1] + m[2]
	}
	var skuIDs []string
	if imageType == "sku" {
		if m := ecommerceSKURe.FindStringSubmatch(prompt); m != nil {
			var skus []struct {
				ID    string `json:"id"`
				Count int    `json:"count"`
			}
			if json.Unmarshal([]byte(m[1]), &skus) == nil {
				for _, sku := range skus {
					for range max(sku.Count, 1) {
						skuIDs = append(skuIDs, sku.ID)
					}
				}
			}
		}
	}
	fixed := map[string]string{"imageModel": "", "ratio": "", "resolution": "", "platform": "", "language": ""}
	for _, m := range ecommerceFixedRe.FindAllStringSubmatch(prompt, -1) {
		fixed[m[1]] = m[2]
	}
	setTypes := []string{"main", "scene", "selling", "material", "size"}
	components := []string{"标题导语", "卖点总览", "细节放大窗", "场景注释", "规格卡", "图标组", "步骤编号", "双栏对照", "侧栏目录", "留白收束"}
	// 前端对整套图有节奏检查：说服角度、机位、景别不能千篇一律。
	angles := []string{"可见设计｜外形简洁，依据为商品图可见结构", "场景体验｜放在日常场景里看大小与搭配", "选购决策｜帮助判断外形是否合适"}
	shots := []string{"平视中景，主体居中", "俯视全景，主体偏左", "微距特写，局部放大", "斜侧近景，主体偏右", "仰视半身，上方留白"}
	images := make([]map[string]any, 0, count)
	for i := range count {
		n := start + i
		kind := imageType
		if kind == "set" {
			kind = setTypes[(n-1)%len(setTypes)]
		}
		image := map[string]any{
			"id": fmt.Sprintf("image-%d", n), "imageType": kind,
			"goal": fmt.Sprintf("演练第 %d 张的展示目标", n), "theme": fmt.Sprintf("演练主题 %d", n), "composition": fmt.Sprintf("第 %d 种机位：%s", n, shots[(n-1)%len(shots)]),
			"mainVisual": "商品主体", "verifiedClaims": "", "copy": fmt.Sprintf("演练标题第%d张\n看得见的简洁外形", n), "lighting": "柔和主光",
			"fidelity": "保持商品外形、颜色与标识不变", "prompt": fmt.Sprintf("第 %d 张，%s，柔和主光，背景干净", n, shots[(n-1)%len(shots)]), "negativePrompt": "变形，多余文字",
			"performanceAngle":     angles[(n-1)%len(angles)],
			"informationComponent": components[(n-1)%len(components)] + "｜标题在上方居中，说明在下方，间距充足，手机上清晰可读",
		}
		for key, value := range fixed {
			image[key] = value
		}
		if i < len(skuIDs) {
			image["skuId"] = skuIDs[i]
		}
		images = append(images, image)
	}
	return map[string]any{
		"productSummary": "演练网关生成的占位商品分析", "confirmedFacts": []string{}, "uncertainFacts": []string{},
		"visualStrategy": "整套统一柔光与留白", "qualityChecks": []string{"演练内容，仅用于走通流程"}, "images": images,
	}
}
