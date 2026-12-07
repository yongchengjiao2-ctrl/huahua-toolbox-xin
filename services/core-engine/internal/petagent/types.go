package petagent

import (
	"context"
	"time"
)

const (
	BrainModeAuto          = "auto"
	BrainModeYingceChannel = "yingce_channel"
	BrainModeCustomLLM     = "custom_llm"
	BrainModeBuiltin       = "builtin_agent"

	ASREngineAuto          = "auto"
	ASREngineBrowserSTT    = "browser_stt"
	ASREngineLocalWhisper  = "local_whisper"
	ASREngineOpenAIWhisper = "openai_whisper"

	TTSEngineAuto           = "auto"
	TTSEngineLocalIndexTTS2 = "local_indextts2"
	TTSEngineLocalVoxCPM2   = "local_voxcpm2"
	TTSEngineCreationVoice  = "creation_voice"
	TTSEngineOpenAITTS      = "openai_tts"
	TTSEngineFishAudio      = "fish_audio"
	TTSEngineElevenLabs     = "elevenlabs"
	TTSEngineBrowserTTS     = "browser_tts"

	RealtimeEngineCascaded = "cascaded_realtime"
	RealtimeEngineOpenAI   = "openai_realtime"
)

// Actor identifies the authenticated caller executing a Pet AI Agent turn or tool.
type Actor struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	IsAdmin     bool   `json:"isAdmin"`
	Token       string `json:"-"`
	MachineID   string `json:"machineId,omitempty"`
}

// VoiceConfig configures standard ASR (speech-to-text) and TTS (text-to-speech) services.
type VoiceConfig struct {
	ASREngine     string `json:"asrEngine"`               // auto | browser_stt | local_whisper | openai_whisper
	ASRBaseURL    string `json:"asrBaseUrl,omitempty"`    // e.g. https://api.openai.com/v1 or https://api.siliconflow.cn/v1
	ASRModel      string `json:"asrModel,omitempty"`      // e.g. whisper-1 | FunAudioLLM/SenseVoiceSmall | whisper-large-v3-turbo
	ASRLanguage   string `json:"asrLanguage,omitempty"`   // zh | en | auto
	ASRKeyEnc     string `json:"asrKeyEnc,omitempty"`     // AES-256-GCM encrypted key
	TTSEngine     string `json:"ttsEngine"`               // auto | local_indextts2 | local_voxcpm2 | creation_voice | openai_tts | fish_audio | elevenlabs | browser_tts
	TTSBaseURL    string `json:"ttsBaseUrl,omitempty"`    // e.g. https://api.openai.com/v1 or https://api.siliconflow.cn/v1
	TTSModel      string `json:"ttsModel,omitempty"`      // e.g. gpt-4o-mini-tts | tts-1 | FunAudioLLM/CosyVoice2-0.5B
	TTSVoice      string `json:"ttsVoice,omitempty"`      // e.g. nova | alloy | FunAudioLLM/CosyVoice2-0.5B:alex | cloned voice ID
	TTSSpeed      float64 `json:"ttsSpeed,omitempty"`     // 0.5 .. 2.0 (default 1.0)
	TTSRefAudio   string `json:"ttsRefAudio,omitempty"`   // optional local reference WAV/MP3 for Index-TTS2 / VoxCPM2
	TTSEmotion    string `json:"ttsEmotion,omitempty"`    // optional emotion/control instruction
	TTSKeyEnc      string  `json:"ttsKeyEnc,omitempty"`      // AES-256-GCM encrypted key
	AutoSpeak      bool    `json:"autoSpeak"`                // automatically speak agent replies
	AutoSpeakReply bool    `json:"autoSpeakReply"`           // alias synced with AutoSpeak for frontend UX bindings
	TTSRate        float64 `json:"ttsRate,omitempty"`        // alias synced with TTSSpeed for frontend UX bindings
}

