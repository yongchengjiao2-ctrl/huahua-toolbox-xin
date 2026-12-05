package yingce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	ParserModeUserAI                = "user_ai"
	ParserModeDeterministic         = "deterministic"
	ParserModeDeterministicFallback = "deterministic_fallback"

	maxRemoteDocBytes  = 1 << 20 // 1 MiB
	remoteDocTimeout   = 15 * time.Second
	maxDocCharsForAI   = 48000
	aiAnalysisTimeout  = 45 * time.Second
	maxRemoteRedirects = 3
)

// DeployPluginFromDocRequest configures AI-assisted or deterministic API documentation parsing
// and optional one-click hot deployment + channel save + live connectivity probe.
type DeployPluginFromDocRequest struct {
	DocText            string       `json:"docText,omitempty"`
	DocURL             string       `json:"docUrl,omitempty"`
	PluginName         string       `json:"pluginName,omitempty"`
	PluginID           string       `json:"pluginId,omitempty"`
	Capability         string       `json:"capability,omitempty"` // auto | text | image | video | audio
	UseAIChannelID     string       `json:"useAiChannelId,omitempty"`
	AIBaseURL          string       `json:"aiBaseUrl,omitempty"`
	AIAPIKey           string       `json:"aiApiKey,omitempty"`
	AIModel            string       `json:"aiModel,omitempty"`
	APIKey             string       `json:"apiKey,omitempty"`
	SecretKey          string       `json:"secretKey,omitempty"`
	TestModel          string       `json:"testModel,omitempty"`
	ChannelName        string       `json:"channelName,omitempty"`
	ChannelScope       ChannelScope `json:"channelScope,omitempty"`
	DryRun             bool         `json:"dryRun,omitempty"`
	AllowLocalEndpoint bool         `json:"allowLocalEndpoint,omitempty"`
}

// ExtractedAPIParameter describes one request parameter extracted from API documentation.
type ExtractedAPIParameter struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Required     bool     `json:"required"`
	DefaultValue any      `json:"defaultValue,omitempty"`
	Description  string   `json:"description,omitempty"`
	MappedFrom   string   `json:"mappedFrom,omitempty"`
	EnumValues   []string `json:"enumValues,omitempty"`
	In           string   `json:"in,omitempty"` // body | query | header | path
}

// ExtractedResponseMapping describes dot-paths extracted from upstream response documentation.
type ExtractedResponseMapping struct {
	TaskIDPaths    []string `json:"taskIdPaths,omitempty"`
	StatusPaths    []string `json:"statusPaths,omitempty"`
	TextPaths      []string `json:"textPaths,omitempty"`
	ImageURLPaths  []string `json:"imageUrlPaths,omitempty"`
	VideoURLPaths  []string `json:"videoUrlPaths,omitempty"`
	AudioURLPaths  []string `json:"audioUrlPaths,omitempty"`
	ResultURLPaths []string `json:"resultUrlPaths,omitempty"`
	ErrorPaths     []string `json:"errorPaths,omitempty"`
	MessagePaths   []string `json:"messagePaths,omitempty"`
	BinaryPayload  bool     `json:"binaryPayload,omitempty"`
}

// ExtractedAPISpec is the structured API contract produced by Engine A (User AI) or Engine B (Deterministic).
type ExtractedAPISpec struct {
	Name            string                   `json:"name"`
	Description     string                   `json:"description,omitempty"`
	Capability      Capability               `json:"capability"`
	BaseURL         string                   `json:"baseUrl"`
	CreateMethod    string                   `json:"createMethod"`
	CreatePath      string                   `json:"createPath"`
	ContentType     string                   `json:"contentType,omitempty"`
	CreateHeaders   map[string]string        `json:"createHeaders,omitempty"`
	PollMethod      string                   `json:"pollMethod,omitempty"`
	PollPath        string                   `json:"pollPath,omitempty"`
	ResultMethod    string                   `json:"resultMethod,omitempty"`
	ResultPath      string                   `json:"resultPath,omitempty"`
	AuthType        string                   `json:"authType"`
	AuthHeader      string                   `json:"authHeader,omitempty"`
	AuthPrefix      string                   `json:"authPrefix,omitempty"`
	AuthQuery       string                   `json:"authQuery,omitempty"`
	Parameters      []ExtractedAPIParameter  `json:"parameters"`
	ResponseMapping ExtractedResponseMapping `json:"responseMapping"`
	Models          []string                 `json:"models,omitempty"`
	DocFormat       string                   `json:"docFormat,omitempty"`
}

// DeployPluginFromDocResult is returned by DeployPluginFromDoc.
type DeployPluginFromDocResult struct {
	OK             bool                `json:"ok"`
	ParserMode     string              `json:"parserMode"` // user_ai | deterministic | deterministic_fallback
	PluginID       string              `json:"pluginId"`
	ProviderID     string              `json:"providerId"`
	ExtractedSpec  ExtractedAPISpec    `json:"extractedSpec"`
	Manifest       Manifest            `json:"manifest"`
	ManifestJSON   string              `json:"manifestJson,omitempty"`
	Deployed       bool                `json:"deployed"`
	ManifestPath   string              `json:"manifestPath,omitempty"`
	SavedChannelID string              `json:"savedChannelId,omitempty"`
	ProbeResult    *ProbeChannelResult `json:"probeResult,omitempty"`
	Warnings       []string            `json:"warnings,omitempty"`
}

// DeployPluginFromDoc parses arbitrary API documentation (OpenAPI 3.x / Swagger 2.0 / cURL / Markdown / HTTP)
// via the user's own AI model (Engine A) or built-in offline deterministic parser (Engine B), compiles a
// standard yingce.plugin/v2 manifest, optionally hot-registers it into PluginRegistry without restart,
// and optionally creates + probes a live channel when credentials are provided.
func DeployPluginFromDoc(
	ctx context.Context,
	registry *Registry,
	channels *ChannelStore,
	dataDir string,
	userID string,
	isAdmin bool,
	req DeployPluginFromDocRequest,
) (DeployPluginFromDocResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var result DeployPluginFromDocResult

	// 1. Validate explicit pluginId early to immediately block path traversal attempts (e.g. "../evil").
	explicitPluginID := strings.TrimSpace(req.PluginID)
	if explicitPluginID != "" {
		if err := ValidatePluginID(explicitPluginID); err != nil {
			return result, err
		}
	}

	// Validate explicit capability if given.
	explicitCap := strings.ToLower(strings.TrimSpace(req.Capability))
	if explicitCap != "" && explicitCap != "auto" && !IsValidCapability(Capability(explicitCap)) {
		return result, fmt.Errorf("不支持的能力类型 %q（仅允许 auto|text|image|video|audio）", req.Capability)
	}

	// 2. Obtain documentation text (optional SSRF-protected remote docUrl + pasted docText).
	docText := strings.TrimSpace(req.DocText)
	if rawDocURL := SanitizeInputText(req.DocURL); rawDocURL != "" {
		fetched, fetchErr := fetchRemoteAPIDoc(ctx, rawDocURL)
		if fetchErr != nil {
			return result, fetchErr
		}
		if docText != "" {
			docText = fetched + "\n\n---\n用户补充说明:\n" + docText
		} else {
			docText = fetched
		}
	}
	if docText == "" {
		return result, errors.New("请提供接口文档内容 (docText) 或远程文档链接 (docUrl)")
	}

	// 3. Dual-engine parsing: Engine A (user's own AI) with graceful fallback to Engine B (deterministic).
	var (
		spec       ExtractedAPISpec
		parserMode string
		warnings   []string
	)

	useAI := strings.TrimSpace(req.UseAIChannelID) != "" || SanitizeInputText(req.AIBaseURL) != ""
	if useAI {
		aiSpec, aiWarnings, aiErr := analyzeDocWithUserAI(ctx, registry, channels, userID, req, docText)
		warnings = append(warnings, aiWarnings...)
		if aiErr == nil {
			parserMode = ParserModeUserAI
			spec = aiSpec
			// Enrich any minor omitted fields using deterministic parser without overriding AI findings.
			if detSpec, detErr := parseDocDeterministic(docText, req.Capability); detErr == nil {
				spec = mergeSpecMissingFields(spec, detSpec)
			}
		} else {
			warnings = append(warnings, fmt.Sprintf("自有 AI 解析未成功，已自动降级为内置确定性解析引擎（原因：%v）", aiErr))
			detSpec, detErr := parseDocDeterministic(docText, req.Capability)
			if detErr != nil {
				return result, fmt.Errorf("AI 解析失败 (%v)，且确定性文档解析也未能提取有效接口: %w", aiErr, detErr)
			}
			parserMode = ParserModeDeterministicFallback
			spec = detSpec
		}
	} else {
		detSpec, detErr := parseDocDeterministic(docText, req.Capability)
		if detErr != nil {
			return result, detErr
		}
		parserMode = ParserModeDeterministic
		spec = detSpec
	}

	// 4. Normalize extracted spec and resolve plugin/provider identifiers.
	spec, normWarnings := finalizeExtractedSpec(spec, req)
	warnings = append(warnings, normWarnings...)

	pluginName := strings.TrimSpace(req.PluginName)
	if pluginName == "" {
		pluginName = strings.TrimSpace(spec.Name)
	}
	if pluginName == "" {
		pluginName = deriveDefaultPluginName(spec)
	}
	spec.Name = pluginName

	pluginID := explicitPluginID
	if pluginID == "" {
		pluginID = generateSafePluginID(pluginName, spec)
	}
	if err := ValidatePluginID(pluginID); err != nil {
		return result, err
	}
	providerID := pluginID

	// Re-bind providerOptions mappings to final providerID.
	for i := range spec.Parameters {
		if strings.HasPrefix(spec.Parameters[i].MappedFrom, "providerOptions.") {
			spec.Parameters[i].MappedFrom = fmt.Sprintf("providerOptions.%s.%s", providerID, spec.Parameters[i].Name)
		}
	}

	// 5. Compile to standard yingce.plugin/v2 Manifest.
	manifest, err := CompileSpecToManifest(spec, pluginID, providerID, pluginName)
	if err != nil {
		return result, err
	}
	if err := ValidateDynamicManifest(&manifest); err != nil {
		return result, fmt.Errorf("生成的插件清单未通过规范校验: %w", err)
	}
	rawManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result, fmt.Errorf("序列化插件清单失败: %w", err)
	}

	result = DeployPluginFromDocResult{
		OK:            true,
		ParserMode:    parserMode,
		PluginID:      pluginID,
		ProviderID:    providerID,
		ExtractedSpec: spec,
		Manifest:      manifest,
		ManifestJSON:  string(rawManifest),
		Deployed:      false,
		Warnings:      dedupeStrings(warnings),
	}

	// Dry-run preview returns parsed parameters + manifest without writing disk or touching Registry/ChannelStore.
	if req.DryRun {
		return result, nil
	}

	// 6. Hot-register into PluginRegistry & atomically persist to <data-dir>/yingce_plugins/<pluginId>/manifest.json.
	if registry == nil {
		return result, errors.New("PluginRegistry 未初始化，无法执行热部署")
	}
	if err := registry.UpsertDynamicPlugin(dataDir, PluginPackage{
		SchemaVersion: SupportedAPIVersion,
		Manifest:      manifest,
	}); err != nil {
		return result, fmt.Errorf("动态插件热注册失败: %w", err)
	}
	result.Deployed = true
	if absPath, aErr := filepath.Abs(filepath.Join(dataDir, "yingce_plugins", pluginID, "manifest.json")); aErr == nil {
		result.ManifestPath = absPath
	} else {
		result.ManifestPath = filepath.Join(dataDir, "yingce_plugins", pluginID, "manifest.json")
	}

	// 7. Optional: if user supplied credentials (apiKey / secretKey), save channel & execute live ProbeChannel.
	cleanAPIKey := CleanAPIKey(req.APIKey)
	cleanSecretKey := SanitizeInputText(req.SecretKey)
	if (cleanAPIKey != "" || cleanSecretKey != "") && channels != nil {
		if strings.TrimSpace(spec.BaseURL) == "" {
			result.Warnings = appendUniqueStr(result.Warnings, "接口文档未提取到 BaseURL，已跳过自动创建渠道与连通性探测")
		} else if ssrfErr := ValidateEndpointURL(spec.BaseURL, req.AllowLocalEndpoint); ssrfErr != nil {
			result.Warnings = appendUniqueStr(result.Warnings, fmt.Sprintf("目标 BaseURL 未通过安全策略检查，已跳过自动建渠道与探活：%v", ssrfErr))
		} else {
			scope := ScopeUser
			if strings.EqualFold(strings.TrimSpace(string(req.ChannelScope)), string(ScopeSystem)) && isAdmin {
				scope = ScopeSystem
			}
			defaultModel := SanitizeInputText(req.TestModel)
			if defaultModel == "" && len(spec.Models) > 0 {
				defaultModel = spec.Models[0]
			}
			chName := strings.TrimSpace(req.ChannelName)
			if chName == "" {
				chName = pluginName + " (自动部署)"
			}
			creds := make(map[string]string)
			if cleanAPIKey != "" {
				creds["apiKey"] = cleanAPIKey
			}
			if cleanSecretKey != "" {
				creds["secretKey"] = cleanSecretKey
			}
			allowLocal := req.AllowLocalEndpoint
			savedCh, saveErr := channels.SaveChannel(userID, isAdmin, SaveChannelInput{
				Scope:              scope,
				Name:               chName,
				ProviderID:         providerID,
				BaseURL:            spec.BaseURL,
				ExecutionMode:      "upstream",
				DefaultModel:       defaultModel,
				AllowLocalEndpoint: &allowLocal,
				Enabled:            true,
				Credentials:        creds,
			})
			if saveErr != nil {
				result.Warnings = appendUniqueStr(result.Warnings, fmt.Sprintf("插件已热部署成功，但自动保存渠道失败：%v", saveErr))
			} else {
				result.SavedChannelID = savedCh.ID
				probeRes := channels.ProbeChannel(ctx, userID, isAdmin, ProbeChannelRequest{
					ChannelID:          savedCh.ID,
					ProviderID:         providerID,
					BaseURL:            spec.BaseURL,
					Model:              defaultModel,
					AllowLocalEndpoint: &allowLocal,
				})
				result.ProbeResult = &probeRes
				if !probeRes.Connected {
					hint := probeRes.Diagnostic.ActionableHint
					if hint == "" {
						hint = probeRes.Diagnostic.UpstreamMessage
					}
					result.Warnings = appendUniqueStr(result.Warnings, fmt.Sprintf("插件与渠道已保存，但自动连通探测未通过（stage=%s）：%s", probeRes.Diagnostic.Stage, hint))
				}
			}
		}
	}

	return result, nil
}

// =============================================================================
// Remote Document Fetcher (Strict Public-Only Anti-SSRF, 1 MiB, 15s Timeout)
// =============================================================================

func fetchRemoteAPIDoc(ctx context.Context, rawURL string) (string, error) {
	cleaned := SanitizeInputText(rawURL)
	if cleaned == "" {
		return "", errors.New("远程文档地址不能为空")
	}
	u, err := url.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("无效的远程文档地址: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("安全策略拦截：远程文档仅允许 http/https 协议（禁止 %q）", u.Scheme)
	}
	// Strictly block loopback, private LAN, link-local, and cloud metadata endpoints for docUrl.
	if err := ValidateEndpointURL(cleaned, false); err != nil {
		return "", fmt.Errorf("远程文档地址被 SSRF 防护拦截: %w", err)
	}

	fetchCtx, cancel := context.WithTimeout(ctx, remoteDocTimeout)
	defer cancel()

	client := newSSRFProtectedDocClient(remoteDocTimeout)
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, cleaned, nil)
	if err != nil {
		return "", fmt.Errorf("构造远程文档请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json, text/markdown, text/plain, */*;q=0.5")
	req.Header.Set("User-Agent", "Huahua-Yingce-DocDeployer/6.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("拉取远程接口文档失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("拉取远程接口文档返回 HTTP %d (%s)", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	limited := io.LimitReader(resp.Body, maxRemoteDocBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return "", fmt.Errorf("读取远程接口文档响应失败: %w", err)
	}
	if len(raw) > maxRemoteDocBytes {
		return "", fmt.Errorf("远程接口文档体积超过安全上限 (%d 字节 / 1MB)", maxRemoteDocBytes)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", errors.New("远程接口文档内容为空")
	}
	return text, nil
}

func newSSRFProtectedDocClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		Proxy: nil, // Do not bypass SSRF IP check via untrusted proxy for docUrl
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("无效目标主机: %w", err)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("域名 %q 未解析到有效 IP", host)
			}
			var safeIP net.IP
			for _, ipAddr := range ips {
				if isDisallowedPublicIP(ipAddr.IP) {
					return nil, fmt.Errorf("安全策略拦截：域名 %q 解析到了非公网/受限 IP (%s)", host, ipAddr.IP.String())
				}
				if safeIP == nil {
					safeIP = ipAddr.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          10,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRemoteRedirects {
				return errors.New("远程文档重定向次数过多")
			}
			if err := ValidateEndpointURL(req.URL.String(), false); err != nil {
				return fmt.Errorf("重定向目标被 SSRF 防护拦截: %w", err)
			}
			return nil
		},
	}
}

func isDisallowedPublicIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Block 100.64.0.0/10 (Carrier-Grade NAT / Alibaba Cloud metadata 100.100.100.200)
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// Block 0.0.0.0/8
		if ip4[0] == 0 {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// =============================================================================
// Engine A: User's Own AI Document Analyzer
// =============================================================================

type resolvedAIConfig struct {
	BaseURL    string
	Model      string
	Family     string // openai | anthropic | gemini
	Provider   *ManifestProvider
	Creds      map[string]string
	AllowLocal bool
	Client     *http.Client
}

func analyzeDocWithUserAI(
	ctx context.Context,
	registry *Registry,
	channels *ChannelStore,
	userID string,
	req DeployPluginFromDocRequest,
	docText string,
) (ExtractedAPISpec, []string, error) {
	var warnings []string

	aiCfg, err := resolveUserAIConfig(registry, channels, userID, req)
	if err != nil {
		return ExtractedAPISpec{}, warnings, err
	}
	if err := ValidateEndpointURL(aiCfg.BaseURL, aiCfg.AllowLocal); err != nil {
		return ExtractedAPISpec{}, warnings, fmt.Errorf("AI 解析渠道地址被安全策略拦截: %w", err)
	}

	inputDoc := docText
	docRunes := []rune(inputDoc)
	if len(docRunes) > maxDocCharsForAI {
		inputDoc = string(docRunes[:maxDocCharsForAI]) + "\n...(文档超长已截断)..."
		warnings = append(warnings, fmt.Sprintf("接口文档超过 %d 字符，已截断后送入用户 AI 分析", maxDocCharsForAI))
	}

	aiCtx, cancel := context.WithTimeout(ctx, aiAnalysisTimeout)
	defer cancel()

	systemPrompt := buildAIDocAnalysisSystemPrompt()
	userPrompt := buildAIDocAnalysisUserPrompt(req, inputDoc)

	httpReq, err := buildAIAnalysisHTTPRequest(aiCtx, aiCfg, systemPrompt, userPrompt)
	if err != nil {
		return ExtractedAPISpec{}, warnings, err
	}

	client := aiCfg.Client
	if client == nil {
		client = NewResilientHTTPClient(aiAnalysisTimeout)
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return ExtractedAPISpec{}, warnings, fmt.Errorf("调用用户 AI 渠道失败: %w", err)
	}
	rawBody, rErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if rErr != nil {
		return ExtractedAPISpec{}, warnings, fmt.Errorf("读取用户 AI 响应失败: %w", rErr)
	}

	parsedResp, pErr := ParseUpstreamResponseWithDiagnostic(aiCfg.Provider, httpReq.URL.String(), resp.StatusCode, rawBody, resp.Header.Get("Content-Type"), "", 0)
	if pErr != nil {
		return ExtractedAPISpec{}, warnings, fmt.Errorf("用户 AI 接口返回异常: %w", pErr)
	}

	content := strings.TrimSpace(parsedResp.Text)
	if content == "" {
		return ExtractedAPISpec{}, warnings, errors.New("用户 AI 返回了空内容，未输出结构化 JSON")
	}

	jsonPayload, ok := extractJSONBlockFromAIText(content)
	if !ok {
		return ExtractedAPISpec{}, warnings, errors.New("用户 AI 输出中未找到合法 JSON 对象")
	}

	spec, decErr := decodeAIExtractedSpec(jsonPayload)
	if decErr != nil {
		return ExtractedAPISpec{}, warnings, fmt.Errorf("校验用户 AI 返回的接口结构失败: %w", decErr)
	}
	if strings.TrimSpace(spec.CreatePath) == "" && strings.TrimSpace(spec.BaseURL) == "" && len(spec.Parameters) == 0 {
		return ExtractedAPISpec{}, warnings, errors.New("用户 AI 返回的 JSON 缺少核心端点与参数信息")
	}
	if spec.DocFormat == "" {
		spec.DocFormat = detectDocFormatHint(docText)
	}
	return spec, warnings, nil
}

func resolveUserAIConfig(registry *Registry, channels *ChannelStore, userID string, req DeployPluginFromDocRequest) (*resolvedAIConfig, error) {
	var client *http.Client
	if channels != nil {
		channels.mu.RLock()
		client = channels.httpClient
		channels.mu.RUnlock()
	}

	if chID := strings.TrimSpace(req.UseAIChannelID); chID != "" {
		if channels == nil {
			return nil, errors.New("ChannelStore 未初始化，无法使用已有 AI 渠道")
		}
		chRec, creds, err := channels.ResolveForTask(userID, chID, "")
		if err != nil {
			return nil, fmt.Errorf("无法解析指定的 AI 渠道 (%s): %w", chID, err)
		}
		if strings.EqualFold(chRec.ExecutionMode, "local_synth") || strings.HasPrefix(strings.ToLower(chRec.BaseURL), "local://") {
			return nil, fmt.Errorf("渠道 [%s] 为本地演练模式，非真实 LLM 渠道", chRec.Name)
		}
		normBase, err := NormalizeBaseURL(chRec.BaseURL)
		if err != nil {
			return nil, err
		}
		var prov *ManifestProvider
		if registry != nil && chRec.ProviderID != "" && chRec.ProviderID != "*" {
			if desc, ok := registry.FindProvider(chRec.ProviderID); ok {
				cp := desc.Provider
				prov = &cp
			}
		}
		family := detectProbeProtocolFamily(prov, chRec.ProviderID, "", normBase)
		authProv := buildProbeAuthProvider(prov, family)
		model := SanitizeInputText(req.AIModel)
		if model == "" {
			model = SanitizeInputText(chRec.DefaultModel)
		}
		if model == "" {
			model = defaultProbeModelForFamily(family, chRec.ProviderID)
		}
		return &resolvedAIConfig{
			BaseURL:    normBase,
			Model:      model,
			Family:     family,
			Provider:   authProv,
			Creds:      creds,
			AllowLocal: req.AllowLocalEndpoint || chRec.AllowLocalEndpoint || IsLocalProviderID(chRec.ProviderID),
			Client:     client,
		}, nil
	}

	normBase, err := NormalizeBaseURL(req.AIBaseURL)
	if err != nil {
		return nil, fmt.Errorf("无效的 AI 解析接口地址 (aiBaseUrl): %w", err)
	}
	family := detectProbeProtocolFamily(nil, "", "", normBase)
	authProv := buildProbeAuthProvider(nil, family)
	creds := make(map[string]string)
	if cleanKey := CleanAPIKey(req.AIAPIKey); cleanKey != "" {
		creds["apiKey"] = cleanKey
	}
	model := SanitizeInputText(req.AIModel)
	if model == "" {
		model = defaultProbeModelForFamily(family, "")
	}
	return &resolvedAIConfig{
		BaseURL:    normBase,
		Model:      model,
		Family:     family,
		Provider:   authProv,
		Creds:      creds,
		AllowLocal: req.AllowLocalEndpoint,
		Client:     client,
	}, nil
}

func buildAIDocAnalysisSystemPrompt() string {
	return strings.TrimSpace(`你是「影策无限画布 (yingce.plugin/v2)」协议编译专家。
你的任务是完整阅读用户提供的第三方 AI 模型 API 接口文档，并提取出严格、精准、可直接部署执行的 JSON 结构规范。

必须仅返回一个合法 JSON 对象，不要附加任何解释性文字。JSON 字段结构如下：
{
  "name": "API 服务或模型名称",
  "description": "一句话中文简介",
  "capability": "text | image | video | audio",
  "baseUrl": "https://api.example.com（域名根地址，不要包含具体 action 路径）",
  "createMethod": "POST",
  "createPath": "/v1/xxx（相对路径，以 / 开头）",
  "contentType": "application/json 或 multipart/form-data",
  "createHeaders": {"可选额外固定业务头": "值"},
  "pollMethod": "GET（异步任务时填写，否则空字符串）",
  "pollPath": "/v1/tasks/{{taskId}}（异步任务查询路径，任务 ID 统一使用 {{taskId}} 占位符）",
  "resultMethod": "GET（可选结果下载端点）",
  "resultPath": "/v1/tasks/{{taskId}}/content（可选）",
  "authType": "bearer | anthropic | google-api-key | header | query | basic | none",
  "authHeader": "当 authType 为 header/bearer/anthropic 时填写自定义头名如 X-API-Key",
  "authPrefix": "可选前缀如 Bearer ",
  "authQuery": "当 authType 为 query 时填写参数名如 key",
  "parameters": [
    {
      "name": "上游 API 原始参数名",
      "type": "string | integer | number | boolean | array | object | media[]",
      "required": true,
      "defaultValue": null,
      "description": "参数用途说明",
      "mappedFrom": "prompt | model | messages | instructions | aspectRatio | resolution | duration | quality | imageCount | images | videos | audios | generateAudio | watermark | extra.<name>",
      "enumValues": ["可选枚举值"],
      "in": "body | query | header"
    }
  ],
  "responseMapping": {
    "taskIdPaths": ["data.task_id", "task_id", "id"],
    "statusPaths": ["data.status", "status"],
    "textPaths": ["choices.0.message.content"],
    "imageUrlPaths": ["data.0.url"],
    "videoUrlPaths": ["data.output.video_url"],
    "audioUrlPaths": ["data.audio_url"],
    "resultUrlPaths": ["url"],
    "errorPaths": ["error.code"],
    "messagePaths": ["error.message"],
    "binaryPayload": false
  },
  "models": ["文档中提及的全部模型 ID"]
}

要求：
1. 必须完整列出文档中出现的所有入参，准确区分必填(required)与选填。
2. 若文档包含异步创建与状态查询两个端点，务必准确填写 pollMethod、pollPath（用 {{taskId}}）、taskIdPaths 和 statusPaths。
3. 严禁虚构文档中不存在的 BaseURL 或路径。`)
}

func buildAIDocAnalysisUserPrompt(req DeployPluginFromDocRequest, docText string) string {
	var sb strings.Builder
	sb.WriteString("请分析以下 API 接口文档并输出标准 JSON 规范：\n")
	if strings.TrimSpace(req.PluginName) != "" {
		sb.WriteString("期望插件名: " + strings.TrimSpace(req.PluginName) + "\n")
	}
	if capHint := strings.TrimSpace(req.Capability); capHint != "" && !strings.EqualFold(capHint, "auto") {
		sb.WriteString("目标能力类型提示: " + capHint + "\n")
	}
	sb.WriteString("\n=== 接口文档原文开始 ===\n")
	sb.WriteString(docText)
	sb.WriteString("\n=== 接口文档原文结束 ===")
	return sb.String()
}

func buildAIAnalysisHTTPRequest(ctx context.Context, cfg *resolvedAIConfig, systemPrompt, userPrompt string) (*http.Request, error) {
	var (
		targetURL string
		bodyBytes []byte
		err       error
	)

	switch cfg.Family {
	case "anthropic":
		targetURL, err = NormalizeEndpointURL(cfg.BaseURL, "/v1/messages", false)
		if err != nil {
			return nil, err
		}
		bodyBytes, _ = json.Marshal(map[string]any{
			"model":       cfg.Model,
			"max_tokens":  4096,
			"temperature": 0.1,
			"system":      systemPrompt,
			"messages": []map[string]any{
				{"role": "user", "content": userPrompt},
			},
		})

	case "gemini":
		escaped := strings.ReplaceAll(url.PathEscape(cfg.Model), "%2F", "/")
		targetURL, err = NormalizeEndpointURL(cfg.BaseURL, "/v1beta/models/"+escaped+":generateContent", false)
		if err != nil {
			return nil, err
		}
		bodyBytes, _ = json.Marshal(map[string]any{
			"systemInstruction": map[string]any{
				"parts": []map[string]any{{"text": systemPrompt}},
			},
			"contents": []map[string]any{
				{"role": "user", "parts": []map[string]any{{"text": userPrompt}}},
			},
			"generationConfig": map[string]any{
				"temperature":      0.1,
				"responseMimeType": "application/json",
			},
		})

	default:
		createPath := "/v1/chat/completions"
		originPath := false
		if cfg.Provider != nil && strings.TrimSpace(cfg.Provider.Create.Path) != "" {
			createPath = cfg.Provider.Create.Path
			originPath = cfg.Provider.Create.OriginPath
		}
		targetURL, err = NormalizeEndpointURL(cfg.BaseURL, createPath, originPath)
		if err != nil {
			return nil, err
		}
		bodyBytes, _ = json.Marshal(map[string]any{
			"model":       cfg.Model,
			"temperature": 0.1,
			"messages": []map[string]any{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": userPrompt},
			},
		})
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	captured := append([]byte(nil), bodyBytes...)
	httpReq.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(captured)), nil
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if cfg.Family == "anthropic" {
		httpReq.Header.Set("anthropic-version", "2023-06-01")
	}
	if err := ApplyProviderAuth(httpReq, cfg.Provider, cfg.Creds); err != nil {
		return nil, fmt.Errorf("附加用户 AI 渠道鉴权失败: %w", err)
	}
	return httpReq, nil
}

var (
	thinkTagRegex      = regexp.MustCompile(`(?is)<think>.*?</think>`)
	markdownFenceRegex = regexp.MustCompile("(?s)```(?:json|JSON)?\\s*\\n?(.*?)\\n?```")
)

// extractJSONBlockFromAIText strips reasoning tags and markdown code fences, then extracts
// the outermost balanced JSON object string.
func extractJSONBlockFromAIText(text string) (string, bool) {
	cleaned := strings.TrimSpace(thinkTagRegex.ReplaceAllString(text, ""))
	if cleaned == "" {
		return "", false
	}
	// First check fenced ```json ... ``` blocks
	matches := markdownFenceRegex.FindAllStringSubmatch(cleaned, -1)
	for _, m := range matches {
		if len(m) > 1 {
			candidate := strings.TrimSpace(m[1])
			if obj, ok := findOutermostJSONObject(candidate); ok {
				return obj, true
			}
		}
	}
	return findOutermostJSONObject(cleaned)
}

func findOutermostJSONObject(s string) (string, bool) {
	start := strings.IndexByte(s, '{')
	for start >= 0 {
		depth := 0
		inStr := false
		escaped := false
		for i := start; i < len(s); i++ {
			ch := s[i]
			if inStr {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					inStr = false
				}
				continue
			}
			switch ch {
			case '"':
				inStr = true
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					cand := strings.TrimSpace(s[start : i+1])
					if json.Valid([]byte(cand)) {
						return cand, true
					}
					break
				}
			}
		}
		next := strings.IndexByte(s[start+1:], '{')
		if next < 0 {
			break
		}
		start = start + 1 + next
	}
	return "", false
}

// decodeAIExtractedSpec decodes AI JSON output tolerantly (accepting minor field naming variations).
func decodeAIExtractedSpec(rawJSON string) (ExtractedAPISpec, error) {
	var spec ExtractedAPISpec
	if err := json.Unmarshal([]byte(rawJSON), &spec); err != nil {
		return ExtractedAPISpec{}, err
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &raw); err == nil && raw != nil {
		if spec.CreateMethod == "" {
			spec.CreateMethod = firstNonEmptyStr(raw, "method", "httpMethod", "create_method")
		}
		if spec.CreatePath == "" {
			spec.CreatePath = firstNonEmptyStr(raw, "path", "endpoint", "create_path")
		}
		if spec.BaseURL == "" {
			spec.BaseURL = firstNonEmptyStr(raw, "base_url", "host", "serverUrl")
		}
		if spec.PollMethod == "" {
			spec.PollMethod = firstNonEmptyStr(raw, "poll_method")
		}
		if spec.PollPath == "" {
			spec.PollPath = firstNonEmptyStr(raw, "poll_path", "statusPath", "queryPath")
		}
		if spec.AuthType == "" {
			spec.AuthType = firstNonEmptyStr(raw, "auth_type")
		}
		if spec.AuthHeader == "" {
			spec.AuthHeader = firstNonEmptyStr(raw, "auth_header", "headerName")
		}
		if spec.AuthQuery == "" {
			spec.AuthQuery = firstNonEmptyStr(raw, "auth_query", "queryParam")
		}
		if authObj, ok := raw["auth"].(map[string]any); ok {
			if spec.AuthType == "" {
				spec.AuthType = firstNonEmptyStr(authObj, "type", "scheme")
			}
			if spec.AuthHeader == "" {
				spec.AuthHeader = firstNonEmptyStr(authObj, "header", "name")
			}
			if spec.AuthPrefix == "" {
				spec.AuthPrefix = firstNonEmptyStr(authObj, "prefix")
			}
			if spec.AuthQuery == "" {
				spec.AuthQuery = firstNonEmptyStr(authObj, "query")
			}
		}
		// Tolerate single-string responseMapping paths returned by some LLMs
		if rmObj, ok := raw["responseMapping"].(map[string]any); ok {
			spec.ResponseMapping.TaskIDPaths = mergeStringListOrSingle(spec.ResponseMapping.TaskIDPaths, rmObj["taskIdPaths"], rmObj["taskIdPath"], rmObj["task_id_path"])
			spec.ResponseMapping.StatusPaths = mergeStringListOrSingle(spec.ResponseMapping.StatusPaths, rmObj["statusPaths"], rmObj["statusPath"], rmObj["status_path"])
			spec.ResponseMapping.TextPaths = mergeStringListOrSingle(spec.ResponseMapping.TextPaths, rmObj["textPaths"], rmObj["textPath"], rmObj["text_path"])
			spec.ResponseMapping.ImageURLPaths = mergeStringListOrSingle(spec.ResponseMapping.ImageURLPaths, rmObj["imageUrlPaths"], rmObj["imageUrlPath"], rmObj["image_url_path"])
			spec.ResponseMapping.VideoURLPaths = mergeStringListOrSingle(spec.ResponseMapping.VideoURLPaths, rmObj["videoUrlPaths"], rmObj["videoUrlPath"], rmObj["video_url_path"])
			spec.ResponseMapping.AudioURLPaths = mergeStringListOrSingle(spec.ResponseMapping.AudioURLPaths, rmObj["audioUrlPaths"], rmObj["audioUrlPath"], rmObj["audio_url_path"])
			spec.ResponseMapping.ResultURLPaths = mergeStringListOrSingle(spec.ResponseMapping.ResultURLPaths, rmObj["resultUrlPaths"], rmObj["resultUrlPath"], rmObj["result_url_path"])
		}
	}
	return spec, nil
}

