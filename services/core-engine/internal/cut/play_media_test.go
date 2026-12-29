package cut

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlayWhy(t *testing.T) {
	good := playProbe{ok: true, hasVideo: true, codec: "h264", pix: "yuv420p", wrap: "mov,mp4,m4a,3gp,3g2,mj2", w: 1920, h: 1080, fps: 24, bitRate: 14e6}
	with := func(f func(*playProbe)) *playProbe { p := good; f(&p); return &p }
	for _, x := range []struct {
		name, path, mode string
		broken, slow     bool
		p                *playProbe
		want             string
	}{
		{"本地 1080P", "/a.mp4", "", false, false, &good, ""},
		{"4K", "/a.mp4", "", false, false, with(func(p *playProbe) { p.w, p.h = 3840, 2160 }), "big"},
		{"竖屏 4K", "/a.mp4", "", false, false, with(func(p *playProbe) { p.w, p.h = 2160, 3840 }), "big"},
		{"H.265", "/a.mp4", "", false, false, with(func(p *playProbe) { p.codec = "hevc" }), "codec"},
		{"10 位 H.264", "/a.mp4", "", false, false, with(func(p *playProbe) { p.pix = "yuv420p10le" }), "codec"},
		{"装在 avi 里", "/a.avi", "", false, false, with(func(p *playProbe) { p.wrap = "avi" }), "codec"},
		{"mkv", "/a.mkv", "", false, false, with(func(p *playProbe) { p.wrap = "matroska,webm" }), "codec"},
		{"码率很高", "/a.mp4", "", false, false, with(func(p *playProbe) { p.bitRate = 90e6 }), "rate"},
		{"网络共享", `\\192.168.1.2\片\a.mp4`, "", false, false, &good, "network"},
		{"全部都做", "/a.mp4", "all", false, false, &good, "all"},
		{"关键帧隔 10 秒", "/a.mp4", "", false, false, with(func(p *playProbe) { p.keyGap = 10 }), "keys"},
		{"播起来卡", "/a.mp4", "", false, true, &good, "slow"},
		{"关掉", `\\192.168.1.2\片\a.mp4`, "off", false, false, with(func(p *playProbe) { p.w, p.h = 3840, 2160 }), ""},
		{"关掉，但播放器放不了", "/a.mp4", "off", true, false, &good, "broken"},
	} {
		if got := playWhy(&Media{Path: x.path}, x.p, x.broken, x.slow, x.mode); got != x.want {
			t.Errorf("%s：%q，应为 %q", x.name, got, x.want)
		}
	}
}

// 播放时编码让出 CPU 也做得完，只是慢；关键帧间隔量得准；离播放头近的先做。
func TestPlayYield(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	var paths []string
	for i, gop := range []string{"24", "250", "250"} {
		f := filepath.Join(dir, string(rune('a'+i))+".mp4")
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=1280x720:d=8:r=24", "-c:v", "libx264", "-preset", "ultrafast", "-g", gop, "-sc_threshold", "0", "-pix_fmt", "yuv420p", f).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		paths = append(paths, f)
	}
	if a, b := e.keyGap(context.Background(), paths[0]), e.keyGap(context.Background(), paths[1]); a < 0.9 || a > 1.1 || b < 7 {
		t.Fatalf("关键帧间隔量成 %.2f、%.2f 秒，应为 1 和约 8", a, b)
	}
	p, _ := e.CreateProject("让路", "16:9")
	_, ms, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": m.ID})}); err != nil {
			t.Fatal(err)
		}
	}
	e.SetPlaying(true, false)
	defer e.SetPlaying(false, false)
	first := ""
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(30 * time.Millisecond) {
		m, err := e.PlayMedia(p.ID, 17*Second, nil, nil) // 播放头在第三段里
		if err != nil || time.Now().After(end) {
			t.Fatal("没做完", err)
		}
		b, c := m[ms[1].ID], m[ms[2].ID]
		done := func(v *PlayMedia) bool { return len(v.Picture) == 1 && v.Picture[0].Status == "ready" }
		if first == "" && done(c) != done(b) {
			first = map[bool]string{true: "第三段", false: "第二段"}[done(c)]
		}
		if done(b) && done(c) {
			break
		}
	}
	if first == "第二段" {
		t.Error("播放头在第三段，应该先做第三段的")
	}
}

