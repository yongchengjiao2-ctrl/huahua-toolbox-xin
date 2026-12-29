package cut

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// 假的声音服务：按约定的接口应答，记录每个请求。单独进程的测试也用它，所以状态都在这里。
type fakeSound struct {
	t          *testing.T
	mu         sync.Mutex
	srv        *httptest.Server
	hits       []string
	auth       []string
	jobs       map[string]*fakeJob // requestId
	created    int
	uploads    [][]byte
	metas      []map[string]string
	fail       func(w http.ResponseWriter, r *http.Request) bool // 返回真表示已经应答
	hold       bool                                              // 停在 generating
	empty      []string
	outcome    string  // ready | partial | failed
	stretch    float64 // 交付的时长比要求多几秒
	quoteKinds []string
	quoteDur   int64
	quoteAct   string
	acks       int
	wavs       map[string][]byte
}

type fakeJob struct {
	id, req, action string
	kinds           []string
	dur             int64
	polls           int
}

func fakeToken(user string) string {
	b, _ := json.Marshal(map[string]any{"userId": user, "exp": time.Now().Add(time.Hour).Unix()})
	return "h." + base64.RawURLEncoding.EncodeToString(b) + ".secret-" + user
}

func newFakeSound(t *testing.T) *fakeSound {
	f := &fakeSound{t: t, jobs: map[string]*fakeJob{}, outcome: "ready", wavs: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSound) login(e *Engine, user string) {
	f.t.Helper()
	b, _ := json.Marshal(map[string]any{"mode": "remote", "url": f.srv.URL, "token": fakeToken(user), "user": map[string]string{"username": user}})
	if err := os.WriteFile(e.AI.toolboxSessionPath(), b, 0o600); err != nil {
		f.t.Fatal(err)
	}
	e.AI.toolboxIdentity()
}

// tone 每一类用不同的频率，能听出（量出）谁是谁。44.1k 单声道，顺便考验转换。
func (f *fakeSound) wav(kind string, sec float64) []byte {
	key := fmt.Sprint(kind, sec)
	if b := f.wavs[key]; b != nil {
		return b
	}
	freq := map[string]int{"full": 440, "fx": 600, "foley": 700, "music": 800, "voice": 900, "ambience": 1000}[kind]
	out := filepath.Join(f.t.TempDir(), kind+".wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("sine=f=%d:r=44100:d=%f", freq, sec), "-c:a", "pcm_s16le", out).CombinedOutput(); err != nil {
		f.t.Errorf("wav: %v %s", err, b)
	}
	b, _ := os.ReadFile(out)
	f.wavs[key] = b
	return b
}

func (j *fakeJob) delivered(outcome string) []string {
	switch {
	case outcome == "partial":
		return []string{"full"}
	case j.action == "design" && len(j.kinds) > 1:
		return append([]string{"full"}, j.kinds...)
	}
	return j.kinds
}

func (f *fakeSound) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits = append(f.hits, r.Method+" "+r.URL.Path)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if f.fail != nil && f.fail(w, r) {
		return
	}
	deny := func(code int, id, msg string) {
		writeJSON(w, code, map[string]any{"error": map[string]string{"code": id, "message": msg}})
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/cut/sound/")
	if !ok || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer h.") {
		deny(401, "unauthorized", "未登录")
		return
	}
	show := func(j *fakeJob) map[string]any {
		out := map[string]any{"jobId": j.id, "requestId": j.req, "action": j.action, "kinds": j.kinds, "durationUs": j.dur, "expectedMs": 1000, "reservedMicros": 9000, "tracks": []any{}, "chargedMicros": 0}
		j.polls++
		switch {
		case f.hold || j.polls < 3:
			out["status"] = "generating"
		case j.polls < 4 && j.action == "design" && len(j.kinds) > 1:
			out["status"] = "splitting"
		default:
			out["status"] = f.outcome
			if f.outcome == "failed" {
				out["error"] = map[string]string{"code": "failed", "message": "vendor seedance http://x secret"}
				break
			}
			out["chargedMicros"] = 8000
			var list []any
			out["empty"] = f.empty
			for _, k := range j.delivered(f.outcome) {
				if slices.Contains(f.empty, k) {
					continue
				}
				b := f.wav(k, float64(j.dur)/1e6+f.stretch)
				list = append(list, map[string]any{"kind": k, "durationUs": j.dur, "bytes": len(b), "sha256": fmt.Sprintf("%x", sha256.Sum256(b))})
			}
			out["tracks"] = list
		}
		return out
	}
	parts := strings.Split(path, "/")
	switch {
	case path == "config":
		kinds := []any{}
		for _, k := range soundKinds {
			kinds = append(kinds, map[string]any{"id": k, "name": k, "open": true, "micros": 300000, "vendorModel": "leak-model"})
		}
		writeJSON(w, 200, map[string]any{"version": "7", "mode": "live", "open": true, "minDesignUs": 4000000, "minSplitUs": 2000000, "maxUs": 60000000, "baseMicros": 500000, "splitMicros": 200000, "splitOpen": true,
			"kinds": kinds, "discountPpm": 1000000, "balanceMicros": 5000000, "apiKey": "leak-key", "cost": 6})
	case path == "quotes":
		var a struct {
			Action     string
			Kinds      []string
			DurationUs int64
		}
		_ = json.NewDecoder(r.Body).Decode(&a)
		f.quoteKinds, f.quoteDur, f.quoteAct = a.Kinds, a.DurationUs, a.Action
		writeJSON(w, 200, map[string]any{"quoteId": fmt.Sprintf("q%d", len(f.hits)), "lines": []any{map[string]any{"id": "base", "micros": 9000}}, "totalMicros": 9000, "payableMicros": 9000, "balanceMicros": 5000000, "tracks": len(a.Kinds), "expiresAt": time.Now().Add(5 * time.Minute), "configVersion": "7"})
	case path == "jobs" && r.Method == "POST":
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			deny(400, "bad", "格式错误")
			return
		}
		var meta map[string]string
		_ = json.Unmarshal([]byte(r.FormValue("meta")), &meta)
		file, _, err := r.FormFile("media")
		if err != nil {
			deny(400, "bad", "缺少画面")
			return
		}
		b, _ := io.ReadAll(file)
		if fmt.Sprintf("%x", sha256.Sum256(b)) != meta["sha256"] {
			deny(400, "bad", "摘要不对")
			return
		}
		f.uploads, f.metas = append(f.uploads, b), append(f.metas, meta)
		j := f.jobs[meta["requestId"]]
		if j == nil {
			f.created++
			j = &fakeJob{id: fmt.Sprintf("rj%d", f.created), req: meta["requestId"], action: f.quoteAct, kinds: f.quoteKinds, dur: f.quoteDur}
			f.jobs[j.req] = j
		}
		writeJSON(w, 200, show(j))
	case parts[0] == "requests" && len(parts) == 2:
		if j := f.jobs[parts[1]]; j != nil {
			writeJSON(w, 200, show(j))
			return
		}
		deny(404, "not_found", "没有这个任务")
	case parts[0] == "jobs" && len(parts) >= 2:
		for _, j := range f.jobs {
			if j.id != parts[1] {
				continue
			}
			switch {
			case len(parts) == 2:
				writeJSON(w, 200, show(j))
			case parts[2] == "ack":
				f.acks++
				writeJSON(w, 200, map[string]bool{"ok": true})
			case parts[2] == "tracks":
				w.Header().Set("Content-Type", "audio/wav")
				http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(f.wav(parts[3], float64(j.dur)/1e6+f.stretch))))
			}
			return
		}
		deny(404, "not_found", "没有这个任务")
	default:
		deny(404, "not_found", "没有")
	}
}

