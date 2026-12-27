package yingce

import (
	"encoding/json"
	"testing"
)

// HC-12：引擎结构化工序（系统提示含「只输出一个 JSON 对象」）在演练网关下拿到可解析的占位 JSON。
func TestHC12RehearsalStructuredJSON(t *testing.T) {
	msgs := []any{
		map[string]any{"role": "system", "content": "……只输出一个 JSON 对象，不要 Markdown 代码块，不要解释。"},
		map[string]any{"role": "user", "content": "原文"},
	}
	if !rehearsalWantsJSON(msgs) {
		t.Fatal("系统提示要求 JSON 时应识别")
	}
	parts := []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "只输出一个 JSON 对象"}}}}
	if !rehearsalWantsJSON(parts) {
		t.Fatal("多段 content 也应识别")
	}
	if rehearsalWantsJSON([]any{map[string]any{"role": "user", "content": "写一段视频提示词"}}) {
		t.Fatal("普通文本请求不应返回 JSON")
	}
	var doc struct {
		Characters []map[string]any `json:"characters"`
		Scenes     []map[string]any `json:"scenes"`
		Episodes   []struct {
			Chapters []int `json:"chapters"`
		} `json:"episodes"`
		Shots                                    []map[string]any `json:"shots"`
		Status                                   string           `json:"status"`
		SkillName, Tag, Description, Instruction string           // HC-14：技能草稿
	}
	if err := json.Unmarshal([]byte(rehearsalStructuredJSON("本批原文：\n[3] 第三章 出城\n正文\n\n## [4] 第四章\n")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SkillName == "" || doc.Tag == "" || doc.Description == "" || doc.Instruction == "" {
		t.Fatalf("技能草稿字段不全：%+v", doc)
	}
	if len(doc.Characters) == 0 || len(doc.Scenes) == 0 || len(doc.Episodes) != 1 || len(doc.Episodes[0].Chapters) != 2 || doc.Episodes[0].Chapters[0] != 3 || len(doc.Shots) != 3 || doc.Status != "ok" {
		t.Fatalf("占位 JSON 字段不全：%+v", doc)
	}
}
