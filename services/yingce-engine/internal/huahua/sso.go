package huahua

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// Identity 是 core-engine 注入的花花账号信息。
type Identity struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	Admin       bool   `json:"admin"`
}

// ParseIdentity 读取 X-Huahua-* 头。Username / Display-Name / Role 是 URL 编码的。
func ParseIdentity(h http.Header) (Identity, error) {
	uid := strings.TrimSpace(h.Get(HeaderUserID))
	if uid == "" {
		return Identity{}, errors.New("缺少花花账号信息，请从花花工具箱重新打开画布")
	}
	if len(uid) > 160 {
		return Identity{}, errors.New("花花账号 ID 过长")
	}
	ident := Identity{
		UserID:      uid,
		Username:    decodeHeader(h.Get(HeaderUsername)),
		DisplayName: decodeHeader(h.Get(HeaderDisplayName)),
		Role:        strings.ToLower(decodeHeader(h.Get(HeaderRole))),
	}
	if ident.Username == "" {
		ident.Username = uid
	}
	if ident.DisplayName == "" {
		ident.DisplayName = ident.Username
	}
	ident.Admin = IsAdminRole(ident.Role)
	return ident, nil
}

func decodeHeader(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if decoded, err := url.QueryUnescape(value); err == nil {
		return strings.TrimSpace(decoded)
	}
	if decoded, err := url.PathUnescape(value); err == nil {
		return strings.TrimSpace(decoded)
	}
	return value
}

// ssoEntry 缓存一个花花账号对应的本地用户与会话，减少每个请求的写库。
type ssoEntry struct {
	userID     string
	profileKey string
	sessionID  string
	cookie     string
	expiresAt  time.Time
}

const (
	ssoSessionMaxAge = 30 * 24 * time.Hour
	// 会话剩余不到这个时间就换新，避免长时间打开的画布在请求中途过期。
	ssoSessionRenewBefore = 24 * time.Hour
)

func (i Identity) profileKey() string {
	return i.Username + "\x00" + i.DisplayName + "\x00" + string(i.engineRole())
}

func (i Identity) engineRole() model.UserRole {
	if i.Admin {
		return model.UserRoleAdmin
	}
	return model.UserRoleUser
}

// Resolve 返回花花账号对应的本地用户和上游会话 Cookie 值，必要时建号、同步资料、建会话。
func (b *Bridge) Resolve(ident Identity) (*model.User, string, error) {
	now := b.now()
	b.cacheMu.Lock()
	entry := b.cache[ident.UserID]
	b.cacheMu.Unlock()
	if entry != nil && entry.profileKey == ident.profileKey() && now.Add(ssoSessionRenewBefore).Before(entry.expiresAt) {
		user, err := b.liveSessionUser(entry, now)
		// 本地角色被改动（例如直接改库）时以花花角色为准，走慢路径重新同步。
		if err == nil && user != nil && user.Role == ident.engineRole() {
			return user, entry.cookie, nil
		}
		if err != nil {
			return nil, "", err
		}
	}

	b.userMu.Lock()
	defer b.userMu.Unlock()
	user, err := b.ensureUser(ident)
	if err != nil {
		return nil, "", err
	}
	if user.Status != model.UserStatusActive {
		// 站长在画布后台禁用了该账号：保留禁用状态，由上游返回“该账号已被禁用”。
		return user, b.disabledCookie(entry), nil
	}
	next := &ssoEntry{userID: user.ID, profileKey: ident.profileKey()}
	if entry != nil && entry.userID == user.ID && now.Add(ssoSessionRenewBefore).Before(entry.expiresAt) {
		if live, liveErr := b.liveSessionUser(entry, now); liveErr == nil && live != nil {
			next.sessionID, next.cookie, next.expiresAt = entry.sessionID, entry.cookie, entry.expiresAt
		}
	}
	if next.cookie == "" {
		if err := b.createSession(user.ID, next, now); err != nil {
			return nil, "", err
		}
	}
	b.cacheMu.Lock()
	b.cache[ident.UserID] = next
	b.cacheMu.Unlock()
	return user, next.cookie, nil
}

