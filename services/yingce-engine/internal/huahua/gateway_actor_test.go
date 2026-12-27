package huahua_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/service"
)

// fakeGateway 模拟官方网关：记录每个请求的操作者和团队；视频任务只有提交者本人能查。
type fakeGateway struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []gatewayCall
	owner map[string]string
}

type gatewayCall struct{ method, path, actor, team, body string }

func newFakeGateway(t *testing.T) *fakeGateway {
	g := &fakeGateway{owner: map[string]string{}}
	const prefix = "/api/v1/yingce/official-gateway/v1"
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		path := strings.TrimPrefix(r.URL.Path, prefix)
		actor := r.Header.Get(huahua.HeaderActingUser)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.calls = append(g.calls, gatewayCall{r.Method, path, actor, r.Header.Get(huahua.HeaderActingTeam), string(raw)})
		w.Header().Set("Content-Type", "application/json")
		reply := func(status int, v any) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(v) }
		switch {
		case actor == "":
			reply(http.StatusForbidden, map[string]any{"error": map[string]any{"message": "缺少操作者"}})
		case path == "/huahua/quote":
			reply(http.StatusOK, map[string]any{"payableMicros": 2_000_000, "availableMicros": 50_000_000, "sufficient": true})
		case path == "/chat/completions":
			reply(http.StatusOK, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "一句旁白"}, "finish_reason": "stop"}}})
		case path == "/videos/generations":
			id := fmt.Sprintf("vid_%d", len(g.owner)+1)
			g.owner[id] = actor
			reply(http.StatusOK, map[string]any{"id": id, "request_id": id, "status": "pending"})
		case strings.HasPrefix(path, "/videos/"):
			if g.owner[strings.TrimPrefix(path, "/videos/")] != actor {
				reply(http.StatusNotFound, map[string]any{"error": map[string]any{"message": "视频任务不存在"}})
				return
			}
			reply(http.StatusOK, map[string]any{"id": strings.TrimPrefix(path, "/videos/"), "status": "failed", "error": map[string]any{"message": "演练结束"}})
		default:
			reply(http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "演练结束"}})
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGateway) snapshot() []gatewayCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gatewayCall(nil), g.calls...)
}

func (g *fakeGateway) sync() huahua.SyncRequest {
	req := sampleSync()
	req.GatewayBaseURL = g.srv.URL + "/api/v1/yingce/official-gateway/v1"
	return req
}

func startWorker(t *testing.T, svc *service.Service) {
	t.Helper()
	svc.StartWorker()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = svc.StopWorker(ctx)
	})
}

func waitTask(t *testing.T, e *testEngine, id string) (status, errText string) {
	t.Helper()
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var row struct{ Status, Error string }
		if err := e.db.Table("tasks").Select("status, error").Where("id = ?", id).Scan(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.Status == "succeeded" || row.Status == "failed" || row.Status == "cancelled" {
			return row.Status, row.Error
		}
	}
	t.Fatalf("任务 %s 超时未结束", id)
	return "", ""
}

func mediaTaskBody(channelID, kind, model, prompt string) map[string]any {
	config := map[string]any{"channelId": channelID, "model": model, "count": "1"}
	switch kind {
	case "image":
		config["size"] = "1024x1024"
	case "video":
		config["videoSeconds"], config["vquality"], config["size"] = "6", "720p", "16:9"
	}
	operation := kind
	if kind == "video" {
		operation = "text_to_video"
	}
	return map[string]any{
		"type": "canvas_" + kind, "operation": operation, "prompt": prompt, "model": channelID + "::" + model,
		"input": map[string]any{"mode": kind, "prompt": prompt, "config": config},
	}
}

