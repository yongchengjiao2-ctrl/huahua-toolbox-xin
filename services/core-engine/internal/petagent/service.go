package petagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/chat"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/dramaintel"
	"huahua-toolbox/core-engine/internal/ecosystem"
	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/overseasrank"
	"huahua-toolbox/core-engine/internal/payment"
	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/skillhub"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/ttsruntime"
	"huahua-toolbox/core-engine/internal/updater"
	"huahua-toolbox/core-engine/internal/yingce"
)

// Dependencies wires all Huahua Toolbox subsystems into the Desktop Pet AI Agent.
type Dependencies struct {
	DataDir        string
	Mode           string
	Auth           *auth.Service
	Membership     *membership.Engine
	Editing        *editing.Service
	Studio         *studio.Service
	Assistant831   *assistant831.Service
	Creation       *creation.Service
	Ecosystem      *ecosystem.Service
	Collab         *collab.Hub
	Chat           *chat.Service
	SkillHub       *skillhub.Service
	DramaIntel     *dramaintel.Service
	OverseasRank   *overseasrank.Service
	RuntimeHub     *runtimehub.Manager
	TTSRuntime     *ttsruntime.Manager
	Updater        *updater.Manager
	YingceRegistry *yingce.Registry
	YingceChannels *yingce.ChannelStore
	YingceTasks    *yingce.TaskManager
	HTTPClient     *http.Client
}

const systemConfigUserID = "_system"

type persistedState struct {
	SystemConfig *AgentConfig              `json:"systemConfig,omitempty"`
	Configs      map[string]*AgentConfig   `json:"configs"`
	Sessions     map[string][]*ChatSession `json:"sessions"`
}

// Service implements the Desktop Pet AI Agent orchestrator, 45-tool executor, and voice/realtime gateway.
type Service struct {
	mu          sync.RWMutex
	deps        Dependencies
	mode        string
	stateDir    string
	stateFile   string
	masterKey   []byte
	httpClient  *http.Client
	tools       []AgentToolSpec
	toolMap     map[string]AgentToolSpec
	internalMux http.Handler
	reqWrapper  func(r *http.Request, actor Actor) *http.Request
	state       persistedState
}

// NewService initializes the Pet AI Agent service with encrypted storage and registers all 45+ toolbox tools.
func NewService(deps Dependencies) (*Service, error) {
	if strings.TrimSpace(deps.DataDir) == "" {
		return nil, errors.New("petagent requires non-empty DataDir")
	}
	stateDir := filepath.Join(deps.DataDir, "pet_agent_v6")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, fmt.Errorf("create pet_agent_v6 dir: %w", err)
	}
	masterKey, err := payment.LoadOrCreateMasterKey(deps.DataDir)
	if err != nil {
		return nil, fmt.Errorf("load master key for petagent: %w", err)
	}
	mode := strings.ToLower(strings.TrimSpace(deps.Mode))
	if mode != "server" {
		mode = "local"
	}
	hc := deps.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 90 * time.Second}
	}

	s := &Service{
		deps:       deps,
		mode:       mode,
		stateDir:   stateDir,
		stateFile:  filepath.Join(stateDir, "pet_agent_state.json"),
		masterKey:  masterKey,
		httpClient: hc,
		toolMap:    make(map[string]AgentToolSpec),
		state: persistedState{
			Configs:  make(map[string]*AgentConfig),
			Sessions: make(map[string][]*ChatSession),
		},
	}
	_ = s.loadStateLocked()
	s.registerAllTools()
	return s, nil
}

// SetInternalDispatcher binds core-engine's HTTP mux and context injector for zero-hop internal dispatch.
func (s *Service) SetInternalDispatcher(mux http.Handler, wrapReq func(r *http.Request, actor Actor) *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.internalMux = mux
	s.reqWrapper = wrapReq
}

// SetHTTPClient overrides the outbound HTTP client (useful for unit testing LLM/ASR/TTS upstream calls).
func (s *Service) SetHTTPClient(hc *http.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hc != nil {
		s.httpClient = hc
	}
}

func (s *Service) getHTTPClient() *http.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.httpClient != nil {
		return s.httpClient
	}
	return &http.Client{Timeout: 90 * time.Second}
}

func newShortID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func normalizeUserID(uid string) string {
	u := strings.TrimSpace(uid)
	if u == "" {
		return "local-admin"
	}
	return u
}

func defaultConfigForUser(userID string) *AgentConfig {
	return &AgentConfig{
		UserID:       normalizeUserID(userID),
		PersonaName:  "花花",
		PersonaStyle: "energetic",
		AutoOpenTool: true,
		BrainMode:    BrainModeAuto,
		LLMProvider:  "openai",
		LLMBaseURL:   "https://api.openai.com/v1",
		LLMModel:     "gpt-4o-mini",
		Voice: VoiceConfig{
			ASREngine:   ASREngineAuto,
			ASRBaseURL:  "https://api.openai.com/v1",
			ASRModel:    "whisper-1",
			ASRLanguage: "zh",
			TTSEngine:   TTSEngineAuto,
			TTSBaseURL:  "https://api.openai.com/v1",
			TTSModel:    "gpt-4o-mini-tts",
			TTSVoice:    "nova",
			TTSSpeed:    1.0,
			AutoSpeak:   true,
		},
		Realtime: RealtimeVoiceConfig{
			Engine:            RealtimeEngineCascaded,
			RealtimeURL:       "wss://api.openai.com/v1/realtime",
			RealtimeModel:     "gpt-4o-realtime-preview",
			RealtimeVoice:     "shimmer",
			WakeWordEnabled:   false,
			WakeWords:         []string{"花花", "小花", "花花助手"},
			BargeInEnabled:    true,
			VADThreshold:      0.022,
			SilenceDurationMs: 650,
		},
		UpdatedAt: time.Now().UTC(),
	}
}

func (s *Service) encryptUserSecret(userID, field, plain string) (string, error) {
	cleaned := editing.SanitizeAPIKey(plain)
	if cleaned == "" {
		return "", nil
	}
	aad := []byte("petagent_cfg_" + normalizeUserID(userID) + "_" + field)
	return payment.EncryptAESGCM(s.masterKey, []byte(cleaned), aad)
}

func (s *Service) decryptUserSecret(userID, field, enc string) string {
	if strings.TrimSpace(enc) == "" {
		return ""
	}
	aad := []byte("petagent_cfg_" + normalizeUserID(userID) + "_" + field)
	raw, err := payment.DecryptAESGCM(s.masterKey, enc, aad)
	if err != nil {
		return ""
	}
	return editing.SanitizeAPIKey(string(raw))
}

