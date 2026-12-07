package entitlement

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxHTTPJSONBodyBytes = 2 << 20 // 2 MiB

// RegisterRoutes mounts all user-facing and admin-only entitlement, CloudVault, and anti-crack routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}

	// Public guest-accessible catalog pricing & standalone-download policy (strictly sanitized, zero secrets/PII)
	mux.HandleFunc("/api/v1/entitlement/public-matrix", func(w http.ResponseWriter, r *http.Request) {
		s.handlePublicMatrix(w, r)
	})

	// User / Client routes
	mux.HandleFunc("/api/v1/entitlement/matrix", func(w http.ResponseWriter, r *http.Request) {
		s.handleUserMatrix(w, r, opts)
	})
	mux.HandleFunc("/api/v1/entitlement/check", func(w http.ResponseWriter, r *http.Request) {
		s.handleUserCheck(w, r, opts)
	})
	mux.HandleFunc("/api/v1/entitlement/session-token", func(w http.ResponseWriter, r *http.Request) {
		s.handleIssueSessionToken(w, r, opts)
	})
	mux.HandleFunc("/api/v1/entitlement/cloud-exec", func(w http.ResponseWriter, r *http.Request) {
		s.handleCloudExec(w, r, opts)
	})

	// Admin-only routes (strict 401/403 RBAC)
	mux.HandleFunc("/api/v1/admin/entitlement/rules", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminRules(w, r, opts)
	})
	mux.HandleFunc("/api/v1/admin/entitlement/rules/batch", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminRulesBatch(w, r, opts)
	})
	mux.HandleFunc("/api/v1/admin/anticrack/config", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminAntiCrackConfig(w, r, opts)
	})
	mux.HandleFunc("/api/v1/admin/anticrack/vault", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminVault(w, r, opts)
	})
	mux.HandleFunc("/api/v1/admin/anticrack/trace-watermark", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminTraceWatermark(w, r, opts)
	})
}

// EnforceMiddleware returns an HTTP middleware that enforces the 3-tier feature unlock matrix
// and L2/L3 cloud-core anti-crack safeguards across business API routes.
func (s *Service) EnforceMiddleware(opts RouteOptions) func(http.Handler) http.Handler {
	resolver := opts.ResolveFeatureID
	if resolver == nil {
		resolver = DefaultRouteFeatureResolver
	}
	return func(next http.Handler) http.Handler {
		if next == nil {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			featureID := strings.TrimSpace(resolver(r))
			if featureID == "" {
				next.ServeHTTP(w, r)
				return
			}
			s.serveEnforcedFeature(featureID, opts, next, w, r)
		})
	}
}

// EnforceFeature wraps a single http.Handler with feature-level unlock & anti-crack enforcement.
func (s *Service) EnforceFeature(featureID string, opts RouteOptions, next http.Handler) http.Handler {
	fid := strings.TrimSpace(featureID)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fid == "" {
			next.ServeHTTP(w, r)
			return
		}
		s.serveEnforcedFeature(fid, opts, next, w, r)
	})
}

func (s *Service) serveEnforcedFeature(featureID string, opts RouteOptions, next http.Handler, w http.ResponseWriter, r *http.Request) {
	rule, exists := s.GetFeatureRule(featureID)
	if !exists {
		next.ServeHTTP(w, r)
		return
	}

	// Fast path for active permanently-free features.
	if rule.UnlockTier == TierFreeForever && rule.Enabled {
		next.ServeHTTP(w, r)
		return
	}

	// Resolve caller identity & server-authoritative entitlement state.
	var userID, username, role string
	if opts.OptionalAuth != nil {
		if uid, uname, rl, loggedIn := opts.OptionalAuth(r); loggedIn {
			userID, username, role = uid, uname, rl
		}
	} else if opts.RequireAuth != nil {
		tw := &statusTrackingWriter{ResponseWriter: w}
		uid, uname, rl, ok := opts.RequireAuth(tw, r)
		if !ok {
			if !tw.written {
				writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再访问此功能", nil))
			}
			return
		}
		userID, username, role = uid, uname, rl
	}

	userState := resolveUserEntitlement(opts, r, userID, username, role, "")
	decision := s.EvaluateAccess(AccessEvalRequest{
		FeatureID: featureID,
		User:      userState,
	})
	if !decision.Allowed {
		writeDecisionDenied(w, decision)
		return
	}

	acCfg := s.GetAntiCrackConfig()
	if decision.CloudOnly {
		ApplyCloudProtectionHeaders(w, acCfg, true)
		// Block any attempt to download/export raw cloud-only core assets onto local disk.
		if isRawAssetExportAttempt(r) && acCfg.BlockRawTemplateExport {
			writeDomainErr(w, newDomainError(http.StatusForbidden, ErrCodeCloudCoreLocalForbidden,
				fmt.Sprintf("当前处于 %s 防破解模式，「%s」的核心商业资产严禁导出或储存到本地磁盘，仅支持云端流式执行。", acCfg.Level, rule.Name),
				map[string]any{
					"featureId":      featureID,
					"antiCrackLevel": acCfg.Level,
				}))
			return
		}
		if acCfg.AntiScrapeEnabled {
			if err := s.CheckAntiScrape(userState.UserID, userState.MachineID, extractClientIP(r), featureID, ""); err != nil {
				writeAnyErr(w, err)
				return
			}
		}
	}

	next.ServeHTTP(w, r)
}