func mergeStringListOrSingle(dst []string, vals ...any) []string {
	for _, v := range vals {
		switch tv := v.(type) {
		case string:
			if s := strings.TrimSpace(tv); s != "" {
				dst = appendUniqueStr(dst, s)
			}
		case []any:
			for _, item := range tv {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					dst = appendUniqueStr(dst, strings.TrimSpace(s))
				}
			}
		}
	}
	return dst
}

// =============================================================================
// Engine B: Zero-Dependency Deterministic Document Parser
// Supports: OpenAPI 3.x / Swagger 2.0 JSON, cURL commands, Raw HTTP, Markdown API docs
// =============================================================================

func parseDocDeterministic(docText string, capabilityHint string) (ExtractedAPISpec, error) {
	trimmed := strings.TrimSpace(docText)
	if trimmed == "" {
		return ExtractedAPISpec{}, errors.New("接口文档内容为空")
	}

	// 1. OpenAPI 3.x / Swagger 2.0 JSON (direct JSON or embedded inside a Markdown JSON fence)
	if oaRaw, ok := detectOpenAPIJSON(trimmed); ok {
		spec, err := parseOpenAPIDoc(oaRaw)
		if err == nil {
			spec.Capability = resolveCapability(capabilityHint, spec, trimmed)
			return spec, nil
		}
	}

	// 2. Pure cURL command(s)
	if isPrimaryCurlDoc(trimmed) {
		spec, err := parseCurlDoc(trimmed)
		if err == nil {
			spec.Capability = resolveCapability(capabilityHint, spec, trimmed)
			return spec, nil
		}
	}

	// 3. Raw HTTP message example (e.g. "POST /v1/images/generate HTTP/1.1\nHost: api.xxx.com\n...")
	if isRawHTTPMessage(trimmed) {
		spec, err := parseRawHTTPDoc(trimmed)
		if err == nil {
			spec.Capability = resolveCapability(capabilityHint, spec, trimmed)
			return spec, nil
		}
	}

	// 4. Markdown / plain-text API documentation
	spec, err := parseMarkdownDoc(trimmed)
	if err != nil {
		return ExtractedAPISpec{}, err
	}
	spec.Capability = resolveCapability(capabilityHint, spec, trimmed)
	return spec, nil
}

func detectDocFormatHint(docText string) string {
	t := strings.TrimSpace(docText)
	if _, ok := detectOpenAPIJSON(t); ok {
		if strings.Contains(t, `"swagger"`) {
			return "swagger2"
		}
		return "openapi3"
	}
	if isPrimaryCurlDoc(t) {
		return "curl"
	}
	if isRawHTTPMessage(t) {
		return "http"
	}
	return "markdown"
}

// -----------------------------------------------------------------------------
// B.1 OpenAPI 3.0 / Swagger 2.0 JSON Parser
// -----------------------------------------------------------------------------

func detectOpenAPIJSON(text string) (map[string]any, bool) {
	tryParse := func(raw string) (map[string]any, bool) {
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
			return nil, false
		}
		_, hasOA := obj["openapi"]
		_, hasSW := obj["swagger"]
		_, hasPaths := obj["paths"]
		if (hasOA || hasSW) && hasPaths {
			return obj, true
		}
		return nil, false
	}

	if strings.HasPrefix(text, "{") {
		if obj, ok := tryParse(text); ok {
			return obj, true
		}
	}
	for _, m := range markdownFenceRegex.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			cand := strings.TrimSpace(m[1])
			if strings.HasPrefix(cand, "{") {
				if obj, ok := tryParse(cand); ok {
					return obj, true
				}
			}
		}
	}
	return nil, false
}

func parseOpenAPIDoc(root map[string]any) (ExtractedAPISpec, error) {
	spec := ExtractedAPISpec{
		DocFormat:     "openapi3",
		CreateMethod:  http.MethodPost,
		ContentType:   "application/json",
		CreateHeaders: make(map[string]string),
	}
	if _, isSwagger := root["swagger"]; isSwagger {
		spec.DocFormat = "swagger2"
	}

	// Info
	if info, ok := root["info"].(map[string]any); ok {
		spec.Name = strings.TrimSpace(exprString(info["title"]))
		spec.Description = strings.TrimSpace(exprString(info["description"]))
	}

	// BaseURL: OpenAPI 3 servers[0].url or Swagger 2 schemes + host + basePath
	if servers, ok := root["servers"].([]any); ok && len(servers) > 0 {
		if s0, ok := servers[0].(map[string]any); ok {
			rawURL := strings.TrimSpace(exprString(s0["url"]))
			if vars, ok := s0["variables"].(map[string]any); ok {
				for vk, vv := range vars {
					if vm, ok := vv.(map[string]any); ok {
						if def := strings.TrimSpace(exprString(vm["default"])); def != "" {
							rawURL = strings.ReplaceAll(rawURL, "{"+vk+"}", def)
						}
					}
				}
			}
			spec.BaseURL = rawURL
		}
	}
	if spec.BaseURL == "" {
		host := strings.TrimSpace(exprString(root["host"]))
		if host != "" {
			scheme := "https"
			if schemes, ok := root["schemes"].([]any); ok && len(schemes) > 0 {
				if sc := strings.TrimSpace(exprString(schemes[0])); sc != "" {
					scheme = sc
				}
			}
			basePath := strings.TrimRight(strings.TrimSpace(exprString(root["basePath"])), "/")
			spec.BaseURL = scheme + "://" + host + basePath
		}
	}

	// Security schemes
	extractOpenAPIAuth(root, &spec)

	// Paths: choose primary POST create endpoint + optional GET poll & result endpoints
	pathsObj, ok := root["paths"].(map[string]any)
	if !ok || len(pathsObj) == 0 {
		return spec, errors.New("OpenAPI 文档未包含有效的 paths 定义")
	}

	type opCandidate struct {
		path   string
		method string
		op     map[string]any
		score  int
	}
	var createCandidates []opCandidate
	var pollCandidates []opCandidate
	var resultCandidates []opCandidate

	pathKeys := make([]string, 0, len(pathsObj))
	for p := range pathsObj {
		pathKeys = append(pathKeys, p)
	}
	sort.Strings(pathKeys)

	for _, p := range pathKeys {
		pathItem, ok := pathsObj[p].(map[string]any)
		if !ok {
			continue
		}
		lp := strings.ToLower(p)
		for _, mName := range []string{"post", "put", "get"} {
			opObj, ok := pathItem[mName].(map[string]any)
			if !ok {
				continue
			}
			upperM := strings.ToUpper(mName)
			if upperM == http.MethodPost || upperM == http.MethodPut {
				score := scoreCreatePath(p, opObj)
				createCandidates = append(createCandidates, opCandidate{path: p, method: upperM, op: opObj, score: score})
			} else if upperM == http.MethodGet {
				if isLikelyResultDownloadPath(lp) {
					resultCandidates = append(resultCandidates, opCandidate{path: p, method: upperM, op: opObj, score: 10})
				} else if isLikelyPollPath(lp) {
					pollCandidates = append(pollCandidates, opCandidate{path: p, method: upperM, op: opObj, score: scorePollPath(lp)})
				}
			}
		}
	}

	if len(createCandidates) == 0 {
		return spec, errors.New("OpenAPI 文档中未找到 POST/PUT 创建端点")
	}
	sort.SliceStable(createCandidates, func(i, j int) bool {
		if createCandidates[i].score != createCandidates[j].score {
			return createCandidates[i].score > createCandidates[j].score
		}
		return createCandidates[i].path < createCandidates[j].path
	})

	chosen := createCandidates[0]
	spec.CreateMethod = chosen.method
	spec.CreatePath = chosen.path
	if spec.Name == "" {
		spec.Name = strings.TrimSpace(exprString(chosen.op["summary"]))
	}
	if spec.Description == "" {
		spec.Description = strings.TrimSpace(exprString(chosen.op["description"]))
	}

	// Extract request parameters from OpenAPI 3 requestBody or Swagger 2 parameters
	extractOpenAPIRequestParams(root, chosen.op, &spec)

	// Extract response mapping from create op responses
	extractOpenAPIResponseMapping(root, chosen.op, &spec)

	// Optional poll endpoint
	if len(pollCandidates) > 0 {
		sort.SliceStable(pollCandidates, func(i, j int) bool {
			return pollCandidates[i].score > pollCandidates[j].score
		})
		poll := pollCandidates[0]
		spec.PollMethod = poll.method
		spec.PollPath = normalizeTaskIDPlaceholders(poll.path)
		extractOpenAPIResponseMapping(root, poll.op, &spec)
	}

	// Optional result download endpoint
	if len(resultCandidates) > 0 {
		resOp := resultCandidates[0]
		spec.ResultMethod = resOp.method
		spec.ResultPath = normalizeTaskIDPlaceholders(resOp.path)
	}

	return spec, nil
}

func extractOpenAPIAuth(root map[string]any, spec *ExtractedAPISpec) {
	var schemes map[string]any
	if comps, ok := root["components"].(map[string]any); ok {
		schemes, _ = comps["securitySchemes"].(map[string]any)
	}
	if len(schemes) == 0 {
		schemes, _ = root["securityDefinitions"].(map[string]any)
	}
	if len(schemes) == 0 {
		spec.AuthType = "bearer"
		return
	}
	keys := make([]string, 0, len(schemes))
	for k := range schemes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		schemeObj, ok := schemes[k].(map[string]any)
		if !ok {
			continue
		}
		schemeObj = resolveOpenAPIRef(root, schemeObj, 0)
		sType := strings.ToLower(strings.TrimSpace(exprString(schemeObj["type"])))
		switch sType {
		case "http":
			httpScheme := strings.ToLower(strings.TrimSpace(exprString(schemeObj["scheme"])))
			if httpScheme == "basic" {
				spec.AuthType = "basic"
				return
			}
			spec.AuthType = "bearer"
			return
		case "apikey":
			in := strings.ToLower(strings.TrimSpace(exprString(schemeObj["in"])))
			name := strings.TrimSpace(exprString(schemeObj["name"]))
			if in == "query" {
				spec.AuthType = "query"
				spec.AuthQuery = defaultStr(name, "key")
				return
			}
			applyHeaderAuthDetection(name, "", spec)
			return
		case "oauth2", "openidconnect":
			spec.AuthType = "bearer"
			return
		}
	}
	if spec.AuthType == "" {
		spec.AuthType = "bearer"
	}
}

func extractOpenAPIRequestParams(root, op map[string]any, spec *ExtractedAPISpec) {
	seen := make(map[string]bool)
	addParam := func(p ExtractedAPIParameter) {
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			return
		}
		key := strings.ToLower(p.In + ":" + p.Name)
		if seen[key] {
			return
		}
		seen[key] = true
		if p.Type == "" {
			p.Type = "string"
		}
		if p.In == "" {
			p.In = "body"
		}
		spec.Parameters = append(spec.Parameters, p)
		if isModelParamName(p.Name) {
			for _, ev := range p.EnumValues {
				spec.Models = appendUniqueStr(spec.Models, ev)
			}
			if dv, ok := p.DefaultValue.(string); ok && strings.TrimSpace(dv) != "" {
				spec.Models = appendUniqueStr(spec.Models, strings.TrimSpace(dv))
			}
		}
	}

	// OpenAPI 3 requestBody
	if rb, ok := op["requestBody"].(map[string]any); ok {
		rb = resolveOpenAPIRef(root, rb, 0)
		if content, ok := rb["content"].(map[string]any); ok {
			var chosenCT string
			var mediaObj map[string]any
			for _, ctPref := range []string{"application/json", "multipart/form-data"} {
				if m, ok := content[ctPref].(map[string]any); ok {
					chosenCT = ctPref
					mediaObj = m
					break
				}
			}
			if mediaObj == nil {
				for ct, v := range content {
					if m, ok := v.(map[string]any); ok {
						chosenCT = ct
						mediaObj = m
						break
					}
				}
			}
			if chosenCT != "" {
				spec.ContentType = chosenCT
			}
			if mediaObj != nil {
				if schema, ok := mediaObj["schema"].(map[string]any); ok {
					extractParamsFromOpenAPISchema(root, schema, addParam)
				}
				if ex, ok := mediaObj["example"].(map[string]any); ok {
					extractParamsFromExampleObject(ex, addParam)
				}
			}
		}
	}

	// OpenAPI 3 / Swagger 2 parameters array (query / header / Swagger2 body)
	if params, ok := op["parameters"].([]any); ok {
		for _, item := range params {
			pm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pm = resolveOpenAPIRef(root, pm, 0)
			in := strings.ToLower(strings.TrimSpace(exprString(pm["in"])))
			name := strings.TrimSpace(exprString(pm["name"]))
			switch in {
			case "body":
				if schema, ok := pm["schema"].(map[string]any); ok {
					extractParamsFromOpenAPISchema(root, schema, addParam)
				}
			case "query":
				if strings.EqualFold(name, spec.AuthQuery) {
					continue
				}
				p := paramFromOpenAPIProperty(root, name, pm, exprTruthy(pm["required"]), "query")
				addParam(p)
			case "header":
				if isAuthHeaderName(name) || strings.EqualFold(name, "content-type") || strings.EqualFold(name, "accept") {
					continue
				}
				if def := strings.TrimSpace(exprString(pm["default"])); def != "" {
					spec.CreateHeaders[name] = def
				} else if ex := strings.TrimSpace(exprString(pm["example"])); ex != "" {
					spec.CreateHeaders[name] = ex
				}
			}
		}
	}
}

func extractParamsFromOpenAPISchema(root, schema map[string]any, addParam func(ExtractedAPIParameter)) {
	schema = mergeAllOfSchema(root, resolveOpenAPIRef(root, schema, 0), 0)
	reqSet := make(map[string]bool)
	if reqArr, ok := schema["required"].([]any); ok {
		for _, r := range reqArr {
			if s, ok := r.(string); ok {
				reqSet[s] = true
			}
		}
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return
	}
	names := make([]string, 0, len(props))
	for k := range props {
		names = append(names, k)
	}
	sort.Strings(names)
	// Put required parameters first for readability
	sort.SliceStable(names, func(i, j int) bool {
		if reqSet[names[i]] != reqSet[names[j]] {
			return reqSet[names[i]]
		}
		return names[i] < names[j]
	})

	for _, name := range names {
		propObj, _ := props[name].(map[string]any)
		p := paramFromOpenAPIProperty(root, name, propObj, reqSet[name], "body")
		addParam(p)
	}
}

func paramFromOpenAPIProperty(root map[string]any, name string, prop map[string]any, required bool, in string) ExtractedAPIParameter {
	if prop == nil {
		return ExtractedAPIParameter{Name: name, Type: "string", Required: required, In: in}
	}
	prop = resolveOpenAPIRef(root, prop, 0)
	if subSchema, ok := prop["schema"].(map[string]any); ok {
		resolved := resolveOpenAPIRef(root, subSchema, 0)
		for k, v := range resolved {
			if _, exists := prop[k]; !exists {
				prop[k] = v
			}
		}
	}

	pType := strings.ToLower(strings.TrimSpace(exprString(prop["type"])))
	if pType == "" {
		if _, hasProps := prop["properties"]; hasProps {
			pType = "object"
		} else if _, hasItems := prop["items"]; hasItems {
			pType = "array"
		} else {
			pType = "string"
		}
	}
	var enums []string
	if enumArr, ok := prop["enum"].([]any); ok {
		for _, ev := range enumArr {
			if s := strings.TrimSpace(exprString(ev)); s != "" {
				enums = appendUniqueStr(enums, s)
			}
		}
	}
	defVal := prop["default"]
	if defVal == nil {
		defVal = prop["example"]
	}
	desc := strings.TrimSpace(exprString(prop["description"]))
	if desc == "" {
		desc = strings.TrimSpace(exprString(prop["title"]))
	}
	return ExtractedAPIParameter{
		Name:         name,
		Type:         pType,
		Required:     required,
		DefaultValue: defVal,
		Description:  desc,
		EnumValues:   enums,
		In:           in,
	}
}

