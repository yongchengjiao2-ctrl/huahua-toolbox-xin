package yingce

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// HC-06 · 花花官方算力网关补充：
//   - 视频走 xai-video 协议：POST /v1/videos/generations 异步提交 → GET /v1/videos/{id} 轮询 → 取结果；失败/取消由 TaskManager 退回冻结。
//   - 结果文件经签名地址 GET /v1/media/{file}?exp=&sig= 提供（引擎下载结果时不带登录态）。
//   - 演练网关（local_synth）产出的图片/视频是 SVG 预览，画布引擎只收真实媒体：图片转成 PNG，视频给一段内置 MP4 样片。
//   - 引擎读花花账本：GET /huahua/wallet（余额 + 近期明细 + 小组积分池），POST /huahua/quote（与扣费同源的报价）。

//go:embed rehearsal_assets/rehearsal-video.mp4
var rehearsalVideoMP4 []byte

var (
	gatewayMediaKeyOnce sync.Once
	gatewayMediaKey     []byte
	gatewayMediaNameRe  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	gatewayVideoPathRe  = regexp.MustCompile(`^/(?:v1/)?videos/([A-Za-z0-9_-]{1,64})$`)
	gatewayMediaPathRe  = regexp.MustCompile(`^/(?:v1/)?media/([A-Za-z0-9_.-]{1,128})$`)
)

const gatewayMediaURLTTL = 24 * time.Hour

func gatewayMediaSecret() []byte {
	gatewayMediaKeyOnce.Do(func() {
		gatewayMediaKey = []byte(randHex(32))
	})
	return gatewayMediaKey
}

func gatewayMediaSignature(name string, exp int64) string {
	mac := hmac.New(sha256.New, gatewayMediaSecret())
	_, _ = fmt.Fprintf(mac, "%s|%d", name, exp)
	return hex.EncodeToString(mac.Sum(nil))
}

// requestOrigin 引擎经 127.0.0.1 调用网关，结果地址用同一个来源，保证引擎能取回。
func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	return scheme + "://" + host
}

// signedMediaURL 把 /api/v1/yingce/media/<file> 换成网关签名下载地址（绝对地址）。
func signedMediaURL(r *http.Request, name string) string {
	exp := time.Now().Add(gatewayMediaURLTTL).Unix()
	return fmt.Sprintf("%s/api/v1/yingce/official-gateway/v1/media/%s?exp=%d&sig=%s", requestOrigin(r), name, exp, gatewayMediaSignature(name, exp))
}

// ServeSignedMedia 处理 GET /v1/media/{file}?exp=&sig=；不需要登录，只认签名。返回 false 表示不是这个子路径。
func (g *OfficialGateway) ServeSignedMedia(w http.ResponseWriter, r *http.Request, subpath string) bool {
	cleanPath := "/" + strings.TrimLeft(strings.TrimSpace(subpath), "/")
	m := gatewayMediaPathRe.FindStringSubmatch(cleanPath)
	if m == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	name := m[1]
	exp, _ := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	sig := r.URL.Query().Get("sig")
	if exp < time.Now().Unix() || !hmac.Equal([]byte(sig), []byte(gatewayMediaSignature(name, exp))) || g.tasks == nil {
		writeOpenAIError(w, http.StatusForbidden, "invalid_media_signature", "结果下载地址无效或已过期")
		return true
	}
	path := filepath.Join(g.tasks.MediaDir(), filepath.Base(name))
	f, err := os.Open(path)
	if err != nil {
		writeOpenAIError(w, http.StatusNotFound, "media_not_found", "结果文件不存在")
		return true
	}
	defer f.Close()
	info, _ := f.Stat()
	if ct := mimeByExt(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
	return true
}

func mimeByExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".mp4":
		return "video/mp4"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	}
	return ""
}

func mediaFileName(mediaURL string) (string, bool) {
	if !strings.HasPrefix(mediaURL, "/api/v1/yingce/media/") {
		return "", false
	}
	name := filepath.Base(strings.SplitN(mediaURL, "?", 2)[0])
	return name, gatewayMediaNameRe.MatchString(name)
}