// RealtimeVoiceConfig configures full-duplex real-time voice conversation & live tool calling.
type RealtimeVoiceConfig struct {
	Engine            string   `json:"engine"`                      // cascaded_realtime | openai_realtime
	RealtimeURL       string   `json:"realtimeUrl,omitempty"`       // e.g. wss://api.openai.com/v1/realtime or wss://dashscope.aliyuncs.com/api-ws/v1/realtime
	RealtimeModel     string   `json:"realtimeModel,omitempty"`     // e.g. gpt-4o-realtime-preview | qwen-omni-turbo-realtime
	RealtimeVoice     string   `json:"realtimeVoice,omitempty"`     // alloy | shimmer | coral | cherry
	RealtimeKeyEnc    string   `json:"realtimeKeyEnc,omitempty"`    // AES-256-GCM encrypted key
	WakeWordEnabled   bool     `json:"wakeWordEnabled"`             // require wake word in hands-free mode
	WakeWords         []string `json:"wakeWords,omitempty"`         // default ["花花", "小花", "花花助手"]
	BargeInEnabled    bool     `json:"bargeInEnabled"`              // interrupt pet speech immediately when user speaks
	VADThreshold      float64  `json:"vadThreshold,omitempty"`      // 0.005 .. 0.15 RMS energy threshold (default 0.022)
	SilenceDurationMs int      `json:"silenceDurationMs,omitempty"` // endpointing trailing silence ms (default 650)
}

// AgentConfig persists per-user Pet AI Agent brain, persona, and voice settings.
type AgentConfig struct {
	UserID          string              `json:"userId"`
	PersonaName     string              `json:"personaName"`               // default "花花"
	PersonaStyle    string              `json:"personaStyle"`              // energetic | director | concise | custom
	CustomPrompt    string              `json:"customPrompt,omitempty"`    // optional user system prompt override
	AutoOpenTool    bool                `json:"autoOpenTool"`              // open/focus corresponding workspace tool after execution
	BrainMode       string              `json:"brainMode"`                 // auto | yingce_channel | custom_llm | builtin_agent
	YingceChannelID string              `json:"yingceChannelId,omitempty"` // optional pinned yingce channel ID
	LLMProvider     string              `json:"llmProvider,omitempty"`     // openai | deepseek | qwen | doubao | claude | ollama
	LLMBaseURL      string              `json:"llmBaseUrl,omitempty"`      // e.g. https://api.deepseek.com/v1
	LLMModel        string              `json:"llmModel,omitempty"`        // e.g. deepseek-chat | gpt-4o | qwen-plus | claude-3-7-sonnet-latest
	LLMKeyEnc       string              `json:"llmKeyEnc,omitempty"`       // AES-256-GCM encrypted key
	Voice           VoiceConfig         `json:"voice"`
	Realtime        RealtimeVoiceConfig `json:"realtime"`
	UpdatedAt       time.Time           `json:"updatedAt"`
}

// AgentConfigPublicView is returned to clients with secrets strictly masked.
type AgentConfigPublicView struct {
	UserID             string              `json:"userId"`
	PersonaName        string              `json:"personaName"`
	PersonaStyle       string              `json:"personaStyle"`
	CustomPrompt       string              `json:"customPrompt,omitempty"`
	SystemPrompt       string              `json:"systemPrompt,omitempty"`
	AutoOpenTool       bool                `json:"autoOpenTool"`
	AutoJumpOnFinish   bool                `json:"autoJumpOnFinish"`
	BrainMode          string              `json:"brainMode"`
	YingceChannelID    string              `json:"yingceChannelId,omitempty"`
	LLMProvider        string              `json:"llmProvider,omitempty"`
	LLMBaseURL         string              `json:"llmBaseUrl,omitempty"`
	LLMModel           string              `json:"llmModel,omitempty"`
	HasLLMKey          bool                `json:"hasLlmKey"`
	MaskedLLMKey       string              `json:"maskedLlmKey,omitempty"`
	HasASRKey          bool                `json:"hasAsrKey"`
	MaskedASRKey       string              `json:"maskedAsrKey,omitempty"`
	HasTTSKey          bool                `json:"hasTtsKey"`
	MaskedTTSKey       string              `json:"maskedTtsKey,omitempty"`
	HasRealtimeKey     bool                `json:"hasRealtimeKey"`
	MaskedRealtimeKey  string              `json:"maskedRealtimeKey,omitempty"`
	Voice              VoiceConfig         `json:"voice"`    // KeyEnc stripped before returning
	Realtime           RealtimeVoiceConfig `json:"realtime"` // KeyEnc stripped before returning
	ActiveBrainSummary string              `json:"activeBrainSummary"`
	UpdatedAt          time.Time           `json:"updatedAt"`
}

