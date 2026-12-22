package cut

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s：得到 %.6f，期望 %.6f", what, got, want)
	}
}

func rampClip(preset string, durUs int64) *Clip {
	pts := normRampPoints(&SpeedRamp{Preset: preset})
	return &Clip{ID: "c1", MediaID: "m1", Kind: "video", InUs: 2 * Second, DurationUs: durUs, Speed: rampArea(pts), Volume: 1,
		Ramp: &SpeedRamp{Preset: preset, Points: pts}, Transform: defaultTransform()}
}

func TestRampMath(t *testing.T) {
	pts := []RampPoint{{0, 1}, {1, 3}}
	near(t, "面积", rampArea(pts), 2, 1e-12)
	near(t, "半程积分", rampIntegral(pts, 0.5), 0.5*(1+2)/2, 1e-12)
	near(t, "延伸", rampIntegral(pts, 1.5), 2+0.5*3, 1e-12)
	near(t, "反向延伸", rampIntegral(pts, -0.5), -0.5, 1e-12)
	sub := rampSub(pts, 0.25, 0.75)
	near(t, "截取面积", rampArea(sub)*0.5, rampIntegral(pts, 0.75)-rampIntegral(pts, 0.25), 1e-12)

	for name := range RampPresets {
		c := rampClip(name, 4*Second)
		near(t, name+" 素材长度", srcOffset(c, float64(c.DurationUs)), float64(sourceSpan(c)), 2)
		// 分割后两段素材长度之和不变，右段入点 = 左段终点
		tr := &Track{ID: "t", Kind: TrackVideo, Clips: []*Clip{c}}
		total := sourceSpan(c)
		in0 := c.InUs
		cut := int64(1.3 * float64(Second))
		wantRightIn := float64(in0) + srcOffset(c, float64(cut))
		r := splitAt(tr, 0, c, cut)
		near(t, name+" 分割总长", float64(sourceSpan(c)+sourceSpan(r)), float64(total), 3)
		near(t, name+" 右段入点", float64(r.InUs), wantRightIn, 1)
		// 分割前后同一时间线位置的瞬时速度一致
		near(t, name+" 切点速度", speedAt(r, 0), speedAt(c, float64(c.DurationUs)), 1e-9)
	}
}

func TestRampInverseExpr(t *testing.T) {
	for name, raw := range RampPresets {
		pts := normRampPoints(&SpeedRamp{Points: raw})
		dur := 3.0
		expr := rampInverseExpr(pts, dur, "X")
		for _, tau := range []float64{0, 0.1, 0.77, 1.5, 2.2, 2.999, 3.4} {
			x := dur * rampIntegral(pts, tau/dur)
			got := evalExpr(t, expr, map[string]float64{"X": x})
			near(t, name+" 反解", got, tau, 1e-6)
		}
	}
}

func TestReversedSplitAndTrim(t *testing.T) {
	c := &Clip{ID: "c", MediaID: "m", Kind: "video", InUs: 1 * Second, DurationUs: 4 * Second, Speed: 1, Reversed: true, Volume: 1, Transform: defaultTransform()}
	tr := &Track{ID: "t", Kind: TrackVideo, Clips: []*Clip{c}}
	// 倒放：时间线 0 对应素材 5s，切在 1s：左段素材 [4,5]，右段 [1,4]
	r := splitAt(tr, 0, c, 1*Second)
	if c.InUs != 4*Second || c.DurationUs != Second || r.InUs != Second || r.DurationUs != 3*Second {
		t.Fatalf("倒放分割：左 in=%d dur=%d 右 in=%d dur=%d", c.InUs, c.DurationUs, r.InUs, r.DurationUs)
	}
	near(t, "定格位置", srcAt(r, 0), float64(4*Second), 1)

	p := &Project{Media: []*Media{{ID: "m", Kind: "video", DurationUs: 6 * Second}}, Tracks: []*Track{{ID: "v", Kind: TrackVideo, Clips: []*Clip{
		{ID: "a", MediaID: "m", Kind: "video", StartUs: 0, InUs: 1 * Second, DurationUs: 2 * Second, Speed: 1, Reversed: true, Volume: 1, Transform: defaultTransform()},
	}}}}
	args := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	// 倒放片段向右拉长：素材向前延伸，入点最多到 0
	if _, err := Apply(p, Op{Type: "trim_clip", Args: args(map[string]any{"clipId": "a", "side": "right", "toUs": 10 * Second})}); err != nil {
		t.Fatal(err)
	}
	a := p.Tracks[0].Clips[0]
	if a.InUs != 0 || a.DurationUs != 3*Second {
		t.Fatalf("倒放右拉：in=%d dur=%d", a.InUs, a.DurationUs)
	}
	// 向左拉长：素材向后延伸，终点最多到素材结尾 6s
	a.StartUs = 5 * Second
	if _, err := Apply(p, Op{Type: "trim_clip", Args: args(map[string]any{"clipId": "a", "side": "left", "toUs": 0})}); err != nil {
		t.Fatal(err)
	}
	if a.InUs != 0 || a.DurationUs != 6*Second || a.StartUs != 2*Second {
		t.Fatalf("倒放左拉：in=%d dur=%d start=%d", a.InUs, a.DurationUs, a.StartUs)
	}
}

