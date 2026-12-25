package usportal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/auth"
)

const (
	passwordMinLen = 6
	passwordMaxLen = 128

	resetCodeError = "验证码错误或已过期，请重新获取"
)

// errResetUnavailable：账号不存在、停用、是管理员或两边记录对不上。对外一律按验证码错误处理。
var errResetUnavailable = errors.New("account cannot be reset by email")

// ValidateNewPassword 返回给用户看的提示；空字符串表示可用。
func ValidateNewPassword(password string) string {
	if n := utf8.RuneCountInString(password); !utf8.ValidString(password) || n < passwordMinLen || n > passwordMaxLen {
		return "密码长度需为 6–128 位"
	}
	return ""
}

// setPassword 是官网和核心两份密码唯一的共同写入入口。
//
// 核心账号（auth）有密码时登录只认它，所以最后写它：前面失败什么都没变，
// 它失败就把官网那份改回去。allow 在持锁后检查，避免检查完账号又被停用或改绑。
func (s *Service) setPassword(ctx context.Context, id, password string, allow func(core *auth.UserAccount, portal *PortalUser) error) (*auth.UserAccount, error) {
	if msg := ValidateNewPassword(password); msg != "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, msg, nil)
	}
	salt, hash, err := hashPasswordPBKDF2(password, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}
	s.mail.accounts.Lock()
	defer s.mail.accounts.Unlock()
	s.passwordMu.Lock()
	defer s.passwordMu.Unlock()

	core, portal, err := s.passwordAccounts(ctx, id)
	if err != nil {
		return nil, err
	}
	if core == nil && portal == nil {
		return nil, newPortalError(http.StatusNotFound, ErrCodeInvalidRequest, "账号不存在", nil)
	}
	if allow != nil {
		if err := allow(core, portal); err != nil {
			return nil, err
		}
	}
	if s.cfg.Auth != nil && core == nil && portal.Status != "active" {
		// 补建核心账号会让停用的账号重新可用，必须先由站长恢复。
		return nil, newPortalError(http.StatusConflict, ErrCodeAccountDisabled, "账号已停用，请先恢复账号再重置密码", nil)
	}

	now := s.now()
	if portal != nil {
		if err := s.store.SetUserPassword(ctx, portal.ID, hash, salt, pbkdf2Iterations, now); err != nil {
			log.Printf("密码保存失败（官网账号 %s）: %v", portal.ID, err)
			return nil, newPortalError(http.StatusInternalServerError, ErrCodeInvalidRequest, "密码保存失败，原密码没有改变", nil)
		}
	}
	if s.cfg.Auth == nil {
		return nil, nil
	}
	var updated *auth.UserAccount
	if core != nil {
		updated, err = s.cfg.Auth.ResetPasswordByAdmin(core.ID, password)
	} else {
		updated, err = s.cfg.Auth.CreateMemberWithPassword(portal.ID, portal.Username, portal.DisplayName, password)
	}
	if err != nil {
		log.Printf("密码保存失败（核心账号 %s）: %v", id, err)
		if portal != nil {
			// 请求可能已断开，回滚不能跟着取消。
			back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if rErr := s.store.SetUserPassword(back, portal.ID, portal.PasswordHash, portal.PasswordSalt, portal.PasswordIterations, portal.UpdatedAt); rErr != nil {
				log.Printf("官网账号 %s 的密码没能改回，请站长重新重置: %v", portal.ID, rErr)
				return nil, newPortalError(http.StatusInternalServerError, ErrCodeInvalidRequest, "密码保存失败，请稍后重新重置一次", nil)
			}
		}
		return nil, newPortalError(http.StatusInternalServerError, ErrCodeInvalidRequest, "密码保存失败，原密码没有改变", nil)
	}
	return updated, nil
}

// passwordAccounts 按账号 ID 取两边的记录。同名但 ID 不同说明不是同一个账号，拒绝处理，防止改到别人。
func (s *Service) passwordAccounts(ctx context.Context, id string) (*auth.UserAccount, *PortalUser, error) {
	mismatch := newPortalError(http.StatusConflict, ErrCodeInvalidRequest, "官网和客户端的账号记录对不上，密码没有修改，请先核对账号", nil)
	portal, found, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		portal = nil
	}
	var core *auth.UserAccount
	if s.cfg.Auth != nil {
		if u, ok := s.cfg.Auth.FindUser(id); ok && u.ID == id {
			core = u
		}
		if core == nil && portal != nil {
			if _, taken := s.cfg.Auth.FindUser(portal.Username); taken {
				return nil, nil, mismatch
			}
		}
	}
	if core != nil {
		if portal != nil && !strings.EqualFold(portal.Username, core.Username) {
			return nil, nil, mismatch
		}
		if portal == nil {
			if _, taken, err := s.store.GetUserByUsername(ctx, core.Username); err != nil {
				return nil, nil, err
			} else if taken {
				return nil, nil, mismatch
			}
		}
	}
	return core, portal, nil
}

