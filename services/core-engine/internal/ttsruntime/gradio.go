package ttsruntime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

const (
	gradioDefaultTimeout = 180 * time.Second
	maxAudioBytes        = 50 * 1024 * 1024 // 50 MiB
)

func newNoProxyHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 nil, // Never route loopback/local TTS calls through system proxy.
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ResponseHeaderTimeout: timeout,
		},
	}
}

// ProbeLocalHTTPEndpoint performs a proxy-free HTTP liveness probe against a local TTS WebUI.
func ProbeLocalHTTPEndpoint(endpoint string) bool {
	ep := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if ep == "" {
		return false
	}
	client := newNoProxyHTTPClient(1200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	for _, suffix := range []string{"/gradio_api/info", "/config", "/"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+suffix, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return true
			}
		}
	}
	return false
}

// NormalizeReferenceAudioTo24kMonoWAV converts any uploaded/local reference audio into
// 24kHz mono 16-bit PCM WAV using FFmpeg, matching TtsReferenceAudio.cs 1:1.
func NormalizeReferenceAudioTo24kMonoWAV(ctx context.Context, inputPath, workDir string) (outPath string, cleanup func(), err error) {
	cleanup = func() {}
	cleanIn := strings.TrimSpace(inputPath)
	if cleanIn == "" {
		return "", cleanup, errors.New("参考音频路径为空")
	}
	fi, statErr := os.Stat(cleanIn)
	if statErr != nil || fi.IsDir() || fi.Size() == 0 {
		return "", cleanup, fmt.Errorf("参考音频不存在或为空：%s", cleanIn)
	}

	ffmpegPath, _, ok := runtimehub.ResolveFFmpegPath()
	if !ok || strings.TrimSpace(ffmpegPath) == "" {
		if lp, lErr := exec.LookPath("ffmpeg"); lErr == nil {
			ffmpegPath = lp
			ok = true
		}
	}

	if !ok {
		// Fallback only if input is already a valid RIFF WAVE file.
		rawHead := make([]byte, 12)
		if f, oErr := os.Open(cleanIn); oErr == nil {
			n, _ := f.Read(rawHead)
			_ = f.Close()
			if n >= 12 && bytes.Equal(rawHead[:4], []byte("RIFF")) && bytes.Equal(rawHead[8:12], []byte("WAVE")) {
				return cleanIn, cleanup, nil
			}
		}
		return "", cleanup, errors.New("缺少 FFmpeg 转码组件，无法将参考音频转换为 24kHz 单声道 WAV，请先在运行库中心配置 FFmpeg")
	}

	if strings.TrimSpace(workDir) == "" {
		workDir = filepath.Join(os.TempDir(), "HuahuaToolbox", "tts-references")
	}
	if mkErr := os.MkdirAll(workDir, 0o755); mkErr != nil {
		return "", cleanup, fmt.Errorf("创建参考音频临时目录失败: %w", mkErr)
	}

	outFile := filepath.Join(workDir, fmt.Sprintf("ref_%d.wav", time.Now().UnixNano()))
	tCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tCtx, ffmpegPath,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", cleanIn,
		"-vn", "-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le",
		outFile,
	)
	applyHiddenProcessAttrs(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		_ = os.Remove(outFile)
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 500 {
			detail = detail[:500]
		}
		if detail != "" {
			return "", cleanup, fmt.Errorf("FFmpeg 转换参考音频失败：%s", detail)
		}
		return "", cleanup, fmt.Errorf("FFmpeg 转换参考音频失败：%v", runErr)
	}

	outInfo, oErr := os.Stat(outFile)
	if oErr != nil || outInfo.Size() <= 44 {
		_ = os.Remove(outFile)
		return "", cleanup, errors.New("参考音频转码结果为空，请检查音频文件是否损坏")
	}
	return outFile, func() { _ = os.Remove(outFile) }, nil
}

