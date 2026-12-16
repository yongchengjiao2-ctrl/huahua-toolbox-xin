package cut

import "testing"

func TestMoveClipsBidirectionalUndo(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("group", "16:9")
	actor := Actor{Kind: "ui"}
	apply := func(kind string, args map[string]any) string {
		t.Helper()
		_, r, err := e.Do(p.ID, actor, "move", []Op{op(kind, args)})
		if err != nil {
			t.Fatal(err)
		}
		return r[0].ClipIDs[0]
	}
	var ids []string
	for range 3 {
		ids = append(ids, apply("add_solid", map[string]any{"color": "#222222", "durationUs": 2 * Second, "trackId": p.MainTrack().ID}))
	}
	text := apply("add_text", map[string]any{"text": "caption", "startUs": 2*Second + 500000, "durationUs": Second})
	check := func(at, tail int64, free bool) {
		t.Helper()
		pr, _ := e.GetProject(p.ID)
		main := pr.MainTrack()
		_, _, cap := pr.FindClip(text)
		if len(main.Clips) != 3 || main.Clips[0].StartUs != 0 || main.Clips[1].StartUs != at || main.Clips[2].StartUs != tail || cap.StartUs != at+500000 || main.Free != free {
			t.Fatalf("starts: %d %d %d caption=%d free=%v", main.Clips[0].StartUs, main.Clips[1].StartUs, main.Clips[2].StartUs, cap.StartUs, main.Free)
		}
	}
	move := func(delta int64) {
		apply("move_clips", map[string]any{"clipIds": []string{ids[1], text}, "deltaUs": delta})
	}
	move(3 * Second)
	check(5*Second, 7*Second, true)
	move(-1 * Second)
	check(4*Second, 7*Second, true)
	move(-10 * Second)
	check(2*Second, 7*Second, true)
	for range 3 {
		if _, _, err := e.Undo(p.ID, actor); err != nil {
			t.Fatal(err)
		}
	}
	check(2*Second, 4*Second, false)
	pr, _ := e.GetProject(p.ID)
	tt, _, _ := pr.FindClip(text)
	tt.Locked = true
	if _, err := Apply(pr, op("move_clips", map[string]any{"clipIds": []string{ids[1], text}, "deltaUs": Second})); err == nil || pr.MainTrack().Clips[1].StartUs != 2*Second {
		t.Fatal("locked move should fail atomically")
	}
}
