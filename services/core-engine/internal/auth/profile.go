package auth

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	MaxAvatarBytes = 2 << 20 // 2 MB
)

var (
	ErrAvatarInvalid    = errors.New("不支持或存在安全风险的头像文件（仅允许 png/jpg/jpeg/webp/gif 且需通过文件头校验）")
	ErrAvatarTooLarge   = errors.New("头像文件不能超过 2MB")
	ErrAvatarNotFound   = errors.New("头像文件不存在")
	ErrPhoneInvalid     = errors.New("手机号格式无效")
	ErrPhoneAlreadyUsed = errors.New("该手机号已绑定其他账号")
)

var (
	reCNMobile        = regexp.MustCompile(`^1[3-9]\d{9}$`)
	reE164Mobile      = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)
	reSafeAvatarName  = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.(png|jpg|jpeg|webp|gif)$`)
	reValidUsername   = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,48}$`)
	friendCodeCharset = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// PublicUserCard exposes safe personal identity metadata for friend discovery and chat search.
// Raw phone numbers and password credentials are NEVER included.
type PublicUserCard struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	Signature   string `json:"signature,omitempty"`
	PhoneMasked string `json:"phoneMasked,omitempty"`
	FriendCode  string `json:"friendCode"`
	Role        Role   `json:"role"`
}

func (u UserAccount) PublicCard() PublicUserCard {
	return PublicUserCard{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		AvatarURL:   u.AvatarURL,
		Signature:   u.Signature,
		PhoneMasked: MaskPhone(u.Phone),
		FriendCode:  u.FriendCode,
		Role:        u.Role,
	}
}

// MaskPhone masks middle digits of a phone number (e.g. 13800138888 -> 138****8888).
func MaskPhone(phone string) string {
	p := strings.TrimSpace(phone)
	if p == "" {
		return ""
	}
	if len(p) == 11 && reCNMobile.MatchString(p) {
		return p[:3] + "****" + p[7:]
	}
	if len(p) >= 8 {
		return p[:3] + "****" + p[len(p)-4:]
	}
	if len(p) >= 5 {
		return p[:2] + "****" + p[len(p)-2:]
	}
	return "****"
}

// NormalizePhone validates and canonicalizes Chinese mainland or E.164 international phone numbers.
func NormalizePhone(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	if clean == "" {
		return "", ErrPhoneInvalid
	}
	if strings.HasPrefix(clean, "+86") {
		cn := strings.TrimPrefix(clean, "+86")
		if reCNMobile.MatchString(cn) {
			return cn, nil
		}
		return "", ErrPhoneInvalid
	}
	if strings.HasPrefix(clean, "86") && len(clean) == 13 && reCNMobile.MatchString(clean[2:]) {
		return clean[2:], nil
	}
	if reCNMobile.MatchString(clean) || reE164Mobile.MatchString(clean) {
		return clean, nil
	}
	return "", ErrPhoneInvalid
}

func (s *Service) backfillFriendCodes() {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirty := false
	for _, u := range s.users {
		if u == nil {
			continue
		}
		if strings.TrimSpace(u.FriendCode) == "" {
			u.FriendCode = s.generateFriendCodeLocked()
			dirty = true
		}
	}
	if dirty {
		_ = s.saveLocked()
	}
}

func (s *Service) generateFriendCodeLocked() string {
	existing := make(map[string]struct{}, len(s.users))
	for _, u := range s.users {
		if u != nil && u.FriendCode != "" {
			existing[strings.ToUpper(u.FriendCode)] = struct{}{}
		}
	}
	charsetLen := big.NewInt(int64(len(friendCodeCharset)))
	for attempt := 0; attempt < 64; attempt++ {
		var b strings.Builder
		b.Grow(9)
		b.WriteString("HH-")
		for i := 0; i < 6; i++ {
			n, err := rand.Int(rand.Reader, charsetLen)
			if err != nil {
				b.WriteByte(friendCodeCharset[(attempt+i)%len(friendCodeCharset)])
			} else {
				b.WriteByte(friendCodeCharset[n.Int64()])
			}
		}
		code := b.String()
		if _, dup := existing[code]; !dup {
			return code
		}
	}
	return "HH-" + strings.ToUpper(randHex(3))
}