func (f *fakeSound) set(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }
func (f *fakeSound) made() int     { f.mu.Lock(); defer f.mu.Unlock(); return f.created }

func soundEngine(t *testing.T, dir string) *Engine {
	t.Helper()
	e, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	e.Sound.mu.Lock()
	e.Sound.poll, e.Sound.retry = 30*time.Millisecond, 100*time.Millisecond
	e.Sound.mu.Unlock()
	t.Cleanup(e.Sound.stop)
	return e
}

// soundProject 一段 5 秒带原声的画面，前面有 2 秒黑场。
func soundProject(t *testing.T, e *Engine) (*Project, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret-name.mp4")
	synth(t, e, path, "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=6", "-f", "lavfi", "-i", "sine=f=300:r=48000:d=6", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac")
	p, err := e.CreateProject("机密剧本", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	p, ms, _, err := e.ImportPaths(t.Context(), p.ID, Actor{Kind: "ui"}, []string{path})
	if err != nil || len(ms) != 1 {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_track", map[string]any{"trackId": p.MainTrack().ID, "free": true})})
	if err != nil {
		t.Fatal(err)
	}
	p, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("add_clip", map[string]any{"mediaId": ms[0].ID, "startUs": 2 * Second, "durationUs": 5 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	return p, r[0].ClipIDs[0]
}

func order(t *testing.T, e *Engine, p *Project, action, clip, request, original string, kinds ...string) *LocalJob {
	t.Helper()
	q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: action, Scope: "clip", ClipID: clip, Kinds: kinds})
	if err != nil {
		t.Fatal(err)
	}
	j, err := e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: request, Prompt: "机密要求", Original: original})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func waitSound(t *testing.T, e *Engine, id string, ok func(*LocalJob) bool) *LocalJob {
	t.Helper()
	var j *LocalJob
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var err error
		if j, err = e.Sound.Job(id); err != nil {
			t.Fatal(err)
		}
		if ok(j) {
			return j
		}
		if j.Step == soundFailed {
			break
		}
	}
	t.Fatalf("等不到：%s", mustJSON(j))
	return nil
}

func isStep(s string) func(*LocalJob) bool { return func(j *LocalJob) bool { return j.Step == s } }

func soundLayout(p *Project) (out []string) {
	for _, t := range p.Tracks {
		if t.SoundKind != "" {
			out = append(out, fmt.Sprintf("%s:%v:%d", t.SoundKind, t.Muted, len(t.Clips)))
		}
	}
	return
}

func project(t *testing.T, e *Engine, id string) *Project {
	t.Helper()
	p, err := e.GetProject(id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSoundDesignFlow(t *testing.T) {
	f := newFakeSound(t)
	f.stretch = 0.3
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	j := order(t, e, p, "design", clip, "r1", "low", "ambience", "fx", "music")
	if again, err := e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: e.Sound.snap(e.Sound.jobs[j.JobID]).QuoteID, RequestID: "r1"}); err != nil || again.JobID != j.JobID {
		t.Fatal("重复提交要返回原任务", err)
	}
	j = waitSound(t, e, j.JobID, isStep(soundDone))
	if j.Percent != 100 || j.ChargedMicros != 8000 || j.BalanceMicros != 5000000 || f.made() != 1 {
		t.Fatalf("%s", mustJSON(j))
	}
	got := project(t, e, p.ID)
	if l := fmt.Sprint(soundLayout(got)); l != "[full:false:1 fx:true:1 music:true:1 ambience:true:1]" {
		t.Fatal(l)
	}
	last := got.Tracks[len(got.Tracks)-4:]
	for _, tr := range last {
		c := tr.Clips[0]
		m := got.FindMedia(c.MediaID)
		pcm, err := readPCM(m.Path)
		if err != nil || len(pcm)/2 != 5*soundRate || c.StartUs != 2*Second || c.DurationUs != 5*Second || c.SoundDesign.Version != 1 || tr.AudioRole != soundRole(tr.SoundKind) {
			t.Fatal(tr.Name, err, len(pcm)/2, c.StartUs)
		}
		if pcm[len(pcm)-1] != 0 {
			t.Fatal("裁短后没有淡出")
		}
	}
	_, _, v := got.FindClip(clip)
	if hasKeys(v, "volume") || v.Volume > dbGain(-12)+1e-9 {
		t.Fatal("原声没有压低", v.Volume)
	}
	// 一步撤销，全部还原；素材留着；重做回来
	back, _, err := e.Undo(p.ID, Actor{Kind: "ui"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, v = back.FindClip(clip)
	if len(soundLayout(back)) != 0 || v.Volume != 1 || back.FindMedia(j.Tracks[0].MediaID) == nil || len(back.SoundDesigns) != 0 {
		t.Fatal("撤销不完整")
	}
	fwd, _, err := e.Redo(p.ID, Actor{Kind: "ui"})
	if err != nil || len(soundLayout(fwd)) != 4 || len(fwd.SoundDesigns) != 1 {
		t.Fatal("重做不完整", err)
	}
	// 上传的画面：无声、尺寸、时长都对，不带文件名
	up := filepath.Join(t.TempDir(), "up.mp4")
	_ = os.WriteFile(up, f.uploads[0], 0o600)
	info, err := e.probeSrc(t.Context(), up)
	if err != nil || info.HasAudio || max(info.W, info.H) > soundMaxSide {
		t.Fatalf("%+v %v", info, err)
	}
	out, _ := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v", "-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", up).Output()
	if strings.TrimSpace(string(out)) != "125" {
		t.Fatal("画面帧数", string(out))
	}
	if strings.Contains(string(f.uploads[0]), "secret-name") || f.metas[0]["prompt"] != "机密要求" {
		t.Fatal("上传内容不对")
	}
	time.Sleep(100 * time.Millisecond)
	f.set(func() {
		if f.acks != 1 {
			t.Errorf("确认了 %d 次", f.acks)
		}
	})
}

func TestSoundSingleAndSplit(t *testing.T) {
	f := newFakeSound(t)
	f.stretch = -0.5
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	j := order(t, e, p, "design", clip, "r1", "keep", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	if l := fmt.Sprint(soundLayout(p)); l != "[music:false:1]" {
		t.Fatal(l)
	}
	j = order(t, e, p, "split", clip, "r2", "keep", "voice")
	j = waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	if l := fmt.Sprint(soundLayout(p)); l != "[music:false:1 voice:true:1]" || len(p.SoundDesigns) != 2 {
		t.Fatal(l)
	}
	_, _, v := p.FindClip(clip)
	if v.Volume != 1 {
		t.Fatal("拆分动了原声")
	}
	in := filepath.Join(t.TempDir(), "in.wav")
	_ = os.WriteFile(in, f.uploads[1], 0o600)
	if pcm, err := readPCM(in); err != nil || len(pcm)/2 != 5*soundRate {
		t.Fatal("拆分的来源", err, len(pcm)/2)
	}
	// 打开分轨要给提示
	for _, tr := range p.Tracks {
		if tr.SoundKind == "voice" {
			p, _, _ = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_track", map[string]any{"trackId": tr.ID, "muted": false})})
		}
	}
	if o := soundOverlaps(p); len(o) != 1 || o[0].Source != clip {
		t.Fatalf("%+v", o)
	}
}

func TestSoundFailures(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	f.outcome = "failed"
	j := order(t, e, p, "design", clip, "r1", "mute", "fx", "music")
	for {
		if j, _ = e.Sound.Job(j.JobID); j.Step == soundFailed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.ContainsAny(j.Error.Message, "abcdefghijklmnopqrstuvwxyz") || project(t, e, p.ID).Rev != p.Rev {
		t.Fatal("失败时不能带出服务端原文，也不能改工程", j.Error.Message)
	}
	f.set(func() { f.outcome = "partial" })
	j = order(t, e, p, "design", clip, "r2", "keep", "fx", "music")
	j = waitSound(t, e, j.JobID, isStep(soundPartial))
	if l := fmt.Sprint(soundLayout(project(t, e, p.ID))); l != "[full:false:1]" || j.Note == "" {
		t.Fatal(l)
	}
	// 余额不足：不重试，也不改工程
	p = project(t, e, p.ID)
	f.set(func() {
		f.fail = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/jobs") {
				_, _ = io.Copy(io.Discard, r.Body)
				writeJSON(w, 402, map[string]any{"error": map[string]string{"code": "insufficient", "message": "x"}})
				return true
			}
			return false
		}
	})
	j = order(t, e, p, "design", clip, "r3", "keep", "fx")
	for j.Step != soundFailed {
		time.Sleep(10 * time.Millisecond)
		j, _ = e.Sound.Job(j.JobID)
	}
	if j.Error.Code != "insufficient" {
		t.Fatal(j.Error)
	}
}

func TestSoundFollowsAndNeedsPlace(t *testing.T) {
	f := newFakeSound(t)
	f.hold = true
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	ui := Actor{Kind: "ui"}
	j := order(t, e, p, "design", clip, "r1", "mute", "fx", "music")
	waitSound(t, e, j.JobID, isStep(soundGenerate))
	if _, _, err := e.Do(p.ID, ui, "", []Op{mustOp("move_clip", map[string]any{"clipId": clip, "startUs": 3*Second + 40000}), mustOp("add_text", map[string]any{"text": "改动", "durationUs": Second})}); err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.hold = false })
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	ps := p.soundPieces(p.SoundDesigns[0].ID)
	if len(ps) != 3 || ps[0].c.StartUs != 3*Second+40000 {
		t.Fatal("没有跟着画面走")
	}
	// 第二版做到一半，画面被裁
	f.set(func() { f.hold = true })
	j = order(t, e, p, "design", clip, "r2", "mute", "fx", "music")
	if j.Version != 2 || j.DesignID != p.SoundDesigns[0].ID {
		t.Fatal("同一选区要算下一版", j.Version)
	}
	waitSound(t, e, j.JobID, isStep(soundGenerate))
	p, _, err := e.Do(p.ID, ui, "", []Op{mustOp("trim_clip", map[string]any{"clipId": clip, "side": "right", "toUs": 7 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.hold = false })
	j = waitSound(t, e, j.JobID, isStep(soundNeeds))
	now := project(t, e, p.ID)
	if now.FindMedia(j.Tracks[0].MediaID) == nil || string(mustJSON(now.Tracks)) != string(mustJSON(p.Tracks)) {
		t.Fatal("素材要先进素材库，时间线不能动")
	}
	if _, err := e.Sound.Place(j.JobID, "playhead", 10*Second); err != nil {
		t.Fatal(err)
	}
	waitSound(t, e, j.JobID, isStep(soundDone))
	now = project(t, e, p.ID)
	if now.SoundDesigns[0].Current != 2 {
		t.Fatal("没有写入")
	}
	if _, _, err := e.Undo(p.ID, ui); err != nil {
		t.Fatal(err)
	}
	if string(mustJSON(project(t, e, p.ID).Tracks)) != string(mustJSON(p.Tracks)) {
		t.Fatal("撤销没有还原")
	}
	// 撤销以后还能重新放
	if _, err := e.Sound.Place(j.JobID, "original", 0); err != nil {
		t.Fatal(err)
	}
	waitSound(t, e, j.JobID, func(*LocalJob) bool { return project(t, e, p.ID).SoundDesigns[0].Current == 2 })
}

func TestSoundVersionsAndRelabel(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	h := NewServer(e, "", "").Handler()
	post := func(path string, body any) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/sound/"+path, strings.NewReader(string(mustJSON(body)))))
		return w.Code, w.Body.String()
	}
	j := order(t, e, p, "design", clip, "r1", "mute", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	// 用户自己调小一半、挪一点
	mc := p.soundPieces(j.DesignID)[0].c
	base := mc.Volume
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_clip", map[string]any{"clipId": mc.ID, "patch": map[string]any{"volume": base / 2, "fadeInUs": 300000}})})
	if err != nil {
		t.Fatal(err)
	}
	j = order(t, e, p, "design", clip, "r2", "keep", "fx", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	if l := fmt.Sprint(soundLayout(p)); l != "[full:false:1 fx:true:1 music:true:1]" || j.Version != 2 {
		t.Fatal(l, j.Version)
	}
	_, _, v := p.FindClip(clip)
	if v.Volume != 1 {
		t.Fatal("换成保留以后原声要回来", v.Volume)
	}
	for _, x := range p.soundPieces(j.DesignID) {
		if x.c.SoundDesign.Kind == "music" {
			tk := oldTake(p.SoundDesigns[0], x.c.SoundDesign, x.c.MediaID)
			if d := x.c.Volume/tk.Volume - 0.5; d > 1e-6 || d < -1e-6 || x.c.FadeInUs != 300000 {
				t.Fatal("用户的音量和淡入没有保留", x.c.Volume, tk.Volume)
			}
		}
	}
	before := string(mustJSON(p.Tracks))
	code, body := post("versions", map[string]any{"projectId": p.ID, "rev": p.Rev, "designId": j.DesignID, "version": 1})
	p = project(t, e, p.ID)
	if l := fmt.Sprint(soundLayout(p)); code != 200 || l != "[music:false:1]" {
		t.Fatal(code, body, l)
	}
	p, _, _ = e.Undo(p.ID, Actor{Kind: "ui"})
	if string(mustJSON(p.Tracks)) != before {
		t.Fatal("切换版本要一步撤销")
	}
	if code, _ := post("versions", map[string]any{"projectId": p.ID, "rev": p.Rev - 1, "designId": j.DesignID, "version": 1}); code != 409 {
		t.Fatal(code)
	}
	var fx *Clip
	for _, x := range p.soundPieces(j.DesignID) {
		if x.c.SoundDesign.Kind == "fx" {
			fx = x.c
		}
	}
	if code, body := post("relabel", map[string]any{"projectId": p.ID, "rev": p.Rev, "clipId": fx.ID, "kind": "ambience"}); code != 200 {
		t.Fatal(body)
	}
	p = project(t, e, p.ID)
	tr, _, c := p.FindClip(fx.ID)
	if tr.SoundKind != "ambience" || tr.AudioRole != "ambience" || !tr.Muted || tr.Name != "环境声" || c.Name != "环境声" || c.SoundDesign.Kind != "ambience" {
		t.Fatalf("%+v", tr)
	}
	if o := soundOverlaps(p); len(o) != 0 {
		t.Fatal("默认状态不该提示", o)
	}
	p, _, _ = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_track", map[string]any{"trackId": tr.ID, "muted": false})})
	if o := soundOverlaps(p); len(o) != 1 || !slices.Equal(o[0].TrackIDs, []string{tr.ID}) {
		t.Fatal("同时打开要提示", o)
	}
}

func TestSoundOfflineAccountAndDisk(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	// 下单时服务端收到了，但回应丢了；之后断一阵再恢复
	lost, down := false, 0
	f.fail = func(w http.ResponseWriter, r *http.Request) bool {
		if down > 0 {
			down--
			panic(http.ErrAbortHandler)
		}
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/jobs") && !lost {
			lost, down = true, 5
			_ = r.ParseMultipartForm(64 << 20)
			var meta map[string]string
			_ = json.Unmarshal([]byte(r.FormValue("meta")), &meta)
			f.created++
			f.jobs[meta["requestId"]] = &fakeJob{id: "rj1", req: meta["requestId"], action: f.quoteAct, kinds: f.quoteKinds, dur: f.quoteDur}
			panic(http.ErrAbortHandler)
		}
		return false
	}
	f.set(func() { f.hold = true })
	j := order(t, e, p, "design", clip, "r1", "keep", "fx")
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "offline" })
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return !j.Paused && j.Estimated })
	if f.made() != 1 {
		t.Fatal("重复下单", f.made())
	}
	// 换账号：停下，不拿别人的登录去查；换回来接着走
	f.login(e, "u2")
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "other_account" })
	f.login(e, "u1")
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return !j.Paused })
	// 登录过期
	f.set(func() {
		f.fail = func(w http.ResponseWriter, r *http.Request) bool {
			writeJSON(w, 401, map[string]any{"error": "登录令牌已过期"})
			return true
		}
	})
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "expired" })
	if _, err := os.Stat(e.Sound.link.path); !os.IsNotExist(err) {
		t.Fatal("过期的登录要删掉")
	}
	f.set(func() { f.fail, f.hold = nil, false })
	f.login(e, "u1")
	// 磁盘写不进去（素材目录被占成文件，等同写入失败）之外，磁盘满按错误码识别
	if !diskFull(&os.PathError{Op: "write", Path: "x", Err: fmt.Errorf("No space left on device")}) {
		t.Fatal("磁盘满没有认出来")
	}
	waitSound(t, e, j.JobID, isStep(soundDone))
}