func maskSecret(plain string) string {
	p := strings.TrimSpace(plain)
	if p == "" {
		return ""
	}
	runes := []rune(p)
	if len(runes) <= 8 {
		return "****"
	}
	return string(runes[:4]) + "****" + string(runes[len(runes)-4:])
}

func (s *Service) loadStateLocked() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistedState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.Configs == nil {
		loaded.Configs = make(map[string]*AgentConfig)
	}
	if loaded.Sessions == nil {
		loaded.Sessions = make(map[string][]*ChatSession)
	}
	s.state = loaded
	// Seamlessly migrate legacy local-admin upstream settings into SystemConfig if SystemConfig is absent
	if s.state.SystemConfig == nil {
		if legacy, ok := s.state.Configs["local-admin"]; ok && legacy != nil {
			sys := defaultConfigForUser(systemConfigUserID)
			sys.BrainMode = legacy.BrainMode
			sys.YingceChannelID = legacy.YingceChannelID
			sys.LLMProvider = legacy.LLMProvider
			sys.LLMBaseURL = legacy.LLMBaseURL
			sys.LLMModel = legacy.LLMModel
			sys.Voice.ASREngine = legacy.Voice.ASREngine
			sys.Voice.ASRBaseURL = legacy.Voice.ASRBaseURL
			sys.Voice.ASRModel = legacy.Voice.ASRModel
			sys.Voice.TTSEngine = legacy.Voice.TTSEngine
			sys.Voice.TTSBaseURL = legacy.Voice.TTSBaseURL
			sys.Voice.TTSModel = legacy.Voice.TTSModel
			sys.Voice.TTSVoice = legacy.Voice.TTSVoice
			sys.Voice.TTSRefAudio = legacy.Voice.TTSRefAudio
			sys.Voice.TTSEmotion = legacy.Voice.TTSEmotion
			sys.Realtime.Engine = legacy.Realtime.Engine
			sys.Realtime.RealtimeURL = legacy.Realtime.RealtimeURL
			sys.Realtime.RealtimeModel = legacy.Realtime.RealtimeModel
			sys.Realtime.RealtimeVoice = legacy.Realtime.RealtimeVoice
			if k := s.decryptUserSecret("local-admin", "llm", legacy.LLMKeyEnc); k != "" {
				if enc, eErr := s.encryptUserSecret(systemConfigUserID, "llm", k); eErr == nil {
					sys.LLMKeyEnc = enc
				}
			}
			if k := s.decryptUserSecret("local-admin", "asr", legacy.Voice.ASRKeyEnc); k != "" {
				if enc, eErr := s.encryptUserSecret(systemConfigUserID, "asr", k); eErr == nil {
					sys.Voice.ASRKeyEnc = enc
				}
			}
			if k := s.decryptUserSecret("local-admin", "tts", legacy.Voice.TTSKeyEnc); k != "" {
				if enc, eErr := s.encryptUserSecret(systemConfigUserID, "tts", k); eErr == nil {
					sys.Voice.TTSKeyEnc = enc
				}
			}
			if k := s.decryptUserSecret("local-admin", "realtime", legacy.Realtime.RealtimeKeyEnc); k != "" {
				if enc, eErr := s.encryptUserSecret(systemConfigUserID, "realtime", k); eErr == nil {
					sys.Realtime.RealtimeKeyEnc = enc
				}
			}
			s.state.SystemConfig = sys
		}
	}
	return nil
}

