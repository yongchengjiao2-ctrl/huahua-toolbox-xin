package overseasrank

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxItemBodyBytes   = 2 << 20  // 2 MiB
	maxImportBodyBytes = 10 << 20 // 10 MiB
)

// RouteOptions configures authentication middleware when registering HTTP routes.
type RouteOptions struct {
	RequireAuth func(w http.ResponseWriter, r *http.Request) (userID string, role string, ok bool)
}

type authStatusTracker struct {
	http.ResponseWriter
	wroteHeader bool
}

func (t *authStatusTracker) WriteHeader(statusCode int) {
	t.wroteHeader = true
	t.ResponseWriter.WriteHeader(statusCode)
}

func (t *authStatusTracker) Write(b []byte) (int, error) {
	t.wroteHeader = true
	return t.ResponseWriter.Write(b)
}

// RegisterRoutes mounts all overseas short drama ranking endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}

	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if opts.RequireAuth != nil {
				tracker := &authStatusTracker{ResponseWriter: w}
				if _, _, ok := opts.RequireAuth(tracker, r); !ok {
					if !tracker.wroteHeader {
						writeJSONError(w, http.StatusUnauthorized, "未登录或登录凭证无效")
					}
					return
				}
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/api/v1/overseas-ranking/items", guard(s.handleItems))
	mux.HandleFunc("/api/v1/overseas-ranking/analytics", guard(s.handleAnalytics))
	mux.HandleFunc("/api/v1/overseas-ranking/import", guard(s.handleImport))
	mux.HandleFunc("/api/v1/overseas-ranking/export", guard(s.handleExport))
	mux.HandleFunc("/api/v1/overseas-ranking/reset-demo", guard(s.handleResetDemo))
}

func (s *Service) handleItems(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		filter, err := parseFilterFromQuery(r)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		items := s.List(filter)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"items":         items,
			"total":         len(items),
			"allTotal":      s.TotalCount(),
			"filterOptions": s.FilterOptions(),
		})

	case http.MethodPost, http.MethodPut:
		raw, err := readLimitedBody(r.Body, maxItemBodyBytes)
		if err != nil {
			writeBodyReadErr(w, err)
			return
		}
		entry, err := decodeUpsertEntry(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		saved, err := s.Upsert(entry)
		if err != nil {
			writeServiceErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"item": saved,
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" && r.Body != nil {
			raw, err := readLimitedBody(r.Body, maxItemBodyBytes)
			if err != nil {
				writeBodyReadErr(w, err)
				return
			}
			if len(bytes.TrimSpace(raw)) > 0 {
				var body struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(raw, &body); err != nil {
					writeJSONError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
					return
				}
				id = strings.TrimSpace(body.ID)
			}
		}
		if id == "" {
			writeJSONError(w, http.StatusBadRequest, "请通过查询参数 ?id=... 或请求体 {\"id\": \"...\"} 指定要删除的剧目 ID")
			return
		}
		if err := s.Delete(id); err != nil {
			writeServiceErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"deletedId": id,
		})

	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		writeJSONError(w, http.StatusMethodNotAllowed, "不支持的 HTTP 请求方法")
	}
}

func (s *Service) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	filter, err := parseFilterFromQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	report := s.BuildAnalytics(filter)
	writeJSON(w, http.StatusOK, report)
}