func (s *Service) findByPhoneLocked(normPhone string) *UserAccount {
	if normPhone == "" {
		return nil
	}
	for _, u := range s.users {
		if u != nil && u.Phone != "" && u.Phone == normPhone {
			return u
		}
	}
	return nil
}

func (s *Service) findByIDOrUsernameLocked(idOrUsername string) *UserAccount {
	target := strings.TrimSpace(idOrUsername)
	if target == "" {
		return nil
	}
	if u := s.users[target]; u != nil {
		return u
	}
	return s.findByUsernameLocked(normalizeUsername(target))
}

func validateSafeAvatarURL(raw string) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil
	}
	if strings.Contains(v, "..") || strings.ContainsAny(v, "\x00\r\n\\") {
		return ErrAvatarInvalid
	}
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "/api/v1/auth/avatar/") {
		fname := strings.TrimPrefix(v, "/api/v1/auth/avatar/")
		if !reSafeAvatarName.MatchString(fname) {
			return ErrAvatarInvalid
		}
		return nil
	}
	if strings.HasPrefix(lower, "/api/v1/chat/media/") || strings.HasPrefix(lower, "preset:") {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil {
		return ErrAvatarInvalid
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme == "https" || scheme == "http") && strings.TrimSpace(u.Host) != "" {
		return nil
	}
	return ErrAvatarInvalid
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max])
}

