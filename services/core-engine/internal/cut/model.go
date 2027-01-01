// Package cut 是花花剪辑（HuahuaCut）独立软件的本机引擎：
// 工程 / 草稿、素材、时间线编辑操作、撤销重做、事件广播、MCP 服务与 AI 服务路由。
//
// 时间单位统一为微秒（int64），与剪映草稿一致，导出剪映草稿时无需换算。
package cut

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

const Second int64 = 1_000_000

type TrackKind string

const (
	TrackVideo TrackKind = "video"
	TrackAudio TrackKind = "audio"
	TrackText  TrackKind = "text"
	// 贴纸轨：放表情 / 图形贴纸（文字类片段），和文本轨一样由界面画好再叠加
	TrackSticker TrackKind = "sticker"
	// 特效轨：特效片段作用在它下面所有画面上（整幅画面加模糊、故障、暗角等）
	TrackEffect TrackKind = "effect"
)

// Project 是一个剪辑草稿的完整状态。
type Project struct {
	AppliedTasks map[string]string `json:"appliedTasks,omitempty"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Ratio        string            `json:"ratio"`
	Width        int               `json:"width"`
	Height       int               `json:"height"`
	FPS          int               `json:"fps"`
	// AutoCanvas：画幅为「原始」且还没有画面素材，第一个导入的视频 / 图片决定画布大小
	AutoCanvas bool      `json:"autoCanvas,omitempty"`
	Script     string    `json:"script,omitempty"`   // 剧本 / 文案：AI 粗剪与配音的依据
	Template   string    `json:"template,omitempty"` // 成片类型：talk | sell | vlog | mix | drama | free
	Cover      string    `json:"cover,omitempty"`
	Rev        int64     `json:"rev"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Media      []*Media  `json:"media"`
	Tracks     []*Track  `json:"tracks"`
	Markers    []*Marker `json:"markers"`
	// Folders：素材面板的文件夹（含空文件夹），「a/b」形式
	Folders []string `json:"folders,omitempty"`
	// SoundDesigns：声音设计的各个版本，见 sound_model.go
	SoundDesigns []*SoundDesign `json:"soundDesigns,omitempty"`
}

