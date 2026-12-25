package usportal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	smsCooldownDuration = 60 * time.Second
	smsDailyPhoneLimit  = 10
	smsDailyIPLimit     = 30
	smsMaxVerifyTries   = 5
)

// Store abstracts persistence across local transactional WAL/JSON storage and external SQL databases
// (PostgreSQL 16 / MySQL 8.0 / SQLite 3 via Go standard library database/sql).
type Store interface {
	DriverName() string
	Ping(ctx context.Context) error
	Stats(ctx context.Context) StoreStats
	Close() error

	// Users
	CreateUser(ctx context.Context, u *PortalUser) error
	// UpdateUser 不改密码；密码只能经 SetUserPassword 写入，避免登录流程用旧快照把旧密码写回去。
	UpdateUser(ctx context.Context, u *PortalUser) error
	SetUserPassword(ctx context.Context, id, hash, salt string, iterations int, now time.Time) error
	GetUserByID(ctx context.Context, id string) (*PortalUser, bool, error)
	GetUserByUsername(ctx context.Context, username string) (*PortalUser, bool, error)
	GetUserByPhone(ctx context.Context, phone string) (*PortalUser, bool, error)
	GetUserByEmail(ctx context.Context, email string) (*PortalUser, bool, error)
	ListUsers(ctx context.Context, offset, limit int) ([]*PortalUser, int, error)

	// OAuth / WeChat / Google Bindings
	BindWeChatAccount(ctx context.Context, binding *OAuthBinding) error
	GetWeChatBindingByIdentity(ctx context.Context, openID, unionID string) (*OAuthBinding, bool, error)
	GetWeChatBindingByUserID(ctx context.Context, userID string) (*OAuthBinding, bool, error)
	BindOAuthAccount(ctx context.Context, binding *OAuthBinding) error
	GetOAuthBindingByIdentity(ctx context.Context, provider, openID, unionID string) (*OAuthBinding, bool, error)
	GetOAuthBindingByUserID(ctx context.Context, provider, userID string) (*OAuthBinding, bool, error)
	ListOAuthBindings(ctx context.Context) ([]*OAuthBinding, error)

	// SMS Verification & Rate Limiting
	CheckSMSRateLimit(ctx context.Context, phone, clientIP string, now time.Time) (retryAfterSec int, err *PortalError)
	SaveSMSCode(ctx context.Context, rec *SMSCodeRecord) error
	VerifyAndConsumeSMSCode(ctx context.Context, phone, scene, rawCode string, now time.Time) error

	// WeChat QR Sessions & Atomic Bind-Phone Commit
	SaveWeChatSession(ctx context.Context, sess *WeChatQRSession) error
	GetWeChatSession(ctx context.Context, state string) (*WeChatQRSession, bool, error)
	PeekBindToken(ctx context.Context, bindToken string, now time.Time) (*WeChatQRSession, error)
	CompleteWeChatBindPhone(ctx context.Context, bindToken string, user *PortalUser, createNewUser bool, binding *OAuthBinding, accessToken string, now time.Time) (*PortalUser, *OAuthBinding, error)

	// Dual-end Payment Order Metadata
	SaveOrderMeta(ctx context.Context, meta *PortalOrderMeta) error
	GetOrderMetaByOrderNo(ctx context.Context, orderNo string) (*PortalOrderMeta, bool, error)
	ListOrderMetasByUser(ctx context.Context, userID string, clientChannel string, offset, limit int) ([]*PortalOrderMeta, int, error)

	// Site Configuration
	GetSiteConfig(ctx context.Context) (*SiteConfig, error)
	SaveSiteConfig(ctx context.Context, cfg *SiteConfig) error
}

// OpenStore creates the configured Store backend. When HUAHUA_DB_DRIVER is postgres/mysql/sqlite
// and a matching database/sql driver is registered at link time, SQLStoreAdapter connects directly;
// otherwise it gracefully falls back to the built-in zero-dependency LocalTransactionalStore so
// offline builds and zero-config US test servers start cleanly.
func OpenStore(cfg Config, nowFn func() time.Time) (Store, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	configuredDriver := strings.ToLower(strings.TrimSpace(cfg.DBDriver))
	if configuredDriver == "" {
		configuredDriver = DBDriverLocalStore
	}

	if configuredDriver == DBDriverPostgres || configuredDriver == DBDriverMySQL || configuredDriver == DBDriverSQLite {
		sqlDriver := resolveRegisteredSQLDriver(configuredDriver)
		if sqlDriver != "" && strings.TrimSpace(cfg.DBDSN) != "" {
			adp, err := NewSQLStoreAdapter(configuredDriver, sqlDriver, cfg.DBDSN, nowFn)
			if err == nil {
				return adp, nil
			}
			// Fall through to local store with diagnostic reason if remote DB is unreachable in dev/test
			local, lerr := NewLocalTransactionalStore(cfg.DataDir, configuredDriver, cfg.DBDSN, true, "SQL连接失败，已自动降级到本地事务库: "+err.Error(), nowFn)
			if lerr != nil {
				return nil, lerr
			}
			return local, nil
		}
		reason := "离线标准库编译模式未链接外部 SQL 驱动（请保留 migrations/*.sql 或在构建时引入 pgx/mysql 驱动），当前使用内置事务型 WAL 存储引擎"
		if strings.TrimSpace(cfg.DBDSN) == "" {
			reason = "未配置 HUAHUA_DB_DSN，当前使用内置事务型 WAL 存储引擎"
		}
		return NewLocalTransactionalStore(cfg.DataDir, configuredDriver, cfg.DBDSN, true, reason, nowFn)
	}

	return NewLocalTransactionalStore(cfg.DataDir, DBDriverLocalStore, "", false, "", nowFn)
}

func resolveRegisteredSQLDriver(logicalDriver string) string {
	registered := sql.Drivers()
	lookup := make(map[string]bool, len(registered))
	for _, d := range registered {
		lookup[strings.ToLower(d)] = true
	}
	var candidates []string
	switch logicalDriver {
	case DBDriverPostgres:
		candidates = []string{"pgx", "postgres", "pgx/v5"}
	case DBDriverMySQL:
		candidates = []string{"mysql"}
	case DBDriverSQLite:
		candidates = []string{"sqlite", "sqlite3"}
	}
	for _, c := range candidates {
		if lookup[c] {
			return c
		}
	}
	return ""
}

// MaskDSN obscures credentials in database DSNs before returning them to admin UIs.
func MaskDSN(dsn string) string {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return ""
	}
	if u, err := url.Parse(dsn); err == nil && u.Scheme != "" && u.Host != "" {
		if u.User != nil {
			user := u.User.Username()
			if _, hasPass := u.User.Password(); hasPass {
				u.User = url.UserPassword(user, "******")
			}
		}
		return u.String()
	}
	// Handle MySQL user:pass@tcp(host:port)/db format
	if at := strings.Index(dsn, "@"); at > 0 {
		cred := dsn[:at]
		if colon := strings.Index(cred, ":"); colon >= 0 {
			return cred[:colon+1] + "******" + dsn[at:]
		}
	}
	return "******"
}

// =============================================================================
// 1. Built-in Zero-Dependency Transactional WAL + Atomic JSON Store
// =============================================================================

type localDBSnapshot struct {
	SchemaVersion  int                         `json:"schemaVersion"`
	Users          map[string]*PortalUser      `json:"users"`
	OAuthBindings  map[string]*OAuthBinding    `json:"oauthBindings"`
	SMSCodes       []*SMSCodeRecord            `json:"smsCodes"`
	WeChatSessions map[string]*WeChatQRSession `json:"wechatSessions"`
	OrderMetas     map[string]*PortalOrderMeta `json:"orderMetas"`
	SiteConfig     *SiteConfig                 `json:"siteConfig"`
	WALSequence    int64                       `json:"walSequence"`
}

type walEntry struct {
	Seq       int64     `json:"seq"`
	Op        string    `json:"op"`
	EntityID  string    `json:"entityId"`
	Timestamp time.Time `json:"ts"`
}

// LocalTransactionalStore provides ACID-style single-node persistence with WAL append logging,
// atomic temp-file rename snapshots, and enforced unique indexes (username, phone, open_id, union_id).
type LocalTransactionalStore struct {
	mu               sync.RWMutex
	dataDir          string
	storageFile      string
	walFile          string
	configuredDriver string
	dsnMasked        string
	fallbackActive   bool
	fallbackReason   string
	now              func() time.Time

	snap localDBSnapshot

	// In-memory unique indexes synced with snap
	idxByUsername   map[string]string // lower(username) -> userID
	idxByPhone      map[string]string // normalized phone -> userID
	idxByEmail      map[string]string // lower(email) -> userID
	idxByOpenID     map[string]string // provider:openId -> bindingID
	idxByUnionID    map[string]string // provider:unionId -> bindingID
	idxByUserWeChat map[string]string // userID -> wechat bindingID
	idxByUserOAuth  map[string]string // provider:userID -> bindingID
	idxByBindToken  map[string]string // bindToken -> session.State
}

