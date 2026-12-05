package assistant831

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ErrorCodeSessionExpired      = "SESSION_EXPIRED"
	ErrorCodeDNSFailed           = "DNS_FAILED"
	ErrorCodeTLSHandshakeFailed  = "TLS_HANDSHAKE_FAILED"
	ErrorCodeNetworkUnreachable  = "NETWORK_UNREACHABLE"
	ErrorCodeUpstreamError       = "UPSTREAM_ERROR"
	SessionExpiredChineseMessage = "831 登录态已失效，请在内置浏览器重新登录 w2.831xz.com 后重试"
)

var (
	ErrSessionExpired = errors.New(SessionExpiredChineseMessage)
	ErrUpstreamError  = errors.New("831 上游服务响应异常")
	ErrTransientRetry = errors.New("831 网络抖动或上游限流，可自动退避重试")
)

// EndpointProbeResult records the real HTTP probe outcome for a single 831 feature endpoint.
type EndpointProbeResult struct {
	FeatureKey       string `json:"featureKey"`
	FeatureLabel     string `json:"featureLabel"`
	Method           string `json:"method"`
	Path             string `json:"path"`
	URL              string `json:"url"`
	Reachable        bool   `json:"reachable"`
	HTTPStatus       int    `json:"httpStatus,omitempty"`
	RedirectLocation string `json:"redirectLocation,omitempty"`
	APICode          string `json:"apiCode,omitempty"`
	SessionStatus    string `json:"sessionStatus"` // valid | expired | public_ok | upstream_error | network_error
	LatencyMs        int64  `json:"latencyMs"`
	Error            string `json:"error,omitempty"`
	Detail           string `json:"detail,omitempty"`
}

// ConnectivityReport summarizes real DNS/TLS/HTTP reachability and session validity for w2.831xz.com.
type ConnectivityReport struct {
	OriginalURL      string                `json:"originalUrl"`
	NormalizedOrigin string                `json:"normalizedOrigin"`
	DomainRewritten  bool                  `json:"domainRewritten"`
	ResolvedIPs      []string              `json:"resolvedIps,omitempty"`
	DNSLatencyMs     int64                 `json:"dnsLatencyMs"`
	NetworkReachable bool                  `json:"networkReachable"`
	LatencyMs        int64                 `json:"latencyMs"`
	TLSVersion       string                `json:"tlsVersion,omitempty"`
	TLSServerName    string                `json:"tlsServerName,omitempty"`
	SessionProvided  bool                  `json:"sessionProvided"`
	SessionValid     bool                  `json:"sessionValid"`
	ErrorCode        string                `json:"errorCode,omitempty"`
	Message          string                `json:"message"`
	CheckedAt        time.Time             `json:"checkedAt"`
	EndpointsChecked []EndpointProbeResult `json:"endpointsChecked"`
}

// RemoteWork represents an 831 creation/work item returned by /api/creation/queryByPage.
type RemoteWork struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	WordCount    int    `json:"wordCount,omitempty"`
	ChapterCount int    `json:"chapterCount,omitempty"`
}

// RemoteChapter represents a chapter row returned by /api/chapter/getAll.
type RemoteChapter struct {
	ID             string `json:"id"`
	CreationID     string `json:"creationId,omitempty"`
	Name           string `json:"name"`
	Content        string `json:"content,omitempty"`
	WordCount      int    `json:"wordCount,omitempty"`
	AnalysisStatus int    `json:"analysisStatus,omitempty"`
}

// RemoteShot represents a shot item returned by /api/chapterSence/queryByChapterId.
type RemoteShot struct {
	ID          string `json:"id"`
	ChapterID   string `json:"chapterId,omitempty"`
	Title       string `json:"title,omitempty"`
	VideoPrompt string `json:"videoPrompt,omitempty"`
	VideoURL    string `json:"videoUrl,omitempty"`
	Status      string `json:"status,omitempty"`
}

// ScriptUploadRemoteResult is returned by UploadScriptChapter after read-back verification.
type ScriptUploadRemoteResult struct {
	ChapterID string `json:"chapterId"`
	Name      string `json:"name"`
	WordCount int    `json:"wordCount"`
	Skipped   bool   `json:"skipped"`
	Verified  bool   `json:"verified"`
	Message   string `json:"message"`
}

// EpisodeDownloadResult reports bytes, hash, and destination path for DownloadEpisodeMedia.
type EpisodeDownloadResult struct {
	OriginalURL   string `json:"originalUrl"`
	NormalizedURL string `json:"normalizedUrl"`
	DestPath      string `json:"destPath"`
	BytesWritten  int64  `json:"bytesWritten"`
	ContentType   string `json:"contentType"`
	SHA256        string `json:"sha256"`
	Attempts      int    `json:"attempts"`
}

// LiveClient executes real HTTPS/HTTP calls against https://w2.831xz.com (or test servers)
// with automatic legacy domain rewriting, login-expiry detection, and jitter backoff retries.
type LiveClient struct {
	BaseOrigin  string
	HTTPClient  *http.Client
	UserAgent   string
	MaxRetries  int
	BaseBackoff time.Duration
}

// NewLiveClient builds a production 831 HTTP client that never blindly follows redirects to /login.
func NewLiveClient(baseURL string, customClient *http.Client) *LiveClient {
	origin := NormalizeGatewayOrigin(baseURL)
	client := cloneNoRedirectHTTPClient(customClient)
	return &LiveClient{
		BaseOrigin:  origin,
		HTTPClient:  client,
		UserAgent:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HuahuaToolbox/6.0 Chrome/126.0.0.0 Safari/537.36",
		MaxRetries:  3,
		BaseBackoff: 300 * time.Millisecond,
	}
}

