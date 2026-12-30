package cut

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Only a server-generated preview can carry these bindings. No file paths
// or import operations are accepted from the client.
type dialogAudioPlan struct {
	kind      string
	roles     []string // optional per-item roles for a combined dialog proposal
	prefix    int      // validated non-audio edits before the library placements
	preview   *Project // consumed before publication, never serialized
	items     []dialogAudioItem
	hashes    [][32]byte
	durations []int64
}

var errAudioUnavailable = errors.New("本机音频不可用或已变化，请检查音频库后重新预览")
var errAudioConflict = errors.New("选区已有同类声音，请调整范围，原轨已保留")

func (s *Server) previewDialogAudio(w http.ResponseWriter, r *http.Request, p *Project, in localEditInput) {
	w.Header().Set("Cache-Control", "no-store")
	reject := func(code, message string) { writeJSON(w, 400, map[string]string{"code": code, "error": message}) }
	count := 1
	if in.Count != nil {
		count = *in.Count
	}
	for _, t := range p.Tracks {
		if t.Kind == TrackAudio && t.AudioRole == in.Kind && t.Locked {
			reject("audio_locked", "请先解锁目标音轨")
			return
		}
	}
	ctx := r.Context()
	items, msg, err := s.E.matchDialogAudio(ctx, p, in.Kind, count, in.Query, in.At, in.Duration, in.ClipIDs, in.LibraryOnly)
	if err != nil {
		code := "audio_unavailable"
		if errors.Is(err, errDialogAudioInvalid) {
			code = "audio_invalid"
		}
		if errors.Is(err, errDialogAudioLocked) {
			code = "audio_locked"
		}
		reject(code, err.Error())
		return
	}
	if len(items) != count {
		reject("audio_unavailable", "本机可用音频不足，请减少数量或更换关键词")
		return
	}
	if in.LibraryOnly {
		for _, it := range items {
			if it.LibraryID == "" {
				reject("audio_unavailable", "本地库素材不足，请到「音频 → 本机库」绑定或补充素材后重试")
				return
			}
		}
	}
	a := &dialogAudioPlan{kind: in.Kind, items: items}
	title := "添加背景音乐"
	if in.Kind == "sfx" {
		title = fmt.Sprintf("添加 %d 条音效", count)
	}
	plan := &EditPlan{hurry: newHurry(), ID: newID("plan"), ProjectID: p.ID, Title: title, Summary: msg, Source: "本机对话", Status: "pending", Manual: true, NeedsApproval: true, expectedRev: &p.Rev, audio: a, CreatedAt: time.Now()}
	scratch, err := s.E.audioScratch()
	if err != nil {
		reject("audio_unavailable", errAudioUnavailable.Error())
		return
	}
	defer os.RemoveAll(scratch)
	work, ops, _, err := s.E.prepareDialogAudio(ctx, p, plan, scratch, false)
	if err != nil {
		if errors.Is(err, errAudioConflict) {
			reject("audio_conflict", errAudioConflict.Error())
		} else {
			reject("audio_unavailable", errAudioUnavailable.Error())
		}
		return
	}
	shown := append([]dialogAudioItem(nil), items...)
	shortened := false
	for i, item := range items {
		shown[i].DurationUs = a.durations[i]
		shortened = shortened || a.durations[i] < item.DurationUs
		plan.Steps = append(plan.Steps, &PlanStep{Label: item.Name, Group: "音频", Op: ops[i], Status: "waiting"})
	}
	if shortened {
		plan.Summary += "（较短素材按实际时长截取）"
	}
	for _, st := range plan.Steps {
		st.setCrew(crewAction(work, st.Op))
	}
	plan.Marks = diffMarks(p, work)
	e := s.E
	e.mu.Lock()
	current := e.projects[p.ID]
	if current == nil || current.Rev != p.Rev || ctx.Err() != nil {
		e.mu.Unlock()
		fail(w, 409, errChanged)
		return
	}
	plan.Cursors, plan.Pace = e.Settings.Cursors, e.Settings.Pace
	e.plans[plan.ID] = plan
	e.mu.Unlock()
	e.publishPlan(plan.ID, p.ID)
	writeJSON(w, 200, map[string]any{"message": plan.Summary, "planId": plan.ID, "items": shown})
}

func (e *Engine) audioScratch() (string, error) {
	return os.MkdirTemp(filepath.Join(e.DataDir, "projects"), ".dialog-audio-")
}

