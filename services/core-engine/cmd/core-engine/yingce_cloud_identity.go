package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// HC-21：本机模式登录云端账号时，画布身份必须由令牌证明。
//
// 云端令牌本机验不了签，所以拿它向云端问一次「这是谁」，记住 令牌 → 账号 的对应关系（同一令牌永远属于同一账号，
// 令牌是否仍有效由云端在每次扣费时判断）。宿主传来的 hh_uid 谁都能写，只在令牌证明它是本人时才采用：
//   - 令牌有效：身份以云端返回的账号为准，hh_uid 写成别人也没用；令牌只存到这个账号名下；
//   - 令牌无效或没有令牌：不采用 hh_uid，更不会用到别人之前存下的令牌。
// 落盘的只有「云端地址 + 令牌」的 SHA-256 和账号资料，用于断网时仍能认出本人；令牌本身只在内存。

const (
	cloudIdentityRecheck  = 10 * time.Minute // 多久重新向云端核实一次
	cloudIdentityRejected = 30 * time.Second // 被云端拒绝的令牌，这段时间内不再重复询问
	cloudIdentityKeep     = 90 * 24 * time.Hour
)

type cloudIdentity struct {
	UserID      string    `json:"userId"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Server      string    `json:"server"`
	VerifiedAt  time.Time `json:"verifiedAt"`
	rejectedAt  time.Time
}

var errCloudTokenRejected = errors.New("cloud rejected token")

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *yingceSidecarManager) remoteServer() string {
	if m.mode == "server" || m.remoteURL == nil {
		return ""
	}
	return m.remoteURL()
}

func (m *yingceSidecarManager) cloudIdentityFile() string {
	if strings.TrimSpace(m.dataDir) == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "yingce-cloud-identities.json")
}

// verifyCanvasToken 认定画布请求的云端身份。本机记录了云端地址就向它核实；没记录时（工具箱「连接云端」模式）
// 向官网核实。claimsLocal 为真表示请求自称的是本机账号，令牌既然过不了本机验证，就不再拿去问官网。
func (m *yingceSidecarManager) verifyCanvasToken(token string, claimsLocal bool) (cloudIdentity, bool) {
	if server := m.remoteServer(); server != "" {
		return m.verifyCloudToken(server, token)
	}
	if m.mode == "server" || token == "" || claimsLocal {
		return cloudIdentity{}, false
	}
	for _, server := range m.officialServers() {
		if id, ok := m.verifyCloudToken(server, token); ok {
			return id, true
		}
	}
	return cloudIdentity{}, false
}

func (m *yingceSidecarManager) officialServers() []string {
	if m.officialURLs != nil {
		return m.officialURLs()
	}
	var out []string
	for origin := range officialCloudOrigins() {
		out = append(out, origin)
	}
	sort.Strings(out)
	return out
}

// verifyCloudToken 向 server 核实令牌属于谁；返回 false 表示不能证明身份。
func (m *yingceSidecarManager) verifyCloudToken(server, token string) (cloudIdentity, bool) {
	if token == "" || server == "" {
		return cloudIdentity{}, false
	}
	key := tokenHash(server + "\n" + token)
	m.cloudMu.Lock()
	defer m.cloudMu.Unlock() // 同一时刻只核实一次，避免页面首屏的并发请求重复询问
	if m.cloudIDs == nil {
		m.cloudIDs = map[string]cloudIdentity{}
		if path := m.cloudIdentityFile(); path != "" {
			if raw, err := os.ReadFile(path); err == nil {
				_ = json.Unmarshal(raw, &m.cloudIDs)
			}
			if m.cloudIDs == nil {
				m.cloudIDs = map[string]cloudIdentity{}
			}
		}
	}
	known, ok := m.cloudIDs[key]
	if ok && !known.rejectedAt.IsZero() && time.Since(known.rejectedAt) < cloudIdentityRejected {
		return cloudIdentity{}, false
	}
	verified := ok && known.UserID != "" && known.rejectedAt.IsZero()
	if verified && time.Since(known.VerifiedAt) < cloudIdentityRecheck {
		return known, true
	}
	fresh, err := fetchCloudIdentity(server, token)
	switch {
	case err == nil:
		m.cloudIDs[key] = fresh
		m.saveCloudIdentitiesLocked()
		return fresh, true
	case errors.Is(err, errCloudTokenRejected):
		m.cloudIDs[key] = cloudIdentity{Server: server, rejectedAt: time.Now()}
		m.saveCloudIdentitiesLocked()
		return cloudIdentity{}, false
	default: // 连不上云端：以前核实过的仍认本人，但没核实过的不认
		return known, verified
	}
}

func (m *yingceSidecarManager) saveCloudIdentitiesLocked() {
	keep := map[string]cloudIdentity{}
	for key, id := range m.cloudIDs {
		if id.UserID != "" && time.Since(id.VerifiedAt) < cloudIdentityKeep {
			keep[key] = id
		} else if id.UserID != "" || time.Since(id.rejectedAt) > cloudIdentityRejected {
			delete(m.cloudIDs, key)
		}
	}
	path := m.cloudIdentityFile()
	if path == "" {
		return
	}
	raw, err := json.Marshal(keep)
	if err != nil {
		return
	}
	if err := os.WriteFile(path+".tmp", raw, 0o600); err == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

func fetchCloudIdentity(server, token string) (cloudIdentity, error) {
	req, err := http.NewRequest(http.MethodGet, server+"/api/v1/auth/me", nil)
	if err != nil {
		return cloudIdentity{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 6 * time.Second, CheckRedirect: rejectCanvasRedirect}).Do(req)
	if err != nil {
		return cloudIdentity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return cloudIdentity{}, errCloudTokenRejected
	}
	var me struct {
		User *struct {
			ID          string `json:"id"`
			Username    string `json:"username"`
			DisplayName string `json:"displayName"`
		} `json:"user"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&me); err != nil || resp.StatusCode != http.StatusOK {
		return cloudIdentity{}, errors.New("cloud identity unavailable")
	}
	if me.User == nil || strings.TrimSpace(me.User.ID) == "" || me.User.ID == "local-admin" {
		return cloudIdentity{}, errCloudTokenRejected
	}
	return cloudIdentity{UserID: me.User.ID, Username: me.User.Username, DisplayName: me.User.DisplayName, Server: server, VerifiedAt: time.Now()}, nil
}

