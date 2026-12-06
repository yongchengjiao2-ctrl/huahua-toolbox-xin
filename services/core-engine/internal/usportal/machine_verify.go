package usportal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/licensing"
)

const (
	machineVerifyTTL       = 15 * time.Minute
	machineVerifyAlphabet  = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	ErrCodeMachineVerify   = "MACHINE_VERIFY_CODE_INVALID"
	ErrCodeMachineExpired  = "MACHINE_VERIFY_CODE_EXPIRED"
)

type machineVerifyEntry struct {
	Code      string    `json:"code"`
	MachineID string    `json:"machineId"`
	ClientIP  string    `json:"clientIp,omitempty"`
	Used      bool      `json:"used"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type machineVerifyDisk struct {
	Entries map[string]*machineVerifyEntry `json:"entries"`
}

var (
	mvRegistryMu sync.Mutex
	mvStores     = map[string]*machineVerifyStore{}
)

type machineVerifyStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries map[string]*machineVerifyEntry
}

func (s *Service) machineVerifyStore() *machineVerifyStore {
	dir := filepath.Clean(s.cfg.DataDir)
	mvRegistryMu.Lock()
	defer mvRegistryMu.Unlock()
	st, ok := mvStores[dir]
	if !ok {
		st = &machineVerifyStore{
			path:    filepath.Join(dir, "machine_verify_codes.json"),
			entries: make(map[string]*machineVerifyEntry),
		}
		mvStores[dir] = st
	}
	return st
}

func (st *machineVerifyStore) ensureLoadedLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	raw, err := os.ReadFile(st.path)
	if err != nil || len(raw) == 0 {
		return
	}
	var disk machineVerifyDisk
	if json.Unmarshal(raw, &disk) == nil && disk.Entries != nil {
		st.entries = disk.Entries
	}
}

func (st *machineVerifyStore) saveLocked() {
	_ = os.MkdirAll(filepath.Dir(st.path), 0o755)
	raw, err := json.MarshalIndent(machineVerifyDisk{Entries: st.entries}, "", "  ")
	if err != nil {
		return
	}
	tmp := st.path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, st.path)
	}
}

func generateMachineVerifyCode() (string, error) {
	max := big.NewInt(int64(len(machineVerifyAlphabet)))
	buf := make([]byte, 8)
	for i := range buf {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = machineVerifyAlphabet[n.Int64()]
	}
	return fmt.Sprintf("HHV-%s-%s", string(buf[:4]), string(buf[4:])), nil
}

func normalizeMachineCodeInput(raw string) (string, error) {
	trimmed := strings.ToUpper(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请输入本机设备机器码（如 HHM-...）", nil)
	}
	if norm, ok := licensing.ValidateMachineID(trimmed); ok {
		return norm, nil
	}
	if len(trimmed) < 6 || len(trimmed) > 80 {
		return "", newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法，请复制客户端显示的完整本机码", nil)
	}
	return trimmed, nil
}

// IssueMachineVerifyCode binds a freshly generated website verification code (HHV-XXXX-XXXX) to machineID.
func (s *Service) IssueMachineVerifyCode(machineID, clientIP string) (*machineVerifyEntry, error) {
	normMach, err := normalizeMachineCodeInput(machineID)
	if err != nil {
		return nil, err
	}
	code, err := generateMachineVerifyCode()
	if err != nil {
		return nil, err
	}
	now := s.now()
	entry := &machineVerifyEntry{
		Code:      code,
		MachineID: normMach,
		ClientIP:  strings.TrimSpace(clientIP),
		Used:      false,
		CreatedAt: now,
		ExpiresAt: now.Add(machineVerifyTTL),
	}

	st := s.machineVerifyStore()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureLoadedLocked()

	// Prune stale entries & keep the latest code active for this machine
	for k, existing := range st.entries {
		if existing == nil || existing.Used || now.After(existing.ExpiresAt) {
			delete(st.entries, k)
		}
	}
	st.entries[code] = entry
	st.saveLocked()

	cp := *entry
	return &cp, nil
}

// VerifyAndConsumeMachineCode checks that verifyCode matches machineID, is unexpired, and marks it used.
func (s *Service) VerifyAndConsumeMachineCode(machineID, verifyCode string) error {
	normMach, err := normalizeMachineCodeInput(machineID)
	if err != nil {
		return err
	}
	normCode := strings.ToUpper(strings.TrimSpace(verifyCode))
	if normCode == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeMachineVerify, "请输入从官网通过本机码匹配获取的绑定验证码", nil)
	}

	now := s.now()
	st := s.machineVerifyStore()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureLoadedLocked()

	entry, ok := st.entries[normCode]
	if !ok || entry == nil {
		return newPortalError(http.StatusBadRequest, ErrCodeMachineVerify, "绑定验证码无效，请先复制本机码到官网匹配生成最新验证码", nil)
	}
	if entry.Used {
		return newPortalError(http.StatusBadRequest, ErrCodeMachineVerify, "该绑定验证码已使用，请在官网重新获取", nil)
	}
	if now.After(entry.ExpiresAt) {
		delete(st.entries, normCode)
		st.saveLocked()
		return newPortalError(http.StatusBadRequest, ErrCodeMachineExpired, "绑定验证码已过期（有效期15分钟），请在官网重新生成", nil)
	}
	if !strings.EqualFold(entry.MachineID, normMach) {
		return newPortalError(http.StatusBadRequest, ErrCodeMachineVerify, "验证码与当前设备本机码不匹配，请确认官网输入的本机码完全一致", nil)
	}

	entry.Used = true
	st.saveLocked()
	return nil
}

// MachineRegisterRequest registers a new account using a website-issued one-machine-one-code verification code.
type MachineRegisterRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Phone       string `json:"phone,omitempty"`
	MachineID   string `json:"machineId"`
	VerifyCode  string `json:"verifyCode"`
}

func (s *Service) RegisterUserWithMachineCode(ctx context.Context, req MachineRegisterRequest, clientIP string) (*AuthSuccessResponse, error) {
	siteCfg, _ := s.store.GetSiteConfig(ctx)
	if siteCfg != nil && !siteCfg.AllowFreeRegister {
		return nil, newPortalError(http.StatusForbidden, ErrCodeRegisterClosed, "站点管理员当前已暂停开放注册", nil)
	}

	username := strings.ToLower(strings.TrimSpace(req.Username))
	if !reUsername.MatchString(username) || username == "local-admin" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeUsernameInvalid, "用户名需为 3~48 位字母、数字或 _ . -，且不可使用保留名称", nil)
	}
	if len(req.Password) < 6 {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, "登录密码长度不能少于 6 位", nil)
	}

	var phone string
	if strings.TrimSpace(req.Phone) != "" {
		normPhone, pErr := NormalizeAndValidatePhone(req.Phone)
		if pErr != nil {
			return nil, pErr
		}
		phone = normPhone
		if _, exists, err := s.store.GetUserByPhone(ctx, phone); err != nil {
			return nil, err
		} else if exists {
			return nil, newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已注册，请直接登录", nil)
		}
	}

	if _, exists, err := s.store.GetUserByUsername(ctx, username); err != nil {
		return nil, err
	} else if exists {
		return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
	}
	if s.cfg.Auth != nil {
		if _, exists := s.cfg.Auth.FindUser(username); exists {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
		}
	}

	normMach, err := normalizeMachineCodeInput(req.MachineID)
	if err != nil {
		return nil, err
	}
	if s.cfg.Licensing != nil {
		if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", normMach, false, clientIP); bErr != nil {
			return nil, bErr
		}
	}

	// Strictly validate & consume website-issued one-machine-one-code binding code
	if err := s.VerifyAndConsumeMachineCode(normMach, req.VerifyCode); err != nil {
		return nil, err
	}

	now := s.now()
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = username
	}
	saltHex, hashHex, err := hashPasswordPBKDF2(req.Password, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, err := s.cfg.Auth.Register(username, req.Password, displayName)
		if err != nil {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, err.Error(), nil)
		}
		if phone != "" {
			if updatedAuth, updErr := s.cfg.Auth.UpdateProfile(authUser.ID, displayName, "", "", phone); updErr == nil && updatedAuth != nil {
				authUser = updatedAuth
			}
		}
		userID = authUser.ID
		role = string(authUser.Role)
		friendCode = authUser.FriendCode
		token = authTok
	}

	portalUser := &PortalUser{
		ID:                 userID,
		Username:           username,
		DisplayName:        displayName,
		Phone:              phone,
		PhoneVerified:      false,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "machine_code_portal",
		LastMachineID:      normMach,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.store.CreateUser(ctx, portalUser); err != nil {
		return nil, err
	}
	if token == "" {
		token, err = s.issueAccessTokenForUser(portalUser)
		if err != nil {
			return nil, err
		}
	}

	if s.cfg.Licensing != nil {
		_ = s.cfg.Licensing.ValidateAndBindAccountMachine(portalUser.ID, portalUser.Username, normMach, portalUser.Role == "admin", clientIP)
	}
	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(portalUser.ID, portalUser.DisplayName)
	}

	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		IsNewUser:   true,
		User:        portalUser.PublicView(true),
		MachineID:   normMach,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, portalUser, resp)
	return resp, nil
}

func (s *Service) handleLocalMachineCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	machineID := strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	fingerprint := ""
	if s.cfg.Licensing != nil {
		hw := s.cfg.Licensing.HostIdentity()
		if machineID == "" {
			machineID = hw.MachineID
		}
		fingerprint = hw.FingerprintHash
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"machineId":       machineID,
		"fingerprintHash": fingerprint,
		"verifyPortalUrl": "/portal#machine-verify",
	})
}

func (s *Service) handleIssueMachineVerifyCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req struct {
		MachineID string `json:"machineId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	entry, err := s.IssueMachineVerifyCode(req.MachineID, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"verifyCode":  entry.Code,
		"machineId":   entry.MachineID,
		"expiresAt":   entry.ExpiresAt,
		"ttlSeconds":  int(machineVerifyTTL.Seconds()),
		"message":     "一机一码绑定验证码已生成，请返回客户端输入完成注册绑定（15分钟内有效）",
	})
}

func (s *Service) handleRegisterMachine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req MachineRegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "注册参数格式无效", nil))
		return
	}
	if req.MachineID == "" {
		req.MachineID = strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	}
	if req.MachineID == "" && s.cfg.Licensing != nil {
		req.MachineID = s.cfg.Licensing.HostIdentity().MachineID
	}
	res, err := s.RegisterUserWithMachineCode(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
