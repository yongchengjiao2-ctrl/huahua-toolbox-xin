package cut

import (
	"encoding/json"
	"strings"
	"testing"
)

// 框选了文件夹再移动：子文件夹和素材跟着走，重名加序号，不能移进自己
func TestMoveFolders(t *testing.T) {
	make := func() *Project {
		return &Project{
			Folders: []string{"乙", "乙/甲", "甲", "甲/早上"},
			Media:   []*Media{{ID: "1", Folder: "甲"}, {ID: "2", Folder: "甲/早上"}, {ID: "3"}},
		}
	}
	move := func(p *Project, a map[string]any) error {
		raw, _ := json.Marshal(a)
		_, err := opMoveMedia(p, raw)
		return err
	}
	p := make()
	if err := move(p, map[string]any{"mediaIds": []string{"3"}, "folders": []string{"甲"}, "folder": "乙"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.Folders, ","); got != "乙,乙/甲,乙/甲 2,乙/甲 2/早上" {
		t.Fatal(got)
	}
	if p.Media[0].Folder != "乙/甲 2" || p.Media[1].Folder != "乙/甲 2/早上" || p.Media[2].Folder != "乙" {
		t.Fatal(p.Media[0].Folder, p.Media[1].Folder, p.Media[2].Folder)
	}
	if err := move(p, map[string]any{"folders": []string{"乙/甲 2"}, "folder": ""}); err != nil || p.Media[1].Folder != "甲 2/早上" {
		t.Fatal(err, p.Media[1].Folder)
	}
	// 已经在那里：不改名
	if err := move(p, map[string]any{"folders": []string{"甲 2"}, "folder": ""}); err != nil || p.Media[1].Folder != "甲 2/早上" {
		t.Fatal(err, p.Media[1].Folder)
	}
	for _, to := range []string{"甲", "甲/早上", "甲/新的"} {
		p = make()
		if move(p, map[string]any{"folders": []string{"甲"}, "folder": to}) == nil || len(p.Folders) != 4 {
			t.Fatal("不该能移进自己", to)
		}
	}
}
