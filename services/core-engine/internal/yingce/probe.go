package yingce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ProbeChannelRequest configures a real lightweight connectivity & model-discovery probe.
type ProbeChannelRequest struct {
	ChannelID          string            `json:"channelId,omitempty"`
	ProviderID         string            `json:"providerId,omitempty"`
	Protocol           string            `json:"protocol,omitempty"`
	BaseURL            string            `json:"baseUrl,omitempty"`
	APIKey             string            `json:"apiKey,omitempty"`
	SecretKey          string            `json:"secretKey,omitempty"`
	Credentials        map[string]string `json:"credentials,omitempty"`
	Model              string            `json:"model,omitempty"`
	AllowLocalEndpoint *bool             `json:"allowLocalEndpoint,omitempty"`
	TimeoutSeconds     int               `json:"timeoutSeconds,omitempty"`
}

func (r *ProbeChannelRequest) UnmarshalJSON(data []byte) error {
	type alias ProbeChannelRequest
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*r = ProbeChannelRequest(a)

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err == nil {
		if r.BaseURL == "" {
			r.BaseURL = firstNonEmptyStr(raw, "endpoint", "url", "apiBase", "api_base")
		}
		if r.ProviderID == "" {
			r.ProviderID = firstNonEmptyStr(raw, "provider", "protocol", "provider_id")
		}
		if r.Protocol == "" {
			r.Protocol = firstNonEmptyStr(raw, "apiFormat", "api_format")
		}
		if r.Model == "" {
			r.Model = firstNonEmptyStr(raw, "defaultModel", "selectedModel", "modelId")
		}
		if r.ChannelID == "" {
			r.ChannelID = firstNonEmptyStr(raw, "id", "selectedChannelId")
		}
		if r.APIKey == "" {
			r.APIKey = firstNonEmptyStr(raw, "api_key", "key", "token")
		}
		if r.SecretKey == "" {
			r.SecretKey = firstNonEmptyStr(raw, "secret_key", "secret")
		}
	}
	return nil
}

// ProbeChannelResult reports live connectivity, latency, discovered upstream models, and structured diagnostics.
type ProbeChannelResult struct {
	Connected        bool                 `json:"connected"`
	LatencyMs        int64                `json:"latencyMs"`
	ResolvedURL      string               `json:"resolvedUrl"`
	HTTPStatus       int                  `json:"httpStatus"`
	ProbeMethod      string               `json:"probeMethod,omitempty"` // models_list | minimal_chat | local_synth
	Protocol         string               `json:"protocol,omitempty"`
	DiscoveredModels []string             `json:"discoveredModels,omitempty"`
	ModelMatched     *bool                `json:"modelMatched,omitempty"`
	Diagnostic       ConnectionDiagnostic `json:"diagnostic"`
}

