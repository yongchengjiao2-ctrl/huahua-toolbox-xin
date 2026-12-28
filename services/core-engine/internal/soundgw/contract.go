// Package soundgw 是「声音设计」的服务端：报价、冻结、生成、拆分、交付、结算。
//
// 它和 cutgw 的云端锁互不相干：自己的开关、自己的配置、自己的任务库。
// 本文件是各任务共同遵守的约定（docs/sound-design/约定.md），改动要先和总控商量。
package soundgw

import (
	"context"
	"errors"
)

// Kind 是一类声音，也是分轨的标识。Full 只用于交付，不能由用户选择。
type Kind string

const (
	FX       Kind = "fx"       // 特殊音效
	Foley    Kind = "foley"    // 拟音
	Music    Kind = "music"    // 音乐
	Voice    Kind = "voice"    // 人声
	Ambience Kind = "ambience" // 环境声
	Full     Kind = "full"     // 完整音轨
)

// Kinds 是固定顺序：界面、报价明细、拆分提示词、写轨都按它排。
var Kinds = []Kind{FX, Foley, Music, Voice, Ambience}

type Action string

const (
	Design Action = "design" // 看画面生成，再拆分
	Split  Action = "split"  // 拆分已有声音
)

const (
	MinDesignUs int64 = 4_000_000
	MinSplitUs  int64 = 2_000_000
	MaxUs       int64 = 60_000_000
)

type Mode string

const (
	ModeOff  Mode = "off"
	ModeTest Mode = "test" // 只有指定的测试账号能用
	ModeLive Mode = "live"
)

type Status string

const (
	Queued     Status = "queued"
	Generating Status = "generating"
	Splitting  Status = "splitting"
	Settling   Status = "settling"
	Ready      Status = "ready"   // 全部交付
	Partial    Status = "partial" // 有完整音轨，没拆成
	Failed     Status = "failed"  // 没有可用的声音，已退回
)

// Audio 是一条 PCM16 WAV。
type Audio struct {
	Kind       Kind
	Data       []byte
	DurationUs int64
}

type GenerateInput struct {
	RequestID, Prompt string
	Kinds             []Kind
	Video             []byte // 无声 MP4
	DurationUs        int64
}

type SeparateInput struct {
	RequestID  string
	Kinds      []Kind
	WAV        []byte
	DurationUs int64
}

// Provider 由 SD-01 实现。返回前必须校验音频完整。
type Provider interface {
	Generate(context.Context, GenerateInput) (Audio, error)
	Separate(context.Context, SeparateInput) ([]Audio, error)
}

var (
	// ErrRejected：供应商明确拒绝，没有产生费用，可以重试。
	ErrRejected = errors.New("供应商拒绝了这次请求")
	// ErrUncertain：超时或回应不完整，可能已产生成本。绝不能自动重发。
	ErrUncertain = errors.New("供应商结果不确定")
)

// Line 是报价明细的一行。ID 为 "base" 或一个 Kind；拆分也按类各一行，这样静音的类能单独不收。
type Line struct {
	ID     string `json:"id"`
	Micros int64  `json:"micros"`
}

// Order 是冻结前就写进任务库的价格快照，之后改价不影响它。
type Order struct {
	ID, RequestID, UserID, TeamID, ConfigVersion string
	Action                                       Action
	Kinds                                        []Kind
	DurationUs                                   int64
	Lines                                        []Line
	TotalMicros                                  int64 // 折扣前
}

// Ledger 由 SD-02 实现，内部只调用 cutgw.Billing 已有的方法。每个方法对同一订单幂等。
type Ledger interface {
	// Reserve 返回实际冻结的积分（已打会员折扣）。余额不足返回 ErrInsufficient。
	Reserve(context.Context, Order) (reservationID string, reservedMicros int64, err error)
	// Settle 按 delivered 这些明细结算，返回实际扣除。只多不少地退回其余冻结。
	Settle(ctx context.Context, o Order, reservationID string, reservedMicros int64, delivered []string) (chargedMicros int64, err error)
	Refund(ctx context.Context, reservationID, reason string) error
}

var ErrInsufficient = errors.New("积分不足")

// Jobs 由 SD-01 实现，SD-02 的 HTTP 层调用。
type Jobs interface {
	// Create 对同一用户的同一 RequestID 幂等；内容不同返回 ErrConflict。
	Create(ctx context.Context, o Order, prompt string, media []byte) (Job, error)
	Get(ctx context.Context, userID, jobID string) (Job, error)
	ByRequest(ctx context.Context, userID, requestID string) (Job, error)
	Active(ctx context.Context, userID string) ([]Job, error)
	Track(ctx context.Context, userID, jobID string, kind Kind) (Audio, error)
	// Ack：客户端已存好全部声音，服务端可以删除音频。
	Ack(ctx context.Context, userID, jobID string) error
	// Recent 给后台看，新的在前。
	// state 为空、"failed" 或 "review"。
	Recent(ctx context.Context, before, state string, limit int) ([]AdminJob, error)
	Close() error
}

var (
	ErrNotFound = errors.New("没有这个任务")
	ErrConflict = errors.New("同一个请求的内容变了")
	ErrExpired  = errors.New("声音已过保存期")
)

type Job struct {
	ID             string     `json:"jobId"`
	RequestID      string     `json:"requestId"`
	Action         Action     `json:"action"`
	Kinds          []Kind     `json:"kinds"`
	DurationUs     int64      `json:"durationUs"`
	Status         Status     `json:"status"`
	StartedMs      int64      `json:"startedMs"`  // 当前阶段开始的时间
	ExpectedMs     int64      `json:"expectedMs"` // 当前阶段预计用时，按历史估算
	Tracks         []JobTrack `json:"tracks"`
	Empty          []Kind     `json:"empty,omitempty"` // 拆出来全静音的类：不交付、不收费
	Lines          []Line     `json:"lines"`
	ReservedMicros int64      `json:"reservedMicros"`
	ChargedMicros  int64      `json:"chargedMicros"`
	Error          *JobError  `json:"error,omitempty"`
	CreatedMs      int64      `json:"createdMs"`
}

type JobTrack struct {
	Kind       Kind   `json:"kind"`
	DurationUs int64  `json:"durationUs"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
}

// JobError.Message 直接给用户看：中文短句，不含供应商原文、地址或密钥。
type JobError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AdminJob 不含提示词、画面和声音。
type AdminJob struct {
	Job
	UserID      string `json:"userId"`
	Username    string `json:"username"`    // 由 HTTP 层补上
	CostYuanE6  int64  `json:"costYuanE6"`  // 供应商成本估算，百万分之一元
	NeedsReview bool   `json:"needsReview"` // 出现过 ErrUncertain，要和供应商账单核对
}