func cloneNoRedirectHTTPClient(src *http.Client) *http.Client {
	if src == nil {
		return &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 15 * time.Second,
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	cp := *src
	if cp.Timeout <= 0 {
		cp.Timeout = 20 * time.Second
	}
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &cp
}

// Probe831Connectivity is the package-level entrypoint for real DNS/TLS/HTTP and session probing against w2.831xz.com.
func Probe831Connectivity(ctx context.Context, baseURL, sessionCookie string) *ConnectivityReport {
	return NewLiveClient(baseURL, nil).ProbeConnectivity(ctx, baseURL, sessionCookie)
}

// ProbeConnectivity probes site home, auth user info, works/episodes, script upload, batch analysis, and asset upload endpoints.
func (c *LiveClient) ProbeConnectivity(ctx context.Context, baseURL, sessionCookie string) *ConnectivityReport {
	if ctx == nil {
		ctx = context.Background()
	}
	rawInput := strings.TrimSpace(baseURL)
	if rawInput == "" {
		rawInput = c.BaseOrigin
	}
	normOrigin := NormalizeGatewayOrigin(rawInput)
	rewritten := isLegacy831DomainRewritten(rawInput, normOrigin)

	report := &ConnectivityReport{
		OriginalURL:      rawInput,
		NormalizedOrigin: normOrigin,
		DomainRewritten:  rewritten,
		SessionProvided:  strings.TrimSpace(sessionCookie) != "",
		CheckedAt:        time.Now(),
		EndpointsChecked: make([]EndpointProbeResult, 0, 7),
	}

	u, err := url.Parse(normOrigin)
	if err != nil || u.Hostname() == "" {
		report.ErrorCode = ErrorCodeNetworkUnreachable
		report.Message = fmt.Sprintf("831 站点地址无效：%q", rawInput)
		return report
	}

	// 1. Real DNS resolution probe
	dnsStart := time.Now()
	dnsCtx, dnsCancel := context.WithTimeout(ctx, 5*time.Second)
	ips, dnsErr := net.DefaultResolver.LookupIPAddr(dnsCtx, u.Hostname())
	dnsCancel()
	report.DNSLatencyMs = time.Since(dnsStart).Milliseconds()
	if dnsErr != nil {
		report.ErrorCode = ErrorCodeDNSFailed
		report.Message = fmt.Sprintf("DNS 解析 %s 失败：%v", u.Hostname(), dnsErr)
		return report
	}
	for _, ip := range ips {
		report.ResolvedIPs = append(report.ResolvedIPs, ip.IP.String())
	}

	type probeSpec struct {
		key         string
		label       string
		path        string
		isAPI       bool
		authCheck   bool
		expectLogin bool
	}
	specs := []probeSpec{
		{key: "site_home", label: "站点主页连通性", path: "/", isAPI: false},
		{key: "auth_user", label: "登录态与账号核验", path: "/api/getLoginUserInfo", isAPI: true, authCheck: true},
		{key: "works_episodes", label: "作品与剧集列表/下载入口", path: "/api/creation/queryByPage?pageNum=1&pageSize=5", isAPI: true, authCheck: true},
		{key: "script_section", label: "剧本上传章节页入口", path: "/section?id=1539", isAPI: false},
		{key: "script_chapters", label: "剧本章节列表接口", path: "/api/chapter/getAll?creationId=1539&sortType=asc", isAPI: true, authCheck: true},
		{key: "batch_analysis", label: "批量分析提示词接口", path: "/api/modelDetail/getAll?type=4", isAPI: true, authCheck: true},
		{key: "asset_upload", label: "资产图管理与上传接口", path: "/api/chapterMaterial/queryByType?creationId=1539&type=character&pageNum=1&pageSize=5", isAPI: true, authCheck: true},
	}

	overallStart := time.Now()
	anyReachable := false
	anySessionValid := false
	anySessionExpired := false
	anyUpstream5xx := false
	anyTLSError := false
	firstNetErr := ""
	firstUpstreamStatus := 0

	for _, sp := range specs {
		epURL := normOrigin + sp.path
		epRes, tlsState, netErr := c.probeSingleEndpoint(ctx, sp.key, sp.label, epURL, sessionCookie, sp.isAPI)
		report.EndpointsChecked = append(report.EndpointsChecked, epRes)

		if tlsState != nil && report.TLSVersion == "" {
			report.TLSVersion = tlsVersionName(tlsState.Version)
			report.TLSServerName = tlsState.ServerName
		}

		if epRes.Reachable {
			anyReachable = true
		}
		switch epRes.SessionStatus {
		case "valid":
			if sp.authCheck {
				anySessionValid = true
			}
		case "expired":
			anySessionExpired = true
		case "upstream_error":
			anyUpstream5xx = true
			if firstUpstreamStatus == 0 {
				firstUpstreamStatus = epRes.HTTPStatus
			}
		case "network_error":
			if firstNetErr == "" && netErr != nil {
				firstNetErr = netErr.Error()
			}
			if netErr != nil && isTLSError(netErr) {
				anyTLSError = true
			}
		}

		// Short-circuit remaining endpoints if site_home itself cannot even establish TCP/TLS.
		if sp.key == "site_home" && epRes.SessionStatus == "network_error" && netErr != nil {
			break
		}
	}

	report.LatencyMs = time.Since(overallStart).Milliseconds()
	report.NetworkReachable = anyReachable

	switch {
	case !anyReachable && anyUpstream5xx:
		report.SessionValid = false
		report.ErrorCode = ErrorCodeUpstreamError
		report.Message = fmt.Sprintf("831 站点上游网关异常（HTTP %d），当前服务暂不可用，请稍后重试", firstUpstreamStatus)

	case !anyReachable && anyTLSError:
		report.SessionValid = false
		report.ErrorCode = ErrorCodeTLSHandshakeFailed
		if containsFakeIP(report.ResolvedIPs) {
			report.Message = fmt.Sprintf("连接 %s 时 TLS 安全握手失败（%s）；检测到解析 IP %v 属于本机 TUN/代理 Fake-IP 段（198.18.0.0/15），请将 *.831xz.com 加入直连规则或检查站点维护状态后重试", normOrigin, firstNetErr, report.ResolvedIPs)
		} else {
			report.Message = fmt.Sprintf("连接 %s 时 TLS 安全握手失败（%s），请检查本机网络/代理规则或站点证书状态", normOrigin, firstNetErr)
		}

	case !anyReachable:
		report.SessionValid = false
		report.ErrorCode = ErrorCodeNetworkUnreachable
		if containsFakeIP(report.ResolvedIPs) {
			report.Message = fmt.Sprintf("无法连接到 %s（%s）；检测到解析 IP %v 为代理 Fake-IP，建议将 *.831xz.com 设为直连后重试", normOrigin, defaultNonEmpty(firstNetErr, "连接超时"), report.ResolvedIPs)
		} else {
			report.Message = fmt.Sprintf("无法连接到 %s（%s），请检查网络连接或防火墙代理", normOrigin, defaultNonEmpty(firstNetErr, "连接超时"))
		}

	case anySessionExpired:
		report.SessionValid = false
		report.ErrorCode = ErrorCodeSessionExpired
		report.Message = SessionExpiredChineseMessage

	case anySessionValid:
		report.SessionValid = true
		report.ErrorCode = ""
		if rewritten {
			report.Message = fmt.Sprintf("已自动从旧域名切换至 %s，网络畅通且登录态有效，831 全系接口均已连通！", normOrigin)
		} else {
			report.Message = fmt.Sprintf("831 站点（%s）网络畅通且登录态有效，剧集/剧本/分析/资产接口均已连通！", normOrigin)
		}

	default:
		// Site is reachable over HTTP/TLS, but no authenticated API confirmed valid session.
		report.SessionValid = false
		report.ErrorCode = ErrorCodeSessionExpired
		report.Message = SessionExpiredChineseMessage
	}

	return report
}

func (c *LiveClient) probeSingleEndpoint(ctx context.Context, featureKey, featureLabel, fullURL, sessionCookie string, isAPI bool) (EndpointProbeResult, *tls.ConnectionState, error) {
	res := EndpointProbeResult{
		FeatureKey:   featureKey,
		FeatureLabel: featureLabel,
		Method:       http.MethodGet,
		URL:          fullURL,
	}
	if parsed, err := url.Parse(fullURL); err == nil {
		res.Path = parsed.RequestURI()
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fullURL, nil)
	if err != nil {
		res.SessionStatus = "network_error"
		res.Error = err.Error()
		return res, nil, err
	}
	c.applyHeaders(req, sessionCookie, isAPI)

	start := time.Now()
	resp, err := c.HTTPClient.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Reachable = false
		res.SessionStatus = "network_error"
		res.Error = err.Error()
		return res, nil, err
	}
	defer resp.Body.Close()

	res.HTTPStatus = resp.StatusCode
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	res.RedirectLocation = loc

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	bodyStr := string(bodyBytes)

	// 1. Upstream 5xx failure (e.g. 502 Bad Gateway / 503 / 504)
	if resp.StatusCode >= 500 {
		res.Reachable = false
		res.SessionStatus = "upstream_error"
		res.Error = fmt.Sprintf("上游返回 HTTP %d", resp.StatusCode)
		return res, resp.TLS, nil
	}

	// Any non-5xx HTTP status proves DNS + TLS + HTTP server reachability.
	res.Reachable = true

	// 2. Explicit 401 / 403 unauthorized
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		res.SessionStatus = "expired"
		res.Detail = fmt.Sprintf("HTTP %d：需要有效 831 登录态", resp.StatusCode)
		return res, resp.TLS, nil
	}

	// 3. Redirect detection (301/302/303/307/308)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if isLoginRedirectLocation(loc) {
			res.SessionStatus = "expired"
			res.Detail = "重定向至登录页：" + loc
			return res, resp.TLS, nil
		}
		res.SessionStatus = "public_ok"
		res.Detail = "HTTP 重定向至：" + loc
		return res, resp.TLS, nil
	}

	// 4. API JSON envelope inspection (code == 0 / 200 / 30007 / 30013)
	if isAPI {
		env, isJSON := parse831APIEnvelope(bodyBytes)
		if isJSON {
			res.APICode = env.CodeStr
			if env.IsSessionExpired() {
				res.SessionStatus = "expired"
				res.Detail = defaultNonEmpty(env.Message, "接口返回登录态失效错误码 "+env.CodeStr)
				return res, resp.TLS, nil
			}
			if env.IsSuccess() {
				res.SessionStatus = "valid"
				res.Detail = "API 鉴权通过并成功返回数据"
				return res, resp.TLS, nil
			}
			res.SessionStatus = "upstream_error"
			res.Error = defaultNonEmpty(env.Message, "API 返回异常码 "+env.CodeStr)
			return res, resp.TLS, nil
		}
		if looksLikeLoginHTML(bodyStr) {
			res.SessionStatus = "expired"
			res.Detail = "接口返回登录 HTML 页面"
			return res, resp.TLS, nil
		}
		if resp.StatusCode == http.StatusOK {
			res.SessionStatus = "public_ok"
			res.Detail = "HTTP 200（非标准 JSON 响应）"
			return res, resp.TLS, nil
		}
	}

	// 5. HTML page check (/, /section)
	if looksLikeLoginHTML(bodyStr) {
		res.SessionStatus = "expired"
		res.Detail = "页面要求登录"
		return res, resp.TLS, nil
	}
	res.SessionStatus = "public_ok"
	res.Detail = fmt.Sprintf("HTTP %d 页面可达", resp.StatusCode)
	return res, resp.TLS, nil
}