// ProbeChannel performs a real lightweight upstream connectivity check against a model provider or relay.
// Step 1: GET /models (or protocol-specific model listing endpoint) to verify auth and discover live models.
// Step 2: If /models returns 404/405/501 (common on relay gateways), automatically fall back to a 1-token minimal probe.
func ProbeChannel(ctx context.Context, httpClient *http.Client, registry *Registry, req ProbeChannelRequest) ProbeChannelResult {
	started := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := 20 * time.Second
	if req.TimeoutSeconds > 0 && req.TimeoutSeconds <= 60 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := httpClient
	if client == nil {
		client = NewResilientHTTPClient(timeout)
	}

	// Merge credentials from top-level fields and Credentials map
	creds := make(map[string]string)
	for k, v := range req.Credentials {
		if clean := SanitizeInputText(v); clean != "" {
			creds[k] = clean
		}
	}
	if clean := CleanAPIKey(req.APIKey); clean != "" {
		creds["apiKey"] = clean
	} else if existing, ok := creds["apiKey"]; ok {
		creds["apiKey"] = CleanAPIKey(existing)
	}
	if clean := SanitizeInputText(req.SecretKey); clean != "" {
		creds["secretKey"] = clean
	}

	// Resolve optional ManifestProvider from registry
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = strings.TrimSpace(req.Protocol)
	}
	var prov *ManifestProvider
	if registry != nil && providerID != "" && providerID != "*" {
		if desc, ok := registry.FindProvider(providerID); ok {
			cp := desc.Provider
			prov = &cp
			providerID = cp.ID
		}
	}

	rawBase := SanitizeInputText(req.BaseURL)
	if rawBase == "" && prov != nil {
		rawBase = prov.BaseURL
	}
	if strings.HasPrefix(strings.ToLower(rawBase), "local://") {
		lat := time.Since(started).Milliseconds()
		return ProbeChannelResult{
			Connected:   true,
			LatencyMs:   lat,
			ResolvedURL: rawBase,
			HTTPStatus:  http.StatusOK,
			ProbeMethod: "local_synth",
			Protocol:    "local_synth",
			Diagnostic: ConnectionDiagnostic{
				Stage:          "ok",
				ResolvedURL:    rawBase,
				HTTPStatus:     http.StatusOK,
				ActionableHint: "当前为内置本地多模态演练算力通道，离线可用",
				LatencyMs:      lat,
			},
		}
	}

	normBase, err := NormalizeBaseURL(rawBase)
	if err != nil {
		return failedProbeResult(started, rawBase, "", ConnectionDiagnostic{
			Stage:           "bad_request",
			ResolvedURL:     rawBase,
			UpstreamMessage: err.Error(),
			ActionableHint:  "请填写合法的 API BaseURL（例如 https://api.openai.com 或您的中转站域名）",
		})
	}

	allowLocal := true
	if req.AllowLocalEndpoint != nil {
		allowLocal = *req.AllowLocalEndpoint
	}
	if err := ValidateEndpointURL(normBase, allowLocal); err != nil {
		return failedProbeResult(started, normBase, "", ConnectionDiagnostic{
			Stage:           "ssrf",
			ResolvedURL:     normBase,
			UpstreamMessage: err.Error(),
			ActionableHint:  err.Error(),
		})
	}

	family := detectProbeProtocolFamily(prov, providerID, req.Protocol, normBase)
	authProv := buildProbeAuthProvider(prov, family)

	// Stage 1: Try lightweight model listing endpoint (GET /v1/models, /v1beta/models, or /api/tags)
	modelsURL, err := deriveModelsProbeURL(normBase, family)
	if err == nil {
		s1Start := time.Now()
		httpReq, rErr := http.NewRequestWithContext(probeCtx, http.MethodGet, modelsURL, nil)
		if rErr == nil {
			httpReq.Header.Set("Accept", "application/json")
			if aErr := ApplyProviderAuth(httpReq, authProv, creds); aErr != nil {
				return failedProbeResult(started, modelsURL, family, ConnectionDiagnostic{
					Stage:           "auth",
					ResolvedURL:     modelsURL,
					UpstreamMessage: aErr.Error(),
					ActionableHint:  "请检查渠道认证凭据是否完整（部分云厂商需要同时提供 AccessKey 与 SecretKey）",
				})
			}

			resp, doErr := client.Do(httpReq)
			s1Lat := time.Since(s1Start).Milliseconds()
			if doErr != nil {
				diag := DiagnoseNetworkError(modelsURL, doErr, s1Lat)
				return failedProbeResult(started, modelsURL, family, diag)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			_ = resp.Body.Close()

			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if isLikelyJSONBody(body, resp.Header.Get("Content-Type")) {
					models := extractDiscoveredModels(body)
					totalLat := time.Since(started).Milliseconds()
					res := ProbeChannelResult{
						Connected:        true,
						LatencyMs:        totalLat,
						ResolvedURL:      modelsURL,
						HTTPStatus:       resp.StatusCode,
						ProbeMethod:      "models_list",
						Protocol:         family,
						DiscoveredModels: models,
						Diagnostic: ConnectionDiagnostic{
							Stage:          "ok",
							ResolvedURL:    modelsURL,
							HTTPStatus:     resp.StatusCode,
							ActionableHint: fmt.Sprintf("连接成功！共发现 %d 个可用模型", len(models)),
							LatencyMs:      totalLat,
						},
					}
					if targetModel := strings.TrimSpace(req.Model); targetModel != "" && len(models) > 0 {
						matched := false
						for _, m := range models {
							if strings.EqualFold(m, targetModel) {
								matched = true
								break
							}
						}
						res.ModelMatched = &matched
						if !matched {
							res.Diagnostic.ActionableHint = fmt.Sprintf("渠道连通成功（发现 %d 个模型），但未在列表中找到 %q，建议从已发现模型列表中选择", len(models), targetModel)
						}
					}
					return res
				}
				// 200 HTML page or non-JSON -> likely hit a web homepage; try minimal endpoint probe before concluding parse error
			} else if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusNotImplemented {
				// Definitive 401/403/402/429/5xx -> report immediately without wasting tokens
				diag := DiagnoseHTTPStatus(modelsURL, resp.StatusCode, body, s1Lat)
				return failedProbeResult(started, modelsURL, family, diag)
			}
		}
	}

	// Stage 2: Fallback minimal 1-token chat / generateContent health probe when /models is 404/405/501 or HTML
	probeModel := strings.TrimSpace(req.Model)
	if probeModel == "" {
		probeModel = defaultProbeModelForFamily(family, providerID)
	}
	probeURL, payload, extraHeaders, err := buildMinimalProbeRequest(normBase, family, probeModel)
	if err != nil {
		return failedProbeResult(started, normBase, family, ConnectionDiagnostic{
			Stage:           "bad_request",
			ResolvedURL:     normBase,
			UpstreamMessage: err.Error(),
			ActionableHint:  "无法构造探针请求，请检查 BaseURL 格式",
		})
	}

	s2Start := time.Now()
	httpReq, err := http.NewRequestWithContext(probeCtx, http.MethodPost, probeURL, bytes.NewReader(payload))
	if err != nil {
		return failedProbeResult(started, probeURL, family, ConnectionDiagnostic{
			Stage:           "bad_request",
			ResolvedURL:     probeURL,
			UpstreamMessage: err.Error(),
		})
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range extraHeaders {
		httpReq.Header.Set(k, v)
	}
	if aErr := ApplyProviderAuth(httpReq, authProv, creds); aErr != nil {
		return failedProbeResult(started, probeURL, family, ConnectionDiagnostic{
			Stage:           "auth",
			ResolvedURL:     probeURL,
			UpstreamMessage: aErr.Error(),
			ActionableHint:  "渠道鉴权参数不完整，请核对 API Key / Secret Key",
		})
	}

	resp, doErr := client.Do(httpReq)
	s2Lat := time.Since(s2Start).Milliseconds()
	if doErr != nil {
		diag := DiagnoseNetworkError(probeURL, doErr, s2Lat)
		return failedProbeResult(started, probeURL, family, diag)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()

	totalLat := time.Since(started).Milliseconds()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if !isLikelyJSONBody(body, resp.Header.Get("Content-Type")) && !isSSEBody(body) {
			code, msg := ExtractUpstreamErrorDetails(body)
			return failedProbeResult(started, probeURL, family, ConnectionDiagnostic{
				Stage:           "parse",
				ResolvedURL:     probeURL,
				HTTPStatus:      resp.StatusCode,
				UpstreamCode:    code,
				UpstreamMessage: defaultStr(msg, "上游返回非 JSON 响应"),
				ActionableHint:  "目标地址返回了网页 HTML 或非 JSON 内容，请确认 BaseURL 指向的是 API 接口地址而非官网首页",
				LatencyMs:       totalLat,
			})
		}
		var discovered []string
		if probeModel != "" {
			discovered = []string{probeModel}
		}
		matched := true
		return ProbeChannelResult{
			Connected:        true,
			LatencyMs:        totalLat,
			ResolvedURL:      probeURL,
			HTTPStatus:       resp.StatusCode,
			ProbeMethod:      "minimal_chat",
			Protocol:         family,
			DiscoveredModels: discovered,
			ModelMatched:     &matched,
			Diagnostic: ConnectionDiagnostic{
				Stage:          "ok",
				ResolvedURL:    probeURL,
				HTTPStatus:     resp.StatusCode,
				ActionableHint: fmt.Sprintf("最小探针探测成功（%dms），API 密钥与接口路径验证通过", totalLat),
				LatencyMs:      totalLat,
			},
		}
	}

	diag := DiagnoseHTTPStatus(probeURL, resp.StatusCode, body, totalLat)
	return failedProbeResult(started, probeURL, family, diag)
}

