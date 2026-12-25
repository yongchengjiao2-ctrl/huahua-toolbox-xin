package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type AccountStatus string

const (
	StatusActive   AccountStatus = "active"
	StatusRevoked  AccountStatus = "revoked"
	StatusDisabled AccountStatus = "disabled"
)

const (
	defaultPBKDF2Iterations    = 100_000
	pbkdf2KeyLen               = 32
	defaultTokenTTL            = 7 * 24 * time.Hour
	defaultLoginAccountMaxFail = 5
	defaultLoginIPMaxFail      = 8
	defaultLoginFailWindow     = 15 * time.Minute
	defaultLoginBaseBackoff    = 30 * time.Second
	defaultLoginMaxBackoff     = 15 * time.Minute
)

var (
	ErrUnauthorized         = errors.New("未登录或访问令牌无效")
	ErrTokenExpired         = errors.New("登录令牌已过期，请重新登录")
	ErrAccountRevoked       = errors.New("账号已被撤销或令牌已失效")
	ErrForbidden            = errors.New("需要管理员权限")
	ErrTooManyLoginAttempts = errors.New("登录失败次数过多，已触发安全限流保护，请稍后再试")
	// ErrSessionReplaced：同一账号已在另一台电脑登录，本机令牌随之失效（一次只允许一台主机在线）。
	ErrSessionReplaced = errors.New("该账号已在另一台电脑登录，本机已自动退出")
	// ErrPasswordNotSaved：密码没有写进磁盘，内存已恢复成旧密码。
	ErrPasswordNotSaved = errors.New("密码保存失败，请检查存储目录写入权限和磁盘空间")
)

// RateLimitError carries HTTP 429 metadata and retry-after duration for login brute-force protection.
type RateLimitError struct {
	Message    string
	HTTPStatus int
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string   { return e.Message }
func (e *RateLimitError) Unwrap() error   { return ErrTooManyLoginAttempts }
func (e *RateLimitError) StatusCode() int { return http.StatusTooManyRequests }

// HTTPStatusFromError maps canonical auth errors to their HTTP status codes (429 / 401 / 403 / 400).
func HTTPStatusFromError(err error) int {
	if err == nil {
		return http.StatusOK
	}
	var rlErr *RateLimitError
	if errors.As(err, &rlErr) || errors.Is(err, ErrTooManyLoginAttempts) {
		return http.StatusTooManyRequests
	}
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrAccountRevoked) {
		return http.StatusForbidden
	}
	if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrTokenExpired) || errors.Is(err, ErrSessionReplaced) {
		return http.StatusUnauthorized
	}
	return http.StatusBadRequest
}

