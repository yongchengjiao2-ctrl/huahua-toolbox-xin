package usportal

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

type emailChallenge struct {
	digest   [32]byte
	expires  time.Time
	attempts int
}
type emailService struct {
	mu         sync.Mutex
	accounts   sync.Mutex
	config     payment.Config
	challenges map[string]emailChallenge
	limits     map[string][]time.Time
	deliver    func(cfg payment.Config, purpose, to, code string) error
	sending    sync.WaitGroup // 后台发送中的重置邮件，测试用它等结果
}

// 两种验证码用不同的键：注册/绑定沿用邮箱本身，重置加前缀，互不通用也互不占用次数。
const (
	mailVerify = "verify"
	mailReset  = "reset"
)

func challengeKey(purpose, email string) string {
	if purpose == mailReset {
		return "reset:" + email
	}
	return email
}

func normalizedEmail(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || len(v) > 254 || !strings.Contains(v, "@") || !strings.Contains(v[strings.LastIndex(v, "@")+1:], ".") || strings.ContainsAny(v, "\r\n") {
		return ""
	}
	return v
}

func (s *Service) mailPath() string { return filepath.Join(s.cfg.DataDir, "email-smtp.enc") }
func (s *Service) initMail() error {
	m := &s.mail
	m.deliver = deliverEmail
	m.challenges = make(map[string]emailChallenge)
	m.limits = make(map[string][]time.Time)
	b, err := os.ReadFile(s.mailPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	m.config, err = payment.DecryptConfigMap(s.oauthCfg.masterKey, "email-smtp", string(b))
	return err
}

func (s *Service) EmailReady() bool {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	return s.mail.config["password"] != ""
}

func (s *Service) handleMailConfig(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireAdmin(r); err != nil {
		writeAnyErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m := &s.mail
	m.mu.Lock()
	defer m.mu.Unlock()
	switch r.Method {
	case "GET":
	case "PUT":
		var req struct{ Host, Sender, Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil ||
			(req.Host != "smtp.qq.com" && req.Host != "smtp.exmail.qq.com") || normalizedEmail(req.Sender) == "" {
			mailError(w, 400, "请选择 QQ 邮箱或腾讯企业邮箱，并填写发件地址")
			return
		}
		req.Sender = normalizedEmail(req.Sender)
		if req.Password == "" && m.config["sender"] == req.Sender && m.config["host"] == req.Host {
			req.Password = m.config["password"]
		}
		if strings.TrimSpace(req.Password) == "" {
			mailError(w, 400, "请填写 SMTP 授权码")
			return
		}
		cfg := payment.Config{"host": req.Host, "sender": req.Sender, "password": strings.TrimSpace(req.Password)}
		if err := m.deliver(cfg, "", "", ""); err != nil {
			mailError(w, 502, "SMTP 验证失败，请核对发件服务、邮箱和授权码")
			return
		}
		enc, _, err := payment.EncryptConfigMap(s.oauthCfg.masterKey, "email-smtp", cfg)
		p := s.mailPath()
		if err != nil || os.WriteFile(p+".tmp", []byte(enc), 0600) != nil || os.Rename(p+".tmp", p) != nil {
			mailError(w, 500, "保存邮箱配置失败")
			return
		}
		m.config = cfg
	default:
		mailError(w, 405, "请求方式不支持")
		return
	}
	writeJSON(w, 200, map[string]any{"configured": m.config["password"] != "", "sender": m.config["sender"], "host": m.config["host"]})
}

func deliverEmail(cfg payment.Config, purpose, to, code string) error {
	host, from := cfg["host"], cfg["sender"]
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 6 * time.Second}, "tcp", host+":465", &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = c.Auth(smtp.PlainAuth("", from, cfg["password"], host)); err != nil {
		return err
	}
	if to == "" {
		return nil
	}
	if err = c.Mail(from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	body, err := c.Data()
	if err != nil {
		return err
	}
	_, err = body.Write([]byte(emailMessage(purpose, from, to, code)))
	if err != nil {
		return err
	}
	return body.Close()
}

func emailMessage(purpose, from, to, code string) string {
	if purpose == mailReset {
		subject := "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte("花花工具箱重置密码")) + "?= | Password reset"
		return fmt.Sprintf("From: Huahua Toolbox <%s>\r\nTo: <%s>\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n你正在重置花花工具箱的登录密码，验证码：%s\r\n有效期 5 分钟，只能用一次，请勿转发。如非本人操作，请忽略本邮件，你的密码不会改变。\r\n", from, to, subject, code)
	}
	return fmt.Sprintf("From: Huahua Toolbox <%s>\r\nTo: <%s>\r\nSubject: =?UTF-8?B?6Iqx6Iqx5bel5YW3566x?= | Email verification\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n花花工具箱邮箱验证码：%s\r\n有效期 5 分钟，请勿转发。如非本人操作，请忽略本邮件。\r\n", from, to, code)
}

func mailError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

// allowSendLocked 按用途分别限频，所以刷重置邮件不会占用注册的次数，反过来也一样。
func (m *emailService) allowSendLocked(purpose, email, clientIP string, now time.Time) bool {
	for key, c := range m.challenges {
		if !now.Before(c.expires) {
			delete(m.challenges, key)
		}
	}
	for k, h := range m.limits {
		for len(h) > 0 && now.Sub(h[0]) >= time.Hour {
			h = h[1:]
		}
		if len(h) == 0 {
			delete(m.limits, k)
		} else {
			m.limits[k] = h
		}
	}
	email, ip, total := challengeKey(purpose, email), challengeKey(purpose, "ip:"+clientIP), challengeKey(purpose, "total")
	list := m.limits[email]
	if len(list) >= 6 || len(m.limits[ip]) >= 30 || len(m.limits[total]) >= 150 || (len(list) > 0 && now.Sub(list[len(list)-1]) < time.Minute) {
		return false
	}
	for _, k := range []string{email, ip, total} {
		m.limits[k] = append(m.limits[k], now)
	}
	return true
}

func (s *Service) handleEmailSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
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
	now := s.now()
	code, err := generateSecure6DigitCode()
	if err != nil {
		mailError(w, 500, "生成失败")
		return
	}
	m.mu.Lock()
	cfg := m.config
	if cfg["password"] == "" {
		m.mu.Unlock()
		mailError(w, 503, "管理员尚未开通验证邮件，请稍后再试")
		return
	}
	if !m.allowSendLocked(mailVerify, email, extractClientIP(r), now) {
		m.mu.Unlock()
		mailError(w, 429, "发送过于频繁，请稍后再试")
		return
	}
	delete(m.challenges, email)
	m.mu.Unlock()
	if err = m.deliver(cfg, mailVerify, email, code); err != nil {
		mailError(w, 502, "邮件发送失败，请检查收件地址或联系管理员检查 SMTP 配置")
		return
	}
	m.mu.Lock()
	m.challenges[email] = emailChallenge{digest: sha256.Sum256([]byte(email + ":" + code)), expires: s.now().Add(5 * time.Minute)}
	m.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "cooldownSec": 60})
}