func extractParamsFromExampleObject(ex map[string]any, addParam func(ExtractedAPIParameter)) {
	keys := make([]string, 0, len(ex))
	for k := range ex {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := ex[k]
		addParam(ExtractedAPIParameter{
			Name:         k,
			Type:         inferJSONValueType(v),
			Required:     isLikelyRequiredParamName(k),
			DefaultValue: sanitizeExampleDefault(k, v),
			In:           "body",
		})
	}
}

func extractOpenAPIResponseMapping(root, op map[string]any, spec *ExtractedAPISpec) {
	responses, ok := op["responses"].(map[string]any)
	if !ok {
		return
	}
	for _, code := range []string{"200", "201", "202", "default"} {
		respObj, ok := responses[code].(map[string]any)
		if !ok {
			continue
		}
		respObj = resolveOpenAPIRef(root, respObj, 0)
		// OpenAPI 3 content
		if content, ok := respObj["content"].(map[string]any); ok {
			for ct, v := range content {
				lct := strings.ToLower(ct)
				if strings.HasPrefix(lct, "audio/") || strings.HasPrefix(lct, "image/") || strings.HasPrefix(lct, "video/") || lct == "application/octet-stream" {
					spec.ResponseMapping.BinaryPayload = true
					continue
				}
				mediaObj, ok := v.(map[string]any)
				if !ok {
					continue
				}
				if schema, ok := mediaObj["schema"].(map[string]any); ok {
					collectResponsePathsFromOpenAPISchema(root, schema, "", 0, &spec.ResponseMapping)
				}
				if ex, ok := mediaObj["example"]; ok {
					collectResponsePathsFromJSONSample(ex, "", 0, &spec.ResponseMapping)
				}
				if exMap, ok := mediaObj["examples"].(map[string]any); ok {
					for _, exItem := range exMap {
						if exObj, ok := exItem.(map[string]any); ok {
							if val, exists := exObj["value"]; exists {
								collectResponsePathsFromJSONSample(val, "", 0, &spec.ResponseMapping)
							}
						}
					}
				}
			}
		}
		// Swagger 2 schema
		if schema, ok := respObj["schema"].(map[string]any); ok {
			collectResponsePathsFromOpenAPISchema(root, schema, "", 0, &spec.ResponseMapping)
		}
	}
}

func collectResponsePathsFromOpenAPISchema(root, schema map[string]any, prefix string, depth int, rm *ExtractedResponseMapping) {
	if schema == nil || depth > 6 {
		return
	}
	schema = mergeAllOfSchema(root, resolveOpenAPIRef(root, schema, 0), 0)
	if props, ok := schema["properties"].(map[string]any); ok {
		keys := make([]string, 0, len(props))
		for k := range props {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sub, _ := props[k].(map[string]any)
			sub = resolveOpenAPIRef(root, sub, 0)
			fullPath := k
			if prefix != "" {
				fullPath = prefix + "." + k
			}
			classifyResponseFieldPath(k, fullPath, sub["example"], rm)
			subType := strings.ToLower(exprString(sub["type"]))
			if subType == "object" || sub["properties"] != nil || sub["allOf"] != nil {
				collectResponsePathsFromOpenAPISchema(root, sub, fullPath, depth+1, rm)
			} else if subType == "array" || sub["items"] != nil {
				if items, ok := sub["items"].(map[string]any); ok {
					collectResponsePathsFromOpenAPISchema(root, items, fullPath+".0", depth+1, rm)
				}
			}
		}
	}
}

func resolveOpenAPIRef(root, node map[string]any, depth int) map[string]any {
	if node == nil || depth > 8 {
		return node
	}
	ref, ok := node["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return node
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = root
	for _, p := range parts {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return node
		}
		cur = m[p]
	}
	target, ok := cur.(map[string]any)
	if !ok {
		return node
	}
	return resolveOpenAPIRef(root, target, depth+1)
}

func mergeAllOfSchema(root, schema map[string]any, depth int) map[string]any {
	if schema == nil || depth > 6 {
		return schema
	}
	allOf, ok := schema["allOf"].([]any)
	if !ok || len(allOf) == 0 {
		return schema
	}
	mergedProps := make(map[string]any)
	var mergedReq []any
	if existing, ok := schema["properties"].(map[string]any); ok {
		for k, v := range existing {
			mergedProps[k] = v
		}
	}
	if existingReq, ok := schema["required"].([]any); ok {
		mergedReq = append(mergedReq, existingReq...)
	}
	for _, item := range allOf {
		sub, ok := item.(map[string]any)
		if !ok {
			continue
		}
		sub = mergeAllOfSchema(root, resolveOpenAPIRef(root, sub, 0), depth+1)
		if sp, ok := sub["properties"].(map[string]any); ok {
			for k, v := range sp {
				mergedProps[k] = v
			}
		}
		if sr, ok := sub["required"].([]any); ok {
			mergedReq = append(mergedReq, sr...)
		}
	}
	out := make(map[string]any, len(schema)+2)
	for k, v := range schema {
		out[k] = v
	}
	out["properties"] = mergedProps
	out["required"] = mergedReq
	return out
}

func scoreCreatePath(path string, op map[string]any) int {
	lp := strings.ToLower(path)
	score := 10
	for _, kw := range []string{"chat/completions", "messages", "images/generations", "images/generate", "videos/generations", "videos", "audio/speech", "generations", "generate", "synthesis", "create", "render", "predict", "tasks", "jobs", "completions", "draw"} {
		if strings.Contains(lp, kw) {
			score += 20
		}
	}
	for _, bad := range []string{"cancel", "delete", "upload", "files", "auth", "login", "webhook", "callback", "health", "ping", "models"} {
		if strings.Contains(lp, bad) {
			score -= 25
		}
	}
	if strings.Contains(lp, "{") {
		score -= 8
	}
	if op != nil && op["requestBody"] != nil {
		score += 10
	}
	return score
}

func isLikelyPollPath(lp string) bool {
	if strings.Contains(lp, "/models") || strings.Contains(lp, "/health") || strings.Contains(lp, "/ping") {
		return false
	}
	hasPlaceholder := strings.Contains(lp, "{") || strings.Contains(lp, ":") || strings.Contains(lp, "<")
	for _, kw := range []string{"task", "job", "status", "poll", "query", "video", "predict", "generation", "operation", "render", "result"} {
		if strings.Contains(lp, kw) && (hasPlaceholder || strings.Contains(lp, "status") || strings.Contains(lp, "query")) {
			return true
		}
	}
	return false
}

func scorePollPath(lp string) int {
	score := 10
	for _, kw := range []string{"task", "job", "status", "poll", "query", "video", "generation"} {
		if strings.Contains(lp, kw) {
			score += 10
		}
	}
	if strings.Contains(lp, "{") || strings.Contains(lp, "{{") {
		score += 15
	}
	return score
}

func isLikelyResultDownloadPath(lp string) bool {
	return strings.HasSuffix(lp, "/content") || strings.HasSuffix(lp, "/download") || strings.HasSuffix(lp, "/file")
}

// -----------------------------------------------------------------------------
// B.2 cURL Command Parser (Multi-Command + Full Quote/Continuation Tokenizer)
// -----------------------------------------------------------------------------

var curlStartRegex = regexp.MustCompile(`(?im)^\s*(?:\$\s*)?curl\s+`)

func isPrimaryCurlDoc(text string) bool {
	trimmed := strings.TrimSpace(text)
	if curlStartRegex.MatchString(trimmed) {
		// Check if it looks like a pure cURL snippet (not a full Markdown document with headers & tables)
		if !strings.Contains(trimmed, "\n#") && !strings.Contains(trimmed, "\n|") {
			return true
		}
	}
	return false
}

type parsedCurlCall struct {
	Method      string
	RawURL      string
	BaseURL     string
	Path        string
	QueryParams map[string]string
	Headers     map[string]string
	BodyRaw     string
	BodyJSON    map[string]any
	FormFields  map[string]string
	BasicUser   string
	ContentType string
}

func parseCurlDoc(text string) (ExtractedAPISpec, error) {
	calls := extractAllCurlCalls(text)
	if len(calls) == 0 {
		return ExtractedAPISpec{}, errors.New("未解析到有效的 cURL 命令")
	}

	spec := ExtractedAPISpec{
		DocFormat:     "curl",
		CreateHeaders: make(map[string]string),
	}

	var createCall *parsedCurlCall
	var pollCall *parsedCurlCall
	for i := range calls {
		c := &calls[i]
		if c.Method == http.MethodPost || c.Method == http.MethodPut {
			if createCall == nil {
				createCall = c
			}
		} else if c.Method == http.MethodGet {
			if pollCall == nil {
				pollCall = c
			}
		}
	}
	if createCall == nil {
		createCall = &calls[0]
	}

	applyParsedCurlToSpec(createCall, pollCall, &spec)

	// Also inspect any trailing response JSON snippet after the cURL command(s)
	for _, block := range extractLooseJSONObjects(text) {
		if !isLikelyRequestJSON(block) {
			collectResponsePathsFromJSONSample(block, "", 0, &spec.ResponseMapping)
		}
	}

	return spec, nil
}

func applyParsedCurlToSpec(createCall, pollCall *parsedCurlCall, spec *ExtractedAPISpec) {
	if createCall == nil {
		return
	}
	if spec.BaseURL == "" {
		spec.BaseURL = createCall.BaseURL
	}
	spec.CreateMethod = defaultStr(createCall.Method, http.MethodPost)
	spec.CreatePath = defaultStr(createCall.Path, "/")
	if createCall.ContentType != "" {
		spec.ContentType = createCall.ContentType
	} else if len(createCall.FormFields) > 0 {
		spec.ContentType = "multipart/form-data"
	} else {
		spec.ContentType = "application/json"
	}

	// Detect Auth from headers, basic user, or query parameters
	if createCall.BasicUser != "" && spec.AuthType == "" {
		spec.AuthType = "basic"
	}
	for hk, hv := range createCall.Headers {
		lhk := strings.ToLower(strings.TrimSpace(hk))
		switch {
		case lhk == "authorization":
			applyAuthorizationHeaderValue(hv, spec)
		case lhk == "x-api-key" || lhk == "api-key" || lhk == "x-goog-api-key" || strings.Contains(lhk, "api-key") || strings.Contains(lhk, "apikey") || lhk == "x-auth-token" || lhk == "x-access-token" || lhk == "x-token":
			applyHeaderAuthDetection(hk, hv, spec)
		case lhk == "anthropic-version":
			spec.CreateHeaders[hk] = hv
			if spec.AuthType == "" || spec.AuthType == "header" {
				spec.AuthType = "anthropic"
			}
		case lhk == "content-type" || lhk == "accept" || lhk == "user-agent":
			continue
		default:
			spec.CreateHeaders[hk] = hv
		}
	}
	// Check query auth
	for qk, qv := range createCall.QueryParams {
		lqk := strings.ToLower(qk)
		if spec.AuthType == "" && (lqk == "key" || lqk == "api_key" || lqk == "apikey" || lqk == "token" || lqk == "access_token") {
			spec.AuthType = "query"
			spec.AuthQuery = qk
			continue
		}
		spec.Parameters = upsertExtractedParam(spec.Parameters, ExtractedAPIParameter{
			Name:         qk,
			Type:         "string",
			Required:     false,
			DefaultValue: sanitizeExampleDefault(qk, qv),
			In:           "query",
		})
	}
	if spec.AuthType == "" {
		spec.AuthType = "bearer"
	}

	// Parameters from JSON body
	if len(createCall.BodyJSON) > 0 {
		keys := make([]string, 0, len(createCall.BodyJSON))
		for k := range createCall.BodyJSON {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := createCall.BodyJSON[k]
			p := ExtractedAPIParameter{
				Name:         k,
				Type:         inferJSONValueType(v),
				Required:     isLikelyRequiredParamName(k),
				DefaultValue: sanitizeExampleDefault(k, v),
				In:           "body",
			}
			spec.Parameters = upsertExtractedParam(spec.Parameters, p)
			if isModelParamName(k) {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" && !isPlaceholderValue(s) {
					spec.Models = appendUniqueStr(spec.Models, strings.TrimSpace(s))
				}
			}
		}
	}

	// Parameters from multipart form fields (-F)
	if len(createCall.FormFields) > 0 {
		keys := make([]string, 0, len(createCall.FormFields))
		for k := range createCall.FormFields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := createCall.FormFields[k]
			pType := "string"
			if strings.HasPrefix(v, "@") {
				pType = "media[]"
			}
			spec.Parameters = upsertExtractedParam(spec.Parameters, ExtractedAPIParameter{
				Name:         k,
				Type:         pType,
				Required:     isLikelyRequiredParamName(k),
				DefaultValue: sanitizeExampleDefault(k, v),
				In:           "body",
			})
			if isModelParamName(k) && v != "" && !strings.HasPrefix(v, "@") && !isPlaceholderValue(v) {
				spec.Models = appendUniqueStr(spec.Models, v)
			}
		}
	}

	// Optional poll call
	if pollCall != nil && pollCall.Path != "" && pollCall.Path != createCall.Path {
		spec.PollMethod = defaultStr(pollCall.Method, http.MethodGet)
		spec.PollPath = normalizeTaskIDPlaceholders(inferPollPathPlaceholder(pollCall.Path, createCall.Path))
	}
}

func extractAllCurlCalls(text string) []parsedCurlCall {
	// Normalize line continuations (\ + newline, or Windows ^ + newline)
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = regexp.MustCompile(`\\\s*\n`).ReplaceAllString(normalized, " ")
	normalized = regexp.MustCompile(`\^\s*\n`).ReplaceAllString(normalized, " ")

	var chunks []string
	lines := strings.Split(normalized, "\n")
	var current []string
	inCurl := false
	for _, line := range lines {
		trimLine := strings.TrimSpace(line)
		if curlStartRegex.MatchString(trimLine) {
			if inCurl && len(current) > 0 {
				chunks = append(chunks, strings.Join(current, "\n"))
			}
			current = []string{trimLine}
			inCurl = true
			continue
		}
		if inCurl {
			// Stop accumulating if we hit a markdown fence end, heading, or blank line followed by non-flag content
			if strings.HasPrefix(trimLine, "```") || strings.HasPrefix(trimLine, "#") {
				chunks = append(chunks, strings.Join(current, "\n"))
				current = nil
				inCurl = false
				continue
			}
			if trimLine == "" {
				// Keep going only if unclosed quote exists in current
				if !hasUnclosedQuote(strings.Join(current, "\n")) {
					chunks = append(chunks, strings.Join(current, "\n"))
					current = nil
					inCurl = false
					continue
				}
			}
			if hasUnclosedQuote(strings.Join(current, "\n")) || strings.HasPrefix(trimLine, "-") || strings.HasPrefix(trimLine, "{") || strings.HasPrefix(trimLine, "\"") || strings.HasPrefix(trimLine, "}") || strings.HasPrefix(trimLine, "'") {
				current = append(current, line)
			} else {
				chunks = append(chunks, strings.Join(current, "\n"))
				current = nil
				inCurl = false
			}
		}
	}
	if inCurl && len(current) > 0 {
		chunks = append(chunks, strings.Join(current, "\n"))
	}

	var calls []parsedCurlCall
	for _, chunk := range chunks {
		if c, ok := parseSingleCurlCommand(chunk); ok {
			calls = append(calls, c)
		}
	}
	return calls
}

func hasUnclosedQuote(s string) bool {
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '\'' {
			if ch == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
		}
	}
	return quote != 0
}

