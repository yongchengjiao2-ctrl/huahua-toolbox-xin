package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type designRequest struct {
	ProjectID, Version, ServiceID, Mode, Scope, ClipID, Prompt string
	Rev, StartUs, DurationUs                                   int64
	Categories                                                 []string
	Count                                                      int
}
type designLine struct {
	Label string   `json:"label"`
	Input sfxInput `json:"input"`
	Quote sfxQuote `json:"quote"`
}
type designQuote struct {
	Lines     []designLine `json:"lines"`
	Max       int64        `json:"maxMicros"`
	Estimated int64        `json:"estimatedMicros"`
}

var soundDirections = map[string]string{
	"特殊音效": "转场、撞击、爆炸或悬疑提示",
	"拟音":   "脚步、开门、物体碰撞或衣物摩擦",
	"环境声":  "风雨、城市、森林或空间氛围",
	"背景音乐": "按剧情和情绪变化的纯音乐",
	"人声":   "按要求生成对白或人物发声",
}

func (a sfxInput) checkDesign(c *AICatalog) error {
	if a.DesignVersion == "" {
		if c.Release != nil {
			return errors.New("该版本须选择已发布的声音方案")
		}
		return nil
	} // legacy single order
	if c.Offline || c.BillingLocked || c.Version != a.DesignVersion {
		return errors.New("发布方案、网络或计费状态已变化，请重新核对")
	}
	if c.Release != nil {
		if _, ok := a.soundPlan(c); ok {
			return nil
		}
		return errors.New("这个声音方案不能用了，请刷新后重选")
	}
	for _, cap := range c.Capabilities {
		if cap.ID != "sfx" {
			continue
		}
		for _, s := range cap.Services {
			if s.ID == a.ServiceID && s.Mode == a.Mode && s.Cloud && s.Available {
				return nil
			}
		}
	}
	return errors.New("没有可用的对应声音服务")
}

func (d designRequest) labels(p *Project) ([]string, error) {
	if d.Version == "" || d.Rev != p.Rev || d.StartUs < 0 || d.StartUs > p.DurationUs() || d.DurationUs < 100000 || d.DurationUs > 60*Second {
		return nil, errors.New("请核对工程版本、起点与生成时长")
	}
	if d.Mode == "sound" || d.Mode == "music" {
		if d.Count < 1 || d.Count > 5 || strings.TrimSpace(d.Prompt) == "" {
			return nil, errors.New("请输入描述，数量限 1–5 条")
		}
		labels := make([]string, d.Count)
		for i := range labels {
			labels[i] = fmt.Sprintf("%s %d", map[string]string{"music": "背景音乐", "sound": "音效"}[d.Mode], i+1)
		}
		return labels, nil
	}
	if d.Mode != "video" || d.DurationUs < 4*Second || d.StartUs > p.DurationUs()-d.DurationUs || len(d.Categories) < 1 || len(d.Categories) > 5 {
		return nil, errors.New("请选择 4–60 秒画面及声音类型")
	}
	ok := false
	for _, t := range p.Tracks {
		if t.Hidden || t.Kind != "video" {
			continue
		}
		for _, c := range t.Clips {
			if c.Kind != "video" || c.StartUs >= d.StartUs+d.DurationUs || c.EndUs() <= d.StartUs {
				continue
			}
			switch d.Scope {
			case "clip":
				ok = ok || c.ID == d.ClipID && c.StartUs == d.StartUs && c.DurationUs == d.DurationUs
			case "all":
				ok = d.StartUs == 0 && d.DurationUs == p.DurationUs()
			case "range":
				ok = true
			}
		}
	}
	if !ok {
		return nil, errors.New("选区没有可用视频或片段已变化")
	}
	seen := map[string]bool{}
	for _, label := range d.Categories {
		if seen[label] || soundDirections[label] == "" {
			return nil, errors.New("声音类型无效或重复")
		}
		seen[label] = true
	}
	return d.Categories, nil
}

func (e *Engine) designQuotes(ctx context.Context, d designRequest) (designQuote, error) {
	var group designQuote
	p, err := e.GetProject(d.ProjectID)
	if err != nil {
		return group, err
	}
	labels, err := d.labels(p)
	if err != nil {
		return group, err
	}
	session := e.AI.sfxSession()
	for _, label := range labels {
		if !session.matches(e.AI) {
			return designQuote{}, ErrNeedLogin
		}
		mode, prompt := "text", "仅生成独立音效。"
		if d.Mode == "music" {
			prompt = "仅创作背景音乐。"
		}
		if d.Mode == "video" {
			mode = "video"
			prompt = "按参考画面的动作时点和情绪，仅生成" + label + "（" + soundDirections[label] + "），排除其他类别。"
		}
		a := sfxInput{BatchSize: len(labels), DesignVersion: d.Version, ProjectID: p.ID, Rev: d.Rev, StartUs: d.StartUs, sfxParams: sfxParams{Mode: mode, ServiceID: d.ServiceID, DurationUs: d.DurationUs, Tracks: 1, Prompt: prompt + strings.TrimSpace(d.Prompt)}}
		out, err := e.sfxDispatch(ctx, a, "", true, "")
		if err != nil {
			return designQuote{}, err
		}
		q, ok := out.(sfxQuote)
		if !ok || q.Max > (1<<53-1)-group.Max {
			return designQuote{}, errors.New("无效的声音报价")
		}
		a.QuoteID = q.ID
		group.Lines = append(group.Lines, designLine{label, a, q})
		group.Max += q.Max
		group.Estimated += q.Estimate
	}
	return group, nil
}
func (s *Server) registerSFXDesign(api func(string, http.HandlerFunc)) {
	api("POST /api/cut/sfx/design/quote", func(w http.ResponseWriter, r *http.Request) {
		var d designRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF {
			fail(w, 400, errors.New("声音设计参数错误"))
			return
		}
		out, err := s.E.designQuotes(r.Context(), d)
		reply(w, out, err)
	})
}
