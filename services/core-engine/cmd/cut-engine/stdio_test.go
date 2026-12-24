package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
)

// 连着送来的几个修改同时演示、顺序不变；后面的读取看得到全部改完的样子。取消会撤回。
func TestStdioBridge(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	dir := t.TempDir()
	e, err := cut.NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	s := e.GetSettings()
	s.RequirePlanApproval, s.Pace = false, 1
	e.UpdateSettings(s)
	p, _ := e.CreateProject("桥接", "9:16")
	_ = e.SetActive(p.ID)
	_, off := e.Hub.Subscribe()
	defer off()
	srv := httptest.NewServer(cut.NewServer(e, "fixture", "").Handler())
	defer srv.Close()
	b, _ := json.Marshal(cut.EngineInfo{URL: srv.URL, Token: "fixture"})
	if err := os.WriteFile(filepath.Join(dir, "engine.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	in, feed := io.Pipe()
	read, out := io.Pipe()
	over := make(chan int, 1)
	go func() { over <- bridgeStdio(dir, in, out); out.Close() }()
	lines := bufio.NewScanner(read)
	lines.Buffer(nil, 4<<20)
	send := func(id int, method string, params any) {
		m := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			m["id"] = id
		}
		raw, _ := json.Marshal(m)
		fmt.Fprintf(feed, "%s\n", raw)
	}
	tool := func(name string, args any) map[string]any { return map[string]any{"name": name, "arguments": args} }
	start := time.Now()
	go func() {
		send(1, "initialize", map[string]any{"clientInfo": map[string]any{"name": "Codex"}})
		for i := 0; i < 6; i++ {
			send(10+i, "tools/call", tool("add_marker", map[string]any{"atUs": i * 1000000, "label": fmt.Sprint("点", i)}))
		}
		send(20, "tools/call", tool("get_project", map[string]any{}))
	}()
	seen := map[int]string{}
	for len(seen) < 8 && lines.Scan() {
		var m struct{ ID int }
		_ = json.Unmarshal(lines.Bytes(), &m)
		seen[m.ID] = lines.Text()
		if m.ID == 20 && len(seen) != 8 {
			t.Fatal("读取抢在修改前面返回")
		}
	}
	// 一个接一个做要 6×900 毫秒
	if d := time.Since(start); d > 4*time.Second {
		t.Fatal("没有同时演示", d)
	}
	at := -1
	for i := 0; i < 6; i++ {
		k := strings.Index(seen[20], fmt.Sprint("点", i))
		if k < at || k < 0 {
			t.Fatal("丢了或乱了顺序", i, seen[20])
		}
		at = k
	}

	before, _ := e.GetProject(p.ID)
	ops := []any{}
	for i := 0; i < 8; i++ {
		ops = append(ops, map[string]any{"type": "add_text", "args": map[string]any{"text": "撤回", "startUs": i * 4000000}})
	}
	go func() {
		send(30, "tools/call", tool("batch_edit", map[string]any{"ops": ops}))
		time.Sleep(900 * time.Millisecond)
		send(0, "notifications/cancelled", map[string]any{"requestId": 30})
		send(31, "tools/call", tool("get_project", map[string]any{}))
		feed.Close()
	}()
	for lines.Scan() {
		if strings.Contains(lines.Text(), `"id":30`) {
			t.Fatal("取消了还有回复", lines.Text())
		}
		if strings.Contains(lines.Text(), "撤回") {
			t.Fatal("取消后留下了修改")
		}
	}
	if now, _ := e.GetProject(p.ID); now.Rev != before.Rev {
		t.Fatal("取消后留下了修改")
	}
	if code := <-over; code != 0 {
		t.Fatal(code)
	}
}
