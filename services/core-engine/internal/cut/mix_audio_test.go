package cut

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// mixProject：一段 12 秒的配乐，人声在 3–6 秒。
func mixProject(t *testing.T, e *Engine) (*Project, *Track, *Track) {
	t.Helper()
	p, err := e.CreateProject("混音", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	music, voice := filepath.Join(dir, "music.wav"), filepath.Join(dir, "voice.wav")
	synth(t, e, music, "-f", "lavfi", "-i", "sine=frequency=1000:duration=12,volume=0.8")
	synth(t, e, voice, "-f", "lavfi", "-i", "sine=frequency=200:duration=3,volume=0.8")
	if _, err = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{
		{ID: "mus", Name: "配乐", Path: music, Kind: "audio", DurationUs: 12 * Second, HasAudio: true},
		{ID: "vo", Name: "旁白", Path: voice, Kind: "audio", DurationUs: 3 * Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_track", map[string]any{"kind": "audio", "name": "音乐", "audioRole": "music"}),
		op("add_track", map[string]any{"kind": "audio", "name": "对白", "audioRole": "dialogue"})})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_clip", map[string]any{"mediaId": "mus", "trackId": res[0].TrackID, "startUs": 0}),
		op("add_clip", map[string]any{"mediaId": "vo", "trackId": res[1].TrackID, "startUs": 3 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	return p, p.FindTrack(res[0].TrackID), p.FindTrack(res[1].TrackID)
}

var reMean = regexp.MustCompile(`mean_volume: (-?[\d.]+) dB`)

// level 导出成 WAV，用带通滤出音乐所在的 1 kHz，量某一段的平均音量。
func (x levelMeter) level(from, to string) float64 {
	x.t.Helper()
	log, err := ffmpegStderr(x.t.Context(), x.e, "-hide_banner", "-nostats", "-ss", from, "-to", to, "-i", x.path, "-af", "highpass=f=700,highpass=f=700,highpass=f=700,volumedetect", "-f", "null", "-")
	m := reMean.FindStringSubmatch(log)
	if err != nil || m == nil {
		x.t.Fatal(err, log)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

type levelMeter struct {
	t    *testing.T
	e    *Engine
	path string
}

func exportWAV(t *testing.T, e *Engine, id string) levelMeter {
	t.Helper()
	j, err := e.Export.Enqueue(id, "ui", ExportOptions{Format: "wav", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	j = waitMix(t, e, j.ID)
	return levelMeter{t, e, j.Output}
}

func waitMix(t *testing.T, e *Engine, id string) *ExportJob {
	t.Helper()
	for {
		j, err := e.Export.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.finished() {
			if j.Status != "done" {
				t.Fatal("导出失败", j.Error)
			}
			return j
		}
		select {
		case <-t.Context().Done():
			t.Fatal("超时")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// 真实导出：人声段的音乐比前后低 12 dB；移动人声后压低的位置跟着走；取消后恢复。
func TestMixDuckExport(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	p, music, voice := mixProject(t, e)
	do := func(o Op) {
		t.Helper()
		var err error
		if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{o}); err != nil {
			t.Fatal(err)
		}
	}
	near := func(what string, got, want float64) {
		t.Helper()
		t.Logf("%s：%.1f dB", what, got)
		if math.Abs(got-want) > 1 {
			t.Fatalf("%s 应为 %.1f dB", what, want)
		}
	}
	plain := exportWAV(t, e, p.ID)
	near("压低前，人声段比开头", plain.level("3.2", "5.8")-plain.level("0.5", "2.5"), 0)
	do(op("mix_audio", map[string]any{"action": "duck"}))
	if c := p.FindTrack(music.ID).Clips[0]; c.DuckDB != -12 || p.FindTrack(voice.ID).Clips[0].DuckDB != 0 {
		t.Fatal("默认应压低音乐 12 dB，不动人声")
	}
	x := exportWAV(t, e, p.ID)
	near("压低后，人声段比开头", x.level("3.2", "5.8")-x.level("0.5", "2.5"), -12)
	near("压低后，结尾比开头", x.level("7", "11")-x.level("0.5", "2.5"), 0)
	do(op("move_clip", map[string]any{"clipId": voice.Clips[0].ID, "startUs": 8 * Second}))
	x = exportWAV(t, e, p.ID)
	near("人声移走后，原位置", x.level("3.2", "5.8")-x.level("0.5", "2.5"), 0)
	near("人声移走后，新位置", x.level("8.2", "10.8")-x.level("0.5", "2.5"), -12)
	// 静音的人声不该再压低音乐
	do(op("set_track", map[string]any{"trackId": voice.ID, "muted": true}))
	x = exportWAV(t, e, p.ID)
	near("人声静音后", x.level("8.2", "10.8")-x.level("0.5", "2.5"), 0)
	do(op("set_track", map[string]any{"trackId": voice.ID, "muted": false, "solo": true}))
	x = exportWAV(t, e, p.ID)
	if v := x.level("0.5", "2.5"); v > -80 {
		t.Fatal("独奏对白时仍听得到音乐", v)
	}
	do(op("set_track", map[string]any{"trackId": voice.ID, "solo": false}))
	do(op("mix_audio", map[string]any{"action": "unduck"}))
	do(op("set_track", map[string]any{"trackId": music.ID, "volumeDb": -6}))
	x = exportWAV(t, e, p.ID)
	near("整轨 -6 dB", x.level("0.5", "2.5")-plain.level("0.5", "2.5"), -6)
	near("取消压低后，人声段比开头", x.level("8.2", "10.8")-x.level("0.5", "2.5"), 0)
}

func TestMixNormalize(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	p, music, _ := mixProject(t, e)
	id := music.Clips[0].ID
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("mix_audio", map[string]any{"action": "normalize", "targetDb": -30, "clipIds": []string{id}, "gains": map[string]any{id: 12}})})
	if err != nil {
		t.Fatal(err)
	}
	op2, err := e.measureLoudness(t.Context(), p.ID, op("mix_audio", map[string]any{"action": "normalize", "targetDb": -30, "clipIds": []string{id}}))
	if err != nil {
		t.Fatal(err)
	}
	var a mixArgs
	_ = json.Unmarshal(op2.Args, &a)
	_, _, c := p.FindClip(id)
	if math.Abs(c.Volume-dbGain(a.Gains[id])) > 1e-9 || c.Volume >= 1 {
		t.Fatalf("音量 %v 实测增益 %v（外面传来的 gains 不应被采用）", c.Volume, a.Gains)
	}
	// 导出后确实在 -30 LUFS 附近
	if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_track", map[string]any{"trackId": music.ID, "solo": true})}); err != nil {
		t.Fatal(err)
	}
	x := exportWAV(t, e, p.ID)
	log, _ := ffmpegStderr(t.Context(), e, "-hide_banner", "-nostats", "-i", x.path, "-af", "ebur128=framelog=quiet", "-f", "null", "-")
	m := reLUFS.FindAllStringSubmatch(log, -1)
	v, _ := strconv.ParseFloat(m[len(m)-1][1], 64)
	t.Logf("导出响度 %.1f LUFS", v)
	if math.Abs(v+30) > 1 {
		t.Fatal("响度没有对齐", v)
	}
}

func TestMixArguments(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5)
	p, res, _ := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("add_text", map[string]any{"text": "a"})})
	clip, text := res[0].ClipIDs[0], res[1]
	for name, o := range map[string]Op{
		"幅度过低":    op("mix_audio", map[string]any{"action": "duck", "clipIds": []string{clip}, "amountDb": -61}),
		"幅度为正":    op("mix_audio", map[string]any{"action": "duck", "clipIds": []string{clip}, "amountDb": 1}),
		"未知动作":    op("mix_audio", map[string]any{"action": "loud"}),
		"没有音乐":    op("mix_audio", map[string]any{"action": "duck"}),
		"文字没有声音":  op("mix_audio", map[string]any{"action": "duck", "clipIds": text.ClipIDs}),
		"整轨音量越界":  op("set_track", map[string]any{"trackId": p.MainTrack().ID, "volumeDb": 13}),
		"文字轨不能独奏": op("set_track", map[string]any{"trackId": text.TrackID, "solo": true}),
	} {
		if _, err := Apply(cloneProject(p), o); err == nil {
			t.Error(name, "应当报错")
		}
	}
	for _, v := range []float64{-60, 0} {
		if _, err := Apply(cloneProject(p), op("mix_audio", map[string]any{"action": "duck", "clipIds": []string{clip}, "amountDb": v})); err != nil {
			t.Error(v, err)
		}
	}
}

func TestCloseGaps(t *testing.T) {
	c := func(id string, start, dur int64, link string) *Clip {
		return &Clip{ID: id, Kind: "video", StartUs: start * Second, DurationUs: dur * Second, LinkedTo: link}
	}
	p := &Project{Tracks: []*Track{
		{ID: "cap", Kind: TrackText, Clips: []*Clip{c("k1", 6, 1, "m2"), c("k2", 9, 1, "")}},
		{ID: "pip", Kind: TrackVideo, Clips: []*Clip{c("p1", 2, 1, ""), c("p2", 5, 1, "")}},
		{ID: "main", Kind: TrackVideo, Main: true, Free: true, Clips: []*Clip{c("m1", 1, 2, ""), c("m2", 5, 3, "")}},
		{ID: "lock", Kind: TrackAudio, Locked: true, Clips: []*Clip{c("l1", 4, 1, ""), c("l2", 9, 1, "")}},
	}}
	res, err := Apply(p, op("close_gaps", map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"m1": 0, "m2": 2, "p1": 2, "p2": 3, "l1": 4, "l2": 9, "k1": 3, "k2": 9}
	for id, at := range want {
		if _, _, x := p.FindClip(id); x.StartUs != at*Second {
			t.Errorf("%s 在 %.1f 秒，应为 %d", id, float64(x.StartUs)/1e6, at)
		}
	}
	if len(res.ClipIDs) != 3 {
		t.Fatal(res.ClipIDs)
	}
	if _, err := Apply(p, op("close_gaps", map[string]any{"trackIds": []string{"lock"}})); err == nil {
		t.Fatal("锁定轨道不能动")
	}
	if _, err := Apply(p, op("close_gaps", map[string]any{"trackIds": []string{"cap"}})); err != nil || p.Tracks[0].Clips[1].StartUs != 4*Second {
		t.Fatal("指明字幕轨时应处理", err)
	}
}

// 剪映草稿只认片段音量：压低和整轨音量要合进片段。
func TestMixedClipForJianying(t *testing.T) {
	c := &Clip{ID: "c", DurationUs: 10 * Second, Volume: .5, DuckDB: -20}
	got := mixedClip(&Project{}, &Track{VolumeDB: -20}, c, []timeSpan{{4 * Second, 6 * Second}})
	for at, want := range map[int64]float64{0: .05, 5 * Second: .005, 9 * Second: .05} {
		if v := AnimValue(got, "volume", at); math.Abs(v-want) > 1e-6 {
			t.Errorf("%d: %v 应为 %v", at/Second, v, want)
		}
	}
	if len(c.Keyframes) != 0 || c.Volume != .5 {
		t.Fatal("改到了草稿本身")
	}
}

type mixVector struct {
	Name    string               `json:"name"`
	Project *Project             `json:"project"`
	Spans   [][2]int64           `json:"spans"`
	Points  map[string][]float64 `json:"points"` // 片段 → 每 0.05 秒的增益（独奏静音为 0）
}

// 同一组数据给界面 scripts/mix.test.mjs 用，保证预览和导出一致。HUAHUA_UPDATE=1 重新生成。
func TestMixVectors(t *testing.T) {
	media := []*Media{{ID: "v", Name: "采访", Kind: "video", HasAudio: true}, {ID: "s", Name: "空镜", Kind: "video"},
		{ID: "a", Name: "录音 01", Kind: "audio", HasAudio: true}, {ID: "b", Name: "鼓点", Kind: "audio", HasAudio: true}}
	clip := func(id, mid, kind string, start, dur int64, more ...func(*Clip)) *Clip {
		c := &Clip{ID: id, MediaID: mid, Kind: kind, StartUs: start * Second / 4, DurationUs: dur * Second / 4, Speed: 1, Volume: 1}
		for _, f := range more {
			f(c)
		}
		return c
	}
	duck := func(db float64) func(*Clip) { return func(c *Clip) { c.DuckDB = db } }
	mute := func(c *Clip) { c.Volume = 0 }
	base := func() *Project {
		return &Project{Media: media, Tracks: []*Track{
			{ID: "main", Kind: TrackVideo, Main: true, Clips: []*Clip{clip("m1", "v", "video", 0, 8), clip("m2", "s", "video", 8, 8), clip("m3", "v", "video", 16, 8, mute)}},
			{ID: "vo", Kind: TrackAudio, Name: "音频", Clips: []*Clip{clip("a1", "a", "audio", 17, 3), clip("a2", "a", "audio", 21, 6), clip("a3", "a", "audio", 32, 4)}},
			{ID: "bgm", Kind: TrackAudio, Name: "音乐", VolumeDB: -3, Clips: []*Clip{clip("b1", "b", "audio", 0, 48, duck(-12))}},
			{ID: "bgm2", Kind: TrackAudio, AudioRole: "music", Clips: []*Clip{clip("b2", "b", "audio", 20, 20, duck(-60)), clip("b3", "b", "audio", 44, 4)}},
		}}
	}
	solo, hidden, muted := base(), base(), base()
	solo.Tracks[2].Solo = true
	hidden.Tracks[0].Hidden = true
	muted.Tracks[1].Muted = true
	vectors := []mixVector{{Name: "普通", Project: base()}, {Name: "独奏音乐", Project: solo}, {Name: "隐藏主轨", Project: hidden}, {Name: "人声静音", Project: muted}}
	// 录音 01：前 0.5 秒有声，停 0.4 秒（两段渐变重叠），再有声到 1.2 秒，其余安静；采访全程有声
	wave := func(m *Media) []float32 {
		out := make([]float32, 12*voicePeakRate)
		for i := range out {
			if at := float64(i) / voicePeakRate; m.ID == "v" || at < .5 || at >= .9 && at < 1.2 {
				out[i] = .5
			}
		}
		return out
	}
	for i := range vectors {
		p := vectors[i].Project
		spans, _ := voiceSpans(p, wave)
		vectors[i].Spans = [][2]int64{}
		for _, s := range spans {
			vectors[i].Spans = append(vectors[i].Spans, [2]int64{s.a, s.b})
		}
		vectors[i].Points = map[string][]float64{}
		for _, tr := range p.Tracks {
			for _, c := range tr.Clips {
				keys := duckKeys(spans, c)
				for at := int64(0); at <= c.DurationUs; at += Second / 20 {
					g := dbGain(tr.VolumeDB)
					if keys != nil {
						g *= keysValue(keys, at)
					}
					if trackSilent(p, tr) {
						g = 0
					}
					vectors[i].Points[c.ID] = append(vectors[i].Points[c.ID], math.Round(g*1e9)/1e9)
				}
			}
		}
	}
	got, _ := json.Marshal(vectors)
	path := filepath.Join("testdata", "mix_vectors.json")
	if os.Getenv("HUAHUA_UPDATE") != "" {
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(strings.ReplaceAll(string(old), "\r\n", "\n")) != string(got) {
		t.Fatal("混音算法变了：用 HUAHUA_UPDATE=1 更新向量，并同步界面 editor/mix.ts", err)
	}
	if v := vectors[0].Points["b1"]; math.Abs(v[20]-dbGain(-15)) > 1e-6 || math.Abs(v[60]-dbGain(-3)) > 1e-6 {
		t.Fatal("人声处应压低、空镜处不压低", v)
	}
}

// pauseVoice：10 秒录音，0–2 秒和 6–8 秒说话，中间停 4 秒，2–2.3 秒是换气。
func pauseVoice(t *testing.T, e *Engine, channels int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "voice.wav")
	// 双声道时只有右声道有声，不能被平均掉
	expr := "0.3*sin(2*PI*200*t)*(lt(t,1)+between(t,1.3,2)+between(t,6,8))"
	if channels == 2 {
		expr = "0|" + expr
	}
	synth(t, e, path, "-f", "lavfi", "-i", "aevalsrc="+strings.ReplaceAll(expr, ",", "\\,")+":s=48000:d=10")
	return path
}

// 一个片段中间有长停顿：停顿里音乐恢复，短暂换气不恢复。导出、预览接口、剪映换算三处一致。
func TestMixDuckFollowsWaveform(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	for _, channels := range []int{1, 2} {
		p, music, voice := mixProject(t, e)
		p, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "long", Name: "采访", Path: pauseVoice(t, e, channels), Kind: "audio", DurationUs: 10 * Second, HasAudio: true}})
		if err != nil {
			t.Fatal(err)
		}
		old := voice.Clips[0].ID
		p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
			op("delete_clips", map[string]any{"clipIds": []string{old}}),
			op("add_clip", map[string]any{"mediaId": "long", "trackId": voice.ID, "startUs": Second}),
			op("mix_audio", map[string]any{"action": "duck", "note": "外面传来的说明不算数"})})
		if err != nil {
			t.Fatal(err)
		}
		if res[2].Info != "1 段" {
			t.Fatal("有波形时不该有提示：", res[2].Info)
		}
		x := exportWAV(t, e, p.ID)
		base := x.level("0.1", "0.7")
		for _, c := range []struct {
			from, to string
			want     float64
			what     string
		}{{"1.1", "1.9", -12, "说话"}, {"2.05", "2.25", -12, "换气 0.3 秒，不恢复"}, {"3.7", "6.7", 0, "停顿 4 秒，恢复"}, {"7.1", "8.9", -12, "接着说话"}, {"9.6", "10.9", 0, "说完，片段还没结束"}} {
			got := x.level(c.from, c.to) - base
			t.Logf("%d 声道 %s：%.1f dB", channels, c.what, got)
			if math.Abs(got-c.want) > 1 {
				t.Fatalf("%s 应为 %.0f dB，实际 %.1f", c.what, c.want, got)
			}
		}
		// 预览接口拿到的就是导出用的区间
		voices, _, _ := e.duckSpans(t.Context(), p, false)
		spans := voices.auto
		w := httptest.NewRecorder()
		NewServer(e, "", "").Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/cut/projects/"+p.ID+"/voice-spans", nil))
		var out struct {
			Spans   [][2]int64
			Pending bool
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Pending || len(spans) != 2 || len(out.Spans) != 2 {
			t.Fatal(w.Body.String(), spans)
		}
		for i, want := range [][2]int64{{Second, 3 * Second}, {7 * Second, 9 * Second}} {
			if out.Spans[i] != [2]int64{spans[i].a, spans[i].b} || abs64(spans[i].a-want[0]) > voiceStepUs || abs64(spans[i].b-want[1]) > voiceStepUs {
				t.Fatalf("区间 %v 应约为 %v", out.Spans[i], want)
			}
		}
		// 剪映：写出的音量关键帧与导出同一条曲线
		m := p.FindTrack(music.ID)
		clip := m.Clips[0]
		mixed, keys := mixedClip(p, m, clip, spans), duckKeys(spans, clip)
		for at := int64(0); at <= clip.DurationUs; at += Second / 20 {
			if a, b := AnimValue(mixed, "volume", at), keysValue(keys, at); math.Abs(a-b) > 1e-9 {
				t.Fatalf("%.2f 秒 剪映 %v 导出 %v", float64(at)/1e6, a, b)
			}
		}
	}
}

