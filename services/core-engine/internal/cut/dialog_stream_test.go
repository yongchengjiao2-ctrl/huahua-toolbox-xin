package cut

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestDialogEventGuard(t *testing.T) {
	open := "data: {\"seq\":1,\"type\":\"start\"}\n\n"
	delta := "data: {\"seq\":2,\"type\":\"delta\",\"delta\":\"你好\"}\n\n"
	done := "data: {\"seq\":3,\"type\":\"done\",\"result\":{\"reply\":\"你好\"}}\n\n"
	input := &cutjob.DialogTurn{EditVersion: 2, Instruction: "有几段？"}
	for _, s := range []string{"", open, delta + done, open + done, open + delta + delta + done, open + delta, open + delta + strings.Replace(done, "reply", "lines", 1),
		open + strings.Replace(delta, "你好", "reject-me", 1) + done,
		open + "data: {\"seq\":2,\"type\":\"error\",\"error\":\"stream interrupted\"}\n\n",
		open + "data: {\"seq\":2,\"type\":\"step\",\"kind\":\"add_media\"}\n\n" + done,
		`{"reply":"no stream"}`,
	} {
		var result cutjob.DialogResult
		if err := readDialogEvents(strings.NewReader(s), "reject-me", input, &result, func() error { return nil }, nil); err == nil || result.Reply != "" || len(result.Actions) > 0 {
			t.Error("accepted incomplete or unsafe response")
		}
	}
	var result cutjob.DialogResult
	var text string
	err := readDialogEvents(strings.NewReader(open+delta+done), "reject-me", input, &result, func() error { return nil }, func(ev cutjob.DialogEvent) { text += ev.Delta })
	if err != nil || text != "你好" || result.Reply != text {
		t.Fatal("stream assembly failed", err)
	}
}

func TestDialogDirectPreferenceAndOptionalExport(t *testing.T) {
	e, p := twoDialogClips(t)
	cfg := e.GetSettings()
	if cfg.DialogAutoApply {
		t.Fatal("preview must be the default")
	}
	cfg.RequirePlanApproval = false
	cfg.DialogAutoApply = true
	if !e.UpdateSettings(cfg).DialogAutoApply {
		t.Fatal("preference not saved")
	}
	target := p.MainTrack().Clips[0].ID
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"ready":true}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"seq\":1,\"type\":\"start\"}\n\n")
		fmt.Fprint(w, "data: {\"seq\":2,\"type\":\"delta\",\"delta\":\"调整音量。\"}\n\n")
		fmt.Fprintf(w, "data: {\"seq\":3,\"type\":\"done\",\"result\":{\"actions\":[{\"kind\":\"volume\",\"clipId\":%q,\"volume\":0.38},{\"kind\":\"export\",\"resolution\":\"720\"}]}}\n\n", target)
	}))
	defer s.Close()
	raw, _ := json.Marshal(map[string]any{"mode": "remote", "url": s.URL, "token": "dialog-fixture", "user": map[string]string{"username": "owner"}})
	if err := os.WriteFile(e.AI.toolboxSessionPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	e.FFmpeg.Available = true // Only plan the export; it must never be enqueued by this test.
	send := func(text string) *EditPlan {
		t.Helper()
		if _, err := e.SendDialog(p.ID, p.Rev, text, ChatContext{}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			chat, err := e.GetChat(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !chat.Busy {
				if chat.Live != nil {
					t.Fatal("transient stream leaked to history")
				}
				msg := chat.Messages[len(chat.Messages)-1]
				if msg.Error != "" || msg.PlanID == "" {
					t.Fatalf("missing preview %q", msg.Error)
				}
				plan, err := e.GetPlan(msg.PlanID)
				if err != nil {
					t.Fatal(err)
				}
				return plan
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("dialog timed out")
		return nil
	}
	first := send("先看方案，音量降到38%，导出720P")
	if first.Status != "pending" || !first.DialogExport || first.DialogDirect {
		t.Fatal("per-turn preview request ignored")
	}
	if err := e.DiscardPlan(first.ID); err != nil {
		t.Fatal(err)
	}
	second := send("音量降到38%，导出720P")
	pl := waitPlanDone(t, e, second.ID)
	if !pl.DialogDirect || pl.DialogExport || pl.ExportLater != "720P" || len(e.Export.List()) > 0 {
		t.Fatal("export started with direct edit")
	}
	after, _ := e.GetProject(p.ID)
	if after.MainTrack().Clips[0].Volume != .38 {
		t.Fatal("direct edit not applied")
	}
	if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if err := e.confirmDialogExport(pl.ID); err == nil || len(e.Export.List()) > 0 {
		t.Fatal("exported undone plan")
	}
}

func TestDialogCanceledBeforeDirectApply(t *testing.T) {
	e, p := twoDialogClips(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	plan, err := e.submitPlanAt(p.ID, "对话改片", "测试", "", []*PlanStep{{Op: op("set_clip", map[string]any{"clipId": p.MainTrack().Clips[0].ID, "patch": map[string]any{"volume": .36}})}}, true, &p.Rev, func(plan *EditPlan) {
		plan.DialogDirect = true
		plan.directContext = ctx
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "pending" || plan.DialogDirect {
		t.Fatal("auto-started after cancellation")
	}
	now, _ := e.GetProject(p.ID)
	if now.Rev != p.Rev {
		t.Fatal("draft mutated")
	}
}