func parseSingleCurlCommand(cmd string) (parsedCurlCall, bool) {
	tokens := tokenizeCurlCommand(cmd)
	if len(tokens) == 0 {
		return parsedCurlCall{}, false
	}
	idx := 0
	if tokens[idx] == "$" {
		idx++
	}
	if idx >= len(tokens) || !strings.EqualFold(tokens[idx], "curl") {
		return parsedCurlCall{}, false
	}
	idx++

	call := parsedCurlCall{
		Headers:     make(map[string]string),
		QueryParams: make(map[string]string),
		FormFields:  make(map[string]string),
	}

	var dataParts []string

	for idx < len(tokens) {
		tok := tokens[idx]
		idx++

		switch {
		case tok == "-X" || tok == "--request":
			if idx < len(tokens) {
				call.Method = strings.ToUpper(strings.TrimSpace(tokens[idx]))
				idx++
			}
		case strings.HasPrefix(tok, "-X") && len(tok) > 2:
			call.Method = strings.ToUpper(strings.TrimSpace(tok[2:]))
		case strings.HasPrefix(tok, "--request="):
			call.Method = strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(tok, "--request=")))

		case tok == "--url":
			if idx < len(tokens) {
				call.RawURL = strings.TrimSpace(tokens[idx])
				idx++
			}
		case strings.HasPrefix(tok, "--url="):
			call.RawURL = strings.TrimSpace(strings.TrimPrefix(tok, "--url="))

		case tok == "-H" || tok == "--header":
			if idx < len(tokens) {
				addHeaderLine(call.Headers, tokens[idx])
				idx++
			}
		case strings.HasPrefix(tok, "--header="):
			addHeaderLine(call.Headers, strings.TrimPrefix(tok, "--header="))

		case tok == "-d" || tok == "--data" || tok == "--data-raw" || tok == "--data-binary" || tok == "--data-urlencode":
			if idx < len(tokens) {
				dataParts = append(dataParts, tokens[idx])
				idx++
			}
		case strings.HasPrefix(tok, "-d") && len(tok) > 2 && !strings.HasPrefix(tok, "--"):
			dataParts = append(dataParts, tok[2:])
		case strings.HasPrefix(tok, "--data="):
			dataParts = append(dataParts, strings.TrimPrefix(tok, "--data="))
		case strings.HasPrefix(tok, "--data-raw="):
			dataParts = append(dataParts, strings.TrimPrefix(tok, "--data-raw="))

		case tok == "-F" || tok == "--form":
			if idx < len(tokens) {
				if eq := strings.IndexByte(tokens[idx], '='); eq > 0 {
					call.FormFields[strings.TrimSpace(tokens[idx][:eq])] = strings.TrimSpace(tokens[idx][eq+1:])
				}
				idx++
			}
		case tok == "-u" || tok == "--user":
			if idx < len(tokens) {
				call.BasicUser = tokens[idx]
				idx++
			}
		case strings.HasPrefix(tok, "-"):
			// Skip known single-value flags we don't need
			if tok == "-o" || tok == "--output" || tok == "-A" || tok == "--user-agent" || tok == "--connect-timeout" || tok == "-m" || tok == "--max-time" {
				if idx < len(tokens) {
					idx++
				}
			}
		default:
			if call.RawURL == "" && (strings.HasPrefix(strings.ToLower(tok), "http://") || strings.HasPrefix(strings.ToLower(tok), "https://") || strings.Contains(tok, "://") || strings.HasPrefix(tok, "/")) {
				call.RawURL = strings.TrimSpace(tok)
			}
		}
	}

	if call.RawURL == "" {
		return parsedCurlCall{}, false
	}

	// Parse URL into BaseURL + Path + QueryParams
	if u, err := url.Parse(call.RawURL); err == nil && u.Scheme != "" && u.Host != "" {
		call.BaseURL = u.Scheme + "://" + u.Host
		call.Path = defaultStr(u.Path, "/")
		for qk, qvs := range u.Query() {
			if len(qvs) > 0 {
				call.QueryParams[qk] = qvs[0]
			}
		}
	} else {
		call.Path = call.RawURL
	}

	for hk, hv := range call.Headers {
		if strings.EqualFold(hk, "content-type") {
			call.ContentType = strings.TrimSpace(strings.Split(hv, ";")[0])
		}
	}

	if len(dataParts) > 0 {
		call.BodyRaw = strings.TrimSpace(strings.Join(dataParts, "&"))
		var obj map[string]any
		if err := json.Unmarshal([]byte(call.BodyRaw), &obj); err == nil && obj != nil {
			call.BodyJSON = obj
		} else if extracted, ok := findOutermostJSONObject(call.BodyRaw); ok {
			_ = json.Unmarshal([]byte(extracted), &obj)
			call.BodyJSON = obj
		}
	}

	if call.Method == "" {
		if call.BodyRaw != "" || len(call.FormFields) > 0 {
			call.Method = http.MethodPost
		} else {
			call.Method = http.MethodGet
		}
	}
	return call, true
}

