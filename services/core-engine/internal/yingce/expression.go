package yingce

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type MediaInput struct {
	URL      string `json:"url,omitempty"`
	DataURL  string `json:"dataUrl,omitempty"`
	Role     string `json:"role,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
	Name     string `json:"name,omitempty"`
	Order    int    `json:"order,omitempty"`
}

type GenerationRequest struct {
	Capability      Capability                `json:"capability"`
	Model           string                    `json:"model"`
	Prompt          string                    `json:"prompt"`
	Instructions    string                    `json:"instructions,omitempty"`
	Messages        []ChatMessage             `json:"messages,omitempty"`
	Operation       string                    `json:"operation,omitempty"`
	Images          []MediaInput              `json:"images,omitempty"`
	Videos          []MediaInput              `json:"videos,omitempty"`
	Audios          []MediaInput              `json:"audios,omitempty"`
	Duration        int                       `json:"duration,omitempty"`
	AspectRatio     string                    `json:"aspectRatio,omitempty"`
	Resolution      string                    `json:"resolution,omitempty"`
	Quality         string                    `json:"quality,omitempty"`
	ImageCount      int                       `json:"imageCount,omitempty"`
	GenerateAudio   bool                      `json:"generateAudio,omitempty"`
	Watermark       bool                      `json:"watermark,omitempty"`
	ProviderOptions map[string]map[string]any `json:"providerOptions,omitempty"`
	Extra           map[string]any            `json:"extra,omitempty"`
}

type ParsedUpstreamResult struct {
	TaskID      string   `json:"taskId,omitempty"`
	Status      string   `json:"status"` // pending | processing | succeeded | failed
	Text        string   `json:"text,omitempty"`
	MediaURLs   []string `json:"mediaUrls,omitempty"`
	DataURLs    []string `json:"dataUrls,omitempty"`
	BinaryBytes []byte   `json:"-"`
	BinaryMIME  string   `json:"binaryMime,omitempty"`
	Message     string   `json:"message,omitempty"`
}

func requestEnvMap(req GenerationRequest) map[string]any {
	toMediaSlice := func(items []MediaInput, kind string) []any {
		out := make([]any, 0, len(items))
		for i, m := range items {
			val := m.URL
			srcType := "url"
			if val == "" {
				val = m.DataURL
				srcType = "data"
			}
			if val == "" {
				srcType = "unknown"
			}
			order := m.Order
			if order == 0 {
				order = i + 1
			}
			out = append(out, map[string]any{
				"url":      m.URL,
				"dataUrl":  m.DataURL,
				"value":    val,
				"kind":     kind,
				"role":     m.Role,
				"mimeType": m.MIMEType,
				"name":     m.Name,
				"order":    order,
				"source": map[string]any{
					"type":     srcType,
					"value":    val,
					"mimeType": m.MIMEType,
				},
			})
		}
		return out
	}

	var messages []any
	hasSystem := false
	for _, m := range req.Messages {
		if strings.EqualFold(strings.TrimSpace(m.Role), "system") {
			hasSystem = true
			break
		}
	}
	if strings.TrimSpace(req.Instructions) != "" && !hasSystem {
		messages = append(messages, map[string]any{
			"role":    "system",
			"content": req.Instructions,
		})
	}
	for _, m := range req.Messages {
		if strings.TrimSpace(m.Role) != "" && m.Content != nil {
			messages = append(messages, map[string]any{
				"role":    m.Role,
				"content": m.Content,
			})
		}
	}
	if strings.TrimSpace(req.Prompt) != "" {
		messages = append(messages, map[string]any{
			"role":    "user",
			"content": req.Prompt,
		})
	}

	provOpts := make(map[string]any)
	for k, v := range req.ProviderOptions {
		m := make(map[string]any, len(v))
		for ik, iv := range v {
			m[ik] = iv
		}
		provOpts[k] = m
	}
	extra := make(map[string]any)
	for k, v := range req.Extra {
		extra[k] = v
	}

	imgList := toMediaSlice(req.Images, "image")
	vidList := toMediaSlice(req.Videos, "video")
	audList := toMediaSlice(req.Audios, "audio")
	allInputs := make([]any, 0, len(imgList)+len(vidList)+len(audList))
	allInputs = append(allInputs, imgList...)
	allInputs = append(allInputs, vidList...)
	allInputs = append(allInputs, audList...)

	return map[string]any{
		"capability":    string(req.Capability),
		"model":         req.Model,
		"prompt":        req.Prompt,
		"instructions":  req.Instructions,
		"operation":     req.Operation,
		"messages":      messages,
		"inputs":        allInputs,
		"images":        imgList,
		"videos":        vidList,
		"audios":        audList,
		"duration":      req.Duration,
		"aspectRatio":   req.AspectRatio,
		"resolution":    req.Resolution,
		"quality":       req.Quality,
		"imageCount":    req.ImageCount,
		"generateAudio": req.GenerateAudio,
		"watermark":     req.Watermark,
		"output": map[string]any{
			"count":         req.ImageCount,
			"duration":      req.Duration,
			"aspectRatio":   req.AspectRatio,
			"resolution":    req.Resolution,
			"quality":       req.Quality,
			"generateAudio": req.GenerateAudio,
			"watermark":     req.Watermark,
		},
		"providerOptions": provOpts,
		"extra":           extra,
	}
}

// ValidateRequest executes all declarative validations defined in yingce.plugin/v2 provider.
func ValidateRequest(prov *ManifestProvider, req GenerationRequest) error {
	if prov == nil || len(prov.Validations) == 0 {
		return nil
	}
	env := map[string]any{"request": requestEnvMap(req)}
	for _, v := range prov.Validations {
		res, err := evaluateExpr(v.Assert, env)
		if err != nil {
			return err
		}
		if !exprTruthy(res) {
			if strings.TrimSpace(v.Message) != "" {
				return errors.New(v.Message)
			}
			return errors.New("请求参数未通过插件校验规则")
		}
	}
	return nil
}

// BuildUpstreamHTTPRequest constructs an authenticated *http.Request from a yingce.plugin/v2 ManifestOperation.
func BuildUpstreamHTTPRequest(ctx context.Context, prov *ManifestProvider, op ManifestOperation, baseURL string, creds map[string]string, req GenerationRequest, taskID string) (*http.Request, error) {
	env := map[string]any{
		"request": requestEnvMap(req),
		"taskId":  taskID,
	}

	pathTemplate := any(op.Path)
	if op.PathTemplate != nil {
		pathTemplate = op.PathTemplate
	}
	evalPath, err := evaluateExpr(pathTemplate, env)
	if err != nil {
		return nil, fmt.Errorf("求值请求路径失败: %w", err)
	}
	relPath := exprString(evalPath)
	relPath = strings.ReplaceAll(relPath, "{{taskId}}", url.PathEscape(taskID))
	escapedModel := strings.ReplaceAll(url.PathEscape(req.Model), "%2F", "/")
	relPath = strings.ReplaceAll(relPath, "{{model}}", escapedModel)
	relPath = interpolateDoubleBraces(relPath, env)
	if relPath == "" {
		relPath = "/"
	}

	targetURL, err := NormalizeEndpointURL(baseURL, relPath, op.OriginPath)
	if err != nil {
		return nil, err
	}

	parsedURL, err := url.Parse(targetURL)
	if err != nil {
		return nil, err
	}
	q := parsedURL.Query()
	for k, tmpl := range op.Query {
		v, err := evaluateExpr(tmpl, env)
		if err != nil {
			return nil, err
		}
		for _, item := range exprArray(v) {
			if s := strings.TrimSpace(exprString(item)); s != "" {
				q.Add(k, s)
			}
		}
	}
	parsedURL.RawQuery = q.Encode()

	contentType := strings.TrimSpace(op.ContentType)
	if op.ContentTypeTemplate != nil {
		if ctVal, err := evaluateExpr(op.ContentTypeTemplate, env); err == nil && exprString(ctVal) != "" {
			contentType = exprString(ctVal)
		}
	}
	if contentType == "" {
		contentType = "application/json"
	}

	method := strings.ToUpper(strings.TrimSpace(op.Method))
	if method == "" {
		method = http.MethodPost
	}

	var bodyBytes []byte
	if method != http.MethodGet && method != http.MethodHead {
		var evalBody any
		if op.Body != nil {
			evalBody, err = evaluateExpr(op.Body, env)
			if err != nil {
				return nil, fmt.Errorf("求值请求体失败: %w", err)
			}
		} else if len(op.Fields) > 0 {
			legacy := make(map[string]any, len(op.Fields))
			for fk, fe := range op.Fields {
				val := lookupDotPath(env, strings.TrimSpace(fe))
				if val != nil && !exprEmpty(val) {
					setNestedMapKey(legacy, fk, val)
				}
			}
			evalBody = legacy
		}
		if strings.EqualFold(contentType, "multipart/form-data") {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			if m, ok := evalBody.(map[string]any); ok {
				keys := make([]string, 0, len(m))
				for k := range m {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					s := exprString(m[k])
					if s != "" {
						_ = mw.WriteField(k, s)
					}
				}
			}
			for _, fp := range op.Files {
				srcVal, err := evaluateExpr(fp.Source, env)
				if err != nil || srcVal == nil {
					continue
				}
				rawBytes, fn := extractMediaPartBytes(srcVal, exprString(fp.Filename))
				if len(rawBytes) > 0 {
					part, pErr := mw.CreateFormFile(fp.Name, fn)
					if pErr == nil {
						_, _ = part.Write(rawBytes)
					}
				}
			}
			_ = mw.Close()
			contentType = mw.FormDataContentType()
			bodyBytes = buf.Bytes()
		} else if evalBody != nil {
			rawJSON, err := json.Marshal(evalBody)
			if err != nil {
				return nil, err
			}
			bodyBytes = rawJSON
		}
	}

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	if len(bodyBytes) > 0 {
		captured := append([]byte(nil), bodyBytes...)
		httpReq.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(captured)), nil
		}
		if contentType != "" {
			httpReq.Header.Set("Content-Type", contentType)
		}
	}
	for k, tmpl := range op.Headers {
		if v, err := evaluateExpr(tmpl, env); err == nil {
			if s := strings.TrimSpace(exprString(v)); s != "" {
				httpReq.Header.Set(k, s)
			}
		}
	}
	if err := ApplyProviderAuth(httpReq, prov, creds); err != nil {
		return nil, err
	}
	return httpReq, nil
}

func interpolateDoubleBraces(s string, env map[string]any) string {
	res := s
	for {
		start := strings.Index(res, "{{")
		if start < 0 {
			return res
		}
		endOff := strings.Index(res[start+2:], "}}")
		if endOff < 0 {
			return res
		}
		end := start + 2 + endOff
		path := strings.TrimSpace(res[start+2 : end])
		val := exprString(lookupDotPath(env, path))
		res = res[:start] + val + res[end+2:]
	}
}

func setNestedMapKey(root map[string]any, dottedKey string, val any) {
	parts := strings.Split(dottedKey, ".")
	cur := root
	for i := 0; i < len(parts)-1; i++ {
		next, ok := cur[parts[i]].(map[string]any)
		if !ok {
			next = make(map[string]any)
			cur[parts[i]] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = val
}

func applyAuthHeaders(req *http.Request, prov *ManifestProvider, creds map[string]string) {
	_ = ApplyProviderAuth(req, prov, creds)
}

func extractMediaPartBytes(val any, fallbackFilename string) ([]byte, string) {
	fn := defaultStr(fallbackFilename, "input.bin")
	var rawStr string
	switch tv := val.(type) {
	case string:
		rawStr = tv
	case map[string]any:
		rawStr = defaultStr(exprString(tv["dataUrl"]), exprString(tv["value"]))
		if n := exprString(tv["name"]); n != "" && fallbackFilename == "" {
			fn = n
		}
	}
	if strings.HasPrefix(rawStr, "data:") {
		if comma := strings.IndexByte(rawStr, ','); comma > 0 {
			if decoded, err := base64.StdEncoding.DecodeString(rawStr[comma+1:]); err == nil {
				return decoded, fn
			}
		}
	}
	return nil, fn
}

func joinBaseAndPath(baseURL, relPath string, originPath bool) (string, error) {
	return NormalizeEndpointURL(baseURL, relPath, originPath)
}

var (
	mdImageLinkRegex   = regexp.MustCompile(`!\[[^\]]*\]\((https?://[^)\s]+|data:[^)\s]+)\)`)
	htmlVideoSrcRegex  = regexp.MustCompile(`(?i)<video[^>]+src=['"]([^'"]+)['"]`)
	htmlSourceSrcRegex = regexp.MustCompile(`(?i)<source[^>]+src=['"]([^'"]+)['"]`)
)

// ParseUpstreamResponse maps a provider HTTP response using ManifestResponse rules plus resilient relay fallbacks.
func ParseUpstreamResponse(prov *ManifestProvider, statusCode int, rawBody []byte, contentType, existingTaskID string) (*ParsedUpstreamResult, error) {
	return ParseUpstreamResponseWithDiagnostic(prov, "", statusCode, rawBody, contentType, existingTaskID, 0)
}

// ParseUpstreamResponseWithDiagnostic parses upstream responses and returns rich ConnectionDiagnostic errors on failure.
func ParseUpstreamResponseWithDiagnostic(prov *ManifestProvider, resolvedURL string, statusCode int, rawBody []byte, contentType, existingTaskID string, latencyMs int64) (*ParsedUpstreamResult, error) {
	if statusCode >= 400 {
		diag := DiagnoseHTTPStatus(resolvedURL, statusCode, rawBody, latencyMs)
		return nil, &UpstreamDiagnosticError{Diag: diag}
	}

	if prov != nil && prov.Response.BinaryPayload {
		mime := strings.TrimSpace(strings.Split(contentType, ";")[0])
		if mime == "" {
			mime = strings.TrimSpace(strings.Split(http.DetectContentType(rawBody), ";")[0])
		}
		if mime == "" {
			mime = "audio/mpeg"
		}
		return &ParsedUpstreamResult{
			TaskID:      existingTaskID,
			Status:      "succeeded",
			BinaryBytes: rawBody,
			BinaryMIME:  mime,
		}, nil
	}

	if prov != nil && prov.Response.StreamedJSONAudio {
		return parseStreamedJSONAudioResponse(rawBody, existingTaskID, resolvedURL, statusCode, latencyMs)
	}

	// Fallback if an upstream relay unexpectedly returns raw binary media (e.g. audio/mpeg or image/png) on a 200 OK
	lowerCT := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(lowerCT, "image/") || strings.HasPrefix(lowerCT, "audio/") || strings.HasPrefix(lowerCT, "video/") {
		return &ParsedUpstreamResult{
			TaskID:      existingTaskID,
			Status:      "succeeded",
			BinaryBytes: rawBody,
			BinaryMIME:  lowerCT,
		}, nil
	}

	// Tolerant SSE stream fallback (some relays force text/event-stream even when stream is omitted/false)
	if strings.Contains(lowerCT, "text/event-stream") || (len(rawBody) > 0 && !json.Valid(bytes.TrimSpace(rawBody)) && isSSEBody(rawBody)) {
		if sseText := extractTextFromSSEStream(rawBody); sseText != "" {
			return &ParsedUpstreamResult{
				TaskID: existingTaskID,
				Status: "succeeded",
				Text:   sseText,
			}, nil
		}
	}

	var parsedJSON any
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(rawBody)))
	if err := dec.Decode(&parsedJSON); err != nil {
		code, msg := ExtractUpstreamErrorDetails(rawBody)
		diag := ConnectionDiagnostic{
			Stage:           "parse",
			ResolvedURL:     resolvedURL,
			HTTPStatus:      statusCode,
			UpstreamCode:    code,
			UpstreamMessage: defaultStr(msg, fmt.Sprintf("上游响应 JSON 解析失败: %v", err)),
			ActionableHint:  "上游接口返回的不是合法 JSON（可能填错了 BaseURL 命中网页，或中转站返回了异常文本）",
			LatencyMs:       latencyMs,
		}
		return nil, &UpstreamDiagnosticError{Diag: diag, Err: err}
	}

	env := map[string]any{
		"response": parsedJSON,
		"taskId":   existingTaskID,
	}
	res := &ParsedUpstreamResult{
		TaskID: existingTaskID,
		Status: "succeeded",
	}

	rawStatus := ""
	if prov != nil {
		mr := prov.Response

		// Check explicit errorPaths first
		for _, ep := range mr.ErrorPaths {
			val := lookupDotPath(parsedJSON, ep)
			if isNonZeroErrorValue(val) {
				errMsg := ""
				for _, mp := range mr.MessagePaths {
					if s := exprTextValue(lookupDotPath(parsedJSON, mp)); s != "" {
						errMsg = s
						break
					}
				}
				if errMsg == "" && mr.Message != nil {
					if v, err := evaluateExpr(mr.Message, env); err == nil {
						errMsg = exprTextValue(v)
					}
				}
				if errMsg == "" {
					_, errMsg = ExtractUpstreamErrorDetails(rawBody)
				}
				if errMsg == "" {
					errMsg = fmt.Sprintf("上游业务错误 (%s=%v)", ep, val)
				}
				diag := DiagnoseHTTPStatus(resolvedURL, statusCode, rawBody, latencyMs)
				diag.UpstreamCode = exprString(val)
				diag.UpstreamMessage = errMsg
				return nil, &UpstreamDiagnosticError{Diag: diag}
			}
		}

		if mr.TaskID != nil {
			if v, err := evaluateExpr(mr.TaskID, env); err == nil && exprString(v) != "" {
				res.TaskID = exprString(v)
			}
		}
		for _, p := range mr.TaskIDPaths {
			if res.TaskID != "" {
				break
			}
			if s := exprString(lookupDotPath(parsedJSON, p)); s != "" {
				res.TaskID = s
			}
		}

		if mr.Status != nil {
			if v, err := evaluateExpr(mr.Status, env); err == nil {
				rawStatus = exprString(v)
			}
		}
		for _, p := range mr.StatusPaths {
			if rawStatus != "" {
				break
			}
			rawStatus = exprString(lookupDotPath(parsedJSON, p))
		}

		if mr.Message != nil {
			if v, err := evaluateExpr(mr.Message, env); err == nil {
				res.Message = exprTextValue(v)
			}
		}
		for _, mp := range mr.MessagePaths {
			if res.Message != "" {
				break
			}
			res.Message = exprTextValue(lookupDotPath(parsedJSON, mp))
		}

		// Text extraction (correctly joins []any parts from Anthropic/Gemini $map expressions!)
		if mr.Text != nil {
			if v, err := evaluateExpr(mr.Text, env); err == nil {
				if s := exprTextValue(v); s != "" {
					res.Text = s
				}
			}
		}
		for _, tp := range mr.TextPaths {
			if res.Text != "" {
				break
			}
			if s := exprTextValue(lookupDotPath(parsedJSON, tp)); s != "" {
				res.Text = s
			}
		}

		// Media extraction across images / videos / audios / resultUrlPaths
		for _, exprSpec := range []any{mr.Images, mr.Videos, mr.Audios} {
			if exprSpec == nil {
				continue
			}
			if v, err := evaluateExpr(exprSpec, env); err == nil {
				collectMediaOutputs(v, res)
			}
		}
		for _, rp := range append(append([]string(nil), mr.ResultURLPaths...), mr.ResultPaths...) {
			collectMediaOutputs(lookupDotPath(parsedJSON, rp), res)
		}
	}

	// Universal business-error guard when no manifest or non-standard relay error envelope returned with HTTP 200
	if errObj := lookupDotPath(parsedJSON, "error"); errObj != nil && isNonZeroErrorValue(errObj) && res.Text == "" && len(res.MediaURLs) == 0 && len(res.DataURLs) == 0 {
		code, msg := ExtractUpstreamErrorDetails(rawBody)
		if msg == "" {
			msg = fmt.Sprintf("上游接口返回业务错误: %v", errObj)
		}
		diag := DiagnoseHTTPStatus(resolvedURL, statusCode, rawBody, latencyMs)
		if code != "" {
			diag.UpstreamCode = code
		}
		diag.UpstreamMessage = msg
		return nil, &UpstreamDiagnosticError{Diag: diag}
	}

	// Tolerant multi-vendor fallback extraction (OpenAI / Anthropic / Gemini / DashScope / OneAPI / NewAPI relays)
	applyTolerantFallbackExtraction(parsedJSON, res, &rawStatus)

	// Normalize status: if provider has Poll and status wasn't explicitly set yet and no final media/text exists while taskId was returned, treat as pending!
	if strings.TrimSpace(rawStatus) == "" {
		hasOutput := res.Text != "" || len(res.MediaURLs) > 0 || len(res.DataURLs) > 0 || len(res.BinaryBytes) > 0
		if !hasOutput && res.TaskID != "" && prov != nil && prov.Poll != nil {
			res.Status = "pending"
		} else {
			res.Status = "succeeded"
		}
	} else {
		res.Status = normalizeTaskStatus(rawStatus)
		if (res.Status == "pending" || res.Status == "processing") && (len(res.MediaURLs) > 0 || len(res.DataURLs) > 0) && res.TaskID == "" {
			res.Status = "succeeded"
		}
	}

	if res.Status == "failed" {
		if res.Message == "" {
			_, res.Message = ExtractUpstreamErrorDetails(rawBody)
		}
		if res.Message == "" {
			res.Message = "上游生成任务返回失败状态"
		}
		return res, &UpstreamDiagnosticError{
			Diag: ConnectionDiagnostic{
				Stage:           "upstream_5xx",
				ResolvedURL:     resolvedURL,
				HTTPStatus:      statusCode,
				UpstreamMessage: res.Message,
				ActionableHint:  "上游模型任务执行失败，请检查提示词合规性、参数规格或切换模型/渠道重试",
				LatencyMs:       latencyMs,
			},
		}
	}

	return res, nil
}

