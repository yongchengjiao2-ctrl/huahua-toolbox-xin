package cut

import (
	"encoding/json"
	"math"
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
	Points  map[string][]float64 `json:"points"` // 片段 → 每 0.25 秒的增益（独奏静音为 0）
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
	for i := range vectors {
		p := vectors[i].Project
		spans := voiceSpans(p)
		vectors[i].Points = map[string][]float64{}
		for _, tr := range p.Tracks {
			for _, c := range tr.Clips {
				keys := duckKeys(spans, c)
				for at := int64(0); at <= c.DurationUs; at += Second / 4 {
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
	got, _ := json.MarshalIndent(vectors, "", " ")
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
	if v := vectors[0].Points["b1"]; math.Abs(v[4]-dbGain(-15)) > 1e-6 || math.Abs(v[12]-dbGain(-3)) > 1e-6 {
		t.Fatal("人声处应压低、空镜处不压低", v)
	}
}