func (s *Service) saveStateLocked() error {
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func ensureConfigDefaults(cfg *AgentConfig) {
	if cfg.PersonaName == "" {
		cfg.PersonaName = "花花"
	}
	if cfg.BrainMode == "" {
		cfg.BrainMode = BrainModeAuto
	}
	if cfg.Voice.ASREngine == "" {
		cfg.Voice.ASREngine = ASREngineAuto
	}
	if cfg.Voice.TTSEngine == "" {
		cfg.Voice.TTSEngine = TTSEngineAuto
	}
	if cfg.Voice.TTSSpeed <= 0 {
		cfg.Voice.TTSSpeed = 1.0
	}
	if cfg.Realtime.Engine == "" {
		cfg.Realtime.Engine = RealtimeEngineCascaded
	}
	if cfg.Realtime.VADThreshold <= 0 {
		cfg.Realtime.VADThreshold = 0.022
	}
	if cfg.Realtime.SilenceDurationMs <= 0 {
		cfg.Realtime.SilenceDurationMs = 650
	}
	if len(cfg.Realtime.WakeWords) == 0 {
		cfg.Realtime.WakeWords = []string{"花花", "小花", "花花助手"}
	}
}

func (s *Service) getOrCreateSystemConfigLocked() *AgentConfig {
	if s.state.SystemConfig == nil {
		s.state.SystemConfig = defaultConfigForUser(systemConfigUserID)
	}
	s.state.SystemConfig.UserID = systemConfigUserID
	ensureConfigDefaults(s.state.SystemConfig)
	return s.state.SystemConfig
}

func (s *Service) getOrCreateConfigLocked(userID string) *AgentConfig {
	uid := normalizeUserID(userID)
	if uid == systemConfigUserID {
		return s.getOrCreateSystemConfigLocked()
	}
	cfg, ok := s.state.Configs[uid]
	if !ok || cfg == nil {
		cfg = defaultConfigForUser(uid)
		s.state.Configs[uid] = cfg
	}
	ensureConfigDefaults(cfg)
	return cfg
}

// effectiveRuntimeConfigLocked resolves the active configuration for a user:
// Upstream LLM, ASR, TTS, and Realtime settings & encrypted keys ALWAYS come from SystemConfig,
// overlaid with the user's harmless UX preferences (persona, prompt, auto-jump, auto-speak, TTS rate, wake words).
func (s *Service) effectiveRuntimeConfigLocked(userID string) AgentConfig {
	sys := s.getOrCreateSystemConfigLocked()
	uid := normalizeUserID(userID)
	if uid == systemConfigUserID {
		cp := *sys
		cp.Realtime.WakeWords = append([]string(nil), sys.Realtime.WakeWords...)
		return cp
	}
	userCfg := s.getOrCreateConfigLocked(uid)
	eff := *sys
	eff.UserID = uid
	eff.PersonaName = userCfg.PersonaName
	eff.PersonaStyle = userCfg.PersonaStyle
	eff.CustomPrompt = userCfg.CustomPrompt
	eff.AutoOpenTool = userCfg.AutoOpenTool
	if strings.TrimSpace(userCfg.Voice.ASRLanguage) != "" {
		eff.Voice.ASRLanguage = userCfg.Voice.ASRLanguage
	}
	if userCfg.Voice.TTSSpeed > 0 {
		eff.Voice.TTSSpeed = userCfg.Voice.TTSSpeed
	}
	eff.Voice.AutoSpeak = userCfg.Voice.AutoSpeak
	eff.Realtime.WakeWordEnabled = userCfg.Realtime.WakeWordEnabled
	eff.Realtime.WakeWords = append([]string(nil), userCfg.Realtime.WakeWords...)
	eff.Realtime.BargeInEnabled = userCfg.Realtime.BargeInEnabled
	if userCfg.Realtime.VADThreshold > 0 {
		eff.Realtime.VADThreshold = userCfg.Realtime.VADThreshold
	}
	if userCfg.Realtime.SilenceDurationMs > 0 {
		eff.Realtime.SilenceDurationMs = userCfg.Realtime.SilenceDurationMs
	}
	if userCfg.UpdatedAt.After(eff.UpdatedAt) {
		eff.UpdatedAt = userCfg.UpdatedAt
	}
	return eff
}

// GetConfigView returns the caller's effective Pet Agent config, stripping upstream URLs & masked keys for non-admins.
func (s *Service) GetConfigView(actor Actor) AgentConfigPublicView {
	s.mu.Lock()
	cfgCopy := s.effectiveRuntimeConfigLocked(actor.UserID)
	s.mu.Unlock()
	return s.toPublicConfigView(actor, &cfgCopy, actor.IsAdmin)
}

// GetSystemConfigView returns the official system-wide AI & Voice Gateway configuration view.
func (s *Service) GetSystemConfigView(includeAdminFields bool) AgentConfigPublicView {
	s.mu.Lock()
	cfgCopy := *s.getOrCreateSystemConfigLocked()
	s.mu.Unlock()
	sysActor := Actor{UserID: systemConfigUserID, Role: "admin", IsAdmin: includeAdminFields}
	return s.toPublicConfigView(sysActor, &cfgCopy, includeAdminFields)
}

func (s *Service) toPublicConfigView(actor Actor, cfg *AgentConfig, includeAdminFields bool) AgentConfigPublicView {
	llmPlain := s.decryptUserSecret(systemConfigUserID, "llm", cfg.LLMKeyEnc)
	asrPlain := s.decryptUserSecret(systemConfigUserID, "asr", cfg.Voice.ASRKeyEnc)
	ttsPlain := s.decryptUserSecret(systemConfigUserID, "tts", cfg.Voice.TTSKeyEnc)
	rtPlain := s.decryptUserSecret(systemConfigUserID, "realtime", cfg.Realtime.RealtimeKeyEnc)

	voiceClean := cfg.Voice
	voiceClean.ASRKeyEnc = ""
	voiceClean.TTSKeyEnc = ""
	voiceClean.AutoSpeakReply = voiceClean.AutoSpeak
	voiceClean.TTSRate = voiceClean.TTSSpeed

	rtClean := cfg.Realtime
	rtClean.RealtimeKeyEnc = ""

	_, summary := s.resolveLLMDriverEndpoint(actor, cfg)

	view := AgentConfigPublicView{
		UserID:             cfg.UserID,
		PersonaName:        cfg.PersonaName,
		PersonaStyle:       cfg.PersonaStyle,
		CustomPrompt:       cfg.CustomPrompt,
		SystemPrompt:       cfg.CustomPrompt,
		AutoOpenTool:       cfg.AutoOpenTool,
		AutoJumpOnFinish:   cfg.AutoOpenTool,
		BrainMode:          cfg.BrainMode,
		YingceChannelID:    cfg.YingceChannelID,
		LLMProvider:        cfg.LLMProvider,
		LLMBaseURL:         cfg.LLMBaseURL,
		LLMModel:           cfg.LLMModel,
		HasLLMKey:          llmPlain != "",
		MaskedLLMKey:       maskSecret(llmPlain),
		HasASRKey:          asrPlain != "",
		MaskedASRKey:       maskSecret(asrPlain),
		HasTTSKey:          ttsPlain != "",
		MaskedTTSKey:       maskSecret(ttsPlain),
		HasRealtimeKey:     rtPlain != "",
		MaskedRealtimeKey:  maskSecret(rtPlain),
		Voice:              voiceClean,
		Realtime:           rtClean,
		ActiveBrainSummary: summary,
		UpdatedAt:          cfg.UpdatedAt,
	}

	if !includeAdminFields {
		view.YingceChannelID = ""
		view.LLMBaseURL = ""
		view.MaskedLLMKey = ""
		view.MaskedASRKey = ""
		view.MaskedTTSKey = ""
		view.MaskedRealtimeKey = ""
		view.Voice.ASRBaseURL = ""
		view.Voice.TTSBaseURL = ""
		view.Voice.TTSRefAudio = ""
		view.Realtime.RealtimeURL = ""
	}
	return view
}

func normalizeConfigUpdateInput(in AgentConfigUpdateInput) AgentConfigUpdateInput {
	if in.CustomPrompt == nil && in.SystemPrompt != nil {
		in.CustomPrompt = in.SystemPrompt
	}
	if in.AutoOpenTool == nil && in.AutoJumpOnFinish != nil {
		in.AutoOpenTool = in.AutoJumpOnFinish
	}
	if in.Voice != nil {
		v := in.Voice
		if in.ASREngine == nil && v.ASREngine != nil {
			in.ASREngine = v.ASREngine
		}
		if in.ASRBaseURL == nil && v.ASRBaseURL != nil {
			in.ASRBaseURL = v.ASRBaseURL
		}
		if in.ASRModel == nil && v.ASRModel != nil {
			in.ASRModel = v.ASRModel
		}
		if in.ASRLanguage == nil && v.ASRLanguage != nil {
			in.ASRLanguage = v.ASRLanguage
		}
		if in.ASRAPIKey == nil && v.ASRAPIKey != nil {
			in.ASRAPIKey = v.ASRAPIKey
		}
		if in.TTSEngine == nil && v.TTSEngine != nil {
			in.TTSEngine = v.TTSEngine
		}
		if in.TTSBaseURL == nil && v.TTSBaseURL != nil {
			in.TTSBaseURL = v.TTSBaseURL
		}
		if in.TTSModel == nil && v.TTSModel != nil {
			in.TTSModel = v.TTSModel
		}
		if in.TTSVoice == nil && v.TTSVoice != nil {
			in.TTSVoice = v.TTSVoice
		}
		if in.TTSSpeed == nil && v.TTSSpeed != nil {
			in.TTSSpeed = v.TTSSpeed
		}
		if in.TTSRate == nil && v.TTSRate != nil {
			in.TTSRate = v.TTSRate
		}
		if in.TTSRefAudio == nil && v.TTSRefAudio != nil {
			in.TTSRefAudio = v.TTSRefAudio
		}
		if in.TTSEmotion == nil && v.TTSEmotion != nil {
			in.TTSEmotion = v.TTSEmotion
		}
		if in.TTSAPIKey == nil && v.TTSAPIKey != nil {
			in.TTSAPIKey = v.TTSAPIKey
		}
		if in.AutoSpeak == nil && v.AutoSpeak != nil {
			in.AutoSpeak = v.AutoSpeak
		}
		if in.AutoSpeakReply == nil && v.AutoSpeakReply != nil {
			in.AutoSpeakReply = v.AutoSpeakReply
		}
	}
	if in.TTSSpeed == nil && in.TTSRate != nil {
		in.TTSSpeed = in.TTSRate
	}
	if in.AutoSpeak == nil && in.AutoSpeakReply != nil {
		in.AutoSpeak = in.AutoSpeakReply
	}
	if in.Realtime != nil {
		rt := in.Realtime
		if in.RealtimeEngine == nil {
			if rt.RealtimeEngine != nil {
				in.RealtimeEngine = rt.RealtimeEngine
			} else if rt.Engine != nil {
				in.RealtimeEngine = rt.Engine
			}
		}
		if in.RealtimeURL == nil && rt.RealtimeURL != nil {
			in.RealtimeURL = rt.RealtimeURL
		}
		if in.RealtimeModel == nil && rt.RealtimeModel != nil {
			in.RealtimeModel = rt.RealtimeModel
		}
		if in.RealtimeVoice == nil && rt.RealtimeVoice != nil {
			in.RealtimeVoice = rt.RealtimeVoice
		}
		if in.RealtimeAPIKey == nil && rt.RealtimeAPIKey != nil {
			in.RealtimeAPIKey = rt.RealtimeAPIKey
		}
		if in.WakeWordEnabled == nil && rt.WakeWordEnabled != nil {
			in.WakeWordEnabled = rt.WakeWordEnabled
		}
		if in.WakeWords == nil && rt.WakeWords != nil {
			in.WakeWords = rt.WakeWords
		}
		if in.BargeInEnabled == nil && rt.BargeInEnabled != nil {
			in.BargeInEnabled = rt.BargeInEnabled
		}
		if in.VADThreshold == nil && rt.VADThreshold != nil {
			in.VADThreshold = rt.VADThreshold
		}
		if in.SilenceDurationMs == nil && rt.SilenceDurationMs != nil {
			in.SilenceDurationMs = rt.SilenceDurationMs
		}
	}
	if in.RealtimeEngine == nil && in.Engine != nil {
		in.RealtimeEngine = in.Engine
	}
	return in
}

func applyUXPreferencesLocked(cfg *AgentConfig, in AgentConfigUpdateInput) {
	if in.PersonaName != nil {
		name := strings.TrimSpace(*in.PersonaName)
		if name == "" {
			name = "花花"
		}
		cfg.PersonaName = name
	}
	if in.PersonaStyle != nil {
		cfg.PersonaStyle = strings.TrimSpace(*in.PersonaStyle)
	}
	if in.CustomPrompt != nil {
		cfg.CustomPrompt = strings.TrimSpace(*in.CustomPrompt)
	}
	if in.AutoOpenTool != nil {
		cfg.AutoOpenTool = *in.AutoOpenTool
	}
	if in.ASRLanguage != nil {
		cfg.Voice.ASRLanguage = strings.TrimSpace(*in.ASRLanguage)
	}
	if in.TTSSpeed != nil {
		sp := *in.TTSSpeed
		if sp < 0.5 {
			sp = 0.5
		}
		if sp > 2.0 {
			sp = 2.0
		}
		cfg.Voice.TTSSpeed = sp
	}
	if in.AutoSpeak != nil {
		cfg.Voice.AutoSpeak = *in.AutoSpeak
	}
	if in.WakeWordEnabled != nil {
		cfg.Realtime.WakeWordEnabled = *in.WakeWordEnabled
	}
	if in.WakeWords != nil {
		cleaned := make([]string, 0, len(*in.WakeWords))
		for _, w := range *in.WakeWords {
			if tw := strings.TrimSpace(w); tw != "" {
				cleaned = append(cleaned, tw)
			}
		}
		if len(cleaned) == 0 {
			cleaned = []string{"花花"}
		}
		cfg.Realtime.WakeWords = cleaned
	}
	if in.BargeInEnabled != nil {
		cfg.Realtime.BargeInEnabled = *in.BargeInEnabled
	}
	if in.VADThreshold != nil {
		vt := *in.VADThreshold
		if vt < 0.004 {
			vt = 0.004
		}
		if vt > 0.25 {
			vt = 0.25
		}
		cfg.Realtime.VADThreshold = vt
	}
	if in.SilenceDurationMs != nil {
		sd := *in.SilenceDurationMs
		if sd < 250 {
			sd = 250
		}
		if sd > 3000 {
			sd = 3000
		}
		cfg.Realtime.SilenceDurationMs = sd
	}
}

func (s *Service) applySystemGatewayFieldsLocked(sys *AgentConfig, in AgentConfigUpdateInput) error {
	if in.BrainMode != nil {
		bm := strings.ToLower(strings.TrimSpace(*in.BrainMode))
		switch bm {
		case BrainModeAuto, BrainModeYingceChannel, BrainModeCustomLLM, BrainModeBuiltin:
			sys.BrainMode = bm
		default:
			return fmt.Errorf("不支持的大脑模式: %s", bm)
		}
	}
	if in.YingceChannelID != nil {
		sys.YingceChannelID = strings.TrimSpace(*in.YingceChannelID)
	}
	if in.LLMProvider != nil {
		sys.LLMProvider = strings.ToLower(strings.TrimSpace(*in.LLMProvider))
	}
	if in.LLMBaseURL != nil {
		sys.LLMBaseURL = strings.TrimSpace(*in.LLMBaseURL)
	}
	if in.LLMModel != nil {
		sys.LLMModel = strings.TrimSpace(*in.LLMModel)
	}
	if in.LLMAPIKey != nil {
		enc, err := s.encryptUserSecret(systemConfigUserID, "llm", *in.LLMAPIKey)
		if err != nil {
			return err
		}
		sys.LLMKeyEnc = enc
	}

	if in.ASREngine != nil {
		sys.Voice.ASREngine = strings.ToLower(strings.TrimSpace(*in.ASREngine))
	}
	if in.ASRBaseURL != nil {
		sys.Voice.ASRBaseURL = strings.TrimSpace(*in.ASRBaseURL)
	}
	if in.ASRModel != nil {
		sys.Voice.ASRModel = strings.TrimSpace(*in.ASRModel)
	}
	if in.ASRAPIKey != nil {
		enc, err := s.encryptUserSecret(systemConfigUserID, "asr", *in.ASRAPIKey)
		if err != nil {
			return err
		}
		sys.Voice.ASRKeyEnc = enc
	}

	if in.TTSEngine != nil {
		sys.Voice.TTSEngine = strings.ToLower(strings.TrimSpace(*in.TTSEngine))
	}
	if in.TTSBaseURL != nil {
		sys.Voice.TTSBaseURL = strings.TrimSpace(*in.TTSBaseURL)
	}
	if in.TTSModel != nil {
		sys.Voice.TTSModel = strings.TrimSpace(*in.TTSModel)
	}
	if in.TTSVoice != nil {
		sys.Voice.TTSVoice = strings.TrimSpace(*in.TTSVoice)
	}
	if in.TTSRefAudio != nil {
		sys.Voice.TTSRefAudio = strings.TrimSpace(*in.TTSRefAudio)
	}
	if in.TTSEmotion != nil {
		sys.Voice.TTSEmotion = strings.TrimSpace(*in.TTSEmotion)
	}
	if in.TTSAPIKey != nil {
		enc, err := s.encryptUserSecret(systemConfigUserID, "tts", *in.TTSAPIKey)
		if err != nil {
			return err
		}
		sys.Voice.TTSKeyEnc = enc
	}

	if in.RealtimeEngine != nil {
		re := strings.ToLower(strings.TrimSpace(*in.RealtimeEngine))
		if re == RealtimeEngineOpenAI {
			sys.Realtime.Engine = RealtimeEngineOpenAI
		} else {
			sys.Realtime.Engine = RealtimeEngineCascaded
		}
	}
	if in.RealtimeURL != nil {
		sys.Realtime.RealtimeURL = strings.TrimSpace(*in.RealtimeURL)
	}
	if in.RealtimeModel != nil {
		sys.Realtime.RealtimeModel = strings.TrimSpace(*in.RealtimeModel)
	}
	if in.RealtimeVoice != nil {
		sys.Realtime.RealtimeVoice = strings.TrimSpace(*in.RealtimeVoice)
	}
	if in.RealtimeAPIKey != nil {
		enc, err := s.encryptUserSecret(systemConfigUserID, "realtime", *in.RealtimeAPIKey)
		if err != nil {
			return err
		}
		sys.Realtime.RealtimeKeyEnc = enc
	}
	sys.UpdatedAt = time.Now().UTC()
	return nil
}

// UpdateConfig updates per-user Pet Agent UX configuration; non-admins cannot modify system upstream URLs or API keys.
func (s *Service) UpdateConfig(actor Actor, in AgentConfigUpdateInput) (AgentConfigPublicView, error) {
	in = normalizeConfigUpdateInput(in)
	s.mu.Lock()
	cfg := s.getOrCreateConfigLocked(actor.UserID)
	applyUXPreferencesLocked(cfg, in)
	cfg.UpdatedAt = time.Now().UTC()

	if actor.IsAdmin {
		sys := s.getOrCreateSystemConfigLocked()
		if err := s.applySystemGatewayFieldsLocked(sys, in); err != nil {
			s.mu.Unlock()
			return AgentConfigPublicView{}, err
		}
	}

	effCopy := s.effectiveRuntimeConfigLocked(actor.UserID)
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return AgentConfigPublicView{}, err
	}
	s.mu.Unlock()
	return s.toPublicConfigView(actor, &effCopy, actor.IsAdmin), nil
}

