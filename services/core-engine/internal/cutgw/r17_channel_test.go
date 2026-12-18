package cutgw

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestR17Channel(t *testing.T) {
	e := newEnv(t)
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer func() {
		log.SetOutput(old)
		if strings.Contains(logs.String(), "synthetic-r17") {
			t.Fatal("credential in standard log")
		}
	}()
	const id = "test-reuse"
	var c Channel
	save := func(key, secret string) {
		t.Helper()
		body := map[string]any{}
		b, _ := json.Marshal(c)
		json.Unmarshal(b, &body)
		body["secretKey"] = secret
		body["credential"] = key
		raw := e.admin("PUT", "/admin/channels", body, 200)
		if strings.Contains(string(raw), "synthetic-r17") || json.Unmarshal(raw, &c) != nil || !c.HasSecret || !c.HasKey {
			t.Fatal("invalid protected response")
		}
	}
	cost := int64(25000)
	c = Channel{ID: id, BaseURL: "https://fixture.invalid/v1", Name: "R17", Directory: "manual", Models: []ChannelModel{{ID: "model", Capability: "title", Protocol: "chat", Kind: "text", Reusable: true, CostMicros: &cost, BasePrice: 1, Multiplier: 1}}}
	save("synthetic-r17-api", "synthetic-r17-secret")
	save("synthetic-r17-api2", "synthetic-r17-secret2")
	if c.CredentialVersion != 2 || *c.Models[0].CostMicros != cost {
		t.Fatal("rotation or cost")
	}
	path := filepath.Join(filepath.Dir(e.gw.store.path), "channels.json")
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "synthetic-r17") {
		t.Fatal("clear credential at rest")
	}
	d, _ := readChannels(path)
	if v, err := e.gw.store.open(d.Secrets[id]); err != nil || v != "synthetic-r17-secret2" {
		t.Fatal("bad sealed data")
	}
	for _, cap := range []string{"title", "agent", "vision"} {
		r := Route{ID: "route-" + cap, Capability: cap, ChannelID: c.ID, BaseURL: c.BaseURL, Model: "model", UseChannelKey: true, Kind: KindChat, Unit: UnitCall, Price: 1, Enabled: true}
		if cap == "vision" {
			e.admin("PUT", "/admin/routes", r, 400)
			r.Unit = UnitImage
		}
		e.admin("PUT", "/admin/routes", r, 200)
	}
	c.Name = "renamed-channel"
	save("", "")
	if len(c.Impact) != 3 || c.Name != "renamed-channel" || c.CredentialVersion != 2 {
		t.Fatalf("rename lost references %+v", c.Impact)
	}
	if code, _ := e.gw.channelSave(http.MethodDelete, c, "", false, "", false); code != 409 {
		t.Fatal("referenced deletion")
	}
	c.Disabled = true
	save("", "")
	if !c.Disabled || len(c.Impact) != 3 {
		t.Fatal("disabled references")
	}
	c.Disabled = false
	save("", "")
	for _, path := range []string{"/admin/channels", "/admin/routes", "/admin/route-health", "/ai/catalog"} {
		b := e.admin("GET", path, nil, 200)
		if strings.Contains(string(b), "synthetic-r17") || strings.Contains(string(b), "enc:") {
			t.Fatal(path)
		}
	}
	g := e.gw
	g.opt.Client = &http.Client{Transport: connectorRT(func(r *http.Request) (*http.Response, error) { t.Error("network"); return nil, http.ErrNotSupported })}
	e.admin("POST", healthPath, probeInput{ID: "route-title", Level: "local"}, 200)
	w := httptest.NewRecorder()
	g.channels(w, httptest.NewRequest("PUT", "/", strings.NewReader(`{"id":"bad","directory":"openai","secretKey":"synthetic-r17"}`)), "/channels")
	if w.Code != 400 || strings.Contains(w.Body.String(), "synthetic-r17") {
		t.Fatal("unsafe rejection")
	}
}

func TestR17ChannelBrowser(t *testing.T) {
	if os.Getenv("R17_BROWSER") != "1" {
		t.Skip("Playwright required")
	}
	e := newEnv(t)
	client := http.Client{Transport: connectorRT(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected auth")
		}
		data := ""
		switch r.URL.String() {
		case "https://api.openai.com/v1/models":
			data = `{"data":[{"id":"chat-a"},{"id":"chat-b"}]}`
		case "https://generativelanguage.googleapis.com/v1beta/models":
			data = `{"models":[{"name":"models/gemini-a"},{"name":"models/gemini-b"}]}`
		default:
			return nil, http.ErrNotSupported
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/cut/admin/channels/{id}/test", func(w http.ResponseWriter, r *http.Request) { e.gw.testChannel(w, r, r.PathValue("id"), client) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/test") || strings.HasSuffix(r.URL.Path, "/check") {
			http.Error(w, "blocked", 403)
			return
		}
		e.srv.Config.Handler.ServeHTTP(w, r)
	})
	browser := httptest.NewServer(mux)
	defer browser.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", "-c", `
