package collab

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/ws"
	"huahua-toolbox/core-engine/internal/yingce"
)

type RoomRole string

const (
	RoleOwner     RoomRole = "owner"
	RoleEditor    RoomRole = "editor"
	RoleCommenter RoomRole = "commenter"
	RoleViewer    RoomRole = "viewer"
)

var (
	ErrRoomNotFound        = errors.New("协作房间不存在")
	ErrNotRoomMember       = errors.New("非该协作房间成员，请凭房主生成的邀请码加入后再访问")
	ErrPermissionDenied    = errors.New("当前房间角色权限不足")
	ErrInviteInvalid       = errors.New("邀请码无效或已过期")
	ErrEditorQuotaExceeded = errors.New("已达到房主当前会员等级协同编辑人数上限")
	ErrNodeLocked          = errors.New("该节点正由其他协作者锁定编辑中")
	ErrInvalidRoomID       = errors.New("非法的协作房间标识：仅允许 1~64 位字母、数字、下划线或短横线")
)

var validRoomIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ValidateRoomID enforces strict ^[a-zA-Z0-9_-]{1,64}$ safety on all WS & HTTP room identifiers,
// blocking .., /, \, null bytes, and any path traversal payloads.
func ValidateRoomID(roomID string) error {
	if !validRoomIDPattern.MatchString(roomID) {
		return ErrInvalidRoomID
	}
	return nil
}

// sanitizeRoomSnapshotForRole redacts invite credentials according to the caller's effective room role:
// - viewer / commenter (or unknown non-privileged roles): InviteCode = "" and Invites = nil
// - editor: Invites = nil (InviteCode remains visible to authorized editors)
// - owner / admin: full InviteCode & Invites visible
func sanitizeRoomSnapshotForRole(snap *RoomSnapshot, role RoomRole, isAdmin bool) {
	if snap == nil {
		return
	}
	if isAdmin || role == RoleOwner {
		return
	}
	snap.Invites = nil
	if role != RoleEditor {
		snap.InviteCode = ""
	}
}

type MediaMeta struct {
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	SizeBytes   int64   `json:"sizeBytes,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	MIMEType    string  `json:"mimeType,omitempty"`
	Format      string  `json:"format,omitempty"`
}

type StoryboardSpec struct {
	FirstFrameNodeID string `json:"firstFrameNodeId,omitempty"`
	LastFrameNodeID  string `json:"lastFrameNodeId,omitempty"`
	CameraMotion     string `json:"cameraMotion,omitempty"` // 推镜头 | 拉镜头 | 环绕 | 跟拍 | 摇镜 | 固定
	ShotSize         string `json:"shotSize,omitempty"`     // 特写 | 近景 | 中景 | 全景 | 远景
	DurationSec      int    `json:"durationSec,omitempty"`
	AspectRatio      string `json:"aspectRatio,omitempty"` // 16:9 | 9:16 | 1:1 | 2.35:1
}

type CanvasNode struct {
	ID                string           `json:"id"`
	Kind              string           `json:"kind"` // script | character | scene | storyboard | image | video | audio
	Title             string           `json:"title"`
	Prompt            string           `json:"prompt"`
	SelectedModel     string           `json:"selectedModel"` // 选用模型 (strictly aligned with Yingce CONTEXT.md)
	SelectedChannelID string           `json:"selectedChannelId,omitempty"`
	GenMode           string           `json:"genMode,omitempty"`
	Resolution        string           `json:"resolution,omitempty"`
	Quality           string           `json:"quality,omitempty"`
	AspectRatio       string           `json:"aspectRatio,omitempty"`
	ImageCount        int              `json:"imageCount,omitempty"`
	DurationSec       int              `json:"durationSec,omitempty"`
	GenerateAudio     bool             `json:"generateAudio,omitempty"`
	ProducedModel     string           `json:"producedModel"` // 产出模型 (strictly aligned with Yingce CONTEXT.md)
	MediaURL          string           `json:"mediaUrl,omitempty"`
	TextContent       string           `json:"textContent,omitempty"`
	MediaMeta         *MediaMeta       `json:"mediaMeta,omitempty"`
	Storyboard        *StoryboardSpec  `json:"storyboard,omitempty"`
	X                 float64          `json:"x"`
	Y                 float64          `json:"y"`
	LockedBy          string           `json:"lockedBy,omitempty"`
	LockedByUserID    string           `json:"lockedByUserId,omitempty"`
	LockedByPeerID    string           `json:"lockedByPeerId,omitempty"`
	Status            string           `json:"status"` // idle | generating | ready | failed
	Progress          int              `json:"progress,omitempty"`
	ActiveTaskID      string           `json:"activeTaskId,omitempty"`
	LastError         string           `json:"lastError,omitempty"`
	Lamport           int64            `json:"lamport"`
	UpdatedBy         string           `json:"updatedBy"`
	FieldClocks       map[string]int64 `json:"fieldClocks,omitempty"`
}

type CanvasEdge struct {
	ID     string `json:"id"`
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Label  string `json:"label,omitempty"`
}

type CanvasComment struct {
	ID         string    `json:"id"`
	X          float64   `json:"x"`
	Y          float64   `json:"y"`
	NodeID     string    `json:"nodeId,omitempty"`
	AuthorID   string    `json:"authorId"`
	AuthorName string    `json:"authorName"`
	Color      string    `json:"color"`
	Content    string    `json:"content"`
	Resolved   bool      `json:"resolved"`
	ResolvedBy string    `json:"resolvedBy,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type RoomMember struct {
	UserID      string    `json:"userId"`
	DisplayName string    `json:"displayName"`
	Role        RoomRole  `json:"role"` // owner | editor | commenter | viewer
	InvitedBy   string    `json:"invitedBy,omitempty"`
	JoinedAt    time.Time `json:"joinedAt"`
}

type RoomInvite struct {
	Code      string    `json:"code"`
	RoomID    string    `json:"roomId"`
	Role      RoomRole  `json:"role"` // editor | commenter | viewer
	CreatedBy string    `json:"createdBy"`
	MaxUses   int       `json:"maxUses,omitempty"` // 0 = unlimited within validity
	UsedCount int       `json:"usedCount"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

type PresencePeer struct {
	PeerID       string    `json:"peerId"`
	UserID       string    `json:"userId"`
	DisplayName  string    `json:"displayName"`
	Color        string    `json:"color"`
	Role         RoomRole  `json:"role"` // owner | editor | commenter | viewer
	CursorX      float64   `json:"cursorX"`
	CursorY      float64   `json:"cursorY"`
	SelectedNode string    `json:"selectedNode,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type RoomSnapshot struct {
	ID               string                    `json:"id"`
	Name             string                    `json:"name"`
	OwnerID          string                    `json:"ownerId"`
	InviteCode       string                    `json:"inviteCode"`
	IsPublicLobby    bool                      `json:"isPublicLobby,omitempty"`
	MediaInfoVisible bool                      `json:"mediaInfoVisible"` // 媒体信息开关 (strictly aligned with CONTEXT.md)
	Lamport          int64                     `json:"lamport"`
	Nodes            map[string]*CanvasNode    `json:"nodes"`
	Edges            map[string]*CanvasEdge    `json:"edges"`
	Comments         map[string]*CanvasComment `json:"comments"`
	Members          map[string]*RoomMember    `json:"members"`
	Invites          map[string]*RoomInvite    `json:"invites,omitempty"`
	YingceBound      YingceBindingStatus       `json:"yingceBound"`
	UpdatedAt        time.Time                 `json:"updatedAt"`
}

type RoomContentState struct {
	MediaInfoVisible bool                      `json:"mediaInfoVisible"`
	Nodes            map[string]*CanvasNode    `json:"nodes"`
	Edges            map[string]*CanvasEdge    `json:"edges"`
	Comments         map[string]*CanvasComment `json:"comments"`
}

type CanvasHistorySnapshot struct {
	ID        string            `json:"id"`
	RoomID    string            `json:"roomId"`
	Title     string            `json:"title"`
	Reason    string            `json:"reason"` // manual | before_restore | before_import
	CreatedBy string            `json:"createdBy"`
	Lamport   int64             `json:"lamport"`
	NodeCount int               `json:"nodeCount"`
	EdgeCount int               `json:"edgeCount"`
	CreatedAt time.Time         `json:"createdAt"`
	State     *RoomContentState `json:"state,omitempty"`
}

type CanvasProjectBundle struct {
	SchemaVersion    string                    `json:"schemaVersion"`
	ExportedAt       time.Time                 `json:"exportedAt"`
	RoomID           string                    `json:"roomId"`
	RoomName         string                    `json:"roomName"`
	MediaInfoVisible bool                      `json:"mediaInfoVisible"`
	Nodes            map[string]*CanvasNode    `json:"nodes"`
	Edges            map[string]*CanvasEdge    `json:"edges"`
	Comments         map[string]*CanvasComment `json:"comments"`
}

type YingceBindingStatus struct {
	SourceRepoPath    string `json:"sourceRepoPath"`
	SourceRepoFound   bool   `json:"sourceRepoFound"`
	PersonalBuildPath string `json:"personalBuildPath"`
	PersonalFound     bool   `json:"personalFound"`
	InstalledVersion  string `json:"installedVersion"`
	PluginCount       int    `json:"pluginCount"`
}

type ImportNodesResult struct {
	RoomID          string        `json:"roomId"`
	Lamport         int64         `json:"lamport"`
	SnapshotID      string        `json:"snapshotId,omitempty"`
	ImportedNodeIDs []string      `json:"importedNodeIds"`
	ImportedEdgeIDs []string      `json:"importedEdgeIds"`
	SkippedEdges    int           `json:"skippedEdges,omitempty"`
	State           *RoomSnapshot `json:"state"`
}

type PlanQuotaLookup func(ownerUserID string) (maxCollabEditors int, planName string)

type clientSession struct {
	peer   PresencePeer
	conn   *ws.Conn
	sendMu sync.Mutex
	sendCh chan []byte
	closed bool
}

func (cs *clientSession) enqueue(raw []byte) bool {
	cs.sendMu.Lock()
	if cs.closed || cs.sendCh == nil {
		cs.sendMu.Unlock()
		return false
	}
	select {
	case cs.sendCh <- raw:
		cs.sendMu.Unlock()
		return true
	default:
		// Slow/stalled consumer: evict so it never blocks large-canvas broadcasts for healthy peers.
		cs.closed = true
		close(cs.sendCh)
		cs.sendMu.Unlock()
		_ = cs.conn.Close()
		return false
	}
}

func (cs *clientSession) stop() {
	cs.sendMu.Lock()
	if !cs.closed && cs.sendCh != nil {
		cs.closed = true
		close(cs.sendCh)
	}
	cs.sendMu.Unlock()
}

type Room struct {
	mu             sync.Mutex
	state          RoomSnapshot
	clients        map[string]*clientSession
	snapshots      []*CanvasHistorySnapshot
	nodeRevisions  map[string]map[int64]CanvasNode // ring history for 3-way field merge
	dirty          bool
	persisted      bool
	lastMoveSaveAt time.Time
}

type Hub struct {
	mu          sync.Mutex
	persistMu   sync.Mutex
	mode        string
	storageDir  string
	rooms       map[string]*Room
	yingceState YingceBindingStatus
	quotaLookup PlanQuotaLookup
}

func NewHub(dataDir string) (*Hub, error) {
	return NewHubWithConfig(dataDir, "local", nil, 0)
}

func NewHubWithConfig(dataDir, mode string, quotaLookup PlanQuotaLookup, loadedPluginCount int) (*Hub, error) {
	roomDir := filepath.Join(dataDir, "collab_rooms")
	if err := os.MkdirAll(roomDir, 0o755); err != nil {
		return nil, err
	}
	if mode != "server" {
		mode = "local"
	}
	yb := probeYingcePersonalEdition()
	if loadedPluginCount > yb.PluginCount {
		yb.PluginCount = loadedPluginCount
	}
	h := &Hub{
		mode:        mode,
		storageDir:  roomDir,
		rooms:       make(map[string]*Room),
		yingceState: yb,
		quotaLookup: quotaLookup,
	}
	h.loadPersistedRooms()
	h.ensureDefaultRoom()
	return h, nil
}

func probeYingcePersonalEdition() YingceBindingStatus {
	st := YingceBindingStatus{
		SourceRepoPath:    "./plugins/yingce-core",
		PersonalBuildPath: "embedded://yingce-personal-v2",
		PersonalFound:     true,
		InstalledVersion:  "6.0.0-embedded",
	}
	var candidates []string
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_PLUGINS_DIR")); envDir != "" {
		candidates = append(candidates, envDir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "plugins", "yingce-core"),
			filepath.Join(exeDir, "..", "..", "plugins", "yingce-core"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "..", "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "..", "..", "plugins", "yingce-core"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			st.SourceRepoFound = true
			if entries, err := os.ReadDir(c); err == nil {
				st.PluginCount = len(entries)
			}
			break
		}
	}
	return st
}

