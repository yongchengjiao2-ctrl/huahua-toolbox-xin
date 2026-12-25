package cut

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 界面连上事件流之前工具就打开了草稿：连上后要补发；界面回应过、太久以前的不再发。
func TestOpenNoticeNotMissed(t *testing.T) {
	e := testEngine(t)
	srv := httptest.NewServer(NewServer(e, "", "").Handler())
	defer srv.Close()
	listen := func() (got bool) {
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/cut/events", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		for s := bufio.NewScanner(resp.Body); s.Scan(); {
			got = got || strings.Contains(s.Text(), `"type":"open"`)
		}
		return
	}
	p, _ := e.CreateProject("工具新建的", "9:16")
	if err := e.openForUI("Codex", p.ID); err != nil {
		t.Fatal(err)
	}
	e.uiOpened() // 界面启动时先打开了自己记得的草稿，这时还没连事件流
	if !listen() {
		t.Fatal("错过的通知没有补发")
	}
	_, off := e.Hub.Subscribe()
	e.uiOpened()
	off()
	if listen() {
		t.Fatal("界面已经回应过，不该再发")
	}
	_ = e.openForUI("Codex", p.ID)
	e.asked.At -= (askFor + time.Second).Milliseconds()
	if listen() {
		t.Fatal("很久以前的不该再发")
	}
}

// 落在不同轨道、时长不同的几步，也不能挤在一起落下：每两次写入之间都要看得出先后。
func TestMCPLandsApartAcrossTracks(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 60)
	e.Settings.Cursors, e.Settings.Pace = 6, 2
	var ops []Op
	for i := range int64(8) {
		at := i * 3 * Second
		ops = append(ops, op("add_overlay", map[string]any{"mediaId": "ma", "startUs": at, "durationUs": Second}),
			op("add_text", map[string]any{"text": "字", "startUs": at, "durationUs": Second}), op("add_marker", map[string]any{"atUs": at}))
	}
	events := watchPlans(t, e)
	if _, _, err := e.doMCPBatch(t.Context(), p.ID, codex, "", ops); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	last, near, n := int64(0), int64(1<<60), 0
	for _, ev := range events() {
		if ev.Type == "mcp.step" {
			if last > 0 {
				near = min(near, ev.At-last)
			}
			last, n = ev.At, n+1
		}
	}
	t.Logf("%d 次写入，最近的两次隔 %d 毫秒", n, near)
	if n != len(ops) || near < 45 {
		t.Fatal("挤在一起落下了")
	}
}
