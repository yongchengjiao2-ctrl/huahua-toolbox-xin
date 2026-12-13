package editing

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed word_alignment.py
var wordAlignmentScript string

func localWhisperModel(info RoughCutToolInfo) string {
	roots := []string{os.Getenv("HUAHUA_WHISPER_MODEL"), info.ModelsDir}
	home, _ := os.UserHomeDir()
	roots = append(roots, filepath.Join(home, ".cache", "huggingface", "hub"))
	if runtime.GOOS == "windows" {
		for drive := 'C'; drive <= 'Z'; drive++ {
			root := fmt.Sprintf("%c:/YingceCanvas/versions", drive)
			dirs, _ := os.ReadDir(root)
			for i := len(dirs) - 1; i >= 0; i-- {
				if dirs[i].IsDir() {
					roots = append(roots, filepath.Join(root, dirs[i].Name(), "runtime", "models"))
				}
			}
		}
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		candidates := []string{root}
		for _, pattern := range []string{"*whisper*", "*whisper*/snapshots/*", "*whisper*/*"} {
			paths, _ := filepath.Glob(filepath.Join(root, pattern))
			candidates = append(candidates, paths...)
		}
		for _, p := range candidates {
			if isRegularFile(filepath.Join(p, "model.bin")) && isRegularFile(filepath.Join(p, "config.json")) && isRegularFile(filepath.Join(p, "tokenizer.json")) {
				return p
			}
		}
	}
	return ""
}

func localWordCues(ctx context.Context, info RoughCutToolInfo, media []ProbedMedia, lines []ExtractedDialogueLine, engine string) ([]ASRCue, error) {
	model := localWhisperModel(info)
	if model == "" {
		return nil, fmt.Errorf("未找到本地 faster-whisper 模型，请安装语音识别组件")
	}
	language := "zh"
	for _, line := range lines {
		if line.TextEn != "" {
			language = "en"
			break
		}
	}
	clips := []map[string]any{}
	var offset int64
	for _, m := range media {
		duration := m.DurationUs / 1000
		clips = append(clips, map[string]any{"path": m.Path, "offset": offset, "duration": duration})
		offset += duration
	}
	beam := 3
	if engine == "python" {
		beam = 5
	} else if engine == "vad_fallback" {
		beam = 1
	}
	input, err := json.Marshal(map[string]any{"model": model, "language": language, "lines": lines, "clips": clips, "beam": beam})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	python, _ := exec.LookPath("python")
	for _, exe := range []string{info.PythonExe, python} {
		if exe == "" || !filepath.IsAbs(exe) || strings.Contains(strings.ToLower(exe), "windowsapps") {
			continue
		}
		cmd := exec.CommandContext(ctx, exe, "-I", "-X", "utf8", "-c", wordAlignmentScript)
		cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1")
		cmd.Stdin = bytes.NewReader(input)
		data, e := cmd.Output()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if e != nil {
			err = e
			if exit, ok := e.(*exec.ExitError); ok {
				msg := strings.TrimSpace(string(exit.Stderr))
				if i := strings.LastIndex(msg, "\n"); i >= 0 {
					msg = msg[i+1:]
				}
				err = fmt.Errorf("语音识别失败：%s", msg)
			}
			continue
		}
		var cues []ASRCue
		if e = json.Unmarshal(data, &cues); e != nil {
			return nil, e
		}
		return cues, nil
	}
	if err == nil {
		err = fmt.Errorf("未检测到可运行 faster-whisper 的本机 Python")
	}
	return nil, err
}