// UpdateSystemConfig updates and persists the official system-wide AI & Voice Gateway configuration.
func (s *Service) UpdateSystemConfig(in AgentConfigUpdateInput) (AgentConfigPublicView, error) {
	in = normalizeConfigUpdateInput(in)
	s.mu.Lock()
	sys := s.getOrCreateSystemConfigLocked()
	applyUXPreferencesLocked(sys, in)
	if err := s.applySystemGatewayFieldsLocked(sys, in); err != nil {
		s.mu.Unlock()
		return AgentConfigPublicView{}, err
	}
	sysCopy := *sys
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return AgentConfigPublicView{}, err
	}
	s.mu.Unlock()
	sysActor := Actor{UserID: systemConfigUserID, Role: "admin", IsAdmin: true}
	return s.toPublicConfigView(sysActor, &sysCopy, true), nil
}

func (s *Service) reservePetSceneCredits(userID, scene string) (*membership.BillingReservation, error) {
	if s.deps.Membership == nil {
		return nil, nil
	}
	if s.deps.Membership.GetScenePrice(scene) <= 0 {
		return nil, nil
	}
	return s.deps.Membership.ReserveForApp("desktop-pet", normalizeUserID(userID), "", scene, "", 0, false)
}

func (s *Service) settlePetCredits(ctx context.Context, res *membership.BillingReservation) {
	if s.deps.Membership == nil || res == nil || res.ID == "" {
		return
	}
	_, _, _ = s.deps.Membership.SettleReservationWithContext(ctx, res.ID, res.ReservedMicros)
}

