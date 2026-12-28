package cut

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// formalSources 读出整个 core-engine 里会进正式构建的源码：不看编译标签，所有平台、所有标签的文件都算。
func formalSources(t *testing.T) (*token.FileSet, map[string]*ast.File, map[string]string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	set, files, text := token.NewFileSet(), map[string]*ast.File{}, map[string]string{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(set, path, raw, parser.ParseComments)
		if err != nil {
			return err
		}
		files[rel], text[rel] = f, string(raw)
		return nil
	})
	if err != nil || files["internal/cut/mcp_only.go"] == nil || files["cmd/cut-engine/main.go"] == nil || files["cmd/core-engine/main.go"] == nil {
		t.Fatal("没有读到完整源码", err, len(files))
	}
	return set, files, text
}

// 云端开关只有测试代码能打开：正式源码里出现新的赋值、调用或链接，这里就会失败。
func TestCloudLockCannotBeOpened(t *testing.T) {
	set, files, text := formalSources(t)
	src := func(n ast.Node) string {
		a, b := set.Position(n.Pos()), set.Position(n.End())
		raw, err := os.ReadFile(a.Filename)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw[a.Offset:b.Offset])
	}

	// 1. 常量仍是锁定
	constant := false
	for _, d := range files["internal/cut/mcp_only.go"].Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST && src(g) == "const mcpOnlyRelease = true" {
			constant = true
		}
	}
	if !constant {
		t.Error("mcpOnlyRelease 必须是写死的 true")
	}

	// 2. 每处提到开关的地方都在名单里，多一处都不行
	word := regexp.MustCompile(`\b(cloudFixture|newEngine|MountDevelopment|mountGateway|mcpOnly)\b`)
	want := map[string][]string{
		"cloudFixture": {
			"internal/cut/engine.go: cloudFixture     bool       // 见 cloudLocked：正式构建里恒为 false",
			"internal/cut/engine.go: func newEngine(dataDir, version string, cloudFixture bool) (*Engine, error) {",
			"internal/cut/engine.go: cloudFixture: cloudFixture,",
			"internal/cut/mcp_only.go: // cloudLocked 是所有云端入口的唯一判断。cloudFixture 只有 _test.go 会置真，",
			"internal/cut/mcp_only.go: func (e *Engine) cloudLocked() bool { return mcpOnlyRelease && (e == nil || !e.cloudFixture) }",
		},
		"newEngine": {
			"internal/cut/engine.go: return newEngine(dataDir, version, false)",
			"internal/cut/engine.go: func newEngine(dataDir, version string, cloudFixture bool) (*Engine, error) {",
		},
		"MountDevelopment": {
			"internal/cutgw/mount.go: // MountDevelopment permits local synthetic SFX routes. Never use in production.",
			"internal/cutgw/mount.go: func MountDevelopment(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine) (*Gateway, error) {",
		},
		"mountGateway": {
			"internal/cutgw/mount.go: return mountGateway(mux, dataDir, authSvc, mem, false)",
			"internal/cutgw/mount.go: return mountGateway(mux, dataDir, authSvc, mem, true)",
			"internal/cutgw/mount.go: func mountGateway(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine, mock bool) (*Gateway, error) {",
		},
		"mcpOnly": {
			"internal/cutgw/gateway.go: func (g *Gateway) MCPOnly() bool { return g != nil && g.mcpOnly }",
			"internal/cutgw/gateway.go: mcpOnly    bool",
			"internal/cutgw/mount.go: g.mcpOnly = !mock",
		},
	}
	got := map[string][]string{}
	for name, body := range text {
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(line)
			seen := map[string]bool{}
			for _, m := range word.FindAllString(line, -1) {
				if !seen[m] {
					seen[m] = true
					got[m] = append(got[m], name+": "+line)
				}
			}
		}
	}
	for k, w := range want {
		slices.Sort(w)
		slices.Sort(got[k])
		if !slices.Equal(got[k], w) {
			t.Errorf("%s 出现在名单之外的地方：\n%s\n应为：\n%s", k, strings.Join(got[k], "\n"), strings.Join(w, "\n"))
		}
	}

	// 3. 正式代码不能绕过包边界，也不能自己造一个没锁的引擎或网关
	for name, f := range files {
		if strings.Contains(text[name], "//go:linkname") {
			t.Errorf("%s 用了 go:linkname", name)
		}
		// 每个文件里 cut、cutgw 这两个包叫什么名字
		names := map[string]string{}
		for _, im := range f.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			for _, pkg := range []string{"cut", "cutgw"} {
				if path == "huahua-toolbox/core-engine/internal/"+pkg {
					local := pkg
					if im.Name != nil {
						local = im.Name.Name
					}
					if local == "." {
						t.Errorf("%s 点号导入 %s", name, pkg)
					}
					names[local] = pkg
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := v.X.(*ast.Ident); ok && names[id.Name] == "cutgw" && (v.Sel.Name == "New" || v.Sel.Name == "MountDevelopment") {
					t.Errorf("%s 用了 cutgw.%s，得到的网关不带锁定", name, v.Sel.Name)
				}
			case *ast.CompositeLit:
				if sel, ok := v.Type.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && names[id.Name] == "cutgw" && sel.Sel.Name == "Gateway" {
						t.Errorf("%s 直接构造了网关", name)
					}
				}
			}
			return true
		})
	}
	mounts := regexp.MustCompile(`cutgw\.Mount\b`).FindAllString(text["cmd/core-engine/main.go"], -1)
	if len(mounts) != 1 || !strings.Contains(text["cmd/core-engine/main.go"], "return buildAppWithGateway(cfg, cutgw.Mount)") {
		t.Error("服务端必须用 cutgw.Mount 挂网关")
	}
}

