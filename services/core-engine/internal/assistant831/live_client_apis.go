package assistant831

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RemoteUserInfo represents /api/getLoginUserInfo.
type RemoteUserInfo struct {
	ID       string `json:"id"`
	Username string `json:"username,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Balance  string `json:"balance,omitempty"`
}

func (c *LiveClient) FetchLoginUserInfo(ctx context.Context, sessionCookie string) (*RemoteUserInfo, error) {
	data, err := c.doAPIGET(ctx, "/api/getLoginUserInfo", sessionCookie)
	if err != nil {
		return nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: /api/getLoginUserInfo 返回结构异常", ErrUpstreamError)
	}
	id := firstNonEmpty(anyToString(m["id"]), anyToString(m["userId"]), anyToString(m["uid"]))
	if id == "" {
		// Some 831 responses wrap user under data.user
		if sub, ok := m["user"].(map[string]any); ok {
			m = sub
			id = firstNonEmpty(anyToString(m["id"]), anyToString(m["userId"]), anyToString(m["uid"]))
		}
	}
	return &RemoteUserInfo{
		ID:       id,
		Username: firstNonEmpty(anyToString(m["username"]), anyToString(m["userName"]), anyToString(m["account"])),
		Nickname: firstNonEmpty(anyToString(m["nickName"]), anyToString(m["nickname"]), anyToString(m["name"])),
		Phone:    firstNonEmpty(anyToString(m["phone"]), anyToString(m["mobile"]), anyToString(m["phonenumber"])),
		Balance:  firstNonEmpty(anyToString(m["balance"]), anyToString(m["amount"]), anyToString(m["money"])),
	}, nil
}

// FetchChapterDetail queries /api/chapter/getDetail?id=<id> with 8s timeout & 3 retries.
func (c *LiveClient) FetchChapterDetail(ctx context.Context, chapterID, sessionCookie string) (*RemoteChapter, error) {
	cid := strings.TrimSpace(chapterID)
	if cid == "" {
		return nil, fmt.Errorf("%w: chapterId 不能为空", ErrInvalidInput)
	}
	var out *RemoteChapter
	err := RetryWithBackoff(ctx, 3, c.baseBackoff(), func(_ int) error {
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ch, err := c.fetchChapterDetail(reqCtx, cid, sessionCookie)
		if err != nil {
			if errors.Is(err, ErrSessionExpired) {
				return err
			}
			return fmt.Errorf("%w: %v", ErrTransientRetry, err)
		}
		out = ch
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AddScriptChapterFast posts /api/chapter/add and returns the created chapter ID (may be empty if server omits it).
func (c *LiveClient) AddScriptChapterFast(ctx context.Context, creationID, name, content, sessionCookie string) (string, error) {
	addedData, err := c.doAPIPOSTJSON(ctx, "/api/chapter/add", map[string]any{
		"creationId": strings.TrimSpace(creationID),
		"name":       strings.TrimSpace(name),
		"content":    strings.TrimSpace(content),
	}, sessionCookie)
	if err != nil {
		return "", err
	}
	return extractIDString(addedData), nil
}

// UpdateScriptChapter posts /api/chapter/update as read-back mismatch fallback.
func (c *LiveClient) UpdateScriptChapter(ctx context.Context, chapterID, creationID, name, content, sessionCookie string) error {
	_, err := c.doAPIPOSTJSON(ctx, "/api/chapter/update", map[string]any{
		"id":         strings.TrimSpace(chapterID),
		"creationId": strings.TrimSpace(creationID),
		"name":       strings.TrimSpace(name),
		"content":    strings.TrimSpace(content),
	}, sessionCookie)
	return err
}

// --- Shots, Videos & ShotRecord History ---

type RemoteShotVideo struct {
	ID         string `json:"id"`
	Status     int    `json:"status"` // 1=running, 2=success, 3=failed
	VideoURL   string `json:"videoUrl,omitempty"`
	FailReason string `json:"failReason,omitempty"`
}

type RemoteShotDetail struct {
	ID            string            `json:"id"`
	ChapterID     string            `json:"chapterId"`
	Title         string            `json:"title,omitempty"`
	Content       string            `json:"content,omitempty"`
	VideoPrompt   string            `json:"videoPrompt,omitempty"`
	SeqID         int               `json:"seqId,omitempty"`
	AnalysisCount int               `json:"analysisCount"`
	RefImageCount int               `json:"refImageCount"`
	RefImageBusy  bool              `json:"refImageBusy"`
	TotalDuration float64           `json:"totalDuration"`
	VideoUrls     []RemoteShotVideo `json:"videoUrls"`
}

type RemoteShotRecord struct {
	ID           string `json:"id"`
	ChapterID    string `json:"chapterId"`
	RequestID    string `json:"requestId,omitempty"`
	AcceptedFlag bool   `json:"acceptedFlag"`
	Content      string `json:"content"`
}

func parseJSONArrayAny(raw any) ([]any, bool) {
	if raw == nil {
		return []any{}, true
	}
	switch v := raw.(type) {
	case []any:
		return v, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return []any{}, true
		}
		var arr []any
		if err := json.Unmarshal([]byte(s), &arr); err != nil {
			return nil, false
		}
		return arr, true
	default:
		return nil, false
	}
}

func parseRemoteShotDetailObject(obj map[string]any) RemoteShotDetail {
	d := RemoteShotDetail{
		ID:        anyToString(obj["id"]),
		ChapterID: anyToString(obj["chapterId"]),
		Title:     firstNonEmpty(anyToString(obj["title"]), anyToString(obj["name"])),
		Content:   anyToString(obj["content"]),
		VideoUrls: []RemoteShotVideo{},
	}

	if aArr, ok := parseJSONArrayAny(obj["analysisJson"]); ok {
		d.AnalysisCount = len(aArr)
		if len(aArr) == 1 {
			if first, ok := aArr[0].(map[string]any); ok {
				if vp := anyToString(first["video_prompt"]); vp != "" {
					d.VideoPrompt = vp
				}
				d.SeqID = anyToInt(first["_seqId"])
				if imgs, ok := parseJSONArrayAny(first["selectedImgs"]); ok {
					d.RefImageCount = len(imgs)
					for _, im := range imgs {
						if imMap, ok := im.(map[string]any); ok {
							if anyToInt(imMap["status"]) == 1 {
								d.RefImageBusy = true
							}
						}
					}
				}
				if resArr, ok := parseJSONArrayAny(first["resource"]); ok {
					for _, r := range resArr {
						if rm, ok := r.(map[string]any); ok {
							if strings.EqualFold(anyToString(rm["type"]), "video") {
								if dur, err := strconv.ParseFloat(anyToString(rm["duration"]), 64); err == nil && dur > 0 {
									d.TotalDuration += dur
								}
							}
						}
					}
				}
			}
		}
	}
	if d.VideoPrompt == "" {
		d.VideoPrompt = firstNonEmpty(d.Content, anyToString(obj["videoPrompt"]), anyToString(obj["prompt"]))
	}
	if d.RefImageCount == 0 {
		if rc := anyToInt(obj["refImageCount"]); rc > 0 {
			d.RefImageCount = rc
		}
	}

	if vArr, ok := parseJSONArrayAny(obj["videoUrls"]); ok {
		for _, v := range vArr {
			vm, ok := v.(map[string]any)
			if !ok {
				continue
			}
			d.VideoUrls = append(d.VideoUrls, RemoteShotVideo{
				ID:         anyToString(vm["id"]),
				Status:     anyToInt(vm["status"]),
				VideoURL:   firstNonEmpty(anyToString(vm["videoUrl"]), anyToString(vm["url"])),
				FailReason: firstNonEmpty(anyToString(vm["message"]), anyToString(vm["failReason"]), anyToString(vm["errorMsg"])),
			})
		}
	} else if singleURL := anyToString(obj["videoUrl"]); singleURL != "" {
		d.VideoUrls = append(d.VideoUrls, RemoteShotVideo{
			ID:       d.ID,
			Status:   2,
			VideoURL: singleURL,
		})
	}
	return d
}

// EffectivePrompt returns the canonical prompt text for 7.2 final-second parsing (matches duration-core.js promptOf).
func (d RemoteShotDetail) EffectivePrompt() string {
	if strings.TrimSpace(d.Content) != "" {
		return d.Content
	}
	return d.VideoPrompt
}

func (c *LiveClient) FetchChapterShotsDetailed(ctx context.Context, chapterID, sessionCookie string) ([]RemoteShotDetail, error) {
	chid := strings.TrimSpace(chapterID)
	if chid == "" {
		return nil, fmt.Errorf("%w: chapterId 不能为空", ErrInvalidInput)
	}
	data, err := c.doAPIGET(ctx, "/api/chapterSence/queryByChapterId?chapterId="+url.QueryEscape(chid), sessionCookie)
	if err != nil {
		return nil, err
	}
	rows := extractListObjects(data)
	out := make([]RemoteShotDetail, 0, len(rows))
	for _, r := range rows {
		item := parseRemoteShotDetailObject(r)
		if item.ID == "" {
			continue
		}
		if item.ChapterID == "" {
			item.ChapterID = chid
		}
		out = append(out, item)
	}
	return out, nil
}

func (c *LiveClient) FetchShotDetail(ctx context.Context, shotID, sessionCookie string) (*RemoteShotDetail, error) {
	sid := strings.TrimSpace(shotID)
	if sid == "" {
		return nil, fmt.Errorf("%w: shotId 不能为空", ErrInvalidInput)
	}
	data, err := c.doAPIGET(ctx, "/api/chapterSence/queryById?id="+url.QueryEscape(sid), sessionCookie)
	if err != nil {
		return nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: /api/chapterSence/queryById 返回结构异常", ErrUpstreamError)
	}
	detail := parseRemoteShotDetailObject(m)
	return &detail, nil
}

func (c *LiveClient) FetchShotRecordList(ctx context.Context, chapterID, sessionCookie string) ([]RemoteShotRecord, error) {
	chid := strings.TrimSpace(chapterID)
	if chid == "" {
		return nil, fmt.Errorf("%w: chapterId 不能为空", ErrInvalidInput)
	}
	data, err := c.doAPIGET(ctx, "/api/ai/chapter/shotRecordList?chapterId="+url.QueryEscape(chid), sessionCookie)
	if err != nil {
		return nil, err
	}
	rows := extractListObjects(data)
	out := make([]RemoteShotRecord, 0, len(rows))
	for _, r := range rows {
		acc := false
		switch v := r["acceptedFlag"].(type) {
		case bool:
			acc = v
		case float64:
			acc = v != 0
		case string:
			acc = v == "true" || v == "1"
		}
		out = append(out, RemoteShotRecord{
			ID:           anyToString(r["id"]),
			ChapterID:    firstNonEmpty(anyToString(r["chapterId"]), chid),
			RequestID:    anyToString(r["requestId"]),
			AcceptedFlag: acc,
			Content:      anyToString(r["content"]),
		})
	}
	return out, nil
}

// --- Video & Text Models, Prompts, Suppliers ---

type VideoModelSupplierPrice struct {
	SupplierID   string   `json:"supplierId"`
	SupplierName string   `json:"supplierName,omitempty"`
	DefaultFlag  bool     `json:"defaultFlag"`
	Resolutions  []string `json:"resolutions"`
}

type RemoteVideoModel struct {
	ID     string                    `json:"id"`
	Name   string                    `json:"name"`
	Prices []VideoModelSupplierPrice `json:"prices"`
}

type RemoteTextModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type RemotePromptTemplate struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type RemoteModelField struct {
	ID          string `json:"id"`
	Sign        string `json:"sign"`
	Label       string `json:"label,omitempty"`
	Content     string `json:"content"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type RemoteSupplierPrice struct {
	ID           string `json:"id"`
	ModelID      string `json:"modelId"`
	SupplierID   string `json:"supplierId"`
	SupplierName string `json:"supplierName"`
	PriceLabel   string `json:"priceLabel,omitempty"`
}

func (c *LiveClient) FetchModelsByType(ctx context.Context, sessionCookie string) (videoModels []RemoteVideoModel, textModels []RemoteTextModel, err error) {
	data, err := c.doAPIGET(ctx, "/api/model/queryByType", sessionCookie)
	if err != nil {
		return nil, nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%w: /api/model/queryByType 返回格式异常", ErrUpstreamError)
	}

	// Video models are under data["2"] (matching generation-engine.js data?.[2])
	for _, rawM := range extractListObjects(m["2"]) {
		vm := RemoteVideoModel{
			ID:     anyToString(rawM["id"]),
			Name:   anyToString(rawM["name"]),
			Prices: []VideoModelSupplierPrice{},
		}
		if vm.ID == "" {
			continue
		}
		for _, pObj := range extractListObjects(rawM["prices"]) {
			defFlag := false
			switch dv := pObj["defaultFlag"].(type) {
			case bool:
				defFlag = dv
			case float64:
				defFlag = dv != 0
			case string:
				defFlag = dv == "true" || dv == "1"
			}
			var resolutions []string
			if plArr, ok := parseJSONArrayAny(pObj["priceList"]); ok {
				for _, pl := range plArr {
					if plMap, ok := pl.(map[string]any); ok {
						if rn := anyToString(plMap["name"]); rn != "" {
							resolutions = append(resolutions, rn)
						}
					}
				}
			}
			if len(resolutions) == 0 {
				resolutions = []string{"720p"}
			}
			supID := anyToString(pObj["supplierId"])
			vm.Prices = append(vm.Prices, VideoModelSupplierPrice{
				SupplierID:   supID,
				SupplierName: firstNonEmpty(anyToString(pObj["supplierName"]), "供应商 "+supID),
				DefaultFlag:  defFlag,
				Resolutions:  resolutions,
			})
		}
		videoModels = append(videoModels, vm)
	}

	// Text/analysis models are under data["3"] (matching segment-core.js & analysis-core.js)
	for _, rawM := range extractListObjects(m["3"]) {
		tm := RemoteTextModel{
			ID:   anyToString(rawM["id"]),
			Name: anyToString(rawM["name"]),
		}
		if tm.ID != "" {
			textModels = append(textModels, tm)
		}
	}
	return videoModels, textModels, nil
}

func (c *LiveClient) FetchModelDetailsByType(ctx context.Context, typ int, sessionCookie string) ([]RemotePromptTemplate, error) {
	data, err := c.doAPIGET(ctx, fmt.Sprintf("/api/modelDetail/getAll?type=%d", typ), sessionCookie)
	if err != nil {
		return nil, err
	}
	rows := extractListObjects(data)
	out := make([]RemotePromptTemplate, 0, len(rows))
	for _, r := range rows {
		id := anyToString(r["id"])
		if id == "" {
			continue
		}
		out = append(out, RemotePromptTemplate{
			ID:          id,
			Title:       firstNonEmpty(anyToString(r["title"]), anyToString(r["name"]), "模板 "+id),
			Description: anyToString(r["description"]),
		})
	}
	return out, nil
}

func (c *LiveClient) FetchModelDetailFields(ctx context.Context, promptID, sessionCookie string) ([]RemoteModelField, error) {
	pid := strings.TrimSpace(promptID)
	if pid == "" {
		return nil, fmt.Errorf("%w: promptId 不能为空", ErrInvalidInput)
	}
	data, err := c.doAPIGET(ctx, "/api/modelDetail/getDetail?id="+url.QueryEscape(pid), sessionCookie)
	if err != nil {
		return nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return []RemoteModelField{}, nil
	}
	rawFields := extractListObjects(m["modelFields"])
	out := make([]RemoteModelField, 0, len(rawFields))
	for _, f := range rawFields {
		out = append(out, RemoteModelField{
			ID:          anyToString(f["id"]),
			Sign:        anyToString(f["sign"]),
			Label:       firstNonEmpty(anyToString(f["label"]), anyToString(f["name"]), anyToString(f["sign"])),
			Content:     firstNonEmpty(anyToString(f["content"]), anyToString(f["defaultValue"])),
			Placeholder: anyToString(f["placeholder"]),
		})
	}
	return out, nil
}

func (c *LiveClient) FetchSupplierModelPrices(ctx context.Context, typ int, sessionCookie string) ([]RemoteSupplierPrice, error) {
	data, err := c.doAPIGET(ctx, fmt.Sprintf("/api/supplierModelPrice/queryByType?type=%d", typ), sessionCookie)
	if err != nil {
		return nil, err
	}
	rows := extractListObjects(data)
	out := make([]RemoteSupplierPrice, 0, len(rows))
	for _, r := range rows {
		supID := anyToString(r["supplierId"])
		if supID == "" {
			continue
		}
		priceLabel := ""
		if plArr, ok := parseJSONArrayAny(r["priceList"]); ok && len(plArr) > 0 {
			var parts []string
			for _, pl := range plArr {
				if pm, ok := pl.(map[string]any); ok {
					n := anyToString(pm["name"])
					p := anyToString(pm["price"])
					if n != "" {
						parts = append(parts, n+":¥"+p)
					}
				}
			}
			priceLabel = strings.Join(parts, " / ")
		}
		out = append(out, RemoteSupplierPrice{
			ID:           anyToString(r["id"]),
			ModelID:      anyToString(r["modelId"]),
			SupplierID:   supID,
			SupplierName: firstNonEmpty(anyToString(r["supplierName"]), "供应商 "+supID),
			PriceLabel:   priceLabel,
		})
	}
	return out, nil
}

// --- Video Generation & Segment ShotRecord ---

type CreateVideoTaskPayload struct {
	SenceID       any     `json:"senceId"`
	ChapterID     any     `json:"chapterId"`
	CreationID    any     `json:"creationId"`
	ModelID       any     `json:"modelId"`
	SupplierID    any     `json:"supplierId"`
	Ratio         string  `json:"ratio"`
	Resolution    string  `json:"resolution"`
	Duration      int     `json:"duration"`
	TotalDuration float64 `json:"totalDuration"`
}

type VideoTaskError struct {
	Message   string
	HTTPCode  int
	APICode   string
	Explicit  bool // Server explicitly rejected (safe to classify vs lost network response)
	Fatal     bool // 401/403/30007/30013/余额不足 -> pause whole batch
	Transient bool // HTTP 429 / AccountFlowLimitExceeded -> exponential backoff retry
}

func (e *VideoTaskError) Error() string { return e.Message }

var (
	reTransientVideoErr = regexp.MustCompile(`(?is)AccountFlowLimitExceeded|flow control limit|HTTP\s*429|Too Many Requests|视频生成任务创建失败|CreateAsset failed.*HTTP\s*400|素材\s*\d+\s*[:：].*HTTP\s*400`)
	reFatalVideoErr     = regexp.MustCompile(`余额不足|积分不足|未登录|登录已失效|权限|请先设置.*密钥`)
)

func IsTransient831VideoError(msg string) bool {
	return reTransientVideoErr.MatchString(msg)
}

func numericOrString(v string) any {
	s := strings.TrimSpace(v)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	return s
}

func (c *LiveClient) CreateVideoTask(ctx context.Context, payload CreateVideoTaskPayload, sessionCookie string) (any, error) {
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	resp, err := c.doRequestWithFailover(reqCtx, http.MethodPost, "/api/ai/video/createVideoTask", rawBody, "application/json", sessionCookie, true)
	if err != nil {
		// Lost/timeout transport error -> Explicit = false (triggers reconcile guard!)
		return nil, &VideoTaskError{
			Message:  fmt.Sprintf("提交响应未确认（%v）", err),
			Explicit: false,
		}
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &VideoTaskError{
			Message:   fmt.Sprintf("HTTP 429 AccountFlowLimitExceeded (%s)", strings.TrimSpace(string(raw))),
			HTTPCode:  resp.StatusCode,
			Explicit:  true,
			Transient: true,
		}
	}
	env, isJSON := parse831APIEnvelope(raw)
	if !isJSON {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || looksLikeLoginHTML(string(raw)) {
			return nil, &VideoTaskError{
				Message:  SessionExpiredChineseMessage,
				HTTPCode: resp.StatusCode,
				Explicit: true,
				Fatal:    true,
			}
		}
		return nil, &VideoTaskError{
			Message:   fmt.Sprintf("HTTP %d：831 未返回可解析的任务结果", resp.StatusCode),
			HTTPCode:  resp.StatusCode,
			Explicit:  resp.StatusCode >= 400 && resp.StatusCode < 500,
			Transient: resp.StatusCode >= 500,
		}
	}
	if resp.StatusCode != http.StatusOK || !env.IsSuccess() {
		msg := defaultNonEmpty(env.Message, fmt.Sprintf("HTTP %d / code=%s", resp.StatusCode, env.CodeStr))
		fatal := resp.StatusCode == http.StatusUnauthorized ||
			resp.StatusCode == http.StatusForbidden ||
			env.IsSessionExpired() ||
			reFatalVideoErr.MatchString(msg)
		transient := !fatal && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || IsTransient831VideoError(msg))
		return nil, &VideoTaskError{
			Message:   msg,
			HTTPCode:  resp.StatusCode,
			APICode:   env.CodeStr,
			Explicit:  true,
			Fatal:     fatal,
			Transient: transient,
		}
	}
	return env.Data, nil
}