// 真的做一遍：4K 做预览画面，分离的原声只抽声音；时长、时刻和原片对得上；关掉、切走能停；文件不见了说得清。
func TestPlayMedia(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	big, small := filepath.Join(dir, "大.mp4"), filepath.Join(dir, "小.mp4")
	for path, size := range map[string]string{big: "3840x2160", small: "320x180"} {
		// 声音是一秒一声的短响，用来核对时刻
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s="+size+":d=4:r=24", "-f", "lavfi", "-i", "aevalsrc='0.5*sin(2*PI*1000*t)*lt(mod(t,1),0.05)':d=4:s=48000",
			"-c:v", "libx264", "-preset", "ultrafast", "-g", "24", "-pix_fmt", "yuv420p", "-c:a", "aac", path).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
	}
	p, err := e.CreateProject("播放", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	_, ms, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{big, small})
	if err != nil || len(ms) != 2 {
		t.Fatal(err)
	}
	a, b := ms[0], ms[1]
	do := func(ops ...Op) {
		t.Helper()
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "测试", ops); err != nil {
			t.Fatal(err)
		}
	}
	do(op("add_clip", map[string]any{"mediaId": a.ID}), op("add_clip", map[string]any{"mediaId": b.ID}), op("add_clip", map[string]any{"mediaId": b.ID, "asAudio": true}))
	wait := func(why string, ok func(map[string]*PlayMedia) bool) map[string]*PlayMedia {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			m, err := e.PlayMedia(p.ID, 0, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if ok(m) {
				return m
			}
		}
		t.Fatal("等不到：" + why)
		return nil
	}
	ready := func(f []PlayFile) bool { return len(f) == 1 && f[0].Status == "ready" }
	m := wait("预览文件", func(m map[string]*PlayMedia) bool { return ready(m[a.ID].Picture) && ready(m[b.ID].Sound) })
	if m[a.ID].Why != "big" || m[b.ID].Why != "" || len(m[b.ID].Picture) != 0 {
		t.Fatalf("该做的没做，或做了不该做的：%+v %+v", m[a.ID], m[b.ID])
	}
	// 播起来卡的补做一份；重新打开软件后不用再卡一次
	if _, err := e.PlayMedia(p.ID, 0, nil, []string{b.ID}); err != nil {
		t.Fatal(err)
	}
	wait("补做", func(m map[string]*PlayMedia) bool { return ready(m[b.ID].Picture) })
	e.play.slow = map[string]bool{}
	if v, _ := e.PlayMedia(p.ID, 0, nil, nil); v[b.ID].Why != "slow" || !ready(v[b.ID].Picture) {
		t.Errorf("重新打开后没有用做好的：%+v", v[b.ID])
	}
	pic, snd := filepath.Join(e.playDir(p.ID), m[a.ID].Picture[0].File), filepath.Join(e.playDir(p.ID), m[b.ID].Sound[0].File)
	out, _ := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v", "-show_entries", "stream=width,height,nb_read_frames", "-of", "csv=p=0", pic).Output()
	if got := strings.TrimSpace(string(out)); got != "1280,720,96" {
		t.Errorf("预览画面 %s，应为 1280,720,96", got)
	}
	onsets := func(path string) (list []int) { // 每一声从第几毫秒开始
		s := pcmOf(t, path)
		for i := 0; i < len(s); i++ {
			if s[i] > 0.1 || s[i] < -0.1 {
				list = append(list, i/48)
				i += 24000
			}
		}
		return
	}
	for name, x := range map[string][2]string{"预览画面": {big, pic}, "单独的声音": {small, snd}} {
		want, got := onsets(x[0]), onsets(x[1])
		if len(want) < 3 || len(want) != len(got) {
			t.Fatalf("%s：响了 %v，应为 %v", name, got, want)
		}
		for i := range want {
			if d := got[i] - want[i]; d < -3 || d > 3 {
				t.Errorf("%s第 %d 声差 %d 毫秒", name, i+1, d)
			}
		}
	}

	// 素材端口：带令牌、本机来源才给，只给素材
	s := NewServer(e, "tok", "")
	lane := httptest.NewServer(s.LaneHandler())
	defer lane.Close()
	get := func(path, origin string) *http.Response {
		r, _ := http.NewRequest("GET", lane.URL+path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		v, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, v.Body)
		v.Body.Close()
		return v
	}
	file, play := "/api/cut/projects/"+p.ID+"/media/"+a.ID+"/file", "/api/cut/projects/"+p.ID+"/play/"+m[a.ID].Picture[0].File
	for _, x := range []struct {
		path, origin string
		code         int
	}{
		{file + "?token=tok", "http://127.0.0.1:9", 200}, {play + "?token=tok", "http://127.0.0.1:9", 200}, {file, "", 401}, {"/api/cut/projects/" + p.ID + "/cover?token=tok", "", 200}, {file + "?token=tok", "http://evil.example", 404},
		{"/api/cut/info?token=tok", "", 404}, {"/api/cut/projects/" + p.ID + "?token=tok", "", 404}, {"/api/cut/projects/" + p.ID + "/play/..%2F..%2Fproject.json?token=tok", "", 404},
	} {
		v := get(x.path, x.origin)
		if v.StatusCode != x.code || x.code == 200 && v.Header.Get("Access-Control-Allow-Origin") != x.origin {
			t.Errorf("%s 来自 %q：%d，应为 %d", x.path, x.origin, v.StatusCode, x.code)
		}
	}

	// 超过上限从最久没用的删起，正在看的草稿不动；一键清理全部删掉
	other := filepath.Join(e.DataDir, "projects", "p_old", "cache", "play")
	_ = os.MkdirAll(other, 0o755)
	for i, name := range []string{"旧.mp4", "新.mp4"} {
		f := filepath.Join(other, name)
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Truncate(f, 700<<20)
		at := time.Now().Add(time.Duration(i-3) * time.Hour)
		_ = os.Chtimes(f, at, at)
	}
	set := e.GetSettings()
	set.PreviewLimitGB = 1
	e.UpdateSettings(set)
	e.trimPlay(p.ID)
	if left, _ := filepath.Glob(filepath.Join(other, "*")); len(left) != 1 || filepath.Base(left[0]) != "新.mp4" {
		t.Errorf("该删最久没用的那份，剩下 %v", left)
	}
	if _, err := os.Stat(pic); err != nil {
		t.Error("正在看的草稿的预览文件不该删")
	}
	if st := e.StorageInfo(); st.PlayBytes < 700<<20 {
		t.Errorf("占用算少了：%d", st.PlayBytes)
	}
	if e.ClearPlayFiles(); e.StorageInfo().PlayBytes != 0 {
		t.Error("一键清理没清干净")
	}

	// 清理缓存以后重新做；做到一半停掉，不留半截文件
	if _, err := e.ClearCache(); err != nil {
		t.Fatal(err)
	}
	wait("重新开始做", func(m map[string]*PlayMedia) bool { return len(m[a.ID].Picture) == 1 })
	e.StopPlayJobs("")
	if n := e.play.busy; n != 0 {
		t.Errorf("停掉以后还有 %d 个在做", n)
	}
	if left, _ := filepath.Glob(filepath.Join(e.playDir(p.ID), "*.tmp")); len(left) > 0 {
		t.Errorf("留下了半截文件 %v", left)
	}

	// 文件不见了
	if err := os.Rename(small, small+".x"); err != nil {
		t.Fatal(err)
	}
	e.play.probes = map[string]*playProbe{}
	wait("说明文件不在", func(m map[string]*PlayMedia) bool { return m[b.ID].Bad == "missing" })
	_ = os.Rename(small+".x", small)
	wait("文件回来后恢复", func(m map[string]*PlayMedia) bool { return m[b.ID].Bad == "" })
}