func failedProbeResult(started time.Time, resolvedURL, family string, diag ConnectionDiagnostic) ProbeChannelResult {
	lat := time.Since(started).Milliseconds()
	if diag.LatencyMs == 0 {
		diag.LatencyMs = lat
	}
	if diag.ResolvedURL == "" {
		diag.ResolvedURL = resolvedURL
	}
	return ProbeChannelResult{
		Connected:   false,
		LatencyMs:   lat,
		ResolvedURL: diag.ResolvedURL,
		HTTPStatus:  diag.HTTPStatus,
		Protocol:    family,
		Diagnostic:  diag,
	}
}

func detectProbeProtocolFamily(prov *ManifestProvider, providerID, protocol, baseURL string) string {
	if prov != nil {
		switch strings.ToLower(strings.TrimSpace(prov.Auth.Type)) {
		case "anthropic":
			return "anthropic"
		case "google-api-key", "gemini":
			return "gemini"
		}
	}
	combined := strings.ToLower(strings.TrimSpace(providerID + " " + protocol + " " + baseURL))
	switch {
	case strings.Contains(combined, "anthropic") || strings.Contains(combined, "claude"):
		return "anthropic"
	case strings.Contains(combined, "gemini") || strings.Contains(combined, "generativelanguage.googleapis.com"):
		return "gemini"
	case strings.Contains(combined, "ollama"):
		return "ollama"
	default:
		return "openai"
	}
}