func TestSetClipRampAndKeyframes(t *testing.T) {
	p := &Project{Media: []*Media{{ID: "m", Kind: "video", DurationUs: 20 * Second}}, Tracks: []*Track{{ID: "v", Kind: TrackVideo, Main: true, Clips: []*Clip{
		{ID: "a", MediaID: "m", Kind: "video", DurationUs: 4 * Second, Speed: 1, Volume: 1, Transform: defaultTransform(),
			Keyframes: []Keyframe{{AtUs: 0, Property: "scale", Value: 1}, {AtUs: 4 * Second, Property: "scale", Value: 2}}},
	}}}}
	args := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	if _, err := Apply(p, Op{Type: "set_clip", Args: args(map[string]any{"clipId": "a", "patch": map[string]any{"ramp": map[string]any{"preset": "hero"}}})}); err != nil {
		t.Fatal(err)
	}
	a := p.Tracks[0].Clips[0]
	area := rampArea(RampPresets["hero"])
	near(t, "曲线平均速度", a.Speed, area, 1e-9)
	near(t, "素材长度不变", float64(sourceSpan(a)), float64(4*Second), 2)
	if a.Keyframes[1].AtUs != a.DurationUs {
		t.Fatalf("关键帧应随时长伸缩：%d vs %d", a.Keyframes[1].AtUs, a.DurationUs)
	}
	// 改常规变速 → 取消曲线
	if _, err := Apply(p, Op{Type: "set_clip", Args: args(map[string]any{"clipId": "a", "patch": map[string]any{"speed": 2}})}); err != nil {
		t.Fatal(err)
	}
	if a.Ramp != nil || a.DurationUs != 2*Second {
		t.Fatalf("常规变速应取消曲线：%+v dur=%d", a.Ramp, a.DurationUs)
	}
	// 关键帧操作
	if _, err := Apply(p, Op{Type: "add_keyframe", Args: args(map[string]any{"clipId": "a", "property": "opacity", "atUs": 500000, "value": 0.2, "ease": "ease-in-out"})}); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(p, Op{Type: "add_keyframe", Args: args(map[string]any{"clipId": "a", "property": "opacity", "atUs": 1500000})}); err != nil {
		t.Fatal(err)
	}
	ks := propKeys(a, "opacity")
	if len(ks) != 2 || ks[0].Ease != "inout" || ks[1].Value != 0.2 {
		t.Fatalf("关键帧：%+v", ks)
	}
	if _, err := Apply(p, Op{Type: "add_keyframe", Args: args(map[string]any{"clipId": "a", "property": "blur", "atUs": 0})}); err == nil {
		t.Fatal("应拒绝不支持的属性")
	}
	if _, err := Apply(p, Op{Type: "delete_keyframes", Args: args(map[string]any{"clipId": "a", "property": "opacity", "atUs": 500000})}); err != nil {
		t.Fatal(err)
	}
	if len(propKeys(a, "opacity")) != 1 {
		t.Fatal("删除单个关键帧失败")
	}
	// 分割后关键帧插值不变
	before := AnimValue(a, "scale", 1500000)
	r := splitAt(p.Tracks[0], 0, a, 1*Second)
	near(t, "分割后关键帧", AnimValue(r, "scale", 500000), before, 1e-9)
}

// animVectors 是 Go 与界面 anim.ts 共用的对照数据。更新：HUAHUA_UPDATE_VECTORS=1 go test -run TestAnimVectors
type animVectors struct {
	Clips   []*Clip      `json:"clips"`
	Samples []animSample `json:"samples"`
}

type animSample struct {
	Clip  int     `json:"clip"`
	Prop  string  `json:"prop"` // 属性名，或 "src"（素材时间）、"speed"（瞬时速度）
	Local int64   `json:"local"`
	Value float64 `json:"value"`
}