func (s *Service) consumeEmail(purpose, email, code string) bool {
	email = challengeKey(purpose, email)
	m := &s.mail
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.challenges[email]
	if !ok {
		return false
	}
	delete(m.challenges, email)
	if !s.now().Before(c.expires) {
		return false
	}
	if c.digest == sha256.Sum256([]byte(email+":"+strings.TrimSpace(code))) {
		return true
	}
	c.attempts++
	if c.attempts < 5 {
		m.challenges[email] = c
	}
	return false
}

func (s *Service) NeedsEmail(id string) bool {
	if s.cfg.Mode != "server" || !s.EmailReady() {
		return false
	}
	u, ok, err := s.store.GetUserByID(context.Background(), id)
	return err != nil || !ok || u == nil || !u.EmailVerified || u.Email == ""
}

func (s *Service) handleEmailRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		mailError(w, 405, "需要 POST")
		return
	}
	var req struct {
		QuickRegisterRequest
		EmailCode string
		Bind      bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil || normalizedEmail(req.Email) == "" {
		mailError(w, 400, "请填写有效的邮箱地址")
		return
	}
	req.Email = normalizedEmail(req.Email)
	s.mail.accounts.Lock()
	defer s.mail.accounts.Unlock()
	if !s.consumeEmail(mailVerify, req.Email, req.EmailCode) {
		mailError(w, 400, "验证码错误或已过期，请重新获取")
		return
	}
	ctx := r.Context()
	existing, found, err := s.store.GetUserByEmail(ctx, req.Email)
	if err != nil {
		mailError(w, 500, "无法查询邮箱")
		return
	}
	if req.Bind && s.cfg.Auth != nil {
		u, _, err := s.cfg.Auth.LoginWithIP(req.Username, req.Password, extractClientIP(r))
		if err != nil {
			mailError(w, 401, "原账号或密码不正确")
			return
		}
		if found && existing.ID != u.ID {
			mailError(w, 409, "邮箱已绑定其他账号")
			return
		}
		v, ok, err := s.store.GetUserByID(ctx, u.ID)
		if err != nil {
			mailError(w, 500, "账号读取失败")
			return
		}
		if !ok {
			v = &PortalUser{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: string(u.Role), Status: string(u.Status), CreatedAt: u.CreatedAt, RegisteredVia: "legacy_sync"}
		} else if v.EmailVerified {
			mailError(w, 409, "该账号已绑定邮箱，请直接登录")
			return
		}
		v.Email = req.Email
		v.EmailVerified = true
		v.UpdatedAt = s.now()
		if ok {
			err = s.store.UpdateUser(ctx, v)
		} else {
			err = s.store.CreateUser(ctx, v)
		}
		if err != nil {
			mailError(w, 500, "邮箱绑定失败")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "bound": true})
		return
	}
	if found {
		mailError(w, 409, "邮箱已注册，请直接登录")
		return
	}
	res, err := s.registerVerifiedUser(ctx, req.QuickRegisterRequest, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}
