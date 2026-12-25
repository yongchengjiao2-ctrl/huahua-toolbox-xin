package cut

import (
	"encoding/json"
	"testing"
)

// 计划里打标记也要随补丁发给界面：版本一断档，界面就得整份重读，后面几段会一次全冒出来。
func TestTrackPatchCarriesMarkers(t *testing.T) {
	prev := &Project{ID: "p", Rev: 1, Markers: []*Marker{}}
	next := &Project{ID: "p", Rev: 2, Markers: []*Marker{{ID: "k1", AtUs: 5}}}
	patch := trackPatch(prev, next)
	if patch == nil || patch.Markers == nil || len(*patch.Markers) != 1 || patch.Base != 1 {
		t.Fatalf("打标记要有补丁：%+v", patch)
	}
	// 删光标记也要带上空的一份，不能省掉
	raw, _ := json.Marshal(trackPatch(next, &Project{ID: "p", Rev: 3}))
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil || string(got["markers"]) != "[]" {
		t.Fatalf("删光标记：%s", raw)
	}
	if p := trackPatch(prev, &Project{ID: "p", Rev: 2}); p == nil || p.Markers != nil {
		t.Fatalf("标记没变就不带：%+v", p)
	}
	if trackPatch(prev, &Project{ID: "p", Name: "改名", Rev: 2}) != nil {
		t.Fatal("改别的仍然整份重读")
	}
}
