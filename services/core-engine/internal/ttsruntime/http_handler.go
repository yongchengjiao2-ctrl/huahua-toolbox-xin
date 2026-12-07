package ttsruntime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const maxTTSJSONBody = 2 << 20 // 2 MiB

// RegisterRoutes mounts all /api/v1/tts/* endpoints using the default global Manager.
func RegisterRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	DefaultManager().RegisterRoutes(mux, authWrap)
}

// RegisterRoutes mounts all real TTS runtime management & Gradio synthesis routes onto mux.
func (m *Manager) RegisterRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	if mux == nil {
		return
	}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		base := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			h(w, r)
		}
		if authWrap != nil {
			return authWrap(base)
		}
		return base
	}

	mux.HandleFunc("/api/v1/tts/status", wrap(m.handleStatus))
	mux.HandleFunc("/api/v1/tts/autostart-all", wrap(m.handleAutoStartAll))
	mux.HandleFunc("/api/v1/tts/synthesize-gradio", wrap(m.handleSynthesizeGradio))
	mux.HandleFunc("/api/v1/tts/tts1/output-dir", wrap(m.handleTTS1OutputDir))
	mux.HandleFunc("/api/v1/tts/", wrap(m.handleEngineSubRoutes))
}

func (m *Manager) handleAutoStartAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Sync bool `json:"sync"`
	}
	_ = decodeOptionalJSON(r, &req)
	if req.Sync {
		results := m.AutoStartAvailableEngines(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"results": results,
			"status":  m.GetStatus(r.Context()),
		})
		return
	}
	go func() {
		_ = m.AutoStartAvailableEngines(context.Background())
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已触发本地双配音引擎（Index-TTS2 7860 + VoxCPM2 8808）后台自动检测与启动",
		"status":  m.GetStatus(r.Context()),
	})
}

func (m *Manager) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	snap := m.GetStatus(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": snap,
	})
}

func (m *Manager) handleTTS1OutputDir(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"outputDir":        m.GetTTS1OutputDir(),
			"outputConfigPath": m.outputConfigPath,
		})
		return
	case http.MethodPost:
		var req struct {
			OutputDir string `json:"outputDir"`
			Dir       string `json:"dir"`
			Path      string `json:"path"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "输出目录参数无效："+err.Error())
			return
		}
		target := strings.TrimSpace(req.OutputDir)
		if target == "" {
			target = strings.TrimSpace(req.Dir)
		}
		if target == "" {
			target = strings.TrimSpace(req.Path)
		}
		saved, err := m.SetTTS1OutputDir(target)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"outputDir": saved,
			"message":   "输出目录已即时热切换（无需重启大模型，已填台词与参考音频保持不变）",
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
	}
}

func (m *Manager) handleEngineSubRoutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/tts/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusNotFound, "未知的 TTS 运行时接口路径")
		return
	}
	engine, ok := normalizeEngine(parts[0])
	if !ok {
		writeErr(w, http.StatusBadRequest, ErrInvalidEngine.Error())
		return
	}
	action := strings.ToLower(strings.TrimSpace(parts[1]))

	switch action {
	case "start":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req StartRequest
		_ = decodeOptionalJSON(r, &req)
		res, err := m.StartEngine(r.Context(), engine, req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrEngineNotReady) {
				status = http.StatusPreconditionFailed
			}
			writeErr(w, status, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "stop":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if err := m.StopEngine(r.Context(), engine); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		snap := m.GetStatus(r.Context())
		es := snap.TTS1
		if engine == EngineTTS2 {
			es = snap.TTS2
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"message":      "已停止 " + engine + " 模型服务",
			"engineStatus": es,
		})

	case "restart":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req StartRequest
		_ = decodeOptionalJSON(r, &req)
		res, err := m.RestartEngine(r.Context(), engine, req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "logs":
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		limit := 200
		if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
			if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 && n <= maxLogLines {
				limit = n
			}
		}
		out, err := m.GetLogs(engine, limit)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, out)

	case "link":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Path string `json:"path"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "挂载目录参数无效："+err.Error())
			return
		}
		es, err := m.LinkEngineDir(r.Context(), engine, req.Path)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"engineStatus": es,
			"status":       m.GetStatus(r.Context()),
		})

	case "sync-share":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req SyncShareRequest
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "同步参数无效："+err.Error())
			return
		}
		job, err := m.StartSyncFromShare(r.Context(), engine, req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrSyncInProgress) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"ok":   true,
			"sync": job,
		})

	case "sync-status":
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		job, err := m.GetSyncStatus(engine)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"sync": job,
		})

	case "open-folder":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Kind string `json:"kind"` // model | output
		}
		_ = decodeOptionalJSON(r, &req)
		opened, err := m.OpenFolder(r.Context(), engine, req.Kind)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"path": opened,
		})

	default:
		writeErr(w, http.StatusNotFound, "未知的 TTS 引擎操作："+action)
	}
}

