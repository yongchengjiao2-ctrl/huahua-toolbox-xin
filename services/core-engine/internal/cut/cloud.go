package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 花花云端账号：花花剪辑用花花账号登录云端网关（OpenAI 兼容，按次扣积分）。
// 令牌只存在本机数据目录（0600），界面只拿到用户名和余额。

// DefaultCloudURL 是官方云端地址；HUAHUA_CUT_CLOUD_URL 可覆盖（本地联调用 cut-cloud）。
const DefaultCloudURL = "https://huahua-toolbox.duckdns.org"

const gwPrefix = "/api/v1/cut"

type CloudUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
	// Role 来自云端 /api/v1/auth/me（admin / member），只读，界面据此区分「去后台发布」和「联系站长」
	Role string `json:"role,omitempty"`
}

type cloudSession struct {
	URL   string     `json:"url"`
	Token string     `json:"token,omitempty"`
	User  *CloudUser `json:"user,omitempty"`
}

// CloudState 是给界面的账号状态。
type CloudState struct {
	URL      string     `json:"url"`
	LoggedIn bool       `json:"loggedIn"`
	User     *CloudUser `json:"user,omitempty"`
	// Toolbox：账号来自花花工具箱同步（花花剪辑没有自己的登录界面）
	Toolbox     bool       `json:"toolbox,omitempty"`
	ToolboxUser *CloudUser `json:"toolboxUser,omitempty"`
	// SignIn：用 HUAHUA_CUT_CLOUD_URL 指定了自己的服务器（本地启动、自建站点），没有工具箱同步账号，界面要给登录表单
	SignIn  bool     `json:"signIn,omitempty"`
	Balance *float64 `json:"balance,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// cloudStatusError：云端返回的非 2xx（401、402 除外）。Error() 只是云端原因，和以前的 errors.New(msg) 一样；
// 转发接口据 Status 把云端的拒绝（如 403）原样带给界面。
type cloudStatusError struct {
	Status int
	Msg    string
}

func (e *cloudStatusError) Error() string { return e.Msg }

// ErrNeedLogin：未登录或令牌过期。
var ErrNeedLogin = errors.New("请先登录花花账号")

func (h *AIHub) sessionPath() string { return filepath.Join(h.e.DataDir, "cloud-session.json") }

func (h *AIHub) loadSession() {
	s := cloudSession{URL: strings.TrimRight(os.Getenv("HUAHUA_CUT_CLOUD_URL"), "/")}
	if b, err := os.ReadFile(h.sessionPath()); err == nil {
		var saved cloudSession
		if json.Unmarshal(b, &saved) == nil && (s.URL == "" || saved.URL == s.URL) {
			s = saved
		}
	}
	if tok := os.Getenv("HUAHUA_CUT_CLOUD_TOKEN"); tok != "" {
		s.Token = tok
	}
	if s.URL == "" {
		s.URL = DefaultCloudURL
	}
	h.CloudURL, h.CloudTok, h.cloudUser = s.URL, s.Token, s.User
}

func (h *AIHub) saveSessionLocked() error {
	b, _ := json.MarshalIndent(cloudSession{URL: h.CloudURL, Token: h.CloudTok, User: h.cloudUser}, "", "  ")
	return os.WriteFile(h.sessionPath(), b, 0o600)
}

func normCloudURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("云端地址需要以 http:// 或 https:// 开头")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// CloudLogin 用花花账号登录云端。
func (h *AIHub) CloudLogin(ctx context.Context, rawURL, username, password string) (*CloudState, error) {
	if h.e.cloudLocked() {
		return nil, errMCPOnly
	}
	base := h.cloudBase()
	if rawURL != "" {
		u, err := normCloudURL(rawURL)
		if err != nil {
			return nil, err
		}
		base = u
	}
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上服务器 %s，请确认后台已经启动、网络正常后再试", base)
	}
	defer resp.Body.Close()
	var out struct {
		Token string     `json:"token"`
		User  *CloudUser `json:"user"`
		Error any        `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != 200 || out.Token == "" {
		return nil, fmt.Errorf("登录失败：%s", errText(out.Error, resp.StatusCode))
	}
	h.mu.Lock()
	h.CloudURL, h.CloudTok, h.cloudUser = base, out.Token, out.User
	err = h.saveSessionLocked()
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	h.refreshRole(ctx)
	go h.Catalog(true)
	st := h.CloudStatus(ctx)
	return &st, nil
}