func tokenizeCurlCommand(input string) []string {
	var tokens []string
	var cur strings.Builder
	var quote byte
	inToken := false
	escaped := false

	for i := 0; i < len(input); i++ {
		ch := input[i]
		if quote == '\'' {
			if ch == '\'' {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if quote == '"' {
			if escaped {
				switch ch {
				case '"', '\\', '$', '`':
					cur.WriteByte(ch)
				case 'n':
					cur.WriteByte('\n')
				case 't':
					cur.WriteByte('\t')
				default:
					cur.WriteByte('\\')
					cur.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
			continue
		}

		// Outside quotes
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			inToken = true
			continue
		}
		if ch == '\\' {
			escaped = true
			inToken = true
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			inToken = true
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		cur.WriteByte(ch)
		inToken = true
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func addHeaderLine(dst map[string]string, line string) {
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return
	}
	k := strings.TrimSpace(line[:colon])
	v := strings.TrimSpace(line[colon+1:])
	if k != "" {
		dst[k] = v
	}
}

func inferPollPathPlaceholder(pollPath, createPath string) string {
	// If pollPath already has {id} / {{taskId}} / :id / <id>, normalizeTaskIDPlaceholders handles it.
	if strings.ContainsAny(pollPath, "{}<>:") {
		return pollPath
	}
	// If pollPath looks like /v1/videos/vid_12345 or /v1/tasks/task-9988, replace the trailing concrete ID segment with {{taskId}}.
	segs := strings.Split(strings.Trim(pollPath, "/"), "/")
	if len(segs) >= 2 {
		last := segs[len(segs)-1]
		if looksLikeSampleTaskID(last) {
			segs[len(segs)-1] = "{{taskId}}"
			return "/" + strings.Join(segs, "/")
		}
		// e.g. /v1/tasks/task_123/status
		if len(segs) >= 3 && looksLikeSampleTaskID(segs[len(segs)-2]) {
			segs[len(segs)-2] = "{{taskId}}"
			return "/" + strings.Join(segs, "/")
		}
	}
	return pollPath
}

func looksLikeSampleTaskID(seg string) bool {
	ls := strings.ToLower(seg)
	if ls == "" || ls == "status" || ls == "result" || ls == "content" || ls == "tasks" || ls == "videos" || ls == "images" || ls == "generations" {
		return false
	}
	hasDigit := false
	for _, r := range seg {
		if unicode.IsDigit(r) {
			hasDigit = true
			break
		}
	}
	if hasDigit && (strings.Contains(ls, "_") || strings.Contains(ls, "-") || len(seg) >= 8) {
		return true
	}
	for _, pfx := range []string{"task", "job", "vid", "req", "gen", "pred", "id_"} {
		if strings.HasPrefix(ls, pfx) && len(ls) > len(pfx) {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------------
// B.3 Raw HTTP Message Example Parser
// -----------------------------------------------------------------------------

var rawHTTPFirstLineRegex = regexp.MustCompile(`(?i)^(GET|POST|PUT|PATCH|DELETE)\s+(\S+)\s+HTTP/1\.[01]\s*$`)

func isRawHTTPMessage(text string) bool {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		return rawHTTPFirstLineRegex.MatchString(l)
	}
	return false
}

func parseRawHTTPDoc(text string) (ExtractedAPISpec, error) {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	spec := ExtractedAPISpec{
		DocFormat:     "http",
		CreateHeaders: make(map[string]string),
	}

	call := parsedCurlCall{
		Headers:     make(map[string]string),
		QueryParams: make(map[string]string),
		FormFields:  make(map[string]string),
	}

	lineIdx := 0
	for lineIdx < len(lines) && strings.TrimSpace(lines[lineIdx]) == "" {
		lineIdx++
	}
	if lineIdx >= len(lines) {
		return spec, errors.New("空的 HTTP 报文")
	}
	m := rawHTTPFirstLineRegex.FindStringSubmatch(strings.TrimSpace(lines[lineIdx]))
	if len(m) < 3 {
		return spec, errors.New("未识别到有效的 HTTP 请求行")
	}
	call.Method = strings.ToUpper(m[1])
	rawTarget := m[2]
	lineIdx++

	var host string
	for ; lineIdx < len(lines); lineIdx++ {
		l := strings.TrimSpace(lines[lineIdx])
		if l == "" {
			lineIdx++
			break
		}
		colon := strings.IndexByte(l, ':')
		if colon > 0 {
			k := strings.TrimSpace(l[:colon])
			v := strings.TrimSpace(l[colon+1:])
			if strings.EqualFold(k, "host") {
				host = v
			} else {
				call.Headers[k] = v
			}
		}
	}

	if strings.HasPrefix(strings.ToLower(rawTarget), "http://") || strings.HasPrefix(strings.ToLower(rawTarget), "https://") {
		if u, err := url.Parse(rawTarget); err == nil {
			call.BaseURL = u.Scheme + "://" + u.Host
			call.Path = defaultStr(u.Path, "/")
			for qk, qvs := range u.Query() {
				if len(qvs) > 0 {
					call.QueryParams[qk] = qvs[0]
				}
			}
		}
	} else {
		if host != "" {
			scheme := "https"
			if isLikelyLocalHost(host) {
				scheme = "http"
			}
			call.BaseURL = scheme + "://" + host
		}
		if qIdx := strings.IndexByte(rawTarget, '?'); qIdx >= 0 {
			call.Path = rawTarget[:qIdx]
			if qv, err := url.ParseQuery(rawTarget[qIdx+1:]); err == nil {
				for qk, vals := range qv {
					if len(vals) > 0 {
						call.QueryParams[qk] = vals[0]
					}
				}
			}
		} else {
			call.Path = rawTarget
		}
	}

	if lineIdx < len(lines) {
		bodyStr := strings.TrimSpace(strings.Join(lines[lineIdx:], "\n"))
		call.BodyRaw = bodyStr
		if objStr, ok := findOutermostJSONObject(bodyStr); ok {
			var obj map[string]any
			if json.Unmarshal([]byte(objStr), &obj) == nil {
				call.BodyJSON = obj
			}
		}
	}

	applyParsedCurlToSpec(&call, nil, &spec)
	return spec, nil
}

// -----------------------------------------------------------------------------
// B.4 Markdown / Plain-Text API Document Parser
// -----------------------------------------------------------------------------

var (
	mdHeadingRegex      = regexp.MustCompile(`(?m)^(#{1,6})\s+(.+)$`)
	mdMethodURLRegex    = regexp.MustCompile("(?i)(?:^|[\\s`*>-])(POST|GET|PUT|PATCH|DELETE)(?:\\*\\*|`)?\\s+`?(https?://[^\\s`'\")]+)`?")
	mdMethodPathRegex   = regexp.MustCompile("(?i)(?:^|[\\s`*>-])(POST|GET|PUT|PATCH|DELETE)(?:\\*\\*|`)?\\s+`?(/[a-zA-Z0-9_./:{}\\-<>]+(?:\\?[^\\s`'\")]+)?)`?")
	mdBaseURLLabelRegex = regexp.MustCompile("(?i)(?:base\\s*url|endpoint|api\\s*地址|接口域名|服务地址|请求域名|host|server)\\s*[:：]?\\s*`?(https?://[^\\s`'\")>]+)`?")
	mdAnyURLRegex       = regexp.MustCompile(`https?://[a-zA-Z0-9._-]+(?::\d+)?(?:/[^\s` + "`" + `'"<>)\]]*)?`)
	mdCodeBlockRegex    = regexp.MustCompile("(?s)```([a-zA-Z0-9_-]*)\\s*\\n(.*?)\\n?```")
	mdAuthHeaderRegex   = regexp.MustCompile(`(?im)(Authorization|X-API-Key|x-api-key|x-goog-api-key|Api-Key|X-Auth-Token|X-Token|X-DashScope-Async|anthropic-version)\s*[:：]\s*([^\r\n` + "`" + `]+)`)
)

func parseMarkdownDoc(text string) (ExtractedAPISpec, error) {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	spec := ExtractedAPISpec{
		DocFormat:     "markdown",
		CreateHeaders: make(map[string]string),
	}

	// 1. Extract document title from first heading
	if m := mdHeadingRegex.FindStringSubmatch(norm); len(m) > 2 {
		spec.Name = cleanMarkdownInline(m[2])
	}

	// 2. First parse any embedded cURL snippets inside the document (they carry exact URL, headers, body!)
	if embeddedCurls := extractAllCurlCalls(norm); len(embeddedCurls) > 0 {
		var cCall, pCall *parsedCurlCall
		for i := range embeddedCurls {
			c := &embeddedCurls[i]
			if c.Method == http.MethodPost || c.Method == http.MethodPut {
				if cCall == nil {
					cCall = c
				}
			} else if c.Method == http.MethodGet {
				if pCall == nil {
					pCall = c
				}
			}
		}
		if cCall == nil {
			cCall = &embeddedCurls[0]
		}
		applyParsedCurlToSpec(cCall, pCall, &spec)
	}

	// 3. Extract explicit Base URL
	if m := mdBaseURLLabelRegex.FindStringSubmatch(norm); len(m) > 1 {
		uStr := cleanTrailingURLPunct(m[1])
		if base := extractOriginAndBasePrefix(uStr); base != "" {
			spec.BaseURL = base
		}
	}

	// 4. Extract endpoints (METHOD https://... or METHOD /v1/...)
	type epFound struct {
		method string
		path   string
		base   string
	}
	var endpoints []epFound

	for _, m := range mdMethodURLRegex.FindAllStringSubmatch(norm, -1) {
		if len(m) < 3 {
			continue
		}
		uStr := cleanTrailingURLPunct(m[2])
		if u, err := url.Parse(uStr); err == nil && u.Host != "" {
			endpoints = append(endpoints, epFound{
				method: strings.ToUpper(m[1]),
				base:   u.Scheme + "://" + u.Host,
				path:   defaultStr(u.Path, "/"),
			})
		}
	}
	for _, m := range mdMethodPathRegex.FindAllStringSubmatch(norm, -1) {
		if len(m) < 3 {
			continue
		}
		p := cleanTrailingURLPunct(m[2])
		if qIdx := strings.IndexByte(p, '?'); qIdx >= 0 {
			p = p[:qIdx]
		}
		if strings.HasPrefix(p, "//") {
			continue
		}
		endpoints = append(endpoints, epFound{
			method: strings.ToUpper(m[1]),
			path:   p,
		})
	}

	for _, ep := range endpoints {
		if spec.BaseURL == "" && ep.base != "" {
			spec.BaseURL = ep.base
		}
		if ep.method == http.MethodPost || ep.method == http.MethodPut {
			if spec.CreatePath == "" || scoreCreatePath(ep.path, nil) > scoreCreatePath(spec.CreatePath, nil) {
				spec.CreateMethod = ep.method
				spec.CreatePath = ep.path
			}
		} else if ep.method == http.MethodGet {
			lp := strings.ToLower(ep.path)
			if isLikelyResultDownloadPath(lp) && spec.ResultPath == "" {
				spec.ResultMethod = ep.method
				spec.ResultPath = normalizeTaskIDPlaceholders(ep.path)
			} else if isLikelyPollPath(lp) && spec.PollPath == "" {
				spec.PollMethod = ep.method
				spec.PollPath = normalizeTaskIDPlaceholders(ep.path)
			}
		}
	}

	// Fallback BaseURL from any API-like URL in document (ignoring asset output example URLs like .mp4/.png)
	if spec.BaseURL == "" {
		for _, rawU := range mdAnyURLRegex.FindAllString(norm, -1) {
			uStr := cleanTrailingURLPunct(rawU)
			lu := strings.ToLower(uStr)
			if strings.HasSuffix(lu, ".mp4") || strings.HasSuffix(lu, ".png") || strings.HasSuffix(lu, ".jpg") ||
				strings.HasSuffix(lu, ".jpeg") || strings.HasSuffix(lu, ".webp") || strings.HasSuffix(lu, ".mp3") ||
				strings.HasSuffix(lu, ".wav") || strings.Contains(lu, "cdn.") || strings.Contains(lu, "oss.") {
				continue
			}
			if u, err := url.Parse(uStr); err == nil && u.Host != "" {
				spec.BaseURL = u.Scheme + "://" + u.Host
				if spec.CreatePath == "" && u.Path != "" && u.Path != "/" {
					spec.CreatePath = u.Path
				}
				break
			}
		}
	}

	// 5. Extract Auth headers from prose/headers in Markdown
	for _, m := range mdAuthHeaderRegex.FindAllStringSubmatch(norm, -1) {
		if len(m) < 3 {
			continue
		}
		hdrName := strings.TrimSpace(m[1])
		hdrVal := strings.TrimSpace(m[2])
		lh := strings.ToLower(hdrName)
		switch {
		case lh == "authorization":
			applyAuthorizationHeaderValue(hdrVal, &spec)
		case lh == "anthropic-version":
			spec.CreateHeaders[hdrName] = strings.Fields(hdrVal)[0]
			if spec.AuthType == "" || spec.AuthType == "header" {
				spec.AuthType = "anthropic"
			}
		case lh == "x-dashscope-async":
			spec.CreateHeaders[hdrName] = strings.Fields(hdrVal)[0]
		default:
			applyHeaderAuthDetection(hdrName, hdrVal, &spec)
		}
	}
	if spec.AuthType == "" {
		lower := strings.ToLower(norm)
		switch {
		case strings.Contains(lower, "x-goog-api-key"):
			spec.AuthType = "google-api-key"
			spec.AuthHeader = "x-goog-api-key"
		case strings.Contains(lower, "anthropic-version") || strings.Contains(lower, "x-api-key") && strings.Contains(lower, "claude"):
			spec.AuthType = "anthropic"
			spec.AuthHeader = "x-api-key"
		case strings.Contains(lower, "x-api-key"):
			spec.AuthType = "header"
			spec.AuthHeader = "x-api-key"
		case strings.Contains(lower, "query") && (strings.Contains(lower, "api_key") || strings.Contains(lower, "?key=")):
			spec.AuthType = "query"
			if strings.Contains(lower, "api_key") {
				spec.AuthQuery = "api_key"
			} else {
				spec.AuthQuery = "key"
			}
		case strings.Contains(lower, "无需鉴权") || strings.Contains(lower, "no auth"):
			spec.AuthType = "none"
		default:
			spec.AuthType = "bearer"
		}
	}

	// 6. Parse code blocks (JSON request / JSON response / raw HTTP)
	codeMatches := mdCodeBlockRegex.FindAllStringSubmatchIndex(norm, -1)
	for _, idxPair := range codeMatches {
		if len(idxPair) < 6 {
			continue
		}
		blockStart := idxPair[0]
		lang := strings.ToLower(strings.TrimSpace(norm[idxPair[2]:idxPair[3]]))
		body := strings.TrimSpace(norm[idxPair[4]:idxPair[5]])
		if body == "" {
			continue
		}
		if lang == "http" && isRawHTTPMessage(body) {
			if httpSpec, err := parseRawHTTPDoc(body); err == nil {
				spec = mergeSpecMissingFields(spec, httpSpec)
			}
			continue
		}
		if lang == "bash" || lang == "sh" || lang == "shell" || lang == "curl" {
			continue // Already handled by extractAllCurlCalls above
		}

		// Context preceding this code block (up to 160 chars) to tell request vs response
		ctxStart := blockStart - 160
		if ctxStart < 0 {
			ctxStart = 0
		}
		beforeCtx := strings.ToLower(norm[ctxStart:blockStart])
		isRespCtx := containsAnySubstr(beforeCtx, "响应", "返回", "response", "output", "轮询结果", "状态查询返回") &&
			!containsAnySubstr(beforeCtx, "请求体", "请求示例", "request body", "request example")
		isReqCtx := containsAnySubstr(beforeCtx, "请求体", "请求示例", "请求参数示例", "request body", "request example", "payload")

		if objStr, ok := findOutermostJSONObject(body); ok {
			var obj map[string]any
			if json.Unmarshal([]byte(objStr), &obj) == nil && len(obj) > 0 {
				treatAsReq := isReqCtx || (!isRespCtx && isLikelyRequestJSON(obj))
				if treatAsReq {
					keys := make([]string, 0, len(obj))
					for k := range obj {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						v := obj[k]
						spec.Parameters = upsertExtractedParam(spec.Parameters, ExtractedAPIParameter{
							Name:         k,
							Type:         inferJSONValueType(v),
							Required:     isLikelyRequiredParamName(k),
							DefaultValue: sanitizeExampleDefault(k, v),
							In:           "body",
						})
						if isModelParamName(k) {
							if s, ok := v.(string); ok && strings.TrimSpace(s) != "" && !isPlaceholderValue(s) {
								spec.Models = appendUniqueStr(spec.Models, strings.TrimSpace(s))
							}
						}
					}
				} else {
					collectResponsePathsFromJSONSample(obj, "", 0, &spec.ResponseMapping)
				}
			}
		}
	}

	// 7. Parse Markdown parameter tables (| 参数名 | 类型 | 必填 | 默认值 | 说明 |)
	parseMarkdownTables(norm, &spec)

	// 8. Validate we extracted at least something actionable
	if spec.CreatePath == "" && spec.BaseURL == "" && len(spec.Parameters) == 0 {
		return spec, errors.New("未能从文档中提取出有效的接口地址、路径或请求参数，请补充接口 URL / 请求示例或使用 AI 解析")
	}
	if spec.CreateMethod == "" {
		spec.CreateMethod = http.MethodPost
	}
	if spec.ContentType == "" {
		if strings.Contains(strings.ToLower(norm), "multipart/form-data") {
			spec.ContentType = "multipart/form-data"
		} else {
			spec.ContentType = "application/json"
		}
	}
	return spec, nil
}

func parseMarkdownTables(md string, spec *ExtractedAPISpec) {
	lines := strings.Split(md, "\n")
	lastHeading := ""

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "#") {
			lastHeading = strings.ToLower(cleanMarkdownInline(strings.TrimLeft(trimmed, "#")))
			continue
		}
		// Check if line i is a Markdown table header followed by separator line i+1 (e.g. | --- | --- |)
		if !strings.Contains(trimmed, "|") || i+1 >= len(lines) {
			continue
		}
		sepLine := strings.TrimSpace(lines[i+1])
		if !isMarkdownTableSeparator(sepLine) {
			continue
		}

		headers := splitMarkdownTableRow(trimmed)
		if len(headers) < 2 {
			continue
		}

		nameCol, typeCol, reqCol, defaultCol, descCol := -1, -1, -1, -1, -1
		for idx, h := range headers {
			lh := strings.ToLower(cleanMarkdownInline(h))
			switch {
			case nameCol < 0 && containsAnySubstr(lh, "参数", "字段", "名称", "name", "param", "field", "key"):
				nameCol = idx
			case typeCol < 0 && containsAnySubstr(lh, "类型", "type", "格式"):
				typeCol = idx
			case reqCol < 0 && containsAnySubstr(lh, "必填", "必须", "必选", "required", "mandatory"):
				reqCol = idx
			case defaultCol < 0 && containsAnySubstr(lh, "默认", "示例", "default", "example"):
				defaultCol = idx
			case descCol < 0 && containsAnySubstr(lh, "说明", "描述", "含义", "备注", "description", "desc", "detail", "comment"):
				descCol = idx
			}
		}
		if nameCol < 0 {
			continue
		}

		isRespTable := containsAnySubstr(lastHeading, "响应", "返回", "response", "output", "结果字段") &&
			!containsAnySubstr(lastHeading, "请求", "入参", "request")

		i += 2
		for ; i < len(lines); i++ {
			rowLine := strings.TrimSpace(lines[i])
			if rowLine == "" || !strings.Contains(rowLine, "|") {
				i--
				break
			}
			cols := splitMarkdownTableRow(rowLine)
			if len(cols) <= nameCol {
				continue
			}
			rawName := cleanMarkdownInline(cols[nameCol])
			rawName = strings.Trim(rawName, "`* ")
			if rawName == "" || strings.Contains(rawName, " ") {
				continue
			}
			if isRespTable {
				classifyResponseFieldPath(lastDotSegment(rawName), rawName, nil, &spec.ResponseMapping)
				continue
			}

			pType := "string"
			if typeCol >= 0 && typeCol < len(cols) {
				if ct := normalizeParamType(cleanMarkdownInline(cols[typeCol])); ct != "" {
					pType = ct
				}
			}
			required := false
			if reqCol >= 0 && reqCol < len(cols) {
				required = parseRequiredFlag(cleanMarkdownInline(cols[reqCol]))
			}
			var defVal any
			if defaultCol >= 0 && defaultCol < len(cols) {
				rawDef := strings.TrimSpace(cleanMarkdownInline(cols[defaultCol]))
				if rawDef != "" && rawDef != "-" && rawDef != "无" && !strings.EqualFold(rawDef, "null") && !strings.EqualFold(rawDef, "none") && rawDef != "—" {
					defVal = parseScalarDefault(rawDef, pType)
				}
			}
			desc := ""
			if descCol >= 0 && descCol < len(cols) {
				desc = cleanMarkdownInline(cols[descCol])
			}

			enums := extractEnumHintsFromText(desc)
			param := ExtractedAPIParameter{
				Name:         rawName,
				Type:         pType,
				Required:     required,
				DefaultValue: defVal,
				Description:  desc,
				EnumValues:   enums,
				In:           "body",
			}
			spec.Parameters = upsertExtractedParam(spec.Parameters, param)
			if isModelParamName(rawName) {
				if s, ok := defVal.(string); ok && s != "" && !isPlaceholderValue(s) {
					spec.Models = appendUniqueStr(spec.Models, s)
				}
				for _, ev := range enums {
					spec.Models = appendUniqueStr(spec.Models, ev)
				}
			}
		}
	}
}

func isMarkdownTableSeparator(line string) bool {
	if !strings.Contains(line, "-") || !strings.Contains(line, "|") {
		return false
	}
	cells := splitMarkdownTableRow(line)
	if len(cells) < 2 {
		return false
	}
	for _, c := range cells {
		c = strings.TrimSpace(c)
		c = strings.Trim(c, ":")
		if len(c) < 2 {
			return false
		}
		for _, r := range c {
			if r != '-' {
				return false
			}
		}
	}
	return true
}

func splitMarkdownTableRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	parts := strings.Split(s, "|")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func parseRequiredFlag(s string) bool {
	ls := strings.ToLower(strings.TrimSpace(s))
	switch ls {
	case "是", "必填", "必选", "必须", "true", "yes", "y", "required", "✓", "✔", "*", "1":
		return true
	default:
		return strings.Contains(ls, "必填") || strings.Contains(ls, "required")
	}
}

func normalizeParamType(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(l, "int"):
		return "integer"
	case strings.Contains(l, "float") || strings.Contains(l, "double") || strings.Contains(l, "num"):
		return "number"
	case strings.Contains(l, "bool"):
		return "boolean"
	case strings.Contains(l, "media") || strings.Contains(l, "file") || strings.Contains(l, "image[]"):
		return "media[]"
	case strings.Contains(l, "array") || strings.Contains(l, "list") || strings.HasSuffix(l, "[]"):
		return "array"
	case strings.Contains(l, "obj") || strings.Contains(l, "map") || strings.Contains(l, "dict") || strings.Contains(l, "json"):
		return "object"
	case strings.Contains(l, "str") || strings.Contains(l, "text"):
		return "string"
	default:
		return "string"
	}
}

func parseScalarDefault(raw, pType string) any {
	clean := strings.Trim(strings.TrimSpace(raw), "`\"'")
	switch pType {
	case "integer":
		if n, err := strconv.Atoi(clean); err == nil {
			return n
		}
	case "number":
		if f, err := strconv.ParseFloat(clean, 64); err == nil {
			return f
		}
	case "boolean":
		if strings.EqualFold(clean, "true") {
			return true
		}
		if strings.EqualFold(clean, "false") {
			return false
		}
	}
	return clean
}

var backtickCodeRegex = regexp.MustCompile("`([^`]+)`")

func extractEnumHintsFromText(desc string) []string {
	var out []string
	for _, m := range backtickCodeRegex.FindAllStringSubmatch(desc, -1) {
		if len(m) > 1 {
			v := strings.TrimSpace(m[1])
			if v != "" && len(v) <= 64 && !strings.Contains(v, " ") {
				out = appendUniqueStr(out, v)
			}
		}
	}
	return out
}

func cleanMarkdownInline(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

func cleanTrailingURLPunct(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), ".,;)`'\"。，；）")
}

func extractOriginAndBasePrefix(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	norm := u.Scheme + "://" + u.Host
	p := strings.TrimRight(u.Path, "/")
	// Preserve pure API version prefix if present (e.g. https://api.xxx.com/v1)
	if p != "" && isPureVersionPath(p) {
		return norm + p
	}
	return norm
}

// =============================================================================
// Shared Parsing, Classification, Normalization & Compilation Helpers
// =============================================================================

func applyAuthorizationHeaderValue(val string, spec *ExtractedAPISpec) {
	lv := strings.ToLower(strings.TrimSpace(val))
	switch {
	case strings.HasPrefix(lv, "basic "):
		spec.AuthType = "basic"
	case strings.HasPrefix(lv, "bearer "):
		spec.AuthType = "bearer"
		spec.AuthHeader = "Authorization"
		spec.AuthPrefix = "Bearer "
	case strings.HasPrefix(lv, "token "):
		spec.AuthType = "bearer"
		spec.AuthHeader = "Authorization"
		spec.AuthPrefix = "Token "
	default:
		spec.AuthType = "bearer"
		spec.AuthHeader = "Authorization"
	}
}

func applyHeaderAuthDetection(headerName, headerVal string, spec *ExtractedAPISpec) {
	lh := strings.ToLower(strings.TrimSpace(headerName))
	switch {
	case lh == "x-goog-api-key":
		spec.AuthType = "google-api-key"
		spec.AuthHeader = headerName
	case lh == "authorization":
		applyAuthorizationHeaderValue(headerVal, spec)
	case lh == "x-api-key":
		if spec.AuthType == "anthropic" || strings.Contains(strings.ToLower(spec.BaseURL), "anthropic") {
			spec.AuthType = "anthropic"
			spec.AuthHeader = headerName
		} else {
			spec.AuthType = "header"
			spec.AuthHeader = headerName
		}
	default:
		spec.AuthType = "header"
		spec.AuthHeader = headerName
	}
}

func isAuthHeaderName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	return l == "authorization" || l == "x-api-key" || l == "api-key" || l == "x-goog-api-key" ||
		strings.Contains(l, "api-key") || strings.Contains(l, "apikey") || l == "x-auth-token"
}

func upsertExtractedParam(list []ExtractedAPIParameter, incoming ExtractedAPIParameter) []ExtractedAPIParameter {
	incoming.Name = strings.TrimSpace(incoming.Name)
	if incoming.Name == "" {
		return list
	}
	if incoming.In == "" {
		incoming.In = "body"
	}
	if incoming.Type == "" {
		incoming.Type = "string"
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, incoming.Name) && strings.EqualFold(defaultStr(list[i].In, "body"), incoming.In) {
			if incoming.Required {
				list[i].Required = true
			}
			if list[i].Description == "" && incoming.Description != "" {
				list[i].Description = incoming.Description
			}
			if list[i].DefaultValue == nil && incoming.DefaultValue != nil {
				list[i].DefaultValue = incoming.DefaultValue
			}
			if list[i].Type == "string" && incoming.Type != "" && incoming.Type != "string" {
				list[i].Type = incoming.Type
			}
			for _, ev := range incoming.EnumValues {
				list[i].EnumValues = appendUniqueStr(list[i].EnumValues, ev)
			}
			if list[i].MappedFrom == "" && incoming.MappedFrom != "" {
				list[i].MappedFrom = incoming.MappedFrom
			}
			return list
		}
	}
	return append(list, incoming)
}

func isLikelyRequestJSON(obj map[string]any) bool {
	reqScore := 0
	respScore := 0
	for k := range obj {
		lk := strings.ToLower(k)
		switch lk {
		case "prompt", "messages", "input", "negative_prompt", "temperature", "max_tokens", "aspect_ratio", "duration", "seconds", "resolution", "size", "voice", "steps", "cfg_scale", "n":
			reqScore += 2
		case "model":
			reqScore++
		case "choices", "usage", "task_id", "taskid", "job_id", "status", "state", "video_url", "image_url", "audio_url", "b64_json", "created", "object", "output", "result", "error", "code":
			respScore += 2
		case "data":
			respScore++
		}
	}
	return reqScore > respScore
}

func collectResponsePathsFromJSONSample(node any, prefix string, depth int, rm *ExtractedResponseMapping) {
	if node == nil || depth > 6 {
		return
	}
	switch tv := node.(type) {
	case map[string]any:
		keys := make([]string, 0, len(tv))
		for k := range tv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := tv[k]
			fullPath := k
			if prefix != "" {
				fullPath = prefix + "." + k
			}
			classifyResponseFieldPath(k, fullPath, v, rm)
			collectResponsePathsFromJSONSample(v, fullPath, depth+1, rm)
		}
	case []any:
		if len(tv) > 0 {
			nextPrefix := "0"
			if prefix != "" {
				nextPrefix = prefix + ".0"
			}
			collectResponsePathsFromJSONSample(tv[0], nextPrefix, depth+1, rm)
		}
	}
}

