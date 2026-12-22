package cut

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// runLocalCap 跑一个本机 AI 能力，等它生成的计划执行完，返回计划（没有计划时返回 nil 和结果消息）。
func runLocalCap(t *testing.T, e *Engine, pid, capID string, input any) (*EditPlan, string) {
	t.Helper()
	raw, _ := json.Marshal(input)
	task, err := e.AI.StartTask(pid, capID, "", raw)
	if err != nil {
		t.Fatalf("%s: %v", capID, err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		tk, _ := e.AI.Task(task.ID)
		if tk.Status == "failed" {
			t.Fatalf("%s 失败: %s", capID, tk.Error)
		}
		if tk.Status == "done" {
			var r struct {
				PlanID  string
				Message string
			}
			_ = json.Unmarshal(tk.Result, &r)
			if r.PlanID == "" {
				return nil, r.Message
			}
			for {
				pl, _ := e.GetPlan(r.PlanID)
				if pl.Status == "done" {
					return pl, ""
				}
				if pl.Status == "failed" || time.Now().After(deadline) {
					b, _ := json.Marshal(pl)
					t.Fatalf("%s 计划失败: %s", capID, b)
				}
				time.Sleep(30 * time.Millisecond)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s 超时", capID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestLocalRunners(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "shot.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=320x240:r=30:d=8", "-f", "lavfi", "-i", "sine=f=330:d=8",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest")
	// 120 BPM 的咔哒声当配乐
	music := filepath.Join(dir, "click.wav")
	synth(t, e, music, "-f", "lavfi", "-i", "aevalsrc='if(lt(mod(t\\,0.5)\\,0.03)\\,0.8*sin(2*PI*1000*t)\\,0)':s=44100:d=10")
	quiet := filepath.Join(dir, "quiet.wav")
	synth(t, e, quiet, "-f", "lavfi", "-i", "sine=f=220:d=4", "-af", "volume=0.05")

	p, _ := e.CreateProject("本机能力", "16:9")
	_ = e.SetActive(p.ID)
	e.RegisterLocalServices()
	e.UpdateSettings(Settings{RequirePlanApproval: false, Cursors: 4, Pace: 5})
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid, music, quiet})
	if err != nil || len(added) != 3 {
		t.Fatalf("导入失败: %v %d", err, len(added))
	}
	mid := map[string]string{}
	for _, m := range added {
		mid[filepath.Base(m.Path)] = m.ID
	}
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	mainID := p.MainTrack().ID
	for i := 0; i < 3; i++ {
		do(op("add_clip", map[string]any{"mediaId": mid["shot.mp4"], "trackId": mainID, "inUs": int64(i) * Second / 2, "durationUs": 2300 * Second / 1000}))
	}
	r := do(op("add_track", map[string]any{"kind": "audio", "name": "配乐"}))
	do(op("add_clip", map[string]any{"mediaId": mid["click.wav"], "trackId": r[0].TrackID, "startUs": 0, "durationUs": 8 * Second}))
	r = do(op("add_track", map[string]any{"kind": "audio", "name": "旁白"}))
	do(op("add_clip", map[string]any{"mediaId": mid["quiet.wav"], "trackId": r[0].TrackID, "startUs": 0, "durationUs": 4 * Second}))

	t.Run("beat", func(t *testing.T) {
		pl, msg := runLocalCap(t, e, p.ID, "beat", map[string]any{})
		if pl == nil {
			t.Fatalf("没有卡点计划: %s", msg)
		}
		p, _ := e.GetProject(p.ID)
		if len(p.Markers) < 10 {
			t.Fatalf("节拍标记太少: %d", len(p.Markers))
		}
		// 切点应收到 2.0s / 4.0s 附近（原来在 2.3s / 4.6s）
		cs := p.MainTrack().Clips
		for i, want := range []int64{2 * Second, 4 * Second} {
			if d := absI(cs[i].EndUs() - want); d > 80_000 {
				t.Errorf("第 %d 个切点 %d，想要约 %d", i+1, cs[i].EndUs(), want)
			}
		}
		// 一次撤销整轮
		if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
		p, _ = e.GetProject(p.ID)
		if len(p.Markers) != 0 || p.MainTrack().Clips[0].DurationUs != 2300*Second/1000 {
			t.Fatal("撤销卡点没还原")
		}
	})

	t.Run("zoom", func(t *testing.T) {
		if _, msg := runLocalCap(t, e, p.ID, "zoom", map[string]any{}); msg != "" {
			t.Fatal(msg)
		}
		p, _ := e.GetProject(p.ID)
		cs := p.MainTrack().Clips
		if cs[0].Anim == nil || cs[0].Anim.Combo != "zoom_slow" || cs[1].Anim == nil || cs[1].Anim.Combo != "zoom_slow_out" {
			t.Fatal("运镜没有交替加上")
		}
		// 再跑一次：都已经有动画，应该什么也不做
		if pl, msg := runLocalCap(t, e, p.ID, "zoom", map[string]any{}); pl != nil || msg == "" {
			t.Fatal("已有动画的片段不该再加")
		}
	})

	t.Run("grade", func(t *testing.T) {
		cur, _ := e.GetProject(p.ID)
		first := cur.MainTrack().Clips[0].ID
		if _, msg := runLocalCap(t, e, p.ID, "grade", map[string]any{"look": "film", "clipIds": []string{first}}); msg != "" {
			t.Fatal(msg)
		}
		p, _ := e.GetProject(p.ID)
		cs := p.MainTrack().Clips
		if cs[0].Grade == nil || cs[0].Grade.Look != "film" || cs[0].Grade.Intensity != 0.8 {
			t.Fatalf("调色没生效: %+v", cs[0].Grade)
		}
		if cs[1].Grade != nil && cs[1].Grade.Look != "" {
			t.Fatal("没选中的片段不该被调色")
		}
		raw, _ := json.Marshal(map[string]any{"look": "nope"})
		task, _ := e.AI.StartTask(p.ID, "grade", "", raw)
		for i := 0; i < 100; i++ {
			if tk, _ := e.AI.Task(task.ID); tk.Status == "failed" {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("不存在的滤镜应该报错")
	})

	t.Run("denoise", func(t *testing.T) {
		if _, msg := runLocalCap(t, e, p.ID, "denoise", map[string]any{}); msg != "" {
			t.Fatal(msg)
		}
		p, _ := e.GetProject(p.ID)
		n := 0
		for _, tr := range p.Tracks {
			for _, c := range tr.Clips {
				if c.Denoise && c.Enhance {
					n++
				}
			}
		}
		if n != 5 {
			t.Fatalf("应有 5 段打开降噪，实际 %d", n)
		}
	})

	t.Run("loudness", func(t *testing.T) {
		if _, msg := runLocalCap(t, e, p.ID, "loudness", map[string]any{}); msg != "" {
			t.Fatal(msg)
		}
		p, _ := e.GetProject(p.ID)
		var quietVol float64
		for _, tr := range p.Tracks {
			for _, c := range tr.Clips {
				if c.MediaID == mid["quiet.wav"] {
					quietVol = c.Volume
				}
			}
		}
		if quietVol < 2 {
			t.Fatalf("很轻的旁白应该被调大，实际音量 %.2f", quietVol)
		}
	})
}

func TestLoudnessGain(t *testing.T) {
	for _, c := range []struct{ mean, target, want float64 }{{-20, -20, 1}, {-26, -20, 2}, {-14, -20, 0.5}, {-60, -20, 4}, {10, -20, 0.1}} {
		if g := loudnessGain(c.mean, c.target); absF(g-c.want) > 0.02 {
			t.Errorf("loudnessGain(%v,%v)=%v want %v", c.mean, c.target, g, c.want)
		}
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// 配音轨排在配乐轨上面时，卡点也要找配乐：分析出节拍的优先，其次是更长的片段。
func TestMusicClipPrefersMusic(t *testing.T) {
	e := testEngine(t)
	p := NewProject("配乐", "9:16")
	p.ID = "p_music_pick"
	p.Media = append(p.Media, &Media{ID: "m_vo", Kind: "audio", Name: "旁白"}, &Media{ID: "m_bgm", Kind: "audio", Name: "配乐"})
	vo := addTrack(p, TrackAudio, "AI 配音")
	bgm := addTrack(p, TrackAudio, "配乐")
	vo.Clips = append(vo.Clips, &Clip{ID: "c_vo", MediaID: "m_vo", Kind: "audio", DurationUs: 2 * Second})
	bgm.Clips = append(bgm.Clips, &Clip{ID: "c_bgm", MediaID: "m_bgm", Kind: "audio", DurationUs: 12 * Second})
	if c, _ := musicClip(e, p, nil); c == nil || c.ID != "c_bgm" {
		t.Fatalf("应选更长的配乐: %+v", c)
	}
	// 选中的音频优先
	if c, _ := musicClip(e, p, []string{"c_vo"}); c == nil || c.ID != "c_vo" {
		t.Fatalf("应尊重选中的片段: %+v", c)
	}
}
