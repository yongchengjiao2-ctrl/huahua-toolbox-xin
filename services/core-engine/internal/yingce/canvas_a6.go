package yingce

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

// CanvasA6BaseURL is deliberately fixed. Neither the admin request nor a redirect
// may choose the destination of the shared credential.
const CanvasA6BaseURL = "https://api-a6api.asia/v1"

type CanvasA6Request struct {
	Action    string   `json:"action"`
	APIKey    string   `json:"apiKey"`
	UseStored bool     `json:"useStored"`
	Models    []string `json:"models"`
}

type CanvasA6Model struct {
	ID         string `json:"id"`
	Capability string `json:"capability"`
}

type CanvasA6Result struct {
	ID        string          `json:"channelId,omitempty"`
	Models    []CanvasA6Model `json:"models,omitempty"`
	LatencyMs int64           `json:"latencyMs"`
	Bound     bool            `json:"bound,omitempty"`
	Tested    bool            `json:"tested,omitempty"`
}

var canvasA6ModelID = regexp.MustCompile(`^[\pL\pN][\pL\pN._/@:+\-]{0,159}$`)

func canvasA6Capability(id string) string {
	lower := strings.ToLower(id)
	for _, unsupported := range []string{"embedding", "moderation", "rerank", "whisper", "transcri", "realtime", "suno", "music", "search-preview"} {
		if strings.Contains(lower, unsupported) {
			return ""
		}
	}
	switch {
	case strings.Contains(lower, "dall-e"), strings.Contains(lower, "imagen"), strings.Contains(lower, "nano-banana"), strings.Contains(lower, "midjourney"):
		return "image"
	case strings.Contains(lower, "sora"), strings.Contains(lower, "wan2."), strings.Contains(lower, "hailuo"):
		return "video"
	}
	return normalizeCanvasCapability(id, "")
}

func noRedirectClient(client *http.Client) *http.Client {
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}

func callCanvasA6(ctx context.Context, client *http.Client, base, key, model string, out any) error {
	path := "/models"
	method := http.MethodGet
	var body io.Reader
	if model != "" {
		raw, _ := json.Marshal(map[string]any{
			"model": model, "messages": []map[string]string{{"role": "user", "content": "Reply only with OK."}},
			"stream": false, "max_tokens": 32,
		})
		method, path, body = http.MethodPost, "/chat/completions", bytes.NewReader(raw)
	}
	return requestCanvasA6(ctx, client, base, key, method, path, body, out)
}

var errA6CheckIn = errors.New("请站长先在 A6 完成今天的打卡，或更换不需要打卡的密钥")

// Never copy the upstream message into a response. It may include a token.
func a6NeedsCheckIn(status int, raw []byte) bool {
	if status != http.StatusForbidden {
		return false
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &body)
	msg := body.Error.Message + " " + body.Message
	return strings.Contains(msg, "打卡") && (strings.Contains(msg, "今天") || strings.Contains(msg, "当天") || strings.Contains(msg, "今日"))
}

// openCanvasA6 always binds to the configured A6 host and refuses redirects.
func openCanvasA6(ctx context.Context, client *http.Client, base, key, method, path string, body io.Reader, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, errors.New("无法创建渠道请求")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", accept)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := sharedHTTPClient(client, base).Do(req)
	if err != nil {
		return nil, errors.New("连接模型渠道失败，请检查服务器网络后重试")
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		if a6NeedsCheckIn(resp.StatusCode, raw) {
			return nil, errA6CheckIn
		}
		return nil, errors.New("渠道拒绝了请求，请核对密钥和模型权限")
	case http.StatusTooManyRequests:
		return nil, errors.New("渠道请求过于频繁或额度不足，请检查上游配额")
	default:
		return nil, fmt.Errorf("渠道返回 HTTP %d，请检查渠道状态", resp.StatusCode)
	}
	return resp, nil
}

func requestCanvasA6(ctx context.Context, client *http.Client, base, key, method, path string, body io.Reader, out any) error {
	resp, err := openCanvasA6(ctx, client, base, key, method, path, body, "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(data) > 4<<20 || json.Unmarshal(data, out) != nil {
		return errors.New("渠道返回格式异常，请检查接口状态")
	}
	return nil
}

