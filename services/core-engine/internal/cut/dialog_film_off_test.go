package cut

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 下架后直接发指令也要被拒绝，时间线不动；其他 Skill 不受影响。
func TestDialogFilmDelisted(t *testing.T) {
	e, p := twoDialogClips(t)
	film := `,"film":{"comic":{"enabled":false}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("下架后仍调用了模型")
		}
		io.WriteString(w, `{"ready":true,"model":"fixture"`+film+`}`)
	}))
	t.Cleanup(srv.Close)
	raw, _ := json.Marshal(map[string]any{"mode": "remote", "url": srv.URL, "token": "stub-studio", "user": map[string]string{"username": "studio"}})
	if err := os.WriteFile(e.AI.toolboxSessionPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := timelineHash(p)
	for _, text := range []string{"漫剧一键成片", "帮我执行漫剧一键成片！", "漫剧成片（中英双语）"} {
		msg := studioTurn(t, e, p, text)
		if !strings.Contains(msg.Error, "已下架") || msg.PlanID != "" {
			t.Fatalf("%s 没有被拒绝：%+v", text, msg)
		}
	}
	if now, _ := e.GetProject(p.ID); timelineHash(now) != before {
		t.Fatal("时间线被改了")
	}
	if msg := studioTurn(t, e, p, "电商一键成片\n配乐：保留原声"); strings.Contains(msg.Error, "下架") {
		t.Fatal("电商成片被一起下架")
	}
	film = ""
	if msg := studioTurn(t, e, p, "漫剧一键成片"); strings.Contains(msg.Error, "下架") {
		t.Fatal("旧服务器没有 film 字段时应按上架处理")
	}
}
