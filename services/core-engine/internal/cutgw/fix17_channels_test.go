package cutgw

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFix17Channels(t *testing.T) {
	if os.Getenv("R17_BROWSER") != "1" {
		t.Skip("set R17_BROWSER=1 for Chromium")
	}
	e := newEnv(t)
	e.gw.opt.Locked = true
	const other = "https://a6api666.top/v1"
	const model = "gpt-6.2-sol"
	cost := int64(30000)
	m := ChannelModel{ID: model, Capability: "copywrite", Protocol: "chat", Kind: "text", BasePrice: 7, Multiplier: 2, CostMicros: &cost}
	e.admin("PUT", "/admin/channels", map[string]any{"id": "demo", "name": "花花剪辑", "directory": "openai", "baseUrl": a6Base, "models": []ChannelModel{m}, "credential": "synthetic-demo"}, 200)
	e.admin("PUT", "/admin/channels", map[string]any{"id": "backup", "name": "备用账号", "directory": "manual", "baseUrl": other, "credential": "synthetic-backup"}, 200)
	e.admin("PUT", "/admin/routes", Route{ID: "cut-689892b8-40ec-4b1a-9927-683706b461e4", ChannelID: "demo", UseChannelKey: true, BaseURL: a6Base, Capability: "copywrite", Kind: KindChat, Model: model, Price: 14, Unit: UnitCall}, 200)
	e.admin("PUT", "/admin/routes", Route{ID: "legacy", Name: "独立旧服务", BaseURL: other, Capability: "title", Kind: KindChat, Model: "legacy001", Price: 1, Unit: UnitCall}, 200)
	before := e.gw.store.Routes()
	mock := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		status, body := 401, ""
		if r.URL.Path == "/api/pricing" {
			status = 200
			body = `{"data":[{"model_name":"gpt-6.2-sol"},{"model_name":"gpt-4o"},{"model_name":"gpt-4o-mini"}]}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	w := httptest.NewRecorder()
	e.gw.testChannel(w, httptest.NewRequest("POST", "/", nil), "demo", mock)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	cmd := exec.Command("python", "-B", "-X", "utf8", "-c", `
import sys,os
from playwright.sync_api import sync_playwright,expect
base=sys.argv[1]
assert base.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
 b=pw.chromium.launch(headless=True)
 p=b.new_page(viewport={"width":1280,"height":800})
 p.set_default_timeout(4000)
 errors=[]; dialogs=[]
 p.on("pageerror",lambda e:errors.append(str(e)))
 p.on("dialog",lambda d:(dialogs.append(d.message),d.accept()))
 def intercept(r):
  url=r.request.url
  if url==base+"/fixture":
   return r.fulfill(content_type="text/html",body='<body style="margin:0"><script>onmessage=e=>{if(e.origin===location.origin)window.msg=e.data}</script><iframe style="border:none;width:100%;height:100%" src="/api/v1/cut/admin-ui/?embed=1"></iframe>')
  if not url.startswith(base+"/") or url.endswith(("/test","/check")) or (r.request.method!="GET" and "/admin/channels" not in url):
   errors.append("unexpected request");return r.abort()
  return r.continue_()
 p.route("**/*",intercept)
 p.add_init_script("sessionStorage.setItem('cut.admin.token','admin')")
 p.goto(base+"/fixture")
 f=p.frames[-1]
 def shot(name):
  if os.getenv("FIX17_DIR"): p.screenshot(path=os.path.join(os.environ["FIX17_DIR"],"05-"+name+".png"))
 a=f.locator("article").filter(has_text="a6api.vip")
 expect(f.locator("article")).to_have_count(2)
 expect(a.locator(".channelName")).to_have_text("A6")
 expect(a).to_contain_text("供应商要求密钥 · 密钥还没验证")
 expect(f.locator("article").filter(has_text="a6api666.top")).to_contain_text("A6 · 备用账号")
 a.locator(".channelName").click()
 expect(a.locator(".row")).to_be_visible()
 assert not any(s in f.inner_text("body") for s in ["401","独立旧服务","legacy001","积分","花花剪辑","服务配置","用途","synthetic-"])
 shot("channels")
 a.get_by_role("button",name="删除",exact=True).click()
 expect(f.locator(".conflict")).to_contain_text("剧集粗剪")
 assert "cut-" not in dialogs[0]+f.inner_text("body")
 shot("conflict")
 f.locator(".conflict button").first.click()
 p.wait_for_function("window.msg?.type==='hh:configure'")
 assert p.evaluate("window.msg")==dict(type="hh:configure",featureId="cut.copywrite",channelId="demo",routeId="cut-689892b8-40ec-4b1a-9927-683706b461e4",modelId="gpt-6.2-sol")
 a.get_by_role("button",name="高级设置").click()
 expect(f.locator("#name")).to_have_value("花花剪辑")
 f.click("#advanced")
 f.fill("#temperature","0.4")
 assert not any(s in f.inner_text("body") for s in ["积分","用途","服务配置","复用到功能"])
 shot("advanced")
 f.click("#finish")
 f.fill("#name","主账号")
 f.click("#pick")
 expect(f.locator("#catalog label")).to_have_count(3)
 for cb in f.locator("#catalog input").all(): cb.check()
 shot("models")
 f.click("#choose")
 f.click("#save")
 expect(a).to_contain_text("A6 · 主账号")
 expect(a).to_contain_text("已保存 3 个模型")
 p.set_viewport_size({"width":390,"height":844})
 assert f.evaluate("document.documentElement.scrollWidth<=window.innerWidth")
 shot("mobile")
 assert f.evaluate("diagnostic({message:'HTTP 401 · 匿名检测需鉴权'})")=="供应商要求密钥 · 密钥还没验证"
 p.route("**/channels/demo/test",lambda r:r.fulfill(status=502,json={"error":"HTTP 401 · 匿名检测需鉴权"}))
 a.get_by_role("button",name="拉取模型").click()
 expect(f.locator("#feedback")).to_have_text("供应商要求密钥 · 密钥还没验证")
 expect(f.locator("#feedback")).to_have_class("hint")
 assert not errors,errors
 b.close()
`, e.srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	d, err := readChannels(filepath.Join(filepath.Dir(e.gw.store.path), "channels.json"))
	if err != nil || len(d.Items) != 2 || !reflect.DeepEqual(before, e.gw.store.Routes()) {
		t.Fatal("lost fixture data")
	}
	for _, c := range d.Items {
		if v, err := e.gw.store.open(d.Keys[c.ID]); err != nil || v != "synthetic-"+c.ID {
			t.Fatal("credential changed")
		}
		if c.ID == "demo" {
			found := false
			for _, saved := range c.Models {
				if saved.ID == model {
					found = saved.BasePrice == 7 && saved.Multiplier == 2 && saved.CostMicros != nil && *saved.CostMicros == cost && saved.Parameters["temperature"] == 0.4
				}
			}
			if !found {
				t.Fatal("lost settings")
			}
		}
	}
}
