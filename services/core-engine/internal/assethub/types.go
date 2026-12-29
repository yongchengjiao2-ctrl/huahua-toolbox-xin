package assethub

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Asset kinds supported by the Unified Media Asset Hub (Images & Voices).
const (
	KindImage = "image" // 资产图（角色设定/三视图/场景原画/道具/分镜参考/风格参考）
	KindVoice = "voice" // 声音（角色配音音色/旁白/情绪样本/克隆参考干声/专属音效）
	KindVideo = "video" // 视频（花花画布生成或上传的视频片段，HC-08）
)

// Visibility tiers supporting both local private retention and team/community sharing.
const (
	VisibilityPublic = "public" // 公开共享：所有创作者可见、预览/试听、保存本地、一键连入画布
	VisibilityTeam   = "team"   // 团队共享：登录/团队成员共享浏览、保存本地与连入画布
	VisibilityLocal  = "local"  // 仅自己本地私存：仅作者本人可见、私用与直连画布
)

// Resource safety caps.
const (
	MaxImageFileBytes = 25 << 20  // 25 MiB per image file
	MaxVoiceFileBytes = 50 << 20  // 50 MiB per voice/audio file
	MaxVideoFileBytes = 100 << 20 // 100 MiB per video file (HC-08)
	MaxFilesPerAsset  = 8         // Up to 8 images (e.g. character turnarounds) or audio variants per asset
	MaxNameRunes      = 160
	MaxCategoryRunes  = 64
	MaxDescRunes      = 4000
	MaxPromptRunes    = 8000
	MaxTags           = 24
	MaxTagRunes       = 40
)

// Structured error codes aligned with skillhub conventions.
const (
	ErrCodeInvalidRequest   = "INVALID_REQUEST"
	ErrCodeUnauthorized     = "UNAUTHORIZED"
	ErrCodeForbidden        = "FORBIDDEN"
	ErrCodeNotFound         = "NOT_FOUND"
	ErrCodePayloadTooLarge  = "PAYLOAD_TOO_LARGE"
	ErrCodeUnsupportedMedia = "UNSUPPORTED_MEDIA"
	ErrCodeImportFailed     = "IMPORT_FAILED"
	ErrCodeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	ErrCodeInternal         = "INTERNAL_ERROR"
)

// DefaultImageCategories enumerates built-in categories for Image Assets.
var DefaultImageCategories = []string{
	"角色设定",
	"场景原画",
	"道具武器",
	"分镜参考",
	"画风质感",
}

// DefaultVoiceCategories enumerates built-in categories for Voice & Audio Assets.
var DefaultVoiceCategories = []string{
	"角色配音",
	"旁白解说",
	"情绪样本",
	"克隆参考干声",
	"专属音效",
}

// AssetError represents a structured HTTP/domain error.
type AssetError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
	Details any    `json:"details,omitempty"`
}