func applyTolerantFallbackExtraction(parsedJSON any, res *ParsedUpstreamResult, rawStatus *string) {
	// 1. Task ID fallback
	if res.TaskID == "" {
		for _, p := range []string{"task_id", "taskId", "data.task_id", "data.taskId", "output.task_id", "data.id", "id"} {
			if s := strings.TrimSpace(exprString(lookupDotPath(parsedJSON, p))); s != "" {
				res.TaskID = s
				break
			}
		}
	}

	// 2. Status fallback
	if strings.TrimSpace(*rawStatus) == "" {
		for _, p := range []string{"status", "state", "data.status", "output.task_status", "task_status"} {
			if s := strings.TrimSpace(exprString(lookupDotPath(parsedJSON, p))); s != "" {
				*rawStatus = s
				break
			}
		}
	}

	// 3. Text fallback across OpenAI, Anthropic, Gemini, DashScope, Ollama, and custom relays
	if res.Text == "" {
		textPaths := []string{
			"choices.0.message.content",
			"choices.0.text",
			"choices.0.delta.content",
			"output.text",
			"output.choices.0.message.content",
			"content",
			"candidates.0.content.parts",
			"message.content",
			"data.text",
			"data.content",
			"result.text",
			"text",
			"answer",
			"response",
		}
		for _, tp := range textPaths {
			if s := extractRichTextValue(lookupDotPath(parsedJSON, tp)); s != "" {
				res.Text = s
				break
			}
		}
	}

	// 4. Media URL / Base64 fallback across OpenAI Images, Flux, DashScope, Ark, Kling, Vidu, MiniMax, relays
	if len(res.MediaURLs) == 0 && len(res.DataURLs) == 0 {
		mediaPaths := []string{
			"data",
			"images",
			"videos",
			"audios",
			"output.results",
			"output.video_url",
			"output.image_url",
			"output.audio_url",
			"output.url",
			"content.video_url",
			"video_url",
			"image_url",
			"audio_url",
			"file_url",
			"result_url",
			"url",
			"data.video_url",
			"data.image_url",
			"data.audio_url",
			"data.url",
			"data.images",
			"data.videos",
			"data.output",
			"result.url",
			"metadata.result_url",
		}
		for _, mp := range mediaPaths {
			collectMediaOutputs(lookupDotPath(parsedJSON, mp), res)
		}
	}

	// 5. Extract embedded Markdown image or HTML video links if a chat-wrapped image/video relay put URLs inside text
	if len(res.MediaURLs) == 0 && len(res.DataURLs) == 0 && res.Text != "" {
		extractEmbeddedMediaFromText(res.Text, res)
	}
}