// 取不到波形：按片段范围压低，并在结果和导出提醒里写明。
func TestMixDuckWithoutWaveform(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	p, _, _ := mixProject(t, e)
	voice := p.FindMedia("vo").Path
	if err := os.WriteFile(voice, []byte("不是声音"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("mix_audio", map[string]any{"action": "duck"})})
	if err != nil || !strings.Contains(res[0].Info, "旁白") || !strings.Contains(res[0].Info, "按片段范围") {
		t.Fatal(res, err)
	}
	voices, rough, err := e.duckSpans(t.Context(), p, true)
	spans := voices.auto
	if err != nil || len(rough) != 1 || len(spans) != 1 || spans[0] != (timeSpan{3 * Second, 6 * Second}) {
		t.Fatal(spans, rough, err)
	}
}

func TestVoiceActivityRules(t *testing.T) {
	media := []*Media{{ID: "a", Name: "录音", Kind: "audio", HasAudio: true}}
	wave := make([]float32, 10*voicePeakRate) // 0–1 秒 .5，1.3–2 秒 .5，2.4–3 秒 .5，5–6 秒 .02
	for i := range wave {
		at := float64(i) / voicePeakRate
		switch {
		case at < 1 || at >= 1.3 && at < 2 || at >= 2.4 && at < 3:
			wave[i] = .5
		case at >= 5 && at < 6:
			wave[i] = .02
		}
	}
	run := func(edit func(*Clip)) string {
		c := &Clip{ID: "c", MediaID: "a", Kind: "audio", DurationUs: 10 * Second, Speed: 1, Volume: 1}
		edit(c)
		spans, rough := voiceSpans(&Project{Media: media, Tracks: []*Track{{Kind: TrackAudio, AudioRole: "dialogue", Clips: []*Clip{c}}}}, func(*Media) []float32 { return wave })
		if len(rough) > 0 {
			t.Fatal(rough)
		}
		var out []string
		for _, s := range spans {
			out = append(out, strconv.FormatFloat(math.Round(float64(s.a)/1e5)/10, 'f', 1, 64)+"-"+strconv.FormatFloat(math.Round(float64(s.b)/1e5)/10, 'f', 1, 64))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		what, want string
		edit       func(*Clip)
	}{
		{"0.3 秒连续、0.4 秒断开、0.02 不算有声", "0.0-2.0 2.4-3.0", func(*Clip) {}},
		{"放大后 0.02 也算有声", "0.0-2.0 2.4-3.0 5.0-6.0", func(c *Clip) { c.Volume = 2 }},
		{"调小到听不见", "", func(c *Clip) { c.Volume = .05 }},
		{"淡入前段不算", "0.7-2.0 2.4-3.0", func(c *Clip) { c.FadeInUs = 10 * Second }},
		{"2 倍速", "0.0-1.5", func(c *Clip) { c.Speed, c.DurationUs = 2, 5*Second }},
		{"倒放", "7.0-7.7 8.0-10.0", func(c *Clip) { c.Reversed = true }},
		{"裁剪并移动", "4.0-4.6", func(c *Clip) { c.InUs, c.StartUs, c.DurationUs = 2*Second, 4*Second-Second*4/10, 2*Second }},
	} {
		if got := run(c.edit); got != c.want {
			t.Errorf("%s：%s，应为 %s", c.what, got, c.want)
		}
	}
	// 停顿 0.4 秒：只回升到交点（0.4/0.65），两侧连续
	keys := duckKeys([]timeSpan{{0, Second}, {1400_000, 2 * Second}}, &Clip{DurationUs: 5 * Second, DuckDB: -20})
	if top := keysValue(keys, Second+307_692); math.Abs(top-(.1+.9*.4/.65)) > 1e-5 {
		t.Fatal("交点", top)
	}
	for i := 1; i < len(keys); i++ {
		if keys[i].AtUs < keys[i-1].AtUs {
			t.Fatal("关键帧倒退", keys)
		}
	}
}

// 长片里人声段很多：压低不能在后面失效。
func TestMixDuckManySpans(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	const n = 1500
	var spans []timeSpan
	for i := int64(0); i < n; i++ {
		spans = append(spans, timeSpan{i*Second + 200_000, i*Second + 400_000})
	}
	c := &Clip{ID: "c", Kind: "audio", DurationUs: n * Second, Speed: 1, Volume: 1, DuckDB: -12}
	if v := AnimValue(mixedClip(&Project{}, &Track{}, c, spans), "volume", (n-1)*Second+300_000); math.Abs(v-dbGain(-12)) > 1e-6 {
		t.Fatal("剪映换算把后面的压低截掉了", v)
	}
	dir := t.TempDir()
	src, script, out := filepath.Join(dir, "m.wav"), filepath.Join(dir, "g"), filepath.Join(dir, "o.wav")
	synth(t, e, src, "-f", "lavfi", "-i", "sine=frequency=1000:sample_rate=8000:duration="+strconv.Itoa(n))
	if err := os.WriteFile(script, []byte(audioGraph([]*audClip{{clip: c, path: src, gain: 1, duck: duckKeys(spans, c)}}, n)), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, scriptArgs(e.caps(t.Context(), false), script)...), "-map", "[aout]", "-ar", "8000", "-c:a", "pcm_s16le", out)
	if log, err := ffOut(t.Context(), e, args...); err != nil {
		t.Fatal(err, lastLine(log))
	}
	x := levelMeter{t, e, out}
	if d := x.level(strconv.Itoa(n-1)+".25", strconv.Itoa(n-1)+".38") - x.level(strconv.Itoa(n-1)+".95", strconv.Itoa(n)); d > -10 {
		t.Fatal("最后一段没有压低", d)
	}
}