func buildProbeAuthProvider(prov *ManifestProvider, family string) *ManifestProvider {
	if prov != nil {
		return prov
	}
	auth := ManifestAuth{Type: "bearer", Field: "apiKey"}
	switch family {
	case "anthropic":
		auth.Type = "anthropic"
	case "gemini":
		auth.Type = "google-api-key"
	}
	return &ManifestProvider{
		ID:   family,
		Auth: auth,
	}
}

// stripKnownActionTail removes pasted action endpoints (like /chat/completions or /messages)
// so /models probing resolves to the right API root even when users pasted a full endpoint URL.
func stripKnownActionTail(normBase string) string {
	u, err := url.Parse(normBase)
	if err != nil {
		return normBase
	}
	actionTails := []string{
		"/chat/completions",
		"/completions",
		"/responses",
		"/messages",
		"/images/generations",
		"/images/edits",
		"/audio/speech",
		"/videos/generations",
		"/videos",
		"/models",
	}
	p := strings.TrimRight(u.Path, "/")
	lp := strings.ToLower(p)
	for _, tail := range actionTails {
		if strings.HasSuffix(lp, tail) {
			u.Path = strings.TrimRight(p[:len(p)-len(tail)], "/")
			u.RawPath = ""
			return strings.TrimRight(u.String(), "/")
		}
	}
	return normBase
}

func deriveModelsProbeURL(normBase, family string) (string, error) {
	rootBase := stripKnownActionTail(normBase)
	switch family {
	case "gemini":
		return NormalizeEndpointURL(rootBase, "/v1beta/models", false)
	case "ollama":
		return NormalizeEndpointURL(rootBase, "/v1/models", false)
	case "anthropic":
		return NormalizeEndpointURL(rootBase, "/v1/models", false)
	default:
		return NormalizeEndpointURL(rootBase, "/v1/models", false)
	}
}

