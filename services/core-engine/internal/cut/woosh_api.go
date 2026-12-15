package cut

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var wooshSlot = make(chan struct{}, 1)

func wooshConfig() (root, python, script string, ok bool) {
	root = os.Getenv("HUAHUA_WOOSH_ROOT")
	if root == "" {
		b, _ := os.ReadFile(filepath.Join(soundToolDir(), "woosh-root.txt"))
		root = strings.TrimSpace(string(b))
	}
	if !filepath.IsAbs(root) {
		return
	}
	python = filepath.Join(root, ".venv", "Scripts", "python.exe")
	script = filepath.Join(soundToolDir(), "woosh", "run.py")
	for _, f := range []string{python, script, "Woosh-DFlow", "TextConditionerA", "Woosh-AE"} {
		if !filepath.IsAbs(f) {
			f = filepath.Join(root, "checkpoints", f, "weights.safetensors")
		}
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			return
		}
	}
	ok = true
	return
}
func (s *Server) registerWoosh(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/sfx/woosh", func(w http.ResponseWriter, r *http.Request) {
		_, _, _, ok := wooshConfig()
		writeJSON(w, 200, map[string]any{"available": ok, "busy": len(wooshSlot) > 0})
	})
	api("POST /api/cut/sfx/woosh", func(w http.ResponseWriter, r *http.Request) {
		var a sfxInput
		if !readJSON(w, r, &a) {
			return
		}
		out, err := s.E.woosh(r.Context(), a)
		reply(w, out, err)
	})
}
func (e *Engine) woosh(ctx context.Context, a sfxInput) (any, error) {
	root, python, script, ok := wooshConfig()
	if !ok {
		return nil, errors.New("本机未配置 Woosh 模型")
	}
	prompt := strings.TrimSpace(a.Prompt)
	if prompt == "" || len([]rune(prompt)) > 400 || a.DurationUs < 100000 || a.DurationUs > 5*Second {
		return nil, errors.New("请填写 1 至 400 字，时长 0.1 至 5 秒")
	}
	p, err := e.GetProject(a.ProjectID)
	if err != nil {
		return nil, err
	}
	select {
	case wooshSlot <- struct{}{}:
		defer func() { <-wooshSlot }()
	default:
		return nil, errors.New("已有本机生成任务，请等待完成")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	dir := filepath.Join(e.ProjectDir(p.ID), "woosh")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	id := newID("woosh")
	wav := filepath.Join(dir, id+".wav")
	defer os.Remove(wav)
	cmd := exec.CommandContext(ctx, python, "-X", "utf8", script, "--root", root, "--out", wav, "--duration", ff(float64(a.DurationUs)/1e6))
	hideWindow(cmd)
	cmd.Stdin = strings.NewReader(prompt)
	if err = cmd.Run(); err != nil {
		return nil, errors.New("Woosh 生成失败，请检查本机模型、可用内存和 Python 环境")
	}
	b, err := os.ReadFile(wav)
	if err != nil {
		return nil, err
	}
	tracks, err := e.sfxImport(ctx, p.ID, dir, id, []sfxAudio{{Name: clip(prompt, 70), MIME: "audio/wav", Data: b}})
	if err != nil {
		return nil, err
	}
	project, err := e.GetProject(p.ID)
	return map[string]any{"outputs": tracks, "project": project, "history": e.HistoryInfo(p.ID)}, err
}