// DefaultRouteFeatureResolver maps canonical Huahua Toolbox core-engine API prefixes to feature IDs.
func DefaultRouteFeatureResolver(r *http.Request) string {
	if r == nil {
		return ""
	}
	p := strings.ToLower(strings.TrimSpace(r.URL.Path))
	if !strings.HasPrefix(p, "/api/v1/") {
		return ""
	}
	// Exempt core system, auth, payment, licensing, portal, and entitlement endpoints from feature gating.
	for _, exempt := range []string{
		"/api/v1/health",
		"/api/v1/auth",
		"/api/v1/entitlement",
		"/api/v1/admin",
		"/api/v1/license",
		"/api/v1/membership",
		"/api/v1/payment",
		"/api/v1/portal",
		"/api/v1/site",
		"/api/v1/site-admin",
		"/api/v1/webmaster",
	} {
		if matchRoutePrefix(p, exempt) {
			return ""
		}
	}

	prefixMap := []struct {
		prefix    string
		featureID string
	}{
		{"/api/v1/overseas-ranking", "overseas-drama-ranking"},
		{"/api/v1/yingce", "yingce-collab-canvas"},
		{"/api/v1/collab", "yingce-collab-canvas"},
		{"/api/v1/timeline", "huahua-edit"},
		{"/api/v1/editing/codex", "codex-edit"},
		{"/api/v1/editing/roughcut", "drama-roughcut"},
		{"/api/v1/editing/production", "production-workflow"},
		{"/api/v1/editing/series", "series-workflow"},
		{"/api/v1/editing/smart-mix", "smart-mix"},
		{"/api/v1/editing/jianying/batch", "jianying-batch"},
		{"/api/v1/editing/jianying/split", "jianying-draft-split"},
		{"/api/v1/editing/jianying/library", "jianying-draft-library"},
		{"/api/v1/editing/first-frame", "first-frame"},
		{"/api/v1/editing/border-detect", "video-border-detector"},
		{"/api/v1/editing/sequence-rename", "video-sequence-rename"},
		{"/api/v1/831/episode", "831-episode-download"},
		{"/api/v1/831/batch-analysis", "831-batch-analysis"},
		{"/api/v1/831/asset-upload", "831-asset-upload"},
		{"/api/v1/831/add-script", "831-add-script"},
		{"/api/v1/831/script-download", "831-script-download"},
		{"/api/v1/creation/combat-prompt", "combat-prompt"},
		{"/api/v1/creation/bgm", "bgm-recommender"},
		{"/api/v1/creation/manga", "ai-manga-assistant"},
		{"/api/v1/creation/cover", "cover-generator"},
		{"/api/v1/creation/tts", "tts-studio"},
		{"/api/v1/creation/copywriting", "copywriting"},
		{"/api/v1/creation/subtitle-removal", "subtitle-removal"},
		{"/api/v1/creation/audio", "audio-library"},
		{"/api/v1/skills/import-pro", "skill-hub-import-pro"},
		{"/api/v1/skills/browse", "skill-hub-browse"},
		{"/api/v1/studio/cost-ledger", "cost-ledger"},
		{"/api/v1/studio/nas", "nas-files"},
		{"/api/v1/chat", "team-chat"},
		{"/api/v1/ecosystem/pet", "desktop-pet"},
		{"/api/v1/pet-agent", "desktop-pet"},
		{"/api/v1/ecosystem/games", "entertainment-suite"},
	}

	for _, entry := range prefixMap {
		if matchRoutePrefix(p, entry.prefix) {
			return entry.featureID
		}
	}
	return ""
}

func matchRoutePrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// =============================================================================
// Public & User / Client HTTP Handlers
// =============================================================================

func (s *Service) handlePublicMatrix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}

	policy := s.GetPublicCatalogPolicy()

	// Optional public storefront filter parameters (?tier=..., ?group=..., ?standalone=true|false)
	q := r.URL.Query()
	tierFilter := UnlockTier(strings.TrimSpace(q.Get("tier")))
	groupFilter := strings.TrimSpace(q.Get("group"))
	standaloneRaw := strings.TrimSpace(q.Get("standalone"))
	hasStandaloneFilter := standaloneRaw != ""
	wantStandalone := parseBoolQuery(standaloneRaw)

	if tierFilter != "" || groupFilter != "" || hasStandaloneFilter {
		filtered := make([]PublicCatalogFeature, 0, len(policy.Items))
		for _, item := range policy.Items {
			if tierFilter != "" && item.UnlockTier != tierFilter {
				continue
			}
			if groupFilter != "" && item.Group != groupFilter {
				continue
			}
			if hasStandaloneFilter && item.StandaloneDownloadable != wantStandalone {
				continue
			}
			filtered = append(filtered, item)
		}
		policy.Items = filtered
	}

	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"summary":         policy.Summary,
		"totalFeatures":   policy.Summary.TotalFeatures,
		"freeCount":       policy.Summary.FreeCount,
		"trialCount":      policy.Summary.TrialCount,
		"paidCount":       policy.Summary.PaidCount,
		"standaloneCount": policy.Summary.StandaloneCount,
		"items":           policy.Items,
		"serverTime":      policy.ServerTime,
	})
}

func (s *Service) handleUserMatrix(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}

	userID, username, role, ok := resolveUserOrOptional(w, r, opts)
	if !ok {
		return
	}
	machineID := strings.TrimSpace(r.URL.Query().Get("machineId"))
	userState := resolveUserEntitlement(opts, r, userID, username, role, machineID)
	matrix := s.GetMatrixForUser(userState)

	// Optional client-side filter parameters (?tier=..., ?group=..., ?standalone=true|false)
	q := r.URL.Query()
	tierFilter := UnlockTier(strings.TrimSpace(q.Get("tier")))
	groupFilter := strings.TrimSpace(q.Get("group"))
	standaloneRaw := strings.TrimSpace(q.Get("standalone"))
	hasStandaloneFilter := standaloneRaw != ""
	wantStandalone := parseBoolQuery(standaloneRaw)

	if tierFilter != "" || groupFilter != "" || hasStandaloneFilter {
		filtered := make([]UserFeatureStatus, 0, len(matrix.Items))
		for _, item := range matrix.Items {
			if tierFilter != "" && item.UnlockTier != tierFilter {
				continue
			}
			if groupFilter != "" && item.Group != groupFilter {
				continue
			}
			if hasStandaloneFilter && item.StandaloneDownloadable != wantStandalone {
				continue
			}
			filtered = append(filtered, item)
		}
		matrix.Items = filtered
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"userId":         matrix.UserID,
		"machineId":      matrix.MachineID,
		"antiCrackLevel": matrix.AntiCrackLevel,
		"desktopPolicy":  matrix.DesktopPolicy,
		"summary":        matrix.Summary,
		"items":          matrix.Items,
		"serverTime":     matrix.ServerTime,
	})
}