func NewLocalTransactionalStore(dataDir, configuredDriver, rawDSN string, fallback bool, fallbackReason string, nowFn func() time.Time) (*LocalTransactionalStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create usportal data dir: %w", err)
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	s := &LocalTransactionalStore{
		dataDir:          dataDir,
		storageFile:      filepath.Join(dataDir, "usportal_db_v6.json"),
		walFile:          filepath.Join(dataDir, "usportal_db_v6.wal"),
		configuredDriver: configuredDriver,
		dsnMasked:        MaskDSN(rawDSN),
		fallbackActive:   fallback,
		fallbackReason:   fallbackReason,
		now:              nowFn,
		snap: localDBSnapshot{
			SchemaVersion:  1,
			Users:          make(map[string]*PortalUser),
			OAuthBindings:  make(map[string]*OAuthBinding),
			SMSCodes:       make([]*SMSCodeRecord, 0, 64),
			WeChatSessions: make(map[string]*WeChatQRSession),
			OrderMetas:     make(map[string]*PortalOrderMeta),
			SiteConfig:     DefaultSiteConfig(nowFn()),
		},
	}
	_ = s.load()
	s.rebuildIndexesLocked()
	return s, nil
}

func (s *LocalTransactionalStore) DriverName() string         { return DBDriverLocalStore }
func (s *LocalTransactionalStore) Ping(context.Context) error { return nil }
func (s *LocalTransactionalStore) Close() error               { return nil }

func (s *LocalTransactionalStore) Stats(context.Context) StoreStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.now()
	activeSMS := 0
	for _, rec := range s.snap.SMSCodes {
		if !rec.Used && !rec.Invalidated && now.Before(rec.ExpiresAt) {
			activeSMS++
		}
	}
	return StoreStats{
		ActiveDriver:     DBDriverLocalStore,
		ConfiguredDriver: s.configuredDriver,
		DSNMergedHint:    s.dsnMasked,
		SQLDriverReady:   resolveRegisteredSQLDriver(s.configuredDriver) != "",
		FallbackActive:   s.fallbackActive,
		FallbackReason:   s.fallbackReason,
		UsersCount:       len(s.snap.Users),
		OAuthCount:       len(s.snap.OAuthBindings),
		ActiveSMSCount:   activeSMS,
		WeChatSessCount:  len(s.snap.WeChatSessions),
		OrderMetaCount:   len(s.snap.OrderMetas),
		WALRecordsCount:  int(s.snap.WALSequence),
		StorageFile:      s.storageFile,
	}
}

func (s *LocalTransactionalStore) CreateUser(_ context.Context, u *PortalUser) error {
	if u == nil || strings.TrimSpace(u.ID) == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "用户数据无效", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	normUser := strings.ToLower(strings.TrimSpace(u.Username))
	if normUser == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeUsernameInvalid, "用户名不能为空", nil)
	}
	if existingID, exists := s.idxByUsername[normUser]; exists && existingID != u.ID {
		return newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
	}
	normPhone := strings.TrimSpace(u.Phone)
	if normPhone != "" {
		if existingID, exists := s.idxByPhone[normPhone]; exists && existingID != u.ID {
			return newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已注册，请直接登录或使用微信快捷登录", nil)
		}
	}
	normEmail := strings.ToLower(strings.TrimSpace(u.Email))
	if normEmail != "" {
		if existingID, exists := s.idxByEmail[normEmail]; exists && existingID != u.ID {
			return newPortalError(http.StatusConflict, ErrCodeEmailInvalid, "该邮箱已关联其他账号", nil)
		}
	}

	cp := clonePortalUser(u)
	cp.Username = normUser
	cp.Phone = normPhone
	cp.Email = normEmail
	s.snap.Users[cp.ID] = cp
	s.idxByUsername[normUser] = cp.ID
	if normPhone != "" {
		s.idxByPhone[normPhone] = cp.ID
	}
	if normEmail != "" {
		s.idxByEmail[normEmail] = cp.ID
	}
	return s.commitLocked("CREATE_USER", cp.ID)
}

func (s *LocalTransactionalStore) UpdateUser(_ context.Context, u *PortalUser) error {
	if u == nil || strings.TrimSpace(u.ID) == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "用户标识缺失", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	old, ok := s.snap.Users[u.ID]
	if !ok {
		return newPortalError(http.StatusNotFound, ErrCodeInvalidRequest, "用户不存在", nil)
	}
	normUser := strings.ToLower(strings.TrimSpace(u.Username))
	if existingID, exists := s.idxByUsername[normUser]; exists && existingID != u.ID {
		return newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被占用", nil)
	}
	normPhone := strings.TrimSpace(u.Phone)
	if normPhone != "" {
		if existingID, exists := s.idxByPhone[normPhone]; exists && existingID != u.ID {
			return newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已被其他账号占用", nil)
		}
	}
	normEmail := strings.ToLower(strings.TrimSpace(u.Email))
	if normEmail != "" {
		if existingID, exists := s.idxByEmail[normEmail]; exists && existingID != u.ID {
			return newPortalError(http.StatusConflict, ErrCodeEmailInvalid, "该邮箱已被其他账号占用", nil)
		}
	}
	if old.Username != "" && old.Username != normUser {
		delete(s.idxByUsername, strings.ToLower(old.Username))
	}
	if old.Phone != "" && old.Phone != normPhone {
		delete(s.idxByPhone, old.Phone)
	}
	if old.Email != "" && strings.ToLower(old.Email) != normEmail {
		delete(s.idxByEmail, strings.ToLower(old.Email))
	}

	cp := clonePortalUser(u)
	cp.PasswordHash, cp.PasswordSalt, cp.PasswordIterations = old.PasswordHash, old.PasswordSalt, old.PasswordIterations
	cp.Username = normUser
	cp.Phone = normPhone
	cp.Email = normEmail
	s.snap.Users[cp.ID] = cp
	s.idxByUsername[normUser] = cp.ID
	if normPhone != "" {
		s.idxByPhone[normPhone] = cp.ID
	}
	if normEmail != "" {
		s.idxByEmail[normEmail] = cp.ID
	}
	return s.commitLocked("UPDATE_USER", cp.ID)
}

func (s *LocalTransactionalStore) SetUserPassword(_ context.Context, id, hash, salt string, iterations int, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.snap.Users[id]
	if old == nil {
		return newPortalError(http.StatusNotFound, ErrCodeInvalidRequest, "用户不存在", nil)
	}
	cp := clonePortalUser(old)
	cp.PasswordHash, cp.PasswordSalt, cp.PasswordIterations, cp.UpdatedAt = hash, salt, iterations, now
	s.snap.Users[id] = cp
	if err := s.commitLocked("SET_PASSWORD", id); err != nil {
		s.snap.Users[id] = old
		return err
	}
	return nil
}

func (s *LocalTransactionalStore) GetUserByID(_ context.Context, id string) (*PortalUser, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.snap.Users[strings.TrimSpace(id)]
	if !ok || u == nil {
		return nil, false, nil
	}
	return clonePortalUser(u), true, nil
}

func (s *LocalTransactionalStore) GetUserByUsername(_ context.Context, username string) (*PortalUser, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idxByUsername[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return nil, false, nil
	}
	u := s.snap.Users[id]
	if u == nil {
		return nil, false, nil
	}
	return clonePortalUser(u), true, nil
}

func (s *LocalTransactionalStore) GetUserByPhone(_ context.Context, phone string) (*PortalUser, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idxByPhone[strings.TrimSpace(phone)]
	if !ok {
		return nil, false, nil
	}
	u := s.snap.Users[id]
	if u == nil {
		return nil, false, nil
	}
	return clonePortalUser(u), true, nil
}

func (s *LocalTransactionalStore) GetUserByEmail(_ context.Context, email string) (*PortalUser, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idxByEmail[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return nil, false, nil
	}
	u := s.snap.Users[id]
	if u == nil {
		return nil, false, nil
	}
	return clonePortalUser(u), true, nil
}

func (s *LocalTransactionalStore) ListUsers(_ context.Context, offset, limit int) ([]*PortalUser, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := make([]*PortalUser, 0, len(s.snap.Users))
	for _, u := range s.snap.Users {
		all = append(all, clonePortalUser(u))
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].CreatedAt.After(all[j].CreatedAt)
	})
	total := len(all)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []*PortalUser{}, total, nil
	}
	if limit <= 0 || offset+limit > total {
		limit = total - offset
	}
	return all[offset : offset+limit], total, nil
}

func (s *LocalTransactionalStore) BindWeChatAccount(_ context.Context, binding *OAuthBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.bindOAuthLocked(binding); err != nil {
		return err
	}
	return s.commitLocked("BIND_WECHAT", binding.ID)
}

func (s *LocalTransactionalStore) BindOAuthAccount(_ context.Context, binding *OAuthBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.bindOAuthLocked(binding); err != nil {
		return err
	}
	op := "BIND_OAUTH"
	if binding != nil && binding.Provider == OAuthProviderGoogle {
		op = "BIND_GOOGLE"
	}
	return s.commitLocked(op, binding.ID)
}

func (s *LocalTransactionalStore) bindWeChatLocked(binding *OAuthBinding) error {
	return s.bindOAuthLocked(binding)
}