// gatewayDeliverable 返回引擎能直接使用的结果文件名：演练网关的 SVG 预览按能力换成 PNG / MP4。
func (g *OfficialGateway) gatewayDeliverable(task *GenerationTask, width, height int) (string, error) {
	name, ok := mediaFileName(task.MediaURL)
	if !ok || g.tasks == nil {
		return "", fmt.Errorf("生成结果不是网关本地文件")
	}
	if !strings.EqualFold(filepath.Ext(name), ".svg") {
		return name, nil
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	switch task.Capability {
	case CapabilityVideo:
		out := base + ".mp4"
		path := filepath.Join(g.tasks.MediaDir(), out)
		if _, err := os.Stat(path); err != nil {
			if err := os.WriteFile(path, rehearsalVideoMP4, 0o644); err != nil {
				return "", err
			}
		}
		return out, nil
	default:
		out := base + ".png"
		path := filepath.Join(g.tasks.MediaDir(), out)
		if _, err := os.Stat(path); err != nil {
			raw, err := rehearsalPNG(width, height, task.Prompt+"|"+task.SelectedModel)
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				return "", err
			}
		}
		return out, nil
	}
}

// rehearsalPNG 生成演练用的确定性 PNG（同一提示词得到同一张图）。
func rehearsalPNG(width, height int, seed string) ([]byte, error) {
	if width <= 0 || height <= 0 {
		width, height = 1024, 1024
	}
	for width > 1024 || height > 1024 {
		width, height = width/2, height/2
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	s := h.Sum32()
	c1 := color.RGBA{uint8(s), uint8(s >> 8), uint8(s >> 16), 255}
	c2 := color.RGBA{255 - c1.R/2, 200 - c1.G/3, 120 + c1.B/3, 255}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	cx, cy, rad := width/2, height/2, min(width, height)/4
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			t := float64(x+y) / float64(width+height)
			px := color.RGBA{
				uint8(float64(c1.R)*(1-t) + float64(c2.R)*t),
				uint8(float64(c1.G)*(1-t) + float64(c2.G)*t),
				uint8(float64(c1.B)*(1-t) + float64(c2.B)*t), 255,
			}
			if dx, dy := x-cx, y-cy; dx*dx+dy*dy < rad*rad {
				px = color.RGBA{255, 250, 240, 255}
			}
			img.Set(x, y, px)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parsePixelSize(size string) (int, int) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(size)), "x")
	if len(parts) != 2 {
		return 0, 0
	}
	w, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
	return w, h
}

// handleVideoGenerations：异步提交，立即返回任务号（xai-video 协议的 request_id / id）。
func (g *OfficialGateway) handleVideoGenerations(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_body", "读取请求体失败")
		return
	}
	var req SubmitTaskInput
	if err := json.Unmarshal(raw, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "视频生成请求参数无效")
		return
	}
	var loose map[string]any
	_ = json.Unmarshal(raw, &loose)
	if req.AspectRatio == "" {
		req.AspectRatio = firstNonEmptyStr(loose, "aspect_ratio", "ratio")
	}
	if img, ok := loose["image"].(map[string]any); ok {
		if u := firstNonEmptyStr(img, "url"); u != "" {
			req.Images = append(req.Images, makeMediaInputFromStr(u, "first_frame", 0))
		}
	} else if u, ok := loose["image"].(string); ok && strings.TrimSpace(u) != "" {
		req.Images = append(req.Images, makeMediaInputFromStr(u, "first_frame", 0))
	}
	if v, ok := loose["generate_audio"].(bool); ok && !req.GenerateAudio {
		req.GenerateAudio = v
	}
	inlineLoopbackMedia(r.Context(), req.Images)
	inlineLoopbackMedia(r.Context(), req.Videos)
	inlineLoopbackMedia(r.Context(), req.Audios)
	req.UserID = userID
	req.TeamID = teamID
	req.ActorName = actorName
	req.NodeKind = "video"
	req.Async = true
	if idx := strings.LastIndex(req.SelectedModel, "::"); idx >= 0 {
		req.SelectedModel = req.SelectedModel[idx+2:]
	}
	task, err := g.tasks.Submit(context.Background(), req)
	if err != nil {
		writeOpenAIError(w, gatewayErrorStatus(err), "video_generation_failed", err.Error())
		return
	}
	g.writeVideoTask(w, r, task)
}