// UpdateProfile updates personal account profile fields (displayName, avatarURL, signature, phone)
// in a thread-safe manner and persists the change atomically.
func (s *Service) UpdateProfile(userID, displayName, avatarURL, signature, phone string) (*UserAccount, error) {
	target := strings.TrimSpace(userID)
	if target == "" {
		return nil, ErrUnauthorized
	}

	cleanAvatar := strings.TrimSpace(avatarURL)
	if cleanAvatar != "" {
		if err := validateSafeAvatarURL(cleanAvatar); err != nil {
			return nil, err
		}
	}

	cleanPhone := strings.TrimSpace(phone)
	var normPhone string
	if cleanPhone != "" {
		var err error
		normPhone, err = NormalizePhone(cleanPhone)
		if err != nil {
			return nil, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	u := s.findByIDOrUsernameLocked(target)
	if u == nil {
		return nil, ErrUnauthorized
	}
	if u.Status != StatusActive {
		return nil, ErrAccountRevoked
	}

	if normPhone != "" {
		if other := s.findByPhoneLocked(normPhone); other != nil && other.ID != u.ID {
			return nil, ErrPhoneAlreadyUsed
		}
		u.Phone = normPhone
	}
	if disp := truncateRunes(displayName, 32); disp != "" {
		u.DisplayName = disp
	}
	if cleanAvatar != "" {
		u.AvatarURL = cleanAvatar
	}
	u.Signature = truncateRunes(signature, 120)
	if u.FriendCode == "" {
		u.FriendCode = s.generateFriendCodeLocked()
	}
	u.UpdatedAt = s.now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	pub := u.PublicView()
	return &pub, nil
}

// SaveAvatar validates extension, magic bytes, <=2MB size, and path safety, writes the avatar file
// under <dataDir>/avatars/ outside s.mu, and atomically updates the user's AvatarURL.
func (s *Service) SaveAvatar(userID, filename string, data []byte) (string, error) {
	target := strings.TrimSpace(userID)
	if target == "" {
		return "", ErrUnauthorized
	}
	if len(data) == 0 {
		return "", ErrAvatarInvalid
	}
	if len(data) > MaxAvatarBytes {
		return "", ErrAvatarTooLarge
	}

	// Strict path traversal & extension whitelist check on raw filename BEFORE touching disk.
	rawName := strings.TrimSpace(filename)
	if rawName == "" ||
		strings.Contains(rawName, "..") ||
		strings.ContainsAny(rawName, "/\\\x00") {
		return "", ErrAvatarInvalid
	}
	ext := strings.ToLower(filepath.Ext(rawName))
	if !isAllowedAvatarExt(ext) || !verifyAvatarMagic(ext, data) {
		return "", ErrAvatarInvalid
	}

	// Brief read-lock check that user exists and is active before writing to disk.
	s.mu.RLock()
	u := s.findByIDOrUsernameLocked(target)
	if u == nil {
		s.mu.RUnlock()
		return "", ErrUnauthorized
	}
	if u.Status != StatusActive {
		s.mu.RUnlock()
		return "", ErrAccountRevoked
	}
	resolvedID := u.ID
	s.mu.RUnlock()

	avatarDir := filepath.Join(s.dataDir, "avatars")
	if err := os.MkdirAll(avatarDir, 0o755); err != nil {
		return "", err
	}

	storedName := fmt.Sprintf("avt_%s%s", randHex(10), ext)
	dstPath := filepath.Join(avatarDir, storedName)
	tmpPath := dstPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	avatarURL := "/api/v1/auth/avatar/" + storedName

	s.mu.Lock()
	live := s.users[resolvedID]
	if live == nil {
		s.mu.Unlock()
		_ = os.Remove(dstPath)
		return "", ErrUnauthorized
	}
	if live.Status != StatusActive {
		s.mu.Unlock()
		_ = os.Remove(dstPath)
		return "", ErrAccountRevoked
	}
	live.AvatarURL = avatarURL
	if live.FriendCode == "" {
		live.FriendCode = s.generateFriendCodeLocked()
	}
	live.UpdatedAt = s.now()
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return "", err
	}
	s.mu.Unlock()
	return avatarURL, nil
}

// ResolveAvatarPath safely resolves an avatar filename inside <dataDir>/avatars/,
// strictly blocking path traversal, unsupported extensions, and symlinks/escapes.
func (s *Service) ResolveAvatarPath(filename string) (string, error) {
	clean := strings.TrimSpace(filename)
	if clean == "" ||
		strings.Contains(clean, "..") ||
		strings.ContainsAny(clean, "/\\\x00") ||
		!reSafeAvatarName.MatchString(clean) {
		return "", ErrAvatarInvalid
	}

	avatarDir := filepath.Join(s.dataDir, "avatars")
	absDir, err := filepath.Abs(avatarDir)
	if err != nil {
		return "", ErrAvatarInvalid
	}
	absTarget, err := filepath.Abs(filepath.Join(absDir, clean))
	if err != nil {
		return "", ErrAvatarInvalid
	}
	prefix := absDir + string(os.PathSeparator)
	if !strings.HasPrefix(absTarget, prefix) {
		return "", ErrAvatarInvalid
	}
	info, err := os.Stat(absTarget)
	if err != nil || info.IsDir() {
		return "", ErrAvatarNotFound
	}
	return absTarget, nil
}

func isAllowedAvatarExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

func verifyAvatarMagic(ext string, data []byte) bool {
	switch ext {
	case ".png":
		return len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".jpg", ".jpeg":
		return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case ".gif":
		return len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")))
	case ".webp":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	default:
		return false
	}
}

// EnsurePersonalUserByPhone finds or creates a personal auth.UserAccount bound to the verified phone
// and immediately issues a standard HS256 core session JWT usable across all client modules.
func (s *Service) EnsurePersonalUserByPhone(phone, displayName, usernameHint string) (*UserAccount, string, error) {
	normPhone, err := NormalizePhone(phone)
	if err != nil {
		return nil, "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	u := s.findByPhoneLocked(normPhone)
	if u != nil {
		if u.Status != StatusActive {
			return nil, "", ErrAccountRevoked
		}
		if u.FriendCode == "" {
			u.FriendCode = s.generateFriendCodeLocked()
		}
		if disp := truncateRunes(displayName, 32); disp != "" && (u.DisplayName == "" || u.DisplayName == u.Username) {
			u.DisplayName = disp
		}
		u.LastLoginAt = &now
		u.UpdatedAt = now
		_ = s.saveLocked()
		token, tokErr := s.issueTokenLocked(u, now)
		if tokErr != nil {
			return nil, "", tokErr
		}
		pub := u.PublicView()
		return &pub, token, nil
	}

	// Create a new personal member account with a unique username & HH-XXXXXX friend code.
	cleanHint := normalizeUsername(usernameHint)
	username := ""
	if cleanHint != "" && cleanHint != "local-admin" && reValidUsername.MatchString(cleanHint) && s.findByUsernameLocked(cleanHint) == nil {
		username = cleanHint
	} else {
		tail := normPhone
		if len(tail) > 4 {
			tail = tail[len(tail)-4:]
		}
		for attempt := 0; attempt < 16; attempt++ {
			cand := fmt.Sprintf("u_%s_%s", tail, randHex(3))
			if s.findByUsernameLocked(cand) == nil {
				username = cand
				break
			}
		}
		if username == "" {
			username = "u_" + randHex(6)
		}
	}

	disp := truncateRunes(displayName, 32)
	if disp == "" {
		tail := normPhone
		if len(tail) > 4 {
			tail = tail[len(tail)-4:]
		}
		disp = "用户" + tail
	}

	u = &UserAccount{
		ID:           "usr_" + randHex(8),
		Username:     username,
		DisplayName:  disp,
		Phone:        normPhone,
		FriendCode:   s.generateFriendCodeLocked(),
		Role:         RoleMember,
		Status:       StatusActive,
		TokenVersion: 1,
		LastLoginAt:  &now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.users[u.ID] = u
	if err := s.saveLocked(); err != nil {
		return nil, "", err
	}
	token, tokErr := s.issueTokenLocked(u, now)
	if tokErr != nil {
		return nil, "", tokErr
	}
	pub := u.PublicView()
	return &pub, token, nil
}

// SearchPublicUsers searches active personal accounts by username, displayName, friendCode (HH-XXXXXX),
// or exact normalized phone number. Returned cards always mask phone numbers (e.g. 138****8888).
func (s *Service) SearchPublicUsers(query string, excludeUserID string, limit int) []PublicUserCard {
	q := strings.TrimSpace(query)
	if q == "" {
		return []PublicUserCard{}
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	qLower := strings.ToLower(q)
	qUpper := strings.ToUpper(q)
	qCompactCode := strings.ReplaceAll(qUpper, "-", "")
	qPhone, phoneErr := NormalizePhone(q)
	phoneOK := phoneErr == nil

	type scoredCard struct {
		card  PublicUserCard
		score int
	}

	s.mu.RLock()
	var matches []scoredCard
	for _, u := range s.users {
		if u == nil || u.Status != StatusActive {
			continue
		}
		if excludeUserID != "" && u.ID == excludeUserID {
			continue
		}
		if s.mode == "server" && u.ID == "local-admin" {
			continue
		}

		score := 0
		fcUpper := strings.ToUpper(u.FriendCode)
		fcCompact := strings.ReplaceAll(fcUpper, "-", "")
		unameLower := strings.ToLower(u.Username)
		dispLower := strings.ToLower(u.DisplayName)

		switch {
		case fcUpper != "" && (fcUpper == qUpper || fcCompact == qCompactCode):
			score = 100
		case phoneOK && u.Phone != "" && u.Phone == qPhone:
			score = 95
		case unameLower == qLower:
			score = 90
		case dispLower == qLower:
			score = 85
		case strings.Contains(unameLower, qLower) || strings.Contains(dispLower, qLower):
			score = 60
		case len(qCompactCode) >= 4 && fcCompact != "" && strings.Contains(fcCompact, qCompactCode):
			score = 50
		}

		if score > 0 {
			matches = append(matches, scoredCard{
				card:  u.PublicCard(),
				score: score,
			})
		}
	}
	s.mu.RUnlock()

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].card.Username < matches[j].card.Username
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]PublicUserCard, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.card)
	}
	return out
}

// GetPublicUser returns a safe public user card (with masked phone) by userID.
func (s *Service) GetPublicUser(userID string) (*PublicUserCard, bool) {
	target := strings.TrimSpace(userID)
	if target == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.users[target]
	if u == nil || u.Status != StatusActive {
		return nil, false
	}
	card := u.PublicCard()
	return &card, true
}

// ListPublicUsers returns safe public user cards for all active accounts.
func (s *Service) ListPublicUsers() []PublicUserCard {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*UserAccount, 0, len(s.users))
	for _, u := range s.users {
		if u == nil || u.Status != StatusActive {
			continue
		}
		if s.mode == "server" && u.ID == "local-admin" {
			continue
		}
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
	out := make([]PublicUserCard, 0, len(list))
	for _, u := range list {
		out = append(out, u.PublicCard())
	}
	return out
}
