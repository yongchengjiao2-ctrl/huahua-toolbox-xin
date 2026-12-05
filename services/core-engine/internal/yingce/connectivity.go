package yingce

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ConnectionDiagnostic describes a structured, user-actionable diagnosis of an upstream API call or probe.
type ConnectionDiagnostic struct {
	Stage           string `json:"stage"` // ok | dns | tcp | tls | timeout | auth | endpoint_404 | rate_limit | quota | upstream_5xx | parse | ssrf | bad_request
	ResolvedURL     string `json:"resolvedUrl,omitempty"`
	HTTPStatus      int    `json:"httpStatus,omitempty"`
	UpstreamCode    string `json:"upstreamCode,omitempty"`
	UpstreamMessage string `json:"upstreamMessage,omitempty"`
	ActionableHint  string `json:"actionableHint,omitempty"`
	LatencyMs       int64  `json:"latencyMs,omitempty"`
}

// UpstreamDiagnosticError wraps an upstream failure with a full ConnectionDiagnostic payload.
type UpstreamDiagnosticError struct {
	Diag ConnectionDiagnostic
	Err  error
}

func (e *UpstreamDiagnosticError) Error() string {
	if e == nil {
		return ""
	}
	msg := strings.TrimSpace(e.Diag.UpstreamMessage)
	hint := strings.TrimSpace(e.Diag.ActionableHint)
	if msg == "" && e.Err != nil {
		msg = strings.TrimSpace(e.Err.Error())
	}
	if msg != "" && hint != "" && !strings.Contains(msg, hint) {
		return fmt.Sprintf("%s（排障建议：%s）", msg, hint)
	}
	if msg != "" {
		return msg
	}
	if hint != "" {
		return hint
	}
	return "上游模型接口调用失败"
}