func (s *Service) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	raw, err := readLimitedBody(r.Body, maxImportBodyBytes)
	if err != nil {
		writeBodyReadErr(w, err)
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "导入请求体不能为空")
		return
	}

	var req ImportRequest
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "text/csv") || strings.HasPrefix(ct, "text/tab-separated-values") || strings.HasPrefix(ct, "text/plain") {
		req.Content = string(raw)
		req.Format = strings.TrimSpace(r.URL.Query().Get("format"))
		if req.Format == "" {
			if strings.HasPrefix(ct, "text/tab-separated-values") {
				req.Format = "tsv"
			} else if strings.HasPrefix(ct, "text/csv") {
				req.Format = "csv"
			}
		}
	} else {
		if err := json.Unmarshal(trimmed, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "导入请求体 JSON 格式错误: "+err.Error())
			return
		}
		if req.Format == "" {
			req.Format = strings.TrimSpace(r.URL.Query().Get("format"))
		}
	}

	res, err := s.ImportBulk(req)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	filter, err := parseFilterFromQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}

	dateTag := time.Now().Format("20060102")
	requestedName := strings.TrimSpace(r.URL.Query().Get("filename"))

	switch format {
	case "csv":
		data, err := s.ExportCSV(filter)
		if err != nil {
			writeServiceErr(w, err)
			return
		}
		fileName := sanitizeExportFilename(requestedName, "overseas-drama-ranking-"+dateTag, ".csv")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

	case "html":
		data, err := s.ExportHTML(filter)
		if err != nil {
			writeServiceErr(w, err)
			return
		}
		fileName := sanitizeExportFilename(requestedName, "overseas-drama-ranking-"+dateTag, ".html")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

	default:
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("不支持的导出格式 %q（仅支持 csv / html）", format))
	}
}

func (s *Service) handleResetDemo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	items, err := s.ResetDemoData()
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"total": len(items),
		"items": items,
	})
}

func parseFilterFromQuery(r *http.Request) (FilterParams, error) {
	q := r.URL.Query()
	f := FilterParams{
		Platform: strings.TrimSpace(q.Get("platform")),
		Theme:    strings.TrimSpace(q.Get("theme")),
		Region:   strings.TrimSpace(q.Get("region")),
		Language: strings.TrimSpace(q.Get("language")),
		Search:   strings.TrimSpace(q.Get("search")),
		DateFrom: strings.TrimSpace(q.Get("dateFrom")),
		DateTo:   strings.TrimSpace(q.Get("dateTo")),
		SortBy:   strings.TrimSpace(q.Get("sortBy")),
		SortDir:  strings.TrimSpace(q.Get("sortDir")),
	}
	if f.Search == "" {
		f.Search = strings.TrimSpace(q.Get("q"))
	}

	var err error
	if f.MinEpisodes, err = parseOptionalNonNegInt(q.Get("minEpisodes"), "minEpisodes"); err != nil {
		return FilterParams{}, err
	}
	if f.MaxEpisodes, err = parseOptionalNonNegInt(q.Get("maxEpisodes"), "maxEpisodes"); err != nil {
		return FilterParams{}, err
	}
	if f.MinEpSec, err = parseOptionalNonNegInt(q.Get("minEpSec"), "minEpSec"); err != nil {
		return FilterParams{}, err
	}
	if f.MaxEpSec, err = parseOptionalNonNegInt(q.Get("maxEpSec"), "maxEpSec"); err != nil {
		return FilterParams{}, err
	}
	if f.DateFrom != "" {
		norm, err := normalizeDateString(f.DateFrom)
		if err != nil {
			return FilterParams{}, fmt.Errorf("dateFrom 日期格式需为 YYYY-MM-DD")
		}
		f.DateFrom = norm
	}
	if f.DateTo != "" {
		norm, err := normalizeDateString(f.DateTo)
		if err != nil {
			return FilterParams{}, fmt.Errorf("dateTo 日期格式需为 YYYY-MM-DD")
		}
		f.DateTo = norm
	}
	return f, nil
}

func parseOptionalNonNegInt(raw, name string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("参数 %s 必须为非负整数", name)
	}
	return v, nil
}