// handleVideoQuery：GET /v1/videos/{id}。
func (g *OfficialGateway) handleVideoQuery(w http.ResponseWriter, r *http.Request, taskID, userID string) {
	task, ok := g.tasks.GetTask(taskID)
	if !ok || task.Capability != CapabilityVideo || (task.UserID != userID && userID != "") {
		writeOpenAIError(w, http.StatusNotFound, "video_not_found", "视频任务不存在")
		return
	}
	g.writeVideoTask(w, r, task)
}

func (g *OfficialGateway) writeVideoTask(w http.ResponseWriter, r *http.Request, task *GenerationTask) {
	out := map[string]any{
		"id":         task.ID,
		"request_id": task.ID,
		"model":      task.SelectedModel,
		"progress":   task.Progress,
	}
	switch task.Status {
	case "succeeded":
		name, err := g.gatewayDeliverable(task, 0, 0)
		if err != nil {
			out["status"] = "failed"
			out["error"] = map[string]any{"code": "result_unavailable", "message": "视频已生成，但结果文件不可用"}
			break
		}
		url := signedMediaURL(r, name)
		out["status"] = "succeeded"
		out["video_url"] = url
		out["video"] = map[string]any{"url": url, "duration": task.DurationSec}
		out["usage"] = map[string]any{"settled_microcredits": task.SettledMicros}
	case "failed", "cancelled":
		out["status"] = task.Status
		msg := defaultStr(task.ErrorMessage, "视频生成失败")
		if task.RefundedMicros > 0 {
			msg += "（预冻结的花花积分已退回）"
		}
		out["error"] = map[string]any{"code": "generation_" + task.Status, "message": msg}
	default:
		if task.Progress > 15 {
			out["status"] = "processing"
		} else {
			out["status"] = "pending"
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(out)
}

func gatewayErrorStatus(err error) int {
	msg := err.Error()
	if strings.Contains(msg, "积分") || strings.Contains(msg, "配额") || strings.Contains(msg, "余额") || strings.Contains(msg, "停用") {
		return http.StatusPaymentRequired
	}
	return http.StatusBadRequest
}

// insufficientCreditsMessage 把 membership 的余额不足提示换成画布里的中文引导。
func insufficientCreditsMessage(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "余额不足") {
		return strings.Replace(msg, "请前往充值中心充值", "请到花花工具箱「充值中心」充值", 1)
	}
	return msg
}

// ---------------- 花花账本：余额与报价（供画布引擎读取） ----------------

// HuahuaWalletEntry 是近期积分明细的一行（membership 账本原样投影）。
type HuahuaWalletEntry struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	DeltaMicros int64     `json:"deltaMicros"`
	AfterMicros int64     `json:"availableAfterMicros"`
	Reserved    int64     `json:"reservedAfterMicros"`
	Scene       string    `json:"scene,omitempty"`
	ReferenceID string    `json:"referenceId,omitempty"`
	TeamID      string    `json:"teamId,omitempty"`
	TeamName    string    `json:"teamName,omitempty"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"createdAt"`
}

// HuahuaWalletTeam 是用户所在小组的积分池（HC-09 团队钱包复用）。
type HuahuaWalletTeam struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	MyRole              string `json:"myRole,omitempty"`
	Active              bool   `json:"active"`
	PoolAvailableMicros int64  `json:"poolAvailableMicros"`
	PoolReservedMicros  int64  `json:"poolReservedMicros"`
}

