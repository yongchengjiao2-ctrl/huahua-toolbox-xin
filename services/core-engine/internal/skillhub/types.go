package skillhub

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Skill kinds supported by the Skill & Workflow SOP Hub.
const (
	KindSkill       = "skill"        // 技能包（提示词、节点链、创作能力封装）
	KindWorkflowSOP = "workflow_sop" // 流程制作方式方法规范 (SOP)
)

// Visibility tiers, aligned with Huahua cloud anti-piracy protection.
const (
	VisibilityPublic        = "public"          // 公开共享：允许社区浏览、一键导入画布与打包下载
	VisibilityTeam          = "team"            // 团队共享：允许登录成员浏览、导入画布与下载
	VisibilityPaidCloudOnly = "paid_cloud_only" // 商业云端核心规范：仅允许云端画布受控调用，禁止本地明文打包下载
)

// Export formats supported by GET /api/v1/skills/download.
const (
	ExportFormatZIP  = "zip"
	ExportFormatMD   = "md"
	ExportFormatJSON = "json"
)

// Resource safety caps (anti-bomb protection).
const (
	MaxPackageBytes        = 2 << 20 // 2 MiB hard cap per uploaded skill/package
	MaxNameRunes           = 200
	MaxCategoryRunes       = 64
	MaxPurposeRunes        = 4000
	MaxUsageGuideBytes     = 512 << 10 // 512 KiB
	MaxPromptTemplateBytes = 256 << 10 // 256 KiB
	MaxSOPSteps            = 100
	MaxCanvasNodes         = 200
	MaxCanvasEdges         = 500
	MaxTags                = 30
	MaxTagRunes            = 48
)

// Structured API error codes.
const (
	ErrCodeInvalidRequest     = "INVALID_REQUEST"
	ErrCodeUnauthorized       = "UNAUTHORIZED"
	ErrCodeForbidden          = "FORBIDDEN"
	ErrCodeNotFound           = "NOT_FOUND"
	ErrCodePayloadTooLarge    = "PAYLOAD_TOO_LARGE"
	ErrCodeCloudCoreProtected = "CLOUD_CORE_PROTECTED"
	ErrCodeImportFailed       = "IMPORT_FAILED"
	ErrCodeMethodNotAllowed   = "METHOD_NOT_ALLOWED"
	ErrCodeInternal           = "INTERNAL_ERROR"
)

// DefaultCategories enumerates the built-in classification taxonomy for the Skill Hub.
var DefaultCategories = []string{
	"分镜剧本",
	"打戏提示词",
	"角色一致性",
	"视频生图工作流",
	"剪辑成片SOP",
	"海外漫剧规范",
	"通用工具",
}

// ValidCanvasNodeKinds matches collab.CanvasNode.Kind in Yingce infinite canvas.
var ValidCanvasNodeKinds = map[string]bool{
	"script":     true,
	"character":  true,
	"scene":      true,
	"storyboard": true,
	"image":      true,
	"video":      true,
	"audio":      true,
}

// SkillError represents a structured domain/HTTP error returned by Service and HTTP handlers.
type SkillError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
	Details any    `json:"details,omitempty"`
}