func (s *Service) handleUserCheck(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}

	userID, username, role, ok := resolveUserOrOptional(w, r, opts)
	if !ok {
		return
	}

	var req struct {
		FeatureID string `json:"featureId"`
		MachineID string `json:"machineId"`
		Enforce   bool   `json:"enforce"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体 JSON 格式无效", nil))
		return
	}
	if strings.TrimSpace(req.FeatureID) == "" {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少 featureId 参数", nil))
		return
	}

	userState := resolveUserEntitlement(opts, r, userID, username, role, req.MachineID)
	decision := s.EvaluateAccess(AccessEvalRequest{
		FeatureID: req.FeatureID,
		User:      userState,
	})

	enforceHTTP := req.Enforce || parseBoolQuery(r.URL.Query().Get("enforce"))
	if !decision.Allowed && enforceHTTP {
		writeDecisionDenied(w, decision)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"allowed":  decision.Allowed,
		"decision": decision,
	})
}

func (s *Service) handleIssueSessionToken(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}

	userID, _, _, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}

	var req struct {
		MachineID string `json:"machineId"`
		Scope     string `json:"scope"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(r, &req)
	}
	machineID := firstNonEmpty(req.MachineID, r.Header.Get(HeaderMachineID))

	tok, err := s.IssueRollingSessionToken(userID, machineID, req.Scope)
	if err != nil {
		writeAnyErr(w, err)
		return
	}

	ApplyCloudProtectionHeaders(w, s.GetAntiCrackConfig(), true)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"sessionToken": tok,
	})
}

func (s *Service) handleCloudExec(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}

	acCfg := s.GetAntiCrackConfig()
	ApplyCloudProtectionHeaders(w, acCfg, true)

	userID, username, role, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}

	var req struct {
		AssetID      string            `json:"assetId"`
		FeatureID    string            `json:"featureId"`
		MachineID    string            `json:"machineId"`
		SessionToken string            `json:"sessionToken"`
		Nonce        string            `json:"nonce"`
		Params       map[string]string `json:"params"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体 JSON 格式无效", nil))
		return
	}

	machineID := firstNonEmpty(req.MachineID, r.Header.Get(HeaderMachineID))
	sessionToken := firstNonEmpty(req.SessionToken, r.Header.Get(HeaderSessionToken))
	nonce := firstNonEmpty(req.Nonce, r.Header.Get(HeaderSessionNonce))

	userState := resolveUserEntitlement(opts, r, userID, username, role, machineID)
	res, err := s.ExecuteCloudAsset(CloudExecRequest{
		AssetID:      req.AssetID,
		FeatureID:    req.FeatureID,
		MachineID:    machineID,
		SessionToken: sessionToken,
		Nonce:        nonce,
		ClientIP:     extractClientIP(r),
		Params:       req.Params,
		User:         userState,
	})
	if err != nil {
		writeAnyErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

// =============================================================================
// Admin-Only HTTP Handlers (Strict RequireAdmin 401/403)
// =============================================================================

func (s *Service) handleAdminRules(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		rules := s.ListFeatureRules()
		var freeCnt, trialCnt, paidCnt, cloudCnt, standaloneCnt int
		for _, rl := range rules {
			switch rl.UnlockTier {
			case TierFreeForever:
				freeCnt++
			case TierTrialThenPaid:
				trialCnt++
			case TierPaidOnly:
				paidCnt++
			}
			if rl.CloudCoreProtected {
				cloudCnt++
			}
			if rl.StandaloneDownloadable {
				standaloneCnt++
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"total": len(rules),
			"summary": map[string]int{
				"totalFeatures":      len(rules),
				"freeForeverCount":   freeCnt,
				"trialThenPaidCount": trialCnt,
				"paidOnlyCount":      paidCnt,
				"cloudCoreCount":     cloudCnt,
				"standaloneCount":    standaloneCnt,
			},
			"rules": rules,
		})

	case http.MethodPost, http.MethodPut:
		var body struct {
			ResetDefaults          bool                     `json:"resetDefaults"`
			Rules                  []FeatureRuleUpdateInput `json:"rules"`
			Items                  []FeatureRuleUpdateInput `json:"items"`
			FeatureID              string                   `json:"featureId"`
			UnlockTier             *UnlockTier              `json:"unlockTier"`
			CloudCoreProtected     *bool                    `json:"cloudCoreProtected"`
			AllowTrialOverride     *bool                    `json:"allowTrialOverride"`
			AllowCreditUnlock      *bool                    `json:"allowCreditUnlock"`
			TrialUsesOverride      *int                     `json:"trialUsesOverride"`
			RequiredMinPlan        *string                  `json:"requiredMinPlan"`
			StandaloneDownloadable *bool                    `json:"standaloneDownloadable"`
			DisplayPriceNote       *string                  `json:"displayPriceNote"`
			Enabled                *bool                    `json:"enabled"`
			Note                   *string                  `json:"note"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "权限规则请求体 JSON 格式无效", nil))
			return
		}
		actor := firstNonEmpty(adminName, "admin")

		if body.ResetDefaults {
			rules, err := s.AdminResetDefaultFeatureRules(actor)
			if err != nil {
				writeAnyErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":    true,
				"reset": true,
				"total": len(rules),
				"rules": rules,
			})
			return
		}

		batch := body.Rules
		if len(batch) == 0 {
			batch = body.Items
		}
		if len(batch) > 0 {
			updated, err := s.AdminBatchUpdateFeatureRules(batch, actor)
			if err != nil {
				writeAnyErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"updated": updated,
				"rules":   updated,
				"count":   len(updated),
			})
			return
		}

		updated, err := s.AdminUpdateFeatureRuleAdvanced(FeatureRuleUpdateInput{
			FeatureID:              body.FeatureID,
			UnlockTier:             body.UnlockTier,
			CloudCoreProtected:     body.CloudCoreProtected,
			AllowTrialOverride:     body.AllowTrialOverride,
			AllowCreditUnlock:      body.AllowCreditUnlock,
			TrialUsesOverride:      body.TrialUsesOverride,
			RequiredMinPlan:        body.RequiredMinPlan,
			StandaloneDownloadable: body.StandaloneDownloadable,
			DisplayPriceNote:       body.DisplayPriceNote,
			Enabled:                body.Enabled,
			Note:                   body.Note,
			UpdatedBy:              actor,
		})
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"rule": updated,
		})

	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST/PUT 请求", nil))
	}
}

