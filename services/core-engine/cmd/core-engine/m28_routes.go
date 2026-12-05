package main

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/chat"
)

func hasUnsafeAvatarFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return true
	}
	lower := strings.ToLower(name)
	if strings.Contains(name, "..") ||
		strings.Contains(name, "/") ||
		strings.Contains(name, `\`) ||
		strings.ContainsRune(name, 0) ||
		strings.Contains(lower, "%2f") ||
		strings.Contains(lower, "%5c") ||
		strings.Contains(lower, "%2e%2e") ||
		strings.Contains(lower, "%00") {
		return true
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case ':', '*', '?', '"', '<', '>', '|':
			return true
		}
	}
	return false
}

func extractRawDispositionFilenames(cd string) []string {
	var values []string
	// Split Content-Disposition parameters respecting quotes so semicolons inside quotes don't break parsing.
	var parts []string
	start := 0
	inQuote := false
	escaped := false
	for i := 0; i < len(cd); i++ {
		c := cd[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inQuote {
			escaped = true
			continue
		}
		if c == '"' {
			inQuote = !inQuote
			continue
		}
		if c == ';' && !inQuote {
			parts = append(parts, cd[start:i])
			start = i + 1
		}
	}
	parts = append(parts, cd[start:])

	for _, part := range parts {
		part = strings.TrimSpace(part)
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(part[:eq]))
		if key != "filename" && key != "filename*" {
			continue
		}
		val := strings.TrimSpace(part[eq+1:])
		if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
			val = val[1 : len(val)-1]
		}
		if key == "filename*" {
			// RFC 5987 format: charset'lang'value
			if idx := strings.LastIndexByte(val, '\''); idx >= 0 && idx+1 < len(val) {
				val = val[idx+1:]
			}
		}
		values = append(values, val)
	}
	return values
}

func validateAvatarUploadFilename(hdr *multipart.FileHeader) (string, error) {
	if hdr == nil {
		return "", errors.New("INVALID_FILENAME: 缺少上传文件头")
	}
	cd := hdr.Header.Get("Content-Disposition")
	rawVals := extractRawDispositionFilenames(cd)
	for _, rv := range rawVals {
		if hasUnsafeAvatarFilename(rv) {
			return "", errors.New("INVALID_FILENAME: 非法头像文件名（禁止路径穿越或非法字符）")
		}
	}
	if cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if parsed, ok := params["filename"]; ok && hasUnsafeAvatarFilename(parsed) {
				return "", errors.New("INVALID_FILENAME: 非法头像文件名（禁止路径穿越或非法字符）")
			}
		}
	}
	cleanName := strings.TrimSpace(hdr.Filename)
	if hasUnsafeAvatarFilename(cleanName) || filepath.Base(cleanName) != cleanName {
		return "", errors.New("INVALID_FILENAME: 非法头像文件名（禁止路径穿越或非法字符）")
	}
	return cleanName, nil
}

func registerM28Routes(
	mux *http.ServeMux,
	mode string,
	authSvc *auth.Service,
	chatSvc *chat.Service,
	syncUser func(u *auth.UserAccount, updateLAN bool),
) {
	requireAuthAccount := func(w http.ResponseWriter, r *http.Request) (*auth.UserAccount, bool) {
		p := currentPrincipal(r)
		if p == nil {
			var err error
			p, err = authSvc.AuthenticateRequest(r)
			if err != nil || p == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				return nil, false
			}
		}
		if fresh, ok := authSvc.FindUser(p.ID); ok && fresh != nil {
			return fresh, true
		}
		return p, true
	}

	buildPersonalPeer := func(u *auth.UserAccount, fallbackActor chat.Actor) chat.PersonalPeer {
		if u != nil {
			return chat.PersonalPeer{
				UserID:      u.ID,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				AvatarURL:   u.AvatarURL,
				Signature:   u.Signature,
				FriendCode:  u.FriendCode,
				Phone:       u.Phone,
				PhoneMasked: auth.MaskPhone(u.Phone),
			}
		}
		return chat.PersonalPeer{
			UserID:      fallbackActor.UserID,
			Username:    fallbackActor.Username,
			DisplayName: fallbackActor.DisplayName,
		}
	}

	// =========================================================================
	// M28-A: Personal Account Profile, Avatar Upload/Serve & Password Change
	// =========================================================================
	mux.HandleFunc("/api/v1/auth/profile", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			DisplayName string  `json:"displayName"`
			Nickname    string  `json:"nickname"`
			AvatarURL   *string `json:"avatarUrl"`
			Signature   *string `json:"signature"`
			StatusText  *string `json:"statusText"`
			Phone       string  `json:"phone"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "个人资料 JSON 格式无效")
			return
		}
		dispName := defaultStr(req.DisplayName, req.Nickname)
		avatarURL := ""
		if req.AvatarURL != nil {
			avatarURL = strings.TrimSpace(*req.AvatarURL)
		}
		sig := u.Signature
		if req.Signature != nil {
			sig = *req.Signature
		} else if req.StatusText != nil {
			sig = *req.StatusText
		}

		updated, err := authSvc.UpdateProfile(u.ID, dispName, avatarURL, sig, req.Phone)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, auth.ErrUnauthorized) {
				code = http.StatusUnauthorized
			} else if errors.Is(err, auth.ErrAccountRevoked) {
				code = http.StatusForbidden
			} else if errors.Is(err, auth.ErrPhoneAlreadyUsed) {
				code = http.StatusConflict
			}
			writeErr(w, code, err.Error())
			return
		}

		syncUser(updated, true)
		if req.StatusText != nil && strings.TrimSpace(*req.StatusText) != "" {
			st := strings.TrimSpace(*req.StatusText)
			actor := chatActor(r, mode, updated.ID, updated.DisplayName, "")
			_, _ = chatSvc.UpdateProfile(actor, chat.ProfileUpdateInput{
				DisplayName: &updated.DisplayName,
				StatusText:  &st,
				Signature:   &updated.Signature,
			})
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"user": updated,
		})
	})

	mux.HandleFunc("/api/v1/auth/avatar", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		// Enforce <= 2MB avatar ceiling (+512KB multipart overhead)
		r.Body = http.MaxBytesReader(w, r.Body, auth.MaxAvatarBytes+(512<<10))
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
				writeErr(w, http.StatusRequestEntityTooLarge, auth.ErrAvatarTooLarge.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, "头像上传表单无效: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, hdr, err := r.FormFile("avatar")
		if err != nil {
			file, hdr, err = r.FormFile("file")
		}
		if err != nil || file == nil || hdr == nil {
			writeErr(w, http.StatusBadRequest, "缺少头像上传字段 avatar 或 file")
			return
		}
		defer file.Close()

		safeFilename, fnErr := validateAvatarUploadFilename(hdr)
		if fnErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":    false,
				"code":  "INVALID_FILENAME",
				"error": fnErr.Error(),
			})
			return
		}

		raw, err := io.ReadAll(io.LimitReader(file, auth.MaxAvatarBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取头像文件失败")
			return
		}
		if len(raw) > auth.MaxAvatarBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, auth.ErrAvatarTooLarge.Error())
			return
		}

		avatarURL, err := authSvc.SaveAvatar(u.ID, safeFilename, raw)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, auth.ErrAvatarTooLarge) {
				code = http.StatusRequestEntityTooLarge
			} else if errors.Is(err, auth.ErrUnauthorized) {
				code = http.StatusUnauthorized
			} else if errors.Is(err, auth.ErrAccountRevoked) {
				code = http.StatusForbidden
			}
			writeErr(w, code, err.Error())
			return
		}

		freshUser := u
		if found, okFound := authSvc.FindUser(u.ID); okFound && found != nil {
			freshUser = found
		} else {
			cp := *u
			cp.AvatarURL = avatarURL
			freshUser = &cp
		}
		syncUser(freshUser, true)

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"avatarUrl": avatarURL,
			"user":      freshUser,
		})
	})

	mux.HandleFunc("/api/v1/auth/avatar/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		filename := strings.TrimPrefix(r.URL.Path, "/api/v1/auth/avatar/")
		if filename == "" || strings.Contains(filename, "/") || strings.Contains(filename, `\`) {
			writeErr(w, http.StatusBadRequest, auth.ErrAvatarInvalid.Error())
			return
		}
		ext := strings.ToLower(filepath.Ext(filename))
		var safeCT string
		switch ext {
		case ".png":
			safeCT = "image/png"
		case ".jpg", ".jpeg":
			safeCT = "image/jpeg"
		case ".webp":
			safeCT = "image/webp"
		case ".gif":
			safeCT = "image/gif"
		default:
			// Explicitly reject SVG / HTML / XML and any non-raster image types
			writeErr(w, http.StatusBadRequest, auth.ErrAvatarInvalid.Error())
			return
		}

		fullPath, err := authSvc.ResolveAvatarPath(filename)
		if err != nil {
			if errors.Is(err, auth.ErrAvatarNotFound) {
				writeErr(w, http.StatusNotFound, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", safeCT)
		http.ServeFile(w, r, fullPath)
	})

	mux.HandleFunc("/api/v1/auth/password", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			OldPassword string `json:"oldPassword"`
			NewPassword string `json:"newPassword"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "密码修改参数格式无效")
			return
		}
		updated, newToken, err := authSvc.ChangePassword(u.ID, req.OldPassword, req.NewPassword)
		if err != nil {
			writeErr(w, auth.HTTPStatusFromError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"user":  updated,
			"token": newToken,
		})
	})

	// =========================================================================
	// M28-B: De-Grouped Personal Friends, User Search, LAN Discovery & Personal Groups
	// =========================================================================
	mux.HandleFunc("/api/v1/chat/users/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		q := strings.TrimSpace(defaultStr(r.URL.Query().Get("q"), r.URL.Query().Get("query")))
		if q == "" {
			writeJSON(w, http.StatusOK, map[string]any{
				"users": []chat.UserSearchResult{},
				"items": []chat.UserSearchResult{},
			})
			return
		}

		// Sync matching auth accounts into chatSvc so freshly registered/updated profiles are always discoverable
		publicCards := authSvc.SearchPublicUsers(q, u.ID, 30)
		for _, card := range publicCards {
			rawPhone := ""
			if full, found := authSvc.FindUser(card.ID); found && full != nil {
				rawPhone = full.Phone
			}
			chatSvc.SyncPersonalUser(chat.PersonalPeer{
				UserID:      card.ID,
				Username:    card.Username,
				DisplayName: card.DisplayName,
				AvatarURL:   card.AvatarURL,
				Signature:   card.Signature,
				FriendCode:  card.FriendCode,
				Phone:       rawPhone,
				PhoneMasked: card.PhoneMasked,
			})
		}

		results := chatSvc.SearchUsers(u.ID, q)
		writeJSON(w, http.StatusOK, map[string]any{
			"users": results,
			"items": results,
		})
	})

	mux.HandleFunc("/api/v1/chat/friends", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		friends := chatSvc.ListFriends(u.ID)
		writeJSON(w, http.StatusOK, map[string]any{
			"friends": friends,
		})
	})

	mux.HandleFunc("/api/v1/chat/friends/requests", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		incoming, outgoing := chatSvc.ListFriendRequests(u.ID)
		writeJSON(w, http.StatusOK, map[string]any{
			"incoming": incoming,
			"outgoing": outgoing,
		})
	})

	mux.HandleFunc("/api/v1/chat/friends/request", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			TargetUserID string `json:"targetUserId"`
			ToUserID     string `json:"toUserId"`
			FriendCode   string `json:"friendCode"`
			Greeting     string `json:"greeting"`
			Message      string `json:"message"`
			Source       string `json:"source"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "好友申请请求格式无效")
			return
		}

		targetID := defaultStr(req.TargetUserID, req.ToUserID)
		friendCode := strings.TrimSpace(req.FriendCode)
		source := strings.TrimSpace(req.Source)

		if targetID == "" && friendCode != "" {
			if source == "" {
				source = "friend_code"
			}
			// Lookup by friendCode via authSvc & sync to chatSvc
			cards := authSvc.SearchPublicUsers(friendCode, u.ID, 5)
			upperTarget := strings.ToUpper(strings.ReplaceAll(friendCode, "-", ""))
			for _, c := range cards {
				if strings.ToUpper(strings.ReplaceAll(c.FriendCode, "-", "")) == upperTarget {
					targetID = c.ID
					chatSvc.SyncPersonalUser(chat.PersonalPeer{
						UserID:      c.ID,
						Username:    c.Username,
						DisplayName: c.DisplayName,
						AvatarURL:   c.AvatarURL,
						Signature:   c.Signature,
						FriendCode:  c.FriendCode,
						PhoneMasked: c.PhoneMasked,
					})
					break
				}
			}
			if targetID == "" {
				// Fallback to chatSvc peers (e.g. LAN-discovered peer)
				for _, hit := range chatSvc.SearchUsers(u.ID, friendCode) {
					if strings.ToUpper(strings.ReplaceAll(hit.FriendCode, "-", "")) == upperTarget {
						targetID = hit.UserID
						break
					}
				}
			}
		}

		if targetID == "" {
			writeErr(w, http.StatusNotFound, "未找到对应的目标用户或好友号")
			return
		}
		// Ensure target user card is synced in chatSvc if present in authSvc
		if targetUser, found := authSvc.FindUser(targetID); found && targetUser != nil {
			syncUser(targetUser, false)
		}

		actor := chatActor(r, mode, u.ID, u.DisplayName, "")
		fromPeer := buildPersonalPeer(u, actor)
		greeting := defaultStr(req.Greeting, req.Message)

		freq, err := chatSvc.SendFriendRequest(fromPeer, targetID, greeting, source)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"request": freq,
		})
	})

	mux.HandleFunc("/api/v1/chat/friends/respond", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			RequestID string `json:"requestId"`
			Accept    *bool  `json:"accept"`
			Action    string `json:"action"` // "accept" | "reject"
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "处理好友申请参数格式无效")
			return
		}
		accept := false
		if req.Accept != nil {
			accept = *req.Accept
		} else {
			act := strings.ToLower(strings.TrimSpace(req.Action))
			accept = act == "accept" || act == "approve" || act == "true"
		}

		updatedReq, dmCh, err := chatSvc.RespondFriendRequest(u.ID, req.RequestID, accept)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"request": updatedReq,
			"channel": dmCh,
		})
	})

	handleRemoveFriend := func(w http.ResponseWriter, r *http.Request, pathFriendID string) {
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		friendID := strings.TrimSpace(pathFriendID)
		if friendID == "" && r.Body != nil {
			var req struct {
				FriendID     string `json:"friendId"`
				FriendUserID string `json:"friendUserId"`
				UserID       string `json:"userId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			friendID = defaultStr(req.FriendID, defaultStr(req.FriendUserID, req.UserID))
		}
		if friendID == "" {
			writeErr(w, http.StatusBadRequest, "缺少好友 userId")
			return
		}
		if err := chatSvc.RemoveFriend(u.ID, friendID); err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"friendId": friendID,
		})
	}

	mux.HandleFunc("/api/v1/chat/friends/remove", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			writeErr(w, http.StatusMethodNotAllowed, "POST or DELETE required")
			return
		}
		handleRemoveFriend(w, r, "")
	})

	mux.HandleFunc("/api/v1/chat/friends/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "DELETE or POST required")
			return
		}
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/chat/friends/"), "/")
		if rest == "" || strings.Contains(rest, "/") {
			writeErr(w, http.StatusBadRequest, "无效的好友路径参数")
			return
		}
		handleRemoveFriend(w, r, rest)
	})

	mux.HandleFunc("/api/v1/chat/lan-peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"peers":  chatSvc.ListLANPeers(u.ID),
			"status": chatSvc.LANDiscoveryStatus(),
		})
	})

	mux.HandleFunc("/api/v1/chat/groups/personal", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			Name      string   `json:"name"`
			MemberIDs []string `json:"memberIds"`
			FriendIDs []string `json:"friendIds"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "个人建群请求格式无效")
			return
		}
		ids := req.FriendIDs
		if len(ids) == 0 {
			ids = req.MemberIDs
		} else if len(req.MemberIDs) > 0 {
			ids = append(ids, req.MemberIDs...)
		}
		actor := chatActor(r, mode, u.ID, u.DisplayName, "")
		ch, err := chatSvc.CreatePersonalGroup(buildPersonalPeer(u, actor), req.Name, ids)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"group":   ch,
			"channel": ch,
		})
	})

	mux.HandleFunc("/api/v1/chat/groups/invite", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			GroupID   string   `json:"groupId"`
			ChannelID string   `json:"channelId"`
			FriendIDs []string `json:"friendIds"`
			MemberIDs []string `json:"memberIds"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "邀请好友入群请求格式无效")
			return
		}
		ids := req.FriendIDs
		if len(ids) == 0 {
			ids = req.MemberIDs
		}
		actor := chatActor(r, mode, u.ID, u.DisplayName, "")
		ch, err := chatSvc.InviteFriendsToGroup(actor, defaultStr(req.ChannelID, req.GroupID), ids)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"group":   ch,
			"channel": ch,
		})
	})

	mux.HandleFunc("/api/v1/chat/groups/leave", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, ok := requireAuthAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			GroupID   string `json:"groupId"`
			ChannelID string `json:"channelId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "退群请求格式无效")
			return
		}
		actor := chatActor(r, mode, u.ID, u.DisplayName, "")
		if err := chatSvc.LeavePersonalGroup(actor, defaultStr(req.ChannelID, req.GroupID)); err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
}
