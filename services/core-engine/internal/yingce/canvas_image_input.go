package yingce

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// HC-13：文本模型的「支持图片输入」标记，经 huahua-sync 的 supportsImageInput 下发给画布引擎。
// 花花官方渠道在画布后台是只读的，没有这个标记时画布 Agent 永远拿不到看图工具。
// 站长明确设定的优先（按实际接入的渠道能力）；没设定时只给公认支持图片输入的型号打开，认不出的保持关闭。

var (
	imageInputModelRe = regexp.MustCompile(`^(gpt-4o|gpt-4\.1|gpt-4-turbo|gpt-5|chatgpt-4o|o3|o4-mini|claude-(3|opus|sonnet|haiku)|gemini-|grok-4|qwen(\d(\.\d)?)?-?vl|qvq-|glm-4(\.\d)?v|doubao-(1[.-]5-)?(vision|seed-1[.-]6)|doubao-1[.-]5-thinking-vision|llama-4|pixtral)`)
	// 同一系列里只收发文字或音频的型号。
	textOnlyModelRe = regexp.MustCompile(`(audio|realtime|transcribe|tts|search-preview|o3-mini|claude-3-5-haiku|embedding)`)
)

func modelSeemsToSeeImages(modelKey string) bool {
	key := strings.ToLower(strings.TrimSpace(modelKey))
	if i := strings.LastIndex(key, "/"); i >= 0 { // 聚合渠道常带厂商前缀：openai/gpt-4o
		key = key[i+1:]
	}
	return imageInputModelRe.MatchString(key) && !textOnlyModelRe.MatchString(key)
}

func canvasImageInput(pinned map[string]bool, modelKey string) (supported, explicit bool) {
	if value, ok := pinned[strings.ToLower(strings.TrimSpace(modelKey))]; ok {
		return value, true
	}
	return modelSeemsToSeeImages(modelKey), false
}

// SetCanvasImageInput 设定某个文本模型是否支持图片输入；supported 为 nil 表示恢复自动识别。
func (ps *PricingStore) SetCanvasImageInput(catalog []CanvasCatalogModel, modelKey string, supported *bool, actor string) error {
	m, ok := findCatalogModel(catalog, modelKey)
	if !ok {
		return ErrCanvasModelNotFound
	}
	if m.Capability != "text" {
		return fmt.Errorf("只有文本模型需要设定图片输入，%s 是 %s 模型", m.ModelKey, m.Capability)
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	next := make(map[string]bool, len(ps.config.CanvasImageInput)+1)
	for k, v := range ps.config.CanvasImageInput {
		next[k] = v
	}
	key := strings.ToLower(m.ModelKey)
	if supported == nil {
		delete(next, key)
	} else {
		next[key] = *supported
	}
	ps.config.CanvasImageInput = next // 整体替换：已交出去的配置副本不受影响
	return ps.touchLocked(actor)
}

// inlineChatImages 就地改写对话消息里的图片：只有引擎签发的本机素材地址（登记过的主机 + /api/public/resources/，
// 规则见 inlineLoopbackMedia）会读出来内联成 data URL；data URL 与外网地址原样转给上游。
func inlineChatImages(ctx context.Context, messages []any) error {
	for _, item := range messages {
		message, _ := item.(map[string]any)
		parts, _ := message["content"].([]any)
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			if part == nil || part["type"] != "image_url" {
				continue
			}
			image, nested := part["image_url"].(map[string]any)
			url, _ := part["image_url"].(string)
			if nested {
				url, _ = image["url"].(string)
			}
			if url == "" || strings.HasPrefix(url, "data:") {
				continue
			}
			media := []MediaInput{{URL: url}}
			if err := inlineLoopbackMedia(ctx, media); err != nil {
				return err
			}
			if media[0].DataURL == "" {
				continue
			}
			if nested {
				image["url"] = media[0].DataURL
			} else {
				part["image_url"] = media[0].DataURL
			}
		}
	}
	return nil
}
