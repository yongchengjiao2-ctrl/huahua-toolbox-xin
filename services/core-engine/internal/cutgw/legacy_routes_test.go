package cutgw

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/catalog"
	"path/filepath"
	"testing"
)

func TestMode18ArchiveGuards(t *testing.T) {
	e := newEnv(t)
	reg, err := catalog.OpenRegistry(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	g := e.gw
	g.opt.Locked = true
	g.BindSkillUsage(reg, e.mem)
	const id = "copy.std"
	del := func(status int, reason ...string) {
		t.Helper()
		body := e.admin("POST", "/admin/legacy-routes/delete", map[string]string{"routeId": id}, status)
		if len(reason) > 0 && !bytes.Contains(body, []byte(reason[0])) {
			t.Fatalf("wrong dependency %s", body)
		}
	}
	rt, _, err := g.store.pinRoute(KindChat, id)
	if err != nil {
		t.Fatal(err)
	}
	del(409, "在途请求")
	g.store.unpinRoute(id)
	path := filepath.Join(e.dir, "cut-gateway", "channels.json")
	if err = saveChannels(path, channelFile{Items: []Channel{}, SkillDraft: &editSkillSet{Skills: []editSkill{{ID: "plan", Name: "plan", ServiceIDs: []string{id}}}}}); err != nil {
		t.Fatal(err)
	}
	del(409, "方案引用")
	if err = saveChannels(path, channelFile{Items: []Channel{}}); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(struct{ Workflow FrozenWorkflow }{FrozenWorkflow{Plan: SkillRef{ID: "plan"}, Steps: []FrozenStep{{FeatureID: "cut.copywrite", Primary: FrozenTarget{Route: Route{ID: "other"}}, Backup: &FrozenTarget{Route: rt}}}}})
	if err != nil {
		t.Fatal(err)
	}
	h := fmt.Sprintf("%x", sha256.Sum256(b))
	if err = reg.StoreCompiled("cut", "cut.copywrite", "plan", h, b); err != nil {
		t.Fatal(err)
	}
	if err = reg.RegisterCut("task", "alice", "project", "cut.copywrite", h, 0); err != nil {
		t.Fatal(err)
	}
	del(409, "在途任务")
	if err = reg.CancelCut("task", "alice"); err != nil {
		t.Fatal(err)
	}
	if err = reg.AppendRelease(catalog.ReleaseEvent{Action: "pilot", Candidate: []string{h}}); err != nil {
		t.Fatal(err)
	}
	del(409, "灰度版本")
	if err = reg.AppendRelease(catalog.ReleaseEvent{Action: "rollback", Seq: 1, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	del(200)
	saved, err := reg.Compiled(h)
	if err != nil || !bytes.Equal(saved, b) {
		t.Fatal("history changed", err)
	}
	restarted, err := NewStore(e.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := restarted.Resolve(KindChat, id); err == nil {
		t.Fatal("archived route still resolves")
	}
	if _, _, err := restarted.Resolve(KindSpeech, "tts.std"); err != nil {
		t.Fatal("unrelated credential changed", err)
	}
}

func TestMode18ArchiveSoundQueue(t *testing.T) {
	e, input := setupFX(t)
	g := e.gw
	g.opt.Locked = true
	job := &sfxJob{ID: "outstanding", Phase: "frozen", Input: input}
	if err := g.insertJob(job); err != nil {
		t.Fatal(err)
	}
	if err := g.archiveRoute("text"); err == nil || err.Error() != "音效服务仍有未完成任务" {
		t.Fatal(err)
	}
	if err := g.archiveRoute("video"); err != nil {
		t.Fatal(err)
	}
	if saved, err := g.readJob(job.ID); err != nil || saved.Input.ServiceID != "text" {
		t.Fatal("queue mutated", err)
	}
}