type ShotRecordPayload struct {
	RequestID     string             `json:"requestId"`
	ChapterID     any                `json:"chapterId"`
	SupplierID    any                `json:"supplierId"`
	ModelID       any                `json:"modelId"`
	ModelDetailID any                `json:"modelDetailId"`
	ModelFields   []RemoteModelField `json:"modelFields"`
}

func (c *LiveClient) TriggerSegmentShotRecord(ctx context.Context, payload ShotRecordPayload, sessionCookie string) error {
	fields := make([]map[string]any, 0, len(payload.ModelFields))
	for _, f := range payload.ModelFields {
		fields = append(fields, map[string]any{
			"id":      numericOrString(f.ID),
			"sign":    f.Sign,
			"content": f.Content,
		})
	}
	_, err := c.doAPIPOSTJSON(ctx, "/api/ai/chapter/shotRecord", map[string]any{
		"requestId":     payload.RequestID,
		"chapterId":     payload.ChapterID,
		"supplierId":    payload.SupplierID,
		"modelId":       payload.ModelID,
		"modelDetailId": payload.ModelDetailID,
		"modelFields":   fields,
	}, sessionCookie)
	return err
}

// --- Remote Assets Scan, Append-Safe Upload (fixes live_client.go:828!), and Process Summary ---