type UserAccount struct {
	ID           string        `json:"id"`
	Username     string        `json:"username"`
	DisplayName  string        `json:"displayName"`
	AvatarURL    string        `json:"avatarUrl,omitempty"`
	Signature    string        `json:"signature,omitempty"`
	Phone        string        `json:"phone,omitempty"`
	FriendCode   string        `json:"friendCode,omitempty"`
	PasswordHash string        `json:"passwordHash,omitempty"`
	PasswordSalt string        `json:"passwordSalt,omitempty"`
	Iterations   int           `json:"iterations,omitempty"`
	Role         Role          `json:"role"`
	Status       AccountStatus `json:"status"`
	TokenVersion int64         `json:"tokenVersion"`
	RevokeReason string        `json:"revokeReason,omitempty"`
	RevokedAt    *time.Time    `json:"revokedAt,omitempty"`
	LastLoginAt  *time.Time    `json:"lastLoginAt,omitempty"`
	// 单机在线：最近一次登录的主机机器码，以及因换机登录而作废旧令牌时的令牌版本。
	ActiveMachineID       string     `json:"activeMachineId,omitempty"`
	SessionReplacedAt     *time.Time `json:"sessionReplacedAt,omitempty"`
	SessionReplaceVersion int64      `json:"sessionReplaceVersion,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

// User is an alias for UserAccount for concise personal-account callers.
type User = UserAccount

func (u UserAccount) PublicView() UserAccount {
	u.PasswordHash = ""
	u.PasswordSalt = ""
	u.Iterations = 0
	return u
}

type TokenClaims struct {
	UserID       string `json:"userId"`
	Subject      string `json:"sub"`
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	Role         Role   `json:"role"`
	TokenVersion int64  `json:"tokenVersion"`
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
}

type persistedAuthStore struct {
	Users map[string]*UserAccount `json:"users"`
}

type loginRateEntry struct {
	Failures    int
	WindowStart time.Time
	LockedUntil time.Time
	LastAttempt time.Time
}

type loginRateConfig struct {
	accountMaxFails int
	ipMaxFails      int
	window          time.Duration
	baseBackoff     time.Duration
	maxBackoff      time.Duration
}

type Service struct {
	mu            sync.RWMutex
	rateMu        sync.Mutex
	mode          string // "local" | "server"
	dataDir       string
	storageFile   string
	jwtSecret     []byte
	tokenTTL      time.Duration
	now           func() time.Time
	users         map[string]*UserAccount
	revokeHooks   []func(userID string)
	loginFailures map[string]*loginRateEntry
	rateCfg       loginRateConfig
}

func NewService(dataDir, mode string) (*Service, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	if mode != "server" {
		mode = "local"
	}
	secret, err := loadOrCreateJWTSecret(dataDir)
	if err != nil {
		return nil, err
	}
	s := &Service{
		mode:          mode,
		dataDir:       dataDir,
		storageFile:   filepath.Join(dataDir, "auth_users_v6.json"),
		jwtSecret:     secret,
		tokenTTL:      defaultTokenTTL,
		now:           time.Now,
		users:         make(map[string]*UserAccount),
		loginFailures: make(map[string]*loginRateEntry),
		rateCfg: loginRateConfig{
			accountMaxFails: defaultLoginAccountMaxFail,
			ipMaxFails:      defaultLoginIPMaxFail,
			window:          defaultLoginFailWindow,
			baseBackoff:     defaultLoginBaseBackoff,
			maxBackoff:      defaultLoginMaxBackoff,
		},
	}
	_ = s.load()
	s.backfillFriendCodes()
	if mode == "local" {
		s.ensureLocalAdmin()
	}
	adminUser := strings.TrimSpace(os.Getenv("HUAHUA_ADMIN_USER"))
	adminPass := os.Getenv("HUAHUA_ADMIN_PASSWORD")
	if adminUser == "" || adminPass == "" {
		adminUser = strings.TrimSpace(os.Getenv("HUAHUA_BOOTSTRAP_ADMIN_USER"))
		adminPass = os.Getenv("HUAHUA_BOOTSTRAP_ADMIN_PASSWORD")
	}
	if adminUser != "" && adminPass != "" {
		if err := s.bootstrapFromEnv(adminUser, adminPass, os.Getenv("HUAHUA_ADMIN_PASSWORD_RESET") == "1"); err != nil {
			return nil, fmt.Errorf("初始化环境变量管理员账号失败: %w", err)
		}
	}
	return s, nil
}

// SetClock overrides the internal clock for deterministic token expiry and login rate-limit tests.
func (s *Service) SetClock(nowFn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if nowFn == nil {
		s.now = time.Now
		return
	}
	s.now = nowFn
}

// SetLoginRateLimitConfig tunes the login failure rate limiter (useful for production tuning or fast tests).
func (s *Service) SetLoginRateLimitConfig(accountMaxFails, ipMaxFails int, window, baseBackoff, maxBackoff time.Duration) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if accountMaxFails > 0 {
		s.rateCfg.accountMaxFails = accountMaxFails
	}
	if ipMaxFails > 0 {
		s.rateCfg.ipMaxFails = ipMaxFails
	}
	if window > 0 {
		s.rateCfg.window = window
	}
	if baseBackoff > 0 {
		s.rateCfg.baseBackoff = baseBackoff
	}
	if maxBackoff > 0 {
		s.rateCfg.maxBackoff = maxBackoff
	}
}

func (s *Service) currentTime() time.Time {
	s.mu.RLock()
	fn := s.now
	s.mu.RUnlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func (s *Service) Mode() string {
	return s.mode
}

func (s *Service) OnRevoke(fn func(userID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn != nil {
		s.revokeHooks = append(s.revokeHooks, fn)
	}
}

func (s *Service) ensureLocalAdmin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, exists := s.users["local-admin"]; exists {
		if existing.FriendCode == "" {
			existing.FriendCode = s.generateFriendCodeLocked()
			_ = s.saveLocked()
		}
		return
	}
	now := s.now()
	s.users["local-admin"] = &UserAccount{
		ID:           "local-admin",
		Username:     "local-admin",
		DisplayName:  "本机创作者 (管理员)",
		FriendCode:   s.generateFriendCodeLocked(),
		Role:         RoleAdmin,
		Status:       StatusActive,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	_ = s.saveLocked()
}

// bootstrapFromEnv creates the configured administrator once. A restart must not
// undo a password changed in the console or sign the administrator out, which
// used to make every cloud Skill disappear from their editor. Recovery is an
// explicit request, and leaving the switch on does not repeat it.
func (s *Service) bootstrapFromEnv(username, password string, reset bool) error {
	s.mu.RLock()
	var current UserAccount
	existing := s.findByUsernameLocked(normalizeUsername(username))
	if existing != nil {
		current = *existing
	}
	s.mu.RUnlock()
	if existing != nil {
		admin := current.Role == RoleAdmin && current.Status == StatusActive
		if !reset {
			if !admin || current.PasswordHash == "" {
				log.Printf("管理员账号 %s 已存在但不能登录后台，未做改动。需要找回时设置 HUAHUA_ADMIN_PASSWORD_RESET=1 后重启", current.Username)
			}
			return nil
		}
		if admin && current.PasswordHash != "" && verifyPasswordPBKDF2(password, current.PasswordSalt, current.PasswordHash, current.Iterations) {
			log.Print("管理员密码已是 HUAHUA_ADMIN_PASSWORD 的值，请移除 HUAHUA_ADMIN_PASSWORD_RESET")
			return nil
		}
	}
	if _, err := s.EnsureBootstrapAdmin(username, password); err != nil {
		return err
	}
	if existing != nil {
		log.Print("已按 HUAHUA_ADMIN_PASSWORD_RESET=1 重置管理员密码，原登录全部失效，请移除该变量")
	}
	return nil
}

// EnsureBootstrapAdmin creates the account or, for an explicit caller, rotates
// its password and revokes earlier sessions.
func (s *Service) EnsureBootstrapAdmin(username, password string) (*UserAccount, error) {
	cleanUser := normalizeUsername(username)
	if len(cleanUser) < 2 {
		return nil, errors.New("管理员用户名至少 2 个字符")
	}
	if len(password) < 6 {
		return nil, errors.New("管理员密码至少 6 位")
	}

	// Security P0-09: Perform CPU-intensive 100,000-round PBKDF2 hashing OUTSIDE s.mu.Lock()!
	saltHex, hashHex, err := hashPasswordPBKDF2(password, defaultPBKDF2Iterations)
	if err != nil {
		return nil, err
	}

	var hooks []func(string)
	var revokeTargetID string

	s.mu.Lock()
	now := s.now()
	if existing := s.findByUsernameLocked(cleanUser); existing != nil {
		existing.PasswordSalt = saltHex
		existing.PasswordHash = hashHex
		existing.Iterations = defaultPBKDF2Iterations
		existing.Role = RoleAdmin
		existing.Status = StatusActive
		if existing.FriendCode == "" {
			existing.FriendCode = s.generateFriendCodeLocked()
		}
		existing.TokenVersion++ // Immediately invalidate any pre-existing session tokens after password change
		existing.UpdatedAt = now
		_ = s.saveLocked()
		pub := existing.PublicView()
		revokeTargetID = existing.ID
		hooks = make([]func(string), len(s.revokeHooks))
		copy(hooks, s.revokeHooks)
		s.mu.Unlock()
		s.clearLoginFailures(cleanUser, "", now)
		for _, fn := range hooks {
			fn(revokeTargetID)
		}
		return &pub, nil
	}

	u := &UserAccount{
		ID:           "usr_" + randHex(8),
		Username:     cleanUser,
		DisplayName:  "系统管理员 (" + cleanUser + ")",
		FriendCode:   s.generateFriendCodeLocked(),
		PasswordSalt: saltHex,
		PasswordHash: hashHex,
		Iterations:   defaultPBKDF2Iterations,
		Role:         RoleAdmin,
		Status:       StatusActive,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.users[u.ID] = u
	_ = s.saveLocked()
	pub := u.PublicView()
	s.mu.Unlock()
	s.clearLoginFailures(cleanUser, "", now)
	return &pub, nil
}

// HasPasswordAdmin reports whether at least one active admin user has a configured login password.
func (s *Service) HasPasswordAdmin() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if u != nil && u.Role == RoleAdmin && u.Status == StatusActive && strings.TrimSpace(u.PasswordHash) != "" {
			return true
		}
	}
	return false
}

// SetupAdminAccount configures an admin username+password and immediately issues a signed admin JWT.
// Callers must enforce that either no passworded admin exists yet OR the caller is already an authenticated admin.
func (s *Service) SetupAdminAccount(username, password string) (*UserAccount, string, error) {
	u, err := s.EnsureBootstrapAdmin(username, password)
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	live := s.users[u.ID]
	if live == nil {
		s.mu.Unlock()
		return nil, "", errors.New("管理员账号初始化失败")
	}
	now := s.now()
	live.LastLoginAt = &now
	live.UpdatedAt = now
	_ = s.saveLocked()
	token, tokErr := s.issueTokenLocked(live, now)
	pub := live.PublicView()
	s.mu.Unlock()
	if tokErr != nil {
		return nil, "", tokErr
	}
	return &pub, token, nil
}

func (s *Service) Register(username, password, displayName string) (*UserAccount, string, error) {
	cleanUser := normalizeUsername(username)
	if len(cleanUser) < 3 || len(cleanUser) > 48 {
		return nil, "", errors.New("用户名长度需在 3~48 个字符之间")
	}
	if cleanUser == "local-admin" {
		return nil, "", errors.New("保留用户名不可注册")
	}
	if len(password) < 6 {
		return nil, "", errors.New("登录密码长度不能少于 6 位")
	}

	saltHex, hashHex, err := hashPasswordPBKDF2(password, defaultPBKDF2Iterations)
	if err != nil {
		return nil, "", err
	}

	s.mu.Lock()
	if s.findByUsernameLocked(cleanUser) != nil {
		s.mu.Unlock()
		return nil, "", errors.New("该用户名已被注册")
	}

	// Security P0-09: Public self-registration ALWAYS creates a standard "member" account.
	// Never auto-promote the first public registrant to RoleAdmin; administrators must be initialized
	// explicitly via EnsureBootstrapAdmin / CreateUserByAdmin / HUAHUA_ADMIN_USER.
	role := RoleMember
	now := s.now()
	disp := strings.TrimSpace(displayName)
	if disp == "" {
		disp = cleanUser
	}
	u := &UserAccount{
		ID:           "usr_" + randHex(8),
		Username:     cleanUser,
		DisplayName:  disp,
		FriendCode:   s.generateFriendCodeLocked(),
		PasswordSalt: saltHex,
		PasswordHash: hashHex,
		Iterations:   defaultPBKDF2Iterations,
		Role:         role,
		Status:       StatusActive,
		TokenVersion: 1,
		LastLoginAt:  &now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.users[u.ID] = u
	_ = s.saveLocked()
	token, err := s.issueTokenLocked(u, now)
	pub := u.PublicView()
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	return &pub, token, nil
}

func (s *Service) Login(username, password string) (*UserAccount, string, error) {
	return s.LoginWithIP(username, password, "")
}

// LoginWithIP authenticates a user with lock-free PBKDF2 verification and per-account + per-IP 429 failure rate limiting.
func (s *Service) LoginWithIP(username, password, clientIP string) (*UserAccount, string, error) {
	cleanUser := normalizeUsername(username)
	if cleanUser == "" || password == "" {
		return nil, "", errors.New("请输入用户名与密码")
	}
	cleanIP := strings.TrimSpace(clientIP)
	now := s.currentTime()

	// 1. Check login failure rate limit BEFORE doing any PBKDF2 work (protects CPU & blocks brute-force with 429).
	if rlErr := s.checkLoginRateLimit(cleanUser, cleanIP, now); rlErr != nil {
		return nil, "", rlErr
	}

	// 2. Acquire brief RLock to snapshot password hash fields, then IMMEDIATELY release lock!
	s.mu.RLock()
	u := s.findByUsernameLocked(cleanUser)
	var snapID, snapSalt, snapHash string
	var snapIter int
	if u != nil {
		snapID = u.ID
		snapSalt = u.PasswordSalt
		snapHash = u.PasswordHash
		snapIter = u.Iterations
	}
	s.mu.RUnlock()

	// 3. Security P0-09: Execute CPU-intensive 100,000-round PBKDF2 completely OUTSIDE s.mu!
	if snapID == "" || snapHash == "" || !verifyPasswordPBKDF2(password, snapSalt, snapHash, snapIter) {
		s.recordLoginFailure(cleanUser, cleanIP, s.currentTime())
		return nil, "", errors.New("用户名或密码错误")
	}

	// 4. Briefly acquire write lock to re-validate active status & hash consistency, then issue JWT.
	s.mu.Lock()
	live := s.users[snapID]
	if live == nil || live.PasswordHash != snapHash {
		s.mu.Unlock()
		return nil, "", errors.New("用户名或密码错误")
	}
	if live.Status != StatusActive {
		s.mu.Unlock()
		return nil, "", ErrAccountRevoked
	}
	loginNow := s.now()
	live.LastLoginAt = &loginNow
	live.UpdatedAt = loginNow
	_ = s.saveLocked()
	token, err := s.issueTokenLocked(live, loginNow)
	pub := live.PublicView()
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	s.clearLoginFailures(cleanUser, cleanIP, loginNow)
	return &pub, token, nil
}

// ChangePassword verifies oldPassword, hashes newPassword outside s.mu, atomically updates the password,
// immediately revokes ALL previously issued session tokens (by incrementing TokenVersion & firing revokeHooks),
// and returns a freshly minted JWT for the caller.
func (s *Service) ChangePassword(userIDOrUsername, oldPassword, newPassword string) (*UserAccount, string, error) {
	target := strings.TrimSpace(userIDOrUsername)
	if target == "" {
		return nil, "", ErrUnauthorized
	}
	if oldPassword == "" {
		return nil, "", errors.New("请输入原密码")
	}
	if len(newPassword) < 6 {
		return nil, "", errors.New("新密码长度不能少于 6 位")
	}

	// 1. Snapshot user credentials under RLock and immediately release lock.
	s.mu.RLock()
	u := s.users[target]
	if u == nil {
		u = s.findByUsernameLocked(normalizeUsername(target))
	}
	if u == nil {
		s.mu.RUnlock()
		return nil, "", ErrUnauthorized
	}
	if u.Status != StatusActive {
		s.mu.RUnlock()
		return nil, "", ErrAccountRevoked
	}
	snapID := u.ID
	snapUser := u.Username
	snapSalt := u.PasswordSalt
	snapHash := u.PasswordHash
	snapIter := u.Iterations
	s.mu.RUnlock()

	// 2. Verify old password & hash new password completely OUTSIDE s.mu.Lock()!
	if snapHash == "" || !verifyPasswordPBKDF2(oldPassword, snapSalt, snapHash, snapIter) {
		return nil, "", errors.New("原密码错误")
	}
	newSalt, newHash, err := hashPasswordPBKDF2(newPassword, defaultPBKDF2Iterations)
	if err != nil {
		return nil, "", err
	}

	// 3. Commit new hash, increment TokenVersion to revoke ALL historical tokens, and mint a fresh token.
	s.mu.Lock()
	live := s.users[snapID]
	if live == nil {
		s.mu.Unlock()
		return nil, "", ErrUnauthorized
	}
	if live.Status != StatusActive {
		s.mu.Unlock()
		return nil, "", ErrAccountRevoked
	}
	if live.PasswordHash != snapHash {
		s.mu.Unlock()
		return nil, "", errors.New("密码已被并发修改，请重试")
	}
	before := *live
	now := s.now()
	live.PasswordSalt = newSalt
	live.PasswordHash = newHash
	live.Iterations = defaultPBKDF2Iterations
	live.TokenVersion++
	live.UpdatedAt = now
	if err := s.saveLocked(); err != nil {
		*live = before
		s.mu.Unlock()
		return nil, "", ErrPasswordNotSaved
	}
	freshToken, tokErr := s.issueTokenLocked(live, now)
	pub := live.PublicView()
	hooks := make([]func(string), len(s.revokeHooks))
	copy(hooks, s.revokeHooks)
	s.mu.Unlock()

	s.clearLoginFailures(snapUser, "", now)
	for _, fn := range hooks {
		fn(snapID)
	}
	if tokErr != nil {
		return nil, "", tokErr
	}
	return &pub, freshToken, nil
}

// ResetPasswordByAdmin resets a target user's password (PBKDF2 computed outside lock) and immediately
// invalidates all historical session tokens via TokenVersion increment and revokeHooks.
func (s *Service) ResetPasswordByAdmin(targetIDOrUsername, newPassword string) (*UserAccount, error) {
	target := strings.TrimSpace(targetIDOrUsername)
	if target == "" {
		return nil, errors.New("缺少目标账号标识")
	}
	if len(newPassword) < 6 {
		return nil, errors.New("新密码长度不能少于 6 位")
	}

	newSalt, newHash, err := hashPasswordPBKDF2(newPassword, defaultPBKDF2Iterations)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	u := s.users[target]
	if u == nil {
		u = s.findByUsernameLocked(normalizeUsername(target))
	}
	if u == nil {
		s.mu.Unlock()
		return nil, errors.New("目标账号不存在")
	}
	before := *u
	now := s.now()
	u.PasswordSalt = newSalt
	u.PasswordHash = newHash
	u.Iterations = defaultPBKDF2Iterations
	u.TokenVersion++
	u.UpdatedAt = now
	if err := s.saveLocked(); err != nil {
		*u = before
		s.mu.Unlock()
		return nil, ErrPasswordNotSaved
	}
	pub := u.PublicView()
	targetID := u.ID
	targetUsername := u.Username
	hooks := make([]func(string), len(s.revokeHooks))
	copy(hooks, s.revokeHooks)
	s.mu.Unlock()

	s.clearLoginFailures(targetUsername, "", now)
	for _, fn := range hooks {
		fn(targetID)
	}
	return &pub, nil
}

// CreateMemberWithPassword 给只在官网有记录的账号补建核心账号，沿用原来的账号 ID。
// 只能新建普通账号：ID 或用户名已被占用时拒绝，不会改动已有账号。
func (s *Service) CreateMemberWithPassword(id, username, displayName, password string) (*UserAccount, error) {
	id, username = strings.TrimSpace(id), normalizeUsername(username)
	if id == "" || id == "local-admin" || username == "" || username == "local-admin" {
		return nil, errors.New("账号标识无效")
	}
	if len(password) < 6 {
		return nil, errors.New("新密码长度不能少于 6 位")
	}
	salt, hash, err := hashPasswordPBKDF2(password, defaultPBKDF2Iterations)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users[id] != nil || s.findByUsernameLocked(username) != nil {
		return nil, errors.New("账号已存在")
	}
	now := s.now()
	u := &UserAccount{
		ID: id, Username: username, DisplayName: defaultStr(displayName, username),
		FriendCode: s.generateFriendCodeLocked(), PasswordSalt: salt, PasswordHash: hash,
		Iterations: defaultPBKDF2Iterations, Role: RoleMember, Status: StatusActive,
		TokenVersion: 1, CreatedAt: now, UpdatedAt: now,
	}
	s.users[id] = u
	if err := s.saveLocked(); err != nil {
		delete(s.users, id)
		return nil, ErrPasswordNotSaved
	}
	pub := u.PublicView()
	return &pub, nil
}

func (s *Service) checkLoginRateLimit(cleanUser, cleanIP string, now time.Time) error {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	keys := []string{"user:" + cleanUser}
	if cleanIP != "" {
		keys = append(keys, "ip:"+cleanIP)
	}
	for _, k := range keys {
		entry := s.loginFailures[k]
		if entry == nil {
			continue
		}
		if now.Before(entry.LockedUntil) {
			retryAfter := entry.LockedUntil.Sub(now)
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			return &RateLimitError{
				Message:    fmt.Sprintf("登录失败次数过多，请 %d 秒后重试", secs),
				HTTPStatus: http.StatusTooManyRequests,
				RetryAfter: retryAfter,
			}
		}
		if now.Sub(entry.WindowStart) > s.rateCfg.window {
			delete(s.loginFailures, k)
		}
	}
	return nil
}

func (s *Service) recordLoginFailure(cleanUser, cleanIP string, now time.Time) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	if len(s.loginFailures) > 4096 {
		for k, entry := range s.loginFailures {
			if now.Sub(entry.LastAttempt) > s.rateCfg.window && !now.Before(entry.LockedUntil) {
				delete(s.loginFailures, k)
			}
		}
	}

	recordKey := func(key string, threshold int) {
		entry := s.loginFailures[key]
		if entry == nil || now.Sub(entry.WindowStart) > s.rateCfg.window {
			entry = &loginRateEntry{
				WindowStart: now,
			}
			s.loginFailures[key] = entry
		}
		entry.Failures++
		entry.LastAttempt = now
		if entry.Failures >= threshold {
			excess := entry.Failures - threshold
			if excess > 5 {
				excess = 5
			}
			backoff := s.rateCfg.baseBackoff << uint(excess)
			if backoff > s.rateCfg.maxBackoff {
				backoff = s.rateCfg.maxBackoff
			}
			entry.LockedUntil = now.Add(backoff)
		}
	}

	if cleanUser != "" {
		recordKey("user:"+cleanUser, s.rateCfg.accountMaxFails)
	}
	if cleanIP != "" {
		recordKey("ip:"+cleanIP, s.rateCfg.ipMaxFails)
	}
}

func (s *Service) clearLoginFailures(cleanUser, cleanIP string, now time.Time) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if cleanUser != "" {
		delete(s.loginFailures, "user:"+cleanUser)
	}
	if cleanIP != "" {
		if entry := s.loginFailures["ip:"+cleanIP]; entry != nil && !now.Before(entry.LockedUntil) {
			delete(s.loginFailures, "ip:"+cleanIP)
		}
	}
}

// SyncExternalUserAndIssueToken synchronizes a verified external account server user into the local
// session store and mints a valid HS256 session JWT for local/server workspace & WebSocket access.
func (s *Service) SyncExternalUserAndIssueToken(extUserID, username, displayName string, role Role) (*UserAccount, string, error) {
	cleanUser := normalizeUsername(username)
	if cleanUser == "" {
		return nil, "", errors.New("外部账号返回的用户名为空")
	}
	if role != RoleAdmin {
		role = RoleMember
	}

	s.mu.Lock()
	now := s.now()
	var u *UserAccount
	if strings.TrimSpace(extUserID) != "" {
		u = s.users[strings.TrimSpace(extUserID)]
	}
	if u == nil {
		u = s.findByUsernameLocked(cleanUser)
	}
	disp := strings.TrimSpace(displayName)
	if disp == "" {
		disp = cleanUser
	}
	if u == nil {
		uid := strings.TrimSpace(extUserID)
		if uid == "" || uid == "local-admin" {
			uid = "usr_" + randHex(8)
		}
		u = &UserAccount{
			ID:           uid,
			Username:     cleanUser,
			DisplayName:  disp,
			FriendCode:   s.generateFriendCodeLocked(),
			Role:         role,
			Status:       StatusActive,
			TokenVersion: 1,
			LastLoginAt:  &now,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		s.users[u.ID] = u
	} else {
		if u.Status == StatusRevoked || u.Status == StatusDisabled {
			s.mu.Unlock()
			return nil, "", ErrAccountRevoked
		}
		if u.FriendCode == "" {
			u.FriendCode = s.generateFriendCodeLocked()
		}
		u.DisplayName = disp
		u.Role = role
		u.LastLoginAt = &now
		u.UpdatedAt = now
	}
	_ = s.saveLocked()
	token, err := s.issueTokenLocked(u, now)
	pub := u.PublicView()
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	return &pub, token, nil
}

// FindUser resolves a user account by ID or case-insensitive username.
func (s *Service) FindUser(idOrUsername string) (*UserAccount, bool) {
	target := strings.TrimSpace(idOrUsername)
	if target == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u := s.users[target]; u != nil {
		pub := u.PublicView()
		return &pub, true
	}
	if u := s.findByUsernameLocked(normalizeUsername(target)); u != nil {
		pub := u.PublicView()
		return &pub, true
	}
	return nil, false
}

func (s *Service) CreateUserByAdmin(username, password, displayName string, role Role) (*UserAccount, error) {
	cleanUser := normalizeUsername(username)
	if len(cleanUser) < 3 || len(cleanUser) > 48 {
		return nil, errors.New("用户名长度需在 3~48 个字符之间")
	}
	if len(password) < 6 {
		return nil, errors.New("密码长度不能少于 6 位")
	}
	if role != RoleAdmin {
		role = RoleMember
	}
	saltHex, hashHex, err := hashPasswordPBKDF2(password, defaultPBKDF2Iterations)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findByUsernameLocked(cleanUser) != nil {
		return nil, errors.New("该用户名已存在")
	}
	now := s.now()
	disp := strings.TrimSpace(displayName)
	if disp == "" {
		disp = cleanUser
	}
	u := &UserAccount{
		ID:           "usr_" + randHex(8),
		Username:     cleanUser,
		DisplayName:  disp,
		FriendCode:   s.generateFriendCodeLocked(),
		PasswordSalt: saltHex,
		PasswordHash: hashHex,
		Iterations:   defaultPBKDF2Iterations,
		Role:         role,
		Status:       StatusActive,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.users[u.ID] = u
	_ = s.saveLocked()
	pub := u.PublicView()
	return &pub, nil
}

// RevokeUser immediately invalidates all issued tokens by incrementing TokenVersion,
// updates account status, and fires active WebSocket disconnect hooks.
func (s *Service) RevokeUser(targetIDOrUsername, reason, action string) (*UserAccount, error) {
	target := strings.TrimSpace(targetIDOrUsername)
	if target == "" {
		return nil, errors.New("缺少目标账号标识")
	}
	if target == "local-admin" && s.mode == "local" {
		return nil, errors.New("本机离线默认管理员会话不可撤销")
	}

	s.mu.Lock()
	u := s.users[target]
	if u == nil {
		u = s.findByUsernameLocked(normalizeUsername(target))
	}
	if u == nil {
		s.mu.Unlock()
		return nil, errors.New("目标账号不存在")
	}

	now := s.now()
	u.TokenVersion++
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "restore", "enable", "active":
		u.Status = StatusActive
		u.RevokeReason = ""
		u.RevokedAt = nil
	case "rotate_token":
		// Keep active status, only bump tokenVersion to invalidate existing tokens
	case "disable":
		u.Status = StatusDisabled
		u.RevokeReason = defaultStr(reason, "管理员禁用账号")
		u.RevokedAt = &now
	default:
		u.Status = StatusRevoked
		u.RevokeReason = defaultStr(reason, "管理员秒级撤销访问授权")
		u.RevokedAt = &now
	}
	u.UpdatedAt = now
	_ = s.saveLocked()
	pub := u.PublicView()
	targetUserID := u.ID
	hooks := make([]func(string), len(s.revokeHooks))
	copy(hooks, s.revokeHooks)
	s.mu.Unlock()

	for _, fn := range hooks {
		fn(targetUserID)
	}
	return &pub, nil
}

func (s *Service) AuthenticateToken(rawToken string) (*TokenClaims, *UserAccount, error) {
	token := strings.TrimSpace(rawToken)
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	if token == "" {
		return nil, nil, ErrUnauthorized
	}

	claims, err := s.verifyJWT(token)
	if err != nil {
		return nil, nil, err
	}

	s.mu.RLock()
	u := s.users[claims.UserID]
	if u == nil {
		s.mu.RUnlock()
		return nil, nil, ErrUnauthorized
	}
	if u.Status == StatusActive && u.TokenVersion != claims.TokenVersion &&
		u.SessionReplaceVersion > 0 && u.SessionReplaceVersion == u.TokenVersion && claims.TokenVersion < u.TokenVersion {
		s.mu.RUnlock()
		return nil, nil, ErrSessionReplaced
	}
	if u.Status != StatusActive || u.TokenVersion != claims.TokenVersion {
		s.mu.RUnlock()
		return nil, nil, ErrAccountRevoked
	}
	pub := u.PublicView()
	s.mu.RUnlock()
	return claims, &pub, nil
}

// ClaimSingleDeviceSession 在用户于某台主机登录成功后调用：一次只允许一台主机在线。
// 若该账号上一次登录的是另一台主机，则作废此前签发的全部令牌（旧主机下次校验时收到 ErrSessionReplaced），
// 并为当前主机重新签发令牌。machineID 为空（如官网网页登录）时不改变在线主机，直接返回 currentToken。
func (s *Service) ClaimSingleDeviceSession(userID, machineID, currentToken string) (string, bool, error) {
	mid := strings.TrimSpace(machineID)
	if mid == "" || strings.TrimSpace(userID) == "" {
		return currentToken, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[userID]
	if u == nil || u.Status != StatusActive {
		return currentToken, false, nil
	}
	// 登录校验和这里之间密码可能刚被重置：已作废的令牌不能借换机换成新令牌。
	if claims, err := s.parseJWT(currentToken); err != nil || claims.UserID != u.ID || claims.TokenVersion != u.TokenVersion {
		return currentToken, false, nil
	}
	now := s.now()
	if u.ActiveMachineID == "" || strings.EqualFold(u.ActiveMachineID, mid) {
		u.ActiveMachineID = mid
		u.UpdatedAt = now
		_ = s.saveLocked()
		return currentToken, false, nil
	}
	u.ActiveMachineID = mid
	u.TokenVersion++
	u.SessionReplaceVersion = u.TokenVersion
	u.SessionReplacedAt = &now
	u.UpdatedAt = now
	_ = s.saveLocked()
	token, err := s.issueTokenLocked(u, now)
	if err != nil {
		return currentToken, true, err
	}
	return token, true, nil
}

func (s *Service) AuthenticateRequest(r *http.Request) (*UserAccount, error) {
	token := ExtractTokenFromRequest(r)
	if token != "" {
		_, u, err := s.AuthenticateToken(token)
		if err == nil && u != nil {
			return u, nil
		}
		if s.mode != "local" || errors.Is(err, ErrAccountRevoked) {
			return nil, err
		}
		// In local desktop loopback mode, the UI may hold a unified cloud JWT signed by the remote official server;
		// gracefully fall back to the local desktop principal instead of failing 401.
	}
	if s.mode == "local" {
		s.mu.RLock()
		u := s.users["local-admin"]
		var pub UserAccount
		if u != nil {
			pub = u.PublicView()
		}
		s.mu.RUnlock()
		if pub.ID != "" {
			return &pub, nil
		}
	}
	return nil, ErrUnauthorized
}

func (s *Service) ListUsers() []UserAccount {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]UserAccount, 0, len(s.users))
	for _, u := range s.users {
		if s.mode == "server" && u.ID == "local-admin" {
			continue
		}
		out = append(out, u.PublicView())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role == RoleAdmin
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func ExtractTokenFromRequest(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	return ""
}

func (s *Service) findByUsernameLocked(username string) *UserAccount {
	for _, u := range s.users {
		if strings.EqualFold(u.Username, username) {
			return u
		}
	}
	return nil
}

func (s *Service) issueTokenLocked(u *UserAccount, now time.Time) (string, error) {
	headerRaw, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	claims := TokenClaims{
		UserID:       u.ID,
		Subject:      u.ID,
		Username:     u.Username,
		DisplayName:  u.DisplayName,
		Role:         u.Role,
		TokenVersion: u.TokenVersion,
		IssuedAt:     now.Unix(),
		ExpiresAt:    now.Add(s.tokenTTL).Unix(),
	}
	claimsRaw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerRaw) + "." + base64.RawURLEncoding.EncodeToString(claimsRaw)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig, nil
}

func (s *Service) verifyJWT(token string) (*TokenClaims, error) {
	claims, err := s.parseJWT(token)
	if err != nil {
		return nil, err
	}
	if s.currentTime().Unix() > claims.ExpiresAt {
		return nil, ErrTokenExpired
	}
	return claims, nil
}

// parseJWT checks the signature only; callers may already hold s.mu.
func (s *Service) parseJWT(token string) (*TokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrUnauthorized
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return nil, ErrUnauthorized
	}

	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(actualSig, expectedSig) != 1 {
		return nil, ErrUnauthorized
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var claims TokenClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil || claims.UserID == "" {
		return nil, ErrUnauthorized
	}
	return &claims, nil
}

func hashPasswordPBKDF2(password string, iterations int) (saltHex, hashHex string, err error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	dk := pbkdf2SHA256([]byte(password), salt, iterations, pbkdf2KeyLen)
	return hex.EncodeToString(salt), hex.EncodeToString(dk), nil
}

func verifyPasswordPBKDF2(password, saltHex, expectedHashHex string, iterations int) bool {
	if iterations <= 0 {
		iterations = defaultPBKDF2Iterations
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(expectedHashHex)
	if err != nil || len(expected) != pbkdf2KeyLen {
		return false
	}
	actual := pbkdf2SHA256([]byte(password), salt, iterations, pbkdf2KeyLen)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// pbkdf2SHA256 implements RFC 2898 PBKDF2-HMAC-SHA256 in pure Go standard library.
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen

	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)

	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		_, _ = prf.Write(salt)
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		_, _ = prf.Write(buf[:])
		dk = prf.Sum(dk)
		t := dk[len(dk)-hashLen:]
		copy(u, t)

		for n := 2; n <= iter; n++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = u[:0]
			u = prf.Sum(u)
			for x := range u {
				t[x] ^= u[x]
			}
		}
	}
	return dk[:keyLen]
}

func loadOrCreateJWTSecret(dataDir string) ([]byte, error) {
	if envSecret := strings.TrimSpace(os.Getenv("HUAHUA_JWT_SECRET")); envSecret != "" {
		if decoded, err := hex.DecodeString(envSecret); err == nil && len(decoded) >= 32 {
			return decoded, nil
		}
		sum := sha256.Sum256([]byte(envSecret))
		return sum[:], nil
	}
	keyPath := filepath.Join(dataDir, ".jwt-secret")
	if raw, err := os.ReadFile(keyPath); err == nil {
		if decoded, err := hex.DecodeString(strings.TrimSpace(string(raw))); err == nil && len(decoded) >= 32 {
			return decoded, nil
		}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	tmp := keyPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(secret)), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, keyPath); err != nil {
		return nil, err
	}
	return secret, nil
}

func (s *Service) load() error {
	raw, err := os.ReadFile(s.storageFile)
	if err != nil {
		return err
	}
	var dump persistedAuthStore
	if err := json.Unmarshal(raw, &dump); err != nil {
		return err
	}
	if dump.Users != nil {
		s.users = dump.Users
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(persistedAuthStore{Users: s.users}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.storageFile)
}

func normalizeUsername(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// HasLoginPassword distinguishes externally provisioned identities from accounts
// whose password is managed by the core authentication service.
func (s *Service) HasLoginPassword(username string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.findByUsernameLocked(normalizeUsername(username))
	return u != nil && u.PasswordHash != ""
}
