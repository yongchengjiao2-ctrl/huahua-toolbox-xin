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
)

// Project 是一个剪辑草稿的完整状态。
type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Ratio     string    `json:"ratio"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	FPS       int       `json:"fps"`
	Script    string    `json:"script,omitempty"`   // 剧本 / 文案：AI 粗剪与配音的依据
	Template  string    `json:"template,omitempty"` // 成片类型：talk | sell | vlog | mix | drama | free
	Cover     string    `json:"cover,omitempty"`
	Rev       int64     `json:"rev"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Media     []*Media  `json:"media"`
	Tracks    []*Track  `json:"tracks"`
	Markers   []*Marker `json:"markers"`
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
}

type Track struct {
	ID     string    `json:"id"`
	Kind   TrackKind `json:"kind"`
	Name   string    `json:"name"`
	Main   bool      `json:"main,omitempty"`
	Muted  bool      `json:"muted,omitempty"`
	Locked bool      `json:"locked,omitempty"`
	Hidden bool      `json:"hidden,omitempty"`
	Clips  []*Clip   `json:"clips"`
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
	Look        string  `json:"look,omitempty"` // 内置滤镜名或 LUT 名
	Intensity   float64 `json:"intensity"`      // 0..1
	Exposure    float64 `json:"exposure"`       // -1..1
	Contrast    float64 `json:"contrast"`
	Saturation  float64 `json:"saturation"`
	Temperature float64 `json:"temperature"`
	Tint        float64 `json:"tint"`
	Highlights  float64 `json:"highlights"`
	Shadows     float64 `json:"shadows"`
	Sharpen     float64 `json:"sharpen,omitempty"`  // 0..1
	Vignette    float64 `json:"vignette,omitempty"` // 0..1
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
// linear | in | out | inout | hold。Property：x | y | scale | rotation | opacity | volume。
type Keyframe struct {
	AtUs     int64   `json:"atUs"`
	Property string  `json:"property"`
	Value    float64 `json:"value"`
	Ease     string  `json:"ease,omitempty"`
}

// Clip 是时间线上的一个片段。视频 / 音频片段引用素材，文本片段自带内容。
type Clip struct {
	ID         string      `json:"id"`
	MediaID    string      `json:"mediaId,omitempty"`
	Kind       string      `json:"kind"` // video | image | audio | text | caption | solid
	Name       string      `json:"name,omitempty"`
	StartUs    int64       `json:"startUs"`    // 在时间线上的起点
	InUs       int64       `json:"inUs"`       // 素材入点
	DurationUs int64       `json:"durationUs"` // 在时间线上的长度
	Speed      float64     `json:"speed"`
	Reversed   bool        `json:"reversed,omitempty"`
	Volume     float64     `json:"volume"` // 1 = 原声
	FadeInUs   int64       `json:"fadeInUs,omitempty"`
	FadeOutUs  int64       `json:"fadeOutUs,omitempty"`
	Transform  Transform   `json:"transform"`
	Grade      *Grade      `json:"grade,omitempty"`
	Effects    []string    `json:"effects,omitempty"`
	Ramp       *SpeedRamp  `json:"ramp,omitempty"`
	Transition *Transition `json:"transitionIn,omitempty"`
	Text       string      `json:"text,omitempty"`
	Style      *TextStyle  `json:"style,omitempty"`
	Color      string      `json:"color,omitempty"` // solid 色块
	Keyframes  []Keyframe  `json:"keyframes,omitempty"`
	LinkedTo   string      `json:"linkedTo,omitempty"` // 字幕 ↔ 对白片段
	Crop       *Crop       `json:"crop,omitempty"`
	Blend      string      `json:"blend,omitempty"` // normal | multiply | screen | overlay | lighten | darken | add
	Background *Background `json:"background,omitempty"`
	Anim       *ClipAnim   `json:"anim,omitempty"`
	Denoise    bool        `json:"denoise,omitempty"` // 音频降噪
	Enhance    bool        `json:"enhance,omitempty"` // 人声增强
	Voice      string      `json:"voice,omitempty"`   // 变声：chipmunk | deep | robot | echo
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

func dimsForRatio(r string) (string, int, int) {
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
		ID: newID("p"), Name: name, Ratio: r, Width: w, Height: h, FPS: 30,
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
