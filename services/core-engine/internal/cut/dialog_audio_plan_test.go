package cut

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func audioFixture03(t *testing.T, n int) (*Engine, *Project, http.Handler, string) {
	t.Helper()
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", t.TempDir())
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "")
	e := openTestEngine(t)
	e.UpdateSettings(Settings{RequirePlanApproval: false})
	// 目录名要认得出来：默认的「003」会碰巧出现在随机编号里，误报路径泄露
	root := filepath.Join(t.TempDir(), "用户音频目录")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if n > 0 {
		for i := 0; i <= n; i++ {
			kind := "音效"
			if i == 0 {
				kind = "音乐"
			}
			dir := filepath.Join(root, kind)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			synth(t, e, filepath.Join(dir, fmt.Sprintf("声音%d.wav", i)), "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=0.45", 330+i*50))
		}
		if _, err := e.Music.bindPersonal(root, true); err != nil {
			t.Fatal(err)
		}
	}
	p := withMedia(t, e, 4)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("detach_audio", map[string]any{"clipId": res[0].ClipIDs[0]}), op("add_text", map[string]any{"text": "旧字幕"})})
	if err != nil {
		t.Fatal(err)
	}
	return e, p, NewServer(e, "fixture", "").Handler(), root
}

func TestDialogAudioAtomic03(t *testing.T) {
	e, p, h, root := audioFixture03(t, 5)
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	for _, kind := range []string{"music", "sfx"} {
		n := 1
		if kind == "sfx" {
			n = 5
		}
		in := map[string]any{"kind": kind, "revision": p.Rev, "count": n, "libraryOnly": kind == "sfx"}
		out := localEditRequest(t, h, path, in, 200)
		id := out["planId"].(string)
		plan, _ := e.GetPlan(id)
		raw, _ := json.Marshal([]any{plan, out})
		if bytes.Contains(raw, []byte(filepath.Base(root))) || !plan.Manual || !plan.NeedsApproval || plan.Status != "pending" || len(plan.Steps) != n {
			t.Fatalf("bad preview %s", raw)
		}
		before, _ := e.GetProject(p.ID)
		if !bytes.Equal(snapshot(before), snapshot(p)) {
			t.Fatal("preview changed project")
		}
		if err := e.ApprovePlan(id, 1, 1); err != nil {
			t.Fatal(err)
		}
		waitPlanDone(t, e, id)
		after, _ := e.GetProject(p.ID)
		if after.Rev != p.Rev+1 || len(after.Media) != len(p.Media)+n || after.DurationUs() != p.DurationUs() {
			t.Fatalf("not a single commit %d %d", after.Rev, len(after.Media))
		}
		for _, tr := range p.Tracks {
			a, _ := json.Marshal(tr)
			b, _ := json.Marshal(after.FindTrack(tr.ID))
			if !bytes.Equal(a, b) {
				t.Fatal("prior track changed")
			}
		}
		items := out["items"].([]any)
		seen := 0
		for _, tr := range after.Tracks {
			if tr.AudioRole != kind {
				continue
			}
			for _, c := range tr.Clips {
				item := items[seen].(map[string]any)
				if item["atUs"] != float64(c.StartUs) || item["durationUs"] != float64(c.DurationUs) || item["libraryId"] == nil {
					t.Fatal("preview mismatch", item)
				}
				m := after.FindMedia(c.MediaID)
				if m == nil || m.Kind != "audio" || !strings.HasPrefix(m.Path, e.ProjectDir(p.ID)) {
					t.Fatal("missing imported file")
				}
				if _, err := os.Stat(m.Path); err != nil {
					t.Fatal(err)
				}
				seen++
			}
		}
		if seen != n {
			t.Fatal("count", seen)
		}
		if err := e.UndoPlan(id, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
		restored, _ := e.GetProject(p.ID)
		if !bytes.Equal(snapshotTracks(restored), snapshotTracks(p)) || len(restored.Media) != len(p.Media) {
			t.Fatal("incomplete undo")
		}
		p = restored
	}
}

func TestDialogAudioReject03(t *testing.T) {
	e, p, h, root := audioFixture03(t, 2)
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	in := map[string]any{"kind": "sfx", "revision": p.Rev, "count": 5, "libraryOnly": true}
	missing := localEditRequest(t, h, path, in, 400)
	if missing["code"] != "audio_unavailable" || !strings.Contains(missing["error"].(string), "2") {
		t.Fatal(missing)
	}
	in["count"] = 2
	in["query"] = "../bad"
	localEditRequest(t, h, path, in, 400)
	delete(in, "query")
	in["path"] = "bad.wav"
	localEditRequest(t, h, path, in, 400)
	delete(in, "path")
	out := localEditRequest(t, h, path, in, 200)
	last := out["items"].([]any)[1].(map[string]any)
	source, err := e.Music.localPath(last["libraryId"].(string), "", "音效")
	if err != nil || !strings.HasPrefix(source, root) {
		t.Fatal("fixture source not resolved")
	}
	synth(t, e, source, "-f", "lavfi", "-i", "sine=frequency=1234:duration=0.45")
	id := out["planId"].(string)
	if err := e.ApprovePlan(id, 1, 1); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; {
		plan, _ := e.GetPlan(id)
		if plan.Status == "failed" {
			break
		}
		if plan.Status == "done" || time.Since(start) > 10*time.Second {
			t.Fatal("source change accepted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	now, _ := e.GetProject(p.ID)
	if !bytes.Equal(snapshot(now), snapshot(p)) {
		t.Fatal("partial apply")
	}
	if _, err := os.Stat(filepath.Join(e.ProjectDir(p.ID), id)); !os.IsNotExist(err) {
		t.Fatal("partial files")
	}
	stale := localEditRequest(t, h, path, in, 200)["planId"].(string)
	if _, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_text", map[string]any{"text": "已改"})}); err != nil {
		t.Fatal(err)
	}
	if e.ApprovePlan(stale, 1, 1) == nil {
		t.Fatal("stale approval")
	}
	localEditRequest(t, h, path, in, 409)
}

func TestDialogAudioEmpty03(t *testing.T) {
	e, p, h, _ := audioFixture03(t, 0)
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	in := map[string]any{"kind": "sfx", "revision": p.Rev, "count": 5, "libraryOnly": true}
	if got := localEditRequest(t, h, path, in, 400); got["code"] != "audio_unavailable" {
		t.Fatal(got)
	}
	out := localEditRequest(t, h, path, map[string]any{"kind": "music", "revision": p.Rev}, 200)
	id := out["planId"].(string)
	if err := e.ApprovePlan(id, 1, 1); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, id)
	after, _ := e.GetProject(p.ID)
	if len(after.Media) != 2 {
		t.Fatal("no built-in music")
	}
}

func TestDialogAudioProtections03(t *testing.T) {
	e, p, h, _ := audioFixture03(t, 0)
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	in := map[string]any{"kind": "sfx", "count": 5, "revision": p.Rev}
	// A discarded plan cannot be applied by replaying its approval.
	id := localEditRequest(t, h, path, in, 200)["planId"].(string)
	if err := e.DiscardPlan(id); err != nil {
		t.Fatal(err)
	}
	if e.ApprovePlan(id, 1, 1) == nil {
		t.Fatal("discarded plan approved")
	}
	after, _ := e.GetProject(p.ID)
	if !bytes.Equal(snapshot(after), snapshot(p)) {
		t.Fatal("discard changed project")
	}
	// A new plan does not bypass the lock by allocating an extra audio lane.
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_track", map[string]any{"kind": "audio", "audioRole": "sfx"})})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_track", map[string]any{"trackId": res[0].TrackID, "locked": true})})
	if err != nil {
		t.Fatal(err)
	}
	in["revision"] = p.Rev
	if got := localEditRequest(t, h, path, in, 400); got["code"] != "audio_locked" {
		t.Fatal(got)
	}
	in["kind"] = "music"
	in["count"] = 1
	in["clipIds"] = []string{"missing"}
	if got := localEditRequest(t, h, path, in, 400); got["code"] != "audio_invalid" {
		t.Fatal(got)
	}
	after, _ = e.GetProject(p.ID)
	if !bytes.Equal(snapshot(after), snapshot(p)) {
		t.Fatal("failed requests changed project")
	}
}