func (h *Hub) loadPersistedRooms() {
	entries, err := os.ReadDir(h.storageDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasSuffix(e.Name(), ".snapshots.json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(h.storageDir, e.Name()))
		if err != nil {
			continue
		}
		var st RoomSnapshot
		if err := json.Unmarshal(raw, &st); err != nil || ValidateRoomID(st.ID) != nil {
			continue
		}
		normalizeRoomMaps(&st)
		st.YingceBound = h.yingceState
		dirtyOnBoot := false
		for _, n := range st.Nodes {
			if n == nil {
				continue
			}
			// Clear transient locks & in-flight flags from any prior process session to prevent permanent zombie locks
			if n.LockedBy != "" || n.LockedByUserID != "" || n.LockedByPeerID != "" {
				n.LockedBy = ""
				n.LockedByUserID = ""
				n.LockedByPeerID = ""
				dirtyOnBoot = true
			}
			if n.Status == "generating" {
				n.Status = "idle"
				n.Progress = 0
				n.ActiveTaskID = ""
				dirtyOnBoot = true
			}
		}
		if dirtyOnBoot {
			_ = h.saveRoomSnapshot(&st)
		}
		r := &Room{
			state:         st,
			clients:       make(map[string]*clientSession),
			nodeRevisions: make(map[string]map[int64]CanvasNode),
			persisted:     true,
		}
		r.snapshots = h.loadRoomSnapshotsFile(st.ID)
		for _, n := range st.Nodes {
			recordNodeRevisionLocked(r, n)
		}
		h.rooms[st.ID] = r
	}
}

func normalizeRoomMaps(st *RoomSnapshot) {
	if st.Nodes == nil {
		st.Nodes = make(map[string]*CanvasNode)
	}
	if st.Edges == nil {
		st.Edges = make(map[string]*CanvasEdge)
	}
	if st.Comments == nil {
		st.Comments = make(map[string]*CanvasComment)
	}
	if st.Members == nil {
		st.Members = make(map[string]*RoomMember)
	}
	if st.Invites == nil {
		st.Invites = make(map[string]*RoomInvite)
	}
	for _, n := range st.Nodes {
		if n.FieldClocks == nil {
			n.FieldClocks = make(map[string]int64)
		}
	}
}

func (h *Hub) ensureDefaultRoom() {
	const defaultID = "room-main-studio"
	if r, exists := h.rooms[defaultID]; exists {
		r.mu.Lock()
		r.state.YingceBound = h.yingceState
		// 旧版本存下的默认房间名顺手改掉（HC-20）；用户自己改过的名字不动。
		if r.state.Name == "影策·第一集多人协同分镜主画布" {
			r.state.Name = "花花画布·第一集多人协同分镜主画布"
		}
		normalizeRoomMaps(&r.state)
		r.mu.Unlock()
		return
	}
	now := time.Now()
	r := &Room{
		clients:       make(map[string]*clientSession),
		nodeRevisions: make(map[string]map[int64]CanvasNode),
	}
	r.state = RoomSnapshot{
		ID:               defaultID,
		Name:             "花花画布·第一集多人协同分镜主画布",
		OwnerID:          "local-admin",
		InviteCode:       "HH-COLLAB-01",
		IsPublicLobby:    true,
		MediaInfoVisible: true,
		Lamport:          5,
		Nodes: map[string]*CanvasNode{
			"node_script_1": {
				ID: "node_script_1", Kind: "script", Title: "剧本 · 第一集破庙夜战",
				Prompt: "【夜·风雪破庙】木门被剑气震碎，玄衣女剑客执剑独立，门外黑衣杀手阵列逼近。",
				SelectedModel: "deepseek-chat", ProducedModel: "deepseek-chat",
				TextContent: "场次 01-A：风雪急骤，破庙残烛摇曳。女主沈青璃反手按住剑柄，冷声道：「既然来了，何必藏头露尾！」",
				X: 50, Y: 70, Status: "ready", Lamport: 1, UpdatedBy: "本机创作者",
				FieldClocks: map[string]int64{"x": 1, "y": 1, "prompt": 1, "title": 1},
			},
			"node_char_1": {
				ID: "node_char_1", Kind: "character", Title: "女主·沈青璃角色资产卡",
				Prompt: "冷冽女剑客，玄衣银甲，电影级逆光，角色三视图一致性锚点",
				SelectedModel: "jimeng-image-3.0", ProducedModel: "jimeng-image-3.0",
				MediaMeta: &MediaMeta{Width: 1280, Height: 720, SizeBytes: 245760, MIMEType: "image/png", Format: "png"},
				X: 50, Y: 290, Status: "ready", Lamport: 2, UpdatedBy: "本机创作者",
				FieldClocks: map[string]int64{"x": 2, "y": 2, "prompt": 2, "title": 2},
			},
			"node_scene_1": {
				ID: "node_scene_1", Kind: "scene", Title: "场景·风雪残破古庙",
				Prompt: "暴风雪夜古庙内景，冷蓝月光穿透破败窗棂，地面青石板反光，16:9电影景深",
				SelectedModel: "flux-1.1-pro", ProducedModel: "flux-1.1-pro",
				MediaMeta: &MediaMeta{Width: 1280, Height: 720, SizeBytes: 312800, MIMEType: "image/png", Format: "png"},
				X: 50, Y: 510, Status: "ready", Lamport: 3, UpdatedBy: "本机创作者",
				FieldClocks: map[string]int64{"x": 3, "y": 3, "prompt": 3, "title": 3},
			},
			"node_shot_1": {
				ID: "node_shot_1", Kind: "storyboard", Title: "分镜 01-1 · 破门拔剑",
				Prompt: "0-5秒：风雪夜破庙木门碎裂，女主侧身拔剑格挡火星四溅，快速推近特写",
				SelectedModel: "doubao-seedance-2.0", ProducedModel: "doubao-seedance-2.0",
				MediaMeta: &MediaMeta{Width: 1280, Height: 720, SizeBytes: 1843200, DurationSec: 5, MIMEType: "video/mp4", Format: "mp4"},
				Storyboard: &StoryboardSpec{
					FirstFrameNodeID: "node_char_1",
					LastFrameNodeID:  "node_scene_1",
					CameraMotion:     "推镜头",
					ShotSize:         "近景",
					DurationSec:      5,
					AspectRatio:      "16:9",
				},
				X: 410, Y: 140, Status: "ready", Lamport: 4, UpdatedBy: "本机创作者",
				FieldClocks: map[string]int64{"x": 4, "y": 4, "prompt": 4, "title": 4},
			},
			"node_shot_2": {
				ID: "node_shot_2", Kind: "storyboard", Title: "分镜 01-2 · 剑气对峙",
				Prompt: "5-10秒：低机位环绕运镜，雨水悬停，冷蓝月光映出刀锋寒芒",
				SelectedModel: "kling-v2-master", ProducedModel: "",
				Storyboard: &StoryboardSpec{
					FirstFrameNodeID: "node_char_1",
					CameraMotion:     "环绕",
					ShotSize:         "特写",
					DurationSec:      5,
					AspectRatio:      "16:9",
				},
				X: 410, Y: 400, Status: "idle", Lamport: 5, UpdatedBy: "本机创作者",
				FieldClocks: map[string]int64{"x": 5, "y": 5, "prompt": 5, "title": 5},
			},
		},
		Edges: map[string]*CanvasEdge{
			"edge_1": {ID: "edge_1", FromID: "node_script_1", ToID: "node_shot_1"},
			"edge_2": {ID: "edge_2", FromID: "node_char_1", ToID: "node_shot_1"},
			"edge_3": {ID: "edge_3", FromID: "node_char_1", ToID: "node_shot_2"},
			"edge_4": {ID: "edge_4", FromID: "node_scene_1", ToID: "node_shot_2"},
		},
		Comments: make(map[string]*CanvasComment),
		Members: map[string]*RoomMember{
			"local-admin": {
				UserID:      "local-admin",
				DisplayName: "本机创作者",
				Role:        RoleOwner,
				JoinedAt:    now,
			},
		},
		Invites: map[string]*RoomInvite{
			"HH-COLLAB-01": {
				Code:      "HH-COLLAB-01",
				RoomID:    defaultID,
				Role:      RoleEditor,
				CreatedBy: "local-admin",
				ExpiresAt: now.Add(365 * 24 * time.Hour),
				CreatedAt: now,
			},
		},
		YingceBound: h.yingceState,
		UpdatedAt:   now,
	}
	for _, n := range r.state.Nodes {
		recordNodeRevisionLocked(r, n)
	}
	if err := h.saveRoomSnapshot(&r.state); err == nil {
		r.persisted = true
	}
	h.rooms[defaultID] = r
}

func (h *Hub) ownerQuota(ownerID string) (int, string) {
	if h.quotaLookup != nil {
		maxEd, name := h.quotaLookup(ownerID)
		if maxEd > 0 {
			return maxEd, name
		}
	}
	return 2, "免费体验版"
}

func (h *Hub) ListRooms() []RoomSnapshot {
	return h.ListRoomsForUser("", true)
}

func (h *Hub) ListRoomsForUser(userID string, isAdmin bool) []RoomSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]RoomSnapshot, 0, len(h.rooms))
	for _, r := range h.rooms {
		r.mu.Lock()
		allowed := h.mode != "server" || isAdmin || r.state.IsPublicLobby || r.state.OwnerID == userID
		if !allowed && userID != "" {
			if _, ok := r.state.Members[userID]; ok {
				allowed = true
			}
		}
		var snap RoomSnapshot
		if allowed {
			snap = cloneRoomState(&r.state)
			var effRole RoomRole
			if isAdmin || r.state.OwnerID == userID {
				effRole = RoleOwner
			} else if m, ok := r.state.Members[userID]; ok && m != nil {
				effRole = m.Role
			} else if h.mode != "server" {
				if userID == "" || userID == "local-admin" {
					effRole = RoleOwner
				} else {
					effRole = RoleEditor
				}
			} else if r.state.IsPublicLobby {
				effRole = RoleEditor
			}
			sanitizeRoomSnapshotForRole(&snap, effRole, isAdmin)
		}
		r.mu.Unlock()
		if allowed {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Hub) CreateRoom(name string) RoomSnapshot {
	return h.CreateRoomForUser(name, "local-admin", "本机创作者")
}

func (h *Hub) CreateRoomForUser(name, ownerUserID, ownerDisplayName string) RoomSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ownerUserID == "" {
		ownerUserID = "local-admin"
	}
	if ownerDisplayName == "" {
		ownerDisplayName = ownerUserID
	}
	now := time.Now()
	id := "room-" + shortHex(4)
	code := "HH-ED-" + strings.ToUpper(shortHex(3))
	r := &Room{
		clients:       make(map[string]*clientSession),
		nodeRevisions: make(map[string]map[int64]CanvasNode),
		state: RoomSnapshot{
			ID:               id,
			Name:             defaultCollabStr(name, "新建多人协作短剧画布"),
			OwnerID:          ownerUserID,
			InviteCode:       code,
			IsPublicLobby:    false, // User-created rooms strictly require membership in server mode!
			MediaInfoVisible: true,
			Lamport:          1,
			Nodes:            make(map[string]*CanvasNode),
			Edges:            make(map[string]*CanvasEdge),
			Comments:         make(map[string]*CanvasComment),
			Members: map[string]*RoomMember{
				ownerUserID: {
					UserID:      ownerUserID,
					DisplayName: ownerDisplayName,
					Role:        RoleOwner,
					JoinedAt:    now,
				},
			},
			Invites: map[string]*RoomInvite{
				code: {
					Code:      code,
					RoomID:    id,
					Role:      RoleEditor,
					CreatedBy: ownerUserID,
					ExpiresAt: now.Add(7 * 24 * time.Hour),
					CreatedAt: now,
				},
			},
			YingceBound: h.yingceState,
			UpdatedAt:   now,
		},
	}
	h.rooms[id] = r
	if err := h.saveRoomSnapshot(&r.state); err == nil {
		r.persisted = true
	}
	return cloneRoomState(&r.state)
}

func (h *Hub) RenameRoomForUser(roomID, newName, userID string, isAdmin bool) (*RoomSnapshot, error) {
	if err := ValidateRoomID(roomID); err != nil {
		return nil, err
	}
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleEditor {
		return nil, fmt.Errorf("%w：仅房主或编辑者可重命名画布", ErrPermissionDenied)
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	cleanName := strings.TrimSpace(newName)
	if cleanName == "" {
		return nil, errors.New("画布名称不能为空")
	}
	room.mu.Lock()
	room.state.Name = cleanName
	room.state.UpdatedAt = time.Now()
	snap := cloneRoomState(&room.state)
	room.mu.Unlock()
	_ = h.saveRoomSnapshot(&snap)
	sanitizeRoomSnapshotForRole(&snap, role, isAdmin)
	return &snap, nil
}

func (h *Hub) DeleteRoomForUser(roomID, userID string, isAdmin bool) (string, error) {
	if err := ValidateRoomID(roomID); err != nil {
		return "", err
	}
	if roomID == "room-main-studio" {
		return "", errors.New("默认主工作台画布不可彻底物理删除，可移入回收站隐藏")
	}
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return "", err
	}
	if role != RoleOwner && !isAdmin {
		return "", fmt.Errorf("%w：仅画布创建者或管理员可彻底删除画布", ErrPermissionDenied)
	}
	h.mu.Lock()
	room, ok := h.rooms[roomID]
	if !ok {
		h.mu.Unlock()
		return "", ErrRoomNotFound
	}
	delete(h.rooms, roomID)
	h.mu.Unlock()

	room.mu.Lock()
	roomName := room.state.Name
	for _, cs := range room.clients {
		cs.stop()
		if cs.conn != nil {
			_ = cs.conn.Close()
		}
	}
	room.clients = make(map[string]*clientSession)
	room.mu.Unlock()

	_ = os.Remove(filepath.Join(h.storageDir, roomID+".json"))
	_ = os.Remove(filepath.Join(h.storageDir, roomID+".snapshots.json"))
	return roomName, nil
}