// VoiceConfigUpdatePatch supports nested {"voice": {...}} JSON updates alongside flat fields.
type VoiceConfigUpdatePatch struct {
	ASREngine      *string  `json:"asrEngine,omitempty"`
	ASRBaseURL     *string  `json:"asrBaseUrl,omitempty"`
	ASRModel       *string  `json:"asrModel,omitempty"`
	ASRLanguage    *string  `json:"asrLanguage,omitempty"`
	ASRAPIKey      *string  `json:"asrApiKey,omitempty"`
	TTSEngine      *string  `json:"ttsEngine,omitempty"`
	TTSBaseURL     *string  `json:"ttsBaseUrl,omitempty"`
	TTSModel       *string  `json:"ttsModel,omitempty"`
	TTSVoice       *string  `json:"ttsVoice,omitempty"`
	TTSSpeed       *float64 `json:"ttsSpeed,omitempty"`
	TTSRate        *float64 `json:"ttsRate,omitempty"`
	TTSRefAudio    *string  `json:"ttsRefAudio,omitempty"`
	TTSEmotion     *string  `json:"ttsEmotion,omitempty"`
	TTSAPIKey      *string  `json:"ttsApiKey,omitempty"`
	AutoSpeak      *bool    `json:"autoSpeak,omitempty"`
	AutoSpeakReply *bool    `json:"autoSpeakReply,omitempty"`
}

// RealtimeConfigUpdatePatch supports nested {"realtime": {...}} JSON updates alongside flat fields.
type RealtimeConfigUpdatePatch struct {
	Engine            *string   `json:"engine,omitempty"`
	RealtimeEngine    *string   `json:"realtimeEngine,omitempty"`
	RealtimeURL       *string   `json:"realtimeUrl,omitempty"`
	RealtimeModel     *string   `json:"realtimeModel,omitempty"`
	RealtimeVoice     *string   `json:"realtimeVoice,omitempty"`
	RealtimeAPIKey    *string   `json:"realtimeApiKey,omitempty"`
	WakeWordEnabled   *bool     `json:"wakeWordEnabled,omitempty"`
	WakeWords         *[]string `json:"wakeWords,omitempty"`
	BargeInEnabled    *bool     `json:"bargeInEnabled"`
	VADThreshold      *float64  `json:"vadThreshold,omitempty"`
	SilenceDurationMs *int      `json:"silenceDurationMs,omitempty"`
}

