package cut

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPresetsSaved(t *testing.T) {
	e := testEngine(t)
	if l, err := e.Presets(); err != nil || len(l) != 0 {
		t.Fatalf("一开始是空的：%v %v", l, err)
	}
	part := map[string]json.RawMessage{"grade": json.RawMessage(`{"grade":{"look":"film"}}`)}
	if _, err := e.SavePresets([]Preset{{ID: "a", Name: " 胶片感 ", DurationUs: 6 * Second, Parts: part}, {ID: "b", Name: "二", Parts: part}}); err != nil {
		t.Fatal(err)
	}
	if l, err := e.Presets(); err != nil || len(l) != 2 || l[0].Name != "胶片感" || l[0].DurationUs != 6*Second || l[1].DurationUs != 0 || l[1].ID != "b" {
		t.Fatalf("读回来不对：%v %v", l, err)
	}
	for what, l := range map[string][]Preset{"没名字": {{ID: "a", Parts: part}}, "空的": {{ID: "a", Name: "x"}}, "编号重复": {{ID: "a", Name: "x", Parts: part}, {ID: "a", Name: "y", Parts: part}}, "坏内容": {{ID: "a", Name: "x", Parts: map[string]json.RawMessage{"grade": json.RawMessage(`3`)}}}} {
		if _, err := e.SavePresets(l); err == nil {
			t.Errorf("%s：应报错", what)
		}
	}
	// 文件坏了：不能当成没有，更不能覆盖
	if err := os.WriteFile(e.presetsPath(), []byte("{坏"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SavePresets(nil); err == nil {
		t.Error("坏文件不能被覆盖")
	}
	if b, _ := os.ReadFile(e.presetsPath()); string(b) != "{坏" {
		t.Error("坏文件被动过")
	}
}
