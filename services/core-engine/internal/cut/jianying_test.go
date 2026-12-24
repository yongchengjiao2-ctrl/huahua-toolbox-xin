package cut

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 导出剪映草稿：结构自洽（素材引用、时间范围、转场、关键帧、曲线变速、生成的素材文件）并登记到剪映草稿列表。
func TestExportJianyingDraft(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "clip.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=320x240:r=30:d=10", "-f", "lavfi", "-i", "sine=f=330:d=10",
		"-shortest", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac")
	pic := filepath.Join(dir, "pic.png")
	synth(t, e, pic, "-f", "lavfi", "-i", "color=c=blue:s=200x100", "-frames:v", "1")
	tone := filepath.Join(dir, "tone.wav")
	synth(t, e, tone, "-f", "lavfi", "-i", "sine=frequency=440:duration=8:sample_rate=48000")

	p, _ := e.CreateProject("剪映 导出", "9:16")
	p, added, fails, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid, pic, tone})
	if err != nil || len(added) != 3 {
		t.Fatalf("导入失败: %v %v", err, fails)
	}
	mid := map[string]string{}
	for _, m := range added {
		mid[m.Name[:2]] = m.ID
	}
	j := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	var mainID, audioID string
	for _, tr := range p.Tracks {
		if tr.Main {
			mainID = tr.ID
		}
		if tr.Kind == TrackAudio {
			audioID = tr.ID
		}
	}
	// 主轨：视频（子弹时间 + 关键帧 + 调色 + 特效）→ 倒放视频（转场 叠化）→ 图片（转场 故障）→ 定格
	r := do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["cl"], "trackId": mainID, "inUs": Second, "durationUs": 4 * Second})},
		Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["cl"], "trackId": mainID, "inUs": 5 * Second, "durationUs": 2 * Second})},
		Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["pi"], "trackId": mainID, "durationUs": 2 * Second})})
	aID, bID, cID := r[0].ClipIDs[0], r[1].ClipIDs[0], r[2].ClipIDs[0]
	do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": aID, "patch": map[string]any{"ramp": map[string]any{"preset": "bullet"},
		"grade": map[string]any{"look": "cyber", "intensity": 0.8, "exposure": 0.2, "contrast": -0.1, "temperature": 0.3}, "effects": []string{"shake"},
		"transform": map[string]any{"x": 0.1, "y": -0.2, "scale": 1.2, "rotation": 10, "opacity": 0.9, "flipX": true}, "fadeInUs": Second / 2}})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": aID, "property": "scale", "atUs": 0, "value": 1, "ease": "inout"})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": aID, "property": "scale", "atUs": 2 * Second, "value": 1.5, "ease": "hold"})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": aID, "property": "scale", "atUs": 3 * Second, "value": 1})},
		Op{Type: "set_clip", Args: j(map[string]any{"clipId": bID, "patch": map[string]any{"reversed": true, "transitionIn": map[string]any{"kind": "dissolve", "durationUs": Second / 2}}})},
		Op{Type: "set_clip", Args: j(map[string]any{"clipId": cID, "patch": map[string]any{"transitionIn": map[string]any{"kind": "glitch", "durationUs": Second}}})})
	p, _ = e.GetProject(p.ID)
	_, _, cc := p.FindClip(cID)
	do(Op{Type: "freeze_frame", Args: j(map[string]any{"clipId": aID, "atUs": Second, "durationUs": Second})})
	// 色块轨、文字、字幕、音频
	r = do(Op{Type: "add_track", Args: j(map[string]any{"kind": "video", "name": "色块"})})
	do(Op{Type: "add_solid", Args: j(map[string]any{"color": "#FF5FA2", "trackId": r[0].TrackID, "startUs": Second, "durationUs": Second})})
	do(Op{Type: "add_text", Args: j(map[string]any{"text": "花花剪辑\n第二行", "startUs": 0, "durationUs": 3 * Second,
		"style": map[string]any{"size": 0.08, "color": "#FFD27A", "stroke": "#5A2A00", "strokeWidth": 0.16, "background": "rgba(0,0,0,.55)", "bold": true, "animation": "pop"}})})
	do(Op{Type: "set_captions", Args: j(map[string]any{"cues": []map[string]any{{"startUs": 0, "durationUs": Second, "text": "第一句"}, {"startUs": Second, "durationUs": Second, "text": "第二句"}}})})
	r = do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["to"], "trackId": audioID, "startUs": 0, "durationUs": 6 * Second})})
	auID := r[0].ClipIDs[0]
	do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": auID, "patch": map[string]any{"ramp": map[string]any{"preset": "montage"}, "volume": 0.8, "fadeOutUs": Second}})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": auID, "property": "volume", "atUs": 0, "value": 0})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": auID, "property": "volume", "atUs": Second, "value": 0.8})})
	p, _ = e.GetProject(p.ID)

	// 剪映草稿目录：已有 root_meta_info.json（模拟剪映的草稿根目录）
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "root_meta_info.json"), []byte(`{"all_draft_store":[],"draft_ids":0,"root_path":"`+filepath.ToSlash(root)+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: root, Format: "jianying"})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatalf("导出失败: %s", jb.Error)
	}
	t.Logf("草稿 %s，提醒：%v", jb.Output, jb.Warnings)
	if filepath.Dir(jb.Output) != root || filepath.Base(jb.Output) != "剪映 导出" {
		t.Fatalf("草稿目录 %s", jb.Output)
	}
	for _, w := range []string{"色温", "赛博朋克"} {
		if !strings.Contains(strings.Join(jb.Warnings, "\n"), w) {
			t.Errorf("提醒里缺少 %s：%v", w, jb.Warnings)
		}
	}
	if strings.Contains(strings.Join(jb.Warnings, "\n"), "文字动画") {
		t.Errorf("文字动画「弹出」已写成剪映「弹入」，不该再提醒：%v", jb.Warnings)
	}

	var doc struct {
		Duration  int64                       `json:"duration"`
		Canvas    map[string]any              `json:"canvas_config"`
		Materials map[string][]map[string]any `json:"materials"`
		Tracks    []struct {
			Type      string           `json:"type"`
			Name      string           `json:"name"`
			Attribute int              `json:"attribute"`
			Segments  []map[string]any `json:"segments"`
		} `json:"tracks"`
	}
	loadJSON(t, filepath.Join(jb.Output, "draft_content.json"), &doc)
	if doc.Duration != p.DurationUs() || doc.Canvas["width"].(float64) != 1080 || doc.Canvas["height"].(float64) != 1920 {
		t.Fatalf("时长 / 画布不对：%d %v", doc.Duration, doc.Canvas)
	}
	if fx := doc.Materials["video_effects"]; len(fx) == 0 || fx[0]["name"] != "抖动" || fx[0]["resource_id"] != "6706773500796867084" {
		t.Fatalf("特效「抖动」应写成剪映特效：%v", fx)
	}
	ids := map[string]string{} // 素材 id → 分类
	for kind, list := range doc.Materials {
		for _, m := range list {
			ids[m["id"].(string)] = kind
		}
	}
	types := []string{}
	for _, tr := range doc.Tracks {
		types = append(types, tr.Type+":"+tr.Name)
	}
	if got := strings.Join(types, ","); got != "video:主轨,video:色块,text:字幕,text:文本,audio:音频" {
		t.Fatalf("轨道顺序 %s", got)
	}
	num := func(v any) int64 { f, _ := v.(float64); return int64(f) }
	rng := func(v any) (int64, int64) { m := v.(map[string]any); return num(m["start"]), num(m["duration"]) }
	main := doc.Tracks[0].Segments
	if len(main) != 5 { // 视频（定格切成两段）+ 定格 + 倒放 + 图片
		t.Fatalf("主轨片段数 %d", len(main))
	}
	for ti, tr := range doc.Tracks {
		for _, s := range tr.Segments {
			if num(s["render_index"]) != int64(ti) {
				t.Fatalf("render_index %v（轨道 %d）", s["render_index"], ti)
			}
			kind := ids[s["material_id"].(string)]
			want := map[string]string{"video": "videos", "audio": "audios", "text": "texts"}[tr.Type]
			if kind != want {
				t.Fatalf("%s 轨片段引用了 %q 素材", tr.Type, kind)
			}
			for _, ref := range s["extra_material_refs"].([]any) {
				if ids[ref.(string)] == "" {
					t.Fatalf("引用了不存在的素材 %v", ref)
				}
			}
			ts, td := rng(s["target_timerange"])
			lo, hi := int64(0), td // 文字从片段开头算；视频、声音的关键帧按素材时间记
			if src, ok := s["source_timerange"].(map[string]any); ok && tr.Type != "text" {
				start, n := rng(src)
				lo, hi = start, start+n+1
			}
			for _, kl := range s["common_keyframes"].([]any) {
				last := int64(-1)
				for _, k := range kl.(map[string]any)["keyframe_list"].([]any) {
					off := num(k.(map[string]any)["time_offset"])
					if off <= last || off < lo || off > hi {
						t.Fatalf("关键帧时间 %d（应在 %d 到 %d，上一帧 %d）", off, lo, hi, last)
					}
					last = off
				}
			}
			if st, ok := s["source_timerange"].(map[string]any); ok && tr.Type != "text" {
				ss, sd := rng(st)
				var mat map[string]any
				for _, m := range doc.Materials[kind] {
					if m["id"] == s["material_id"] {
						mat = m
					}
				}
				if ss < 0 || ss+sd > num(mat["duration"])+1 {
					t.Fatalf("素材区间 [%d,+%d] 超出素材长度 %v", ss, sd, mat["duration"])
				}
				path := mat["path"].(string)
				if !filepath.IsAbs(filepath.FromSlash(path)) {
					t.Fatalf("素材路径不是绝对路径：%s", path)
				}
				if _, err := os.Stat(filepath.FromSlash(path)); err != nil {
					t.Fatalf("素材文件不存在：%s", path)
				}
			}
			_ = ts
		}
	}
	// 第一段视频：曲线变速、画面变换、关键帧、滤镜、淡入
	a0 := main[0]
	clip := a0["clip"].(map[string]any)
	if clip["rotation"].(float64) != 10 || clip["alpha"].(float64) != 0.9 || !clip["flip"].(map[string]any)["horizontal"].(bool) ||
		clip["transform"].(map[string]any)["y"].(float64) != -0.2 {
		t.Fatalf("画面变换 %v", clip)
	}
	props := map[string]int{}
	for _, kl := range a0["common_keyframes"].([]any) {
		m := kl.(map[string]any)
		props[m["property_type"].(string)] = len(m["keyframe_list"].([]any))
	}
	if props["KFTypeScaleX"] < 5 || props["KFTypeBrightness"] != 1 || props["KFTypeContrast"] != 1 {
		t.Fatalf("关键帧 %v", props)
	}
	refKinds := func(s map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, ref := range s["extra_material_refs"].([]any) {
			for _, m := range doc.Materials[ids[ref.(string)]] {
				if m["id"] == ref {
					out[ids[ref.(string)]] = m
				}
			}
		}
		return out
	}
	rk := refKinds(a0)
	if sp := rk["speeds"]; sp == nil || num(sp["mode"]) != 0 || sp["speed"].(float64) != 1.5 { // 前 1 秒落在曲线的平段
		t.Fatalf("平段变速 %v", rk["speeds"])
	}
	if sp := refKinds(main[2])["speeds"]; sp == nil || num(sp["mode"]) != 1 || len(sp["curve_speed"].(map[string]any)["speed_points"].([]any)) < 4 {
		t.Fatalf("曲线变速 %v", sp)
	}
	if rk["effects"] == nil || rk["effects"]["name"] != "赛博朋克" || rk["audio_fades"] == nil {
		t.Fatalf("滤镜 / 淡入 %v", rk)
	}
	if v := a0["volume"].(float64); v != 1 {
		t.Fatalf("视频原声音量 %v", v)
	}
	// 转场挂在前一个片段上：主轨 [视频前段, 定格, 视频后段, 倒放, 图片]
	if tr := refKinds(main[2])["transitions"]; tr == nil || tr["name"] != "叠化" || num(tr["duration"]) != Second/2 {
		t.Fatalf("叠化转场 %v", tr)
	}
	if tr := refKinds(main[3])["transitions"]; tr == nil || tr["name"] != "故障" || num(tr["duration"]) != min(Second, cc.DurationUs) {
		t.Fatalf("故障转场 %v", tr)
	}
	// 倒放：引用草稿里生成的正放文件，入点 0
	var revPath string
	for _, m := range doc.Materials["videos"] {
		if strings.Contains(m["path"].(string), "/Resources/huahua/reverse_") {
			revPath = filepath.FromSlash(m["path"].(string))
		}
	}
	if revPath == "" || !strings.HasPrefix(revPath, jb.Output) {
		t.Fatal("倒放素材没有生成在草稿目录里")
	}
	if out, err := exec.Command(e.FFmpeg.FFprobePath, "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", revPath).Output(); err != nil || !strings.Contains(string(out), "audio") {
		t.Fatalf("倒放文件不可用：%v %s", err, out)
	}
	if s, _ := rng(main[3]["source_timerange"]); s != 0 {
		t.Fatalf("倒放片段入点 %d", s)
	}
	// 色块 / 定格：图片素材
	nPhoto := 0
	for _, m := range doc.Materials["videos"] {
		if m["type"] == "photo" {
			nPhoto++
		}
	}
	if nPhoto != 3 {
		t.Fatalf("图片类素材 %d 个（图片 + 定格 + 色块）", nPhoto)
	}
	// 文字：内容、样式、背景；字幕类型 subtitle
	var txt, sub map[string]any
	for _, m := range doc.Materials["texts"] {
		if m["type"] == "text" {
			txt = m
		} else if sub == nil {
			sub = m
		}
	}
	var tc struct {
		Text   string `json:"text"`
		Styles []struct {
			Size    float64 `json:"size"`
			Bold    bool    `json:"bold"`
			Strokes []any   `json:"strokes"`
			Fill    struct {
				Content struct {
					Solid struct {
						Color []float64 `json:"color"`
					} `json:"solid"`
				} `json:"content"`
			} `json:"fill"`
		} `json:"styles"`
	}
	if err := json.Unmarshal([]byte(txt["content"].(string)), &tc); err != nil {
		t.Fatal(err)
	}
	if tc.Text != "花花剪辑\n第二行" || !tc.Styles[0].Bold || len(tc.Styles[0].Strokes) != 1 || tc.Styles[0].Size < 11 ||
		tc.Styles[0].Fill.Content.Solid.Color[0] != 1 || txt["background_color"] != "#000000" || txt["background_alpha"].(float64) != 0.55 {
		t.Fatalf("文字素材 %v / %+v", txt, tc)
	}
	if sub == nil || sub["type"] != "subtitle" || len(doc.Tracks[2].Segments) != 2 {
		t.Fatalf("字幕 %v", sub)
	}
	// 音频：曲线变速、淡出、音量关键帧
	au := doc.Tracks[4].Segments[0]
	if au["clip"] != nil || au["volume"].(float64) != 0.8 {
		t.Fatalf("音频片段 %v", au)
	}
	if rk := refKinds(au); rk["audio_fades"] == nil || num(rk["audio_fades"]["fade_out_duration"]) != Second || num(rk["speeds"]["mode"]) != 1 {
		t.Fatalf("音频淡出 / 曲线 %v", rk)
	}
	// 元信息与剪映草稿列表
	var meta map[string]any
	loadJSON(t, filepath.Join(jb.Output, "draft_meta_info.json"), &meta)
	if meta["draft_name"] != "剪映 导出" || num(meta["tm_duration"]) != p.DurationUs() || meta["draft_fold_path"] != filepath.ToSlash(jb.Output) {
		t.Fatalf("draft_meta_info %v", meta)
	}
	b, _ := os.ReadFile(filepath.Join(root, "root_meta_info.json"))
	if !strings.Contains(string(b), filepath.ToSlash(jb.Output)) {
		t.Fatalf("没有登记到 root_meta_info.json：%s", b)
	}
	entries, _ := os.ReadDir(root)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".huahua-jy-") {
			t.Fatalf("暂存目录没有清理：%s", en.Name())
		}
	}

	// 复制素材模式：草稿目录自带素材；同名草稿自动加序号
	job, err = e.Export.Enqueue(p.ID, "mcp", ExportOptions{Dir: root, Format: "jianying", CopyMedia: true})
	if err != nil {
		t.Fatal(err)
	}
	jb2 := waitExport(t, e, job.ID)
	if jb2.Status != "done" || filepath.Base(jb2.Output) != "剪映 导出 (2)" {
		t.Fatalf("第二次导出 %s %s", jb2.Status, jb2.Output)
	}
	loadJSON(t, filepath.Join(jb2.Output, "draft_content.json"), &doc)
	for _, kind := range []string{"videos", "audios"} {
		for _, m := range doc.Materials[kind] {
			if !strings.HasPrefix(m["path"].(string), filepath.ToSlash(jb2.Output)+"/Resources/") {
				t.Fatalf("复制模式下素材仍指向外部：%v", m["path"])
			}
		}
	}
}

func loadJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s 不是合法 JSON：%v", path, err)
	}
}

// R2 的画面 / 音频 / 文字参数写进剪映草稿：能对应的写入，不能对应的给出提醒。
func TestJianyingR2Params(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "clip.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=320x240:r=30:d=6", "-f", "lavfi", "-i", "sine=f=330:d=6",
		"-shortest", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac")
	pic := filepath.Join(dir, "pic.png")
	synth(t, e, pic, "-f", "lavfi", "-i", "color=c=blue:s=200x100", "-frames:v", "1")
	tone := filepath.Join(dir, "voice.wav")
	synth(t, e, tone, "-f", "lavfi", "-i", "sine=f=220:d=3")
	p, _ := e.CreateProject("参数", "9:16")
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid, pic, tone})
	if err != nil || len(added) != 3 {
		t.Fatal(err)
	}
	j := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		{Type: "add_clip", Args: j(map[string]any{"mediaId": added[0].ID, "durationUs": 2 * Second})},
		{Type: "add_clip", Args: j(map[string]any{"mediaId": added[0].ID, "inUs": 2 * Second, "durationUs": 2 * Second})},
		{Type: "add_clip", Args: j(map[string]any{"mediaId": added[1].ID, "durationUs": 2 * Second})},
		{Type: "add_clip", Args: j(map[string]any{"mediaId": added[2].ID, "startUs": 0, "durationUs": 2 * Second})},
		{Type: "add_text", Args: j(map[string]any{"text": "斜体字", "startUs": 0, "durationUs": Second,
			"style": map[string]any{"size": 0.06, "color": "#FFFFFF", "italic": true, "letterSpacing": 0.1, "lineHeight": 1.5, "shadow": "#000000", "animation": "typewriter"}})},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, b, c, au := r[0].ClipIDs[0], r[1].ClipIDs[0], r[2].ClipIDs[0], r[3].ClipIDs[0]
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		{Type: "set_clip", Args: j(map[string]any{"clipId": a, "patch": map[string]any{"crop": map[string]any{"l": 0.1, "t": 0.2, "r": 0.1, "b": 0}, "transform": map[string]any{"flipY": true, "scale": 1, "opacity": 1},
			"background": map[string]any{"kind": "blur", "blur": 0.4}, "blend": "multiply", "anim": map[string]any{"in": "fade_in", "inUs": Second / 2}, "denoise": true, "voice": "robot"}})},
		{Type: "set_clip", Args: j(map[string]any{"clipId": b, "patch": map[string]any{"anim": map[string]any{"combo": "zoom_slow"}}})},
		{Type: "set_clip", Args: j(map[string]any{"clipId": c, "patch": map[string]any{"background": map[string]any{"kind": "color", "color": "#FF5FA2"}}})},
		{Type: "set_clip", Args: j(map[string]any{"clipId": au, "patch": map[string]any{"voice": "echo"}})},
	}); err != nil {
		t.Fatal(err)
	}
	p, _ = e.GetProject(p.ID)
	root := t.TempDir()
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: root, Format: "jianying"})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatalf("导出失败: %s", jb.Error)
	}
	warn := strings.Join(jb.Warnings, "\n")
	for _, w := range []string{"降噪", "视频片段的变声"} {
		if !strings.Contains(warn, w) {
			t.Errorf("提醒里缺少 %s：%v", w, jb.Warnings)
		}
	}
	for _, w := range []string{"混合模式", "文字阴影"} {
		if strings.Contains(warn, w) {
			t.Errorf("%s 已经写进草稿，不该再提醒：%v", w, jb.Warnings)
		}
	}
	var doc struct {
		Materials map[string][]map[string]any `json:"materials"`
		Tracks    []struct {
			Type     string           `json:"type"`
			Segments []map[string]any `json:"segments"`
		} `json:"tracks"`
	}
	loadJSON(t, filepath.Join(jb.Output, "draft_content.json"), &doc)

	// 同一文件两种裁剪 → 两个素材；裁剪写在四个角上
	var cropped map[string]any
	nVid := 0
	for _, m := range doc.Materials["videos"] {
		if m["type"] == "video" {
			nVid++
			if cr := m["crop"].(map[string]any); cr["upper_left_x"].(float64) > 0 {
				cropped = cr
			}
		}
	}
	if nVid != 2 || cropped == nil || cropped["upper_left_y"] != 0.2 || math.Abs(cropped["lower_right_x"].(float64)-0.9) > 1e-9 || cropped["lower_right_y"] != 1.0 {
		t.Fatalf("裁剪: %d 个视频素材 %v", nVid, cropped)
	}
	// 背景：模糊（四档里最近的 0.375）和纯色
	kinds := map[string]any{}
	for _, cv := range doc.Materials["canvases"] {
		kinds[cv["type"].(string)] = cv
	}
	if bl, ok := kinds["canvas_blur"].(map[string]any); !ok || bl["blur"] != 0.375 {
		t.Fatalf("模糊背景: %v", kinds)
	}
	if co, ok := kinds["canvas_color"].(map[string]any); !ok || co["color"] != "#ff5fa2ff" {
		t.Fatalf("纯色背景: %v", kinds)
	}
	// 主轨片段：垂直翻转、背景引用、入场动画 / 组合动画变成关键帧
	var main []map[string]any
	for _, tr := range doc.Tracks {
		if tr.Type == "video" && len(tr.Segments) == 3 {
			main = tr.Segments
		}
	}
	if main == nil {
		t.Fatal("没有主轨")
	}
	flip := main[0]["clip"].(map[string]any)["flip"].(map[string]any)
	if flip["vertical"] != true {
		t.Fatalf("垂直翻转: %v", flip)
	}
	kfProps := func(seg map[string]any) map[string][]any {
		out := map[string][]any{}
		for _, k := range seg["common_keyframes"].([]any) {
			km := k.(map[string]any)
			out[km["property_type"].(string)] = km["keyframe_list"].([]any)
		}
		return out
	}
	alpha := kfProps(main[0])["KFTypeAlpha"]
	if len(alpha) < 2 || alpha[0].(map[string]any)["values"].([]any)[0].(float64) != 0 {
		t.Fatalf("渐显应写成透明度关键帧: %v", alpha)
	}
	scale := kfProps(main[1])["KFTypeScaleX"]
	if len(scale) < 2 || math.Abs(scale[len(scale)-1].(map[string]any)["values"].([]any)[0].(float64)-1.15) > 1e-6 {
		t.Fatalf("缓慢放大应写成缩放关键帧: %v", scale)
	}
	// 文字：斜体、字距、行距
	var txt map[string]any
	for _, m := range doc.Materials["texts"] {
		if strings.Contains(m["content"].(string), "斜体字") {
			txt = m
		}
	}
	if txt == nil || txt["letter_spacing"] != 0.1 || txt["line_spacing"] != 0.27 || !strings.Contains(txt["content"].(string), `"italic":true`) {
		t.Fatalf("文字参数: %v", txt)
	}
	// 文字阴影：写在样式的 shadows 里，check_flag 带上 32
	if !strings.Contains(txt["content"].(string), `"shadows":[{`) || int(txt["check_flag"].(float64))&32 == 0 {
		t.Fatalf("文字阴影: %v", txt)
	}
	// 文字入场动画：打字 → 剪映「打字机 I」，不超过片段长度
	var anim map[string]any
	for _, m := range doc.Materials["material_animations"] {
		if as := m["animations"].([]any); len(as) == 1 && as[0].(map[string]any)["name"] == "打字机 I" {
			anim = as[0].(map[string]any)
		}
	}
	if anim == nil || anim["type"] != "in" || anim["duration"].(float64) != float64(Second) {
		t.Fatalf("文字动画: %v", doc.Materials["material_animations"])
	}
	// 混合模式：effects 里的 mix_mode，被主轨第一段引用
	hasRef := func(seg map[string]any, id any) bool {
		for _, r := range seg["extra_material_refs"].([]any) {
			if r == id {
				return true
			}
		}
		return false
	}
	var mix map[string]any
	for _, m := range doc.Materials["effects"] {
		if m["type"] == "mix_mode" {
			mix = m
		}
	}
	if mix == nil || mix["name"] != "正片叠底" || mix["resource_id"] != "6758325895519277582" || !hasRef(main[0], mix["id"]) {
		t.Fatalf("混合模式: %v", mix)
	}
	// 变声：纯音频片段写成音频特效（回音属于场景音）
	if len(doc.Materials["audio_effects"]) != 1 {
		t.Fatalf("音频特效: %v", doc.Materials["audio_effects"])
	}
	fx := doc.Materials["audio_effects"][0]
	var auSeg map[string]any
	for _, tr := range doc.Tracks {
		if tr.Type == "audio" {
			for _, sg := range tr.Segments {
				if hasRef(sg, fx["id"]) {
					auSeg = sg
				}
			}
		}
	}
	if fx["name"] != "回音" || fx["category_id"] != "sound_effect" || len(fx["audio_adjust_params"].([]any)) != 2 || auSeg == nil {
		t.Fatalf("回音: %v", fx)
	}
}
