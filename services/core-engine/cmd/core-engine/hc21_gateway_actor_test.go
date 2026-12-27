package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/yingce"
)

// HC-21：官方网关按真实操作者计费。走完整的 BuildApp 路由（含登录中间件），上游用内置演练网关并强制计费。

type hc21Env struct {
	t   *testing.T
	srv *httptest.Server
	mgr *yingceSidecarManager
}

func newHC21Env(t *testing.T, mode string) *hc21Env {
	t.Helper()
	t.Setenv("HUAHUA_ENABLE_POINTS_BILLING", "true")
	app, err := BuildApp(AppConfig{Mode: mode, DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	t.Cleanup(srv.Close)
	mgr := currentYingceSidecar()
	if _, err := mgr.yingcePrice.UpdateConfig(yingce.UpdatePricingInput{BillingMode: yingce.BillingModeEnforced}, "test"); err != nil {
		t.Fatal(err)
	}
	return &hc21Env{t: t, srv: srv, mgr: mgr}
}

func (e *hc21Env) account(name string) (id, token string) {
	e.t.Helper()
	if _, err := e.mgr.authSvc.CreateUserByAdmin(name, "Hc21-pass-2026", name, auth.RoleMember); err != nil {
		e.t.Fatal(err)
	}
	u, tok, err := e.mgr.authSvc.Login(name, "Hc21-pass-2026")
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.mgr.memberEngine.AdminGrantUserCredits(u.ID, 1000, 0, "测试发放", "test"); err != nil {
		e.t.Fatal(err)
	}
	return u.ID, tok
}

func (e *hc21Env) balance(uid string) int64 {
	st, _, _, _ := e.mgr.memberEngine.GetState(uid)
	return st.TotalAvailableMicros()
}

func (e *hc21Env) call(method, path, key string, headers map[string]string, body any) (int, map[string]any) {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1/yingce/official-gateway/v1"+path, rd)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Error(err)
		return 0, nil
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (e *hc21Env) as(uid string) map[string]string { return map[string]string{headerActingUser: uid} }

func (e *hc21Env) quote(uid string, body map[string]any) int64 {
	e.t.Helper()
	code, out := e.call(http.MethodPost, "/huahua/quote", e.mgr.gatewaySecret, e.as(uid), body)
	if code != http.StatusOK {
		e.t.Fatalf("quote: %d %v", code, out)
	}
	n, _ := out["payableMicros"].(float64)
	if n <= 0 {
		e.t.Fatalf("quote should charge: %v", out)
	}
	return int64(n)
}

// 两个账号同时用同一把网关 Key 出视频、图片、对话：互不串号，各扣各的。
func TestHC21ConcurrentUsersChargedSeparately(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) {
			e := newHC21Env(t, mode)
			a, _ := e.account("hc21_a")
			b, _ := e.account("hc21_b")
			short := map[string]any{"kind": "video", "model": "doubao-seedance-2.0", "prompt": "海边日出", "duration": 5, "resolution": "720p"}
			long := map[string]any{"kind": "video", "model": "doubao-seedance-2.0", "prompt": "雪山", "duration": 10, "resolution": "1080p"}
			img := map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "小猫", "imageCount": 1}
			chat := map[string]any{"model": "gpt-4.1", "messages": []map[string]any{{"role": "user", "content": "写一句旁白"}}}
			video := func(q map[string]any) map[string]any {
				return map[string]any{"model": q["model"], "prompt": q["prompt"], "duration": q["duration"], "resolution": q["resolution"]}
			}
			const rounds = 4
			wantA := rounds * e.quote(a, short)
			imgPrice := e.quote(b, img)
			textPrice := e.quote(b, map[string]any{"kind": "text", "model": "gpt-4.1", "prompt": "写一句旁白"})
			wantB := rounds * (e.quote(b, long) + imgPrice + textPrice)
			beforeA, beforeB := e.balance(a), e.balance(b)

			var wg sync.WaitGroup
			runVideo := func(uid string, body map[string]any) {
				defer wg.Done()
				code, out := e.call(http.MethodPost, "/videos/generations", e.mgr.gatewaySecret, e.as(uid), body)
				if code != http.StatusOK {
					t.Errorf("%s 提交视频: %d %v", uid, code, out)
					return
				}
				id := fmt.Sprint(out["id"])
				for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
					code, out = e.call(http.MethodGet, "/videos/"+id, e.mgr.gatewaySecret, e.as(uid), nil)
					if code != http.StatusOK {
						t.Errorf("%s 查询自己的视频: %d %v", uid, code, out)
						return
					}
					if out["status"] == "succeeded" {
						return
					}
					if out["status"] == "failed" {
						break
					}
				}
				t.Errorf("%s 视频没有成功: %v", uid, out)
			}
			for i := 0; i < rounds; i++ {
				wg.Add(4)
				go runVideo(a, video(short))
				go runVideo(b, video(long))
				go func() {
					defer wg.Done()
					if code, out := e.call(http.MethodPost, "/images/generations", e.mgr.gatewaySecret, e.as(b), map[string]any{"model": "gpt-image-1", "prompt": "小猫", "n": 1}); code != http.StatusOK {
						t.Errorf("图片: %d %v", code, out)
					}
				}()
				go func() {
					defer wg.Done()
					if code, out := e.call(http.MethodPost, "/chat/completions", e.mgr.gatewaySecret, e.as(b), chat); code != http.StatusOK {
						t.Errorf("对话: %d %v", code, out)
					}
				}()
			}
			wg.Wait()
			if got := beforeA - e.balance(a); got != wantA {
				t.Errorf("A 扣了 %d，应为 %d", got, wantA)
			}
			if got := beforeB - e.balance(b); got != wantB {
				t.Errorf("B 扣了 %d，应为 %d", got, wantB)
			}
		})
	}
}

