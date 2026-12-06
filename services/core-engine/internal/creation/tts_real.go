package creation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/ttsruntime"
)

// ErrRealTTSUnavailable is returned whenever no real Index-TTS2 (7860), VoxCPM2 (8808),
// or configured upstream TTS model engine is running. We strictly forbid silent sine-wave beep fallbacks.
var ErrRealTTSUnavailable = errors.New("请先在 TTS 配音工作台启动本机 Index-TTS2 或 VoxCPM2 模型服务")

type resolvedRealTTSEndpoint struct {
	Endpoint string
	Engine   string // "tts1" | "tts2" | "upstream"
}

// resolveRealTTSEndpoint resolves a live local Index-TTS2 (7860) / VoxCPM2 (8808) Gradio endpoint
// or server-configured real upstream endpoint. Never returns a dead/missing endpoint as usable.
func (s *Service) resolveRealTTSEndpoint(clientEndpoint string) (resolvedRealTTSEndpoint, error) {
	ce := strings.TrimRight(strings.TrimSpace(clientEndpoint), "/")
	if ce != "" {
		if s.mode == "server" {
			return resolvedRealTTSEndpoint{}, fmt.Errorf("%w: 云端多租户模式禁止指定自定义内网/外部 TTS 端点", ErrCreationForbidden)
		}
		if !ttsruntime.ProbeLocalHTTPEndpoint(ce) {
			return resolvedRealTTSEndpoint{}, fmt.Errorf("%w（指定地址 %s 未响应）", ErrRealTTSUnavailable, ce)
		}
		eng := ttsruntime.EngineTTS2
		if strings.Contains(ce, ":7860") {
			eng = ttsruntime.EngineTTS1
		}
		return resolvedRealTTSEndpoint{Endpoint: ce, Engine: eng}, nil
	}

	// Local mode: prefer live runtimehub / local Gradio ports (8808 VoxCPM2 or 7860 Index-TTS2).
	if s.mode != "server" {
		ttsRT := runtimehub.ResolveTTSRuntime()
		type probeItem struct {
			ep  string
			eng string
		}
		var probes []probeItem
		if ep := strings.TrimRight(strings.TrimSpace(ttsRT.TTS2Endpoint), "/"); ep != "" {
			probes = append(probes, probeItem{ep: ep, eng: ttsruntime.EngineTTS2})
		}
		if ep := strings.TrimRight(strings.TrimSpace(ttsRT.TTS1Endpoint), "/"); ep != "" {
			probes = append(probes, probeItem{ep: ep, eng: ttsruntime.EngineTTS1})
		}
		probes = append(probes,
			probeItem{ep: fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS2Port), eng: ttsruntime.EngineTTS2},
			probeItem{ep: fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS1Port), eng: ttsruntime.EngineTTS1},
		)

		seen := make(map[string]bool)
		for _, p := range probes {
			if p.ep == "" || seen[p.ep] {
				continue
			}
			seen[p.ep] = true
			if ttsruntime.ProbeLocalHTTPEndpoint(p.ep) {
				return resolvedRealTTSEndpoint{Endpoint: p.ep, Engine: p.eng}, nil
			}
		}
	}

	// Platform-configured upstream real TTS endpoint (both local & server modes)
	if plat := strings.TrimRight(strings.TrimSpace(s.platformVoxCPMEndpoint), "/"); plat != "" {
		eng := "upstream"
		if strings.Contains(plat, ":7860") {
			eng = ttsruntime.EngineTTS1
		} else if strings.Contains(plat, ":8808") {
			eng = ttsruntime.EngineTTS2
		}
		return resolvedRealTTSEndpoint{Endpoint: plat, Engine: eng}, nil
	}

	return resolvedRealTTSEndpoint{}, ErrRealTTSUnavailable
}

