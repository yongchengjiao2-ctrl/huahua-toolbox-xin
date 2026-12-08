package yingce

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrStudioNotFound  = errors.New("目标项目或创作资源不存在")
	ErrStudioForbidden = errors.New("无权访问或修改该短剧创作项目")
)

const MaxInjectedSkills = 4
const MaxSkillContextChars = 32000

// StudioCanvasSummary is a lightweight decoupled view of a collab.Hub canvas room.
type StudioCanvasSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	OwnerID   string    `json:"ownerId"`
	NodeCount int       `json:"nodeCount"`
	EdgeCount int       `json:"edgeCount"`
	MaxX      float64   `json:"maxX"`
	MaxY      float64   `json:"maxY"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type StudioCanvasNodeSpec struct {
	ID            string  `json:"id,omitempty"`
	Kind          string  `json:"kind"` // script | character | scene | storyboard | image | video | audio
	Title         string  `json:"title"`
	Prompt        string  `json:"prompt"`
	SelectedModel string  `json:"selectedModel,omitempty"`
	ProducedModel string  `json:"producedModel,omitempty"`
	GenMode       string  `json:"genMode,omitempty"`
	AspectRatio   string  `json:"aspectRatio,omitempty"`
	DurationSec   int     `json:"durationSec,omitempty"`
	ShotSize      string  `json:"shotSize,omitempty"`
	CameraMotion  string  `json:"cameraMotion,omitempty"`
	MediaURL      string  `json:"mediaUrl,omitempty"`
	TextContent   string  `json:"textContent,omitempty"`
	Status        string  `json:"status,omitempty"`
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
}

type StudioCanvasEdgeSpec struct {
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Label  string `json:"label,omitempty"`
}

// StudioCanvasBridge decouples DramaStudioStore from internal/collab (preventing circular imports).
type StudioCanvasBridge interface {
	ListCanvasRooms(userID string, isAdmin bool) []StudioCanvasSummary
	CreateCanvasRoom(name, userID, displayName string) (StudioCanvasSummary, error)
	RenameCanvasRoom(roomID, newName, userID string, isAdmin bool) error
	DeleteCanvasRoom(roomID, userID string, isAdmin bool) (string, error)
	ExportCanvasBundle(roomID, userID string, isAdmin bool) ([]byte, error)
	ImportCanvasBundle(roomID, userID, actor string, isAdmin bool, rawJSON []byte) error
	ImportNodesToCanvas(roomID, userID, actor string, isAdmin bool, nodes []StudioCanvasNodeSpec, edges []StudioCanvasEdgeSpec) ([]string, error)
}

type StudioSkillSummary struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Purpose        string `json:"purpose"`
	PromptTemplate string `json:"promptTemplate"`
	UsageGuide     string `json:"usageGuide"`
}

type StudioSkillBridge func(skillIDs []string) []StudioSkillSummary

type DramaProject struct {
	ID                string    `json:"id"`
	OwnerID           string    `json:"ownerId"`
	Name              string    `json:"name"`
	Description       string    `json:"description"`
	AspectRatio       string    `json:"aspectRatio"` // 9:16 | 16:9 | 1:1
	StylePresetID     string    `json:"stylePresetId"`
	CustomStylePrompt string    `json:"customStylePrompt,omitempty"`
	CoverURL          string    `json:"coverUrl,omitempty"`
	DefaultTextModel  string    `json:"defaultTextModel"`
	DefaultImageModel string    `json:"defaultImageModel"`
	DefaultVideoModel string    `json:"defaultVideoModel"`
	Status            string    `json:"status"` // active | archived
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type DramaProjectStats struct {
	ChapterCount         int `json:"chapterCount"`
	ScreenplayReadyCount int `json:"screenplayReadyCount"`
	ConfirmedAssetCount  int `json:"confirmedAssetCount"`
	PendingCandidateCnt  int `json:"pendingCandidateCount"`
	MaterialCount        int `json:"materialCount"`
	ShotCount            int `json:"shotCount"`
	StoryboardImageCount int `json:"storyboardImageCount"`
	VideoReadyShotCount  int `json:"videoReadyShotCount"`
	LinkedCanvasCount    int `json:"linkedCanvasCount"`
}

type DramaProjectView struct {
	DramaProject
	StyleProfile string            `json:"styleProfile"`
	Stats        DramaProjectStats `json:"stats"`
}

type DramaChapter struct {
	ID                     string     `json:"id"`
	ProjectID              string     `json:"projectId"`
	Position               int        `json:"position"`
	Title                  string     `json:"title"`
	Summary                string     `json:"summary,omitempty"`
	SourceText             string     `json:"sourceText"`
	ScreenplayText         string     `json:"screenplayText"`
	RhythmPlan             string     `json:"rhythmPlan,omitempty"`
	PreviousSourceText     string     `json:"previousSourceText,omitempty"`
	PreviousScreenplayText string     `json:"previousScreenplayText,omitempty"`
	ShotTableRows          [][]string `json:"shotTableRows,omitempty"`
	ShotTableWidths        []int      `json:"shotTableWidths,omitempty"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
}

type MaterialRevision struct {
	Revision  int       `json:"revision"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ConfirmedMaterial struct {
	ID                   string             `json:"id"`
	ProjectID            string             `json:"projectId"`
	Type                 string             `json:"type"` // character | setting | outline | episode | rule
	Title                string             `json:"title"`
	Content              string             `json:"content"`
	Enabled              bool               `json:"enabled"`
	Revision             int                `json:"revision"`
	Revisions            []MaterialRevision `json:"revisions,omitempty"`
	SourceConversationID string             `json:"sourceConversationId,omitempty"`
	SourceMessageID      string             `json:"sourceMessageId,omitempty"`
	UpdatedAt            time.Time          `json:"updatedAt"`
}

type AssetCandidate struct {
	ID                string    `json:"id"`
	ProjectID         string    `json:"projectId"`
	ChapterID         string    `json:"chapterId"`
	Category          string    `json:"category"`   // character | scene | prop
	TemplateID        string    `json:"templateId"` // original | four-panel | side-portrait
	Name              string    `json:"name"`
	Aliases           []string  `json:"aliases,omitempty"`
	Role              string    `json:"role,omitempty"`
	Appearance        string    `json:"appearance,omitempty"`
	Physique          string    `json:"physique,omitempty"`
	Clothing          string    `json:"clothing,omitempty"`
	Personality       string    `json:"personality,omitempty"`
	Props             string    `json:"props,omitempty"`
	Description       string    `json:"description,omitempty"`
	ConsistencyPrompt string    `json:"consistencyPrompt,omitempty"`
	MultiViewPrompt   string    `json:"multiViewPrompt,omitempty"`
	Prompt            string    `json:"prompt"`
	VoiceLanguage     string    `json:"voiceLanguage,omitempty"`
	VoiceAge          string    `json:"voiceAge,omitempty"`
	VoiceTimbre       string    `json:"voiceTimbre,omitempty"`
	SourceFacts       string    `json:"sourceFacts,omitempty"`
	Suggestions       string    `json:"suggestions,omitempty"`
	Quote             string    `json:"quote,omitempty"`
	Status            string    `json:"status"` // pending | confirmed | merged | rejected
	ConfirmedAssetID  string    `json:"confirmedAssetId,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
}

type AssetVersion struct {
	Version              int       `json:"version"`
	Label                string    `json:"label"`
	Prompt               string    `json:"prompt"`
	ConsistencyPrompt    string    `json:"consistencyPrompt,omitempty"`
	MediaURL             string    `json:"mediaUrl,omitempty"`
	ProducedModel        string    `json:"producedModel,omitempty"`
	TaskID               string    `json:"taskId,omitempty"`
	VoiceAssetID         string    `json:"voiceAssetId,omitempty"`
	VoiceName            string    `json:"voiceName,omitempty"`
	VoiceSampleURL       string    `json:"voiceSampleUrl,omitempty"`
	VoiceTimbre          string    `json:"voiceTimbre,omitempty"`
	VoicePerformanceNote string    `json:"voicePerformanceNote,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

type ProjectAsset struct {
	ID                   string         `json:"id"`
	ProjectID            string         `json:"projectId"`
	Folder               string         `json:"folder"`   // 角色 | 场景 | 道具 | 其他
	Category             string         `json:"category"` // character | scene | prop | other
	TemplateID           string         `json:"templateId,omitempty"`
	Name                 string         `json:"name"`
	Aliases              []string       `json:"aliases,omitempty"`
	Role                 string         `json:"role,omitempty"`
	Appearance           string         `json:"appearance,omitempty"`
	Physique             string         `json:"physique,omitempty"`
	Clothing             string         `json:"clothing,omitempty"`
	Personality          string         `json:"personality,omitempty"`
	Props                string         `json:"props,omitempty"`
	Description          string         `json:"description,omitempty"`
	ConsistencyPrompt    string         `json:"consistencyPrompt,omitempty"`
	Prompt               string         `json:"prompt"`
	CoverURL             string         `json:"coverUrl,omitempty"`
	VoiceAssetID         string         `json:"voiceAssetId,omitempty"`
	VoiceName            string         `json:"voiceName,omitempty"`
	VoiceSampleURL       string         `json:"voiceSampleUrl,omitempty"`
	VoiceLanguage        string         `json:"voiceLanguage,omitempty"`
	VoiceAge             string         `json:"voiceAge,omitempty"`
	VoiceTimbre          string         `json:"voiceTimbre,omitempty"`
	VoicePerformanceNote string         `json:"voicePerformanceNote,omitempty"`
	CurrentVersion       int            `json:"currentVersion"`
	Versions             []AssetVersion `json:"versions"`
	CreatedAt            time.Time      `json:"createdAt"`
	UpdatedAt            time.Time      `json:"updatedAt"`
}

type ShotBoundAsset struct {
	AssetID      string `json:"assetId"`
	AssetName    string `json:"assetName"`
	Category     string `json:"category"`
	AssetVersion int    `json:"assetVersion"`
	CoverURL     string `json:"coverUrl,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
}