func classifyResponseFieldPath(key, fullPath string, sampleVal any, rm *ExtractedResponseMapping) {
	lk := strings.ToLower(strings.TrimSpace(key))
	lp := strings.ToLower(strings.TrimSpace(fullPath))
	valStr := strings.ToLower(strings.TrimSpace(exprString(sampleVal)))

	switch {
	case lk == "task_id" || lk == "taskid" || lk == "job_id" || lk == "jobid" || lk == "prediction_id" || lk == "generation_id":
		rm.TaskIDPaths = appendUniqueStr(rm.TaskIDPaths, fullPath)
	case lk == "id" && (prefixIsTopOrData(lp) && !strings.Contains(lp, "choices.") && !strings.Contains(lp, "tool_calls")):
		if !strings.HasPrefix(valStr, "chatcmpl-") {
			rm.TaskIDPaths = appendUniqueStr(rm.TaskIDPaths, fullPath)
		}
	case lk == "status" || lk == "state" || lk == "task_status" || lk == "job_status":
		rm.StatusPaths = appendUniqueStr(rm.StatusPaths, fullPath)
	case lk == "video_url" || lk == "videourl":
		rm.VideoURLPaths = appendUniqueStr(rm.VideoURLPaths, fullPath)
	case lk == "image_url" || lk == "imageurl" || lk == "b64_json":
		rm.ImageURLPaths = appendUniqueStr(rm.ImageURLPaths, fullPath)
	case lk == "audio_url" || lk == "audiourl":
		rm.AudioURLPaths = appendUniqueStr(rm.AudioURLPaths, fullPath)
	case lk == "url" || lk == "result_url" || lk == "file_url" || lk == "output_url" || lk == "download_url":
		switch {
		case strings.Contains(lp, "video") || strings.HasSuffix(valStr, ".mp4") || strings.HasSuffix(valStr, ".webm") || strings.HasSuffix(valStr, ".mov"):
			rm.VideoURLPaths = appendUniqueStr(rm.VideoURLPaths, fullPath)
		case strings.Contains(lp, "audio") || strings.HasSuffix(valStr, ".mp3") || strings.HasSuffix(valStr, ".wav") || strings.HasSuffix(valStr, ".ogg"):
			rm.AudioURLPaths = appendUniqueStr(rm.AudioURLPaths, fullPath)
		case strings.Contains(lp, "image") || strings.HasSuffix(valStr, ".png") || strings.HasSuffix(valStr, ".jpg") || strings.HasSuffix(valStr, ".jpeg") || strings.HasSuffix(valStr, ".webp"):
			rm.ImageURLPaths = appendUniqueStr(rm.ImageURLPaths, fullPath)
		default:
			rm.ResultURLPaths = appendUniqueStr(rm.ResultURLPaths, fullPath)
		}
	case lp == "choices.0.message.content" || lp == "choices.0.text" || lp == "content.0.text" || lp == "output.text" ||
		lp == "candidates.0.content.parts.0.text" || lk == "answer" || (lk == "text" && !strings.Contains(lp, "error")) ||
		(lk == "content" && isStringVal(sampleVal) && !strings.Contains(lp, "error")):
		rm.TextPaths = appendUniqueStr(rm.TextPaths, fullPath)
	case strings.Contains(lp, "error") && (lk == "code" || lk == "type"):
		rm.ErrorPaths = appendUniqueStr(rm.ErrorPaths, fullPath)
	case strings.Contains(lp, "error") && (lk == "message" || lk == "msg"):
		rm.MessagePaths = appendUniqueStr(rm.MessagePaths, fullPath)
	}
}

func prefixIsTopOrData(lp string) bool {
	return lp == "id" || lp == "data.id" || lp == "output.id" || lp == "result.id"
}

func isStringVal(v any) bool {
	_, ok := v.(string)
	return ok
}

func extractLooseJSONObjects(text string) []map[string]any {
	var out []map[string]any
	rem := text
	for {
		objStr, ok := findOutermostJSONObject(rem)
		if !ok {
			break
		}
		var obj map[string]any
		if json.Unmarshal([]byte(objStr), &obj) == nil && len(obj) > 0 {
			out = append(out, obj)
		}
		pos := strings.Index(rem, objStr)
		if pos < 0 {
			break
		}
		rem = rem[pos+len(objStr):]
	}
	return out
}

func inferJSONValueType(v any) string {
	switch tv := v.(type) {
	case bool:
		return "boolean"
	case float64:
		if tv == float64(int64(tv)) {
			return "integer"
		}
		return "number"
	case int, int64:
		return "integer"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "string"
	}
}

func isModelParamName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	return l == "model" || l == "model_id" || l == "modelid" || l == "model_name"
}

func isLikelyRequiredParamName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	switch l {
	case "model", "model_id", "prompt", "messages", "input", "text":
		return true
	default:
		return false
	}
}

func isPlaceholderValue(s string) bool {
	ls := strings.ToLower(strings.TrimSpace(s))
	return ls == "" || strings.HasPrefix(ls, "<") && strings.HasSuffix(ls, ">") ||
		strings.HasPrefix(ls, "$") || strings.Contains(ls, "your_") || strings.Contains(ls, "your-")
}

func sanitizeExampleDefault(name string, v any) any {
	if v == nil {
		return nil
	}
	l := strings.ToLower(name)
	// Do not hardcode example user prompts/messages as defaults
	if l == "prompt" || l == "messages" || l == "input" || l == "text" || l == "image_url" || l == "images" || l == "first_frame_url" {
		return nil
	}
	if s, ok := v.(string); ok {
		if isPlaceholderValue(s) || len(s) > 120 {
			return nil
		}
		return s
	}
	switch v.(type) {
	case bool, int, int64, float64:
		return v
	default:
		return nil
	}
}

func normalizeTaskIDPlaceholders(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	// Replace {task_id}, {taskId}, {id}, {job_id}, {prediction_id}, <task_id>, :task_id, :id -> {{taskId}}
	braceRe := regexp.MustCompile(`\{\{?\s*(?:task_?id|job_?id|id|prediction_?id|generation_?id|operation_?id|request_?id)\s*\}?\}`)
	p = braceRe.ReplaceAllString(p, "{{taskId}}")
	angleRe := regexp.MustCompile(`<\s*(?:task_?id|job_?id|id|prediction_?id)\s*>`)
	p = angleRe.ReplaceAllString(p, "{{taskId}}")
	colonRe := regexp.MustCompile(`:(?:task_?id|job_?id|id|prediction_?id)\b`)
	p = colonRe.ReplaceAllString(p, "{{taskId}}")
	return p
}

func resolveCapability(hint string, spec ExtractedAPISpec, rawDoc string) Capability {
	cleanHint := strings.ToLower(strings.TrimSpace(hint))
	if cleanHint != "" && cleanHint != "auto" && IsValidCapability(Capability(cleanHint)) {
		return Capability(cleanHint)
	}
	if IsValidCapability(spec.Capability) {
		return spec.Capability
	}

	scores := map[Capability]int{
		CapabilityText:  0,
		CapabilityImage: 0,
		CapabilityVideo: 0,
		CapabilityAudio: 0,
	}

	signal := strings.ToLower(strings.Join([]string{
		spec.Name,
		spec.Description,
		spec.CreatePath,
		spec.PollPath,
		strings.Join(spec.Models, " "),
	}, " "))

	for _, p := range spec.Parameters {
		signal += " " + strings.ToLower(p.Name)
	}
	if len(spec.ResponseMapping.VideoURLPaths) > 0 {
		scores[CapabilityVideo] += 40
	}
	if len(spec.ResponseMapping.ImageURLPaths) > 0 {
		scores[CapabilityImage] += 35
	}
	if len(spec.ResponseMapping.AudioURLPaths) > 0 || spec.ResponseMapping.BinaryPayload {
		scores[CapabilityAudio] += 40
	}
	if len(spec.ResponseMapping.TextPaths) > 0 {
		scores[CapabilityText] += 25
	}

	for _, kw := range []string{"video", "seedance", "kling", "sora", "veo", "runway", "hailuo", "vidu", "t2v", "i2v", "视频", "duration", "seconds", "fps", "first_frame"} {
		if strings.Contains(signal, kw) {
			scores[CapabilityVideo] += 15
		}
	}
	for _, kw := range []string{"image", "flux", "dall", "sdxl", "imagen", "midjourney", "jimeng-image", "draw", "paint", "生图", "图像", "图片", "b64_json", "negative_prompt", "txt2img"} {
		if strings.Contains(signal, kw) {
			scores[CapabilityImage] += 15
		}
	}
	for _, kw := range []string{"audio", "speech", "tts", "voice", "music", "suno", "音频", "语音", "配音"} {
		if strings.Contains(signal, kw) {
			scores[CapabilityAudio] += 15
		}
	}
	for _, kw := range []string{"chat", "completions", "messages", "llm", "gpt-", "deepseek", "claude", "gemini", "max_tokens", "temperature", "对话", "文本"} {
		if strings.Contains(signal, kw) {
			scores[CapabilityText] += 15
		}
	}

	// Tie-breaker using full doc keywords when specific signals are sparse
	bestCap := CapabilityText
	bestScore := -1
	for _, c := range []Capability{CapabilityVideo, CapabilityImage, CapabilityAudio, CapabilityText} {
		if scores[c] > bestScore {
			bestScore = scores[c]
			bestCap = c
		}
	}
	if bestScore == 0 {
		ld := strings.ToLower(rawDoc)
		switch {
		case strings.Contains(ld, "video") || strings.Contains(ld, "视频"):
			return CapabilityVideo
		case strings.Contains(ld, "image") || strings.Contains(ld, "图片") || strings.Contains(ld, "生图"):
			return CapabilityImage
		case strings.Contains(ld, "audio") || strings.Contains(ld, "speech") || strings.Contains(ld, "语音"):
			return CapabilityAudio
		default:
			return CapabilityText
		}
	}
	return bestCap
}

func mergeSpecMissingFields(primary, fallback ExtractedAPISpec) ExtractedAPISpec {
	if primary.Name == "" {
		primary.Name = fallback.Name
	}
	if primary.Description == "" {
		primary.Description = fallback.Description
	}
	if primary.BaseURL == "" {
		primary.BaseURL = fallback.BaseURL
	}
	if primary.CreateMethod == "" {
		primary.CreateMethod = fallback.CreateMethod
	}
	if primary.CreatePath == "" {
		primary.CreatePath = fallback.CreatePath
	}
	if primary.ContentType == "" {
		primary.ContentType = fallback.ContentType
	}
	if primary.PollPath == "" && fallback.PollPath != "" {
		primary.PollPath = fallback.PollPath
		primary.PollMethod = defaultStr(primary.PollMethod, fallback.PollMethod)
	}
	if primary.ResultPath == "" && fallback.ResultPath != "" {
		primary.ResultPath = fallback.ResultPath
		primary.ResultMethod = defaultStr(primary.ResultMethod, fallback.ResultMethod)
	}
	if primary.AuthType == "" {
		primary.AuthType = fallback.AuthType
		primary.AuthHeader = defaultStr(primary.AuthHeader, fallback.AuthHeader)
		primary.AuthPrefix = defaultStr(primary.AuthPrefix, fallback.AuthPrefix)
		primary.AuthQuery = defaultStr(primary.AuthQuery, fallback.AuthQuery)
	}
	if len(primary.Parameters) == 0 && len(fallback.Parameters) > 0 {
		primary.Parameters = fallback.Parameters
	}
	for _, m := range fallback.Models {
		primary.Models = appendUniqueStr(primary.Models, m)
	}
	if len(primary.ResponseMapping.TaskIDPaths) == 0 {
		primary.ResponseMapping.TaskIDPaths = fallback.ResponseMapping.TaskIDPaths
	}
	if len(primary.ResponseMapping.StatusPaths) == 0 {
		primary.ResponseMapping.StatusPaths = fallback.ResponseMapping.StatusPaths
	}
	if len(primary.ResponseMapping.TextPaths) == 0 {
		primary.ResponseMapping.TextPaths = fallback.ResponseMapping.TextPaths
	}
	if len(primary.ResponseMapping.ImageURLPaths) == 0 {
		primary.ResponseMapping.ImageURLPaths = fallback.ResponseMapping.ImageURLPaths
	}
	if len(primary.ResponseMapping.VideoURLPaths) == 0 {
		primary.ResponseMapping.VideoURLPaths = fallback.ResponseMapping.VideoURLPaths
	}
	if len(primary.ResponseMapping.AudioURLPaths) == 0 {
		primary.ResponseMapping.AudioURLPaths = fallback.ResponseMapping.AudioURLPaths
	}
	if len(primary.ResponseMapping.ResultURLPaths) == 0 {
		primary.ResponseMapping.ResultURLPaths = fallback.ResponseMapping.ResultURLPaths
	}
	return primary
}

func finalizeExtractedSpec(spec ExtractedAPISpec, req DeployPluginFromDocRequest) (ExtractedAPISpec, []string) {
	var warnings []string

	// Normalize Capability
	explicitCap := strings.ToLower(strings.TrimSpace(req.Capability))
	if explicitCap != "" && explicitCap != "auto" && IsValidCapability(Capability(explicitCap)) {
		spec.Capability = Capability(explicitCap)
	} else {
		spec.Capability = resolveCapability("", spec, req.DocText)
	}

	// Normalize BaseURL
	if rawBase := SanitizeInputText(spec.BaseURL); rawBase != "" {
		if normBase, err := NormalizeBaseURL(rawBase); err == nil {
			spec.BaseURL = normBase
		} else {
			warnings = append(warnings, fmt.Sprintf("解析到的 BaseURL (%q) 格式异常：%v", rawBase, err))
			spec.BaseURL = ""
		}
	} else {
		warnings = append(warnings, "文档中未找到明确的 BaseURL，部署后请在渠道配置中手动填写服务域名")
	}

	// Normalize CreateMethod & CreatePath
	spec.CreateMethod = strings.ToUpper(strings.TrimSpace(spec.CreateMethod))
	if spec.CreateMethod == "" {
		spec.CreateMethod = http.MethodPost
	}
	spec.CreatePath = strings.TrimSpace(spec.CreatePath)
	if spec.CreatePath == "" {
		switch spec.Capability {
		case CapabilityImage:
			spec.CreatePath = "/v1/images/generations"
		case CapabilityVideo:
			spec.CreatePath = "/v1/videos"
		case CapabilityAudio:
			spec.CreatePath = "/v1/audio/speech"
		default:
			spec.CreatePath = "/v1/chat/completions"
		}
		warnings = append(warnings, fmt.Sprintf("文档中未明确指定端点路径，已按 %s 能力默认设置为 %s", spec.Capability, spec.CreatePath))
	} else if !strings.HasPrefix(spec.CreatePath, "/") && !strings.HasPrefix(strings.ToLower(spec.CreatePath), "http") {
		spec.CreatePath = "/" + spec.CreatePath
	}

	if spec.ContentType == "" {
		spec.ContentType = "application/json"
	}

	// Normalize PollPath & ResultPath
	if spec.PollPath != "" {
		spec.PollPath = normalizeTaskIDPlaceholders(spec.PollPath)
		if !strings.HasPrefix(spec.PollPath, "/") && !strings.HasPrefix(strings.ToLower(spec.PollPath), "http") {
			spec.PollPath = "/" + spec.PollPath
		}
		if spec.PollMethod == "" {
			spec.PollMethod = http.MethodGet
		}
	}
	if spec.ResultPath != "" {
		spec.ResultPath = normalizeTaskIDPlaceholders(spec.ResultPath)
		if !strings.HasPrefix(spec.ResultPath, "/") && !strings.HasPrefix(strings.ToLower(spec.ResultPath), "http") {
			spec.ResultPath = "/" + spec.ResultPath
		}
		if spec.ResultMethod == "" {
			spec.ResultMethod = http.MethodGet
		}
	}

	// Normalize AuthType
	spec.AuthType = normalizeAuthType(spec.AuthType, spec.AuthHeader, spec.AuthQuery)

	// Normalize parameters & infer MappedFrom
	cleanParams := make([]ExtractedAPIParameter, 0, len(spec.Parameters))
	for _, p := range spec.Parameters {
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			continue
		}
		if p.Type == "" {
			p.Type = "string"
		}
		if p.In == "" {
			p.In = "body"
		}
		if p.MappedFrom == "" {
			p.MappedFrom = inferParameterMapping(p.Name, spec.Capability)
		}
		cleanParams = upsertExtractedParam(cleanParams, p)
	}
	spec.Parameters = cleanParams

	if tm := SanitizeInputText(req.TestModel); tm != "" {
		spec.Models = appendUniqueStr(spec.Models, tm)
	}

	return spec, warnings
}

func normalizeAuthType(rawType, authHeader, authQuery string) string {
	lt := strings.ToLower(strings.TrimSpace(rawType))
	switch lt {
	case "bearer", "anthropic", "google-api-key", "header", "query", "basic", "none", "volcengine-v4", "aws-sigv4", "tc3":
		return lt
	case "claude":
		return "anthropic"
	case "gemini":
		return "google-api-key"
	case "apikey", "api-key", "api_key":
		if strings.TrimSpace(authQuery) != "" {
			return "query"
		}
		if strings.EqualFold(authHeader, "x-goog-api-key") {
			return "google-api-key"
		}
		return "header"
	case "":
		if strings.TrimSpace(authQuery) != "" {
			return "query"
		}
		if strings.TrimSpace(authHeader) != "" && !strings.EqualFold(authHeader, "authorization") {
			if strings.EqualFold(authHeader, "x-goog-api-key") {
				return "google-api-key"
			}
			return "header"
		}
		return "bearer"
	default:
		return "bearer"
	}
}

