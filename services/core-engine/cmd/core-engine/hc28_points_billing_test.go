package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/billingpolicy"
	"huahua-toolbox/core-engine/internal/yingce"
)

// HC-28 · 站长后台积分收费开关。

type hc28App struct {
	t   *testing.T
	app *AppComponents
	srv *httptest.Server
}

func newHC28App(t *testing.T, mode, dir string, envFree bool) *hc28App {
	t.Helper()
	app, err := BuildApp(AppConfig{Mode: mode, DataDir: dir, AnchorDir: filepath.Join(dir, "anchor"), PublicURL: "https://test.invalid", FirstMonthFreeNoPoints: envFree})
	if err != nil {
		t.Fatal(err)
	}
	h := &hc28App{t: t, app: app, srv: httptest.NewServer(app.Handler)}
	t.Cleanup(h.close)
	return h
}

func (h *hc28App) close() {
	if h.srv != nil {
		h.srv.Close()
		h.app.Shutdown()
		h.srv = nil
	}
}

func (h *hc28App) call(method, path, token, body string) (int, map[string]any) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Reason", "maintenance")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func (h *hc28App) member(name string, role auth.Role) (id, token string) {
	h.t.Helper()
	if _, err := h.app.Auth.CreateUserByAdmin(name, "Hc28-pass-2026", name, role); err != nil {
		h.t.Fatal(err)
	}
	u, tok, err := h.app.Auth.Login(name, "Hc28-pass-2026")
	if err != nil {
		h.t.Fatal(err)
	}
	h.app.Membership.EnsureUserAccount(u.ID, name)
	return u.ID, tok
}

// expect 核对会员、授权、权益三处以及对外的功能目录都和开关一致。
func (h *hc28App) expect(billing bool) {
	h.t.Helper()
	m, l, e := h.app.Membership.FirstMonthFreeNoPoints(), h.app.Licensing.FirstMonthFreeNoPoints(), h.app.Entitlement.FirstMonthFreeNoPoints()
	if m == billing || l == billing || e == billing {
		h.t.Fatalf("开关 %v，会员免扣 %v、授权 %v、权益 %v", billing, m, l, e)
	}
	s := h.app.Entitlement.GetPublicCatalogPolicy().Summary
	if (s.PaidCount == 0) == billing {
		h.t.Fatalf("开关 %v，功能目录 %+v", billing, s)
	}
}

func TestHC28SwitchPermissionPersistAudit(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
			dir := t.TempDir()
			h := newHC28App(t, mode, dir, true)
			root, _ := h.member("hc28_root", auth.RoleAdmin)
			_, rootTok, _ := h.app.Auth.Login("hc28_root", "Hc28-pass-2026")
			finance, financeTok := h.member("hc28_finance", auth.RoleMember)
			_, memberTok := h.member("hc28_member", auth.RoleMember)
			if code, out := h.call("PUT", adminaccess.Roles, rootTok, `{"userId":"`+finance+`","role":"finance","reason":"onboarding"}`); code != 200 {
				t.Fatalf("分配财务岗位 %d %v", code, out)
			}
			const p = adminaccess.PointsBilling
			on := `{"enabled":true,"rev":0,"confirm":true}`

			// 默认不收费，由环境变量决定
			code, st := h.call("GET", p, rootTok, "")
			if code != 200 || st["enabled"] != false || st["source"] != billingpolicy.SourceEnv || st["canEdit"] != true || st["mode"] != mode {
				t.Fatalf("初始 %d %v", code, st)
			}
			h.expect(false)

			// 权限：未登录、伪造身份头、普通账号、财务岗位都不能切换；财务可以看
			for who, tok := range map[string]string{"未登录": "", "假令牌": "x.y.z", "普通账号": memberTok, "财务": financeTok} {
				if code, _ = h.call("PUT", p, tok, on); code != 401 && code != 403 {
					t.Fatalf("%s 切换得到 %d", who, code)
				}
			}
			if code, _ = h.call("GET", p, memberTok, ""); code != 403 {
				t.Fatalf("普通账号读取 %d", code)
			}
			if code, st = h.call("GET", p, financeTok, ""); code != 200 || st["canEdit"] != false {
				t.Fatalf("财务读取 %d %v", code, st)
			}
			// 参数：必须写明状态、版本并确认
			for _, body := range []string{``, `{}`, `{"enabled":true,"rev":0}`, `{"rev":0,"confirm":true}`, `{"enabled":true,"confirm":true}`, `{"enabled":true,"rev":0,"confirm":true,"x":1}`} {
				if code, _ = h.call("PUT", p, rootTok, body); code != 400 {
					t.Fatalf("%q 得到 %d", body, code)
				}
			}
			if code, _ = h.call("POST", p, rootTok, on); code != 405 {
				t.Fatalf("POST %d", code)
			}
			h.expect(false)

			if code, st = h.call("PUT", p, rootTok, on); code != 200 || st["enabled"] != true || st["source"] != billingpolicy.SourceAdmin || st["updatedBy"] != root {
				t.Fatalf("打开 %d %v", code, st)
			}
			h.expect(true)
			if code, _ = h.call("PUT", p, rootTok, `{"enabled":false,"rev":0,"confirm":true}`); code != 409 {
				t.Fatalf("旧页面切换应 409，得到 %d", code)
			}
			h.expect(true)

			// 审计：成功的一条带前后状态；财务越权也有记录
			raw := func() string {
				req, _ := http.NewRequest("GET", h.srv.URL+adminaccess.Audit+"?page=1&pageSize=50", nil)
				req.Header.Set("Authorization", "Bearer "+rootTok)
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				b, _ := io.ReadAll(res.Body)
				return string(b)
			}()
			var log struct {
				Items []adminaccess.Entry `json:"items"`
			}
			if err := json.Unmarshal([]byte(raw), &log); err != nil {
				t.Fatal(err)
			}
			var switched, denied int
			for _, e := range log.Items {
				if e.Action != "PUT "+p {
					continue
				}
				if e.Status == 200 && e.Actor == root && e.Diff.Before == "积分收费：关" && e.Diff.After == "积分收费：开" {
					switched++
				}
				if e.Status == 403 && e.Actor == finance {
					denied++
				}
			}
			if switched != 1 || denied != 1 {
				t.Fatalf("审计 switched=%d denied=%d\n%s", switched, denied, raw)
			}

			// 重启：保持打开；环境变量不再起作用，两个方向都试
			h.close()
			h = newHC28App(t, mode, dir, true)
			h.expect(true)
			code, st = h.call("GET", p, rootTok, "")
			if code != 200 || st["enabled"] != true || st["envEnabled"] != false || st["rev"] != float64(1) {
				t.Fatalf("重启后 %d %v", code, st)
			}
			if code, _ = h.call("PUT", p, rootTok, `{"enabled":false,"rev":1,"confirm":true}`); code != 200 {
				t.Fatalf("关闭 %d", code)
			}
			h.expect(false)
			h.close()
			h = newHC28App(t, mode, dir, false)
			h.expect(false)
		})
	}
}