// 外部请求带 X-Huahua-Acting-User：有登录令牌的只按令牌本人算，没有网关 Key 的不能指定别人。
func TestHC21ForgedActingUserIgnored(t *testing.T) {
	e := newHC21Env(t, "server")
	victim, _ := e.account("hc21_victim")
	attacker, tok := e.account("hc21_attacker")
	img := map[string]any{"model": "gpt-image-1", "prompt": "小猫", "n": 1}
	price := e.quote(victim, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "小猫", "imageCount": 1})
	beforeV, beforeA := e.balance(victim), e.balance(attacker)

	if code, out := e.call(http.MethodPost, "/images/generations", tok, e.as(victim), img); code != http.StatusOK {
		t.Fatalf("登录用户自己生成: %d %v", code, out)
	}
	if e.balance(victim) != beforeV || beforeA-e.balance(attacker) != price {
		t.Fatalf("伪造头生效了：受害者 %d→%d，攻击者 %d→%d", beforeV, e.balance(victim), beforeA, e.balance(attacker))
	}
	if code, out := e.call(http.MethodGet, "/huahua/wallet", tok, e.as(victim), nil); code != http.StatusOK || out["userId"] != attacker {
		t.Fatalf("伪造头读到了别人的钱包: %d %v", code, out)
	}
	for _, key := range []string{"", "hhgw_guess", e.mgr.ssoSecret} {
		if code, _ := e.call(http.MethodPost, "/images/generations", key, e.as(victim), img); code != http.StatusUnauthorized {
			t.Fatalf("key=%q 应当 401，得到 %d", key, code)
		}
	}
	if e.balance(victim) != beforeV {
		t.Fatal("受害者余额变了")
	}
}

// 缺操作者一律拒绝；尤其不能记到最近访问画布的账号上。
func TestHC21MissingActorRejected(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) {
			e := newHC21Env(t, mode)
			a, tok := e.account("hc21_a")
			// A 刚打开过画布（以前会被记成 lastActiveUID）。
			req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/yingce-canvas/api/auth/session", nil)
			req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: tok})
			if res, err := http.DefaultClient.Do(req); err != nil {
				t.Fatal(err)
			} else {
				res.Body.Close()
			}
			before := e.balance(a)
			key := e.mgr.gatewaySecret
			for _, c := range []struct{ method, path string }{
				{http.MethodPost, "/chat/completions"}, {http.MethodPost, "/images/generations"}, {http.MethodPost, "/images/edits"},
				{http.MethodPost, "/videos/generations"}, {http.MethodGet, "/videos/ytask_x"}, {http.MethodPost, "/audio/speech"},
				{http.MethodGet, "/huahua/wallet"}, {http.MethodPost, "/huahua/quote"},
			} {
				code, out := e.call(c.method, c.path, key, nil, map[string]any{"model": "gpt-image-1", "prompt": "x"})
				if code != http.StatusForbidden || !strings.Contains(fmt.Sprint(out), "缺少操作者") {
					t.Errorf("%s %s 应当 403 缺少操作者: %d %v", c.method, c.path, code, out)
				}
			}
			if e.balance(a) != before {
				t.Fatal("缺操作者的请求扣到了 A 头上")
			}
			if code, _ := e.call(http.MethodGet, "/models", key, nil, nil); code != http.StatusOK {
				t.Fatalf("模型列表不需要操作者: %d", code)
			}
			if mode == "server" {
				for _, uid := range []string{"guest-creator", "nobody", "hc21_a"} { // 最后一个是用户名，不是账号 ID
					if code, _ := e.call(http.MethodPost, "/images/generations", key, e.as(uid), map[string]any{"model": "gpt-image-1", "prompt": "x"}); code != http.StatusForbidden {
						t.Errorf("操作者 %q 应当 403: %d", uid, code)
					}
				}
			}
		})
	}
}