func (h *Hub) GetRoomDetail(roomID, userID string, isAdmin bool) (*RoomSnapshot, RoomRole, int, string, error) {
	if err := ValidateRoomID(roomID); err != nil {
		return nil, "", 0, "", err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, "", 0, "", ErrRoomNotFound
	}
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, "", 0, "", err
	}
	room.mu.Lock()
	snap := cloneRoomState(&room.state)
	ownerID := room.state.OwnerID
	sanitizeRoomSnapshotForRole(&snap, role, isAdmin)
	room.mu.Unlock()
	maxEditors, planName := h.ownerQuota(ownerID)
	return &snap, role, maxEditors, planName, nil
}

// ResolveMemberRole checks whether userID is authorized to access roomID and returns their effective RoomRole.
func (h *Hub) ResolveMemberRole(roomID, userID string, isAdmin bool) (RoomRole, error) {
	if err := ValidateRoomID(roomID); err != nil {
		return "", err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return "", ErrRoomNotFound
	}
	room.mu.Lock()
	defer room.mu.Unlock()

	if userID != "" {
		if room.state.OwnerID == userID {
			return RoleOwner, nil
		}
		if m, exists := room.state.Members[userID]; exists {
			return m.Role, nil
		}
	}
	if h.mode != "server" {
		if userID == "" || userID == "local-admin" {
			return RoleOwner, nil
		}
		return RoleEditor, nil
	}
	if isAdmin {
		return RoleOwner, nil
	}
	if room.state.IsPublicLobby {
		return RoleEditor, nil
	}
	return "", ErrNotRoomMember
}

// CreateInvite generates a role-bound invite code for a collaboration room (Owner or Admin only).
func (h *Hub) CreateInvite(roomID, actorUserID string, isAdmin bool, role RoomRole, expiresInHours int, maxUses int) (*RoomInvite, error) {
	if err := ValidateRoomID(roomID); err != nil {
		return nil, err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	switch role {
	case RoleEditor, RoleCommenter, RoleViewer:
	default:
		return nil, fmt.Errorf("无效的邀请角色 %q（可选: editor / commenter / viewer）", role)
	}
	if expiresInHours == 0 {
		expiresInHours = 72
	}

	room.mu.Lock()
	defer room.mu.Unlock()
	if h.mode == "server" && !isAdmin && room.state.OwnerID != actorUserID {
		return nil, fmt.Errorf("%w：仅房主可生成协作邀请码", ErrPermissionDenied)
	}
	if h.mode != "server" && actorUserID != "" && actorUserID != "local-admin" && room.state.OwnerID != actorUserID {
		if m, exists := room.state.Members[actorUserID]; !exists || m.Role != RoleOwner {
			return nil, fmt.Errorf("%w：仅房主可生成协作邀请码", ErrPermissionDenied)
		}
	}

	prefix := "VW"
	if role == RoleEditor {
		prefix = "ED"
	} else if role == RoleCommenter {
		prefix = "CM"
	}
	now := time.Now()
	code := fmt.Sprintf("HH-%s-%s", prefix, strings.ToUpper(shortHex(3)))
	inv := &RoomInvite{
		Code:      code,
		RoomID:    room.state.ID,
		Role:      role,
		CreatedBy: actorUserID,
		MaxUses:   maxUses,
		UsedCount: 0,
		ExpiresAt: now.Add(time.Duration(expiresInHours) * time.Hour),
		CreatedAt: now,
	}
	if room.state.Invites == nil {
		room.state.Invites = make(map[string]*RoomInvite)
	}
	room.state.Invites[code] = inv
	snapCopy := cloneRoomState(&room.state)
	_ = h.saveRoomSnapshot(&snapCopy)
	cp := *inv
	return &cp, nil
}

// JoinRoomByInvite validates an invite code, enforces the owner's MaxCollabEditors membership limit, and persists the member role.
func (h *Hub) JoinRoomByInvite(inviteCode, userID, displayName string) (*RoomSnapshot, *RoomMember, error) {
	cleanCode := strings.ToUpper(strings.TrimSpace(inviteCode))
	if cleanCode == "" {
		return nil, nil, ErrInviteInvalid
	}
	if userID == "" {
		userID = "local-admin"
	}
	if displayName == "" {
		displayName = userID
	}

	h.mu.Lock()
	var targetRoom *Room
	for _, r := range h.rooms {
		r.mu.Lock()
		_, found := r.state.Invites[cleanCode]
		if !found && strings.EqualFold(r.state.InviteCode, cleanCode) {
			found = true
		}
		r.mu.Unlock()
		if found {
			targetRoom = r
			break
		}
	}
	h.mu.Unlock()

	if targetRoom == nil {
		return nil, nil, ErrInviteInvalid
	}

	targetRoom.mu.Lock()
	inv, ok := targetRoom.state.Invites[cleanCode]
	now := time.Now()
	roleToGrant := RoleEditor
	if ok {
		if now.After(inv.ExpiresAt) {
			targetRoom.mu.Unlock()
			return nil, nil, fmt.Errorf("%w：该邀请码已过期", ErrInviteInvalid)
		}
		if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
			targetRoom.mu.Unlock()
			return nil, nil, fmt.Errorf("%w：该邀请码使用次数已达上限", ErrInviteInvalid)
		}
		roleToGrant = inv.Role
	}

	// Owner remains owner
	if targetRoom.state.OwnerID == userID {
		existingOwner := targetRoom.state.Members[userID]
		if existingOwner == nil {
			existingOwner = &RoomMember{UserID: userID, DisplayName: displayName, Role: RoleOwner, JoinedAt: now}
			targetRoom.state.Members[userID] = existingOwner
		}
		snap := cloneRoomState(&targetRoom.state)
		cp := *existingOwner
		targetRoom.mu.Unlock()
		return &snap, &cp, nil
	}

	ownerID := targetRoom.state.OwnerID
	targetRoom.mu.Unlock()

	// Enforce owner's MembershipPlan.MaxCollabEditors when granting editor seat!
	// Note: viewer and commenter do NOT occupy editor seats!
	maxEditors, planName := h.ownerQuota(ownerID)

	targetRoom.mu.Lock()
	existingMember := targetRoom.state.Members[userID]
	alreadyEditor := existingMember != nil && (existingMember.Role == RoleOwner || existingMember.Role == RoleEditor)

	if roleToGrant == RoleEditor && !alreadyEditor {
		editorSeats := countEditorMembersLocked(targetRoom)
		if editorSeats >= maxEditors {
			targetRoom.mu.Unlock()
			return nil, nil, fmt.Errorf("%w：房主当前为【%s】，最多支持 %d 名协同编辑者（当前已占 %d/%d 席）。请房主升级月卡(8人)/年卡(16人)/团队旗舰版(50人)，或改用只读观察者(viewer)邀请码加入",
				ErrEditorQuotaExceeded, planName, maxEditors, editorSeats, maxEditors)
		}
	}

	if inv != nil {
		inv.UsedCount++
	}
	mem := &RoomMember{
		UserID:      userID,
		DisplayName: displayName,
		Role:        roleToGrant,
		JoinedAt:    now,
	}
	if inv != nil {
		mem.InvitedBy = inv.CreatedBy
	}
	targetRoom.state.Members[userID] = mem
	targetRoom.state.UpdatedAt = now
	snapCopy := cloneRoomState(&targetRoom.state)
	cpMem := *mem
	targetRoom.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapCopy)
	sanitizeRoomSnapshotForRole(&snapCopy, roleToGrant, false)
	return &snapCopy, &cpMem, nil
}

func countEditorMembersLocked(room *Room) int {
	seen := make(map[string]bool)
	if room.state.OwnerID != "" {
		seen[room.state.OwnerID] = true
	}
	for uid, m := range room.state.Members {
		if m.Role == RoleOwner || m.Role == RoleEditor {
			seen[uid] = true
		}
	}
	if len(seen) == 0 {
		return 1
	}
	return len(seen)
}

func countActiveEditorPeersLocked(room *Room, excludePeerID string) int {
	// Deduplicate by UserID so a single editor reconnecting or opening a second tab
	// is never double-counted against MaxCollabEditors!
	seen := make(map[string]bool)
	for pid, c := range room.clients {
		if pid == excludePeerID {
			continue
		}
		if c.peer.Role == RoleOwner || c.peer.Role == RoleEditor {
			key := strings.TrimSpace(c.peer.UserID)
			if key == "" {
				key = pid
			}
			seen[key] = true
		}
	}
	return len(seen)
}

// reapOrphanLocksLocked releases any node locks whose holding peer is no longer connected in room.clients.
func reapOrphanLocksLocked(room *Room) []*CanvasNode {
	var unlocked []*CanvasNode
	for _, n := range room.state.Nodes {
		if n == nil || (n.LockedBy == "" && n.LockedByUserID == "" && n.LockedByPeerID == "") {
			continue
		}
		if n.LockedByPeerID != "" {
			if _, alive := room.clients[n.LockedByPeerID]; alive {
				continue
			}
		} else if len(room.clients) > 0 {
			// Legacy lock without peerID: check if any active client belongs to LockedByUserID
			alive := false
			for _, c := range room.clients {
				if n.LockedByUserID != "" && c.peer.UserID == n.LockedByUserID {
					alive = true
					break
				}
			}
			if alive {
				continue
			}
		} else {
			// No active clients at all -> orphan lock
		}
		n.LockedBy = ""
		n.LockedByUserID = ""
		n.LockedByPeerID = ""
		room.state.Lamport++
		n.Lamport = room.state.Lamport
		recordNodeRevisionLocked(room, n)
		unlocked = append(unlocked, cloneSingleNode(n))
	}
	return unlocked
}

// AuthorizeWSConnect validates room existence, membership in server mode, and MaxCollabEditors concurrency before upgrading WS!
func (h *Hub) AuthorizeWSConnect(roomID, userID string, isAdmin bool) (RoomRole, error) {
	if roomID == "" {
		roomID = "room-main-studio"
	}
	if err := ValidateRoomID(roomID); err != nil {
		return "", err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		if h.mode == "server" {
			return "", ErrRoomNotFound
		}
		var createErr error
		room, createErr = h.getOrCreateRoom(roomID)
		if createErr != nil {
			return "", createErr
		}
	}
	role, err := h.ResolveMemberRole(room.state.ID, userID, isAdmin)
	if err != nil {
		return "", err
	}
	if role == RoleEditor {
		room.mu.Lock()
		ownerID := room.state.OwnerID
		activeEditors := countActiveEditorPeersLocked(room, "")
		_, isPersistedMember := room.state.Members[userID]
		room.mu.Unlock()

		maxEditors, planName := h.ownerQuota(ownerID)
		// If not already counted as a persisted editor within quota, enforce concurrent editor seat cap
		if !isPersistedMember && activeEditors >= maxEditors {
			return "", fmt.Errorf("%w：当前房间在线编辑人数已达【%s】上限 (%d 人)，请升级会员等级或以只读观察者身份加入",
				ErrEditorQuotaExceeded, planName, maxEditors)
		}
	}
	return role, nil
}

// CheckNodeEditable verifies caller has owner/editor permission and node is not locked by another user.
// Never uses mutable DisplayName for lock identity matching!
func (h *Hub) CheckNodeEditable(roomID, nodeID, userID, displayName string, isAdmin bool) error {
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return err
	}
	if role != RoleOwner && role != RoleEditor {
		return fmt.Errorf("%w：当前角色 (%s) 无权发起生成或修改画布节点", ErrPermissionDenied, role)
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return ErrRoomNotFound
	}
	room.mu.Lock()
	// Self-heal any orphaned locks left by disconnected peers before rejecting edits
	var healed []*CanvasNode
	if n, exists := room.state.Nodes[nodeID]; exists && n != nil {
		if n.LockedByPeerID != "" {
			if _, alive := room.clients[n.LockedByPeerID]; !alive {
				n.LockedBy = ""
				n.LockedByUserID = ""
				n.LockedByPeerID = ""
				room.state.Lamport++
				n.Lamport = room.state.Lamport
				recordNodeRevisionLocked(room, n)
				healed = append(healed, cloneSingleNode(n))
			}
		}
		if isNodeLockedForUser(n, userID) {
			room.mu.Unlock()
			return fmt.Errorf("%w：节点正由 %s 锁定编辑中", ErrNodeLocked, defaultCollabStr(n.LockedBy, n.LockedByUserID))
		}
	}
	var snapCopy *RoomSnapshot
	if len(healed) > 0 {
		cp := cloneRoomState(&room.state)
		snapCopy = &cp
	}
	room.mu.Unlock()
	if snapCopy != nil {
		_ = h.saveRoomSnapshot(snapCopy)
		for _, un := range healed {
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    un,
				"lamport": snapCopy.Lamport,
			})
		}
	}
	return nil
}