// 切换后画布下一次报价、余额提示、扣费立即跟上，不用重启或重新同步引擎。
func TestHC28GatewayFollowsAdminSwitch(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
			h := newHC28App(t, mode, t.TempDir(), true)
			mgr := currentYingceSidecar()
			if _, err := mgr.yingcePrice.UpdateConfig(yingce.UpdatePricingInput{BillingMode: yingce.BillingModeEnforced}, "test"); err != nil {
				t.Fatal(err)
			}
			_, rootTok := h.member("hc28_root", auth.RoleAdmin)
			uid, tok := h.member("hc28_painter", auth.RoleMember)
			const gw = "/api/v1/yingce/official-gateway/v1"
			for rev, billing := range []bool{true, false, true} {
				body, _ := json.Marshal(map[string]any{"enabled": billing, "rev": rev, "confirm": true})
				if code, out := h.call("PUT", adminaccess.PointsBilling, rootTok, string(body)); code != 200 {
					t.Fatalf("%d %v", code, out)
				}
				if billing {
					// 刚打开收费、用户还没确认：不生成、不扣
					hold, _, _, _ := h.app.Membership.GetState(uid)
					if code, out := h.call("POST", gw+"/images/generations", tok, `{"model":"gpt-image-1","prompt":"猫"}`); code != 409 {
						t.Fatalf("确认前应拒绝: %d %v", code, out)
					}
					if now, _, _, _ := h.app.Membership.GetState(uid); now.TotalAvailableMicros() != hold.TotalAvailableMicros() || now.ReservedMicros != 0 {
						t.Fatal("拒绝时不应扣积分")
					}
					_, state := h.call("GET", gw+"/huahua/price-state", tok, "")
					ack, _ := json.Marshal(map[string]any{"epoch": state["epoch"]})
					if code, out := h.call("POST", gw+"/huahua/price-ack", tok, string(ack)); code != 200 {
						t.Fatalf("%d %v", code, out)
					}
				}
				before, _, _, _ := h.app.Membership.GetState(uid)
				_, quote := h.call("POST", gw+"/huahua/quote", tok, `{"kind":"image","model":"gpt-image-1","prompt":"猫"}`)
				_, estimate := h.call("POST", "/api/v1/yingce/pricing/estimate", tok, `{"nodeKind":"image","selectedModel":"gpt-image-1","prompt":"猫"}`)
				_, wallet := h.call("GET", gw+"/huahua/wallet", tok, "")
				code, out := h.call("POST", gw+"/images/generations", tok, `{"model":"gpt-image-1","prompt":"猫"}`)
				if code != 200 {
					t.Fatalf("%d %v", code, out)
				}
				after, _, _, _ := h.app.Membership.GetState(uid)
				paid := float64(before.TotalAvailableMicros() - after.TotalAvailableMicros())
				if (paid > 0) != billing || quote["payableMicros"] != paid || estimate["quote"].(map[string]any)["payableMicros"] != paid || wallet["billingEnabled"] != billing || after.ReservedMicros != 0 {
					t.Fatalf("开关 %v：扣 %v，报价 %v，估价 %v，余额提示 %v", billing, paid, quote["payableMicros"], estimate["quote"], wallet["billingEnabled"])
				}
			}
		})
	}
}

