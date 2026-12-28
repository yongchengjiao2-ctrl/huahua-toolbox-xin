//go:build !windows

package cut

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 单独进程里的引擎：走到指定的步骤就把自己强行杀掉，和断电、强杀一样，没有收尾的机会。
func TestSoundHelperProcess(t *testing.T) {
	dir, at := os.Getenv("SOUND_HELPER_DIR"), os.Getenv("SOUND_KILL_AT")
	if dir == "" {
		t.Skip("只给 TestSoundKillEveryStep 用")
	}
	e, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	e.Sound.mu.Lock()
	e.Sound.poll, e.Sound.retry = 30*time.Millisecond, 100*time.Millisecond
	e.Sound.mu.Unlock()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Microsecond) {
		e.Sound.mu.Lock()
		var j soundJob
		for _, x := range e.Sound.jobs {
			j = *x
		}
		e.Sound.mu.Unlock()
		hit := string(j.Phase) == at
		if at == "sent" {
			hit = j.SentOnce && j.Phase == phaseSubmit
		}
		if at == "committed" { // 工程已经写了，任务还没记
			hit = false
			if p, err := e.GetProject(j.ProjectID); err == nil {
				hit = len(p.SoundDesigns) > 0
			}
		}
		if hit {
			if at == "read" || at == "fetch" || at == "remote" || at == "sent" { // 让这一步真正动起来再杀
				time.Sleep(60 * time.Millisecond)
			}
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		}
		if j.Phase == phaseEnd && j.Acked {
			return
		}
	}
	t.Fatal("没有走完")
}

func TestSoundKillEveryStep(t *testing.T) {
	f := newFakeSound(t)
	dir := t.TempDir()
	e := soundEngine(t, dir)
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	for _, k := range []string{"full", "fx", "music"} {
		f.set(func() { f.wav(k, 5) })
	}
	f.fail = func(http.ResponseWriter, *http.Request) bool { time.Sleep(40 * time.Millisecond); return false }
	q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "clip", ClipID: clip, Kinds: []string{"fx", "music"}})
	if err != nil {
		t.Fatal(err)
	}
	e.Sound.stop() // 这个进程只负责下单，后面都交给会被杀的进程
	j, err := e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: "r1", Original: "mute"})
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"read", "submit", "sent", "remote", "fetch", "mix", "write", "committed", "end", ""} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSoundHelperProcess$")
		cmd.Env = append(os.Environ(), "SOUND_HELPER_DIR="+dir, "SOUND_KILL_AT="+at)
		out, err := cmd.CombinedOutput()
		killed := err != nil && strings.Contains(err.Error(), "killed")
		if at != "" && !killed || at == "" && err != nil {
			// 上一次被杀时已经越过这一步，就直接走完了；只有出错才算失败
			if err != nil {
				t.Fatalf("%s: %v %s", at, err, out)
			}
			t.Logf("%s：没有杀到", at)
		}
	}
	e = soundEngine(t, dir)
	last := waitSound(t, e, j.JobID, isStep(soundDone))
	time.Sleep(300 * time.Millisecond)
	got := project(t, e, p.ID)
	if len(got.SoundDesigns) != 1 || len(got.SoundDesigns[0].Versions) != 1 || fmt.Sprint(soundLayout(got)) != "[full:false:1 fx:true:1 music:true:1]" {
		t.Fatalf("%s %v", mustJSON(last), soundLayout(got))
	}
	n := 0
	for _, m := range got.Media {
		if m.Folder == "声音设计" {
			n++
		}
	}
	if n != 3 || f.made() != 1 {
		t.Fatal("素材或订单重复", n, f.made())
	}
	list, _ := os.ReadDir(e.Sound.dir(j.JobID))
	if len(list) != 1 {
		t.Fatal("没有清理临时文件", list)
	}
}

