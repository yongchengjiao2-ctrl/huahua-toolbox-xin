package petagent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/ttsruntime"
)

const (
	defaultIndexTTS2URL = "http://127.0.0.1:7860"
	defaultVoxCPM2URL   = "http://127.0.0.1:8808"
)

// ProbeVoiceCapabilities inspects local TTS Gradio runtimes, local Whisper/FunASR/VAD, and cloud voice config.
func (s *Service) ProbeVoiceCapabilities(ctx context.Context, actor Actor) VoiceCapabilities {
	s.mu.Lock()
	cfg := s.effectiveRuntimeConfigLocked(actor.UserID)
	s.mu.Unlock()

	caps := VoiceCapabilities{
		IndexTTS2Endpoint: defaultIndexTTS2URL,
		VoxCPM2Endpoint:   defaultVoxCPM2URL,
		RealtimeEngine:    cfg.Realtime.Engine,
	}

	if s.deps.Editing != nil {
		env := s.deps.Editing.DiscoverEditingTools()
		caps.FFmpegAvailable = env.FFmpegAvailable
		caps.SileroVADAvailable = env.SpeechVAD.Available
		caps.LocalWhisperAvailable = env.RoughCut.WhisperReady
		caps.LocalFunASRAvailable = env.RoughCut.FunASRReady
	}
	if s.mode == "local" {
		caps.IndexTTS2Running = ttsruntime.ProbeLocalHTTPEndpoint(defaultIndexTTS2URL)
		caps.VoxCPM2Running = ttsruntime.ProbeLocalHTTPEndpoint(defaultVoxCPM2URL)
	}
	if s.deps.Creation != nil {
		caps.ClonedVoiceCount = len(s.deps.Creation.ListVoices(normalizeUserID(actor.UserID)))
	}

	asrKey := s.resolveASRKey(&cfg)
	ttsKey := s.resolveTTSKey(&cfg)
	rtKey := s.resolveRealtimeKey(actor, &cfg)

	caps.CloudASRConfigured = asrKey != ""
	caps.CloudTTSConfigured = ttsKey != ""
	caps.RealtimeConfigured = cfg.Realtime.Engine == RealtimeEngineCascaded || rtKey != ""

	switch {
	case caps.CloudASRConfigured:
		caps.RecommendedASR = ASREngineOpenAIWhisper
	case caps.LocalWhisperAvailable || caps.LocalFunASRAvailable:
		caps.RecommendedASR = ASREngineLocalWhisper
	default:
		caps.RecommendedASR = ASREngineBrowserSTT
	}

	switch {
	case caps.VoxCPM2Running:
		caps.RecommendedTTS = TTSEngineLocalVoxCPM2
	case caps.IndexTTS2Running:
		caps.RecommendedTTS = TTSEngineLocalIndexTTS2
	case caps.CloudTTSConfigured:
		caps.RecommendedTTS = TTSEngineOpenAITTS
	default:
		caps.RecommendedTTS = TTSEngineBrowserTTS
	}

	return caps
}

