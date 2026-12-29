package cut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 声音设计单独的一条联网通道。其他云端功能仍由 mcp_only.go 挡住，这里的登录不会给它们用：
// 凭据只放在这个结构里，存盘时加密，任何接口、日志、工程文件都不输出。

const soundPrefix = "/api/v1/cut/sound/"

var (
	errSoundLogin   = &SoundError{"login", "请先在花花工具箱登录，再从工具箱打开花花剪辑"}
	errSoundExpired = &SoundError{"expired", "登录已过期，请在花花工具箱重新登录，再打开花花剪辑"}
	errSoundOther   = &SoundError{"other_account", "这条声音属于另一个账号，换回原账号会自动继续"}
	errSoundOffline = &SoundError{"offline", "网络连不上，恢复后会自动继续"}
	errSoundServer  = &SoundError{"server", "声音服务暂时不可用，稍后会自动继续"}
	errSoundBlocked = errors.New("这个地址不在声音设计的允许范围内")
)

// soundHTTPError 服务端明确拒绝（4xx）。
type soundHTTPError struct {
	Status int
	SoundError
}

func (e *soundHTTPError) Error() string { return e.Message }

type soundSession struct {
	Base  string `json:"base"`
	Token string `json:"token"`
	User  string `json:"user"`
}

type soundLink struct {
	mu     sync.Mutex
	path   string
	sess   soundSession
	why    *SoundError // 没有登录的原因
	online bool
	next   http.RoundTripper
	notify func()
}

func newSoundLink(dir string, notify func()) *soundLink {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.ResponseHeaderTimeout = 60 * time.Second
	l := &soundLink{path: filepath.Join(dir, "sound-session.json"), why: errSoundLogin, online: true, next: t, notify: notify}
	l.load()
	return l
}

// load 解不开（换了电脑或系统用户）、内容坏了都当没登录，旧文件删掉。
func (l *soundLink) load() {
	b, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	var s soundSession
	if b, err = unsealSecret(b); err != nil || json.Unmarshal(b, &s) != nil || soundBase(s.Base) != s.Base || s.Token == "" {
		_ = os.Remove(l.path)
		return
	}
	l.sess, l.why = s, nil
}

// soundBase 只收 https；本机回环地址可以用 http，供测试和自建服务联调。
func soundBase(raw string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Path, "..") || u.RawPath != "" {
		return ""
	}
	ip := net.ParseIP(u.Hostname())
	loop := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loop) {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host) + u.Path
}

// handoff 收下工具箱交来的登录。没登录、只有本机账号、地址不对，都立即清掉旧会话。
func parseToolboxLogin(raw []byte) soundSession {
	var in struct {
		Mode, URL, Token string
		User             *struct{ ID, Username string }
	}
	if json.Unmarshal(raw, &in) != nil || in.Mode != "remote" || strings.TrimSpace(in.Token) == "" || soundBase(in.URL) == "" {
		return soundSession{}
	}
	s := soundSession{Base: soundBase(in.URL), Token: strings.TrimSpace(in.Token)}
	if in.User != nil {
		s.User = firstNonEmpty(in.User.ID, strings.ToLower(in.User.Username))
	}
	return s
}

func (l *soundLink) handoff(raw []byte) {
	s := parseToolboxLogin(raw)
	if s.Token == "" {
		l.clear(errSoundLogin)
		return
	}
	l.mu.Lock()
	l.sess, l.why = s, nil
	b, _ := json.Marshal(s)
	if b, err := sealSecret(b); err != nil || sfxWrite(l.path, b) != nil {
		_ = os.Remove(l.path) // 存不了就只在这次运行里有效，不能留着旧账号的
	}
	l.mu.Unlock()
	l.notify()
}

func (l *soundLink) clear(why *SoundError) {
	l.mu.Lock()
	had := l.sess.Token != "" || l.why != why
	l.sess, l.why = soundSession{}, why
	_ = os.Remove(l.path)
	l.mu.Unlock()
	if had {
		l.notify()
	}
}

func (l *soundLink) session() (soundSession, *SoundError) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sess.Token == "" {
		return soundSession{}, l.why
	}
	if exp := tokenClaims(l.sess.Token).Exp; exp > 0 && time.Now().Unix() > exp {
		return soundSession{}, errSoundExpired
	}
	return l.sess, nil
}

type soundClaims struct {
	UserID string `json:"userId"`
	Sub    string `json:"sub"`
	Exp    int64  `json:"exp"`
}

// tokenClaims 只用来认账号和到期时间，真假由服务端判断。
func tokenClaims(tok string) (c soundClaims) {
	if parts := strings.Split(tok, "."); len(parts) == 3 {
		b, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
		_ = json.Unmarshal(b, &c)
	}
	return c
}

// owner 是账号的指纹，任务靠它认主人，不含能还原的信息。
func (s soundSession) owner() string {
	c := tokenClaims(s.Token)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Base+"\n"+firstNonEmpty(c.UserID, c.Sub, s.User))))[:32]
}

// soundGate 是最后一道检查：主机、路径、方法有一样不对就不发。
type soundGate struct {
	base string
	next http.RoundTripper
}

