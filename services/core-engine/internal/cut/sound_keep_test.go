package cut

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func deleteOver(t *testing.T, e *Engine, id string) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	NewServer(e, "", "").Handler().ServeHTTP(w, httptest.NewRequest("DELETE", "/api/cut/projects/"+id, nil))
	var v map[string]any
	if _ = json.Unmarshal(w.Body.Bytes(), &v); w.Code != 200 || v["ok"] != true {
		t.Fatal(w.Code, w.Body)
	}
	return v
}

// 生成途中删掉草稿：说清楚还要扣多少，做完存进本机库，实扣照记；重启后接着做也一样；能试听、能放到别的草稿。
func TestSoundKeepAfterDelete(t *testing.T) {
	for _, restart := range []bool{false, true} {
		f := newFakeSound(t)
		f.hold, f.empty = true, []string{"voice"}
		dir := t.TempDir()
		e := soundEngine(t, dir)
		p, clip := soundProject(t, e)
		other, _ := e.CreateProject("另一个", "16:9")
		f.login(e, "u1")
		j := order(t, e, p, "design", clip, "r1", "low", "fx", "music", "voice")
		waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Estimated })
		want := "有声音正在生成，仍会扣 0.01 积分，完成后存进本机库的「生成的声音」" // 假服务的报价是 9000 微积分
		if l := e.Sound.Left(p.ID, true); l.Text != want || l.Micros != 9000 {
			t.Fatal(l)
		}
		if v := deleteOver(t, e, p.ID); v["note"] != want {
			t.Fatal(v)
		}
		if restart {
			e.Sound.stop()
			e = soundEngine(t, dir)
		}
		f.set(func() { f.hold = false })
		j = waitSound(t, e, j.JobID, isStep(soundDone))
		if j.ChargedMicros != 8000 || j.SavedTo != keptFolder || !strings.Contains(j.Note, "本机库") || !slices.Equal(j.Empty, []string{"voice"}) || len(j.Tracks) != 3 || f.made() != 1 {
			t.Fatalf("%s", mustJSON(j))
		}
		pg := e.Music.Search("", "local", 1, 40)
		if pg.Total != 3 {
			t.Fatal("本机库里要有三条", pg.Total)
		}
		for _, tr := range j.Tracks {
			i := slices.IndexFunc(pg.Items, func(m MusicItem) bool { return m.ID == tr.LibraryID })
			if i < 0 || !strings.HasPrefix(pg.Items[i].Category, keptFolder+"/"+soundTitles[tr.Kind]) || !strings.HasPrefix(pg.Items[i].Name, "机密剧本 ") || pg.Items[i].DurationSec != 5 {
				t.Fatalf("%+v", pg.Items)
			}
			w := httptest.NewRecorder()
			if err := e.Music.ServeStream(w, httptest.NewRequest("GET", "/", nil), tr.LibraryID); err != nil || w.Body.Len() < 5*soundRate*4 {
				t.Fatal("试听", err, w.Body.Len())
			}
		}
		if m, err := e.Music.Import(t.Context(), other.ID, Actor{Kind: "ui"}, j.Tracks[0].LibraryID); err != nil || m.DurationUs != 5*Second {
			t.Fatal("放到别的草稿", err)
		}
		if _, err := os.Stat(e.ProjectDir(p.ID)); !os.IsNotExist(err) {
			t.Fatal("原处留下了目录")
		}
		if _, err := e.Sound.Place(j.JobID, "original", 0); err == nil {
			t.Fatal("草稿没了还能放")
		}
		// 自动配音效不把整条音轨当单个音效；绑定、解绑都不影响
		if pg := e.Music.Search("脚步", "音效", 1, 40); len(pg.Items) != 0 {
			t.Fatal(pg.Items)
		}
		lib := t.TempDir()
		_ = os.WriteFile(filepath.Join(lib, "a.wav"), f.wav("fx", 1), 0o600)
		if _, err := e.Music.bindPersonal(lib, true); err != nil {
			t.Fatal(err)
		}
		if n := e.Music.Search("", "local", 1, 40).Total; n != 4 {
			t.Fatal("绑定以后", n)
		}
	}
}