func isNodeLockedForUser(n *CanvasNode, userID string) bool {
	if n == nil || (n.LockedBy == "" && n.LockedByUserID == "" && n.LockedByPeerID == "") {
		return false
	}
	if n.LockedByUserID != "" {
		return userID == "" || n.LockedByUserID != userID
	}
	return true
}

// =============================================================================
// Historical Snapshots & Lossless Rollback
// =============================================================================

func (h *Hub) ListSnapshots(roomID, userID string, isAdmin bool) ([]*CanvasHistorySnapshot, int64, error) {
	if _, err := h.ResolveMemberRole(roomID, userID, isAdmin); err != nil {
		return nil, 0, err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, 0, ErrRoomNotFound
	}
	room.mu.Lock()
	defer room.mu.Unlock()
	out := make([]*CanvasHistorySnapshot, 0, len(room.snapshots))
	for i := len(room.snapshots) - 1; i >= 0; i-- {
		s := room.snapshots[i]
		out = append(out, &CanvasHistorySnapshot{
			ID:        s.ID,
			RoomID:    s.RoomID,
			Title:     s.Title,
			Reason:    s.Reason,
			CreatedBy: s.CreatedBy,
			Lamport:   s.Lamport,
			NodeCount: s.NodeCount,
			EdgeCount: s.EdgeCount,
			CreatedAt: s.CreatedAt,
		})
	}
	return out, room.state.Lamport, nil
}

func (h *Hub) CreateSnapshot(roomID, userID, actorName, title, reason string, isAdmin bool) (*CanvasHistorySnapshot, error) {
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleEditor {
		return nil, fmt.Errorf("%w：仅房主或编辑者可创建历史快照", ErrPermissionDenied)
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	room.mu.Lock()
	snap := h.appendSnapshotLocked(room, defaultCollabStr(actorName, userID), defaultCollabStr(title, fmt.Sprintf("手动快照 #v%d", room.state.Lamport)), defaultCollabStr(reason, "manual"))
	snapsCopy := cloneSnapshotsSlice(room.snapshots)
	room.mu.Unlock()

	_ = h.saveRoomSnapshotsFile(room.state.ID, snapsCopy)
	cp := *snap
	cp.State = nil
	return &cp, nil
}

func (h *Hub) RestoreSnapshot(roomID, snapID, userID, actorName string, isAdmin bool) (*RoomSnapshot, error) {
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleEditor {
		return nil, fmt.Errorf("%w：仅房主或编辑者可回滚历史快照", ErrPermissionDenied)
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}

	room.mu.Lock()
	var target *CanvasHistorySnapshot
	for _, s := range room.snapshots {
		if s.ID == strings.TrimSpace(snapID) {
			target = s
			break
		}
	}
	if target == nil || target.State == nil {
		room.mu.Unlock()
		return nil, errors.New("指定的历史版本快照不存在")
	}

	actor := defaultCollabStr(actorName, userID)
	// Save automatic safety pre-image snapshot before restoring (aligned with Yingce canvas_history.go)
	_ = h.appendSnapshotLocked(room, actor, fmt.Sprintf("回滚前自动备份 (#v%d)", room.state.Lamport), "before_restore")

	restoredContent := cloneContentState(target.State)
	// Clear ephemeral locks & in-flight flags upon restore
	for _, n := range restoredContent.Nodes {
		n.LockedBy = ""
		n.LockedByUserID = ""
		n.LockedByPeerID = ""
		if n.Status == "generating" {
			n.Status = "idle"
			n.Progress = 0
		}
		if n.FieldClocks == nil {
			n.FieldClocks = make(map[string]int64)
		}
	}
	room.state.MediaInfoVisible = restoredContent.MediaInfoVisible
	room.state.Nodes = restoredContent.Nodes
	room.state.Edges = restoredContent.Edges
	room.state.Comments = restoredContent.Comments
	room.state.Lamport++
	room.state.UpdatedAt = time.Now()

	room.nodeRevisions = make(map[string]map[int64]CanvasNode)
	for _, n := range room.state.Nodes {
		n.Lamport = room.state.Lamport
		recordNodeRevisionLocked(room, n)
	}

	snapStateCopy := cloneRoomState(&room.state)
	snapsCopy := cloneSnapshotsSlice(room.snapshots)
	room.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapStateCopy)
	_ = h.saveRoomSnapshotsFile(room.state.ID, snapsCopy)

	broadcastRoomWithSanitizedState(room, map[string]any{
		"type":       "room_restored",
		"snapshotId": target.ID,
		"title":      target.Title,
		"actor":      actor,
		"lamport":    snapStateCopy.Lamport,
	}, &snapStateCopy)
	sanitizeRoomSnapshotForRole(&snapStateCopy, role, isAdmin)
	return &snapStateCopy, nil
}

func (h *Hub) appendSnapshotLocked(room *Room, actor, title, reason string) *CanvasHistorySnapshot {
	content := extractContentState(&room.state)
	snap := &CanvasHistorySnapshot{
		ID:        "snap_" + shortHex(5),
		RoomID:    room.state.ID,
		Title:     title,
		Reason:    reason,
		CreatedBy: actor,
		Lamport:   room.state.Lamport,
		NodeCount: len(content.Nodes),
		EdgeCount: len(content.Edges),
		CreatedAt: time.Now(),
		State:     content,
	}
	room.snapshots = append(room.snapshots, snap)
	if len(room.snapshots) > 40 {
		room.snapshots = room.snapshots[len(room.snapshots)-40:]
	}
	return snap
}

// =============================================================================
// JSON Project Export / Import
// =============================================================================

func (h *Hub) ExportProject(roomID, userID string, isAdmin bool) (*CanvasProjectBundle, error) {
	if _, err := h.ResolveMemberRole(roomID, userID, isAdmin); err != nil {
		return nil, err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	room.mu.Lock()
	content := extractContentState(&room.state)
	name := room.state.Name
	id := room.state.ID
	room.mu.Unlock()

	return &CanvasProjectBundle{
		SchemaVersion:    "huahua.yingce.canvas/v2",
		ExportedAt:       time.Now(),
		RoomID:           id,
		RoomName:         name,
		MediaInfoVisible: content.MediaInfoVisible,
		Nodes:            content.Nodes,
		Edges:            content.Edges,
		Comments:         content.Comments,
	}, nil
}

func (h *Hub) ImportProject(roomID, userID, actorName string, isAdmin bool, bundle CanvasProjectBundle) (*RoomSnapshot, error) {
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleEditor {
		return nil, fmt.Errorf("%w：仅房主或编辑者可导入画布工程", ErrPermissionDenied)
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	if bundle.Nodes == nil {
		bundle.Nodes = make(map[string]*CanvasNode)
	}
	if bundle.Edges == nil {
		bundle.Edges = make(map[string]*CanvasEdge)
	}
	if bundle.Comments == nil {
		bundle.Comments = make(map[string]*CanvasComment)
	}

	actor := defaultCollabStr(actorName, userID)
	room.mu.Lock()
	_ = h.appendSnapshotLocked(room, actor, fmt.Sprintf("导入前自动备份 (#v%d)", room.state.Lamport), "before_import")
	if strings.TrimSpace(bundle.RoomName) != "" {
		room.state.Name = strings.TrimSpace(bundle.RoomName)
	}
	room.state.MediaInfoVisible = bundle.MediaInfoVisible
	room.state.Lamport++
	for id, n := range bundle.Nodes {
		if n == nil {
			continue
		}
		n.ID = id
		n.Kind = normalizeNodeKind(n.Kind)
		n.LockedBy = ""
		n.LockedByUserID = ""
		n.LockedByPeerID = ""
		n.Lamport = room.state.Lamport
		if n.FieldClocks == nil {
			n.FieldClocks = make(map[string]int64)
		}
	}
	room.state.Nodes = bundle.Nodes
	room.state.Edges = bundle.Edges
	room.state.Comments = bundle.Comments
	room.state.UpdatedAt = time.Now()

	room.nodeRevisions = make(map[string]map[int64]CanvasNode)
	for _, n := range room.state.Nodes {
		recordNodeRevisionLocked(room, n)
	}
	snapCopy := cloneRoomState(&room.state)
	snapsCopy := cloneSnapshotsSlice(room.snapshots)
	room.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapCopy)
	_ = h.saveRoomSnapshotsFile(room.state.ID, snapsCopy)

	broadcastRoomWithSanitizedState(room, map[string]any{
		"type":    "room_restored",
		"title":   "导入画布工程 JSON",
		"actor":   actor,
		"lamport": snapCopy.Lamport,
	}, &snapCopy)
	sanitizeRoomSnapshotForRole(&snapCopy, role, isAdmin)
	return &snapCopy, nil
}

// ImportNodesAndEdges atomically appends/merges a batch of nodes and edges into an existing collaboration room
// (e.g. one-click AI storyboard/script Skill import) without wiping existing canvas nodes, creating a safety
// before_import snapshot and broadcasting a single synchronized update to all online peers.
func (h *Hub) ImportNodesAndEdges(roomID, actor string, nodes []*CanvasNode, edges []*CanvasEdge) (*ImportNodesResult, error) {
	if roomID == "" {
		roomID = "room-main-studio"
	}
	if err := ValidateRoomID(roomID); err != nil {
		return nil, err
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		return nil, ErrRoomNotFound
	}
	if len(nodes) == 0 && len(edges) == 0 {
		return nil, errors.New("导入节点与连线列表不能同时为空")
	}

	cleanActor := defaultCollabStr(actor, "AI Skill 导入")
	now := time.Now()

	room.mu.Lock()
	normalizeRoomMaps(&room.state)
	safetySnap := h.appendSnapshotLocked(room, cleanActor, fmt.Sprintf("批量导入前自动备份 (#v%d)", room.state.Lamport), "before_import")

	// Compute layout anchor if imported nodes all lack coordinates (0, 0)
	allOrigin := len(nodes) > 0
	for _, n := range nodes {
		if n != nil && (n.X != 0 || n.Y != 0) {
			allOrigin = false
			break
		}
	}
	baseX, baseY := 80.0, 80.0
	if allOrigin && len(room.state.Nodes) > 0 {
		maxY := 0.0
		for _, ex := range room.state.Nodes {
			if ex != nil && ex.Y > maxY {
				maxY = ex.Y
			}
		}
		baseY = maxY + 240
	}

	room.state.Lamport++
	lamport := room.state.Lamport

	importedNodeIDs := make([]string, 0, len(nodes))
	for idx, rawNode := range nodes {
		if rawNode == nil {
			continue
		}
		n := cloneSingleNode(rawNode)
		n.ID = strings.TrimSpace(n.ID)
		if n.ID == "" {
			n.Kind = normalizeNodeKind(n.Kind)
			n.ID = fmt.Sprintf("node_%s_%s", n.Kind, shortHex(4))
		} else {
			n.Kind = normalizeNodeKind(n.Kind)
		}
		if allOrigin {
			col := idx % 4
			row := idx / 4
			n.X = baseX + float64(col)*340
			n.Y = baseY + float64(row)*220
		}
		if strings.TrimSpace(n.Title) == "" {
			n.Title = fmt.Sprintf("%s 节点 #%d", n.Kind, idx+1)
		}
		if strings.TrimSpace(n.Status) == "" {
			n.Status = "idle"
		}
		// Never allow imported nodes to hold spoofed locks or stale in-flight task states
		n.LockedBy = ""
		n.LockedByUserID = ""
		n.LockedByPeerID = ""
		n.ActiveTaskID = ""
		if n.Status == "generating" {
			n.Status = "idle"
			n.Progress = 0
		}
		n.Lamport = lamport
		n.UpdatedBy = cleanActor
		if n.FieldClocks == nil {
			n.FieldClocks = make(map[string]int64)
		}
		for _, f := range []string{"x", "y", "title", "prompt", "selectedModel", "kind"} {
			n.FieldClocks[f] = lamport
		}
		room.state.Nodes[n.ID] = n
		recordNodeRevisionLocked(room, n)
		importedNodeIDs = append(importedNodeIDs, n.ID)
	}

	// Build existing edge pair set for deduplication
	existingPairs := make(map[string]bool, len(room.state.Edges))
	for _, ex := range room.state.Edges {
		if ex != nil {
			existingPairs[ex.FromID+"->"+ex.ToID] = true
		}
	}

	importedEdgeIDs := make([]string, 0, len(edges))
	skippedEdges := 0
	for _, rawEdge := range edges {
		if rawEdge == nil {
			continue
		}
		fromID := strings.TrimSpace(rawEdge.FromID)
		toID := strings.TrimSpace(rawEdge.ToID)
		if fromID == "" || toID == "" || fromID == toID {
			skippedEdges++
			continue
		}
		if room.state.Nodes[fromID] == nil || room.state.Nodes[toID] == nil {
			skippedEdges++
			continue
		}
		pairKey := fromID + "->" + toID
		if existingPairs[pairKey] {
			skippedEdges++
			continue
		}
		eid := strings.TrimSpace(rawEdge.ID)
		if eid == "" || room.state.Edges[eid] != nil {
			eid = "edge_" + shortHex(4)
		}
		edgeCopy := &CanvasEdge{
			ID:     eid,
			FromID: fromID,
			ToID:   toID,
			Label:  strings.TrimSpace(rawEdge.Label),
		}
		room.state.Edges[eid] = edgeCopy
		existingPairs[pairKey] = true
		importedEdgeIDs = append(importedEdgeIDs, eid)
	}

	room.state.UpdatedAt = now
	room.dirty = false
	snapCopy := cloneRoomState(&room.state)
	snapsCopy := cloneSnapshotsSlice(room.snapshots)
	room.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapCopy)
	_ = h.saveRoomSnapshotsFile(room.state.ID, snapsCopy)

	broadcastRoomWithSanitizedState(room, map[string]any{
		"type":            "room_restored",
		"subEvent":        "batch_import",
		"title":           fmt.Sprintf("批量导入 %d 个节点 / %d 条连线", len(importedNodeIDs), len(importedEdgeIDs)),
		"actor":           cleanActor,
		"lamport":         snapCopy.Lamport,
		"importedNodeIds": importedNodeIDs,
		"importedEdgeIds": importedEdgeIDs,
	}, &snapCopy)

	return &ImportNodesResult{
		RoomID:          snapCopy.ID,
		Lamport:         snapCopy.Lamport,
		SnapshotID:      safetySnap.ID,
		ImportedNodeIDs: importedNodeIDs,
		ImportedEdgeIDs: importedEdgeIDs,
		SkippedEdges:    skippedEdges,
		State:           &snapCopy,
	}, nil
}