// 真的把磁盘写满：数据目录放在 12 MB 的内存盘上。没有挂载权限时跳过。
func TestSoundDiskFull(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mount("tmpfs", dir, "tmpfs", 0, "size=24m"); err != nil {
		t.Skip("不能挂载内存盘：", err)
	}
	t.Cleanup(func() { _ = syscall.Unmount(dir, syscall.MNT_DETACH) })
	f := newFakeSound(t)
	e := soundEngine(t, dir)
	t.Cleanup(e.Sound.stop)
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	f.hold = true
	j := order(t, e, p, "design", clip, "r1", "keep", "fx", "music")
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Estimated })
	fill, err := os.Create(filepath.Join(dir, "fill"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(fill, io.LimitReader(zeros{}, 64<<20))
	fill.Close()
	before := string(mustJSON(project(t, e, p.ID).Tracks))
	f.set(func() { f.hold = false })
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "disk_full" })
	time.Sleep(300 * time.Millisecond)
	if string(mustJSON(project(t, e, p.ID).Tracks)) != before {
		t.Fatal("磁盘满时改了工程")
	}
	// 磁盘满时软件被关掉，再打开
	e.Sound.stop()
	e = soundEngine(t, dir)
	if len(project(t, e, p.ID).Tracks) != len(p.Tracks) {
		t.Fatal("工程坏了")
	}
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "disk_full" })
	_ = os.Remove(filepath.Join(dir, "fill"))
	waitSound(t, e, j.JobID, isStep(soundDone))
	if f.made() != 1 || len(soundLayout(project(t, e, p.ID))) != 3 {
		t.Fatal("恢复后不对")
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// tonePower 某个频率在一段声音里的强弱（戈泽尔算法），用来确认哪条轨道混进了成片。
func tonePower(pcm []int16, freq float64) float64 {
	w := 2 * math.Pi * freq / soundRate
	var a, b float64
	n := len(pcm) / 2
	for i := range n {
		a, b = float64(pcm[2*i])/32768+2*math.Cos(w)*a-b, a
	}
	return 2 * math.Sqrt(a*a+b*b-2*math.Cos(w)*a*b) / float64(n)
}

func soundMixdown(t *testing.T, e *Engine, p *Project) []int16 {
	t.Helper()
	dir := t.TempDir()
	j, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Name: "out", Dir: dir, Format: "wav"})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if j, _ = e.Export.Get(j.ID); j.finished() {
			break
		}
	}
	if j.Status != "done" {
		t.Fatal(j.Status, j.Error)
	}
	pcm, err := readPCM(j.Output)
	if err != nil {
		t.Fatal(err)
	}
	return pcm
}

func TestSoundExport(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	j := order(t, e, p, "design", clip, "r1", "mute", soundKinds...)
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	cut := func(pcm []int16) []int16 { return pcm[2*3*soundRate : 2*6*soundRate] }
	pcm := cut(soundMixdown(t, e, p))
	if tonePower(pcm, 440) < 0.05 {
		t.Fatal("成片里没有完整音轨")
	}
	for _, hz := range []float64{300, 600, 700, 800, 900, 1000} {
		if v := tonePower(pcm, hz); v > 1e-3 {
			t.Errorf("成片里混进了 %v Hz：%v", hz, v)
		}
	}
	// 五条分轨一起打开、静音完整音轨：不削波
	var ops []Op
	for _, tr := range p.Tracks {
		if tr.SoundKind != "" {
			ops = append(ops, mustOp("set_track", map[string]any{"trackId": tr.ID, "muted": tr.SoundKind == soundFull}))
		}
	}
	q, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	pcm = cut(soundMixdown(t, e, q))
	if tonePower(pcm, 440) > 1e-3 || tonePower(pcm, 900) < 0.01 || peakOf(pcm) > dbGain(-0.9) {
		t.Fatal("分轨", tonePower(pcm, 440), tonePower(pcm, 900), peakOf(pcm))
	}
	// 剪映：每一类一条轨道，静音状态对，静音的也留着音量
	out := filepath.Join(t.TempDir(), "draft")
	if _, err := e.WriteJianyingDraft(t.Context(), p, out, filepath.Join(t.TempDir(), "w"), false, "", func(string, float64) {}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "draft_content.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Tracks []struct {
			Type, Name string
			Attribute  int
			Segments   []struct {
				Volume float64
			}
		}
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, tr := range d.Tracks {
		if tr.Type == "audio" && len(tr.Segments) == 1 && tr.Segments[0].Volume > 0 {
			got[tr.Name] = tr.Attribute
		}
	}
	for k, name := range soundTitles {
		if at, ok := got[name]; !ok || (at == 1) != (k != soundFull) {
			t.Errorf("剪映 %s：%v %v", name, at, ok)
		}
	}
}