// 本机关掉收费，不影响云端：画布请求转给云端，由云端的开关决定。
func TestHC28LocalSwitchCannotTouchCloud(t *testing.T) {
	// 两个应用同时存在：先建云端，再建本机
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	cloud := newHC28App(t, "server", t.TempDir(), false)
	if _, err := currentYingceSidecar().yingcePrice.UpdateConfig(yingce.UpdatePricingInput{BillingMode: yingce.BillingModeEnforced}, "test"); err != nil {
		t.Fatal(err)
	}
	uid, cloudTok := cloud.member("hc28_buyer", auth.RoleMember)
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", cloud.srv.URL)
	local := newHC28App(t, "local", t.TempDir(), true)
	_, localRoot := local.member("hc28_pc_owner", auth.RoleAdmin)
	code, st := local.call("PUT", adminaccess.PointsBilling, localRoot, `{"enabled":false,"rev":0,"confirm":true}`)
	if code != 200 || st["cloudServer"] != cloud.srv.URL || st["mode"] != "local" {
		t.Fatalf("%d %v", code, st)
	}
	local.expect(false)
	cloud.expect(true)
	// 本机的站长令牌拿到云端没用；云端普通账号也切不了
	for _, tok := range []string{localRoot, cloudTok} {
		if code, _ = cloud.call("PUT", adminaccess.PointsBilling, tok, `{"enabled":false,"rev":0,"confirm":true}`); code != 401 && code != 403 {
			t.Fatalf("云端切换得到 %d", code)
		}
	}
	const gw = "/api/v1/yingce/official-gateway/v1"
	before, _, _, _ := cloud.app.Membership.GetState(uid)
	_, wallet := local.call("GET", gw+"/huahua/wallet", cloudTok, "")
	_, quote := local.call("POST", gw+"/huahua/quote", cloudTok, `{"kind":"image","model":"gpt-image-1","prompt":"猫"}`)
	code, out := local.call("POST", gw+"/images/generations", cloudTok, `{"model":"gpt-image-1","prompt":"猫"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	req, _ := http.NewRequest("POST", local.srv.URL+gw+"/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"猫"}`))
	req.Header.Set("Authorization", "Bearer "+cloudTok)
	req.Header.Set(yingce.HeaderMaxCharge, "0")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusConflict {
		t.Fatalf("本机要把用户看到的价格转给云端: %v %v", res, err)
	}
	after, _, _, _ := cloud.app.Membership.GetState(uid)
	paid := float64(before.TotalAvailableMicros() - after.TotalAvailableMicros())
	if paid <= 0 || quote["payableMicros"] != paid || wallet["billingEnabled"] != true {
		t.Fatalf("云端应照常收费：扣 %v 报价 %v 钱包 %v", paid, quote, wallet["billingEnabled"])
	}
	cloud.expect(true)
}

// 素材解析始终免费：开着收费解析，余额、流水、冻结都不变；余额为 0 也能用。
func TestHC28MaterialParsingAlwaysFree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the fake downloader")
	}
	fake := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho '{\"title\":\"短剧\",\"webpage_url\":\"https://www.douyin.com/video/1\",\"duration\":61}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HUAHUA_YTDLP", fake)
			h := newHC28App(t, mode, t.TempDir(), false)
			h.expect(true)
			uid, tok := h.member("hc28_parser", auth.RoleMember)
			// 先把余额花光
			st, _, _, _ := h.app.Membership.GetState(uid)
			if all := st.TotalAvailableMicros(); all > 0 {
				res, err := h.app.Membership.ReserveCredits(uid, "image_gen", "drain", all)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err = h.app.Membership.SettleReservation(res.ID, res.ReservedMicros); err != nil {
					t.Fatal(err)
				}
			}
			_, _, before, _ := h.app.Membership.GetState(uid)
			code, out := h.call("POST", "/api/v1/creation/video/scan", tok, `{"urls":["https://www.douyin.com/video/1"]}`)
			if eps, _ := out["episodes"].([]any); code != 200 || len(eps) != 1 {
				t.Fatalf("解析 %d %v", code, out)
			}
			after, _, ledgers, _ := h.app.Membership.GetState(uid)
			if len(ledgers) != len(before) || after.ReservedMicros != 0 {
				t.Fatalf("解析动了账本：%d→%d 条，%+v", len(before), len(ledgers), after)
			}
			for _, item := range h.app.Membership.GetScenePricingList() {
				if strings.Contains(item.Label+item.Description, "解析") {
					t.Fatalf("素材解析不应有积分单价：%+v", item)
				}
			}
		})
	}
}