// emailResetTarget 返回可以用这个邮箱自助重置的账号；管理员只能走环境变量方式。
func (s *Service) emailResetTarget(ctx context.Context, email string) (*PortalUser, error) {
	u, found, err := s.store.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if !found || u == nil {
		return nil, errResetUnavailable
	}
	core, portal, err := s.passwordAccounts(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return portal, allowEmailReset(email)(core, portal)
}

func allowEmailReset(email string) func(*auth.UserAccount, *PortalUser) error {
	return func(core *auth.UserAccount, portal *PortalUser) error {
		if portal == nil || !portal.EmailVerified || !strings.EqualFold(portal.Email, email) || portal.Status != "active" || strings.EqualFold(portal.Role, "admin") {
			return errResetUnavailable
		}
		if core != nil && (core.Status != auth.StatusActive || core.Role != auth.RoleMember) {
			return errResetUnavailable
		}
		return nil
	}
}

func (s *Service) handlePasswordSend(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		mailError(w, 405, "需要 POST")
		return
	}
	var req struct{ Email string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || normalizedEmail(req.Email) == "" {
		mailError(w, 400, "请填写有效的邮箱地址")
		return
	}
	email := normalizedEmail(req.Email)
	m := &s.mail
	m.mu.Lock()
	if m.config["password"] == "" {
		m.mu.Unlock()
		mailError(w, 503, "管理员尚未开通验证邮件，请稍后再试")
		return
	}
	if !m.allowSendLocked(mailReset, email, extractClientIP(r), s.now()) {
		m.mu.Unlock()
		mailError(w, 429, "发送过于频繁，请稍后再试")
		return
	}
	m.sending.Add(1)
	m.mu.Unlock()
	// 查账号和发信都在后台做：响应的内容和耗时与邮箱是否存在无关。
	go func() {
		defer m.sending.Done()
		s.sendResetCode(email)
	}()
	writeJSON(w, 200, map[string]any{"ok": true, "cooldownSec": 60})
}

func (s *Service) sendResetCode(email string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u, err := s.emailResetTarget(ctx, email)
	if err != nil {
		if !errors.Is(err, errResetUnavailable) {
			log.Printf("重置密码邮件未发送，账号读取失败: %v", err)
		}
		return
	}
	code, err := generateSecure6DigitCode()
	if err != nil {
		log.Printf("重置密码邮件未发送，验证码生成失败: %v", err)
		return
	}
	m := &s.mail
	m.mu.Lock()
	cfg := m.config
	m.mu.Unlock()
	if err := m.deliver(cfg, mailReset, email, code); err != nil {
		log.Printf("重置密码邮件发送失败（账号 %s），请检查 SMTP 配置: %v", u.ID, err)
		return
	}
	key := challengeKey(mailReset, email)
	m.mu.Lock()
	m.challenges[key] = emailChallenge{digest: sha256.Sum256([]byte(key + ":" + code)), expires: s.now().Add(5 * time.Minute)}
	m.mu.Unlock()
}

func (s *Service) handlePasswordReset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		mailError(w, 405, "需要 POST")
		return
	}
	var req struct{ Email, EmailCode, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
		mailError(w, 400, "请求格式无效")
		return
	}
	email := normalizedEmail(req.Email)
	if email == "" {
		mailError(w, 400, "请填写有效的邮箱地址")
		return
	}
	if msg := ValidateNewPassword(req.Password); msg != "" {
		mailError(w, 400, msg)
		return
	}
	if !s.consumeEmail(mailReset, email, req.EmailCode) {
		mailError(w, 400, resetCodeError)
		return
	}
	u, err := s.emailResetTarget(r.Context(), email)
	if err == nil {
		_, err = s.setPassword(r.Context(), u.ID, req.Password, allowEmailReset(email))
	}
	if errors.Is(err, errResetUnavailable) {
		mailError(w, 400, resetCodeError)
		return
	}
	if err != nil {
		log.Printf("邮箱重置密码失败: %v", err)
		mailError(w, 500, "密码保存失败，请稍后重新获取验证码再试")
		return
	}
	log.Printf("账号 %s 已通过邮箱重置密码，原登录全部失效", u.ID)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// AdminResetPassword 站长强制重置普通账号的密码。调用方负责确认 actor 是真正的管理员。
func (s *Service) AdminResetPassword(ctx context.Context, actorID, targetID, password string) (*auth.UserAccount, error) {
	deny := func(msg string) error { return newPortalError(http.StatusForbidden, ErrCodeForbidden, msg, nil) }
	if targetID == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少用户 ID", nil)
	}
	if targetID == "local-admin" {
		return nil, deny("不能重置本机管理员账号的密码")
	}
	if targetID == actorID {
		return nil, deny("不能在这里重置自己的密码，请用「修改密码」")
	}
	return s.setPassword(ctx, targetID, password, func(core *auth.UserAccount, portal *PortalUser) error {
		if core != nil && core.Role != auth.RoleMember || portal != nil && strings.EqualFold(portal.Role, "admin") {
			return deny("不能重置管理员账号的密码")
		}
		return nil
	})
}

// PasswordErrorStatus 取出可以直接给站长看的状态码和提示。
func PasswordErrorStatus(err error) (int, string) {
	var pe *PortalError
	if errors.As(err, &pe) {
		return pe.HTTPStatus, pe.Message
	}
	return http.StatusInternalServerError, "密码保存失败，请稍后再试"
}
