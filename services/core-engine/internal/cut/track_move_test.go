package cut

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func moveProject() *Project {
	p := NewProject("x", "16:9")
	p.Tracks = []*Track{{ID: "txt", Kind: TrackText}, {ID: "fx", Kind: TrackEffect}, {ID: "v2", Kind: TrackVideo}, {ID: "v1", Kind: TrackVideo},
		{ID: "main", Kind: TrackVideo, Main: true}, {ID: "a1", Kind: TrackAudio}, {ID: "a2", Kind: TrackAudio}}
	for i, t := range p.Tracks {
		t.Name = t.ID
		t.Clips = []*Clip{{ID: "c" + t.ID, Kind: "solid", StartUs: int64(i) * Second, DurationUs: Second, Speed: 1}}
	}
	return p
}

func trackIDs(p *Project) string {
	var ids []string
	for _, t := range p.Tracks {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, " ")
}

func TestMoveTrack(t *testing.T) {
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"上移":          {map[string]any{"trackId": "v1", "direction": "up"}, "txt fx v1 v2 main a1 a2"},
		"下移":          {map[string]any{"trackId": "txt", "direction": "down"}, "fx txt v2 v1 main a1 a2"},
		"拖到最上面":       {map[string]any{"trackId": "v1", "aboveTrackId": "txt"}, "v1 txt fx v2 main a1 a2"},
		"拖到画面类最下面":    {map[string]any{"trackId": "txt", "belowTrackId": "v1"}, "fx v2 v1 txt main a1 a2"},
		"放在主轨上面":      {map[string]any{"trackId": "txt", "aboveTrackId": "main"}, "fx v2 v1 txt main a1 a2"},
		"声音轨换位":       {map[string]any{"trackId": "a2", "direction": "up"}, "txt fx v2 v1 main a2 a1"},
		"声音轨放到下面":     {map[string]any{"trackId": "a1", "belowTrackId": "a2"}, "txt fx v2 v1 main a2 a1"},
		"原位不动":        {map[string]any{"trackId": "v2", "aboveTrackId": "v1"}, "txt fx v2 v1 main a1 a2"},
		"错：最上面再上移":    {map[string]any{"trackId": "txt", "direction": "up"}, ""},
		"错：主轨上面那条再下移": {map[string]any{"trackId": "v1", "direction": "down"}, ""},
		"错：声音轨第一条再上移": {map[string]any{"trackId": "a1", "direction": "up"}, ""},
		"错：主轨":        {map[string]any{"trackId": "main", "direction": "up"}, ""},
		"错：放到主轨下面":    {map[string]any{"trackId": "v1", "belowTrackId": "main"}, ""},
		"错：声音轨放进画面轨":  {map[string]any{"trackId": "a1", "aboveTrackId": "v1"}, ""},
		"错：声音轨放到主轨下面": {map[string]any{"trackId": "a2", "belowTrackId": "main"}, ""},
		"错：画面轨放进声音轨":  {map[string]any{"trackId": "v1", "belowTrackId": "a1"}, ""},
		"错：以自己为准":     {map[string]any{"trackId": "v1", "aboveTrackId": "v1"}, ""},
		"错：没说去哪儿":     {map[string]any{"trackId": "v1"}, ""},
		"错：给了两个去处":    {map[string]any{"trackId": "v1", "direction": "up", "aboveTrackId": "txt"}, ""},
		"错：方向不对":      {map[string]any{"trackId": "v1", "direction": "left"}, ""},
		"错：没有这条轨道":    {map[string]any{"trackId": "no", "direction": "up"}, ""},
		"错：没有目标轨道":    {map[string]any{"trackId": "v1", "aboveTrackId": "no"}, ""},
	} {
		p := moveProject()
		before := map[string]string{}
		for _, tr := range p.Tracks {
			b, _ := json.Marshal(tr)
			before[tr.ID] = string(b)
		}
		old := trackIDs(p)
		_, err := Apply(p, op("move_track", c.args))
		if c.want == "" {
			if err == nil || trackIDs(p) != old {
				t.Errorf("%s：应该拒绝并保持原样，得到 %v %s", name, err, trackIDs(p))
			}
			continue
		}
		if err != nil || trackIDs(p) != c.want {
			t.Errorf("%s：%s，应是 %s（%v）", name, trackIDs(p), c.want, err)
		}
		for _, tr := range p.Tracks {
			if b, _ := json.Marshal(tr); string(b) != before[tr.ID] {
				t.Errorf("%s：动了轨道 %s 的内容", name, tr.ID)
			}
		}
	}
	// 锁定的自己不能移，但别的轨道可以越过它
	p := moveProject()
	p.FindTrack("v2").Locked = true
	if _, err := Apply(p, op("move_track", map[string]any{"trackId": "v2", "direction": "up"})); err == nil {
		t.Error("锁定的轨道不该能移")
	}
	if _, err := Apply(p, op("move_track", map[string]any{"trackId": "v1", "direction": "up"})); err != nil || trackIDs(p) != "txt fx v1 v2 main a1 a2" {
		t.Error(err, trackIDs(p))
	}
}

