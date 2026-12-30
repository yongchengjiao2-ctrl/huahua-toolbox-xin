package cut

import (
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDialogPreviewApplyUndo(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "seed", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	clip := res[0].ClipIDs[0]
	original := p.MainTrack().Clips[0].Volume
	get := func() *Project {
		proj, err := e.GetProject(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return proj
	}
	var calls atomic.Int32
	entered := make(chan struct{})
	leave := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dialog-fixture" || r.URL.Path != "/api/v1/cut/dialog" {
			t.Error("unexpected upstream")
			w.WriteHeader(401)
			return
		}
		if r.Method == "GET" {
			io.WriteString(w, `{"ready":true,"model":"test-text"}`)
			return
		}
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Error("dialog must request a stream")
		}
		stream := func(raw string) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"type\":\"start\",\"seq\":1}\n\ndata: {\"type\":\"done\",\"seq\":2,\"result\":%s}\n\n", raw)
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "/x/") || strings.Contains(string(b), "dialog-fixture") || strings.Contains(string(b), "mp4") {
			t.Error("media or credentials sent")
		}
		var turn cutjob.DialogTurn
		if json.Unmarshal(b, &turn) != nil || !turn.Valid() || len(turn.Selected) != 1 || turn.Selected[0] != clip || turn.PlayheadUs != 1000 {
			t.Error("did not receive real selection and timing")
		}
		switch calls.Add(1) {
		case 1:
			if turn.Volumes[clip] != 1 {
				t.Error("missing initial volume")
			}
		case 6:
			stream(`{"reply":"可以再调整。" }`)
			return
		case 7:
			w.WriteHeader(502)
			return
		case 9:
			if len(turn.Context) != 0 {
				t.Error("another account history sent")
			}
		case 2:
			if len(turn.Context) == 0 || !strings.Contains(strings.Join(turn.Context, " "), "已应用") || turn.Volumes[clip] != 0.5 {
				t.Error("no follow-up context")
			}
			stream(`{"reply":"可以继续调整音量。"}`)
			return
		case 3:
			stream(`{"actions":[{"kind":"volume","clipId":"bad","volume":2.5}]}`)
			return
		case 4:
			close(entered)
			<-leave
		}
		stream(fmt.Sprintf(`{"actions":[{"kind":"volume","clipId":%q,"volume":0.5}]}`, clip))
	}))
	defer up.Close()
	user := "test"
	handoff := func(mode string) {
		b, _ := json.Marshal(map[string]any{"mode": mode, "url": up.URL, "token": "dialog-fixture", "user": map[string]string{"username": user}})
		if err := os.WriteFile(e.AI.toolboxSessionPath(), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	server := NewServer(e, "fixture", "").Handler()
	call := func(method, path, body string) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/cut/"+path, strings.NewReader(body))
		r.Header.Set("X-Cut-Token", "fixture")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "dialog-fixture") {
			t.Fatalf("unexpected dialog result %d", w.Code)
		}
		return w.Body.String()
	}
	send := func(text string) {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"rev": get().Rev, "text": text, "selection": []string{clip}, "playheadUs": 1000})
		call("POST", "projects/"+p.ID+"/dialog", string(data))
	}
	wait := func() *ChatMsg {
		t.Helper()
		for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
			state, _ := e.GetChat(p.ID)
			if state != nil && !state.Busy && len(state.Messages) > 0 {
				return state.Messages[len(state.Messages)-1]
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timeout")
		return nil
	}
	if !strings.Contains(call("GET", "dialog", ""), `"ready":false`) {
		t.Fatal("anonymous")
	}
	handoff("remote")
	if !strings.Contains(call("GET", "dialog", ""), `"ready":true`) {
		t.Fatal("missing desktop login")
	}
	send("调到50%")
	answer := wait()
	if answer.Error != "" || answer.PlanID == "" {
		t.Fatalf("no edit %s", answer.Error)
	}
	plan, err := e.GetPlan(answer.PlanID)
	if err != nil || !plan.Manual || plan.Status != "pending" || !plan.NeedsApproval || get().Rev != p.Rev || get().MainTrack().Clips[0].Volume != original {
		t.Fatal("edit before approval")
	}
	if !strings.Contains(plan.Summary, "50%") || plan.Summary != plan.Steps[0].Label {
		t.Fatal("missing action summary")
	}
	if err = e.ApprovePlan(plan.ID, 1, 10); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	if get().MainTrack().Clips[0].Volume != 0.5 {
		t.Fatal("volume unchanged")
	}
	send("还能做什么")
	if m := wait(); m.Text != "可以继续调整音量。" || m.PlanID != "" {
		t.Fatalf("conversation %v", m)
	}
	if _, _, err = e.Undo(p.ID, Actor{Kind: "ui"}); err != nil || get().MainTrack().Clips[0].Volume != original {
		t.Fatal("undo", err)
	}
	send("调到30%")
	if m := wait(); m.PlanID != "" || m.Error == "" {
		t.Fatal("bad action accepted")
	}
	send("调到40%")
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(leave)
		t.Fatal("no request")
	}
	if err := e.StopChat(p.ID); err != nil {
		close(leave)
		t.Fatal(err)
	}
	close(leave)
	if m := wait(); m.PlanID != "" || !strings.Contains(m.Error, "停止") {
		t.Fatal("canceled plan", m)
	}
	if _, err = e.SendDialog(p.ID, p.Rev, "调到20%", ChatContext{}); err == nil {
		t.Fatal("stale revision")
	}
	handoff("local")
	if _, err = e.SendDialog(p.ID, get().Rev, "调到10%", ChatContext{}); err == nil || calls.Load() != 4 {
		t.Fatal("logout")
	}
	handoff("remote")
	send("一半音量")
	first := wait().PlanID
	if first == "" {
		t.Fatal("no pending plan")
	}
	for _, question := range []string{"可以再调整吗", "测试错误"} {
		send(question)
		_ = wait()
		if plan, err := e.GetPlan(first); err != nil || plan.Status != "pending" {
			t.Fatal("lost preview")
		}
	}
	send("用另一个方案")
	if wait().PlanID == "" {
		t.Fatal("no replacement")
	}
	if plan, _ := e.GetPlan(first); plan.Status != "discarded" {
		t.Fatal("obsolete plan still open")
	}
	user = "other"
	handoff("remote")
	if st, _ := e.GetChat(p.ID); len(st.Messages) != 0 {
		t.Fatal("cross-account chat displayed")
	}
	send("新用户")
	_ = wait()
	if st, _ := e.GetChat(p.ID); len(st.Messages) != 2 || st.Messages[0].Owner != "" {
		t.Fatal("cross-account history")
	}
	b, _ := os.ReadFile(e.chatPath(p.ID))
	if strings.Contains(string(b), "dialog-fixture") || !e.cloudLocked() {
		t.Fatal("token or gateway leak")
	}
}