func canvasA6Models(ctx context.Context, client *http.Client, base, key string) ([]CanvasA6Model, error) {
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := callCanvasA6(ctx, client, base, key, "", &payload); err != nil {
		return nil, err
	}
	var models []CanvasA6Model
	seen := map[string]bool{}
	for _, v := range payload.Data {
		id := strings.TrimSpace(v.ID)
		lk := strings.ToLower(id)
		if !canvasA6ModelID.MatchString(id) || strings.Contains(id, "::") || strings.Contains(id, key) || strings.HasPrefix(lk, "sk-") || seen[lk] {
			continue
		}
		cap := canvasA6Capability(id)
		if cap == "" {
			continue
		}
		models = append(models, CanvasA6Model{ID: id, Capability: cap})
		seen[lk] = true
		if len(models) >= 4096 {
			break
		}
	}
	if len(models) == 0 {
		return nil, errors.New("该密钥没有返回可用模型")
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

// ConfigureCanvasA6 verifies the current upstream inventory again on save. Only a
// successful bind updates the encrypted system channel. No response includes a key.
func (cs *ChannelStore) ConfigureCanvasA6(ctx context.Context, actor string, admin bool, req CanvasA6Request) (CanvasA6Result, error) {
	return cs.configureShared(ctx, actor, admin, SharedChannelRequest{CanvasA6Request: req, BaseURL: CanvasA6BaseURL}, true)
}

func (cs *ChannelStore) ConfigureSharedChannel(ctx context.Context, actor string, admin bool, req SharedChannelRequest) (CanvasA6Result, error) {
	return cs.configureShared(ctx, actor, admin, req, false)
}

func (cs *ChannelStore) configureShared(ctx context.Context, actor string, admin bool, req SharedChannelRequest, legacy bool) (CanvasA6Result, error) {
	var result CanvasA6Result
	if !admin || strings.TrimSpace(actor) == "" {
		return result, ErrChannelForbidden
	}
	if req.Action != "check" && req.Action != "bind" && req.Action != "test" && req.Action != "stream" {
		return result, errors.New("请选择校验、试用或绑定")
	}
	if req.UseStored && req.APIKey != "" || req.SourceID != "" && (req.ID != "" || !req.UseStored) {
		return result, errors.New("请选择一种密钥来源")
	}
	base, err := sharedChannelBase(req.BaseURL)
	if err != nil {
		return result, err
	}
	cs.mu.RLock()
	client := cs.httpClient
	var prev, src ChannelRecord
	if legacy {
		for _, record := range cs.channels {
			if record.CanvasA6 && !record.Additional && record.Scope == ScopeSystem && record.BaseURL == CanvasA6BaseURL {
				prev = *record
				break
			}
		}
	} else if old := cs.channels[req.ID]; req.ID != "" && old != nil && old.CanvasA6 && old.Scope == ScopeSystem {
		prev = *old
	}
	src = prev
	if req.SourceID != "" {
		if old := cs.channels[req.SourceID]; old != nil && old.CanvasA6 && old.Scope == ScopeSystem {
			src = *old
		}
	}
	cs.mu.RUnlock()
	if !legacy && (prev.ID != req.ID || req.SourceID != "" && src.ID != req.SourceID || req.Version != src.Version) {
		return result, errSharedChanged
	}
	if req.UseStored {
		if src.ID == "" || src.BaseURL != base {
			return result, errors.New("仅同一接口地址可复用已存密钥，变更地址请重新填写密钥")
		}
		secrets, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+src.ID, src.CipherText)
		if err != nil {
			return result, errors.New("无法读取原有密钥，请重新绑定")
		}
		req.APIKey = secrets["apiKey"]
	}
	key := CleanAPIKey(req.APIKey)
	if len(key) < 8 || len(key) > 4096 || strings.ContainsAny(key, " \r\n\t") {
		return result, errors.New("请填写有效的 API 密钥")
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	models, err := canvasA6Models(ctx, client, base, key)
	if err != nil {
		return result, err
	}
	result.LatencyMs = time.Since(started).Milliseconds()
	if req.Action == "check" {
		result.Models = models
		return result, nil
	}
	if len(req.Models) == 0 || len(req.Models) > 128 {
		return result, errors.New("请选择 1 到 128 个模型")
	}
	available := map[string]string{}
	for _, m := range models {
		available[m.ID] = m.Capability
	}
	var caps []Capability
	seen := map[string]bool{}
	for _, id := range req.Models {
		cap, ok := available[id]
		if !ok {
			return result, errors.New("所选模型不可用，请重新校验后选择")
		}
		if !seen[cap] {
			caps = append(caps, Capability(cap))
			seen[cap] = true
		}
	}
	if req.Action == "test" || req.Action == "stream" {
		if len(req.Models) != 1 || !seen["text"] {
			return result, errors.New("请选择一个文本模型试用")
		}
		if req.Action == "stream" {
			_, err := streamSharedModel(ctx, client, base, key, req.Models[0], "Return only OK.", "Check streaming output.", nil)
			if err != nil {
				return result, err
			}
			result.Tested = true
			result.LatencyMs = time.Since(started).Milliseconds()
			return result, nil
		}
		var response struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := callCanvasA6(ctx, client, base, key, req.Models[0], &response); err != nil {
			return result, err
		}
		if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
			return result, errors.New("模型没有返回有效文本，请改选模型重试")
		}
		result.Tested = true
		result.LatencyMs = time.Since(started).Milliseconds()
		return result, nil
	}
	name := strings.TrimSpace(req.Name)
	if legacy {
		name = prev.Name
		if name == "" {
			name = "A6 API · 花花画布"
		}
	}
	if name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n\t") || strings.Contains(name, key) || strings.Contains(base, key) {
		return result, errors.New("请填写 1 到 80 字的渠道名称，名称和地址不能包含密钥")
	}
	enabled := prev.ID == "" || prev.Enabled
	additional := prev.Additional || !legacy && (prev.ID == "" || base != CanvasA6BaseURL)
	local := false
	view, err := cs.SaveChannel(actor, true, SaveChannelInput{
		ID: prev.ID, Scope: ScopeSystem, Name: name, ProviderID: "*", BaseURL: base, ExecutionMode: "upstream",
		DefaultModel: req.Models[0], Models: req.Models, Capabilities: caps, Enabled: enabled, AllowLocalEndpoint: &local,
		additional: additional, copySourceID: req.SourceID, copyVersion: src.Version,
		Credentials: map[string]string{"apiKey": key}, modelsSet: true, canvasA6: true, expectedVersion: prev.Version,
	})
	if err != nil {
		return result, errors.New("未能保存共享渠道，请刷新后重试")
	}
	result.ID = view.ID
	result.Bound = true
	return result, nil
}