func inferParameterMapping(paramName string, capKind Capability) string {
	l := strings.ToLower(strings.TrimSpace(paramName))
	switch l {
	case "model", "model_id", "modelid", "model_name":
		return "model"
	case "messages":
		return "messages"
	case "prompt", "text", "input", "content", "query":
		if capKind == CapabilityText && l == "messages" {
			return "messages"
		}
		return "prompt"
	case "system", "system_prompt", "instructions":
		return "instructions"
	case "aspect_ratio", "aspectratio", "ratio", "size", "image_size", "imagesize":
		return "aspectRatio"
	case "resolution", "video_resolution":
		return "resolution"
	case "duration", "seconds", "duration_sec", "video_duration", "length":
		return "duration"
	case "quality":
		return "quality"
	case "n", "num_images", "image_count", "imagecount", "count", "sample_count", "batch_size":
		return "imageCount"
	case "image", "images", "image_url", "image_urls", "input_image", "reference_images", "first_frame_url", "first_frame", "init_image", "input_reference":
		return "images"
	case "video", "videos", "video_url", "reference_videos":
		return "videos"
	case "audio", "audios", "audio_url", "reference_audios":
		return "audios"
	case "generate_audio", "with_audio", "audio_enabled":
		return "generateAudio"
	case "watermark":
		return "watermark"
	default:
		return "providerOptions.custom." + paramName
	}
}

func deriveDefaultPluginName(spec ExtractedAPISpec) string {
	if u, err := url.Parse(spec.BaseURL); err == nil && u.Hostname() != "" {
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "api.")
		return fmt.Sprintf("%s (%s)", host, spec.Capability)
	}
	return fmt.Sprintf("自定义 %s 协议插件", spec.Capability)
}

func generateSafePluginID(pluginName string, spec ExtractedAPISpec) string {
	// Prefer ASCII host + capability, falling back to slugified pluginName / path
	var parts []string
	if u, err := url.Parse(spec.BaseURL); err == nil && u.Hostname() != "" {
		host := strings.ToLower(u.Hostname())
		host = strings.TrimPrefix(host, "api.")
		host = strings.TrimPrefix(host, "www.")
		if ip := net.ParseIP(host); ip == nil && host != "localhost" {
			if s := slugifyASCII(host); s != "" {
				parts = append(parts, s)
			}
		}
	}
	if len(parts) == 0 {
		if s := slugifyASCII(pluginName); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		if s := slugifyASCII(spec.CreatePath); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "custom-api")
	}
	capStr := string(spec.Capability)
	baseSlug := strings.Join(parts, "-")
	if capStr != "" && !strings.HasSuffix(baseSlug, "-"+capStr) && baseSlug != capStr {
		baseSlug = baseSlug + "-" + capStr
	}
	if len(baseSlug) > 60 {
		baseSlug = strings.TrimRight(baseSlug[:60], "-_")
	}
	if baseSlug == "" {
		baseSlug = "custom-" + randHex(4)
	}
	return baseSlug
}

func slugifyASCII(s string) string {
	var b strings.Builder
	prevDash := true
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// =============================================================================
// Compiler: ExtractedAPISpec -> Standard yingce.plugin/v2 Manifest
// =============================================================================

// CompileSpecToManifest compiles a normalized ExtractedAPISpec into an executable yingce.plugin/v2 Manifest.
func CompileSpecToManifest(spec ExtractedAPISpec, pluginID, providerID, pluginName string) (Manifest, error) {
	if err := ValidatePluginID(pluginID); err != nil {
		return Manifest{}, err
	}
	if err := ValidatePluginID(providerID); err != nil {
		return Manifest{}, err
	}
	if !IsValidCapability(spec.Capability) {
		return Manifest{}, fmt.Errorf("无效的能力类型: %q", spec.Capability)
	}

	// Configuration fields based on authType
	var configFields []ManifestField
	switch spec.AuthType {
	case "none":
		configFields = nil
	case "basic", "volcengine-v4", "aws-sigv4", "tc3":
		configFields = []ManifestField{
			{Name: "apiKey", Type: "secret", Label: "API Key / Access Key", Required: true, Secret: true},
			{Name: "secretKey", Type: "secret", Label: "Secret Key", Required: true, Secret: true},
		}
	default:
		configFields = []ManifestField{
			{Name: "apiKey", Type: "secret", Label: "API Key", Required: true, Secret: true},
		}
	}

	// Auth specification
	auth := ManifestAuth{
		Type:   spec.AuthType,
		Field:  "apiKey",
		Header: spec.AuthHeader,
		Prefix: spec.AuthPrefix,
		Query:  spec.AuthQuery,
	}
	if spec.AuthType == "basic" || spec.AuthType == "volcengine-v4" || spec.AuthType == "aws-sigv4" || spec.AuthType == "tc3" {
		auth.SecretField = "secretKey"
	}

	// Manifest Parameters list & Create.Body / Create.Query expressions
	manifestParams := make([]Parameter, 0, len(spec.Parameters))
	bodyExpr := make(map[string]any)
	queryExpr := make(map[string]any)

	for _, p := range spec.Parameters {
		mp := Parameter{
			Name:        p.Name,
			Type:        p.Type,
			Required:    p.Required,
			Description: p.Description,
			Mapping:     p.MappedFrom,
		}
		if len(p.EnumValues) > 0 {
			mp.Values = p.EnumValues
		}
		manifestParams = append(manifestParams, mp)

		expr := buildParamValueExpr(p, providerID)
		if expr == nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(p.In)) {
		case "query":
			queryExpr[p.Name] = expr
		case "header":
			// Static headers are handled below
		default:
			bodyExpr[p.Name] = expr
		}
	}

	// Guarantee a minimal working body when documentation omitted request body examples completely
	if len(bodyExpr) == 0 && strings.ToUpper(spec.CreateMethod) != http.MethodGet {
		switch spec.Capability {
		case CapabilityText:
			bodyExpr["model"] = map[string]any{"$ref": "request.model"}
			bodyExpr["messages"] = map[string]any{"$ref": "request.messages"}
		case CapabilityAudio:
			bodyExpr["model"] = map[string]any{"$ref": "request.model"}
			bodyExpr["input"] = map[string]any{"$ref": "request.prompt"}
		default:
			bodyExpr["model"] = map[string]any{"$ref": "request.model"}
			bodyExpr["prompt"] = map[string]any{"$ref": "request.prompt"}
		}
	}

	// Clean non-auth static headers
	createHeaders := make(map[string]any)
	for hk, hv := range spec.CreateHeaders {
		if isAuthHeaderName(hk) || strings.EqualFold(hk, "content-type") || strings.EqualFold(hk, "accept") {
			continue
		}
		if strings.TrimSpace(hv) != "" {
			createHeaders[hk] = hv
		}
	}

	createOp := ManifestOperation{
		Method:      defaultStr(spec.CreateMethod, http.MethodPost),
		Path:        spec.CreatePath,
		ContentType: defaultStr(spec.ContentType, "application/json"),
		Body:        bodyExpr,
	}
	if len(createHeaders) > 0 {
		createOp.Headers = createHeaders
	}
	if len(queryExpr) > 0 {
		createOp.Query = queryExpr
	}

	var pollOp *ManifestOperation
	if strings.TrimSpace(spec.PollPath) != "" {
		pollOp = &ManifestOperation{
			Method: defaultStr(spec.PollMethod, http.MethodGet),
			Path:   spec.PollPath,
		}
	}

	var resultOp *ManifestOperation
	if strings.TrimSpace(spec.ResultPath) != "" {
		resultOp = &ManifestOperation{
			Method: defaultStr(spec.ResultMethod, http.MethodGet),
			Path:   spec.ResultPath,
		}
	}

	// Build ManifestResponse
	respSpec := buildManifestResponse(spec, pollOp != nil)

	desc := strings.TrimSpace(spec.Description)
	if desc == "" {
		desc = fmt.Sprintf("由接口文档自动解析并热部署的 %s 协议插件 (%s %s)。", spec.Capability, createOp.Method, createOp.Path)
	}

	prov := ManifestProvider{
		ID:           providerID,
		Label:        pluginName,
		Capabilities: []Capability{spec.Capability},
		Scopes:       []string{"admin.system-channel", "user.custom-channel", "canvas", "creation", "agent"},
		BaseURL:      spec.BaseURL,
		Auth:         auth,
		Parameters:   manifestParams,
		Create:       createOp,
		Poll:         pollOp,
		Result:       resultOp,
		Response:     respSpec,
	}

	manifest := Manifest{
		APIVersion:    SupportedAPIVersion,
		ID:            pluginID,
		Name:          pluginName,
		Version:       "1.0.0",
		Author:        "AI Auto-Deploy / 影策",
		Description:   desc,
		Documentation: renderCompiledPluginDocumentation(spec, pluginID, providerID, pluginName),
		Permissions:   []string{"generation.run", "media.read"},
		Configuration: ManifestConfiguration{Fields: configFields},
		Contributes: ManifestContributions{
			Providers: []ManifestProvider{prov},
		},
	}
	return manifest, nil
}

func buildParamValueExpr(p ExtractedAPIParameter, providerID string) any {
	mapped := strings.TrimSpace(p.MappedFrom)
	extraRef := map[string]any{"$ref": "request.extra." + p.Name}
	provOptRef := map[string]any{"$ref": fmt.Sprintf("request.providerOptions.%s.%s", providerID, p.Name)}

	switch mapped {
	case "model":
		if p.DefaultValue != nil {
			return map[string]any{"$coalesce": []any{map[string]any{"$ref": "request.model"}, p.DefaultValue}}
		}
		return map[string]any{"$ref": "request.model"}

	case "messages":
		return map[string]any{"$ref": "request.messages"}

	case "prompt":
		return map[string]any{"$ref": "request.prompt"}

	case "instructions":
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": []any{
			map[string]any{"$ref": "request.instructions"},
			extraRef,
			provOptRef,
		}}}

	case "aspectRatio":
		chain := []any{extraRef, provOptRef, map[string]any{"$ref": "request.aspectRatio"}}
		if p.DefaultValue != nil {
			chain = append(chain, p.DefaultValue)
		}
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": chain}}

	case "resolution":
		chain := []any{extraRef, provOptRef, map[string]any{"$ref": "request.resolution"}}
		if p.DefaultValue != nil {
			chain = append(chain, p.DefaultValue)
		}
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": chain}}

	case "duration":
		durExpr := any(map[string]any{"$ref": "request.duration"})
		if strings.EqualFold(p.Type, "string") {
			durExpr = map[string]any{"$toString": map[string]any{"$ref": "request.duration"}}
		}
		chain := []any{extraRef, provOptRef, durExpr}
		if p.DefaultValue != nil {
			chain = append(chain, p.DefaultValue)
		}
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": chain}}

	case "quality":
		chain := []any{extraRef, provOptRef, map[string]any{"$ref": "request.quality"}}
		if p.DefaultValue != nil {
			chain = append(chain, p.DefaultValue)
		}
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": chain}}

	case "imageCount":
		var fallback any = p.DefaultValue
		return map[string]any{
			"$omitEmpty": map[string]any{
				"$if": map[string]any{
					"condition": map[string]any{"$gt": []any{map[string]any{"$ref": "request.imageCount"}, 0}},
					"then":      map[string]any{"$ref": "request.imageCount"},
					"else":      fallback,
				},
			},
		}

	case "images":
		mappedList := map[string]any{
			"$map": map[string]any{
				"from": map[string]any{"$ref": "request.images"},
				"as":   "media",
				"in":   map[string]any{"$ref": "media.value"},
			},
		}
		if strings.EqualFold(p.Type, "string") {
			return map[string]any{"$omitEmpty": map[string]any{"$first": mappedList}}
		}
		return map[string]any{"$omitEmpty": mappedList}

	case "videos":
		mappedList := map[string]any{
			"$map": map[string]any{
				"from": map[string]any{"$ref": "request.videos"},
				"as":   "media",
				"in":   map[string]any{"$ref": "media.value"},
			},
		}
		if strings.EqualFold(p.Type, "string") {
			return map[string]any{"$omitEmpty": map[string]any{"$first": mappedList}}
		}
		return map[string]any{"$omitEmpty": mappedList}

	case "audios":
		mappedList := map[string]any{
			"$map": map[string]any{
				"from": map[string]any{"$ref": "request.audios"},
				"as":   "media",
				"in":   map[string]any{"$ref": "media.value"},
			},
		}
		if strings.EqualFold(p.Type, "string") {
			return map[string]any{"$omitEmpty": map[string]any{"$first": mappedList}}
		}
		return map[string]any{"$omitEmpty": mappedList}

	case "generateAudio":
		return map[string]any{"$coalesce": []any{extraRef, provOptRef, map[string]any{"$ref": "request.generateAudio"}}}

	case "watermark":
		return map[string]any{"$coalesce": []any{extraRef, provOptRef, map[string]any{"$ref": "request.watermark"}}}

	default:
		// Never force stream=true by default in synchronous task execution
		if strings.EqualFold(p.Name, "stream") {
			return map[string]any{"$omitEmpty": map[string]any{"$coalesce": []any{extraRef, provOptRef}}}
		}
		chain := []any{extraRef, provOptRef}
		if p.DefaultValue != nil {
			chain = append(chain, p.DefaultValue)
		}
		return map[string]any{"$omitEmpty": map[string]any{"$coalesce": chain}}
	}
}

func buildManifestResponse(spec ExtractedAPISpec, isAsync bool) ManifestResponse {
	rm := spec.ResponseMapping
	resp := ManifestResponse{
		TaskIDPaths:   dedupeStrings(rm.TaskIDPaths),
		StatusPaths:   dedupeStrings(rm.StatusPaths),
		TextPaths:     dedupeStrings(rm.TextPaths),
		ErrorPaths:    dedupeStrings(append(append([]string(nil), rm.ErrorPaths...), "error.code", "error.message")),
		MessagePaths:  dedupeStrings(append(append([]string(nil), rm.MessagePaths...), "error.message", "message")),
		BinaryPayload: rm.BinaryPayload,
	}

	var mediaPaths []string
	mediaPaths = append(mediaPaths, rm.ImageURLPaths...)
	mediaPaths = append(mediaPaths, rm.VideoURLPaths...)
	mediaPaths = append(mediaPaths, rm.AudioURLPaths...)
	mediaPaths = append(mediaPaths, rm.ResultURLPaths...)
	resp.ResultURLPaths = dedupeStrings(mediaPaths)

	if isAsync {
		if len(resp.TaskIDPaths) == 0 {
			resp.TaskIDPaths = []string{"id", "task_id", "taskId", "data.task_id", "data.taskId", "data.id", "output.task_id"}
		}
		if len(resp.StatusPaths) == 0 {
			resp.StatusPaths = []string{"status", "state", "data.status", "data.state", "output.task_status"}
		}
		resp.ResultEphemeral = true
	} else if len(resp.StatusPaths) == 0 {
		resp.Status = "succeeded"
	}

	if resp.BinaryPayload {
		resp.ResultKind = string(spec.Capability)
	}
	return resp
}

func renderCompiledPluginDocumentation(spec ExtractedAPISpec, pluginID, providerID, pluginName string) string {
	var sb strings.Builder
	sb.WriteString("# " + pluginName + "\n\n")
	if spec.Description != "" {
		sb.WriteString(spec.Description + "\n\n")
	}
	sb.WriteString("## 协议信息\n\n")
	sb.WriteString(fmt.Sprintf("- 插件 ID：`%s`\n", pluginID))
	sb.WriteString(fmt.Sprintf("- Provider ID：`%s`\n", providerID))
	sb.WriteString(fmt.Sprintf("- 能力：`%s`\n", spec.Capability))
	if spec.BaseURL != "" {
		sb.WriteString(fmt.Sprintf("- 默认 Base URL：`%s`\n", spec.BaseURL))
	}
	sb.WriteString(fmt.Sprintf("- 鉴权方式：`%s`\n", spec.AuthType))
	sb.WriteString(fmt.Sprintf("- 创建端点：`%s %s`\n", spec.CreateMethod, spec.CreatePath))
	if spec.PollPath != "" {
		sb.WriteString(fmt.Sprintf("- 异步轮询端点：`%s %s`\n", defaultStr(spec.PollMethod, http.MethodGet), spec.PollPath))
	}
	if len(spec.Models) > 0 {
		sb.WriteString(fmt.Sprintf("- 已知模型：`%s`\n", strings.Join(spec.Models, "`, `")))
	}
	if len(spec.Parameters) > 0 {
		sb.WriteString("\n## 请求参数清单\n\n| 参数名 | 类型 | 必填 | 统一映射 | 说明 |\n| --- | --- | --- | --- | --- |\n")
		for _, p := range spec.Parameters {
			reqText := "否"
			if p.Required {
				reqText = "是"
			}
			sb.WriteString(fmt.Sprintf("| `%s` | %s | %s | `%s` | %s |\n", p.Name, p.Type, reqText, p.MappedFrom, p.Description))
		}
	}
	return sb.String()
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func lastDotSegment(path string) string {
	if idx := strings.LastIndexByte(path, '.'); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