func (s *Service) refundPetCredits(ctx context.Context, res *membership.BillingReservation, reason string) {
	if s.deps.Membership == nil || res == nil || res.ID == "" {
		return
	}
	_, _, _ = s.deps.Membership.RefundReservationWithContext(ctx, res.ID, reason)
}

// ListTools returns all registered AgentToolSpec definitions covering all 45 catalog tools.
func (s *Service) ListTools() []AgentToolSpec {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AgentToolSpec, len(s.tools))
	copy(out, s.tools)
	return out
}

// ExecuteTool runs a specific AgentToolSpec directly by name.
func (s *Service) ExecuteTool(ctx context.Context, actor Actor, toolName string, args map[string]any) (*ToolExecutionOutput, error) {
	s.mu.RLock()
	spec, ok := s.toolMap[strings.TrimSpace(toolName)]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("未知的桌宠智能体工具: %s", toolName)
	}
	if args == nil {
		args = map[string]any{}
	}
	started := time.Now()
	out, err := spec.Execute(ctx, actor, args)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return &ToolExecutionOutput{
			OK:            false,
			ToolName:      spec.Name,
			CatalogToolID: firstOrEmpty(spec.CatalogToolIDs),
			Summary:       "执行失败: " + err.Error(),
			Error:         err.Error(),
			DurationMs:    elapsed,
		}, err
	}
	if out == nil {
		out = &ToolExecutionOutput{OK: true}
	}
	out.ToolName = spec.Name
	if out.CatalogToolID == "" {
		out.CatalogToolID = firstOrEmpty(spec.CatalogToolIDs)
	}
	out.DurationMs = elapsed
	return out, nil
}