func TestSoundDeleteOtherMoments(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	f.login(e, "u1")
	// 还没下单就删：不下单、不扣
	p, clip := soundProject(t, e)
	e.Sound.local <- struct{}{} // 占住渲染位置，让它停在准备
	e.Sound.local <- struct{}{}
	j := order(t, e, p, "design", clip, "r1", "keep", "fx")
	if l := e.Sound.Left(p.ID, true); l.Micros != 9000 {
		t.Fatal("删除前要往多里说", l)
	}
	if v := deleteOver(t, e, p.ID); v["note"] != nil {
		t.Fatal(v)
	}
	<-e.Sound.local
	<-e.Sound.local
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && j.Step != soundFailed; time.Sleep(20 * time.Millisecond) {
		j, _ = e.Sound.Job(j.JobID)
	}
	if j.Step != soundFailed || j.Error.Message != errSoundCanceled.Message || f.made() != 0 {
		t.Fatalf("%s %d", mustJSON(j), f.made())
	}
	// 做好了在等用户选放哪，这时删：存进本机库。没拆成的照样只有完整音轨
	f.set(func() { f.hold, f.outcome = true, "partial" })
	p, clip = soundProject(t, e)
	j = order(t, e, p, "design", clip, "r2", "keep", "fx", "music")
	waitSound(t, e, j.JobID, func(j *LocalJob) bool { return j.Estimated })
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("delete_clips", map[string]any{"clipIds": []string{clip}})}); err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.hold = false })
	waitSound(t, e, j.JobID, isStep(soundNeeds))
	if v := deleteOver(t, e, p.ID); !strings.Contains(fmt.Sprint(v["note"]), "还没放进时间线") {
		t.Fatal(v)
	}
	j = waitSound(t, e, j.JobID, isStep(soundPartial))
	if j.SavedTo == "" || len(j.Tracks) != 1 || j.Tracks[0].LibraryID == "" || !strings.Contains(j.Note, partialNote) {
		t.Fatalf("%s", mustJSON(j))
	}
	for v, want := range map[int64]string{0: "0", 9000: "0.01", 24_470_000: "24.47", 24_470_001: "24.48", 5_000_000: "5", 10_000_000: "10"} {
		if got := points(v); got != want {
			t.Error(v, got)
		}
	}
}

func regenerate(t *testing.T, e *Engine, p *Project, start int64, design, request, original string, kinds ...string) *LocalJob {
	t.Helper()
	q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "range", StartUs: start, EndUs: start + 5*Second, Kinds: kinds})
	if err != nil {
		t.Fatal(err)
	}
	j, err := e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: request, Original: original, ReplaceDesignID: design})
	if err != nil {
		t.Fatal(err)
	}
	return waitSound(t, e, j.JobID, isStep(soundDone))
}

// 挪过声音再生成一版：还是同一个设计，落在现在的位置，几条各按自己的偏移，用户调过的都在，一步撤销。
func TestSoundRegenerateAfterMove(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	ui := Actor{Kind: "ui"}
	j := order(t, e, p, "design", clip, "r1", "low", "fx", "foley", "music")
	waitSound(t, e, j.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	at := func(p *Project, kind string) (*Track, *Clip) {
		for _, x := range p.soundPieces(j.DesignID) {
			if x.c.SoundDesign.Kind == kind {
				return x.t, x.c
			}
		}
		return nil, nil
	}
	var ops []Op
	for _, x := range p.soundPieces(j.DesignID) { // 整组挪到 10 秒，拟音单独早一点
		to := 10 * Second
		if x.c.SoundDesign.Kind == "foley" {
			to = 9_400_000
		}
		ops = append(ops, mustOp("move_clip", map[string]any{"clipId": x.c.ID, "startUs": to}))
	}
	_, fx := at(p, "fx")
	mt, music := at(p, "music")
	ops = append(ops, mustOp("trim_clip", map[string]any{"clipId": fx.ID, "side": "left", "toUs": 11 * Second}), mustOp("set_clip", map[string]any{"clipId": music.ID, "patch": map[string]any{"volume": music.Volume / 2}}),
		mustOp("set_track", map[string]any{"trackId": mt.ID, "muted": false}))
	p, _, err := e.Do(p.ID, ui, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	before := string(mustJSON([]any{p.Tracks, p.SoundDesigns}))
	k := regenerate(t, e, p, 2*Second, j.DesignID, "r2", "low", "fx", "foley", "music")
	q := project(t, e, p.ID)
	if k.DesignID != j.DesignID || k.Version != 2 || len(q.SoundDesigns) != 1 || q.SoundDesigns[0].Current != 2 || len(q.soundPieces(j.DesignID)) != 4 {
		t.Fatalf("%s %v", mustJSON(k), soundLayout(q))
	}
	for kind, want := range map[string]int64{soundFull: 10 * Second, "music": 10 * Second, "foley": 9_400_000, "fx": 11 * Second} {
		if _, c := at(q, kind); c == nil || c.StartUs != want || c.SoundDesign.Version != 2 {
			t.Errorf("%s 不在自己的位置 %+v", kind, c)
		}
	}
	nt, nm := at(q, "music")
	_, nf := at(q, "fx")
	if nt.ID != mt.ID || nt.Muted || nf.InUs != Second || nf.DurationUs != 4*Second || nm.Volume > oldTake(q.SoundDesigns[0], nm.SoundDesign, nm.MediaID).Volume*0.51 {
		t.Error("用户的裁剪、音量、静音没有保留")
	}
	u, _, err := e.Undo(p.ID, ui)
	if err != nil || string(mustJSON([]any{u.Tracks, u.SoundDesigns})) != before {
		t.Fatal("一步撤销没有还原", err)
	}
	// 组成变了（只剩音乐）：各自的位置还在，拿掉的和静音要说明
	k = regenerate(t, e, u, 2*Second, j.DesignID, "r3", "keep", "music")
	q = project(t, e, p.ID)
	if _, c := at(q, "music"); len(q.soundPieces(j.DesignID)) != 1 || c.StartUs != 10*Second || !strings.Contains(k.Note, "「完整音轨」、「特殊音效」、「拟音」") || !strings.Contains(k.Note, "按默认重新放") {
		t.Fatal(k.Note, soundLayout(q))
	}
	// 锁定：钱已经付了，不能算失败，也不动时间线
	lt, _ := at(q, "music")
	q, _, _ = e.Do(p.ID, ui, "", []Op{mustOp("set_track", map[string]any{"trackId": lt.ID, "locked": true})})
	qt, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: q.Rev, Action: "design", Scope: "range", StartUs: 2 * Second, EndUs: 7 * Second, Kinds: []string{"music"}})
	if err != nil {
		t.Fatal(err)
	}
	w, err := e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: q.Rev, QuoteID: qt.QuoteID, RequestID: "r4", ReplaceDesignID: j.DesignID})
	if err != nil {
		t.Fatal(err)
	}
	if w = waitSound(t, e, w.JobID, isStep(soundNeeds)); !strings.Contains(w.Error.Message, "锁定") {
		t.Fatal(w.Error)
	}
	q, _, _ = e.Do(p.ID, ui, "", []Op{mustOp("set_track", map[string]any{"trackId": lt.ID, "locked": false})})
	if _, err := e.Sound.Place(w.JobID, "original", 0); err != nil {
		t.Fatal(err)
	}
	waitSound(t, e, w.JobID, isStep(soundDone))
	q = project(t, e, p.ID)
	if _, c := at(q, "music"); len(q.soundPieces(j.DesignID)) != 1 || c.StartUs != 10*Second || c.SoundDesign.Version != w.Version {
		t.Fatal("解锁后没有换在原处")
	}
	// 时间线上已经没有这个设计：当新的写，落在选区
	_, c := at(q, "music")
	q, _, _ = e.Do(p.ID, ui, "", []Op{mustOp("delete_clips", map[string]any{"clipIds": []string{c.ID}})})
	regenerate(t, e, q, 2*Second, j.DesignID, "r5", "keep", "fx")
	q = project(t, e, p.ID)
	n := 0
	q.eachClip(func(_ *Track, c *Clip) {
		if c.SoundDesign != nil {
			n++
			if c.StartUs != 2*Second {
				t.Error("删掉以后没有写在选区", c.StartUs)
			}
		}
	})
	if n != 1 {
		t.Fatal(n)
	}
}

