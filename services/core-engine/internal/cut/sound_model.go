package cut

import (
	"encoding/json"
	"slices"
	"time"
)

// 声音设计写进工程的字段和本机接口的类型。界面按这里取值，改动前先和 SD-05 说。
// 工程文件和本机接口里只有积分，没有密钥、供应商、模型名和成本。

// 五类声音，永远按这个顺序；完整音轨排在最前面，只由交付产生，不能选。
const soundFull = "full"

var soundKinds = []string{"fx", "foley", "music", "voice", "ambience"}

var soundTitles = map[string]string{soundFull: "完整音轨", "fx": "特殊音效", "foley": "拟音", "music": "音乐", "voice": "人声", "ambience": "环境声"}

// soundRole 轨道的 audioRole 沿用旧取值，旧版本和 MCP 照样认得。
func soundRole(kind string) string {
	switch kind {
	case "music", "ambience":
		return kind
	case "voice":
		return "dialogue"
	}
	return "sfx"
}

// soundRank 写轨顺序：完整音轨、再按五类。
func soundRank(kind string) int { return slices.Index(soundKinds, kind) }

// SoundMark 记在片段上：来自哪个设计、第几版、哪一类。
type SoundMark struct {
	DesignID string `json:"designId"`
	Version  int    `json:"version"`
	Kind     string `json:"kind"`
}

// SoundDesign 是工程里的一个声音设计：同一选区的几版都在这里，旧版的素材也留着。
type SoundDesign struct {
	ID         string          `json:"id"`
	Action     string          `json:"action"`           // design | split
	Source     string          `json:"source,omitempty"` // 拆分的是哪一段
	StartUs    int64           `json:"startUs"`          // 生成时的选区
	DurationUs int64           `json:"durationUs"`
	Current    int             `json:"current"` // 时间线上放的是第几版
	Versions   []*SoundVersion `json:"versions"`
	// 调低原声以前的样子，换成「保留」时照这个还原
	Original  string          `json:"original,omitempty"` // keep | low | mute
	Originals []soundOriginal `json:"originals,omitempty"`
}

type SoundVersion struct {
	Version   int         `json:"version"`
	Kinds     []string    `json:"kinds"`
	Partial   bool        `json:"partial,omitempty"` // 只有完整音轨，没拆成
	Tracks    []SoundTake `json:"tracks"`
	CreatedAt time.Time   `json:"createdAt"`
}

// SoundTake 是一条声音。Volume 是智能混音给的音量，切换版本时据此换算用户自己调过多少。
type SoundTake struct {
	Kind       string  `json:"kind"`
	MediaID    string  `json:"mediaId"`
	DurationUs int64   `json:"durationUs"`
	Volume     float64 `json:"volume"`
}

type soundOriginal struct {
	ClipID string     `json:"clipId"`
	Volume float64    `json:"volume"`
	Keys   []Keyframe `json:"keys,omitempty"`
	After  string     `json:"after"` // 调过以后的指纹；用户又改过就不再动它
}