type Media struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Kind       string `json:"kind"` // video | audio | image
	DurationUs int64  `json:"durationUs"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	HasAudio   bool   `json:"hasAudio"`
	Source     string `json:"source,omitempty"` // local | ai | library
	Note       string `json:"note,omitempty"`
	// Folder：素材面板里所在的文件夹，「a/b」形式，空 = 最外层
	Folder string `json:"folder,omitempty"`
	// Stamp：导入时文件的大小和修改时间，再次导入时用来判断内容换没换过
	Stamp string `json:"stamp,omitempty"`
	// Edition：文件内容换过几次。缩略图、波形的缓存跟着它换
	Edition int `json:"edition,omitempty"`
	// AddedAt：什么时候导进这份草稿（毫秒），老素材没有。MadeAt：文件的创建时间；MadeByMod 表示取不到创建时间，记的是修改时间
	AddedAt   int64 `json:"addedAt,omitempty"`
	MadeAt    int64 `json:"madeAt,omitempty"`
	MadeByMod bool  `json:"madeByMod,omitempty"`
	// known、renewed 只在一次导入里用：本来就在草稿里、内容换过
	known, renewed bool
	// packed：渲染复合片段的中间视频，上半是颜色，下半是透明度
	packed bool
	// Scene：看过画面后记下的笔记，只给剪辑参考，不会出现在画面上
	Scene *MediaNote `json:"scene,omitempty"`
}

type Track struct {
	AudioRole string    `json:"audioRole,omitempty"` // sfx | music | dialogue | ambience，旧轨留空
	SoundKind string    `json:"soundKind,omitempty"` // 声音设计的类别：full 和五类，见 sound_model.go
	ID        string    `json:"id"`
	Kind      TrackKind `json:"kind"`
	Name      string    `json:"name"`
	Main      bool      `json:"main,omitempty"`
	// Free：主轨关掉磁吸。片段之间可以留空，不再自动首尾相接（只对主轨有意义）
	Free bool `json:"free,omitempty"`
	// Existing drafts default to fixed positions. Only an explicit opt-in
	// can enable main track packing; imported legacy flags do not override it.
	AutoJoin bool `json:"autoJoin,omitempty"`
	FreeOnly bool `json:"freeOnly,omitempty"`
	Muted    bool `json:"muted,omitempty"`
	Locked   bool `json:"locked,omitempty"`
	Hidden   bool `json:"hidden,omitempty"`
	// Solo：独奏。有轨道独奏时，其他轨道都不出声
	Solo bool `json:"solo,omitempty"`
	// VolumeDB：整轨音量，-60..12，0 = 不变
	VolumeDB float64 `json:"volumeDb,omitempty"`
	Clips    []*Clip `json:"clips"`
}

type Transform struct {
	X        float64 `json:"x"`        // 画面中心偏移，-1..1（相对画布半宽）
	Y        float64 `json:"y"`        // -1..1
	Scale    float64 `json:"scale"`    // 1 = 适配画布
	Rotation float64 `json:"rotation"` // 角度
	Opacity  float64 `json:"opacity"`  // 0..1
	FlipX    bool    `json:"flipX,omitempty"`
	FlipY    bool    `json:"flipY,omitempty"`
}

// Crop 裁剪：四边各裁掉素材宽 / 高的比例（0..0.9），裁剪后再适配画布。
type Crop struct {
	L float64 `json:"l"`
	T float64 `json:"t"`
	R float64 `json:"r"`
	B float64 `json:"b"`
}

// Background 背景填充：画面没铺满画布时，空出来的地方用模糊的自身画面或纯色填。
type Background struct {
	Kind  string  `json:"kind"`            // blur | color
	Color string  `json:"color,omitempty"` // kind=color
	Blur  float64 `json:"blur,omitempty"`  // kind=blur，0..1，默认 0.5
}

// ClipAnim 片段动画：入场 / 出场，或整段的组合动画（与入场出场互斥）。
// 求值时展开成关键帧（见 anim.go animKeys），所以预览和导出与关键帧完全一致。
type ClipAnim struct {
	In    string `json:"in,omitempty"`
	InUs  int64  `json:"inUs,omitempty"`
	Out   string `json:"out,omitempty"`
	OutUs int64  `json:"outUs,omitempty"`
	Combo string `json:"combo,omitempty"`
}

type Grade struct {
	Beauty      float64 `json:"beauty,omitempty"` // 0..1 肤色范围内的柔肤
	Look        string  `json:"look,omitempty"`   // 内置滤镜名或 LUT 名
	Intensity   float64 `json:"intensity"`        // 0..1，只管滤镜
	Exposure    float64 `json:"exposure"`         // -1..1
	Contrast    float64 `json:"contrast"`
	Saturation  float64 `json:"saturation"`
	Temperature float64 `json:"temperature"`
	Tint        float64 `json:"tint"`
	// 三段明暗 -1..1，与三个色轮一起算，见 tone.go
	Highlights     float64     `json:"highlights"`
	Midtones       float64     `json:"midtones,omitempty"`
	Shadows        float64     `json:"shadows"`
	ShadowWheel    *WheelPoint `json:"shadowWheel,omitempty"`
	MidtoneWheel   *WheelPoint `json:"midtoneWheel,omitempty"`
	HighlightWheel *WheelPoint `json:"highlightWheel,omitempty"`
	Sharpen        float64     `json:"sharpen,omitempty"`  // 0..1
	Vignette       float64     `json:"vignette,omitempty"` // 0..1
	// LookMix：滤镜按 Intensity 打折。没有这个标记的是老数据，大于 0 就是全强度，见 look.go。滤镜条不看它，一直打折
	LookMix bool `json:"lookMix,omitempty"`
}

type Transition struct {
	Kind       string `json:"kind"` // dissolve | fade_black | wipe_left | wipe_right | zoom | flash | glitch
	DurationUs int64  `json:"durationUs"`
}

// SpeedRamp 曲线变速：Points 为 (t 0..1 片段时间线位置, speed 该处速度)，相邻点之间速度线性变化。
// Preset 为内置曲线名；只给三点时可用 StartSpeed / MidSpeed / EndSpeed。
// 设了曲线时 Clip.Speed 等于曲线的平均速度，所以「时长 × Speed = 素材长度」依然成立。
type SpeedRamp struct {
	Preset     string      `json:"preset,omitempty"`
	Points     []RampPoint `json:"points,omitempty"`
	StartSpeed float64     `json:"startSpeed,omitempty"`
	MidSpeed   float64     `json:"midSpeed,omitempty"`
	EndSpeed   float64     `json:"endSpeed,omitempty"`
}

type RampPoint struct {
	T     float64 `json:"t"`
	Speed float64 `json:"speed"`
}

type TextStyle struct {
	Font       string  `json:"font,omitempty"`
	Size       float64 `json:"size"` // 相对画布高度的比例，0.05 ≈ 常规字幕
	Color      string  `json:"color"`
	Stroke     string  `json:"stroke,omitempty"`
	StrokeW    float64 `json:"strokeWidth,omitempty"`
	Background string  `json:"background,omitempty"`
	Bold       bool    `json:"bold,omitempty"`
	Align      string  `json:"align,omitempty"`     // left | center | right
	Animation  string  `json:"animation,omitempty"` // pop | typewriter | fade | bounce | karaoke
	Highlight  string  `json:"highlight,omitempty"` // 逐字高亮色
	Italic     bool    `json:"italic,omitempty"`
	Shadow     string  `json:"shadow,omitempty"`        // 阴影颜色
	ShadowBlur float64 `json:"shadowBlur,omitempty"`    // 相对字号，0..1
	LineHeight float64 `json:"lineHeight,omitempty"`    // 行距倍数，默认 1.25
	Spacing    float64 `json:"letterSpacing,omitempty"` // 字距，相对字号，-0.2..1
}

// Keyframe 关键帧：AtUs 相对片段起点（时间线时间）。Ease 作用于从本帧到下一帧的这一段：
// linear | in | out | inout | hold。Property：x | y | scale | rotation | opacity | volume，蒙版的见 MaskProps。
type Keyframe struct {
	AtUs     int64   `json:"atUs"`
	Property string  `json:"property"`
	Value    float64 `json:"value"`
	Ease     string  `json:"ease,omitempty"`
}

// Clip 是时间线上的一个片段。视频 / 音频片段引用素材，文本片段自带内容。
type Clip struct {
	SFXMeta *SFXMeta `json:"sfxMeta,omitempty"`
	// SoundDesign：来自哪个声音设计、第几版、哪一类
	SoundDesign *SoundMark  `json:"soundDesign,omitempty"`
	ID          string      `json:"id"`
	MediaID     string      `json:"mediaId,omitempty"`
	Kind        string      `json:"kind"` // video | image | audio | text | caption | solid | freeze | effect | compound
	Name        string      `json:"name,omitempty"`
	StartUs     int64       `json:"startUs"`    // 在时间线上的起点
	InUs        int64       `json:"inUs"`       // 素材入点
	DurationUs  int64       `json:"durationUs"` // 在时间线上的长度
	Speed       float64     `json:"speed"`
	Reversed    bool        `json:"reversed,omitempty"`
	Volume      float64     `json:"volume"` // 1 = 原声
	FadeInUs    int64       `json:"fadeInUs,omitempty"`
	FadeOutUs   int64       `json:"fadeOutUs,omitempty"`
	Transform   Transform   `json:"transform"`
	Grade       *Grade      `json:"grade,omitempty"`
	Effects     []string    `json:"effects,omitempty"`
	Ramp        *SpeedRamp  `json:"ramp,omitempty"`
	Transition  *Transition `json:"transitionIn,omitempty"`
	Text        string      `json:"text,omitempty"`
	Style       *TextStyle  `json:"style,omitempty"`
	Color       string      `json:"color,omitempty"` // solid 色块
	Keyframes   []Keyframe  `json:"keyframes,omitempty"`
	LinkedTo    string      `json:"linkedTo,omitempty"`  // 字幕 ↔ 对白片段
	DuckDB      float64     `json:"duckDb,omitempty"`    // 有人声时压低多少，-60..0，0 = 不压低
	DuckUnder   []string    `json:"duckUnder,omitempty"` // 只在这些轨道有声时压低；空 = 自动判断人声
	Crop        *Crop       `json:"crop,omitempty"`
	Blend       string      `json:"blend,omitempty"` // normal | multiply | screen | overlay | lighten | darken | add
	Background  *Background `json:"background,omitempty"`
	Anim        *ClipAnim   `json:"anim,omitempty"`
	Mask        *Mask       `json:"mask,omitempty"`     // 蒙版，见 mask.go；特效片段上是作用区域
	Strength    *float64    `json:"strength,omitempty"` // 特效强弱 0..1，不写 = 0.5
	FX          []*Clip     `json:"fx,omitempty"`       // 附在这一段上的特效，见 fx.go
	Compound    *Compound   `json:"compound,omitempty"` // 复合片段的内容，见 compound.go
	Denoise     bool        `json:"denoise,omitempty"`  // 音频降噪
	Enhance     bool        `json:"enhance,omitempty"`  // 人声增强
	Voice       string      `json:"voice,omitempty"`    // 变声：chipmunk | deep | robot | echo
	Film        string      `json:"film,omitempty"`     // 一键成片放的，见 film_build.go；再做一次时只换这些
}

func (c *Clip) EndUs() int64 { return c.StartUs + c.DurationUs }

type Marker struct {
	ID    string `json:"id"`
	AtUs  int64  `json:"atUs"`
	Label string `json:"label,omitempty"`
	Color string `json:"color,omitempty"`
}

// ProjectSummary 用于首页草稿网格。
type ProjectSummary struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Ratio      string    `json:"ratio"`
	Cover      string    `json:"cover,omitempty"`
	DurationUs int64     `json:"durationUs"`
	ClipCount  int       `json:"clipCount"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (p *Project) Summary() ProjectSummary {
	n := 0
	for _, t := range p.Tracks {
		n += len(t.Clips)
	}
	return ProjectSummary{ID: p.ID, Name: p.Name, Ratio: p.Ratio, Cover: p.Cover, DurationUs: p.DurationUs(), ClipCount: n, UpdatedAt: p.UpdatedAt}
}