func (s *LocalTransactionalStore) bindOAuthLocked(binding *OAuthBinding) error {
	if binding == nil || strings.TrimSpace(binding.UserID) == "" || strings.TrimSpace(binding.OpenID) == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "第三方绑定参数不完整", nil)
	}
	provider := strings.TrimSpace(binding.Provider)
	if provider == "" {
		provider = OAuthProviderWeChatOpen
	}
	openID := strings.TrimSpace(binding.OpenID)
	unionID := strings.TrimSpace(binding.UnionID)
	openKey := provider + ":" + openID
	unionKey := ""
	if unionID != "" {
		unionKey = provider + ":" + unionID
	}
	userProvKey := provider + ":" + binding.UserID

	alreadyBoundCode := ErrCodeWeChatAlreadyBound
	alreadyBoundMsg := "该微信号已绑定其他账号，请先解绑后再试"
	userBoundCode := ErrCodePhoneAlreadyBoundWeChat
	userBoundMsg := "该手机号对应的账号已绑定其他微信号，禁止重复或盗绑"
	if provider == OAuthProviderGoogle {
		alreadyBoundCode = ErrCodeGoogleAlreadyBound
		alreadyBoundMsg = "该 Google 账号已绑定其他花花账号"
		userBoundCode = ErrCodeGoogleAlreadyBound
		userBoundMsg = "该账号已绑定其他 Google 邮箱，禁止覆盖绑定"
	}

	// 1. Prevent binding a third-party identity that already belongs to another user
	if existingBindID, ok := s.idxByOpenID[openKey]; ok {
		if existing := s.snap.OAuthBindings[existingBindID]; existing != nil && existing.UserID != binding.UserID {
			return newPortalError(http.StatusConflict, alreadyBoundCode, alreadyBoundMsg, nil)
		}
	}
	if unionKey != "" {
		if existingBindID, ok := s.idxByUnionID[unionKey]; ok {
			if existing := s.snap.OAuthBindings[existingBindID]; existing != nil && existing.UserID != binding.UserID {
				return newPortalError(http.StatusConflict, alreadyBoundCode, alreadyBoundMsg, nil)
			}
		}
	}

	// 2. Prevent hijacking a user account that is already bound to a DIFFERENT identity of the same provider
	if existingBindID, ok := s.idxByUserOAuth[userProvKey]; ok {
		if existing := s.snap.OAuthBindings[existingBindID]; existing != nil {
			sameOpen := existing.OpenID == openID
			sameUnion := existing.UnionID != "" && unionID != "" && existing.UnionID == unionID
			if !sameOpen && !sameUnion {
				return newPortalError(http.StatusConflict, userBoundCode, userBoundMsg, nil)
			}
			// Idempotent refresh of nickname/avatar/unionId for same identity
			existing.Nickname = firstNonEmpty(binding.Nickname, existing.Nickname)
			existing.AvatarURL = firstNonEmpty(binding.AvatarURL, existing.AvatarURL)
			if unionID != "" && existing.UnionID == "" {
				existing.UnionID = unionID
				s.idxByUnionID[provider+":"+existing.UnionID] = existing.ID
			}
			existing.UpdatedAt = s.now()
			if u := s.snap.Users[binding.UserID]; u != nil {
				if provider == OAuthProviderWeChatOpen {
					u.WeChatBound = true
					u.WeChatNickname = existing.Nickname
				} else if provider == OAuthProviderGoogle {
					u.GoogleBound = true
					if existing.UnionID != "" {
						u.GoogleEmail = existing.UnionID
					}
				}
				if u.AvatarURL == "" {
					u.AvatarURL = existing.AvatarURL
				}
				u.UpdatedAt = s.now()
			}
			return nil
		}
	}

	cp := *binding
	cp.Provider = provider
	cp.OpenID = openID
	cp.UnionID = unionID
	if cp.ID == "" {
		cp.ID = "oab_" + randHex(8)
	}
	s.snap.OAuthBindings[cp.ID] = &cp
	s.idxByOpenID[openKey] = cp.ID
	if unionKey != "" {
		s.idxByUnionID[unionKey] = cp.ID
	}
	s.idxByUserOAuth[userProvKey] = cp.ID
	if provider == OAuthProviderWeChatOpen {
		s.idxByUserWeChat[cp.UserID] = cp.ID
	}

	if u := s.snap.Users[cp.UserID]; u != nil {
		if provider == OAuthProviderWeChatOpen {
			u.WeChatBound = true
			u.WeChatNickname = cp.Nickname
		} else if provider == OAuthProviderGoogle {
			u.GoogleBound = true
			if cp.UnionID != "" {
				u.GoogleEmail = cp.UnionID
				if u.Email == "" {
					u.Email = strings.ToLower(cp.UnionID)
					u.EmailVerified = true
					s.idxByEmail[u.Email] = u.ID
				}
			}
		}
		if u.AvatarURL == "" && cp.AvatarURL != "" {
			u.AvatarURL = cp.AvatarURL
		}
		u.UpdatedAt = s.now()
	}
	return nil
}

func (s *LocalTransactionalStore) GetWeChatBindingByIdentity(ctx context.Context, openID, unionID string) (*OAuthBinding, bool, error) {
	return s.GetOAuthBindingByIdentity(ctx, OAuthProviderWeChatOpen, openID, unionID)
}

func (s *LocalTransactionalStore) GetWeChatBindingByUserID(ctx context.Context, userID string) (*OAuthBinding, bool, error) {
	return s.GetOAuthBindingByUserID(ctx, OAuthProviderWeChatOpen, userID)
}

func (s *LocalTransactionalStore) GetOAuthBindingByIdentity(_ context.Context, provider, openID, unionID string) (*OAuthBinding, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	prov := strings.TrimSpace(provider)
	if prov == "" {
		prov = OAuthProviderWeChatOpen
	}
	if u := strings.TrimSpace(unionID); u != "" {
		if id, ok := s.idxByUnionID[prov+":"+u]; ok {
			if rec := s.snap.OAuthBindings[id]; rec != nil {
				cp := *rec
				return &cp, true, nil
			}
		}
	}
	if o := strings.TrimSpace(openID); o != "" {
		if id, ok := s.idxByOpenID[prov+":"+o]; ok {
			if rec := s.snap.OAuthBindings[id]; rec != nil {
				cp := *rec
				return &cp, true, nil
			}
		}
	}
	return nil, false, nil
}

func (s *LocalTransactionalStore) GetOAuthBindingByUserID(_ context.Context, provider, userID string) (*OAuthBinding, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	prov := strings.TrimSpace(provider)
	if prov == "" {
		prov = OAuthProviderWeChatOpen
	}
	id, ok := s.idxByUserOAuth[prov+":"+strings.TrimSpace(userID)]
	if !ok {
		return nil, false, nil
	}
	rec := s.snap.OAuthBindings[id]
	if rec == nil {
		return nil, false, nil
	}
	cp := *rec
	return &cp, true, nil
}

func (s *LocalTransactionalStore) ListOAuthBindings(_ context.Context) ([]*OAuthBinding, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*OAuthBinding, 0, len(s.snap.OAuthBindings))
	for _, b := range s.snap.OAuthBindings {
		cp := *b
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].BoundAt.After(out[j].BoundAt)
	})
	return out, nil
}

func (s *LocalTransactionalStore) CheckSMSRateLimit(_ context.Context, phone, clientIP string, now time.Time) (int, *PortalError) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dayStart := now.Add(-24 * time.Hour)
	var latestForPhone *SMSCodeRecord
	phoneDailyCount := 0
	ipDailyCount := 0

	for _, rec := range s.snap.SMSCodes {
		if rec.CreatedAt.After(dayStart) {
			if rec.Phone == phone {
				phoneDailyCount++
			}
			if clientIP != "" && rec.ClientIP == clientIP {
				ipDailyCount++
			}
		}
		if rec.Phone == phone {
			if latestForPhone == nil || rec.CreatedAt.After(latestForPhone.CreatedAt) {
				latestForPhone = rec
			}
		}
	}

	if latestForPhone != nil {
		elapsed := now.Sub(latestForPhone.CreatedAt)
		if elapsed < smsCooldownDuration {
			rem := int((smsCooldownDuration - elapsed + time.Second - 1) / time.Second)
			if rem < 1 {
				rem = 1
			}
			return rem, newPortalError(http.StatusTooManyRequests, ErrCodeSMSCooldown,
				fmt.Sprintf("发送过于频繁，请 %d 秒后再获取验证码", rem),
				map[string]any{"retryAfter": rem})
		}
	}

	if phoneDailyCount >= smsDailyPhoneLimit {
		return 3600, newPortalError(http.StatusTooManyRequests, ErrCodeSMSDailyLimit,
			"该手机号今日验证码发送次数已达上限，请明日再试", map[string]any{"dailyLimit": smsDailyPhoneLimit})
	}
	if clientIP != "" && ipDailyCount >= smsDailyIPLimit {
		return 3600, newPortalError(http.StatusTooManyRequests, ErrCodeSMSDailyLimit,
			"当前网络请求验证码过于频繁，已触发防刷保护，请稍后再试", map[string]any{"ipDailyLimit": smsDailyIPLimit})
	}
	return 0, nil
}

func (s *LocalTransactionalStore) SaveSMSCode(_ context.Context, rec *SMSCodeRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Invalidate previous unused codes for the same phone + scene
	for _, old := range s.snap.SMSCodes {
		if old.Phone == rec.Phone && old.Scene == rec.Scene && !old.Used && !old.Invalidated {
			old.Invalidated = true
		}
	}
	cp := *rec
	if cp.MaxAttempts <= 0 {
		cp.MaxAttempts = smsMaxVerifyTries
	}
	s.snap.SMSCodes = append(s.snap.SMSCodes, &cp)
	// Prune very old SMS records (> 48h) to keep snapshots compact while preserving 24h rate limits
	cutoff := s.now().Add(-48 * time.Hour)
	if len(s.snap.SMSCodes) > 2000 {
		filtered := s.snap.SMSCodes[:0]
		for _, r := range s.snap.SMSCodes {
			if r.CreatedAt.After(cutoff) {
				filtered = append(filtered, r)
			}
		}
		s.snap.SMSCodes = filtered
	}
	return s.commitLocked("SAVE_SMS_CODE", cp.ID)
}