type RemoteAssetCard struct {
	ID            string           `json:"id"`
	GroupID       string           `json:"groupId"`
	GroupName     string           `json:"groupName"`
	CreationID    string           `json:"creationId"`
	Category      string           `json:"category"` // character | background | prop | creature
	CategoryLabel string           `json:"categoryLabel"`
	Name          string           `json:"name"`
	IsStyle       bool             `json:"isStyle"`
	HasImage      bool             `json:"hasImage"`
	Busy          bool             `json:"busy"`
	SelectedImg   string           `json:"selectedImg,omitempty"`
	ImageCount    int              `json:"imageCount"`
	ImageURLs     []string         `json:"imageUrls,omitempty"`
	RawImgs       []map[string]any `json:"-"`
}

func parseAssetImgs(row map[string]any) ([]map[string]any, error) {
	raw := row["imgs"]
	if raw == nil {
		raw = row["images"]
	}
	arr, ok := parseJSONArrayAny(raw)
	if !ok {
		return nil, fmt.Errorf("%w: 网站资产图片数据格式异常", ErrUpstreamError)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func isAssetRowBusy(row map[string]any, imgs []map[string]any) bool {
	if anyToInt(row["status"]) == 1 || anyToInt(row["loadingCount"]) > 0 {
		return true
	}
	for _, im := range imgs {
		st := anyToInt(im["status"])
		if st == 0 || st == 1 {
			if _, hasStatus := im["status"]; hasStatus {
				return true
			}
		}
		execState := strings.ToUpper(anyToString(im["executionState"]))
		if execState == "QUEUED" || execState == "RUNNING" || execState == "PENDING" {
			return true
		}
	}
	return false
}

// FetchRemoteAssets mirrors asset-upload-core.js scan:
// paginated /api/chapterMaterial/queryByType + 4-concurrent /api/chapterMaterial/getDetail expanding main & sub-styles.
func (c *LiveClient) FetchRemoteAssets(ctx context.Context, creationID, category, sessionCookie string) ([]RemoteAssetCard, error) {
	cid := strings.TrimSpace(creationID)
	if cid == "" {
		return nil, fmt.Errorf("%w: creationId 不能为空", ErrInvalidInput)
	}
	cat := NormalizeAssetCategory(category)
	catLabel := AssetCategoryLabel(cat)

	var groups []map[string]any
	seenGroups := make(map[string]bool)
	total := -1
	for page := 1; page <= 100; page++ {
		path := fmt.Sprintf("/api/chapterMaterial/queryByType?creationId=%s&type=%s&pageNum=%d&pageSize=1000",
			url.QueryEscape(cid), url.QueryEscape(cat), page)
		data, err := c.doAPIGET(ctx, path, sessionCookie)
		if err != nil {
			return nil, err
		}
		part := extractListObjects(data)
		if total < 0 {
			if dm, ok := data.(map[string]any); ok {
				if _, hasTotal := dm["total"]; hasTotal {
					total = anyToInt(dm["total"])
				}
			}
			if total < 0 {
				total = len(part)
			}
		}
		added := 0
		for _, item := range part {
			id := anyToString(item["id"])
			if id == "" || seenGroups[id] {
				continue
			}
			seenGroups[id] = true
			groups = append(groups, item)
			added++
		}
		if len(groups) >= total || added == 0 {
			break
		}
	}

	results := make([][]RemoteAssetCard, len(groups))
	var firstErr error
	var errOnce sync.Once
	jobs := make(chan int, len(groups))
	for i := range groups {
		jobs <- i
	}
	close(jobs)

	workers := 4
	if len(groups) < workers {
		workers = len(groups)
	}
	if workers < 1 {
		workers = 1
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				grp := groups[idx]
				gid := anyToString(grp["id"])
				gName := firstNonEmpty(anyToString(grp["name"]), anyToString(grp["characterName"]))
				var rows []map[string]any
				if cat == "prop" || cat == "creature" {
					rows = []map[string]any{grp}
				} else {
					detData, err := c.doAPIGET(ctx, "/api/chapterMaterial/getDetail?id="+url.QueryEscape(gid), sessionCookie)
					if err != nil {
						errOnce.Do(func() { firstErr = err })
						return
					}
					rows = extractListObjects(detData)
					if len(rows) == 0 {
						if dm, ok := detData.(map[string]any); ok && anyToString(dm["id"]) != "" {
							rows = []map[string]any{dm}
						}
					}
				}

				var expanded []RemoteAssetCard
				for _, r := range rows {
					rid := anyToString(r["id"])
					if rid == "" {
						continue
					}
					imgs, _ := parseAssetImgs(r)
					sel := anyToString(r["selectedImg"])
					var urls []string
					for _, im := range imgs {
						if u := firstNonEmpty(anyToString(im["url"]), anyToString(im["thumbnail"])); u != "" {
							urls = append(urls, u)
						}
					}
					if sel != "" && len(urls) == 0 {
						urls = append(urls, sel)
					}
					expanded = append(expanded, RemoteAssetCard{
						ID:            rid,
						GroupID:       gid,
						GroupName:     gName,
						CreationID:    cid,
						Category:      cat,
						CategoryLabel: catLabel,
						Name:          firstNonEmpty(anyToString(r["name"]), anyToString(r["characterName"]), gName),
						IsStyle:       rid != gid,
						HasImage:      sel != "" || len(urls) > 0,
						Busy:          isAssetRowBusy(r, imgs),
						SelectedImg:   sel,
						ImageCount:    len(imgs),
						ImageURLs:     urls,
						RawImgs:       imgs,
					})
				}
				results[idx] = expanded
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	seenID := make(map[string]bool)
	var flat []RemoteAssetCard
	for _, batch := range results {
		for _, item := range batch {
			if seenID[item.ID] {
				continue
			}
			seenID[item.ID] = true
			flat = append(flat, item)
		}
	}
	return flat, nil
}

type RemoteAssetUploadOpts struct {
	CreationID        string
	Category          string // character | background | prop | creature
	GroupID           string
	CardID            string
	CardName          string
	FileName          string
	ImgBytes          []byte
	ExistingMarker    string
	SkipExisting      bool
	AllowNoDetailMock bool // Only true for legacy 5-arg UploadAssetImage compatibility
}

type RemoteAssetUploadOutcome struct {
	CardID          string `json:"cardId"`
	CardName        string `json:"cardName"`
	FileName        string `json:"fileName"`
	State           string `json:"state"` // success | already | skipped | failed
	ImageURL        string `json:"imageUrl,omitempty"`
	MarkerID        string `json:"markerId,omitempty"`
	TotalImageCount int    `json:"totalImageCount,omitempty"`
	Verified        bool   `json:"verified"`
	Reason          string `json:"reason,omitempty"`
}

func (c *LiveClient) fetchCurrentAssetRow(ctx context.Context, opts RemoteAssetUploadOpts, sessionCookie string) (map[string]any, bool, error) {
	cat := NormalizeAssetCategory(opts.Category)
	if (cat == "prop" || cat == "creature") && strings.TrimSpace(opts.CreationID) != "" {
		path := fmt.Sprintf("/api/chapterMaterial/queryByType?creationId=%s&type=%s&pageNum=1&pageSize=1000&name=%s",
			url.QueryEscape(opts.CreationID), url.QueryEscape(cat), url.QueryEscape(opts.CardName))
		data, err := c.doAPIGET(ctx, path, sessionCookie)
		if err != nil {
			return nil, false, err
		}
		for _, r := range extractListObjects(data) {
			if anyToString(r["id"]) == opts.CardID {
				return r, true, nil
			}
		}
		return nil, false, nil
	}

	detailID := firstNonEmpty(strings.TrimSpace(opts.GroupID), strings.TrimSpace(opts.CardID))
	data, err := c.doAPIGET(ctx, "/api/chapterMaterial/getDetail?id="+url.QueryEscape(detailID), sessionCookie)
	if err != nil {
		return nil, false, err
	}
	rows := extractListObjects(data)
	if len(rows) == 0 {
		if m, ok := data.(map[string]any); ok && anyToString(m["id"]) != "" {
			rows = []map[string]any{m}
		}
	}
	for _, r := range rows {
		if anyToString(r["id"]) == opts.CardID {
			return r, true, nil
		}
	}
	if len(rows) == 1 {
		return rows[0], true, nil
	}
	return nil, false, nil
}

// UploadAssetImagePreserveExisting implements the full safe upload lifecycle from asset-upload-core.js:
// 1. Validate magic header & <= 10MB, compute SHA-256 dedup marker huahua-upload-<sha256>;
// 2. Fetch latest asset detail BEFORE upload to capture all existing `imgs` and check busy/dedup/skipExisting;
// 3. Upload file via POST /api/support/file/upload;
// 4. Commit POST /api/chapterMaterial/saveOrUpdate with [...oldImgs, newEntry] (NEVER wipes existing images!);
// 5. Read back detail to verify `imgs` contains uploadedURL AND `selectedImg == uploadedURL`!
func (c *LiveClient) UploadAssetImagePreserveExisting(ctx context.Context, opts RemoteAssetUploadOpts, sessionCookie string) (*RemoteAssetUploadOutcome, error) {
	cardID := strings.TrimSpace(opts.CardID)
	if cardID == "" {
		return nil, fmt.Errorf("%w: 资产卡片 ID 不能为空", ErrInvalidInput)
	}
	if len(opts.ImgBytes) == 0 || len(opts.ImgBytes) > MaxAssetUploadBytes {
		return nil, fmt.Errorf("%w: 图片大小必须在 1B–10MB 之间", ErrInvalidInput)
	}
	fileName := strings.TrimSpace(opts.FileName)
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext == "" {
		var ok bool
		ext, _, ok = sniffAssetImageExt(opts.ImgBytes)
		if !ok {
			return nil, fmt.Errorf("%w: 不支持的图片格式", ErrInvalidInput)
		}
		fileName = "asset" + ext
	} else if _, ok := validateAssetImageMagic(ext, opts.ImgBytes); !ok {
		return nil, fmt.Errorf("%w: 图片文件头魔数校验未通过", ErrInvalidInput)
	}

	sum := sha256.Sum256(opts.ImgBytes)
	marker := "huahua-upload-" + hex.EncodeToString(sum[:])
	out := &RemoteAssetUploadOutcome{
		CardID:   cardID,
		CardName: opts.CardName,
		FileName: fileName,
		MarkerID: marker,
	}

	if opts.ExistingMarker != "" && opts.ExistingMarker == marker {
		out.State = "already"
		out.Verified = true
		out.Reason = "相同 SHA-256 资产图已存在，自动跳过重复上传"
		return out, nil
	}

	// Step 1: Read latest remote asset detail to preserve ALL historical images!
	var oldImgs []map[string]any
	hasDetailEndpoint := false
	row, found, detErr := c.fetchCurrentAssetRow(ctx, opts, sessionCookie)
	if detErr != nil {
		if errors.Is(detErr, ErrSessionExpired) {
			return nil, detErr
		}
		if !opts.AllowNoDetailMock {
			return nil, fmt.Errorf("上传前读取资产最新详情失败: %w", detErr)
		}
	} else if found && row != nil {
		hasDetailEndpoint = true
		if opts.CardName != "" {
			remoteName := firstNonEmpty(anyToString(row["name"]), anyToString(row["characterName"]))
			if remoteName != "" && remoteName != opts.CardName {
				return nil, fmt.Errorf("%w: 资产名称已由 %q 变为 %q，请重新扫描", ErrInvalidInput, opts.CardName, remoteName)
			}
		}
		var parseErr error
		oldImgs, parseErr = parseAssetImgs(row)
		if parseErr != nil {
			return nil, parseErr
		}
		// Deduplication check against remote imgs
		for _, im := range oldImgs {
			if anyToString(im["id"]) == marker {
				out.State = "already"
				out.ImageURL = firstNonEmpty(anyToString(im["url"]), anyToString(im["thumbnail"]))
				out.TotalImageCount = len(oldImgs)
				out.Verified = true
				out.Reason = "远端已存在相同 SHA-256 图片，自动跳过"
				return out, nil
			}
		}
		if isAssetRowBusy(row, oldImgs) {
			return nil, fmt.Errorf("%w: 该资产正在生成图片，请稍后重试", ErrBatchRunning)
		}
		if opts.SkipExisting && (anyToString(row["selectedImg"]) != "" || len(oldImgs) > 0) {
			out.State = "skipped"
			out.ImageURL = anyToString(row["selectedImg"])
			out.TotalImageCount = len(oldImgs)
			out.Verified = true
			out.Reason = "该资产已有图片，按设置跳过"
			return out, nil
		}
	} else if !opts.AllowNoDetailMock {
		return nil, fmt.Errorf("%w: 未在 831 找到目标资产卡片 %s，请重新扫描", ErrNotFound, cardID)
	}

	// Step 2: Upload binary file to /api/support/file/upload
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filepath.Base(fileName))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(opts.ImgBytes); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	resp, err := c.doRequestWithFailover(ctx, http.MethodPost, "/api/support/file/upload", body.Bytes(), mw.FormDataContentType(), sessionCookie, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	upData, err := parseAPIResponse(resp, rawResp)
	if err != nil {
		return nil, err
	}
	uploadedURL := ""
	if m, ok := upData.(map[string]any); ok {
		uploadedURL = firstNonEmpty(anyToString(m["fileUrl"]), anyToString(m["url"]))
	}
	if uploadedURL == "" || (!strings.HasPrefix(uploadedURL, "https://") && !strings.HasPrefix(uploadedURL, "http://")) {
		return nil, fmt.Errorf("%w: 831 未返回有效图片地址", ErrUpstreamError)
	}

	// Step 3: Append new image entry to existing oldImgs (NEVER wipe old images!) and saveOrUpdate
	newEntry := map[string]any{
		"id":         marker,
		"url":        uploadedURL,
		"thumbnail":  uploadedURL,
		"status":     2,
		"type":       "image",
		"createTime": time.Now().Format("2006-01-02 15:04:05"),
	}
	merged := make([]map[string]any, 0, len(oldImgs)+1)
	merged = append(merged, oldImgs...)
	merged = append(merged, newEntry)
	imgsJSON, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}

	_, err = c.doAPIPOSTJSON(ctx, "/api/chapterMaterial/saveOrUpdate", map[string]any{
		"id":          numericOrString(cardID),
		"imgs":        string(imgsJSON),
		"selectedImg": uploadedURL,
	}, sessionCookie)
	if err != nil {
		return nil, err
	}

	// Step 4: Read-back verification confirming imgs includes uploadedURL AND selectedImg == uploadedURL
	if hasDetailEndpoint {
		savedRow, savedFound, vErr := c.fetchCurrentAssetRow(ctx, opts, sessionCookie)
		if vErr != nil || !savedFound || savedRow == nil {
			return nil, fmt.Errorf("%w: 保存后回读资产详情失败，请重试核验", ErrUpstreamError)
		}
		savedImgs, pErr := parseAssetImgs(savedRow)
		if pErr != nil {
			return nil, pErr
		}
		foundURL := false
		for _, im := range savedImgs {
			if anyToString(im["url"]) == uploadedURL {
				foundURL = true
				break
			}
		}
		if !foundURL || anyToString(savedRow["selectedImg"]) != uploadedURL {
			return nil, fmt.Errorf("%w: 保存后回读未确认新图生效（imgs/selectedImg 不一致），请重试核验", ErrUpstreamError)
		}
		out.TotalImageCount = len(savedImgs)
	} else {
		out.TotalImageCount = len(merged)
	}

	out.State = "success"
	out.ImageURL = uploadedURL
	out.Verified = true
	out.Reason = fmt.Sprintf("已追加保存并回读核验成功（保留历史原图，共 %d 张）", out.TotalImageCount)
	return out, nil
}

// --- Asset Process Summary (/api/chapterMaterial/queryByCreationId, mirrors asset-process-core.js) ---

type AssetProcessEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsStyle    bool   `json:"isStyle"`
	ParentID   string `json:"parentId,omitempty"`
	ImageState string `json:"imageState"` // ready | pending | missing
}

type AssetProcessGroupSummary struct {
	Entries    []AssetProcessEntry `json:"entries"`
	Parents    int                 `json:"parents"`
	Styles     int                 `json:"styles"`
	Ready      int                 `json:"ready"`
	Pending    int                 `json:"pending"`
	Missing    int                 `json:"missing"`
	Duplicates []string            `json:"duplicates,omitempty"`
}

type AssetProcessSummary struct {
	ProjectID     string                   `json:"projectId"`
	Characters    AssetProcessGroupSummary `json:"characters"`
	Scenes        AssetProcessGroupSummary `json:"scenes"`
	FormattedText string                   `json:"formattedText"`
}

func classifyAssetProcessImageState(row map[string]any) (string, error) {
	isDeleted := func(v any) bool {
		switch x := v.(type) {
		case bool:
			return x
		case float64:
			return x == 1
		case string:
			return x == "1" || strings.EqualFold(x, "true")
		}
		return false
	}
	hasURL := func(s string) bool {
		t := strings.TrimSpace(s)
		return t != "" && !strings.EqualFold(t, "null") && !strings.EqualFold(t, "undefined")
	}

	imgs, err := parseAssetImgs(row)
	if err != nil {
		return "", err
	}
	pending := false
	ready := false
	for _, im := range imgs {
		if isDeleted(im["deletedFlag"]) {
			continue
		}
		st := anyToString(im["status"])
		execSt := strings.ToUpper(anyToString(im["executionState"]))
		if st == "0" || st == "1" || execSt == "QUEUED" || execSt == "RUNNING" || execSt == "PENDING" {
			pending = true
		}
		u := firstNonEmpty(anyToString(im["url"]), anyToString(im["thumbnail"]))
		if !hasURL(u) {
			continue
		}
		if st == "0" || st == "1" || st == "3" || st == "-1" ||
			execSt == "QUEUED" || execSt == "RUNNING" || execSt == "PENDING" ||
			execSt == "FAILED" || execSt == "FAILURE" || execSt == "ERROR" || execSt == "CANCELED" || execSt == "CANCELLED" {
			continue
		}
		if st == "2" || execSt == "SUCCESS" || execSt == "SUCCEEDED" || execSt == "COMPLETED" || execSt == "FINISHED" || (st == "" && execSt == "") {
			ready = true
		}
	}
	if hasURL(anyToString(row["selectedImg"])) || ready {
		return "ready", nil
	}
	if pending {
		return "pending", nil
	}
	return "missing", nil
}

func summarizeAssetEntries(entries []AssetProcessEntry) AssetProcessGroupSummary {
	g := AssetProcessGroupSummary{Entries: entries}
	seenName := make(map[string]bool)
	for _, e := range entries {
		if e.IsStyle {
			g.Styles++
		} else {
			g.Parents++
		}
		switch e.ImageState {
		case "ready":
			g.Ready++
		case "pending":
			g.Pending++
		default:
			g.Missing++
		}
		key := strings.ToLower(strings.TrimSpace(e.Name))
		if seenName[key] {
			g.Duplicates = append(g.Duplicates, e.Name)
		} else {
			seenName[key] = true
		}
	}
	return g
}

func (c *LiveClient) FetchAssetProcessSummary(ctx context.Context, creationID, style, scriptRef string, withPrompt bool, sessionCookie string) (*AssetProcessSummary, error) {
	cid := strings.TrimSpace(creationID)
	if cid == "" {
		return nil, fmt.Errorf("%w: creationId 不能为空", ErrInvalidInput)
	}

	collect := func(assetType string) (AssetProcessGroupSummary, error) {
		var parents []map[string]any
		seenParents := make(map[string]bool)
		total := -1
		for page := 1; page <= 100; page++ {
			path := fmt.Sprintf("/api/chapterMaterial/queryByCreationId?creationId=%s&type=%s&pageNum=%d&pageSize=1000&name=&generateStatus=",
				url.QueryEscape(cid), url.QueryEscape(assetType), page)
			data, err := c.doAPIGET(ctx, path, sessionCookie)
			if err != nil {
				return AssetProcessGroupSummary{}, err
			}
			part := extractListObjects(data)
			if total < 0 {
				if dm, ok := data.(map[string]any); ok {
					if _, hasTotal := dm["total"]; hasTotal {
						total = anyToInt(dm["total"])
					}
				}
				if total < 0 {
					total = len(part)
				}
			}
			added := 0
			for _, r := range part {
				id := anyToString(r["id"])
				if id == "" || seenParents[id] {
					continue
				}
				seenParents[id] = true
				parents = append(parents, r)
				added++
			}
			if len(parents) >= total || added == 0 {
				break
			}
		}

		var entries []AssetProcessEntry
		seenID := make(map[string]bool)
		var walk func(row map[string]any, isStyle bool, parentID string) error
		walk = func(row map[string]any, isStyle bool, parentID string) error {
			rid := anyToString(row["id"])
			if rid == "" || seenID[rid] {
				return nil
			}
			seenID[rid] = true
			name := firstNonEmpty(anyToString(row["characterName"]), anyToString(row["name"]), rid)
			state, err := classifyAssetProcessImageState(row)
			if err != nil {
				return err
			}
			entries = append(entries, AssetProcessEntry{
				ID:         rid,
				Name:       name,
				IsStyle:    isStyle,
				ParentID:   parentID,
				ImageState: state,
			})
			for _, child := range extractListObjects(row["styles"]) {
				if err := walk(child, true, rid); err != nil {
					return err
				}
			}
			return nil
		}
		for _, p := range parents {
			if err := walk(p, false, ""); err != nil {
				return AssetProcessGroupSummary{}, err
			}
		}
		return summarizeAssetEntries(entries), nil
	}

	chars, err := collect("character")
	if err != nil {
		return nil, err
	}
	scenes, err := collect("background")
	if err != nil {
		return nil, err
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("作品 %s · 资产清单\n", cid))
	if withPrompt {
		sb.WriteString("请根据资产清单、画面风格和剧本，仅为标注【待生图片】的具体素材/造型编写中文出图提示词。标注【已生图片】的直接沿用现有图片，不再生成、不改图、不重复编写出图提示词；【生成中】的等待现有任务，不重复提交。逐项核对状态，不要根据主角色有图就跳过无图的新造型。\n")
	}
	if strings.TrimSpace(style) != "" {
		sb.WriteString("\n画面风格：\n" + strings.TrimSpace(style) + "\n")
	}
	for _, pair := range []struct {
		label string
		g     AssetProcessGroupSummary
	}{{"人物", chars}, {"场景", scenes}} {
		sb.WriteString(fmt.Sprintf("\n%s（主体 %d 个 + 附加造型 %d 个 = %d 项；已生图片 %d 项，生成中 %d 项，待生图片 %d 项）：\n",
			pair.label, pair.g.Parents, pair.g.Styles, len(pair.g.Entries), pair.g.Ready, pair.g.Pending, pair.g.Missing))
		for _, e := range pair.g.Entries {
			stLabel := "待生图片"
			if e.ImageState == "ready" {
				stLabel = "已生图片，不再重复生成"
			} else if e.ImageState == "pending" {
				stLabel = "生成中，不重复提交"
			}
			suffix := ""
			if e.IsStyle {
				suffix = "（附加造型）"
			}
			sb.WriteString(fmt.Sprintf("- 【%s】%s%s\n", stLabel, e.Name, suffix))
		}
	}
	sb.WriteString(fmt.Sprintf("\n统计说明：人物 %d+%d=%d；场景 %d+%d=%d。仅读取状态，未触发任何生成任务。\n",
		chars.Parents, chars.Styles, len(chars.Entries), scenes.Parents, scenes.Styles, len(scenes.Entries)))
	if strings.TrimSpace(scriptRef) != "" {
		sb.WriteString("\n剧本参考：\n" + strings.TrimSpace(scriptRef) + "\n")
	}

	return &AssetProcessSummary{
		ProjectID:     cid,
		Characters:    chars,
		Scenes:        scenes,
		FormattedText: strings.TrimSpace(sb.String()),
	}, nil
}