func TestDialogAudioCodes03(t *testing.T) {
	for _, code := range []string{"agent_audio_required", "agent_local_audio", "agent_target_required", "agent_time_range", "agent_unsupported", "agent_instruction_conflict", "agent_action_limit"} {
		issue := agentFailure(code)
		if issue == nil || issue.status != 422 || issue.code != code || issue.Error() == "" {
			t.Fatal(code)
		}
	}
}

// Preview may skip a corrupt candidate. Once accepted, an equally suitable
// spare must not silently replace a previewed file that was changed.
func TestDialogAudioSubstitution03(t *testing.T) {
	e, p, h, dir := audioFixture03(t, 7)
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	damaged := filepath.Join(dir, "音效", "声音1.wav")
	if err := os.WriteFile(damaged, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"kind": "sfx", "revision": p.Rev, "count": 5, "libraryOnly": true}
	out := localEditRequest(t, h, path, in, 200)
	id := out["planId"].(string)
	items := out["items"].([]any)
	if len(items) != 5 {
		t.Fatal(items)
	}
	var selected string
	for _, it := range items {
		item := it.(map[string]any)
		src, err := e.Music.localPath(item["libraryId"].(string), "", "音效")
		if err != nil || src == damaged || filepath.Dir(src) != filepath.Dir(damaged) {
			t.Fatal("invalid substitute")
		}
		selected = src
	}
	if err := os.WriteFile(selected, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(id, 1, 1); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		plan, _ := e.GetPlan(id)
		if plan.Status == "failed" {
			break
		}
		if plan.Status == "done" || time.Now().After(deadline) {
			t.Fatal("changed file must fail")
		}
		time.Sleep(20 * time.Millisecond)
	}
	now, _ := e.GetProject(p.ID)
	if !bytes.Equal(snapshot(now), snapshot(p)) {
		t.Fatal("partial mutation")
	}
	localEditRequest(t, h, path, in, 200) // only a new preview can use the spare
	in["count"] = 6
	out = localEditRequest(t, h, path, in, 400)
	if out["code"] != "audio_unavailable" || !strings.Contains(out["error"].(string), "5 条") {
		t.Fatal(out)
	}
}