func (s *Service) handleAdminRulesBatch(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.Header().Set("Allow", "POST, PUT")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST/PUT 请求", nil))
		return
	}
	if r.Body == nil {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量权限规则请求体不能为空", nil))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxHTTPJSONBodyBytes))
	if err != nil {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "读取批量权限规则请求体失败", nil))
		return
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量权限规则请求体不能为空", nil))
		return
	}

	var inputs []FeatureRuleUpdateInput
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &inputs); err != nil {
			writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量权限规则数组 JSON 格式无效", nil))
			return
		}
	} else {
		var wrapper struct {
			Rules   []FeatureRuleUpdateInput `json:"rules"`
			Items   []FeatureRuleUpdateInput `json:"items"`
			Updates []FeatureRuleUpdateInput `json:"updates"`
		}
		if err := json.Unmarshal([]byte(trimmed), &wrapper); err != nil {
			writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "批量权限规则 JSON 格式无效", nil))
			return
		}
		switch {
		case len(wrapper.Rules) > 0:
			inputs = wrapper.Rules
		case len(wrapper.Items) > 0:
			inputs = wrapper.Items
		case len(wrapper.Updates) > 0:
			inputs = wrapper.Updates
		}
	}

	actor := firstNonEmpty(adminName, "admin")
	updated, err := s.AdminBatchUpdateFeatureRules(inputs, actor)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"updated": updated,
		"rules":   updated,
		"count":   len(updated),
	})
}

func (s *Service) handleAdminAntiCrackConfig(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg := s.GetAntiCrackConfig()
		alerts := s.ListRiskAlerts(50)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"config":     cfg,
			"riskAlerts": alerts,
			"alertCount": len(alerts),
		})

	case http.MethodPost, http.MethodPut:
		var in AntiCrackConfigUpdateInput
		if err := decodeJSONBody(r, &in); err != nil {
			writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "防破解配置 JSON 格式无效", nil))
			return
		}
		in.UpdatedBy = firstNonEmpty(adminName, "admin")
		cfg, err := s.UpdateAntiCrackConfig(in)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})

	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST/PUT 请求", nil))
	}
}

