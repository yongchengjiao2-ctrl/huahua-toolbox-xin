package cutgw

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHH59LocalHealth(t *testing.T) {
	e := newEnv(t)
	w := &testTrialWallet{}
	e.gw.opt.Billing = w
	e.gw.opt.Client = &http.Client{Transport: connectorRT(func(*http.Request) (*http.Response, error) {
		t.Error("local check attempted network")
		return nil, fmt.Errorf("blocked")
	})}
	r := Route{ID: "custom", Model: "test", Kind: KindChat, Capability: "title", Unit: UnitCall, Price: 1, BaseURL: "https://custom.invalid/v1", APIKey: "synthetic-only"}
	e.admin("PUT", "/admin/routes", r, 200)
	file := filepath.Join(filepath.Dir(e.gw.store.path), "channels.json")
	d, err := readChannels(file)
	if err != nil {
		t.Fatal(err)
	}
	d.Workflows = []Workflow{{FeatureID: "cut.title", PlanID: "primary", Steps: []WorkflowStep{{ID: "one", Primary: StepTarget{RouteID: r.ID}}}}, {FeatureID: "cut.agent", PlanID: "secondary", Steps: []WorkflowStep{{ID: "two", Backup: &StepTarget{RouteID: r.ID}}}}}
	if err := saveChannels(file, d); err != nil {
		t.Fatal(err)
	}
	check := func(id string) healthRow {
		raw := e.admin("POST", healthPath, probeInput{ID: id, Level: "local"}, 200)
		var h healthRow
		if json.Unmarshal(raw, &h) != nil || strings.Contains(string(raw), "synthetic-only") || h.Enabled || h.Supported || h.CanAuth || !h.CheckedAt.IsZero() || h.Ticket != "" || h.Permission != "未检测" || h.Protocol != "未实测" {
			t.Fatal(string(raw))
		}
		return h
	}
	h := check(r.ID)
	if len(h.References) != 2 || len(h.Issues) != 0 || !strings.Contains(h.TrialBlock, "停用") {
		t.Fatal(h)
	}
	for _, level := range []string{"directory", "permission", "trial"} {
		e.admin("POST", healthPath, probeInput{ID: r.ID, Level: level, Confirmed: true}, 400)
	}
	e.gw.opt.Locked = true
	r.ID = "missing"
	r.APIKey = ""
	r.Model = ""
	r.Capability = "tts"
	e.admin("PUT", "/admin/routes", r, 200)
	h = check(r.ID)
	if !h.Locked || len(h.Issues) < 3 || h.Credential != "未配置密钥" || w.reserved != 0 {
		t.Fatal(h, w)
	}
}

func TestHH59ChannelCheck(t *testing.T) {
	g := draftGateway(t)
	calls := 0
	client := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.openai.com/v1/models" || r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Body != nil {
			t.Fatal("unexpected outbound request")
		}
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("private-body"))}, nil
	})}
	for i, base := range []string{"https://127.0.0.1/v1", "https://api.openai.com.evil.invalid/v1", "https://api.openai.com/v1"} {
		id := fmt.Sprintf("manual-%d", i)
		raw := fmt.Sprintf(`{"id":%q,"name":"mock","baseUrl":%q,"directory":"manual","models":[]}`, id, base)
		if i == 0 {
			// New private channels are rejected. Existing data must still load
			// without permitting a network probe.
			if w := draftRequest(g, "PUT", "/channels", raw); w.Code != 400 {
				t.Fatal(w.Body)
			}
			var legacy Channel
			if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
				t.Fatal(err)
			}
			legacy.Rev = 1
			if err := saveChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"), channelFile{Items: []Channel{legacy}}); err != nil {
				t.Fatal(err)
			}
		} else if w := draftRequest(g, "PUT", "/channels", raw); w.Code != 200 {
			t.Fatal(w.Body)
		}
		w := httptest.NewRecorder()
		g.testChannel(w, httptest.NewRequest("POST", "/", nil), id, client)
		var h channelCheck
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &h) != nil || h.OK || h.Authenticated || h.InferenceTested || strings.Contains(w.Body.String(), "private-body") {
			t.Fatal(w.Body)
		}
		if i < 2 && (calls != 0 || !strings.Contains(h.Endpoint, "未发送请求")) || i == 2 && (calls != 1 || !strings.Contains(h.Endpoint, "401")) {
			t.Fatal(h, calls)
		}
	}
}