// 指定人声轨：只在那条轨道有声时压低。预览接口、导出、剪映换算用同一份区间；轨道删掉后回到自动判断。
func TestMixDuckUnderTrack(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	p, music, voice := mixProject(t, e)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_track", map[string]any{"kind": "audio", "name": "解说"})})
	if err != nil {
		t.Fatal(err)
	}
	guide := res[0].TrackID
	song := p.FindTrack(music.ID).Clips[0]
	do := func(typ string, args map[string]any) *Project {
		t.Helper()
		p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	do("add_clip", map[string]any{"mediaId": "vo", "trackId": guide, "startUs": 7 * Second, "durationUs": Second})
	p = do("mix_audio", map[string]any{"action": "duck", "clipIds": []string{song.ID}, "under": []string{guide}})
	song = p.FindTrack(music.ID).Clips[0]
	near := func(s []timeSpan, a, b int64) bool {
		return len(s) == 1 && abs64(s[0].a-a) <= voiceStepUs && abs64(s[0].b-b) <= voiceStepUs
	}
	voices, _, err := e.duckSpans(t.Context(), p, true)
	if err != nil || !near(voices.of(song), 7*Second, 8*Second) {
		t.Fatal(voices, err)
	}
	x := exportWAV(t, e, p.ID)
	base := x.level("0.1", "0.7")
	if at := x.level("7.2", "7.8") - base; math.Abs(at+12) > 1 {
		t.Fatalf("解说处应压低 12 dB，实际 %.1f", at)
	}
	if at := x.level("4", "5") - base; math.Abs(at) > 1 {
		t.Fatalf("其他人声处不该压低，实际 %.1f", at)
	}
	w := httptest.NewRecorder()
	NewServer(e, "", "").Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/cut/projects/"+p.ID+"/voice-spans", nil))
	var out struct{ Under map[string][][2]int64 }
	if s := voices.of(song); json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Under[guide]) != 1 || out.Under[guide][0] != [2]int64{s[0].a, s[0].b} {
		t.Fatal(w.Body.String())
	}
	mixed, keys := mixedClip(p, p.FindTrack(music.ID), song, voices.of(song)), duckKeys(voices.of(song), song)
	for at := int64(0); at <= song.DurationUs; at += Second / 20 {
		if math.Abs(AnimValue(mixed, "volume", at)-keysValue(keys, at)) > 1e-9 {
			t.Fatal("剪映换算不一致", at)
		}
	}
	p = do("delete_track", map[string]any{"trackId": guide})
	if voices, _, _ = e.duckSpans(t.Context(), p, true); !near(voices.of(p.FindTrack(music.ID).Clips[0]), voice.Clips[0].StartUs, voice.Clips[0].EndUs()) {
		t.Fatal("轨道删掉后应回到自动判断", voices)
	}
	if _, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("mix_audio", map[string]any{"action": "duck", "under": []string{guide}})}); err == nil {
		t.Fatal("不存在的轨道")
	}
	p = do("mix_audio", map[string]any{"action": "unduck"})
	if c := p.FindTrack(music.ID).Clips[0]; c.DuckDB != 0 || c.DuckUnder != nil {
		t.Fatal(c)
	}
}