// 团队任务扣指定小组的积分池，不动个人余额，也不扣到当前小组；小组额度不足或不是成员时拒绝。
func TestHC21TeamTaskChargesTeamPool(t *testing.T) {
	e := newHC21Env(t, "server")
	leader, _ := e.account("hc21_leader")
	member, _ := e.account("hc21_member")
	outsider, _ := e.account("hc21_outsider")
	newTeam := func(name string) string {
		tm, err := e.mgr.memberEngine.CreateTeam("admin", true, membership.CreateTeamInput{Name: name, LeaderUserID: leader, LeaderName: name, AdminGrantPoints: 500})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.mgr.memberEngine.AddTeamMemberDirect(leader, false, tm.ID, member, "hc21_member", "成员", 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		return tm.ID
	}
	first, second := newTeam("一组"), newTeam("二组")
	pool := func(id string) int64 {
		tm, _, err := e.mgr.memberEngine.GetTeamDetail("admin", true, id)
		if err != nil {
			t.Fatal(err)
		}
		return tm.PoolAvailableMicros
	}
	key := e.mgr.gatewaySecret
	img := map[string]any{"model": "gpt-image-1", "prompt": "小猫", "n": 1}
	before := e.balance(member)
	for _, id := range []string{first, second} {
		h := map[string]string{headerActingUser: member, headerActingTeam: id}
		code, q := e.call(http.MethodPost, "/huahua/quote", key, h, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "小猫", "imageCount": 1})
		if code != http.StatusOK || int64(q["availableMicros"].(float64)) != pool(id) {
			t.Fatalf("团队报价应按该团队的积分池: %d %v", code, q)
		}
		p1, p2 := pool(first), pool(second)
		if code, out := e.call(http.MethodPost, "/images/generations", key, h, img); code != http.StatusOK {
			t.Fatalf("团队生成: %d %v", code, out)
		}
		d1, d2, want := p1-pool(first), p2-pool(second), int64(q["payableMicros"].(float64))
		if (id == first && (d1 != want || d2 != 0)) || (id == second && (d2 != want || d1 != 0)) {
			t.Fatalf("扣错团队：一组 -%d，二组 -%d，应扣 %d", d1, d2, want)
		}
	}
	if e.balance(member) != before {
		t.Fatal("团队任务动了个人余额")
	}
	p := pool(first)
	if code, _ := e.call(http.MethodPost, "/images/generations", key, map[string]string{headerActingUser: outsider, headerActingTeam: first}, img); code == http.StatusOK || pool(first) != p {
		t.Fatalf("非成员不能扣团队积分: %d", code)
	}
}

// ---- 本机模式接云端：令牌必须和账号绑定 ----

type hc21Cloud struct {
	srv      *httptest.Server
	mu       sync.Mutex
	accounts map[string]string // 令牌 → 账号 ID
	asked    int
	charged  []string // 生成请求按令牌归属的账号
	leaked   bool
}

func newHC21Cloud(t *testing.T) *hc21Cloud {
	c := &hc21Cloud{accounts: map[string]string{"tok-a": "u_a", "tok-b": "u_b"}}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if strings.HasPrefix(tok, "hhgw_") || r.Header.Get(headerActingUser) != "" {
			c.leaked = true
		}
		uid := c.accounts[tok]
		if r.URL.Path == "/api/v1/auth/me" {
			c.asked++
		}
		if uid == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "未登录"})
			return
		}
		if r.URL.Path != "/api/v1/auth/me" {
			c.charged = append(c.charged, uid)
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": map[string]any{"id": uid, "username": "name_" + uid, "displayName": uid, "role": "admin"}})
	}))
	t.Cleanup(c.srv.Close)
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", c.srv.URL)
	return c
}

func (e *hc21Env) openCanvas(query string, cookies map[string]string) (uid, role string) {
	r := httptest.NewRequest(http.MethodGet, "/yingce-canvas/api/auth/session"+query, nil)
	for k, v := range cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	uid, _, _, role, _ = e.mgr.resolveHuahuaActor(r)
	e.mgr.rememberUserToken(uid, e.mgr.canvasTokenFromRequest(r)) // 与反代处理一致
	return uid, role
}