func firstOrEmpty(items []string) string {
	if len(items) > 0 {
		return items[0]
	}
	return ""
}

// ============================================================================
// Session Management
// ============================================================================

func (s *Service) ListSessions(userID string) []*ChatSession {
	s.mu.RLock()
	defer s.mu.RUnlock()
	uid := normalizeUserID(userID)
	list := s.state.Sessions[uid]
	out := make([]*ChatSession, 0, len(list))
	for _, sess := range list {
		if sess == nil {
			continue
		}
		cp := *sess
		cp.Messages = append([]ChatMessage(nil), sess.Messages...)
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) GetOrCreateSession(userID, sessionID, titleHint string) *ChatSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSessionLocked(userID, sessionID, titleHint)
	cp := *sess
	cp.Messages = append([]ChatMessage(nil), sess.Messages...)
	return &cp
}

func (s *Service) getOrCreateSessionLocked(userID, sessionID, titleHint string) *ChatSession {
	uid := normalizeUserID(userID)
	sid := strings.TrimSpace(sessionID)
	for _, existing := range s.state.Sessions[uid] {
		if existing != nil && existing.ID == sid {
			return existing
		}
	}
	if sid == "" && len(s.state.Sessions[uid]) > 0 {
		// Return most recently updated session if none specified
		latest := s.state.Sessions[uid][0]
		for _, item := range s.state.Sessions[uid] {
			if item != nil && item.UpdatedAt.After(latest.UpdatedAt) {
				latest = item
			}
		}
		if latest != nil {
			return latest
		}
	}
	if sid == "" {
		sid = newShortID("petsess")
	}
	title := strings.TrimSpace(titleHint)
	if title == "" {
		title = "花花桌宠助手对话"
	}
	if len([]rune(title)) > 26 {
		title = string([]rune(title)[:26]) + "…"
	}
	now := time.Now().UTC()
	created := &ChatSession{
		ID:        sid,
		UserID:    uid,
		Title:     title,
		Messages:  []ChatMessage{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.state.Sessions[uid] = append(s.state.Sessions[uid], created)
	_ = s.saveStateLocked()
	return created
}

func (s *Service) CreateNewSession(userID, title string) *ChatSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	uid := normalizeUserID(userID)
	t := strings.TrimSpace(title)
	if t == "" {
		t = "新任务对话 " + time.Now().Format("15:04")
	}
	now := time.Now().UTC()
	sess := &ChatSession{
		ID:        newShortID("petsess"),
		UserID:    uid,
		Title:     t,
		Messages:  []ChatMessage{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.state.Sessions[uid] = append([]*ChatSession{sess}, s.state.Sessions[uid]...)
	if len(s.state.Sessions[uid]) > 30 {
		s.state.Sessions[uid] = s.state.Sessions[uid][:30]
	}
	_ = s.saveStateLocked()
	cp := *sess
	return &cp
}

func (s *Service) DeleteSession(userID, sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	uid := normalizeUserID(userID)
	list := s.state.Sessions[uid]
	filtered := make([]*ChatSession, 0, len(list))
	removed := false
	for _, item := range list {
		if item != nil && item.ID == sessionID {
			removed = true
			continue
		}
		filtered = append(filtered, item)
	}
	if removed {
		s.state.Sessions[uid] = filtered
		_ = s.saveStateLocked()
	}
	return removed
}

func (s *Service) appendSessionTurn(userID, sessionID string, userMsg, assistantMsg ChatMessage) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSessionLocked(userID, sessionID, userMsg.Content)
	if (sess.Title == "花花桌宠助手对话" || strings.HasPrefix(sess.Title, "新任务对话")) && strings.TrimSpace(userMsg.Content) != "" {
		r := []rune(strings.TrimSpace(userMsg.Content))
		if len(r) > 24 {
			sess.Title = string(r[:24]) + "…"
		} else {
			sess.Title = string(r)
		}
	}
	sess.Messages = append(sess.Messages, userMsg, assistantMsg)
	if len(sess.Messages) > 80 {
		sess.Messages = sess.Messages[len(sess.Messages)-80:]
	}
	sess.UpdatedAt = time.Now().UTC()
	_ = s.saveStateLocked()
	return sess.ID
}

// ============================================================================
// In-Process Internal HTTP Dispatcher & Filesystem Media Scanner
// ============================================================================

// DispatchInternal invokes any core-engine REST route in-memory with the caller's authenticated Actor identity.
func (s *Service) DispatchInternal(ctx context.Context, actor Actor, method, path string, body any) (int, map[string]any, error) {
	s.mu.RLock()
	mux := s.internalMux
	wrap := s.reqWrapper
	s.mu.RUnlock()

	if mux == nil {
		return 0, nil, errors.New("internal mux not initialized")
	}

	var bodyReader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:18660"+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.RemoteAddr = "127.0.0.1:18660"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if actor.Token != "" {
		req.Header.Set("Authorization", "Bearer "+actor.Token)
	}
	if actor.MachineID != "" {
		req.Header.Set("X-Huahua-Machine-Id", actor.MachineID)
	}
	uid := normalizeUserID(actor.UserID)
	req.Header.Set("X-Huahua-User-Id", uid)

	studioAct := studio.Actor{
		UserID:      uid,
		Username:    actor.Username,
		DisplayName: actor.DisplayName,
		IsAdmin:     actor.IsAdmin || s.mode == "local",
	}
	req = req.WithContext(studio.WithActorContext(req.Context(), studioAct))
	if wrap != nil {
		req = wrap(req, actor)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	respBytes := rec.Body.Bytes()
	var parsed map[string]any
	if len(respBytes) > 0 {
		if uErr := json.Unmarshal(respBytes, &parsed); uErr != nil {
			parsed = map[string]any{"rawText": string(respBytes)}
		}
	}
	if parsed == nil {
		parsed = map[string]any{}
	}
	if rec.Code >= 400 {
		errMsg := strField(parsed, "error", strField(parsed, "message", fmt.Sprintf("HTTP %d", rec.Code)))
		return rec.Code, parsed, errors.New(errMsg)
	}
	return rec.Code, parsed, nil
}

// ScannedFolderAssets summarizes media, subtitle, script, and image files discovered at a user-supplied path.
type ScannedFolderAssets struct {
	RootPath      string   `json:"rootPath"`
	IsDir         bool     `json:"isDir"`
	VideoFiles    []string `json:"videoFiles"`
	AudioFiles    []string `json:"audioFiles"`
	SubtitleFiles []string `json:"subtitleFiles"`
	ScriptFiles   []string `json:"scriptFiles"`
	ImageFiles    []string `json:"imageFiles"`
	DraftDirs     []string `json:"draftDirs"`
}

var (
	videoExts    = map[string]bool{".mp4": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true, ".m4v": true, ".ts": true, ".flv": true}
	audioExts    = map[string]bool{".mp3": true, ".wav": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true}
	subtitleExts = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true}
	scriptExts   = map[string]bool{".txt": true, ".docx": true, ".md": true}
	imageExts    = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".bmp": true}
)

