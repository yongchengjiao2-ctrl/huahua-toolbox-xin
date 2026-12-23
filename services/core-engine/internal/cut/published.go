package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

var errChanged = errors.New("任务输入已变化，请核对工程和报价")
var errMedia = errors.New("素材无法处理或超过任务限制")

func (e *Engine) publishedInput(ctx context.Context, p *Project, features []string) (cutjob.Input, error) {
	in, err := e.roughInput(ctx, p, features, nil)
	if err == nil && slices.Contains(features, "cut.agent") && len(in.Clips) == 0 {
		err = errors.New("请先在时间线添加片段")
	}
	return in, err
}
func (e *Engine) roughInput(ctx context.Context, p *Project, features []string, ranges []cutjob.FrameRange) (cutjob.Input, error) {
	in := cutjob.Input{Project: p.ID, Rev: p.Rev, Script: p.Script}
	if len(features) == 1 && features[0] == "cut.translate" {
		if lines := translateScript(p); lines != "" {
			in.Script = lines
		}
	}
	total := 0
	for _, m := range p.Media {
		in.Sources = append(in.Sources, cutjob.Source{ID: m.ID, Kind: m.Kind, Duration: m.DurationUs})
	}
	if slices.Contains(features, "cut.vision") {
		var err error
		total, err = e.roughFrames(ctx, p, &in, ranges)
		if err != nil {
			return in, err
		}
	} else if len(ranges) > 0 {
		return in, errMedia
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			clip := cutjob.Clip{ID: c.ID, MediaID: c.MediaID, Start: c.StartUs, Duration: c.DurationUs}
			if slices.Contains(features, "cut.agent") {
				clip.Kind = c.Kind
			}
			in.Clips = append(in.Clips, clip)
		}
	}
	if len(in.Clips) > 4096 || len(in.Sources) > 1000 || len(in.Script) > 100000 {
		return in, errMedia
	}
	if slices.Contains(features, "cut.copywrite") && slices.Contains(features, "cut.tts") && strings.TrimSpace(cutjob.RoughScript(in.Script)) == "" {
		return in, errors.New("此粗剪方案含配音，请先填写剧本")
	}
	if slices.Contains(features, "cut.copywrite") && !slices.ContainsFunc(in.Sources, func(m cutjob.Source) bool { return m.Kind == "video" || m.Kind == "image" }) {
		return in, errors.New("粗剪需要画面素材")
	}
	if slices.Contains(features, "cut.asr") && !slices.Contains(features, "cut.agent") {
		id := ""
		if p.DurationUs() == 0 {
			if len(p.Media) != 1 {
				return in, errors.New("请先将素材放到时间线再识别")
			}
			id = p.Media[0].ID
		}
		if in.Duration() <= 0 || in.Duration() > 600*Second {
			return in, errMedia
		}
		path, _, err := e.ExtractAudio(ctx, p.ID, id, 0, 0, 16000)
		if err != nil {
			return in, errMedia
		}
		defer os.Remove(path)
		in.Audio, err = os.ReadFile(path)
		if err != nil || len(in.Audio)+total > 20<<20 || cutjob.WAVDuration(in.Audio) <= 0 {
			return in, errMedia
		}
	}
	return in, nil
}

func publishedFrame(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errMedia
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(f, 2<<20))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, errMedia
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, errMedia
	}
	img, _, err := image.Decode(io.LimitReader(f, 24<<20))
	if err != nil {
		return nil, errMedia
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, nil) != nil || buf.Len() > 2<<20 {
		return nil, errMedia
	}
	return buf.Bytes(), nil
}

const agentScriptBytes = 60000

// agentTurn is local-only. Freeze the user intent together with the project
// and the selected release without writing anything back to the saved script.
type agentTurn struct {
	Selected    []string            `json:"selected,omitempty"`
	FrameRanges []cutjob.FrameRange `json:"frameRanges,omitempty"`
	Instruction string              `json:"instruction"`
	Hash        string              `json:"hash"`
	Owner       string              `json:"owner"`
	Project     string              `json:"projectId"`
	Rev         int64               `json:"revision"`
	// Multi：多轮 Agent。它自己读素材、排计划，空时间线也能开始
	Multi bool `json:"multi,omitempty"`
}

func (h *AIHub) checkTurn(t *agentTurn) error {
	_, err := h.turnPlan(t)
	return err
}