// ImportNodesAndEdgesForUser checks room role permission (Owner or Editor) before invoking ImportNodesAndEdges.
func (h *Hub) ImportNodesAndEdgesForUser(roomID, userID, actor string, isAdmin bool, nodes []*CanvasNode, edges []*CanvasEdge) (*ImportNodesResult, error) {
	if roomID == "" {
		roomID = "room-main-studio"
	}
	role, err := h.ResolveMemberRole(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleEditor {
		return nil, fmt.Errorf("%w：仅房主或编辑者可批量导入画布节点", ErrPermissionDenied)
	}
	res, err := h.ImportNodesAndEdges(roomID, defaultCollabStr(actor, userID), nodes, edges)
	if err != nil {
		return nil, err
	}
	if res != nil && res.State != nil {
		sanitizeRoomSnapshotForRole(res.State, role, isAdmin)
	}
	return res, nil
}

// =============================================================================
// yingce.CanvasBroadcaster Implementation (Real-time AI Generation Sync!)
// =============================================================================

func (h *Hub) OnNodeGenerationProgress(roomID, nodeID, taskID, actor string, progress int) {
	room, ok := h.findRoom(roomID)
	if !ok {
		return
	}
	room.mu.Lock()
	n, exists := room.state.Nodes[nodeID]
	if !exists || n == nil {
		room.mu.Unlock()
		return
	}
	n.Status = "generating"
	n.Progress = progress
	n.ActiveTaskID = taskID
	n.LastError = ""
	room.state.Lamport++
	n.Lamport = room.state.Lamport
	recordNodeRevisionLocked(room, n)
	nodeCopy := cloneSingleNode(n)
	lamport := room.state.Lamport
	room.mu.Unlock()

	broadcastRoom(room, map[string]any{
		"type":     "node_updated",
		"subEvent": "generating",
		"node":     nodeCopy,
		"taskId":   taskID,
		"progress": progress,
		"lamport":  lamport,
		"actor":    actor,
	})
}

func (h *Hub) OnNodeGenerationCompleted(roomID, nodeID, taskID, actor, producedModel, mediaURL, textContent string, meta *yingce.MediaArtifactMeta) {
	room, ok := h.findRoom(roomID)
	if !ok {
		return
	}
	room.mu.Lock()
	n, exists := room.state.Nodes[nodeID]
	if !exists || n == nil {
		room.mu.Unlock()
		return
	}
	n.Status = "ready"
	n.Progress = 100
	n.ActiveTaskID = ""
	n.LastError = ""
	n.ProducedModel = producedModel // Written ONLY upon successful generation per CONTEXT.md!
	if mediaURL != "" {
		n.MediaURL = mediaURL
	}
	if textContent != "" {
		n.TextContent = textContent
	}
	if meta != nil {
		n.MediaMeta = &MediaMeta{
			Width:       meta.Width,
			Height:      meta.Height,
			SizeBytes:   meta.SizeBytes,
			DurationSec: meta.DurationSec,
			MIMEType:    meta.MIMEType,
			Format:      meta.Format,
		}
	}
	room.state.Lamport++
	n.Lamport = room.state.Lamport
	n.UpdatedBy = actor
	if n.FieldClocks == nil {
		n.FieldClocks = make(map[string]int64)
	}
	n.FieldClocks["producedModel"] = n.Lamport
	n.FieldClocks["mediaUrl"] = n.Lamport
	n.FieldClocks["mediaMeta"] = n.Lamport
	room.state.UpdatedAt = time.Now()
	recordNodeRevisionLocked(room, n)
	nodeCopy := cloneSingleNode(n)
	snapCopy := cloneRoomState(&room.state)
	room.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapCopy)
	broadcastRoom(room, map[string]any{
		"type":     "node_updated",
		"subEvent": "generation_completed",
		"node":     nodeCopy,
		"taskId":   taskID,
		"lamport":  snapCopy.Lamport,
		"actor":    actor,
	})
}

func (h *Hub) OnNodeGenerationFailed(roomID, nodeID, taskID, actor, errMsg string) {
	room, ok := h.findRoom(roomID)
	if !ok {
		return
	}
	room.mu.Lock()
	n, exists := room.state.Nodes[nodeID]
	if !exists || n == nil {
		room.mu.Unlock()
		return
	}
	n.Status = "failed"
	n.Progress = 0
	n.ActiveTaskID = ""
	n.LastError = errMsg
	room.state.Lamport++
	n.Lamport = room.state.Lamport
	recordNodeRevisionLocked(room, n)
	nodeCopy := cloneSingleNode(n)
	snapCopy := cloneRoomState(&room.state)
	room.mu.Unlock()

	_ = h.saveRoomSnapshot(&snapCopy)
	broadcastRoom(room, map[string]any{
		"type":     "node_updated",
		"subEvent": "generation_failed",
		"node":     nodeCopy,
		"taskId":   taskID,
		"error":    errMsg,
		"lamport":  snapCopy.Lamport,
		"actor":    actor,
	})
}

// =============================================================================
// Real-Time WebSocket Session Loop (with Hard Role & Lock Enforcement)
// =============================================================================

func (h *Hub) ServeWS(conn *ws.Conn, roomID, userID, displayName, color string) {
	h.ServeWSWithRole(conn, roomID, userID, displayName, color, "")
}