// 先做马上要用的一小段，它和整份分开放；整份好了小段就删掉。
func TestPlayPieces(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	p, _ := e.CreateProject("小段", "16:9")
	add := func(name string, ins ...int) *Media {
		f := filepath.Join(dir, name+".mp4")
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=1280x720:d=24:r=24", "-c:v", "libx264", "-preset", "ultrafast", "-g", "250", "-sc_threshold", "0", "-pix_fmt", "yuv420p", f).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		_, ms, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{f})
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range ins {
			if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": ms[0].ID, "inUs": int64(in) * Second, "durationUs": Second})}); err != nil {
				t.Fatal(err)
			}
		}
		return ms[0]
	}
	e.SetPlaying(true, true) // 外接工具正在剪：不起小段，不和落片动画抢；剪完马上补
	one, many := add("一处", 11), add("多处", 5, 8, 11, 14, 17, 20)
	begun := func() (n int) {
		e.play.mu.Lock()
		defer e.play.mu.Unlock()
		for _, j := range e.play.jobs {
			if j.piece && j.started {
				n++
			}
		}
		return
	}
	for range 40 {
		if _, err := e.PlayMedia(p.ID, 0, nil, nil); err != nil {
			t.Fatal(err)
		}
		if begun() > 0 {
			t.Fatal("外接工具正在剪，不该做小段")
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.SetPlaying(false, false)
	if begun() == 0 {
		t.Error("剪完了，应该马上开始做小段")
	}
	sawPiece := false
	for end := time.Now().Add(90 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		m, err := e.PlayMedia(p.ID, 0, nil, nil)
		if err != nil || time.Now().After(end) {
			t.Fatal("没做完", err)
		}
		for _, f := range m[one.ID].Picture {
			if f.ToUs-f.FromUs < 4*Second {
				sawPiece = true
				if f.FromUs > 11*Second || f.ToUs < 12*Second {
					t.Fatalf("小段 %d–%d 没盖住要用的 11–12 秒", f.FromUs, f.ToUs)
				}
			}
		}
		whole := func(x *Media) bool {
			v := m[x.ID].Picture
			return len(v) == 1 && v[0].Status == "ready" && v[0].FromUs == 0 && strings.HasPrefix(v[0].File, playKey(x, false))
		}
		if whole(one) && whole(many) {
			break
		}
	}
	if !sawPiece {
		t.Error("没有先做马上要用的那一小段")
	}
	left, _ := filepath.Glob(filepath.Join(e.playDir(p.ID), "*.mp4"))
	if len(left) != 2 {
		t.Errorf("整份好了以后小段没删：%v", left)
	}
}

// 播放中轮到时做不完的让给后面的：按刚做完的几段估快慢。
func TestPlayPace(t *testing.T) {
	var p playPace
	hd, uhd := playProbe{w: 1920, h: 1080, fps: 24}, playProbe{w: 3840, h: 2160, fps: 24, keyGap: 10}
	if a, b := hd.work(playRange{0, 4 * Second}), uhd.work(playRange{8 * Second, 12 * Second}); a != 4 || b != 32 {
		t.Fatalf("要花的力气 %.1f、%.1f，应为 4 和 32", a, b)
	}
	for _, x := range []struct {
		name        string
		p           playProbe
		times, cpus int
		want        bool
	}{
		{"4K 用了四处，4 核", uhd, 4, 4, true},
		{"4K 只用一处", uhd, 1, 4, false},
		{"4K 用了四处，32 核跟得上", uhd, 4, 32, false},
		{"1080P 关键帧隔 10 秒，用了十处", playProbe{w: 1920, h: 1080, fps: 24, keyGap: 10}, 10, 4, false},
	} { // 每处播 1.5 秒，前后多留的一共 1.8 秒，素材 20 秒
		one := x.p.work(playRange{8 * Second, 8*Second + 3300000})
		if got := playAtOnce(one*float64(x.times), 1.5*float64(x.times), x.p.work(playRange{0, 20 * Second}), x.cpus); got != x.want {
			t.Errorf("%s：做整份 %v，应为 %v", x.name, got, x.want)
		}
	}
	p.saw(4, 2*time.Second)
	if p.need(8) != 4*Second {
		t.Fatalf("4 份花了 2 秒，8 份估成 %d 微秒", p.need(8))
	}
	p.saw(4, 6*time.Second)
	if p.need(8) != 8*Second {
		t.Fatalf("变慢以后应估成 8 秒，实际 %d 微秒", p.need(8))
	}
}

// 引擎退出时，播放中被暂停的后台分析也要结束，不能残留。
func TestStopQuiet(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	e.SetPlaying(true, false)
	done := make(chan error, 1)
	go func() {
		_, err := e.quietOutput(context.Background(), "-re", "-f", "lavfi", "-i", "testsrc2=d=600", "-f", "null", "-")
		done <- err
	}()
	time.Sleep(600 * time.Millisecond) // 已经停住
	select {
	case err := <-done:
		t.Fatal("不该这么快结束", err)
	default:
	}
	e.StopQuiet()
	select {
	case err := <-done:
		if err == nil {
			t.Error("被结束的分析不能当成做完了")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("被暂停的进程没有结束")
	}
	if _, err := e.quietOutput(context.Background(), "-version"); err == nil {
		t.Error("正在退出，不该再起新的")
	}
}

// 做到一半原片被挪走：要说找不到，文件回来以后接着做好，不能一直停在失败。
func TestPlayFileComesBack(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	f := filepath.Join(t.TempDir(), "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=6:r=24", "-c:v", "libx264", "-preset", "ultrafast", "-g", "250", "-pix_fmt", "yuv420p", f).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	p, _ := e.CreateProject("回来", "16:9")
	_, ms, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{f})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": ms[0].ID})}); err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func(*PlayMedia) bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(30 * time.Millisecond) {
			m, err := e.PlayMedia(p.ID, 0, nil, nil)
			if err != nil || time.Now().After(end) {
				t.Fatalf("没等到%s：%+v %v", what, m[ms[0].ID], err)
			}
			if ok(m[ms[0].ID]) {
				return
			}
		}
	}
	key := playKey(ms[0], false)
	_ = os.Rename(f, f+".away")
	e.play.mu.Lock() // 格式早就看过了，轮到做的时候文件刚好不在
	if e.play.jobs == nil {
		e.play.mu.Unlock()
		_, _ = e.PlayMedia(p.ID, 0, nil, nil)
		e.play.mu.Lock()
	}
	e.play.probes[key] = &playProbe{done: true, ok: true, at: time.Now(), hasVideo: true, codec: "h264", pix: "yuv420p", wrap: "mp4", w: 640, h: 360, fps: 24, keyGap: 6}
	e.play.mu.Unlock()
	until("找不到", func(v *PlayMedia) bool { return v.Bad == "missing" })
	_ = os.Rename(f+".away", f)
	until("重新做好", func(v *PlayMedia) bool {
		return v.Bad == "" && len(v.Picture) > 0 && v.Picture[0].Status == "ready"
	})
}