func (s *Service) handleAdminVault(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}

	ApplyCloudProtectionHeaders(w, s.GetAntiCrackConfig(), true)

	switch r.Method {
	case http.MethodGet:
		items := s.ListVaultAssets()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"total":  len(items),
			"assets": items,
		})

	case http.MethodPost, http.MethodPut:
		var in UpsertVaultAssetInput
		if err := decodeJSONBody(r, &in); err != nil {
			writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "云端核心资产 JSON 格式无效", nil))
			return
		}
		in.UpdatedBy = firstNonEmpty(adminName, "admin")
		meta, err := s.AdminUpsertVaultAsset(in)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"asset": meta,
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" && r.Body != nil {
			var body struct {
				ID      string `json:"id"`
				AssetID string `json:"assetId"`
			}
			_ = decodeJSONBody(r, &body)
			id = firstNonEmpty(body.ID, body.AssetID)
		}
		if err := s.AdminDeleteVaultAsset(id); err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"deletedId": id,
		})

	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST/PUT/DELETE 请求", nil))
	}
}

func (s *Service) handleAdminTraceWatermark(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeDomainErr(w, newDomainError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}

	var req struct {
		Text       string `json:"text"`
		LeakedText string `json:"leakedText"`
		Content    string `json:"content"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "溯源检测请求 JSON 格式无效", nil))
		return
	}
	raw := req.Text
	if raw == "" {
		raw = req.LeakedText
	}
	if raw == "" {
		raw = req.Content
	}
	if raw == "" {
		writeDomainErr(w, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "请粘贴疑似外泄文本（text）进行零宽水印溯源检测", nil))
		return
	}

	wm := s.TraceWatermark(raw)
	stripped := StripInvisibleWatermark(raw)
	if len([]rune(stripped)) > 160 {
		stripped = string([]rune(stripped)[:160]) + "..."
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"watermark":       wm,
		"strippedPreview": stripped,
		"tracedAt":        s.now().UTC().Format(time.RFC3339),
	})
}

// =============================================================================
// Auth, Admin RBAC & HTTP Helpers
// =============================================================================

type statusTrackingWriter struct {
	http.ResponseWriter
	written bool
}

func (tw *statusTrackingWriter) WriteHeader(code int) {
	tw.written = true
	tw.ResponseWriter.WriteHeader(code)
}

func (tw *statusTrackingWriter) Write(p []byte) (int, error) {
	tw.written = true
	return tw.ResponseWriter.Write(p)
}

func enforceAuth(w http.ResponseWriter, r *http.Request, opts RouteOptions) (userID, username, role string, ok bool) {
	if opts.RequireAuth == nil {
		writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "用户认证未配置，请先登录", nil))
		return "", "", "", false
	}
	tw := &statusTrackingWriter{ResponseWriter: w}
	uid, uname, rl, allowed := opts.RequireAuth(tw, r)
	if !allowed {
		if !tw.written {
			writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "未登录或登录凭证无效", nil))
		}
		return "", "", "", false
	}
	return uid, uname, rl, true
}

func resolveUserOrOptional(w http.ResponseWriter, r *http.Request, opts RouteOptions) (userID, username, role string, ok bool) {
	if opts.OptionalAuth != nil {
		if uid, uname, rl, loggedIn := opts.OptionalAuth(r); loggedIn {
			return uid, uname, rl, true
		}
		return "", "", "", true
	}
	if opts.RequireAuth != nil {
		return enforceAuth(w, r, opts)
	}
	return "", "", "", true
}

func enforceAdmin(w http.ResponseWriter, r *http.Request, opts RouteOptions) (userID, username string, ok bool) {
	if opts.RequireAdmin != nil {
		tw := &statusTrackingWriter{ResponseWriter: w}
		uid, uname, allowed := opts.RequireAdmin(tw, r)
		if !allowed {
			if !tw.written {
				if opts.OptionalAuth != nil {
					if _, _, role, loggedIn := opts.OptionalAuth(r); loggedIn && !strings.EqualFold(strings.TrimSpace(role), "admin") {
						writeDomainErr(w, newDomainError(http.StatusForbidden, ErrCodeForbidden, "权限不足：仅管理员可执行此操作", nil))
						return "", "", false
					}
				}
				writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "需要管理员登录鉴权", nil))
			}
			return "", "", false
		}
		return uid, uname, true
	}

	if opts.RequireAuth != nil {
		tw := &statusTrackingWriter{ResponseWriter: w}
		uid, uname, role, allowed := opts.RequireAuth(tw, r)
		if !allowed {
			if !tw.written {
				writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "未登录或访问令牌无效", nil))
			}
			return "", "", false
		}
		if !strings.EqualFold(strings.TrimSpace(role), "admin") {
			writeDomainErr(w, newDomainError(http.StatusForbidden, ErrCodeForbidden, "权限不足：仅平台管理员可访问该管理接口", nil))
			return "", "", false
		}
		return uid, uname, true
	}

	writeDomainErr(w, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "管理员认证未配置，拒绝访问", nil))
	return "", "", false
}

func resolveUserEntitlement(opts RouteOptions, r *http.Request, userID, username, role, reqMachineID string) UserEntitlementState {
	if opts.ResolveUserState != nil {
		st := opts.ResolveUserState(r, userID, username, role)
		if st.UserID == "" {
			st.UserID = userID
		}
		if st.Username == "" {
			st.Username = username
		}
		if st.Role == "" {
			st.Role = role
		}
		if st.MachineID == "" {
			st.MachineID = firstNonEmpty(reqMachineID, r.Header.Get(HeaderMachineID))
		}
		return st
	}

	// Safe default when ResolveUserState is not wired: non-admin user has zero paid entitlements.
	return UserEntitlementState{
		UserID:    userID,
		Username:  username,
		Role:      role,
		IsAdmin:   strings.EqualFold(strings.TrimSpace(role), "admin"),
		MachineID: firstNonEmpty(reqMachineID, r.Header.Get(HeaderMachineID)),
	}
}

func isRawAssetExportAttempt(r *http.Request) bool {
	if r == nil {
		return false
	}
	q := r.URL.Query()
	for _, k := range []string{"rawTemplate", "exportRawAsset", "downloadCoreAsset", "dumpVault"} {
		if parseBoolQuery(q.Get(k)) {
			return true
		}
	}
	p := strings.ToLower(r.URL.Path)
	return strings.Contains(p, "/raw-template") || strings.Contains(p, "/export-core-asset")
}

func decodeJSONBody(r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return errors.New("empty request body")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxHTTPJSONBodyBytes))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeDecisionDenied(w http.ResponseWriter, d AccessDecision) {
	status := d.HTTPStatus
	if status == 0 {
		status = http.StatusPaymentRequired
	}
	writeJSON(w, status, map[string]any{
		"ok":          false,
		"allowed":     false,
		"errorCode":   d.ReasonCode,
		"code":        d.ReasonCode,
		"reasonCode":  d.ReasonCode,
		"error":       d.UpgradeHint,
		"upgradeHint": d.UpgradeHint,
		"decision":    d,
	})
}

func writeDomainErr(w http.ResponseWriter, err *DomainError) {
	if err == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":        false,
			"errorCode": ErrCodeInternal,
			"code":      ErrCodeInternal,
			"error":     "未知内部错误",
		})
		return
	}
	status := err.HTTPStatus
	if status == 0 {
		status = http.StatusBadRequest
	}
	if status == http.StatusTooManyRequests {
		if detailsMap, ok := err.Details.(map[string]any); ok {
			if retrySec, ok2 := detailsMap["retryAfterSeconds"].(int); ok2 && retrySec > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retrySec))
			}
		}
	}
	body := map[string]any{
		"ok":         false,
		"errorCode":  err.ErrorCode,
		"code":       err.ErrorCode,
		"reasonCode": err.ErrorCode,
		"error":      err.Message,
	}
	if err.Details != nil {
		body["details"] = err.Details
	}
	writeJSON(w, status, body)
}

func writeAnyErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var domErr *DomainError
	if errors.As(err, &domErr) {
		writeDomainErr(w, domErr)
		return
	}
	writeDomainErr(w, newDomainError(http.StatusInternalServerError, ErrCodeInternal, err.Error(), nil))
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return "127.0.0.1"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if first := strings.TrimSpace(parts[0]); first != "" {
			return stripHostPort(first)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return stripHostPort(xri)
	}
	return stripHostPort(r.RemoteAddr)
}

func stripHostPort(raw string) string {
	s := strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func parseBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