// FetchWorks queries the real 831 works list via /api/creation/queryByPage with fallback to /api/creation/getAll.
func (c *LiveClient) FetchWorks(ctx context.Context, sessionCookie string) ([]RemoteWork, error) {
	paths := []string{
		"/api/creation/queryByPage?pageNum=1&pageSize=100",
		"/api/creation/getAll",
	}
	var lastErr error
	for _, p := range paths {
		data, err := c.doAPIGET(ctx, p, sessionCookie)
		if err != nil {
			if errors.Is(err, ErrSessionExpired) {
				return nil, err
			}
			lastErr = err
			continue
		}
		works := extractWorksFromData(data)
		return works, nil
	}
	return nil, lastErr
}

// FetchChapters queries all chapters of a work via /api/chapter/getAll?creationId=<id>&sortType=asc.
func (c *LiveClient) FetchChapters(ctx context.Context, creationID, sessionCookie string) ([]RemoteChapter, error) {
	cid := strings.TrimSpace(creationID)
	if cid == "" {
		return nil, fmt.Errorf("%w: creationId 不能为空", ErrInvalidInput)
	}
	path := fmt.Sprintf("/api/chapter/getAll?creationId=%s&sortType=asc", url.QueryEscape(cid))
	data, err := c.doAPIGET(ctx, path, sessionCookie)
	if err != nil {
		return nil, err
	}
	return extractChaptersFromData(data), nil
}