func TestSoundOldVersions(t *testing.T) {
	f := newFakeSound(t)
	dir := t.TempDir()
	e := soundEngine(t, dir)
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	j := order(t, e, p, "design", clip, "r1", "low", "fx", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	e.Sound.stop()
	// 旧版本不认识这几个字段，打开再存就会丢掉它们；片段、轨道都还在
	b, _ := os.ReadFile(e.projectPath(p.ID))
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	delete(raw, "soundDesigns")
	for _, tr := range raw["tracks"].([]any) {
		m := tr.(map[string]any)
		delete(m, "soundKind")
		for _, c := range m["clips"].([]any) {
			delete(c.(map[string]any), "soundDesign")
		}
	}
	b, _ = json.Marshal(raw)
	_ = os.WriteFile(e.projectPath(p.ID), b, 0o644)
	e = soundEngine(t, dir)
	got := project(t, e, p.ID)
	n := 0
	for _, tr := range got.Tracks {
		if tr.Kind == TrackAudio && tr.AudioRole != "" {
			n += len(tr.Clips)
		}
	}
	if n != 3 || len(soundOverlaps(got)) != 0 {
		t.Fatal("片段丢了", n)
	}
	// 回到新版本还能继续做，不会和旧的抢编号
	j = order(t, e, got, "design", clip, "r2", "keep", "fx", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
}

func TestSoundCapSpan(t *testing.T) {
	limit := dbGain(-12)
	keyed := []Keyframe{{AtUs: 0, Property: "volume", Value: 0.1}, {AtUs: 2 * Second, Property: "volume", Value: 1.5}, {AtUs: 6 * Second, Property: "volume", Value: 0.2, Ease: "hold"}, {AtUs: 7 * Second, Property: "volume", Value: 1}}
	for name, c := range map[string]*Clip{"常量": {Volume: 0.8, DurationUs: 10 * Second}, "曲线": {Volume: 1, DurationUs: 10 * Second, Keyframes: append(keyed, Keyframe{Property: "x", Value: 0.5})}} {
		for _, span := range [][2]int64{{3 * Second, 8 * Second}, {-Second, 4 * Second}, {5 * Second, 20 * Second}, {-1, 11 * Second}} {
			old, now := *c, *c
			now.Keyframes = slices.Clone(c.Keyframes)
			capSpan(&now, span[0], span[1], limit)
			for at := int64(0); at <= c.DurationUs; at += 7_000 {
				a, b := AnimValue(&old, "volume", at), AnimValue(&now, "volume", at)
				inside := at > span[0]+echoRamp && at < span[1]-echoRamp
				if at < span[0] || at > span[1] {
					if math.Abs(a-b) > 1e-3 {
						t.Fatalf("%s %v 选区外 %d 变了 %v → %v", name, span, at, a, b)
					}
				} else if inside && math.Abs(b-math.Min(a, limit)) > 1e-3 {
					t.Fatalf("%s %v 选区内 %d：%v 应为 %v", name, span, at, b, math.Min(a, limit))
				}
			}
		}
	}
}

func TestSoundPick(t *testing.T) {
	e := testEngine(t)
	p, clip := soundProject(t, e)
	try := func(in soundPick) string {
		if in.Action == "" {
			in.Action = "design"
		}
		out, err := pickSound(p, in)
		if err != nil {
			return err.(*SoundError).Code
		}
		return fmt.Sprintf("%d+%d", out.StartUs/10000, out.dur()/10000)
	}
	for _, c := range []struct {
		in   soundPick
		want string
	}{
		{soundPick{Scope: "clip", ClipID: clip}, "200+500"},
		{soundPick{Scope: "all"}, "0+700"},
		{soundPick{Scope: "range", StartUs: 2_013_000, EndUs: 6_610_000}, "200+460"},
		{soundPick{Scope: "range", StartUs: 2 * Second, EndUs: 5 * Second}, "too_short"},
		{soundPick{Scope: "clip"}, "no_clip"},
		{soundPick{Action: "split", Scope: "clip", ClipID: clip, StartUs: 3 * Second, EndUs: 6 * Second}, "300+300"},
		{soundPick{Action: "split", Scope: "range", ClipID: clip, StartUs: 0, EndUs: 4 * Second}, "200+200"},
		{soundPick{Action: "split", Scope: "range", ClipID: clip, StartUs: 0, EndUs: 3 * Second}, "too_short"},
	} {
		if got := try(c.in); got != c.want {
			t.Errorf("%+v：%s，应为 %s", c.in, got, c.want)
		}
	}
	p.MainTrack().Hidden = true
	if got := try(soundPick{Scope: "all"}); got != "no_picture" {
		t.Error(got)
	}
	p.MainTrack().Hidden = false
	_, _, c := p.FindClip(clip)
	c.DurationUs = 61 * Second
	if got := try(soundPick{Scope: "clip", ClipID: clip}); got != "too_long" {
		t.Error(got)
	}
}

// 最终效果都算进去：变速加复合片段、文字由界面画。60 秒的复杂画面压到上限以内。
func TestSoundRenderVideo(t *testing.T) {
	e := testEngine(t)
	p, clip := soundProject(t, e)
	ui := Actor{Kind: "ui"}
	p, _, err := e.Do(p.ID, ui, "", []Op{mustOp("set_clip", map[string]any{"clipId": clip, "patch": map[string]any{"speed": 0.8}}),
		mustOp("create_compound", map[string]any{"clipIds": []string{clip}}), mustOp("add_text", map[string]any{"text": "字幕", "startUs": 2 * Second, "durationUs": 5 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel := e.Hub.Subscribe()
	defer cancel()
	asked := make(chan bool, 1)
	go func() {
		for b := range ch {
			var ev struct {
				Type string
				Data SpriteRequest
			}
			if json.Unmarshal(b, &ev) == nil && ev.Type == "export.sprites" {
				for _, g := range ev.Data.Groups {
					_ = e.Export.FinishSprites(ev.Data.JobID, g.Key, []SpriteFrame{{DurUs: ev.Data.DurationUs}})
				}
				asked <- true
			} else if ev.Type == "export" {
				t.Error("不该出现在导出列表里")
			}
		}
	}()
	pick, err := pickSound(p, soundPick{Action: "design", Scope: "range", StartUs: 2 * Second, EndUs: 7 * Second})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "o.mp4")
	if err := e.renderSoundVideo(t.Context(), p, pick.StartUs, pick.EndUs, out, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-asked:
	default:
		t.Fatal("没有请界面画字幕")
	}
	if list := e.Export.List(); len(list) != 0 {
		t.Fatal("进了导出列表")
	}
	if left, _ := os.ReadDir(filepath.Join(e.DataDir, "exports")); len(left) != 0 {
		t.Fatal("没有清理")
	}
}

// 和 SD-01 的联调服务走一遍：SOUND_MOCK_URL=http://127.0.0.1:8799 go test -run TestSoundRealMock
func TestSoundRealMock(t *testing.T) {
	base := os.Getenv("SOUND_MOCK_URL")
	if base == "" {
		t.Skip("没有联调服务")
	}
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	user := fmt.Sprintf("demo%d", time.Now().UnixNano())
	b, _ := json.Marshal(map[string]any{"mode": "remote", "url": base, "token": user, "user": map[string]string{"username": user}})
	_ = os.WriteFile(e.AI.toolboxSessionPath(), b, 0o600)
	if c := e.Sound.Config(); !c.Open || !c.LoggedIn {
		t.Fatalf("%+v", c)
	}
	j := order(t, e, p, "design", clip, "a-"+user, "keep", soundKinds...)
	j = waitSound(t, e, j.JobID, isStep(soundDone))
	t.Logf("%s", mustJSON(j))
	p = project(t, e, p.ID)
	pcm := map[string][]int16{}
	for _, x := range p.soundPieces(j.DesignID) {
		pcm[x.c.SoundDesign.Kind], _ = readPCM(p.FindMedia(x.c.MediaID).Path)
		t.Logf("%s 音量 %.3f 静音 %v 让位 %v", x.c.SoundDesign.Kind, x.c.Volume, x.t.Muted, x.c.DuckDB)
	}
	worst := 0
	for i := range pcm[soundFull] {
		sum := 0
		for _, k := range soundKinds {
			if pcm[k] != nil {
				sum += int(pcm[k][i])
			}
		}
		worst = max(worst, int(math.Abs(float64(sum-int(pcm[soundFull][i])))))
	}
	t.Log("分轨相加和完整音轨最多差", worst)
	if worst > 12 {
		t.Error("分轨和完整音轨没有对齐到采样")
	}
	j = order(t, e, p, "split", clip, "b-"+user, "keep", "music", "voice")
	j = waitSound(t, e, j.JobID, isStep(soundDone))
	t.Logf("%s", mustJSON(j))
	// 没有人声：不建轨道，不收费，占位去掉
	silent := func(kinds ...string) {
		resp, err := http.Post(base+"/mock", "application/json", strings.NewReader(string(mustJSON(map[string]any{"silent": append([]string{}, kinds...)}))))
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(err, resp)
		}
		resp.Body.Close()
	}
	silent("voice")
	defer silent()
	for i, action := range []string{"design", "split"} {
		p, clip = soundProject(t, e)
		j = order(t, e, p, action, clip, fmt.Sprintf("c%d-%s", i, user), "keep", "music", "voice")
		j = waitSound(t, e, j.JobID, isStep(soundDone))
		t.Logf("%s", mustJSON(j))
		for _, x := range soundLayout(project(t, e, p.ID)) {
			if strings.HasPrefix(x, "voice") {
				t.Error("给空的人声建了轨道")
			}
		}
		if !slices.Equal(j.Empty, []string{"voice"}) || slices.ContainsFunc(j.Tracks, func(x LocalTrack) bool { return x.Kind == "voice" }) || j.ChargedMicros >= j.PayableMicros {
			t.Errorf("%s：空的人声处理不对", action)
		}
	}
}

// 混音：太轻的提、太响的降，峰值不过线；几条分轨叠起来也不过线；拆分保持原来的响度。
func TestSoundMixLevels(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	tone := func(name string, amp float64) string {
		pcm := make([]int16, 2*4*soundRate)
		for i := range len(pcm) / 2 {
			v := int16(amp * 32767 * math.Sin(2*math.Pi*500*float64(i)/soundRate))
			pcm[2*i], pcm[2*i+1] = v, v
		}
		f := filepath.Join(dir, name+".wav")
		if err := writePCM(f, pcm); err != nil {
			t.Fatal(err)
		}
		return f
	}
	db := func(v float64) float64 { return 20 * math.Log10(v) }
	for _, c := range []struct {
		amp  float64
		keep bool
		want float64 // 完整音轨的正弦波峰值，dBFS：双声道正弦波的响度比峰值低约 0.7
	}{{0.02, false, db(0.02) + soundMaxGainDB}, {0.5, false, -15.3}, {0.5, true, -18.3}} {
		g, err := e.mixSound(t.Context(), map[string]string{soundFull: tone("full", c.amp)}, "design", c.keep)
		if err != nil {
			t.Fatal(err)
		}
		if got := db(c.amp * g[soundFull]); math.Abs(got-c.want) > 0.6 {
			t.Errorf("%v %v：%.2f dB，应为 %.2f", c.amp, c.keep, got, c.want)
		}
	}
	loud := map[string]string{soundFull: tone("full", 0.1), "fx": tone("fx", 0.9), "music": tone("music", 0.9)}
	g, err := e.mixSound(t.Context(), loud, "design", false)
	if err != nil || 0.9*(g["fx"]+g["music"]) > dbGain(soundPeakDB)+1e-3 || g["fx"] != g["music"] {
		t.Error("分轨叠起来会削波", g, err)
	}
	delete(loud, soundFull)
	loud["fx"], loud["music"] = tone("fx", 0.2), tone("music", 0.3)
	if g, _ = e.mixSound(t.Context(), loud, "split", true); g["fx"] != 1 || g["music"] != 1 {
		t.Error("拆分不该改响度", g)
	}
}
