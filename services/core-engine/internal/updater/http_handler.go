package updater

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxUpdaterJSONBytes = 256 << 10 // 256 KiB

// RegisterRoutes mounts all /api/v1/updater/* routes onto mux with the provided dual-mode auth wrapper.
func (m *Manager) RegisterRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	if mux == nil {
		return
	}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap != nil {
			return authWrap(h)
		}
		return h
	}

	mux.HandleFunc("/api/v1/updater/status", wrap(m.handleStatus))
	mux.HandleFunc("/api/v1/updater/config", wrap(m.handleConfig))
	mux.HandleFunc("/api/v1/updater/check", wrap(m.handleCheck))
	mux.HandleFunc("/api/v1/updater/download", wrap(m.handleDownload))
	mux.HandleFunc("/api/v1/updater/download/pause", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErrJSON(w, 405, "仅支持 POST 请求")
			return
		}
		st := m.PauseDownload()
		if st.State != StatePaused {
			writeErrJSON(w, 409, "仅有大小和校验值的活动下载可暂停")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "status": st})
	}))
	mux.HandleFunc("/api/v1/updater/download/cancel", wrap(m.handleDownloadCancel))
	mux.HandleFunc("/api/v1/updater/select-local", wrap(m.handleSelectLocal))
	mux.HandleFunc("/api/v1/updater/mark-installing", wrap(m.handleMarkInstalling))
}

func (m *Manager) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": m.GetStatus(),
	})
}

func (m *Manager) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": m.GetConfig(),
			"status": m.GetStatus(),
		})
	case http.MethodPost, http.MethodPut:
		var req ConfigUpdateRequest
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeErrJSON(w, http.StatusBadRequest, "更新配置 JSON 格式无效")
			return
		}
		cfg, err := m.UpdateConfig(req)
		if err != nil {
			writeErrJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
			"status": m.GetStatus(),
		})
	default:
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 GET 或 POST 请求")
	}
}

func (m *Manager) handleCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	var req CheckRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErrJSON(w, http.StatusBadRequest, "检查更新请求 JSON 格式无效")
		return
	}
	req.AuthHeader = strings.TrimSpace(r.Header.Get("X-Huahua-Remote-Authorization"))
	if req.AuthHeader == "" {
		req.AuthHeader = strings.TrimSpace(r.Header.Get("Authorization"))
	}

	st, err := m.Check(r.Context(), req)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, ErrInvalidURL) {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (m *Manager) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	var req DownloadRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErrJSON(w, http.StatusBadRequest, "下载更新请求 JSON 格式无效")
		return
	}
	req.AuthHeader = strings.TrimSpace(r.Header.Get("X-Huahua-Remote-Authorization"))
	if req.AuthHeader == "" {
		req.AuthHeader = strings.TrimSpace(r.Header.Get("Authorization"))
	}

	st, err := m.StartDownload(r.Context(), req)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, ErrDownloadInProgress) {
			code = http.StatusConflict
		}
		writeJSON(w, code, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (m *Manager) handleDownloadCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	st := m.CancelDownload()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (m *Manager) handleSelectLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	var req SelectLocalRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErrJSON(w, http.StatusBadRequest, "本地安装包选择请求 JSON 格式无效")
		return
	}
	st, err := m.SelectLocalPackage(req.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (m *Manager) handleMarkInstalling(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrJSON(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	st, err := m.MarkInstalling()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxUpdaterJSONBytes))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErrJSON(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{
		"ok":    false,
		"error": msg,
	})
}