// 换位、移动加删空轨都是一步撤销。
func TestMoveTrackUndo(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 6)
	ui := Actor{Kind: "ui"}
	do := func(ops ...Op) *OpResult {
		t.Helper()
		_, r, err := e.Do(p.ID, ui, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return r[len(r)-1]
	}
	order := func() string { q, _ := e.GetProject(p.ID); return trackIDs(q) }
	pip := do(op("add_track", map[string]any{"kind": "video"})).TrackID
	start := order()
	do(op("move_track", map[string]any{"trackId": pip, "direction": "up"}))
	if order() == start {
		t.Fatal("没有换位")
	}
	if _, _, err := e.Undo(p.ID, ui); err != nil || order() != start {
		t.Fatal(err, order(), start)
	}

	clip := do(op("add_clip", map[string]any{"mediaId": "ma", "trackId": pip, "startUs": 0})).ClipIDs[0]
	made := do(op("add_track", map[string]any{"kind": "video"})).TrackID // 用户新建、从没用过的空轨
	start = order()
	main := p.MainTrack().ID
	do(op("move_clip", map[string]any{"clipId": clip, "startUs": 0, "trackId": main, "removeEmptyTrack": true}))
	if o := order(); strings.Contains(o, pip) || !strings.Contains(o, made) {
		t.Fatalf("拖空的轨道应删掉，新建的空轨应留下：%s", o)
	}
	if _, _, err := e.Undo(p.ID, ui); err != nil || order() != start {
		t.Fatal(err, order(), start)
	}
	if q, _ := e.GetProject(p.ID); len(q.FindTrack(pip).Clips) != 1 {
		t.Fatal("撤销一次应同时恢复轨道和片段")
	}
	// 不带 removeEmptyTrack（MCP、Agent 的默认）时轨道留着
	do(op("move_clip", map[string]any{"clipId": clip, "startUs": 0, "trackId": main}))
	if !strings.Contains(order(), pip) {
		t.Fatal("默认不该删轨道")
	}
	// 主轨拖空不删
	do(op("move_clip", map[string]any{"clipId": clip, "startUs": 0, "trackId": pip, "removeEmptyTrack": true}))
	if !strings.Contains(order(), main) {
		t.Fatal("主轨不能删")
	}
}