func (g soundGate) RoundTrip(r *http.Request) (*http.Response, error) {
	base, err := url.Parse(g.base)
	raw := r.URL.EscapedPath()
	if err != nil || r.URL.Scheme != base.Scheme || r.URL.Host != base.Host || r.URL.User != nil || r.Host != "" && r.Host != base.Host ||
		r.Method != http.MethodGet && r.Method != http.MethodPost ||
		!strings.HasPrefix(raw, base.Path+soundPrefix) || strings.ContainsAny(raw, "%\\;") || strings.Contains(raw, "..") || strings.Contains(raw, "//") {
		return nil, errSoundBlocked
	}
	return g.next.RoundTrip(r)
}

type soundRequest struct {
	method, path string
	query        url.Values
	ctype        string
	body         func() (io.ReadCloser, int64, error)
	headers      map[string]string
	timeout      time.Duration
	owner        string // 只准用这个账号发
}

// send 发一次请求。返回的错误只有 *SoundError（可以等）、*soundHTTPError（被拒绝）和取消。
func (l *soundLink) send(ctx context.Context, q soundRequest) (*http.Response, error) {
	s, why := l.session()
	if why != nil {
		return nil, why
	}
	if q.owner != "" && q.owner != s.owner() {
		return nil, errSoundOther
	}
	target := s.Base + soundPrefix + q.path
	if len(q.query) > 0 {
		target += "?" + q.query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, q.method, target, nil)
	if err != nil {
		return nil, errSoundBlocked
	}
	if q.body != nil {
		if req.Body, req.ContentLength, err = q.body(); err != nil {
			return nil, err
		}
	}
	for k, v := range q.headers {
		req.Header.Set(k, v)
	}
	if q.ctype != "" {
		req.Header.Set("Content-Type", q.ctype)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	c := http.Client{Transport: soundGate{s.Base, l.next}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, errSoundBlocked) {
			return nil, errSoundBlocked
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		l.setOnline(false)
		return nil, errSoundOffline
	}
	l.setOnline(true)
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	var out struct {
		ErrorCode string `json:"errorCode"`
		Error     any    `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_ = json.Unmarshal(b, &out)
	var detail SoundError
	switch v := out.Error.(type) {
	case map[string]any:
		detail.Code, _ = v["code"].(string)
		detail.Message, _ = v["message"].(string)
	case string:
		detail.Message = v
	}
	switch code := resp.StatusCode; {
	case code == 401:
		why := errSoundExpired
		if out.ErrorCode == "SESSION_REPLACED" || detail.Code == "SESSION_REPLACED" {
			why = &SoundError{"expired", "这个账号已在另一台电脑登录，请在花花工具箱重新登录"}
		}
		l.reject(s.Token, why)
		return nil, why
	case code/100 == 3 || code >= 500 || code == 408 || code == 429:
		return nil, errSoundServer
	}
	return nil, &soundHTTPError{resp.StatusCode, SoundError{soundCode(detail.Code, resp.StatusCode), soundMessage(detail.Code, detail.Message, resp.StatusCode)}}
}

// reject 作废被服务端拒绝的那份登录；期间已经换成新的就不动。
func (l *soundLink) reject(token string, why *SoundError) {
	l.mu.Lock()
	same := l.sess.Token == token
	l.mu.Unlock()
	if same {
		l.clear(why)
	}
}

func (l *soundLink) setOnline(v bool) {
	l.mu.Lock()
	changed := l.online != v
	l.online = v
	l.mu.Unlock()
	if changed {
		l.notify()
	}
}

func (l *soundLink) isOnline() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.online
}

// json 发送并读回 JSON，响应不完整按暂时不可用处理。
func (l *soundLink) json(ctx context.Context, owner, method, path string, query url.Values, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	q := soundRequest{method: method, path: path, query: query, owner: owner}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		q.ctype = "application/json"
		q.body = func() (io.ReadCloser, int64, error) { return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil }
	}
	resp, err := l.send(ctx, q)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || out != nil && json.Unmarshal(b, out) != nil {
		return errSoundServer
	}
	return nil
}

var soundCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

func soundCode(code string, status int) string {
	if soundCodeRe.MatchString(code) {
		return code
	}
	return map[int]string{402: "insufficient", 403: "closed", 404: "not_found", 409: "conflict", 413: "too_large"}[status]
}

// soundMessage 常见情况用自己的话；其余用服务端的一句话，但不像中文短句的（地址、代码、供应商原文）一律换掉。
func soundMessage(code, msg string, status int) string {
	switch code {
	case "insufficient":
		return "积分不足，充值后再试"
	case "price_changed":
		return "价格有变化，请重新报价"
	case "quote_expired", "quote_used":
		return "报价已失效，没有扣积分，请重新报价"
	}
	if safeSoundText(msg) {
		return msg
	}
	switch status {
	case 402:
		return "积分不足，充值后再试"
	case 403:
		return "声音设计还没有对这个账号开放"
	case 404:
		return "没有找到这个任务"
	case 409:
		return "报价已失效，没有扣积分，请重新报价"
	}
	return "声音服务没有接受这次请求，请稍后再试"
}

var soundWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_\-]{3,}|https?:|[@/\\{}<>=]|[A-Za-z0-9]+\.[A-Za-z]{2,}`)

func safeSoundText(s string) bool {
	return s != "" && len([]rune(s)) <= 60 && strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) && !soundWord.MatchString(s)
}