func TestSoundLinkOnly(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	e.RegisterLocalServices()
	f.login(e, "u1")
	token := fakeToken("u1")
	if e.AI.loggedIn() || e.AI.CloudTok != "" {
		t.Fatal("登录不能给别的云端功能")
	}
	h := NewServer(e, "", "").Handler()
	do := func(method, path, body string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Body.String()
	}
	p, clip := soundProject(t, e)
	f.set(func() { f.hits = nil })
	for _, x := range []string{"cloud/login", "cloud/orders", "task-run", "task-quotes", "ai/write", "sfx/quote", "sfx/jobs", "sfx/design/quote", "sfx/vision-quote", "projects/" + p.ID + "/chat"} {
		do("POST", "/api/cut/"+x, "{}")
	}
	for _, x := range []string{"cloud", "cloud/wallet", "cloud/receipts", "cloud/membership", "ai/catalog?refresh=1", "agent/runs"} {
		do("GET", "/api/cut/"+x, "")
	}
	ctx := t.Context()
	_ = e.AI.cloudJSON(ctx, "GET", "/api/v1/auth/me", nil, nil, nil)
	_, _ = e.AI.CloudUseToken(ctx, f.srv.URL, token)
	_, _ = e.AI.cloudClient.Get(f.srv.URL + "/api/v1/cut/v1/balance")
	_, _ = e.AI.client.Get(f.srv.URL + "/api/v1/cut/catalog")
	f.set(func() {
		if len(f.hits) != 0 {
			t.Fatal("锁着的功能发出了请求", f.hits)
		}
	})
	// 绕行、换主机、别的方法
	l := e.Sound.link
	for _, x := range []string{"../v1/balance", "..%2fv1", "jobs/../../v1", `jobs\x`, "/x", "jobs/%2e%2e/x"} {
		if _, err := l.send(ctx, soundRequest{method: "GET", path: x}); err == nil {
			t.Error("放行了", x)
		}
	}
	if _, err := l.send(ctx, soundRequest{method: "DELETE", path: "config"}); err == nil {
		t.Error("放行了 DELETE")
	}
	gate := http.Client{Transport: soundGate{"https://a.example", http.DefaultTransport}}
	for _, x := range []string{"https://b.example/api/v1/cut/sound/config", "http://a.example/api/v1/cut/sound/config", "https://a.example/api/v1/cut/v1/balance", "https://u:p@a.example/api/v1/cut/sound/config"} {
		if _, err := gate.Get(x); err == nil || !strings.Contains(err.Error(), errSoundBlocked.Error()) {
			t.Error("放行了", x, err)
		}
	}
	f.set(func() {
		if len(f.hits) != 0 {
			t.Fatal(f.hits)
		}
	})
	// 不跟随跳转
	other := 0
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { other++ }))
	defer evil.Close()
	f.set(func() {
		f.fail = func(w http.ResponseWriter, r *http.Request) bool {
			http.Redirect(w, r, evil.URL+"/api/v1/cut/sound/config", 307)
			return true
		}
	})
	if _, err := l.send(ctx, soundRequest{method: "GET", path: "config"}); err != errSoundServer || other != 0 {
		t.Fatal("跟随了跳转", err)
	}
	f.set(func() { f.fail = nil })
	// 扫描输出：接口、工程、任务记录里没有凭据、密钥、模型、成本
	sub, cancel := e.Hub.Subscribe()
	defer cancel()
	var seen strings.Builder
	seen.WriteString(do("GET", "/api/cut/sound/config", ""))
	if !strings.Contains(seen.String(), `"loggedIn":true`) || !strings.Contains(seen.String(), `"open":true`) {
		t.Fatal(seen.String())
	}
	j := order(t, e, p, "design", clip, "r1", "low", "fx", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	for _, x := range []string{"cloud", "info", "sound/jobs", "sound/jobs/" + j.JobID, "projects/" + p.ID, "projects/" + p.ID + "/echoes"} {
		seen.WriteString(do("GET", "/api/cut/"+x, ""))
	}
	for len(sub) > 0 {
		seen.Write(<-sub)
	}
	_ = filepath.WalkDir(e.DataDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path != l.path && !strings.HasSuffix(path, ".wav") {
			b, _ := os.ReadFile(path)
			seen.Write(b)
		}
		return nil
	})
	for _, bad := range []string{token, "secret-u1", "leak-", "apiKey", "vendorModel", `"cost"`, f.srv.URL} {
		if strings.Contains(seen.String(), bad) {
			t.Error("输出里有", bad)
		}
	}
	if st, err := os.Stat(l.path); err != nil || !ownFile(l.path) || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatal("会话文件权限", err)
	}
	// 退出、工具箱说没登录、别人能写的交接文件
	do("POST", "/api/cut/sound/logout", "{}")
	if s := do("GET", "/api/cut/sound/config", ""); !strings.Contains(s, `"loggedIn":false`) || !strings.Contains(s, errSoundLogin.Message) {
		t.Fatal(s)
	}
	f.login(e, "u1")
	_ = os.WriteFile(e.AI.toolboxSessionPath(), []byte(`{"mode":"local","token":"x","user":{"username":"u1"}}`), 0o600)
	if e.Sound.Config().LoggedIn {
		t.Fatal("没登录要立即清掉旧会话")
	}
	b, _ := json.Marshal(map[string]any{"mode": "remote", "url": f.srv.URL, "token": token})
	_ = os.WriteFile(e.AI.toolboxSessionPath(), b, 0o600)
	if runtime.GOOS == "windows" {
		// Windows 使用所有者检查和 DPAPI，POSIX 写权限位在这里无效。
		if !ownFile(e.AI.toolboxSessionPath()) || ownFile(filepath.Dir(e.AI.toolboxSessionPath())) {
			t.Fatal("Windows 交接文件所有者或文件类型检查异常")
		}
	} else {
		_ = os.Chmod(e.AI.toolboxSessionPath(), 0o666)
		if e.Sound.Config().LoggedIn {
			t.Fatal("别人能写的交接文件不能信")
		}
	}
	for in, want := range map[string]string{"http://example.com": "", "https://Example.com/": "https://example.com", "https://a@b.com": "", "ftp://x": "", "http://127.0.0.1:8": "http://127.0.0.1:8"} {
		if got := soundBase(in); got != want {
			t.Error(in, got)
		}
	}
}