// 正式入口打开的引擎：环境变量、版本号、设置文件、请求参数都打不开云端；源码里登记的每个云端接口都拒绝，也没有任何请求发出去。
func TestCloudLockEveryRoute(t *testing.T) {
	var out atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { out.Add(1) }))
	defer up.Close()
	for k, v := range map[string]string{
		"HUAHUA_CUT_CLOUD_URL": up.URL, "HUAHUA_CUT_CLOUD_TOKEN": "fixture", "HUAHUA_CUT_BILLING": "1", "HUAHUA_CUT_RUNTIME_MANAGED": "1",
		"HUAHUA_CUT_PREVIEW": "1", "HUAHUA_CUT_MCP_ONLY": "0", "MCP_ONLY": "0",
	} {
		t.Setenv(k, v)
	}
	_, _, text := formalSources(t)
	pattern := regexp.MustCompile(`"((?:GET|POST|PUT|PATCH|DELETE) /api/cut/([^"]+))"`)
	open := []string{ // 启动时要读的快照，锁定时回本机内容
		"GET /api/cut/ai/catalog", "GET /api/cut/ai/tasks", "GET /api/cut/ai/tasks/{id}", "GET /api/cut/agent/runs", "GET /api/cut/cloud",
		"GET /api/cut/projects/{id}/chat", "POST /api/cut/projects/{id}/chat/reset", "POST /api/cut/projects/{id}/chat/stop", // 只读写本机的对话记录
	}
	var routes []string
	for name, body := range text {
		if !strings.HasPrefix(name, "internal/cut/") || name == "internal/cut/mcp_only.go" {
			continue
		}
		// agent_api.go 把前缀放在常量里：api("GET "+runs+"/{id}", …)
		if m := regexp.MustCompile(`const runs = "([^"]+)"`).FindStringSubmatch(body); m != nil {
			body = regexp.MustCompile(`"([A-Z]+) "\+runs(?:\+"([^"]*)")?`).ReplaceAllString(body, `"$1 `+m[1]+`$2"`)
		}
		for _, m := range pattern.FindAllStringSubmatch(body, -1) {
			for _, prefix := range []string{"cloud", "agent/", "ai/", "task-", "sfx/jobs", "sfx/requests/", "sfx/quote", "sfx/vision-quote", "sfx/design/quote", "projects/{id}/chat", "projects/{id}/local-edit"} {
				if strings.HasPrefix(m[2], prefix) && !slices.Contains(open, m[1]) && !slices.Contains(routes, m[1]) {
					routes = append(routes, m[1])
				}
			}
		}
	}
	// 智能体的操作由 act(名字, …) 登记
	const step = "POST /api/cut/agent/runs/{id}/"
	routes = slices.DeleteFunc(routes, func(r string) bool { return r == step })
	acts := regexp.MustCompile(`\bact\("([^"]+)",`).FindAllStringSubmatch(text["internal/cut/agent_api.go"], -1)
	if len(acts) == 0 {
		t.Fatal("没有找到智能体的操作列表")
	}
	for _, m := range acts {
		routes = append(routes, step+m[1])
	}
	slices.Sort(routes)
	if len(routes) < 30 || !slices.Contains(routes, "POST /api/cut/agent/runs") {
		t.Fatal("没有找全云端接口", routes)
	}
	for _, version := range []string{"test", "dev", "", cutClientVersion} {
		dir := t.TempDir()
		settings := `{"cloudFixture":true,"CloudFixture":true,"mcpOnly":false,"soundMode":"cloud"}`
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0600); err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(dir, version)
		if err != nil {
			t.Fatal(err)
		}
		if !e.cloudLocked() || !e.AI.e.cloudLocked() || e.GetSettings().SoundMode != "" || !(*Engine)(nil).cloudLocked() || !(&Engine{}).cloudLocked() {
			t.Fatal("正式引擎必须锁定", version)
		}
		for _, c := range []*http.Client{e.AI.client, e.AI.cloudClient} {
			if !reflect.DeepEqual(c.Transport, disabledCutTransport{}) {
				t.Fatal("锁定时不能联网")
			}
		}
		h := NewServer(e, "fixture", "").Handler()
		for _, route := range routes {
			method, path, _ := strings.Cut(route, " ")
			path = regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, "x")
			r := httptest.NewRequest(method, path+"?cloudFixture=true&mcpOnly=false", strings.NewReader(`{"cloudFixture":true}`))
			r.Header.Set("X-Cut-Token", "fixture")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "mcp_only") {
				t.Errorf("%s（版本 %q）没有拒绝：%d %.200s", route, version, w.Code, w.Body.String())
			}
		}
	}
	if out.Load() != 0 {
		t.Error("锁定时向云端发了请求")
	}
	t.Logf("检查了 %d 个云端接口：%s", len(routes), strings.Join(routes, "、"))
}
