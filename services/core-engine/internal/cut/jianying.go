package cut

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ---------- 导出剪映草稿 ----------
//
// 把花花剪辑草稿转换成剪映专业版草稿文件夹（明文 draft_content.json + draft_meta_info.json），
// 剪映 5.9 – 10.x 都能直接打开。字段结构参照开源项目 pyJianYingDraft（Apache-2.0，GuanYixuan/pyJianYingDraft）
// 整理；转场、滤镜的资源 ID 取自其元数据（均为剪映免费素材）。
// 剪映没有对应物的内容会尽量换成等价素材：色块 / 定格生成 PNG，倒放预先渲染成正放文件；实在没有的列入提醒。

type jyTransition struct {
	name, resourceID, effectID string
	overlap                    bool
}

var jyTransitions = map[string]jyTransition{
	"dissolve":   {"叠化", "6724845717472416269", "322577", true},
	"fade_black": {"闪黑", "6724239388189921806", "321493", false},
	"wipe_left":  {"向左擦除", "6724849999336706573", "2917283", true},
	"wipe_right": {"向右擦除", "6724849898857959950", "2917284", true},
	"zoom":       {"推近", "6724226861666144779", "359359", false},
	"flash":      {"闪白", "6724845376098013708", "322575", false},
	"glitch":     {"故障", "6725771847444468236", "2918080", false},
}

// 内置滤镜 → 风格最接近的剪映免费滤镜
var jyFilters = map[string]struct{ name, id string }{
	"clear":  {"清透自然", "7482047649831570726"},
	"film":   {"1980", "7127828208690433311"},
	"cyber":  {"赛博朋克", "7127657979838516494"},
	"warm":   {"暖食", "7127653100269210916"},
	"cool":   {"冷蓝", "7127618237117877518"},
	"mono":   {"默片", "7127655037026848031"},
	"retro":  {"港风", "7127830945243090184"},
	"sakura": {"粉瓷", "7127667757998411044"},
	"noir":   {"暗调氛围", "7463118934061993242"},
}

var jyRampNames = map[string]string{"montage": "蒙太奇", "hero": "英雄时刻", "bullet": "子弹时间", "jump": "跳接", "flash_in": "闪进", "flash_out": "闪出"}

var jyKeyProps = map[string]string{"x": "KFTypePositionX", "y": "KFTypePositionY", "rotation": "KFTypeRotation", "scale": "KFTypeScaleX", "opacity": "KFTypeAlpha", "volume": "KFTypeVolume"}

// 画面特效 → 剪映同名特效（作用于片段）。参数为剪映默认值。
var jyVideoEffects = map[string]jyEffectMeta{
	"shake":    {name: "抖动", resourceID: "6706773500796867084", effectID: "634759", params: []jyParam{{"effects_adjust_speed", 0.33, 0, 1}, {"effects_adjust_horizontal_chromatic", 0.75, 0, 1}, {"effects_adjust_vertical_chromatic", 0.75, 0, 1}}},
	"blur":     {name: "模糊", resourceID: "6739752823140913675", effectID: "634025", params: []jyParam{{"effects_adjust_blur", 0.5, 0, 1}}},
	"glow":     {name: "光晕", resourceID: "6714239617916211716", effectID: "634095", params: []jyParam{{"effects_adjust_speed", 0.33, 0, 1}, {"effects_adjust_background_animation", 1, 0, 1}}},
	"glitch":   {name: "故障", resourceID: "6707050322696606222", effectID: "634797", params: []jyParam{{"effects_adjust_speed", 0.33, 0, 1}, {"effects_adjust_filter", 1, 0, 1}, {"effects_adjust_range", 1, 0, 1}}},
	"vignette": {name: "暗角", resourceID: "6723086142658318860", effectID: "634057", params: []jyParam{{"effects_adjust_texture", 1, 0, 1}}},
	"pulse":    {name: "心跳", resourceID: "6723068356821258764", effectID: "634753", params: []jyParam{{"effects_adjust_speed", 0.33, 0, 1}}},
	"grain":    {name: "噪点", resourceID: "6706773498510971404", effectID: "634061", params: []jyParam{{"effects_adjust_noise", 0.5, 0, 1}}},
	"mosaic":   {name: "马赛克", resourceID: "6770564289074827784", effectID: "639477", params: []jyParam{{"effects_adjust_blur", 0.5, 0, 1}}},
	"rgb":      {name: "色差", resourceID: "6706773498561303044", effectID: "634059", params: []jyParam{{"effects_adjust_horizontal_chromatic", 0.6, 0, 1}, {"effects_adjust_vertical_chromatic", 0.5, 0, 1}}},
}

// videoEffect 写一个作用于片段的剪映特效，返回素材 ID；first >= 0 时覆盖第一个参数。
func (w *jyWriter) videoEffect(fx string, first float64) string { return w.videoEffectOn(fx, first, 0) }

// videoEffectOn：target 0 = 作用于片段，2 = 放在特效轨上，作用于整个画面。
func (w *jyWriter) videoEffectOn(fx string, first float64, target int) string {
	v, ok := jyVideoEffects[fx]
	if !ok {
		return ""
	}
	var ps []any
	for i, p := range v.params {
		val := p.def
		if i == 0 && first >= 0 {
			val = math.Max(p.min, math.Min(p.max_, first))
		}
		ps = append(ps, map[string]any{"default_value": p.def, "max_value": p.max_, "min_value": p.min, "name": p.name,
			"parameterIndex": i, "portIndex": 0, "value": val})
	}
	id := jyHexID()
	w.addMat("video_effects", map[string]any{"adjust_params": ps, "apply_target_type": target, "apply_time_range": nil, "category_id": "",
		"category_name": "", "common_keyframes": []any{}, "disable_effect_faces": []any{}, "effect_id": v.effectID, "formula_id": "",
		"id": id, "name": v.name, "platform": "all", "render_index": 11000, "resource_id": v.resourceID, "source_platform": 0,
		"time_range": nil, "track_render_index": 0, "type": "video_effect", "value": 1.0, "version": ""})
	return id
}

var jyEffectNames = map[string]string{"shake": "抖动", "blur": "模糊", "glow": "光晕", "glitch": "故障", "vignette": "暗角", "pulse": "心跳", "rgb": "RGB 分离", "grain": "颗粒"}

// 文字入场动画 → 剪映同类入场动画
var jyTextIntros = map[string]struct {
	name, resourceID, effectID string
	durUs                      int64
}{
	"pop":        {"弹入", "6887482184844710413", "1644313", 500_000},
	"bounce":     {"弹簧", "6884154692398486023", "1644312", 500_000},
	"fade":       {"渐显", "6724916044072227332", "1644304", 500_000},
	"typewriter": {"打字机 I", "6724920249654710791", "1644275", 1_000_000},
	"karaoke":    {"卡拉OK", "6771294855785091588", "1558840", 500_000},
}

// JianyingResult 描述生成的草稿。
type JianyingResult struct {
	DraftDir string   `json:"draftDir"`
	Segments int      `json:"segments"`
	Warnings []string `json:"warnings,omitempty"`
}

// jyWriter 的 from / to：只写时间线上的这一段（微秒），to = 0 表示整条。
type jyWriter struct {
	from, to  int64
	e         *Engine
	ctx       context.Context
	p         *Project
	stage     string // 暂存目录（写完整体改名为 final）
	final     string // 草稿最终目录
	copyMedia bool
	root      string // 另一台电脑上的剪映草稿目录；空 = 就在本机这个位置打开
	work      string // 倒放等中间文件
	progress  func(string, float64)

	mats    map[string][]any
	tracks  []any
	matByFP map[string]map[string]any // 素材路径 → 素材条目
	local   []any                     // draft_meta_info 的素材箱
	copied  map[string]string
	warn    map[string]bool
	warns   []string
	segs    int
	done    int
	total   int
	timedFX []*Clip // 附在片段上、只占一段时间的特效
	shape   jyShape
	solids  map[string][2]int // 换了比例的色块：片段 → 色块图片的宽高
}

func jyUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	h := strings.ToUpper(hex.EncodeToString(b))
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func jyHexID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (w *jyWriter) note(s string) {
	if !w.warn[s] {
		w.warn[s] = true
		w.warns = append(w.warns, s)
	}
}

func (w *jyWriter) addMat(kind string, m map[string]any) {
	w.mats[kind] = append(w.mats[kind], m)
}

// finalPath：暂存目录里的文件在草稿最终位置的路径（剪映用正斜杠）。
func (w *jyWriter) finalPath(stagePath string) string {
	rel, _ := filepath.Rel(w.stage, stagePath)
	return w.foldPath() + "/" + filepath.ToSlash(rel)
}

// foldPath / rootPath：草稿文件夹和草稿根目录，按打开草稿的那台电脑写。
func (w *jyWriter) foldPath() string {
	if w.root != "" {
		return strings.TrimSuffix(w.root, "/") + "/" + filepath.Base(w.final)
	}
	return filepath.ToSlash(w.final)
}

func (w *jyWriter) rootPath() string {
	if w.root != "" {
		return w.root
	}
	return filepath.ToSlash(filepath.Dir(w.final))
}

var winDrive = regexp.MustCompile(`^[A-Za-z]:([\\/]|$)`)

// cleanDraftRoot 整理用户填的「剪映电脑上的草稿目录」：Windows 路径（盘符或 \\服务器\共享）的反斜杠换成
// 剪映草稿里用的正斜杠，去掉两头的引号和末尾的斜杠。要求是完整路径，和本机是什么系统无关。
func cleanDraftRoot(s string) (string, error) {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"“”`))
	if s == "" {
		return "", nil
	}
	bad := errors.New("剪映电脑上的草稿目录要填完整路径，例如 D:\\JianyingPro Drafts")
	head := ""
	switch {
	case winDrive.MatchString(s):
		head, s = strings.ToUpper(s[:1])+":", strings.ReplaceAll(s[2:], `\`, "/")
	case strings.HasPrefix(s, `\\`):
		head, s = "/", strings.ReplaceAll(s[1:], `\`, "/")
	case !strings.HasPrefix(s, "/"):
		return "", bad
	}
	if head != "" && strings.ContainsAny(s, `:*?"<>|`) {
		return "", bad
	}
	for _, part := range strings.Split(s, "/") {
		if part == ".." || part == "." {
			return "", bad
		}
	}
	if s = path.Clean("/" + s); head == "/" && strings.Count(s, "/") < 2 {
		return "", bad // 只有服务器名，没有共享目录
	}
	return head + s, nil
}

func (w *jyWriter) resource(name string) string {
	p := filepath.Join(w.stage, "Resources", "huahua", name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	return p
}

// mediaPath：素材在草稿里引用的路径（选择「复制素材」时拷进草稿目录）。
func (w *jyWriter) mediaPath(src string) (string, error) {
	if p, ok := w.copied[src]; ok { // 已经在草稿文件夹里：拷过的，或合成好的复合片段
		return p, nil
	}
	if !w.copyMedia {
		abs, err := filepath.Abs(src)
		if err != nil {
			abs = src
		}
		return filepath.ToSlash(abs), nil
	}
	dst := filepath.Join(w.stage, "Resources", "media", fmt.Sprintf("%02d_%s", len(w.copied)+1, badName.ReplaceAllString(filepath.Base(src), "_")))
	if err := copyFile(src, dst); err != nil {
		return "", fmt.Errorf("复制素材失败：%w", err)
	}
	w.copied[src] = w.finalPath(dst)
	return w.copied[src], nil
}

// videoMat 返回（必要时创建）视频 / 图片素材，path 为草稿中引用的路径。
func (w *jyWriter) videoMat(path, name, typ string, width, height int, dur int64, crop *Crop) map[string]any {
	key := "v|" + path
	if crop != nil {
		key += fmt.Sprintf("|%.4f,%.4f,%.4f,%.4f", crop.L, crop.T, crop.R, crop.B)
	}
	if m, ok := w.matByFP[key]; ok {
		if d, _ := m["duration"].(int64); d < dur {
			m["duration"] = dur
		}
		return m
	}
	id := jyHexID()
	// 裁剪写在素材上（四个角，0..1）：同一个文件不同裁剪要分成不同素材
	l, t, r, b := 0.0, 0.0, 1.0, 1.0
	if crop != nil {
		l, t, r, b = crop.L, crop.T, 1-crop.R, 1-crop.B
	}
	m := map[string]any{
		"audio_fade": nil, "category_id": "", "category_name": "local", "check_flag": 63487,
		"crop": map[string]any{"upper_left_x": l, "upper_left_y": t, "upper_right_x": r, "upper_right_y": t,
			"lower_left_x": l, "lower_left_y": b, "lower_right_x": r, "lower_right_y": b},
		"crop_ratio": "free", "crop_scale": 1.0, "duration": dur, "height": height, "id": id,
		"local_material_id": id, "material_id": id, "material_name": name, "media_path": "", "path": path,
		"type": typ, "width": width,
	}
	w.matByFP[key] = m
	w.addMat("videos", m)
	w.addLocal(id, path, name, typ, width, height, dur)
	return m
}

func (w *jyWriter) audioMat(path, name string, dur int64) map[string]any {
	key := "a|" + path
	if m, ok := w.matByFP[key]; ok {
		if d, _ := m["duration"].(int64); d < dur {
			m["duration"] = dur
		}
		return m
	}
	id := jyHexID()
	m := map[string]any{
		"app_id": 0, "category_id": "", "category_name": "local", "check_flag": 3, "copyright_limit_type": "none",
		"duration": dur, "effect_id": "", "formula_id": "", "id": id, "local_material_id": id, "music_id": id,
		"name": name, "path": path, "source_platform": 0, "type": "extract_music", "wave_points": []any{},
	}
	w.matByFP[key] = m
	w.addMat("audios", m)
	w.addLocal(id, path, name, "music", 0, 0, dur)
	return m
}

// addLocal 记入剪映「素材」面板（draft_meta_info.draft_materials 的 type 0）。
func (w *jyWriter) addLocal(id, path, name, typ string, width, height int, dur int64) {
	now := time.Now().Unix()
	w.local = append(w.local, map[string]any{
		"id": id, "file_Path": path, "extra_info": name, "metetype": typ, "type": 0, "item_source": 1,
		"width": width, "height": height, "duration": dur, "create_time": now, "import_time": now,
		"import_time_ms": now * 1_000_000, "md5": "", "ai_group_type": "", "enter_from": 0,
		"roughcut_time_range": map[string]any{"start": 0, "duration": dur},
		"sub_time_range":      map[string]any{"start": -1, "duration": -1},
	})
}

func jyRange(start, dur int64) map[string]any {
	return map[string]any{"start": start, "duration": dur}
}

// speedMat：每个音视频 / 文字片段都带一个变速素材；有曲线时写入曲线（mode 1）。
func (w *jyWriter) speedMat(c *Clip) string {
	id := jyHexID()
	m := map[string]any{"curve_speed": nil, "id": id, "mode": 0, "speed": 1.0, "type": "speed"}
	if c != nil {
		m["speed"] = constSpeed(c)
		if pts := clipRamp(c); pts != nil && !flatRamp(pts) {
			sp := make([]any, len(pts))
			for i, p := range pts {
				sp[i] = map[string]any{"x": p.T, "y": p.Speed}
			}
			name := jyRampNames[c.Ramp.Preset]
			if name == "" {
				name = "自定义"
			}
			m["mode"] = 1
			m["curve_speed"] = map[string]any{"id": jyHexID(), "name": name, "speed_points": sp}
		}
	}
	w.addMat("speeds", m)
	return id
}

func flatRamp(pts []RampPoint) bool {
	for _, p := range pts {
		if math.Abs(p.Speed-pts[0].Speed) > 1e-6 {
			return false
		}
	}
	return true
}

// jyKeyBase：片段内时间 → 剪映关键帧的 time_offset。剪映给视频、声音记的是素材时间，裁掉开头、变速都要换算；
// 文字、图片、定格没有走动的素材，从片段开头算。倒放片段的素材已经预先渲染成正放文件，inUs 传 0。
func jyKeyBase(c *Clip, inUs int64) func(int64) int64 {
	return func(t int64) int64 { return inUs + int64(math.Round(srcOffset(c, float64(t)))) }
}

// keyframes：关键帧换成剪映的折线关键帧（缓动段按采样点展开，定格用前一刻的点表示跳变）。
// at 换算时间（nil = 片段内时间），zoom 是缩放关键帧要多乘的倍数。
func (w *jyWriter) keyframes(c *Clip, props []string, fps int, at func(int64) int64, zoom float64) []any {
	out := []any{}
	c = withAnim(c) // 入场 / 出场 / 组合动画展开成关键帧写进去，和花花剪辑的预览、导出一致
	frame := Second / int64(max(1, fps))
	for _, prop := range props {
		keys := propKeys(c, prop)
		if len(keys) == 0 {
			continue
		}
		var list []any
		var lastT int64 = math.MinInt64
		// 截到片段范围内（分割后两侧会保留相邻关键帧），两端补上精确插值
		var bps []bp
		dur := float64(c.DurationUs) / 1e6
		all := keyBreakpoints(keys)
		if all[0].t < 0 {
			bps = append(bps, bp{0, AnimValue(c, prop, 0)})
		}
		for _, b := range all {
			if b.t >= 0 && b.t <= dur {
				bps = append(bps, b)
			}
		}
		if all[len(all)-1].t > dur {
			bps = append(bps, bp{dur, AnimValue(c, prop, c.DurationUs)})
		}
		if len(bps) == 0 {
			bps = []bp{{0, AnimValue(c, prop, 0)}}
		}
		for i, b := range bps {
			t := int64(math.Round(b.t * 1e6))
			if i+1 < len(bps) && math.Abs(bps[i+1].t-b.t) < 1e-9 {
				t = max(0, t-frame) // 定格跳变：前一帧保持旧值
			}
			if t <= lastT {
				t = lastT + 1
			}
			if t > c.DurationUs {
				continue
			}
			lastT = t
			v := clampProp(prop, b.v)
			if prop == "scale" {
				v *= zoom
			}
			if at != nil {
				t = at(t)
			}
			list = append(list, map[string]any{
				"curveType": "Line", "graphID": "", "left_control": map[string]any{"x": 0.0, "y": 0.0},
				"right_control": map[string]any{"x": 0.0, "y": 0.0}, "id": jyHexID(), "time_offset": t,
				"values": []float64{v},
			})
		}
		out = append(out, map[string]any{"id": jyHexID(), "keyframe_list": list, "material_id": "", "property_type": jyKeyProps[prop]})
	}
	return out
}

// constKF：单个关键帧 = 整段固定值（用于亮度 / 对比度 / 饱和度）。
func constKF(prop string, v float64, at int64) map[string]any {
	return map[string]any{"id": jyHexID(), "material_id": "", "property_type": prop, "keyframe_list": []any{map[string]any{
		"curveType": "Line", "graphID": "", "left_control": map[string]any{"x": 0.0, "y": 0.0},
		"right_control": map[string]any{"x": 0.0, "y": 0.0}, "id": jyHexID(), "time_offset": at, "values": []float64{v}}}}
}

func baseSegment(matID string, start, dur int64, visible bool) map[string]any {
	return map[string]any{
		"enable_adjust": true, "enable_color_correct_adjust": false, "enable_color_curves": true,
		"enable_color_match_adjust": false, "enable_color_wheels": true, "enable_lut": true,
		"enable_smart_color_adjust": false, "last_nonzero_volume": 1.0, "reverse": false, "track_attribute": 0,
		"track_render_index": 0, "visible": visible, "id": jyHexID(), "material_id": matID,
		"target_timerange": jyRange(start, dur), "common_keyframes": []any{}, "keyframe_refs": []any{},
		"source_timerange": nil, "speed": 1.0, "volume": 1.0, "extra_material_refs": []string{}, "is_tone_modify": false,
	}
}

func clipSettings(c *Clip) map[string]any {
	t := c.Transform
	sc := t.Scale
	if sc <= 0 {
		sc = 1
	}
	return map[string]any{
		"alpha": clampProp("opacity", t.Opacity), "flip": map[string]any{"horizontal": t.FlipX, "vertical": t.FlipY},
		"rotation": t.Rotation, "scale": map[string]any{"x": sc, "y": sc}, "transform": map[string]any{"x": t.X, "y": t.Y},
	}
}

func refs(seg map[string]any, id string) {
	seg["extra_material_refs"] = append(seg["extra_material_refs"].([]string), id)
}

func (w *jyWriter) fades(seg map[string]any, c *Clip) {
	if c.FadeInUs <= 0 && c.FadeOutUs <= 0 {
		return
	}
	id := jyHexID()
	w.addMat("audio_fades", map[string]any{"id": id, "fade_in_duration": c.FadeInUs, "fade_out_duration": c.FadeOutUs, "fade_type": 0, "type": "audio_fade"})
	refs(seg, id)
}

// ---------- 素材准备：倒放 / 定格 / 色块 ----------

func (w *jyWriter) ffmpeg(args ...string) error {
	full := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
	if out, err := ffOut(w.ctx, w.e, full...); err != nil {
		return fmt.Errorf("%v %s", err, lastLine(out))
	}
	return nil
}

// reversedFile 把倒放片段用到的素材区间预先倒放成正放文件（剪映草稿里的倒放需要剪映自己重新生成）。
func (w *jyWriter) reversedFile(m *Media, c *Clip, info *srcInfo) (string, error) {
	span := float64(sourceSpan(c)) / 1e6
	rev, err := w.e.reverseSegment(w.ctx, m.Path, info, float64(c.InUs)/1e6, span, filepath.Join(w.work, "rev"))
	if err != nil {
		return "", err
	}
	ext, codec := ".mp4", []string{"-c:v", "copy", "-c:a", "aac", "-b:a", "192k"}
	if !info.HasVideo {
		ext, codec = ".m4a", []string{"-c:a", "aac", "-b:a", "192k"}
	}
	dst := w.resource(fmt.Sprintf("reverse_%s%s", c.ID, ext))
	args := append([]string{"-i", rev}, codec...)
	if info.HasVideo && !info.HasAudio {
		args = []string{"-i", rev, "-c:v", "copy", "-an"}
	}
	if err := w.ffmpeg(append(args, "-movflags", "+faststart", dst)...); err != nil {
		return "", fmt.Errorf("倒放素材转换失败：%w", err)
	}
	return dst, nil
}

func (w *jyWriter) freezeFile(m *Media, c *Clip, info *srcInfo) (string, error) {
	dst := w.resource(fmt.Sprintf("freeze_%s.png", c.ID))
	at := float64(c.InUs) / 1e6
	if err := w.ffmpeg("-ss", ff(at), "-i", m.Path, "-frames:v", "1", dst); err != nil {
		return "", fmt.Errorf("定格画面提取失败：%w", err)
	}
	return dst, nil
}

func (w *jyWriter) solidFile(c *Clip) (string, error) {
	col, _ := parseColor(c.Color)
	width, height, name := w.p.Width, w.p.Height, fmt.Sprintf("solid_%s.png", strings.TrimPrefix(col.hex(), "#"))
	if d, ok := w.solids[c.ID]; ok {
		width, height = d[0], d[1]
		name = fmt.Sprintf("solid_%s_%dx%d.png", strings.TrimPrefix(col.hex(), "#"), width, height)
	}
	dst := w.resource(name)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	if err := w.ffmpeg("-f", "lavfi", "-i", fmt.Sprintf("color=c=0x%s:s=%dx%d", strings.TrimPrefix(col.hex(), "#"), width, height), "-frames:v", "1", dst); err != nil {
		return "", fmt.Errorf("色块生成失败：%w", err)
	}
	return dst, nil
}

// ---------- 颜色 ----------

type rgba struct{ r, g, b, a float64 }

func (c rgba) hex() string {
	f := func(v float64) int { return int(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", f(c.r), f(c.g), f(c.b))
}

func (c rgba) rgb() []float64 {
	r := func(v float64) float64 { return math.Round(v*1e4) / 1e4 }
	return []float64{r(c.r), r(c.g), r(c.b)}
}

var rgbaRe = regexp.MustCompile(`^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)\s*(?:,\s*([\d.]+)\s*)?\)$`)

// parseColor 支持 #RGB / #RRGGBB / #RRGGBBAA / rgb() / rgba()。
func parseColor(s string) (rgba, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if m := rgbaRe.FindStringSubmatch(s); m != nil {
		v := func(i int, def float64) float64 {
			if m[i] == "" {
				return def
			}
			f, _ := strconv.ParseFloat(m[i], 64)
			return f
		}
		return rgba{v(1, 0) / 255, v(2, 0) / 255, v(3, 0) / 255, math.Max(0, math.Min(1, v(4, 1)))}, true
	}
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 && len(h) != 8 {
		return rgba{0, 0, 0, 1}, false
	}
	n, err := strconv.ParseUint(h, 16, 64)
	if err != nil {
		return rgba{0, 0, 0, 1}, false
	}
	a := 1.0
	if len(h) == 8 {
		a = float64(n&0xff) / 255
		n >>= 8
	}
	return rgba{float64(n>>16&0xff) / 255, float64(n>>8&0xff) / 255, float64(n&0xff) / 255, a}, true
}

// ---------- 片段转换 ----------

type jyTrackState struct {
	segs []map[string]any
	clip []*Clip
}

// visualSegment：视频轨上的视频 / 图片 / 定格 / 色块片段。
func (w *jyWriter) visualSegment(t *Track, c *Clip, infos func(string) (*srcInfo, error)) (map[string]any, error) {
	var mat map[string]any
	var src map[string]any
	speedClip := c
	hasSound := false
	var keyAt func(int64) int64
	switch c.Kind {
	case "solid":
		f, err := w.solidFile(c)
		if err != nil {
			return nil, err
		}
		width, height := w.p.Width, w.p.Height
		if d, ok := w.solids[c.ID]; ok {
			width, height = d[0], d[1]
		}
		mat = w.videoMat(w.finalPath(f), "色块", "photo", width, height, 10800*Second, nil)
		src = jyRange(0, c.DurationUs)
		speedClip = nil
	case "image", "freeze", "video":
		m := w.p.FindMedia(c.MediaID)
		if m == nil {
			w.note("有片段引用的素材已不在草稿里，已跳过")
			return nil, nil
		}
		if _, err := os.Stat(m.Path); err != nil {
			return nil, fmt.Errorf("素材丢失：%s（%s）", m.Name, m.Path)
		}
		info, err := infos(m.Path)
		if err != nil {
			return nil, err
		}
		switch {
		case c.Kind == "image" || m.Kind == "image":
			p, err := w.mediaPath(m.Path)
			if err != nil {
				return nil, err
			}
			mat = w.videoMat(p, m.Name, "photo", info.W, info.H, 10800*Second, c.Crop)
			src = jyRange(0, c.DurationUs)
			speedClip = nil
		case c.Kind == "freeze":
			f, err := w.freezeFile(m, c, info)
			if err != nil {
				return nil, err
			}
			mat = w.videoMat(w.finalPath(f), m.Name+" 定格", "photo", info.W, info.H, 10800*Second, c.Crop)
			src = jyRange(0, c.DurationUs)
			speedClip = nil
		default:
			span := sourceSpan(c)
			path, in := "", c.InUs
			name := m.Name
			if c.Reversed {
				w.step("倒放预处理")
				f, err := w.reversedFile(m, c, info)
				if err != nil {
					return nil, err
				}
				path, in, name = w.finalPath(f), 0, m.Name+" 倒放"
			} else if path, err = w.mediaPath(m.Path); err != nil {
				return nil, err
			}
			dur := max(m.DurationUs, in+span)
			if c.Reversed {
				dur = span
			}
			mat = w.videoMat(path, name, "video", info.W, info.H, dur, c.Crop)
			src = jyRange(in, span)
			keyAt = jyKeyBase(c, in)
			hasSound = info.HasAudio
		}
	default:
		return nil, nil
	}
	seg := baseSegment(mat["id"].(string), c.StartUs, c.DurationUs, !t.Hidden)
	seg["source_timerange"] = src
	seg["clip"] = clipSettings(c)
	seg["uniform_scale"] = map[string]any{"on": true, "value": 1.0}
	seg["hdr_settings"] = map[string]any{"intensity": 1.0, "mode": 1, "nits": 1000}
	refs(seg, w.speedMat(speedClip))
	if speedClip != nil {
		seg["speed"] = constSpeed(c)
	}
	vol := 0.0
	if hasSound && !trackSilent(w.p, t) {
		vol = math.Max(0, c.Volume)
	}
	seg["volume"] = vol
	if vol > 0 {
		seg["last_nonzero_volume"] = vol
	}
	props := []string{"x", "y", "scale", "rotation", "opacity"}
	if hasSound {
		props = append(props, "volume")
		w.fades(seg, c)
	}
	kfs := w.keyframes(c, props, w.p.FPS, keyAt, 1)
	keyStart := int64(0)
	if keyAt != nil {
		keyStart = keyAt(0)
	}
	if g := c.Grade; g != nil {
		if g.Exposure != 0 {
			kfs = append(kfs, constKF("KFTypeBrightness", g.Exposure, keyStart))
		}
		if g.Contrast != 0 {
			kfs = append(kfs, constKF("KFTypeContrast", g.Contrast, keyStart))
		}
		if g.Saturation != 0 {
			kfs = append(kfs, constKF("KFTypeSaturation", g.Saturation, keyStart))
		}
		if g.Temperature != 0 || g.Tint != 0 {
			w.note("色温 / 色调调节没有写入剪映草稿（亮度、对比度、饱和度已写入）")
		}
		if _, ok := toneOf(g); ok {
			w.note("阴影、中间调、高光的色轮和明暗没有写入剪映草稿，可在剪映「调节」里用色轮重新设置")
		}
		if g.Look != "" {
			if f, ok := jyFilters[g.Look]; ok {
				refs(seg, w.filterMat(f.name, f.id, lookLevel(g)))
			} else {
				w.note("滤镜「" + g.Look + "」在剪映里没有对应，已略过")
			}
		}
	}
	seg["common_keyframes"] = kfs
	w.mask(seg, c, mat["width"].(int), mat["height"].(int))
	if bg := c.Background; bg != nil && (bg.Kind == "blur" || bg.Kind == "color") {
		id := jyHexID()
		canvas := map[string]any{"id": id, "type": "canvas_blur", "blur": jyBlurLevel(bg.Blur), "color": "", "image": "", "album_image": "",
			"image_id": "", "image_name": "", "source_platform": 0, "team_id": ""}
		if bg.Kind == "color" {
			col, _ := parseColor(firstNonEmpty(bg.Color, "#000000"))
			canvas["type"], canvas["blur"], canvas["color"] = "canvas_color", 0.0, strings.ToLower(col.hex())+"ff"
		}
		w.addMat("canvases", canvas)
		refs(seg, id)
	}
	if c.Blend != "" && c.Blend != "normal" {
		if mm, ok := jyMixModes[c.Blend]; ok {
			id := jyHexID()
			w.addMat("effects", map[string]any{"type": "mix_mode", "name": mm.name, "effect_id": mm.effectID, "resource_id": mm.resourceID,
				"value": 1.0, "apply_target_type": 0, "platform": "all", "source_platform": 0, "category_id": "", "category_name": "",
				"sub_type": "none", "time_range": nil, "id": id})
			refs(seg, id)
		} else {
			w.note("混合模式「" + firstNonEmpty(jyBlendNames[c.Blend], c.Blend) + "」在剪映里没有对应，可在剪映「画面 → 混合」里重新选")
		}
	}
	if hasSound {
		w.audioNotes(c, false)
	}
	vignette := false
	for _, fx := range c.Effects {
		if fx == "vignette" {
			vignette = true
		}
		if id := w.videoEffect(fx, -1); id != "" {
			refs(seg, id)
		} else {
			w.note("特效「" + firstNonEmpty(jyEffectNames[fx], fx) + "」在剪映里没有对应，可在剪映里重新添加")
		}
	}
	for _, f := range c.FX {
		if a, b := fxSpan(c, f); b <= a {
			continue
		} else if fxKind(f) == "vignette" && f.Mask == nil {
			vignette = true
		}
		w.attachedFX(seg, c, f)
	}
	if g := c.Grade; g != nil {
		if g.Vignette > 0 && !vignette {
			refs(seg, w.videoEffect("vignette", g.Vignette)) // 调节里的暗角 → 剪映「暗角」特效，强度跟着走
		}
		if g.Sharpen > 0 {
			w.note("锐化没有写入剪映草稿，可在剪映「调节」里重新设置")
		}
	}
	return seg, nil
}

func (w *jyWriter) audioSegment(t *Track, c *Clip, infos func(string) (*srcInfo, error)) (map[string]any, error) {
	m := w.p.FindMedia(c.MediaID)
	if m == nil {
		w.note("有片段引用的素材已不在草稿里，已跳过")
		return nil, nil
	}
	if _, err := os.Stat(m.Path); err != nil {
		return nil, fmt.Errorf("素材丢失：%s（%s）", m.Name, m.Path)
	}
	info, err := infos(m.Path)
	if err != nil {
		return nil, err
	}
	if !info.HasAudio {
		return nil, nil
	}
	span := sourceSpan(c)
	path, in, name := "", c.InUs, m.Name
	if c.Reversed {
		w.step("倒放预处理")
		audioOnly := *info
		audioOnly.HasVideo = false
		f, err := w.reversedFile(m, c, &audioOnly)
		if err != nil {
			return nil, err
		}
		path, in, name = w.finalPath(f), 0, m.Name+" 倒放"
	} else if path, err = w.mediaPath(m.Path); err != nil {
		return nil, err
	}
	dur := max(m.DurationUs, in+span)
	if c.Reversed {
		dur = span
	}
	mat := w.audioMat(path, name, dur)
	seg := baseSegment(mat["id"].(string), c.StartUs, c.DurationUs, true)
	seg["source_timerange"] = jyRange(in, span)
	seg["clip"] = nil
	seg["hdr_settings"] = nil
	seg["speed"] = constSpeed(c)
	vol := math.Max(0, c.Volume)
	if trackSilent(w.p, t) && (t.SoundKind == "" || !t.Muted) { // 静音的分轨由轨道的静音标记管，音量留着，在剪映里打开就能听
		vol = 0
	}
	seg["volume"] = vol
	if vol > 0 {
		seg["last_nonzero_volume"] = vol
	}
	refs(seg, w.speedMat(c))
	w.fades(seg, c)
	w.audioNotes(c, true)
	if id := w.voiceEffect(c); id != "" {
		refs(seg, id)
	}
	seg["common_keyframes"] = w.keyframes(c, []string{"volume"}, w.p.FPS, jyKeyBase(c, in), 1)
	return seg, nil
}

func (w *jyWriter) textSegment(t *Track, c *Clip) map[string]any {
	text := c.Text
	if strings.TrimSpace(text) == "" {
		return nil
	}
	st := c.Style
	if st == nil {
		st = &TextStyle{Size: 0.055, Color: "#FFFFFF"}
	}
	col, _ := parseColor(firstNonEmpty(st.Color, "#FFFFFF"))
	size := st.Size
	if size <= 0 {
		size = 0.055
	}
	fontSize, zoom := jyFont(size, w.p.Width, w.p.Height)
	style := map[string]any{
		"fill": map[string]any{"alpha": 1.0, "content": map[string]any{"render_type": "solid",
			"solid": map[string]any{"alpha": col.a, "color": col.rgb()}}},
		"range": []int{0, len(utf16.Encode([]rune(text)))}, "size": fontSize,
		"bold": st.Bold, "italic": st.Italic, "underline": false, "strokes": []any{},
	}
	check := 7
	if st.Stroke != "" && st.StrokeW > 0 {
		sc, _ := parseColor(st.Stroke)
		style["strokes"] = []any{map[string]any{"content": map[string]any{"solid": map[string]any{"alpha": sc.a, "color": sc.rgb()}},
			"width": math.Min(0.2, math.Round(st.StrokeW*0.67*1e4)/1e4)}}
		check |= 8
	}
	if st.Shadow != "" {
		sh, _ := parseColor(st.Shadow)
		blur := st.ShadowBlur
		if blur <= 0 {
			blur = 0.3 // 没写时和预览、成片一样
		}
		// 剪映面板的「模糊」0–100，写进草稿要再 /100/6；距离与角度用剪映默认值
		style["shadows"] = []any{map[string]any{"diffuse": math.Round(math.Min(1, blur)*100/6) / 100, "alpha": sh.a, "distance": 5.0,
			"content": map[string]any{"solid": map[string]any{"color": sh.rgb()}}, "angle": -45.0}}
		check |= 32
	}
	if st.Font != "" {
		w.note("文字的字体没有写入剪映草稿，剪映里会用默认字体，中文大小不变，英文宽窄会有差别")
	}
	if hasKeys(c, "opacity") {
		w.note("文字的不透明度关键帧已写入，但剪映对文字可能不生效，打开后请看一眼")
	}
	content, _ := json.Marshal(map[string]any{"styles": []any{style}, "text": text})
	align := 1
	switch st.Align {
	case "left":
		align = 0
	case "right":
		align = 2
	}
	typ := "text"
	if c.Kind == "caption" {
		typ = "subtitle"
	}
	id := jyHexID()
	mat := map[string]any{
		"id": id, "content": string(content), "typesetting": 0, "alignment": align, "letter_spacing": jyLetterSpacing(st.Spacing),
		"line_spacing": jyLineSpacing(st.LineHeight), "line_feed": 1, "line_max_width": jyLineWidth(text, st, size, w.p.Width, w.p.Height), "force_apply_line_max_width": false,
		"check_flag": check, "type": typ, "global_alpha": 1.0,
	}
	if st.Background != "" {
		bg, _ := parseColor(st.Background)
		mat["background_style"] = 1
		mat["background_color"] = bg.hex()
		mat["background_alpha"] = bg.a
		mat["background_round_radius"] = 0.0
		mat["background_height"] = 0.14
		mat["background_width"] = 0.14
		mat["background_horizontal_offset"] = 0.0
		mat["background_vertical_offset"] = 0.0
		mat["check_flag"] = check | 16
	}
	w.addMat("texts", mat)
	seg := baseSegment(id, c.StartUs, c.DurationUs, !t.Hidden)
	set := clipSettings(c)
	k := set["scale"].(map[string]any)["x"].(float64) * zoom
	set["scale"] = map[string]any{"x": k, "y": k}
	seg["clip"] = set
	seg["uniform_scale"] = map[string]any{"on": true, "value": 1.0}
	refs(seg, w.speedMat(nil))
	if st.Animation != "" {
		if a, ok := jyTextIntros[st.Animation]; ok {
			dur := min(c.DurationUs, a.durUs)
			if st.Animation == "karaoke" {
				dur = c.DurationUs // 卡拉OK 跟着整段走
			}
			aid := jyHexID()
			w.addMat("material_animations", map[string]any{"id": aid, "type": "sticker_animation", "multi_language_current": "none",
				"animations": []any{map[string]any{"anim_adjust_params": nil, "platform": "all", "panel": "", "material_type": "sticker",
					"name": a.name, "id": a.effectID, "type": "in", "resource_id": a.resourceID, "start": 0, "duration": dur}}})
			refs(seg, aid)
		} else {
			w.note("文字动画「" + st.Animation + "」在剪映里没有对应，可在剪映里重新添加")
		}
	}
	seg["common_keyframes"] = w.keyframes(c, []string{"x", "y", "scale", "rotation", "opacity"}, w.p.FPS, nil, zoom)
	return seg
}

// transition：花花剪辑的转场挂在后一个片段上（transitionIn），剪映挂在前一个片段上。
func (w *jyWriter) transition(st *jyTrackState, c *Clip) {
	tr := c.Transition
	if tr == nil || tr.DurationUs <= 0 {
		return
	}
	meta, ok := jyTransitions[tr.Kind]
	if !ok {
		meta = jyTransitions["dissolve"]
		w.note("转场「" + tr.Kind + "」在剪映里没有对应，已换成叠化")
	}
	tol := Second / int64(max(1, w.p.FPS))
	for i := len(st.clip) - 1; i >= 0; i-- {
		prev := st.clip[i]
		if abs64(prev.EndUs()-c.StartUs) > tol {
			continue
		}
		dur := min(tr.DurationUs, prev.DurationUs, c.DurationUs)
		id := jyHexID()
		w.addMat("transitions", map[string]any{"category_id": "", "category_name": "", "duration": dur, "effect_id": meta.effectID,
			"id": id, "is_overlap": meta.overlap, "name": meta.name, "platform": "all", "resource_id": meta.resourceID, "type": "transition"})
		refs(st.segs[i], id)
		return
	}
	w.note("片段开头的转场需要前面紧挨着另一个片段，独立的转场已略过")
}

func (w *jyWriter) step(stage string) {
	w.done++
	if w.progress != nil && w.total > 0 {
		w.progress(stage, math.Min(0.95, float64(w.done)/float64(w.total)))
	}
}

func (w *jyWriter) build() error {
	newRate := w.shape.fps > 0 && w.shape.fps != w.p.FPS
	if newRate {
		w.p = regrid(w.p, w.shape.fps)
	}
	spans, rough, err := w.e.duckSpans(w.ctx, w.p, true)
	if err != nil {
		return err
	}
	if note := roughNote(rough); note != "" {
		w.note(note)
	}
	if err := w.openCompounds(); err != nil {
		return err
	}
	if w.to > 0 {
		var notes []string
		w.p, notes = regionProject(w.p, spans, w.from, w.to)
		spans = voiceMap{}
		for _, s := range notes {
			w.note(s)
		}
	}
	infoCache := map[string]*srcInfo{}
	infos := func(path string) (*srcInfo, error) {
		if i, ok := infoCache[path]; ok {
			return i, nil
		}
		i, err := w.e.probeSrc(w.ctx, path)
		if err != nil {
			return nil, err
		}
		infoCache[path] = i
		return i, nil
	}
	if newRate { // 复合片段拆出来的也要对齐
		w.p = regrid(w.p, w.shape.fps)
	}
	if w.shape.frame != nil {
		if err := w.reframe(infos); err != nil {
			return err
		}
	}
	for _, t := range w.p.Tracks {
		w.total += len(t.Clips)
	}
	// 轨道顺序：剪映里越靠后越在上层；主轨须是第一条视频轨
	var order []*Track
	for i := len(w.p.Tracks) - 1; i >= 0; i-- {
		if t := w.p.Tracks[i]; t.Kind == TrackVideo && t.Main {
			order = append(order, t)
		}
	}
	// 画面类（画中画、文字、贴纸）按时间线上的上下顺序写，和预览、成片一致；声音轨放最后
	for _, sound := range []bool{false, true} {
		for i := len(w.p.Tracks) - 1; i >= 0; i-- {
			if t := w.p.Tracks[i]; (t.Kind == TrackAudio) == sound && t.Kind != TrackEffect && !t.Main {
				order = append(order, t)
			}
		}
	}
	for _, t := range order {
		if w.ctx.Err() != nil {
			return w.ctx.Err()
		}
		clips := append([]*Clip(nil), t.Clips...)
		sort.SliceStable(clips, func(i, j int) bool { return clips[i].StartUs < clips[j].StartUs })
		st := &jyTrackState{}
		typ := map[TrackKind]string{TrackVideo: "video", TrackAudio: "audio", TrackText: "text", TrackSticker: "text"}[t.Kind]
		for _, c := range clips {
			if w.ctx.Err() != nil {
				return w.ctx.Err()
			}
			var seg map[string]any
			var err error
			switch {
			case c.Kind == "text" || c.Kind == "caption":
				if !textLike(t.Kind) {
					continue
				}
				seg = w.textSegment(t, c)
			case t.Kind == TrackAudio:
				seg, err = w.audioSegment(t, mixedClip(w.p, t, c, spans.of(c)), infos)
			case t.Kind == TrackVideo:
				seg, err = w.visualSegment(t, mixedClip(w.p, t, c, spans.of(c)), infos)
			}
			w.step("生成剪映草稿")
			if err != nil {
				return err
			}
			if seg == nil {
				continue
			}
			if t.Kind == TrackVideo {
				w.transition(st, c)
			}
			st.segs = append(st.segs, seg)
			st.clip = append(st.clip, c)
		}
		if len(st.segs) == 0 {
			continue
		}
		attr := 0
		if t.Muted && !textLike(t.Kind) {
			attr = 1
		}
		segs := make([]any, len(st.segs))
		for i, s := range st.segs {
			s["render_index"] = len(w.tracks)
			segs[i] = s
		}
		w.segs += len(segs)
		w.tracks = append(w.tracks, map[string]any{"attribute": attr, "flag": 0, "id": jyUUID(), "is_default_name": false,
			"name": t.Name, "segments": segs, "type": typ})
	}
	w.effectTracks()
	return nil
}

func (w *jyWriter) content(draftID string) map[string]any {
	materials := map[string]any{}
	for _, k := range []string{"ai_translates", "audio_balances", "audio_effects", "audio_fades", "audio_track_indexes", "audios",
		"beats", "canvases", "chromas", "color_curves", "common_mask", "digital_humans", "drafts", "effects", "flowers", "green_screens",
		"handwrites", "hsl", "images", "log_color_wheels", "loudnesses", "manual_deformations", "masks", "material_animations",
		"material_colors", "multi_language_refs", "placeholders", "plugin_effects", "primary_color_wheels", "realtime_denoises",
		"shapes", "smart_crops", "smart_relights", "sound_channel_mappings", "speeds", "stickers", "tail_leaders", "text_templates",
		"texts", "time_marks", "transitions", "video_effects", "video_trackings", "videos", "vocal_beautifys", "vocal_separations"} {
		if v := w.mats[k]; len(v) > 0 {
			materials[k] = v
		} else {
			materials[k] = []any{}
		}
	}
	plat := map[string]any{"app_id": 3704, "app_source": "lv", "app_version": "5.9.0", "os": w.os()}
	return map[string]any{
		"canvas_config": map[string]any{"width": w.p.Width, "height": w.p.Height, "ratio": "original"},
		"color_space":   0,
		"config": map[string]any{"adjust_max_index": 1, "attachment_info": []any{}, "combination_max_index": 1, "export_range": nil,
			"extract_audio_last_index": 1, "lyrics_recognition_id": "", "lyrics_sync": true, "lyrics_taskinfo": []any{},
			"maintrack_adsorb": true, "material_save_mode": 0, "multi_language_current": "none", "multi_language_list": []any{},
			"multi_language_main": "none", "multi_language_mode": "none", "original_sound_last_index": 1, "record_audio_last_index": 1,
			"sticker_max_index": 1, "subtitle_keywords_config": nil, "subtitle_recognition_id": "", "subtitle_sync": true,
			"subtitle_taskinfo": []any{}, "system_font_list": []any{}, "video_mute": false, "zoom_info_params": nil},
		"cover": nil, "create_time": 0, "duration": w.duration(), "extra_info": nil, "fps": float64(max(1, w.p.FPS)),
		"free_render_index_mode_on": false, "group_container": nil, "id": draftID, "keyframe_graph_list": []any{},
		"keyframes": map[string]any{"adjusts": []any{}, "audios": []any{}, "effects": []any{}, "filters": []any{},
			"handwrites": []any{}, "stickers": []any{}, "texts": []any{}, "videos": []any{}},
		"last_modified_platform": plat, "platform": plat, "materials": materials, "mutable_config": nil,
		"name": "", "new_version": "110.0.0", "relationships": []any{}, "render_index_track_mode_on": false,
		"retouch_cover": nil, "source": "default", "static_cover_image_path": "", "time_marks": w.timeMarks(),
		"tracks": w.tracks, "update_time": 0, "version": 360000,
	}
}

func (w *jyWriter) duration() int64 {
	if w.to > 0 {
		return w.to - w.from
	}
	return w.p.DurationUs()
}

// timeMarks 时间线标记。条目的结构和真实草稿里片段标记的一致：颜色是 #rrggbb，时间是微秒，没有标记时为空值。
func (w *jyWriter) timeMarks() any {
	if len(w.p.Markers) == 0 {
		return nil
	}
	ms := append([]*Marker(nil), w.p.Markers...)
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].AtUs < ms[j].AtUs })
	items := make([]any, len(ms))
	for i, m := range ms {
		col, ok := parseColor(m.Color)
		if !ok {
			col, _ = parseColor("#00c1cd") // 剪映标记的默认颜色
		}
		title := strings.TrimSpace(m.Label)
		if title == "" {
			title = fmt.Sprintf("标记 %02d", i+1)
		}
		items[i] = map[string]any{"id": jyUUID(), "title": title, "color": col.hex(), "time_range": jyRange(max(0, m.AtUs), 0)}
	}
	return map[string]any{"id": jyUUID(), "mark_items": items}
}

// ---------- 字号 ----------

// 剪映字号 1 在短边 1080 的画布上约 1080/145 ≈ 7.4 像素，横屏竖屏都按短边算（依据和误差见 docs/agent-edit/reports/AE-10.md）。
const (
	jyFontPerShortSide = 145.0
	jyMinFont          = 5.0 // 剪映面板上的最小字号，更小的字用片段缩放
)

// jyFont 把花花的字号（相对画布高）换成剪映字号和片段缩放。字号取整，零头和下限以下的部分都交给缩放，
// 剪映面板显示、改字号时都不会再取整走样。
func jyFont(size float64, width, height int) (font, zoom float64) {
	short := float64(max(1, min(width, height)))
	want := size * float64(height) / short * jyFontPerShortSide
	font = math.Max(jyMinFont, math.Round(want))
	return font, math.Round(want/font*1e4) / 1e4
}

// jyLineWidth 剪映自动换行的行宽（占画布宽）。花花的预览和成片只在回车处换行，放得下的行不能让剪映再折一次。
func jyLineWidth(text string, st *TextStyle, size float64, width, height int) float64 {
	widest := 0.0
	for _, ln := range strings.Split(text, "\n") {
		w := 0.0
		for _, r := range ln {
			if r >= 0x2E80 {
				w++
			} else {
				w += 0.6
			}
			w += st.Spacing
		}
		widest = math.Max(widest, w)
	}
	if widest*size*float64(height)/float64(max(1, width)) > 0.78 {
		return 1
	}
	return 0.82
}

func (w *jyWriter) os() string {
	switch {
	case w.root == "" && runtime.GOOS == "darwin", strings.HasPrefix(w.root, "/") && !strings.HasPrefix(w.root, "//"):
		return "mac"
	}
	return "windows"
}

func (w *jyWriter) meta(draftID, name string) map[string]any {
	now := time.Now().UnixMicro()
	local := w.local
	if local == nil {
		local = []any{}
	}
	return map[string]any{
		"cloud_package_completed_time": "", "draft_cloud_capcut_purchase_info": "", "draft_cloud_last_action_download": false,
		"draft_cloud_materials": []any{}, "draft_cloud_purchase_info": "", "draft_cloud_template_id": "",
		"draft_cloud_tutorial_info": "", "draft_cloud_videocut_purchase_info": "", "draft_cover": "", "draft_deeplink_url": "",
		"draft_enterprise_info": map[string]any{"draft_enterprise_extra": "", "draft_enterprise_id": "", "draft_enterprise_name": "", "enterprise_material": []any{}},
		"draft_fold_path":       w.foldPath(), "draft_id": draftID, "draft_is_ai_packaging_used": false,
		"draft_is_ai_shorts": false, "draft_is_ai_translate": false, "draft_is_article_video_draft": false,
		"draft_is_from_deeplink": "false", "draft_is_invisible": false,
		"draft_materials": []any{
			map[string]any{"type": 0, "value": local}, map[string]any{"type": 1, "value": []any{}}, map[string]any{"type": 2, "value": []any{}},
			map[string]any{"type": 3, "value": []any{}}, map[string]any{"type": 6, "value": []any{}}, map[string]any{"type": 7, "value": []any{}},
			map[string]any{"type": 8, "value": []any{}},
		},
		"draft_materials_copied_info": []any{}, "draft_name": name, "draft_new_version": "", "draft_removable_storage_device": "",
		"draft_root_path": w.rootPath(), "draft_segment_extra_info": []any{}, "draft_timeline_materials_size_": 0,
		"tm_draft_cloud_completed": "", "tm_draft_cloud_modified": 0, "tm_draft_create": now, "tm_draft_modified": now,
		"tm_draft_removed": 0, "tm_duration": w.duration(),
	}
}

// JianyingRoot：剪映草稿目录（设置 > 自动发现 > 导出目录下的「剪映草稿」）。
func (e *Engine) JianyingRoot() string {
	if d := strings.TrimSpace(e.GetSettings().JianyingDir); d != "" {
		return d
	}
	if d := timeline.DiscoverJianyingDraftRoot(); d != "" {
		return d
	}
	return filepath.Join(e.exportDir(), "剪映草稿")
}

// WriteJianyingDraft 生成草稿到 finalDir（已存在则报错）。复制素材时可以给 draftRoot：草稿要拷去的那台电脑的剪映草稿目录。
// 先写到同级暂存目录，写完整体改名，避免剪映读到半个草稿。
func (e *Engine) WriteJianyingDraft(ctx context.Context, p *Project, finalDir, workDir string, copyMedia bool, draftRoot string, progress func(string, float64)) (*JianyingResult, error) {
	return e.writeJianying(ctx, p, 0, 0, finalDir, workDir, copyMedia, draftRoot, jyShape{}, progress)
}

// writeJianying 同上，to > 0 时只写时间线的 [from, to) 这一段。
func (e *Engine) writeJianying(ctx context.Context, p *Project, from, to int64, finalDir, workDir string, copyMedia bool, draftRoot string, shape jyShape, progress func(string, float64)) (*JianyingResult, error) {
	if p.DurationUs() <= 0 {
		return nil, errors.New("时间线是空的")
	}
	if !copyMedia { // 引用原文件时素材不在草稿里，换电脑一定打不开，不改路径
		draftRoot = ""
	}
	draftRoot, err := cleanDraftRoot(draftRoot)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(finalDir); err == nil {
		return nil, fmt.Errorf("草稿已存在：%s", finalDir)
	}
	parent := filepath.Dir(finalDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建草稿目录：%w", err)
	}
	stage := filepath.Join(parent, ".huahua-jy-"+jyHexID()[:10])
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if workDir == "" {
		workDir = filepath.Join(stage, ".work")
	}
	w := &jyWriter{from: from, to: to, e: e, ctx: ctx, p: p, stage: stage, final: finalDir, copyMedia: copyMedia, root: draftRoot, shape: shape, work: workDir, progress: progress,
		mats: map[string][]any{}, matByFP: map[string]map[string]any{}, copied: map[string]string{}, warn: map[string]bool{}}
	if err := w.build(); err != nil {
		return nil, err
	}
	if w.segs == 0 {
		return nil, errors.New("没有可以写入剪映的片段")
	}
	_ = os.RemoveAll(filepath.Join(stage, ".work"))
	draftID := jyUUID()
	name := filepath.Base(finalDir)
	for file, v := range map[string]any{"draft_content.json": w.content(draftID), "draft_meta_info.json": w.meta(draftID, name)} {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(stage, file), b, 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(stage, finalDir); err != nil {
		return nil, fmt.Errorf("写入草稿目录失败：%w", err)
	}
	// 已有剪映索引（root_meta_info.json）的目录里顺便登记，剪映首页立刻能看到
	if draftRoot != "" { // 登记会把路径改回本机，这份草稿是给另一台电脑的
		w.note("素材路径按 " + draftRoot + " 写好了：把整个草稿文件夹拷到那个目录下，不要改文件夹名字")
	} else if _, err := os.Stat(filepath.Join(parent, "root_meta_info.json")); err == nil {
		if err := timeline.UpsertDraftInRootMetaInfo(finalDir, parent); err != nil {
			w.note("草稿已生成，但登记到剪映草稿列表失败；重启剪映后即可看到")
		}
	}
	return &JianyingResult{DraftDir: finalDir, Segments: w.segs, Warnings: w.warns}, nil
}

var jyBlendNames = map[string]string{"multiply": "正片叠底", "screen": "滤色", "overlay": "叠加", "lighten": "变亮", "darken": "变暗", "add": "线性减淡"}

// jyBlurLevel 剪映的背景模糊只有四档。
func jyBlurLevel(v float64) float64 {
	if v <= 0 {
		v = 0.5
	}
	levels := []float64{0.0625, 0.375, 0.75, 1.0}
	best := levels[0]
	for _, l := range levels {
		if math.Abs(l-v) < math.Abs(best-v) {
			best = l
		}
	}
	return best
}

// 字距：花花剪辑按字号的比例；剪映的 letter_spacing 每 0.05 约等于面板上的 1 格（1 格 ≈ 字号的 5%）。
func jyLetterSpacing(v float64) float64 {
	return math.Round(math.Max(-0.2, math.Min(1, v))*1e4) / 1e4
}

// 行距：花花剪辑是行高倍数（默认 1.25）；剪映默认 0.02，每 0.05 一格。
func jyLineSpacing(lh float64) float64 {
	if lh <= 0 {
		return 0.02
	}
	return math.Round((0.02+(lh-1.25))*1e4) / 1e4
}

// audioNotes：剪映草稿里写不进去的音频设置。voiceOK 表示变声已写成音频特效（纯音频片段）。
func (w *jyWriter) audioNotes(c *Clip, voiceOK bool) {
	if c.Denoise || c.Enhance {
		w.note("降噪 / 人声增强没有写入剪映草稿，可在剪映「音频」里重新打开")
	}
	if c.Voice != "" && (!voiceOK || jyVoices[c.Voice].name == "") {
		w.note("视频片段的变声没有写入剪映草稿，可在剪映「音频 → 变声」里重新选")
	}
}

type jyEffectMeta struct {
	name, resourceID, effectID string
	tone                       bool // 音色类（变声）；否则是场景音
	params                     []jyParam
}

type jyParam struct {
	name           string
	def, min, max_ float64
}

// 剪映内置资源 ID（与剪映素材库一致，来自公开的剪映草稿格式资料）。
var jyMixModes = map[string]jyEffectMeta{
	"multiply": {name: "正片叠底", resourceID: "6758325895519277582", effectID: "871333"},
	"screen":   {name: "滤色", resourceID: "6758325170760323597", effectID: "871339"},
	"overlay":  {name: "叠加", resourceID: "6758324989931295240", effectID: "871340"},
	"lighten":  {name: "变亮", resourceID: "6758324919789949453", effectID: "871341"},
	"darken":   {name: "变暗", resourceID: "6758324839670354445", effectID: "871342"},
}

var jyVoices = map[string]jyEffectMeta{
	"chipmunk": {name: "花栗鼠", resourceID: "7018011553081332231", effectID: "2672752", tone: true,
		params: []jyParam{{"音调", 0.5, 0, 1}, {"音色", 0.5, 0, 1}}},
	"deep": {name: "大叔", resourceID: "7020344898033291790", effectID: "2672760", tone: true,
		params: []jyParam{{"音调", 0.834, 0, 1}, {"音色", 1, 0, 1}}},
	"robot": {name: "机器人", resourceID: "7018011705414259213", effectID: "2672750", tone: true,
		params: []jyParam{{"强弱", 1, 0, 1}}},
	"echo": {name: "回音", resourceID: "7018011608408396325", effectID: "5723901",
		params: []jyParam{{"change_voice_param_quantity", 0.8, 0, 1}, {"change_voice_param_strength", 0.762, 0, 1}}},
}

// voiceEffect 把变声写成剪映的音频特效，返回素材 ID（没有变声或没有对应时返回空）。
func (w *jyWriter) voiceEffect(c *Clip) string {
	v, ok := jyVoices[c.Voice]
	if !ok {
		return ""
	}
	var ps []any
	for i, p := range v.params {
		ps = append(ps, map[string]any{"default_value": p.def, "max_value": p.max_, "min_value": p.min, "name": p.name,
			"parameterIndex": i, "portIndex": 0, "value": p.def})
	}
	id := jyUUID()
	m := map[string]any{"audio_adjust_params": ps, "id": id, "name": v.name, "resource_id": v.resourceID, "type": "audio_effect"}
	if !v.tone {
		m["category_id"], m["category_name"], m["is_ugc"], m["production_path"] = "sound_effect", "场景音", false, ""
		m["speaker_id"], m["sub_type"], m["time_range"] = "", 1, map[string]any{"duration": 0, "start": 0}
	}
	w.addMat("audio_effects", m)
	return id
}