func (p *Project) DurationUs() int64 {
	var end int64
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if e := c.EndUs(); e > end {
				end = e
			}
		}
	}
	return end
}

func (p *Project) FindTrack(id string) *Track {
	for _, t := range p.Tracks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (p *Project) FindClip(id string) (*Track, int, *Clip) {
	for _, t := range p.Tracks {
		for i, c := range t.Clips {
			if c.ID == id {
				return t, i, c
			}
		}
	}
	return nil, -1, nil
}

func (p *Project) FindMedia(id string) *Media {
	for _, m := range p.Media {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// magnetic：主轨且开着磁吸。
func (t *Track) magnetic() bool { return t.Main && !t.Free && !t.FreeOnly }

func (p *Project) MainTrack() *Track {
	for _, t := range p.Tracks {
		if t.Main {
			return t
		}
	}
	return nil
}

var ratioDims = map[string][2]int{
	"9:16": {1080, 1920},
	"16:9": {1920, 1080},
	"1:1":  {1080, 1080},
	"4:3":  {1440, 1080},
	"3:4":  {1080, 1440},
	"21:9": {2560, 1080},
}

// RatioOriginal：画布跟随素材实际大小（第一个画面素材），导出时再选分辨率。
const RatioOriginal = "original"

func dimsForRatio(r string) (string, int, int) {
	if r == RatioOriginal {
		return r, 1920, 1080 // 占位，导入第一个画面素材后改成素材大小
	}
	if d, ok := ratioDims[r]; ok {
		return r, d[0], d[1]
	}
	return "9:16", 1080, 1920
}

// dimsForRatioShort：按短边（720 / 1080 / 1440 / 2160）缩放画布，宽高取偶数。
func dimsForRatioShort(r string, short int) (string, int, int) {
	r, w, h := dimsForRatio(r)
	switch short {
	case 720, 1080, 1440, 2160:
	default:
		return r, w, h
	}
	base := min(w, h)
	even := func(v int) int { return (v*short/base + 1) &^ 1 }
	return r, even(w), even(h)
}

// Templates 是新建时可选的成片类型（AI 粗剪按类型选择剪法）。
var Templates = map[string]string{
	"talk": "口播", "sell": "带货", "vlog": "Vlog", "mix": "混剪", "drama": "短剧 / 影视解说", "free": "自由剪辑",
}

// NewProject 创建带默认轨道（文本 / 主视频 / 音频）的空草稿。
func NewProject(name, ratio string) *Project {
	r, w, h := dimsForRatio(ratio)
	if name == "" {
		name = time.Now().Format("草稿 01-02 15:04")
	}
	now := time.Now()
	return &Project{
		ID: newID("p"), Name: name, Ratio: r, Width: w, Height: h, FPS: 25, AutoCanvas: r == RatioOriginal,
		CreatedAt: now, UpdatedAt: now,
		Media: []*Media{}, Markers: []*Marker{},
		Tracks: []*Track{
			{ID: newID("t"), Kind: TrackText, Name: "文本", Clips: []*Clip{}},
			{ID: newID("t"), Kind: TrackVideo, Name: "主轨", Main: true, Clips: []*Clip{}},
			{ID: newID("t"), Kind: TrackAudio, Name: "音频", Clips: []*Clip{}},
		},
	}
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func defaultTransform() Transform { return Transform{Scale: 1, Opacity: 1} }

// canvasFromMedia：「原始」画幅时按素材实际大小定画布（宽高取偶数）。short>0 时再按短边缩放。
func canvasFromMedia(m *Media, short int) (int, int, bool) {
	if m == nil || (m.Kind != "video" && m.Kind != "image") || m.Width <= 0 || m.Height <= 0 {
		return 0, 0, false
	}
	w, h := m.Width, m.Height
	if short > 0 && min(w, h) != short {
		base := min(w, h)
		w, h = w*short/base, h*short/base
	}
	return (w + 1) &^ 1, (h + 1) &^ 1, true
}

// firstVisualMedia：主轨第一个画面片段的素材，没有时取素材库里第一个视频 / 图片。
func firstVisualMedia(p *Project) *Media {
	for _, t := range p.Tracks {
		if !t.Main {
			continue
		}
		for _, c := range t.Clips {
			if m := p.FindMedia(c.MediaID); m != nil && (m.Kind == "video" || m.Kind == "image") && m.Width > 0 {
				return m
			}
		}
	}
	for _, m := range p.Media {
		if (m.Kind == "video" || m.Kind == "image") && m.Width > 0 {
			return m
		}
	}
	return nil
}

// textLike：文本轨和贴纸轨都是「界面画、导出叠加」的文字类轨道。
func textLike(k TrackKind) bool { return k == TrackText || k == TrackSticker }

// EffectNames：特效轨 / 片段特效可用的特效。
var EffectNames = map[string]string{
	"shake": "抖动", "blur": "模糊", "glow": "光晕", "glitch": "故障", "vignette": "暗角", "pulse": "心跳", "rgb": "RGB 分离", "grain": "颗粒",
	"mosaic": "马赛克", fxFilter: "滤镜", fxAdjust: "调节",
}
