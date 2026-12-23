package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

const mediaNoteRunes = 800

// MediaNote 画面笔记。按文件路径、大小、修改时间识别，文件换过就作废。
type MediaNote struct {
	Text  string `json:"text"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	ModMs int64  `json:"modMs"`
}

// SceneNote 返回仍然有效的画面笔记。
func (m *Media) SceneNote() string {
	if m.Scene == nil || m.Scene.Path != m.Path {
		return ""
	}
	st, err := os.Stat(m.Path)
	if err != nil || st.Size() != m.Scene.Size || st.ModTime().UnixMilli() != m.Scene.ModMs {
		return ""
	}
	return m.Scene.Text
}

func opNoteMedia(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaID string `json:"mediaId"`
		Text    string `json:"text"`
	}](raw)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(a.MediaID)
	if m == nil {
		return nil, errors.New("素材不存在")
	}
	text := strings.TrimSpace(a.Text)
	if text == "" {
		m.Scene = nil
		return &OpResult{}, nil
	}
	if utf8.RuneCountInString(text) > mediaNoteRunes {
		text = string([]rune(text)[:mediaNoteRunes])
	}
	st, err := os.Stat(m.Path)
	if err != nil {
		return nil, errors.New("素材文件不存在，无法记笔记")
	}
	m.Scene = &MediaNote{Text: text, Path: m.Path, Size: st.Size(), ModMs: st.ModTime().UnixMilli()}
	return &OpResult{}, nil
}

// sceneNotes 把一次画面识别的文字分到各个素材：提到素材编号的段落归那个素材。
// 只有一份素材时全部归它；分不清时整段记到每份素材上并注明。
func sceneNotes(p *Project, text string) map[string]string {
	var visual []*Media
	for _, m := range p.Media {
		if m.Kind == "video" || m.Kind == "image" {
			visual = append(visual, m)
		}
	}
	out := map[string]string{}
	if len(visual) == 1 {
		out[visual[0].ID] = text
		return out
	}
	// 模型可能返回 JSON：一项一行，后面按同样的规则归类
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		text = strings.Join(flattenNotes(v), "\n")
	}
	owner := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, m := range visual {
			if hasID(line, m.ID) {
				owner = m.ID
				line = strings.ReplaceAll(line, m.ID, m.Name)
				break
			}
		}
		if owner != "" {
			out[owner] += line + "\n"
		}
	}
	if len(out) == 0 {
		for _, m := range visual {
			out[m.ID] = "（多份素材一起识别，未区分）" + text
		}
	}
	return out
}

// hasID 整词匹配，避免 m1 命中 m12。
func hasID(line, id string) bool {
	word := func(b byte) bool {
		return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	for from := 0; id != ""; {
		i := strings.Index(line[from:], id)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(id)
		if (i == 0 || !word(line[i-1])) && (end == len(line) || !word(line[end])) {
			return true
		}
		from = i + 1
	}
	return false
}

func flattenNotes(v any) []string {
	switch x := v.(type) {
	case []any:
		var out []string
		for _, y := range x {
			out = append(out, flattenNotes(y)...)
		}
		return out
	case map[string]any:
		if _, ok := x["mediaId"]; ok || len(x) > 0 && !nested(x) {
			return []string{noteLine(x)}
		}
		var out []string
		for _, k := range sortedKeys(x) {
			out = append(out, flattenNotes(x[k])...)
		}
		return out
	case string:
		return []string{x}
	}
	return nil
}

func sortedKeys(x map[string]any) []string {
	return slices.Sorted(maps.Keys(x))
}

// noteLine 一项画面描述写成一行：素材编号在前（归类用），时间换成秒，其余只留文字。
func noteLine(x map[string]any) string {
	id, _ := x["mediaId"].(string)
	parts := []string{id}
	for _, k := range sortedKeys(x) {
		switch v := x[k].(type) {
		case string:
			if k != "mediaId" && v != "" {
				parts = append(parts, v)
			}
		case float64:
			if strings.HasSuffix(k, "Us") {
				parts = append(parts, fmt.Sprintf("%.1fs", v/1e6))
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func nested(x map[string]any) bool {
	for _, y := range x {
		switch y.(type) {
		case []any, map[string]any:
			return true
		}
	}
	return false
}