func (h *AIHub) turnPlan(t *agentTurn) (catalog.ClientPlan, error) {
	var empty catalog.ClientPlan
	if t == nil {
		return empty, nil
	}
	if strings.TrimSpace(t.Instruction) == "" || !utf8.ValidString(t.Instruction) || utf8.RuneCountInString(t.Instruction) > 4000 || t.Project == "" || t.Hash == "" {
		return empty, errors.New("请输入 1 至 4000 字指令")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.releaseLocked()
	if !c.managed() || c.offline || !c.gatewayReady || c.data.Restricted || h.catalog == nil || h.catalog.BillingLocked || h.cloudUser == nil || t.Owner == "" || h.cloudUser.ID != t.Owner {
		return empty, errors.New("账号或 Skill 状态有变化，没有发送，积分没有动。请重新登录或稍后再试")
	}
	for _, plan := range c.data.Plans {
		if plan.Hash == t.Hash && (plan.FeatureID == "cut.agent" || plan.FeatureID == "cut.sfx.text" || plan.FeatureID == "cut.copywrite") {
			return plan, nil
		}
	}
	return empty, errors.New("站长更新了这个 Skill，请重新发送")
}

func (e *Engine) turnInput(ctx context.Context, p *Project, features []string, t *agentTurn) (cutjob.Input, error) {
	if t == nil {
		return e.publishedInput(ctx, p, features)
	}
	if p.ID != t.Project || p.Rev != t.Rev {
		return cutjob.Input{}, errChanged
	}
	plan, err := e.AI.turnPlan(t)
	if err != nil {
		return cutjob.Input{}, err
	}
	var expected []string
	for _, rate := range plan.Rates {
		expected = append(expected, rate.FeatureID)
	}
	if !matchesQuoteSteps(plan, expected, features) || !slices.Contains(features, plan.FeatureID) {
		return cutjob.Input{}, errChanged
	}
	view := *p
	if plan.FeatureID == "cut.copywrite" {
		heard := ""
		if !slices.Contains(features, "cut.asr") { // 没有云端识别步骤时，用本机听到的台词规划
			heard = e.transcriptFor(p, 30000)
		}
		payload, err := json.Marshal(struct {
			Script string `json:"已保存剧本"`
			Advice string `json:"本轮粗剪建议"`
			Heard  string `json:"素材里说的话（素材内秒数，只是素材）,omitempty"`
		}{p.Script, t.Instruction, heard})
		if err != nil {
			return cutjob.Input{}, err
		}
		view.Script = string(payload)
		return e.roughInput(ctx, &view, features, t.FrameRanges)
	}
	if len(t.FrameRanges) > 0 {
		return cutjob.Input{}, errChanged
	}
	if plan.FeatureID == "cut.sfx.text" {
		view.Script = t.Instruction
		return e.publishedInput(ctx, &view, features)
	}
	if len(t.Selected) > 256 {
		return cutjob.Input{}, errChanged
	}
	for _, id := range t.Selected {
		if _, _, c := p.FindClip(id); c == nil {
			return cutjob.Input{}, errChanged
		}
	}
	// 多轮 Agent 用 read_script 在本机读完整剧本，这里只带开头；不然几万字的剧本会超出一次请求的上限
	script, length := p.Script, 0
	if t.Multi && len(script) > agentScriptBytes {
		runes := []rune(script)
		script, length = string(runes[:min(len(runes), 8000)]), len(runes)
	}
	// Structured separation keeps quotes, newlines and arbitrary script text intact.
	payload, err := json.Marshal(struct {
		Script      string   `json:"已保存剧本"`
		Instruction string   `json:"本轮改片指令"`
		Selected    []string `json:"selected,omitempty"`
		Length      int      `json:"剧本总字数,omitempty"`
	}{script, t.Instruction, t.Selected, length})
	if err != nil {
		return cutjob.Input{}, err
	}
	view.Script = string(payload)
	if t.Multi {
		in, err := e.roughInput(ctx, &view, features, nil)
		if err == nil && len(in.Clips)+len(in.Sources) == 0 {
			err = errors.New("项目里还没有素材，请先导入视频、图片或声音再发送")
		}
		return in, err
	}
	return e.publishedInput(ctx, &view, features)
}

type publishedID struct {
	Agent   *agentTurn `json:"agent,omitempty"`
	Task    string     `json:"taskId"`
	Project string     `json:"projectId"`
	Digest  string     `json:"digest"`
}

func (s *Server) runPublished(w http.ResponseWriter, r *http.Request) {
	var id publishedID
	if !readJSON(w, r, &id) {
		return
	}
	if err := s.E.AI.checkTurn(id.Agent); err != nil {
		fail(w, 409, err)
		return
	}
	var spec struct {
		Project   string `json:"projectId"`
		Revision  int64
		Features  []string
		InputHash string
	}
	h := s.E.AI
	ref := map[string]string{"taskId": id.Task}
	if err := h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-input", ref, &spec, nil); err != nil {
		fail(w, 400, err)
		return
	}
	p, err := s.E.GetProject(id.Project)
	if err != nil || p.ID != spec.Project || p.Rev != spec.Revision {
		fail(w, 409, errChanged)
		return
	}
	input, err := s.E.turnInput(r.Context(), p, spec.Features, id.Agent)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if cutjob.Hash(input) != spec.InputHash {
		fail(w, 409, errChanged)
		return
	}
	if err := h.checkTurn(id.Agent); err != nil {
		fail(w, 409, err)
		return
	}
	var out cutjob.Output
	ctx := r.Context()
	var stream *cutjob.Stream
	if id.Agent != nil && cutjob.IsStream(r.Header.Get("Accept")) && slices.Contains(spec.Features, "cut.agent") {
		ctx, stream = cutjob.NewStream(ctx, w, id.Task)
	}
	if err = h.cloudJSON(ctx, "POST", gwPrefix+"/task-run", cutjob.Request{Task: id.Task, Input: input}, &out, nil); err != nil {
		if stream.End(nil, err) {
			return
		}
		fail(w, 400, err)
		return
	}
	if out.Task != id.Task || out.Project != p.ID || out.Rev != p.Rev || out.InputHash != spec.InputHash {
		if stream.End(nil, errChanged) {
			return
		}
		fail(w, 409, errChanged)
		return
	}
	if out.Result.Feature == "cut.agent" || slices.Contains(spec.Features, "cut.agent") {
		if out.Result.Feature != "cut.agent" || out.Result.Edit == nil || !out.Result.Edit.Valid(input, "cut.agent") {
			issue := agentFailure("agent_invalid_action")
			if !stream.End(nil, issue) {
				fail(w, 422, issue)
			}
			return
		}
	}
	if stream.End(previewData(out), nil) {
		return
	}
	writePreview(w, out)
}