func extractRichTextValue(v any) string {
	switch tv := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(tv)
	case []any:
		var parts []string
		for _, item := range tv {
			switch it := item.(type) {
			case string:
				if s := strings.TrimSpace(it); s != "" {
					parts = append(parts, s)
				}
			case map[string]any:
				if t, _ := it["type"].(string); strings.EqualFold(t, "thinking") {
					continue
				}
				if s := strings.TrimSpace(exprString(it["text"])); s != "" {
					parts = append(parts, s)
				} else if s := strings.TrimSpace(exprString(it["content"])); s != "" {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "")
	default:
		return ""
	}
}

func exprTextValue(v any) string {
	switch tv := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(tv)
	case []any:
		var parts []string
		for _, item := range tv {
			if s := exprTextValue(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "")
	case map[string]any:
		if s := exprTextValue(tv["text"]); s != "" {
			return s
		}
		if s := exprTextValue(tv["content"]); s != "" {
			return s
		}
		return ""
	default:
		return strings.TrimSpace(exprString(tv))
	}
}

func extractEmbeddedMediaFromText(text string, out *ParsedUpstreamResult) {
	for _, m := range mdImageLinkRegex.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			collectMediaOutputs(m[1], out)
		}
	}
	for _, m := range htmlVideoSrcRegex.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			collectMediaOutputs(m[1], out)
		}
	}
	for _, m := range htmlSourceSrcRegex.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			collectMediaOutputs(m[1], out)
		}
	}
}

