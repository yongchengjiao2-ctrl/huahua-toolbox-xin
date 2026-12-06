package assistant831

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Session831Info is the sanitized public status view of an active 831 session.
// Raw tokens and cookies are NEVER exposed in JSON responses and NEVER persisted to disk in plaintext.
type Session831Info struct {
	Connected         bool      `json:"connected"`
	Verified          bool      `json:"verified"`
	BaseURL           string    `json:"baseUrl"`
	HasToken          bool      `json:"hasToken"`
	HasCookie         bool      `json:"hasCookie"`
	Source            string    `json:"source,omitempty"`
	CurrentCreationID string    `json:"currentCreationId,omitempty"`
	AccountID         string    `json:"accountId,omitempty"`
	AccountName       string    `json:"accountName,omitempty"`
	Phone             string    `json:"phone,omitempty"`
	Balance           string    `json:"balance,omitempty"`
	LastError         string    `json:"lastError,omitempty"`
	SyncedAt          time.Time `json:"syncedAt,omitempty"`
	VerifiedAt        time.Time `json:"verifiedAt,omitempty"`
}

type stored831Session struct {
	info   Session831Info
	token  string
	cookie string
}

// SessionVault stores 831 authentication credentials strictly in memory per user ID.
type SessionVault struct {
	mu      sync.RWMutex
	entries map[string]*stored831Session
}

func NewSessionVault() *SessionVault {
	return &SessionVault{
		entries: make(map[string]*stored831Session),
	}
}

func normalizeVaultUser(userID string) string {
	u := strings.TrimSpace(userID)
	if u == "" {
		return "local-admin"
	}
	return u
}

func (v *SessionVault) Set(userID, baseURL, token, cookie, source, creationID string) Session831Info {
	uid := normalizeVaultUser(userID)
	normBase := NormalizeGatewayOrigin(baseURL)
	cleanTok := strings.TrimSpace(strings.Trim(token, `"`))
	if strings.HasPrefix(strings.ToLower(cleanTok), "bearer ") {
		cleanTok = strings.TrimSpace(cleanTok[7:])
	}
	cleanCookie := strings.TrimSpace(cookie)

	// Allow users to paste a combined Cookie/Token string into either field cleanly.
	if cleanTok == "" && cleanCookie != "" {
		ck, tk := parseSessionCredential(cleanCookie)
		cleanCookie = ck
		cleanTok = tk
	} else if cleanCookie == "" && strings.Contains(cleanTok, "=") && strings.Contains(cleanTok, ";") {
		ck, tk := parseSessionCredential(cleanTok)
		cleanCookie = ck
		cleanTok = tk
	}

	now := time.Now()
	v.mu.Lock()
	defer v.mu.Unlock()
	prev := v.entries[uid]
	entry := &stored831Session{
		token:  cleanTok,
		cookie: cleanCookie,
		info: Session831Info{
			Connected:         cleanTok != "" || cleanCookie != "",
			Verified:          false,
			BaseURL:           normBase,
			HasToken:          cleanTok != "",
			HasCookie:         cleanCookie != "",
			Source:            defaultNonEmpty(strings.TrimSpace(source), "manual"),
			CurrentCreationID: strings.TrimSpace(creationID),
			SyncedAt:          now,
		},
	}
	if prev != nil {
		if entry.info.CurrentCreationID == "" {
			entry.info.CurrentCreationID = prev.info.CurrentCreationID
		}
		// Keep previous token if sync came with only cookie update
		if entry.token == "" && prev.token != "" && entry.cookie != "" {
			entry.token = prev.token
			entry.info.HasToken = true
		}
		if entry.cookie == "" && prev.cookie != "" && entry.token != "" {
			entry.cookie = prev.cookie
			entry.info.HasCookie = true
		}
		entry.info.Connected = entry.token != "" || entry.cookie != ""
	}
	v.entries[uid] = entry
	return entry.info
}

func (v *SessionVault) UpdateVerified(userID string, verified bool, userInfo *RemoteUserInfo, errMsg string) Session831Info {
	uid := normalizeVaultUser(userID)
	v.mu.Lock()
	defer v.mu.Unlock()
	entry := v.entries[uid]
	if entry == nil {
		return Session831Info{BaseURL: DefaultGatewayOrigin, LastError: errMsg}
	}
	entry.info.Verified = verified
	entry.info.VerifiedAt = time.Now()
	entry.info.LastError = strings.TrimSpace(errMsg)
	if userInfo != nil {
		entry.info.AccountID = userInfo.ID
		entry.info.AccountName = firstNonEmpty(userInfo.Nickname, userInfo.Username, userInfo.Phone, userInfo.ID)
		entry.info.Phone = userInfo.Phone
		entry.info.Balance = userInfo.Balance
	}
	return entry.info
}

