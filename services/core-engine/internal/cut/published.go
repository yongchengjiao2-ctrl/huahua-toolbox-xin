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

	"huahua-toolbox/core-engine/internal/cutjob"
)

var errChanged = errors.New("任务输入已变化，请核对工程和报价")
var errMedia = errors.New("素材无法处理或超过任务限制")

func (e *Engine) publishedInput(ctx context.Context, p *Project, features []string) (cutjob.Input, error) {
	in := cutjob.Input{Project: p.ID, Rev: p.Rev, Script: p.Script}
	total := 0
	for _, m := range p.Media {
		in.Sources = append(in.Sources, cutjob.Source{ID: m.ID, Kind: m.Kind, Duration: m.DurationUs})
		if slices.Contains(features, "cut.vision") && (m.Kind == "image" || m.Kind == "video") {
			if len(in.Frames) >= 32 {
				return in, errMedia
			}
			path, err := e.Thumbnail(ctx, p.ID, m.ID, m.DurationUs/2, 360)
			if err != nil {
				return in, errMedia
			}
			frame, err := publishedFrame(path)
			if err != nil {
				return in, err
			}
			total += len(frame)
			if total > 20<<20 {
				return in, errMedia
			}
			in.Frames = append(in.Frames, frame)
		}
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			in.Clips = append(in.Clips, cutjob.Clip{ID: c.ID, MediaID: c.MediaID, Start: c.StartUs, Duration: c.DurationUs})
		}
	}
	if len(in.Clips) > 4096 || len(in.Sources) > 1000 || len(in.Script) > 100000 {
		return in, errMedia
	}
	if slices.Contains(features, "cut.agent") && len(in.Clips) == 0 {
		return in, errors.New("请先在时间线添加片段")
	}
	if slices.Contains(features, "cut.copywrite") && !slices.ContainsFunc(in.Sources, func(m cutjob.Source) bool { return m.Kind == "video" || m.Kind == "image" }) {
		return in, errors.New("粗剪需要画面素材")
	}
	if slices.Contains(features, "cut.asr") {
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

type publishedID struct {
	Task    string `json:"taskId"`
	Project string `json:"projectId"`
	Digest  string `json:"digest"`
}

func (s *Server) runPublished(w http.ResponseWriter, r *http.Request) {
	var id publishedID
	if !readJSON(w, r, &id) {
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
	input, err := s.E.publishedInput(r.Context(), p, spec.Features)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if cutjob.Hash(input) != spec.InputHash {
		fail(w, 409, errChanged)
		return
	}
	var out cutjob.Output
	if err = h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-run", cutjob.Request{Task: id.Task, Input: input}, &out, nil); err != nil {
		fail(w, 400, err)
		return
	}
	if out.Task != id.Task || out.Project != p.ID || out.Rev != p.Rev || out.InputHash != spec.InputHash {
		fail(w, 409, errChanged)
		return
	}
	writePreview(w, out)
}

func writePreview(w http.ResponseWriter, out cutjob.Output) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"digest": cutjob.Hash(out), "text": out.Result.Text, "edit": out.Result.Edit, "audioUs": cutjob.WAVDuration(out.Result.Audio)})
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
		if err = s.E.commitPublished(out); err != nil {
			fail(w, 409, err)
			return
		}
		ack.Rev = out.Rev + 1
	}
	var confirmed struct{ Applied bool }
	if err := h.cloudJSON(r.Context(), "POST", gwPrefix+"/task-applied", ack, &confirmed, nil); err != nil || !confirmed.Applied {
		fail(w, 502, errors.New("已写入工程，请再次确认以补传回执，不会重复应用"))
		return
	}
	writeJSON(w, 200, ack)
}

// Persist the application marker in the same project revision as the edits.
// No operation type, file path or arbitrary Op JSON is accepted from the model.
func (e *Engine) commitPublished(out cutjob.Output) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.projects[out.Project]
	if p == nil {
		return errChanged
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
	result := out.Result
	var file string
	switch result.Feature {
	case "cut.copywrite":
		if result.Edit == nil || len(result.Edit.Cuts) == 0 || len(result.Edit.Cuts) > 128 {
			return errChanged
		}
		for _, c := range result.Edit.Cuts {
			ops = append(ops, mustOp("add_clip", c))
		}
	case "cut.agent":
		if result.Edit == nil {
			return errChanged
		}
		ops = append(ops, mustOp("trim_clip", map[string]any{"clipId": result.Edit.ClipID, "side": "right", "toUs": result.Edit.To}))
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
	case "cut.title", "cut.translate", "cut.vision", "cut.asr":
		if result.Text == "" {
			return errChanged
		}
		ops = append(ops, mustOp("add_text", map[string]any{"text": result.Text, "startUs": 0, "durationUs": max(p.DurationUs(), 3*Second)}))
	default:
		return errChanged
	}
	if work.AppliedTasks == nil {
		work.AppliedTasks = map[string]string{}
	}
	work.AppliedTasks[out.Task] = digest
	results, err := applyOperations(work, ops, nil)
	if err == nil {
		_, _, err = e.commitOperations(p, work, before, Actor{Kind: "ai"}, "应用已确认的剪辑方案", ops, results, true)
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