func extractTextFromSSEStream(raw []byte) string {
	var sb strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		for _, p := range []string{"choices.0.delta.content", "choices.0.message.content", "delta.text", "candidates.0.content.parts.0.text"} {
			if s := exprTextValue(lookupDotPath(chunk, p)); s != "" {
				sb.WriteString(s)
				break
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

func parseStreamedJSONAudioResponse(rawBody []byte, existingTaskID, resolvedURL string, statusCode int, latencyMs int64) (*ParsedUpstreamResult, error) {
	var frames []map[string]any
	dec := json.NewDecoder(bytes.NewReader(rawBody))
	for {
		var f map[string]any
		err := dec.Decode(&f)
		if err == io.EOF {
			break
		}
		if err != nil {
			frames = nil
			break
		}
		if f != nil {
			frames = append(frames, f)
		}
	}
	if len(frames) == 0 {
		for _, line := range strings.Split(string(rawBody), "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if line == "" || line == "[DONE]" {
				continue
			}
			var f map[string]any
			if json.Unmarshal([]byte(line), &f) == nil && f != nil {
				frames = append(frames, f)
			}
		}
	}
	var audioBuf bytes.Buffer
	for _, frame := range frames {
		code := strings.ToLower(strings.TrimSpace(exprString(lookupDotPath(frame, "code"))))
		if code != "" && code != "0" && code != "200" && code != "ok" && code != "success" && code != "20000000" {
			msg := defaultStr(exprString(lookupDotPath(frame, "message")), "流式音频合成失败")
			return nil, &UpstreamDiagnosticError{
				Diag: ConnectionDiagnostic{
					Stage:           "upstream_5xx",
					ResolvedURL:     resolvedURL,
					HTTPStatus:      statusCode,
					UpstreamCode:    code,
					UpstreamMessage: msg,
					ActionableHint:  "流式语音合成返回业务错误，请检查音色权限与凭证配置",
					LatencyMs:       latencyMs,
				},
			}
		}
		for _, p := range []string{"data", "audio", "audio.data"} {
			if s, ok := lookupDotPath(frame, p).(string); ok && strings.TrimSpace(s) != "" {
				b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
				if err != nil {
					b, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(s))
				}
				if err == nil && len(b) > 0 {
					_, _ = audioBuf.Write(b)
				}
				break
			}
		}
	}
	if audioBuf.Len() == 0 {
		return nil, &UpstreamDiagnosticError{
			Diag: ConnectionDiagnostic{
				Stage:           "parse",
				ResolvedURL:     resolvedURL,
				HTTPStatus:      statusCode,
				UpstreamMessage: "流式音频响应未包含有效音频数据",
				ActionableHint:  "请核对语音模型音色与音频格式配置",
				LatencyMs:       latencyMs,
			},
		}
	}
	return &ParsedUpstreamResult{
		TaskID:      existingTaskID,
		Status:      "succeeded",
		BinaryBytes: audioBuf.Bytes(),
		BinaryMIME:  "audio/mpeg",
	}, nil
}

func appendUniqueStr(slice []string, val string) []string {
	for _, existing := range slice {
		if existing == val {
			return slice
		}
	}
	return append(slice, val)
}

func collectMediaOutputs(v any, out *ParsedUpstreamResult) {
	if v == nil {
		return
	}
	switch tv := v.(type) {
	case string:
		s := strings.TrimSpace(tv)
		if s == "" {
			return
		}
		if strings.HasPrefix(s, "data:") {
			out.DataURLs = appendUniqueStr(out.DataURLs, s)
		} else if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "/") {
			out.MediaURLs = appendUniqueStr(out.MediaURLs, s)
		}
	case []any:
		for _, item := range tv {
			collectMediaOutputs(item, out)
		}
	case map[string]any:
		for _, k := range []string{"url", "file_url", "fileUrl", "image_url", "imageUrl", "video_url", "videoUrl", "audio_url", "audioUrl", "uri", "result_url"} {
			if raw, exists := tv[k]; exists {
				if s, ok := raw.(string); ok {
					s = strings.TrimSpace(s)
					if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "/") {
						out.MediaURLs = appendUniqueStr(out.MediaURLs, s)
					} else if strings.HasPrefix(s, "data:") {
						out.DataURLs = appendUniqueStr(out.DataURLs, s)
					}
				}
			}
		}
		for _, k := range []string{"dataUrl", "data_url"} {
			if du := strings.TrimSpace(exprString(tv[k])); du != "" {
				if !strings.HasPrefix(du, "data:") {
					du = "data:image/png;base64," + du
				}
				out.DataURLs = appendUniqueStr(out.DataURLs, du)
			}
		}
		if b64 := strings.TrimSpace(exprString(tv["b64_json"])); b64 != "" {
			mime := "image/png"
			if hint := strings.ToLower(strings.TrimSpace(exprString(tv["output_format"]))); hint == "jpeg" || hint == "jpg" {
				mime = "image/jpeg"
			} else if hint == "webp" {
				mime = "image/webp"
			}
			out.DataURLs = appendUniqueStr(out.DataURLs, "data:"+mime+";base64,"+b64)
		}
	}
}

func normalizeTaskStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "succeeded", "success", "completed", "done", "finish", "finished", "ok":
		return "succeeded"
	case "failed", "fail", "error", "canceled", "cancelled", "rejected", "expired":
		return "failed"
	case "processing", "running", "in_progress", "generating":
		return "processing"
	case "pending", "queued", "submitted", "created", "waiting":
		return "pending"
	default:
		return "processing"
	}
}

func isNonZeroErrorValue(v any) bool {
	if v == nil {
		return false
	}
	switch tv := v.(type) {
	case string:
		clean := strings.ToLower(strings.TrimSpace(tv))
		return clean != "" && clean != "0" && clean != "ok" && clean != "success" && clean != "10000"
	case float64:
		return tv != 0 && tv != 10000 && tv != 200
	case bool:
		return tv
	default:
		return true
	}
}

func extractErrorText(raw []byte) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	for _, p := range []string{"error.message", "message", "msg", "data.error.message", "base_resp.status_msg"} {
		if s := strings.TrimSpace(exprString(lookupDotPath(m, p))); s != "" {
			return s
		}
	}
	if s, ok := m["error"].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// =============================================================================
// Declarative Expression Evaluator (yingce.plugin/v2 compatible)
// =============================================================================

func evaluateExpr(template any, env map[string]any) (any, error) {
	switch val := template.(type) {
	case nil, bool, float64, int, int64:
		return val, nil
	case string:
		trimmed := strings.TrimSpace(val)
		if strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}") {
			return lookupDotPath(env, strings.TrimSpace(trimmed[2:len(trimmed)-1])), nil
		}
		return val, nil
	case []any:
		out := make([]any, 0, len(val))
		for _, item := range val {
			ev, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if ev != nil {
				out = append(out, ev)
			}
		}
		return out, nil
	case map[string]any:
		if len(val) == 1 {
			for op, operand := range val {
				if strings.HasPrefix(op, "$") {
					return evaluateOp(op, operand, env)
				}
			}
		}
		out := make(map[string]any, len(val))
		for k, item := range val {
			ev, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if ev != nil {
				out[k] = ev
			}
		}
		return out, nil
	default:
		raw, err := json.Marshal(template)
		if err != nil {
			return nil, err
		}
		var norm any
		if err := json.Unmarshal(raw, &norm); err != nil {
			return nil, err
		}
		return evaluateExpr(norm, env)
	}
}