// 用户删掉的分轨再生成时不会冒出来，但要说明；新一版长短不同时，裁剪以外的部分跟着变。
func TestSoundSwitchNotes(t *testing.T) {
	d := &SoundDesign{ID: "d", Action: "design", DurationUs: 5 * Second, Current: 1, Versions: []*SoundVersion{newSoundVersion(1, []string{"fx", "music"}, false,
		[]SoundTake{{soundFull, "a0", 5 * Second, 1}, {"fx", "a1", 5 * Second, 1}, {"music", "a2", 5 * Second, 1}})}}
	build := func() (*Project, *SoundDesign) {
		p := NewProject("x", "16:9")
		var clips []*Clip
		own := restore(mustJSON(&Project{SoundDesigns: []*SoundDesign{d}})).SoundDesigns[0]
		for _, take := range d.Versions[0].Tracks {
			if take.Kind != "fx" {
				clips = append(clips, newSoundClip(own, own.Versions[0], take, 0))
			}
		}
		placeSound(p, own, own.Versions[0], clips)
		p.SoundDesigns = []*SoundDesign{own}
		return p, own
	}
	for _, long := range []int64{3 * Second, 7 * Second} {
		p, own := build()
		v := newSoundVersion(2, []string{"fx", "music"}, false, []SoundTake{{soundFull, "b0", long, 1}, {"fx", "b1", long, 1}, {"music", "b2", long, 1}})
		_, note, err := writeSound(p, &SoundDesign{ID: "d", Action: "design", DurationUs: long}, v, Second, "keep", true)
		if err != nil || !strings.Contains(note, "「特殊音效」之前从时间线上删掉了") {
			t.Fatal(note, err)
		}
		for _, x := range p.soundPieces("d") {
			if x.c.DurationUs != long || x.c.StartUs != 0 || x.c.SoundDesign.Version != 2 {
				t.Fatalf("%d %+v", long, x.c)
			}
		}
		if len(p.soundPieces("d")) != 2 || own.DurationUs != long {
			t.Fatal("多了或少了")
		}
	}
}