func (s *LocalTransactionalStore) VerifyAndConsumeSMSCode(_ context.Context, phone, scene, rawCode string, now time.Time) error {
	cleanCode := strings.TrimSpace(rawCode)
	if len(cleanCode) != 6 {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "请输入 6 位短信验证码", nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var latest *SMSCodeRecord
	for i := len(s.snap.SMSCodes) - 1; i >= 0; i-- {
		r := s.snap.SMSCodes[i]
		if r.Phone == phone && r.Scene == scene {
			latest = r
			break
		}
	}
	if latest == nil {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "请先获取短信验证码", nil)
	}
	if latest.Used {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "短信验证码已使用，请重新获取", nil)
	}
	if latest.Invalidated || latest.Attempts >= latest.MaxAttempts {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSLocked, "短信验证码连续输错次数过多已自动作废，请重新获取", nil)
	}
	if !now.Before(latest.ExpiresAt) {
		latest.Invalidated = true
		_ = s.commitLocked("EXPIRE_SMS_CODE", latest.ID)
		return newPortalError(http.StatusBadRequest, ErrCodeSMSExpired, "短信验证码已过期，请重新获取", nil)
	}

	if !verifySMSCodeHash(latest.Salt, cleanCode, latest.CodeHash) {
		latest.Attempts++
		remaining := latest.MaxAttempts - latest.Attempts
		if remaining <= 0 {
			latest.Invalidated = true
			_ = s.commitLocked("LOCK_SMS_CODE", latest.ID)
			return newPortalError(http.StatusBadRequest, ErrCodeSMSLocked, "短信验证码连续输错 5 次已自动作废，请重新获取", map[string]any{"remainingAttempts": 0})
		}
		_ = s.commitLocked("FAIL_SMS_CODE", latest.ID)
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid,
			fmt.Sprintf("短信验证码错误，还可重试 %d 次", remaining),
			map[string]any{"remainingAttempts": remaining})
	}

	latest.Used = true
	return s.commitLocked("CONSUME_SMS_CODE", latest.ID)
}

func (s *LocalTransactionalStore) SaveWeChatSession(_ context.Context, sess *WeChatQRSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := cloneWeChatSession(sess)
	s.snap.WeChatSessions[cp.State] = cp
	if cp.BindToken != "" {
		s.idxByBindToken[cp.BindToken] = cp.State
	}
	// Light housekeeping: purge sessions older than 2 hours
	cutoff := s.now().Add(-2 * time.Hour)
	if len(s.snap.WeChatSessions) > 500 {
		for st, item := range s.snap.WeChatSessions {
			if item.CreatedAt.Before(cutoff) && st != cp.State {
				if item.BindToken != "" {
					delete(s.idxByBindToken, item.BindToken)
				}
				delete(s.snap.WeChatSessions, st)
			}
		}
	}
	return s.commitLocked("SAVE_WECHAT_SESSION", cp.State)
}

func (s *LocalTransactionalStore) GetWeChatSession(_ context.Context, state string) (*WeChatQRSession, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.snap.WeChatSessions[strings.TrimSpace(state)]
	if !ok || sess == nil {
		return nil, false, nil
	}
	return cloneWeChatSession(sess), true, nil
}

func (s *LocalTransactionalStore) PeekBindToken(_ context.Context, bindToken string, now time.Time) (*WeChatQRSession, error) {
	token := strings.TrimSpace(bindToken)
	if token == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "缺少微信绑定令牌 bindToken", nil)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	state, ok := s.idxByBindToken[token]
	if !ok {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌无效或已失效，请重新扫码", nil)
	}
	sess := s.snap.WeChatSessions[state]
	if sess == nil || sess.BindToken != token || sess.BindTokenUsed {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌已使用或失效，请重新扫码", nil)
	}
	if sess.BindTokenExpiresAt != nil && !now.Before(*sess.BindTokenExpiresAt) {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenExpired, "微信绑定令牌已过期（10分钟有效），请重新扫码", nil)
	}
	return cloneWeChatSession(sess), nil
}

func (s *LocalTransactionalStore) CompleteWeChatBindPhone(
	_ context.Context,
	bindToken string,
	user *PortalUser,
	createNewUser bool,
	binding *OAuthBinding,
	accessToken string,
	now time.Time,
) (*PortalUser, *OAuthBinding, error) {
	token := strings.TrimSpace(bindToken)
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.idxByBindToken[token]
	if !ok {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌无效或已失效", nil)
	}
	sess := s.snap.WeChatSessions[state]
	if sess == nil || sess.BindToken != token || sess.BindTokenUsed {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌已被消费，请重新扫码", nil)
	}
	if sess.BindTokenExpiresAt != nil && !now.Before(*sess.BindTokenExpiresAt) {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenExpired, "微信绑定令牌已过期，请重新扫码", nil)
	}

	if createNewUser {
		normUser := strings.ToLower(strings.TrimSpace(user.Username))
		if existingID, exists := s.idxByUsername[normUser]; exists && existingID != user.ID {
			return nil, nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
		}
		if existingID, exists := s.idxByPhone[user.Phone]; exists && existingID != user.ID {
			return nil, nil, newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已存在，请重试合号流程", nil)
		}
	} else {
		// Pre-check that existing user does not already have a DIFFERENT WeChat bound before modifying state
		if existingBindID, exists := s.idxByUserWeChat[user.ID]; exists {
			if existing := s.snap.OAuthBindings[existingBindID]; existing != nil {
				sameOpen := existing.OpenID == strings.TrimSpace(binding.OpenID)
				sameUnion := existing.UnionID != "" && binding.UnionID != "" && existing.UnionID == strings.TrimSpace(binding.UnionID)
				if !sameOpen && !sameUnion {
					return nil, nil, newPortalError(http.StatusConflict, ErrCodePhoneAlreadyBoundWeChat,
						"该手机号已绑定其他微信号，为保障账号安全拒绝盗绑", nil)
				}
			}
		}
	}

	// Pre-check WeChat identity isn't bound to another user
	openKey := OAuthProviderWeChatOpen + ":" + strings.TrimSpace(binding.OpenID)
	if existingBindID, exists := s.idxByOpenID[openKey]; exists {
		if existing := s.snap.OAuthBindings[existingBindID]; existing != nil && existing.UserID != user.ID {
			return nil, nil, newPortalError(http.StatusConflict, ErrCodeWeChatAlreadyBound, "该微信号已绑定其他手机号账号", nil)
		}
	}
	if strings.TrimSpace(binding.UnionID) != "" {
		unionKey := OAuthProviderWeChatOpen + ":" + strings.TrimSpace(binding.UnionID)
		if existingBindID, exists := s.idxByUnionID[unionKey]; exists {
			if existing := s.snap.OAuthBindings[existingBindID]; existing != nil && existing.UserID != user.ID {
				return nil, nil, newPortalError(http.StatusConflict, ErrCodeWeChatAlreadyBound, "该微信 UnionID 已绑定其他手机号账号", nil)
			}
		}
	}

	// Commit user record
	if createNewUser {
		cpUser := clonePortalUser(user)
		cpUser.Username = strings.ToLower(strings.TrimSpace(cpUser.Username))
		s.snap.Users[cpUser.ID] = cpUser
		s.idxByUsername[cpUser.Username] = cpUser.ID
		if cpUser.Phone != "" {
			s.idxByPhone[cpUser.Phone] = cpUser.ID
		}
	} else if existingUser := s.snap.Users[user.ID]; existingUser != nil {
		existingUser.PhoneVerified = true
		existingUser.LastLoginAt = &now
		if user.LastMachineID != "" {
			existingUser.LastMachineID = user.LastMachineID
		}
		existingUser.UpdatedAt = now
	}

	// Commit WeChat binding
	if err := s.bindWeChatLocked(binding); err != nil {
		return nil, nil, err
	}

	// Burn one-time bindToken & advance QR session to authenticated
	sess.BindTokenUsed = true
	sess.Status = WeChatStatusAuthenticated
	sess.UserID = user.ID
	sess.AccessToken = accessToken
	sess.UpdatedAt = now

	if err := s.commitLocked("WECHAT_BIND_PHONE", user.ID); err != nil {
		return nil, nil, err
	}

	savedUser := clonePortalUser(s.snap.Users[user.ID])
	bindID := s.idxByUserWeChat[user.ID]
	var savedBind OAuthBinding
	if b := s.snap.OAuthBindings[bindID]; b != nil {
		savedBind = *b
	}
	return savedUser, &savedBind, nil
}

func (s *LocalTransactionalStore) SaveOrderMeta(_ context.Context, meta *PortalOrderMeta) error {
	if meta == nil || strings.TrimSpace(meta.MerchantOrderNo) == "" {
		return newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "订单元数据无效", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *meta
	s.snap.OrderMetas[cp.MerchantOrderNo] = &cp
	return s.commitLocked("SAVE_ORDER_META", cp.MerchantOrderNo)
}

func (s *LocalTransactionalStore) GetOrderMetaByOrderNo(_ context.Context, orderNo string) (*PortalOrderMeta, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.snap.OrderMetas[strings.TrimSpace(orderNo)]
	if !ok || m == nil {
		return nil, false, nil
	}
	cp := *m
	return &cp, true, nil
}

func (s *LocalTransactionalStore) ListOrderMetasByUser(_ context.Context, userID string, clientChannel string, offset, limit int) ([]*PortalOrderMeta, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*PortalOrderMeta, 0)
	for _, m := range s.snap.OrderMetas {
		if m.UserID != userID {
			continue
		}
		if clientChannel != "" && m.ClientChannel != clientChannel {
			continue
		}
		cp := *m
		list = append(list, &cp)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	total := len(list)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []*PortalOrderMeta{}, total, nil
	}
	if limit <= 0 || offset+limit > total {
		limit = total - offset
	}
	return list[offset : offset+limit], total, nil
}