// FetchChapterShots queries shots for a chapter via /api/chapterSence/queryByChapterId.
func (c *LiveClient) FetchChapterShots(ctx context.Context, chapterID, sessionCookie string) ([]RemoteShot, error) {
	chid := strings.TrimSpace(chapterID)
	if chid == "" {
		return nil, fmt.Errorf("%w: chapterId 不能为空", ErrInvalidInput)
	}
	path := fmt.Sprintf("/api/chapterSence/queryByChapterId?chapterId=%s", url.QueryEscape(chid))
	data, err := c.doAPIGET(ctx, path, sessionCookie)
	if err != nil {
		return nil, err
	}
	return extractShotsFromData(data), nil
}

// UploadScriptChapter implements the exact 831 script-upload.js contract:
// 1. Validate non-empty title/content and block default "第N章" names;
// 2. Check existing chapters to skip identical content or reject conflict;
// 3. POST /api/chapter/add;
// 4. Read back via /api/chapter/getDetail to verify saved title and content!
func (c *LiveClient) UploadScriptChapter(ctx context.Context, creationID, name, content, sessionCookie string) (*ScriptUploadRemoteResult, error) {
	cid := strings.TrimSpace(creationID)
	cleanName := strings.TrimSpace(sanitizeManuscriptText(name))
	cleanContent := sanitizeManuscriptText(content)
	wc := count831Words(cleanContent)

	if cid == "" {
		return nil, fmt.Errorf("%w: 作品 creationId 不能为空", ErrInvalidInput)
	}
	if cleanName == "" || reDefaultNumericChapterName.MatchString(cleanName) {
		return nil, fmt.Errorf("%w: 已阻止空标题或默认章节名 %q 上传", ErrInvalidInput, cleanName)
	}
	if cleanContent == "" || wc <= 0 {
		return nil, fmt.Errorf("%w: 已阻止 0 字空章节 %q 上传", ErrInvalidInput, cleanName)
	}

	// Step 1: Check existing chapters on 831
	existing, err := c.FetchChapters(ctx, cid, sessionCookie)
	if err != nil {
		return nil, err
	}
	for _, ch := range existing {
		if strings.TrimSpace(ch.Name) == cleanName {
			detail, dErr := c.fetchChapterDetail(ctx, ch.ID, sessionCookie)
			if dErr == nil && sanitizeManuscriptText(detail.Content) == cleanContent {
				return &ScriptUploadRemoteResult{
					ChapterID: ch.ID,
					Name:      cleanName,
					WordCount: wc,
					Skipped:   true,
					Verified:  true,
					Message:   "网页已存在同名且正文一致的章节，已自动跳过不重复新建",
				}, nil
			}
			return nil, fmt.Errorf("%w: 章节【%s】已存在但正文与本次剧本不一致，已停止以防重复创建", ErrInvalidInput, cleanName)
		}
	}

	// Step 2: POST /api/chapter/add
	addedData, err := c.doAPIPOSTJSON(ctx, "/api/chapter/add", map[string]any{
		"creationId": cid,
		"name":       cleanName,
		"content":    cleanContent,
	}, sessionCookie)
	if err != nil {
		return nil, err
	}
	createdID := extractIDString(addedData)

	// Fallback locate by list if /chapter/add didn't return an explicit id
	if createdID == "" {
		after, aErr := c.FetchChapters(ctx, cid, sessionCookie)
		if aErr == nil {
			for _, ch := range after {
				if strings.TrimSpace(ch.Name) == cleanName {
					createdID = ch.ID
					break
				}
			}
		}
	}
	if createdID == "" {
		return nil, fmt.Errorf("%w: 章节【%s】已提交但未返回新章节编号，已安全停止", ErrUpstreamError, cleanName)
	}

	// Step 3: Read-back verification via /api/chapter/getDetail
	detail, err := c.fetchChapterDetail(ctx, createdID, sessionCookie)
	if err != nil {
		return nil, fmt.Errorf("章节【%s】回读校验失败: %w", cleanName, err)
	}
	if strings.TrimSpace(detail.Name) != cleanName || sanitizeManuscriptText(detail.Content) != cleanContent {
		return nil, fmt.Errorf("%w: 章节【%s】回读标题或正文与上传内容不一致", ErrUpstreamError, cleanName)
	}

	return &ScriptUploadRemoteResult{
		ChapterID: createdID,
		Name:      cleanName,
		WordCount: wc,
		Skipped:   false,
		Verified:  true,
		Message:   "章节上传并回读核验成功",
	}, nil
}