func (h *Hub) ServeWSWithRole(conn *ws.Conn, roomID, userID, displayName, color string, preResolvedRole RoomRole) {
	if roomID == "" {
		roomID = "room-main-studio"
	}
	if err := ValidateRoomID(roomID); err != nil {
		sendJSON(conn, map[string]any{"type": "permission_denied", "code": "invalid_room_id", "message": err.Error()})
		_ = conn.Close()
		return
	}
	room, ok := h.findRoom(roomID)
	if !ok {
		if h.mode == "server" {
			sendJSON(conn, map[string]any{"type": "permission_denied", "message": ErrRoomNotFound.Error()})
			_ = conn.Close()
			return
		}
		var createErr error
		room, createErr = h.getOrCreateRoom(roomID)
		if createErr != nil {
			sendJSON(conn, map[string]any{"type": "permission_denied", "code": "invalid_room_id", "message": createErr.Error()})
			_ = conn.Close()
			return
		}
	}

	role := preResolvedRole
	if role == "" {
		resolved, err := h.ResolveMemberRole(room.state.ID, userID, false)
		if err != nil {
			sendJSON(conn, map[string]any{"type": "permission_denied", "message": err.Error()})
			_ = conn.Close()
			return
		}
		role = resolved
	}

	peerID := "peer_" + shortHex(4)
	if strings.TrimSpace(userID) == "" {
		userID = "anon_" + peerID
	}
	if displayName == "" {
		displayName = "协作者-" + peerID[len(peerID)-4:]
	}
	if color == "" {
		palette := []string{"#26744e", "#704c93", "#996716", "#2563eb", "#dc2626", "#0891b2"}
		color = palette[time.Now().UnixNano()%int64(len(palette))]
	}

	session := &clientSession{
		peer: PresencePeer{
			PeerID:      peerID,
			UserID:      userID,
			DisplayName: displayName,
			Color:       color,
			Role:        role,
			CursorX:     180,
			CursorY:     160,
			UpdatedAt:   time.Now(),
		},
		conn:   conn,
		sendCh: make(chan []byte, 128),
	}

	room.mu.Lock()
	// Self-heal any orphaned locks left behind by previously dropped peers before sending init state
	healedLocks := reapOrphanLocksLocked(room)
	room.clients[peerID] = session
	stateView := cloneRoomState(&room.state)
	sanitizeRoomSnapshotForRole(&stateView, role, false)
	maxEditors, planName := h.ownerQuota(room.state.OwnerID)
	initPayload := map[string]any{
		"type":  "room_init",
		"self":  session.peer,
		"state": stateView,
		"peers": collectPeersLocked(room),
		"quota": map[string]any{
			"maxCollabEditors": maxEditors,
			"planName":         planName,
			"editorSeatsUsed":  countEditorMembersLocked(room),
		},
	}
	var healedSnap *RoomSnapshot
	if len(healedLocks) > 0 {
		cp := cloneRoomState(&room.state)
		healedSnap = &cp
	}
	room.mu.Unlock()

	if healedSnap != nil {
		_ = h.saveRoomSnapshot(healedSnap)
	}

	// Send initial room snapshot synchronously before launching async writer pump so room_init is strictly first
	sendJSON(conn, initPayload)

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for raw := range session.sendCh {
			if err := conn.WriteText(raw); err != nil {
				_ = conn.Close()
				return
			}
		}
	}()

	h.broadcastPresence(room)

	defer func() {
		var unlockedNodes []*CanvasNode
		var snapCopy *RoomSnapshot
		wasPersisted := false
		room.mu.Lock()
		delete(room.clients, peerID)
		// Auto-release any node locks held by this disconnected peer AND any orphaned peer locks!
		for _, n := range room.state.Nodes {
			if n == nil {
				continue
			}
			if n.LockedByPeerID == peerID || (n.LockedByPeerID != "" && room.clients[n.LockedByPeerID] == nil) {
				n.LockedBy = ""
				n.LockedByUserID = ""
				n.LockedByPeerID = ""
				room.state.Lamport++
				n.Lamport = room.state.Lamport
				recordNodeRevisionLocked(room, n)
				unlockedNodes = append(unlockedNodes, cloneSingleNode(n))
			}
		}
		if len(unlockedNodes) > 0 || room.dirty {
			room.dirty = false
			wasPersisted = room.persisted
			cp := cloneRoomState(&room.state)
			snapCopy = &cp
		}
		room.mu.Unlock()
		session.stop()
		_ = conn.Close()
		<-writerDone
		if snapCopy != nil {
			if wasPersisted {
				_ = h.saveRoomSnapshotIfExists(snapCopy)
			} else {
				_ = h.saveRoomSnapshot(snapCopy)
			}
			for _, un := range unlockedNodes {
				broadcastRoom(room, map[string]any{
					"type":    "node_updated",
					"node":    un,
					"lamport": snapCopy.Lamport,
					"actor":   displayName,
				})
			}
		}
		h.broadcastPresence(room)
	}()

	for {
		raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var msg map[string]any
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		msgType, _ := msg["type"].(string)

		// Refresh member role dynamically in case owner upgraded/changed role
		room.mu.Lock()
		if m, exists := room.state.Members[userID]; exists && userID != "" {
			session.peer.Role = m.Role
		}
		curRole := session.peer.Role
		room.mu.Unlock()

		// =====================================================================
		// HARD SERVER-SIDE ROLE PERMISSION GUARD (Never rely on UI hiding!)
		// =====================================================================
		if msgType != "awareness" && msgType != "ping" {
			if curRole == RoleViewer {
				sendSessionJSON(session, map[string]any{
					"type":    "permission_denied",
					"action":  msgType,
					"role":    curRole,
					"message": "当前身份为只读观察者 (viewer)，无权修改画布节点、连线或发表批注",
				})
				continue
			}
			if curRole == RoleCommenter && msgType != "comment_add" && msgType != "comment_resolve" {
				sendSessionJSON(session, map[string]any{
					"type":    "permission_denied",
					"action":  msgType,
					"role":    curRole,
					"message": "当前身份为批注者 (commenter)，仅可浏览与添加批注图钉，无权编辑节点或连线",
				})
				continue
			}
		}

		switch msgType {
		case "ping":
			room.mu.Lock()
			session.peer.UpdatedAt = time.Now()
			room.mu.Unlock()
			sendSessionJSON(session, map[string]any{
				"type": "pong",
				"ts":   time.Now().UnixMilli(),
			})

		case "awareness":
			room.mu.Lock()
			if cx, ok := msg["cursorX"].(float64); ok {
				session.peer.CursorX = cx
			}
			if cy, ok := msg["cursorY"].(float64); ok {
				session.peer.CursorY = cy
			}
			if sel, ok := msg["selectedNode"].(string); ok {
				session.peer.SelectedNode = sel
			}
			session.peer.UpdatedAt = time.Now()
			room.mu.Unlock()
			h.broadcastPresence(room)

		case "node_lock":
			nodeID, _ := msg["nodeId"].(string)
			if nodeID == "" {
				continue
			}
			room.mu.Lock()
			target := room.state.Nodes[nodeID]
			if target == nil {
				room.mu.Unlock()
				continue
			}
			if isLockedByOtherPeerLocked(room, target, session) {
				holder := target.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   nodeID,
					"lockedBy": holder,
					"message":  "该节点正由 " + holder + " 锁定编辑中",
				})
				continue
			}
			target.LockedBy = session.peer.DisplayName
			target.LockedByUserID = session.peer.UserID
			target.LockedByPeerID = session.peer.PeerID
			room.state.Lamport++
			target.Lamport = room.state.Lamport
			room.state.UpdatedAt = time.Now()
			room.dirty = false
			recordNodeRevisionLocked(room, target)
			nodeCopy := cloneSingleNode(target)
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    nodeCopy,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "node_unlock":
			nodeID, _ := msg["nodeId"].(string)
			force, _ := msg["force"].(bool)
			if nodeID == "" {
				continue
			}
			room.mu.Lock()
			target := room.state.Nodes[nodeID]
			if target == nil {
				room.mu.Unlock()
				continue
			}
			if isLockedByOtherPeerLocked(room, target, session) && !(force && curRole == RoleOwner) {
				holder := target.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   nodeID,
					"lockedBy": holder,
					"message":  "仅锁定持有者 (" + holder + ") 或房主可解锁该节点",
				})
				continue
			}
			target.LockedBy = ""
			target.LockedByUserID = ""
			target.LockedByPeerID = ""
			room.state.Lamport++
			target.Lamport = room.state.Lamport
			room.state.UpdatedAt = time.Now()
			room.dirty = false
			recordNodeRevisionLocked(room, target)
			nodeCopy := cloneSingleNode(target)
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    nodeCopy,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "node_move":
			nodeID, _ := msg["nodeId"].(string)
			nx, okX := msg["x"].(float64)
			ny, okY := msg["y"].(float64)
			if nodeID == "" || (!okX && !okY) {
				continue
			}
			room.mu.Lock()
			existing := room.state.Nodes[nodeID]
			if existing == nil {
				room.mu.Unlock()
				continue
			}
			if isLockedByOtherPeerLocked(room, existing, session) {
				holder := existing.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   nodeID,
					"lockedBy": holder,
					"message":  "该节点正由 " + holder + " 锁定编辑中",
				})
				continue
			}
			room.state.Lamport++
			if existing.FieldClocks == nil {
				existing.FieldClocks = make(map[string]int64)
			}
			if okX {
				existing.X = nx
				existing.FieldClocks["x"] = room.state.Lamport
			}
			if okY {
				existing.Y = ny
				existing.FieldClocks["y"] = room.state.Lamport
			}
			existing.Lamport = room.state.Lamport
			existing.UpdatedBy = session.peer.DisplayName
			now := time.Now()
			room.state.UpdatedAt = now
			recordNodeRevisionLocked(room, existing)
			nodeCopy := cloneSingleNode(existing)
			lamport := room.state.Lamport
			var snapCopy *RoomSnapshot
			// Throttle high-frequency drag disk writes (every 120ms) while keeping WS broadcast 0-latency!
			if now.Sub(room.lastMoveSaveAt) >= 120*time.Millisecond {
				room.lastMoveSaveAt = now
				room.dirty = false
				cp := cloneRoomState(&room.state)
				snapCopy = &cp
			} else {
				room.dirty = true
			}
			room.mu.Unlock()

			if snapCopy != nil {
				_ = h.saveRoomSnapshot(snapCopy)
			}
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    nodeCopy,
				"lamport": lamport,
				"actor":   session.peer.DisplayName,
			})

		case "node_patch":
			nodeID, _ := msg["nodeId"].(string)
			fields, _ := msg["fields"].(map[string]any)
			var baseLamport int64
			if bl, ok := msg["baseLamport"].(float64); ok && bl > 0 {
				baseLamport = int64(bl)
			}
			if nodeID == "" || len(fields) == 0 {
				continue
			}
			room.mu.Lock()
			existing := room.state.Nodes[nodeID]
			if existing == nil {
				room.mu.Unlock()
				continue
			}
			if isLockedByOtherPeerLocked(room, existing, session) {
				holder := existing.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   nodeID,
					"lockedBy": holder,
					"message":  "该节点正由 " + holder + " 锁定编辑中",
				})
				continue
			}
			room.state.Lamport++
			applied, skipped := applyNodeFieldPatchWithGuardLocked(existing, fields, baseLamport, room.state.Lamport)
			if len(applied) == 0 && len(skipped) > 0 {
				// All fields were superseded by newer edits -> notify sender with authoritative node!
				room.state.Lamport--
				nodeCopy := cloneSingleNode(existing)
				curLamport := room.state.Lamport
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":          "version_conflict",
					"nodeId":        nodeID,
					"skippedFields": skipped,
					"node":          nodeCopy,
					"lamport":       curLamport,
					"message":       "检测到节点版本冲突，部分字段已被其他协作者更新，已同步最新权威版本",
				})
				continue
			}
			existing.Lamport = room.state.Lamport
			existing.UpdatedBy = session.peer.DisplayName
			room.state.UpdatedAt = time.Now()
			room.dirty = false
			recordNodeRevisionLocked(room, existing)
			nodeCopy := cloneSingleNode(existing)
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			if len(skipped) > 0 {
				sendSessionJSON(session, map[string]any{
					"type":          "version_conflict",
					"nodeId":        nodeID,
					"skippedFields": skipped,
					"node":          nodeCopy,
					"lamport":       snapCopy.Lamport,
					"message":       "部分字段已被更新版本覆盖，已保留高版本字段并合并其余修改",
				})
			}
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    nodeCopy,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "node_upsert":
			nodeData, _ := json.Marshal(msg["node"])
			var incoming CanvasNode
			if err := json.Unmarshal(nodeData, &incoming); err != nil || incoming.ID == "" {
				continue
			}
			incoming.Kind = normalizeNodeKind(incoming.Kind)
			room.mu.Lock()
			existing := room.state.Nodes[incoming.ID]
			if existing != nil && isLockedByOtherPeerLocked(room, existing, session) {
				holder := existing.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   incoming.ID,
					"lockedBy": holder,
					"message":  "该节点正由 " + holder + " 锁定编辑中",
				})
				continue
			}

			room.state.Lamport++
			merged := mergeIncomingNodeLocked(room, existing, &incoming, room.state.Lamport, session.peer.DisplayName)
			room.state.Nodes[merged.ID] = merged
			room.state.UpdatedAt = time.Now()
			room.dirty = false
			recordNodeRevisionLocked(room, merged)
			nodeCopy := cloneSingleNode(merged)
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "node_updated",
				"node":    nodeCopy,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "node_delete":
			nodeID, _ := msg["nodeId"].(string)
			if nodeID == "" {
				continue
			}
			room.mu.Lock()
			existing := room.state.Nodes[nodeID]
			if existing != nil && isLockedByOtherPeerLocked(room, existing, session) {
				holder := existing.LockedBy
				room.mu.Unlock()
				sendSessionJSON(session, map[string]any{
					"type":     "lock_conflict",
					"nodeId":   nodeID,
					"lockedBy": holder,
					"message":  "该节点正由 " + holder + " 锁定编辑中，无法删除",
				})
				continue
			}
			delete(room.state.Nodes, nodeID)
			for eid, edge := range room.state.Edges {
				if edge.FromID == nodeID || edge.ToID == nodeID {
					delete(room.state.Edges, eid)
				}
			}
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "node_deleted",
				"nodeId":  nodeID,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "edge_add":
			fromID, _ := msg["fromId"].(string)
			toID, _ := msg["toId"].(string)
			label, _ := msg["label"].(string)
			if fromID == "" || toID == "" || fromID == toID {
				continue
			}
			room.mu.Lock()
			// Deduplicate identical directed edge
			var existingEdge *CanvasEdge
			for _, e := range room.state.Edges {
				if e.FromID == fromID && e.ToID == toID {
					existingEdge = e
					break
				}
			}
			if existingEdge != nil {
				room.mu.Unlock()
				continue
			}
			edge := CanvasEdge{ID: "edge_" + shortHex(4), FromID: fromID, ToID: toID, Label: label}
			room.state.Edges[edge.ID] = &edge
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "edge_added",
				"edge":    edge,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "edge_delete":
			edgeID, _ := msg["edgeId"].(string)
			if edgeID == "" {
				continue
			}
			room.mu.Lock()
			delete(room.state.Edges, edgeID)
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "edge_deleted",
				"edgeId":  edgeID,
				"lamport": snapCopy.Lamport,
				"actor":   session.peer.DisplayName,
			})

		case "comment_add":
			content, _ := msg["content"].(string)
			cx, _ := msg["x"].(float64)
			cy, _ := msg["y"].(float64)
			nodeID, _ := msg["nodeId"].(string)
			if strings.TrimSpace(content) == "" {
				continue
			}
			c := CanvasComment{
				ID:         "cmt_" + shortHex(4),
				X:          cx,
				Y:          cy,
				NodeID:     nodeID,
				AuthorID:   session.peer.UserID,
				AuthorName: session.peer.DisplayName,
				Color:      session.peer.Color,
				Content:    strings.TrimSpace(content),
				CreatedAt:  time.Now(),
			}
			room.mu.Lock()
			if room.state.Comments == nil {
				room.state.Comments = make(map[string]*CanvasComment)
			}
			room.state.Comments[c.ID] = &c
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "comment_added",
				"comment": c,
				"lamport": snapCopy.Lamport,
			})

		case "comment_resolve":
			commentID, _ := msg["commentId"].(string)
			resolved, hasResolved := msg["resolved"].(bool)
			if !hasResolved {
				resolved = true
			}
			room.mu.Lock()
			c := room.state.Comments[commentID]
			if c == nil {
				room.mu.Unlock()
				continue
			}
			c.Resolved = resolved
			if resolved {
				c.ResolvedBy = session.peer.DisplayName
			} else {
				c.ResolvedBy = ""
			}
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			cpComment := *c
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":    "comment_updated",
				"comment": cpComment,
				"lamport": snapCopy.Lamport,
			})

		case "media_info_toggle":
			visible, _ := msg["visible"].(bool)
			room.mu.Lock()
			room.state.MediaInfoVisible = visible
			room.state.Lamport++
			room.state.UpdatedAt = time.Now()
			snapCopy := cloneRoomState(&room.state)
			room.mu.Unlock()

			_ = h.saveRoomSnapshot(&snapCopy)
			broadcastRoom(room, map[string]any{
				"type":             "media_info_toggled",
				"mediaInfoVisible": visible,
				"lamport":          snapCopy.Lamport,
				"actor":            session.peer.DisplayName,
			})
		}
	}
}

func isLockedByOtherPeerLocked(room *Room, n *CanvasNode, session *clientSession) bool {
	if n == nil || (n.LockedBy == "" && n.LockedByUserID == "" && n.LockedByPeerID == "") {
		return false
	}
	// Auto-release orphaned lock if the holding peer is no longer connected in room.clients
	if n.LockedByPeerID != "" && room != nil {
		if _, alive := room.clients[n.LockedByPeerID]; !alive {
			n.LockedBy = ""
			n.LockedByUserID = ""
			n.LockedByPeerID = ""
			return false
		}
	}
	return isLockedByOtherPeer(n, session)
}