from playwright.sync_api import sync_playwright,expect
import sys
base=sys.argv[1]
assert base.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
 b=pw.chromium.launch()
 p=b.new_page()
 p.set_default_timeout(3000)
 p.route("**/*",lambda r:r.continue_() if r.request.url.startswith(base+"/") else r.abort())
 p.add_init_script("sessionStorage.setItem('cut.admin.token','admin')")
 p.on("dialog",lambda d:d.accept())
 p.goto(base+"/api/v1/cut/admin-ui/")
 for kind,addr,term in [("OpenAI","https://api.openai.com/v1","chat-"),("Gemini","https://generativelanguage.googleapis.com/v1beta","gemini-")]:
  p.click("#new")
  p.locator("#directories").get_by_text(kind,exact=True).click()
  p.select_option("#baseUrl",addr)
  p.fill("#name",kind+"目录")
  p.click("#save")
  card=p.locator("article").filter(has_text=kind+"目录").first
  card.get_by_role("button",name="拉取模型").click()
  p.fill("#search",term)
  expect(p.locator("#catalog label")).to_have_count(2)
  for cb in p.locator("#catalog input").all():cb.check()
  p.click("#choose");p.click("#save")
  expect(card).to_contain_text("已保存 2 个模型")
 p.click("#all")
 expect(p.locator("#notice")).to_contain_text("已更新 2 个渠道")
 p.route("**/channels/*/test",lambda r:r.fulfill(status=502,json={"error":"synthetic directory failure"}),times=1)
 p.click("#all")
 expect(p.locator("#notice")).to_contain_text("已更新 1 个渠道")
 p.click("#new")
 p.get_by_text("手动录入",exact=True).first.click()
 p.fill("#name","合成渠道")
 p.fill("#customURL","https://fixture.invalid/v1")
 p.fill("#channelKey","synthetic-r17")
 p.fill("#signature","synthetic-r17-secret")
 p.click("#addHeader")
 p.fill("#headers input","Desktop")
 p.click("#pick")
 for name in ["gpt-chat","flash-vision","gpt-image","seedance","tts-demo","seed-audio-1-5"]:
  p.fill("#search",name);p.click("#manual")
 p.click("#choose")
 expect(p.locator("#models .row")).to_have_count(6)
 for path in ["chat/completions","images/generations","videos","audio/speech","contents/generations"]:
  assert path in p.inner_text("#models")
 p.locator("#models button").first.click()
 p.click("#advanced");p.fill("#supplierCost","0.05");p.fill("#temperature","0.4");p.click("#finish")
 p.click("#save")
 expect(p.locator("#edit")).to_be_hidden()
 row=p.locator("article").filter(has_text="合成渠道").first
 expect(row).to_contain_text("已保存 6 个模型")
 line=row.locator(".row").filter(has_text="gpt-chat")
 line.locator("select").select_option("title")
 line.get_by_role("button",name="复用到功能").click()
 expect(p.locator("#routeType")).to_have_value("title")
 expect(p.locator("#routeOn")).not_to_be_checked()
 p.click("#routeSave")
 expect(row.locator(".interface")).to_have_count(1)
 row.get_by_role("button",name="编辑",exact=True).click()
 expect(p.locator("#signature")).to_have_value("")
 expect(p.locator("#channelKey")).to_have_value("")
 p.locator("#models button").first.click();p.click("#advanced")
 expect(p.locator("#supplierCost")).to_have_value("0.05")
 expect(p.locator("#temperature")).to_have_value("0.4")
 b.close()
`, browser.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

func TestR17ChannelSoundModeReuse(t *testing.T) {
	m := ChannelModel{Protocol: "sfx", Capability: "sfx", ModelSpec: ModelSpec{Unit: UnitMinute}, Mode: "text", Reusable: true}
	r := Route{ChannelID: "demo", Capability: "sfx", Kind: KindSFX, Unit: UnitMinute, Mode: "video"}
	if !m.matchesRoute(r) {
		t.Fatal("选定声音模型不能跨模式配置")
	}
	r.Mode = "separate"
	if m.matchesRoute(r) {
		t.Fatal("不可附带开放拆轨")
	}
	r.Mode = "video"
	m.Reusable = false
	if m.matchesRoute(r) {
		t.Fatal("旧模型必须保持严格匹配")
	}
}