// HuahuaWallet 是 GET /huahua/wallet 的返回体。
type HuahuaWallet struct {
	OK               bool                `json:"ok"`
	UserID           string              `json:"userId"`
	AvailableMicros  int64               `json:"availableMicros"`
	ReservedMicros   int64               `json:"reservedMicros"`
	SubMicros        int64               `json:"subscriptionMicros"`
	TopupMicros      int64               `json:"topupMicros"`
	PlanName         string              `json:"planName"`
	DiscountBps      int64               `json:"discountBps"`
	BillingEnabled   bool                `json:"billingEnabled"`
	CurrencyUnitName string              `json:"currencyUnitName"`
	Entries          []HuahuaWalletEntry `json:"entries"`
	Teams            []HuahuaWalletTeam  `json:"teams"`
	RechargeURL      string              `json:"rechargeUrl"`
	CheckedAt        time.Time           `json:"checkedAt"`
}

// HuahuaWalletFor 读花花账本（只读；membership 核心逻辑不改）。
func HuahuaWalletFor(mem *membership.Engine, userID string, limit int, unitName string) HuahuaWallet {
	out := HuahuaWallet{OK: true, UserID: userID, CurrencyUnitName: defaultStr(unitName, "积分"), RechargeURL: "/?tool=recharge-center", CheckedAt: time.Now(), Entries: []HuahuaWalletEntry{}, Teams: []HuahuaWalletTeam{}, DiscountBps: 10000, BillingEnabled: true}
	if mem == nil || userID == "" {
		return out
	}
	if limit <= 0 || limit > 30 {
		limit = 30
	}
	st, plan, ledgers, _ := mem.GetState(userID)
	if st != nil {
		out.AvailableMicros = st.TotalAvailableMicros()
		out.ReservedMicros = st.ReservedMicros
		out.SubMicros = st.SubAvailableMicros
		out.TopupMicros = st.TopupAvailableMicros
	}
	out.PlanName = plan.Name
	if plan.DiscountBps > 0 {
		out.DiscountBps = plan.DiscountBps
	}
	out.BillingEnabled = !mem.PricingAccount(userID, time.Now()).NoPoints
	for _, l := range ledgers {
		if len(out.Entries) >= limit {
			break
		}
		out.Entries = append(out.Entries, HuahuaWalletEntry{
			ID: l.ID, Type: l.Type, DeltaMicros: l.DeltaMicros, AfterMicros: l.SubAfterMicros + l.TopupAfterMicro,
			Reserved: l.ReservedAfter, Scene: l.Scene, ReferenceID: l.ReferenceID, TeamID: l.TeamID, TeamName: l.TeamName,
			Note: l.Note, CreatedAt: l.CreatedAt,
		})
	}
	teams, active, _ := mem.ListUserTeams(userID)
	for _, t := range teams {
		if t == nil {
			continue
		}
		out.Teams = append(out.Teams, HuahuaWalletTeam{ID: t.ID, Name: t.Name, MyRole: t.MyRole, Active: active != nil && active.ID == t.ID, PoolAvailableMicros: t.PoolAvailableMicros, PoolReservedMicros: t.PoolReservedMicros})
	}
	return out
}

func (g *OfficialGateway) handleHuahuaWallet(w http.ResponseWriter, r *http.Request, userID string) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	unit := "积分"
	if g.tasks != nil && g.tasks.PricingStore() != nil {
		unit = g.tasks.PricingStore().GetConfig().CurrencyUnitName
	}
	wallet := HuahuaWalletFor(g.membership, userID, limit, unit)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(wallet)
}

// handleHuahuaQuote：POST /huahua/quote，请求体与提交生成相同（SubmitTaskInput 的字段与别名），返回与扣费同源的报价。
func (g *OfficialGateway) handleHuahuaQuote(w http.ResponseWriter, r *http.Request, userID, teamID string) {
	var req SubmitTaskInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "报价请求参数无效")
		return
	}
	req.UserID = userID
	if req.TeamID == "" {
		req.TeamID = teamID
	}
	if idx := strings.LastIndex(req.SelectedModel, "::"); idx >= 0 {
		req.SelectedModel = req.SelectedModel[idx+2:]
	}
	plan, err := g.tasks.QuoteForTask(req)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "quote_failed", err.Error())
		return
	}
	wallet := HuahuaWalletFor(g.membership, userID, 1, "")
	var payable int64
	if plan.Quote != nil {
		payable = plan.Quote.PayableMicros
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"quote":           plan.Quote,
		"payableMicros":   payable,
		"availableMicros": wallet.AvailableMicros,
		"sufficient":      wallet.AvailableMicros >= payable,
		"rechargeUrl":     wallet.RechargeURL,
	})
}