func isLockedByOtherPeer(n *CanvasNode, session *clientSession) bool {
	if n == nil || (n.LockedBy == "" && n.LockedByUserID == "" && n.LockedByPeerID == "") {
		return false
	}
	if n.LockedByUserID != "" && session.peer.UserID != "" && n.LockedByUserID != session.peer.UserID {
		return true
	}
	if n.LockedByPeerID != "" {
		return n.LockedByPeerID != session.peer.PeerID
	}
	if n.LockedByUserID != "" {
		return n.LockedByUserID != session.peer.UserID
	}
	return true
}

func normalizeNodeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "script", "character", "scene", "storyboard", "image", "video", "audio":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return "storyboard"
	}
}

func applyNodeFieldPatchLocked(n *CanvasNode, fields map[string]any, clock int64) {
	_, _ = applyNodeFieldPatchWithGuardLocked(n, fields, 0, clock)
}

func applyNodeFieldPatchWithGuardLocked(n *CanvasNode, fields map[string]any, baseLamport, clock int64) (applied []string, skipped []string) {
	if n.FieldClocks == nil {
		n.FieldClocks = make(map[string]int64)
	}
	canApply := func(field string) bool {
		if baseLamport <= 0 {
			return true
		}
		if fc, ok := n.FieldClocks[field]; ok && fc > baseLamport {
			skipped = append(skipped, field)
			return false
		}
		return true
	}
	for k, v := range fields {
		switch k {
		case "title":
			if s, ok := v.(string); ok && canApply("title") {
				n.Title = s
				n.FieldClocks["title"] = clock
				applied = append(applied, "title")
			}
		case "prompt":
			if s, ok := v.(string); ok && canApply("prompt") {
				n.Prompt = s
				n.FieldClocks["prompt"] = clock
				applied = append(applied, "prompt")
			}
		case "kind":
			if s, ok := v.(string); ok && canApply("kind") {
				n.Kind = normalizeNodeKind(s)
				n.FieldClocks["kind"] = clock
				applied = append(applied, "kind")
			}
		case "selectedModel":
			if s, ok := v.(string); ok && canApply("selectedModel") {
				n.SelectedModel = s
				n.FieldClocks["selectedModel"] = clock
				applied = append(applied, "selectedModel")
			}
		case "selectedChannelId":
			if s, ok := v.(string); ok && canApply("selectedChannelId") {
				n.SelectedChannelID = s
				n.FieldClocks["selectedChannelId"] = clock
				applied = append(applied, "selectedChannelId")
			}
		case "textContent":
			if s, ok := v.(string); ok && canApply("textContent") {
				n.TextContent = s
				n.FieldClocks["textContent"] = clock
				applied = append(applied, "textContent")
			}
		case "genMode":
			if s, ok := v.(string); ok && canApply("genMode") {
				n.GenMode = s
				n.FieldClocks["genMode"] = clock
				applied = append(applied, "genMode")
			}
		case "resolution":
			if s, ok := v.(string); ok && canApply("resolution") {
				n.Resolution = s
				n.FieldClocks["resolution"] = clock
				applied = append(applied, "resolution")
			}
		case "quality":
			if s, ok := v.(string); ok && canApply("quality") {
				n.Quality = s
				n.FieldClocks["quality"] = clock
				applied = append(applied, "quality")
			}
		case "aspectRatio":
			if s, ok := v.(string); ok && canApply("aspectRatio") {
				n.AspectRatio = s
				n.FieldClocks["aspectRatio"] = clock
				applied = append(applied, "aspectRatio")
			}
		case "imageCount":
			if f, ok := v.(float64); ok && canApply("imageCount") {
				n.ImageCount = int(f)
				n.FieldClocks["imageCount"] = clock
				applied = append(applied, "imageCount")
			}
		case "durationSec":
			if f, ok := v.(float64); ok && canApply("durationSec") {
				n.DurationSec = int(f)
				n.FieldClocks["durationSec"] = clock
				applied = append(applied, "durationSec")
			}
		case "generateAudio":
			if b, ok := v.(bool); ok && canApply("generateAudio") {
				n.GenerateAudio = b
				n.FieldClocks["generateAudio"] = clock
				applied = append(applied, "generateAudio")
			}
		case "mediaUrl":
			if s, ok := v.(string); ok && canApply("mediaUrl") {
				n.MediaURL = s
				if s != "" && n.Status == "idle" {
					n.Status = "ready"
				}
				n.FieldClocks["mediaUrl"] = clock
				applied = append(applied, "mediaUrl")
			}
		case "x":
			if f, ok := v.(float64); ok && canApply("x") {
				n.X = f
				n.FieldClocks["x"] = clock
				applied = append(applied, "x")
			}
		case "y":
			if f, ok := v.(float64); ok && canApply("y") {
				n.Y = f
				n.FieldClocks["y"] = clock
				applied = append(applied, "y")
			}
		case "storyboard":
			if canApply("storyboard") {
				raw, _ := json.Marshal(v)
				var sb StoryboardSpec
				if json.Unmarshal(raw, &sb) == nil {
					n.Storyboard = &sb
					n.FieldClocks["storyboard"] = clock
					applied = append(applied, "storyboard")
				}
			}
		}
	}
	sort.Strings(applied)
	sort.Strings(skipped)
	return applied, skipped
}

// mergeIncomingNodeLocked performs conflict-free per-attribute merging so concurrent edits
// (e.g. Peer A moves X/Y while Peer B edits Prompt) never overwrite each other!
func mergeIncomingNodeLocked(room *Room, existing, incoming *CanvasNode, newLamport int64, actor string) *CanvasNode {
	if existing == nil {
		out := cloneSingleNode(incoming)
		// Never allow client node_upsert to spoof server-managed lock ownership!
		out.LockedBy = ""
		out.LockedByUserID = ""
		out.LockedByPeerID = ""
		if out.Status == "" {
			out.Status = "idle"
		}
		if out.FieldClocks == nil {
			out.FieldClocks = make(map[string]int64)
		}
		for _, f := range []string{"x", "y", "title", "prompt", "selectedModel", "kind"} {
			out.FieldClocks[f] = newLamport
		}
		out.Lamport = newLamport
		out.UpdatedBy = actor
		return out
	}

	out := cloneSingleNode(existing)
	if out.FieldClocks == nil {
		out.FieldClocks = make(map[string]int64)
	}

	var base *CanvasNode
	if incoming.Lamport > 0 && incoming.Lamport < existing.Lamport && room.nodeRevisions != nil {
		if revMap, ok := room.nodeRevisions[incoming.ID]; ok {
			if b, found := revMap[incoming.Lamport]; found {
				cp := b
				base = &cp
			}
		}
	}

	if base != nil {
		// 3-Way Field-Level Merge against base revision!
		if incoming.X != base.X || incoming.Y != base.Y {
			out.X = incoming.X
			out.Y = incoming.Y
			out.FieldClocks["x"] = newLamport
			out.FieldClocks["y"] = newLamport
		}
		if incoming.Title != base.Title {
			out.Title = incoming.Title
			out.FieldClocks["title"] = newLamport
		}
		if incoming.Prompt != base.Prompt {
			out.Prompt = incoming.Prompt
			out.FieldClocks["prompt"] = newLamport
		}
		if incoming.SelectedModel != base.SelectedModel && incoming.SelectedModel != "" {
			out.SelectedModel = incoming.SelectedModel
			out.FieldClocks["selectedModel"] = newLamport
		}
		if incoming.SelectedChannelID != base.SelectedChannelID {
			out.SelectedChannelID = incoming.SelectedChannelID
			out.FieldClocks["selectedChannelId"] = newLamport
		}
		if incoming.Kind != "" && incoming.Kind != base.Kind {
			out.Kind = incoming.Kind
			out.FieldClocks["kind"] = newLamport
		}
		if incoming.TextContent != base.TextContent && incoming.TextContent != "" {
			out.TextContent = incoming.TextContent
			out.FieldClocks["textContent"] = newLamport
		}
		if incoming.ProducedModel != "" && incoming.ProducedModel != base.ProducedModel {
			out.ProducedModel = incoming.ProducedModel
			out.FieldClocks["producedModel"] = newLamport
		}
		if incoming.Storyboard != nil && !storyboardEqual(incoming.Storyboard, base.Storyboard) {
			cpSb := *incoming.Storyboard
			out.Storyboard = &cpSb
			out.FieldClocks["storyboard"] = newLamport
		}
	} else if incoming.Lamport > 0 && incoming.Lamport < existing.Lamport {
		// Stale incoming snapshot whose exact historical base revision was pruned or lost across restarts:
		// Protect every field whose server-side FieldClock is newer than incoming.Lamport!
		staleAllowed := func(field string) bool {
			fc, ok := out.FieldClocks[field]
			return !ok || fc <= incoming.Lamport
		}
		if staleAllowed("x") && (incoming.X != 0 || out.X == 0) {
			out.X = incoming.X
			out.FieldClocks["x"] = newLamport
		}
		if staleAllowed("y") && (incoming.Y != 0 || out.Y == 0) {
			out.Y = incoming.Y
			out.FieldClocks["y"] = newLamport
		}
		if staleAllowed("title") && incoming.Title != "" {
			out.Title = incoming.Title
			out.FieldClocks["title"] = newLamport
		}
		if staleAllowed("prompt") && incoming.Prompt != "" {
			out.Prompt = incoming.Prompt
			out.FieldClocks["prompt"] = newLamport
		}
		if staleAllowed("selectedModel") && incoming.SelectedModel != "" {
			out.SelectedModel = incoming.SelectedModel
			out.FieldClocks["selectedModel"] = newLamport
		}
		if staleAllowed("selectedChannelId") && incoming.SelectedChannelID != "" {
			out.SelectedChannelID = incoming.SelectedChannelID
			out.FieldClocks["selectedChannelId"] = newLamport
		}
		if staleAllowed("kind") && incoming.Kind != "" {
			out.Kind = incoming.Kind
			out.FieldClocks["kind"] = newLamport
		}
		if staleAllowed("textContent") && incoming.TextContent != "" {
			out.TextContent = incoming.TextContent
			out.FieldClocks["textContent"] = newLamport
		}
		if staleAllowed("storyboard") && incoming.Storyboard != nil {
			cpSb := *incoming.Storyboard
			out.Storyboard = &cpSb
			out.FieldClocks["storyboard"] = newLamport
		}
	} else {
		// Up-to-date base: apply incoming fields while preserving server-settled media & task states if omitted
		out.X = incoming.X
		out.Y = incoming.Y
		out.Title = incoming.Title
		out.Prompt = incoming.Prompt
		if incoming.Kind != "" {
			out.Kind = incoming.Kind
		}
		if incoming.SelectedModel != "" {
			out.SelectedModel = incoming.SelectedModel
		}
		if incoming.SelectedChannelID != "" {
			out.SelectedChannelID = incoming.SelectedChannelID
		}
		if incoming.GenMode != "" {
			out.GenMode = incoming.GenMode
		}
		if incoming.Resolution != "" {
			out.Resolution = incoming.Resolution
		}
		if incoming.Quality != "" {
			out.Quality = incoming.Quality
		}
		if incoming.AspectRatio != "" {
			out.AspectRatio = incoming.AspectRatio
		}
		if incoming.ImageCount > 0 {
			out.ImageCount = incoming.ImageCount
		}
		if incoming.DurationSec > 0 {
			out.DurationSec = incoming.DurationSec
		}
		if incoming.GenerateAudio {
			out.GenerateAudio = true
		}
		if incoming.TextContent != "" {
			out.TextContent = incoming.TextContent
		}
		if incoming.ProducedModel != "" {
			out.ProducedModel = incoming.ProducedModel
		}
		if incoming.MediaURL != "" {
			out.MediaURL = incoming.MediaURL
		}
		if incoming.MediaMeta != nil {
			cpMeta := *incoming.MediaMeta
			out.MediaMeta = &cpMeta
		}
		if incoming.Storyboard != nil {
			cpSb := *incoming.Storyboard
			out.Storyboard = &cpSb
		}
		if incoming.Status != "" && out.Status != "generating" {
			out.Status = incoming.Status
		}
		for _, f := range []string{"x", "y", "title", "prompt", "selectedModel"} {
			out.FieldClocks[f] = newLamport
		}
	}

	out.Lamport = newLamport
	out.UpdatedBy = actor
	return out
}

func storyboardEqual(a, b *StoryboardSpec) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func recordNodeRevisionLocked(room *Room, n *CanvasNode) {
	if room == nil || n == nil || n.ID == "" {
		return
	}
	if room.nodeRevisions == nil {
		room.nodeRevisions = make(map[string]map[int64]CanvasNode)
	}
	revMap := room.nodeRevisions[n.ID]
	if revMap == nil {
		revMap = make(map[int64]CanvasNode)
		room.nodeRevisions[n.ID] = revMap
	}
	cp := cloneSingleNode(n)
	revMap[n.Lamport] = *cp
	// Prune older revisions beyond 64 entries per node
	if len(revMap) > 64 {
		minRev := n.Lamport
		for k := range revMap {
			if k < minRev {
				minRev = k
			}
		}
		delete(revMap, minRev)
	}
}