func writePreview(w http.ResponseWriter, out cutjob.Output) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, previewData(out))
}
func previewData(out cutjob.Output) any {
	text := out.Result.Text
	if out.Result.Feature == "cut.asr" {
		_, text = asrSegments(out.Result) // 带时间的结果不把原始数据给用户看
	}
	return map[string]any{"digest": cutjob.Hash(out), "text": text, "edit": out.Result.Edit, "audioUs": cutjob.WAVDuration(out.Result.Audio), "audioTracks": out.Result.AudioTracks}
}

func (s *Server) applyPublished(w http.ResponseWriter, r *http.Request) {
	var id publishedID
	if !readJSON(w, r, &id) {
		return
	}
	h := s.E.AI
	w.Header().Set("Cache-Control", "no-store")
	p, err := s.E.GetProject(id.Project)
	if err != nil || id.Digest == "" || id.Project == "" {
		fail(w, 409, errChanged)
		return
	}
	ack := cutjob.Ack{Task: id.Task, Project: id.Project, Digest: id.Digest}
	if p.AppliedTasks[id.Task] == id.Digest {
		// The project was durably written but the browser may have lost the acknowledgement.
		var spec struct {
			Project  string `json:"projectId"`
			Revision int64
		}
		if err = h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-input", map[string]string{"taskId": id.Task}, &spec, nil); err != nil || spec.Project != id.Project {
			fail(w, 409, errChanged)
			return
		}
		ack.Rev = spec.Revision + 1
	} else {
		var out cutjob.Output
		if err = h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-result", map[string]string{"taskId": id.Task}, &out, nil); err != nil {
			fail(w, 400, err)
			return
		}
		if out.Task != id.Task || out.Project != id.Project || cutjob.Hash(out) != id.Digest {
			fail(w, 409, errChanged)
			return
		}
		if err = s.E.commitPublishedContext(r.Context(), out); err != nil {
			fail(w, 409, err)
			return
		}
		ack.Rev = out.Rev + 1
	}
	var confirmed struct{ Applied bool }
	if err := h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-applied", ack, &confirmed, nil); err != nil || !confirmed.Applied {
		fail(w, 502, errors.New("草稿已经改好，只差最后一步确认。请再点一次，不会重复改动"))
		return
	}
	writeJSON(w, 200, ack)
}

