package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

// 本机模式接云端：网关 Key 不出本机，换成操作者自己的令牌；没有令牌就拒绝。
func TestHC21LocalForwardUsesActorToken(t *testing.T) {
	mgr := &yingceSidecarManager{mode: "local", gatewaySecret: "hhgw_x"}
	globalYingceSidecarMu.Lock()
	old := globalYingceSidecar
	globalYingceSidecar = mgr
	globalYingceSidecarMu.Unlock()
	t.Cleanup(func() {
		globalYingceSidecarMu.Lock()
		globalYingceSidecar = old
		globalYingceSidecarMu.Unlock()
	})
	mgr.rememberUserToken("u_a", "tok-a")
	mgr.rememberUserToken("u_b", "tok-b")
	for uid, want := range map[string]string{"u_a": "tok-a", "u_b": "tok-b", "u_c": ""} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Header.Set("Authorization", "Bearer hhgw_x")
		r.Header.Set(headerActingUser, uid)
		c, ok := authenticateYingceInternalGateway(r)
		if !ok || c.userID != uid || c.userToken != want {
			t.Fatalf("%s: ok=%v %+v", uid, ok, c)
		}
	}
}
