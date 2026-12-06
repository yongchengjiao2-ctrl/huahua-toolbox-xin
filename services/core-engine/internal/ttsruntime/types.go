package ttsruntime

import (
	"errors"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

const (
	EngineTTS1 = "tts1" // Index-TTS2 (:7860)
	EngineTTS2 = "tts2" // VoxCPM2 (:8808)

	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "running"
	StateError    = "error"

	PolicyAuto     = "auto"
	PolicyForceCPU = "force_cpu"
	PolicyForceGPU = "force_gpu"

	SyncIdle      = "idle"
	SyncRunning   = "running"
	SyncCompleted = "completed"
	SyncFailed    = "failed"

	MinTTS1DiskBytes int64 = 25 * 1024 * 1024 * 1024 // 25 GiB
	MinTTS2DiskBytes int64 = 20 * 1024 * 1024 * 1024 // 20 GiB
	LowVRAMThreshold       = 22000                   // MiB: 12GB GPUs run VoxCPM2 on CPU while Index-TTS2 uses GPU
)

var (
	ErrInvalidEngine     = errors.New("不支持的 TTS 引擎（仅支持 tts1 / tts2）")
	ErrEngineNotReady    = errors.New("本机 TTS 模型环境不完整，请先完成 4 项环境体检并挂载或同步完整模型包")
	ErrEngineNotRunning  = errors.New("请先在 TTS 配音工作台启动本机 Index-TTS2 或 VoxCPM2 模型服务")
	ErrInvalidOutputDir  = errors.New("输出目录无效或不可写")
	ErrSyncInProgress    = errors.New("该引擎正在同步模型文件，请等待当前任务完成")
	ErrNoDataDriveSpace  = errors.New("除系统盘外没有足够可用空间的数据盘（严禁将 15GB+ 大模型写入系统盘）")
	ErrInvalidSourcePath = errors.New("源共享路径或离线包目录不存在或无效")
)

// GPUInfo reports live GPU and VRAM telemetry probed via nvidia-smi.
type GPUInfo struct {
	Available       bool    `json:"available"`
	Name            string  `json:"name,omitempty"`
	TotalMiB        int     `json:"totalMib"`
	UsedMiB         int     `json:"usedMib"`
	FreeMiB         int     `json:"freeMib"`
	TotalGB         float64 `json:"totalGb"`
	UsedGB          float64 `json:"usedGb"`
	FreeGB          float64 `json:"freeGb"`
	LowVRAM         bool    `json:"lowVram"`
	RecommendedTTS2 string  `json:"recommendedTts2"` // cpu | auto | cuda
	Reason          string  `json:"reason,omitempty"`
	ProbeError      string  `json:"probeError,omitempty"`
}

// SyncJobState tracks background share/offline-package synchronization onto a non-system fixed drive.
type SyncJobState struct {
	Engine       string     `json:"engine"`
	Status       string     `json:"status"` // idle | running | completed | failed
	SourcePath   string     `json:"sourcePath,omitempty"`
	TargetDir    string     `json:"targetDir,omitempty"`
	Stage        string     `json:"stage,omitempty"`
	CopiedFiles  int        `json:"copiedFiles"`
	TotalFiles   int        `json:"totalFiles"`
	CopiedBytes  int64      `json:"copiedBytes"`
	TotalBytes   int64      `json:"totalBytes"`
	Percent      float64    `json:"percent"`
	Message      string     `json:"message,omitempty"`
	ErrorMessage string     `json:"errorMessage,omitempty"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
	UpdatedAt    *time.Time `json:"updatedAt,omitempty"`
	CompletedAt  *time.Time `json:"completedAt,omitempty"`
}

// EngineStatus describes the complete live status and file-level preflight report of tts1 or tts2.
type EngineStatus struct {
	Engine           string                         `json:"engine"`
	DisplayName      string                         `json:"displayName"`
	Port             int                            `json:"port"`
	WebUIURL         string                         `json:"webUiUrl"`
	State            string                         `json:"state"` // stopped | starting | running | error
	PortAlive        bool                           `json:"portAlive"`
	ReusedExternal   bool                           `json:"reusedExternal"`
	PID              int                            `json:"pid,omitempty"`
	ActiveDevice     string                         `json:"activeDevice,omitempty"` // cuda | cpu | auto
	DevicePolicy     string                         `json:"devicePolicy,omitempty"` // auto | force_cpu | force_gpu
	OutputDir        string                         `json:"outputDir,omitempty"`    // TTS1 hot-switchable output dir
	PatchPath        string                         `json:"patchPath,omitempty"`    // TTS1 official webui.py patch
	PatchAvailable   bool                           `json:"patchAvailable,omitempty"`
	ActivePath       string                         `json:"activePath,omitempty"`
	ManagedDir       string                         `json:"managedDir,omitempty"`
	LogFile          string                         `json:"logFile,omitempty"`
	LastError        string                         `json:"lastError,omitempty"`
	StartedAt        *time.Time                     `json:"startedAt,omitempty"`
	Preflight        *runtimehub.TTSPreflightReport `json:"preflight"`
	Sync             *SyncJobState                  `json:"sync,omitempty"`
	RequiredDiskGB   int                            `json:"requiredDiskGb"`
	DiskSpaceOK      bool                           `json:"diskSpaceOk"`
	RecommendedDrive string                         `json:"recommendedDrive,omitempty"`
}

// StatusSnapshot is the unified response for GET /api/v1/tts/status.
type StatusSnapshot struct {
	TTS1             *EngineStatus               `json:"tts1"`
	TTS2             *EngineStatus               `json:"tts2"`
	GPU              GPUInfo                     `json:"gpu"`
	DataDrives       []runtimehub.DriveSpaceInfo `json:"dataDrives"`
	FFmpegAvailable  bool                        `json:"ffmpegAvailable"`
	FFmpegPath       string                      `json:"ffmpegPath,omitempty"`
	OutputConfigPath string                      `json:"outputConfigPath"`
	CheckedAt        time.Time                   `json:"checkedAt"`
}

// StartRequest defines optional parameters for POST /api/v1/tts/{tts1|tts2}/start or restart.
type StartRequest struct {
	DevicePolicy string `json:"devicePolicy,omitempty"` // auto | force_cpu | force_gpu (TTS2)
	OutputDir    string `json:"outputDir,omitempty"`    // Optional TTS1 output dir override
}

// StartResult is returned by StartEngine / RestartEngine.
type StartResult struct {
	OK           bool          `json:"ok"`
	Reused       bool          `json:"reused"`
	Message      string        `json:"message"`
	EngineStatus *EngineStatus `json:"engineStatus"`
}

// SyncShareRequest defines parameters for POST /api/v1/tts/{tts1|tts2}/sync-share.
type SyncShareRequest struct {
	SourcePath  string `json:"sourcePath"`
	TargetDrive string `json:"targetDrive,omitempty"` // Optional e.g. "D:"
}

// GradioSynthRequest defines parameters for POST /api/v1/tts/synthesize-gradio.
type GradioSynthRequest struct {
	Engine             string     `json:"engine,omitempty"`             // tts1 | tts2 | "" (auto detect running)
	Endpoint           string     `json:"endpoint,omitempty"`           // Optional explicit loopback Gradio URL
	Text               string     `json:"text"`                         // Text to synthesize
	ReferenceAudioPath string     `json:"referenceAudioPath,omitempty"` // Local audio file path
	ReferenceAudioData []byte     `json:"-"`                            // Raw uploaded audio bytes
	ReferenceAudioName string     `json:"referenceAudioName,omitempty"`
	EmotionControlMode int        `json:"emotionControlMode,omitempty"` // TTS1: 0=same as speaker, 1=emo ref, 2=vec, 3=emo text
	EmotionWeight      float64    `json:"emotionWeight,omitempty"`      // TTS1: 0.0..1.0 (default 0.65)
	EmotionText        string     `json:"emotionText,omitempty"`        // TTS1 mode=3 or TTS2 control instruction
	EmotionVector      [8]float64 `json:"emotionVector,omitempty"`      // TTS1 mode=2
	ControlInstruction string     `json:"controlInstruction,omitempty"` // TTS2 style/voice description
	UltimateClone      bool       `json:"ultimateClone,omitempty"`      // TTS2 ultimate cloning mode
	PromptText         string     `json:"promptText,omitempty"`         // TTS2 reference transcript
	CFGValue           float64    `json:"cfgValue,omitempty"`           // TTS2 CFG guidance (default 2.0)
	DiTSteps           int        `json:"ditSteps,omitempty"`           // TTS2 inference steps (default 10)
	NormalizeText      *bool      `json:"normalizeText,omitempty"`      // TTS2 text normalization
	DenoisePrompt      bool       `json:"denoisePrompt,omitempty"`      // TTS2 prompt denoise
	Seed               int64      `json:"seed,omitempty"`               // TTS2 seed
}

// GradioSynthResult carries the real WAV audio produced by Index-TTS2 or VoxCPM2.
type GradioSynthResult struct {
	Engine      string    `json:"engine"`
	Endpoint    string    `json:"endpoint"`
	AudioBytes  []byte    `json:"-"`
	FileName    string    `json:"fileName"`
	ContentType string    `json:"contentType"`
	DurationSec float64   `json:"durationSec"`
	SampleRate  int       `json:"sampleRate"`
	ElapsedMs   int64     `json:"elapsedMs"`
	Peaks       []float64 `json:"waveformPeaks,omitempty"`
}

// LogResponse is returned by GET /api/v1/tts/{tts1|tts2}/logs.
type LogResponse struct {
	OK      bool     `json:"ok"`
	Engine  string   `json:"engine"`
	LogFile string   `json:"logFile,omitempty"`
	Lines   []string `json:"lines"`
}