// 剪映草稿的层级和时间线一致：文字在画中画下面时，草稿里也在下面。
func TestJianyingTrackOrder(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "a.wav")
	synth(t, e, src, "-f", "lavfi", "-i", "sine=f=330:d=3")
	p, _ := e.CreateProject("层级", "16:9")
	_, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{src})
	if err != nil {
		t.Fatal(err)
	}
	do := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatal(typ, err)
		}
		return r[0]
	}
	do("add_solid", map[string]any{"color": "#ff0000", "durationUs": 3 * Second, "trackId": p.MainTrack().ID})
	pip := do("add_track", map[string]any{"kind": "video", "name": "画中画"}).TrackID
	do("add_solid", map[string]any{"color": "#00ff00", "durationUs": 3 * Second, "trackId": pip})
	do("add_text", map[string]any{"text": "字", "startUs": 0, "durationUs": Second})
	do("add_text", map[string]any{"text": "😀", "sticker": true, "startUs": 0, "durationUs": Second})
	do("add_clip", map[string]any{"mediaId": added[0].ID})
	draft := func(opt ExportOptions) (string, []string, map[string]any, map[string]any) {
		t.Helper()
		opt.Dir, opt.Format = t.TempDir(), "jianying"
		job, err := e.Export.Enqueue(p.ID, "ui", opt)
		if err != nil {
			t.Fatal(err)
		}
		j := waitExport(t, e, job.ID)
		if j.Status != "done" {
			t.Fatal(j.Error)
		}
		var doc, meta map[string]any
		loadJSON(t, filepath.Join(j.Output, "draft_content.json"), &doc)
		loadJSON(t, filepath.Join(j.Output, "draft_meta_info.json"), &meta)
		var names []string
		for i, x := range doc["tracks"].([]any) {
			tr := x.(map[string]any)
			names = append(names, tr["name"].(string))
			for _, s := range tr["segments"].([]any) {
				if s.(map[string]any)["render_index"].(float64) != float64(i) {
					t.Fatalf("第 %d 条轨道的 render_index 不对", i)
				}
			}
		}
		return j.Output, names, doc, meta
	}
	check := func() {
		t.Helper()
		q, _ := e.GetProject(p.ID)
		var want []string
		for _, sound := range []bool{false, true} {
			for i := len(q.Tracks) - 1; i >= 0; i-- {
				if tr := q.Tracks[i]; (tr.Kind == TrackAudio) == sound && len(tr.Clips) > 0 {
					want = append(want, tr.Name)
				}
			}
		}
		if _, got, _, _ := draft(ExportOptions{}); !slices.Equal(got, want) || got[0] != "主轨" {
			t.Fatalf("草稿自下而上 %v，时间线 %v", got, want)
		}
	}
	check()
	q, _ := e.GetProject(p.ID)
	do("move_track", map[string]any{"trackId": pip, "aboveTrackId": q.Tracks[0].ID})
	check()

	// 复制素材并填了另一台电脑的草稿目录：所有素材路径和元信息都按那个目录写
	if _, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Format: "jianying", CopyMedia: true, DraftRoot: "JianyingPro Drafts"}); err == nil {
		t.Fatal("不是完整路径应拒绝")
	}
	out, _, doc, meta := draft(ExportOptions{CopyMedia: true, DraftRoot: `D:\JianyingPro Drafts\`})
	fold := "D:/JianyingPro Drafts/" + filepath.Base(out)
	if meta["draft_fold_path"] != fold || meta["draft_root_path"] != "D:/JianyingPro Drafts" || doc["platform"].(map[string]any)["os"] != "windows" {
		t.Fatal(meta["draft_fold_path"], meta["draft_root_path"], doc["platform"])
	}
	paths := []string{}
	for _, kind := range []string{"videos", "audios"} {
		for _, m := range doc["materials"].(map[string]any)[kind].([]any) {
			paths = append(paths, m.(map[string]any)["path"].(string))
		}
	}
	for _, m := range meta["draft_materials"].([]any)[0].(map[string]any)["value"].([]any) {
		paths = append(paths, m.(map[string]any)["file_Path"].(string))
	}
	if len(paths) != 6 {
		t.Fatal(paths)
	}
	for _, s := range paths {
		rel, ok := strings.CutPrefix(s, fold+"/")
		if !ok || !fileExists(filepath.Join(out, filepath.FromSlash(rel))) {
			t.Fatalf("路径不对，或文件不在草稿里：%s", s)
		}
	}
	// 引用原文件时这一项不起作用
	if out, _, _, meta := draft(ExportOptions{DraftRoot: `D:\x`}); meta["draft_fold_path"] != filepath.ToSlash(out) {
		t.Fatal(meta["draft_fold_path"])
	}
}

func fileExists(p string) bool { m, _ := filepath.Glob(p); return len(m) == 1 }

func TestCleanDraftRoot(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "  ": "", `D:\JianyingPro Drafts`: "D:/JianyingPro Drafts", `"d:\剪映\草稿\"`: "D:/剪映/草稿", `D:\`: "D:/", "D:": "D:/",
		"D:/a//b/": "D:/a/b", `C:\Users/me\x`: "C:/Users/me/x", `\\nas\剪映\草稿`: "//nas/剪映/草稿", "/Users/me/Movies/": "/Users/me/Movies",
		"JianyingPro Drafts": "错", `a\b`: "错", "D:abc": "错", `D:\a\..\b`: "错", `D:\a?b`: "错", `\\nas`: "错", "./x": "错",
	} {
		got, err := cleanDraftRoot(in)
		if (err != nil) != (want == "错") || err == nil && got != want {
			t.Errorf("%q → %q %v，应是 %q", in, got, err, want)
		}
	}
}
