package cut

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRoughcutSkills(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "talk.mp4")
	// 前 5 秒红、后 5 秒蓝（镜头切换在 5s）；声音在 2.5~4s、7~8.5s 两处停顿，整体偏小声
	synth(t, e, vid,
		"-f", "lavfi", "-i", "color=c=red:s=320x240:r=25:d=5", "-f", "lavfi", "-i", "color=c=blue:s=320x240:r=25:d=5",
		"-f", "lavfi", "-i", "aevalsrc='0.08*sin(2*PI*300*t)*not(between(t\\,2.5\\,4))*not(between(t\\,7\\,8.5))':s=44100:d=10",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1[v]", "-map", "[v]", "-map", "2:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac")

	p, _ := e.CreateProject("剪法", "original")
	e.RegisterLocalServices()
	e.UpdateSettings(Settings{RequirePlanApproval: false, Cursors: 4, Pace: 5})
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid})
	if err != nil || len(added) != 1 {
		t.Fatalf("导入失败: %v", err)
	}
	_, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": added[0].ID, "trackId": p.MainTrack().ID})})
	if err != nil {
		t.Fatal(err)
	}
	// A missing legacy cover must not prevent a thumbnail from the active track.
	e.mu.Lock()
	e.projects[p.ID].Cover = "missing"
	e.mu.Unlock()
	if path, err := e.HighlightCover(context.Background(), p.ID); err != nil || path == "" {
		t.Fatalf("封面回退失败: %v", err)
	}
	run := func(svc string) (*EditPlan, json.RawMessage, string) {
		t.Helper()
		task, err := e.AI.StartTask(p.ID, "roughcut", svc, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			tk, _ := e.AI.Task(task.ID)
			if tk.Status == "failed" {
				return nil, nil, tk.Error
			}
			if tk.Status == "done" {
				var r struct{ PlanID string }
				_ = json.Unmarshal(tk.Result, &r)
				if r.PlanID == "" {
					return nil, tk.Result, ""
				}
				for time.Now().Before(deadline) {
					pl, _ := e.GetPlan(r.PlanID)
					if pl.Status == "done" || pl.Status == "failed" {
						return pl, tk.Result, ""
					}
					time.Sleep(30 * time.Millisecond)
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal(svc + " 超时")
		return nil, nil, ""
	}

	t.Run("花花快剪", func(t *testing.T) {
		pl, res, msg := run("rc.quickcut")
		if msg != "" || pl == nil || pl.Status != "done" {
			b, _ := json.Marshal(pl)
			t.Fatalf("快剪: %s %s %s", msg, res, b)
		}
		cur, _ := e.GetProject(p.ID)
		cs := cur.MainTrack().Clips
		t.Logf("快剪结果 %s：%d 段", res, len(cs))
		if len(cs) != 2 || cs[0].DurationUs != 5*Second || cs[1].StartUs != 5*Second || cs[1].InUs != 5*Second || cur.DurationUs() != 10*Second {
			t.Fatal("应仅在第5秒真实换镜处切开，保留全部源帧")
		}
		if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("声音精修", func(t *testing.T) {
		pl, res, msg := run("rc.polish")
		if msg != "" || pl == nil || pl.Status != "done" {
			t.Fatalf("精修: %s %s", msg, res)
		}
		cur, _ := e.GetProject(p.ID)
		d := cur.DurationUs()
		t.Logf("精修结果 %s：时长 %.2fs，%d 段，首段音量 %.2f", res, float64(d)/1e6, len(cur.MainTrack().Clips), cur.MainTrack().Clips[0].Volume)
		if d != 10*Second || len(cur.MainTrack().Clips) != 1 {
			t.Fatalf("声音精修改变了连续画面：%d", d)
		}
		if cur.MainTrack().Clips[0].Volume <= 1.2 {
			t.Fatal("小声素材没有提响度")
		}
		_ = e.UndoPlan(pl.ID, Actor{Kind: "ui"})
	})

	t.Run("逐字字幕", func(t *testing.T) {
		_, res, msg := run("rc.subs")
		t.Logf("逐字字幕：%s %s", msg, res)
		if msg != "" && !strings.Contains(msg, "Python") && !strings.Contains(msg, "faster") {
			t.Fatalf("缺依赖时应提示装什么: %s", msg)
		}
	})

	t.Run("逐字字幕-假识别", func(t *testing.T) {
		// 用一个假的 python 代替 faster-whisper：按 transcribe.py 的输出格式写词级时间戳
		fake := filepath.Join(dir, "fakepy.sh")
		words := `{"words":[{"word":"大家","start":0.2,"end":0.6},{"word":"好","start":0.6,"end":0.9},{"word":"今天","start":1.0,"end":1.4},{"word":"聊","start":1.4,"end":1.6},` +
			`{"word":"剪辑","start":1.6,"end":2.2},{"word":"Hello","start":4.2,"end":4.6},{"word":"world","start":4.6,"end":5.0}]}`
		script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --out ]; then out=$2; fi; shift; done\n" +
			"cat > \"$out\" <<'J'\n" + words + "\nJ\necho '{\"ok\":true}'\n"
		if runtime.GOOS == "windows" {
			fake = filepath.Join(dir, "fakepy.cmd")
			// Avoid shell codepage conversions for the UTF-8 fixture.
			if err := os.WriteFile(filepath.Join(dir, "words.json"), []byte(words), 0600); err != nil {
				t.Fatal(err)
			}
			script = "@echo off\r\n:args\r\nif \"%~1\"==\"\" exit /b 2\r\nif \"%~1\"==\"--out\" goto save\r\nshift\r\ngoto args\r\n:save\r\ncopy /y \"%~dp0words.json\" \"%~2\" >nul || exit /b 1\r\necho {\"ok\":true}\r\n"
		}
		if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HUAHUA_PYTHON", fake)
		pl, res, msg := run("rc.subs")
		if msg != "" || pl == nil || pl.Status != "done" {
			t.Fatalf("字幕: %s %s", msg, res)
		}
		cur, _ := e.GetProject(p.ID)
		var texts []string
		for _, tr := range cur.Tracks {
			for _, c := range tr.Clips {
				if c.Kind == "caption" {
					texts = append(texts, c.Text)
				}
			}
		}
		t.Logf("字幕：%q", texts)
		if len(texts) != 2 || texts[0] != "大家好今天聊剪辑" || texts[1] != "Hello world" {
			t.Fatalf("分句不对: %q", texts)
		}
		_ = e.UndoPlan(pl.ID, Actor{Kind: "ui"})
	})

	t.Run("成片体检", func(t *testing.T) {
		if _, _, msg := run("rc.check"); !strings.Contains(msg, "还没有导出") {
			t.Fatalf("没导出时应提示先导出: %s", msg)
		}
		job, err := e.Export.Enqueue(p.ID, "test", ExportOptions{Dir: dir, Name: "成片"})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 1200; i++ {
			j, _ := e.Export.Get(job.ID)
			if j.finished() {
				if j.Status != "done" {
					t.Fatal(j.Error)
				}
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_, res, msg := run("rc.check")
		if msg != "" {
			t.Fatal(msg)
		}
		var r struct {
			Message string
			Report  []map[string]any
		}
		_ = json.Unmarshal(res, &r)
		t.Logf("体检：%s %d 项", r.Message, len(r.Report))
		if len(r.Report) < 5 {
			t.Fatalf("体检报告太少: %s", res)
		}
	})
}