func (c *LiveClient) fetchChapterDetail(ctx context.Context, chapterID, sessionCookie string) (*RemoteChapter, error) {
	path := fmt.Sprintf("/api/chapter/getDetail?id=%s", url.QueryEscape(strings.TrimSpace(chapterID)))
	data, err := c.doAPIGET(ctx, path, sessionCookie)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return &RemoteChapter{
		ID:        firstNonEmpty(anyToString(obj["id"]), chapterID),
		Name:      anyToString(obj["name"]),
		Content:   anyToString(obj["content"]),
		WordCount: anyToInt(obj["wordCount"]),
	}, nil
}

// DownloadEpisodeMedia downloads an 831 episode video with legacy domain rewriting,
// HTML login-redirect detection, streaming progress callback, atomic file commit, and backoff retry.
func (c *LiveClient) DownloadEpisodeMedia(
	ctx context.Context,
	mediaURL string,
	sessionCookie string,
	destPath string,
	onProgress func(downloaded, total int64),
) (*EpisodeDownloadResult, error) {
	normURL := NormalizeGatewayURL(mediaURL)
	u, err := url.Parse(normURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("%w: 剧集媒体下载地址无效 %q", ErrInvalidInput, mediaURL)
	}
	if strings.TrimSpace(destPath) == "" {
		return nil, fmt.Errorf("%w: 保存目标路径不能为空", ErrInvalidInput)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return nil, fmt.Errorf("创建剧集下载目录失败: %w", err)
	}

	var result *EpisodeDownloadResult
	attempts := 0
	err = RetryWithBackoff(ctx, c.maxRetries(), c.baseBackoff(), func(attempt int) error {
		attempts = attempt
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, normURL, nil)
		if rErr != nil {
			return rErr
		}
		c.applyHeaders(req, sessionCookie, false)

		resp, doErr := c.HTTPClient.Do(req)
		if doErr != nil {
			return fmt.Errorf("%w: %v", ErrTransientRetry, doErr)
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return ErrSessionExpired
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			if isLoginRedirectLocation(loc) {
				return ErrSessionExpired
			}
			return fmt.Errorf("%w: 媒体链接发生意外重定向至 %s", ErrUpstreamError, loc)
		}
		if isRetryableHTTPStatus(resp.StatusCode) {
			return fmt.Errorf("%w: HTTP %d", ErrTransientRetry, resp.StatusCode)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%w: 剧集媒体下载返回 HTTP %d", ErrUpstreamError, resp.StatusCode)
		}

		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/json") {
			snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			if env, ok := parse831APIEnvelope(snippet); ok && env.IsSessionExpired() {
				return ErrSessionExpired
			}
			if looksLikeLoginHTML(string(snippet)) {
				return ErrSessionExpired
			}
			return fmt.Errorf("%w: 预期音视频流，但返回了 %s", ErrUpstreamError, ct)
		}

		tmpPath := destPath + "." + randHex(4) + ".part"
		out, oErr := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if oErr != nil {
			return oErr
		}

		hasher := sha256.New()
		buf := make([]byte, 32*1024)
		var written int64
		total := resp.ContentLength

		for {
			if ctxErr := ctx.Err(); ctxErr != nil {
				_ = out.Close()
				_ = os.Remove(tmpPath)
				return ctxErr
			}
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, wErr := out.Write(buf[:n]); wErr != nil {
					_ = out.Close()
					_ = os.Remove(tmpPath)
					return wErr
				}
				_, _ = hasher.Write(buf[:n])
				written += int64(n)
				if onProgress != nil {
					onProgress(written, total)
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				_ = out.Close()
				_ = os.Remove(tmpPath)
				return fmt.Errorf("%w: 读取媒体流中断 (%v)", ErrTransientRetry, readErr)
			}
		}

		if err := out.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		if written == 0 {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("%w: 下载内容为空（0字节）", ErrUpstreamError)
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			_ = os.Remove(destPath)
			if rErr := os.Rename(tmpPath, destPath); rErr != nil {
				_ = os.Remove(tmpPath)
				return rErr
			}
		}

		result = &EpisodeDownloadResult{
			OriginalURL:   mediaURL,
			NormalizedURL: normURL,
			DestPath:      destPath,
			BytesWritten:  written,
			ContentType:   resp.Header.Get("Content-Type"),
			SHA256:        hex.EncodeToString(hasher.Sum(nil)),
			Attempts:      attempts,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UploadAssetImage uploads a verified image to 831 (/api/support/file/upload) and commits it to
// /api/chapterMaterial/saveOrUpdate with the exact huahua-upload-<sha256> dedup marker.
func (c *LiveClient) UploadAssetImage(ctx context.Context, cardID, fileName string, imgBytes []byte, existingMarker string, sessionCookie string) (imageURL, markerID string, skipped bool, err error) {
	if strings.TrimSpace(cardID) == "" {
		return "", "", false, fmt.Errorf("%w: 资产卡片 ID 不能为空", ErrInvalidInput)
	}
	if len(imgBytes) == 0 || len(imgBytes) > MaxAssetUploadBytes {
		return "", "", false, fmt.Errorf("%w: 图片大小必须在 1B–10MB 之间", ErrInvalidInput)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	if ext == "" {
		var ok bool
		ext, _, ok = sniffAssetImageExt(imgBytes)
		if !ok {
			return "", "", false, fmt.Errorf("%w: 不支持的图片格式", ErrInvalidInput)
		}
		fileName = "asset" + ext
	} else if _, ok := validateAssetImageMagic(ext, imgBytes); !ok {
		return "", "", false, fmt.Errorf("%w: 图片文件头魔数校验未通过", ErrInvalidInput)
	}

	sum := sha256.Sum256(imgBytes)
	marker := "huahua-upload-" + hex.EncodeToString(sum[:])
	if existingMarker != "" && existingMarker == marker {
		return "", marker, true, nil
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filepath.Base(fileName))
	if err != nil {
		return "", "", false, err
	}
	if _, err := part.Write(imgBytes); err != nil {
		return "", "", false, err
	}
	if err := mw.Close(); err != nil {
		return "", "", false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseOrigin+"/api/support/file/upload", &body)
	if err != nil {
		return "", "", false, err
	}
	c.applyHeaders(req, sessionCookie, true)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", "", false, err
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	upData, err := parseAPIResponse(resp, rawResp)
	if err != nil {
		return "", "", false, err
	}
	uploadedURL := ""
	if m, ok := upData.(map[string]any); ok {
		uploadedURL = firstNonEmpty(anyToString(m["fileUrl"]), anyToString(m["url"]))
	}
	if uploadedURL == "" || (!strings.HasPrefix(uploadedURL, "https://") && !strings.HasPrefix(uploadedURL, "http://")) {
		return "", "", false, fmt.Errorf("%w: 831 未返回有效图片地址", ErrUpstreamError)
	}

	entry := map[string]any{
		"id":         marker,
		"url":        uploadedURL,
		"thumbnail":  uploadedURL,
		"status":     2,
		"type":       "image",
		"createTime": time.Now().Format("2006-01-02 15:04:05"),
	}
	imgsJSON, _ := json.Marshal([]any{entry})
	_, err = c.doAPIPOSTJSON(ctx, "/api/chapterMaterial/saveOrUpdate", map[string]any{
		"id":          cardID,
		"imgs":        string(imgsJSON),
		"selectedImg": uploadedURL,
	}, sessionCookie)
	if err != nil {
		return "", "", false, err
	}
	return uploadedURL, marker, false, nil
}

// TriggerBatchAnalysis posts up to 5 chapter IDs to /api/ai/chapter/batchExtractMaterial (matching analysis-core.js).
func (c *LiveClient) TriggerBatchAnalysis(ctx context.Context, chapterIDs []string, promptID, modelID, supplierID, sessionCookie string) error {
	if len(chapterIDs) == 0 || len(chapterIDs) > 5 {
		return fmt.Errorf("%w: 831 每批只能分析 1 至 5 章（当前 %d 章）", ErrInvalidInput, len(chapterIDs))
	}
	if strings.TrimSpace(promptID) == "" || strings.TrimSpace(modelID) == "" || strings.TrimSpace(supplierID) == "" {
		return fmt.Errorf("%w: 请先选择提示词、文本模型和供应商", ErrInvalidInput)
	}
	_, err := c.doAPIPOSTJSON(ctx, "/api/ai/chapter/batchExtractMaterial", map[string]any{
		"chapterIds":    chapterIDs,
		"modelDetailId": promptID,
		"modelId":       modelID,
		"supplierId":    supplierID,
	}, sessionCookie)
	return err
}

// RetryWithBackoff retries fn ONLY when it returns a transient error (ErrTransientRetry),
// applying exponential backoff and honoring ctx cancellation. Never retries ErrSessionExpired.
func RetryWithBackoff(ctx context.Context, maxAttempts int, baseDelay time.Duration, fn func(attempt int) error) error {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if baseDelay <= 0 {
		baseDelay = 200 * time.Millisecond
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := fn(attempt)
		if err == nil {
			return nil
		}
		lastErr = err
		if errors.Is(err, ErrSessionExpired) || !errors.Is(err, ErrTransientRetry) || attempt == maxAttempts {
			return err
		}
		wait := baseDelay << uint(attempt-1)
		if wait > 15*time.Second {
			wait = 15 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func (c *LiveClient) doAPIGET(ctx context.Context, path, sessionCookie string) (any, error) {
	var data any
	err := RetryWithBackoff(ctx, c.maxRetries(), c.baseBackoff(), func(_ int) error {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseOrigin+path, nil)
		if rErr != nil {
			return rErr
		}
		c.applyHeaders(req, sessionCookie, true)
		resp, doErr := c.HTTPClient.Do(req)
		if doErr != nil {
			return fmt.Errorf("%w: %v", ErrTransientRetry, doErr)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if isRetryableHTTPStatus(resp.StatusCode) {
			return fmt.Errorf("%w: HTTP %d", ErrTransientRetry, resp.StatusCode)
		}
		parsed, pErr := parseAPIResponse(resp, raw)
		if pErr != nil {
			return pErr
		}
		data = parsed
		return nil
	})
	return data, err
}

func (c *LiveClient) doAPIPOSTJSON(ctx context.Context, path string, payload any, sessionCookie string) (any, error) {
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseOrigin+path, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req, sessionCookie, true)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return parseAPIResponse(resp, raw)
}

func (c *LiveClient) applyHeaders(req *http.Request, sessionCookie string, isAPI bool) {
	req.Header.Set("User-Agent", c.UserAgent)
	if isAPI {
		req.Header.Set("Accept", "application/json, text/plain, */*")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	}
	req.Header.Set("Cache-Control", "no-store")
	cookieHdr, bearerTok := parseSessionCredential(sessionCookie)
	if cookieHdr != "" {
		req.Header.Set("Cookie", cookieHdr)
	}
	if bearerTok != "" {
		req.Header.Set("Authorization", "Bearer "+bearerTok)
	}
}

func (c *LiveClient) maxRetries() int {
	if c.MaxRetries <= 0 {
		return 3
	}
	return c.MaxRetries
}

func (c *LiveClient) baseBackoff() time.Duration {
	if c.BaseBackoff <= 0 {
		return 250 * time.Millisecond
	}
	return c.BaseBackoff
}

// parseSessionCredential extracts Cookie header and optional Bearer token from user-supplied session string.
func parseSessionCredential(raw string) (cookieHeader, bearerToken string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if strings.HasPrefix(strings.ToLower(s), "bearer ") {
		return "", strings.TrimSpace(s[7:])
	}
	// If it contains '=' assume Cookie string; also extract token=<jwt> if embedded.
	if strings.Contains(s, "=") {
		cookieHeader = s
		for _, part := range strings.Split(s, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 {
				k := strings.ToLower(strings.TrimSpace(kv[0]))
				v := strings.Trim(strings.TrimSpace(kv[1]), `"`)
				if (k == "token" || k == "access_token" || k == "authorization") && v != "" {
					if strings.HasPrefix(strings.ToLower(v), "bearer ") {
						v = strings.TrimSpace(v[7:])
					}
					bearerToken = v
					break
				}
			}
		}
		return cookieHeader, bearerToken
	}
	// Bare JWT / token string
	return "", strings.Trim(s, `"`)
}

type api831Envelope struct {
	HasCode    bool
	CodeStr    string
	HasSuccess bool
	Success    bool
	Message    string
	Data       any
	Raw        any
}

var reSessionExpiredMsg = regexp.MustCompile(`未登录|登录已失效|登录过期|请先登录|token.*(?:无效|过期|失效)|unauthorized`)

func (e api831Envelope) IsSessionExpired() bool {
	if e.CodeStr == "30007" || e.CodeStr == "30013" || e.CodeStr == "401" {
		return true
	}
	return reSessionExpiredMsg.MatchString(strings.ToLower(e.Message))
}

func (e api831Envelope) IsSuccess() bool {
	if e.HasCode {
		return e.CodeStr == "0" || e.CodeStr == "200"
	}
	if e.HasSuccess {
		return e.Success
	}
	return true
}

func parse831APIEnvelope(raw []byte) (api831Envelope, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return api831Envelope{}, false
	}
	var generic any
	if err := json.Unmarshal(trimmed, &generic); err != nil {
		return api831Envelope{}, false
	}
	env := api831Envelope{Raw: generic}
	obj, ok := generic.(map[string]any)
	if !ok {
		env.Data = generic
		return env, true
	}
	if codeVal, exists := obj["code"]; exists && codeVal != nil {
		env.HasCode = true
		env.CodeStr = anyToString(codeVal)
	}
	if succVal, exists := obj["success"]; exists {
		if b, ok := succVal.(bool); ok {
			env.HasSuccess = true
			env.Success = b
		}
	}
	env.Message = firstNonEmpty(anyToString(obj["msg"]), anyToString(obj["message"]))
	if dataVal, exists := obj["data"]; exists {
		env.Data = dataVal
	} else {
		env.Data = obj
	}
	return env, true
}

func parseAPIResponse(resp *http.Response, raw []byte) (any, error) {
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrSessionExpired
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		if isLoginRedirectLocation(loc) {
			return nil, ErrSessionExpired
		}
		return nil, fmt.Errorf("%w: 接口发生重定向 (%s)", ErrUpstreamError, loc)
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrUpstreamError, resp.StatusCode)
	}
	env, ok := parse831APIEnvelope(raw)
	if !ok {
		if looksLikeLoginHTML(string(raw)) {
			return nil, ErrSessionExpired
		}
		return nil, fmt.Errorf("%w: HTTP %d 返回非 JSON 响应", ErrUpstreamError, resp.StatusCode)
	}
	if env.IsSessionExpired() {
		return nil, ErrSessionExpired
	}
	if resp.StatusCode != http.StatusOK || !env.IsSuccess() {
		return nil, fmt.Errorf("%w: %s", ErrUpstreamError, defaultNonEmpty(env.Message, fmt.Sprintf("HTTP %d / code=%s", resp.StatusCode, env.CodeStr)))
	}
	return env.Data, nil
}

func isLoginRedirectLocation(loc string) bool {
	l := strings.ToLower(strings.TrimSpace(loc))
	if l == "" {
		return false
	}
	return strings.Contains(l, "/login") || strings.Contains(l, "/signin") || strings.Contains(l, "/auth") || strings.Contains(l, "passport")
}

func looksLikeLoginHTML(body string) bool {
	lower := strings.ToLower(body)
	if !strings.Contains(lower, "<html") && !strings.Contains(lower, "<!doctype") {
		return false
	}
	return strings.Contains(lower, "登录") && (strings.Contains(lower, "password") || strings.Contains(lower, "手机号") || strings.Contains(lower, "/login"))
}

func isLegacy831DomainRewritten(rawInput, normOrigin string) bool {
	s := strings.TrimSpace(rawInput)
	if s == "" {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	origHost := strings.ToLower(u.Hostname())
	if origHost == "" {
		return false
	}
	if (origHost == "831xz.com" || strings.HasSuffix(origHost, ".831xz.com")) &&
		(origHost != "w2.831xz.com" || !strings.EqualFold(u.Scheme, "https")) {
		return normOrigin == DefaultGatewayOrigin
	}
	return false
}

func isRetryableHTTPStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func isTLSError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "tls:") ||
		strings.Contains(msg, "x509:") ||
		strings.Contains(msg, "handshake") ||
		strings.Contains(msg, "remote error:") ||
		strings.Contains(msg, "eof")
}

// containsFakeIP checks whether any resolved IP falls inside RFC 2544 (198.18.0.0/15),
// commonly used by Clash/Mihomo/TUN transparent proxy fake-ip DNS pools on Windows.
func containsFakeIP(ips []string) bool {
	_, fakeCIDR, err := net.ParseCIDR("198.18.0.0/15")
	if err != nil {
		return false
	}
	for _, s := range ips {
		ip := net.ParseIP(strings.TrimSpace(s))
		if ip != nil && fakeCIDR.Contains(ip) {
			return true
		}
	}
	return false
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return ""
	}
}