func TestSoundTwoProjectsBusyEmpty(t *testing.T) {
	f := newFakeSound(t)
	f.hold, f.empty = true, []string{"voice"}
	e := soundEngine(t, t.TempDir())
	a, ca := soundProject(t, e)
	b, cb := soundProject(t, e)
	f.login(e, "u1")
	ja := order(t, e, a, "design", ca, "ra", "keep", "fx", "voice")
	jb := order(t, e, b, "design", cb, "rb", "mute", "fx", "music")
	if len(ja.Tracks) != 3 || ja.Tracks[0].Kind != soundFull || ja.Tracks[2].Kind != "voice" {
		t.Fatalf("一开始就要列出全部轨道 %s", mustJSON(ja))
	}
	waitSound(t, e, ja.JobID, func(j *LocalJob) bool { return j.Estimated })
	e.mu.Lock()
	e.planBusy[a.ID] = "x"
	e.mu.Unlock()
	f.set(func() { f.hold = false })
	waitSound(t, e, jb.JobID, isStep(soundDone))
	waitSound(t, e, ja.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "busy" })
	e.mu.Lock()
	delete(e.planBusy, a.ID)
	e.mu.Unlock()
	ja = waitSound(t, e, ja.JobID, isStep(soundDone))
	if !slices.Equal(ja.Empty, []string{"voice"}) || len(ja.Tracks) != 2 || ja.Tracks[1].ClipID == "" {
		t.Fatalf("%s", mustJSON(ja))
	}
	la, lb := fmt.Sprint(soundLayout(project(t, e, a.ID))), fmt.Sprint(soundLayout(project(t, e, b.ID)))
	if la != "[full:false:1 fx:true:1]" || lb != "[full:false:1 fx:true:1 music:true:1]" || len(e.Sound.Jobs(a.ID)) != 1 {
		t.Fatal(la, lb)
	}
}