func decodeUpsertEntry(raw []byte) (DramaRankEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return DramaRankEntry{}, fmt.Errorf("请求体不能为空")
	}

	// Support both direct DramaRankEntry JSON and {"item": {...}} wrapper.
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &wrapper); err != nil {
		return DramaRankEntry{}, fmt.Errorf("请求体 JSON 格式错误: %v", err)
	}
	if itemRaw, hasItem := wrapper["item"]; hasItem {
		if _, hasTitle := wrapper["title"]; !hasTitle {
			trimmed = itemRaw
			wrapper = nil
			if err := json.Unmarshal(trimmed, &wrapper); err != nil {
				return DramaRankEntry{}, fmt.Errorf("剧目参数 JSON 格式错误: %v", err)
			}
		}
	}

	// Flexibly normalize string-encoded viewsEst (e.g. "", "32.5M", "1800万") and subThemes
	// so both numeric API clients and M10B form inputs work seamlessly.
	var customViews *int64
	var customSubThemes []string
	hasCustomSubThemes := false

	if rawViews, ok := wrapper["viewsEst"]; ok {
		vTrim := bytes.TrimSpace(rawViews)
		if len(vTrim) == 0 || bytes.Equal(vTrim, []byte("null")) {
			zero := int64(0)
			customViews = &zero
			delete(wrapper, "viewsEst")
		} else if vTrim[0] == '"' {
			var viewsStr string
			if err := json.Unmarshal(vTrim, &viewsStr); err != nil {
				return DramaRankEntry{}, fmt.Errorf("viewsEst 字段格式错误: %v", err)
			}
			viewsStr = strings.TrimSpace(viewsStr)
			if viewsStr == "" {
				zero := int64(0)
				customViews = &zero
			} else {
				parsedViews, err := parseFlexibleViews(viewsStr)
				if err != nil {
					return DramaRankEntry{}, fmt.Errorf("viewsEst 预估播放量格式错误: %q（支持数字或 32.5M / 1800万）", viewsStr)
				}
				customViews = &parsedViews
			}
			delete(wrapper, "viewsEst")
		}
	}

	if rawSub, ok := wrapper["subThemes"]; ok {
		sTrim := bytes.TrimSpace(rawSub)
		if len(sTrim) > 0 && sTrim[0] == '"' {
			var subStr string
			if err := json.Unmarshal(sTrim, &subStr); err == nil {
				customSubThemes = anyToStringSlice(subStr)
				hasCustomSubThemes = true
				delete(wrapper, "subThemes")
			}
		}
	}

	if customViews != nil || hasCustomSubThemes {
		reencoded, err := json.Marshal(wrapper)
		if err != nil {
			return DramaRankEntry{}, fmt.Errorf("剧目参数序列化失败: %v", err)
		}
		trimmed = reencoded
	}

	var entry DramaRankEntry
	if err := json.Unmarshal(trimmed, &entry); err != nil {
		return DramaRankEntry{}, fmt.Errorf("剧目参数 JSON 格式错误: %v", err)
	}
	if customViews != nil {
		entry.ViewsEst = *customViews
	}
	if hasCustomSubThemes {
		entry.SubThemes = customSubThemes
	}
	return entry, nil
}

var errBodyTooLarge = errors.New("request body exceeds maximum allowed size")

func readLimitedBody(body io.Reader, limit int64) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errBodyTooLarge
	}
	return data, nil
}

func writeBodyReadErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errBodyTooLarge) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体体积超过上限")
		return
	}
	writeJSONError(w, http.StatusBadRequest, "读取请求体失败")
}

func writeServiceErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// sanitizeExportFilename strips path traversal, header injection characters (CR/LF/quotes),
// and unsafe punctuation, returning a strictly safe ASCII filename with the required extension.
func sanitizeExportFilename(raw, fallbackStem, requiredExt string) string {
	ext := strings.ToLower(requiredExt)
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	s := strings.TrimSpace(raw)
	// Strip any path separators before filtering characters.
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 {
		s = s[idx+1:]
	}
	// Strip matching extension before filtering so we re-append cleanly once.
	if strings.HasSuffix(strings.ToLower(s), ext) {
		s = s[:len(s)-len(ext)]
	}
	var clean strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			clean.WriteRune(r)
		case r == '-' || r == '_':
			clean.WriteRune(r)
		case r == ' ':
			clean.WriteRune('-')
		}
	}
	stem := strings.Trim(clean.String(), "-_")
	if len(stem) > 64 {
		stem = stem[:64]
	}
	if stem == "" {
		stem = fallbackStem
	}
	return stem + ext
}