// rememberUserToken 保存账号的云端令牌，供网关转发使用。只存云端确认过属于该账号的令牌。
func (m *yingceSidecarManager) rememberUserToken(uid, token string) {
	if uid == "" || uid == "local-admin" || token == "" || m.mode == "server" {
		return
	}
	// A local login is never a cloud credential. Linked desktop sessions are
	// installed by serveCanvasSession after verifying both accounts.
	if m.isLocalAccount(uid) {
		return
	}
	if s := m.cloudSession(uid); s.ownerHash == tokenHash(token) && s.token != "" {
		return
	}
	id, ok := m.verifyCanvasToken(token, false)
	if !ok || id.UserID != uid || !m.allowedCanvasServer(id.Server) {
		return
	}
	m.storeCanvasSession(uid, token, id.Server, token)
}

func (m *yingceSidecarManager) storedUserToken(uid string) string {
	if uid == "" {
		return ""
	}
	return m.cloudSession(uid).token
}

// forgetUserToken 在退出登录、切换账号时清掉旧令牌。只有拿着这个令牌的人才能清掉它。
func (m *yingceSidecarManager) forgetUserToken(token string) {
	if token == "" {
		return
	}
	m.userTokenMu.Lock()
	defer m.userTokenMu.Unlock()
	for uid, stored := range m.userTokens {
		if stored.ownerHash == tokenHash(token) || stored.token == token {
			delete(m.userTokens, uid)
		}
	}
}

var canvasSessionCookies = []string{"huahua_canvas_token", "huahua_canvas_uid", "huahua_canvas_uname", "huahua_canvas_disp", "huahua_canvas_role"}

const canvasLogoutPath = "/yingce-canvas/session/logout"

// serveCanvasLogout：工具箱退出登录时调用，清掉画布 Cookie 和存下的令牌。
func (m *yingceSidecarManager) serveCanvasLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if c, err := r.Cookie("huahua_canvas_token"); err == nil {
		m.forgetUserToken(strings.TrimSpace(c.Value))
	}
	for _, name := range canvasSessionCookies {
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/yingce-canvas", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