func (s *Service) resolveASRKey(cfg *AgentConfig) string {
	if k := s.decryptUserSecret(systemConfigUserID, "asr", cfg.Voice.ASRKeyEnc); k != "" {
		return k
	}
	if k := s.decryptUserSecret(systemConfigUserID, "llm", cfg.LLMKeyEnc); k != "" {
		return k
	}
	if s.mode == "local" {
		return strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	return ""
}

func (s *Service) resolveTTSKey(cfg *AgentConfig) string {
	if k := s.decryptUserSecret(systemConfigUserID, "tts", cfg.Voice.TTSKeyEnc); k != "" {
		return k
	}
	if k := s.decryptUserSecret(systemConfigUserID, "llm", cfg.LLMKeyEnc); k != "" {
		return k
	}
	if s.mode == "local" {
		return strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	return ""
}

func (s *Service) resolveRealtimeKey(actor Actor, cfg *AgentConfig) string {
	if k := s.decryptUserSecret(systemConfigUserID, "realtime", cfg.Realtime.RealtimeKeyEnc); k != "" {
		return k
	}
	if k := s.decryptUserSecret(systemConfigUserID, "llm", cfg.LLMKeyEnc); k != "" {
		return k
	}
	if s.deps.YingceChannels != nil && cfg.YingceChannelID != "" {
		if _, creds, err := s.deps.YingceChannels.ResolveForTask(normalizeUserID(actor.UserID), cfg.YingceChannelID, ""); err == nil {
			if k := chooseNonEmpty(creds["apiKey"], creds["api_key"]); k != "" {
				return k
			}
		}
	}
	if s.mode == "local" {
		return chooseNonEmpty(os.Getenv("OPENAI_API_KEY"), os.Getenv("DASHSCOPE_API_KEY"))
	}
	return ""
}

// TranscribeAudio converts recorded voice audio (WebM/WAV/MP3/PCM) into text via Cloud Whisper/SenseVoice or Local Whisper/FunASR.
func (s *Service) TranscribeAudio(ctx context.Context, actor Actor, in AudioTranscribeInput) (res *AudioTranscribeResult, retErr error) {
	if len(in.AudioBytes) == 0 {
		return nil, errors.New("未收到语音音频数据")
	}
	s.mu.Lock()
	cfg := s.effectiveRuntimeConfigLocked(actor.UserID)
	s.mu.Unlock()

	creditRes, rErr := s.reservePetSceneCredits(actor.UserID, "pet_voice_asr")
	if rErr != nil {
		return nil, rErr
	}
	defer func() {
		if retErr != nil || res == nil {
			reason := "pet_voice_asr_failed"
			if retErr != nil {
				reason += ": " + retErr.Error()
			}
			s.refundPetCredits(ctx, creditRes, reason)
		} else {
			s.settlePetCredits(ctx, creditRes)
		}
	}()

	engine := strings.ToLower(strings.TrimSpace(cfg.Voice.ASREngine))
	if engine == "" {
		engine = ASREngineAuto
	}
	lang := chooseNonEmpty(in.Language, cfg.Voice.ASRLanguage, "zh")
	if lang == "auto" {
		lang = ""
	}

	fileName := strings.TrimSpace(in.FileName)
	if fileName == "" {
		fileName = "speech.wav"
	}

	// Normalize raw audio to 16kHz mono WAV if FFmpeg is available and input isn't RIFF WAV
	wavBytes := in.AudioBytes
	if !bytes.HasPrefix(in.AudioBytes, []byte("RIFF")) && s.deps.Editing != nil {
		tc := s.deps.Editing.Toolchain()
		if tc.Available && tc.FFmpegPath != "" {
			if converted, cErr := transcodeAudioTo16kWAV(ctx, tc.FFmpegPath, in.AudioBytes, filepath.Ext(fileName)); cErr == nil && len(converted) > 44 {
				wavBytes = converted
				fileName = "speech.wav"
			}
		}
	}

	// 1. Cloud / OpenAI-Compatible Whisper / SenseVoice (/v1/audio/transcriptions)
	asrKey := s.resolveASRKey(&cfg)
	asrBase := chooseNonEmpty(cfg.Voice.ASRBaseURL, cfg.LLMBaseURL, "https://api.openai.com/v1")
	if engine == ASREngineOpenAIWhisper || (engine == ASREngineAuto && asrKey != "") {
		ep := normalizeAudioEndpoint(asrBase, "/audio/transcriptions")
		if vErr := s.validateUpstreamURL(ep, false); vErr == nil {
			model := chooseNonEmpty(cfg.Voice.ASRModel, "whisper-1")
			txt, cErr := s.callOpenAITranscriptions(ctx, ep, asrKey, model, lang, in.Prompt, fileName, wavBytes)
			if cErr == nil {
				return &AudioTranscribeResult{
					OK:             true,
					Text:           strings.TrimSpace(txt),
					Language:       lang,
					Engine:         "openai_whisper (" + model + ")",
					SpeechDetected: strings.TrimSpace(txt) != "",
				}, nil
			}
			if engine == ASREngineOpenAIWhisper {
				return nil, cErr
			}
		}
	}

	// 2. Local Offline Faster-Whisper / Whisper / FunASR via discovered editing Python runtime
	if (engine == ASREngineLocalWhisper || engine == ASREngineAuto) && s.deps.Editing != nil {
		env := s.deps.Editing.DiscoverEditingTools()
		if env.RoughCut.PythonExe != "" && (env.RoughCut.WhisperReady || env.RoughCut.FunASRReady) {
			txt, usedEng, lErr := runLocalPythonASR(ctx, env.RoughCut.PythonExe, env.RoughCut.ModelsDir, wavBytes, lang)
			if lErr == nil {
				return &AudioTranscribeResult{
					OK:             true,
					Text:           strings.TrimSpace(txt),
					Language:       lang,
					Engine:         usedEng,
					SpeechDetected: strings.TrimSpace(txt) != "",
				}, nil
			}
			if engine == ASREngineLocalWhisper {
				return nil, lErr
			}
		}
	}

	return nil, errors.New("未检测到可用的后端离线 Whisper 模型或云端语音识别 API Key；请直接使用内置浏览器/桌面壳流式语音识别，或在语音设置中填写 ASR API Key")
}

func (s *Service) callOpenAITranscriptions(ctx context.Context, endpoint, apiKey, model, language, prompt, fileName string, audioData []byte) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(audioData); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", model)
	if language != "" {
		_ = mw.WriteField("language", language)
	}
	if prompt != "" {
		_ = mw.WriteField("prompt", prompt)
	}
	_ = mw.WriteField("response_format", "json")
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := s.getHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if rErr != nil {
		return "", rErr
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("ASR HTTP %d: %s", resp.StatusCode, truncateRunes(string(raw), 180))
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return strings.TrimSpace(string(raw)), nil
	}
	return parsed.Text, nil
}

func runLocalPythonASR(ctx context.Context, pythonExe, modelsDir string, wavBytes []byte, lang string) (string, string, error) {
	tmpDir, err := os.MkdirTemp("", "hhpetasr-*")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmpDir)

	wavPath := filepath.Join(tmpDir, "input.wav")
	if err := os.WriteFile(wavPath, wavBytes, 0o600); err != nil {
		return "", "", err
	}

	pyScript := `
import sys, json, os
wav_path = sys.argv[1]
lang = sys.argv[2] if len(sys.argv) > 2 and sys.argv[2] else None
try:
    from faster_whisper import WhisperModel
    model_name = os.environ.get("HUAHUA_WHISPER_MODEL", "base")
    m = WhisperModel(model_name, device="auto", compute_type="int8")
    segs, _ = m.transcribe(wav_path, language=lang)
    text = "".join(s.text for s in segs).strip()
    print(json.dumps({"ok": True, "engine": "local_faster_whisper", "text": text}, ensure_ascii=False))
    sys.exit(0)
except Exception as e1:
    try:
        from funasr import AutoModel
        m = AutoModel(model="paraformer-zh")
        res = m.generate(input=wav_path)
        text = res[0].get("text", "") if res else ""
        print(json.dumps({"ok": True, "engine": "local_funasr", "text": text}, ensure_ascii=False))
        sys.exit(0)
    except Exception as e2:
        print(json.dumps({"ok": False, "error": f"{e1}; {e2}"}), file=sys.stderr)
        sys.exit(1)
`
	tctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, pythonExe, "-c", pyScript, wavPath, lang)
	if modelsDir != "" {
		cmd.Env = append(os.Environ(), "HF_HOME="+modelsDir)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("本地离线语音识别执行失败: %w", err)
	}
	var res struct {
		OK     bool   `json:"ok"`
		Engine string `json:"engine"`
		Text   string `json:"text"`
	}
	if jErr := json.Unmarshal(bytes.TrimSpace(out), &res); jErr != nil || !res.OK {
		return "", "", errors.New("解析本地语音识别结果失败")
	}
	return res.Text, res.Engine, nil
}