// AgentConfigUpdateInput updates per-user UX preferences or system-wide AI gateway configuration.
type AgentConfigUpdateInput struct {
	PersonaName      *string `json:"personaName,omitempty"`
	PersonaStyle     *string `json:"personaStyle,omitempty"`
	CustomPrompt     *string `json:"customPrompt,omitempty"`
	SystemPrompt     *string `json:"systemPrompt,omitempty"`
	AutoOpenTool     *bool   `json:"autoOpenTool,omitempty"`
	AutoJumpOnFinish *bool   `json:"autoJumpOnFinish,omitempty"`
	BrainMode        *string `json:"brainMode,omitempty"`
	YingceChannelID  *string `json:"yingceChannelId,omitempty"`
	LLMProvider      *string `json:"llmProvider,omitempty"`
	LLMBaseURL       *string `json:"llmBaseUrl,omitempty"`
	LLMModel         *string `json:"llmModel,omitempty"`
	LLMAPIKey        *string `json:"llmApiKey,omitempty"` // empty string clears, nil leaves unchanged

	ASREngine      *string  `json:"asrEngine,omitempty"`
	ASRBaseURL     *string  `json:"asrBaseUrl,omitempty"`
	ASRModel       *string  `json:"asrModel,omitempty"`
	ASRLanguage    *string  `json:"asrLanguage,omitempty"`
	ASRAPIKey      *string  `json:"asrApiKey,omitempty"`
	TTSEngine      *string  `json:"ttsEngine,omitempty"`
	TTSBaseURL     *string  `json:"ttsBaseUrl,omitempty"`
	TTSModel       *string  `json:"ttsModel,omitempty"`
	TTSVoice       *string  `json:"ttsVoice,omitempty"`
	TTSSpeed       *float64 `json:"ttsSpeed,omitempty"`
	TTSRate        *float64 `json:"ttsRate,omitempty"`
	TTSRefAudio    *string  `json:"ttsRefAudio,omitempty"`
	TTSEmotion     *string  `json:"ttsEmotion,omitempty"`
	TTSAPIKey      *string  `json:"ttsApiKey,omitempty"`
	AutoSpeak      *bool    `json:"autoSpeak,omitempty"`
	AutoSpeakReply *bool    `json:"autoSpeakReply,omitempty"`

	Engine            *string   `json:"engine,omitempty"`
	RealtimeEngine    *string   `json:"realtimeEngine,omitempty"`
	RealtimeURL       *string   `json:"realtimeUrl,omitempty"`
	RealtimeModel     *string   `json:"realtimeModel,omitempty"`
	RealtimeVoice     *string   `json:"realtimeVoice,omitempty"`
	RealtimeAPIKey    *string   `json:"realtimeApiKey,omitempty"`
	WakeWordEnabled   *bool     `json:"wakeWordEnabled,omitempty"`
	WakeWords         *[]string `json:"wakeWords,omitempty"`
	BargeInEnabled    *bool     `json:"bargeInEnabled,omitempty"`
	VADThreshold      *float64  `json:"vadThreshold,omitempty"`
	SilenceDurationMs *int      `json:"silenceDurationMs,omitempty"`

	Voice    *VoiceConfigUpdatePatch    `json:"voice,omitempty"`
	Realtime *RealtimeConfigUpdatePatch `json:"realtime,omitempty"`
}

// ClientCommand instructs workspace-ui and/or desktop-shell to perform synchronized UI/native actions
// alongside or after backend execution (e.g. opening the edited project, animating the pet, switching theme).
type ClientCommand struct {
	Type    string         `json:"type"`              // open_tool | store_sync | pet_action | pet_bubble | set_theme | native_bridge
	ToolID  string         `json:"toolId,omitempty"`  // catalog tool ID when Type == "open_tool"
	Target  string         `json:"target,omitempty"`  // store target or native command name
	Action  string         `json:"action,omitempty"`  // idle | walk | wave | jump | focus
	Text    string         `json:"text,omitempty"`    // speech bubble text
	Params  map[string]any `json:"params,omitempty"`  // route sub-params or native payload
	Payload any            `json:"payload,omitempty"` // hydrated backend data for instant UI store sync
}

// ToolCall represents a single agent tool invocation.
type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// ToolExecutionOutput is the structured outcome of executing a single AgentToolSpec.
type ToolExecutionOutput struct {
	OK             bool            `json:"ok"`
	ToolName       string          `json:"toolName"`
	CatalogToolID  string          `json:"catalogToolId,omitempty"`
	Summary        string          `json:"summary"`
	Data           any             `json:"data,omitempty"`
	OutputPaths    []string        `json:"outputPaths,omitempty"`
	ClientCommands []ClientCommand `json:"clientCommands,omitempty"`
	DurationMs     int64           `json:"durationMs"`
	Error          string          `json:"error,omitempty"`
}