// 做的时候原片坏着、回头看又在：分不清是闪断还是真坏。整份和小段先后失败，也都要自动再试；一直坏的试几次就停。
func TestPlayFileFlickers(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	old := playAgain
	playAgain = []time.Duration{200 * time.Millisecond, 300 * time.Millisecond, 400 * time.Millisecond}
	defer func() { e.StopPlayJobs(""); playAgain = old }()
	dir := t.TempDir()
	p, _ := e.CreateProject("闪断", "16:9")
	add := func(name string) (*Media, string, []byte) {
		f := filepath.Join(dir, name+".mp4")
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=20:r=24", "-c:v", "libx264", "-preset", "ultrafast", "-g", "250", "-pix_fmt", "yuv420p", f).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		good, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_, ms, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{f})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": ms[0].ID, "inUs": 8 * Second, "durationUs": Second})}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("读到一半断了"), 0o644); err != nil { // 文件在，但做不成
			t.Fatal(err)
		}
		return ms[0], f, good
	}
	flick, path, good := add("闪断")
	broken, _, _ := add("真坏")
	// 格式是断开之前看过的
	e.play.mu.Lock()
	e.playReadyLocked()
	for _, m := range []*Media{flick, broken} {
		e.play.probes[playKey(m, false)] = &playProbe{done: true, ok: true, at: time.Now(), hasVideo: true, codec: "h264", pix: "yuv420p", wrap: "mp4", w: 640, h: 360, fps: 24, keyGap: 10}
	}
	e.play.mu.Unlock()
	tried := func(m *Media) (files, most int) {
		e.play.mu.Lock()
		defer e.play.mu.Unlock()
		for path, n := range e.play.tries {
			if strings.HasPrefix(filepath.Base(path), playKey(m, false)) || strings.HasPrefix(filepath.Base(path), pieceKey(m)) {
				files, most = files+1, max(most, n)
			}
		}
		return
	}
	fixed := false
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		m, err := e.PlayMedia(p.ID, 0, nil, nil)
		if err != nil || time.Now().After(end) {
			t.Fatalf("没做完：%+v %+v %v", m[flick.ID], m[broken.ID], err)
		}
		if n, _ := tried(flick); !fixed && n == 2 { // 整份和小段都失败过了，文件才回来
			fixed = true
			if err := os.WriteFile(path, good, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		all := func(v *PlayMedia, status string) bool {
			for _, f := range v.Picture {
				if f.Status != status {
					return false
				}
			}
			return len(v.Picture) > 0
		}
		if fixed && all(m[flick.ID], "ready") && all(m[broken.ID], "failed") {
			break
		}
	}
	if _, n := tried(broken); n != len(playAgain) {
		t.Errorf("真坏的重试了 %d 次，应为 %d 次", n, len(playAgain))
	}
	time.Sleep(800 * time.Millisecond) // 比最长的间隔久：不能还在重做
	m, _ := e.PlayMedia(p.ID, 0, nil, nil)
	if _, n := tried(broken); n != len(playAgain) || m[broken.ID].Picture[0].Status != "failed" {
		t.Errorf("真坏的还在一直重做：%+v", m[broken.ID])
	}
}

// 开工时原片不在：不算做不了，清掉重新看格式再做，不占重试次数。
func TestPlayFileGoneAtStart(t *testing.T) {
	e := testEngine(t)
	e.play.mu.Lock()
	e.playReadyLocked()
	m := Media{ID: "m", Path: filepath.Join(t.TempDir(), "不在.mp4")}
	j := &playJob{PlayFile: PlayFile{Status: "working"}, project: "p", media: m, ctx: context.Background(), path: filepath.Join(t.TempDir(), "x.mp4"), started: true}
	e.play.jobs[j.path], e.play.probes[playKey(&m, false)] = j, &playProbe{done: true, ok: true}
	e.play.busy++
	e.play.mu.Unlock()
	e.makePlayFile(context.Background(), j, laneWhole)
	e.play.mu.Lock()
	defer e.play.mu.Unlock()
	if len(e.play.jobs) != 0 || len(e.play.probes) != 0 || len(e.play.tries) != 0 {
		t.Errorf("应该清掉、重新看格式：%v %v %v", e.play.jobs, e.play.probes, e.play.tries)
	}
}