// synthesizeLineViaRealEngine routes synthesis to real Gradio Index-TTS2 / VoxCPM2
// or a configured real upstream WAV TTS service. Never falls back to synthetic beeps.
func (s *Service) synthesizeLineViaRealEngine(
	ctx context.Context,
	target resolvedRealTTSEndpoint,
	ln TTSLineInput,
	prof *TTSVoiceProfile,
	speed float64,
) (wavBytes []byte, durSec float64, sampleRate int, peaks []float64, engineUsed string, err error) {
	refPath := ""
	if prof != nil && strings.TrimSpace(prof.RefAudioFile) != "" {
		cand := filepath.Join(s.ttsDir, prof.RefAudioFile)
		if fi, statErr := os.Stat(cand); statErr == nil && !fi.IsDir() && fi.Size() > 44 {
			refPath = cand
		}
	}

	workDir := filepath.Join(s.ttsDir, "ref_norm")

	// 1. Try genuine Gradio protocol (Index-TTS2 gen_single / VoxCPM2 generate)
	gradioEngine := target.Engine
	if gradioEngine == "upstream" {
		gradioEngine = ttsruntime.EngineTTS2
	}
	res, gErr := ttsruntime.SynthesizeGradio(ctx, ttsruntime.GradioSynthRequest{
		Engine:             gradioEngine,
		Endpoint:           target.Endpoint,
		Text:               strings.TrimSpace(ln.Text),
		ReferenceAudioPath: refPath,
		EmotionText:        strings.TrimSpace(ln.Emotion),
		ControlInstruction: strings.TrimSpace(ln.Emotion),
	}, workDir)
	if gErr == nil && res != nil && len(res.AudioBytes) > 44 {
		used := "voxcpm2_gradio"
		if gradioEngine == ttsruntime.EngineTTS1 {
			used = "indextts2_gradio"
		}
		return res.AudioBytes, res.DurationSec, res.SampleRate, res.Peaks, used, nil
	}

	// 2. If endpoint is a custom real HTTP WAV upstream (e.g. platform VoxCPM cluster exposing /api/tts),
	// try that real upstream endpoint only when Gradio interface wasn't exposed on it.
	if upWav, uErr := tryUpstreamVoxCPM(ctx, target.Endpoint, ln.Text, prof.Name, speed); uErr == nil && len(upWav) > 44 {
		sr := 24000
		dur := float64(len(upWav)-44) / (24000.0 * 2.0)
		if dur < 0.5 {
			dur = 0.5
		}
		return upWav, dur, sr, computePCM16Peaks(upWav[44:], 72), "voxcpm_upstream", nil
	}

	if gErr != nil {
		return nil, 0, 0, nil, "", fmt.Errorf("真实 TTS 引擎合成失败（%s）：%w", target.Endpoint, gErr)
	}
	return nil, 0, 0, nil, "", fmt.Errorf("真实 TTS 引擎未返回有效 WAV 音频（%s）", target.Endpoint)
}

// prepareRealCloneReference saves and normalizes an uploaded reference clip to 24kHz mono WAV for real Gradio cloning.
func (s *Service) prepareRealCloneReference(ctx context.Context, origFileName string, data []byte) (savedFileName string, err error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(origFileName)))
	if ext == "" {
		ext = ".wav"
	}
	rawFile := "clone_raw_" + randHex(8) + ext
	rawFull := filepath.Join(s.ttsDir, rawFile)
	if err := os.WriteFile(rawFull, data, 0o600); err != nil {
		return "", err
	}

	normPath, cleanup, normErr := ttsruntime.NormalizeReferenceAudioTo24kMonoWAV(ctx, rawFull, filepath.Join(s.ttsDir, "ref_norm"))
	if normErr != nil {
		// If already valid WAV and ffmpeg missing, keep original WAV; otherwise fail cleanly.
		if ext == ".wav" && validateAudioCloneMagic(".wav", data) {
			return rawFile, nil
		}
		_ = os.Remove(rawFull)
		return "", normErr
	}
	defer cleanup()

	if normPath == rawFull {
		return rawFile, nil
	}
	normBytes, err := os.ReadFile(normPath)
	if err != nil || len(normBytes) <= 44 {
		_ = os.Remove(rawFull)
		return "", errors.New("读取转码后的 24kHz 参考音频失败")
	}
	finalName := "clone_ref_" + randHex(8) + ".wav"
	if err := os.WriteFile(filepath.Join(s.ttsDir, finalName), normBytes, 0o600); err != nil {
		_ = os.Remove(rawFull)
		return "", err
	}
	_ = os.Remove(rawFull)
	return finalName, nil
}
