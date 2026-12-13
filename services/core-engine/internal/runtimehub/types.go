package runtimehub

import (
	"errors"
	"net/http"
	"time"
)

const (
	ComponentFFmpeg     = "ffmpeg"
	ComponentTTS        = "tts"
	ComponentTTS1       = "tts1"
	ComponentTTS2       = "tts2"
	ComponentHuahuaEdit = "huahua-edit"
	ComponentYingce     = "yingce"
	ComponentLxMusic    = "lx-music"
	ComponentLibVLC     = "libvlc"
	ComponentPetPack    = "pet-library"
	ComponentArcade     = "arcade"
	// ComponentRoughcut is the local speech-recognition rough-cut pack (runtime\python.exe + roughcut.py + models/).
	ComponentRoughcut = "drama-roughcut"
)

const (
	StatusReady               = "ready"
	StatusLinkedExisting      = "linked_existing"
	StatusMissingNeedDownload = "missing_need_download"
	StatusDownloading         = "downloading"
	StatusError               = "error"
)

const (
	SourceLinked      = "linked"
	SourceManagedRoot = "managed_root"
	SourceSystemPath  = "system_path"
	SourceCommonDir   = "common_dir"
	SourceLocalHTTP   = "local_service"
)

const (
	StageDownloading     = "downloading"
	StageVerifyingSHA256 = "verifying_sha256"
	StageExtracting      = "extracting"
	StageReady           = "ready"
	StageFailed          = "failed"
	StageCancelled       = "cancelled"
)

const (
	// DefaultFFmpegMirrorURL is a configurable official Windows release mirror for FFmpeg.
	// Users or administrators can override this with a domestic mirror or AWS S3 + CloudFront URL.
	DefaultFFmpegMirrorURL = "https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip"

	// DefaultYingceMirrorURL points to the official Yingce Desktop base package (overlaid to v1.3.23 by host-v3.cjs).
	DefaultYingceMirrorURL = "https://github.com/yongchengjiao2-ctrl/yingce-desktop-releases/releases/download/desktop-v1.3.21/Yingce-1.3.21-win-x64.zip"

	// DefaultRoughcutMirrorURL is the speech-recognition rough-cut pack published on this repository's
	// GitHub Releases (tag runtime-packs). It is a small JSON manifest listing the zip part(s), because
	// a GitHub release asset is limited to 2 GB. HUAHUA_ROUGHCUT_PACK_URL overrides it.
	DefaultRoughcutMirrorURL = "https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/runtime-packs/drama-roughcut.json"

	// Default max uncompressed bytes when extracting a runtime archive (8 GiB covers large TTS bundles).
	DefaultMaxExtractBytes int64 = 8 << 30
)

var (
	ErrInvalidComponent   = errors.New("不支持的运行库组件（仅支持 ffmpeg / tts / tts1 / tts2 / yingce / lx-music / libvlc / drama-roughcut）")
	ErrInvalidPath        = errors.New("运行库路径无效或不存在")
	ErrInvalidURL         = errors.New("下载地址或服务端点 URL 非法")
	ErrValidationFailed   = errors.New("运行库校验未通过")
	ErrDownloadInProgress = errors.New("该组件已有正在进行中的下载安装任务")
	ErrTaskNotFound       = errors.New("指定的下载任务不存在")
	ErrSHA256Mismatch     = errors.New("下载包 SHA-256 校验不匹配，已拦截安装")
	ErrZipSlipDetected    = errors.New("压缩包包含非法路径穿越条目（ZipSlip），已拦截解压")
	ErrForbidden          = errors.New("权限不足：当前模式禁止执行此运行库管理操作")
)

// DetectedCandidate represents one discovered installation of FFmpeg or TTS on the machine.
type DetectedCandidate struct {
	Path          string   `json:"path"`
	Source        string   `json:"source"` // linked | managed_root | system_path | common_dir | local_service
	Version       string   `json:"version,omitempty"`
	FFprobePath   string   `json:"ffprobePath,omitempty"`
	EntryScript   string   `json:"entryScript,omitempty"`
	EndpointURL   string   `json:"endpointUrl,omitempty"`
	EndpointAlive bool     `json:"endpointAlive,omitempty"`
	Complete      bool     `json:"complete,omitempty"`
	TotalSizeGB   float64  `json:"totalSizeGb,omitempty"`
	MissingItems  []string `json:"missingItems,omitempty"`
	Notes         string   `json:"notes,omitempty"`
}