func (e *hc21Env) generateAs(uid string) int {
	code, _ := e.call(http.MethodPost, "/images/generations", e.mgr.gatewaySecret, e.as(uid), map[string]any{"model": "gpt-image-1", "prompt": "x"})
	return code
}

func TestHC21LocalForwardUsesActorToken(t *testing.T) {
	cloud := newHC21Cloud(t)
	e := newHC21Env(t, "local")
	for tok, want := range map[string]string{"tok-a": "u_a", "tok-b": "u_b"} {
		if uid, role := e.openCanvas("?hh_token="+tok+"&hh_uid="+want, nil); uid != want || role != "user" {
			t.Fatalf("%s 识别为 %s/%s", tok, uid, role)
		}
	}
	for _, uid := range []string{"u_a", "u_b", "u_a"} {
		if code := e.generateAs(uid); code != http.StatusOK {
			t.Fatalf("%s 生成: %d", uid, code)
		}
	}
	if code := e.generateAs("u_c"); code != http.StatusUnauthorized {
		t.Fatalf("没登录过的账号应当 401: %d", code)
	}
	if got := strings.Join(cloud.charged, ","); got != "u_a,u_b,u_a" || cloud.leaked {
		t.Fatalf("云端按令牌扣的账号 %s，内部密钥外泄=%v", got, cloud.leaked)
	}
	// 同一令牌短时间内只核实一次。
	asked := cloud.asked
	e.openCanvas("", map[string]string{"huahua_canvas_token": "tok-a"})
	if cloud.asked != asked {
		t.Fatal("已核实的令牌不应重复询问云端")
	}
}

// 伪造 hh_uid 不能花别人的积分；令牌与 hh_uid 不一致时，令牌只属于它真正的主人。
func TestHC21ForgedUIDCannotUseStoredToken(t *testing.T) {
	cloud := newHC21Cloud(t)
	e := newHC21Env(t, "local")
	e.openCanvas("?hh_token=tok-a&hh_uid=u_a", nil) // A 已登录，令牌已存

	for name, c := range map[string]struct {
		query   string
		cookies map[string]string
	}{
		"只带 hh_uid":     {"?hh_uid=u_a", nil},
		"只带 uid Cookie": {"", map[string]string{"huahua_canvas_uid": "u_a"}},
		"无效令牌 + hh_uid": {"?hh_uid=u_a&hh_token=forged", nil},
		"自称用户名":         {"?hh_uname=name_u_a", nil},
	} {
		if uid, _ := e.openCanvas(c.query, c.cookies); uid != "" {
			t.Errorf("%s：不应认出身份，得到 %q", name, uid)
		}
	}
	// 完整走一遍反代：401，不进引擎。
	res, err := http.Get(e.srv.URL + "/yingce-canvas/api/wallet?hh_uid=u_a")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("伪造 hh_uid 应当 401: %d", res.StatusCode)
	}
	// B 的令牌配 A 的 hh_uid：身份是 B，A 名下的令牌不变。
	if uid, _ := e.openCanvas("?hh_token=tok-b&hh_uid=u_a", nil); uid != "u_b" {
		t.Fatalf("应以令牌为准，得到 %q", uid)
	}
	if a, b := e.mgr.storedUserToken("u_a"), e.mgr.storedUserToken("u_b"); a != "tok-a" || b != "tok-b" {
		t.Fatalf("令牌存错账号：u_a=%s u_b=%s", a, b)
	}
	e.mgr.rememberUserToken("u_a", "tok-b") // 直接要求存到不一致的账号：不保存
	if e.mgr.storedUserToken("u_a") != "tok-a" {
		t.Fatal("uid 与令牌不一致时不应保存")
	}
	if len(cloud.charged) != 0 {
		t.Fatalf("不应有任何扣费: %v", cloud.charged)
	}
}