type ShotRevision struct {
	Revision  int       `json:"revision"`
	Script    string    `json:"script"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type ShotArtifact struct {
	ID            string    `json:"id"`
	Stage         string    `json:"stage"` // storyboard | previz | video
	Version       int       `json:"version"`
	TaskID        string    `json:"taskId,omitempty"`
	Prompt        string    `json:"prompt"`
	SelectedModel string    `json:"selectedModel"`
	ProducedModel string    `json:"producedModel"`
	MediaURL      string    `json:"mediaUrl"`
	AspectRatio   string    `json:"aspectRatio,omitempty"`
	DurationSec   int       `json:"durationSec,omitempty"`
	SettledMicros int64     `json:"settledMicros,omitempty"`
	Waived        bool      `json:"waived,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

type DramaShot struct {
	ID                    string                    `json:"id"`
	ProjectID             string                    `json:"projectId"`
	ChapterID             string                    `json:"chapterId"`
	SeqNo                 int                       `json:"seqNo"`
	ShotNo                int                       `json:"shotNo"`
	Position              int                       `json:"position"`
	Title                 string                    `json:"title"`
	DurationSec           float64                   `json:"durationSec"`
	CumulativeSec         float64                   `json:"cumulativeSec"`
	AspectRatio           string                    `json:"aspectRatio"`
	CameraSize            string                    `json:"cameraSize"`
	CameraAngle           string                    `json:"cameraAngle"`
	CameraMovement        string                    `json:"cameraMovement"`
	Lighting              string                    `json:"lighting"`
	ActionNote            string                    `json:"actionNote"`
	Dialogue              string                    `json:"dialogue"`
	SoundEffect           string                    `json:"soundEffect"`
	TransitionNote        string                    `json:"transitionNote"`
	NineGridNote          string                    `json:"nineGridNote"`
	SpatialAscii          string                    `json:"spatialAscii"`
	Script                string                    `json:"script"`
	PureVideoPrompt       string                    `json:"pureVideoPrompt"`
	SelectedImageModel    string                    `json:"selectedImageModel"`
	SelectedVideoModel    string                    `json:"selectedVideoModel"`
	BoundAssets           []ShotBoundAsset          `json:"boundAssets"`
	AmbiguousAssetWarning string                    `json:"ambiguousAssetWarning,omitempty"`
	Revisions             []ShotRevision            `json:"revisions,omitempty"`
	Artifacts             map[string][]ShotArtifact `json:"artifacts"`         // storyboard | previz | video
	ActiveArtifactIDs     map[string]string         `json:"activeArtifactIds"` // stage -> artifactId
	DialogueAudioURL      string                    `json:"dialogueAudioUrl,omitempty"`
	CreatedAt             time.Time                 `json:"createdAt"`
	UpdatedAt             time.Time                 `json:"updatedAt"`
}

type CanvasLinkMeta struct {
	RoomID                 string     `json:"roomId"`
	OwnerID                string     `json:"ownerId"`
	NameCache              string     `json:"nameCache"`
	ProjectID              string     `json:"projectId,omitempty"` // "" = 自由画布; non-empty = 项目关联画布
	IsPrimaryProjectCanvas bool       `json:"isPrimaryProjectCanvas,omitempty"`
	ChapterIDs             []string   `json:"chapterIds,omitempty"` // canvasUnitLinks
	Tags                   []string   `json:"tags,omitempty"`
	Starred                bool       `json:"starred,omitempty"`
	Trashed                bool       `json:"trashed,omitempty"`
	TrashedAt              *time.Time `json:"trashedAt,omitempty"`
	DeletedPermanently     bool       `json:"deletedPermanently,omitempty"`
	UpdatedAt              time.Time  `json:"updatedAt"`
}

type StudioCanvasView struct {
	RoomID                 string    `json:"roomId"`
	Name                   string    `json:"name"`
	OwnerID                string    `json:"ownerId"`
	NodeCount              int       `json:"nodeCount"`
	EdgeCount              int       `json:"edgeCount"`
	ProjectID              string    `json:"projectId,omitempty"`
	ProjectName            string    `json:"projectName,omitempty"`
	IsPrimaryProjectCanvas bool      `json:"isPrimaryProjectCanvas,omitempty"`
	ChapterIDs             []string  `json:"chapterIds,omitempty"`
	ChapterTitles          []string  `json:"chapterTitles,omitempty"`
	Starred                bool      `json:"starred,omitempty"`
	Trashed                bool      `json:"trashed,omitempty"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

type CreationMessage struct {
	ID            string    `json:"id"`
	Role          string    `json:"role"`     // user | assistant
	Modality      string    `json:"modality"` // text | image | video | audio
	Content       string    `json:"content"`
	MediaURL      string    `json:"mediaUrl,omitempty"`
	SelectedModel string    `json:"selectedModel,omitempty"`
	ProducedModel string    `json:"producedModel,omitempty"`
	TaskID        string    `json:"taskId,omitempty"`
	SkillNames    []string  `json:"skillNames,omitempty"`
	SettledMicros int64     `json:"settledMicros,omitempty"`
	Waived        bool      `json:"waived,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

type CreationConversation struct {
	ID        string            `json:"id"`
	OwnerID   string            `json:"ownerId"`
	ProjectID string            `json:"projectId,omitempty"` // "" = 全局创作; non-empty = 项目剧情章节 Agent 助手
	ChapterID string            `json:"chapterId,omitempty"`
	Title     string            `json:"title"`
	SkillIDs  []string          `json:"skillIds,omitempty"`
	Messages  []CreationMessage `json:"messages"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

type dramaStudioDiskState struct {
	Seeded        bool                    `json:"seeded"`
	Projects      []*DramaProject         `json:"projects"`
	Chapters      []*DramaChapter         `json:"chapters"`
	Materials     []*ConfirmedMaterial    `json:"materials"`
	Candidates    []*AssetCandidate       `json:"candidates"`
	Assets        []*ProjectAsset         `json:"assets"`
	Shots         []*DramaShot            `json:"shots"`
	CanvasLinks   []*CanvasLinkMeta       `json:"canvasLinks"`
	Conversations []*CreationConversation `json:"conversations"`
	ActiveSkills  map[string][]string     `json:"activeSkills,omitempty"` // userId -> added skillIds
}

type DramaStudioStore struct {
	mu           sync.Mutex
	filePath     string
	tasks        *TaskManager
	canvasBridge StudioCanvasBridge
	skillBridge  StudioSkillBridge
	state        dramaStudioDiskState
}

func NewDramaStudioStore(dataDir string, tasks *TaskManager, canvasBridge StudioCanvasBridge, skillBridge StudioSkillBridge) (*DramaStudioStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	ds := &DramaStudioStore{
		filePath:     filepath.Join(dataDir, "yingce_drama_studio_v6.json"),
		tasks:        tasks,
		canvasBridge: canvasBridge,
		skillBridge:  skillBridge,
		state: dramaStudioDiskState{
			ActiveSkills: make(map[string][]string),
		},
	}
	ds.loadOrSeed()
	return ds, nil
}

func (ds *DramaStudioStore) loadOrSeed() {
	raw, err := os.ReadFile(ds.filePath)
	if err == nil && len(raw) > 0 {
		var loaded dramaStudioDiskState
		if json.Unmarshal(raw, &loaded) == nil && loaded.Seeded {
			if loaded.ActiveSkills == nil {
				loaded.ActiveSkills = make(map[string][]string)
			}
			for _, sh := range loaded.Shots {
				if sh != nil {
					if sh.Artifacts == nil {
						sh.Artifacts = make(map[string][]ShotArtifact)
					}
					if sh.ActiveArtifactIDs == nil {
						sh.ActiveArtifactIDs = make(map[string]string)
					}
				}
			}
			ds.state = loaded
			return
		}
	}
	ds.seedDemoShortDramaProjectLocked()
	_ = ds.saveLocked()
}

func (ds *DramaStudioStore) saveLocked() error {
	raw, err := json.MarshalIndent(ds.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := ds.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, ds.filePath)
}

func (ds *DramaStudioStore) seedDemoShortDramaProjectLocked() {
	now := time.Now()
	projID := "proj_fengxue_01"
	ch1ID := "chap_fx_01"
	ch2ID := "chap_fx_02"
	styleProfile := ResolveStyleProfile("style-xianxia-3d", "")

	proj := &DramaProject{
		ID:                projID,
		OwnerID:           "local-admin",
		Name:              "《风雪剑歌·寒鸦破庙》第一季",
		Description:       "玄衣女剑客沈青璃护送霜华古剑夜宿风雪古庙，与少林弃徒无尘大师及玄冥阁杀手展开生死对峙。",
		AspectRatio:       "9:16",
		StylePresetID:     "style-xianxia-3d",
		DefaultTextModel:  "deepseek-chat",
		DefaultImageModel: "jimeng-image-3.0",
		DefaultVideoModel: "doubao-seedance-2.0",
		Status:            "active",
		CreatedAt:         now.Add(-2 * time.Hour),
		UpdatedAt:         now,
	}

	ch1 := &DramaChapter{
		ID:        ch1ID,
		ProjectID: projID,
		Position:  1,
		Title:     "第1集：风雪破庙·剑鸣惊夜",
		Summary:   "暴风雪夜古庙内残烛摇曳，沈青璃察觉门外杀机，无尘大师低眉拨珠提醒围攻将至。",
		SourceText: `暴风雪席卷荒山，残破的寒鸦古庙内只有一盏残烛在风中摇曳。
玄衣银甲的女剑客沈青璃独立于斑驳神像前，右手微按腰间霜华古剑剑柄。
火堆旁，灰袍僧人无尘大师捻动佛珠，低声道：“施主，门外十步之内，已有七道杀气合围。”
沈青璃目光冷冽如霜，唇角微扬：“既然来了——何必藏头露尾！”
轰然一声巨响，古庙木门被狂暴剑气震得粉碎，门外风雪中黑衣护卫列阵逼近！`,
		ScreenplayText: `场次：01-01
场景：寒鸦古庙—破败大殿内
时间：夜 · 暴风雪
人物：沈青璃（玄衣女剑客）、无尘大师（灰袍苦行僧）、黑衣护卫（玄冥阁群像）
道具：霜华古剑、檀木佛珠

▲ 狂风卷着鹅毛大雪灌入破败窗棂，青石地面结满薄霜，残烛火苗剧烈晃动。
▲ 沈青璃玄衣银甲背对火堆独立，右手拇指顶开霜华古剑一寸寒芒。
无尘大师（沉稳沙哑，拨动佛珠）：施主，门外十步之内，已有七道杀气合围。
沈青璃（冷冽平静，侧首盯向木门）：既然来了——何必藏头露尾！
▲ 轰！厚重木门瞬间炸裂成木屑，漫天风雪倒灌，门外数名黑衣护卫执刃列阵逼近！【集末钩子】`,
		RhythmPlan: "0-3s 寒夜古庙压迫感空镜起幅 -> 3-8s 无尘大师佛珠预警铺垫悬念 -> 8-13s 沈青璃顶剑冷喝拉满张力 -> 13-15s 木门爆碎群敌压境钩子收尾。",
		ShotTableRows: [][]string{
			{"1", "00:00.0 - 00:04.0", "4.0", "", "全景", "寒鸦古庙内景", "风雪灌入残破窗棂，残烛摇曳，沈青璃独立大殿中央，无尘大师盘坐火堆旁", "无尘大师：施主，门外十步之内，已有七道杀气合围。", "风雪杀机 · 十步合围", "呼啸暴风雪声 + 柴火噼啪声"},
			{"2", "00:04.0 - 00:09.0", "5.0", "", "近景", "寒鸦古庙内景", "沈青璃拇指顶开霜华古剑剑锷一寸寒光，侧颜冷冽眼神锁定木门", "沈青璃：既然来了——何必藏头露尾！", "寒芒出鞘", "清脆剑鸣铮然一声"},
			{"3", "00:09.0 - 00:14.0", "5.0", "", "中全景", "古庙残破大门", "木门轰然炸裂飞溅，门外黑衣护卫阵列在风雪蓝光中逼近", "（无对白）", "破门合围！", "沉重木门爆裂低频冲击音"},
		},
		ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
		CreatedAt:       now.Add(-110 * time.Minute),
		UpdatedAt:       now,
	}

	ch2 := &DramaChapter{
		ID:        ch2ID,
		ProjectID: projID,
		Position:  2,
		Title:     "第2集：霜华出鞘·十步一杀",
		Summary:   "沈青璃拔剑迎战黑衣护卫阵列，无尘大师以佛珠震退暗箭，幕后阁主令牌浮现。",
		SourceText: `木屑纷飞未落，领头的黑衣护卫已挥刀劈至面门！
沈青璃足尖点地旋身避开，霜华古剑彻底出鞘，一道凛冽剑弧横扫大殿青石，逼退三名黑衣护卫。
暗处冷箭破空射向沈青璃后心，无尘大师袖袍一拂，檀木佛珠精准击碎箭矢：“暗箭伤人，非江湖正道。”
地上掉落一枚玄铁寒鸦令，沈青璃瞳孔微缩：“玄冥阁主竟然亲自下山了……”`,
		CreatedAt: now.Add(-90 * time.Minute),
		UpdatedAt: now,
	}

	materials := []*ConfirmedMaterial{
		{
			ID:        "mat_fx_outline",
			ProjectID: projID,
			Type:      "outline",
			Title:     "第一季故事总纲 · 霜华护剑录",
			Content:   "主线：沈青璃奉师命护送封印寒渊剑意的霜华古剑前往天山，途中在寒鸦古庙遭遇玄冥阁层层截杀，与神秘苦行僧无尘大师结伴破局。核心基调：快节奏冷冽武侠，每集15秒强冲突钩子。",
			Enabled:   true,
			Revision:  1,
			UpdatedAt: now,
		},
		{
			ID:        "mat_fx_char",
			ProjectID: projID,
			Type:      "character",
			Title:     "核心人物小传与音色锁定",
			Content:   "1. 沈青璃：22岁，玄衣银甲女剑客，清冷果决，音色为清冷御姐音。\n2. 无尘大师：45岁，灰袍苦行僧，沉稳内敛，音色为低沉沧桑男中音（注意姓名含“无”，严禁误删为“尘大师”）。",
			Enabled:   true,
			Revision:  1,
			UpdatedAt: now,
		},
		{
			ID:        "mat_fx_rule",
			ProjectID: projID,
			Type:      "rule",
			Title:     "分镜与台词创作铁律",
			Content:   "原文对白与旁白逐字保留不改写；每段 Seq 控制在 15 秒以内；打戏强调冷暖光源反差与兵器火花拟音。",
			Enabled:   true,
			Revision:  1,
			UpdatedAt: now,
		},
	}

	assetChar1 := &ProjectAsset{
		ID:                "passet_shenqingli",
		ProjectID:         projID,
		Folder:            "角色",
		Category:          "character",
		TemplateID:        "four-panel",
		Name:              "沈青璃",
		Aliases:           []string{"女剑客", "青璃"},
		Role:              "女主角 · 玄衣护剑女侠",
		Appearance:        "22岁东方古典冷艳骨相，剑眉星目，高束墨黑马尾配银质剑形发簪，肤质清透自然",
		Physique:          "身高172cm，修长挺拔习武者身形，核心稳定",
		Clothing:          "玄黑暗纹劲装外罩轻量化哑光银鳞护肩，束腰皮带悬佩古剑鞘，黑色绑腿长靴",
		Personality:       "冷静果断、出剑利落",
		Props:             "霜华古剑",
		ConsistencyPrompt: "玄衣银甲高马尾女剑客沈青璃，银质剑簪，清冷锋利眼神",
		Prompt:            FormatCharacterMultiViewPrompt("four-panel", styleProfile, "沈青璃", "女主角 · 玄衣护剑女侠", "22岁冷艳剑眉星目，高马尾银质剑簪", "172cm修长挺拔女剑客体态", "玄黑暗纹劲装与哑光银鳞护肩，束腰长靴", "霜华古剑"),
		VoiceLanguage:     "中文",
		VoiceAge:          "青年女性(20-25岁)",
		VoiceTimbre:       "清冷坚定御姐音，吐字干脆",
		CurrentVersion:    1,
		Versions: []AssetVersion{{
			Version:           1,
			Label:             "v1 · 初始臻像四联设定",
			Prompt:            FormatCharacterMultiViewPrompt("four-panel", styleProfile, "沈青璃", "女主角 · 玄衣护剑女侠", "22岁冷艳剑眉星目，高马尾银质剑簪", "172cm修长挺拔女剑客体态", "玄黑暗纹劲装与哑光银鳞护肩，束腰长靴", "霜华古剑"),
			ConsistencyPrompt: "玄衣银甲高马尾女剑客沈青璃，银质剑簪，清冷锋利眼神",
			VoiceTimbre:       "清冷坚定御姐音，吐字干脆",
			CreatedAt:         now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	assetChar2 := &ProjectAsset{
		ID:                "passet_wuchen",
		ProjectID:         projID,
		Folder:            "角色",
		Category:          "character",
		TemplateID:        "side-portrait",
		Name:              "无尘大师",
		Aliases:           []string{"无尘", "灰袍僧人"},
		Role:              "关键配角 · 隐世灰袍苦行僧",
		Appearance:        "45岁刚毅方脸，眉心浅戒疤，目光慈悲深邃，下颌微蓄短须",
		Physique:          "身高180cm，宽肩沉稳武僧体态",
		Clothing:          "粗麻灰褐僧袍，斜披暗赭袈裟，芒鞋绑腿",
		Personality:       "沉稳内敛、洞察秋毫",
		Props:             "檀木佛珠",
		ConsistencyPrompt: "45岁灰麻僧袍苦行武僧无尘大师，手持檀木佛珠，神态沉静",
		Prompt:            FormatCharacterMultiViewPrompt("side-portrait", styleProfile, "无尘大师", "隐世灰袍苦行僧", "45岁刚毅方脸短须，目光深邃", "180cm沉稳武僧体态", "粗麻灰褐僧袍配暗赭袈裟、芒鞋", "檀木佛珠"),
		VoiceLanguage:     "中文",
		VoiceAge:          "中年男性(40-50岁)",
		VoiceTimbre:       "低沉浑厚沧桑男中音",
		CurrentVersion:    1,
		Versions: []AssetVersion{{
			Version:           1,
			Label:             "v1 · 初始凝像双联设定",
			Prompt:            FormatCharacterMultiViewPrompt("side-portrait", styleProfile, "无尘大师", "隐世灰袍苦行僧", "45岁刚毅方脸短须，目光深邃", "180cm沉稳武僧体态", "粗麻灰褐僧袍配暗赭袈裟、芒鞋", "檀木佛珠"),
			ConsistencyPrompt: "45岁灰麻僧袍苦行武僧无尘大师，手持檀木佛珠，神态沉静",
			VoiceTimbre:       "低沉浑厚沧桑男中音",
			CreatedAt:         now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	assetScene1 := &ProjectAsset{
		ID:             "passet_temple",
		ProjectID:      projID,
		Folder:         "场景",
		Category:       "scene",
		Name:           "风雪残破寒鸦古庙",
		Description:    "荒山暴风雪夜古庙大殿内景，残烛暖火与窗外冷蓝风雪形成强烈冷暖对比，青石板结霜反光。",
		Prompt:         FormatSceneEmptyPrompt(styleProfile, "风雪残破寒鸦古庙", "古代荒山木石结构残破佛殿，斑驳立柱与雕花破损木门", "残缺神像基座、中央篝火余烬堆、古旧供案", "暴风雪夜冷蓝月光穿窗与地面残烛暖橙火光冷暖对撞"),
		CurrentVersion: 1,
		Versions: []AssetVersion{{
			Version:   1,
			Label:     "v1 · 纯净空镜设定",
			Prompt:    FormatSceneEmptyPrompt(styleProfile, "风雪残破寒鸦古庙", "古代荒山木石结构残破佛殿，斑驳立柱与雕花破损木门", "残缺神像基座、中央篝火余烬堆、古旧供案", "暴风雪夜冷蓝月光穿窗与地面残烛暖橙火光冷暖对撞"),
			CreatedAt: now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	assetProp1 := &ProjectAsset{
		ID:             "passet_sword",
		ProjectID:      projID,
		Folder:         "道具",
		Category:       "prop",
		Name:           "霜华古剑",
		Description:    "银白剑身镌刻冰裂暗纹的古典汉剑，吞口雕寒梅银饰，乌木镶银剑鞘。",
		Prompt:         FormatPropTurnaroundPrompt(styleProfile, "霜华古剑", "修长古典汉剑，剑身清冽泛寒霜冰纹，银质寒梅剑格吞口，乌木镶银剑鞘"),
		CurrentVersion: 1,
		Versions: []AssetVersion{{
			Version:   1,
			Label:     "v1 · 道具三视图设定",
			Prompt:    FormatPropTurnaroundPrompt(styleProfile, "霜华古剑", "修长古典汉剑，剑身清冽泛寒霜冰纹，银质寒梅剑格吞口，乌木镶银剑鞘"),
			CreatedAt: now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	candGroup := &AssetCandidate{
		ID:                "cand_black_guards",
		ProjectID:         projID,
		ChapterID:         ch1ID,
		Category:          "character",
		TemplateID:        "original",
		Name:              "黑衣护卫",
		Aliases:           []string{"玄冥阁杀手阵列"},
		Role:              "反派群像 · 玄冥阁黑衣刀客阵列（约6-8人规模，高矮身形略有个体差异）",
		Appearance:        "黑巾蒙面只露凶戾双目，深色护额",
		Physique:          "精悍劲装武者群像体态",
		Clothing:          "夜行玄黑劲装，暗铁护腕与黑色快靴，腰悬窄刃雁翎刀",
		ConsistencyPrompt: "玄冥阁黑衣蒙面护卫群像，夜行劲装持刀阵列",
		MultiViewPrompt:   FormatCharacterMultiViewPrompt("original", styleProfile, "黑衣护卫（群像代表）", "玄冥阁黑衣刀客群像（同一群体代表成员设定）", "黑巾蒙面露凶戾双目", "精悍习武者体态", "夜行玄黑劲装、暗铁护腕、快靴", "雁翎刀"),
		Prompt:            FormatCharacterMultiViewPrompt("original", styleProfile, "黑衣护卫（群像代表）", "玄冥阁黑衣刀客群像（同一群体代表成员设定）", "黑巾蒙面露凶戾双目", "精悍习武者体态", "夜行玄黑劲装、暗铁护腕、快靴", "雁翎刀"),
		VoiceLanguage:     "中文",
		VoiceAge:          "青年男性群像",
		VoiceTimbre:       "低沉冷酷齐喝声（声音建议）",
		SourceFacts:       "原文明确：门外风雪中黑衣护卫列阵逼近，执刃挥刀围攻。",
		Suggestions:       "造型建议：增加暗铁护腕与寒鸦纹腰牌以契合玄冥阁阵营辨识度。",
		Quote:             "门外风雪中黑衣护卫列阵逼近！",
		Status:            "pending",
		CreatedAt:         now,
	}

	shot1Script := buildContinuousCinemaShotScript(
		styleProfile,
		1, 1, 4.5, 4.5,
		[]ShotBoundAsset{
			{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
			{AssetID: assetChar2.ID, AssetName: assetChar2.Name, Category: "character", AssetVersion: 1},
			{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
		},
		"全景缓慢推近中景",
		"平视微仰电影构图",
		"暴风雪冷蓝月光自破窗斜射，地面火堆暖橙光勾勒人物轮廓",
		"@[asset:passet_wuchen] 盘坐火堆旁低眉拨动佛珠，@[asset:passet_shenqingli] 背对火光独立于大殿中央",
		"无尘大师：施主，门外十步之内，已有七道杀气合围。",
		"荒山呼啸风雪声、残烛火苗噼啪声、沉稳木珠拨动声",
	)
	shot2Script := buildContinuousCinemaShotScript(
		styleProfile,
		1, 2, 5.0, 9.5,
		[]ShotBoundAsset{
			{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
			{AssetID: assetProp1.ID, AssetName: assetProp1.Name, Category: "prop", AssetVersion: 1},
			{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
		},
		"近景快速推至手部与侧颜特写",
		"180度轴线内右侧45度越肩切特写",
		"剑身出鞘一寸反射凛冽冷青寒芒，映亮沈青璃瞳孔",
		"@[asset:passet_shenqingli] 右手拇指骤然顶开 @[asset:passet_sword] 剑锷一寸，冷冽侧首直视大门",
		"沈青璃：既然来了——何必藏头露尾！",
		"清越金属剑鸣声铮然响起，风声骤紧",
	)
	shot3Script := buildContinuousCinemaShotScript(
		styleProfile,
		1, 3, 5.0, 14.5,
		[]ShotBoundAsset{
			{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
			{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
		},
		"中全景高速震动后拉镜头",
		"正面低机位冲击视角",
		"木门爆裂瞬间门外暴风雪强冷蓝背光灌入大殿",
		"古庙木门轰然炸成漫天木屑，门外黑衣护卫阵列执刀踏雪逼近，@[asset:passet_shenqingli] 衣袂翻飞执剑迎立",
		"",
		"厚重木门炸裂低频重击声 + 暴风雪呼啸倒灌声",
	)

	shots := []*DramaShot{
		{
			ID:                 "shot_fx_01",
			ProjectID:          projID,
			ChapterID:          ch1ID,
			SeqNo:              1,
			ShotNo:             1,
			Position:           1,
			Title:              "Seq1-镜头1 · 佛珠预警十步杀机",
			DurationSec:        4.5,
			CumulativeSec:      4.5,
			AspectRatio:        "9:16",
			CameraSize:         "全景",
			CameraAngle:        "平视微仰",
			CameraMovement:     "推镜头",
			Lighting:           "窗外冷蓝风雪光 + 篝火暖橙轮廓光",
			ActionNote:         "无尘大师拨珠低语，沈青璃独立殿中按剑戒备",
			Dialogue:           "无尘大师：施主，门外十步之内，已有七道杀气合围。",
			SoundEffect:        "呼啸风雪声 + 篝火噼啪 + 佛珠拨动声",
			TransitionNote:     "承接开篇寒夜氛围，视线引向沈青璃手部剑柄",
			NineGridNote:       "左上：破败窗棂风雪｜中：沈青璃背影独立｜左下：无尘大师与篝火｜正前远景：紧闭古庙木门",
			SpatialAscii:       buildSpatialTopDownDiagram("风雪残破寒鸦古庙", "沈青璃", "无尘大师", "古庙紧闭木门"),
			Script:             shot1Script,
			PureVideoPrompt:    DerivePureVideoPrompt(shot1Script),
			SelectedImageModel: "jimeng-image-3.0",
			SelectedVideoModel: "doubao-seedance-2.0",
			BoundAssets: []ShotBoundAsset{
				{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
				{AssetID: assetChar2.ID, AssetName: assetChar2.Name, Category: "character", AssetVersion: 1},
				{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
			},
			Artifacts:         make(map[string][]ShotArtifact),
			ActiveArtifactIDs: make(map[string]string),
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			ID:                 "shot_fx_02",
			ProjectID:          projID,
			ChapterID:          ch1ID,
			SeqNo:              1,
			ShotNo:             2,
			Position:           2,
			Title:              "Seq1-镜头2 · 霜华顶鞘冷喝",
			DurationSec:        5.0,
			CumulativeSec:      9.5,
			AspectRatio:        "9:16",
			CameraSize:         "特写",
			CameraAngle:        "右侧45度切近景特写",
			CameraMovement:     "推镜头",
			Lighting:           "剑锋冷青寒芒映亮面部眼神",
			ActionNote:         "沈青璃右手拇指顶开霜华古剑一寸寒光，侧首冷喝",
			Dialogue:           "沈青璃：既然来了——何必藏头露尾！",
			SoundEffect:        "清越金属剑鸣声",
			TransitionNote:     "保持右手按剑体态锁，下一镜承接木门爆碎冲击",
			NineGridNote:       "中心偏右：沈青璃冷冽侧颜｜前景左下：霜华古剑剑锷寒光｜背景虚化：摇曳残烛",
			SpatialAscii:       buildSpatialTopDownDiagram("风雪残破寒鸦古庙", "沈青璃", "霜华古剑", "古庙木门方向"),
			Script:             shot2Script,
			PureVideoPrompt:    DerivePureVideoPrompt(shot2Script),
			SelectedImageModel: "jimeng-image-3.0",
			SelectedVideoModel: "doubao-seedance-2.0",
			BoundAssets: []ShotBoundAsset{
				{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
				{AssetID: assetProp1.ID, AssetName: assetProp1.Name, Category: "prop", AssetVersion: 1},
				{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
			},
			Artifacts:         make(map[string][]ShotArtifact),
			ActiveArtifactIDs: make(map[string]string),
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			ID:                 "shot_fx_03",
			ProjectID:          projID,
			ChapterID:          ch1ID,
			SeqNo:              1,
			ShotNo:             3,
			Position:           3,
			Title:              "Seq1-镜头3 · 木门爆碎群敌压境",
			DurationSec:        5.0,
			CumulativeSec:      14.5,
			AspectRatio:        "9:16",
			CameraSize:         "中全景",
			CameraAngle:        "低机位冲击仰拍",
			CameraMovement:     "拉镜头",
			Lighting:           "门外强冷蓝风雪逆光灌入",
			ActionNote:         "木门炸裂木屑横飞，黑衣护卫列阵逼近，沈青璃执剑独立",
			Dialogue:           "",
			SoundEffect:        "厚重木门爆裂低频冲击声 + 暴风雪呼啸声",
			TransitionNote:     "集末悬念钩子收尾，衔接第2集拔剑横扫",
			NineGridNote:       "上中：爆裂飞散木门碎片｜远景正中：黑衣护卫刀阵｜前景偏右：沈青璃背影按剑",
			SpatialAscii:       buildSpatialTopDownDiagram("风雪残破寒鸦古庙", "沈青璃", "黑衣护卫阵列", "爆裂大门入口"),
			Script:             shot3Script,
			PureVideoPrompt:    DerivePureVideoPrompt(shot3Script),
			SelectedImageModel: "jimeng-image-3.0",
			SelectedVideoModel: "doubao-seedance-2.0",
			BoundAssets: []ShotBoundAsset{
				{AssetID: assetChar1.ID, AssetName: assetChar1.Name, Category: "character", AssetVersion: 1},
				{AssetID: assetScene1.ID, AssetName: assetScene1.Name, Category: "scene", AssetVersion: 1},
			},
			Artifacts:         make(map[string][]ShotArtifact),
			ActiveArtifactIDs: make(map[string]string),
			CreatedAt:         now,
			UpdatedAt:         now,
		},
	}

	// Bind default room-main-studio as the seeded project's primary linked canvas so users immediately see linked project canvas in action!
	links := []*CanvasLinkMeta{
		{
			RoomID:                 "room-main-studio",
			OwnerID:                "local-admin",
			NameCache:              "影策·第一集多人协同分镜主画布",
			ProjectID:              projID,
			IsPrimaryProjectCanvas: true,
			ChapterIDs:             []string{ch1ID},
			Starred:                true,
			UpdatedAt:              now,
		},
	}

	conv := &CreationConversation{
		ID:        "conv_welcome_01",
		OwnerID:   "local-admin",
		Title:     "古风武侠短剧开篇黄金3秒钩子策划",
		SkillIDs:  []string{},
		CreatedAt: now.Add(-1 * time.Hour),
		UpdatedAt: now.Add(-50 * time.Minute),
		Messages: []CreationMessage{
			{
				ID:        "cmsg_1",
				Role:      "user",
				Modality:  "text",
				Content:   "帮我构思一段9:16竖屏武侠短剧第一集开场的黄金3秒强冲突画面与台词钩子，主角是护剑女侠沈青璃。",
				CreatedAt: now.Add(-55 * time.Minute),
			},
			{
				ID:            "cmsg_2",
				Role:          "assistant",
				Modality:      "text",
				SelectedModel: "deepseek-chat",
				ProducedModel: "deepseek-chat",
				Content:       "【第1集黄金3秒开场方案】\n0-1.5秒（极近特写）：大雪拍打残破窗纸，一柄寒霜古剑被拇指骤然顶开一寸剑锋，寒光映亮沈青璃冷冽双眸。\n1.5-3.0秒（台词重钩）：灰袍老僧无尘低眉拨珠：“门外十步，七道杀气已合围。”沈青璃唇角冷扬：“既然来了——何必藏头露尾！”话音未落木门轰然炸碎！\n\n💡 点击下方「保存到章节」可一键写入短剧项目《风雪剑歌·寒鸦破庙》或拆分为新章节。",
				CreatedAt:     now.Add(-54 * time.Minute),
			},
		},
	}

	ds.state = dramaStudioDiskState{
		Seeded:        true,
		Projects:      []*DramaProject{proj},
		Chapters:      []*DramaChapter{ch1, ch2},
		Materials:     materials,
		Candidates:    []*AssetCandidate{candGroup},
		Assets:        []*ProjectAsset{assetChar1, assetChar2, assetScene1, assetProp1},
		Shots:         shots,
		CanvasLinks:   links,
		Conversations: []*CreationConversation{conv},
		ActiveSkills:  make(map[string][]string),
	}
}

func buildSpatialTopDownDiagram(sceneName, focalA, focalB, doorOrTarget string) string {
	a := truncateRunes(defaultStr(focalA, "主角色"), 8)
	b := truncateRunes(defaultStr(focalB, "对手/参照"), 8)
	t := truncateRunes(defaultStr(doorOrTarget, "视觉焦点"), 10)
	sc := truncateRunes(defaultStr(sceneName, "当前场景"), 14)
	return fmt.Sprintf(`┌──────────────── %s (俯视轴线图) ────────────────┐
│  [主冷光源 ↘]                  [%s]              │
│                                   ▲ 视线/冲击轴线         │
│       (%s)  ──────180°安全轴线──────  (%s)       │
│                    🎥 主机位(轴线同侧)                     │
└─────────────────────────────────────────────────────────┘`, sc, t, b, a)
}

func buildContinuousCinemaShotScript(
	styleProfile string,
	seqNo, shotNo int,
	durSec, cumSec float64,
	boundAssets []ShotBoundAsset,
	cameraSpec, angleSpec, lightSpec, actionSpec, dialogue, sfx string,
) string {
	var introParts []string
	var voiceLocks []string
	sceneRef := "当前剧情主场景"
	for _, ba := range boundAssets {
		refToken := fmt.Sprintf("@[asset:%s]", ba.AssetID)
		switch ba.Category {
		case "scene":
			sceneRef = fmt.Sprintf("（%s 是 %s）", refToken, ba.AssetName)
		case "prop":
			introParts = append(introParts, fmt.Sprintf("（%s 是道具 %s）", refToken, ba.AssetName))
		default:
			introParts = append(introParts, fmt.Sprintf("（%s 是角色 %s）", refToken, ba.AssetName))
			voiceLocks = append(voiceLocks, fmt.Sprintf("%s：锁定项目角色音色设定", ba.AssetName))
		}
	}
	if len(introParts) == 0 {
		introParts = append(introParts, "本镜出场主体按剧本原名呈现")
	}
	voiceLine := "本镜无人物发声（纯环境与动作拟音）"
	if strings.TrimSpace(dialogue) != "" {
		if len(voiceLocks) > 0 {
			voiceLine = strings.Join(voiceLocks, "；")
		} else {
			voiceLine = "按说话角色原定声线发声；若为旁白则作画外音处理，画面人物不对口型"
		}
	}

	focalA := "主体A"
	focalB := "主体B"
	sceneTitle := "场景空间"
	for _, ba := range boundAssets {
		if ba.Category == "scene" {
			sceneTitle = ba.AssetName
		} else if focalA == "主体A" {
			focalA = ba.AssetName
		} else if focalB == "主体B" {
			focalB = ba.AssetName
		}
	}
	ascii := buildSpatialTopDownDiagram(sceneTitle, focalA, focalB, "镜头主视觉焦点")

	pureDialogue := strings.TrimSpace(dialogue)
	dialogueDisplay := pureDialogue
	if dialogueDisplay == "" {
		dialogueDisplay = "（无台词）"
	}

	purePrompt := fmt.Sprintf(
		"%s；场景：%s；%s，%s；光影：%s；动作表演：%s",
		defaultStr(styleProfile, "电影级高一致性画风"),
		sceneRef,
		cameraSpec,
		angleSpec,
		lightSpec,
		actionSpec,
	)
	if pureDialogue != "" {
		purePrompt += "；同期台词：" + pureDialogue
	}
	if strings.TrimSpace(sfx) != "" {
		purePrompt += "；同期音效：" + strings.TrimSpace(sfx)
	}

	return fmt.Sprintf(`%s；本Seq%d场景为%s。

【角色固定音色锁】：%s。
【关键点前缀】：%s。
【场景九宫格】：主前景与中景聚焦核心人物动作轴线，背景保持场景结构稳定连续，严禁轴线跳切穿帮。

镜头%d（预估本镜：%.1f秒 ｜ 本Seq累加: 约%.1f秒）：

【全息周边环境、光源投影、坐标体态锁、180度轴线站位与机位俯视图】：
%s

【分镜详情】：
- 🎥 机位与构图：%s；%s。
- 💡 光影与环境：%s。
- 🎭 表演与防穿帮：%s。
- 💬 台词：%s
- 🔊 声效：%s。

【一键复制AI视频纯享提示词（纯净高权重安全版）】：
%s`,
		strings.Join(introParts, "；"),
		seqNo,
		sceneRef,
		voiceLine,
		defaultStr(styleProfile, "继承项目设定画风"),
		shotNo,
		durSec,
		cumSec,
		ascii,
		cameraSpec,
		angleSpec,
		lightSpec,
		actionSpec,
		dialogueDisplay,
		defaultStr(sfx, "自然环境底噪与动作同步拟音"),
		purePrompt,
	)
}

// =============================================================================
// Project CRUD, Novel Chapter Splitter & Project ZIP Bundle Export/Import
// =============================================================================

type CreateProjectInput struct {
	Mode              string `json:"mode"` // blank | one_liner | novel_text | video_teardown
	Name              string `json:"name"`
	Description       string `json:"description"`
	OneLiner          string `json:"oneLiner,omitempty"`
	NovelText         string `json:"novelText,omitempty"`
	TeardownText      string `json:"teardownText,omitempty"`
	EpisodeCount      int    `json:"episodeCount,omitempty"`
	AspectRatio       string `json:"aspectRatio"`
	StylePresetID     string `json:"stylePresetId"`
	CustomStylePrompt string `json:"customStylePrompt,omitempty"`
	DefaultTextModel  string `json:"defaultTextModel,omitempty"`
	DefaultImageModel string `json:"defaultImageModel,omitempty"`
	DefaultVideoModel string `json:"defaultVideoModel,omitempty"`
}

var novelChapterHeadingRe = regexp.MustCompile(`(?m)^\s*(第[零一二三四五六七八九十百千万0-9]+\s*[章节集回幕卷][^\n\r]{0,40}|(?:Chapter|CHAPTER|Episode|EP)\s*[0-9]+[^\n\r]{0,40})\s*$`)

func SplitNovelIntoChapters(rawText string) []struct {
	Title   string
	Content string
} {
	cleaned := strings.TrimSpace(strings.ReplaceAll(rawText, "\r\n", "\n"))
	if cleaned == "" {
		return nil
	}
	locs := novelChapterHeadingRe.FindAllStringIndex(cleaned, -1)
	if len(locs) == 0 {
		// Split by double newline chunks if very long, otherwise single chapter
		if len([]rune(cleaned)) <= 2400 {
			return []struct {
				Title   string
				Content string
			}{{Title: "第 1 章", Content: cleaned}}
		}
		paras := strings.Split(cleaned, "\n\n")
		var out []struct {
			Title   string
			Content string
		}
		var buf []string
		curLen := 0
		idx := 1
		for _, p := range paras {
			t := strings.TrimSpace(p)
			if t == "" {
				continue
			}
			buf = append(buf, t)
			curLen += len([]rune(t))
			if curLen >= 1200 {
				out = append(out, struct {
					Title   string
					Content string
				}{
					Title:   fmt.Sprintf("第 %d 章", idx),
					Content: strings.Join(buf, "\n\n"),
				})
				idx++
				buf = nil
				curLen = 0
			}
		}
		if len(buf) > 0 {
			out = append(out, struct {
				Title   string
				Content string
			}{
				Title:   fmt.Sprintf("第 %d 章", idx),
				Content: strings.Join(buf, "\n\n"),
			})
		}
		return out
	}

	var out []struct {
		Title   string
		Content string
	}
	if prefix := strings.TrimSpace(cleaned[:locs[0][0]]); prefix != "" {
		out = append(out, struct {
			Title   string
			Content string
		}{Title: "序章 / 前言", Content: prefix})
	}
	for i, loc := range locs {
		heading := strings.TrimSpace(cleaned[loc[0]:loc[1]])
		bodyStart := loc[1]
		bodyEnd := len(cleaned)
		if i+1 < len(locs) {
			bodyEnd = locs[i+1][0]
		}
		body := strings.TrimSpace(cleaned[bodyStart:bodyEnd])
		if body == "" {
			body = "（本章待补充正文）"
		}
		out = append(out, struct {
			Title   string
			Content string
		}{Title: heading, Content: body})
	}
	return out
}

func (ds *DramaStudioStore) canAccessProjectLocked(p *DramaProject, userID string, isAdmin bool) bool {
	if p == nil {
		return false
	}
	if isAdmin || p.OwnerID == userID || p.OwnerID == "local-admin" || userID == "local-admin" {
		return true
	}
	return false
}

func (ds *DramaStudioStore) computeProjectViewLocked(p *DramaProject) DramaProjectView {
	var stats DramaProjectStats
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == p.ID {
			stats.ChapterCount++
			if strings.TrimSpace(ch.ScreenplayText) != "" {
				stats.ScreenplayReadyCount++
			}
		}
	}
	for _, a := range ds.state.Assets {
		if a != nil && a.ProjectID == p.ID {
			stats.ConfirmedAssetCount++
		}
	}
	for _, c := range ds.state.Candidates {
		if c != nil && c.ProjectID == p.ID && c.Status == "pending" {
			stats.PendingCandidateCnt++
		}
	}
	for _, m := range ds.state.Materials {
		if m != nil && m.ProjectID == p.ID && m.Enabled {
			stats.MaterialCount++
		}
	}
	for _, sh := range ds.state.Shots {
		if sh != nil && sh.ProjectID == p.ID {
			stats.ShotCount++
			if len(sh.Artifacts["storyboard"]) > 0 {
				stats.StoryboardImageCount++
			}
			if len(sh.Artifacts["video"]) > 0 {
				stats.VideoReadyShotCount++
			}
		}
	}
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil && lk.ProjectID == p.ID && !lk.Trashed && !lk.DeletedPermanently {
			stats.LinkedCanvasCount++
		}
	}
	return DramaProjectView{
		DramaProject: *p,
		StyleProfile: ResolveStyleProfile(p.StylePresetID, p.CustomStylePrompt),
		Stats:        stats,
	}
}

func (ds *DramaStudioStore) ListProjects(userID string, isAdmin bool, statusFilter, search string) []DramaProjectView {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(search))
	st := strings.ToLower(strings.TrimSpace(statusFilter))
	var out []DramaProjectView
	for _, p := range ds.state.Projects {
		if !ds.canAccessProjectLocked(p, userID, isAdmin) {
			continue
		}
		if st != "" && st != "all" && !strings.EqualFold(p.Status, st) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) && !strings.Contains(strings.ToLower(p.Description), q) {
			continue
		}
		out = append(out, ds.computeProjectViewLocked(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (ds *DramaStudioStore) CreateProject(userID, displayName string, in CreateProjectInput) (*DramaProjectView, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "blank"
	}
	name := strings.TrimSpace(in.Name)
	oneLiner := strings.TrimSpace(in.OneLiner)
	if name == "" && oneLiner != "" {
		name = "《" + truncateRunes(oneLiner, 14) + "》"
	}
	if name == "" {
		name = "新建短剧项目"
	}
	ratio := strings.TrimSpace(in.AspectRatio)
	if ratio != "16:9" && ratio != "1:1" {
		ratio = "9:16"
	}
	styleID := defaultStr(strings.TrimSpace(in.StylePresetID), "style-xianxia-3d")
	now := time.Now()
	projID := "proj_" + randHex(5)

	desc := strings.TrimSpace(in.Description)
	if desc == "" && oneLiner != "" {
		desc = oneLiner
	}

	proj := &DramaProject{
		ID:                projID,
		OwnerID:           defaultStr(userID, "local-admin"),
		Name:              name,
		Description:       defaultStr(desc, "影策标准 AI 漫剧与短剧全流程制作项目"),
		AspectRatio:       ratio,
		StylePresetID:     styleID,
		CustomStylePrompt: strings.TrimSpace(in.CustomStylePrompt),
		DefaultTextModel:  defaultStr(in.DefaultTextModel, "deepseek-chat"),
		DefaultImageModel: defaultStr(in.DefaultImageModel, "jimeng-image-3.0"),
		DefaultVideoModel: defaultStr(in.DefaultVideoModel, "doubao-seedance-2.0"),
		Status:            "active",
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	var newChapters []*DramaChapter
	var newMaterials []*ConfirmedMaterial

	switch mode {
	case "novel_text":
		parts := SplitNovelIntoChapters(in.NovelText)
		if len(parts) == 0 {
			return nil, errors.New("请粘贴或导入非空小说/剧本正文")
		}
		for idx, pt := range parts {
			newChapters = append(newChapters, &DramaChapter{
				ID:              "chap_" + randHex(5),
				ProjectID:       projID,
				Position:        idx + 1,
				Title:           pt.Title,
				Summary:         truncateRunes(pt.Content, 72),
				SourceText:      pt.Content,
				ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
				CreatedAt:       now,
				UpdatedAt:       now,
			})
		}

	case "one_liner":
		seedIdea := defaultStr(oneLiner, desc)
		if seedIdea == "" {
			seedIdea = name
		}
		epCount := in.EpisodeCount
		if epCount <= 0 {
			epCount = 3
		}
		if epCount > 12 {
			epCount = 12
		}
		newMaterials = append(newMaterials,
			&ConfirmedMaterial{
				ID:        "mat_" + randHex(5),
				ProjectID: projID,
				Type:      "outline",
				Title:     "一句话故事扩写总纲",
				Content:   fmt.Sprintf("核心创意：%s\n剧集规格：%s 画幅 · 共规划 %d 集起步，每集包含开篇黄金3秒冲突、中段反转与集末强悬念钩子。", seedIdea, ratio, epCount),
				Enabled:   true,
				Revision:  1,
				UpdatedAt: now,
			},
			&ConfirmedMaterial{
				ID:        "mat_" + randHex(5),
				ProjectID: projID,
				Type:      "episode",
				Title:     fmt.Sprintf("第1~%d集分集大纲", epCount),
				Content:   buildOneLinerEpisodeOutline(seedIdea, epCount),
				Enabled:   true,
				Revision:  1,
				UpdatedAt: now,
			},
		)
		stageLabels := []string{"开篇突发危机·强钩入局", "身份反转·正面对峙", "底牌揭晓·高燃破局", "暗流涌动·新敌压境"}
		for i := 0; i < epCount; i++ {
			beat := stageLabels[i%len(stageLabels)]
			chTitle := fmt.Sprintf("第%d集：%s", i+1, beat)
			src := fmt.Sprintf("【本集核心围绕：%s】\n（第%d集阶段：%s）\n主角在极具压迫感的环境中直面突发冲突，对手步步紧逼：“你以为凭一己之力就能扭转全局？”\n主角目光沉静，亮出关键底牌反击：“真正的棋局，现在才刚开始！”\n集末突发惊人反转，悬念陡升。", seedIdea, i+1, beat)
			newChapters = append(newChapters, &DramaChapter{
				ID:              "chap_" + randHex(5),
				ProjectID:       projID,
				Position:        i + 1,
				Title:           chTitle,
				Summary:         fmt.Sprintf("围绕「%s」展开的%s", truncateRunes(seedIdea, 24), beat),
				SourceText:      src,
				ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
				CreatedAt:       now,
				UpdatedAt:       now,
			})
		}

	case "video_teardown":
		rawTd := strings.TrimSpace(in.TeardownText)
		lines := strings.Split(strings.ReplaceAll(rawTd, "\r\n", "\n"), "\n")
		var rows [][]string
		idx := 1
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			rows = append(rows, []string{
				fmt.Sprintf("%d", idx),
				fmt.Sprintf("00:%02d.0 - 00:%02d.0", (idx-1)*3, idx*3),
				"3.0",
				"",
				"中近景",
				"原片拆解场次",
				t,
				t,
				"",
				"原片同期声与节奏卡点",
			})
			idx++
		}
		if len(rows) == 0 {
			rows = [][]string{
				{"1", "00:00.0 - 00:03.0", "3.0", "", "特写", "黄金3秒开场", "强情绪视觉冲击起幅抓住注意力", "核心冲突首句台词", "开场爆点花字", "重低音卡点音效"},
				{"2", "00:03.0 - 00:08.0", "5.0", "", "中景", "主冲突空间", "双人正反打快速推进信息差与矛盾", "反派施压对白 / 主角反击对白", "冲突升级字幕", "紧张弦乐铺底"},
			}
		}
		var sb strings.Builder
		for _, r := range rows {
			sb.WriteString(fmt.Sprintf("【镜%s｜%s｜%s】%s\n", r[0], r[1], r[4], r[6]))
		}
		newChapters = append(newChapters, &DramaChapter{
			ID:              "chap_" + randHex(5),
			ProjectID:       projID,
			Position:        1,
			Title:           "第1集：爆款视频逐镜拉片拆解稿",
			Summary:         fmt.Sprintf("共拆解 %d 个镜头时间码与视听结构", len(rows)),
			SourceText:      sb.String(),
			ShotTableRows:   rows,
			ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
			CreatedAt:       now,
			UpdatedAt:       now,
		})

	default: // blank
		newChapters = append(newChapters, &DramaChapter{
			ID:              "chap_" + randHex(5),
			ProjectID:       projID,
			Position:        1,
			Title:           "第 1 集：开篇章节",
			SourceText:      "",
			ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
			CreatedAt:       now,
			UpdatedAt:       now,
		})
	}

	// Automatically create a primary linked canvas room for the new Short Drama Project!
	var primaryLink *CanvasLinkMeta
	if ds.canvasBridge != nil {
		if rm, err := ds.canvasBridge.CreateCanvasRoom(name+" · 主画布", proj.OwnerID, defaultStr(displayName, proj.OwnerID)); err == nil && rm.ID != "" {
			var chIDs []string
			if len(newChapters) > 0 {
				chIDs = []string{newChapters[0].ID}
			}
			primaryLink = &CanvasLinkMeta{
				RoomID:                 rm.ID,
				OwnerID:                proj.OwnerID,
				NameCache:              rm.Name,
				ProjectID:              projID,
				IsPrimaryProjectCanvas: true,
				ChapterIDs:             chIDs,
				UpdatedAt:              now,
			}
		}
	}

	ds.mu.Lock()
	ds.state.Projects = append(ds.state.Projects, proj)
	ds.state.Chapters = append(ds.state.Chapters, newChapters...)
	ds.state.Materials = append(ds.state.Materials, newMaterials...)
	if primaryLink != nil {
		ds.state.CanvasLinks = append(ds.state.CanvasLinks, primaryLink)
	}
	view := ds.computeProjectViewLocked(proj)
	_ = ds.saveLocked()
	ds.mu.Unlock()

	return &view, nil
}

func buildOneLinerEpisodeOutline(idea string, count int) string {
	var lines []string
	for i := 1; i <= count; i++ {
		switch i {
		case 1:
			lines = append(lines, fmt.Sprintf("第1集：围绕「%s」快速建立世界观与核心危机，前3秒强视觉钩子入场，集末抛出第一重威胁。", idea))
		case 2:
			lines = append(lines, "第2集：危机升级，主角利用智慧或隐藏实力初次反击，引出关键配角或核心道具线索。")
		default:
			lines = append(lines, fmt.Sprintf("第%d集：更深层幕后势力浮现，承接上集悬念推进高潮反转，集末留白新钩子。", i))
		}
	}
	return strings.Join(lines, "\n")
}

func (ds *DramaStudioStore) GetProjectDetail(projectID, userID string, isAdmin bool) (map[string]any, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}

	view := ds.computeProjectViewLocked(p)
	var chapters []*DramaChapter
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == p.ID {
			chapters = append(chapters, ch)
		}
	}
	sort.Slice(chapters, func(i, j int) bool { return chapters[i].Position < chapters[j].Position })

	var materials []*ConfirmedMaterial
	for _, m := range ds.state.Materials {
		if m != nil && m.ProjectID == p.ID {
			materials = append(materials, m)
		}
	}
	sort.Slice(materials, func(i, j int) bool { return materials[i].UpdatedAt.After(materials[j].UpdatedAt) })

	var candidates []*AssetCandidate
	for _, c := range ds.state.Candidates {
		if c != nil && c.ProjectID == p.ID && c.Status == "pending" {
			candidates = append(candidates, c)
		}
	}

	var assets []*ProjectAsset
	for _, a := range ds.state.Assets {
		if a != nil && a.ProjectID == p.ID {
			assets = append(assets, a)
		}
	}

	var shots []*DramaShot
	for _, sh := range ds.state.Shots {
		if sh != nil && sh.ProjectID == p.ID {
			shots = append(shots, sh)
		}
	}
	sort.Slice(shots, func(i, j int) bool {
		if shots[i].ChapterID != shots[j].ChapterID {
			return shots[i].ChapterID < shots[j].ChapterID
		}
		if shots[i].Position != shots[j].Position {
			return shots[i].Position < shots[j].Position
		}
		return shots[i].ShotNo < shots[j].ShotNo
	})

	return map[string]any{
		"project":    view,
		"chapters":   chapters,
		"materials":  materials,
		"candidates": candidates,
		"assets":     assets,
		"shots":      shots,
		"canvases":   ds.listCanvasesLocked(userID, isAdmin, p.ID, false),
	}, nil
}

type UpdateProjectInput struct {
	Name              *string `json:"name,omitempty"`
	Description       *string `json:"description,omitempty"`
	AspectRatio       *string `json:"aspectRatio,omitempty"`
	StylePresetID     *string `json:"stylePresetId,omitempty"`
	CustomStylePrompt *string `json:"customStylePrompt,omitempty"`
	CoverURL          *string `json:"coverUrl,omitempty"`
	DefaultTextModel  *string `json:"defaultTextModel,omitempty"`
	DefaultImageModel *string `json:"defaultImageModel,omitempty"`
	DefaultVideoModel *string `json:"defaultVideoModel,omitempty"`
	Status            *string `json:"status,omitempty"` // active | archived
}

func (ds *DramaStudioStore) UpdateProject(projectID, userID string, isAdmin bool, in UpdateProjectInput) (*DramaProjectView, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.AspectRatio != nil && (*in.AspectRatio == "9:16" || *in.AspectRatio == "16:9" || *in.AspectRatio == "1:1") {
		p.AspectRatio = *in.AspectRatio
	}
	if in.StylePresetID != nil && strings.TrimSpace(*in.StylePresetID) != "" {
		p.StylePresetID = strings.TrimSpace(*in.StylePresetID)
	}
	if in.CustomStylePrompt != nil {
		p.CustomStylePrompt = strings.TrimSpace(*in.CustomStylePrompt)
	}
	if in.CoverURL != nil {
		p.CoverURL = strings.TrimSpace(*in.CoverURL)
	}
	if in.DefaultTextModel != nil && strings.TrimSpace(*in.DefaultTextModel) != "" {
		p.DefaultTextModel = strings.TrimSpace(*in.DefaultTextModel)
	}
	if in.DefaultImageModel != nil && strings.TrimSpace(*in.DefaultImageModel) != "" {
		p.DefaultImageModel = strings.TrimSpace(*in.DefaultImageModel)
	}
	if in.DefaultVideoModel != nil && strings.TrimSpace(*in.DefaultVideoModel) != "" {
		p.DefaultVideoModel = strings.TrimSpace(*in.DefaultVideoModel)
	}
	if in.Status != nil && (*in.Status == "active" || *in.Status == "archived") {
		p.Status = *in.Status
	}
	p.UpdatedAt = time.Now()
	_ = ds.saveLocked()
	v := ds.computeProjectViewLocked(p)
	return &v, nil
}

func (ds *DramaStudioStore) DeleteProject(projectID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return ErrStudioForbidden
	}
	var keepProj []*DramaProject
	for _, x := range ds.state.Projects {
		if x != nil && x.ID != projectID {
			keepProj = append(keepProj, x)
		}
	}
	ds.state.Projects = keepProj

	var keepCh []*DramaChapter
	for _, x := range ds.state.Chapters {
		if x != nil && x.ProjectID != projectID {
			keepCh = append(keepCh, x)
		}
	}
	ds.state.Chapters = keepCh

	var keepMat []*ConfirmedMaterial
	for _, x := range ds.state.Materials {
		if x != nil && x.ProjectID != projectID {
			keepMat = append(keepMat, x)
		}
	}
	ds.state.Materials = keepMat

	var keepCand []*AssetCandidate
	for _, x := range ds.state.Candidates {
		if x != nil && x.ProjectID != projectID {
			keepCand = append(keepCand, x)
		}
	}
	ds.state.Candidates = keepCand

	var keepAssets []*ProjectAsset
	for _, x := range ds.state.Assets {
		if x != nil && x.ProjectID != projectID {
			keepAssets = append(keepAssets, x)
		}
	}
	ds.state.Assets = keepAssets

	var keepShots []*DramaShot
	for _, x := range ds.state.Shots {
		if x != nil && x.ProjectID != projectID {
			keepShots = append(keepShots, x)
		}
	}
	ds.state.Shots = keepShots

	// Detach linked canvases back to Free Canvases rather than destroying user canvas drawings!
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil && lk.ProjectID == projectID {
			lk.ProjectID = ""
			lk.IsPrimaryProjectCanvas = false
			lk.ChapterIDs = nil
		}
	}
	return ds.saveLocked()
}

// =============================================================================
// Yingce Project ZIP Bundle Export & Safe Remapped Import (.zip)
// =============================================================================

type projectBundleManifest struct {
	Format      string    `json:"format"` // "yingce-project-bundle"
	Version     int       `json:"version"`
	ProjectName string    `json:"projectName"`
	ExportedAt  time.Time `json:"exportedAt"`
}

type exportedLinkedCanvas struct {
	LinkMeta  CanvasLinkMeta  `json:"linkMeta"`
	RoomState json.RawMessage `json:"roomState,omitempty"`
}

func (ds *DramaStudioStore) ExportProjectZip(projectID, userID string, isAdmin bool) ([]byte, string, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, "", ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, "", ErrStudioForbidden
	}
	projCopy := *p
	projCopy.OwnerID = "" // Strip user account identifier from portable bundle

	var chapters []*DramaChapter
	for _, x := range ds.state.Chapters {
		if x != nil && x.ProjectID == projectID {
			chapters = append(chapters, x)
		}
	}
	var materials []*ConfirmedMaterial
	for _, x := range ds.state.Materials {
		if x != nil && x.ProjectID == projectID {
			materials = append(materials, x)
		}
	}
	var assets []*ProjectAsset
	for _, x := range ds.state.Assets {
		if x != nil && x.ProjectID == projectID {
			assets = append(assets, x)
		}
	}
	var candidates []*AssetCandidate
	for _, x := range ds.state.Candidates {
		if x != nil && x.ProjectID == projectID && x.Status == "pending" {
			candidates = append(candidates, x)
		}
	}
	var shots []*DramaShot
	for _, x := range ds.state.Shots {
		if x != nil && x.ProjectID == projectID {
			shots = append(shots, x)
		}
	}
	var links []CanvasLinkMeta
	for _, x := range ds.state.CanvasLinks {
		if x != nil && x.ProjectID == projectID && !x.Trashed && !x.DeletedPermanently {
			cp := *x
			cp.OwnerID = ""
			links = append(links, cp)
		}
	}
	ds.mu.Unlock()

	var exportedCanvases []exportedLinkedCanvas
	for _, lk := range links {
		item := exportedLinkedCanvas{LinkMeta: lk}
		if ds.canvasBridge != nil {
			if raw, err := ds.canvasBridge.ExportCanvasBundle(lk.RoomID, userID, isAdmin); err == nil && len(raw) > 0 {
				item.RoomState = raw
			}
		}
		exportedCanvases = append(exportedCanvases, item)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeZipJSON := func(filename string, v any) error {
		f, err := zw.Create(filename)
		if err != nil {
			return err
		}
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		_, err = f.Write(raw)
		return err
	}

	manifest := projectBundleManifest{
		Format:      "yingce-project-bundle",
		Version:     1,
		ProjectName: projCopy.Name,
		ExportedAt:  time.Now(),
	}
	if err := writeZipJSON("manifest.json", manifest); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("project.json", projCopy); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("chapters.json", chapters); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("materials.json", materials); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("assets.json", assets); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("candidates.json", candidates); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("shots.json", shots); err != nil {
		return nil, "", err
	}
	if err := writeZipJSON("canvases.json", exportedCanvases); err != nil {
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	safeName := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_").Replace(projCopy.Name)
	if safeName == "" {
		safeName = "huahua-drama-project"
	}
	return buf.Bytes(), safeName + ".yingce.zip", nil
}

func (ds *DramaStudioStore) ImportProjectZip(userID, displayName string, rawZip []byte) (*DramaProjectView, error) {
	if len(rawZip) == 0 {
		return nil, errors.New("上传的项目压缩包为空")
	}
	if len(rawZip) > 64<<20 {
		return nil, errors.New("项目压缩包超过 64MB 安全上限")
	}
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		return nil, errors.New("无效的 ZIP 归档文件")
	}

	files := make(map[string][]byte)
	var totalBytes int64
	for _, zf := range zr.File {
		cleanName := filepath.Clean(zf.Name)
		if strings.Contains(cleanName, "..") || strings.HasPrefix(cleanName, "/") || strings.HasPrefix(cleanName, "\\") {
			return nil, errors.New("压缩包包含非法路径，已拒绝导入")
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, 32<<20))
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		totalBytes += int64(len(data))
		if totalBytes > 96<<20 {
			return nil, errors.New("解压后内容超出安全大小上限")
		}
		files[filepath.Base(cleanName)] = data
	}

	var manifest projectBundleManifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil || manifest.Format != "yingce-project-bundle" {
		return nil, errors.New("不是有效的花花/影策短剧项目包（缺少 yingce-project-bundle manifest.json）")
	}

	var proj DramaProject
	if err := json.Unmarshal(files["project.json"], &proj); err != nil {
		return nil, errors.New("项目元数据 project.json 解析失败")
	}
	var chapters []*DramaChapter
	_ = json.Unmarshal(files["chapters.json"], &chapters)
	var materials []*ConfirmedMaterial
	_ = json.Unmarshal(files["materials.json"], &materials)
	var assets []*ProjectAsset
	_ = json.Unmarshal(files["assets.json"], &assets)
	var candidates []*AssetCandidate
	_ = json.Unmarshal(files["candidates.json"], &candidates)
	var shots []*DramaShot
	_ = json.Unmarshal(files["shots.json"], &shots)
	var exportedCanvases []exportedLinkedCanvas
	_ = json.Unmarshal(files["canvases.json"], &exportedCanvases)

	now := time.Now()
	newProjID := "proj_" + randHex(5)
	owner := defaultStr(userID, "local-admin")

	proj.ID = newProjID
	proj.OwnerID = owner
	if !strings.HasSuffix(proj.Name, "（导入）") {
		proj.Name = strings.TrimSpace(proj.Name) + "（导入）"
	}
	proj.Status = "active"
	proj.CreatedAt = now
	proj.UpdatedAt = now

	chapIDMap := make(map[string]string)
	for idx, ch := range chapters {
		if ch == nil {
			continue
		}
		newID := "chap_" + randHex(5)
		chapIDMap[ch.ID] = newID
		ch.ID = newID
		ch.ProjectID = newProjID
		if ch.Position <= 0 {
			ch.Position = idx + 1
		}
		ch.UpdatedAt = now
	}

	for _, m := range materials {
		if m == nil {
			continue
		}
		m.ID = "mat_" + randHex(5)
		m.ProjectID = newProjID
		m.UpdatedAt = now
	}

	assetIDMap := make(map[string]string)
	for _, a := range assets {
		if a == nil {
			continue
		}
		newID := "passet_" + randHex(5)
		assetIDMap[a.ID] = newID
		a.ID = newID
		a.ProjectID = newProjID
		a.UpdatedAt = now
	}

	for _, c := range candidates {
		if c == nil {
			continue
		}
		c.ID = "cand_" + randHex(5)
		c.ProjectID = newProjID
		if mappedCh, ok := chapIDMap[c.ChapterID]; ok {
			c.ChapterID = mappedCh
		}
	}

	// Remap @[asset:OLD_ID] tokens inside imported shots
	replaceAssetTokens := func(text string) string {
		res := text
		for oldID, newID := range assetIDMap {
			res = strings.ReplaceAll(res, "@[asset:"+oldID+"]", "@[asset:"+newID+"]")
		}
		return res
	}

	for _, sh := range shots {
		if sh == nil {
			continue
		}
		sh.ID = "shot_" + randHex(5)
		sh.ProjectID = newProjID
		if mappedCh, ok := chapIDMap[sh.ChapterID]; ok {
			sh.ChapterID = mappedCh
		} else if len(chapters) > 0 && chapters[0] != nil {
			sh.ChapterID = chapters[0].ID
		}
		sh.Script = replaceAssetTokens(sh.Script)
		sh.PureVideoPrompt = replaceAssetTokens(sh.PureVideoPrompt)
		for i := range sh.BoundAssets {
			if mappedA, ok := assetIDMap[sh.BoundAssets[i].AssetID]; ok {
				sh.BoundAssets[i].AssetID = mappedA
			}
		}
		if sh.Artifacts == nil {
			sh.Artifacts = make(map[string][]ShotArtifact)
		}
		if sh.ActiveArtifactIDs == nil {
			sh.ActiveArtifactIDs = make(map[string]string)
		}
		sh.UpdatedAt = now
	}

	var newLinks []*CanvasLinkMeta
	if ds.canvasBridge != nil {
		for _, ec := range exportedCanvases {
			canvasTitle := defaultStr(ec.LinkMeta.NameCache, proj.Name+" · 关联画布")
			rm, err := ds.canvasBridge.CreateCanvasRoom(canvasTitle, owner, defaultStr(displayName, owner))
			if err != nil || rm.ID == "" {
				continue
			}
			if len(ec.RoomState) > 0 {
				_ = ds.canvasBridge.ImportCanvasBundle(rm.ID, owner, defaultStr(displayName, owner), true, ec.RoomState)
			}
			var mappedChapIDs []string
			for _, oldCh := range ec.LinkMeta.ChapterIDs {
				if mCh, ok := chapIDMap[oldCh]; ok {
					mappedChapIDs = append(mappedChapIDs, mCh)
				}
			}
			newLinks = append(newLinks, &CanvasLinkMeta{
				RoomID:                 rm.ID,
				OwnerID:                owner,
				NameCache:              rm.Name,
				ProjectID:              newProjID,
				IsPrimaryProjectCanvas: ec.LinkMeta.IsPrimaryProjectCanvas,
				ChapterIDs:             mappedChapIDs,
				UpdatedAt:              now,
			})
		}
	}

	ds.mu.Lock()
	ds.state.Projects = append(ds.state.Projects, &proj)
	ds.state.Chapters = append(ds.state.Chapters, chapters...)
	ds.state.Materials = append(ds.state.Materials, materials...)
	ds.state.Assets = append(ds.state.Assets, assets...)
	ds.state.Candidates = append(ds.state.Candidates, candidates...)
	ds.state.Shots = append(ds.state.Shots, shots...)
	ds.state.CanvasLinks = append(ds.state.CanvasLinks, newLinks...)
	view := ds.computeProjectViewLocked(&proj)
	_ = ds.saveLocked()
	ds.mu.Unlock()

	return &view, nil
}

func (ds *DramaStudioStore) findProjectLocked(projectID string) *DramaProject {
	id := strings.TrimSpace(projectID)
	for _, p := range ds.state.Projects {
		if p != nil && p.ID == id {
			return p
		}
	}
	return nil
}

func (ds *DramaStudioStore) findChapterLocked(projectID, chapterID string) *DramaChapter {
	pid := strings.TrimSpace(projectID)
	cid := strings.TrimSpace(chapterID)
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ID == cid && (pid == "" || ch.ProjectID == pid) {
			return ch
		}
	}
	return nil
}

func (ds *DramaStudioStore) findAssetLocked(projectID, assetID string) *ProjectAsset {
	pid := strings.TrimSpace(projectID)
	aid := strings.TrimSpace(assetID)
	for _, a := range ds.state.Assets {
		if a != nil && a.ID == aid && (pid == "" || a.ProjectID == pid) {
			return a
		}
	}
	return nil
}

func (ds *DramaStudioStore) findShotLocked(projectID, shotID string) *DramaShot {
	pid := strings.TrimSpace(projectID)
	sid := strings.TrimSpace(shotID)
	for _, sh := range ds.state.Shots {
		if sh != nil && sh.ID == sid && (pid == "" || sh.ProjectID == pid) {
			return sh
		}
	}
	return nil
}
