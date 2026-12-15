package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"huahua-toolbox/core-engine/internal/cutgw"
)

// 「接自己的 API 测试」：用一个好填的 JSON 文件（-routes my-api.json）把自己的 OpenAI 兼容 API 录进网关。
//
//	{
//	  "providers": [
//	    { "name": "DeepSeek", "baseUrl": "https://api.deepseek.com/v1", "apiKey": "sk-...",
//	      "services": { "agent": "deepseek-chat", "copywrite": "deepseek-chat" } },
//	    { "name": "OpenAI", "baseUrl": "https://api.openai.com/v1", "apiKey": "sk-...",
//	      "services": { "asr": "whisper-1", "tts": "gpt-4o-mini-tts:alloy", "vision": "gpt-4o-mini", "cover": "gpt-image-1" } }
//	  ]
//	}
//
// services 的键是花花剪辑的能力：agent 对话改片 / copywrite 文案 / title 标题 / translate 翻译 /
// vision 画面理解 / asr 识别字幕 / tts 配音 / cover AI 图片；值是上游模型名，配音可写「模型:音色」。
// 录进去的服务 ID 是 test.<能力>，测试期间 0 积分；正式版在后台「AI 路由」里配同样的东西再定价。
// 文件里删掉的能力，下次启动时也会从网关里删掉（只动 test.* 开头的）。
// SFX uses sfx.text, sfx.video and sfx.separate as distinct services.
// Each requires a positive prices entry in points per output track-minute.
type myAPIFile struct {
	Providers []struct {
		Name     string            `json:"name"`
		BaseURL  string            `json:"baseUrl"`
		APIKey   string            `json:"apiKey"`
		Services map[string]string `json:"services"`
		// Prices 可选：测试时也想看扣积分，就写 { "agent": 1 }（积分 / 单位）
		Prices map[string]float64 `json:"prices"`
	} `json:"providers"`
}

var capKinds = map[string]struct{ kind, unit, name string }{
	"sfx.text":     {cutgw.KindSFX, cutgw.UnitMinute, "文字音效"},
	"sfx.video":    {cutgw.KindSFX, cutgw.UnitMinute, "视频拟音"},
	"sfx.separate": {cutgw.KindSFX, cutgw.UnitMinute, "音效分轨"},
	"agent":        {cutgw.KindChat, cutgw.UnitCall, "花花大脑"},
	"copywrite":    {cutgw.KindChat, cutgw.UnitCall, "文案"},
	"title":        {cutgw.KindChat, cutgw.UnitCall, "标题"},
	"translate":    {cutgw.KindChat, cutgw.UnitKChars, "翻译"},
	"vision":       {cutgw.KindChat, cutgw.UnitImage, "画面理解"},
	"asr":          {cutgw.KindTranscription, cutgw.UnitMinute, "识别字幕"},
	"tts":          {cutgw.KindSpeech, cutgw.UnitKChars, "配音"},
	"cover":        {cutgw.KindImage, cutgw.UnitImage, "AI 图片"},
}

func loadMyAPI(gw *cutgw.Gateway, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读不到 %s：%v", path, err)
	}
	// 记事本存的 UTF-8 可能带 BOM
	b = []byte(strings.TrimPrefix(string(b), "\uFEFF"))
	var f myAPIFile
	if err := json.Unmarshal(b, &f); err != nil {
		return fmt.Errorf("%s 不是合法的 JSON：%v（检查逗号、引号）", path, err)
	}
	keep := map[string]bool{}
	var caps []string
	for _, pv := range f.Providers {
		key := strings.TrimSpace(pv.APIKey)
		if key == "" || strings.Contains(key, "填你的") {
			log.Printf("跳过 %s：还没填 apiKey", pv.Name)
			continue
		}
		for cp, model := range pv.Services {
			cp = strings.TrimSpace(cp)
			meta, ok := capKinds[cp]
			model = strings.TrimSpace(model)
			if !ok || model == "" {
				if !ok {
					log.Printf("跳过未知能力 %q（可用：agent copywrite title translate vision asr tts cover sfx.text sfx.video sfx.separate）", cp)
				}
				continue
			}
			voice := ""
			if meta.kind == cutgw.KindSpeech {
				if m, v, ok := strings.Cut(model, ":"); ok {
					model, voice = m, v
				}
			}
			id := "test." + cp
			if keep[id] {
				log.Printf("能力 %s 在多个 provider 里都写了，用第一个", cp)
				continue
			}
			capability, mode := cp, ""
			if meta.kind == cutgw.KindSFX {
				capability = "sfx"
				mode = strings.TrimPrefix(cp, "sfx.")
			}
			_, err := gw.Store().Upsert(cutgw.Route{
				ID: id, Name: meta.name + "（" + defaultName(pv.Name) + "）", Capability: capability, Mode: mode, Kind: meta.kind,
				BaseURL: pv.BaseURL, APIKey: key, Model: model, Voice: voice,
				Price: pv.Prices[cp], Unit: meta.unit, Tags: []string{"测试"}, Enabled: true, Default: mode == "" || mode == "text",
			})
			if err != nil {
				return fmt.Errorf("%s / %s：%v", pv.Name, cp, err)
			}
			keep[id] = true
			caps = append(caps, cp+"="+model)
		}
	}
	for _, rt := range gw.Store().Routes() {
		if strings.HasPrefix(rt.ID, "test.") && !keep[rt.ID] {
			_ = gw.Store().Delete(rt.ID)
		}
	}
	sort.Strings(caps)
	if len(caps) == 0 {
		log.Printf("%s 里还没有可用的服务：填好 apiKey 和 services 后重新运行", path)
	} else {
		log.Printf("已接入自己的 API：%s", strings.Join(caps, "  "))
	}
	return nil
}

func defaultName(s string) string {
	if strings.TrimSpace(s) == "" {
		return "自己的 API"
	}
	return s
}