// CloudUseToken：宿主（花花工具箱）把已登录的令牌直接交给花花剪辑。
func (h *AIHub) CloudUseToken(ctx context.Context, rawURL, token string) (*CloudState, error) {
	if h.e.cloudLocked() {
		return nil, errMCPOnly
	}
	base := h.cloudBase()
	if rawURL != "" {
		u, err := normCloudURL(rawURL)
		if err != nil {
			return nil, err
		}
		base = u
	}
	var me struct {
		User *CloudUser `json:"user"`
	}
	h.mu.Lock()
	h.cloudUser = nil
	h.release = nil
	h.CloudURL, h.CloudTok = base, strings.TrimSpace(token)
	h.mu.Unlock()
	if err := h.cloudJSON(ctx, http.MethodGet, "/api/v1/auth/me", nil, &me, nil); err != nil {
		h.mu.Lock()
		if h.CloudTok == strings.TrimSpace(token) && h.CloudURL == base {
			h.CloudTok = ""
		}
		h.mu.Unlock()
		return nil, err
	}
	h.mu.Lock()
	if h.CloudTok != strings.TrimSpace(token) || h.CloudURL != base {
		h.mu.Unlock()
		return nil, ErrNeedLogin
	}
	h.cloudUser = me.User
	err := h.saveSessionLocked()
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	go h.Catalog(true)
	st := h.CloudStatus(ctx)
	return &st, nil
}

// refreshRole 补上登录态里缺的 role（旧会话文件、登录接口没带角色时），只读 /api/v1/auth/me。
func (h *AIHub) refreshRole(ctx context.Context) {
	h.mu.Lock()
	base, tok, u := h.CloudURL, h.CloudTok, h.cloudUser
	h.mu.Unlock()
	if tok == "" || u == nil || u.Role != "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var me struct {
		User *CloudUser `json:"user"`
	}
	if h.cloudJSON(ctx, http.MethodGet, "/api/v1/auth/me", nil, &me, nil) != nil || me.User == nil || me.User.ID != u.ID || me.User.Role == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.CloudTok != tok || h.CloudURL != base || h.cloudUser != u {
		return
	}
	next := *u
	next.Role = me.User.Role
	h.cloudUser = &next
	_ = h.saveSessionLocked()
}

func (h *AIHub) CloudLogout() error {
	h.mu.Lock()
	h.CloudTok, h.cloudUser = "", nil
	err := h.saveSessionLocked()
	h.mu.Unlock()
	h.e.Hub.Publish(Event{Type: "cloud.changed"})
	return err
}

func (h *AIHub) cloudBase() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.CloudURL
}

func (h *AIHub) loggedIn() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.CloudTok != ""
}

// ownServer：启动时指定了自己的服务器。桌面版从不设置它，账号仍由花花工具箱同步。
func ownServer() bool { return strings.TrimSpace(os.Getenv("HUAHUA_CUT_CLOUD_URL")) != "" }

