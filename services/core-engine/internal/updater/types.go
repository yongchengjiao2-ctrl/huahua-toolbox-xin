package updater

import (
	"net/http"
	"time"
)

// Lifecycle states of the real self-update state machine.
const (
	StatePaused         = "paused"
	StateIdle           = "idle"
	StateChecking       = "checking"
	StateUnconfigured   = "unconfigured"
	StateUpToDate       = "up_to_date"
	StateAvailable      = "available"
	StateDownloading    = "downloading"
	StateVerifying      = "verifying"
	StateReadyToInstall = "ready_to_install"
	StateInstalling     = "installing"
	StateError          = "error"
)

const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
)

// DefaultMinLocalPackageBytes is the minimum size enforced for locally selected offline installers (1 MiB).
const DefaultMinLocalPackageBytes int64 = 1 << 20

// Config is persisted durably at <DataDir>/updater/config.json.
type Config struct {
	ServerURL          string `json:"serverUrl"`
	Channel            string `json:"channel"`
	AutoCheckOnStartup bool   `json:"autoCheckOnStartup"`
	IgnoredVersion     string `json:"ignoredVersion"`
}

// ConfigUpdateRequest accepts partial or full config updates from the workspace UI.
type ConfigUpdateRequest struct {
	ServerURL          *string `json:"serverUrl"`
	Channel            *string `json:"channel"`
	AutoCheckOnStartup *bool   `json:"autoCheckOnStartup"`
	IgnoredVersion     *string `json:"ignoredVersion"`
}

// LatestReleaseInfo describes the remote or locally selected installer package metadata.
type LatestReleaseInfo struct {
	Authoritative          bool   `json:"authoritative,omitempty"`
	Version                string `json:"version"`
	Channel                string `json:"channel"`
	ReleaseNotes           string `json:"releaseNotes"`
	PublishedAt            string `json:"publishedAt"`
	FileName               string `json:"fileName"`
	FileSizeBytes          int64  `json:"fileSizeBytes"`
	SHA256                 string `json:"sha256"`
	DownloadMode           string `json:"downloadMode"`
	DownloadURL            string `json:"downloadUrl"`
	RequireLoginToDownload bool   `json:"requireLoginToDownload"`
	Mandatory              bool   `json:"mandatory"`
	Source                 string `json:"source,omitempty"` // "remote" | "local_file"
}

// UpdateStatus represents the full real-time state snapshot returned by /api/v1/updater/status.
type UpdateStatus struct {
	Transfer           TransferStats      `json:"transfer"`
	CurrentVersion     string             `json:"currentVersion"`
	Mode               string             `json:"mode"` // "local" | "server"
	State              string             `json:"state"`
	HasUpdate          bool               `json:"hasUpdate"`
	IsIgnored          bool               `json:"isIgnored"`
	Release            *LatestReleaseInfo `json:"release,omitempty"`
	DownloadedBytes    int64              `json:"downloadedBytes"`
	TotalBytes         int64              `json:"totalBytes"`
	Percent            float64            `json:"percent"`
	SpeedBytesPerSec   float64            `json:"speedBytesPerSec"`
	ETASeconds         int64              `json:"etaSeconds"`
	LocalFilePath      string             `json:"localFilePath,omitempty"`
	VerifiedSHA256     string             `json:"verifiedSha256,omitempty"`
	LastCheckedAt      string             `json:"lastCheckedAt,omitempty"`
	ServerURL          string             `json:"serverUrl"`
	EffectiveServerURL string             `json:"effectiveServerUrl"`
	Channel            string             `json:"channel"`
	AutoCheckOnStartup bool               `json:"autoCheckOnStartup"`
	IgnoredVersion     string             `json:"ignoredVersion"`
	ErrorMessage       string             `json:"errorMessage,omitempty"`
}

// CheckRequest triggers an update check against the configured or explicitly overridden server URL.
type CheckRequest struct {
	ServerURL  string `json:"serverUrl,omitempty"`
	Channel    string `json:"channel,omitempty"`
	AuthHeader string `json:"-"`
}

// DownloadRequest initiates streaming download and verification of an update package.
type DownloadRequest struct {
	DownloadURL    string `json:"downloadUrl,omitempty"`
	Version        string `json:"version,omitempty"`
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
	FileSizeBytes  int64  `json:"fileSizeBytes,omitempty"`
	AuthHeader     string `json:"-"`
}

// SelectLocalRequest selects an existing offline or NAS installer package for immediate verification.
type SelectLocalRequest struct {
	Path string `json:"path"`
}

// ManagerOptions configures the real Updater Manager.
type ManagerOptions struct {
	DataDir              string
	CurrentVersion       string
	Mode                 string // "local" | "server"
	PublicURL            string
	DefaultServerURL     string
	EnableGitHubFallback bool
	HTTPClient           *http.Client
	Now                  func() time.Time
	MinLocalPackageBytes int64 // Defaults to 1 MiB when <= 0
}
