package dramaintel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const (
	maxConfigBodyBytes = 1 << 20  // 1 MiB
	maxImportBodyBytes = 10 << 20 // 10 MiB
)

type authStatusTracker struct {
	http.ResponseWriter
	wroteHeader bool
}

func (t *authStatusTracker) WriteHeader(code int) {
	t.wroteHeader = true
	t.ResponseWriter.WriteHeader(code)
}

func (t *authStatusTracker) Write(b []byte) (int, error) {
	t.wroteHeader = true
	return t.ResponseWriter.Write(b)
}

// RegisterRoutes mounts all short drama & viral music intelligence endpoints onto mux.
// Read routes are publicly accessible by default; write/config/collection/import routes honor
// any write auth guard installed via WithWriteAuthGuard or SetWriteAuthGuard.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	s.authMu.RLock()
	opts := RouteOptions{
		RequireWriteAuth: s.writeAuthGuard,
		RequireReadAuth:  s.readAuthGuard,
	}
	s.authMu.RUnlock()
	s.RegisterRoutesWithOptions(mux, opts)
}

// RegisterRoutesWithOptions mounts all endpoints with explicit read/write auth guards.
func (s *Service) RegisterRoutesWithOptions(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}

	wrap := func(guard AuthGuardFunc, next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if guard != nil {
				tracker := &authStatusTracker{ResponseWriter: w}
				if _, _, ok := guard(tracker, r); !ok {
					if !tracker.wroteHeader {
						writeJSONError(w, http.StatusUnauthorized, "未登录或无权执行该操作")
					}
					return
				}
			}
			next(w, r)
		}
	}

	readGuard := opts.RequireReadAuth
	writeGuard := opts.RequireWriteAuth

	mux.HandleFunc("/api/v1/drama-intel/dashboard", wrap(readGuard, s.handleDashboard))
	mux.HandleFunc("/api/v1/drama-intel/charts", wrap(readGuard, s.handleCharts))
	mux.HandleFunc("/api/v1/drama-intel/music/preview", wrap(readGuard, handleMusicPreview))
	mux.HandleFunc("/api/v1/drama-intel/music", wrap(readGuard, s.handleMusic))
	mux.HandleFunc("/api/v1/drama-intel/companies", wrap(readGuard, s.handleCompanies))
	mux.HandleFunc("/api/v1/drama-intel/scheduler/status", wrap(readGuard, s.handleSchedulerStatus))
	mux.HandleFunc("/api/v1/drama-intel/scheduler/run-now", wrap(writeGuard, s.handleSchedulerRunNow))
	mux.HandleFunc("/api/v1/drama-intel/scheduler/config", wrap(writeGuard, s.handleSchedulerConfig))
	mux.HandleFunc("/api/v1/drama-intel/import", wrap(writeGuard, s.handleImport))
	mux.HandleFunc("/api/v1/drama-intel/export", wrap(readGuard, s.handleExport))
}

func (s *Service) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	q := r.URL.Query()
	period := NormalizePeriod(q.Get("period"))
	market := NormalizeMarket(q.Get("market"))
	date := strings.TrimSpace(q.Get("date"))

	report := s.Dashboard(period, market, date)
	writeJSON(w, http.StatusOK, report)
}

func (s *Service) handleCharts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	query, err := parseDramaQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp := s.QueryCharts(query)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleMusic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	query, err := parseMusicQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp := s.QueryMusic(query)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleCompanies(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	q := r.URL.Query()
	limit, err := parseOptionalNonNegInt(q.Get("limit"), "limit")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp := s.QueryCompanies(CompanyQuery{
		Period: NormalizePeriod(q.Get("period")),
		Market: NormalizeMarket(q.Get("market")),
		Date:   strings.TrimSpace(q.Get("date")),
		Role:   strings.TrimSpace(q.Get("role")),
		Search: firstNonEmpty(q.Get("search"), q.Get("q")),
		Limit:  limit,
	})
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleSchedulerStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}
	writeJSON(w, http.StatusOK, s.SchedulerStatus())
}