func (cs *ChannelStore) hasCanvasA6() bool {
	if cs == nil {
		return false
	}
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for _, rec := range cs.channels {
		if rec.CanvasA6 && rec.Scope == ScopeSystem {
			return true
		}
	}
	return false
}

func canvasA6Provider(model string, cap Capability, ps *PricingStore) (string, error) {
	if canvasA6Capability(model) != string(cap) {
		return "", errors.New("所选模型不支持当前画布节点")
	}
	if ps != nil {
		for _, key := range ps.GetConfig().CanvasDelisted {
			if strings.EqualFold(strings.TrimSpace(key), model) {
				return "", errors.New("模型已下架，请刷新画布后重新选择")
			}
		}
	}
	switch cap {
	case CapabilityText:
		return "a6api-chat", nil
	case CapabilityImage:
		return "a6api-image", nil
	case CapabilityVideo:
		if strings.Contains(strings.ToLower(model), "seedance") {
			return "a6api-seedance-video", nil
		}
		return "xai-video", nil
	case CapabilityAudio:
		return "openai-audio", nil
	}
	return "", errors.New("不支持该模型类型")
}

// HTTP 200 can still contain an upstream error (including an echoed API key).
// Only settle successful completions, and never relay raw error payloads.
type a6ChatPart struct {
	Content  any               `json:"content"`
	Tools    []json.RawMessage `json:"tool_calls"`
	Function any               `json:"function_call"`
	Refusal  string            `json:"refusal"`
}

func validA6Chat(raw []byte, key string, stream bool) (bool, bool) {
	if len(key) == 0 || bytes.Contains(raw, []byte(key)) {
		return false, false
	}
	var body struct {
		Error   any `json:"error"`
		Choices []struct {
			Message a6ChatPart `json:"message"`
			Delta   a6ChatPart `json:"delta"`
		} `json:"choices"`
		Usage any `json:"usage"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Error != nil {
		return false, false
	}
	for _, choice := range body.Choices {
		part := choice.Message
		if stream {
			part = choice.Delta
		}
		if part.Content != nil && part.Content != "" || len(part.Tools) != 0 || part.Function != nil || part.Refusal != "" {
			return true, true
		}
	}
	return stream && (len(body.Choices) > 0 || body.Usage != nil), false
}

// Only pass complete, validated data frames. A split error body must never leak
// into the client or settle a reservation as a successful completion.
func streamCanvasA6(w http.ResponseWriter, r io.Reader, key string) (started, complete bool) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	flusher, _ := w.(http.Flusher)
	hasOutput := false
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 || line[0] == ':' || bytes.HasPrefix(line, []byte("event:")) {
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			return started, false
		}
		frame := bytes.TrimSpace(line[5:])
		done := bytes.Equal(frame, []byte("[DONE]"))
		if !done {
			ok, output := validA6Chat(frame, key, true)
			if !ok {
				return started, false
			}
			hasOutput = hasOutput || output
		} else if !hasOutput {
			return started, false
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", frame); err != nil {
			return started, false
		}
		if flusher != nil {
			flusher.Flush()
		}
		if done {
			return true, true
		}
	}
	return started, false
}