func (p *Project) soundDesign(id string) *SoundDesign {
	for _, d := range p.SoundDesigns {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (d *SoundDesign) version(n int) *SoundVersion {
	for _, v := range d.Versions {
		if v.Version == n {
			return v
		}
	}
	return nil
}

func (v *SoundVersion) hasFull() bool {
	return slices.ContainsFunc(v.Tracks, func(t SoundTake) bool { return t.Kind == soundFull })
}

// ---------- 本机接口 ----------

type SoundKindInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Open   bool   `json:"open"`
	Micros *int64 `json:"micros"` // 积分单价（微积分 / 秒），没填为空
}

// SoundConfig 逐项列出，服务端多给的字段不会带到界面。
type SoundConfig struct {
	Version       string          `json:"version"`
	Mode          string          `json:"mode"`
	Open          bool            `json:"open"`
	Reason        string          `json:"reason"`
	MinDesignUs   int64           `json:"minDesignUs"`
	MinSplitUs    int64           `json:"minSplitUs"`
	MaxUs         int64           `json:"maxUs"`
	BaseMicros    *int64          `json:"baseMicros"`
	SplitMicros   *int64          `json:"splitMicros"`
	SplitOpen     bool            `json:"splitOpen"`
	Kinds         []SoundKindInfo `json:"kinds"`
	DiscountPpm   int64           `json:"discountPpm"`
	BalanceMicros int64           `json:"balanceMicros"`
	LoggedIn      bool            `json:"loggedIn"`
	Online        bool            `json:"online"`
}

type SoundLine struct {
	ID     string `json:"id"`
	Micros int64  `json:"micros"`
}

// soundCount 轨道条数。服务端给条数或类别列表都认，给界面的总是条数。
type soundCount int

func (n *soundCount) UnmarshalJSON(b []byte) error {
	var list []string
	if json.Unmarshal(b, &list) == nil {
		*n = soundCount(len(list))
		return nil
	}
	var v int
	err := json.Unmarshal(b, &v)
	*n = soundCount(v)
	return err
}

type SoundQuote struct {
	QuoteID       string      `json:"quoteId"`
	Lines         []SoundLine `json:"lines"`
	TotalMicros   int64       `json:"totalMicros"`
	PayableMicros int64       `json:"payableMicros"`
	BalanceMicros int64       `json:"balanceMicros"`
	Tracks        soundCount  `json:"tracks"`
	ExpiresAt     any         `json:"expiresAt"`
	ConfigVersion string      `json:"configVersion"`
	StartUs       int64       `json:"startUs"`
	DurationUs    int64       `json:"durationUs"`
}

// 步骤。done、partial、failed 不再变化；needsPlace 等用户选放哪。
const (
	soundRead     = "read"
	soundGenerate = "generate"
	soundSplit    = "split"
	soundMix      = "mix"
	soundWrite    = "write"
	soundDone     = "done"
	soundPartial  = "partial"
	soundFailed   = "failed"
	soundNeeds    = "needsPlace"
)

// LocalJob 是界面看到的任务。Error 有值而步骤还没结束时是暂停的原因（离线、要登录、磁盘满），会自动继续。
type LocalJob struct {
	JobID         string       `json:"jobId"` // 本机编号
	RequestID     string       `json:"requestId"`
	ProjectID     string       `json:"projectId"`
	DesignID      string       `json:"designId"`
	Version       int          `json:"version"`
	Action        string       `json:"action"`
	Kinds         []string     `json:"kinds"`
	StartUs       int64        `json:"startUs"`
	DurationUs    int64        `json:"durationUs"`
	Step          string       `json:"step"`
	Percent       int          `json:"percent"`
	Estimated     bool         `json:"estimated"`
	Paused        bool         `json:"paused"`
	Tracks        []LocalTrack `json:"tracks"` // 会交付的全部轨道，从一开始就按顺序列出
	Empty         []string     `json:"empty"`  // 拆出来全静音的类：不写入、不收费
	PayableMicros int64        `json:"payableMicros"`
	ChargedMicros int64        `json:"chargedMicros"`
	BalanceMicros int64        `json:"balanceMicros"`
	Note          string       `json:"note,omitempty"` // 顺便告诉用户的一句话，不是错误
	Error         *SoundError  `json:"error"`
	CreatedAt     time.Time    `json:"createdAt"`
}

// LocalTrack 的 Percent 只在下载时有，是真实进度；写进时间线以后有 ClipID。
type LocalTrack struct {
	Kind    string `json:"kind"`
	Percent *int   `json:"percent,omitempty"`
	ClipID  string `json:"clipId,omitempty"`
	MediaID string `json:"mediaId,omitempty"`
}

// SoundError.Message 直接给用户看。
type SoundError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *SoundError) Error() string { return e.Message }

// SoundOverlap 同一处声音同时响两遍：完整音轨和分轨都开着，或者拆分的原声和分轨都开着。
type SoundOverlap struct {
	DesignID string   `json:"designId"`
	Source   string   `json:"source"`   // 完整音轨（或原声）片段
	ClipIDs  []string `json:"clipIds"`  // 同时开着的分轨片段
	TrackIDs []string `json:"trackIds"` // 这些分轨所在的轨道
	Text     string   `json:"text"`
}
