package cut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/creation"
)

type listenRequest struct {
	ProjectID string   `json:"projectId"`
	MediaID   string   `json:"mediaId"`
	LibraryID string   `json:"libraryId"`
	Expected  *sfxNote `json:"expected"`
	sfxNote
}
type listenResult struct {
	sfxNote
	Confidence          float64  `json:"confidence"`
	Model               string   `json:"model"`
	Cached              bool     `json:"cached"`
	PreviousTags        []string `json:"previousTags"`
	PreviousDescription string   `json:"previousDescription"`
	PreviousSyncUs      int64    `json:"previousSyncUs"`
}

var noteLock sync.Mutex
var listenSlot = make(chan struct{}, 1)

func soundToolDir() string {
	if home := os.Getenv("HUAHUA_CUT_SOUND_TOOLS"); home != "" {
		return home
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "sound-tools")
}
func soundPython() string {
	if p := os.Getenv("HUAHUA_CUT_PYTHON"); p != "" {
		return p
	}
	if b, err := os.ReadFile(filepath.Join(soundToolDir(), "python.txt")); err == nil && filepath.IsAbs(strings.TrimSpace(string(b))) {
		return strings.TrimSpace(string(b))
	}
	return "python"
}
func listenerConfig() (script, model string, err error) {
	script = filepath.Join(soundToolDir(), "listener", "listen.py")
	model = filepath.Join(soundToolDir(), "model")
	if _, e := exec.LookPath(soundPython()); e != nil {
		return "", "", errors.New("本机未配置听音所需 Python")
	}
	if _, e := os.Stat(script); e != nil {
		return "", "", errors.New("尚未安装本地听音程序")
	}
	if st, e := os.Stat(filepath.Join(model, "yamnet.onnx")); e != nil || st.Size() == 0 {
		return "", "", errors.New("本地听音模型未就绪")
	}
	return
}
func (e *Engine) readSoundAnnotations(pid string) (map[string]sfxNote, error) {
	notes := map[string]sfxNote{}
	data, err := os.ReadFile(filepath.Join(e.ProjectDir(pid), "sound-annotations.json"))
	if os.IsNotExist(err) {
		return notes, nil
	}
	if err != nil || json.Unmarshal(data, &notes) != nil || notes == nil {
		return nil, errors.New("工程标注文件不可读，原文件已保留")
	}
	return notes, nil
}
func (e *Engine) soundAnnotations(pid string) map[string]sfxNote {
	notes, _ := e.readSoundAnnotations(pid)
	return notes
}
func (e *Engine) listenTarget(a listenRequest) (*Media, sfxNote, error) {
	var prev sfxNote
	if a.ProjectID == "" || (a.LibraryID == "") == (a.MediaID == "") {
		return nil, prev, errors.New("请指定工程及单个音效")
	}
	p, err := e.GetProject(a.ProjectID)
	if err != nil {
		return nil, prev, err
	}
	if a.MediaID != "" {
		m := p.FindMedia(a.MediaID)
		if m == nil || m.Kind != "audio" {
			return nil, prev, errors.New("请选择本工程音频")
		}
		notes, err := e.readSoundAnnotations(p.ID)
		return m, notes[m.ID], err
	}
	lib := e.Music
	if strings.HasPrefix(a.LibraryID, "local_") {
		path, err := lib.localPath(a.LibraryID, "", "音效")
		if err != nil {
			return nil, prev, err
		}
		notes, err := lib.sfxNotes()
		note, ok := notes[a.LibraryID]
		if !ok {
			note.Tags = autoSFXTags(filepath.Base(path))
		}
		return &Media{ID: a.LibraryID, Kind: "audio", Path: path}, note, err
	}
	lib.init()
	if lib.lib == nil {
		return nil, prev, errors.New("无法读取工具箱音效库")
	}
	q := lib.lib.QueryAudioLibraryPaged(creation.AudioQueryOptions{Kind: "音效", PageSize: 1, Match: func(it *creation.AudioLibraryItem, _ string) bool { return it.ID == a.LibraryID }})
	if len(q.Items) != 1 {
		return nil, prev, errors.New("音效索引已变化，请刷新")
	}
	it := q.Items[0]
	notes, err := lib.sfxNotes()
	v, ok := notes[sfxNoteKey(&it)]
	if !ok {
		v.Tags = autoSFXTags(it.Name + " " + it.Category)
	}
	return &Media{ID: a.LibraryID, Kind: "audio", DurationUs: int64(it.DurationSeconds * 1e6)}, v, err
}
func (e *Engine) saveListenNote(a listenRequest) error {
	noteLock.Lock()
	defer noteLock.Unlock()
	m, prev, err := e.listenTarget(a)
	if err != nil {
		return err
	}
	if v := a.Expected; v != nil && (v.Description != prev.Description || v.SyncUs != prev.SyncUs || !slices.Equal(v.Tags, prev.Tags)) {
		return errors.New("标注已变化，请重新听音后再操作")
	}
	if len(a.Tags) > 24 || len([]rune(a.Description)) > 500 || a.SyncUs < 0 || m.DurationUs > 0 && a.SyncUs >= m.DurationUs {
		return errors.New("标签、描述或同步点超出范围")
	}
	for _, t := range a.Tags {
		if strings.TrimSpace(t) == "" || len([]rune(t)) > 32 {
			return errors.New("每个标签限 1 至 32 字")
		}
	}
	if a.LibraryID != "" {
		return e.Music.updateNote(a.LibraryID, a.sfxNote, false)
	}
	notes, err := e.readSoundAnnotations(a.ProjectID)
	if err != nil {
		return err
	}
	notes[m.ID] = a.sfxNote
	return sfxWrite(filepath.Join(e.ProjectDir(a.ProjectID), "sound-annotations.json"), mustJSON(notes))
}
func (e *Engine) listen(ctx context.Context, a listenRequest) (listenResult, error) {
	var out listenResult
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	select {
	case listenSlot <- struct{}{}:
		defer func() { <-listenSlot }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	script, model, err := listenerConfig()
	if err != nil {
		return out, err
	}
	m, prev, err := e.listenTarget(a)
	if err != nil {
		return out, err
	}
	src := m.Path
	if a.LibraryID != "" && src == "" {
		tmp, err := os.MkdirTemp(e.DataDir, "listen-")
		if err != nil {
			return out, err
		}
		defer os.RemoveAll(tmp)
		res, err := e.Music.lib.CopyAudioToDir(m.ID, tmp)
		if err != nil {
			return out, errors.New("音效文件无法访问，请检查共享盘")
		}
		src, _ = res["destPath"].(string)
	}
	if !e.FFmpeg.Available {
		return out, errors.New("未找到 FFmpeg")
	}
	dec := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", src, "-map", "0:a:0", "-vn", "-t", "60", "-ar", "16000", "-ac", "1", "-f", "s16le", "pipe:1")
	hideWindow(dec)
	pcm, err := dec.Output()
	if err != nil || len(pcm) < 64 {
		return out, errors.New("音频无法解码或过短")
	}
	hash := sha256.New()
	hash.Write(pcm)
	f, err := os.Open(script)
	if err != nil {
		return out, err
	}
	_, err = io.Copy(hash, f)
	f.Close()
	if err != nil {
		return out, err
	}
	files, _ := os.ReadDir(model)
	for _, v := range files {
		if stat, err := v.Info(); err == nil {
			fmt.Fprintf(hash, "%s:%d:%d", v.Name(), stat.Size(), stat.ModTime().UnixNano())
		}
	}
	cache := filepath.Join(e.DataDir, "listen-cache", fmt.Sprintf("%x.json", hash.Sum(nil)))
	if b, err := os.ReadFile(cache); err == nil && json.Unmarshal(b, &out) == nil && out.Model != "" && len(out.Tags) > 0 {
		out.Cached = true
	} else {
		cmd := exec.CommandContext(ctx, soundPython(), "-X", "utf8", script, "--model", model)
		hideWindow(cmd)
		cmd.Stdin = bytes.NewReader(pcm)
		raw, err := cmd.Output()
		if err != nil || json.Unmarshal(raw, &out) != nil || len(out.Tags) == 0 || out.Model == "" || out.SyncUs < 0 || out.SyncUs >= int64(len(pcm))*Second/32000 || out.Confidence < 0 || out.Confidence > 1 {
			return listenResult{}, errors.New("听音未获得有效结果，请检查音频是否静音或模型环境是否正常")
		}
		if os.MkdirAll(filepath.Dir(cache), 0700) == nil {
			_ = sfxWrite(cache, mustJSON(out))
		}
	}
	if m.DurationUs > 0 && out.SyncUs >= m.DurationUs {
		out.SyncUs = m.DurationUs - 1
	}
	out.PreviousTags = append([]string{}, prev.Tags...)
	out.PreviousSyncUs = prev.SyncUs
	out.PreviousDescription = prev.Description
	return out, nil
}
func (s *Server) registerListener(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/sfx/listener", func(w http.ResponseWriter, r *http.Request) {
		_, _, err := listenerConfig()
		v := map[string]any{"available": err == nil, "model": "本机听音 · 前 60 秒"}
		if err != nil {
			v["error"] = err.Error()
		}
		writeJSON(w, 200, v)
	})
	api("POST /api/cut/sfx/listen", func(w http.ResponseWriter, r *http.Request) {
		var a listenRequest
		if !readJSON(w, r, &a) {
			return
		}
		result, err := s.E.listen(r.Context(), a)
		reply(w, result, err)
	})
	api("POST /api/cut/sfx/listen/save", func(w http.ResponseWriter, r *http.Request) {
		var a listenRequest
		if !readJSON(w, r, &a) {
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.saveListenNote(a))
	})
	api("GET /api/cut/sfx/annotations", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.GetProject(r.URL.Query().Get("projectId"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		notes, err := s.E.readSoundAnnotations(p.ID)
		reply(w, map[string]any{"items": notes}, err)
	})
}