func (s *LocalTransactionalStore) GetSiteConfig(_ context.Context) (*SiteConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.snap.SiteConfig == nil {
		return DefaultSiteConfig(s.now()), nil
	}
	cp := *s.snap.SiteConfig
	return &cp, nil
}

func (s *LocalTransactionalStore) SaveSiteConfig(_ context.Context, cfg *SiteConfig) error {
	if cfg == nil {
		return newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "站点配置不能为空", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *cfg
	cp.UpdatedAt = s.now()
	s.snap.SiteConfig = &cp
	return s.commitLocked("SAVE_SITE_CONFIG", "default")
}

func (s *LocalTransactionalStore) rebuildIndexesLocked() {
	s.idxByUsername = make(map[string]string, len(s.snap.Users))
	s.idxByPhone = make(map[string]string, len(s.snap.Users))
	s.idxByEmail = make(map[string]string, len(s.snap.Users))
	s.idxByOpenID = make(map[string]string, len(s.snap.OAuthBindings))
	s.idxByUnionID = make(map[string]string, len(s.snap.OAuthBindings))
	s.idxByUserWeChat = make(map[string]string, len(s.snap.OAuthBindings))
	s.idxByUserOAuth = make(map[string]string, len(s.snap.OAuthBindings))
	s.idxByBindToken = make(map[string]string, len(s.snap.WeChatSessions))

	for id, u := range s.snap.Users {
		if u == nil {
			continue
		}
		if u.Username != "" {
			s.idxByUsername[strings.ToLower(u.Username)] = id
		}
		if u.Phone != "" {
			s.idxByPhone[u.Phone] = id
		}
		if u.Email != "" {
			s.idxByEmail[strings.ToLower(u.Email)] = id
		}
	}
	for id, b := range s.snap.OAuthBindings {
		if b == nil {
			continue
		}
		prov := b.Provider
		if prov == "" {
			prov = OAuthProviderWeChatOpen
		}
		if b.OpenID != "" {
			s.idxByOpenID[prov+":"+b.OpenID] = id
		}
		if b.UnionID != "" {
			s.idxByUnionID[prov+":"+b.UnionID] = id
		}
		if b.UserID != "" {
			s.idxByUserOAuth[prov+":"+b.UserID] = id
			if prov == OAuthProviderWeChatOpen {
				s.idxByUserWeChat[b.UserID] = id
			}
		}
	}
	for st, sess := range s.snap.WeChatSessions {
		if sess != nil && sess.BindToken != "" {
			s.idxByBindToken[sess.BindToken] = st
		}
	}
}

func (s *LocalTransactionalStore) load() error {
	raw, err := os.ReadFile(s.storageFile)
	if err != nil {
		return err
	}
	var dump localDBSnapshot
	if err := json.Unmarshal(raw, &dump); err != nil {
		return err
	}
	if dump.Users == nil {
		dump.Users = make(map[string]*PortalUser)
	}
	if dump.OAuthBindings == nil {
		dump.OAuthBindings = make(map[string]*OAuthBinding)
	}
	if dump.WeChatSessions == nil {
		dump.WeChatSessions = make(map[string]*WeChatQRSession)
	}
	if dump.OrderMetas == nil {
		dump.OrderMetas = make(map[string]*PortalOrderMeta)
	}
	if dump.SiteConfig == nil {
		dump.SiteConfig = DefaultSiteConfig(s.now())
	}
	s.snap = dump
	return nil
}

func (s *LocalTransactionalStore) commitLocked(op, entityID string) error {
	s.snap.WALSequence++
	entry := walEntry{
		Seq:       s.snap.WALSequence,
		Op:        op,
		EntityID:  entityID,
		Timestamp: s.now().UTC(),
	}
	if line, err := json.Marshal(entry); err == nil {
		if f, err := os.OpenFile(s.walFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			_, _ = f.Write(append(line, '\n'))
			_ = f.Close()
		}
	}
	raw, err := json.MarshalIndent(s.snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.storageFile)
}

func clonePortalUser(u *PortalUser) *PortalUser {
	if u == nil {
		return nil
	}
	cp := *u
	if u.LastLoginAt != nil {
		t := *u.LastLoginAt
		cp.LastLoginAt = &t
	}
	return &cp
}

func cloneWeChatSession(sess *WeChatQRSession) *WeChatQRSession {
	if sess == nil {
		return nil
	}
	cp := *sess
	if sess.BindTokenExpiresAt != nil {
		t := *sess.BindTokenExpiresAt
		cp.BindTokenExpiresAt = &t
	}
	return &cp
}

func hashSMSCode(salt, rawCode string) string {
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte(rawCode))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifySMSCodeHash(salt, rawCode, expectedHex string) bool {
	actual := hashSMSCode(salt, rawCode)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expectedHex)) == 1
}

// =============================================================================
// 2. Standard Library database/sql Adapter (PostgreSQL 16 / MySQL 8.0 / SQLite 3)
//    Matches deploy/us-server/migrations/001_init_{postgres,mysql,sqlite}.sql
// =============================================================================

// SQLStoreAdapter implements Store on top of Go's standard library database/sql.
// Any external driver (e.g. pgx/v5/stdlib, lib/pq, go-sql-driver/mysql, modernc.org/sqlite)
// registered at build time plugs directly into this adapter without altering business logic.
type SQLStoreAdapter struct {
	logicalDriver string
	sqlDriver     string
	dsnMasked     string
	db            *sql.DB
	now           func() time.Time
}

func NewSQLStoreAdapter(logicalDriver, sqlDriver, dsn string, nowFn func() time.Time) (*SQLStoreAdapter, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	db, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLStoreAdapter{
		logicalDriver: logicalDriver,
		sqlDriver:     sqlDriver,
		dsnMasked:     MaskDSN(dsn),
		db:            db,
		now:           nowFn,
	}, nil
}

// RebindPlaceholders converts generic '?' placeholders into PostgreSQL '$1, $2, ...' style when needed.
func (s *SQLStoreAdapter) rebind(query string) string {
	if s.logicalDriver != DBDriverPostgres {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	idx := 1
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			fmt.Fprintf(&b, "$%d", idx)
			idx++
		} else {
			b.WriteByte(query[i])
		}
	}
	return b.String()
}

func (s *SQLStoreAdapter) DriverName() string             { return s.logicalDriver }
func (s *SQLStoreAdapter) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *SQLStoreAdapter) Close() error                   { return s.db.Close() }

func (s *SQLStoreAdapter) Stats(ctx context.Context) StoreStats {
	st := StoreStats{
		ActiveDriver:     s.logicalDriver,
		ConfiguredDriver: s.logicalDriver,
		DSNMergedHint:    s.dsnMasked,
		SQLDriverReady:   true,
	}
	_ = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&st.UsersCount)
	_ = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_oauth_bindings").Scan(&st.OAuthCount)
	_ = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM wechat_qr_sessions").Scan(&st.WeChatSessCount)
	_ = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM payment_orders").Scan(&st.OrderMetaCount)
	return st
}

