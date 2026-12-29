package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A desktop account can be paired with a different website user ID. Its local
// membership file is never a substitute for that website's wallet. Forward
// only these authenticated reads, never the desktop cookie or an arbitrary URL.
func (m *yingceSidecarManager) serveCloudCanvasWallet(w http.ResponseWriter, r *http.Request, path, uid string) bool {
	if path != "/teams/credit-overview" {
		rest, ok := strings.CutPrefix(path, "/teams/")
		team, tail, _ := strings.Cut(rest, "/")
		if !ok || !canvasTeamIDPattern.MatchString(team) || (tail != "wallet" && tail != "wallet/ledger") {
			return false
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if m.mode != "local" {
		return false
	}
	session := m.cloudSession(uid)
	if session.server == "" && session.token == "" && !session.requireLogin {
		return false
	}
	expired := func() {
		writeCanvasEnvelope(w, http.StatusUnauthorized, nil, "画布账号已变更或登录已过期，请从花花工具箱重新打开画布")
	}
	unavailable := func() {
		writeCanvasEnvelope(w, http.StatusBadGateway, nil, "暂时无法读取官网积分，请检查网络后刷新")
	}
	owner := m.canvasTokenFromRequest(r)
	if owner == "" || session.ownerHash != tokenHash(owner) || session.token == "" || !m.allowedCanvasServer(session.server) {
		expired()
		return true
	}
	target := session.server + "/yingce-canvas/api" + path
	if strings.HasSuffix(path, "/ledger") {
		q := url.Values{}
		for _, name := range []string{"page", "pageSize"} {
			if v := r.URL.Query().Get(name); v != "" && len(v) < 12 {
				q.Set(name, v)
			}
		}
		if len(q) != 0 {
			target += "?" + q.Encode()
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		unavailable()
		return true
	}
	req.Header.Set("Authorization", "Bearer "+session.token)
	req.Header.Set("Accept", "application/json")
	client := http.Client{CheckRedirect: rejectCanvasRedirect}
	resp, err := client.Do(req)
	if err != nil {
		unavailable()
		return true
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		expired()
		return true
	case http.StatusNotFound, http.StatusForbidden:
		writeCanvasEnvelope(w, resp.StatusCode, nil, "无法访问此积分账户")
		return true
	case http.StatusOK:
	default:
		unavailable()
		return true
	}
	const maxBody = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	var result struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, &result) != nil || result.Code == nil || *result.Code != 0 || len(result.Data) == 0 || result.Data[0] != '{' {
		unavailable()
		return true
	}
	if path == "/teams/credit-overview" {
		var check struct {
			Personal struct {
				Available *int64 `json:"availableMicrocredits"`
				Reserved  *int64 `json:"reservedMicrocredits"`
			}
			Spaces []json.RawMessage
		}
		if json.Unmarshal(result.Data, &check) != nil || check.Personal.Available == nil || check.Personal.Reserved == nil || check.Spaces == nil {
			unavailable()
			return true
		}
	}
	if m.cloudSession(uid) != session {
		expired()
		return true
	}
	writeCanvasEnvelope(w, http.StatusOK, result.Data, "")
	return true
}
