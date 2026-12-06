package runtimehub

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxRuntimeJSONBodyBytes = 1 << 20 // 1 MiB

// RegisterRoutes mounts all /api/v1/runtimes/* endpoints onto mux using the default global Manager.
func RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	m := DefaultManager()
	if m == nil {
		return
	}
	m.RegisterRoutes(mux, opts)
}

type authStatusTracker struct {
	http.ResponseWriter
	wroteHeader bool
}

func (t *authStatusTracker) WriteHeader(code int) {
	t.wroteHeader = true
	t.ResponseWriter.WriteHeader(code)
}

func (t *authStatusTracker) Write(b []byte) (int, error) {
	t.wroteHeader = true
	return t.ResponseWriter.Write(b)
}

// RegisterRoutes mounts all FFmpeg & TTS unified runtime hub routes onto mux.
func (m *Manager) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}

	guardRead := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if opts.RequireAuth != nil {
				tw := &authStatusTracker{ResponseWriter: w}
				if _, _, ok := opts.RequireAuth(tw, r); !ok {
					if !tw.wroteHeader {
						writeJSONError(w, http.StatusUnauthorized, "未登录或登录凭证无效")
					}
					return
				}
			}
			next(w, r)
		}
	}

	guardMutate := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if strings.EqualFold(strings.TrimSpace(opts.Mode), "server") && opts.RequireAdmin != nil {
				tw := &authStatusTracker{ResponseWriter: w}
				if _, _, ok := opts.RequireAdmin(tw, r); !ok {
					if !tw.wroteHeader {
						writeJSONError(w, http.StatusForbidden, ErrForbidden.Error())
					}
					return
				}
			} else if opts.RequireAuth != nil {
				tw := &authStatusTracker{ResponseWriter: w}
				if _, _, ok := opts.RequireAuth(tw, r); !ok {
					if !tw.wroteHeader {
						writeJSONError(w, http.StatusUnauthorized, "未登录或登录凭证无效")
					}
					return
				}
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/api/v1/runtimes/status", guardRead(m.handleStatus))
	mux.HandleFunc("/api/v1/runtimes/rescan", guardRead(m.handleRescan))
	mux.HandleFunc("/api/v1/runtimes/root", guardMutate(m.handleSetRoot))
	mux.HandleFunc("/api/v1/runtimes/link", guardMutate(m.handleLink))
	mux.HandleFunc("/api/v1/runtimes/unlink", guardMutate(m.handleUnlink))
	mux.HandleFunc("/api/v1/runtimes/download", guardMutate(m.handleDownload))
	mux.HandleFunc("/api/v1/runtimes/batch-download", guardMutate(m.handleBatchDownload))
	mux.HandleFunc("/api/v1/runtimes/tasks", guardRead(m.handleListTasks))
	mux.HandleFunc("/api/v1/runtimes/tasks/cancel", guardMutate(m.handleCancelTaskBody))
	mux.HandleFunc("/api/v1/runtimes/tasks/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/runtimes/tasks/")
		rest = strings.Trim(rest, "/")
		if strings.HasSuffix(rest, "/cancel") {
			guardMutate(m.handleTaskByPath)(w, r)
			return
		}
		guardRead(m.handleTaskByPath)(w, r)
	})
}

func (m *Manager) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	snap := m.GetStatus()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": snap,
	})
}

func (m *Manager) handleRescan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	snap := m.ScanAndDetect()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": snap,
	})
}

func (m *Manager) handleSetRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		RuntimeRoot string `json:"runtimeRoot"`
		Root        string `json:"root"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "运行库根目录参数无效: "+err.Error())
		return
	}
	target := strings.TrimSpace(req.RuntimeRoot)
	if target == "" {
		target = strings.TrimSpace(req.Root)
	}
	snap, err := m.SetRuntimeRoot(target)
	if err != nil {
		writeRuntimeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"runtimeRoot": snap.RuntimeRoot,
		"status":      snap,
	})
}

func (m *Manager) handleLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req LinkRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "手动链接请求参数无效: "+err.Error())
		return
	}
	compStatus, err := m.LinkExistingRuntimeWithEndpoint(req.Component, req.Path, req.EndpointURL)
	if err != nil {
		writeRuntimeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"component": compStatus,
		"status":    m.GetStatus(),
	})
}

func (m *Manager) handleUnlink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Component string `json:"component"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "解除链接请求参数无效: "+err.Error())
		return
	}
	snap, err := m.UnlinkRuntime(req.Component)
	if err != nil {
		writeRuntimeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": snap,
	})
}

func (m *Manager) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req DownloadRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "下载请求参数无效: "+err.Error())
		return
	}
	task, err := m.StartDownloadAndInstallWithOpts(req)
	if err != nil {
		writeRuntimeErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":   true,
		"task": task,
	})
}

func (m *Manager) handleBatchDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Items []DownloadRequest `json:"items"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "批量下载参数无效: "+err.Error())
		return
	}
	started := []*DownloadTask{}
	errorsOut := []map[string]string{}
	for _, it := range req.Items {
		task, err := m.StartDownloadAndInstallWithOpts(it)
		if err != nil {
			errorsOut = append(errorsOut, map[string]string{
				"component": it.Component,
				"error":     err.Error(),
			})
			continue
		}
		started = append(started, task)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":      len(started) > 0 || len(errorsOut) == 0,
		"started": started,
		"errors":  errorsOut,
	})
}

func (m *Manager) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	if id := strings.TrimSpace(r.URL.Query().Get("taskId")); id != "" {
		task, err := m.GetTask(id)
		if err != nil {
			writeRuntimeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"task": task,
		})
		return
	}
	tasks := m.ListTasks()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"tasks": tasks,
		"total": len(tasks),
	})
}

func (m *Manager) handleCancelTaskBody(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	taskID := strings.TrimSpace(r.URL.Query().Get("taskId"))
	if taskID == "" && r.Body != nil {
		var req struct {
			TaskID string `json:"taskId"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "取消任务参数无效: "+err.Error())
			return
		}
		taskID = strings.TrimSpace(req.TaskID)
	}
	if taskID == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少 taskId 参数")
		return
	}
	task, err := m.CancelTask(taskID)
	if err != nil {
		writeRuntimeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"task": task,
	})
}

func (m *Manager) handleTaskByPath(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/runtimes/tasks/"), "/")
	if rest == "" {
		writeJSONError(w, http.StatusNotFound, ErrTaskNotFound.Error())
		return
	}
	parts := strings.Split(rest, "/")
	taskID := parts[0]

	if len(parts) == 2 && parts[1] == "cancel" {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		task, err := m.CancelTask(taskID)
		if err != nil {
			writeRuntimeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"task": task,
		})
		return
	}

	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		task, err := m.GetTask(taskID)
		if err != nil {
			writeRuntimeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"task": task,
		})
		return
	}

	writeJSONError(w, http.StatusNotFound, "未知的任务接口路径")
}

func decodeJSONBody(r *http.Request, dst any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRuntimeJSONBodyBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxRuntimeJSONBodyBytes {
		return errors.New("请求体超过 1MB 上限")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return errors.New("请求体不能为空")
	}
	return json.Unmarshal(raw, dst)
}

func writeRuntimeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrTaskNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrDownloadInProgress):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrForbidden):
		writeJSONError(w, http.StatusForbidden, err.Error())
	default:
		writeJSONError(w, http.StatusBadRequest, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"error": msg,
	})
}
