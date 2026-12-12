package usportal

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

// Persist only the administrator override. Resetting it restores deployment settings.
func (s *Service) smsConfig() Config {
	s.smsMu.RLock()
	defer s.smsMu.RUnlock()
	return s.sms
}

func (s *Service) smsPath() string { return filepath.Join(s.cfg.DataDir, "usportal_sms.enc") }

func (s *Service) loadSMS() error {
	s.sms = s.cfg
	b, err := os.ReadFile(s.smsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := payment.DecryptConfigMap(s.oauthCfg.masterKey, "usportal_sms", string(b))
	if err != nil {
		return err
	}
	s.sms = webhookConfig(s.cfg, m)
	return nil
}

func webhookConfig(c Config, m payment.Config) Config {
	c.SMSProvider = "webhook"
	c.HTTPClient = publicSMSClient
	c.SMSDevEcho = false
	c.SMSWebhookURL = m["url"]
	c.SMSWebhookToken = m["token"]
	c.SMSSignName = m["signName"]
	c.SMSTemplateCode = m["templateCode"]
	return c
}

func smsReady(c Config) bool {
	switch strings.ToLower(c.SMSProvider) {
	case "twilio":
		return c.TwilioSID != "" && c.TwilioAuthToken != "" && c.TwilioFrom != ""
	case "webhook", "aliyun", "tencent":
		return c.SMSWebhookURL != ""
	}
	return false
}

func (s *Service) handleSMSConfig(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireAdmin(r); err != nil {
		writeAnyErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.smsMu.Lock()
	defer s.smsMu.Unlock()
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var req struct {
			URL, Token, SignName, TemplateCode string
			Reset                              bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil {
			http.Error(w, "无效的短信配置", 400)
			return
		}
		if req.Reset {
			if err := os.Remove(s.smsPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
				http.Error(w, "恢复失败", 500)
				return
			}
			s.sms = s.cfg
		} else {
			req.URL = strings.TrimSpace(req.URL)
			u, err := url.Parse(req.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Port() != "" && u.Port() != "443") {
				http.Error(w, "请使用 HTTPS 网关地址，不含账号、参数或非标准端口", 400)
				return
			}
			if req.Token == "" && req.URL == s.sms.SMSWebhookURL {
				req.Token = s.sms.SMSWebhookToken
			}
			if strings.TrimSpace(req.Token) == "" {
				http.Error(w, "新增或更换网关时需要填写签名密钥", 400)
				return
			}
			m := payment.Config{"url": req.URL, "token": req.Token, "signName": req.SignName, "templateCode": req.TemplateCode}
			enc, _, err := payment.EncryptConfigMap(s.oauthCfg.masterKey, "usportal_sms", m)
			tmp := s.smsPath() + ".tmp"
			if err != nil || os.WriteFile(tmp, []byte(enc), 0600) != nil || os.Rename(tmp, s.smsPath()) != nil {
				http.Error(w, "保存短信配置失败", 500)
				return
			}
			s.sms = webhookConfig(s.cfg, m)
		}
	default:
		http.Error(w, "method not allowed", 405)
		return
	}
	c := s.sms
	u, _ := url.Parse(c.SMSWebhookURL)
	endpoint := ""
	if u != nil && u.User == nil && u.RawQuery == "" {
		endpoint = c.SMSWebhookURL
	}
	writeJSON(w, 200, map[string]any{"provider": c.SMSProvider, "configured": smsReady(c), "url": endpoint, "hasToken": c.SMSWebhookToken != "", "signName": c.SMSSignName, "templateCode": c.SMSTemplateCode})
}

// Runtime webhooks can only send to public HTTPS addresses. Check resolved IPs at dial time.
var publicSMSClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{DialContext: (&net.Dialer{ControlContext: func(_ context.Context, _, addr string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(addr)
		ip := net.ParseIP(host)
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return errors.New("短信地址不可用")
		}
		return nil
	}}).DialContext},
}
