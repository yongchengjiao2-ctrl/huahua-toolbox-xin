package petagent

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// HC-27：桌宠的「技能入画布」交给花花画布去放，不写旧协作房间，也不说"已导入"。
func TestHC27PetSkillToCanvas(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/skills/import-canvas", func(http.ResponseWriter, *http.Request) { t.Error("不应再调用旧导入接口") })
	mux.HandleFunc("/api/v1/collab/rooms", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			t.Error("不应再创建旧协作房间")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"rooms": []any{}})
	})
	mux.HandleFunc("/api/v1/skills/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "sk 1" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "skill": map[string]any{"id": "sk 1"}})
	})
	svc := &Service{internalMux: mux}
	out, err := svc.execSkillHub(context.Background(), Actor{UserID: "u"}, map[string]any{"action": "import_canvas", "skillId": "sk 1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ClientCommands) != 1 || out.ClientCommands[0].ToolID != "yingce-collab-canvas" || out.ClientCommands[0].Params["useSkill"] != "sk 1" {
		t.Fatalf("命令不对：%+v", out.ClientCommands)
	}
	if _, err := svc.execSkillHub(context.Background(), Actor{UserID: "u"}, map[string]any{"action": "import_canvas", "skillId": "missing"}); err == nil {
		t.Fatal("技能不存在时应当报错")
	}
	if _, err := svc.execCollabCanvas(context.Background(), Actor{UserID: "u"}, map[string]any{"action": "create_room", "name": "x"}); err != nil {
		t.Fatal(err)
	}
}