// Set HH59_BROWSER=1 to exercise the embedded page against a temporary gateway.
func TestHH59Browser(t *testing.T) {
	if os.Getenv("HH59_BROWSER") != "1" {
		t.Skip("requires python and Playwright Chromium")
	}
	e := newEnv(t)
	for _, r := range e.gw.store.Routes() {
		if err := e.gw.store.Delete(r.ID); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 10; i++ {
		e.admin("PUT", "/admin/routes", Route{ID: fmt.Sprintf("custom-%d", i), Name: fmt.Sprintf("测试接口%d", i), Model: fmt.Sprintf("model-%d", i), Kind: KindChat, Capability: "title", Unit: UnitCall, Price: 1, BaseURL: "https://example.invalid/v1"}, 200)
	}
	e.admin("PUT", "/admin/channels", Channel{ID: "demo", Name: "A6", Directory: "openai", BaseURL: a6Base}, 200)
	mock := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		status, body := 401, ""
		if r.URL.Path == "/api/pricing" {
			status = 200
			body = `{"data":[{"model_name":"demo"}]}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	w := httptest.NewRecorder()
	e.gw.testChannel(w, httptest.NewRequest("POST", "/", nil), "demo", mock)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	cmd := exec.Command("python", "-X", "utf8", "-c", `
import sys
from playwright.sync_api import sync_playwright,expect
base=sys.argv[1]
assert base.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
 b=pw.chromium.launch(headless=True)
 p=b.new_page(viewport={"width":1360,"height":960})
 p.set_default_timeout(4000)
 errors=[]
 p.on("pageerror",lambda err:errors.append(str(err)))
 p.on("dialog",lambda d:d.accept())
 p.route("**/*",lambda route:route.continue_() if route.request.url.startswith(base+"/") else route.abort())
 p.add_init_script("sessionStorage.setItem('cut.admin.token','admin')")
 def button(name):return p.get_by_role("button",name=name,exact=True)
 for tail in ("","?view=cut","#cut"):
  p.goto(base+"/api/v1/cut/admin-ui/"+tail)
  expect(p.locator("article")).to_have_count(11)
  expect(p.locator("h1")).to_have_text("接口库")
  expect(p.locator("article").first).to_contain_text("401")
  expect(p.locator("article").first).to_contain_text("未配置密钥")
  assert "Skill" not in p.locator("body").inner_text()
  assert not errors,errors
 p.get_by_role("searchbox").fill("model-10")
 expect(p.locator("article:visible")).to_have_count(1)
 button("检测").click()
 button("本地校验").click()
 expect(p.locator("article:visible summary")).to_contain_text("未外连")
 expect(button("免费探测")).to_have_count(0)
 button("编辑接口").click()
 p.fill("#routeName","修改后")
 p.fill("#routeSecret","synthetic-only")
 p.check("#routeOn")
 p.click("#routeSave")
 expect(p.locator("article:visible")).to_contain_text("已启用")
 expect(p.locator("article:visible")).to_contain_text("修改后")
 button("编辑接口").click()
 expect(p.locator("#routeSecret")).to_have_value("")
 p.uncheck("#routeOn")
 p.click("#routeSave")
 expect(p.locator("article:visible")).to_contain_text("已停用")
 button("删除").click()
 expect(p.locator("article")).to_have_count(10)
 p.get_by_role("searchbox").fill("")
 button("新增接口").click()
 for key,value in dict(routeId="new-demo",routeName="新增模拟",routeModel="model-11",routeURL="https://example.invalid/v1",routePrice="1").items():p.fill("#"+key,value)
 p.click("#routeSave")
 expect(p.locator("article")).to_have_count(11)
 assert not errors,errors
 for width in [1360,390]:
  p.set_viewport_size({"width":width,"height":910})
  assert p.evaluate("document.documentElement.scrollWidth<=window.innerWidth"),width
 p.goto(base+"/api/v1/cut/admin-ui/?view=bills#bills")
 expect(p.locator("h1")).to_have_text("经营账单")
 expect(button("新增渠道")).to_have_count(0)
 assert not errors,errors
 b.close()
`, e.srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
