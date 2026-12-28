package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/soundgw"
)

// oneShotJobs 建单时冻结并立刻全额结算，只在测试里存在。
type oneShotJobs struct {
	ledger soundgw.Ledger
	jobs   []soundgw.AdminJob
}

func (m *oneShotJobs) Create(ctx context.Context, o soundgw.Order, _ string, _ []byte) (soundgw.Job, error) {
	id, n, err := m.ledger.Reserve(ctx, o)
	if err != nil {
		return soundgw.Job{}, err
	}
	paid, err := m.ledger.Settle(ctx, o, id, n, []string{"split"})
	if err != nil {
		return soundgw.Job{}, err
	}
	j := soundgw.Job{ID: o.ID, RequestID: o.RequestID, Action: o.Action, Status: soundgw.Ready, ReservedMicros: n, ChargedMicros: paid}
	m.jobs = append(m.jobs, soundgw.AdminJob{Job: j, UserID: o.UserID})
	return j, nil
}
func (m *oneShotJobs) Get(context.Context, string, string) (soundgw.Job, error) {
	return soundgw.Job{}, soundgw.ErrNotFound
}
func (m *oneShotJobs) ByRequest(context.Context, string, string) (soundgw.Job, error) {
	return soundgw.Job{}, soundgw.ErrNotFound
}
func (m *oneShotJobs) Active(context.Context, string) ([]soundgw.Job, error) { return nil, nil }
func (m *oneShotJobs) Track(context.Context, string, string, soundgw.Kind) (soundgw.Audio, error) {
	return soundgw.Audio{}, soundgw.ErrNotFound
}
func (m *oneShotJobs) Ack(context.Context, string, string) error { return soundgw.ErrNotFound }
func (m *oneShotJobs) Recent(context.Context, string, string, int) ([]soundgw.AdminJob, error) {
	return m.jobs, nil
}
func (m *oneShotJobs) Close() error { return nil }

func tone(us int64) []byte {
	n := us * 8000 / 1_000_000 * 2
	b, le := make([]byte, 44+n), binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], 8000)
	le.PutUint32(b[28:], 16000)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
	for i := 45; i < len(b); i += 2 {
		b[i] = 8
	}
	return b
}

