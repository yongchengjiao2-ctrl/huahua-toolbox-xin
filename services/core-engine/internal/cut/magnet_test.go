package cut

import "testing"

// 主轨磁吸开关、粘贴片段
func TestMainMagnetAndPaste(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("磁吸", "16:9")
	main := p.MainTrack().ID
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, do(op("add_solid", map[string]any{"color": "#112233", "durationUs": 2 * Second, "trackId": main}))[0].ClipIDs[0])
	}
	starts := func() []int64 {
		cur, _ := e.GetProject(p.ID)
		var out []int64
		for _, c := range cur.MainTrack().Clips {
			out = append(out, c.StartUs)
		}
		return out
	}
	// 磁吸开着：拖到 10 秒也会吸回来
	do(op("move_clip", map[string]any{"clipId": ids[2], "startUs": 10 * Second}))
	if s := starts(); s[2] != 4*Second {
		t.Fatalf("磁吸时应首尾相接: %v", s)
	}
	// 关掉磁吸：可以留空，删除中间一段也不补位
	do(op("set_track", map[string]any{"trackId": main, "free": true}))
	do(op("move_clip", map[string]any{"clipId": ids[2], "startUs": 10 * Second}))
	if s := starts(); s[2] != 10*Second {
		t.Fatalf("关掉磁吸后应能留空: %v", s)
	}
	do(op("delete_clips", map[string]any{"clipIds": []string{ids[1]}}))
	if s := starts(); len(s) != 2 || s[1] != 10*Second {
		t.Fatalf("关掉磁吸后删除不补位: %v", s)
	}
	// 重新打开：合拢空隙
	do(op("set_track", map[string]any{"trackId": main, "free": false}))
	if s := starts(); s[1] != 2*Second {
		t.Fatalf("打开磁吸应合拢: %v", s)
	}
	// 粘贴：两段一起粘到 1 秒处（主轨磁吸 → 插入），文本轨上的跟着保持相对位置
	tx := do(op("add_text", map[string]any{"text": "A", "startUs": 0, "durationUs": Second}))[0].ClipIDs[0]
	r := do(op("paste_clips", map[string]any{"clipIds": []string{ids[0], tx}, "atUs": 20 * Second}))
	if len(r[0].ClipIDs) != 2 {
		t.Fatalf("粘贴数量不对: %v", r[0].ClipIDs)
	}
	cur, _ := e.GetProject(p.ID)
	if n := len(cur.MainTrack().Clips); n != 3 {
		t.Fatalf("主轨应多一段: %d", n)
	}
	_, _, pc := cur.FindClip(r[0].ClipIDs[1])
	if pc == nil || pc.Text != "A" || pc.StartUs != 20*Second {
		t.Fatalf("文字没粘到 20 秒: %+v", pc)
	}
}

func TestMoveToNewPipTrack(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("画中画", "16:9")
	main := p.MainTrack().ID
	var ids []string
	for i := 0; i < 2; i++ {
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_solid", map[string]any{"color": "#112233", "durationUs": 2 * Second, "trackId": main})})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, res[0].ClipIDs[0])
	}
	n := len(p.Tracks)
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("move_clip", map[string]any{"clipId": ids[1], "startUs": Second, "newTrack": true})}); err != nil {
		t.Fatal(err)
	}
	cur, _ := e.GetProject(p.ID)
	tr, _, c := cur.FindClip(ids[1])
	if len(cur.Tracks) != n+1 || tr.Main || tr.Kind != TrackVideo || c.StartUs != Second {
		t.Fatalf("没有移到新画中画轨: tracks=%d main=%v start=%d", len(cur.Tracks), tr.Main, c.StartUs)
	}
}