// disabledCookie 对禁用账号仍给出一个格式正确的会话值，让上游走自己的“账号已禁用”分支。
func (b *Bridge) disabledCookie(entry *ssoEntry) string {
	if entry != nil && entry.cookie != "" {
		return entry.cookie
	}
	return "huahua-disabled.invalid"
}

// liveSessionUser 确认缓存的会话仍然有效（未被退出、未被管理员踢下线、未过期），并读取最新用户。
// 会话已失效时返回 (nil, nil)。
func (b *Bridge) liveSessionUser(entry *ssoEntry, now time.Time) (*model.User, error) {
	var session model.AuthSession
	err := b.db.Where("id = ? AND user_id = ?", entry.sessionID, entry.userID).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !now.Before(session.ExpiresAt) {
		return nil, nil
	}
	var user model.User
	if err := b.db.Where("id = ?", entry.userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if user.Status != model.UserStatusActive {
		return nil, nil
	}
	return &user, nil
}

func (b *Bridge) createSession(userID string, entry *ssoEntry, now time.Time) error {
	token := auth.RandomToken()
	session := model.AuthSession{
		ID:        kernel.NewID(),
		UserID:    userID,
		TokenHash: auth.HashToken(token),
		ExpiresAt: now.Add(ssoSessionMaxAge),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := b.db.Create(&session).Error; err != nil {
		return err
	}
	entry.sessionID = session.ID
	entry.cookie = session.ID + "." + token
	entry.expiresAt = session.ExpiresAt
	return nil
}

var localUserIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,35}$`)

// ensureUser 按 user_identities(provider=huahua, subject=花花用户ID) 找到或建立本地用户，并同步资料与角色。
func (b *Bridge) ensureUser(ident Identity) (*model.User, error) {
	var link model.UserIdentity
	err := b.db.Where("provider = ? AND subject = ?", IdentityProvider, ident.UserID).First(&link).Error
	switch {
	case err == nil:
		var user model.User
		userErr := b.db.Where("id = ?", link.UserID).First(&user).Error
		if userErr == nil {
			return b.syncUserProfile(&user, ident, &link)
		}
		if !errors.Is(userErr, gorm.ErrRecordNotFound) {
			return nil, userErr
		}
		// 本地用户被删除过：清掉孤立的身份记录后重建。
		if err := b.db.Delete(&link).Error; err != nil {
			return nil, err
		}
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, err
	}
	if adopted, err := b.adoptLegacyUser(ident); err != nil || adopted != nil {
		return adopted, err
	}
	return b.createUser(ident)
}

// LegacyAdminUsername 是旧版 yingce-engine 给站长用的本地账号用户名（见 HC-02-旧引擎接口.md 第 4 节）。
const LegacyAdminUsername = "huahua-admin"

// adoptLegacyUser 兼容旧版引擎留下的数据目录：旧引擎没有 user_identities 记录，
// 本地用户 ID 就是花花用户 ID（站长则是用户名 huahua-admin）。找到尚未被其他花花账号认领的这类用户时，
// 直接认领，老用户升级后能看到自己原来的画布。没有时返回 (nil, nil)。
func (b *Bridge) adoptLegacyUser(ident Identity) (*model.User, error) {
	candidates := []func(*gorm.DB) *gorm.DB{}
	if ident.UserID != SystemActorID {
		candidates = append(candidates, func(q *gorm.DB) *gorm.DB { return q.Where("id = ?", ident.UserID) })
	}
	if ident.Admin {
		candidates = append(candidates, func(q *gorm.DB) *gorm.DB { return q.Where("username = ?", LegacyAdminUsername) })
	}
	for _, scope := range candidates {
		var user model.User
		err := scope(b.db).First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var claimed int64
		if err := b.db.Model(&model.UserIdentity{}).Where("provider = ? AND user_id = ?", IdentityProvider, user.ID).Count(&claimed).Error; err != nil {
			return nil, err
		}
		if claimed > 0 {
			continue
		}
		now := b.now()
		link := model.UserIdentity{
			ID: kernel.NewID(), UserID: user.ID, Provider: IdentityProvider, Subject: ident.UserID,
			ProviderUsername: clampRunes(ident.Username, 160), CreatedAt: now, UpdatedAt: now,
		}
		if err := b.db.Create(&link).Error; err != nil {
			return nil, err
		}
		return b.syncUserProfile(&user, ident, &link)
	}
	return nil, nil
}

func (b *Bridge) syncUserProfile(user *model.User, ident Identity, link *model.UserIdentity) (*model.User, error) {
	updates := map[string]any{}
	if display := clampRunes(ident.DisplayName, 40); display != "" && user.DisplayName != display {
		updates["display_name"] = display
		user.DisplayName = display
	}
	if role := ident.engineRole(); user.Role != role {
		updates["role"] = role
		user.Role = role
	}
	if user.UserGroup != UserGroupCode && user.MembershipUntil == nil {
		updates["user_group"] = UserGroupCode
		user.UserGroup = UserGroupCode
	}
	if len(updates) > 0 {
		updates["updated_at"] = b.now()
		if err := b.db.Model(&model.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
			return nil, err
		}
	}
	if link.ProviderUsername != ident.Username {
		if err := b.db.Model(&model.UserIdentity{}).Where("id = ?", link.ID).Updates(map[string]any{"provider_username": clampRunes(ident.Username, 160), "updated_at": b.now()}).Error; err != nil {
			return nil, err
		}
	}
	return user, nil
}

func (b *Bridge) createUser(ident Identity) (*model.User, error) {
	now := b.now()
	user := model.User{
		ID:          b.pickUserID(ident.UserID),
		Username:    b.pickUsername(ident),
		DisplayName: clampRunes(ident.DisplayName, 40),
		Role:        ident.engineRole(),
		Status:      model.UserStatusActive,
		UserGroup:   UserGroupCode,
		LastLoginAt: &now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	link := model.UserIdentity{
		ID: kernel.NewID(), UserID: user.ID, Provider: IdentityProvider, Subject: ident.UserID,
		ProviderUsername: clampRunes(ident.Username, 160), CreatedAt: now, UpdatedAt: now,
	}
	err := b.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		return tx.Create(&link).Error
	})
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// pickUserID 尽量让本地用户 ID 等于花花用户 ID：上游前端用本地 ID 发 X-Canvas-Expected-User，
// core-engine 只放行等于花花用户 ID 的值，两者一致时账号切换检测可以原样工作。
func (b *Bridge) pickUserID(uid string) string {
	if localUserIDPattern.MatchString(uid) && uid != SystemActorID {
		var count int64
		if err := b.db.Model(&model.User{}).Where("id = ?", uid).Count(&count).Error; err == nil && count == 0 {
			return uid
		}
	}
	return kernel.NewID()
}

func (b *Bridge) pickUsername(ident Identity) string {
	base := clampRunes(strings.TrimSpace(ident.Username), 60)
	if base == "" || base == SystemActorID {
		base = "hh_" + shortHash(ident.UserID)
	}
	candidates := []string{base, base + "-hh" + shortHash(ident.UserID)}
	for _, candidate := range candidates {
		var count int64
		if err := b.db.Model(&model.User{}).Where("username = ?", candidate).Count(&count).Error; err == nil && count == 0 {
			return candidate
		}
	}
	return "hh_" + kernel.NewID()[:12]
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:4])
}

func clampRunes(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > max {
		runes = runes[:max]
	}
	return string(runes)
}