// Hash the same bytes we install. A rescan or a modified file invalidates approval.
func audioFingerprint(path, dest string) ([32]byte, error) {
	var sum [32]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return sum, errAudioUnavailable
	}
	h := sha256.New()
	var dst io.Writer = h
	var file *os.File
	if dest != "" {
		file, err = os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return sum, err
		}
		dst = io.MultiWriter(h, file)
	}
	n, err := io.Copy(dst, f)
	if file != nil {
		err = errors.Join(err, file.Close())
	}
	if err != nil || n != st.Size() {
		return sum, errAudioUnavailable
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// Stage on a detached project. New tracks are dedicated to this plan, so no
// existing clip is ever displaced, repacked or rewritten by an audio request.
func (e *Engine) prepareDialogAudio(ctx context.Context, p *Project, plan *EditPlan, scratch string, apply bool) (*Project, []Op, []*OpResult, error) {
	a := plan.audio
	staging := &Project{ID: filepath.Base(scratch)}
	work := cloneProject(p)
	var ops []Op
	var results []*OpResult
	if a.prefix > 0 {
		if a.prefix > len(plan.Steps) {
			return nil, nil, nil, errAudioUnavailable
		}
		var err error
		results, _, err = previewPlan(work, plan.Steps[:a.prefix], func(_ int, op Op, run func() (*OpResult, error)) (*OpResult, error) {
			if ctx.Err() != nil || apply && !e.planGate(ctx, plan.ID) {
				return nil, context.Canceled
			}
			ops = append(ops, op)
			return run()
		})
		if err != nil {
			return nil, nil, nil, err
		}
	}
	tracks := map[string]*Track{}
	// Loop a short selected song without duplicating its file on disk.
	type stagedSource struct {
		media  *Media
		digest [32]byte
	}
	sources := map[string]stagedSource{}
	if apply {
		if err := os.Mkdir(filepath.Join(scratch, "approved"), 0700); err != nil {
			return nil, nil, nil, err
		}
	}
	for i, it := range a.items {
		if ctx.Err() != nil || apply && !e.planGate(ctx, plan.ID) {
			return nil, nil, nil, context.Canceled
		}
		role := a.kind
		if len(a.roles) > 0 {
			role = a.roles[i]
		}
		tr := tracks[role]
		if tr == nil {
			name := "音效 · 对话"
			if role == "music" {
				name = "背景音乐 · 对话"
			}
			tr = addTrack(work, TrackAudio, name)
			tr.AudioRole = role
			tracks[role] = tr
		}
		if it.AtUs < 0 || it.DurationUs <= 0 || it.DurationUs > work.DurationUs()-it.AtUs {
			return nil, nil, nil, errAudioUnavailable
		}
		prior, repeated := sources[it.LibraryID]
		var err error
		m := prior.media
		if !repeated {
			m, err = e.stageDialogAudio(ctx, staging, it, role)
		}
		if err != nil || m == nil || m.Kind != "audio" || m.DurationUs <= 0 {
			return nil, nil, nil, errAudioUnavailable
		}
		d := min(it.DurationUs, m.DurationUs)
		if role == "music" && existingMusic(work, it.AtUs, it.AtUs+d) {
			return nil, nil, nil, errAudioConflict
		}
		if role == "sfx" {
			for _, t := range work.Tracks {
				for _, c := range t.Clips {
					if (t.AudioRole == "sfx" || c.SFXMeta != nil) && c.StartUs < it.AtUs+d && c.EndUs() > it.AtUs {
						return nil, nil, nil, errAudioConflict
					}
				}
			}
		}
		ext := strings.ToLower(filepath.Ext(m.Path))
		if !audioExts[ext] {
			return nil, nil, nil, errAudioUnavailable
		}
		filename := fmt.Sprintf("%02d%s", i, ext)
		dest := ""
		if apply {
			dest = filepath.Join(scratch, "approved", filename)
		}
		digest := prior.digest
		if !repeated {
			digest, err = audioFingerprint(m.Path, dest)
		}
		if err != nil {
			return nil, nil, nil, errAudioUnavailable
		}
		if apply {
			if digest != a.hashes[i] || d != a.durations[i] {
				return nil, nil, nil, errAudioUnavailable
			}
		} else {
			a.hashes = append(a.hashes, digest)
			a.durations = append(a.durations, d)
		}
		media := *m
		if !repeated {
			media.ID = newID("m")
			media.Name = it.Name
			media.Path = filepath.Join(e.ProjectDir(p.ID), plan.ID, filename)
			work.Media = append(work.Media, &media)
			if it.LibraryID != "" {
				sources[it.LibraryID] = stagedSource{&media, digest}
			}
		}
		if overlaps(tr, it.AtUs, d, "") {
			return nil, nil, nil, errAudioConflict
		}
		op := mustOp("add_clip", map[string]any{"mediaId": media.ID, "trackId": tr.ID, "startUs": it.AtUs, "durationUs": d})
		if role == "sfx" {
			vol := .65
			op = mustOp("place_sfx", placeSFXArgs{MediaID: media.ID, TrackID: tr.ID, TargetUs: &it.AtUs, DurationUs: d, Volume: &vol, FadeOutUs: min(d/4, 80000), SFXMeta: SFXMeta{EventID: newID("sfx"), LibraryID: it.LibraryID, Source: m.Source}})
		}
		result, err := Apply(work, op)
		if err != nil || result.TrackID != tr.ID || len(result.ClipIDs) != 1 {
			return nil, nil, nil, errAudioUnavailable
		}
		_, _, c := work.FindClip(result.ClipIDs[0])
		if c == nil || c.StartUs != it.AtUs || c.DurationUs != d {
			return nil, nil, nil, errAudioUnavailable
		}
		if role == "music" {
			c.Volume = .18
			c.FadeInUs = min(d/4, 700000)
			c.FadeOutUs = min(d/4, 1000000)
		}
		ops = append(ops, op)
		results = append(results, result)
	}
	return work, ops, results, nil
}

func (e *Engine) runDialogAudio(ctx context.Context, plan *EditPlan, before []byte, finished chan struct{}) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	p := restore(before)
	scratch, err := e.audioScratch()
	var work *Project
	var ops []Op
	var results []*OpResult
	if err == nil {
		defer os.RemoveAll(scratch)
		work, ops, results, err = e.prepareDialogAudio(ctx, p, plan, scratch, true)
	}
	for {
		e.mu.Lock()
		if !plan.paused || plan.stopped {
			break
		}
		wake := plan.wake
		e.mu.Unlock()
		<-wake
	}
	current := e.projects[p.ID]
	switch {
	case plan.stopped:
		plan.Status, plan.Error = "stopped", planStopped
	case current == nil || current.Rev != p.Rev:
		plan.Status, plan.Error = "failed", "工程已更新，请重新预览"
	case err != nil || ctx.Err() != nil:
		plan.Status, plan.Error = "failed", errAudioUnavailable.Error()
	default:
		// Publish all verified files together. If the project save fails, remove
		// only this attempt's private directory and leave the original snapshot intact.
		dst := filepath.Join(e.ProjectDir(p.ID), plan.ID)
		if err = os.Rename(filepath.Join(scratch, "approved"), dst); err == nil {
			_, _, err = e.commitOperations(current, work, before, Actor{Kind: "ui"}, plan.Title, ops, results, false)
			if err != nil {
				_ = os.RemoveAll(dst)
			}
		}
		if err != nil {
			plan.Status, plan.Error = "failed", "音频保存失败，未修改时间线，请检查磁盘空间"
		} else {
			e.histFor(p.ID).pushUndo(before, "计划："+plan.Title, plan.ID)
			for i, st := range plan.Steps {
				st.Op = ops[i]
				st.Status = "done"
				st.Result = results[i]
			}
			plan.Status = "done"
		}
	}
	now := time.Now()
	plan.DoneAt = &now
	e.releasePlanLocked(plan, finished)
	e.mu.Unlock()
	e.publishPlan(plan.ID, p.ID)
}