func (s *SQLStoreAdapter) CreateUser(ctx context.Context, u *PortalUser) error {
	q := s.rebind(`INSERT INTO users (id, username, display_name, phone, phone_verified, avatar_url, password_hash, password_salt, password_iterations, role, status, registered_via, wechat_bound, wechat_nickname, last_machine_id, last_login_ip, last_login_at, created_at, updated_at,email,email_verified) VALUES (?,?,?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	_, err := s.db.ExecContext(ctx, q,
		u.ID, strings.ToLower(u.Username), u.DisplayName, nullIfEmpty(u.Phone), u.PhoneVerified, u.AvatarURL,
		u.PasswordHash, u.PasswordSalt, u.PasswordIterations, u.Role, u.Status, u.RegisteredVia,
		u.WeChatBound, u.WeChatNickname, u.LastMachineID, u.LastLoginIP, u.LastLoginAt, u.CreatedAt, u.UpdatedAt, nullIfEmpty(u.Email), u.EmailVerified,
	)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "phone") && (strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")) {
			return newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已注册", nil)
		}
		if strings.Contains(msg, "username") && (strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")) {
			return newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
		}
		return err
	}
	return nil
}

func (s *SQLStoreAdapter) UpdateUser(ctx context.Context, u *PortalUser) error {
	q := s.rebind(`UPDATE users SET display_name=?, phone=?, phone_verified=?, avatar_url=?, role=?, status=?, wechat_bound=?, wechat_nickname=?, last_machine_id=?, last_login_ip=?, last_login_at=?, updated_at=?,email=?,email_verified=? WHERE id=?`)
	_, err := s.db.ExecContext(ctx, q,
		u.DisplayName, nullIfEmpty(u.Phone), u.PhoneVerified, u.AvatarURL, u.Role, u.Status,
		u.WeChatBound, u.WeChatNickname, u.LastMachineID, u.LastLoginIP, u.LastLoginAt, u.UpdatedAt, nullIfEmpty(u.Email), u.EmailVerified, u.ID,
	)
	return err
}

func (s *SQLStoreAdapter) SetUserPassword(ctx context.Context, id, hash, salt string, iterations int, now time.Time) error {
	res, err := s.db.ExecContext(ctx, s.rebind(`UPDATE users SET password_hash=?, password_salt=?, password_iterations=?, updated_at=? WHERE id=?`), hash, salt, iterations, now, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return newPortalError(http.StatusNotFound, ErrCodeInvalidRequest, "用户不存在", nil)
	}
	return nil
}

func (s *SQLStoreAdapter) scanUser(row *sql.Row) (*PortalUser, bool, error) {
	var u PortalUser
	var phone sql.NullString
	var lastLogin sql.NullTime
	err := row.Scan(
		&u.ID, &u.Username, &u.DisplayName, &phone, &u.PhoneVerified, &u.AvatarURL,
		&u.PasswordHash, &u.PasswordSalt, &u.PasswordIterations, &u.Role, &u.Status, &u.RegisteredVia,
		&u.WeChatBound, &u.WeChatNickname, &u.LastMachineID, &u.LastLoginIP, &lastLogin, &u.CreatedAt, &u.UpdatedAt, &u.Email, &u.EmailVerified,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	u.Phone = phone.String
	if lastLogin.Valid {
		t := lastLogin.Time
		u.LastLoginAt = &t
	}
	return &u, true, nil
}

const sqlUserColumns = `id, username, display_name, phone, phone_verified, avatar_url, password_hash, password_salt, password_iterations, role, status, registered_via, wechat_bound, wechat_nickname, last_machine_id, last_login_ip, last_login_at, created_at, updated_at,COALESCE(email,''),COALESCE(email_verified,false)`

func (s *SQLStoreAdapter) GetUserByID(ctx context.Context, id string) (*PortalUser, bool, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, s.rebind("SELECT "+sqlUserColumns+" FROM users WHERE id=?"), id))
}

func (s *SQLStoreAdapter) GetUserByUsername(ctx context.Context, username string) (*PortalUser, bool, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, s.rebind("SELECT "+sqlUserColumns+" FROM users WHERE LOWER(username)=?"), strings.ToLower(strings.TrimSpace(username))))
}

func (s *SQLStoreAdapter) GetUserByPhone(ctx context.Context, phone string) (*PortalUser, bool, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, s.rebind("SELECT "+sqlUserColumns+" FROM users WHERE phone=?"), strings.TrimSpace(phone)))
}

func (s *SQLStoreAdapter) GetUserByEmail(ctx context.Context, email string) (*PortalUser, bool, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, false, nil
	}
	u, found, err := s.scanUser(s.db.QueryRowContext(ctx, s.rebind("SELECT "+sqlUserColumns+" FROM users WHERE LOWER(email)=?"), norm))
	if err != nil {
		// Backward-compatible fallback if migration 003 hasn't been applied yet
		if strings.Contains(strings.ToLower(err.Error()), "email") {
			return nil, false, nil
		}
		return nil, false, err
	}
	return u, found, nil
}

func (s *SQLStoreAdapter) ListUsers(ctx context.Context, offset, limit int) ([]*PortalUser, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, s.rebind("SELECT "+sqlUserColumns+" FROM users ORDER BY created_at DESC LIMIT ? OFFSET ?"), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]*PortalUser, 0)
	for rows.Next() {
		var u PortalUser
		var phone sql.NullString
		var lastLogin sql.NullTime
		if err := rows.Scan(
			&u.ID, &u.Username, &u.DisplayName, &phone, &u.PhoneVerified, &u.AvatarURL,
			&u.PasswordHash, &u.PasswordSalt, &u.PasswordIterations, &u.Role, &u.Status, &u.RegisteredVia,
			&u.WeChatBound, &u.WeChatNickname, &u.LastMachineID, &u.LastLoginIP, &lastLogin, &u.CreatedAt, &u.UpdatedAt, &u.Email, &u.EmailVerified,
		); err != nil {
			return nil, 0, err
		}
		u.Phone = phone.String
		if lastLogin.Valid {
			t := lastLogin.Time
			u.LastLoginAt = &t
		}
		out = append(out, &u)
	}
	return out, total, rows.Err()
}

func (s *SQLStoreAdapter) BindWeChatAccount(ctx context.Context, b *OAuthBinding) error {
	return s.BindOAuthAccount(ctx, b)
}

func (s *SQLStoreAdapter) BindOAuthAccount(ctx context.Context, b *OAuthBinding) error {
	prov := strings.TrimSpace(b.Provider)
	if prov == "" {
		prov = OAuthProviderWeChatOpen
	}
	existing, found, err := s.GetOAuthBindingByUserID(ctx, prov, b.UserID)
	if err != nil {
		return err
	}
	if found && existing.OpenID != b.OpenID {
		if prov == OAuthProviderGoogle {
			return newPortalError(http.StatusConflict, ErrCodeGoogleAlreadyBound, "该账号已绑定其他 Google 邮箱", nil)
		}
		return newPortalError(http.StatusConflict, ErrCodePhoneAlreadyBoundWeChat, "该手机号已绑定其他微信号", nil)
	}
	if found {
		q := s.rebind(`UPDATE user_oauth_bindings SET nickname=?, avatar_url=?, union_id=COALESCE(NULLIF(?, ''), union_id), updated_at=? WHERE id=?`)
		_, err = s.db.ExecContext(ctx, q, b.Nickname, b.AvatarURL, strings.TrimSpace(b.UnionID), b.UpdatedAt, existing.ID)
		return err
	}
	if b.ID == "" {
		b.ID = "oab_" + randHex(8)
	}
	q := s.rebind(`INSERT INTO user_oauth_bindings (id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	_, err = s.db.ExecContext(ctx, q, b.ID, b.UserID, prov, b.OpenID, nullIfEmpty(b.UnionID), b.Nickname, b.AvatarURL, b.BoundAt, b.UpdatedAt)
	return err
}

func (s *SQLStoreAdapter) GetWeChatBindingByIdentity(ctx context.Context, openID, unionID string) (*OAuthBinding, bool, error) {
	return s.GetOAuthBindingByIdentity(ctx, OAuthProviderWeChatOpen, openID, unionID)
}

func (s *SQLStoreAdapter) GetWeChatBindingByUserID(ctx context.Context, userID string) (*OAuthBinding, bool, error) {
	return s.GetOAuthBindingByUserID(ctx, OAuthProviderWeChatOpen, userID)
}

func (s *SQLStoreAdapter) GetOAuthBindingByIdentity(ctx context.Context, provider, openID, unionID string) (*OAuthBinding, bool, error) {
	prov := strings.TrimSpace(provider)
	if prov == "" {
		prov = OAuthProviderWeChatOpen
	}
	var b OAuthBinding
	var uID sql.NullString
	var err error
	if strings.TrimSpace(unionID) != "" {
		err = s.db.QueryRowContext(ctx, s.rebind(`SELECT id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at FROM user_oauth_bindings WHERE provider=? AND union_id=?`), prov, unionID).
			Scan(&b.ID, &b.UserID, &b.Provider, &b.OpenID, &uID, &b.Nickname, &b.AvatarURL, &b.BoundAt, &b.UpdatedAt)
		if err == nil {
			b.UnionID = uID.String
			return &b, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
	}
	err = s.db.QueryRowContext(ctx, s.rebind(`SELECT id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at FROM user_oauth_bindings WHERE provider=? AND open_id=?`), prov, openID).
		Scan(&b.ID, &b.UserID, &b.Provider, &b.OpenID, &uID, &b.Nickname, &b.AvatarURL, &b.BoundAt, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.UnionID = uID.String
	return &b, true, nil
}

func (s *SQLStoreAdapter) GetOAuthBindingByUserID(ctx context.Context, provider, userID string) (*OAuthBinding, bool, error) {
	prov := strings.TrimSpace(provider)
	if prov == "" {
		prov = OAuthProviderWeChatOpen
	}
	var b OAuthBinding
	var uID sql.NullString
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at FROM user_oauth_bindings WHERE provider=? AND user_id=?`), prov, userID).
		Scan(&b.ID, &b.UserID, &b.Provider, &b.OpenID, &uID, &b.Nickname, &b.AvatarURL, &b.BoundAt, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.UnionID = uID.String
	return &b, true, nil
}

func (s *SQLStoreAdapter) ListOAuthBindings(ctx context.Context) ([]*OAuthBinding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at FROM user_oauth_bindings ORDER BY bound_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*OAuthBinding, 0)
	for rows.Next() {
		var b OAuthBinding
		var uID sql.NullString
		if err := rows.Scan(&b.ID, &b.UserID, &b.Provider, &b.OpenID, &uID, &b.Nickname, &b.AvatarURL, &b.BoundAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.UnionID = uID.String
		out = append(out, &b)
	}
	return out, rows.Err()
}

func (s *SQLStoreAdapter) CheckSMSRateLimit(ctx context.Context, phone, clientIP string, now time.Time) (int, *PortalError) {
	var lastCreated sql.NullTime
	_ = s.db.QueryRowContext(ctx, s.rebind(`SELECT MAX(created_at) FROM sms_verification_codes WHERE phone=?`), phone).Scan(&lastCreated)
	if lastCreated.Valid && now.Sub(lastCreated.Time) < smsCooldownDuration {
		rem := int((smsCooldownDuration - now.Sub(lastCreated.Time) + time.Second - 1) / time.Second)
		return rem, newPortalError(http.StatusTooManyRequests, ErrCodeSMSCooldown, fmt.Sprintf("发送过于频繁，请 %d 秒后再试", rem), map[string]any{"retryAfter": rem})
	}
	dayStart := now.Add(-24 * time.Hour)
	var phoneCnt, ipCnt int
	_ = s.db.QueryRowContext(ctx, s.rebind(`SELECT COUNT(*) FROM sms_verification_codes WHERE phone=? AND created_at>?`), phone, dayStart).Scan(&phoneCnt)
	if phoneCnt >= smsDailyPhoneLimit {
		return 3600, newPortalError(http.StatusTooManyRequests, ErrCodeSMSDailyLimit, "该手机号今日验证码次数已达上限", nil)
	}
	if clientIP != "" {
		_ = s.db.QueryRowContext(ctx, s.rebind(`SELECT COUNT(*) FROM sms_verification_codes WHERE client_ip=? AND created_at>?`), clientIP, dayStart).Scan(&ipCnt)
		if ipCnt >= smsDailyIPLimit {
			return 3600, newPortalError(http.StatusTooManyRequests, ErrCodeSMSDailyLimit, "当前IP今日发送验证码已达上限", nil)
		}
	}
	return 0, nil
}

func (s *SQLStoreAdapter) SaveSMSCode(ctx context.Context, rec *SMSCodeRecord) error {
	_, _ = s.db.ExecContext(ctx, s.rebind(`UPDATE sms_verification_codes SET invalidated=true WHERE phone=? AND scene=? AND used=false AND invalidated=false`), rec.Phone, rec.Scene)
	_, err := s.db.ExecContext(ctx, s.rebind(`INSERT INTO sms_verification_codes (id, phone, scene, code_hash, salt, client_ip, attempts, max_attempts, used, invalidated, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		rec.ID, rec.Phone, rec.Scene, rec.CodeHash, rec.Salt, rec.ClientIP, rec.Attempts, rec.MaxAttempts, rec.Used, rec.Invalidated, rec.ExpiresAt, rec.CreatedAt)
	return err
}

func (s *SQLStoreAdapter) VerifyAndConsumeSMSCode(ctx context.Context, phone, scene, rawCode string, now time.Time) error {
	var r SMSCodeRecord
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT id, phone, scene, code_hash, salt, client_ip, attempts, max_attempts, used, invalidated, expires_at, created_at FROM sms_verification_codes WHERE phone=? AND scene=? ORDER BY created_at DESC LIMIT 1`), phone, scene).
		Scan(&r.ID, &r.Phone, &r.Scene, &r.CodeHash, &r.Salt, &r.ClientIP, &r.Attempts, &r.MaxAttempts, &r.Used, &r.Invalidated, &r.ExpiresAt, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "请先获取短信验证码", nil)
	}
	if err != nil {
		return err
	}
	if r.Used {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "短信验证码已使用", nil)
	}
	if r.Invalidated || r.Attempts >= r.MaxAttempts {
		return newPortalError(http.StatusBadRequest, ErrCodeSMSLocked, "短信验证码已作废，请重新获取", nil)
	}
	if !now.Before(r.ExpiresAt) {
		_, _ = s.db.ExecContext(ctx, s.rebind(`UPDATE sms_verification_codes SET invalidated=true WHERE id=?`), r.ID)
		return newPortalError(http.StatusBadRequest, ErrCodeSMSExpired, "短信验证码已过期", nil)
	}
	if !verifySMSCodeHash(r.Salt, strings.TrimSpace(rawCode), r.CodeHash) {
		next := r.Attempts + 1
		inv := next >= r.MaxAttempts
		_, _ = s.db.ExecContext(ctx, s.rebind(`UPDATE sms_verification_codes SET attempts=?, invalidated=? WHERE id=?`), next, inv, r.ID)
		if inv {
			return newPortalError(http.StatusBadRequest, ErrCodeSMSLocked, "短信验证码连续输错 5 次已自动作废", nil)
		}
		return newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, fmt.Sprintf("短信验证码错误，还可重试 %d 次", r.MaxAttempts-next), nil)
	}
	_, err = s.db.ExecContext(ctx, s.rebind(`UPDATE sms_verification_codes SET used=true WHERE id=?`), r.ID)
	return err
}

func (s *SQLStoreAdapter) SaveWeChatSession(ctx context.Context, sess *WeChatQRSession) error {
	// Upsert via delete+insert inside transaction for cross-engine (PG/MySQL/SQLite) portability
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.ExecContext(ctx, s.rebind(`DELETE FROM wechat_qr_sessions WHERE state=?`), sess.State)
	_, err = tx.ExecContext(ctx, s.rebind(`INSERT INTO wechat_qr_sessions (state, status, mode, authorize_url, open_id, union_id, nickname, avatar_url, bind_token, bind_token_used, bind_token_expires_at, user_id, access_token, client_channel, machine_id, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		sess.State, sess.Status, sess.Mode, sess.AuthorizeURL, sess.OpenID, sess.UnionID, sess.Nickname, sess.AvatarURL,
		nullIfEmpty(sess.BindToken), sess.BindTokenUsed, sess.BindTokenExpiresAt, sess.UserID, sess.AccessToken,
		sess.ClientChannel, sess.MachineID, sess.ExpiresAt, sess.CreatedAt, sess.UpdatedAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStoreAdapter) GetWeChatSession(ctx context.Context, state string) (*WeChatQRSession, bool, error) {
	var sess WeChatQRSession
	var bindTok sql.NullString
	var bindExp sql.NullTime
	var accessTok sql.NullString
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT state, status, mode, authorize_url, open_id, union_id, nickname, avatar_url, bind_token, bind_token_used, bind_token_expires_at, user_id, access_token, client_channel, machine_id, expires_at, created_at, updated_at FROM wechat_qr_sessions WHERE state=?`), state).
		Scan(&sess.State, &sess.Status, &sess.Mode, &sess.AuthorizeURL, &sess.OpenID, &sess.UnionID, &sess.Nickname, &sess.AvatarURL,
			&bindTok, &sess.BindTokenUsed, &bindExp, &sess.UserID, &accessTok, &sess.ClientChannel, &sess.MachineID, &sess.ExpiresAt, &sess.CreatedAt, &sess.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	sess.BindToken = bindTok.String
	sess.AccessToken = accessTok.String
	if bindExp.Valid {
		t := bindExp.Time
		sess.BindTokenExpiresAt = &t
	}
	return &sess, true, nil
}

func (s *SQLStoreAdapter) PeekBindToken(ctx context.Context, bindToken string, now time.Time) (*WeChatQRSession, error) {
	var state string
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT state FROM wechat_qr_sessions WHERE bind_token=?`), bindToken).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌无效", nil)
	}
	if err != nil {
		return nil, err
	}
	sess, ok, err := s.GetWeChatSession(ctx, state)
	if err != nil || !ok || sess.BindTokenUsed {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌已失效", nil)
	}
	if sess.BindTokenExpiresAt != nil && !now.Before(*sess.BindTokenExpiresAt) {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenExpired, "微信绑定令牌已过期", nil)
	}
	return sess, nil
}

func (s *SQLStoreAdapter) CompleteWeChatBindPhone(ctx context.Context, bindToken string, user *PortalUser, createNewUser bool, binding *OAuthBinding, accessToken string, now time.Time) (*PortalUser, *OAuthBinding, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Validate one-time bind_token inside transaction
	var state string
	var bindUsed bool
	var bindExp sql.NullTime
	err = tx.QueryRowContext(ctx, s.rebind(`SELECT state, bind_token_used, bind_token_expires_at FROM wechat_qr_sessions WHERE bind_token=?`), strings.TrimSpace(bindToken)).
		Scan(&state, &bindUsed, &bindExp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌无效", nil)
	}
	if err != nil {
		return nil, nil, err
	}
	if bindUsed {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "微信绑定令牌已被消费，请重新扫码", nil)
	}
	if bindExp.Valid && !now.Before(bindExp.Time) {
		return nil, nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenExpired, "微信绑定令牌已过期，请重新扫码", nil)
	}

	// 2. Check cross-user / cross-wechat hijacking constraints inside transaction
	provider := binding.Provider
	if provider == "" {
		provider = OAuthProviderWeChatOpen
	}
	var otherUserID string
	if err := tx.QueryRowContext(ctx, s.rebind(`SELECT user_id FROM user_oauth_bindings WHERE provider=? AND open_id=?`), provider, strings.TrimSpace(binding.OpenID)).Scan(&otherUserID); err == nil && otherUserID != user.ID {
		return nil, nil, newPortalError(http.StatusConflict, ErrCodeWeChatAlreadyBound, "该微信号已绑定其他手机号账号", nil)
	}
	if strings.TrimSpace(binding.UnionID) != "" {
		var otherUnionUserID string
		if err := tx.QueryRowContext(ctx, s.rebind(`SELECT user_id FROM user_oauth_bindings WHERE provider=? AND union_id=?`), provider, strings.TrimSpace(binding.UnionID)).Scan(&otherUnionUserID); err == nil && otherUnionUserID != user.ID {
			return nil, nil, newPortalError(http.StatusConflict, ErrCodeWeChatAlreadyBound, "该微信 UnionID 已绑定其他手机号账号", nil)
		}
	}

	if createNewUser {
		qUser := s.rebind(`INSERT INTO users (id, username, display_name, phone, phone_verified, avatar_url, password_hash, password_salt, password_iterations, role, status, registered_via, wechat_bound, wechat_nickname, last_machine_id, last_login_ip, last_login_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if _, err := tx.ExecContext(ctx, qUser,
			user.ID, strings.ToLower(strings.TrimSpace(user.Username)), user.DisplayName, nullIfEmpty(user.Phone),
			true, user.AvatarURL, user.PasswordHash, user.PasswordSalt, user.PasswordIterations,
			user.Role, user.Status, user.RegisteredVia, true, binding.Nickname,
			user.LastMachineID, user.LastLoginIP, &now, user.CreatedAt, now,
		); err != nil {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "phone") && (strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")) {
				return nil, nil, newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已注册", nil)
			}
			if strings.Contains(msg, "username") && (strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")) {
				return nil, nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
			}
			return nil, nil, err
		}
	} else {
		// Merge branch: reject hijacking if this user already bound a DIFFERENT WeChat
		var existingOpenID string
		var existingUnionID sql.NullString
		err = tx.QueryRowContext(ctx, s.rebind(`SELECT open_id, union_id FROM user_oauth_bindings WHERE provider=? AND user_id=?`), provider, user.ID).
			Scan(&existingOpenID, &existingUnionID)
		if err == nil {
			sameOpen := existingOpenID == strings.TrimSpace(binding.OpenID)
			sameUnion := existingUnionID.Valid && existingUnionID.String != "" && binding.UnionID != "" && existingUnionID.String == strings.TrimSpace(binding.UnionID)
			if !sameOpen && !sameUnion {
				return nil, nil, newPortalError(http.StatusConflict, ErrCodePhoneAlreadyBoundWeChat, "该手机号已绑定其他微信号，为保障账号安全拒绝盗绑", nil)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}

		// Sync wechat_bound / wechat_nickname & login metadata on merged user inside the same transaction
		if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE users SET phone_verified=?, wechat_bound=?, wechat_nickname=?, last_machine_id=CASE WHEN ?<>'' THEN ? ELSE last_machine_id END, last_login_at=?, updated_at=? WHERE id=?`),
			true, true, binding.Nickname, user.LastMachineID, user.LastMachineID, now, now, user.ID); err != nil {
			return nil, nil, err
		}
	}

	// 3. Upsert user_oauth_bindings inside transaction
	var existingBindID string
	err = tx.QueryRowContext(ctx, s.rebind(`SELECT id FROM user_oauth_bindings WHERE provider=? AND user_id=?`), provider, user.ID).Scan(&existingBindID)
	if errors.Is(err, sql.ErrNoRows) {
		if binding.ID == "" {
			binding.ID = "oab_" + randHex(8)
		}
		if _, err := tx.ExecContext(ctx, s.rebind(`INSERT INTO user_oauth_bindings (id, user_id, provider, open_id, union_id, nickname, avatar_url, bound_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			binding.ID, user.ID, provider, strings.TrimSpace(binding.OpenID), nullIfEmpty(binding.UnionID),
			binding.Nickname, binding.AvatarURL, binding.BoundAt, now); err != nil {
			return nil, nil, err
		}
	} else if err == nil {
		if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE user_oauth_bindings SET nickname=?, avatar_url=?, union_id=COALESCE(NULLIF(?, ''), union_id), updated_at=? WHERE id=?`),
			binding.Nickname, binding.AvatarURL, strings.TrimSpace(binding.UnionID), now, existingBindID); err != nil {
			return nil, nil, err
		}
	} else {
		return nil, nil, err
	}

	// 4. Burn bind_token and mark WeChat QR session authenticated
	if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE wechat_qr_sessions SET bind_token_used=?, status=?, user_id=?, access_token=?, updated_at=? WHERE state=?`),
		true, WeChatStatusAuthenticated, user.ID, accessToken, now, state); err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	savedUser := clonePortalUser(user)
	savedUser.PhoneVerified = true
	savedUser.WeChatBound = true
	savedUser.WeChatNickname = binding.Nickname
	savedUser.LastLoginAt = &now
	savedUser.UpdatedAt = now
	return savedUser, binding, nil
}

func (s *SQLStoreAdapter) SaveOrderMeta(ctx context.Context, m *PortalOrderMeta) error {
	q := s.rebind(`INSERT INTO payment_orders (id, merchant_order_no, user_id, product_id, product_name, provider, checkout_mode, client_channel, machine_id, amount_fen, status, pay_url, qr_code_url, provider_trade_no, last_error, expires_at, credited_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	_, err := s.db.ExecContext(ctx, q,
		m.OrderID, m.MerchantOrderNo, m.UserID, m.ProductID, m.ProductName, m.Provider, m.CheckoutMode, m.ClientChannel, m.MachineID,
		m.AmountCents, m.Status, m.PayURL, m.QRCodeURL, m.ProviderTradeNo, "", m.ExpiresAt, m.CreditedAt, m.CreatedAt, m.UpdatedAt)
	return err
}