func evaluateOp(op string, operand any, env map[string]any) (any, error) {
	switch op {
	case "$ref":
		p, _ := operand.(string)
		return lookupDotPath(env, p), nil
	case "$literal":
		return operand, nil
	case "$omitEmpty":
		v, err := evaluateExpr(operand, env)
		if err != nil || exprEmpty(v) {
			return nil, err
		}
		return v, nil
	case "$coalesce", "$default":
		arr, _ := operand.([]any)
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if !exprEmpty(v) {
				return v, nil
			}
		}
		return nil, nil
	case "$if":
		m, _ := operand.(map[string]any)
		cond, err := evaluateExpr(m["condition"], env)
		if err != nil {
			return nil, err
		}
		if exprTruthy(cond) {
			return evaluateExpr(m["then"], env)
		}
		return evaluateExpr(m["else"], env)
	case "$switch":
		m, _ := operand.(map[string]any)
		cases, _ := m["cases"].([]any)
		for _, c := range cases {
			cm, _ := c.(map[string]any)
			w, err := evaluateExpr(cm["when"], env)
			if err != nil {
				return nil, err
			}
			if exprTruthy(w) {
				return evaluateExpr(cm["then"], env)
			}
		}
		return evaluateExpr(m["default"], env)
	case "$eq", "$ne":
		a, b, err := evalPair(operand, env)
		if err != nil {
			return nil, err
		}
		eq := exprEquals(a, b)
		if op == "$ne" {
			return !eq, nil
		}
		return eq, nil
	case "$gt", "$gte", "$lt", "$lte":
		a, b, err := evalPair(operand, env)
		if err != nil {
			return nil, err
		}
		af, bf := exprFloat(a), exprFloat(b)
		switch op {
		case "$gt":
			return af > bf, nil
		case "$gte":
			return af >= bf, nil
		case "$lt":
			return af < bf, nil
		default:
			return af <= bf, nil
		}
	case "$in":
		a, b, err := evalPair(operand, env)
		if err != nil {
			return nil, err
		}
		for _, item := range exprArray(b) {
			if exprEquals(a, item) {
				return true, nil
			}
		}
		return false, nil
	case "$and":
		arr, _ := operand.([]any)
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if !exprTruthy(v) {
				return false, nil
			}
		}
		return true, nil
	case "$or":
		arr, _ := operand.([]any)
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if exprTruthy(v) {
				return true, nil
			}
		}
		return false, nil
	case "$not":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		return !exprTruthy(v), nil
	case "$len":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		switch tv := v.(type) {
		case []any:
			return len(tv), nil
		case map[string]any:
			return len(tv), nil
		case string:
			return len([]rune(tv)), nil
		default:
			return 0, nil
		}
	case "$first", "$last":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		arr := exprArray(v)
		if len(arr) == 0 {
			return nil, nil
		}
		if op == "$last" {
			return arr[len(arr)-1], nil
		}
		return arr[0], nil
	case "$sortByOrder":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		arr := append([]any(nil), exprArray(v)...)
		sort.SliceStable(arr, func(i, j int) bool {
			mi, _ := arr[i].(map[string]any)
			mj, _ := arr[j].(map[string]any)
			return exprFloat(mi["order"]) < exprFloat(mj["order"])
		})
		return arr, nil
	case "$map", "$filter":
		spec, _ := operand.(map[string]any)
		fromVal, err := evaluateExpr(spec["from"], env)
		if err != nil {
			return nil, err
		}
		alias := defaultStr(exprString(spec["as"]), "item")
		items := exprArray(fromVal)
		out := make([]any, 0, len(items))
		for idx, it := range items {
			child := make(map[string]any, len(env)+2)
			for k, v := range env {
				child[k] = v
			}
			child[alias] = it
			child[alias+"Index"] = idx
			if op == "$filter" {
				cond, err := evaluateExpr(spec["where"], child)
				if err != nil {
					return nil, err
				}
				if exprTruthy(cond) {
					out = append(out, it)
				}
			} else {
				mapped, err := evaluateExpr(spec["in"], child)
				if err != nil {
					return nil, err
				}
				if mapped != nil {
					out = append(out, mapped)
				}
			}
		}
		return out, nil
	case "$concat":
		arr, _ := operand.([]any)
		var sb strings.Builder
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if v != nil {
				sb.WriteString(exprString(v))
			}
		}
		return sb.String(), nil
	case "$concatArrays":
		arr, _ := operand.([]any)
		var out []any
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			out = append(out, exprArray(v)...)
		}
		return out, nil
	case "$merge":
		arr, _ := operand.([]any)
		merged := make(map[string]any)
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			if m, ok := v.(map[string]any); ok {
				for k, mv := range m {
					if mv != nil {
						merged[k] = mv
					}
				}
			}
		}
		return merged, nil
	case "$toString":
		v, err := evaluateExpr(operand, env)
		return exprString(v), err
	case "$toInt":
		v, err := evaluateExpr(operand, env)
		return int(exprFloat(v)), err
	case "$toFloat":
		v, err := evaluateExpr(operand, env)
		return exprFloat(v), err
	case "$toBool":
		v, err := evaluateExpr(operand, env)
		return exprTruthy(v), err
	case "$lower":
		v, err := evaluateExpr(operand, env)
		return strings.ToLower(exprString(v)), err
	case "$upper":
		v, err := evaluateExpr(operand, env)
		return strings.ToUpper(exprString(v)), err
	case "$trim":
		v, err := evaluateExpr(operand, env)
		return strings.TrimSpace(exprString(v)), err
	case "$at":
		arr, ok := operand.([]any)
		if !ok || len(arr) != 2 {
			return nil, nil
		}
		src, err := evaluateExpr(arr[0], env)
		if err != nil {
			return nil, err
		}
		idxVal, err := evaluateExpr(arr[1], env)
		if err != nil {
			return nil, err
		}
		items := exprArray(src)
		idx := int(exprFloat(idxVal))
		if idx < 0 || idx >= len(items) {
			return nil, nil
		}
		return items[idx], nil
	case "$split":
		arr, ok := operand.([]any)
		if !ok || len(arr) != 2 {
			return nil, nil
		}
		src, err := evaluateExpr(arr[0], env)
		if err != nil {
			return nil, err
		}
		sepVal, err := evaluateExpr(arr[1], env)
		if err != nil {
			return nil, err
		}
		sep := exprString(sepVal)
		if sep == "" {
			return nil, nil
		}
		parts := strings.Split(exprString(src), sep)
		out := make([]any, 0, len(parts))
		for _, p := range parts {
			out = append(out, p)
		}
		return out, nil
	case "$add", "$multiply", "$divide", "$min", "$max":
		arr, ok := operand.([]any)
		if !ok || len(arr) == 0 {
			return 0, nil
		}
		if op == "$divide" {
			if len(arr) != 2 {
				return 0, nil
			}
			a, err := evaluateExpr(arr[0], env)
			if err != nil {
				return nil, err
			}
			b, err := evaluateExpr(arr[1], env)
			if err != nil {
				return nil, err
			}
			denom := exprFloat(b)
			if denom == 0 {
				return 0, nil
			}
			return normalizeEvalNum(exprFloat(a) / denom), nil
		}
		acc := 0.0
		switch op {
		case "$multiply":
			acc = 1.0
		case "$min":
			acc = math.Inf(1)
		case "$max":
			acc = math.Inf(-1)
		}
		for _, item := range arr {
			v, err := evaluateExpr(item, env)
			if err != nil {
				return nil, err
			}
			f := exprFloat(v)
			switch op {
			case "$multiply":
				acc *= f
			case "$min":
				acc = math.Min(acc, f)
			case "$max":
				acc = math.Max(acc, f)
			default:
				acc += f
			}
		}
		return normalizeEvalNum(acc), nil
	case "$ceilStep":
		arr, ok := operand.([]any)
		if !ok || len(arr) != 2 {
			return 0, nil
		}
		v, err := evaluateExpr(arr[0], env)
		if err != nil {
			return nil, err
		}
		s, err := evaluateExpr(arr[1], env)
		if err != nil {
			return nil, err
		}
		step := exprFloat(s)
		if step <= 0 {
			return normalizeEvalNum(exprFloat(v)), nil
		}
		return normalizeEvalNum(math.Ceil(exprFloat(v)/step) * step), nil
	case "$dataMime":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		s := strings.TrimSpace(exprString(v))
		if strings.HasPrefix(s, "data:") {
			if comma := strings.IndexByte(s, ','); comma > 0 {
				return strings.TrimSpace(strings.Split(strings.TrimPrefix(s[:comma], "data:"), ";")[0]), nil
			}
		}
		return "", nil
	case "$dataPayload":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		s := strings.TrimSpace(exprString(v))
		if strings.HasPrefix(s, "data:") {
			if comma := strings.IndexByte(s, ','); comma > 0 {
				return s[comma+1:], nil
			}
		}
		return s, nil
	case "$json":
		v, err := evaluateExpr(operand, env)
		if err != nil {
			return nil, err
		}
		raw, mErr := json.Marshal(v)
		return string(raw), mErr
	case "$indexObject":
		spec, ok := operand.(map[string]any)
		if !ok {
			return map[string]any{}, nil
		}
		fromVal, err := evaluateExpr(spec["from"], env)
		if err != nil {
			return nil, err
		}
		alias := defaultStr(exprString(spec["as"]), "item")
		pfxVal, _ := evaluateExpr(spec["prefix"], env)
		pfx := exprString(pfxVal)
		items := exprArray(fromVal)
		maxItems := len(items)
		if spec["max"] != nil {
			if mv, mErr := evaluateExpr(spec["max"], env); mErr == nil {
				if n := int(exprFloat(mv)); n >= 0 && n < maxItems {
					maxItems = n
				}
			}
		}
		out := make(map[string]any, maxItems)
		for idx, it := range items[:maxItems] {
			child := make(map[string]any, len(env)+2)
			for k, v := range env {
				child[k] = v
			}
			child[alias] = it
			child[alias+"Index"] = idx
			val, vErr := evaluateExpr(spec["value"], child)
			if vErr != nil {
				return nil, vErr
			}
			if val != nil && !exprEmpty(val) {
				out[pfx+strconv.Itoa(idx)] = val
			}
		}
		return out, nil
	default:
		return nil, nil
	}
}

