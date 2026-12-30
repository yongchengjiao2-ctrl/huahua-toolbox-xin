package cut

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// A failed translation can be resumed only by the same login on the exact
// draft and transcript. Keep one transient checkpoint in memory. No subtitle
// texts, channel keys or login tokens are written to a cache file.
type captionResume struct {
	mu    sync.Mutex
	key   [32]byte
	until time.Time
	lines []BilingualCue
}

func (c *captionResume) begin(key [32]byte, n int) ([]BilingualCue, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]BilingualCue, n)
	if c.key != key || !time.Now().Before(c.until) || len(c.lines) != n {
		// A new project, account, revision or transcript retires the previous retry.
		c.lines = nil
		return out, 0
	}
	copy(out, c.lines)
	done := 0
	for _, v := range out {
		if v.EN != "" && v.ZH != "" {
			done++
		}
	}
	return out, done
}
func (c *captionResume) save(key [32]byte, out []BilingualCue, done int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if done == len(out) {
		if c.key == key {
			c.lines = nil
		}
	} else if done > 0 {
		c.lines = out
		c.key = key
		c.until = time.Now().Add(30 * time.Minute)
	}
}

func interruptedTranslation(err error) bool {
	if errors.Is(err, errDialogCutOff) {
		return true
	}
	for _, part := range []string{"流式响应不完整", "流式输出已中断", "字幕翻译行数或格式不符", "模型给的步骤不完整", "字幕顺序异常"} {
		if strings.Contains(err.Error(), part) {
			return true
		}
	}
	return false
}

func (e *Engine) translateDialog(ctx context.Context, login soundSession, p *Project, cues []CaptionCue, stage func(string)) ([]BilingualCue, error) {
	if len(cues) == 0 {
		return nil, nil
	}
	if len(cues) > 4000 {
		return nil, errors.New("本次字幕超过 4000 条，请分段处理")
	}
	for i, c := range cues {
		if strings.TrimSpace(c.Text) == "" || len(c.Text) > 1000 {
			return nil, fmt.Errorf("第 %d 条字幕为空或过长，请核对这条字幕再补译", i+1)
		}
	}
	pid := ""
	var rev int64
	if p != nil {
		pid, rev = p.ID, p.Rev
	}
	data, err := json.Marshal([]any{login, pid, rev, cues})
	if err != nil {
		return nil, errors.New("字幕内容异常，无法翻译")
	}
	key := sha256.Sum256(data)
	out, done := e.captionResume.begin(key, len(cues))
	if done > 0 {
		stage(fmt.Sprintf("继续补译，复用已核对的 %d 条译文", done))
	}
	defer func() { e.captionResume.save(key, out, done) }()

	// Process finite, ordered batches. Only consecutive, unfinished lines
	// travel together. Never reuse progress events or a truncated JSON prefix.
	maxFailures := max(6, (len(cues)+11)/12)
	invalid := make([]bool, len(cues))
	end, batch, failures := 0, 12, 0
	for start := 0; start < len(cues); {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if out[start].EN != "" {
			start++
			continue
		}
		if start >= end {
			end = min(start+12, len(cues))
			batch = 12
		}
		text := make([]string, 0, batch)
		n := 0
		for j := start; j < end && len(text) < batch && out[j].EN == ""; j++ {
			if n+len(cues[j].Text) > 7800 || invalid[j] != invalid[start] {
				break
			}
			text = append(text, cues[j].Text)
			n += len(cues[j].Text)
		}
		last := start + len(text)
		stage(fmt.Sprintf("正在翻译第 %d 至 %d 条字幕，共 %d 条，已核对 %d 条", start+1, last, len(cues), done))
		lines, err := e.requestCaptionRows(ctx, login, text)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !interruptedTranslation(err) {
				return nil, err
			}
			failures++
			if failures > maxFailures || len(text) == 1 && batch == 1 {
				msg := fmt.Sprintf("第 %d 至 %d 条字幕翻译仍未完整返回，草稿未改动。", start+1, last)
				if done > 0 {
					msg += fmt.Sprintf("已暂存 %d 条译文，30 分钟内在此工程重发可继续补译。", done)
				} else {
					msg += "请稍后重试，或检查模型渠道。"
				}
				return nil, errors.New(msg)
			}
			batch = max(1, len(text)/2)
			stage(fmt.Sprintf("译文不完整，保留 %d 条已核对结果，改为每批最多 %d 条重试", done, batch))
			continue
		}
		for j, line := range lines {
			i := start + j
			cue := cues[i]
			if !validTranslatedRow(cue.Text, line) {
				if invalid[i] {
					return nil, fmt.Errorf("第 %d 条没有收到有效的中英译文，原字幕与时间线已保留，请重试", i+1)
				}
				invalid[i] = true
				continue
			}
			out[i] = BilingualCue{StartUs: cue.StartUs, DurationUs: cue.DurationUs, EN: line.EN, ZH: line.ZH}
			done++
		}
	}
	if done != len(out) {
		return nil, errDialogCutOff
	}
	return out, nil
}