// ToolExecutorFunc executes an agent tool on behalf of an authenticated Actor.
type ToolExecutorFunc func(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error)

// AgentToolSpec defines an executable capability exposed to LLM Function Calling, Realtime API, and Builtin Brain.
type AgentToolSpec struct {
	Name           string           `json:"name"`
	Title          string           `json:"title"`
	Category       string           `json:"category"`                // editing | script_831 | creation_audio | workspace_studio | ecosystem_system
	WorkflowGroup  string           `json:"workflowGroup,omitempty"` // script_preprod | core_roughcut | jianying_draft | post_polish | review_ops
	Featured       bool             `json:"featured,omitempty"`      // top flagship workflow tools
	CatalogToolIDs []string         `json:"catalogToolIds"`          // 1-to-N mapping covering all 45 catalog.AllTools() IDs
	Description    string           `json:"description"`
	ExamplePrompts []string         `json:"examplePrompts"`
	Parameters     map[string]any   `json:"parameters"` // JSON Schema object
	Execute        ToolExecutorFunc `json:"-"`
}

// ChatMessage persists a single message in a Pet Agent conversation session.
type ChatMessage struct {
	ID             string                `json:"id"`
	Role           string                `json:"role"` // user | assistant | system
	Content        string                `json:"content"`
	Source         string                `json:"source,omitempty"` // text | voice | realtime
	ActiveBrain    string                `json:"activeBrain,omitempty"`
	ToolCalls      []ToolCall            `json:"toolCalls,omitempty"`
	ToolResults    []ToolExecutionOutput `json:"toolResults,omitempty"`
	ClientCommands []ClientCommand       `json:"clientCommands,omitempty"`
	AudioDataURI   string                `json:"audioDataUri,omitempty"`
	CreatedAt      time.Time             `json:"createdAt"`
}