// ResolveAndScanPath resolves a file or directory path respecting SandboxResolver in server mode,
// and discovers all media/subtitle/script/image/Jianying-draft items sorted in natural episode order.
func (s *Service) ResolveAndScanPath(userID, rawPath string) (*ScannedFolderAssets, error) {
	cleaned := strings.Trim(strings.TrimSpace(rawPath), `"'`+"`")
	if cleaned == "" {
		return nil, errors.New("未提供文件或文件夹路径")
	}

	var absTarget string
	if s.deps.Editing != nil && s.deps.Editing.Sandbox() != nil {
		sb := s.deps.Editing.Sandbox()
		if sb.IsServerMode() {
			userRoot, err := sb.UserRoot(normalizeUserID(userID))
			if err != nil {
				return nil, err
			}
			candidate := filepath.Clean(filepath.Join(userRoot, cleaned))
			rel, rErr := filepath.Rel(userRoot, candidate)
			if rErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, errors.New("多租户安全沙箱拦截：禁止访问工作区以外的路径")
			}
			absTarget = candidate
		} else {
			if filepath.IsAbs(cleaned) {
				absTarget = filepath.Clean(cleaned)
			} else if info, stErr := os.Stat(cleaned); stErr == nil && info != nil {
				absTarget, _ = filepath.Abs(cleaned)
			} else if userRoot, uErr := sb.UserRoot(normalizeUserID(userID)); uErr == nil {
				sbCandidate := filepath.Join(userRoot, cleaned)
				if _, stErr2 := os.Stat(sbCandidate); stErr2 == nil {
					absTarget = sbCandidate
				} else {
					absTarget, _ = filepath.Abs(cleaned)
				}
			}
		}
	} else {
		absTarget, _ = filepath.Abs(cleaned)
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, fmt.Errorf("找不到路径 %q: %w", cleaned, err)
	}

	out := &ScannedFolderAssets{
		RootPath: absTarget,
		IsDir:    info.IsDir(),
	}
	if !info.IsDir() {
		ext := strings.ToLower(filepath.Ext(absTarget))
		switch {
		case videoExts[ext]:
			out.VideoFiles = append(out.VideoFiles, absTarget)
		case audioExts[ext]:
			out.AudioFiles = append(out.AudioFiles, absTarget)
		case subtitleExts[ext]:
			out.SubtitleFiles = append(out.SubtitleFiles, absTarget)
		case scriptExts[ext]:
			out.ScriptFiles = append(out.ScriptFiles, absTarget)
		case imageExts[ext]:
			out.ImageFiles = append(out.ImageFiles, absTarget)
		}
		return out, nil
	}

	// Check if absTarget itself is a Jianying draft folder
	if isJianyingDraftDir(absTarget) {
		out.DraftDirs = append(out.DraftDirs, absTarget)
	}

	entries, err := os.ReadDir(absTarget)
	if err != nil {
		return nil, err
	}
	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(absTarget, name)
		isDir := ent.IsDir()
		if !isDir && ent.Type()&os.ModeSymlink != 0 {
			if st, stErr := os.Stat(full); stErr == nil && st.IsDir() {
				isDir = true
			}
		}
		if isDir {
			if isJianyingDraftDir(full) {
				out.DraftDirs = append(out.DraftDirs, full)
				continue
			}
			// Also scan 1 level deeper for nested episode folders
			subEntries, subErr := os.ReadDir(full)
			if subErr == nil {
				for _, sub := range subEntries {
					if strings.HasPrefix(sub.Name(), ".") {
						continue
					}
					subFull := filepath.Join(full, sub.Name())
					subIsDir := sub.IsDir()
					if !subIsDir && sub.Type()&os.ModeSymlink != 0 {
						if st, stErr := os.Stat(subFull); stErr == nil && st.IsDir() {
							subIsDir = true
						}
					}
					if subIsDir {
						if isJianyingDraftDir(subFull) {
							out.DraftDirs = append(out.DraftDirs, subFull)
						}
						continue
					}
					classifyFile(subFull, out)
				}
			}
			continue
		}
		classifyFile(full, out)
	}

	naturalSortPaths(out.VideoFiles)
	naturalSortPaths(out.AudioFiles)
	naturalSortPaths(out.SubtitleFiles)
	naturalSortPaths(out.ScriptFiles)
	naturalSortPaths(out.ImageFiles)
	naturalSortPaths(out.DraftDirs)
	return out, nil
}

func isJianyingDraftDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "draft_content.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "draft_info.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "draft_meta_info.json")); err == nil {
		return true
	}
	return false
}

func classifyFile(full string, out *ScannedFolderAssets) {
	ext := strings.ToLower(filepath.Ext(full))
	switch {
	case videoExts[ext]:
		out.VideoFiles = append(out.VideoFiles, full)
	case audioExts[ext]:
		out.AudioFiles = append(out.AudioFiles, full)
	case subtitleExts[ext]:
		out.SubtitleFiles = append(out.SubtitleFiles, full)
	case scriptExts[ext]:
		out.ScriptFiles = append(out.ScriptFiles, full)
	case imageExts[ext]:
		out.ImageFiles = append(out.ImageFiles, full)
	}
}

func naturalSortPaths(paths []string) {
	sort.Slice(paths, func(i, j int) bool {
		return naturalLess(filepath.Base(paths[i]), filepath.Base(paths[j]))
	})
}

func naturalLess(a, b string) bool {
	ra := []rune(strings.ToLower(a))
	rb := []rune(strings.ToLower(b))
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		if unicode.IsDigit(ra[ia]) && unicode.IsDigit(rb[ib]) {
			ja := ia
			for ja < len(ra) && unicode.IsDigit(ra[ja]) {
				ja++
			}
			jb := ib
			for jb < len(rb) && unicode.IsDigit(rb[jb]) {
				jb++
			}
			na, _ := strconv.ParseInt(string(ra[ia:ja]), 10, 64)
			nb, _ := strconv.ParseInt(string(rb[ib:jb]), 10, 64)
			if na != nb {
				return na < nb
			}
			ia, ib = ja, jb
			continue
		}
		if ra[ia] != rb[ib] {
			return ra[ia] < rb[ib]
		}
		ia++
		ib++
	}
	return len(ra) < len(rb)
}