func (s *SQLStoreAdapter) GetOrderMetaByOrderNo(ctx context.Context, orderNo string) (*PortalOrderMeta, bool, error) {
	var m PortalOrderMeta
	var exp, cred sql.NullTime
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT id, merchant_order_no, user_id, product_id, product_name, provider, checkout_mode, client_channel, machine_id, amount_fen, status, pay_url, qr_code_url, provider_trade_no, expires_at, credited_at, created_at, updated_at FROM payment_orders WHERE merchant_order_no=?`), orderNo).
		Scan(&m.OrderID, &m.MerchantOrderNo, &m.UserID, &m.ProductID, &m.ProductName, &m.Provider, &m.CheckoutMode, &m.ClientChannel, &m.MachineID,
			&m.AmountCents, &m.Status, &m.PayURL, &m.QRCodeURL, &m.ProviderTradeNo, &exp, &cred, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if exp.Valid {
		t := exp.Time
		m.ExpiresAt = &t
	}
	if cred.Valid {
		t := cred.Time
		m.CreditedAt = &t
	}
	return &m, true, nil
}

func (s *SQLStoreAdapter) ListOrderMetasByUser(ctx context.Context, userID string, clientChannel string, offset, limit int) ([]*PortalOrderMeta, int, error) {
	var total int
	if clientChannel != "" {
		_ = s.db.QueryRowContext(ctx, s.rebind(`SELECT COUNT(*) FROM payment_orders WHERE user_id=? AND client_channel=?`), userID, clientChannel).Scan(&total)
	} else {
		_ = s.db.QueryRowContext(ctx, s.rebind(`SELECT COUNT(*) FROM payment_orders WHERE user_id=?`), userID).Scan(&total)
	}
	if limit <= 0 {
		limit = 20
	}
	var rows *sql.Rows
	var err error
	if clientChannel != "" {
		rows, err = s.db.QueryContext(ctx, s.rebind(`SELECT id, merchant_order_no, user_id, product_id, product_name, provider, checkout_mode, client_channel, machine_id, amount_fen, status, pay_url, qr_code_url, provider_trade_no, expires_at, credited_at, created_at, updated_at FROM payment_orders WHERE user_id=? AND client_channel=? ORDER BY created_at DESC LIMIT ? OFFSET ?`), userID, clientChannel, limit, offset)
	} else {
		rows, err = s.db.QueryContext(ctx, s.rebind(`SELECT id, merchant_order_no, user_id, product_id, product_name, provider, checkout_mode, client_channel, machine_id, amount_fen, status, pay_url, qr_code_url, provider_trade_no, expires_at, credited_at, created_at, updated_at FROM payment_orders WHERE user_id=? ORDER BY created_at DESC LIMIT ? OFFSET ?`), userID, limit, offset)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]*PortalOrderMeta, 0)
	for rows.Next() {
		var m PortalOrderMeta
		var exp, cred sql.NullTime
		if err := rows.Scan(&m.OrderID, &m.MerchantOrderNo, &m.UserID, &m.ProductID, &m.ProductName, &m.Provider, &m.CheckoutMode, &m.ClientChannel, &m.MachineID,
			&m.AmountCents, &m.Status, &m.PayURL, &m.QRCodeURL, &m.ProviderTradeNo, &exp, &cred, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if exp.Valid {
			t := exp.Time
			m.ExpiresAt = &t
		}
		if cred.Valid {
			t := cred.Time
			m.CreditedAt = &t
		}
		out = append(out, &m)
	}
	return out, total, rows.Err()
}

func (s *SQLStoreAdapter) GetSiteConfig(ctx context.Context) (*SiteConfig, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, s.rebind(`SELECT config_json FROM site_config WHERE config_key=?`), "portal_default").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSiteConfig(s.now()), nil
	}
	if err != nil {
		return nil, err
	}
	var cfg SiteConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return DefaultSiteConfig(s.now()), nil
	}
	return &cfg, nil
}

func (s *SQLStoreAdapter) SaveSiteConfig(ctx context.Context, cfg *SiteConfig) error {
	cfg.UpdatedAt = s.now()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.ExecContext(ctx, s.rebind(`DELETE FROM site_config WHERE config_key=?`), "portal_default")
	_, err = tx.ExecContext(ctx, s.rebind(`INSERT INTO site_config (config_key, config_json, updated_at) VALUES (?, ?, ?)`), "portal_default", string(raw), cfg.UpdatedAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func nullIfEmpty(v string) sql.NullString {
	v = strings.TrimSpace(v)
	if v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: v, Valid: true}
}