// imageItemFor 组装 /v1/images/generations 的一项结果：签名绝对地址 + 按需 b64_json。
func (g *OfficialGateway) imageItemFor(r *http.Request, task *GenerationTask, size string, wantB64 bool) map[string]any {
	w, h := parsePixelSize(size)
	name, err := g.gatewayDeliverable(task, w, h)
	if err != nil {
		return map[string]any{"url": task.MediaURL}
	}
	item := map[string]any{"url": signedMediaURL(r, name)}
	if wantB64 {
		if raw, rErr := os.ReadFile(filepath.Join(g.tasks.MediaDir(), name)); rErr == nil {
			item["b64_json"] = base64.StdEncoding.EncodeToString(raw)
		}
	}
	return item
}

// imageItemsFor 组装 n 张图的结果（HC-11）：真实上游返回多张时逐张给签名地址；
// 演练网关只产出一张 SVG 预览，按 n 生成 n 张不同的 PNG（之前不论 n 是几都只回 1 张，按 n 张报价却只拿到 1 张）。
func (g *OfficialGateway) imageItemsFor(r *http.Request, task *GenerationTask, size string, wantB64 bool, n int) []map[string]any {
	var urls []string
	for _, o := range task.Outputs {
		if (o.Kind == "" || o.Kind == "image") && strings.TrimSpace(o.URL) != "" {
			urls = append(urls, o.URL)
		}
	}
	if len(urls) > 1 {
		items := make([]map[string]any, 0, len(urls))
		for _, u := range urls {
			one := *task
			one.MediaURL = u
			items = append(items, g.imageItemFor(r, &one, size, wantB64))
		}
		return items
	}
	items := []map[string]any{g.imageItemFor(r, task, size, wantB64)}
	name, ok := mediaFileName(task.MediaURL)
	if n <= 1 || !ok || !strings.EqualFold(filepath.Ext(name), ".svg") || g.tasks == nil {
		return items
	}
	if n > 10 {
		n = 10
	}
	w, h := parsePixelSize(size)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	for i := 2; i <= n; i++ {
		out := fmt.Sprintf("%s-%d.png", base, i)
		path := filepath.Join(g.tasks.MediaDir(), out)
		if _, err := os.Stat(path); err != nil {
			raw, err := rehearsalPNG(w, h, fmt.Sprintf("%s|%s|%d", task.Prompt, task.SelectedModel, i))
			if err != nil || os.WriteFile(path, raw, 0o644) != nil {
				break
			}
		}
		item := map[string]any{"url": signedMediaURL(r, out)}
		if wantB64 {
			if raw, err := os.ReadFile(path); err == nil {
				item["b64_json"] = base64.StdEncoding.EncodeToString(raw)
			}
		}
		items = append(items, item)
	}
	return items
}

// reserveTextCredits 文本对话按与 /pricing/estimate 相同的规则冻结（QuoteForTask）；免扣时返回空冻结单（结算/退回对空单号无操作）。
func (g *OfficialGateway) reserveTextCredits(userID, teamID, model, prompt, reqID string) (*membership.BillingReservation, error) {
	base := g.priceForTextModel(model, len([]rune(prompt)))
	if g.tasks != nil {
		plan, err := g.tasks.QuoteForTask(SubmitTaskInput{UserID: userID, TeamID: teamID, NodeKind: "text", SelectedModel: model, Prompt: prompt})
		if err == nil && plan.Quote != nil {
			if plan.Quote.Waived || plan.ChargeMicros <= 0 {
				return &membership.BillingReservation{AccountScope: plan.Quote.AccountScope}, nil
			}
			base = plan.ChargeMicros
		}
	}
	return g.membership.ReserveCreditsWithTeam(userID, teamID, "llm_prompt", reqID, base, false)
}