func (s *Service) handleSchedulerRunNow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	trigger := "manual"
	if r.Body != nil {
		raw, err := readLimitedBody(r.Body, maxConfigBodyBytes)
		if err != nil {
			writeBodyErr(w, err)
			return
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			var body struct {
				Trigger string `json:"trigger"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				writeJSONError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
				return
			}
			if strings.TrimSpace(body.Trigger) != "" {
				trigger = strings.TrimSpace(body.Trigger)
			}
		}
	}

	runLog, state, err := s.RunCollectionNow(r.Context(), trigger)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"brand": BrandName,
		"run":   runLog,
		"state": state,
	})
}

func (s *Service) handleSchedulerConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", "PUT")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 PUT 请求")
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	raw, err := readLimitedBody(r.Body, maxConfigBodyBytes)
	if err != nil {
		writeBodyErr(w, err)
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "请求体不能为空")
		return
	}

	// Start from existing config so partial updates retain unset booleans/sources cleanly if omitted
	current := s.scheduler.Config()
	if err := json.Unmarshal(trimmed, &current); err != nil {
		writeJSONError(w, http.StatusBadRequest, "调度配置 JSON 格式错误: "+err.Error())
		return
	}

	savedCfg, state, err := s.UpdateSchedulerConfig(current)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"brand":  BrandName,
		"config": savedCfg,
		"state":  state,
	})
}

func (s *Service) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	raw, err := readLimitedBody(r.Body, maxImportBodyBytes)
	if err != nil {
		writeBodyErr(w, err)
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "导入请求体不能为空")
		return
	}

	var req ImportRequest
	q := r.URL.Query()
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "text/csv") || strings.HasPrefix(ct, "text/plain") {
		req.Kind = strings.TrimSpace(q.Get("kind"))
		req.Format = "csv"
		req.Date = strings.TrimSpace(q.Get("date"))
		req.Content = string(raw)
	} else {
		if err := json.Unmarshal(trimmed, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "导入 JSON 格式错误: "+err.Error())
			return
		}
		if req.Kind == "" {
			req.Kind = strings.TrimSpace(q.Get("kind"))
		}
		if req.Format == "" {
			req.Format = strings.TrimSpace(q.Get("format"))
		}
		if req.Date == "" {
			req.Date = strings.TrimSpace(q.Get("date"))
		}
	}

	res, err := s.ImportData(req)
	if err != nil {
		writeServiceError(w, err)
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
	q := r.URL.Query()
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	if kind == "" {
		kind = "drama"
	}
	period := NormalizePeriod(q.Get("period"))
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
	if format == "" {
		format = "csv"
	}

	dramaQ, err := parseDramaQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	musicQ, err := parseMusicQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	data, contentType, filename, err := s.ExportData(kind, period, format, dramaQ, musicQ)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func parseDramaQuery(r *http.Request) (DramaQuery, error) {
	q := r.URL.Query()
	dq := DramaQuery{
		Chart:          NormalizeChartType(q.Get("chart")),
		Period:         NormalizePeriod(q.Get("period")),
		Market:         NormalizeMarket(q.Get("market")),
		Date:           strings.TrimSpace(q.Get("date")),
		Platform:       strings.TrimSpace(q.Get("platform")),
		Theme:          strings.TrimSpace(q.Get("theme")),
		Language:       strings.TrimSpace(q.Get("language")),
		Region:         strings.TrimSpace(q.Get("region")),
		BusinessModel:  strings.TrimSpace(q.Get("businessModel")),
		ProductionType: strings.TrimSpace(q.Get("productionType")),
		Producer:       strings.TrimSpace(q.Get("producer")),
		Search:         firstNonEmpty(q.Get("search"), q.Get("q")),
		SortBy:         strings.TrimSpace(q.Get("sortBy")),
		SortDir:        strings.TrimSpace(q.Get("sortDir")),
	}
	var err error
	if dq.MinEpisodes, err = parseOptionalNonNegInt(q.Get("minEpisodes"), "minEpisodes"); err != nil {
		return DramaQuery{}, err
	}
	if dq.MaxEpisodes, err = parseOptionalNonNegInt(q.Get("maxEpisodes"), "maxEpisodes"); err != nil {
		return DramaQuery{}, err
	}
	if dq.MinEpSec, err = parseOptionalNonNegInt(q.Get("minEpSec"), "minEpSec"); err != nil {
		return DramaQuery{}, err
	}
	if dq.MaxEpSec, err = parseOptionalNonNegInt(q.Get("maxEpSec"), "maxEpSec"); err != nil {
		return DramaQuery{}, err
	}
	if dq.Limit, err = parseOptionalNonNegInt(q.Get("limit"), "limit"); err != nil {
		return DramaQuery{}, err
	}
	return dq, nil
}

func parseMusicQuery(r *http.Request) (MusicQuery, error) {
	q := r.URL.Query()
	limit, err := parseOptionalNonNegInt(q.Get("limit"), "limit")
	if err != nil {
		return MusicQuery{}, err
	}
	mq := MusicQuery{
		RealOnly:       parseBoolLoose(q.Get("realOnly")),
		Period:         NormalizePeriod(q.Get("period")),
		Market:         NormalizeMarket(q.Get("market")),
		Date:           strings.TrimSpace(q.Get("date")),
		Mood:           NormalizeMoodCategory(q.Get("mood")),
		Platform:       strings.TrimSpace(q.Get("platform")),
		Language:       strings.TrimSpace(q.Get("language")),
		CommercialOnly: parseBoolLoose(q.Get("commercialOnly")),
		Search:         firstNonEmpty(q.Get("search"), q.Get("q")),
		SortBy:         strings.TrimSpace(q.Get("sortBy")),
		SortDir:        strings.TrimSpace(q.Get("sortDir")),
		Limit:          limit,
	}
	return mq, nil
}

func parseOptionalNonNegInt(raw string, name string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("参数 %s 必须为非负整数", name)
	}
	return v, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

var errBodyTooLarge = errors.New("request body too large")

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

func writeBodyErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errBodyTooLarge) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体大小超过允许限制")
		return
	}
	writeJSONError(w, http.StatusBadRequest, "读取请求体失败: "+err.Error())
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnsafeSourceURL):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrRunInProgress):
		writeJSONError(w, http.StatusConflict, "每日采集任务正在执行中，请勿重复触发")
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"error": msg,
	})
}
