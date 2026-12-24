package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var uiActor = Actor{Kind: "ui"}

// binEngine 建一个草稿：主轨 a a b，画中画 a，声音轨 a；c 没用过。封面是 a。
func binEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	e := testEngine(t)
	p, err := e.CreateProject("素材管理", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	var ms []*Media
	for _, n := range []string{"a", "b", "c"} {
		f := filepath.Join(t.TempDir(), n+".mp4")
		if err := os.WriteFile(f, []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		ms = append(ms, &Media{ID: n, Name: n + ".mp4", Path: f, Kind: "video", DurationUs: 4 * Second, Width: 160, Height: 90, HasAudio: true, Folder: map[string]string{"b": "外景/第一天", "c": "外景"}[n]})
	}
	if _, err := e.AddMedia(p.ID, uiActor, ms); err != nil {
		t.Fatal(err)
	}
	e.SetCover(p.ID, "a")
	mustDo(t, e, p.ID, op("add_clip", map[string]any{"mediaId": "a"}), op("add_clip", map[string]any{"mediaId": "a"}), op("add_clip", map[string]any{"mediaId": "b"}))
	over := mustDo(t, e, p.ID, op("add_track", map[string]any{"kind": "video"}))[0].TrackID
	mustDo(t, e, p.ID, op("add_clip", map[string]any{"mediaId": "a", "trackId": over}), op("add_clip", map[string]any{"mediaId": "a", "asAudio": true}))
	return e, p.ID
}

func mustDo(t *testing.T, e *Engine, pid string, ops ...Op) []*OpResult {
	t.Helper()
	_, r, err := e.Do(pid, uiActor, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func bin(t *testing.T, e *Engine, pid string) (media string, uses map[string]int, p *Project) {
	t.Helper()
	p, err := e.GetProject(pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Media {
		media += m.ID
	}
	uses = map[string]int{}
	for _, tr := range p.Tracks {
		for _, c := range tr.Clips {
			uses[c.MediaID]++
		}
	}
	return
}

// 用户反馈：「导进去的视频删除不了」
func TestDeleteMedia(t *testing.T) {
	e, pid := binEngine(t)
	try := func(args map[string]any) error {
		_, _, err := e.Do(pid, uiActor, "", []Op{op("delete_media", args)})
		return err
	}
	// 没用到的直接删；用到的要说清楚几处，明确同意才连片段一起删
	if err := try(map[string]any{"mediaIds": []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	if err := try(map[string]any{"mediaIds": []string{"a", "b"}}); err == nil || !strings.Contains(err.Error(), "5 处") {
		t.Fatal("要写明用了几处", err)
	}
	if err := try(map[string]any{"mediaIds": []string{"a", "没有"}}); err == nil {
		t.Fatal("有不存在的素材应整组拒绝")
	}
	if got, uses, _ := bin(t, e, pid); got != "ab" || uses["a"] != 4 {
		t.Fatal(got, uses)
	}
	before, _ := e.GetProject(pid)
	if err := try(map[string]any{"mediaIds": []string{"a"}, "removeClips": true}); err != nil {
		t.Fatal(err)
	}
	got, uses, p := bin(t, e, pid)
	if got != "b" || uses["a"] != 0 || uses["b"] != 1 || p.Cover != "b" {
		t.Fatal(got, uses, p.Cover)
	}
	for _, tr := range p.Tracks {
		if tr.Main && tr.Clips[0].StartUs != 0 {
			t.Fatal("主轨没有补位")
		}
	}
	if _, err := os.Stat(before.FindMedia("a").Path); err != nil {
		t.Fatal("电脑上的原文件被动了", err)
	}
	// 片段和素材是同一步
	p, _, err := e.Undo(pid, uiActor)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal([]any{before.Media, before.Tracks, before.Cover, before.Folders})
	b, _ := json.Marshal([]any{p.Media, p.Tracks, p.Cover, p.Folders})
	if !bytes.Equal(a, b) {
		t.Fatalf("撤销后不一样\n%s\n%s", a, b)
	}
	if _, _, err := e.Redo(pid, uiActor); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := bin(t, e, pid); got != "b" {
		t.Fatal("重做", got)
	}
	if err := try(map[string]any{"mediaIds": []string{"b"}, "removeClips": true}); err != nil {
		t.Fatal(err)
	}
	if _, _, p := bin(t, e, pid); p.Cover != "" {
		t.Fatal("没有画面素材了，封面应清空", p.Cover)
	}
}

func TestDeleteMediaLockedAndBusy(t *testing.T) {
	e, pid := binEngine(t)
	p, _ := e.GetProject(pid)
	i := slices.IndexFunc(p.Tracks, func(x *Track) bool { return x.Kind == TrackVideo && !x.Main })
	mustDo(t, e, pid, op("set_track", map[string]any{"trackId": p.Tracks[i].ID, "locked": true}))
	_, _, err := e.Do(pid, uiActor, "", []Op{op("delete_media", map[string]any{"mediaIds": []string{"a"}, "removeClips": true})})
	if err == nil || !strings.Contains(err.Error(), "锁定") {
		t.Fatal("锁定轨道上的片段不能删", err)
	}
	if got, uses, _ := bin(t, e, pid); got != "abc" || uses["a"] != 4 {
		t.Fatal(got, uses)
	}
	e.mu.Lock()
	e.planBusy[pid] = "x"
	e.mu.Unlock()
	var busy *planBusyError
	if _, _, err = e.Do(pid, uiActor, "", []Op{op("delete_media", map[string]any{"mediaIds": []string{"c"}})}); !errors.As(err, &busy) {
		t.Fatal("计划执行时要拒绝", err)
	}
}

func TestDeleteFolderWithMedia(t *testing.T) {
	e, pid := binEngine(t)
	args := map[string]any{"path": "外景", "withMedia": true}
	if _, _, err := e.Do(pid, uiActor, "", []Op{op("delete_folder", args)}); err == nil || !strings.Contains(err.Error(), "1 处") {
		t.Fatal(err)
	}
	args["removeClips"] = true
	mustDo(t, e, pid, op("delete_folder", args))
	if got, uses, p := bin(t, e, pid); got != "a" || uses["b"] != 0 || len(p.Folders) != 0 {
		t.Fatal(got, uses, p.Folders)
	}
	if _, _, err := e.Undo(pid, uiActor); err != nil {
		t.Fatal(err)
	}
	if got, uses, p := bin(t, e, pid); got != "abc" || uses["b"] != 1 || !contains(p.Folders, "外景/第一天") {
		t.Fatal(got, uses, p.Folders)
	}
	// 只删分组：素材留着
	mustDo(t, e, pid, op("delete_folder", map[string]any{"path": "外景"}))
	if got, uses, _ := bin(t, e, pid); got != "abc" || uses["b"] != 1 {
		t.Fatal(got, uses)
	}
}

// 正在分析的素材被删：停掉分析；撤销以后接着分析
func TestDeleteMediaStopsAnalysis(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	e.AutoAnalyze = true
	src := filepath.Join(t.TempDir(), "长.mp4")
	makeClip(t, e, src, "testsrc2=size=1280x720:rate=30:duration=40")
	p, _ := e.CreateProject("分析", "16:9")
	_, ms, _, err := e.ImportPaths(t.Context(), p.ID, uiActor, []string{src})
	if err != nil {
		t.Fatal(err)
	}
	mustDo(t, e, p.ID, op("delete_media", map[string]any{"mediaIds": []string{ms[0].ID}}))
	wait := func(what string, ok func(*MediaAnalysis, bool) bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
			st, err := e.Analysis(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if a := e.analysisOf(p.ID, ms[0].ID); a != nil && ok(a, st.Running) {
				return
			}
		}
		t.Fatal(what, e.analysisOf(p.ID, ms[0].ID))
	}
	wait("分析没有停", func(a *MediaAnalysis, run bool) bool { return !run && a.Status == "paused" })
	if _, _, err := e.Undo(p.ID, uiActor); err != nil {
		t.Fatal(err)
	}
	wait("撤销后没有接着分析", func(a *MediaAnalysis, run bool) bool { return !run && a.Status == "done" })
}

func makeClip(t *testing.T, e *Engine, dst, src string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if out, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-f", "lavfi", "-i", src, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-y", dst).CombinedOutput(); err != nil {
		t.Skipf("cannot synth: %v %s", err, out)
	}
}

func folderEngine(t *testing.T) (*Engine, string, string) {
	t.Helper()
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	p, _ := e.CreateProject("导入", "16:9")
	dir := t.TempDir()
	makeClip(t, e, filepath.Join(dir, "样片.mp4"), "testsrc2=size=160x90:rate=25:duration=1")
	return e, p.ID, dir
}

func put(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(to), 0o755)
	}
	if err == nil {
		err = os.WriteFile(to, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// 用户反馈：「文件夹拖进花花剪辑之后，有时候会显示 0 个项目」。几种会留下空文件夹的情形
func TestImportFolderNeverEmpty(t *testing.T) {
	e, pid, dir := folderEngine(t)
	clip := filepath.Join(dir, "样片.mp4")
	// 每个登记的文件夹里（含子文件夹）都要有素材
	check := func(what string) {
		t.Helper()
		p, _ := e.GetProject(pid)
		for _, f := range p.Folders {
			if !slices.ContainsFunc(p.Media, func(m *Media) bool { return inFolder(m.Folder, f) }) {
				t.Errorf("%s：留下了空文件夹「%s」", what, f)
			}
		}
	}
	imp := func(folder string, paths ...string) ([]*Media, []ImportFailure, error) {
		_, m, f, err := e.ImportPathsTo(t.Context(), pid, uiActor, paths, folder)
		return m, f, err
	}
	// 1. 一起拖进来：一个能用的文件，一个没有素材的文件夹
	put(t, clip, filepath.Join(dir, "只有文档", "说明.txt"))
	if _, fails, err := imp("", clip, filepath.Join(dir, "只有文档")); err != nil || len(fails) != 1 || fails[0].Error == "" {
		t.Error("没有素材的文件夹要说明原因", fails, err)
	}
	check("文件夹里没有素材")
	// 2. 一起拖进来：文件夹里全是坏文件
	_ = os.MkdirAll(filepath.Join(dir, "坏的"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "坏的", "坏.mp4"), []byte("不是视频"), 0o600)
	if _, fails, _ := imp("", clip, filepath.Join(dir, "坏的")); len(fails) != 1 {
		t.Error("坏文件要列出来", fails)
	}
	check("文件夹里全是坏文件")
	// 3. 文件先单独导入过，再把它所在的文件夹拖进来
	put(t, clip, filepath.Join(dir, "外景", "一.mp4"))
	if _, _, err := imp("", filepath.Join(dir, "外景", "一.mp4")); err != nil {
		t.Fatal(err)
	}
	if ms, _, err := imp("", filepath.Join(dir, "外景")); err != nil || len(ms) != 1 {
		t.Fatal(ms, err)
	}
	check("素材已经在草稿里")
	if p, _ := e.GetProject(pid); !contains(p.Folders, "外景") {
		t.Error("拖进来的文件夹没有出现", p.Folders)
	}
	// 4. 站在「外景」里又拖了一次同一个文件夹
	if _, _, err := imp("外景", filepath.Join(dir, "外景")); err != nil {
		t.Fatal(err)
	}
	check("重复拖同一个文件夹")
	// 5. 只有坏文件：报错，不留文件夹
	n := len(must(e.GetProject(pid)).Folders)
	if _, fails, err := imp("", filepath.Join(dir, "坏的")); err == nil || len(fails) != 1 {
		t.Error(fails, err)
	}
	if len(must(e.GetProject(pid)).Folders) != n {
		t.Error("全部失败还是留下了文件夹")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// 能扫描到的格式都要么导得进来，要么说清楚原因；链接到别处的文件夹也能导
func TestImportFormatsAndLinks(t *testing.T) {
	e, pid, dir := folderEngine(t)
	clip := filepath.Join(dir, "样片.mp4")
	real := filepath.Join(dir, "相机")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"mts", "m2ts", "wmv", "flv", "3gp", "mpg"} {
		args := []string{"-v", "error", "-i", clip, "-y", filepath.Join(real, "片段."+ext)}
		if ext == "3gp" {
			args = slices.Insert(args, 4, "-c", "copy")
		}
		if out, err := exec.Command(e.FFmpeg.FFmpegPath, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %s", ext, out)
		}
	}
	if err := os.Symlink(real, filepath.Join(dir, "快捷")); err != nil {
		t.Skip(err)
	}
	_, ms, fails, err := e.ImportPathsTo(t.Context(), pid, uiActor, []string{filepath.Join(dir, "快捷")}, "")
	if err != nil || len(ms) != 6 {
		t.Fatal("相机文件夹没导全", len(ms), fails, err)
	}
	for _, m := range ms {
		if m.Folder != "快捷" || m.Kind != "video" || m.DurationUs <= 0 {
			t.Fatalf("%+v", m)
		}
	}
	for _, n := range []string{"动图.gif", "手机.heic", "扫描.tiff", "空.png"} {
		f := filepath.Join(dir, n)
		b := []byte("x")
		if n == "空.png" {
			b = nil
		}
		_ = os.WriteFile(f, b, 0o600)
		_, _, fails, _ := e.ImportPaths(t.Context(), pid, uiActor, []string{f})
		if len(fails) != 1 || strings.Contains(fails[0].Error, "后缀") || fails[0].Error == "" {
			t.Error(n, fails)
		}
	}
}

// 首次启动：ffprobe 还没放好或路径失效，准备好以后要自己恢复
func TestImportWaitsForFFprobe(t *testing.T) {
	e, pid, dir := folderEngine(t)
	mov := filepath.Join(dir, "样片.mkv")
	makeClip(t, e, mov, "testsrc2=size=160x90:rate=25:duration=1")
	good := e.FFmpeg
	for _, bad := range []string{"", filepath.Join(dir, "还没解压", "ffprobe")} {
		e.FFmpeg = good
		e.FFmpeg.FFprobePath = bad
		if _, ms, fails, err := e.ImportPaths(t.Context(), pid, uiActor, []string{mov}); err != nil || len(ms) != 1 {
			t.Errorf("ffprobe=%q 导入失败：%v %v", bad, fails, err)
		}
	}
}

// 导入不进撤销记录：撤销导入之前的那一步时，刚导入的素材和文件夹不能跟着消失
func TestUndoKeepsLaterImport(t *testing.T) {
	e, pid := binEngine(t)
	f := filepath.Join(t.TempDir(), "d.mp4")
	_ = os.WriteFile(f, []byte("d"), 0o600)
	d := &Media{ID: "d", Name: "d.mp4", Path: f, Kind: "video", DurationUs: Second, Folder: "补拍"}
	if _, err := e.AddMedia(pid, uiActor, []*Media{d}, "补拍"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := e.Undo(pid, uiActor); err != nil {
			t.Fatal(err)
		}
		if got, _, p := bin(t, e, pid); got != "abcd" || !contains(p.Folders, "补拍") {
			t.Fatal("撤销以后刚导入的素材没了", got, p.Folders)
		}
	}
	if _, _, err := e.Redo(pid, uiActor); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := bin(t, e, pid); got != "abcd" {
		t.Fatal("重做以后没了", got)
	}
	// 导入以后再删除，撤销重做都要对得上
	mustDo(t, e, pid, op("delete_media", map[string]any{"mediaIds": []string{"d"}}))
	for i, want := range []string{"abcd", "abc", "abcd"} {
		step := e.Undo
		if i == 1 {
			step = e.Redo
		}
		if _, _, err := step(pid, uiActor); err != nil {
			t.Fatal(err)
		}
		if got, _, _ := bin(t, e, pid); got != want {
			t.Fatal(i, got, want)
		}
	}
}

func postJSON(t *testing.T, e *Engine, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, bytes.NewReader(b))
	r.Header.Set("X-Cut-Token", "k")
	w := httptest.NewRecorder()
	NewServer(e, "k", "").Handler().ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// 界面要的：逐个文件的原因、进度事件、按原来的文件夹重试
func TestImportProgressAndRetry(t *testing.T) {
	e, pid, dir := folderEngine(t)
	bad := filepath.Join(dir, "剧组", "第一天", "没拷完.mp4")
	put(t, filepath.Join(dir, "样片.mp4"), filepath.Join(dir, "剧组", "好.mp4"))
	_ = os.MkdirAll(filepath.Dir(bad), 0o755)
	_ = os.WriteFile(bad, nil, 0o600)
	ch, stop := e.Hub.Subscribe()
	defer stop()
	url := "/api/cut/projects/" + pid + "/media"
	code, out := postJSON(t, e, url, map[string]any{"paths": []string{filepath.Join(dir, "剧组")}, "batch": "b1"})
	if code != 200 || len(out["failed"].([]any)) != 1 {
		t.Fatal(code, out)
	}
	f := out["failed"].([]any)[0].(map[string]any)
	if f["folder"] != "剧组/第一天" || !strings.Contains(fmt.Sprint(f["error"]), "空的") {
		t.Fatal(f)
	}
	last := ""
	for len(ch) > 0 {
		var ev struct {
			Type string
			Data struct {
				Batch       string
				Done, Total int
			}
		}
		if raw := <-ch; json.Unmarshal(raw, &ev) == nil && ev.Type == "import.progress" {
			last = fmt.Sprintf("%s %d/%d", ev.Data.Batch, ev.Data.Done, ev.Data.Total)
		}
	}
	if last != "b1 2/2" {
		t.Fatal("进度", last)
	}
	put(t, filepath.Join(dir, "样片.mp4"), bad)
	code, out = postJSON(t, e, url, map[string]any{"items": []map[string]any{{"path": bad, "folder": "剧组/第一天"}}})
	p := must(e.GetProject(pid))
	if code != 200 || len(p.Media) != 2 || p.Media[1].Folder != "剧组/第一天" {
		t.Fatal(code, out, p.Folders)
	}
	// 重试把内容换过的文件不算「已经在草稿里」；原样再导一次才算
	_, out = postJSON(t, e, url, map[string]any{"paths": []string{bad}})
	if out["existing"] != 1.0 {
		t.Fatal(out["existing"])
	}
}

func TestImportReasons(t *testing.T) {
	e, pid, dir := folderEngine(t)
	reason := func(path string) string {
		_, _, fails, err := e.ImportPaths(context.Background(), pid, uiActor, []string{path})
		if err == nil || len(fails) != 1 {
			t.Fatal(path, fails, err)
		}
		return fails[0].Error
	}
	if s := reason(filepath.Join(dir, "没有.mp4")); !strings.Contains(s, "找不到") {
		t.Error(s)
	}
	if s := reason(`\\nas\素材\没有.mp4`); !strings.Contains(s, "网络") {
		t.Error(s)
	}
	broken := filepath.Join(dir, "坏.mp4")
	_ = os.WriteFile(broken, []byte("不是视频"), 0o600)
	if s := reason(broken); !strings.Contains(s, "还在写入") {
		t.Error("刚写过的文件要提示可能没拷完", s)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(broken, old, old)
	if s := reason(broken); !strings.Contains(s, "损坏") {
		t.Error(s)
	}
}

// 用户反馈：「导入一次素材后，素材无法再次导入」。同一个文件再导：没变就说已有；内容换了要刷新；删掉以后能回来
func TestImportSameFileAgain(t *testing.T) {
	e, pid, dir := folderEngine(t)
	f := filepath.Join(dir, "样片.mp4")
	imp := func() (ImportResult, *Media) {
		t.Helper()
		r, err := e.Import(t.Context(), pid, uiActor, ImportRequest{Paths: []string{f}})
		if err != nil || len(r.Imported) != 1 {
			t.Fatal(r.Failed, err)
		}
		return r, must(e.GetProject(pid)).FindMedia(r.Imported[0].ID)
	}
	_, a := imp()
	thumb := must(e.Thumbnail(t.Context(), pid, a.ID, 0, 90))
	mustDo(t, e, pid, op("note_media", map[string]any{"mediaId": a.ID, "text": "旧画面"}))
	e.updateAnalysis(pid, a.ID, func(x *MediaAnalysis) { x.Status, x.Shots = "done", []Shot{{OutUs: Second}}; x.mark("shots") })
	if r, b := imp(); r.Existing != 1 || len(r.Updated) != 0 || b.ID != a.ID || !e.analysisOf(pid, a.ID).has("shots") {
		t.Fatal("没变的文件被当成新的", r.Existing, r.Updated)
	}
	makeClip(t, e, f, "color=red:size=320x240:rate=25:duration=3")
	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(f, later, later)
	r, b := imp()
	if len(r.Updated) != 1 || b.ID != a.ID || b.DurationUs != 3*Second || b.Width != 320 || b.Scene != nil || e.analysisOf(pid, a.ID).has("shots") {
		t.Fatalf("换过内容没有刷新 %v %+v", r.Updated, b)
	}
	if must(e.Thumbnail(t.Context(), pid, a.ID, 0, 90)) == thumb {
		t.Fatal("缩略图还是旧的")
	}
	// 撤销恢复的是旧草稿，但磁盘上已经是新文件
	if _, _, err := e.Undo(pid, uiActor); err != nil {
		t.Fatal(err)
	}
	if m := must(e.GetProject(pid)).FindMedia(a.ID); m.DurationUs != 3*Second || m.Edition != b.Edition {
		t.Fatalf("撤销后又变回旧时长 %+v", m)
	}
	mustDo(t, e, pid, op("delete_media", map[string]any{"mediaIds": []string{a.ID}}))
	if r, c := imp(); r.Existing != 0 || c == nil || len(r.Project.Media) != 1 {
		t.Fatal("删除后导不回来", r.Existing)
	}
}

// 识别素材的过程中计划开始了（或停在暂停）：马上说明，不能一直不返回；读入的文件留着等重试
func TestImportNeverWaitsForPlan(t *testing.T) {
	e, pid, dir := folderEngine(t)
	ch, stop := e.Hub.Subscribe()
	defer stop()
	go func() {
		for raw := range ch {
			if strings.Contains(string(raw), "import.progress") {
				e.mu.Lock()
				e.planBusy[pid], e.planRun[pid] = "x", make(chan struct{})
				e.mu.Unlock()
				return
			}
		}
	}()
	staged := filepath.Join(e.uploadRoot(), "0123456789abcdef", "样片.mp4")
	put(t, filepath.Join(dir, "样片.mp4"), staged)
	done := make(chan map[string]any, 1)
	go func() {
		_, out := postJSON(t, e, "/api/cut/projects/"+pid+"/media", map[string]any{"paths": []string{staged}, "batch": "b"})
		done <- out
	}()
	select {
	case out := <-done:
		if out["busy"] != true || !onDiskFile(staged) {
			t.Fatal(out, onDiskFile(staged))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("计划没结束，导入一直不返回")
	}
	e.mu.Lock()
	delete(e.planBusy, pid)
	delete(e.planRun, pid)
	e.mu.Unlock()
	if code, out := postJSON(t, e, "/api/cut/projects/"+pid+"/media", map[string]any{"paths": []string{staged}}); code != 200 {
		t.Fatal("计划结束后导不进来", out)
	}
}

func TestImportFileTimeout(t *testing.T) {
	hang := make(chan struct{})
	defer close(hang)
	if _, err := limited(t.Context(), 50*time.Millisecond, func(context.Context) (int, error) { <-hang; return 1, nil }); !errors.Is(err, errTooSlow) {
		t.Fatal(err)
	}
}
