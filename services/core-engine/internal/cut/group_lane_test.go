package cut

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// 界面拖动时画的落点和引擎做出来的一样。用例由 apps/huahua-cut-ui/scripts/group-move.test.mjs --write 生成；
// GROUP_LANES 可以换成另外生成的一大批。
func TestGroupLanesMatchUI(t *testing.T) {
	file := "testdata/group_lanes.json"
	if f := os.Getenv("GROUP_LANES"); f != "" {
		file = f
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Project *Project
		IDs     []string
		Anchor  string
		Delta   int64
		To      struct{ TrackID, Above, Below string }
		Want    struct {
			Why    bool
			Tracks []json.RawMessage
		}
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	refused := 0
	for i, c := range cases {
		had := map[string]bool{}
		for _, tr := range c.Project.Tracks {
			had[tr.ID] = true
		}
		args := map[string]any{"clipIds": c.IDs, "deltaUs": c.Delta, "anchorClipId": c.Anchor, "removeEmptyTrack": true}
		if c.To.TrackID != "" {
			args["trackId"] = c.To.TrackID
		} else {
			args["newTrack"], args["aboveTrackId"], args["belowTrackId"] = true, c.To.Above, c.To.Below
		}
		_, err := Apply(c.Project, op("move_clips", args))
		if (err != nil) != c.Want.Why {
			t.Fatalf("第 %d 个：%v", i, err)
		}
		if err != nil {
			refused++
			continue
		}
		var got []string
		for _, tr := range c.Project.Tracks {
			id, clips := tr.ID, []any{}
			if !had[id] {
				id = "new"
			}
			for _, x := range tr.Clips {
				clips = append(clips, []any{x.ID, x.StartUs})
			}
			b, _ := json.Marshal([]any{id, clips})
			got = append(got, string(b))
		}
		if !slices.EqualFunc(got, c.Want.Tracks, func(a string, b json.RawMessage) bool { return a == string(b) }) {
			t.Fatalf("第 %d 个\n引擎 %v\n界面 %s", i, got, c.Want.Tracks)
		}
	}
	t.Logf("%d 个，其中 %d 个不能放", len(cases), refused)
}

// 换轨道只动位置：一步撤销，片段内容不变；锁定的进不去；不写换轨参数时和以前一样。
func TestGroupLaneUndoLockTransition(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("换轨", "16:9")
	do := func(kind string, args map[string]any) (*OpResult, error) {
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op(kind, args)})
		if err != nil {
			return nil, err
		}
		return r[0], nil
	}
	must := func(kind string, args map[string]any) *OpResult {
		t.Helper()
		r, err := do(kind, args)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	var ids []string
	for range 4 {
		ids = append(ids, must("add_solid", map[string]any{"color": "#222222", "durationUs": Second, "trackId": p.MainTrack().ID}).ClipIDs[0])
	}
	must("set_clip", map[string]any{"clipId": ids[1], "patch": map[string]any{"transitionIn": map[string]any{"kind": "dissolve", "durationUs": 200_000}}})
	must("set_clip", map[string]any{"clipId": ids[2], "patch": map[string]any{"transitionIn": map[string]any{"kind": "zoom", "durationUs": 200_000}}})
	pip := must("add_track", map[string]any{"kind": "video"}).TrackID
	tracks := func() string {
		cur, _ := e.GetProject(p.ID)
		b, _ := json.Marshal(cur.Tracks)
		return string(b)
	}
	before := tracks()
	move := map[string]any{"clipIds": ids[1:3], "deltaUs": 0, "trackId": pip}
	r := must("move_clips", move)
	cur, _ := e.GetProject(p.ID)
	up := cur.FindTrack(pip)
	if len(up.Clips) != 2 || up.Clips[0].StartUs != Second || up.Clips[0].Transition == nil || up.Clips[1].Transition == nil || cur.MainTrack().Clips[1].StartUs != Second || cur.MainTrack().Free {
		t.Fatalf("%s", tracks())
	}
	if r.TrackID != pip || r.Info != "1 个转场和前一段分开了，改为从下层画面过渡进来" {
		t.Fatalf("%+v", r)
	}
	if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil || tracks() != before {
		t.Fatal("一步撤销要完全还原", err)
	}
	must("set_track", map[string]any{"trackId": pip, "locked": true})
	before = tracks()
	if _, err := do("move_clips", move); err == nil || tracks() != before {
		t.Fatal("锁定的轨道不能进")
	}
	if _, err := do("move_clips", map[string]any{"clipIds": ids[1:3], "deltaUs": 0}); err == nil {
		t.Fatal("不写换轨参数时和以前一样")
	}
}