// HC-11 · POST /v1/images/edits：OpenAI Images 编辑协议（multipart/form-data）。
// 画布引擎在图片任务带参考图时走这里（创作首页「用作参考图」、图片工作台上传商品图、画布图生图）；
// 之前网关只开了 /v1/images/generations，这类任务一律 404「暂未开放该子路径」。
// 字段：model、prompt、n、size、quality、response_format，参考图 image / image[]（可多张），可选 mask。
// 参考图转成 data URL 交给 TaskManager（角色 reference_image），计费、结算、退款与 generations 完全相同。
func (g *OfficialGateway) handleImageEdits(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_form", "图片编辑请求格式无效（需要 multipart/form-data）")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	field := func(key string) string { return strings.TrimSpace(r.FormValue(key)) }
	var images []MediaInput
	readPart := func(key, role string) error {
		for _, fh := range r.MultipartForm.File[key] {
			f, err := fh.Open()
			if err != nil {
				return err
			}
			data, err := io.ReadAll(io.LimitReader(f, 32<<20))
			_ = f.Close()
			if err != nil {
				return err
			}
			mime := strings.TrimSpace(fh.Header.Get("Content-Type"))
			if mime == "" || mime == "application/octet-stream" {
				mime = http.DetectContentType(data)
			}
			images = append(images, MediaInput{
				DataURL:  "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
				Role:     role,
				MIMEType: mime,
				Name:     fh.Filename,
				Order:    len(images),
			})
		}
		return nil
	}
	for _, key := range []string{"image", "image[]"} {
		if err := readPart(key, "reference_image"); err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_image", "参考图读取失败")
			return
		}
	}
	if len(images) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "missing_image", "图片编辑至少需要一张参考图")
		return
	}
	if err := readPart("mask", "mask"); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_image", "蒙版读取失败")
		return
	}
	model := field("model")
	if idx := strings.LastIndex(model, "::"); idx >= 0 {
		model = model[idx+2:]
	}
	n, _ := strconv.Atoi(field("n"))
	size := field("size")
	task, err := g.tasks.Submit(r.Context(), SubmitTaskInput{
		UserID:        userID,
		TeamID:        teamID,
		ActorName:     actorName,
		NodeKind:      "image",
		Prompt:        field("prompt"),
		SelectedModel: model,
		Resolution:    size,
		AspectRatio:   field("aspect_ratio"),
		Quality:       field("quality"),
		ImageCount:    n,
		Images:        images,
	})
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "积分") || strings.Contains(err.Error(), "配额") || strings.Contains(err.Error(), "余额") || strings.Contains(err.Error(), "停用") {
			status = http.StatusPaymentRequired
		}
		writeOpenAIError(w, status, "image_edit_failed", insufficientCreditsMessage(err))
		return
	}
	items := g.imageItemsFor(r, task, size, strings.EqualFold(field("response_format"), "b64_json"), n)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"created": time.Now().Unix(),
		"data":    items,
		"task":    task,
	})
}

// inlineLoopbackMedia（HC-11）：画布引擎签发的参考素材地址是本机地址（HUAHUA_YINGCE_RESOURCE_BASE_URL），
// 云端上游拿不到，这里先取回内容内联成 data URL；取不到就保持原样（演练网关不读参考素材）。
func inlineLoopbackMedia(ctx context.Context, items []MediaInput) {
	for i := range items {
		raw := strings.TrimSpace(items[i].URL)
		if raw == "" || items[i].DataURL != "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(data) == 0 {
			continue
		}
		mime := strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0])
		if mime == "" || mime == "application/octet-stream" {
			mime = http.DetectContentType(data)
		}
		items[i].DataURL = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		items[i].MIMEType = mime
		items[i].URL = ""
	}
}