func (e *SkillError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func newSkillError(status int, code, message string, details any) *SkillError {
	return &SkillError{
		Status:  status,
		Code:    code,
		Message: message,
		Details: details,
	}
}

// Actor identifies the caller executing a Skill Hub action.
type Actor struct {
	UserID   string
	Username string
	Role     string
	LoggedIn bool
}

// IsAdmin returns true only for platform administrator roles.
func (a Actor) IsAdmin() bool {
	r := strings.ToLower(strings.TrimSpace(a.Role))
	return r == "admin" || r == "superadmin"
}

// DisplayName returns a non-empty display name for audit/author metadata.
func (a Actor) DisplayName() string {
	if u := strings.TrimSpace(a.Username); u != "" {
		return u
	}
	if id := strings.TrimSpace(a.UserID); id != "" {
		return id
	}
	return "匿名创作者"
}

// SOPStep defines a single standardized production workflow step in a workflow_sop or skill.
type SOPStep struct {
	StepNo           int    `json:"stepNo"`
	Title            string `json:"title"`
	Role             string `json:"role"`
	InputSpec        string `json:"inputSpec"`
	ActionDetail     string `json:"actionDetail"`
	OutputSpec       string `json:"outputSpec"`
	QualityGate      string `json:"qualityGate"`
	RecommendedModel string `json:"recommendedModel"`
}

// MediaMeta mirrors collab.MediaMeta so imported nodes carry full Yingce media info metadata.
type MediaMeta struct {
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	SizeBytes   int64   `json:"sizeBytes,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	MIMEType    string  `json:"mimeType,omitempty"`
	Format      string  `json:"format,omitempty"`
}

// StoryboardSpec mirrors collab.StoryboardSpec for seamless Yingce infinite canvas storyboard nodes.
type StoryboardSpec struct {
	FirstFrameNodeID string `json:"firstFrameNodeId,omitempty"`
	LastFrameNodeID  string `json:"lastFrameNodeId,omitempty"`
	CameraMotion     string `json:"cameraMotion,omitempty"` // 推镜头 | 拉镜头 | 环绕 | 跟拍 | 摇镜 | 固定
	ShotSize         string `json:"shotSize,omitempty"`     // 特写 | 近景 | 中景 | 全景 | 远景
	DurationSec      int    `json:"durationSec,omitempty"`
	AspectRatio      string `json:"aspectRatio,omitempty"` // 16:9 | 9:16 | 1:1 | 2.35:1
}

// CanvasTemplateNode declares a reusable Yingce infinite canvas node inside a Skill.
// SelectedModel (选用模型) and OutputModel (产出模型) are strictly separated per Yingce spec.
type CanvasTemplateNode struct {
	ID                string          `json:"id"`
	Kind              string          `json:"kind"` // script | character | scene | storyboard | image | video | audio
	Title             string          `json:"title"`
	Prompt            string          `json:"prompt"`
	SelectedModel     string          `json:"selectedModel"` // 选用模型：执行/生成时调用的目标模型
	SelectedChannelID string          `json:"selectedChannelId,omitempty"`
	OutputModel       string          `json:"outputModel"`             // 产出模型：实际产出当前媒体的模型（未生成前必须为空）
	ProducedModel     string          `json:"producedModel,omitempty"` // 兼容 collab.CanvasNode 的产出模型字段别名
	MediaURL          string          `json:"mediaUrl,omitempty"`
	TextContent       string          `json:"textContent,omitempty"`
	MediaMeta         *MediaMeta      `json:"mediaMeta,omitempty"`
	Storyboard        *StoryboardSpec `json:"storyboard,omitempty"`
	X                 float64         `json:"x"`
	Y                 float64         `json:"y"`
	Status            string          `json:"status,omitempty"` // idle | generating | ready | failed
}

// CanvasTemplateEdge declares a directed edge between two CanvasTemplateNode entries.
type CanvasTemplateEdge struct {
	ID     string `json:"id,omitempty"`
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Label  string `json:"label,omitempty"`
}

// SkillItem is the canonical domain entity stored in the Skill & Workflow SOP Hub.
type SkillItem struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Slug           string               `json:"slug"`
	Kind           string               `json:"kind"` // "skill" | "workflow_sop"
	Category       string               `json:"category"`
	Purpose        string               `json:"purpose"`
	UsageGuide     string               `json:"usageGuide"`
	SOPSteps       []SOPStep            `json:"sopSteps,omitempty"`
	PromptTemplate string               `json:"promptTemplate,omitempty"`
	CanvasNodes    []CanvasTemplateNode `json:"canvasNodes,omitempty"`
	CanvasEdges    []CanvasTemplateEdge `json:"canvasEdges,omitempty"`
	Tags           []string             `json:"tags,omitempty"`
	Version        string               `json:"version"`
	AuthorID       string               `json:"authorId"`
	AuthorName     string               `json:"authorName"`
	Visibility     string               `json:"visibility"` // "public" | "team" | "paid_cloud_only"
	BuiltIn        bool                 `json:"builtIn,omitempty"`
	Downloads      int                  `json:"downloads"`
	ImportsCount   int                  `json:"importsCount"`
	Likes          int                  `json:"likes"`
	CreatedAt      time.Time            `json:"createdAt"`
	UpdatedAt      time.Time            `json:"updatedAt"`
}

// CreateSkillInput defines the payload for creating a new Skill or Workflow SOP.
type CreateSkillInput struct {
	Name           string               `json:"name"`
	Slug           string               `json:"slug,omitempty"`
	Kind           string               `json:"kind,omitempty"`
	Category       string               `json:"category,omitempty"`
	Purpose        string               `json:"purpose"`
	UsageGuide     string               `json:"usageGuide"`
	SOPSteps       []SOPStep            `json:"sopSteps,omitempty"`
	PromptTemplate string               `json:"promptTemplate,omitempty"`
	CanvasNodes    []CanvasTemplateNode `json:"canvasNodes,omitempty"`
	CanvasEdges    []CanvasTemplateEdge `json:"canvasEdges,omitempty"`
	Tags           []string             `json:"tags,omitempty"`
	Version        string               `json:"version,omitempty"`
	Visibility     string               `json:"visibility,omitempty"`
}

// UpdateSkillInput defines the payload for updating an existing Skill or Workflow SOP.
type UpdateSkillInput struct {
	Name           *string               `json:"name,omitempty"`
	Slug           *string               `json:"slug,omitempty"`
	Kind           *string               `json:"kind,omitempty"`
	Category       *string               `json:"category,omitempty"`
	Purpose        *string               `json:"purpose,omitempty"`
	UsageGuide     *string               `json:"usageGuide,omitempty"`
	SOPSteps       *[]SOPStep            `json:"sopSteps,omitempty"`
	PromptTemplate *string               `json:"promptTemplate,omitempty"`
	CanvasNodes    *[]CanvasTemplateNode `json:"canvasNodes,omitempty"`
	CanvasEdges    *[]CanvasTemplateEdge `json:"canvasEdges,omitempty"`
	Tags           *[]string             `json:"tags,omitempty"`
	Version        *string               `json:"version,omitempty"`
	Visibility     *string               `json:"visibility,omitempty"`
}

// ListFilter defines filtering and sorting criteria for GET /api/v1/skills.
type ListFilter struct {
	Kind       string
	Category   string
	Query      string
	Tag        string
	AuthorID   string
	Visibility string
	Sort       string // newest | popular | downloads | imports | likes
}

// CategorySummary aggregates skill/SOP counts per category.
type CategorySummary struct {
	Name       string `json:"name"`
	TotalCount int    `json:"totalCount"`
	SkillCount int    `json:"skillCount"`
	SOPCount   int    `json:"sopCount"`
}

// LikeResult reports the updated like counter after toggling or setting a like.
type LikeResult struct {
	SkillID string `json:"skillId"`
	Liked   bool   `json:"liked"`
	Likes   int    `json:"likes"`
}

// CanvasImportNode is a freshly instantiated node ready to be dropped into a collab.Room.
// Its JSON keys align 100% with collab.CanvasNode while also exposing outputModel explicitly.
type CanvasImportNode struct {
	ID                   string          `json:"id"`
	Kind                 string          `json:"kind"` // script | character | scene | storyboard | image | video | audio
	Title                string          `json:"title"`
	Prompt               string          `json:"prompt"`
	SelectedModel        string          `json:"selectedModel"` // 选用模型
	SelectedChannelID    string          `json:"selectedChannelId,omitempty"`
	OutputModel          string          `json:"outputModel"`   // 产出模型 (strictly separated from selectedModel)
	ProducedModel        string          `json:"producedModel"` // 产出模型 (100% collab.CanvasNode parity)
	MediaURL             string          `json:"mediaUrl,omitempty"`
	TextContent          string          `json:"textContent,omitempty"`
	MediaMeta            *MediaMeta      `json:"mediaMeta,omitempty"`
	Storyboard           *StoryboardSpec `json:"storyboard,omitempty"`
	X                    float64         `json:"x"`
	Y                    float64         `json:"y"`
	Status               string          `json:"status"` // idle | generating | ready | failed
	UpdatedBy            string          `json:"updatedBy,omitempty"`
	SourceSkillID        string          `json:"sourceSkillId,omitempty"`
	SourceTemplateNodeID string          `json:"sourceTemplateNodeId,omitempty"`
}

// CanvasImportEdge mirrors collab.CanvasEdge for seamless one-click canvas wiring.
type CanvasImportEdge struct {
	ID     string `json:"id"`
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Label  string `json:"label,omitempty"`
}

// CanvasImportRequest is the request body for POST /api/v1/skills/import-canvas.
type CanvasImportRequest struct {
	SkillID      string  `json:"skillId"`
	TargetRoomID string  `json:"targetRoomId"`
	AnchorX      float64 `json:"anchorX"`
	AnchorY      float64 `json:"anchorY"`
	SyncYingce   *bool   `json:"syncYingce,omitempty"`
}

// CanvasImportPayload contains the translated/synthesized nodes, edges, ID map, and import status.
type CanvasImportPayload struct {
	SkillID           string             `json:"skillId"`
	SkillName         string             `json:"skillName"`
	SkillKind         string             `json:"skillKind"`
	TargetRoomID      string             `json:"targetRoomId"`
	AnchorX           float64            `json:"anchorX"`
	AnchorY           float64            `json:"anchorY"`
	AutoSynthesized   bool               `json:"autoSynthesized"`
	MediaInfoVisible  bool               `json:"mediaInfoVisible"`
	NodeIDMap         map[string]string  `json:"nodeIdMap"`
	Nodes             []CanvasImportNode `json:"nodes"`
	Edges             []CanvasImportEdge `json:"edges"`
	ImportedToRoom    bool               `json:"importedToRoom"`
	SyncedToYingce    bool               `json:"syncedToYingce"`
	YingcePackagePath string             `json:"yingcePackagePath,omitempty"`
	YingceSyncedPaths []string           `json:"yingceSyncedPaths,omitempty"`
	YingceSyncWarning string             `json:"yingceSyncWarning,omitempty"`
	ImportsCount      int                `json:"importsCount"`
	ImportedAt        time.Time          `json:"importedAt"`
}

// OnImportToRoomFunc injects the generated nodes and edges directly into the live Yingce collab room.
type OnImportToRoomFunc func(roomID, userID string, nodes []CanvasImportNode, edges []CanvasImportEdge) error

// BundleCharacterAsset represents a character card packaged inside a dedicated Huahua asset/skill installer bundle.
type BundleCharacterAsset struct {
	Name           string `json:"name"`
	MaterialTag    string `json:"materialTag,omitempty"`
	RoleType       string `json:"roleType,omitempty"`
	Hair           string `json:"hair,omitempty"`
	Eyes           string `json:"eyes,omitempty"`
	Outfit         string `json:"outfit,omitempty"`
	WeaponOrProp   string `json:"weaponOrProp,omitempty"`
	ArtStyle       string `json:"artStyle,omitempty"`
	NegativeTokens string `json:"negativeTokens,omitempty"`
}

// InstalledBundle records a dedicated asset & skill installation package imported into the studio library.
type InstalledBundle struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Version        string    `json:"version"`
	SourceFilename string    `json:"sourceFilename"`
	SizeBytes      int64     `json:"sizeBytes"`
	InstalledBy    string    `json:"installedBy"`
	SkillIDs       []string  `json:"skillIds"`
	SkillCount     int       `json:"skillCount"`
	CharacterCount int       `json:"characterCount"`
	AssetFileCount int       `json:"assetFileCount"`
	AssetDir       string    `json:"assetDir,omitempty"`
	AssetFiles     []string  `json:"assetFiles,omitempty"`
	InstalledAt    time.Time `json:"installedAt"`
}

// BundleInstallResult is returned by POST /api/v1/skills/install-bundle.
type BundleInstallResult struct {
	Bundle          InstalledBundle `json:"bundle"`
	InstalledSkills []SkillItem     `json:"installedSkills"`
	CharacterCount  int             `json:"characterCount"`
	AssetFiles      []string        `json:"assetFiles"`
}

// OnInstallCharactersFunc imports character cards extracted from an uploaded asset/skill bundle into creation library.
type OnInstallCharactersFunc func(userID string, characters []BundleCharacterAsset) (int, error)

// ExportedSkillArtifact represents a generated downloadable package (.zip, .md, or .json).
type ExportedSkillArtifact struct {
	Format      string
	ContentType string
	ASCIIFile   string
	UTF8File    string
	Data        []byte
	Downloads   int
}

// ExportedSkillBundle is the portable JSON format produced for .json export and inside .zip packages.
type ExportedSkillBundle struct {
	SchemaVersion  string                `json:"schemaVersion"`
	ExportedAt     time.Time             `json:"exportedAt"`
	Skill          SkillItem             `json:"skill"`
	CanvasTemplate *CanvasTemplateExport `json:"canvasTemplate,omitempty"`
}

// CanvasTemplateExport is the standalone yingce-canvas-template.json artifact inside exported ZIPs.
type CanvasTemplateExport struct {
	SchemaVersion    string             `json:"schemaVersion"`
	SkillID          string             `json:"skillId"`
	SkillName        string             `json:"skillName"`
	SkillKind        string             `json:"skillKind"`
	AutoSynthesized  bool               `json:"autoSynthesized"`
	MediaInfoVisible bool               `json:"mediaInfoVisible"`
	Nodes            []CanvasImportNode `json:"nodes"`
	Edges            []CanvasImportEdge `json:"edges"`
}

// RouteOptions configures authentication, cloud-core download gate, and live canvas import integration.
type RouteOptions struct {
	// RequireAuth gates write/upload/like/import endpoints. Returns (userID, username, role, ok).
	RequireAuth func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool)
	// OptionalAuth inspects caller identity on public list/detail/download endpoints without forcing login.
	OptionalAuth func(r *http.Request) (userID, username, role string, loggedIn bool)
	// OnImportToRoom writes imported nodes and edges into the live Yingce infinite canvas room.
	OnImportToRoom OnImportToRoomFunc
	// OnInstallCharacters syncs character assets extracted from a dedicated installer bundle into creation library.
	OnInstallCharacters OnInstallCharactersFunc
	// CanDownloadCloudCore optionally authorizes privileged download of paid_cloud_only skills.
	// If nil, only admin actors are allowed to download paid_cloud_only skills; all others receive 403 CLOUD_CORE_PROTECTED.
	CanDownloadCloudCore func(userID, role string, skill *SkillItem) bool
}
