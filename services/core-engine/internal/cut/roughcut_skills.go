package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// AI 粗剪里的「剪法」：真正执行内置 Skill（AIYOUMOVIE 带的 video-editing-skills 四个模块）里的脚本，
// 把结果变成修改计划（界面上点「应用」才改时间线，整组可撤销）。
//
// 界面上只显示名字，对应关系只在这里（后台按服务 ID 定价）：
//
//	rc.quickcut  花花快剪  ← auto-cut/scripts/suggest-cuts.mjs   在停顿和镜头切换处把长素材切成段
//	rc.polish    声音精修  ← audio-polish/scripts/trim-silence.mjs + loudnorm.mjs   剪掉停顿、响度统一到 -14 LUFS
//	rc.subs      逐字字幕  ← captions/scripts/transcribe.py（faster-whisper，本机识别）   按词时间戳生成字幕轨
//	rc.check     成片体检  ← render-qc/scripts/verify-render.mjs   检查最近一次导出的成片
//
// 脚本要本机有 Node.js 18+（逐字字幕还要 Python 3 + faster-whisper）；找不到时给出明确提示。
// 找 node / python 的顺序：HUAHUA_NODE / HUAHUA_PYTHON → 程序目录 tools\node、tools\python → PATH。

func (e *Engine) registerSkillRunners() {
	e.AI.RegisterLocal("rc.quickcut", runQuickCut)
	e.AI.RegisterLocal("rc.polish", runPolish)
	e.AI.RegisterLocal("rc.subs", runWordSubs)
	e.AI.RegisterLocal("rc.check", runRenderCheck)
}

func findTool(env string, names []string, sub string) string {
	if p := strings.TrimSpace(os.Getenv(env)); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, base := range []string{filepath.Join(dir, "tools", sub), filepath.Join(filepath.Dir(dir), "tools", sub)} {
			for _, n := range names {
				for _, c := range []string{filepath.Join(base, n+".exe"), filepath.Join(base, n)} {
					if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
						return c
					}
				}
			}
		}
	}
	for _, n := range names {
		// Windows 的 WindowsApps\python.exe 只是「去应用商店安装」的占位程序，运行会报错，跳过
		if p, err := exec.LookPath(n); err == nil && !strings.Contains(strings.ToLower(p), "windowsapps") {
			return p
		}
	}
	return ""
}

func (e *Engine) skillModule(mod string) (string, error) {
	root, err := e.Skills.builtinRoot()
	if err != nil {
		return "", err
	}
	for _, c := range []string{filepath.Join(root, "huahua-cut", "modules", mod), filepath.Join(root, "modules", mod)} {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("内置剪法 %s 不完整", mod)
}

// runSkill 运行一个 Skill 脚本，读取它打在 stdout 上的 JSON。
func (e *Engine) runSkill(ctx context.Context, mod, script string, args ...string) (map[string]any, error) {
	dir, err := e.skillModule(mod)
	if err != nil {
		return nil, err
	}
	var bin string
	if strings.HasSuffix(script, ".py") {
		bin = findTool("HUAHUA_PYTHON", []string{"python", "python3", "py"}, "python")
		if bin == "" {
			return nil, errors.New("这个剪法要用本机的 Python 3（以及 faster-whisper）：装好后再试，或把 python 放到程序目录的 tools\\python")
		}
	} else {
		bin = findTool("HUAHUA_NODE", []string{"node"}, "node")
		if bin == "" {
			return nil, errors.New("这个剪法要用本机的 Node.js 18+：装好后再试，或把 node.exe 放到程序目录的 tools\\node")
		}
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{filepath.Join(dir, "scripts", script)}, args...)...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if e.FFmpeg.Available {
		cmd.Env = append(cmd.Env, "FFMPEG_PATH="+e.FFmpeg.FFmpegPath, "FFPROBE_PATH="+e.FFmpeg.FFprobePath)
	}
	cmd.Env = append(cmd.Env, "PYTHONIOENCODING=utf-8")
	hideWindow(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var res map[string]any
	raw := bytes.TrimSpace(out.Bytes())
	if i := bytes.IndexByte(raw, '{'); i > 0 {
		raw = raw[i:]
	}
	if json.Unmarshal(raw, &res) != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("%s 运行失败：%s", script, clip(lastLine(msg), 200))
	}
	if ok, _ := res["ok"].(bool); !ok {
		code := 0
		if ee, ok := runErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		if script == "transcribe.py" && code == 3 {
			return res, errors.New("本机还没装语音识别组件 faster-whisper：在命令行运行 pip install faster-whisper 后再试")
		}
		if script == "transcribe.py" && code == 4 {
			return res, errors.New("识别模型下载失败（国内网络常见）：可先设置环境变量 HF_ENDPOINT=https://hf-mirror.com 再试，或把模型放到本机")
		}
		msg, _ := res["error"].(string)
		if msg == "" {
			msg = "失败"
		}
		if fix, ok := res["fix"].(string); ok {
			msg += "（" + fix + "）"
		}
		return res, fmt.Errorf("%s：%s", script, msg)
	}
	return res, nil
}

func numF(v any) float64 {
	f, _ := v.(float64)
	return f
}

// 素材内秒数是否落在片段用到的区间里（两端留 0.2 秒，不切出碎片）
func inClipSrc(c *Clip, sec float64) bool {
	us := int64(sec * 1e6)
	return us > c.InUs+200_000 && us < c.InUs+sourceSpan(c)-200_000
}

func skillCtx(us int64) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), scanTime(20*time.Minute, us))
}

