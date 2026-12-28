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
