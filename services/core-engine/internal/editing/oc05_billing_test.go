package editing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func oc05Service(t *testing.T) (*Service, *membership.Engine, func() int64) {
	t.Helper()
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	mem.EnsureUserAccount("u", "剪辑师")
	svc, err := NewService(Config{DataDir: dir, Mode: "server", Membership: mem, CheckJianyingAlive: func() bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	return svc, mem, func() int64 {
		t.Helper()
		u, _, _, _ := mem.GetState("u")
		if u.ReservedMicros != 0 {
			t.Fatalf("还有 %d 冻结着", u.ReservedMicros)
		}
		return u.TotalAvailableMicros() / membership.MicrocreditScale
	}
}

func oc05Project(t *testing.T, svc *Service) *EditProject {
	t.Helper()
	p, err := svc.CreateProject("u", CreateProjectRequest{Name: "测试", Ratio: "9:16", FPS: "30", SeedSampleShots: true})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// 同一编号只做一次、只扣一次；失败退回后可以用原编号重试。
func TestOC05CodexReplayCannotRunFree(t *testing.T) {
	svc, _, left := oc05Service(t)
	p := oc05Project(t, svc)
	run := func(preset, key string) error {
		_, _, err := svc.ExecuteCodexInstruction("u", CodexExecuteRequest{ProjectID: p.ID, Preset: preset, IdempotencyKey: key})
		return err
	}
	start := left()
	if run("simulate_fail", "k") == nil || left() != start {
		t.Fatal("失败没有全额退回")
	}
	if err := run("tighten_pauses", "k"); err != nil || left() != start-8 {
		t.Fatalf("重试应成功并扣 8：%v，扣了 %d", err, start-left())
	}
	if err := run("auto_bgm_sfx", "k"); !errors.Is(err, ErrDuplicateRequest) || left() != start-8 {
		t.Fatalf("旧编号又执行了一次：%v", err)
	}
	// 同一编号换到粗剪，不能当成已付款
	script := "场1-1 雪夜\n主角：风雪已至，全员戒备！\n"
	rough := func(key string) error {
		_, err := svc.RunDramaRoughCut(context.Background(), "u", RoughCutRequest{Title: "粗剪", ScriptText: script, ASRCues: []ASRCue{{Index: 1, StartMs: 0, EndMs: 2000, Confidence: 1}}, IdempotencyKey: key})
		return err
	}
	if err := rough("k"); err != nil || left() != start-8-15 {
		t.Fatalf("粗剪应另扣 15：%v，共扣 %d", err, start-left())
	}
	if err := rough("k"); !errors.Is(err, ErrDuplicateRequest) || left() != start-8-15 {
		t.Fatalf("粗剪旧编号又执行了一次：%v", err)
	}
}

// 网页传 useByok 不能免扣；真的用自己接口的照旧免扣。
func TestOC05ClientBYOKFlagIsNotTrusted(t *testing.T) {
	svc, mem, left := oc05Service(t)
	p := oc05Project(t, svc)
	mux := http.NewServeMux()
	svc.RegisterWave2EditingRoutes(mux, nil)
	svc.RegisterMediaAndRenderRoutes(mux, nil)
	start := left()
	raw, _ := json.Marshal(map[string]any{"projectId": p.ID, "preset": "tighten_pauses", "useByok": true})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/editing/codex/stream", bytes.NewReader(raw))
	svc.ServeCodexSSEStream(w, r, "u")
	if w.Code == 200 || !strings.Contains(w.Body.String(), "没有扣积分") || left() != start {
		t.Fatalf("应拒绝并说明：%d %s", w.Code, w.Body.String())
	}
	own := CodexExecuteRequest{UseBYOK: true, DriverMode: "llm_api", APIKey: "k", BaseURL: "https://own.example.com/v1", Instruction: "关闭空隙"}
	if err := svc.CheckCodexRequest(&own); err != nil || !own.UseBYOK {
		t.Fatalf("自己的接口应照旧免扣：%v", err)
	}
	for name, edit := range map[string]func(*CodexExecuteRequest){
		"自动模式": func(q *CodexExecuteRequest) { q.DriverMode = "auto" },
		"没有密钥": func(q *CodexExecuteRequest) { q.APIKey = " " },
		"没有地址": func(q *CodexExecuteRequest) { q.BaseURL = "" },
		"内置预设": func(q *CodexExecuteRequest) { q.Preset = "tighten_pauses" },
	} {
		q := own
		edit(&q)
		if err := svc.CheckCodexRequest(&q); !errors.Is(err, ErrBYOKUnverified) {
			t.Errorf("%s：%v", name, err)
		}
	}
	rough := RoughCutRequest{UseBYOK: true}
	if svc.CheckRoughCutRequest(&rough); rough.UseBYOK {
		t.Fatal("粗剪仍认网页的免扣标记")
	}
	// 首月免费时本来就不扣，不拦
	mem.SetFirstMonthFreeNoPoints(true)
	free := CodexExecuteRequest{UseBYOK: true, DriverMode: "auto"}
	if err := svc.CheckCodexRequest(&free); err != nil {
		t.Fatal(err)
	}
}

// 中止的任务不改时间线、不扣积分。
func TestOC05CancelledCodexRefunds(t *testing.T) {
	svc, _, left := oc05Service(t)
	p := oc05Project(t, svc)
	start, clips := left(), len(p.Timeline.Clips)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, rec, err := svc.executeCodex(ctx, "u", CodexExecuteRequest{ProjectID: p.ID, Preset: "auto_bgm_sfx"})
	if err == nil || rec == nil || rec.Status != "refunded" || left() != start {
		t.Fatalf("中止后仍扣费：%v %+v，扣 %d", err, rec, start-left())
	}
	if now, _ := svc.GetProject("u", p.ID); len(now.Timeline.Clips) != clips {
		t.Fatal("中止后时间线被改了")
	}
}