// ChatSession groups a conversation thread with the Desktop Pet Agent.
type ChatSession struct {
	ID        string        `json:"id"`
	UserID    string        `json:"userId"`
	Title     string        `json:"title"`
	Messages  []ChatMessage `json:"messages"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

// ChatRequest submits a natural language instruction to the Desktop Pet Agent.
type ChatRequest struct {
	SessionID      string `json:"sessionId,omitempty"`
	Message        string `json:"message"`
	Source         string `json:"source,omitempty"`         // text | voice | realtime
	ContextPath    string `json:"contextPath,omitempty"`    // optional attached folder/file path from UI picker
	CurrentToolID  string `json:"currentToolId,omitempty"`  // currently focused tool in workspace
	SynthesizeTTS  bool   `json:"synthesizeTts,omitempty"`  // synthesize audio reply inline
	AutoOpenTool   *bool  `json:"autoOpenTool,omitempty"`   // override config.AutoOpenTool for this turn
}

// ChatResponse returns the completed turn result.
type ChatResponse struct {
	OK             bool                  `json:"ok"`
	SessionID      string                `json:"sessionId"`
	Reply          string                `json:"reply"`
	ActiveBrain    string                `json:"activeBrain"`
	FallbackReason string                `json:"fallbackReason,omitempty"`
	PetAction      string                `json:"petAction"`
	ToolResults    []ToolExecutionOutput `json:"toolResults,omitempty"`
	ClientCommands []ClientCommand       `json:"clientCommands,omitempty"`
	Audio          *SpeechSynthesizeResult `json:"audio,omitempty"`
	LatencyMs      int64                 `json:"latencyMs"`
	Message        ChatMessage           `json:"message"`
}

// StreamEvent is emitted over SSE (/api/v1/pet-agent/chat/stream) and Realtime WS (/ws/pet-agent/realtime).
type StreamEvent struct {
	Type          string               `json:"type"` // status | delta | tool_start | tool_done | client_command | pet_action | tts_chunk | done | error
	SessionID     string               `json:"sessionId,omitempty"`
	Text          string               `json:"text,omitempty"`
	ActiveBrain   string               `json:"activeBrain,omitempty"`
	PetAction     string               `json:"petAction,omitempty"`
	ToolCall      *ToolCall            `json:"toolCall,omitempty"`
	ToolResult    *ToolExecutionOutput `json:"toolResult,omitempty"`
	ClientCommand *ClientCommand       `json:"clientCommand,omitempty"`
	Audio         *SpeechSynthesizeResult `json:"audio,omitempty"`
	Response      *ChatResponse        `json:"response,omitempty"`
	Error         string               `json:"error,omitempty"`
}

// VoiceCapabilities reports live local & cloud ASR/TTS/Realtime availability.
type VoiceCapabilities struct {
	FFmpegAvailable       bool     `json:"ffmpegAvailable"`
	SileroVADAvailable    bool     `json:"sileroVadAvailable"`
	LocalWhisperAvailable bool     `json:"localWhisperAvailable"`
	LocalFunASRAvailable  bool     `json:"localFunasrAvailable"`
	IndexTTS2Running      bool     `json:"indexTts2Running"`
	IndexTTS2Endpoint     string   `json:"indexTts2Endpoint"`
	VoxCPM2Running        bool     `json:"voxCpm2Running"`
	VoxCPM2Endpoint       string   `json:"voxCpm2Endpoint"`
	ClonedVoiceCount      int      `json:"clonedVoiceCount"`
	CloudASRConfigured    bool     `json:"cloudAsrConfigured"`
	CloudTTSConfigured    bool     `json:"cloudTtsConfigured"`
	RealtimeConfigured    bool     `json:"realtimeConfigured"`
	RealtimeEngine        string   `json:"realtimeEngine"`
	RecommendedASR        string   `json:"recommendedAsr"`
	RecommendedTTS        string   `json:"recommendedTts"`
	Notes                 []string `json:"notes,omitempty"`
}

// AudioTranscribeInput is passed to TranscribeAudio.
type AudioTranscribeInput struct {
	AudioBytes []byte `json:"-"`
	FileName   string `json:"fileName"`
	MimeType   string `json:"mimeType"`
	Language   string `json:"language,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
}

// AudioTranscribeResult returns speech recognition output.
type AudioTranscribeResult struct {
	OK         bool   `json:"ok"`
	Text       string `json:"text"`
	Language   string `json:"language,omitempty"`
	Engine     string `json:"engine"`
	DurationMs int64  `json:"durationMs,omitempty"`
	SpeechDetected bool `json:"speechDetected"`
}

// SpeechSynthesizeInput requests TTS audio generation for Pet Agent speech.
type SpeechSynthesizeInput struct {
	Text          string  `json:"text"`
	Engine        string  `json:"engine,omitempty"`
	Voice         string  `json:"voice,omitempty"`
	Speed         float64 `json:"speed,omitempty"`
	ReferencePath string  `json:"referencePath,omitempty"`
	EmotionText   string  `json:"emotionText,omitempty"`
}

// SpeechSynthesizeResult contains generated speech audio for immediate playback.
type SpeechSynthesizeResult struct {
	OK           bool    `json:"ok"`
	Engine       string  `json:"engine"`
	MimeType     string  `json:"mimeType"`
	AudioBase64  string  `json:"audioBase64,omitempty"`
	AudioDataURI string  `json:"audioDataUri,omitempty"`
	AudioURL     string  `json:"audioUrl,omitempty"`
	DurationSec  float64 `json:"durationSec,omitempty"`
	SampleRate   int     `json:"sampleRate,omitempty"`
	FallbackWebSpeech bool `json:"fallbackWebSpeech,omitempty"`
	Text         string  `json:"text,omitempty"`
}
