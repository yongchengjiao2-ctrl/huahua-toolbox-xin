package cut

import "sort"

// 特效写进剪映草稿：整个画面的特效、滤镜有对应的特效轨、滤镜轨；指定区域和调节条没有公开的写法，如实提醒。
// 轨道和片段的结构参照开源项目 pyJianYingDraft（Apache-2.0，GuanYixuan/pyJianYingDraft）0.3.1。

const jyAreaNote = "只作用于指定区域的特效没有写入剪映草稿，可在剪映里用「蒙版」或「局部模糊 / 局部马赛克」重新做"

func (w *jyWriter) filterMat(name, id string, value float64) string {
	mat := jyHexID()
	if value <= 0 {
		value = 1
	}
	w.addMat("effects", map[string]any{
		"adjust_params": []any{}, "algorithm_artifact_path": "", "apply_target_type": 0, "bloom_params": nil,
		"category_id": "", "category_name": "", "color_match_info": map[string]any{"source_feature_path": "", "target_feature_path": "", "target_image_path": ""},
		"effect_id": id, "enable_skin_tone_correction": false, "exclusion_group": []any{}, "face_adjust_params": []any{},
		"formula_id": "", "id": mat, "intensity_key": "", "multi_language_current": "", "name": name, "panel_id": "",
		"platform": "all", "resource_id": id, "source_platform": 1, "sub_type": "none", "time_range": nil,
		"type": "filter", "value": value, "version": "",
	})
	w.note("滤镜已换成剪映里风格相近的免费滤镜（如「" + name + "」），效果会有差别")
	return mat
}

// fxMat 写一个特效或滤镜素材，返回素材 ID 和该放的轨道种类；没有对应的返回空并提醒。
func (w *jyWriter) fxMat(f *Clip, target int) (id, track string) {
	kind := fxKind(f)
	switch {
	case f.Mask != nil:
		w.note(jyAreaNote)
		return "", ""
	case kind == fxAdjust:
		w.note("调节条没有写入剪映草稿，可在剪映里新建「调节」重新设置")
		return "", ""
	case kind == fxFilter:
		if m, ok := jyFilters[f.Grade.Look]; ok {
			return w.filterMat(m.name, m.id, f.Grade.Intensity), "filter"
		}
	default:
		first := -1.0
		switch kind {
		case "blur", "mosaic", "grain", "vignette":
			first = fxLevel(f)
		}
		if f.Strength != nil {
			w.note("特效的强弱在剪映里会有差别")
		}
		if id = w.videoEffectOn(kind, first, target); id != "" {
			return id, "effect"
		}
	}
	w.note("特效「" + firstNonEmpty(f.Name, EffectNames[kind]) + "」在剪映里没有对应，可在剪映里重新添加")
	return "", ""
}

// attachedFX 写附在片段上的特效：从头到尾的写成片段特效；只占一段时间的放到特效轨上。
func (w *jyWriter) attachedFX(seg map[string]any, c, f *Clip) {
	if a, b := fxSpan(c, f); f.Mask == nil && (a > 0 || b < c.DurationUs) {
		w.timedFX = append(w.timedFX, fxAbs(c, f))
		if fxKind(f) != fxAdjust {
			w.note("片段上只占一段时间的特效，在剪映草稿里放到了特效轨上，会作用于整个画面")
		}
		return
	}
	if id, _ := w.fxMat(f, 0); id != "" {
		refs(seg, id)
	}
}

// effectTracks 写特效轨、滤镜轨。同一条轨道上时间重叠的另起一条。
func (w *jyWriter) effectTracks() {
	add := func(name string, clips []*Clip, visible bool) {
		clips = append([]*Clip(nil), clips...)
		sort.SliceStable(clips, func(i, j int) bool { return clips[i].StartUs < clips[j].StartUs })
		type lane struct {
			kind string
			end  int64
			segs []any
		}
		var lanes []*lane
		for _, f := range clips {
			w.step("生成剪映草稿")
			if f.Kind != "effect" || len(f.Effects) == 0 || f.DurationUs <= 0 {
				continue
			}
			id, kind := w.fxMat(f, 2)
			if id == "" {
				continue
			}
			var to *lane
			for _, l := range lanes {
				if l.kind == kind && l.end <= f.StartUs {
					to = l
					break
				}
			}
			if to == nil {
				to = &lane{kind: kind}
				lanes = append(lanes, to)
			}
			s := baseSegment(id, f.StartUs, f.DurationUs, visible)
			for _, k := range []string{"source_timerange", "speed", "volume", "extra_material_refs", "is_tone_modify"} {
				delete(s, k)
			}
			to.segs, to.end = append(to.segs, s), f.EndUs()
		}
		for _, l := range lanes {
			for _, s := range l.segs {
				s.(map[string]any)["render_index"] = len(w.tracks)
			}
			w.segs += len(l.segs)
			w.tracks = append(w.tracks, map[string]any{"attribute": 0, "flag": 0, "id": jyUUID(), "is_default_name": false,
				"name": name, "segments": l.segs, "type": l.kind})
		}
	}
	for i := len(w.p.Tracks) - 1; i >= 0; i-- {
		if t := w.p.Tracks[i]; t.Kind == TrackEffect {
			add(t.Name, t.Clips, !t.Hidden)
		}
	}
	add("片段特效", w.timedFX, true)
}