// CloudStatus never substitutes stale account credit for a failed read.
func (h *AIHub) CloudStatus(ctx context.Context) CloudState {
	h.syncToolboxSession(ctx)
	h.refreshRole(ctx)
	h.mu.Lock()
	token := h.CloudTok
	st := CloudState{URL: h.CloudURL, LoggedIn: h.CloudTok != "", User: h.cloudUser, Toolbox: h.synced, ToolboxUser: h.toolboxUser, Error: h.syncErr, SignIn: ownServer()}
	h.mu.Unlock()
	if !st.LoggedIn {
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var b struct {
		UserID string   `json:"userId"`
		Points *float64 `json:"points"`
		Micros *int64   `json:"micros"`
	}
	if err := h.cloudJSON(ctx, http.MethodGet, gwPrefix+"/v1/balance", nil, &b, nil); err != nil {
		st.Error = err.Error()
		if errors.Is(err, ErrNeedLogin) {
			st.LoggedIn, st.User = false, nil
		}
		return st
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if token != h.CloudTok || st.URL != h.CloudURL || st.User != h.cloudUser || st.User == nil || st.User.ID == "" || (b.UserID != "" && b.UserID != st.User.ID) {
		return CloudState{Error: "账户已变更，请刷新", SignIn: st.SignIn}
	}
	if b.Micros != nil && *b.Micros >= 0 && *b.Micros <= 9007199254740991 {
		v := float64(*b.Micros) / 1e6
		st.Balance = &v
	} else if b.Micros == nil && b.Points != nil && *b.Points >= 0 && *b.Points <= 9007199254.740991 && !math.IsNaN(*b.Points) {
		st.Balance = b.Points
	}
	return st
}

// Response headers are invalidation hints, never wallet snapshots.
func (h *AIHub) invalidateBalance() {
	h.e.Hub.Publish(Event{Type: "cloud.balance"})
}

type cloudResult struct {
	Charged float64
	Type    string
	Body    []byte
}

// cloudCall 发一次请求；记录扣费与余额；401 时清掉令牌。
func (h *AIHub) cloudCall(ctx context.Context, method, path, ctype string, body []byte) (*cloudResult, error) {
	return h.cloudCallH(ctx, method, path, ctype, body, nil)
}

func (h *AIHub) cloudCallH(ctx context.Context, method, path, ctype string, body []byte, headers map[string]string) (*cloudResult, error) {
	if h.e.cloudLocked() {
		return nil, errMCPOnly
	}
	h.mu.Lock()
	base, tok := h.CloudURL, h.CloudTok
	h.mu.Unlock()
	if tok == "" {
		return nil, ErrNeedLogin
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	stream := cutjob.Streaming(ctx)
	if stream != nil && path == gwPrefix+"/task-run" {
		req.Header.Set("Accept", cutjob.StreamType)
	}
	resp, err := h.cloudClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("连不上服务器 %s，请确认后台已经启动、网络正常后再试", base)
	}
	defer resp.Body.Close()
	var out []byte
	if stream != nil && resp.StatusCode == 200 && cutjob.IsStream(resp.Header.Get("Content-Type")) {
		out, err = stream.Receive(resp.Body)
	} else {
		out, err = io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if path != gwPrefix+"/v1/balance" && (resp.Header.Get("X-Huahua-Balance") != "" || path == gwPrefix+"/task-applied" || path == gwPrefix+"/task-confirmations" || path == gwPrefix+"/task-cancel" || path == gwPrefix+"/task-run") {
		h.invalidateBalance()
	}
	if resp.StatusCode == 401 {
		h.mu.Lock()
		if tok != h.CloudTok || base != h.CloudURL {
			h.mu.Unlock()
			return nil, ErrNeedLogin
		}
		h.CloudTok, h.cloudUser = "", nil
		_ = h.saveSessionLocked()
		h.mu.Unlock()
		h.e.Hub.Publish(Event{Type: "cloud.changed"})
		return nil, ErrNeedLogin
	}
	if resp.StatusCode == 404 && path == gwPrefix+"/v1/receipts" {
		return nil, errors.New("后台版本太旧（404），还看不到积分明细。请站长更新后台")
	}
	if resp.StatusCode == 404 && strings.HasPrefix(path, gwPrefix+"/") {
		return nil, errors.New("后台版本太旧，还没有这个功能，积分没有扣。请站长更新后台后再试")
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Code  string `json:"code"`
			Error any    `json:"error"`
		}
		_ = json.Unmarshal(out, &e)
		if path == gwPrefix+"/task-run" || path == gwPrefix+"/task-quotes" {
			if issue := agentFailure(e.Code); issue != nil {
				return nil, issue
			}
		}
		msg := errText(e.Error, resp.StatusCode)
		if resp.StatusCode == 402 {
			return nil, fmt.Errorf("积分不足：%s", msg)
		}
		return nil, &cloudStatusError{Status: resp.StatusCode, Msg: msg}
	}
	charged, _ := strconv.ParseFloat(resp.Header.Get("X-Huahua-Charged"), 64)
	return &cloudResult{Charged: charged, Type: resp.Header.Get("Content-Type"), Body: out}, nil
}

func (h *AIHub) cloudJSON(ctx context.Context, method, path string, in, out any, charged *float64) error {
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	r, err := h.cloudCall(ctx, method, path, "application/json", body)
	if err != nil {
		return err
	}
	if charged != nil {
		*charged += r.Charged
	}
	if out != nil {
		if err := json.Unmarshal(r.Body, out); err != nil {
			return fmt.Errorf("云端返回格式不对：%v", err)
		}
	}
	return nil
}

// cloudChat 调 /v1/chat/completions，返回文本。
func (h *AIHub) cloudChat(ctx context.Context, model, system, user string, charged *float64) (string, error) {
	// Script writing, segmentation and shot matching must not use a title or translation route.
	if model == "" {
		svc := h.cloudService("copywrite")
		if svc == nil {
			return "", errors.New("请先在软件 API 中启用粗剪剧本服务（copywrite）")
		}
		model = svc.ID
	}
	msgs := []map[string]string{}
	if system != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": system})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": user})
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := h.cloudJSON(ctx, http.MethodPost, gwPrefix+"/v1/chat/completions", map[string]any{"model": model, "messages": msgs}, &out, charged); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("没有生成内容")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// cloudTranscribe 上传音频，返回带时间戳的分段。
func (h *AIHub) cloudTranscribe(ctx context.Context, model, file string, durSec float64, lang string, charged *float64) (*transcript, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filepath.Base(file))
	if _, err := io.Copy(fw, f); err != nil {
		return nil, err
	}
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "verbose_json")
	// 同时要句级和词级时间戳：识别字幕用句子，逐字字幕用词（不支持词级的上游会忽略）
	_ = mw.WriteField("timestamp_granularities[]", "segment")
	_ = mw.WriteField("timestamp_granularities[]", "word")
	_ = mw.WriteField("duration", strconv.FormatFloat(durSec, 'f', 2, 64))
	if lang != "" {
		_ = mw.WriteField("language", lang)
	}
	_ = mw.Close()
	r, err := h.cloudCall(ctx, http.MethodPost, gwPrefix+"/v1/audio/transcriptions", mw.FormDataContentType(), buf.Bytes())
	if err != nil {
		return nil, err
	}
	*charged += r.Charged
	var t transcript
	if err := json.Unmarshal(r.Body, &t); err != nil {
		return nil, fmt.Errorf("识别结果格式不对：%v", err)
	}
	return &t, nil
}

type transcript struct {
	Text     string  `json:"text"`
	Duration float64 `json:"duration"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
	Words []struct {
		Word  string  `json:"word"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
	} `json:"words"`
}

func errText(v any, code int) string {
	switch e := v.(type) {
	case string:
		if e != "" {
			return e
		}
	case map[string]any:
		if m, _ := e["message"].(string); m != "" {
			return m
		}
	}
	return fmt.Sprintf("云端返回 %d", code)
}