func transcodeAudioTo16kWAV(ctx context.Context, ffmpegPath string, raw []byte, ext string) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "hhtrans-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	if ext == "" {
		ext = ".webm"
	}
	inPath := filepath.Join(tmpDir, "in"+ext)
	outPath := filepath.Join(tmpDir, "out.wav")
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, ffmpegPath, "-y", "-i", inPath, "-ac", "1", "-ar", "16000", "-f", "wav", outPath)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(outPath)
}

// SynthesizeSpeech synthesizes spoken reply audio via Local Index-TTS2/VoxCPM2, Creation Voice, Cloud OpenAI/CosyVoice/Fish/ElevenLabs, or Browser fallback.
func (s *Service) SynthesizeSpeech(ctx context.Context, actor Actor, in SpeechSynthesizeInput) (res *SpeechSynthesizeResult, retErr error) {
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, errors.New("配音文本不能为空")
	}
	s.mu.Lock()
	cfg := s.effectiveRuntimeConfigLocked(actor.UserID)
	s.mu.Unlock()

	eng := strings.ToLower(strings.TrimSpace(chooseNonEmpty(in.Engine, cfg.Voice.TTSEngine, TTSEngineAuto)))
	voice := chooseNonEmpty(in.Voice, cfg.Voice.TTSVoice, "nova")
	speed := in.Speed
	if speed <= 0 {
		speed = cfg.Voice.TTSSpeed
	}
	if speed <= 0 {
		speed = 1.0
	}
	refPath := chooseNonEmpty(in.ReferencePath, cfg.Voice.TTSRefAudio)
	emo := chooseNonEmpty(in.EmotionText, cfg.Voice.TTSEmotion)

	if eng == TTSEngineBrowserTTS {
		return &SpeechSynthesizeResult{
			OK:                true,
			Engine:            TTSEngineBrowserTTS,
			MimeType:          "text/plain",
			FallbackWebSpeech: true,
			Text:              text,
		}, nil
	}

	creditRes, rErr := s.reservePetSceneCredits(actor.UserID, "pet_voice_tts")
	if rErr != nil {
		return nil, rErr
	}
	defer func() {
		if retErr != nil || res == nil || res.FallbackWebSpeech {
			reason := "pet_voice_tts_failed"
			if retErr != nil {
				reason += ": " + retErr.Error()
			} else if res != nil && res.FallbackWebSpeech {
				reason = "pet_voice_tts_fallback_web_speech"
			}
			s.refundPetCredits(ctx, creditRes, reason)
		} else {
			s.settlePetCredits(ctx, creditRes)
		}
	}()

	// 1. Local Large-Model Gradio TTS (Index-TTS2 :7860 / VoxCPM2 :8808)
	if s.mode == "local" && (eng == TTSEngineLocalIndexTTS2 || eng == TTSEngineLocalVoxCPM2 || eng == TTSEngineAuto) {
		gradioEng := ""
		endpoint := ""
		switch eng {
		case TTSEngineLocalIndexTTS2:
			gradioEng = ttsruntime.EngineTTS1
			endpoint = defaultIndexTTS2URL
		case TTSEngineLocalVoxCPM2:
			gradioEng = ttsruntime.EngineTTS2
			endpoint = defaultVoxCPM2URL
		case TTSEngineAuto:
			if ttsruntime.ProbeLocalHTTPEndpoint(defaultVoxCPM2URL) {
				gradioEng = ttsruntime.EngineTTS2
				endpoint = defaultVoxCPM2URL
			} else if ttsruntime.ProbeLocalHTTPEndpoint(defaultIndexTTS2URL) {
				gradioEng = ttsruntime.EngineTTS1
				endpoint = defaultIndexTTS2URL
			}
		}
		if gradioEng != "" {
			emoMode := 0
			if emo != "" {
				emoMode = 3
			}
			gRes, gErr := ttsruntime.SynthesizeGradio(ctx, ttsruntime.GradioSynthRequest{
				Engine:             gradioEng,
				Endpoint:           endpoint,
				Text:               text,
				ReferenceAudioPath: refPath,
				EmotionControlMode: emoMode,
				EmotionText:        emo,
				ControlInstruction: emo,
			}, filepath.Join(s.stateDir, "tts_work"))
			if gErr == nil && gRes != nil && len(gRes.AudioBytes) > 0 {
				b64 := base64.StdEncoding.EncodeToString(gRes.AudioBytes)
				mime := chooseNonEmpty(gRes.ContentType, "audio/wav")
				return &SpeechSynthesizeResult{
					OK:           true,
					Engine:       "local_" + gRes.Engine,
					MimeType:     mime,
					AudioBase64:  b64,
					AudioDataURI: "data:" + mime + ";base64," + b64,
					DurationSec:  gRes.DurationSec,
					SampleRate:   gRes.SampleRate,
					Text:         text,
				}, nil
			}
			if eng != TTSEngineAuto {
				return nil, fmt.Errorf("本地 %s 配音合成失败: %w", gradioEng, gErr)
			}
		}
	}

	// 2. Creation Cloned Voice Studio
	if eng == TTSEngineCreationVoice && s.deps.Creation != nil {
		batchRes, bErr := s.deps.Creation.SynthesizeTTSBatch(ctx, normalizeUserID(actor.UserID), creation.TTSSynthesizeRequest{
			Lines: []creation.TTSLineInput{{
				Character: cfg.PersonaName,
				VoiceID:   voice,
				Emotion:   emo,
				Speed:     speed,
				Text:      text,
			}},
			Prepaid: true, // 上面已经按「桌宠语音播报」冻结，不再按「云端配音合成」多扣一次
		})
		if bErr == nil && batchRes != nil && len(batchRes.Items) > 0 && batchRes.Items[0] != nil {
			rec := batchRes.Items[0]
			audioURL := rec.AudioURL
			if audioURL == "" {
				audioURL = "/api/v1/creation/tts/audio/" + rec.ID
			}
			return &SpeechSynthesizeResult{
				OK:          true,
				Engine:      TTSEngineCreationVoice,
				MimeType:    "audio/wav",
				AudioURL:    audioURL,
				DurationSec: rec.DurationSec,
				Text:        text,
			}, nil
		}
		return nil, bErr
	}

	ttsKey := s.resolveTTSKey(&cfg)
	ttsBase := chooseNonEmpty(cfg.Voice.TTSBaseURL, cfg.LLMBaseURL, "https://api.openai.com/v1")

	// 3. ElevenLabs Direct Adapter
	if eng == TTSEngineElevenLabs {
		if ttsKey == "" {
			return nil, errors.New("请先配置 ElevenLabs API Key")
		}
		voiceID := chooseNonEmpty(voice, "21m00Tcm4TlvDq8ikWAM")
		ep := strings.TrimRight(chooseNonEmpty(cfg.Voice.TTSBaseURL, "https://api.elevenlabs.io"), "/") + "/v1/text-to-speech/" + voiceID
		if err := s.validateUpstreamURL(ep, false); err != nil {
			return nil, err
		}
		rawReq, _ := json.Marshal(map[string]any{
			"text":     text,
			"model_id": chooseNonEmpty(cfg.Voice.TTSModel, "eleven_multilingual_v2"),
		})
		httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(rawReq))
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("xi-api-key", ttsKey)
		resp, err := s.getHTTPClient().Do(httpReq)
		if err != nil {
			return nil, err
		}
		audioBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("ElevenLabs HTTP %d: %s", resp.StatusCode, truncateRunes(string(audioBytes), 160))
		}
		b64 := base64.StdEncoding.EncodeToString(audioBytes)
		return &SpeechSynthesizeResult{
			OK:           true,
			Engine:       TTSEngineElevenLabs,
			MimeType:     "audio/mpeg",
			AudioBase64:  b64,
			AudioDataURI: "data:audio/mpeg;base64," + b64,
			Text:         text,
		}, nil
	}

	// 4. Fish Audio Direct Adapter
	if eng == TTSEngineFishAudio {
		if ttsKey == "" {
			return nil, errors.New("请先配置 Fish Audio API Key")
		}
		ep := strings.TrimRight(chooseNonEmpty(cfg.Voice.TTSBaseURL, "https://api.fish.audio"), "/") + "/v1/tts"
		if err := s.validateUpstreamURL(ep, false); err != nil {
			return nil, err
		}
		payload := map[string]any{"text": text, "format": "mp3"}
		if voice != "" && voice != "nova" {
			payload["reference_id"] = voice
		}
		rawReq, _ := json.Marshal(payload)
		httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(rawReq))
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Authorization", "Bearer "+ttsKey)
		resp, err := s.getHTTPClient().Do(httpReq)
		if err != nil {
			return nil, err
		}
		audioBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("FishAudio HTTP %d: %s", resp.StatusCode, truncateRunes(string(audioBytes), 160))
		}
		b64 := base64.StdEncoding.EncodeToString(audioBytes)
		return &SpeechSynthesizeResult{
			OK:           true,
			Engine:       TTSEngineFishAudio,
			MimeType:     "audio/mpeg",
			AudioBase64:  b64,
			AudioDataURI: "data:audio/mpeg;base64," + b64,
			Text:         text,
		}, nil
	}

	// 5. OpenAI-Compatible /v1/audio/speech (OpenAI, SiliconFlow CosyVoice2/FishSpeech, DashScope, NewAPI)
	if eng == TTSEngineOpenAITTS || (eng == TTSEngineAuto && ttsKey != "") {
		ep := normalizeAudioEndpoint(ttsBase, "/audio/speech")
		if vErr := s.validateUpstreamURL(ep, false); vErr == nil {
			model := chooseNonEmpty(cfg.Voice.TTSModel, "gpt-4o-mini-tts")
			rawReq, _ := json.Marshal(map[string]any{
				"model":           model,
				"input":           text,
				"voice":           voice,
				"speed":           speed,
				"response_format": "mp3",
			})
			httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(rawReq))
			if err == nil {
				httpReq.Header.Set("Content-Type", "application/json")
				if ttsKey != "" {
					httpReq.Header.Set("Authorization", "Bearer "+ttsKey)
				}
				resp, dErr := s.getHTTPClient().Do(httpReq)
				if dErr == nil {
					audioBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
					_ = resp.Body.Close()
					if resp.StatusCode < 400 && len(audioBytes) > 64 {
						mime := resp.Header.Get("Content-Type")
						if !strings.HasPrefix(mime, "audio/") {
							mime = "audio/mpeg"
						}
						b64 := base64.StdEncoding.EncodeToString(audioBytes)
						return &SpeechSynthesizeResult{
							OK:           true,
							Engine:       "openai_tts (" + model + ")",
							MimeType:     mime,
							AudioBase64:  b64,
							AudioDataURI: "data:" + mime + ";base64," + b64,
							Text:         text,
						}, nil
					}
					if eng == TTSEngineOpenAITTS {
						return nil, fmt.Errorf("云端 TTS HTTP %d: %s", resp.StatusCode, truncateRunes(string(audioBytes), 160))
					}
				} else if eng == TTSEngineOpenAITTS {
					return nil, dErr
				}
			}
		} else if eng == TTSEngineOpenAITTS {
			return nil, vErr
		}
	}

	// 6. Zero-Config Graceful Fallback -> Client WebView2 / Browser Web Speech API
	return &SpeechSynthesizeResult{
		OK:                true,
		Engine:            TTSEngineBrowserTTS,
		MimeType:          "text/plain",
		FallbackWebSpeech: true,
		Text:              text,
	}, nil
}