func vectorClips() []*Clip {
	kf := &Clip{ID: "k", Kind: "video", MediaID: "m", DurationUs: 5 * Second, Speed: 1, Volume: 1, Transform: Transform{X: 0.1, Y: 0, Scale: 1, Rotation: 0, Opacity: 1},
		Keyframes: []Keyframe{
			{AtUs: 0, Property: "x", Value: -0.5, Ease: "inout"}, {AtUs: 2 * Second, Property: "x", Value: 0.5, Ease: "out"}, {AtUs: 4 * Second, Property: "x", Value: 0},
			{AtUs: 1 * Second, Property: "scale", Value: 1, Ease: "in"}, {AtUs: 3 * Second, Property: "scale", Value: 2.5, Ease: "hold"}, {AtUs: 4 * Second, Property: "scale", Value: 0.5},
			{AtUs: 0, Property: "rotation", Value: 0}, {AtUs: 5 * Second, Property: "rotation", Value: 360},
			{AtUs: 500000, Property: "opacity", Value: 0}, {AtUs: 1500000, Property: "opacity", Value: 1},
			{AtUs: 0, Property: "volume", Value: 0, Ease: "out"}, {AtUs: 2 * Second, Property: "volume", Value: 1.5},
		}}
	r := rampClip("bullet", 6*Second)
	rv := rampClip("montage", 3*Second)
	rv.Reversed = true
	cs := &Clip{ID: "s", Kind: "video", MediaID: "m", InUs: Second, DurationUs: 2 * Second, Speed: 2.5, Volume: 1, Transform: defaultTransform()}
	// 片段动画：入场 + 出场（透明度有用户关键帧，动画不改它），以及组合动画
	an := &Clip{ID: "a", Kind: "video", MediaID: "m", DurationUs: 3 * Second, Speed: 1, Volume: 1, Transform: Transform{X: 0.2, Y: -0.1, Scale: 0.8, Rotation: 10, Opacity: 0.9},
		Anim:      &ClipAnim{In: "rotate_in", InUs: 700000, Out: "slide_left", OutUs: 800000},
		Keyframes: []Keyframe{{AtUs: Second, Property: "opacity", Value: 0.5}}}
	pop := &Clip{ID: "p", Kind: "image", MediaID: "m", DurationUs: 2 * Second, Speed: 1, Volume: 1, Transform: defaultTransform(),
		Anim: &ClipAnim{In: "pop", InUs: 600000, Out: "zoom_out", OutUs: 1900000}}
	sw := &Clip{ID: "w", Kind: "image", MediaID: "m", DurationUs: 2300000, Speed: 1, Volume: 1, Transform: defaultTransform(), Anim: &ClipAnim{Combo: "swing"}}
	pan := &Clip{ID: "n", Kind: "video", MediaID: "m", DurationUs: 4 * Second, Speed: 1, Volume: 1, Transform: defaultTransform(), Anim: &ClipAnim{Combo: "pan_right"}}
	return []*Clip{kf, r, rv, cs, an, pop, sw, pan}
}

func TestAnimVectors(t *testing.T) {
	clips := vectorClips()
	v := animVectors{Clips: clips}
	for i, c := range clips {
		for k := int64(0); k <= 24; k++ {
			local := c.DurationUs * k / 24
			for _, prop := range KeyframeProps {
				v.Samples = append(v.Samples, animSample{i, prop, local, AnimValue(withAnim(c), prop, local)})
			}
			v.Samples = append(v.Samples, animSample{i, "src", local, srcAt(c, float64(local))}, animSample{i, "speed", local, speedAt(c, float64(local))})
		}
	}
	path := filepath.Join("testdata", "anim_vectors.json")
	if os.Getenv("HUAHUA_UPDATE_VECTORS") == "1" {
		b, _ := json.MarshalIndent(v, "", " ")
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("缺少 %s：运行 HUAHUA_UPDATE_VECTORS=1 go test -run TestAnimVectors 生成", path)
	}
	var saved animVectors
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Samples) != len(v.Samples) {
		t.Fatalf("对照数据过期：%d vs %d", len(saved.Samples), len(v.Samples))
	}
	for i, s := range saved.Samples {
		g := v.Samples[i]
		if s.Clip != g.Clip || s.Prop != g.Prop || s.Local != g.Local || math.Abs(s.Value-g.Value) > 1e-6 {
			t.Fatalf("对照数据与当前算法不一致：%+v vs %+v", s, g)
		}
	}
	if !reflect.DeepEqual(len(saved.Clips), len(clips)) {
		t.Fatal("片段数量不一致")
	}
}