func (e *AssetError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func newAssetError(status int, code, message string, details any) *AssetError {
	return &AssetError{
		Status:  status,
		Code:    code,
		Message: message,
		Details: details,
	}
}

// Actor identifies the caller executing an Asset Hub action.
type Actor struct {
	UserID   string
	Username string
	Role     string
	LoggedIn bool
}

// IsAdmin returns true for admin/superadmin roles.
func (a Actor) IsAdmin() bool {
	r := strings.ToLower(strings.TrimSpace(a.Role))
	return r == "admin" || r == "superadmin"
}

// DisplayName returns a friendly non-empty author label.
func (a Actor) DisplayName() string {
	if u := strings.TrimSpace(a.Username); u != "" {
		return u
	}
	if id := strings.TrimSpace(a.UserID); id != "" {
		return id
	}
	return "创作者"
}

// AssetFile describes a single persisted image or audio binary belonging to a MediaAsset.
type AssetFile struct {
	ID          string  `json:"id"`
	Filename    string  `json:"filename"`
	StoredName  string  `json:"storedName,omitempty"`
	MIMEType    string  `json:"mimeType"`
	Format      string  `json:"format"`
	SizeBytes   int64   `json:"sizeBytes"`
	SHA256      string  `json:"sha256,omitempty"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	SampleRate  int     `json:"sampleRate,omitempty"`
	Channels    int     `json:"channels,omitempty"`
	MediaURL    string  `json:"mediaUrl"`
	RoleLabel   string  `json:"roleLabel,omitempty"` // e.g. 正面 / 侧面 / 背面 / 干声样本
}

// AssetSource records where an asset came from when it was saved from another tool,
// e.g. a 花花画布 node result (HC-08).
type AssetSource struct {
	App        string `json:"app,omitempty"`        // huahua-canvas
	CanvasID   string `json:"canvasId,omitempty"`   // 来源画布 ID
	CanvasName string `json:"canvasName,omitempty"` // 来源画布名称
	NodeID     string `json:"nodeId,omitempty"`     // 来源节点 ID
	Model      string `json:"model,omitempty"`      // 生成模型
}

// VoiceMeta stores voice-specific descriptive attributes for dubbing & voice cloning reuse.
type VoiceMeta struct {
	Gender      string  `json:"gender,omitempty"`      // 女声 | 男声 | 童声 | 中性 | 音效
	Style       string  `json:"style,omitempty"`       // 温柔 | 御姐 | 热血 | 悬疑 | 古风 | 旁白
	Emotion     string  `json:"emotion,omitempty"`     // 自然 | 开心 | 悲伤 | 愤怒 | 紧张 | 治愈
	Language    string  `json:"language,omitempty"`    // 中文 | 英文 | 日语 | 多语种
	SampleText  string  `json:"sampleText,omitempty"`  // 参考台词文本（用于克隆/配音复用）
	DurationSec float64 `json:"durationSec,omitempty"` // 主音频时长（秒）
	SampleRate  int     `json:"sampleRate,omitempty"`  // 采样率（Hz）
	Channels    int     `json:"channels,omitempty"`    // 声道数
}

// MediaAsset is the canonical persisted entity for shared & local Image and Voice assets.
type MediaAsset struct {
	ID               string       `json:"id"`
	Slug             string       `json:"slug"`
	Kind             string       `json:"kind"` // "image" | "voice"
	Name             string       `json:"name"`
	Category         string       `json:"category"`
	Description      string       `json:"description,omitempty"`
	Prompt           string       `json:"prompt,omitempty"`           // 图像一致性/复现提示词，或配音情绪指令
	RecommendedModel string       `json:"recommendedModel,omitempty"` // 推荐生成/配音模型
	CanvasNodeKind   string       `json:"canvasNodeKind,omitempty"`   // character | scene | image | audio
	AspectRatio      string       `json:"aspectRatio,omitempty"`      // 16:9 | 9:16 | 1:1 | 3:4
	VoiceMeta        *VoiceMeta   `json:"voiceMeta,omitempty"`
	Tags             []string     `json:"tags,omitempty"`
	Visibility       string       `json:"visibility"` // "public" | "team" | "local"
	Source           *AssetSource `json:"source,omitempty"`
	BuiltIn          bool         `json:"builtIn,omitempty"`
	Files            []AssetFile  `json:"files"`
	CoverFileID      string       `json:"coverFileId,omitempty"`
	MediaURL         string       `json:"mediaUrl"`
	Width            int          `json:"width,omitempty"`
	Height           int          `json:"height,omitempty"`
	DurationSec      float64      `json:"durationSec,omitempty"`
	SizeBytes        int64        `json:"sizeBytes"`
	AuthorID         string       `json:"authorId"`
	AuthorName       string       `json:"authorName"`
	Downloads        int          `json:"downloads"`
	ImportsCount     int          `json:"importsCount"`
	Likes            int          `json:"likes"`
	LikedByMe        bool         `json:"likedByMe,omitempty"`
	LocalSaved       bool         `json:"localSaved,omitempty"`
	LocalVaultPath   string       `json:"localVaultPath,omitempty"`
	CreatedAt        time.Time    `json:"createdAt"`
	UpdatedAt        time.Time    `json:"updatedAt"`
}

// UploadedMediaFile represents an uploaded binary passed into CreateAsset.
type UploadedMediaFile struct {
	Filename    string
	MIMEType    string
	Data        []byte
	RoleLabel   string
	DurationSec float64
}

// CreateAssetInput defines metadata for creating a new Image or Voice asset.
type CreateAssetInput struct {
	Kind             string       `json:"kind"`
	Name             string       `json:"name"`
	Category         string       `json:"category,omitempty"`
	Description      string       `json:"description,omitempty"`
	Prompt           string       `json:"prompt,omitempty"`
	RecommendedModel string       `json:"recommendedModel,omitempty"`
	CanvasNodeKind   string       `json:"canvasNodeKind,omitempty"`
	AspectRatio      string       `json:"aspectRatio,omitempty"`
	VoiceMeta        *VoiceMeta   `json:"voiceMeta,omitempty"`
	Tags             []string     `json:"tags,omitempty"`
	Visibility       string       `json:"visibility,omitempty"` // public | team | local
	SaveLocal        bool         `json:"saveLocal,omitempty"`
	Source           *AssetSource `json:"source,omitempty"`
}

// UpdateAssetInput defines partial updates to an existing MediaAsset.
type UpdateAssetInput struct {
	Name             *string    `json:"name,omitempty"`
	Category         *string    `json:"category,omitempty"`
	Description      *string    `json:"description,omitempty"`
	Prompt           *string    `json:"prompt,omitempty"`
	RecommendedModel *string    `json:"recommendedModel,omitempty"`
	CanvasNodeKind   *string    `json:"canvasNodeKind,omitempty"`
	AspectRatio      *string    `json:"aspectRatio,omitempty"`
	VoiceMeta        *VoiceMeta `json:"voiceMeta,omitempty"`
	Tags             *[]string  `json:"tags,omitempty"`
	Visibility       *string    `json:"visibility,omitempty"`
}

// ListFilter defines query filters for GET /api/v1/assets.
type ListFilter struct {
	Kind       string // image | voice | ""
	Category   string
	Query      string
	Tag        string
	Visibility string // public | team | local | ""
	Scope      string // all | shared | local
	AuthorID   string
	Sort       string // newest | popular | downloads | imports | likes
}

// CategorySummary aggregates image and voice counts per category.
type CategorySummary struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	TotalCount int    `json:"totalCount"`
}

// LocalVaultInfo describes the user's local asset retention folder.
type LocalVaultInfo struct {
	Dir             string   `json:"dir"`
	ImagesDir       string   `json:"imagesDir"`
	VoicesDir       string   `json:"voicesDir"`
	SavedCount      int      `json:"savedCount"`
	YingceDetected  bool     `json:"yingceDetected"`
	YingceAssetsDir string   `json:"yingceAssetsDir"`
	YingceDirs      []string `json:"yingceDirs,omitempty"`
}

// LocalSaveResult describes files written when saving an asset to the local vault.
type LocalSaveResult struct {
	AssetID    string    `json:"assetId"`
	AssetName  string    `json:"assetName"`
	Kind       string    `json:"kind"`
	FolderPath string    `json:"folderPath"`
	SavedFiles []string  `json:"savedFiles"`
	SavedAt    time.Time `json:"savedAt"`
}

// YingceAssetSyncResult describes files written to YingceCanvas\data\huahua-assets\.
type YingceAssetSyncResult struct {
	AssetID     string    `json:"assetId"`
	AssetName   string    `json:"assetName"`
	Kind        string    `json:"kind"`
	PrimaryPath string    `json:"primaryPath"`
	FolderPath  string    `json:"folderPath"`
	SyncedPaths []string  `json:"syncedPaths"`
	SyncedAt    time.Time `json:"syncedAt"`
}

// CanvasImportNode mirrors collab.CanvasNode fields for seamless canvas injection.
type CanvasImportNode struct {
	ID                string         `json:"id"`
	Kind              string         `json:"kind"`
	Title             string         `json:"title"`
	Prompt            string         `json:"prompt"`
	SelectedModel     string         `json:"selectedModel"`
	SelectedChannelID string         `json:"selectedChannelId,omitempty"`
	ProducedModel     string         `json:"producedModel,omitempty"`
	MediaURL          string         `json:"mediaUrl,omitempty"`
	TextContent       string         `json:"textContent,omitempty"`
	MediaMeta         *NodeMediaMeta `json:"mediaMeta,omitempty"`
	X                 float64        `json:"x"`
	Y                 float64        `json:"y"`
	Status            string         `json:"status"`
	UpdatedBy         string         `json:"updatedBy,omitempty"`
}

// NodeMediaMeta mirrors collab.MediaMeta.
type NodeMediaMeta struct {
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	SizeBytes   int64   `json:"sizeBytes,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	MIMEType    string  `json:"mimeType,omitempty"`
	Format      string  `json:"format,omitempty"`
}

// CanvasImportEdge mirrors collab.CanvasEdge.
type CanvasImportEdge struct {
	ID     string `json:"id"`
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Label  string `json:"label,omitempty"`
}

// CanvasImportRequest is accepted by POST /api/v1/assets/import-canvas.
type CanvasImportRequest struct {
	AssetID        string  `json:"assetId"`
	FileID         string  `json:"fileId,omitempty"` // Optional: import specific image from multi-image set; empty = all/primary
	TargetRoomID   string  `json:"targetRoomId,omitempty"`
	CanvasNodeKind string  `json:"canvasNodeKind,omitempty"` // Override node kind: character | scene | image | audio
	AnchorX        float64 `json:"anchorX,omitempty"`
	AnchorY        float64 `json:"anchorY,omitempty"`
	SyncYingce     *bool   `json:"syncYingce,omitempty"`
	// RecordOnly（HC-27）：花花画布已经自己把素材放好，这里只核对权限并记一次「入画布」次数，不写旧协作房间。
	RecordOnly bool `json:"recordOnly,omitempty"`
}

// CanvasImportResult is returned by POST /api/v1/assets/import-canvas.
type CanvasImportResult struct {
	AssetID           string             `json:"assetId"`
	AssetName         string             `json:"assetName"`
	AssetKind         string             `json:"assetKind"`
	TargetRoomID      string             `json:"targetRoomId"`
	Nodes             []CanvasImportNode `json:"nodes"`
	Edges             []CanvasImportEdge `json:"edges"`
	ImportedToRoom    bool               `json:"importedToRoom"`
	SyncedToYingce    bool               `json:"syncedToYingce"`
	YingceAssetPath   string             `json:"yingceAssetPath,omitempty"`
	YingceSyncedPaths []string           `json:"yingceSyncedPaths,omitempty"`
	YingceSyncWarning string             `json:"yingceSyncWarning,omitempty"`
	ImportsCount      int                `json:"importsCount"`
	ImportedAt        time.Time          `json:"importedAt"`
}

// OnImportToRoomFunc bridges Asset Hub media nodes directly into live Collab Canvas rooms.
type OnImportToRoomFunc func(roomID, userID string, nodes []CanvasImportNode, edges []CanvasImportEdge) error

// RequireAuthFunc enforces login for mutating endpoints.
type RequireAuthFunc func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool)

// OptionalAuthFunc resolves optional caller identity for read endpoints.
type OptionalAuthFunc func(r *http.Request) (userID, username, role string, loggedIn bool)

// LocalMediaResolverFunc optionally resolves a local core-engine URL (e.g. /api/v1/collab/... or /api/v1/...)
// into raw bytes + filename when saving a canvas node back to the Asset Hub.
type LocalMediaResolverFunc func(rawURL string) (data []byte, filename string, mimeType string, ok bool)

// RouteOptions configures authentication and canvas callbacks for RegisterRoutes.
type RouteOptions struct {
	RequireAuth        RequireAuthFunc
	OptionalAuth       OptionalAuthFunc
	OnImportToRoom     OnImportToRoomFunc
	LocalMediaResolver LocalMediaResolverFunc
}