func normalizeAudioEndpoint(rawBase, suffix string) string {
	b := strings.TrimRight(strings.TrimSpace(rawBase), "/")
	if b == "" {
		b = "https://api.openai.com/v1"
	}
	for strings.HasSuffix(b, "/v1/v1") {
		b = strings.TrimSuffix(b, "/v1")
	}
	if strings.HasSuffix(b, suffix) {
		return b
	}
	if strings.HasSuffix(b, "/chat/completions") {
		b = strings.TrimSuffix(b, "/chat/completions")
	}
	if strings.HasSuffix(b, "/v1") {
		return b + suffix
	}
	return b + "/v1" + suffix
}

// WrapPCM16ToWAV wraps raw little-endian 16-bit mono PCM bytes into a valid RIFF WAV container in memory.
func WrapPCM16ToWAV(pcm []byte, sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	dataLen := uint32(len(pcm))
	buf := make([]byte, 44+len(pcm))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataLen)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)                // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)                 // AudioFormat = 1 (PCM)
	binary.LittleEndian.PutUint16(buf[22:24], 1)                 // NumChannels = 1 (Mono)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2)) // ByteRate
	binary.LittleEndian.PutUint16(buf[32:34], 2)                    // BlockAlign
	binary.LittleEndian.PutUint16(buf[34:36], 16)                   // BitsPerSample = 16
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataLen)
	copy(buf[44:], pcm)
	return buf
}

// ComputePCM16RMS calculates normalized [0.0..1.0] root-mean-square energy of little-endian Int16 PCM samples.
func ComputePCM16RMS(pcm []byte) float64 {
	sampleCount := len(pcm) / 2
	if sampleCount == 0 {
		return 0
	}
	var sumSq float64
	for i := 0; i+1 < len(pcm); i += 2 {
		val := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		norm := float64(val) / 32768.0
		sumSq += norm * norm
	}
	return math.Sqrt(sumSq / float64(sampleCount))
}