// 花花快剪：auto-cut 的 suggest-cuts（镜头切换 + 停顿），在建议点切开主轨片段
func runQuickCut(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := editableVideos(p, in.ClipIDs)
	if len(clips) == 0 {
		return nil, errors.New("主轨没有可处理的片段")
	}
	var steps []*PlanStep

	for ci, c := range clips { // 已按时间倒序
		m := p.FindMedia(c.MediaID)
		if m == nil || m.Kind != "video" {
			continue
		}
		ctx, cancel := skillCtx(m.DurationUs)
		res, err := e.runSkill(ctx, "auto-cut", "suggest-cuts.mjs", "--input", m.Path, "--min-clip", "1.5", "--grid", "0", "--no-silence")
		cancel()
		if err != nil {
			return nil, err
		}
		cuts, _ := res["cuts"].([]any)
		reasons, _ := res["reasons"].([]any)
		var ts []float64
		why := map[float64]string{}
		for i, v := range cuts {
			s := numF(v)
			if i < len(reasons) && reasons[i] == "scene" && inClipSrc(c, s) {
				if _, ok := why[s]; ok {
					continue
				}
				why[s] = ""
				ts = append(ts, s)
				if i < len(reasons) {
					why[s], _ = reasons[i].(string)
				}
			}
		}
		sort.Slice(ts, func(i, j int) bool {
			if c.Reversed {
				return ts[i] < ts[j]
			}
			return ts[i] > ts[j]
		}) // 从后往前切，片段 ID 一直是左边那段
		prev := -1
		for _, s := range ts {
			at := scenePosition(c, int64(s*1e6)-c.InUs)
			fps := float64(max(p.FPS, 1))
			at = int64(math.Round(math.Round(float64(at)*fps/1e6) * 1e6 / fps))
			if at-c.StartUs < 250000 || c.StartUs+c.DurationUs-at < 250000 {
				continue
			}
			label := map[string]string{"scene": "镜头切换", "pause": "停顿", "grid": "等分"}[why[s]]
			if label == "" {
				label = "切点"
			}
			st := &PlanStep{Label: label + " " + fmtTC(at), Group: "镜头", Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": at})}
			if prev >= 0 { // 同一片段上的切开要按顺序（多光标会并行执行没有依赖的步骤）
				st.DependsOn = []int{prev}
			}
			steps = append(steps, st)
			prev = len(steps) - 1

		}
		progress(float64(ci+1) / float64(len(clips)))
	}
	return submitSceneCuts(e, p, clips, steps, "花花快剪")
}

// 含画面的草稿只调响度，纯音频工程才压缩静音。
func runPolish(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := targetClips(p, in.ClipIDs)
	if len(clips) == 0 {
		return nil, errors.New("主轨没有可处理的片段")
	}
	var steps []*PlanStep
	cuts, gains := 0, 0
	prevChainEnd := -1
	for ci, c := range clips {
		m := p.FindMedia(c.MediaID)
		if m == nil || c.Volume == 0 || (!m.HasAudio && m.Kind != "audio") {
			continue
		}
		ctx, cancel := skillCtx(m.DurationUs)
		loud, err := e.runSkill(ctx, "audio-polish", "loudnorm.mjs", "--input", m.Path, "--dry-run")
		if err == nil {
			before, _ := loud["before"].(map[string]any)
			target, _ := loud["target"].(map[string]any)
			if before != nil && target != nil && numF(before["i"]) > -70 {
				gainDB := numF(target["i"]) - numF(before["i"])
				vol := math.Min(4, math.Max(0.1, math.Pow(10, gainDB/20)*maxF(c.Volume, 1)))
				if math.Abs(gainDB) >= 1 {
					st := &PlanStep{Label: fmt.Sprintf("响度 %+.0f dB", gainDB), Group: "音频", Op: mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"volume": round2(vol)}})}
					if prevChainEnd >= 0 {
						st.DependsOn = []int{prevChainEnd}
					}
					steps = append(steps, st)
					prevChainEnd = len(steps) - 1 // 先调音量再切，切出来的段都带着新音量
					gains++
				}
			}
		}
		// Never ripple-delete pauses from picture or its sync audio.
		if m.Kind == "video" || c.Kind == "video" || len(editableVideos(p, nil)) > 0 {
			cancel()
			progress(float64(ci+1) / float64(len(clips)))
			continue
		}
		rep, err := e.runSkill(ctx, "audio-polish", "trim-silence.mjs", "--input", m.Path, "--all", "--report-only", "--min-gap", "0.6")
		cancel()
		if err != nil {
			return nil, err
		}
		keep, _ := rep["keep"].([]any)
		// 停顿 = 相邻两段保留之间的空隙；和片段用到的素材区间取交集（停顿可能跨片段边界）
		cs, ce := c.InUs, c.InUs+sourceSpan(c)
		var gaps []span
		for i := 0; i+1 < len(keep); i++ {
			ka, _ := keep[i].(map[string]any)
			kb, _ := keep[i+1].(map[string]any)
			ga, gb := max(int64(numF(ka["end"])*1e6), cs), min(int64(numF(kb["start"])*1e6), ce)
			if gb-ga > 200_000 {
				gaps = append(gaps, span{ga, gb})
			}
		}
		const edge = 40_000
		for i := len(gaps) - 1; i >= 0; i-- { // 从后往前：c.ID 一直是最左边那段
			g := gaps[i]
			ta, tb := toTimeline(c, g.a), toTimeline(c, g.b)
			ra, rb := fmt.Sprintf("p%d", cuts), fmt.Sprintf("q%d", cuts)
			var deps []int
			if prevChainEnd >= 0 {
				deps = []int{prevChainEnd}
			}
			label := fmt.Sprintf("删除停顿 %.1fs", float64(g.b-g.a)/1e6)
			switch atStart, atEnd := g.a-cs < edge, ce-g.b < edge; {
			case atStart && atEnd:
				steps = append(steps, &PlanStep{Label: label, Group: "镜头", Op: mustOp("delete_clips", map[string]any{"clipIds": []string{c.ID}}), DependsOn: deps})
			case atStart:
				steps = append(steps,
					&PlanStep{Label: "切开 " + fmtTC(tb), Group: "镜头", Ref: rb, Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": tb}), DependsOn: deps},
					&PlanStep{Label: label, Group: "镜头", Op: mustOp("delete_clips", map[string]any{"clipIds": []string{"$" + rb}})})
			case atEnd:
				steps = append(steps,
					&PlanStep{Label: "切开 " + fmtTC(ta), Group: "镜头", Ref: ra, Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": ta}), DependsOn: deps},
					&PlanStep{Label: label, Group: "镜头", Op: mustOp("delete_clips", map[string]any{"clipIds": []string{"$" + ra + "#1"}})})
			default:
				steps = append(steps,
					&PlanStep{Label: "切开 " + fmtTC(ta), Group: "镜头", Ref: ra, Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": ta}), DependsOn: deps},
					&PlanStep{Label: "切开 " + fmtTC(tb), Group: "镜头", Ref: rb, Op: mustOp("split_clip", map[string]any{"clipId": "$" + ra + "#1", "atUs": tb})},
					&PlanStep{Label: label, Group: "镜头", Op: mustOp("delete_clips", map[string]any{"clipIds": []string{"$" + rb}})})
			}
			prevChainEnd = len(steps) - 1
			cuts++
		}
		progress(float64(ci+1) / float64(len(clips)))
	}
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "声音已经很干净：没有明显停顿，响度也在目标附近"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "声音精修", fmt.Sprintf("剪掉 %d 处停顿，调整 %d 段响度", cuts, gains), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "cuts": cuts, "gains": gains})
}

