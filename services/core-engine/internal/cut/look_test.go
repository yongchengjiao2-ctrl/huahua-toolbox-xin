package cut

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 片段滤镜的强度：新写入的按数值生效，老数据照旧全强度，改别的项不会让老画面变淡。
func TestLookLevel(t *testing.T) {
	b, id, _ := fxProject(t)
	set := func(grade string) *Grade {
		t.Helper()
		b.do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"grade": json.RawMessage(grade)}})
		return b.clip(id).Grade
	}
	old := func(look string, v float64) { b.clip(id).Grade = &Grade{Look: look, Intensity: v} }
	for _, c := range []struct {
		name, patch string
		before      *Grade
		level       float64
		mix         bool
	}{
		{"新加滤镜", `{"look":"warm","intensity":0.5}`, nil, 0.5, true},
		{"新加滤镜没写强度", `{"look":"warm"}`, nil, 1, true},
		{"老数据拖滑条", `{"intensity":0.5}`, &Grade{Look: "warm", Intensity: 0.8}, 0.5, true},
		{"老数据拖到原来存的数", `{"intensity":0.8}`, &Grade{Look: "warm", Intensity: 0.8}, 0.8, true},
		{"老数据换滤镜", `{"look":"cool"}`, &Grade{Look: "warm", Intensity: 0.8}, 1, true},
		{"新数据换滤镜，强度留着", `{"look":"cool"}`, &Grade{Look: "warm", Intensity: 0.3, LookMix: true}, 0.3, true},
		{"老数据只调曝光", `{"exposure":0.2}`, &Grade{Look: "warm", Intensity: 0.8}, 1, false},
		{"老数据整套写回，只改了曝光", `{"look":"warm","intensity":0.8,"exposure":0.2,"contrast":0}`, &Grade{Look: "warm", Intensity: 0.8}, 1, false},
		{"整套写回时写明按数值", `{"look":"warm","intensity":0.8,"lookMix":true,"exposure":0.2}`, &Grade{Look: "warm", Intensity: 0.8}, 0.8, true},
		{"套用老预设", `{"look":"warm","intensity":0.4,"lookMix":false}`, &Grade{Look: "cool", Intensity: 0.5, LookMix: true}, 1, false},
		{"取消滤镜", `{"look":""}`, &Grade{Look: "warm", Intensity: 0.5, LookMix: true}, 0.5, false},
		{"强度拉到 0", `{"intensity":0}`, &Grade{Look: "warm", Intensity: 0.5, LookMix: true}, 0, true},
	} {
		b.clip(id).Grade = c.before
		g := set(c.patch)
		if g.LookMix != c.mix || (g.Look != "" && lookLevel(g) != c.level) {
			t.Errorf("%s：%+v，强度 %v，应为 %v", c.name, *g, lookLevel(g), c.level)
		}
	}
	// 老数据：滤镜一字不差；新数据：和滤镜条同一套算法
	old("retro", 0.4)
	if g := b.clip(id).Grade; !reflect.DeepEqual(gradeOps(g), lookOps["retro"]) {
		t.Errorf("老数据变了 %v", gradeOps(g))
	}
	g := set(`{"intensity":0.4}`)
	if !reflect.DeepEqual(gradeOps(g), stripOps(g)) || reflect.DeepEqual(gradeOps(g), lookOps["retro"]) {
		t.Errorf("新数据没打折 %v", gradeOps(g))
	}
	// 复合片段里外、复制、分割都带着标记
	c := b.do("create_compound", map[string]any{"clipIds": []string{id}}).ClipIDs[0]
	if in := b.clip(c).Compound.Tracks[0].Clips[0].Grade; !in.LookMix || in.Intensity != 0.4 {
		t.Errorf("复合片段里面 %+v", in)
	}
	b.do("set_clip", map[string]any{"clipId": c, "patch": map[string]any{"grade": map[string]any{"look": "mono", "intensity": 0.5}}})
	if plainOuter(b.clip(c)) || lookLevel(b.clip(c).Grade) != 0.5 {
		t.Error("复合片段外面有滤镜，不能直接摊平")
	}
}