func (m *Manager) handleSynthesizeGradio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}

	var req GradioSynthRequest
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(30 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传参考音频表单失败："+err.Error())
			return
		}
		req.Engine = r.FormValue("engine")
		req.Endpoint = r.FormValue("endpoint")
		req.Text = r.FormValue("text")
		req.EmotionText = r.FormValue("emotionText")
		req.ControlInstruction = r.FormValue("controlInstruction")
		req.PromptText = r.FormValue("promptText")
		if v := strings.TrimSpace(r.FormValue("emotionControlMode")); v != "" {
			req.EmotionControlMode, _ = strconv.Atoi(v)
		}
		if v := strings.TrimSpace(r.FormValue("emotionWeight")); v != "" {
			req.EmotionWeight, _ = strconv.ParseFloat(v, 64)
		}
		if v := strings.TrimSpace(r.FormValue("cfgValue")); v != "" {
			req.CFGValue, _ = strconv.ParseFloat(v, 64)
		}
		if v := strings.TrimSpace(r.FormValue("ditSteps")); v != "" {
			req.DiTSteps, _ = strconv.Atoi(v)
		}
		req.UltimateClone = strings.EqualFold(strings.TrimSpace(r.FormValue("ultimateClone")), "true")
		if file, header, err := r.FormFile("referenceAudio"); err == nil {
			defer file.Close()
			raw, rErr := io.ReadAll(io.LimitReader(file, 25<<20))
			if rErr != nil {
				writeErr(w, http.StatusBadRequest, "读取参考音频失败："+rErr.Error())
				return
			}
			req.ReferenceAudioData = raw
			req.ReferenceAudioName = header.Filename
		}
	} else {
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "语音合成请求参数无效："+err.Error())
			return
		}
	}

	res, err := m.SynthesizeGradio(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrEngineNotRunning) {
			status = http.StatusServiceUnavailable
		}
		writeErr(w, status, err.Error())
		return
	}

	// If caller prefers raw audio/wav stream (Accept: audio/wav or ?raw=1)
	if strings.EqualFold(r.URL.Query().Get("raw"), "1") || strings.Contains(strings.ToLower(r.Header.Get("Accept")), "audio/wav") {
		w.Header().Set("Content-Type", res.ContentType)
		w.Header().Set("Content-Disposition", "inline; filename=\""+res.FileName+"\"")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.AudioBytes)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"engine":      res.Engine,
		"endpoint":    res.Endpoint,
		"fileName":    res.FileName,
		"contentType": res.ContentType,
		"durationSec": res.DurationSec,
		"sampleRate":  res.SampleRate,
		"elapsedMs":   res.ElapsedMs,
		"audioDataUri": "data:" + res.ContentType + ";base64," + base64.StdEncoding.EncodeToString(res.AudioBytes),
		"waveformPeaks": res.Peaks,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxTTSJSONBody+1))
	if err != nil {
		return err
	}
	if len(raw) > maxTTSJSONBody {
		return errors.New("请求体超过 2MB 上限")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return errors.New("请求体不能为空")
	}
	return json.Unmarshal(raw, dst)
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxTTSJSONBody))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{
		"ok":    false,
		"error": msg,
	})
}