// 两个账号同时出视频、图片、文本、配音：每个网关请求（含轮询）都带任务所属用户。
func TestGatewayRequestsCarryTaskOwner(t *testing.T) {
	e := newTestEngine(t)
	g := newFakeGateway(t)
	channel := e.sync(g.sync()).ChannelID
	startWorker(t, e.svc)

	bob := actor{uid: "u_bob", username: "bob", display: "鲍勃", role: "user"}
	var mu sync.Mutex
	ids := map[string]string{}
	for _, who := range []actor{alice, bob} {
		for kind, model := range map[string]string{"text": "gpt-4.1", "image": "gpt-image-1", "video": "doubao-seedance-2.0", "audio": "gpt-4o-mini-tts"} {
			headers := who.headers()
			headers.Set(huahua.HeaderActingUser, "u_boss") // 浏览器伪造的操作者不起作用
			res := e.do(http.MethodPost, "/api/tasks", headers, mediaTaskBody(channel, kind, model, who.uid+" 的作品"))
			var task struct {
				ID string `json:"id"`
			}
			res.decode(t, &task)
			if res.Status != http.StatusOK || task.ID == "" {
				t.Fatalf("%s %s: %d %s", who.uid, kind, res.Status, res.Raw)
			}
			mu.Lock()
			ids[who.uid+"/"+kind] = task.ID
			mu.Unlock()
		}
	}
	for name, id := range ids {
		if status, msg := waitTask(t, e, id); strings.Contains(msg, "不存在") || strings.Contains(msg, "操作者") || (strings.HasSuffix(name, "text") && status != "succeeded") {
			t.Errorf("%s: %s %s", name, status, msg)
		}
	}
	seen := map[string]int{}
	for _, c := range g.snapshot() {
		if c.actor != "u_alice" && c.actor != "u_bob" {
			t.Errorf("%s %s 的操作者是 %q", c.method, c.path, c.actor)
		}
		if c.team != "" {
			t.Errorf("个人任务不该带团队：%+v", c)
		}
		if strings.Contains(c.body, "的作品") && !strings.Contains(c.body, c.actor+" 的作品") {
			t.Errorf("记错账：操作者 %s，内容 %s", c.actor, c.body)
		}
		kind := c.path
		if c.method == http.MethodGet && strings.HasPrefix(c.path, "/videos/") {
			kind = "poll"
		}
		seen[c.actor+kind]++
	}
	for _, uid := range []string{"u_alice", "u_bob"} {
		for _, path := range []string{"/chat/completions", "/images/generations", "/videos/generations", "poll", "/audio/speech"} {
			if seen[uid+path] == 0 {
				t.Errorf("%s 没有打到 %s（%v）", uid, path, seen)
			}
		}
	}
}

// 团队空间的文本生成：操作者是提交的成员，积分池是对应的花花团队；被移出团队后不能再用。
func TestGatewayTeamTaskCarriesTeam(t *testing.T) {
	e := newTestEngine(t)
	g := newFakeGateway(t)
	channel := e.sync(g.sync()).ChannelID
	startWorker(t, e.svc)

	carol := actor{uid: "u_carol", username: "carol", display: "卡萝", role: "user"}
	team := hhTeam("team_star", "星河工作室", "u_alice", "u_carol", rAlice, rBob, rCarol)
	headers := carol.withTeams(teamsHeader(t, team))
	base := "/api/teams/team_star/workspace/tasks"
	body := mediaTaskBody(channel, "text", "gpt-4.1", "u_carol 的作品")
	body["input"].(map[string]any)["huahuaActorId"] = "u_alice" // 客户端写不进归属

	var quote struct {
		Max int64 `json:"maxChargeMicrocredits"`
	}
	res := e.do(http.MethodPost, base+"/quote", headers, body)
	res.decode(t, &quote)
	if res.Status != http.StatusOK || quote.Max != 2_000_000 {
		t.Fatalf("团队报价: %d %s", res.Status, res.Raw)
	}
	body["maxChargeMicrocredits"], body["idempotencyKey"] = quote.Max, "k1"
	res = e.do(http.MethodPost, base, headers, body)
	var task struct {
		ID string `json:"id"`
	}
	res.decode(t, &task)
	if res.Status != http.StatusOK || task.ID == "" {
		t.Fatalf("团队任务: %d %s", res.Status, res.Raw)
	}
	if status, msg := waitTask(t, e, task.ID); status != "succeeded" {
		t.Fatalf("团队任务 %s %s", status, msg)
	}
	chat := 0
	for _, c := range g.snapshot() {
		if c.actor != "u_carol" || c.team != "hh:team_star" {
			t.Errorf("归属不对：%+v", c)
		}
		if c.path == "/chat/completions" {
			chat++
		}
	}
	if chat == 0 {
		t.Error("没有打到网关")
	}
	outsider := actor{uid: "u_out", username: "outsider", display: "外人", role: "user"}
	if res := e.do(http.MethodPost, base+"/quote", outsider.withTeams(teamsHeader(t)), body); res.Status != http.StatusForbidden {
		t.Fatalf("团队外账号: %d %s", res.Status, res.Raw)
	}
}