// ComponentStatus describes the live detection / link / managed state of one runtime component.
type ComponentStatus struct {
	Component          string              `json:"component"`
	DisplayName        string              `json:"displayName"`
	Status             string              `json:"status"` // ready | linked_existing | missing_need_download | downloading | error
	Source             string              `json:"source,omitempty"`
	ActivePath         string              `json:"activePath,omitempty"`
	ManagedDir         string              `json:"managedDir"`
	LinkedPath         string              `json:"linkedPath,omitempty"`
	Version            string              `json:"version,omitempty"`
	FFmpegPath         string              `json:"ffmpegPath,omitempty"`
	FFprobePath        string              `json:"ffprobePath,omitempty"`
	PythonPath         string              `json:"pythonPath,omitempty"`
	EntryScript        string              `json:"entryScript,omitempty"`
	EndpointURL        string              `json:"endpointUrl,omitempty"`
	EndpointAlive      bool                `json:"endpointAlive,omitempty"`
	ModelsDir          string              `json:"modelsDir,omitempty"`
	VoicesDir          string              `json:"voicesDir,omitempty"`
	TotalSizeGB        float64             `json:"totalSizeGb,omitempty"`
	Preflight          *TTSPreflightReport `json:"preflight,omitempty"`
	Message            string              `json:"message"`
	ActionHint         string              `json:"actionHint,omitempty"`
	DetectedCandidates []DetectedCandidate `json:"detectedCandidates"`
	ActiveTaskID       string              `json:"activeTaskId,omitempty"`
	DefaultMirrorURL   string              `json:"defaultMirrorUrl,omitempty"`
	UpdatedAt          time.Time           `json:"updatedAt"`
}

// TTSRuntimeInfo is the unified resolved TTS runtime configuration consumed by creation & studio modules.
type TTSRuntimeInfo struct {
	Available         bool                `json:"available"`
	Status            string              `json:"status"`
	UnifiedRoot       string              `json:"unifiedRoot"`
	ModelsDir         string              `json:"modelsDir"`
	VoicesDir         string              `json:"voicesDir"`
	TTS1Path          string              `json:"tts1Path,omitempty"`
	TTS1Script        string              `json:"tts1Script,omitempty"`
	TTS1Endpoint      string              `json:"tts1Endpoint,omitempty"`
	TTS1Alive         bool                `json:"tts1Alive"`
	TTS1Complete      bool                `json:"tts1Complete"`
	TTS1Preflight     *TTSPreflightReport `json:"tts1Preflight,omitempty"`
	TTS2Path          string              `json:"tts2Path,omitempty"`
	TTS2Script        string              `json:"tts2Script,omitempty"`
	TTS2Endpoint      string              `json:"tts2Endpoint,omitempty"`
	TTS2Alive         bool                `json:"tts2Alive"`
	TTS2Complete      bool                `json:"tts2Complete"`
	TTS2Preflight     *TTSPreflightReport `json:"tts2Preflight,omitempty"`
	PreferredEngine   string              `json:"preferredEngine,omitempty"` // tts2 | tts1 | ""
	PreferredEndpoint string              `json:"preferredEndpoint,omitempty"`
	Message           string              `json:"message"`
}