// Only server-held bindings can authorize playback. Resolve again and serve
// the very file descriptor whose contents match the proposed source.
func (s *Server) serveStudioSound(w http.ResponseWriter, r *http.Request, id string, n int) bool {
	e := s.E
	e.mu.Lock()
	p := e.plans[id]
	if p == nil || p.audio == nil || len(p.audio.roles) == 0 {
		e.mu.Unlock()
		return false
	}
	a := p.audio
	i := n - a.prefix
	if p.Status != "pending" || i < 0 || i >= len(a.items) || n >= len(p.Steps) || p.Steps[n].PreviewSound == "" {
		e.mu.Unlock()
		fail(w, 404, errors.New("没有这段试听"))
		return true
	}
	item, kind, digest, owner := a.items[i], a.roles[i], a.hashes[i], p.dialogOwner
	e.mu.Unlock()
	login, err := e.AI.currentDialogLogin()
	if err != nil || owner == "" || login.owner() != owner {
		fail(w, 403, errors.New("请使用生成方案的工具箱账号"))
		return true
	}
	ctx := r.Context()
	sources := e.dialogLibrary(ctx, dialogFixedDisks(), kind, "", item.LibraryID, 1, false)
	if len(sources) != 1 || sources[0].name != item.Name {
		fail(w, 409, errAudioUnavailable)
		return true
	}
	f, err := os.Open(sources[0].path)
	if err != nil {
		fail(w, 409, errAudioUnavailable)
		return true
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		fail(w, 409, errAudioUnavailable)
		return true
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil || [32]byte(h.Sum(nil)) != digest {
		fail(w, 409, errAudioUnavailable)
		return true
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		fail(w, 409, errAudioUnavailable)
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, filepath.Base(f.Name()), info.ModTime(), f)
	return true
}
