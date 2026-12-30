package cut

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Only user-provided product claims are placed on-screen. Parse the fields
// before the general command grammar so ad copy cannot become an operation.
func commerceSkill(fields string) *studioCommand {
	product := map[string]any{}
	var points []string
	score := true
	for _, line := range strings.Split(fields, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "：")
		if !ok {
			key, value, ok = strings.Cut(line, ":")
		}
		value = strings.TrimSpace(value)
		if !ok || value == "" || len([]rune(value)) > 28 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return &studioCommand{problem: "请检查商品信息，每行最多 28 个字。只填写商品名、卖点和结尾文案。"}
		}
		switch strings.TrimSpace(key) {
		case "商品名", "结尾":
			key = strings.TrimSpace(key)
			if product[key] != nil {
				return &studioCommand{problem: "每次只填一个商品名和一条结尾文案。"}
			}
			product[key] = value
		case "卖点":
			points = append(points, value)
			if len(points) > 3 {
				return &studioCommand{problem: "一次最多放入三个商品卖点。"}
			}
		case "配乐":
			if value != "保留原声" && value != "本地库" {
				return &studioCommand{problem: "请选择保留原声或使用本地库。"}
			}
			score = value == "本地库"
		default:
			return &studioCommand{problem: "请从「指令示例 → Skill」填写商品信息和卖点。"}
		}
	}
	prompt := "自动剪辑视频，片型产品展示，识别镜头分镜，节奏紧凑，自动调色，锐化10"
	if score {
		prompt += "，从本地库添加背景音乐和音效"
	}
	s := parseStudio(prompt)
	if s == nil || s.problem != "" || score && len(s.audio) != 2 {
		return &studioCommand{problem: "无法加载电商方案，请更新剪辑客户端"}
	}
	s.filmPreset, s.manualOnly = true, true
	product["points"] = points
	s.edit("productTitles", "", "商品标题与卖点", product)
	return s
}

func (s *studioCommand) productTitles(d *dialogDraft, turn cutjob.DialogTurn, edit studioEdit) error {
	ids, err := s.targets(d, turn, "video")
	if err != nil {
		return err
	}
	spans := studioAudioSpans(d.p, ids)
	var duration int64
	for _, r := range spans {
		duration += r.end - r.start
	}
	if duration <= 0 {
		return errors.New("没有可用的商品画面，请选择主轨上的商品视频")
	}
	var cards []string
	if name, _ := edit.args["商品名"].(string); name != "" {
		cards = append(cards, name)
	}
	if points, _ := edit.args["points"].([]string); len(points) > 0 {
		cards = append(cards, points...)
	}
	if tail, _ := edit.args["结尾"].(string); tail != "" {
		cards = append(cards, tail)
	}
	if len(cards) == 0 {
		d.notes = append(d.notes, "保留商品原声与构图，未填写的商品名、卖点和结尾不会自动编造。")
		return nil
	}
	// Use intervals on the selected main video only. Each overlay is
	// bounded by its own slot; never extend into unselected footage.
	slot := duration / int64(len(cards))
	if slot < 800000 {
		return errors.New("商品文案太密，请减少卖点或选取更长的视频，保证每条至少显示 0.8 秒")
	}
	for i, text := range cards {
		lo := int64(i) * slot
		hi := lo + slot
		var longest dialogSpan
		var offset int64
		for _, r := range spans {
			from, to := max(0, lo-offset), min(r.end-r.start, hi-offset)
			if to-from > longest.end-longest.start {
				longest = dialogSpan{r.start + from, r.start + to}
			}
			offset += r.end - r.start
		}
		length := min(longest.end-longest.start, 3*Second)
		if length < 800000 {
			return errors.New("选区过于分散，请选择连续画面再生成商品文案")
		}
		at := longest.start
		if i > 0 && i == len(cards)-1 && edit.args["结尾"] != nil {
			at = longest.end - length
		} else if i > 0 {
			at += (longest.end - at - length) / 2
		}
		style := defaultTextStyle()
		style.Animation = "fade"
		style.Color = "#FFFFFF"
		if i == 0 && edit.args["商品名"] != nil {
			style.Color = "#FFE6A6"
		}
		style.Background = "#151515"
		style.StrokeW = 0
		style.Stroke = ""
		style.LineHeight = 1.2
		aspect := float64(d.p.Width) / float64(max(1, d.p.Height))
		size := .052
		if textEm(text)*size > aspect*.82 {
			runes := []rune(text)
			mid := len(runes) / 2
			text = string(runes[:mid]) + "\n" + string(runes[mid:])
			for _, line := range strings.Split(text, "\n") {
				size = math.Min(size, aspect*.82/math.Max(1, textEm(line)))
			}
		}
		style.Size = size
		args := map[string]any{"text": text, "startUs": at, "durationUs": length, "y": .66, "style": style, "sticker": true}
		if err := d.add(mustOp("add_text", args), fmt.Sprintf("商品文案 %d · %s · %s", i+1, secs(at), strings.ReplaceAll(text, "\n", ""))); err != nil {
			return err
		}
	}
	d.notes = append(d.notes, fmt.Sprintf("按选中画面的有效时长放置 %d 条商品文案，保留原声与现有字幕。", len(cards)))
	return nil
}