func normalizeEvalNum(v float64) any {
	if math.Trunc(v) == v {
		return int(v)
	}
	return v
}

func evalPair(operand any, env map[string]any) (any, any, error) {
	arr, ok := operand.([]any)
	if !ok || len(arr) < 2 {
		return nil, nil, nil
	}
	a, err := evaluateExpr(arr[0], env)
	if err != nil {
		return nil, nil, err
	}
	b, err := evaluateExpr(arr[1], env)
	return a, b, err
}

func lookupDotPath(root any, path string) any {
	path = strings.TrimSpace(path)
	if path == "" || root == nil {
		return nil
	}
	parts := strings.Split(path, ".")
	cur := root
	for _, part := range parts {
		if cur == nil {
			return nil
		}
		switch tv := cur.(type) {
		case map[string]any:
			cur = tv[part]
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(tv) {
				return nil
			}
			cur = tv[idx]
		default:
			return nil
		}
	}
	return cur
}

func exprEmpty(v any) bool {
	if v == nil {
		return true
	}
	switch tv := v.(type) {
	case string:
		return strings.TrimSpace(tv) == ""
	case []any:
		return len(tv) == 0
	case map[string]any:
		return len(tv) == 0
	default:
		return false
	}
}

func exprTruthy(v any) bool {
	switch tv := v.(type) {
	case nil:
		return false
	case bool:
		return tv
	case string:
		clean := strings.ToLower(strings.TrimSpace(tv))
		return clean != "" && clean != "false" && clean != "0" && clean != "no" && clean != "null"
	case float64:
		return tv != 0
	case int:
		return tv != 0
	case int64:
		return tv != 0
	case []any:
		return len(tv) > 0
	case map[string]any:
		return len(tv) > 0
	default:
		return true
	}
}

func exprEquals(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return exprString(a) == exprString(b)
}

func exprString(v any) string {
	switch tv := v.(type) {
	case nil:
		return ""
	case string:
		return tv
	case float64:
		if tv == float64(int64(tv)) {
			return strconv.FormatInt(int64(tv), 10)
		}
		return strconv.FormatFloat(tv, 'f', -1, 64)
	case int:
		return strconv.Itoa(tv)
	case int64:
		return strconv.FormatInt(tv, 10)
	case bool:
		return strconv.FormatBool(tv)
	default:
		return fmt.Sprint(tv)
	}
}

func exprFloat(v any) float64 {
	switch tv := v.(type) {
	case float64:
		return tv
	case int:
		return float64(tv)
	case int64:
		return float64(tv)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(tv), 64)
		return f
	default:
		return 0
	}
}

func exprArray(v any) []any {
	if v == nil {
		return nil
	}
	if arr, ok := v.([]any); ok {
		return arr
	}
	return []any{v}
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