// MCP 令牌单独下单被拒；界面能下；引擎重启后旧口令失效，重新取一次页面就有新的。
func TestSoundUIKey(t *testing.T) {
	f := newFakeSound(t)
	dir := t.TempDir()
	ui := t.TempDir()
	_ = os.WriteFile(filepath.Join(ui, "index.html"), []byte("<html><head><title>x</title></head><body></body></html>"), 0o644)
	e := soundEngine(t, dir)
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	s := NewServer(e, "mcp-token-fixture", ui)
	get := func(s *Server, host, path string) string {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	keyOf := func(page string) string {
		_, rest, _ := strings.Cut(page, `name="cut-ui-key" content="`)
		k, _, _ := strings.Cut(rest, `"`)
		return k
	}
	send := func(s *Server, key, body string) (int, string) {
		r := httptest.NewRequest("POST", "/api/cut/sound/jobs", strings.NewReader(body))
		r.Header.Set("X-Cut-Token", "mcp-token-fixture")
		if key != "" {
			r.Header.Set(uiKeyHeader, key)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "clip", ClipID: clip, Kinds: []string{"fx"}})
	if err != nil {
		t.Fatal(err)
	}
	body := string(mustJSON(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: "r1"}))
	old := keyOf(get(s, "127.0.0.1:18688", "/"))
	if len(old) != 48 || keyOf(get(s, "evil.example", "/")) != "" || keyOf(get(s, "localhost:1", "/any/page")) != old {
		t.Fatal("页面里的口令不对")
	}
	for _, bad := range []string{"", "mcp-token-fixture", strings.Repeat("0", 48)} {
		if code, out := send(s, bad, body); code != 403 || !strings.Contains(out, "请在花花剪辑里点生成") {
			t.Fatal(code, out)
		}
	}
	if len(e.Sound.Jobs("")) != 0 || f.made() != 0 {
		t.Fatal("被拒了还下了单")
	}
	again := NewServer(e, "mcp-token-fixture", ui) // 重启后的引擎
	if code, _ := send(again, old, body); code != 403 {
		t.Fatal("旧口令还能用")
	}
	fresh := keyOf(get(again, "127.0.0.1:18688", "/"))
	code, out := send(again, fresh, body)
	if fresh == old || code != 200 {
		t.Fatal(code, out)
	}
	sub, cancel := e.Hub.Subscribe()
	defer cancel()
	j := e.Sound.Jobs("")[0]
	waitSound(t, e, j.JobID, isStep(soundDone))
	seen := out
	for _, x := range []string{"info", "settings", "sound/config", "sound/jobs", "projects/" + p.ID} {
		seen += get(again, "127.0.0.1", "/api/cut/"+x+"?token=mcp-token-fixture")
	}
	for len(sub) > 0 {
		seen += string(<-sub)
	}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(path)
			seen += string(b)
		}
		return nil
	})
	if strings.Contains(seen, fresh) {
		t.Fatal("口令出现在接口、事件或文件里")
	}
}