func TestSoundDesignHasItsOwnSwitch(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	jobs := &oneShotJobs{}
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), soundPipeline: func(o *soundgw.ServiceOptions) {
		o.OpenJobs = func(d soundgw.PipelineDeps) (soundgw.Jobs, error) {
			jobs.ledger = d.Ledger
			return jobs, nil
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	network := &noNetwork{}
	old := http.DefaultTransport
	http.DefaultTransport = network
	defer func() { http.DefaultTransport = old }()

	if _, err = app.Auth.EnsureBootstrapAdmin("sound_root", "Test#2026!"); err != nil {
		t.Fatal(err)
	}
	_, root, _ := app.Auth.Login("sound_root", "Test#2026!")
	user, member, _ := app.Auth.Register("sound_member", "Test#2026!", "")
	app.Membership.SetFirstMonthFreeNoPoints(false)
	if _, err = app.Membership.AdminGrantUserCredits(user.ID, 100, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	balance := func() int64 { return app.Membership.EnsureUserAccount(user.ID, "").TotalAvailableMicros() }
	start := balance()

	type object = map[string]any
	send := func(token, method, path, ctype string, body []byte, want int) object {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", ctype)
		r.Header.Set("X-Admin-Reason", "configuration")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		var v object
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		if w.Code != want {
			t.Fatalf("%s %s: %d，应为 %d：%.300s", method, path, w.Code, want, w.Body)
		}
		return v
	}
	call := func(token, method, path string, in any, want int) object {
		t.Helper()
		b, _ := json.Marshal(in)
		return send(token, method, path, "application/json", b, want)
	}
	code := func(v object) any { e, _ := v["error"].(object); return e["code"] }
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	const sound, admin = soundgw.UserPrefix, soundgw.AdminPrefix
	quote := object{"action": "split", "kinds": []string{"fx", "voice"}, "durationUs": 9_960_000, "configVersion": "0"}

	// 其他云端接口在任何模式下都拒绝、不联网、不扣费。
	locked := func(stage string) {
		t.Helper()
		before := balance()
		if !app.CutGateway.MCPOnly() || app.CutGateway.TaskBillingEnabled() {
			t.Fatal(stage, "cutgw 的锁变了")
		}
		for _, token := range []string{member, root} {
			for _, p := range []string{"v1/chat/completions", "v1/images/generations", "v1/audio/speech", "v1/audio/transcriptions", "v1/sfx/quotes", "v1/sfx/jobs", "task-quotes", "task-confirmations", "task-execute", "agent-turn", "agent-speech", "agent-sound", "soundx"} {
				call(token, "POST", "/api/v1/cut/"+p, quote, 403)
			}
			call(token, "GET", "/api/v1/cut/v1/sfx/jobs/x", nil, 403)
		}
		for _, p := range []string{"channels", "routes", "runtime-mode", "speech", "sfx/confirm-failed/x"} {
			call(root, "PUT", "/api/v1/cut/admin/"+p, object{"mode": "live", "rev": 0, "confirmLive": true}, 403)
		}
		if balance() != before || network.calls.Load() != 0 {
			t.Fatal(stage, "扣了费或联了网")
		}
	}

	// 默认关闭：自己也全部拒绝。
	if v := call(member, "GET", sound+"config", nil, 200); v["open"] != false || v["mode"] != "off" {
		t.Fatal(v)
	}
	if v := call(member, "POST", sound+"quotes", quote, 403); code(v) != "closed" {
		t.Fatal(v)
	}
	if v := call("", "GET", sound+"config", nil, 401); code(v) != "unauthorized" {
		t.Fatal("未登录的错误格式不对", v)
	}
	locked("关闭时")

	call(member, "GET", admin+"config", nil, 403)
	call(root, "PUT", admin+"config", object{"version": "0", "mode": "live", "confirmLive": true, "model": "fixture-model", "apiKey": "fixture-api-key-0001", "storage": object{"bucket": "fixture-bucket", "accessKey": "fixture-key-2", "secretKey": "fixture-key-3"}, "baseMicros": 0, "splitMicros": 200000, "splitOpen": true}, 200)
	locked("正式运营时")

	quote["configVersion"] = "1"
	q := call(member, "POST", sound+"quotes", quote, 200)
	media := tone(9_960_000)
	sum := sha256.Sum256(media)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	meta, _ := json.Marshal(object{"quoteId": q["quoteId"], "requestId": "r1", "prompt": "", "sha256": hex.EncodeToString(sum[:])})
	_ = form.WriteField("meta", string(meta))
	part, _ := form.CreateFormFile("media", "a.wav")
	_, _ = part.Write(media)
	form.Close()
	send(member, "POST", sound+"jobs", form.FormDataContentType(), body.Bytes(), 200)
	if balance() != start-3_984_000 {
		t.Fatal("扣费不对", start-balance())
	}
	// 用户的积分明细和后台积分账本都认得这笔钱。
	receipts := fmt.Sprint(call(member, "GET", "/api/v1/cut/v1/receipts", nil, 200))
	if !strings.Contains(receipts, "拆分声音 · 9.96 秒") || strings.Contains(receipts, "fixture") {
		t.Fatal(receipts)
	}
	found := false
	for _, row := range app.Membership.LedgerEntries(user.ID) {
		found = found || app.Sound.Features()[row.Reservation] == "cut.sound.split" && row.Charged == 3_984_000
	}
	if book := fmt.Sprint(call(root, "GET", adminaccess.BusinessReport+"?view=ledger&from="+day(-1)+"&to="+day(1)+"&userId="+user.ID, nil, 200)); !found || !strings.Contains(book, "cut.sound.split") {
		t.Fatal("积分账本没有功能标识", book)
	}

	// 岗位：财务能看订单，不能改配置和选账号；AI 岗能看配置。
	staff, staffToken, _ := app.Auth.Register("sound_staff", "Test#2026!", "")
	role := func(v string) {
		call(root, "PUT", adminaccess.Roles, object{"userId": staff.ID, "role": v, "reason": "onboarding"}, 200)
	}
	role("finance")
	call(staffToken, "GET", admin+"orders", nil, 200)
	call(staffToken, "GET", admin+"usage", nil, 200)
	call(staffToken, "PUT", admin+"config", object{"version": "1"}, 403)
	call(staffToken, "GET", admin+"users", nil, 403)
	role("ai")
	call(staffToken, "GET", admin+"config", nil, 200)
	call(staffToken, "GET", admin+"orders", nil, 403)
	call(staffToken, "POST", admin+"check", object{"target": "seed"}, 403)
	if v := fmt.Sprint(call(root, "GET", admin+"users?q=sound_m", nil, 200)); !strings.Contains(v, user.ID) {
		t.Fatal(v)
	}
	audit := fmt.Sprint(call(root, "GET", adminaccess.Audit, nil, 200))
	if !strings.Contains(audit, "off@0") || !strings.Contains(audit, "live@1") || strings.Contains(audit, "fixture") {
		t.Fatal("审计不对", audit)
	}

	call(root, "PUT", admin+"config", object{"version": "1", "mode": "off"}, 200)
	quote["configVersion"] = "2"
	before := balance()
	call(member, "POST", sound+"quotes", quote, 403)
	if v := send(member, "POST", sound+"jobs", form.FormDataContentType(), body.Bytes(), 403); code(v) != "closed" || balance() != before {
		t.Fatal("关闭后还能下单", v)
	}
	locked("再次关闭后")
}

// 正式程序接的是真的生成服务：条件里不再缺它，但默认仍然关闭，没填密钥也开不了。
func TestSoundDesignPipelineConnected(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if _, err = app.Auth.EnsureBootstrapAdmin("sound_root", "Test#2026!"); err != nil {
		t.Fatal(err)
	}
	_, root, _ := app.Auth.Login("sound_root", "Test#2026!")
	call := func(method, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, soundgw.AdminPrefix+"config", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+root)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	if v := call("GET", "", 200); strings.Contains(v, `"code":"service"`) || !strings.Contains(v, `"code":"key"`) || !strings.Contains(v, `"mode":"off"`) {
		t.Fatal(v)
	}
	call("PUT", `{"version":"0","mode":"live","confirmLive":true}`, 409)
}