func extractListObjects(data any) []map[string]any {
	var rawList []any
	switch v := data.(type) {
	case []any:
		rawList = v
	case map[string]any:
		for _, k := range []string{"list", "records", "rows", "items", "data"} {
			if arr, ok := v[k].([]any); ok {
				rawList = arr
				break
			}
		}
	}
	out := make([]map[string]any, 0, len(rawList))
	for _, it := range rawList {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func extractWorksFromData(data any) []RemoteWork {
	rows := extractListObjects(data)
	out := make([]RemoteWork, 0, len(rows))
	for _, r := range rows {
		id := firstNonEmpty(anyToString(r["id"]), anyToString(r["creationId"]), anyToString(r["projectId"]))
		if id == "" {
			continue
		}
		out = append(out, RemoteWork{
			ID:           id,
			Name:         firstNonEmpty(anyToString(r["creationName"]), anyToString(r["name"]), anyToString(r["title"])),
			WordCount:    anyToInt(r["wordCount"]),
			ChapterCount: anyToInt(r["chapterCount"]),
		})
	}
	return out
}

func extractChaptersFromData(data any) []RemoteChapter {
	rows := extractListObjects(data)
	out := make([]RemoteChapter, 0, len(rows))
	for _, r := range rows {
		id := anyToString(r["id"])
		if id == "" {
			continue
		}
		out = append(out, RemoteChapter{
			ID:             id,
			CreationID:     anyToString(r["creationId"]),
			Name:           anyToString(r["name"]),
			Content:        anyToString(r["content"]),
			WordCount:      anyToInt(r["wordCount"]),
			AnalysisStatus: anyToInt(r["analysisStatus"]),
		})
	}
	return out
}

func extractShotsFromData(data any) []RemoteShot {
	rows := extractListObjects(data)
	out := make([]RemoteShot, 0, len(rows))
	for _, r := range rows {
		id := anyToString(r["id"])
		if id == "" {
			continue
		}
		out = append(out, RemoteShot{
			ID:          id,
			ChapterID:   anyToString(r["chapterId"]),
			Title:       firstNonEmpty(anyToString(r["title"]), anyToString(r["name"])),
			VideoPrompt: firstNonEmpty(anyToString(r["videoPrompt"]), anyToString(r["prompt"])),
			VideoURL:    anyToString(r["videoUrl"]),
			Status:      anyToString(r["status"]),
		})
	}
	return out
}

func extractIDString(data any) string {
	switch v := data.(type) {
	case map[string]any:
		return firstNonEmpty(anyToString(v["id"]), anyToString(v["chapterId"]))
	default:
		return anyToString(v)
	}
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return t.String()
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
}

func anyToInt(v any) int {
	s := anyToString(v)
	n, _ := strconv.Atoi(s)
	return n
}
