package yingce

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

var (
	ErrTaskForbidden = errors.New("生成任务权限不足")
	ErrTaskNotFound  = errors.New("生成任务不存在")
)

type MediaArtifactMeta struct {
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	SizeBytes   int64   `json:"sizeBytes,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	MIMEType    string  `json:"mimeType,omitempty"`
	Format      string  `json:"format,omitempty"`
}

type TaskMediaOutput struct {
	Kind      string             `json:"kind"` // text | image | video | audio
	URL       string             `json:"url,omitempty"`
	Text      string             `json:"text,omitempty"`
	MediaMeta *MediaArtifactMeta `json:"mediaMeta,omitempty"`
}

type CanvasBroadcaster interface {
	OnNodeGenerationProgress(roomID, nodeID, taskID, actor string, progress int)
	OnNodeGenerationCompleted(roomID, nodeID, taskID, actor, producedModel, mediaURL, textContent string, meta *MediaArtifactMeta)
	OnNodeGenerationFailed(roomID, nodeID, taskID, actor, errMsg string)
}

type TaskSourceMeta struct {
	SourceType     string `json:"sourceType,omitempty"` // free_canvas | project_canvas | shot_workbench | character_sheet | creation_chat | chapter_ai | video_teardown
	ProjectID      string `json:"projectId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	ChapterID      string `json:"chapterId,omitempty"`
	ChapterTitle   string `json:"chapterTitle,omitempty"`
	ShotID         string `json:"shotId,omitempty"`
	ShotTitle      string `json:"shotTitle,omitempty"`
	Stage          string `json:"stage,omitempty"` // storyboard | previz | video
	CanvasID       string `json:"canvasId,omitempty"`
	CanvasName     string `json:"canvasName,omitempty"`
	CanvasDeleted  bool   `json:"canvasDeleted,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	NodeTitle      string `json:"nodeTitle,omitempty"`
	AssetID        string `json:"assetId,omitempty"`
	AssetName      string `json:"assetName,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
}

type SubmitTaskInput struct {
	UserID        string                    `json:"userId"`
	TeamID        string                    `json:"teamId,omitempty"`
	ActorName     string                    `json:"actorName"`
	RoomID        string                    `json:"roomId,omitempty"`
	NodeID        string                    `json:"nodeId,omitempty"`
	NodeKind      string                    `json:"kind"` // script | character | scene | storyboard | image | video | audio
	GenMode       string                    `json:"genMode,omitempty"`
	Title         string                    `json:"title,omitempty"`
	Prompt        string                    `json:"prompt"`
	Instructions  string                    `json:"instructions,omitempty"`
	SelectedModel string                    `json:"selectedModel"` // 选用模型 (strictly aligned with CONTEXT.md)
	ProviderID    string                    `json:"providerId,omitempty"`
	ChannelID     string                    `json:"channelId,omitempty"`
	AspectRatio   string                    `json:"aspectRatio,omitempty"`
	Resolution    string                    `json:"resolution,omitempty"`
	Quality       string                    `json:"quality,omitempty"`
	ImageCount    int                       `json:"imageCount,omitempty"`
	Duration      int                       `json:"duration,omitempty"`
	CameraMotion  string                    `json:"cameraMotion,omitempty"`
	GenerateAudio bool                      `json:"generateAudio,omitempty"`
	Watermark     bool                      `json:"watermark,omitempty"`
	Images        []MediaInput              `json:"images,omitempty"`
	Videos        []MediaInput              `json:"videos,omitempty"`
	Audios        []MediaInput              `json:"audios,omitempty"`
	ProviderOpts  map[string]map[string]any `json:"providerOptions,omitempty"`
	Extra         map[string]any            `json:"extra,omitempty"`
	SourceMeta    *TaskSourceMeta           `json:"sourceMeta,omitempty"`
	SimulateFail  bool                      `json:"simulateFail,omitempty"`
	Async         bool                      `json:"async,omitempty"`
}

// UnmarshalJSON provides resilient bidirectional compatibility for frontend/API field aliases
// (e.g. model -> selectedModel, selectedChannelId -> channelId, input.prompt -> prompt, durationSec -> duration).
func (in *SubmitTaskInput) UnmarshalJSON(data []byte) error {
	type alias SubmitTaskInput
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*in = SubmitTaskInput(a)

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil
	}

	if in.SelectedModel == "" {
		in.SelectedModel = firstNonEmptyStr(raw, "model", "modelId", "model_id", "selected_model")
	}
	if in.ChannelID == "" {
		in.ChannelID = firstNonEmptyStr(raw, "selectedChannelId", "channel_id")
	}
	if in.ProviderID == "" {
		in.ProviderID = firstNonEmptyStr(raw, "protocol", "provider", "provider_id")
	}
	if in.NodeKind == "" {
		in.NodeKind = firstNonEmptyStr(raw, "nodeKind", "capability", "node_kind", "type")
	}
	if in.GenMode == "" {
		in.GenMode = firstNonEmptyStr(raw, "genMode", "generationMode", "generation_mode", "subMode")
	}
	if in.Prompt == "" {
		in.Prompt = firstNonEmptyStr(raw, "text", "content")
	}
	if in.Instructions == "" {
		in.Instructions = firstNonEmptyStr(raw, "systemPrompt", "system_prompt", "system")
	}
	if in.Duration == 0 {
		if v, ok := raw["durationSec"]; ok {
			in.Duration = int(exprFloat(v))
		} else if v, ok := raw["seconds"]; ok {
			in.Duration = int(exprFloat(v))
		}
	}

	// Support nested "input" object (e.g. { input: { prompt, model, images, duration, aspectRatio } })
	if nested, ok := raw["input"].(map[string]any); ok && nested != nil {
		if in.Prompt == "" {
			in.Prompt = firstNonEmptyStr(nested, "prompt", "text", "content")
		}
		if in.Instructions == "" {
			in.Instructions = firstNonEmptyStr(nested, "instructions", "systemPrompt", "system")
		}
		if in.SelectedModel == "" {
			in.SelectedModel = firstNonEmptyStr(nested, "selectedModel", "model", "modelId")
		}
		if in.AspectRatio == "" {
			in.AspectRatio = firstNonEmptyStr(nested, "aspectRatio", "aspect_ratio", "ratio")
		}
		if in.Resolution == "" {
			in.Resolution = firstNonEmptyStr(nested, "resolution", "size")
		}
		if in.Duration == 0 {
			if v, ok := nested["duration"]; ok {
				in.Duration = int(exprFloat(v))
			} else if v, ok := nested["durationSec"]; ok {
				in.Duration = int(exprFloat(v))
			}
		}
		if len(in.Images) == 0 {
			in.Images = append(in.Images, parseLooseMediaInputs(nested["images"], "reference_image")...)
		}
	}

	// Support firstFrameUrl / lastFrameUrl / referenceImages aliases
	if ff := firstNonEmptyStr(raw, "firstFrameUrl", "first_frame_url"); ff != "" {
		in.Images = append(in.Images, makeMediaInputFromStr(ff, "first_frame", 1))
	}
	if lf := firstNonEmptyStr(raw, "last_frame_url", "lastFrameUrl"); lf != "" {
		in.Images = append(in.Images, makeMediaInputFromStr(lf, "last_frame", 2))
	}
	if refs, ok := raw["referenceImages"]; ok {
		in.Images = append(in.Images, parseLooseMediaInputs(refs, "reference_image")...)
	} else if refs, ok := raw["reference_images"]; ok {
		in.Images = append(in.Images, parseLooseMediaInputs(refs, "reference_image")...)
	}

	return nil
}