func TestHC21TokenClearedOnSwitchAndLogout(t *testing.T) {
	newHC21Cloud(t)
	e := newHC21Env(t, "local")
	send := func(method, path, cookie string) *http.Response {
		req, _ := http.NewRequest(method, e.srv.URL+path, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: cookie})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	e.openCanvas("?hh_token=tok-a", nil)
	send(http.MethodGet, "/yingce-canvas/canvas?hh_token=tok-b", "tok-a") // 同一浏览器切到 B
	if e.mgr.storedUserToken("u_a") != "" || e.generateAs("u_a") != http.StatusUnauthorized {
		t.Fatal("切换账号后 A 的令牌应清掉")
	}
	e.openCanvas("?hh_token=tok-b", nil)
	send(http.MethodPost, canvasLogoutPath, "") // 不带令牌的人清不掉别人的
	if e.mgr.storedUserToken("u_b") != "tok-b" {
		t.Fatal("别人不能清掉 B 的令牌")
	}
	if res := send(http.MethodPost, canvasLogoutPath, "tok-b"); res.StatusCode != http.StatusOK || len(res.Cookies()) != len(canvasSessionCookies) {
		t.Fatalf("退出: %d %v", res.StatusCode, res.Cookies())
	}
	if e.mgr.storedUserToken("u_b") != "" {
		t.Fatal("退出后令牌应清掉")
	}
}

// 云端断网：核实过的令牌（含重启后）仍认本人，没核实过的不认。
func TestHC21CloudIdentitySurvivesOffline(t *testing.T) {
	cloud := newHC21Cloud(t)
	dir := t.TempDir()
	newMgr := func() *yingceSidecarManager {
		return &yingceSidecarManager{mode: "local", dataDir: dir, remoteURL: func() string { return cloud.srv.URL }}
	}
	if _, ok := newMgr().verifyCloudToken(cloud.srv.URL, "tok-a"); !ok {
		t.Fatal("首次核实失败")
	}
	cloud.srv.Close()
	m := newMgr()
	if id, ok := m.verifyCloudToken(cloud.srv.URL, "tok-a"); !ok || id.UserID != "u_a" {
		t.Fatalf("断网重启后应仍认出本人: %+v", id)
	}
	if _, ok := m.verifyCloudToken(cloud.srv.URL, "tok-b"); ok {
		t.Fatal("没核实过的令牌不能认")
	}
	if raw, _ := os.ReadFile(m.cloudIdentityFile()); len(raw) == 0 || bytes.Contains(raw, []byte("tok-a")) {
		t.Fatal("落盘内容不应含令牌原文")
	}
}

// 纯本机：不能自称本机已有账号。
func TestHC21LocalAccountNeedsItsToken(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	e := newHC21Env(t, "local")
	id, tok := e.account("hc21_owner")
	for _, q := range []string{"?hh_uid=" + id, "?hh_uid=x&hh_uname=hc21_owner"} {
		if uid, _ := e.openCanvas(q, nil); uid != "" {
			t.Fatalf("%s 被认成 %q", q, uid)
		}
	}
	if uid, _ := e.openCanvas("?hh_uid="+id+"&hh_token="+tok, nil); uid != id {
		t.Fatalf("本人登录: %q", uid)
	}
}

// 纯本机、没记录云端地址：工具箱「连接云端」模式的令牌向官网核实；核实不了的 hh_uid 一律不认。
func TestHC21UnverifiedUIDRejectedWithoutRemote(t *testing.T) {
	cloud := newHC21Cloud(t)
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	e := newHC21Env(t, "local")
	e.mgr.officialURLs = func() []string { return []string{cloud.srv.URL} }
	if uid, _ := e.openCanvas("?hh_uid=u_a&hh_token=tok-a", nil); uid != "u_a" {
		t.Fatalf("连接云端模式的本人被误伤: %q", uid)
	}
	for _, q := range []string{"?hh_uid=u_a", "?hh_uid=u_a&hh_token=forged", "?hh_uid=nobody", "?hh_uname=someone"} {
		if uid, _ := e.openCanvas(q, nil); uid != "" {
			t.Errorf("%s 不应认出身份: %q", q, uid)
		}
		res, err := http.Get(e.srv.URL + "/yingce-canvas/api/canvas-projects" + q)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s 应当 401: %d", q, res.StatusCode)
		}
	}
	// 没登录任何账号的正常用法不受影响。
	for _, q := range []string{"", "?hh_uid=local-admin&hh_uname=local-admin"} {
		if uid, role := e.openCanvas(q, nil); uid != "local-admin" || role != "user" {
			t.Errorf("%q 本机默认身份: %q %s", q, uid, role)
		}
	}
	// 本机账号的失效令牌不外发给官网。
	id, _ := e.account("hc21_local")
	asked := cloud.asked
	if uid, _ := e.openCanvas("?hh_uid="+id+"&hh_token=expired-local", nil); uid != "" || cloud.asked != asked {
		t.Fatalf("本机账号的失效令牌: uid=%q 外发=%v", uid, cloud.asked != asked)
	}
}
