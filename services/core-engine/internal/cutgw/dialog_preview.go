package cutgw

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/cutjob"
	"regexp"
	"strings"
	"unicode/utf8"
)

// A preview may display explanatory prose, action names and progress only.
// All target IDs, timings, strings and provider data stay behind the final
// parser until the complete message, stop marker and access check arrive.
type DialogPreview struct {
	text  string
	count int
}

var dialogOpening = regexp.MustCompile(`^\s*\{\s*"(summary|reply)"\s*:\s*"`)

// Decode the longest well-formed prefix of the first string. A cut between
// the two halves of a JSON escape or a surrogate pair waits for the next chunk.
func dialogPrefix(raw string) string {
	loc := dialogOpening.FindStringIndex(raw)
	if loc == nil {
		return ""
	}
	tail := raw[loc[1]-1:]
	var s string
	if json.NewDecoder(strings.NewReader(tail)).Decode(&s) == nil {
		return s
	}
	for i := len(tail); i > 0 && i >= len(tail)-12; i-- {
		if json.Unmarshal([]byte(tail[:i]+`"`), &s) == nil && !strings.HasSuffix(s, "\ufffd") {
			return s
		}
	}
	return ""
}
func (p *DialogPreview) Push(raw string, allow func(string) bool, send func(cutjob.DialogEvent) error) error {
	if len(raw) > 65536 {
		return ErrAgentFormat
	}
	raw = strings.TrimSpace(raw)
	text := dialogPrefix(raw)
	if len(text) > len(p.text) && strings.HasPrefix(text, p.text) && utf8.RuneCountInString(text) <= 2000 && allow(text) {
		if err := send(cutjob.DialogEvent{Type: "delta", Delta: text[len(p.text):]}); err != nil {
			return err
		}
		p.text = text
	}
	// Only revisit the array when a JSON member might have finished.
	if !strings.HasSuffix(raw, "}") && !strings.HasSuffix(raw, ",") && !strings.HasSuffix(raw, "]") {
		return nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return nil
	}
	key, _ := d.Token()
	if key == "summary" {
		var v string
		if d.Decode(&v) != nil {
			return nil
		}
		key, _ = d.Token()
	}
	if key != "actions" && key != "lines" {
		return nil
	}
	if tok, _ := d.Token(); tok != json.Delim('[') {
		return nil
	}
	for i := 1; d.More() && i <= 64; i++ {
		var row struct {
			Kind        string `json:"kind"`
			Index       int    `json:"index"`
			Translation string `json:"translation"`
			ZH          string `json:"zh"`
			EN          string `json:"en"`
		}
		if d.Decode(&row) != nil {
			break
		}
		if i <= p.count {
			continue
		}
		var ev cutjob.DialogEvent
		if key == "actions" {
			if !cutjob.DialogKind(row.Kind) {
				return nil
			}
			ev = cutjob.DialogEvent{Type: "step", Kind: row.Kind}
		} else {
			if i > 24 || row.Index != i-1 || row.Translation == "" && (row.ZH == "" || row.EN == "") {
				return nil
			}
			ev = cutjob.DialogEvent{Type: "translation", Translated: i}
		}
		if err := send(ev); err != nil {
			return err
		}
		p.count = i
	}
	return nil
}

// Remove just the first optional display field, preserving exact bytes of the
// rest for the strict action validator (including duplicate-key checks).
func stripDialogSummary(raw string) (string, error) {
	d := json.NewDecoder(strings.NewReader(raw))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return raw, nil
	}
	key, _ := d.Token()
	if key != "summary" {
		return raw, nil
	}
	var summary string
	if d.Decode(&summary) != nil || strings.TrimSpace(summary) == "" || utf8.RuneCountInString(summary) > 500 {
		return "", ErrAgentFormat
	}
	tail := strings.TrimSpace(raw[d.InputOffset():])
	if !strings.HasPrefix(tail, ",") {
		return "", ErrAgentFormat
	}
	if k, _ := d.Token(); k != "actions" {
		return "", ErrAgentFormat
	}
	return "{" + tail[1:], nil
}