// ============================================================================
// Parameter Extraction Helpers
// ============================================================================

func strArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			switch tv := v.(type) {
			case string:
				if s := strings.TrimSpace(tv); s != "" {
					return s
				}
			case float64:
				return strconv.FormatFloat(tv, 'f', -1, 64)
			case int:
				return strconv.Itoa(tv)
			}
		}
	}
	return ""
}

func strField(m map[string]any, key, def string) string {
	if m == nil {
		return def
	}
	if s := strArg(m, key); s != "" {
		return s
	}
	return def
}

func boolArg(args map[string]any, def bool, keys ...string) bool {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			switch tv := v.(type) {
			case bool:
				return tv
			case string:
				low := strings.ToLower(strings.TrimSpace(tv))
				if low == "true" || low == "1" || low == "yes" {
					return true
				}
				if low == "false" || low == "0" || low == "no" {
					return false
				}
			case float64:
				return tv != 0
			}
		}
	}
	return def
}

func floatArg(args map[string]any, def float64, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			switch tv := v.(type) {
			case float64:
				return tv
			case int:
				return float64(tv)
			case int64:
				return float64(tv)
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(tv), 64); err == nil {
					return f
				}
			}
		}
	}
	return def
}

func intArg(args map[string]any, def int, keys ...string) int {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			switch tv := v.(type) {
			case int:
				return tv
			case int64:
				return int(tv)
			case float64:
				return int(tv)
			case string:
				if n, err := strconv.Atoi(strings.TrimSpace(tv)); err == nil {
					return n
				}
			}
		}
	}
	return def
}

func strSliceArg(args map[string]any, keys ...string) []string {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			switch tv := v.(type) {
			case []string:
				return tv
			case []any:
				out := make([]string, 0, len(tv))
				for _, elem := range tv {
					if s, ok2 := elem.(string); ok2 && strings.TrimSpace(s) != "" {
						out = append(out, strings.TrimSpace(s))
					}
				}
				if len(out) > 0 {
					return out
				}
			case string:
				if strings.TrimSpace(tv) != "" {
					parts := strings.Split(tv, ",")
					out := make([]string, 0, len(parts))
					for _, p := range parts {
						if tp := strings.TrimSpace(p); tp != "" {
							out = append(out, tp)
						}
					}
					return out
				}
			}
		}
	}
	return nil
}

// DirectoryEntry represents a subdirectory or media root shown in the Pet Agent inline folder browser.
type DirectoryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// BrowseDirsResult returns navigable local directories and media file counts for the Pet Agent folder selector.
type BrowseDirsResult struct {
	OK            bool             `json:"ok"`
	CurrentPath   string           `json:"currentPath"`
	ParentPath    string           `json:"parentPath,omitempty"`
	QuickRoots    []DirectoryEntry `json:"quickRoots"`
	Directories   []DirectoryEntry `json:"directories"`
	VideoCount    int              `json:"videoCount"`
	AudioCount    int              `json:"audioCount"`
	SubtitleCount int              `json:"subtitleCount"`
	ScriptCount   int              `json:"scriptCount"`
	SampleFiles   []string         `json:"sampleFiles,omitempty"`
}

// BrowseLocalDirectories lists local directories and media counts so web/preview users can pick folders inline.
func (s *Service) BrowseLocalDirectories(actor Actor, rawPath string) (*BrowseDirsResult, error) {
	if s.mode == "server" && !actor.IsAdmin {
		return nil, errors.New("云端多租户模式下不支持直接浏览宿主机目录，请直接输入云盘或工作区相对路径")
	}

	var quickRoots []DirectoryEntry
	seenRoot := map[string]bool{}
	addRoot := func(label, p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() || seenRoot[abs] {
			return
		}
		seenRoot[abs] = true
		quickRoots = append(quickRoots, DirectoryEntry{Name: label, Path: abs})
	}

	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		addRoot("实测短剧素材库", filepath.Join(homeDir, "demo_media", "霸总归来_素材"))
		addRoot("实测媒体目录", filepath.Join(homeDir, "demo_media"))
		addRoot("用户主目录", homeDir)
		addRoot("桌面 Desktop", filepath.Join(homeDir, "Desktop"))
	}
	if wd, err := os.Getwd(); err == nil {
		addRoot("当前工作区", wd)
	}
	for _, drv := range []string{"C:\\", "D:\\", "E:\\", "F:\\", "G:\\"} {
		if info, err := os.Stat(drv); err == nil && info.IsDir() {
			addRoot("磁盘 "+drv, drv)
		}
	}

	target := strings.TrimSpace(rawPath)
	if target == "" {
		if len(quickRoots) > 0 {
			target = quickRoots[0].Path
		} else if homeDir != "" {
			target = homeDir
		} else {
			target = "."
		}
	}

	absTarget, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, fmt.Errorf("路径不存在或无法访问: %s", absTarget)
	}
	if !info.IsDir() {
		absTarget = filepath.Dir(absTarget)
	}

	entries, err := os.ReadDir(absTarget)
	if err != nil {
		return nil, fmt.Errorf("无法读取目录 %s: %w", absTarget, err)
	}

	out := &BrowseDirsResult{
		OK:          true,
		CurrentPath: absTarget,
		QuickRoots:  quickRoots,
		Directories: make([]DirectoryEntry, 0, 32),
	}
	parent := filepath.Dir(absTarget)
	if parent != "" && parent != absTarget {
		out.ParentPath = parent
	}

	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(absTarget, name)
		if ent.IsDir() {
			if len(out.Directories) < 80 {
				out.Directories = append(out.Directories, DirectoryEntry{
					Name: name,
					Path: full,
				})
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch {
		case videoExts[ext]:
			out.VideoCount++
			if len(out.SampleFiles) < 6 {
				out.SampleFiles = append(out.SampleFiles, name)
			}
		case audioExts[ext]:
			out.AudioCount++
			if len(out.SampleFiles) < 6 {
				out.SampleFiles = append(out.SampleFiles, name)
			}
		case subtitleExts[ext]:
			out.SubtitleCount++
			if len(out.SampleFiles) < 6 {
				out.SampleFiles = append(out.SampleFiles, name)
			}
		case scriptExts[ext]:
			out.ScriptCount++
			if len(out.SampleFiles) < 6 {
				out.SampleFiles = append(out.SampleFiles, name)
			}
		}
	}
	sort.Slice(out.Directories, func(i, j int) bool {
		return naturalLess(out.Directories[i].Name, out.Directories[j].Name)
	})
	return out, nil
}
