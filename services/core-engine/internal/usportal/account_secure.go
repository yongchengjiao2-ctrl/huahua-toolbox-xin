package usportal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// SecureAccountRequest finishes a WeChat / Google sign-up: bind a verified phone (if the
// account has none yet) and set a login password, so the same account can then sign in
// on the website and the desktop app with phone/username + password.
type SecureAccountRequest struct {
	Phone    string `json:"phone"`
	SMSCode  string `json:"smsCode"`
	Password string `json:"password"`
}

func (s *Service) SecureAccount(ctx context.Context, u *PortalUser, req SecureAccountRequest) (*PortalUser, error) {
	now := s.now()
	if len(req.Password) < 6 {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, "登录密码长度不能少于 6 位", nil)
	}

	stored, found, err := s.store.GetUserByID(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if !found || stored == nil {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, "账号不存在或会话已失效", nil)
	}

	if strings.TrimSpace(stored.Phone) == "" || !stored.PhoneVerified {
		phone, err := NormalizeAndValidatePhone(req.Phone)
		if err != nil {
			return nil, err
		}
		if other, exists, err := s.store.GetUserByPhone(ctx, phone); err != nil {
			return nil, err
		} else if exists && other != nil && other.ID != stored.ID {
			return nil, newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已绑定其他账号", nil)
		}
		if strings.TrimSpace(req.SMSCode) == "" {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeSMSInvalid, "请输入短信验证码", nil)
		}
		if err := s.store.VerifyAndConsumeSMSCode(ctx, phone, SMSSceneBindPhone, req.SMSCode, now); err != nil {
			return nil, err
		}
		stored.Phone = phone
		stored.PhoneVerified = true
		if s.cfg.Auth != nil {
			_, _ = s.cfg.Auth.UpdateProfile(stored.ID, "", "", "", phone)
		}
	}

	saltHex, hashHex, err := hashPasswordPBKDF2(req.Password, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}
	stored.PasswordHash = hashHex
	stored.PasswordSalt = saltHex
	stored.PasswordIterations = pbkdf2Iterations
	if s.cfg.Auth != nil {
		_, _ = s.cfg.Auth.ResetPasswordByAdmin(stored.Username, req.Password)
	}
	stored.UpdatedAt = now
	if err := s.store.UpdateUser(ctx, stored); err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *Service) handleSecureAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	var req SecureAccountRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	saved, err := s.SecureAccount(r.Context(), u, req)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	out := map[string]any{"ok": true, "user": saved.PublicView(false)}
	// 改密码会让旧登录凭证失效，这里直接换发新的，网页不用重新登录。
	if tok, tErr := s.issueAccessTokenForUser(saved); tErr == nil {
		out["token"] = tok
		out["accessToken"] = tok
	}
	writeJSON(w, http.StatusOK, out)
}