// SynthesizeGradio calls a real running Index-TTS2 (7860) or VoxCPM2 (8808) Gradio WebUI
// via its genuine /gradio_api/upload + /gradio_api/call/* + SSE protocol.
func SynthesizeGradio(ctx context.Context, req GradioSynthRequest, workDir string) (*GradioSynthResult, error) {
	started := time.Now()
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, errors.New("请输入需要配音的文字内容")
	}

	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	endpoint := strings.TrimRight(strings.TrimSpace(req.Endpoint), "/")

	if endpoint == "" {
		switch engine {
		case EngineTTS1:
			endpoint = fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS1Port)
		case EngineTTS2:
			endpoint = fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS2Port)
		default:
			// Auto-detect a running local model service
			ep1 := fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS1Port)
			ep2 := fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS2Port)
			if ProbeLocalHTTPEndpoint(ep1) {
				engine = EngineTTS1
				endpoint = ep1
			} else if ProbeLocalHTTPEndpoint(ep2) {
				engine = EngineTTS2
				endpoint = ep2
			} else {
				return nil, ErrEngineNotRunning
			}
		}
	} else if engine == "" {
		if strings.Contains(endpoint, ":8808") {
			engine = EngineTTS2
		} else {
			engine = EngineTTS1
		}
	}

	if engine != EngineTTS1 && engine != EngineTTS2 {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, engine)
	}
	if err := validateLoopbackURL(endpoint); err != nil {
		return nil, err
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, gradioDefaultTimeout)
		defer cancel()
	}

	// Prepare reference audio if provided (raw bytes or local path), transcoding to 24kHz mono WAV first.
	var refFileData map[string]any
	var cleanups []func()
	defer func() {
		for _, fn := range cleanups {
			fn()
		}
	}()

	rawRefPath := strings.TrimSpace(req.ReferenceAudioPath)
	if len(req.ReferenceAudioData) > 0 && rawRefPath == "" {
		if strings.TrimSpace(workDir) == "" {
			workDir = filepath.Join(os.TempDir(), "HuahuaToolbox", "tts-references")
		}
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			return nil, fmt.Errorf("创建临时参考音频目录失败: %w", err)
		}
		ext := strings.ToLower(filepath.Ext(strings.TrimSpace(req.ReferenceAudioName)))
		if ext == "" {
			ext = ".wav"
		}
		tmpRaw := filepath.Join(workDir, fmt.Sprintf("upload_%d%s", time.Now().UnixNano(), ext))
		if err := os.WriteFile(tmpRaw, req.ReferenceAudioData, 0o600); err != nil {
			return nil, fmt.Errorf("写入临时参考音频失败: %w", err)
		}
		cleanups = append(cleanups, func() { _ = os.Remove(tmpRaw) })
		rawRefPath = tmpRaw
	}

	client := newNoProxyHTTPClient(gradioDefaultTimeout)

	if rawRefPath != "" {
		normWav, cfn, err := NormalizeReferenceAudioTo24kMonoWAV(ctx, rawRefPath, workDir)
		if err != nil {
			return nil, err
		}
		cleanups = append(cleanups, cfn)
		uploadedPath, err := uploadFileToGradio(ctx, client, endpoint, normWav)
		if err != nil {
			return nil, fmt.Errorf("上传参考音频至本机 Gradio 引擎失败：%w", err)
		}
		refFileData = map[string]any{
			"path":      uploadedPath,
			"orig_name": filepath.Base(normWav),
			"mime_type": "audio/wav",
			"meta":      map[string]any{"_type": "gradio.FileData"},
		}
	}

	if engine == EngineTTS1 && refFileData == nil {
		return nil, errors.New("Index-TTS2 (7860) 需要上传音色参考音频才能进行零样本配音合成")
	}

	var fnName string
	var payloadData []any

	if engine == EngineTTS1 {
		fnName = "gen_single"
		emoMode := req.EmotionControlMode
		if emoMode < 0 || emoMode > 3 {
			emoMode = 0
		}
		emoWeight := req.EmotionWeight
		if emoWeight <= 0 || emoWeight > 1.0 {
			emoWeight = 0.65
		}
		// Exact 24-input signature matching tools/tts-patches/webui.py:549-555
		payloadData = []any{
			emoMode,               // 0: emo_control_method
			refFileData,           // 1: prompt_audio
			text,                  // 2: input_text_single
			nil,                   // 3: emo_upload
			emoWeight,             // 4: emo_weight
			req.EmotionVector[0],  // 5: vec1 (喜)
			req.EmotionVector[1],  // 6: vec2 (怒)
			req.EmotionVector[2],  // 7: vec3 (哀)
			req.EmotionVector[3],  // 8: vec4 (惧)
			req.EmotionVector[4],  // 9: vec5 (厌恶)
			req.EmotionVector[5],  // 10: vec6 (低落)
			req.EmotionVector[6],  // 11: vec7 (惊喜)
			req.EmotionVector[7],  // 12: vec8 (平静)
			strings.TrimSpace(req.EmotionText), // 13: emo_text
			false,                 // 14: emo_random
			120,                   // 15: max_text_tokens_per_segment
			true,                  // 16: do_sample
			0.8,                   // 17: top_p
			30,                    // 18: top_k
			0.8,                   // 19: temperature
			0.0,                   // 20: length_penalty
			3,                     // 21: num_beams
			10.0,                  // 22: repetition_penalty
			1500,                  // 23: max_mel_tokens
		}
	} else {
		fnName = "generate"
		ctrl := strings.TrimSpace(req.ControlInstruction)
		if ctrl == "" {
			ctrl = strings.TrimSpace(req.EmotionText)
		}
		cfgVal := req.CFGValue
		if cfgVal <= 0 {
			cfgVal = 2.0
		}
		ditSteps := req.DiTSteps
		if ditSteps <= 0 {
			ditSteps = 10
		}
		normText := true
		if req.NormalizeText != nil {
			normText = *req.NormalizeText
		}
		seed := req.Seed
		if seed <= 0 {
			seed = time.Now().UnixNano() % 2147483647
		}
		// Exact 10-input signature matching VoxCPM/app.py api_name="generate"
		payloadData = []any{
			text,                         // 0: text
			ctrl,                         // 1: control_instruction
			refFileData,                  // 2: reference_wav (FileData or null)
			req.UltimateClone,            // 3: show_prompt_text (ultimate cloning)
			strings.TrimSpace(req.PromptText), // 4: prompt_text
			cfgVal,                       // 5: cfg_value
			normText,                     // 6: DoNormalizeText
			req.DenoisePrompt,            // 7: DoDenoisePromptAudio
			ditSteps,                     // 8: dit_steps
			seed,                         // 9: seed_value
		}
	}

	resultData, err := callGradioFunctionSSE(ctx, client, endpoint, fnName, payloadData)
	if err != nil {
		return nil, err
	}

	audioBytes, contentType, fileName, err := fetchGradioAudioOutput(ctx, client, endpoint, resultData)
	if err != nil {
		return nil, err
	}

	sampleRate, durSec, peaks := inspectWAVMetadata(audioBytes)
	return &GradioSynthResult{
		Engine:      engine,
		Endpoint:    endpoint,
		AudioBytes:  audioBytes,
		FileName:    fileName,
		ContentType: contentType,
		DurationSec: math.Round(durSec*100) / 100,
		SampleRate:  sampleRate,
		ElapsedMs:   time.Since(started).Milliseconds(),
		Peaks:       peaks,
	}, nil
}

func validateLoopbackURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("无效的本地 TTS 地址：%q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("仅允许 http/https 协议：%q", raw)
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return fmt.Errorf("安全限制：仅允许访问本机回环 TTS 地址（127.0.0.1 / localhost），已拒绝 %q", raw)
	}
	return nil
}

func uploadFileToGradio(ctx context.Context, client *http.Client, endpoint, filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("files", filepath.Base(filePath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	rawBody := body.Bytes()
	contentType := writer.FormDataContentType()

	for _, uploadSuffix := range []string{"/gradio_api/upload", "/upload"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+uploadSuffix, bytes.NewReader(rawBody))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", contentType)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		respBytes, rErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			continue
		}
		if rErr != nil {
			return "", rErr
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("Gradio 上传接口返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
		}
		var paths []string
		if err := json.Unmarshal(respBytes, &paths); err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
			return strings.TrimSpace(paths[0]), nil
		}
		return "", fmt.Errorf("Gradio 上传响应格式异常：%s", strings.TrimSpace(string(respBytes)))
	}
	return "", errors.New("目标服务未提供 Gradio /gradio_api/upload 上传接口")
}

func callGradioFunctionSSE(ctx context.Context, client *http.Client, endpoint, fnName string, data []any) ([]any, error) {
	reqBody, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return nil, err
	}

	var callBase string
	var eventID string
	for _, prefix := range []string{"/gradio_api/call/", "/call/"} {
		u := endpoint + prefix + fnName
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(reqBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连接本机 TTS Gradio 引擎失败（%s）：%w", endpoint, err)
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			continue
		}
		if rErr != nil {
			return nil, rErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("Gradio 推理提交失败 (HTTP %d)：%s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var out struct {
			EventID string `json:"event_id"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || strings.TrimSpace(out.EventID) == "" {
			return nil, fmt.Errorf("Gradio 未返回 event_id：%s", strings.TrimSpace(string(raw)))
		}
		callBase = u
		eventID = strings.TrimSpace(out.EventID)
		break
	}
	if eventID == "" {
		return nil, fmt.Errorf("目标服务 %s 未暴露 Gradio 推理接口 %s", endpoint, fnName)
	}

	sseReq, err := http.NewRequestWithContext(ctx, http.MethodGet, callBase+"/"+url.PathEscape(eventID), nil)
	if err != nil {
		return nil, err
	}
	sseReq.Header.Set("Accept", "text/event-stream")
	sseResp, err := client.Do(sseReq)
	if err != nil {
		return nil, fmt.Errorf("读取 Gradio 推理结果流失败：%w", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(sseResp.Body, 4096))
		return nil, fmt.Errorf("Gradio 推理流返回 HTTP %d：%s", sseResp.StatusCode, strings.TrimSpace(string(raw)))
	}

	scanner := bufio.NewScanner(sseResp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var currentEvent string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			switch currentEvent {
			case "complete":
				var arr []any
				if err := json.Unmarshal([]byte(payload), &arr); err != nil {
					return nil, fmt.Errorf("解析 Gradio 返回数据失败：%w", err)
				}
				return arr, nil
			case "error":
				msg := payload
				var parsed any
				if json.Unmarshal([]byte(payload), &parsed) == nil {
					if m, ok := parsed.(map[string]any); ok {
						if s, ok2 := m["message"].(string); ok2 && s != "" {
							msg = s
						}
					} else if s, ok2 := parsed.(string); ok2 && s != "" {
						msg = s
					}
				}
				return nil, fmt.Errorf("TTS 模型推理报错：%s", msg)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("Gradio SSE 传输中断：%w", err)
	}
	return nil, errors.New("Gradio 推理流提前结束，未收到音频生成结果")
}

func fetchGradioAudioOutput(ctx context.Context, client *http.Client, endpoint string, resultData []any) ([]byte, string, string, error) {
	if len(resultData) == 0 {
		return nil, "", "", errors.New("Gradio 返回空结果，未生成音频")
	}

	var downloadURL string
	var localPath string
	var origName string

	first := resultData[0]
	switch v := first.(type) {
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			downloadURL = s
		} else {
			localPath = s
		}
	case map[string]any:
		if u, ok := v["url"].(string); ok && strings.TrimSpace(u) != "" {
			downloadURL = strings.TrimSpace(u)
		}
		if p, ok := v["path"].(string); ok && strings.TrimSpace(p) != "" {
			localPath = strings.TrimSpace(p)
		}
		if n, ok := v["orig_name"].(string); ok && strings.TrimSpace(n) != "" {
			origName = strings.TrimSpace(n)
		}
	}

	if downloadURL != "" {
		if strings.HasPrefix(downloadURL, "/") {
			downloadURL = endpoint + downloadURL
		}
		if err := validateLoopbackURL(downloadURL); err == nil {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
			if err == nil {
				resp, err := client.Do(req)
				if err == nil {
					raw, rErr := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes))
					_ = resp.Body.Close()
					if rErr == nil && resp.StatusCode == http.StatusOK && len(raw) > 44 {
						ct := resp.Header.Get("Content-Type")
						if ct == "" {
							ct = "audio/wav"
						}
						if origName == "" {
							origName = "tts_output.wav"
						}
						return raw, ct, origName, nil
					}
				}
			}
		}
	}

	if localPath != "" {
		// Try Gradio file endpoint first, then direct local file read.
		for _, prefix := range []string{"/gradio_api/file=", "/file="} {
			fileURL := endpoint + prefix + localPath
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
			if err != nil {
				continue
			}
			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			raw, rErr := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes))
			_ = resp.Body.Close()
			if rErr == nil && resp.StatusCode == http.StatusOK && len(raw) > 44 {
				if origName == "" {
					origName = filepath.Base(localPath)
				}
				return raw, "audio/wav", origName, nil
			}
		}
		if fi, err := os.Stat(localPath); err == nil && !fi.IsDir() && fi.Size() > 44 && fi.Size() <= maxAudioBytes {
			if raw, err := os.ReadFile(localPath); err == nil && len(raw) > 44 {
				if origName == "" {
					origName = filepath.Base(localPath)
				}
				return raw, "audio/wav", origName, nil
			}
		}
	}

	return nil, "", "", errors.New("无法从 Gradio 引擎获取生成的 WAV 音频文件")
}

func inspectWAVMetadata(wav []byte) (sampleRate int, durationSec float64, peaks []float64) {
	sampleRate = 24000
	if len(wav) < 44 || !bytes.Equal(wav[:4], []byte("RIFF")) || !bytes.Equal(wav[8:12], []byte("WAVE")) {
		return sampleRate, math.Max(0.5, float64(len(wav))/48000.0), []float64{}
	}
	channels := int(binary.LittleEndian.Uint16(wav[22:24]))
	if channels <= 0 {
		channels = 1
	}
	sr := int(binary.LittleEndian.Uint32(wav[24:28]))
	if sr >= 8000 && sr <= 192000 {
		sampleRate = sr
	}
	bits := int(binary.LittleEndian.Uint16(wav[34:36]))
	if bits <= 0 {
		bits = 16
	}
	bytesPerSample := (bits / 8) * channels
	if bytesPerSample <= 0 {
		bytesPerSample = 2
	}

	// Locate "data" chunk properly (handles extended WAV headers safely).
	dataOffset := 44
	dataLen := len(wav) - 44
	pos := 12
	for pos+8 <= len(wav) {
		chunkID := string(wav[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(wav[pos+4 : pos+8]))
		if chunkID == "data" {
			dataOffset = pos + 8
			if dataOffset+chunkSize <= len(wav) {
				dataLen = chunkSize
			} else {
				dataLen = len(wav) - dataOffset
			}
			break
		}
		if chunkSize < 0 || pos+8+chunkSize > len(wav) {
			break
		}
		pos += 8 + chunkSize
		if chunkSize%2 == 1 {
			pos++
		}
	}
	if dataLen <= 0 || dataOffset >= len(wav) {
		return sampleRate, 0.5, []float64{}
	}
	durationSec = float64(dataLen) / float64(sampleRate*bytesPerSample)
	if durationSec < 0.1 {
		durationSec = 0.1
	}

	// Compute 72 normalized amplitude peaks if 16-bit PCM.
	if bits == 16 {
		raw := wav[dataOffset : dataOffset+dataLen]
		nFrames := len(raw) / (2 * channels)
		const bars = 72
		peaks = make([]float64, bars)
		if nFrames > 0 {
			step := nFrames / bars
			if step < 1 {
				step = 1
			}
			for b := 0; b < bars; b++ {
				start := b * step
				end := start + step
				if end > nFrames {
					end = nFrames
				}
				var maxAbs float64
				for i := start; i < end; i++ {
					off := i * 2 * channels
					if off+2 > len(raw) {
						break
					}
					v := math.Abs(float64(int16(binary.LittleEndian.Uint16(raw[off:off+2])))) / 32768.0
					if v > maxAbs {
						maxAbs = v
					}
				}
				peaks[b] = math.Round(math.Max(0.05, maxAbs)*1000) / 1000
			}
		}
	}
	return sampleRate, durationSec, peaks
}