func (v *SessionVault) SetCurrentCreation(userID, creationID string) {
	uid := normalizeVaultUser(userID)
	cid := strings.TrimSpace(creationID)
	if cid == "" {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if entry := v.entries[uid]; entry != nil {
		entry.info.CurrentCreationID = cid
	}
}

func (v *SessionVault) Clear(userID string) {
	uid := normalizeVaultUser(userID)
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.entries, uid)
}

func (v *SessionVault) Status(userID string) Session831Info {
	uid := normalizeVaultUser(userID)
	v.mu.RLock()
	defer v.mu.RUnlock()
	if entry := v.entries[uid]; entry != nil {
		return entry.info
	}
	return Session831Info{
		Connected: false,
		Verified:  false,
		BaseURL:   DefaultGatewayOrigin,
	}
}

func (v *SessionVault) Credentials(userID string) (baseURL, encodedCred string, info Session831Info, ok bool) {
	uid := normalizeVaultUser(userID)
	v.mu.RLock()
	defer v.mu.RUnlock()
	entry := v.entries[uid]
	if entry == nil || (entry.token == "" && entry.cookie == "") {
		return DefaultGatewayOrigin, "", Session831Info{BaseURL: DefaultGatewayOrigin}, false
	}
	return entry.info.BaseURL, EncodeSessionAuth(entry.token, entry.cookie), entry.info, true
}

// SyncSessionRequest is posted by Browser831Host.cs (auto-sync) or frontend manual token paste.
type SyncSessionRequest struct {
	BaseURL           string `json:"baseUrl"`
	Token             string `json:"token"`
	Cookie            string `json:"cookie"`
	Source            string `json:"source"`
	CurrentCreationID string `json:"currentCreationId"`
	SkipVerify        bool   `json:"skipVerify,omitempty"`
}

func (s *Service) SyncSession(ctx context.Context, userID string, req SyncSessionRequest) (Session831Info, error) {
	if s.vault == nil {
		s.vault = NewSessionVault()
	}
	info := s.vault.Set(userID, req.BaseURL, req.Token, req.Cookie, req.Source, req.CurrentCreationID)
	if !info.Connected {
		return info, fmt.Errorf("%w: 请提供有效的 831 Token 或 Cookie，或在内置浏览器登录 w2.831xz.com", ErrInvalidInput)
	}
	if req.SkipVerify {
		return info, nil
	}
	return s.VerifySession(ctx, userID), nil
}

func (s *Service) VerifySession(ctx context.Context, userID string) Session831Info {
	if s.vault == nil {
		return Session831Info{BaseURL: DefaultGatewayOrigin}
	}
	baseURL, cred, info, ok := s.vault.Credentials(userID)
	if !ok {
		return info
	}
	cli := s.LiveClient(baseURL)
	userInfo, err := cli.FetchLoginUserInfo(ctx, cred)
	if err != nil {
		return s.vault.UpdateVerified(userID, false, nil, err.Error())
	}
	return s.vault.UpdateVerified(userID, true, userInfo, "")
}

func (s *Service) GetSessionStatus(ctx context.Context, userID string, verifyRemote bool) Session831Info {
	if s.vault == nil {
		return Session831Info{BaseURL: DefaultGatewayOrigin}
	}
	if verifyRemote {
		return s.VerifySession(ctx, userID)
	}
	return s.vault.Status(userID)
}

func (s *Service) ClearSession(userID string) {
	if s.vault != nil {
		s.vault.Clear(userID)
	}
}

func (s *Service) requireRemoteClient(userID, overrideBaseURL string) (*LiveClient, string, Session831Info, error) {
	if s.vault == nil {
		return nil, "", Session831Info{}, ErrSessionExpired
	}
	baseURL, cred, info, ok := s.vault.Credentials(userID)
	if !ok {
		return nil, "", info, ErrSessionExpired
	}
	if strings.TrimSpace(overrideBaseURL) != "" {
		baseURL = NormalizeGatewayOrigin(overrideBaseURL)
	}
	return s.LiveClient(baseURL), cred, info, nil
}