func defaultProbeModelForFamily(family, providerID string) string {
	switch family {
	case "anthropic":
		return "claude-sonnet-4-20250514"
	case "gemini":
		return "gemini-2.0-flash"
	case "ollama":
		return "llama3"
	default:
		lp := strings.ToLower(providerID)
		switch {
		case strings.Contains(lp, "deepseek"):
			return "deepseek-chat"
		case strings.Contains(lp, "zhipu") || strings.Contains(lp, "glm"):
			return "glm-4-flash"
		case strings.Contains(lp, "kimi"):
			return "moonshot-v1-8k"
		default:
			return "gpt-4o-mini"
		}
	}
}

func buildMinimalProbeRequest(normBase, family, model string) (string, []byte, map[string]string, error) {
	switch family {
	case "anthropic":
		target, err := NormalizeEndpointURL(normBase, "/v1/messages", false)
		if err != nil {
			return "", nil, nil, err
		}
		raw, _ := json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 1,
			"messages":   []map[string]any{{"role": "user", "content": "hi"}},
		})
		return target, raw, map[string]string{"anthropic-version": "2023-06-01"}, nil

	case "gemini":
		escaped := strings.ReplaceAll(url.PathEscape(model), "%2F", "/")
		target, err := NormalizeEndpointURL(normBase, "/v1beta/models/"+escaped+":generateContent", false)
		if err != nil {
			return "", nil, nil, err
		}
		raw, _ := json.Marshal(map[string]any{
			"contents": []map[string]any{
				{"role": "user", "parts": []map[string]any{{"text": "hi"}}},
			},
			"generationConfig": map[string]any{"maxOutputTokens": 1},
		})
		return target, raw, nil, nil

	default:
		target, err := NormalizeEndpointURL(normBase, "/v1/chat/completions", false)
		if err != nil {
			return "", nil, nil, err
		}
		raw, _ := json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 1,
			"messages":   []map[string]any{{"role": "user", "content": "hi"}},
		})
		return target, raw, nil, nil
	}
}

func isLikelyJSONBody(body []byte, contentType string) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return false
	}
	if json.Valid(trimmed) {
		return true
	}
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "json") && (trimmed[0] == '{' || trimmed[0] == '[')
}

func isSSEBody(body []byte) bool {
	s := strings.TrimSpace(string(body))
	return strings.HasPrefix(s, "data:") || strings.Contains(s, "\ndata:")
}

// extractDiscoveredModels extracts sorted unique model IDs from OpenAI, Anthropic, Gemini, Ollama, or relay /models payloads.
func extractDiscoveredModels(raw []byte) []string {
	var parsed any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return nil
	}
	seen := make(map[string]bool)
	addModel := func(id string) {
		id = strings.TrimSpace(id)
		id = strings.TrimPrefix(id, "models/")
		if id != "" && !seen[id] {
			seen[id] = true
		}
	}

	collectList := func(v any) {
		arr, ok := v.([]any)
		if !ok {
			return
		}
		for _, item := range arr {
			switch tv := item.(type) {
			case string:
				addModel(tv)
			case map[string]any:
				for _, k := range []string{"id", "model", "name", "model_id", "modelId"} {
					if s, ok := tv[k].(string); ok && strings.TrimSpace(s) != "" {
						addModel(s)
						break
					}
				}
			}
		}
	}

	switch root := parsed.(type) {
	case []any:
		collectList(root)
	case map[string]any:
		collectList(root["data"])
		collectList(root["models"])
		if outObj, ok := root["output"].(map[string]any); ok {
			collectList(outObj["models"])
			collectList(outObj["data"])
		}
		if dataObj, ok := root["data"].(map[string]any); ok {
			collectList(dataObj["models"])
			collectList(dataObj["items"])
			collectList(dataObj["list"])
		}
	}

	out := make([]string, 0, len(seen))
	for m := range seen {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

func firstNonEmptyStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}