// Persist the application marker in the same project revision as the edits.
// No operation type, file path or arbitrary Op JSON is accepted from the model.
func (e *Engine) commitPublished(out cutjob.Output) error {
	return e.commitPublishedContext(context.Background(), out)
}
func (e *Engine) commitPublishedContext(ctx context.Context, out cutjob.Output) error {
	if out.Result.Feature == "cut.agent" {
		return e.applyAgent(ctx, out)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.projects[out.Project]
	if p == nil {
		return errChanged
	}
	if err := e.planBusyLocked(p.ID); err != nil {
		return err // 还没写入，也没有回执，计划结束后可以再点一次
	}
	digest := cutjob.Hash(out)
	if p.AppliedTasks[out.Task] == digest {
		return nil
	}
	if p.Rev != out.Rev {
		return errChanged
	}
	before := snapshot(p)
	work := restore(before)
	var ops []Op
	label := "应用已确认的剪辑方案"
	result := out.Result
	var file string
	var roughFiles []string
	switch result.Feature {
	case "cut.copywrite":
		var err error
		ops, err = roughOps(work, result.Edit)
		if err != nil {
			return err
		}
		sound, err := e.roughAudioOps(work, result, &roughFiles)
		if err != nil {
			for _, path := range roughFiles {
				_ = os.Remove(path)
			}
			return err
		}
		ops = append(ops, sound...)
	case "cut.tts", "cut.sfx.text":
		duration := cutjob.WAVDuration(result.Audio)
		if duration <= 0 {
			return errMedia
		}
		dir := filepath.Join(e.ProjectDir(p.ID), "generated")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		mid := newID("m")
		file = filepath.Join(dir, mid+".wav")
		if err := os.WriteFile(file, result.Audio, 0600); err != nil {
			return err
		}
		work.Media = append(work.Media, &Media{ID: mid, Kind: "audio", Path: file, Name: "AI 声音", DurationUs: duration, Source: "ai", HasAudio: true})
		ops = append(ops, mustOp("add_clip", map[string]any{"mediaId": mid, "startUs": 0, "durationUs": duration}))
	case "cut.asr":
		var estimated bool
		var err error
		if ops, estimated, err = asrOps(p, result); err != nil {
			return err
		}
		if label = "识别字幕"; estimated {
			label = "识别字幕（时间为估算，请核对）"
		}
	case "cut.title", "cut.translate", "cut.vision":
		if strings.TrimSpace(result.Text) == "" {
			return errChanged
		}
		switch result.Feature {
		case "cut.title":
			ops = append(ops, mustOp("add_text", map[string]any{"text": result.Text, "startUs": 0, "durationUs": 3 * Second}))
		case "cut.translate":
			var err error
			if ops, err = translateOps(work, result.Text); err != nil {
				return err
			}
			label = "字幕翻译"
		case "cut.vision":
			notes := sceneNotes(p, result.Text)
			for _, m := range p.Media { // 按素材顺序，结果稳定
				if text := notes[m.ID]; text != "" {
					ops = append(ops, mustOp("note_media", map[string]any{"mediaId": m.ID, "text": text}))
				}
			}
			label = "记下画面笔记"
		}
		if len(ops) == 0 {
			return errChanged
		}
	default:
		return errChanged
	}
	if work.AppliedTasks == nil {
		work.AppliedTasks = map[string]string{}
	}
	work.AppliedTasks[out.Task] = digest
	results, err := applyOperations(work, ops, nil)
	if err == nil && result.Feature == "cut.copywrite" {
		n := len(results) - len(result.AudioTracks)
		if n < 0 {
			err = errChanged
		} else {
			err = verifyRoughTimeline(p, work, result.Edit, results[:n])
			if err == nil {
				err = verifyRoughAudio(p, work, result.AudioTracks, results[n:])
			}
		}
	}
	if err == nil {
		_, _, err = e.commitOperations(p, work, before, Actor{Kind: "ai"}, label, ops, results, true)
	}
	if err != nil {
		for _, path := range roughFiles {
			_ = os.Remove(path)
		}
	}
	if err != nil && file != "" {
		_ = os.Remove(file)
	}
	return err
}

func (s *Server) publishedProgress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	params := url.Values{"projectId": {q.Get("projectId")}, "after": {q.Get("after")}}
	var feed json.RawMessage
	err := s.E.AI.cloudJSON(r.Context(), "GET", gwPrefix+"/task-progress?"+params.Encode(), nil, &feed, nil)
	reply(w, feed, err)
}

func (s *Server) cancelPublished(w http.ResponseWriter, r *http.Request) {
	var id publishedID
	if !readJSON(w, r, &id) {
		return
	}
	var out json.RawMessage
	err := s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-cancel", map[string]string{"taskId": id.Task}, &out, nil)
	reply(w, out, err)
}

func (s *Server) previewPublished(w http.ResponseWriter, r *http.Request) {
	var id publishedID
	if !readJSON(w, r, &id) {
		return
	}
	var out cutjob.Output
	if err := s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-result", map[string]string{"taskId": id.Task}, &out, nil); err != nil {
		fail(w, 400, err)
		return
	}
	if out.Task != id.Task || out.Project != id.Project || cutjob.Hash(out) != id.Digest {
		fail(w, 409, errChanged)
		return
	}
	writePreview(w, out)
}
