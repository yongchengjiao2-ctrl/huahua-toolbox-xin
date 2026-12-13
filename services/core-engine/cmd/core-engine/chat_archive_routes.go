package main

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/chatarchive"
)

// registerChatArchiveRoutes 只在本机模式注册：聊天记录保存在用户自己的电脑上，服务器不保存。
// 记录按本机登录账号的用户名分开存放（桌面端本机账号与官网账号同名）。
func registerChatArchiveRoutes(mux *http.ServeMux, mode, dataDir string, authSvc *auth.Service) {
	if mode != "local" {
		return
	}
	store := chatarchive.New(dataDir)

	owner := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		p := currentPrincipal(r)
		if p == nil {
			var err error
			p, err = authSvc.AuthenticateRequest(r)
			if err != nil || p == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				return "", false
			}
		}
		name := strings.ToLower(strings.TrimSpace(p.Username))
		if name == "" {
			name = p.ID
		}
		return name, true
	}

	mux.HandleFunc("/api/v1/chat-archive/config", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); !ok {
			return
		}
		if r.Method == http.MethodPost {
			var req struct {
				Dir string `json:"dir"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "请求格式无效")
				return
			}
			info, err := store.SetDir(req.Dir)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "archive": info})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"archive": store.Info(), "folderName": chatarchive.FolderName})
	})

	mux.HandleFunc("/api/v1/chat-archive/append", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		who, ok := owner(w, r)
		if !ok {
			return
		}
		var req struct {
			Messages []json.RawMessage        `json:"messages"`
			Media    *chatarchive.MediaSource `json:"media"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		n, err := store.Append(who, req.Messages, req.Media)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "保存聊天记录失败："+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": n})
	})

	mux.HandleFunc("/api/v1/chat-archive/recall", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		who, ok := owner(w, r)
		if !ok {
			return
		}
		var req struct {
			Message json.RawMessage `json:"message"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		if err := store.Recall(who, req.Message); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/chat-archive/messages", func(w http.ResponseWriter, r *http.Request) {
		who, ok := owner(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		before, _ := strconv.ParseInt(q.Get("beforeSeq"), 10, 64)
		limit, _ := strconv.Atoi(q.Get("limit"))
		msgs, more, err := store.Query(who, q.Get("channelId"), before, limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "hasMore": more})
	})

	mux.HandleFunc("/api/v1/chat-archive/media/", func(w http.ResponseWriter, r *http.Request) {
		who, ok := owner(w, r)
		if !ok {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/chat-archive/media/")
		p := store.MediaPath(who, id)
		if p == "" {
			writeErr(w, http.StatusNotFound, "本机没有这份附件")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, filepath.Clean(p))
	})

	mux.HandleFunc("/api/v1/chat-archive/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		who, ok := owner(w, r)
		if !ok {
			return
		}
		var req struct {
			All bool `json:"all"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req)
		target := who
		if req.All {
			target = ""
		}
		if err := store.Clear(target); err != nil {
			writeErr(w, http.StatusInternalServerError, "清除失败："+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "archive": store.Info()})
	})
}