func (h *Hub) findRoom(roomID string) (*Room, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if roomID == "" {
		roomID = "room-main-studio"
	}
	if ValidateRoomID(roomID) != nil {
		return nil, false
	}
	r, ok := h.rooms[roomID]
	return r, ok
}

func (h *Hub) getOrCreateRoom(roomID string) (*Room, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if roomID == "" {
		roomID = "room-main-studio"
	}
	if err := ValidateRoomID(roomID); err != nil {
		return nil, err
	}
	if r, ok := h.rooms[roomID]; ok {
		return r, nil
	}
	now := time.Now()
	code := "HH-ED-" + strings.ToUpper(shortHex(3))
	r := &Room{
		clients:       make(map[string]*clientSession),
		nodeRevisions: make(map[string]map[int64]CanvasNode),
		state: RoomSnapshot{
			ID:               roomID,
			Name:             "协作画布 " + roomID,
			OwnerID:          "local-admin",
			InviteCode:       code,
			MediaInfoVisible: true,
			Lamport:          1,
			Nodes:            make(map[string]*CanvasNode),
			Edges:            make(map[string]*CanvasEdge),
			Comments:         make(map[string]*CanvasComment),
			Members: map[string]*RoomMember{
				"local-admin": {UserID: "local-admin", DisplayName: "本机创作者", Role: RoleOwner, JoinedAt: now},
			},
			Invites: map[string]*RoomInvite{
				code: {Code: code, RoomID: roomID, Role: RoleEditor, CreatedBy: "local-admin", ExpiresAt: now.Add(7 * 24 * time.Hour), CreatedAt: now},
			},
			YingceBound: h.yingceState,
			UpdatedAt:   now,
		},
	}
	h.rooms[roomID] = r
	return r, nil
}

func (h *Hub) DisconnectUser(userID string) int {
	if userID == "" {
		return 0
	}
	h.mu.Lock()
	rooms := make([]*Room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.Unlock()

	closed := 0
	for _, room := range rooms {
		var targets []*clientSession
		var unlockedNodes []*CanvasNode
		var snapCopy *RoomSnapshot
		room.mu.Lock()
		for pid, c := range room.clients {
			if c.peer.UserID == userID {
				targets = append(targets, c)
				delete(room.clients, pid)
				for _, n := range room.state.Nodes {
					if n.LockedByPeerID == pid || n.LockedByUserID == userID {
						n.LockedBy = ""
						n.LockedByUserID = ""
						n.LockedByPeerID = ""
						room.state.Lamport++
						n.Lamport = room.state.Lamport
						recordNodeRevisionLocked(room, n)
						unlockedNodes = append(unlockedNodes, cloneSingleNode(n))
					}
				}
			}
		}
		if len(unlockedNodes) > 0 {
			cp := cloneRoomState(&room.state)
			snapCopy = &cp
		}
		room.mu.Unlock()
		if snapCopy != nil {
			_ = h.saveRoomSnapshot(snapCopy)
			for _, un := range unlockedNodes {
				broadcastRoom(room, map[string]any{
					"type":    "node_updated",
					"node":    un,
					"lamport": snapCopy.Lamport,
				})
			}
		}
		for _, sess := range targets {
			sess.stop()
			sendJSON(sess.conn, map[string]any{"type": "auth_revoked", "message": "当前账号已被管理员撤销或令牌已失效"})
			_ = sess.conn.Close()
			closed++
		}
		if len(targets) > 0 {
			h.broadcastPresence(room)
		}
	}
	return closed
}

// CleanupStalePeers removes zombie/idle peers whose last awareness/ping exceeded maxIdle and releases their node locks.
func (h *Hub) CleanupStalePeers(maxIdle time.Duration) int {
	if maxIdle <= 0 {
		return 0
	}
	cutoff := time.Now().Add(-maxIdle)
	h.mu.Lock()
	rooms := make([]*Room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.Unlock()

	removed := 0
	for _, room := range rooms {
		var stale []*clientSession
		var unlocked []*CanvasNode
		var snapCopy *RoomSnapshot
		room.mu.Lock()
		for pid, c := range room.clients {
			if c.peer.UpdatedAt.Before(cutoff) {
				stale = append(stale, c)
				delete(room.clients, pid)
			}
		}
		if len(stale) > 0 {
			unlocked = reapOrphanLocksLocked(room)
			if len(unlocked) > 0 {
				cp := cloneRoomState(&room.state)
				snapCopy = &cp
			}
		}
		room.mu.Unlock()
		for _, s := range stale {
			s.stop()
			_ = s.conn.Close()
			removed++
		}
		if snapCopy != nil {
			_ = h.saveRoomSnapshot(snapCopy)
			for _, un := range unlocked {
				broadcastRoom(room, map[string]any{
					"type":    "node_updated",
					"node":    un,
					"lamport": snapCopy.Lamport,
				})
			}
		}
		if len(stale) > 0 {
			h.broadcastPresence(room)
		}
	}
	return removed
}

func (h *Hub) broadcastPresence(room *Room) {
	room.mu.Lock()
	peers := collectPeersLocked(room)
	room.mu.Unlock()
	broadcastRoom(room, map[string]any{
		"type":  "presence_sync",
		"peers": peers,
	})
}

func collectPeersLocked(room *Room) []PresencePeer {
	out := make([]PresencePeer, 0, len(room.clients))
	for _, c := range room.clients {
		out = append(out, c.peer)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeerID < out[j].PeerID })
	return out
}

func broadcastRoomWithSanitizedState(room *Room, basePayload map[string]any, fullSnap *RoomSnapshot) {
	if room == nil || fullSnap == nil {
		return
	}
	room.mu.Lock()
	sessions := make([]*clientSession, 0, len(room.clients))
	for _, c := range room.clients {
		sessions = append(sessions, c)
	}
	room.mu.Unlock()
	if len(sessions) == 0 {
		return
	}

	encodedByBucket := make(map[string][]byte, 3)
	encodeForRole := func(role RoomRole) ([]byte, error) {
		bucket := "restricted"
		switch role {
		case RoleOwner:
			bucket = "owner"
		case RoleEditor:
			bucket = "editor"
		}
		if cached, ok := encodedByBucket[bucket]; ok {
			return cached, nil
		}
		stateView := cloneRoomState(fullSnap)
		sanitizeRoomSnapshotForRole(&stateView, role, false)
		payload := make(map[string]any, len(basePayload)+1)
		for k, v := range basePayload {
			payload[k] = v
		}
		payload["state"] = stateView
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		encodedByBucket[bucket] = raw
		return raw, nil
	}

	for _, s := range sessions {
		raw, err := encodeForRole(s.peer.Role)
		if err != nil {
			continue
		}
		if s.sendCh != nil {
			s.enqueue(raw)
		} else {
			_ = s.conn.WriteText(raw)
		}
	}
}

func broadcastRoom(room *Room, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	room.mu.Lock()
	sessions := make([]*clientSession, 0, len(room.clients))
	for _, c := range room.clients {
		sessions = append(sessions, c)
	}
	room.mu.Unlock()
	for _, s := range sessions {
		if s.sendCh != nil {
			s.enqueue(raw)
		} else {
			_ = s.conn.WriteText(raw)
		}
	}
}

func sendSessionJSON(session *clientSession, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if session != nil && session.sendCh != nil {
		session.enqueue(raw)
		return
	}
	if session != nil && session.conn != nil {
		_ = session.conn.WriteText(raw)
	}
}

func sendJSON(conn *ws.Conn, payload any) {
	if raw, err := json.Marshal(payload); err == nil {
		_ = conn.WriteText(raw)
	}
}

func (h *Hub) saveRoomSnapshot(snap *RoomSnapshot) error {
	if snap == nil || ValidateRoomID(snap.ID) != nil {
		return ErrInvalidRoomID
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	file := filepath.Clean(filepath.Join(h.storageDir, snap.ID+".json"))
	if filepath.Clean(filepath.Dir(file)) != filepath.Clean(h.storageDir) {
		return ErrInvalidRoomID
	}
	tmp := file + "." + shortHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// saveRoomSnapshotIfExists flushes a dirty snapshot in-place only if the persisted room file still exists,
// avoiding creating new temp entries inside storageDir if the workspace is concurrently being torn down.
func (h *Hub) saveRoomSnapshotIfExists(snap *RoomSnapshot) error {
	if snap == nil || ValidateRoomID(snap.ID) != nil {
		return ErrInvalidRoomID
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	file := filepath.Clean(filepath.Join(h.storageDir, snap.ID+".json"))
	if filepath.Clean(filepath.Dir(file)) != filepath.Clean(h.storageDir) {
		return ErrInvalidRoomID
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	_, wErr := f.Write(raw)
	cErr := f.Close()
	if wErr != nil {
		return wErr
	}
	return cErr
}

func (h *Hub) loadRoomSnapshotsFile(roomID string) []*CanvasHistorySnapshot {
	if ValidateRoomID(roomID) != nil {
		return nil
	}
	file := filepath.Clean(filepath.Join(h.storageDir, roomID+".snapshots.json"))
	if filepath.Clean(filepath.Dir(file)) != filepath.Clean(h.storageDir) {
		return nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var list []*CanvasHistorySnapshot
	_ = json.Unmarshal(raw, &list)
	return list
}

func (h *Hub) saveRoomSnapshotsFile(roomID string, list []*CanvasHistorySnapshot) error {
	if ValidateRoomID(roomID) != nil {
		return ErrInvalidRoomID
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	file := filepath.Clean(filepath.Join(h.storageDir, roomID+".snapshots.json"))
	if filepath.Clean(filepath.Dir(file)) != filepath.Clean(h.storageDir) {
		return ErrInvalidRoomID
	}
	tmp := file + "." + shortHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func extractContentState(s *RoomSnapshot) *RoomContentState {
	raw, _ := json.Marshal(RoomContentState{
		MediaInfoVisible: s.MediaInfoVisible,
		Nodes:            s.Nodes,
		Edges:            s.Edges,
		Comments:         s.Comments,
	})
	var out RoomContentState
	_ = json.Unmarshal(raw, &out)
	if out.Nodes == nil {
		out.Nodes = make(map[string]*CanvasNode)
	}
	if out.Edges == nil {
		out.Edges = make(map[string]*CanvasEdge)
	}
	if out.Comments == nil {
		out.Comments = make(map[string]*CanvasComment)
	}
	return &out
}

func cloneContentState(c *RoomContentState) *RoomContentState {
	raw, _ := json.Marshal(c)
	var out RoomContentState
	_ = json.Unmarshal(raw, &out)
	if out.Nodes == nil {
		out.Nodes = make(map[string]*CanvasNode)
	}
	if out.Edges == nil {
		out.Edges = make(map[string]*CanvasEdge)
	}
	if out.Comments == nil {
		out.Comments = make(map[string]*CanvasComment)
	}
	return &out
}

func cloneSnapshotsSlice(in []*CanvasHistorySnapshot) []*CanvasHistorySnapshot {
	raw, _ := json.Marshal(in)
	var out []*CanvasHistorySnapshot
	_ = json.Unmarshal(raw, &out)
	return out
}

func cloneSingleNode(n *CanvasNode) *CanvasNode {
	if n == nil {
		return nil
	}
	cp := *n
	if n.MediaMeta != nil {
		m := *n.MediaMeta
		cp.MediaMeta = &m
	}
	if n.Storyboard != nil {
		sb := *n.Storyboard
		cp.Storyboard = &sb
	}
	if n.FieldClocks != nil {
		cp.FieldClocks = make(map[string]int64, len(n.FieldClocks))
		for k, v := range n.FieldClocks {
			cp.FieldClocks[k] = v
		}
	}
	return &cp
}

func cloneRoomState(s *RoomSnapshot) RoomSnapshot {
	if s == nil {
		var out RoomSnapshot
		normalizeRoomMaps(&out)
		return out
	}
	out := *s
	out.Nodes = make(map[string]*CanvasNode, len(s.Nodes))
	for k, n := range s.Nodes {
		if n != nil {
			out.Nodes[k] = cloneSingleNode(n)
		}
	}
	out.Edges = make(map[string]*CanvasEdge, len(s.Edges))
	for k, e := range s.Edges {
		if e != nil {
			cp := *e
			out.Edges[k] = &cp
		}
	}
	out.Comments = make(map[string]*CanvasComment, len(s.Comments))
	for k, c := range s.Comments {
		if c != nil {
			cp := *c
			out.Comments[k] = &cp
		}
	}
	out.Members = make(map[string]*RoomMember, len(s.Members))
	for k, m := range s.Members {
		if m != nil {
			cp := *m
			out.Members[k] = &cp
		}
	}
	if s.Invites != nil {
		out.Invites = make(map[string]*RoomInvite, len(s.Invites))
		for k, inv := range s.Invites {
			if inv != nil {
				cp := *inv
				out.Invites[k] = &cp
			}
		}
	} else {
		out.Invites = make(map[string]*RoomInvite)
	}
	normalizeRoomMaps(&out)
	return out
}

func defaultCollabStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func shortHex(bytesLen int) string {
	b := make([]byte, bytesLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