func (e *UpstreamDiagnosticError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ExtractDiagnostic extracts a ConnectionDiagnostic from an error if present.
func ExtractDiagnostic(err error) *ConnectionDiagnostic {
	if err == nil {
		return nil
	}
	var diagErr *UpstreamDiagnosticError
	if errors.As(err, &diagErr) && diagErr != nil {
		cp := diagErr.Diag
		return &cp
	}
	return nil
}

// SanitizeInputText removes leading/trailing spaces and invisible copy-paste control/zero-width runes.
func SanitizeInputText(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch r {
		case '\r', '\n', '\t',
			'\u200B', '\u200C', '\u200D', '\u2060', '\uFEFF', // zero-width & BOM
			'\u00A0', '\u3000': // NBSP & fullwidth space
			continue
		default:
			if unicode.IsControl(r) {
				continue
			}
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// CleanAPIKey cleans invisible paste artifacts and strips accidental repeated "Bearer " prefixes.
func CleanAPIKey(raw string) string {
	s := SanitizeInputText(raw)
	for {
		lower := strings.ToLower(s)
		switch {
		case strings.HasPrefix(lower, "bearer "):
			s = strings.TrimSpace(s[len("bearer "):])
		case strings.HasPrefix(lower, "bearer\t"):
			s = strings.TrimSpace(s[len("bearer\t"):])
		default:
			return strings.TrimSpace(s)
		}
	}
}

// Known API version prefixes ordered longest-first so /api/v1 matches before /v1.
var knownAPIVersionPrefixes = []string{
	"/api/plan/v3",
	"/api/v3",
	"/api/v2",
	"/api/v1",
	"/v1beta",
	"/v1alpha",
	"/v1",
	"/v2",
	"/v3",
}

// Standard versionless endpoints that should receive an automatic /v1 prefix when BaseURL has no version segment.
var defaultV1Endpoints = []string{
	"/chat/completions",
	"/completions",
	"/responses",
	"/embeddings",
	"/models",
	"/messages",
	"/images/generations",
	"/images/edits",
	"/images/variations",
	"/audio/speech",
	"/audio/transcriptions",
	"/audio/translations",
	"/videos",
}

// NormalizeBaseURL cleans copy-paste artifacts, auto-adds missing https:// (or http:// for local hosts),
// collapses accidental duplicate version suffixes (e.g. /v1/v1 -> /v1), and validates the URL structure.
func NormalizeBaseURL(raw string) (string, error) {
	cleaned := SanitizeInputText(raw)
	if cleaned == "" {
		return "", errors.New("渠道 BaseURL 不能为空")
	}
	if strings.HasPrefix(strings.ToLower(cleaned), "local://") {
		return strings.TrimRight(cleaned, "/"), nil
	}
	// Auto-prepend scheme if user pasted bare host like "api.deepseek.com" or "127.0.0.1:11434"
	if !strings.Contains(cleaned, "://") {
		hostPart := cleaned
		if idx := strings.IndexAny(hostPart, "/?#"); idx >= 0 {
			hostPart = hostPart[:idx]
		}
		if isLikelyLocalHost(hostPart) {
			cleaned = "http://" + cleaned
		} else {
			cleaned = "https://" + cleaned
		}
	}
	u, err := url.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("无效的渠道 BaseURL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("不支持的渠道 URL 协议 %q（仅支持 http / https）", u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", errors.New("渠道 BaseURL 缺少有效主机名")
	}
	u.Scheme = scheme
	u.Fragment = ""
	u.Path = collapseDuplicateVersionSegments(strings.TrimRight(u.Path, "/"))
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), nil
}

// NormalizeEndpointURL smartly joins a channel BaseURL with a protocol relative path:
//   - cleans invisible characters and auto-prepends missing scheme;
//   - prevents /v1/v1, /v2/v2, /api/v1/api/v1, /v1beta/v1beta duplications;
//   - avoids duplicating endpoint tails when users paste full endpoint URLs (e.g. .../v1/chat/completions);
//   - automatically inserts /v1 for versionless OpenAI-compatible paths (e.g. /chat/completions) when BaseURL lacks one.
func NormalizeEndpointURL(baseURL, relPath string, originPath bool) (string, error) {
	normBase, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(normBase)
	if err != nil {
		return "", fmt.Errorf("无效的渠道 BaseURL: %w", err)
	}
	cleanRel := SanitizeInputText(relPath)
	if cleanRel == "" {
		return normBase, nil
	}
	// If relPath itself is already a full URL (rare dynamic pathTemplate), validate and return it
	if strings.HasPrefix(strings.ToLower(cleanRel), "http://") || strings.HasPrefix(strings.ToLower(cleanRel), "https://") {
		return cleanRel, nil
	}

	// Split optional query embedded in relPath
	relQuery := ""
	if qIdx := strings.IndexByte(cleanRel, '?'); qIdx >= 0 {
		relQuery = cleanRel[qIdx+1:]
		cleanRel = cleanRel[:qIdx]
	}
	if !strings.HasPrefix(cleanRel, "/") {
		cleanRel = "/" + cleanRel
	}
	cleanRel = collapseDuplicateSlashes(cleanRel)

	basePath := collapseDuplicateVersionSegments(strings.TrimRight(u.Path, "/"))
	if originPath {
		// OriginPath means strip pure version suffixes (e.g. /v1, /api/v1) so root-anchored paths resolve cleanly.
		// If basePath is just a version prefix (or empty), anchor at origin root.
		if basePath == "" || isPureVersionPath(basePath) {
			u.Path = cleanRel
			u.RawPath = ""
			mergeQueryString(u, relQuery)
			return u.String(), nil
		}
		// Keep custom reverse-proxy prefix (e.g. https://proxy.corp.com/a6api/v1 -> /a6api + /v1/videos)
		if bp := matchTrailingVersionPrefix(basePath); bp != "" {
			basePath = strings.TrimSuffix(basePath, bp)
		}
		// If basePath already ends with the exact cleanRel or its endpoint tail, don't duplicate
		if merged, ok := dedupEndpointJoin(basePath, cleanRel); ok {
			u.Path = merged
			u.RawPath = ""
			mergeQueryString(u, relQuery)
			return u.String(), nil
		}
		u.Path = collapseDuplicateSlashes(basePath + cleanRel)
		u.RawPath = ""
		mergeQueryString(u, relQuery)
		return u.String(), nil
	}

	// Case 1: User pasted a full endpoint URL into BaseURL (e.g. https://api.xxx.com/v1/chat/completions)
	if merged, ok := dedupEndpointJoin(basePath, cleanRel); ok {
		u.Path = merged
		u.RawPath = ""
		mergeQueryString(u, relQuery)
		return u.String(), nil
	}

	reqPfx := matchLeadingVersionPrefix(cleanRel)
	basePfx := matchTrailingVersionPrefix(basePath)

	var finalPath string
	switch {
	case reqPfx != "":
		if strings.EqualFold(basePfx, reqPfx) {
			// Exact same version segment on both ends -> strip once to prevent /v1/v1 or /api/v1/api/v1
			suffix := cleanRel[len(reqPfx):]
			finalPath = basePath + suffix
		} else if basePfx != "" {
			// Explicit version in protocol path takes precedence over trailing version in BaseURL (e.g. base=/v1, rel=/v2/...)
			trimmedBase := basePath[:len(basePath)-len(basePfx)]
			finalPath = trimmedBase + cleanRel
		} else {
			finalPath = basePath + cleanRel
		}
	case basePfx != "":
		// BaseURL already ends with a version prefix (e.g. /v1, /v2, /api/v3, /v1beta)
		finalPath = basePath + cleanRel
	default:
		// Neither BaseURL nor relPath contains a version segment.
		// Insert /v1 for standard OpenAI-style versionless paths (fixes openai-chat-completions "/chat/completions"!).
		if needsDefaultV1Prefix(cleanRel) {
			finalPath = basePath + "/v1" + cleanRel
		} else {
			finalPath = basePath + cleanRel
		}
	}

	u.Path = collapseDuplicateVersionSegments(collapseDuplicateSlashes(finalPath))
	u.RawPath = ""
	mergeQueryString(u, relQuery)
	return u.String(), nil
}

func mergeQueryString(u *url.URL, extraQuery string) {
	if strings.TrimSpace(extraQuery) == "" {
		return
	}
	parsedExtra, err := url.ParseQuery(extraQuery)
	if err != nil {
		return
	}
	q := u.Query()
	for k, vals := range parsedExtra {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
}

func collapseDuplicateSlashes(p string) string {
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return p
}

func collapseDuplicateVersionSegments(p string) string {
	if p == "" {
		return ""
	}
	p = collapseDuplicateSlashes(p)
	changed := true
	for changed {
		changed = false
		lower := strings.ToLower(p)
		for _, pfx := range knownAPIVersionPrefixes {
			double := pfx + pfx
			if idx := strings.Index(lower, double); idx >= 0 {
				afterIdx := idx + len(double)
				if afterIdx == len(p) || p[afterIdx] == '/' {
					p = p[:idx+len(pfx)] + p[afterIdx:]
					changed = true
					break
				}
			}
		}
	}
	return p
}

func isPureVersionPath(p string) bool {
	lower := strings.ToLower(strings.TrimRight(p, "/"))
	for _, pfx := range knownAPIVersionPrefixes {
		if lower == pfx {
			return true
		}
	}
	return false
}

func matchLeadingVersionPrefix(p string) string {
	lower := strings.ToLower(p)
	for _, pfx := range knownAPIVersionPrefixes {
		if lower == pfx || strings.HasPrefix(lower, pfx+"/") {
			return pfx
		}
	}
	return ""
}

func matchTrailingVersionPrefix(p string) string {
	lower := strings.ToLower(strings.TrimRight(p, "/"))
	for _, pfx := range knownAPIVersionPrefixes {
		if lower == pfx || strings.HasSuffix(lower, pfx) {
			return pfx
		}
	}
	return ""
}

func needsDefaultV1Prefix(relPath string) bool {
	lower := strings.ToLower(relPath)
	for _, ep := range defaultV1Endpoints {
		if lower == ep || strings.HasPrefix(lower, ep+"/") {
			return true
		}
	}
	return false
}

// dedupEndpointJoin detects when basePath already contains the target endpoint pasted by the user.
// Examples:
//   - basePath="/v1/chat/completions", relPath="/v1/chat/completions" -> "/v1/chat/completions"
//   - basePath="/v1/chat/completions", relPath="/chat/completions"    -> "/v1/chat/completions"
//   - basePath="/openai/v1/images/generations", relPath="/v1/images/generations" -> "/openai/v1/images/generations"
//   - basePath="/v1/videos", relPath="/v1/videos/vid_123"             -> "/v1/videos/vid_123"
func dedupEndpointJoin(basePath, relPath string) (string, bool) {
	if basePath == "" || relPath == "" {
		return "", false
	}
	lb := strings.ToLower(strings.TrimRight(basePath, "/"))
	lr := strings.ToLower(strings.TrimRight(relPath, "/"))
	if lb == "" || lr == "" {
		return "", false
	}
	if lb == lr || strings.HasSuffix(lb, lr) {
		return basePath, true
	}
	// Strip version prefix from relPath and compare endpoint tail (e.g. /chat/completions)
	relTail := relPath
	if rp := matchLeadingVersionPrefix(relPath); rp != "" {
		relTail = relPath[len(rp):]
	}
	lTail := strings.ToLower(strings.TrimRight(relTail, "/"))
	if lTail != "" && lTail != "/" {
		if strings.HasSuffix(lb, lTail) {
			return basePath, true
		}
		// Handle sub-resource poll/result paths when user pasted collection endpoint into BaseURL:
		// e.g. basePath="/v1/videos", relPath="/v1/videos/task_123"
		if strings.HasPrefix(lr, lb+"/") {
			return relPath, true
		}
		// e.g. basePath="/proxy/v1/videos", relPath="/v1/videos/task_123"
		parts := strings.Split(strings.Trim(lTail, "/"), "/")
		if len(parts) >= 2 {
			collectionTail := "/" + parts[0]
			if strings.HasSuffix(lb, collectionTail) {
				rest := relTail[len(collectionTail):]
				return basePath + rest, true
			}
		}
	}
	return "", false
}

func isLikelyLocalHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return false
}

// IsLocalProviderID returns true for provider protocols explicitly designed for local model runtimes.
func IsLocalProviderID(providerID string) bool {
	p := strings.ToLower(strings.TrimSpace(providerID))
	switch p {
	case "ollama-chat", "ollama", "vllm-chat", "vllm", "localai-chat", "localai", "lmstudio", "newapi-chat":
		return true
	default:
		return false
	}
}

// ValidateEndpointURL enforces controllable SSRF protection:
//   - Always allows legal public https:// and http:// endpoints;
//   - Always blocks dangerous schemes (file://, gopher://) and cloud instance metadata endpoints (169.254.169.254);
//   - Blocks loopback/private LAN hosts unless allowLocal is true (supporting Ollama / LM Studio explicitly).
func ValidateEndpointURL(rawURL string, allowLocal bool) error {
	clean := SanitizeInputText(rawURL)
	if clean == "" {
		return errors.New("目标地址不能为空")
	}
	if strings.HasPrefix(strings.ToLower(clean), "local://") {
		return nil
	}
	u, err := url.Parse(clean)
	if err != nil {
		return fmt.Errorf("无效的目标地址: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("不支持的请求协议 %q（仅允许 http / https）", u.Scheme)
	}
	host := strings.Trim(strings.ToLower(strings.TrimSpace(u.Hostname())), "[]")
	if host == "" {
		return errors.New("目标地址缺少主机名")
	}
	// Always block cloud metadata SSRF targets even when allowLocal is enabled.
	if host == "169.254.169.254" || host == "169.254.170.2" || host == "100.100.100.200" ||
		host == "metadata.google.internal" || host == "metadata.goog" || host == "metadata.azure.internal" {
		return fmt.Errorf("安全策略拦截：禁止访问云元数据敏感地址 (%s)", host)
	}
	if allowLocal {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return fmt.Errorf("已拦截本机/内网地址 (%s)；如需连接本地 Ollama / LM Studio 等模型服务，请开启「允许本地端点 (allowLocalEndpoint)」", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("已拦截本机/私网 IP (%s)；如需连接本地 Ollama / LM Studio 等模型服务，请开启「允许本地端点 (allowLocalEndpoint)」", host)
		}
	}
	return nil
}

// NewResilientHTTPClient builds a robust HTTP client respecting system proxy environment variables
// (HTTP_PROXY / HTTPS_PROXY / NO_PROXY) with sensible dial/TLS/header/overall timeouts for AI generation.
func NewResilientHTTPClient(overallTimeout time.Duration) *http.Client {
	if overallTimeout <= 0 {
		overallTimeout = 180 * time.Second
	}
	respHeaderTimeout := 90 * time.Second
	if overallTimeout < respHeaderTimeout {
		respHeaderTimeout = overallTimeout
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: respHeaderTimeout,
		ExpectContinueTimeout: 2 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   overallTimeout,
	}
}

// ApplyProviderAuth attaches authentication headers/query/signatures for all supported AI model providers.
// It cleans repeated "Bearer " prefixes and copy-paste whitespace automatically.
func ApplyProviderAuth(req *http.Request, prov *ManifestProvider, creds map[string]string) error {
	if req == nil || len(creds) == 0 {
		return nil
	}
	authSpec := ManifestAuth{}
	if prov != nil {
		authSpec = prov.Auth
	}
	authType := strings.ToLower(strings.TrimSpace(authSpec.Type))
	if authType == "none" {
		return nil
	}

	field := defaultStr(authSpec.Field, "apiKey")
	rawKey := lookupCred(creds, field, "apiKey", "api_key", "key", "token")
	secretVal := lookupCred(creds, authSpec.SecretField, "secretKey", "secret_key", "secret")

	// Infer auth type if manifest didn't specify one explicitly
	if authType == "" {
		authType = "bearer"
	}

	switch authType {
	case "bearer":
		key := CleanAPIKey(rawKey)
		if key == "" {
			return nil
		}
		hdr := defaultStr(authSpec.Header, "Authorization")
		pfx := authSpec.Prefix
		if pfx == "" {
			pfx = "Bearer "
		}
		// Prevent duplicate custom prefixes too
		val := key
		if !strings.HasPrefix(strings.ToLower(val), strings.ToLower(pfx)) {
			val = pfx + val
		}
		req.Header.Set(hdr, val)
		return nil

	case "anthropic", "claude":
		key := CleanAPIKey(rawKey)
		if key == "" {
			return nil
		}
		hdr := defaultStr(authSpec.Header, "x-api-key")
		req.Header.Set(hdr, key)
		if req.Header.Get("anthropic-version") == "" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		return nil

	case "google-api-key", "gemini":
		key := CleanAPIKey(rawKey)
		if key == "" {
			return nil
		}
		hdr := defaultStr(authSpec.Header, "x-goog-api-key")
		req.Header.Set(hdr, key)
		return nil

	case "header", "api-key", "apikey":
		key := CleanAPIKey(rawKey)
		if key == "" {
			return nil
		}
		hdr := defaultStr(authSpec.Header, "x-api-key")
		pfx := authSpec.Prefix
		val := key
		if pfx != "" && !strings.HasPrefix(strings.ToLower(val), strings.ToLower(pfx)) {
			val = pfx + val
		}
		req.Header.Set(hdr, val)
		return nil

	case "query":
		key := CleanAPIKey(rawKey)
		if key == "" {
			return nil
		}
		qName := defaultStr(authSpec.Query, defaultStr(authSpec.Field, "key"))
		q := req.URL.Query()
		q.Set(qName, authSpec.Prefix+key)
		req.URL.RawQuery = q.Encode()
		return nil

	case "basic":
		key := CleanAPIKey(rawKey)
		user := defaultStr(authSpec.Username, lookupCred(creds, "username", "user"))
		pass := secretVal
		if user == "" {
			user = key
		} else if pass == "" {
			pass = key
		}
		token := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
		req.Header.Set("Authorization", "Basic "+token)
		return nil

	case "volcengine-v4":
		ak := CleanAPIKey(rawKey)
		sk := SanitizeInputText(secretVal)
		if ak != "" && sk != "" {
			return signVolcengineV4(req, ak, sk, authSpec)
		}
		// Fallback for OpenAI/Ark-style relay channels that only supply a single Bearer token
		if ak != "" {
			req.Header.Set("Authorization", "Bearer "+ak)
		}
		return nil

	case "aws-sigv4":
		ak := CleanAPIKey(rawKey)
		sk := SanitizeInputText(secretVal)
		return signAWSV4(req, ak, sk, authSpec)

	case "tc3":
		sid := CleanAPIKey(rawKey)
		sk := SanitizeInputText(secretVal)
		return signTencentTC3(req, sid, sk, authSpec)

	default:
		key := CleanAPIKey(rawKey)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		return nil
	}
}

func lookupCred(creds map[string]string, names ...string) string {
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		if v, ok := creds[n]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		for k, v := range creds {
			if strings.EqualFold(k, n) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func readAndRewindBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	var r io.ReadCloser
	var err error
	if req.GetBody != nil {
		r, err = req.GetBody()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	}
	data, err := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(data))
	return data, err
}

func hmacSHA256Bytes(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func canonicalHeadersForSigV4(req *http.Request) (string, string) {
	vals := map[string]string{"host": strings.ToLower(req.URL.Host)}
	for name, entries := range req.Header {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "authorization" || lower == "user-agent" || lower == "content-length" || lower == "expect" {
			continue
		}
		cleaned := make([]string, 0, len(entries))
		for _, e := range entries {
			cleaned = append(cleaned, strings.Join(strings.Fields(e), " "))
		}
		vals[lower] = strings.Join(cleaned, ",")
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(vals[k])
		b.WriteByte('\n')
	}
	return b.String(), strings.Join(keys, ";")
}

func signVolcengineV4(req *http.Request, accessKey, secretKey string, auth ManifestAuth) error {
	payload, err := readAndRewindBody(req)
	if err != nil {
		return err
	}
	service := defaultStr(auth.Service, "cv")
	region := defaultStr(auth.Region, "cn-north-1")
	now := time.Now().UTC()
	xDate := now.Format("20060102T150405Z")
	shortDate := now.Format("20060102")
	payloadHash := sha256HexBytes(payload)

	req.Header.Set("X-Date", xDate)
	req.Header.Set("X-Content-Sha256", payloadHash)

	canonicalHeaders, signedHeaders := canonicalHeadersForSigV4(req)
	canonicalReq := strings.Join([]string{
		req.Method,
		defaultStr(req.URL.EscapedPath(), "/"),
		req.URL.Query().Encode(),
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := strings.Join([]string{shortDate, region, service, "request"}, "/")
	stringToSign := strings.Join([]string{
		"HMAC-SHA256",
		xDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	kDate := hmacSHA256Bytes([]byte(secretKey), shortDate)
	kRegion := hmacSHA256Bytes(kDate, region)
	kService := hmacSHA256Bytes(kRegion, service)
	kSigning := hmacSHA256Bytes(kService, "request")
	sig := hex.EncodeToString(hmacSHA256Bytes(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, sig))
	return nil
}

func signAWSV4(req *http.Request, accessKey, secretKey string, auth ManifestAuth) error {
	if accessKey == "" || secretKey == "" {
		return errors.New("AWS SigV4 鉴权需要同时配置 Access Key ID 与 Secret Key")
	}
	service := defaultStr(auth.Service, "bedrock")
	region := strings.TrimSpace(auth.Region)
	if region == "" {
		parts := strings.Split(strings.ToLower(req.URL.Hostname()), ".")
		for i, p := range parts {
			if strings.HasPrefix(p, service) && i+1 < len(parts) {
				region = parts[i+1]
				break
			}
		}
	}
	if region == "" {
		region = "us-east-1"
	}
	payload, err := readAndRewindBody(req)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256HexBytes(payload)

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders, signedHeaders := canonicalHeadersForSigV4(req)
	canonicalReq := strings.Join([]string{
		req.Method,
		defaultStr(req.URL.EscapedPath(), "/"),
		req.URL.Query().Encode(),
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	kDate := hmacSHA256Bytes([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256Bytes(kDate, region)
	kService := hmacSHA256Bytes(kRegion, service)
	kSigning := hmacSHA256Bytes(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256Bytes(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, sig))
	return nil
}

func signTencentTC3(req *http.Request, secretID, secretKey string, auth ManifestAuth) error {
	if secretID == "" || secretKey == "" {
		return errors.New("腾讯云 TC3 鉴权需要同时配置 SecretId 与 SecretKey")
	}
	service := defaultStr(auth.Service, "hunyuan")
	payload, err := readAndRewindBody(req)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	ts := now.Unix()
	dateStamp := now.Format("2006-01-02")
	ct := defaultStr(req.Header.Get("Content-Type"), "application/json")
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-TC-Timestamp", strconv.FormatInt(ts, 10))
	if r := strings.TrimSpace(auth.Region); r != "" {
		req.Header.Set("X-TC-Region", r)
	}
	canonicalHeaders := "content-type:" + strings.ToLower(strings.TrimSpace(ct)) + "\n" +
		"host:" + strings.ToLower(req.URL.Host) + "\n"
	signedHeaders := "content-type;host"
	canonicalReq := strings.Join([]string{
		req.Method,
		defaultStr(req.URL.EscapedPath(), "/"),
		req.URL.Query().Encode(),
		canonicalHeaders,
		signedHeaders,
		sha256HexBytes(payload),
	}, "\n")
	scope := dateStamp + "/" + service + "/tc3_request"
	stringToSign := strings.Join([]string{
		"TC3-HMAC-SHA256",
		strconv.FormatInt(ts, 10),
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	kDate := hmacSHA256Bytes([]byte("TC3"+secretKey), dateStamp)
	kService := hmacSHA256Bytes(kDate, service)
	kSigning := hmacSHA256Bytes(kService, "tc3_request")
	sig := hex.EncodeToString(hmacSHA256Bytes(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		secretID, scope, signedHeaders, sig))
	return nil
}

// ExtractUpstreamErrorDetails parses upstream error code and message from JSON, plain text, or HTML gateway bodies.
func ExtractUpstreamErrorDetails(raw []byte) (code string, msg string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err == nil && m != nil {
		for _, p := range []string{
			"error.code", "error.type", "code", "status_code",
			"data.error.code", "base_resp.status_code",
		} {
			if s := strings.TrimSpace(exprString(lookupDotPath(m, p))); s != "" && s != "0" {
				code = s
				break
			}
		}
		for _, p := range []string{
			"error.message", "error.msg", "message", "msg", "detail",
			"data.error.message", "data.message", "output.message",
			"base_resp.status_msg", "fail_reason", "error_description",
		} {
			if s := strings.TrimSpace(exprString(lookupDotPath(m, p))); s != "" {
				msg = s
				break
			}
		}
		if msg == "" {
			if s, ok := m["error"].(string); ok && strings.TrimSpace(s) != "" {
				msg = strings.TrimSpace(s)
			}
		}
		if msg != "" || code != "" {
			return code, truncateDiagnosticText(msg, 360)
		}
	}
	text := string(trimmed)
	lower := strings.ToLower(text)
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype html") {
		// Extract <title> if present for readable gateway error summary
		if start := strings.Index(lower, "<title>"); start >= 0 {
			rest := text[start+len("<title>"):]
			if end := strings.Index(strings.ToLower(rest), "</title>"); end >= 0 {
				title := strings.TrimSpace(rest[:end])
				if title != "" {
					return "html_response", "上游返回 HTML 页面: " + truncateDiagnosticText(title, 200)
				}
			}
		}
		return "html_response", "上游返回了 HTML 页面而非 JSON 接口响应"
	}
	return "", truncateDiagnosticText(strings.Join(strings.Fields(text), " "), 360)
}

func truncateDiagnosticText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

// DiagnoseNetworkError maps transport / DNS / TLS / TCP / timeout errors into a structured ConnectionDiagnostic.
func DiagnoseNetworkError(resolvedURL string, err error, latencyMs int64) ConnectionDiagnostic {
	diag := ConnectionDiagnostic{
		Stage:       "tcp",
		ResolvedURL: resolvedURL,
		LatencyMs:   latencyMs,
	}
	if err == nil {
		diag.Stage = "ok"
		return diag
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	diag.UpstreamMessage = truncateDiagnosticText(msg, 360)

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) || strings.Contains(lower, "no such host") || strings.Contains(lower, "lookup ") {
		diag.Stage = "dns"
		diag.ActionableHint = "域名 DNS 解析失败，请检查 BaseURL 域名拼写是否正确、本地网络连通性，或是否需要开启系统代理 (HTTP_PROXY / HTTPS_PROXY)"
		return diag
	}

	var unknownAuthErr x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalidErr x509.CertificateInvalidError
	if errors.As(err, &unknownAuthErr) || errors.As(err, &hostErr) || errors.As(err, &certInvalidErr) ||
		strings.Contains(lower, "tls:") || strings.Contains(lower, "x509:") || strings.Contains(lower, "certificate") {
		diag.Stage = "tls"
		diag.ActionableHint = "TLS/HTTPS 握手或证书校验失败，请确认中转站证书有效、协议头 http/https 匹配，或检查代理工具的 TLS 拦截设置"
		return diag
	}

	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") {
		diag.Stage = "timeout"
		diag.ActionableHint = "连接或等待上游首包响应超时，请检查科学上网/代理配置，或更换延迟更低的中转线路"
		return diag
	}

	if strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused") {
		diag.Stage = "tcp"
		diag.ActionableHint = "目标主机拒绝 TCP 连接，请确认端口是否正确、本地模型服务（如 Ollama/NewAPI）或代理软件已启动"
		return diag
	}

	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(lower, "connection reset") {
		diag.Stage = "tcp"
		diag.ActionableHint = "网络连接被上游或中间网关提前断开，请检查代理稳定性或中转站并发限流设置"
		return diag
	}

	diag.ActionableHint = "无法连接到目标 API 服务器，请检查 BaseURL、本机网络及代理环境变量配置"
	return diag
}

// DiagnoseHTTPStatus builds a structured ConnectionDiagnostic for non-2xx HTTP responses.
func DiagnoseHTTPStatus(resolvedURL string, statusCode int, rawBody []byte, latencyMs int64) ConnectionDiagnostic {
	code, msg := ExtractUpstreamErrorDetails(rawBody)
	if msg == "" {
		msg = fmt.Sprintf("上游接口返回 HTTP %d (%s)", statusCode, http.StatusText(statusCode))
	}
	lowerMsg := strings.ToLower(msg + " " + code)

	diag := ConnectionDiagnostic{
		ResolvedURL:     resolvedURL,
		HTTPStatus:      statusCode,
		UpstreamCode:    code,
		UpstreamMessage: msg,
		LatencyMs:       latencyMs,
	}

	switch {
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		diag.Stage = "auth"
		diag.ActionableHint = "检测到 API Key 鉴权失败 (HTTP 401/403)，请检查密钥是否过期、权限是否足够，或是否误选了渠道协议（如 OpenAI / Anthropic / Gemini 鉴权头不同）"
	case statusCode == http.StatusPaymentRequired:
		diag.Stage = "quota"
		diag.ActionableHint = "上游 API 账户余额或额度不足 (HTTP 402)，请前往对应模型平台或中转站充值后重试"
	case statusCode == http.StatusNotFound || statusCode == http.StatusMethodNotAllowed:
		diag.Stage = "endpoint_404"
		diag.ActionableHint = "检测到接口路径返回 404/405，建议确认 BaseURL 是否填写正确（无需重复填 /v1/chat/completions）、或所选协议插件与该中转站是否匹配"
	case statusCode == http.StatusTooManyRequests:
		if strings.Contains(lowerMsg, "quota") || strings.Contains(lowerMsg, "insufficient") ||
			strings.Contains(lowerMsg, "balance") || strings.Contains(lowerMsg, "余额") || strings.Contains(lowerMsg, "credit") {
			diag.Stage = "quota"
			diag.ActionableHint = "上游账户额度已用尽或余额不足，请检查 API 账户配额"
		} else {
			diag.Stage = "rate_limit"
			diag.ActionableHint = "触发上游接口限流 (HTTP 429)，请稍候片刻重试或降低并发任务数"
		}
	case statusCode >= 500:
		diag.Stage = "upstream_5xx"
		diag.ActionableHint = fmt.Sprintf("上游模型服务或中转站返回服务端错误 (HTTP %d)，建议稍后重试或切换备用渠道", statusCode)
	default:
		// 400 / 422 etc.
		if strings.Contains(lowerMsg, "quota") || strings.Contains(lowerMsg, "balance") || strings.Contains(lowerMsg, "余额") {
			diag.Stage = "quota"
			diag.ActionableHint = "上游返回余额/配额不足错误，请充值后重试"
		} else if strings.Contains(lowerMsg, "model") && (strings.Contains(lowerMsg, "not found") ||
			strings.Contains(lowerMsg, "does not exist") || strings.Contains(lowerMsg, "not supported") ||
			strings.Contains(lowerMsg, "不存在") || strings.Contains(lowerMsg, "无可用渠道")) {
			diag.Stage = "endpoint_404"
			diag.ActionableHint = "所选模型 ID 不被当前渠道支持，请先使用「一键探测」拉取该中转站实际可用模型列表后再选择"
		} else if strings.Contains(lowerMsg, "invalid api key") || strings.Contains(lowerMsg, "api key") || strings.Contains(lowerMsg, "unauthorized") {
			diag.Stage = "auth"
			diag.ActionableHint = "上游提示 API Key 无效，请核对密钥及所选协议类型"
		} else {
			diag.Stage = "bad_request"
			diag.ActionableHint = "上游拒绝了当前请求参数，请核对模型名称、所选协议插件与提示词/尺寸参数是否兼容"
		}
	}
	return diag
}