func makeMediaInputFromStr(val, role string, order int) MediaInput {
	val = strings.TrimSpace(val)
	m := MediaInput{Role: role, Order: order}
	if strings.HasPrefix(val, "data:") {
		m.DataURL = val
	} else {
		m.URL = val
	}
	return m
}

func parseLooseMediaInputs(v any, defaultRole string) []MediaInput {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []MediaInput
	for i, item := range arr {
		switch tv := item.(type) {
		case string:
			if s := strings.TrimSpace(tv); s != "" {
				out = append(out, makeMediaInputFromStr(s, defaultRole, i+1))
			}
		case map[string]any:
			raw, _ := json.Marshal(tv)
			var m MediaInput
			if json.Unmarshal(raw, &m) == nil {
				if m.URL == "" && m.DataURL == "" {
					if val := firstNonEmptyStr(tv, "value", "image_url", "imageUrl", "src"); val != "" {
						if strings.HasPrefix(val, "data:") {
							m.DataURL = val
						} else {
							m.URL = val
						}
					}
				}
				if m.Role == "" {
					m.Role = defaultRole
				}
				if m.Order == 0 {
					m.Order = i + 1
				}
				if m.URL != "" || m.DataURL != "" {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

type GenerationTask struct {
	UpstreamAttempt bool                  `json:"upstreamAttempt,omitempty"`
	ID              string                `json:"id"`
	UserID          string                `json:"userId"`
	AccountScope    string                `json:"accountScope,omitempty"`
	TeamID          string                `json:"teamId,omitempty"`
	TeamName        string                `json:"teamName,omitempty"`
	ActorName       string                `json:"actorName"`
	RoomID          string                `json:"roomId,omitempty"`
	NodeID          string                `json:"nodeId,omitempty"`
	Title           string                `json:"title,omitempty"`
	NodeKind        string                `json:"kind"`
	GenMode         string                `json:"genMode,omitempty"`
	AspectRatio     string                `json:"aspectRatio,omitempty"`
	DurationSec     int                   `json:"durationSec,omitempty"`
	Capability      Capability            `json:"capability"`
	Prompt          string                `json:"prompt"`
	SelectedModel   string                `json:"selectedModel"`         // 选用模型 (strictly aligned with CONTEXT.md)
	ProducedModel   string                `json:"producedModel"`         // 产出模型 (only written upon success!)
	OutputModel     string                `json:"outputModel,omitempty"` // Alias of producedModel (strictly empty until success)
	ProviderID      string                `json:"providerId"`
	ChannelID       string                `json:"channelId"`
	ChannelScope    ChannelScope          `json:"channelScope"`
	IsBYOK          bool                  `json:"isByok"`
	BillingQuote    *PriceQuote           `json:"billingQuote,omitempty"`
	ReservationID   string                `json:"reservationId"`
	ReservedMicros  int64                 `json:"reservedMicros"`
	SettledMicros   int64                 `json:"settledMicros"`
	RefundedMicros  int64                 `json:"refundedMicros"`
	Status          string                `json:"status"` // pending | generating | succeeded | failed | cancelled
	Progress        int                   `json:"progress"`
	MediaURL        string                `json:"mediaUrl,omitempty"`
	ResultURL       string                `json:"resultUrl,omitempty"` // Alias of mediaUrl for frontend compatibility
	TextContent     string                `json:"textContent,omitempty"`
	OutputText      string                `json:"outputText,omitempty"` // Alias of textContent for frontend compatibility
	MediaMeta       *MediaArtifactMeta    `json:"mediaMeta,omitempty"`
	Outputs         []TaskMediaOutput     `json:"outputs,omitempty"`
	SourceMeta      *TaskSourceMeta       `json:"sourceMeta,omitempty"`
	UpstreamTaskID  string                `json:"upstreamTaskId,omitempty"`
	ErrorMessage    string                `json:"errorMessage,omitempty"`
	Diagnostic      *ConnectionDiagnostic `json:"diagnostic,omitempty"`
	CreatedAt       time.Time             `json:"createdAt"`
	CompletedAt     *time.Time            `json:"completedAt,omitempty"`
}

type TaskManager struct {
	mu              sync.Mutex
	mediaDir        string
	tasksFile       string
	registry        *Registry
	channels        *ChannelStore
	membership      *membership.Engine
	pricing         *PricingStore
	broadcaster     CanvasBroadcaster
	httpClient      *http.Client
	tasks           map[string]*GenerationTask
	cancels         map[string]context.CancelFunc
	PollDelay       time.Duration
	StrictSSRFGuard bool // When true, blocks loopback/private endpoints unless channel sets AllowLocalEndpoint=true
}

func NewTaskManager(dataDir string, registry *Registry, channels *ChannelStore, memberEngine *membership.Engine, httpClient *http.Client) (*TaskManager, error) {
	mediaDir := filepath.Join(dataDir, "yingce_media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = NewResilientHTTPClient(180 * time.Second)
	}
	pricing, _ := NewPricingStore(dataDir)
	tm := &TaskManager{
		mediaDir:   mediaDir,
		tasksFile:  filepath.Join(dataDir, "yingce_tasks_v6.json"),
		registry:   registry,
		channels:   channels,
		membership: memberEngine,
		pricing:    pricing,
		httpClient: httpClient,
		tasks:      make(map[string]*GenerationTask),
		cancels:    make(map[string]context.CancelFunc),
		PollDelay:  250 * time.Millisecond,
	}
	tm.loadPersistedTasks()
	return tm, nil
}

func (tm *TaskManager) SetPricingStore(ps *PricingStore) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if ps != nil {
		tm.pricing = ps
	}
}

func (tm *TaskManager) PricingStore() *PricingStore {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.pricing
}

func (tm *TaskManager) SetBroadcaster(b CanvasBroadcaster) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.broadcaster = b
}

func (tm *TaskManager) MediaDir() string {
	return tm.mediaDir
}

func inferCapabilityAndScene(nodeKind string) (Capability, string, int64) {
	switch strings.ToLower(strings.TrimSpace(nodeKind)) {
	case "script", "text":
		return CapabilityText, "llm_prompt", 2 * membership.MicrocreditScale
	case "character", "scene", "image":
		return CapabilityImage, "image_gen", 6 * membership.MicrocreditScale
	case "audio", "tts":
		return CapabilityAudio, "tts_synth", 5 * membership.MicrocreditScale
	case "storyboard", "video":
		return CapabilityVideo, "canvas_ai_gen", 10 * membership.MicrocreditScale
	default:
		return CapabilityImage, "canvas_ai_gen", 6 * membership.MicrocreditScale
	}
}

func (tm *TaskManager) resolveProviderAndPricing(in SubmitTaskInput) (Capability, string, string, string, int64) {
	capKind, scene, baseMicros := inferCapabilityAndScene(in.NodeKind)
	selectedModel := SanitizeInputText(in.SelectedModel)
	providerID := SanitizeInputText(in.ProviderID)

	if tm.registry != nil {
		if providerID != "" {
			providerID = tm.registry.CanonicalProviderID(providerID)
		}
		for _, m := range tm.registry.RecommendedModels() {
			if strings.EqualFold(m.ModelID, selectedModel) {
				if providerID == "" {
					providerID = tm.registry.CanonicalProviderID(m.ProviderID)
				}
				if m.Scene != "" {
					scene = m.Scene
				}
				if m.BasePoints > 0 {
					baseMicros = m.BasePoints * membership.MicrocreditScale
				}
				break
			}
		}
		if providerID == "" && selectedModel != "" {
			if desc, ok := tm.registry.FindProvider(selectedModel); ok {
				providerID = desc.Provider.ID
			}
		}
	}

	if providerID == "" {
		switch capKind {
		case CapabilityText:
			providerID = "chat-completion"
			if selectedModel == "" {
				selectedModel = "gpt-4.1"
			}
		case CapabilityImage:
			providerID = "openai-image"
			if selectedModel == "" {
				selectedModel = "gpt-image-1"
			}
		case CapabilityAudio:
			providerID = "openai-audio"
			if selectedModel == "" {
				selectedModel = "gpt-4o-mini-tts"
			}
		default:
			providerID = "a6api-seedance-video"
			if selectedModel == "" {
				selectedModel = "doubao-seedance-2.0"
			}
		}
	}
	if selectedModel == "" {
		switch capKind {
		case CapabilityText:
			selectedModel = "gpt-4.1"
		case CapabilityImage:
			selectedModel = "gpt-image-1"
		case CapabilityAudio:
			selectedModel = "gpt-4o-mini-tts"
		default:
			selectedModel = "doubao-seedance-2.0"
		}
	}
	return capKind, providerID, selectedModel, scene, baseMicros
}

func (tm *TaskManager) Submit(ctx context.Context, in SubmitTaskInput) (*GenerationTask, error) {
	if strings.TrimSpace(in.Prompt) == "" {
		return nil, errors.New("生成提示词 (prompt) 不能为空")
	}
	userID := defaultStr(in.UserID, "local-admin")
	actor := defaultStr(in.ActorName, userID)

	capKind, providerID, selectedModel, scene, baseMicros := tm.resolveProviderAndPricing(in)

	chRec, creds, err := tm.channels.ResolveForTaskWithModel(userID, in.ChannelID, providerID, selectedModel)
	if err != nil {
		return nil, err
	}
	// Critical connectivity fix: when a concrete channel is selected (either explicitly via channelId
	// or auto-routed to a compatible relay channel) and it binds a specific protocol provider (not "*"),
	// use that channel's canonical provider protocol rather than mismatching against another vendor's manifest!
	if chRec.ProviderID != "" && chRec.ProviderID != "*" {
		chCanon := chRec.ProviderID
		if tm.registry != nil {
			chCanon = tm.registry.CanonicalProviderID(chCanon)
		}
		if strings.TrimSpace(in.ChannelID) != "" || strings.TrimSpace(in.ProviderID) == "" {
			providerID = chCanon
		}
	}
	if strings.TrimSpace(in.SelectedModel) == "" && strings.TrimSpace(chRec.DefaultModel) != "" {
		selectedModel = strings.TrimSpace(chRec.DefaultModel)
	}

	taskID := "ytask_" + randHex(6)

	var quotePtr *PriceQuote
	tm.mu.Lock()
	ps := tm.pricing
	tm.mu.Unlock()
	if ps != nil {
		discBps := int64(10000)
		acctScope := "personal"
		if tm.membership != nil {
			if _, plan, _, _ := tm.membership.GetState(userID); plan.DiscountBps > 0 {
				discBps = int64(plan.DiscountBps)
			}
			if _, activeTeam, _ := tm.membership.ListUserTeams(userID); activeTeam != nil && (in.TeamID != "" || activeTeam.ID != "") {
				acctScope = "team"
				if activeTeam.DiscountBps > 0 {
					discBps = int64(activeTeam.DiscountBps)
				}
			}
		}
		genMode := strings.TrimSpace(in.GenMode)
		if genMode == "" && capKind == CapabilityVideo && len(in.Images) > 0 {
			hasFirst, hasLast := false, false
			for _, im := range in.Images {
				if im.Role == "first_frame" {
					hasFirst = true
				} else if im.Role == "last_frame" {
					hasLast = true
				}
			}
			if hasFirst && hasLast {
				genMode = "flf_control"
			} else if len(in.Images) >= 2 {
				genMode = "multi_ref"
			} else {
				genMode = "i2v_first"
			}
		}
		q := ps.EstimateQuote(QuoteInput{
			NodeKind:              defaultStr(in.NodeKind, string(capKind)),
			SelectedModel:         selectedModel,
			GenMode:               genMode,
			Resolution:            in.Resolution,
			Quality:               in.Quality,
			AspectRatio:           in.AspectRatio,
			ImageCount:            in.ImageCount,
			DurationSec:           in.Duration,
			GenerateAudio:         in.GenerateAudio,
			PromptChars:           len([]rune(in.Prompt)),
			RefImageCount:         len(in.Images),
			ExecutionMode:         chRec.ExecutionMode,
			ChannelRateMultiplier: chRec.RateMultiplier,
			DiscountBps:           discBps,
			AccountScope:          acctScope,
		})
		quotePtr = &q
		baseMicros = q.FormalMicros
	}

	var resID, resScope, resTeamID, resTeamName string
	var reservedMicros int64
	if quotePtr != nil && (quotePtr.Waived || baseMicros <= 0) {
		resScope = quotePtr.AccountScope
		resTeamID = strings.TrimSpace(in.TeamID)
	} else {
		// Step 1: Pre-freeze credits in membership engine (Team Shared Pool first or Personal Wallet, strictly 0 BYOK waiver!)
		res, err := tm.membership.ReserveCreditsWithTeam(userID, in.TeamID, scene, "yingce_task_"+taskID, baseMicros, false)
		if err != nil {
			return nil, err
		}
		resID = res.ID
		resScope = res.AccountScope
		resTeamID = res.TeamID
		resTeamName = res.TeamName
		reservedMicros = res.ReservedMicros
	}

	now := time.Now()
	var srcMeta *TaskSourceMeta
	if in.SourceMeta != nil {
		cp := *in.SourceMeta
		if cp.CanvasID == "" && strings.TrimSpace(in.RoomID) != "" {
			cp.CanvasID = strings.TrimSpace(in.RoomID)
		}
		if cp.NodeID == "" && strings.TrimSpace(in.NodeID) != "" {
			cp.NodeID = strings.TrimSpace(in.NodeID)
		}
		if cp.NodeTitle == "" && strings.TrimSpace(in.Title) != "" {
			cp.NodeTitle = strings.TrimSpace(in.Title)
		}
		if cp.SourceType == "" {
			if cp.ProjectID != "" && cp.CanvasID != "" {
				cp.SourceType = "project_canvas"
			} else if cp.CanvasID != "" {
				cp.SourceType = "free_canvas"
			}
		}
		srcMeta = &cp
	} else if strings.TrimSpace(in.RoomID) != "" || strings.TrimSpace(in.NodeID) != "" {
		srcMeta = &TaskSourceMeta{
			SourceType: "free_canvas",
			CanvasID:   strings.TrimSpace(in.RoomID),
			NodeID:     strings.TrimSpace(in.NodeID),
			NodeTitle:  strings.TrimSpace(in.Title),
		}
	}

	task := &GenerationTask{
		ID:             taskID,
		UserID:         userID,
		AccountScope:   resScope,
		TeamID:         resTeamID,
		TeamName:       resTeamName,
		ActorName:      actor,
		RoomID:         strings.TrimSpace(in.RoomID),
		NodeID:         strings.TrimSpace(in.NodeID),
		Title:          strings.TrimSpace(in.Title),
		NodeKind:       defaultStr(in.NodeKind, string(capKind)),
		GenMode:        strings.TrimSpace(in.GenMode),
		AspectRatio:    strings.TrimSpace(in.AspectRatio),
		DurationSec:    in.Duration,
		Capability:     capKind,
		Prompt:         strings.TrimSpace(in.Prompt),
		SelectedModel:  selectedModel,
		ProducedModel:  "", // Strictly empty until generation succeeds per CONTEXT.md!
		OutputModel:    "", // Strictly empty until generation succeeds!
		ProviderID:     providerID,
		ChannelID:      chRec.ID,
		ChannelScope:   chRec.Scope,
		IsBYOK:         false,
		BillingQuote:   quotePtr,
		ReservationID:  resID,
		ReservedMicros: reservedMicros,
		SourceMeta:     srcMeta,
		Status:         "generating",
		Progress:       15,
		CreatedAt:      now,
	}

	execCtx, cancelFn := context.WithCancel(context.Background())
	tm.mu.Lock()
	tm.tasks[taskID] = task
	tm.cancels[taskID] = cancelFn
	tm.saveTasksLocked()
	b := tm.broadcaster
	tm.mu.Unlock()

	if b != nil && task.RoomID != "" && task.NodeID != "" {
		b.OnNodeGenerationProgress(task.RoomID, task.NodeID, task.ID, task.ActorName, 15)
	}

	runFn := func() {
		defer func() {
			tm.mu.Lock()
			delete(tm.cancels, taskID)
			tm.mu.Unlock()
		}()
		tm.executeTask(execCtx, task, in, chRec, creds)
	}

	if in.Async {
		go runFn()
		return tm.cloneTask(taskID), nil
	}

	// Synchronous execution while honoring caller ctx cancellation too
	done := make(chan struct{})
	go func() {
		defer close(done)
		runFn()
	}()
	select {
	case <-done:
	case <-ctx.Done():
		cancelFn()
		<-done
	}
	final := tm.cloneTask(taskID)
	if final != nil && (final.Status == "failed" || final.Status == "cancelled") {
		return final, errors.New(defaultStr(final.ErrorMessage, "生成任务失败"))
	}
	return final, nil
}

func (tm *TaskManager) CancelTask(taskID, actorUserID string, isAdmin bool) (*GenerationTask, error) {
	tm.mu.Lock()
	task, ok := tm.tasks[strings.TrimSpace(taskID)]
	if !ok {
		tm.mu.Unlock()
		return nil, ErrTaskNotFound
	}
	if task.UserID != actorUserID && !isAdmin {
		tm.mu.Unlock()
		return nil, fmt.Errorf("%w：无权取消他人的生成任务", ErrTaskForbidden)
	}
	cancelFn := tm.cancels[task.ID]
	alreadyTerminal := task.Status == "succeeded" || task.Status == "failed" || task.Status == "cancelled"
	tm.mu.Unlock()

	if alreadyTerminal {
		return tm.cloneTask(taskID), nil
	}
	if cancelFn != nil {
		cancelFn()
	}
	// Wait briefly for worker goroutine to finalize refund
	for i := 0; i < 40; i++ {
		cur := tm.cloneTask(taskID)
		if cur != nil && (cur.Status == "cancelled" || cur.Status == "failed" || cur.Status == "succeeded") {
			return cur, nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	tm.failAndRefund(task, "用户主动取消任务", true, nil)
	return tm.cloneTask(taskID), nil
}

func (tm *TaskManager) GetTask(taskID string) (*GenerationTask, bool) {
	cp := tm.cloneTask(strings.TrimSpace(taskID))
	return cp, cp != nil
}

func (tm *TaskManager) ListTasks(userID string, isAdmin bool, limit int) []*GenerationTask {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	var out []*GenerationTask
	for _, t := range tm.tasks {
		if isAdmin || t.UserID == userID {
			raw, _ := json.Marshal(t)
			var cp GenerationTask
			_ = json.Unmarshal(raw, &cp)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// MarkCanvasDeletedInTasks preserves produced asset history even after a canvas room is deleted,
// labeling its history provenance as "已删除画布：<名称>" just like Yingce Canvas.
func (tm *TaskManager) MarkCanvasDeletedInTasks(canvasID, canvasName string) {
	cleanID := strings.TrimSpace(canvasID)
	if cleanID == "" {
		return
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	changed := false
	for _, t := range tm.tasks {
		if t == nil {
			continue
		}
		matched := t.RoomID == cleanID || (t.SourceMeta != nil && t.SourceMeta.CanvasID == cleanID)
		if !matched {
			continue
		}
		if t.SourceMeta == nil {
			t.SourceMeta = &TaskSourceMeta{
				SourceType: "free_canvas",
				CanvasID:   cleanID,
				NodeID:     t.NodeID,
				NodeTitle:  t.Title,
			}
		}
		t.SourceMeta.CanvasDeleted = true
		if strings.TrimSpace(canvasName) != "" {
			t.SourceMeta.CanvasName = strings.TrimSpace(canvasName)
		}
		changed = true
	}
	if changed {
		tm.saveTasksLocked()
	}
}

// EnrichTaskCanvasMeta updates SourceMeta project/canvas names for tasks created from canvas WS/HTTP calls.
func (tm *TaskManager) EnrichTaskCanvasMeta(canvasID, canvasName, projectID, projectName string) {
	cleanID := strings.TrimSpace(canvasID)
	if cleanID == "" {
		return
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	changed := false
	for _, t := range tm.tasks {
		if t == nil {
			continue
		}
		if t.RoomID != cleanID && (t.SourceMeta == nil || t.SourceMeta.CanvasID != cleanID) {
			continue
		}
		if t.SourceMeta == nil {
			t.SourceMeta = &TaskSourceMeta{
				CanvasID:  cleanID,
				NodeID:    t.NodeID,
				NodeTitle: t.Title,
			}
		}
		if canvasName != "" && t.SourceMeta.CanvasName != canvasName {
			t.SourceMeta.CanvasName = canvasName
			changed = true
		}
		if projectID != "" && t.SourceMeta.ProjectID != projectID {
			t.SourceMeta.ProjectID = projectID
			t.SourceMeta.ProjectName = projectName
			if t.SourceMeta.SourceType == "" || t.SourceMeta.SourceType == "free_canvas" {
				t.SourceMeta.SourceType = "project_canvas"
			}
			changed = true
		}
	}
	if changed {
		tm.saveTasksLocked()
	}
}

func (tm *TaskManager) loadPersistedTasks() {
	if tm.tasksFile == "" {
		return
	}
	raw, err := os.ReadFile(tm.tasksFile)
	if err != nil || len(raw) == 0 {
		return
	}
	var list []*GenerationTask
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	now := time.Now()
	for _, t := range list {
		if t == nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		if t.Status == "generating" || t.Status == "pending" {
			t.Status = "failed"
			t.ErrorMessage = "服务重启导致运行中任务中断"
			t.CompletedAt = &now
		}
		tm.tasks[t.ID] = t
	}
}

func (tm *TaskManager) saveTasksLocked() {
	if tm.tasksFile == "" {
		return
	}
	list := make([]*GenerationTask, 0, len(tm.tasks))
	for _, t := range tm.tasks {
		if t != nil {
			list = append(list, t)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	if len(list) > 500 {
		list = list[:500]
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	tmp := tm.tasksFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err == nil {
		_ = os.Rename(tmp, tm.tasksFile)
	}
}

func (tm *TaskManager) executeTask(ctx context.Context, task *GenerationTask, in SubmitTaskInput, chRec *ChannelRecord, creds map[string]string) {
	if in.SimulateFail {
		tm.failAndRefund(task, "模拟上游模型生成异常，自动原路退回预冻积分", false, nil)
		return
	}
	if err := ctx.Err(); err != nil {
		tm.failAndRefund(task, "任务已取消", true, nil)
		return
	}

	var mediaURL, textContent string
	var meta *MediaArtifactMeta
	var outputs []TaskMediaOutput
	var diag *ConnectionDiagnostic
	var execErr error

	if chRec.ExecutionMode == "upstream" {
		tm.mu.Lock()
		task.UpstreamAttempt = true
		tm.mu.Unlock()
		mediaURL, textContent, meta, outputs, diag, execErr = tm.executeRealUpstream(ctx, task, in, chRec, creds)
	} else {
		mediaURL, textContent, meta, execErr = tm.executeLocalStudioSynth(ctx, task, in)
		if execErr == nil {
			outputs = []TaskMediaOutput{{
				Kind:      string(task.Capability),
				URL:       mediaURL,
				Text:      textContent,
				MediaMeta: meta,
			}}
		}
	}

	if execErr != nil {
		cancelled := errors.Is(execErr, context.Canceled) || ctx.Err() != nil
		if diag == nil {
			diag = ExtractDiagnostic(execErr)
		}
		tm.failAndRefund(task, execErr.Error(), cancelled, diag)
		return
	}

	// Settle frozen credits & write producedModel upon success!
	var settledMicros, refundedMicros int64
	if task.ReservationID != "" {
		res, _, settleErr := tm.membership.SettleReservation(task.ReservationID, task.ReservedMicros)
		if settleErr != nil {
			tm.failAndRefund(task, "积分结算异常: "+settleErr.Error(), false, nil)
			return
		}
		settledMicros = res.SettledMicros
		refundedMicros = res.RefundedMicros
	}

	now := time.Now()
	tm.mu.Lock()
	task.Status = "succeeded"
	task.Progress = 100
	task.ProducedModel = task.SelectedModel // Strictly set producedModel upon completion!
	task.OutputModel = task.SelectedModel   // Alias strictly set only upon completion!
	task.MediaURL = mediaURL
	task.ResultURL = mediaURL
	task.TextContent = textContent
	task.OutputText = textContent
	task.MediaMeta = meta
	task.Outputs = outputs
	task.Diagnostic = diag
	task.SettledMicros = settledMicros
	task.RefundedMicros = refundedMicros
	task.CompletedAt = &now
	tm.saveTasksLocked()
	b := tm.broadcaster
	tm.mu.Unlock()

	if b != nil && task.RoomID != "" && task.NodeID != "" {
		b.OnNodeGenerationCompleted(task.RoomID, task.NodeID, task.ID, task.ActorName, task.ProducedModel, mediaURL, textContent, meta)
	}
}

func (tm *TaskManager) failAndRefund(task *GenerationTask, reason string, cancelled bool, diag *ConnectionDiagnostic) {
	tm.mu.Lock()
	if task.Status == "succeeded" || task.Status == "failed" || task.Status == "cancelled" {
		tm.mu.Unlock()
		return
	}
	resID := task.ReservationID
	b := tm.broadcaster
	tm.mu.Unlock()

	var refunded int64
	if resID != "" {
		if refRes, _, err := tm.membership.RefundReservation(resID, reason); err == nil && refRes != nil {
			refunded = refRes.RefundedMicros
		}
	}

	now := time.Now()
	tm.mu.Lock()
	if cancelled {
		task.Status = "cancelled"
	} else {
		task.Status = "failed"
	}
	task.ErrorMessage = reason
	if diag != nil {
		cp := *diag
		task.Diagnostic = &cp
	}
	task.RefundedMicros = refunded
	task.CompletedAt = &now
	tm.saveTasksLocked()
	tm.mu.Unlock()

	if b != nil && task.RoomID != "" && task.NodeID != "" {
		b.OnNodeGenerationFailed(task.RoomID, task.NodeID, task.ID, task.ActorName, reason)
	}
}

func defaultFallbackCreateOp(capKind Capability) ManifestOperation {
	switch capKind {
	case CapabilityText:
		return ManifestOperation{
			Method:      http.MethodPost,
			Path:        "/v1/chat/completions",
			ContentType: "application/json",
			Body: map[string]any{
				"model":    map[string]any{"$ref": "request.model"},
				"messages": map[string]any{"$ref": "request.messages"},
			},
		}
	case CapabilityImage:
		return ManifestOperation{
			Method:      http.MethodPost,
			Path:        "/v1/images/generations",
			ContentType: "application/json",
			Body: map[string]any{
				"model":  map[string]any{"$ref": "request.model"},
				"prompt": map[string]any{"$ref": "request.prompt"},
				"n":      map[string]any{"$coalesce": []any{map[string]any{"$ref": "request.imageCount"}, 1}},
			},
		}
	case CapabilityAudio:
		return ManifestOperation{
			Method:      http.MethodPost,
			Path:        "/v1/audio/speech",
			ContentType: "application/json",
			Body: map[string]any{
				"model": map[string]any{"$ref": "request.model"},
				"input": map[string]any{"$ref": "request.prompt"},
				"voice": "alloy",
			},
		}
	default:
		return ManifestOperation{
			Method:      http.MethodPost,
			Path:        "/v1/videos",
			ContentType: "application/json",
			Body: map[string]any{
				"model":  map[string]any{"$ref": "request.model"},
				"prompt": map[string]any{"$ref": "request.prompt"},
			},
		}
	}
}

func (tm *TaskManager) executeRealUpstream(ctx context.Context, task *GenerationTask, in SubmitTaskInput, chRec *ChannelRecord, creds map[string]string) (string, string, *MediaArtifactMeta, []TaskMediaOutput, *ConnectionDiagnostic, error) {
	allowLocal := !tm.StrictSSRFGuard || chRec.AllowLocalEndpoint || IsLocalProviderID(chRec.ProviderID)
	if err := ValidateEndpointURL(chRec.BaseURL, allowLocal); err != nil {
		diag := ConnectionDiagnostic{
			Stage:           "ssrf",
			ResolvedURL:     chRec.BaseURL,
			UpstreamMessage: err.Error(),
			ActionableHint:  err.Error(),
		}
		return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: err}
	}

	var prov *ManifestProvider
	if tm.registry != nil {
		if desc, ok := tm.registry.FindProvider(task.ProviderID); ok {
			cp := desc.Provider
			prov = &cp
		}
	}

	duration := in.Duration
	if duration <= 0 {
		duration = 5
	}
	aspect := defaultStr(in.AspectRatio, "16:9")
	imgCount := in.ImageCount
	if imgCount <= 0 {
		imgCount = 1
	}

	genReq := GenerationRequest{
		Capability:      task.Capability,
		Model:           task.SelectedModel,
		Prompt:          task.Prompt,
		Instructions:    in.Instructions,
		Images:          in.Images,
		Videos:          in.Videos,
		Audios:          in.Audios,
		Duration:        duration,
		AspectRatio:     aspect,
		Resolution:      in.Resolution,
		Quality:         in.Quality,
		ImageCount:      imgCount,
		GenerateAudio:   in.GenerateAudio,
		Watermark:       in.Watermark,
		ProviderOptions: in.ProviderOpts,
		Extra:           in.Extra,
	}

	if prov != nil {
		if err := ValidateRequest(prov, genReq); err != nil {
			diag := ConnectionDiagnostic{
				Stage:           "bad_request",
				ResolvedURL:     chRec.BaseURL,
				UpstreamMessage: err.Error(),
				ActionableHint:  "请求参数不符合所选协议插件的约束，请核对模型名称、画幅/分辨率或参考图数量",
			}
			return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: err}
		}
	}

	createOp := defaultFallbackCreateOp(task.Capability)
	if prov != nil && (prov.Create.Path != "" || prov.Create.PathTemplate != nil) {
		createOp = prov.Create
	}

	httpReq, err := BuildUpstreamHTTPRequest(ctx, prov, createOp, chRec.BaseURL, creds, genReq, "")
	if err != nil {
		diag := ConnectionDiagnostic{
			Stage:           "bad_request",
			ResolvedURL:     chRec.BaseURL,
			UpstreamMessage: err.Error(),
			ActionableHint:  "构造上游 HTTP 请求失败，请检查渠道 BaseURL 与认证配置",
		}
		return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: err}
	}
	resolvedURL := httpReq.URL.String()
	reqStarted := time.Now()
	resp, err := tm.httpClient.Do(httpReq)
	reqLatency := time.Since(reqStarted).Milliseconds()
	if err != nil {
		diag := DiagnoseNetworkError(resolvedURL, err, reqLatency)
		return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: err}
	}
	rawBody, rErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	_ = resp.Body.Close()
	if rErr != nil {
		diag := DiagnoseNetworkError(resolvedURL, rErr, time.Since(reqStarted).Milliseconds())
		return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: rErr}
	}

	parsed, err := ParseUpstreamResponseWithDiagnostic(prov, resolvedURL, resp.StatusCode, rawBody, resp.Header.Get("Content-Type"), "", reqLatency)
	if err != nil {
		return "", "", nil, nil, ExtractDiagnostic(err), err
	}
	tm.setTaskUpstreamID(task, parsed.TaskID, 45)

	// Async polling loop if provider defines Poll and status is pending/processing
	if (parsed.Status == "pending" || parsed.Status == "processing") && prov != nil && prov.Poll != nil {
		if parsed.TaskID == "" {
			diag := ConnectionDiagnostic{
				Stage:           "parse",
				ResolvedURL:     resolvedURL,
				HTTPStatus:      resp.StatusCode,
				UpstreamMessage: "上游异步任务未返回 taskId",
				ActionableHint:  "上游响应缺少任务 ID，建议核对所选协议插件是否与该中转站返回格式匹配",
				LatencyMs:       reqLatency,
			}
			return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag}
		}
		consecutiveNetErrs := 0
		for attempt := 0; attempt < 120; attempt++ {
			select {
			case <-ctx.Done():
				return "", "", nil, nil, nil, ctx.Err()
			case <-time.After(tm.PollDelay):
			}
			pollReq, pErr := BuildUpstreamHTTPRequest(ctx, prov, *prov.Poll, chRec.BaseURL, creds, genReq, parsed.TaskID)
			if pErr != nil {
				return "", "", nil, nil, nil, pErr
			}
			pollURL := pollReq.URL.String()
			pStart := time.Now()
			pResp, pErr := tm.httpClient.Do(pollReq)
			pLat := time.Since(pStart).Milliseconds()
			if pErr != nil {
				if ctx.Err() != nil {
					return "", "", nil, nil, nil, ctx.Err()
				}
				consecutiveNetErrs++
				if consecutiveNetErrs <= 2 {
					continue
				}
				diag := DiagnoseNetworkError(pollURL, pErr, pLat)
				return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: pErr}
			}
			consecutiveNetErrs = 0
			pBytes, _ := io.ReadAll(io.LimitReader(pResp.Body, 32<<20))
			_ = pResp.Body.Close()
			parsed, err = ParseUpstreamResponseWithDiagnostic(prov, pollURL, pResp.StatusCode, pBytes, pResp.Header.Get("Content-Type"), parsed.TaskID, pLat)
			if err != nil {
				return "", "", nil, nil, ExtractDiagnostic(err), err
			}
			prog := 50 + attempt*4
			if prog > 92 {
				prog = 92
			}
			tm.setTaskUpstreamID(task, parsed.TaskID, prog)
			if parsed.Status == "succeeded" {
				break
			}
		}
		if parsed.Status != "succeeded" {
			diag := ConnectionDiagnostic{
				Stage:           "timeout",
				ResolvedURL:     resolvedURL,
				UpstreamMessage: "上游异步任务轮询超时",
				ActionableHint:  "异步媒体生成时间较长已超过轮询上限，请前往上游控制台核对任务状态后再决定是否重试",
				LatencyMs:       time.Since(reqStarted).Milliseconds(),
			}
			return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag}
		}
	}

	// If provider has separate Result content download endpoint and no direct URL was returned
	if len(parsed.BinaryBytes) == 0 && len(parsed.MediaURLs) == 0 && len(parsed.DataURLs) == 0 && parsed.Text == "" && prov != nil && prov.Result != nil && parsed.TaskID != "" {
		resReq, rErr := BuildUpstreamHTTPRequest(ctx, prov, *prov.Result, chRec.BaseURL, creds, genReq, parsed.TaskID)
		if rErr == nil {
			rResp, dErr := tm.httpClient.Do(resReq)
			if dErr == nil {
				rBytes, _ := io.ReadAll(io.LimitReader(rResp.Body, 50<<20))
				_ = rResp.Body.Close()
				if rResp.StatusCode < 400 && len(rBytes) > 0 {
					parsed.BinaryBytes = rBytes
					parsed.BinaryMIME = rResp.Header.Get("Content-Type")
				}
			}
		}
	}

	mediaURL, textContent, meta, outputs, persistErr := tm.persistUpstreamOutput(ctx, task, in, parsed)
	if persistErr != nil {
		diag := ConnectionDiagnostic{
			Stage:           "parse",
			ResolvedURL:     resolvedURL,
			HTTPStatus:      resp.StatusCode,
			UpstreamMessage: persistErr.Error(),
			ActionableHint:  "上游返回 HTTP 200 但未能提取出有效文本或媒体产物，请核对所选模型与协议插件是否匹配",
			LatencyMs:       time.Since(reqStarted).Milliseconds(),
		}
		return "", "", nil, nil, &diag, &UpstreamDiagnosticError{Diag: diag, Err: persistErr}
	}

	okDiag := &ConnectionDiagnostic{
		Stage:       "ok",
		ResolvedURL: resolvedURL,
		HTTPStatus:  resp.StatusCode,
		LatencyMs:   time.Since(reqStarted).Milliseconds(),
	}
	return mediaURL, textContent, meta, outputs, okDiag, nil
}

func (tm *TaskManager) persistUpstreamOutput(ctx context.Context, task *GenerationTask, in SubmitTaskInput, parsed *ParsedUpstreamResult) (string, string, *MediaArtifactMeta, []TaskMediaOutput, error) {
	w, h := dimensionsForAspect(defaultStr(in.AspectRatio, "16:9"))
	dur := float64(in.Duration)
	if dur <= 0 {
		dur = 5
	}

	if task.Capability == CapabilityText || (parsed.Text != "" && len(parsed.MediaURLs) == 0 && len(parsed.DataURLs) == 0 && len(parsed.BinaryBytes) == 0) {
		txt := strings.TrimSpace(parsed.Text)
		if txt == "" {
			return "", "", nil, nil, errors.New("上游文本模型返回内容为空")
		}
		fn := fmt.Sprintf("asset_%s.txt", randHex(8))
		full := filepath.Join(tm.mediaDir, fn)
		if err := os.WriteFile(full, []byte(txt), 0o644); err != nil {
			return "", "", nil, nil, err
		}
		meta := &MediaArtifactMeta{
			SizeBytes: int64(len(txt)),
			MIMEType:  "text/plain; charset=utf-8",
			Format:    "txt",
		}
		urlPath := "/api/v1/yingce/media/" + fn
		return urlPath, txt, meta, []TaskMediaOutput{{
			Kind:      "text",
			URL:       urlPath,
			Text:      txt,
			MediaMeta: meta,
		}}, nil
	}

	saveBytesArtifact := func(rawBytes []byte, mimeType string) (string, *MediaArtifactMeta, error) {
		ext, cleanMIME := extAndMIME(mimeType, task.Capability, rawBytes)
		fn := fmt.Sprintf("asset_%s.%s", randHex(8), ext)
		full := filepath.Join(tm.mediaDir, fn)
		if err := os.WriteFile(full, rawBytes, 0o644); err != nil {
			return "", nil, err
		}
		aw, ah := w, h
		if pw, ph, ok := sniffPNGDimensions(rawBytes); ok {
			aw, ah = pw, ph
		}
		meta := &MediaArtifactMeta{
			SizeBytes: int64(len(rawBytes)),
			MIMEType:  cleanMIME,
			Format:    ext,
		}
		if task.Capability == CapabilityImage || task.Capability == CapabilityVideo {
			meta.Width = aw
			meta.Height = ah
		}
		if task.Capability == CapabilityVideo || task.Capability == CapabilityAudio {
			meta.DurationSec = dur
		}
		return "/api/v1/yingce/media/" + fn, meta, nil
	}

	var outputs []TaskMediaOutput

	if len(parsed.BinaryBytes) > 0 {
		u, m, err := saveBytesArtifact(parsed.BinaryBytes, parsed.BinaryMIME)
		if err != nil {
			return "", "", nil, nil, err
		}
		outputs = append(outputs, TaskMediaOutput{Kind: string(task.Capability), URL: u, MediaMeta: m})
	}

	for _, du := range parsed.DataURLs {
		if comma := strings.IndexByte(du, ','); comma > 0 {
			header := du[:comma]
			mt := strings.TrimPrefix(strings.Split(header, ";")[0], "data:")
			b64 := strings.TrimSpace(du[comma+1:])
			decoded, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				decoded, err = base64.RawStdEncoding.DecodeString(b64)
			}
			if err != nil || len(decoded) == 0 {
				continue
			}
			u, m, sErr := saveBytesArtifact(decoded, mt)
			if sErr == nil {
				outputs = append(outputs, TaskMediaOutput{Kind: string(task.Capability), URL: u, MediaMeta: m})
			}
		}
	}

	for _, targetURL := range parsed.MediaURLs {
		var dlBytes []byte
		var dlMIME string
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err == nil {
			dlResp, dlErr := tm.httpClient.Do(dlReq)
			if dlErr == nil {
				dlBytes, _ = io.ReadAll(io.LimitReader(dlResp.Body, 50<<20))
				_ = dlResp.Body.Close()
				if dlResp.StatusCode < 400 && len(dlBytes) > 0 {
					dlMIME = dlResp.Header.Get("Content-Type")
				} else {
					dlBytes = nil
				}
			}
		}
		if len(dlBytes) > 0 {
			u, m, sErr := saveBytesArtifact(dlBytes, dlMIME)
			if sErr == nil {
				outputs = append(outputs, TaskMediaOutput{Kind: string(task.Capability), URL: u, MediaMeta: m})
				continue
			}
		}
		// Fallback to direct external URL if upstream media download wasn't reachable locally
		extMeta := &MediaArtifactMeta{
			Width:       w,
			Height:      h,
			DurationSec: dur,
			MIMEType:    mimeForCapability(task.Capability),
		}
		outputs = append(outputs, TaskMediaOutput{Kind: string(task.Capability), URL: targetURL, MediaMeta: extMeta})
	}

	if len(outputs) == 0 {
		return "", "", nil, nil, errors.New("上游未返回有效媒体产物")
	}
	return outputs[0].URL, parsed.Text, outputs[0].MediaMeta, outputs, nil
}

// executeLocalStudioSynth produces real, verifiable media files on disk so offline desktop & demo environments work with 0 fake deadlocks.
func (tm *TaskManager) executeLocalStudioSynth(ctx context.Context, task *GenerationTask, in SubmitTaskInput) (string, string, *MediaArtifactMeta, error) {
	select {
	case <-ctx.Done():
		return "", "", nil, ctx.Err()
	case <-time.After(35 * time.Millisecond):
	}
	tm.setTaskUpstreamID(task, "local_"+task.ID, 65)

	w, h := dimensionsForAspect(defaultStr(in.AspectRatio, "16:9"))
	dur := float64(in.Duration)
	if dur <= 0 {
		dur = 5
	}

	switch task.Capability {
	case CapabilityText:
		title := defaultStr(in.Title, "短剧剧本场次")
		scriptText := fmt.Sprintf("【%s · AI 影视剧本拆解】\n选用/产出模型：%s\n核心梗概：%s\n\n[景别与调度]\n1. 开场 0-2s（特写）：冷调逆光切入主体眼神，情绪张力拉满；\n2. 推进 2-5s（中近景跟拍）：台词切入冲突核心，配合环境声效铺垫反转；\n3. 尾拍定格（低机位仰拍）：留足悬念钩子衔接下一分镜节点。",
			title, task.SelectedModel, task.Prompt)
		fn := fmt.Sprintf("asset_%s.txt", randHex(8))
		if err := os.WriteFile(filepath.Join(tm.mediaDir, fn), []byte(scriptText), 0o644); err != nil {
			return "", "", nil, err
		}
		return "/api/v1/yingce/media/" + fn, scriptText, &MediaArtifactMeta{
			SizeBytes: int64(len(scriptText)),
			MIMEType:  "text/plain; charset=utf-8",
			Format:    "txt",
		}, nil

	case CapabilityAudio:
		wavBytes := synthesizePlayableWAV(dur, task.Prompt)
		fn := fmt.Sprintf("asset_%s.wav", randHex(8))
		if err := os.WriteFile(filepath.Join(tm.mediaDir, fn), wavBytes, 0o644); err != nil {
			return "", "", nil, err
		}
		return "/api/v1/yingce/media/" + fn, "", &MediaArtifactMeta{
			SizeBytes:   int64(len(wavBytes)),
			DurationSec: dur,
			MIMEType:    "audio/wav",
			Format:      "wav",
		}, nil

	case CapabilityVideo:
		svgBytes := synthesizeMotionStoryboardSVG(w, h, int(dur), defaultStr(in.Title, "动态分镜"), task.Prompt, task.SelectedModel, defaultStr(in.CameraMotion, "推镜头"))
		fn := fmt.Sprintf("asset_%s.svg", randHex(8))
		if err := os.WriteFile(filepath.Join(tm.mediaDir, fn), svgBytes, 0o644); err != nil {
			return "", "", nil, err
		}
		return "/api/v1/yingce/media/" + fn, "", &MediaArtifactMeta{
			Width:       w,
			Height:      h,
			SizeBytes:   int64(len(svgBytes)),
			DurationSec: dur,
			MIMEType:    "image/svg+xml",
			Format:      "svg",
		}, nil

	default: // CapabilityImage (character / scene / image)
		svgBytes := synthesizeCinemaStillSVG(w, h, task.NodeKind, defaultStr(in.Title, "视觉资产"), task.Prompt, task.SelectedModel)
		fn := fmt.Sprintf("asset_%s.svg", randHex(8))
		if err := os.WriteFile(filepath.Join(tm.mediaDir, fn), svgBytes, 0o644); err != nil {
			return "", "", nil, err
		}
		return "/api/v1/yingce/media/" + fn, "", &MediaArtifactMeta{
			Width:     w,
			Height:    h,
			SizeBytes: int64(len(svgBytes)),
			MIMEType:  "image/svg+xml",
			Format:    "svg",
		}, nil
	}
}

func (tm *TaskManager) setTaskUpstreamID(task *GenerationTask, upID string, progress int) {
	tm.mu.Lock()
	if upID != "" {
		task.UpstreamTaskID = upID
	}
	if progress > task.Progress {
		task.Progress = progress
	}
	b := tm.broadcaster
	roomID, nodeID, tID, actor, prog := task.RoomID, task.NodeID, task.ID, task.ActorName, task.Progress
	tm.mu.Unlock()
	if b != nil && roomID != "" && nodeID != "" {
		b.OnNodeGenerationProgress(roomID, nodeID, tID, actor, prog)
	}
}

func (tm *TaskManager) cloneTask(taskID string) *GenerationTask {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	t, ok := tm.tasks[taskID]
	if !ok {
		return nil
	}
	raw, _ := json.Marshal(t)
	var cp GenerationTask
	_ = json.Unmarshal(raw, &cp)
	return &cp
}

func dimensionsForAspect(aspect string) (int, int) {
	switch strings.TrimSpace(aspect) {
	case "9:16", "720x1280", "1080x1920":
		return 720, 1280
	case "1:1", "1024x1024":
		return 1024, 1024
	case "2.35:1":
		return 1410, 600
	case "4:3":
		return 1024, 768
	default:
		return 1280, 720
	}
}

func mimeForCapability(c Capability) string {
	switch c {
	case CapabilityVideo:
		return "video/mp4"
	case CapabilityAudio:
		return "audio/mpeg"
	case CapabilityText:
		return "text/plain"
	default:
		return "image/png"
	}
}

func extAndMIME(mimeType string, c Capability, raw []byte) (string, string) {
	mt := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "png", "image/png"
	}
	if len(raw) >= 4 && bytes.Equal(raw[:4], []byte("RIFF")) {
		return "wav", "audio/wav"
	}
	if strings.Contains(mt, "svg") || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("<svg")) {
		return "svg", "image/svg+xml"
	}
	switch {
	case strings.Contains(mt, "jpeg") || strings.Contains(mt, "jpg"):
		return "jpg", "image/jpeg"
	case strings.Contains(mt, "webp"):
		return "webp", "image/webp"
	case strings.Contains(mt, "png"):
		return "png", "image/png"
	case strings.Contains(mt, "mp4"):
		return "mp4", "video/mp4"
	case strings.Contains(mt, "wav"):
		return "wav", "audio/wav"
	case strings.Contains(mt, "mpeg") || strings.Contains(mt, "mp3"):
		return "mp3", "audio/mpeg"
	}
	switch c {
	case CapabilityVideo:
		return "mp4", "video/mp4"
	case CapabilityAudio:
		return "mp3", "audio/mpeg"
	default:
		return "png", "image/png"
	}
}

func sniffPNGDimensions(raw []byte) (int, int, bool) {
	if len(raw) < 24 || !bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return 0, 0, false
	}
	w := int(binary.BigEndian.Uint32(raw[16:20]))
	h := int(binary.BigEndian.Uint32(raw[20:24]))
	if w > 0 && h > 0 {
		return w, h, true
	}
	return 0, 0, false
}

func synthesizeCinemaStillSVG(w, h int, kind, title, prompt, model string) []byte {
	c1, c2, accent := "#132a3e", "#26547c", "#ffd166"
	switch kind {
	case "character":
		c1, c2, accent = "#1f1b38", "#4f3b78", "#f4a261"
	case "scene":
		c1, c2, accent = "#122b26", "#2a6f62", "#80ed99"
	}
	shortPrompt := truncateRunes(prompt, 52)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%%" stop-color="%s"/>
      <stop offset="100%%" stop-color="%s"/>
    </linearGradient>
    <radialGradient id="glow" cx="65%%" cy="35%%" r="50%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="0.38"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
  </defs>
  <rect width="%d" height="%d" fill="url(#bg)"/>
  <rect width="%d" height="%d" fill="url(#glow)"/>
  <circle cx="%d" cy="%d" r="%d" fill="none" stroke="%s" stroke-opacity="0.28" stroke-width="2" stroke-dasharray="10,8"/>
  <rect x="36" y="36" width="%d" height="%d" rx="16" fill="none" stroke="#ffffff" stroke-opacity="0.22" stroke-width="1.5"/>
  <text x="64" y="88" fill="%s" font-family="Microsoft YaHei, sans-serif" font-size="22" font-weight="bold">[%s] %s</text>
  <text x="64" y="132" fill="#eef4f8" font-family="Microsoft YaHei, sans-serif" font-size="18">%s</text>
  <text x="64" y="%d" fill="#b8c9d9" font-family="Consolas, monospace" font-size="15">%dx%d · 产出模型: %s</text>
</svg>`,
		w, h, w, h,
		c1, c2, accent, c2,
		w, h, w, h,
		w*2/3, h/2, h/3, accent,
		w-72, h-72,
		accent, strings.ToUpper(kind), html.EscapeString(title),
		html.EscapeString(shortPrompt),
		h-56, w, h, html.EscapeString(model),
	)
	return []byte(svg)
}

func synthesizeMotionStoryboardSVG(w, h, durSec int, title, prompt, model, motion string) []byte {
	shortPrompt := truncateRunes(prompt, 48)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">
  <defs>
    <linearGradient id="vbg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%%" stop-color="#0f172a"/>
      <stop offset="55%%" stop-color="#1e3a5f"/>
      <stop offset="100%%" stop-color="#0f766e"/>
    </linearGradient>
  </defs>
  <rect width="%d" height="%d" fill="url(#vbg)"/>
  <g opacity="0.45">
    <circle cx="%d" cy="%d" r="%d" fill="#38bdf8">
      <animate attributeName="cx" values="%d;%d;%d" dur="%ds" repeatCount="indefinite"/>
      <animate attributeName="r" values="%d;%d;%d" dur="%ds" repeatCount="indefinite"/>
    </circle>
  </g>
  <rect x="34" y="34" width="%d" height="%d" rx="14" fill="none" stroke="#94a3b8" stroke-opacity="0.35" stroke-width="2"/>
  <text x="60" y="84" fill="#38bdf8" font-family="Microsoft YaHei, sans-serif" font-size="22" font-weight="bold">▶ %s · 运镜: %s (%ds)</text>
  <text x="60" y="126" fill="#f1f5f9" font-family="Microsoft YaHei, sans-serif" font-size="18">%s</text>
  <text x="60" y="%d" fill="#cbd5e1" font-family="Consolas, monospace" font-size="15">REC ● %dx%d · %ds · 产出模型: %s</text>
</svg>`,
		w, h, w, h,
		w, h,
		w/3, h/2, h/5,
		w/4, w*3/4, w/4, durSec,
		h/6, h/4, h/6, durSec,
		w-68, h-68,
		html.EscapeString(title), html.EscapeString(motion), durSec,
		html.EscapeString(shortPrompt),
		h-54, w, h, durSec, html.EscapeString(model),
	)
	return []byte(svg)
}

func synthesizePlayableWAV(durationSec float64, seedPrompt string) []byte {
	if durationSec < 1 {
		durationSec = 2
	}
	if durationSec > 10 {
		durationSec = 10
	}
	const sampleRate = 16000
	numSamples := int(durationSec * sampleRate)
	dataBytes := numSamples * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataBytes))

	// RIFF WAVE PCM 16-bit mono header
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataBytes))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // Mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataBytes))

	baseFreq := 330.0 + float64(len(seedPrompt)%7)*40.0
	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		env := math.Min(1.0, t*8.0) * math.Exp(-t*0.65)
		wave := 0.55*math.Sin(2*math.Pi*baseFreq*t) + 0.30*math.Sin(2*math.Pi*(baseFreq*1.25)*t) + 0.15*math.Sin(2*math.Pi*(baseFreq*1.5)*t)
		sample := int16(wave * env * 12000)
		_ = binary.Write(buf, binary.LittleEndian, sample)
	}
	return buf.Bytes()
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "…"
}