func maxF(v, d float64) float64 {
	if v <= 0 {
		return d
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// 逐字字幕：captions 的 transcribe.py（faster-whisper 本机识别，词级时间戳），按停顿和字数分句写入字幕轨
func runWordSubs(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := targetClips(p, in.ClipIDs)
	type cue struct {
		StartUs    int64  `json:"startUs"`
		DurationUs int64  `json:"durationUs"`
		Text       string `json:"text"`
	}
	var cues []cue
	work := filepath.Join(e.DataDir, "skill-work")
	_ = os.MkdirAll(work, 0o755)
	for ci, c := range clips {
		m := p.FindMedia(c.MediaID)
		if m == nil || (!m.HasAudio && m.Kind != "audio") {
			continue
		}
		type word struct {
			Word       string
			Start, End float64
		}
		var wf struct {
			Words []word `json:"words"`
		}
		segs, local := []SpeechSeg(nil), false
		if a := e.analysisOf(p.ID, m.ID); a != nil && slices.ContainsFunc(a.Speech, func(s SpeechSeg) bool { return len(s.Words) > 0 }) {
			segs, local = a.Speech, true
		} else if e.Speech.Ready() {
			ctx, cancel := skillCtx(m.DurationUs)
			var err error
			segs, err = e.localSpeech(ctx, p.ID, m, nil)
			cancel()
			local = err == nil
		}
		if local { // 本机识别，免费
			for _, s := range segs {
				for _, w := range s.Words {
					wf.Words = append(wf.Words, word{w.T, float64(w.S) / 1e6, float64(w.E) / 1e6})
				}
			}
		} else if svc := e.AI.cloudService("asr"); svc != nil {
			// 已登录花花云端（或接了测试 API）：用云端识别，词级时间戳，不需要本机装 Python
			lo, hi := clipSourceRange(c)
			wav := filepath.Join(work, newID("asr")+".wav")
			ctx, cancel := skillCtx(m.DurationUs)
			_, err := ffmpegStderr(ctx, e, "-hide_banner", "-y", "-ss", secStr(lo), "-t", secStr(hi-lo), "-i", m.Path, "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav)
			if err != nil {
				cancel()
				return nil, err
			}
			var cost float64
			tr, err := e.AI.cloudTranscribe(ctx, svc.ID, wav, (hi-lo)/1e6, "", &cost)
			cancel()
			_ = os.Remove(wav)
			if err != nil {
				return nil, fmt.Errorf("云端识别失败：%v", err)
			}
			off := lo / 1e6
			for _, w := range tr.Words {
				wf.Words = append(wf.Words, word{w.Word, off + w.Start, off + w.End})
			}
			if len(wf.Words) == 0 {
				// 上游只给了句级时间戳：一句当一条
				for _, sg := range tr.Segments {
					wf.Words = append(wf.Words, word{sg.Text, off + sg.Start, off + sg.End})
				}
			}
			if len(wf.Words) == 0 && strings.TrimSpace(tr.Text) != "" {
				return nil, errors.New("现在接的识别服务只返回整段文字、没有时间戳，做不了逐字字幕：请换支持 verbose_json 的识别模型（如 whisper-1、whisper-large-v3）")
			}
		} else {
			out := filepath.Join(work, cacheKey(m.cacheID(), "words")+".words.json")
			ctx, cancel := skillCtx(m.DurationUs)
			_, err := e.runSkill(ctx, "captions", "transcribe.py", "--input", m.Path, "--out", out, "--model", "small", "--device", "cpu", "--compute-type", "int8")
			cancel()
			if err != nil {
				return nil, fmt.Errorf("%v\n\n也可以在「设置 → 剪辑与素材」下载本机语音识别，免费，不用装 Python", err)
			}
			b, err := os.ReadFile(out)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(b, &wf); err != nil {
				return nil, err
			}
		}
		// 分句：停顿超过 0.35 秒、或满 16 个字 / 7 个词就换一条
		var cur []string
		var a, last float64 = -1, 0
		flush := func() {
			if len(cur) == 0 {
				return
			}
			txt := joinWords(cur)
			if inClipSrc(c, a) || inClipSrc(c, last) {
				st, en := toTimeline(c, int64(a*1e6)), toTimeline(c, int64(last*1e6))
				st, en = max(st, c.StartUs), min(en, c.EndUs())
				if en-st > 150_000 {
					cues = append(cues, cue{st, en - st, txt})
				}
			}
			cur, a = nil, -1
		}
		for _, w := range wf.Words {
			if a >= 0 && (w.Start-last > 0.35 || utf8.RuneCountInString(joinWords(cur)) >= 16 || len(cur) >= 7) {
				flush()
			}
			if a < 0 {
				a = w.Start
			}
			cur = append(cur, strings.TrimSpace(w.Word))
			last = w.End
		}
		flush()
		progress(float64(ci+1) / float64(len(clips)))
	}
	if len(cues) == 0 {
		return json.Marshal(map[string]any{"message": "没有识别到人声"})
	}
	sort.Slice(cues, func(i, j int) bool { return cues[i].StartUs < cues[j].StartUs })
	steps := []*PlanStep{{Label: fmt.Sprintf("写入 %d 条字幕", len(cues)), Group: "字幕", Op: mustOp("set_captions", map[string]any{"cues": cues, "replace": true})}}
	plan, err := e.SubmitPlan(t.ProjectID, "逐字字幕", fmt.Sprintf("识别出 %d 条字幕", len(cues)), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "cues": len(cues)})
}

// joinWords：中文词直接相连，英文词之间加空格
func joinWords(ws []string) string {
	var sb strings.Builder
	for i, w := range ws {
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(ws[i-1])
			next, _ := utf8.DecodeRuneInString(w)
			if prev < 0x2E80 && next < 0x2E80 {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(w)
	}
	return sb.String()
}

// 成片体检：render-qc 的 verify-render 检查这个草稿最近一次导出的成片
func runRenderCheck(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	var job *ExportJob
	for _, j := range e.Export.List() {
		if j.ProjectID == t.ProjectID && j.Status == "done" && j.Output != "" && (job == nil || j.CreatedAt.After(job.CreatedAt)) {
			job = j
		}
	}
	if job == nil {
		return nil, errors.New("这个草稿还没有导出过成片：先导出一次 MP4 再体检")
	}
	if _, err := os.Stat(job.Output); err != nil {
		return nil, errors.New("最近导出的文件不在了：" + job.Output)
	}
	args := []string{"--input", job.Output}
	if job.Width > 0 && job.Height > 0 {
		args = append(args, "--size", fmt.Sprintf("%dx%d", job.Width, job.Height))
	}
	if job.FPS > 0 {
		args = append(args, "--fps", fmt.Sprint(job.FPS))
	}
	ctx, cancel := skillCtx(job.DurationUs)
	defer cancel()
	res, err := e.runSkill(ctx, "render-qc", "verify-render.mjs", args...)
	if err != nil && res == nil {
		return nil, err
	}
	progress(1)
	names := map[string]string{
		"file-not-empty": "文件完整", "has-video": "有画面", "resolution": "分辨率", "fps": "帧率",
		"min-duration": "时长下限", "max-duration": "时长上限", "has-audio": "有声音", "audio-not-silent": "声音不是静音",
		"true-peak": "峰值不爆音", "loudness-range": "响度在平台推荐范围", "audio-measurable": "响度可测",
		"black-ratio": "黑屏比例", "opens-on-content": "开头不是黑屏", "no-frozen-video": "没有卡住的画面",
	}
	var items []map[string]any
	checks, _ := res["checks"].([]any)
	for _, v := range checks {
		c, _ := v.(map[string]any)
		n, _ := c["name"].(string)
		label := names[n]
		if label == "" {
			label = n
		}
		items = append(items, map[string]any{"name": label, "ok": c["ok"], "level": c["level"], "value": c["value"], "expected": c["expected"]})
	}
	errs, _ := res["errors"].([]any)
	warns, _ := res["warnings"].([]any)
	msg := "成片体检通过"
	if len(errs) > 0 {
		msg = fmt.Sprintf("发现 %d 个问题", len(errs))
	} else if len(warns) > 0 {
		msg = fmt.Sprintf("通过，有 %d 条提醒", len(warns))
	}
	return json.Marshal(map[string]any{"message": msg, "file": job.Output, "report": items})
}