// 声音换轨道：用途不同的轨道不混放，也不让整次失败；整条静音、音量、「在它有声时压低」都跟着走。
func TestGroupLaneAudio(t *testing.T) {
	clip := func(id string, at int64) *Clip {
		return &Clip{ID: id, Kind: "audio", StartUs: at * Second, DurationUs: Second, Volume: 1}
	}
	build := func() *Project {
		music := clip("m", 0)
		music.DuckUnder = []string{"d1"}
		return &Project{Tracks: []*Track{
			{ID: "main", Kind: TrackVideo, Main: true},
			{ID: "d1", Kind: TrackAudio, AudioRole: "dialogue", Muted: true, VolumeDB: -6, Name: "对白", Clips: []*Clip{clip("a", 0), clip("b", 1), clip("c", 2)}},
			{ID: "bg", Kind: TrackAudio, AudioRole: "music", Clips: []*Clip{music}},
			{ID: "d2", Kind: TrackAudio, AudioRole: "dialogue"},
		}}
	}
	move := func(p *Project, args map[string]any) *OpResult {
		t.Helper()
		args["deltaUs"], args["removeEmptyTrack"] = 0, true
		r, err := Apply(p, op("move_clips", args))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	duck := func(p *Project) []string { _, _, m := p.FindClip("m"); return m.DuckUnder }

	p := build() // 指着配乐轨：改放下面那条对白轨
	if r := move(p, map[string]any{"clipIds": []string{"b", "c"}, "trackId": "bg"}); r.TrackID != "d2" || len(p.FindTrack("bg").Clips) != 1 || !slices.Equal(duck(p), []string{"d1", "d2"}) {
		t.Fatalf("%+v %v", r, duck(p))
	}
	p = build() // 没有别的对白轨：新建，抄上原轨道的设置
	p.Tracks = p.Tracks[:3]
	r := move(p, map[string]any{"clipIds": []string{"b", "c"}, "trackId": "bg"})
	if n := p.Tracks[3]; n.ID != r.TrackID || n.AudioRole != "dialogue" || !n.Muted || n.VolumeDB != -6 || !slices.Equal(duck(p), []string{"d1", n.ID}) {
		t.Fatalf("%+v %v", n, duck(p))
	}
	p = build() // 整条拖到最下面：还是原来那条轨道
	move(p, map[string]any{"clipIds": []string{"a", "b", "c"}, "newTrack": true, "belowTrackId": "d2"})
	if n := p.Tracks[3]; len(p.Tracks) != 4 || n.ID != "d1" || n.Name != "对白" || !n.Muted || !slices.Equal(duck(p), []string{"d1"}) {
		t.Fatalf("%+v", n)
	}
	p = build() // 两条对白轨一起往下：压低关系一次换算，不会连着改
	p.FindTrack("d2").Clips = []*Clip{clip("x", 0)}
	move(p, map[string]any{"clipIds": []string{"a", "b", "c", "x"}, "trackId": "d2"})
	if d := duck(p); !slices.Equal(d, []string{"d2"}) {
		t.Fatal(d)
	}
}

// 声音设计的分轨只能落到同类别的轨道；拖到新轨道后类别、名字、静音都在，不会一挪就响。
func TestGroupLaneSoundKind(t *testing.T) {
	clip := func(id string, at int64) *Clip {
		return &Clip{ID: id, Kind: "audio", StartUs: at * Second, DurationUs: Second, Volume: 1}
	}
	p := &Project{Tracks: []*Track{
		{ID: "main", Kind: TrackVideo, Main: true},
		{ID: "foley", Kind: TrackAudio, AudioRole: "sfx", SoundKind: "foley", Muted: true, Name: "拟音", Clips: []*Clip{clip("a", 0), clip("b", 1), clip("c", 2)}},
		{ID: "fx", Kind: TrackAudio, AudioRole: "sfx", SoundKind: "fx", Muted: true},
	}}
	r, err := Apply(p, op("move_clips", map[string]any{"clipIds": []string{"b", "c"}, "deltaUs": 0, "trackId": "fx"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := p.FindTrack(r.TrackID); n.ID == "fx" || n.SoundKind != "foley" || !n.Muted || n.Name != "拟音" || len(n.Clips) != 2 {
		t.Fatalf("%+v", n)
	}
}