// RuntimeStatusSnapshot is the complete response returned by GET /api/v1/runtimes/status.
type RuntimeStatusSnapshot struct {
	RuntimeRoot      string                      `json:"runtimeRoot"`
	FFmpegManagedDir string                      `json:"ffmpegManagedDir"`
	TTSManagedDir    string                      `json:"ttsManagedDir"`
	TTSModelsDir     string                      `json:"ttsModelsDir"`
	TTSVoicesDir     string                      `json:"ttsVoicesDir"`
	ConfigFile       string                      `json:"configFile"`
	RuntimeLinksFile string                      `json:"runtimeLinksFile,omitempty"`
	ScannedAt        time.Time                   `json:"scannedAt"`
	FFmpeg           *ComponentStatus            `json:"ffmpeg"`
	TTS              TTSRuntimeInfo              `json:"tts"`
	HuahuaEdit       *ComponentStatus            `json:"huahuaEdit,omitempty"`
	Yingce           *ComponentStatus            `json:"yingce,omitempty"`
	LxMusic          *ComponentStatus            `json:"lxMusic,omitempty"`
	LibVLC           *ComponentStatus            `json:"libvlc,omitempty"`
	PetPack          *ComponentStatus            `json:"petPack,omitempty"`
	Roughcut         *ComponentStatus            `json:"roughcut,omitempty"`
	Arcade           *ComponentStatus            `json:"arcade,omitempty"`
	Components       map[string]*ComponentStatus `json:"components"`
	ActiveTasks      []*DownloadTask             `json:"activeTasks"`
}

// DownloadTask tracks an asynchronous runtime download, SHA-256 verification, and safe extraction job.
type DownloadTask struct {
	TaskID           string     `json:"taskId"`
	Component        string     `json:"component"`
	MirrorURL        string     `json:"mirrorUrl"`
	ExpectedSHA256   string     `json:"expectedSha256,omitempty"`
	ActualSHA256     string     `json:"actualSha256,omitempty"`
	TargetDir        string     `json:"targetDir"`
	DownloadedBytes  int64      `json:"downloadedBytes"`
	TotalBytes       int64      `json:"totalBytes"`
	Percent          float64    `json:"percent"`
	SpeedBytesPerSec float64    `json:"speedBytesPerSec"`
	Stage            string     `json:"stage"` // downloading | verifying_sha256 | extracting | ready | failed | cancelled
	ErrorMessage     string     `json:"errorMessage,omitempty"`
	StartedAt        time.Time  `json:"startedAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
}

// DownloadRequest defines parameters for POST /api/v1/runtimes/download.
type DownloadRequest struct {
	Component      string `json:"component"`
	MirrorURL      string `json:"mirrorUrl,omitempty"`
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
}

// LinkRequest defines parameters for POST /api/v1/runtimes/link.
type LinkRequest struct {
	Component   string `json:"component"`
	Path        string `json:"path,omitempty"`
	EndpointURL string `json:"endpointUrl,omitempty"`
}

type linkedRecord struct {
	Path        string    `json:"path,omitempty"`
	EndpointURL string    `json:"endpointUrl,omitempty"`
	LinkedAt    time.Time `json:"linkedAt"`
}

type persistedConfig struct {
	RuntimeRoot   string                  `json:"runtimeRoot"`
	LinkedPaths   map[string]linkedRecord `json:"linkedPaths"`
	CustomMirrors map[string]string       `json:"customMirrors,omitempty"`
	UpdatedAt     time.Time               `json:"updatedAt"`
}

// ManagerOptions configures a runtimehub Manager instance.
type ManagerOptions struct {
	RuntimeRoot             string
	StateDir                string
	DataDir                 string
	RuntimeLinksFile        string
	HTTPClient              *http.Client
	DefaultMirrors          map[string]string
	ExtraFFmpegDirs         []string
	ExtraTTSDirs            []string
	ExtraYingceDirs         []string
	ExtraLxMusicDirs        []string
	ExtraLibVLCDirs         []string
	DisableSystemPathLookup bool
	DisableCommonDirs       bool
	DisableLocalPortProbe   bool
	MaxExtractBytes         int64
	VerifyFFmpegFunc        func(ffmpegPath string) (version string, err error)
}

// RouteOptions configures authentication and RBAC guards when mounting runtimehub HTTP routes.
type RouteOptions struct {
	RequireAuth  func(w http.ResponseWriter, r *http.Request) (userID string, role string, ok bool)
	RequireAdmin func(w http.ResponseWriter, r *http.Request) (userID string, username string, ok bool)
	Mode         string // "local" | "server"
}
