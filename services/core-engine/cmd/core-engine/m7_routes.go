package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

const s2sVerifiedCtxKey ctxKey = 2

func isS2SVerified(r *http.Request) bool {
	v, ok := r.Context().Value(s2sVerifiedCtxKey).(bool)
	return ok && v
}

func writeLicenseErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var le *licensing.LicenseError
	if errors.As(err, &le) && le != nil {
		status := le.HTTPStatus
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{
			"ok":            false,
			"error":         le.Message,
			"errorCode":     le.ErrorCode,
			"code":          le.ErrorCode,
			"machineId":     le.MachineID,
			"freeTotal":     le.FreeTotal,
			"freeUsed":      le.FreeUsed,
			"freeRemaining": le.FreeRemaining,
		})
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

// enforceFeatureAccessGate runs CheckAndConsumeAccess before controlled tool execution.
func enforceFeatureAccessGate(w http.ResponseWriter, r *http.Request, licEng *licensing.Engine, userID, featureID string) (*licensing.ConsumeResult, bool) {
	if licEng == nil {
		return nil, true
	}
	p := currentPrincipal(r)
	isAdmin := p != nil && p.Role == auth.RoleAdmin && p.ID != "local-admin"
	if userID == "" && p != nil {
		userID = p.ID
	}
	if userID == "" {
		userID = "local-admin"
	}

	machineID, err := licEng.ResolveRequestMachineID(r, "")
	if err != nil {
		writeLicenseErr(w, err)
		return nil, false
	}

	// Business execution endpoints NEVER accept reusable client IdempotencyKey headers to skip per-invocation billing!
	res, err := licEng.CheckAndConsumeAccess(r.Context(), licensing.ConsumeInput{
		MachineID:      machineID,
		UserID:         userID,
		IsAdmin:        isAdmin,
		FeatureID:      featureID,
		IdempotencyKey: "",
		LicenseCode:    strings.TrimSpace(r.Header.Get(licensing.HeaderLicenseCode)),
		ClientIP:       licensing.ExtractClientIP(r),
	}, false)
	if err != nil {
		writeLicenseErr(w, err)
		return nil, false
	}
	return res, true
}

func finishFeatureAccessGate(licEng *licensing.Engine, receipt *licensing.ConsumeResult, execErr error) {
	if licEng == nil || receipt == nil {
		return
	}
	if execErr != nil {
		licEng.RefundConsumption(receipt)
		return
	}
	licEng.CommitConsumption(receipt)
}

type hmacBufferedResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newHMACBufferedResponseWriter() *hmacBufferedResponseWriter {
	return &hmacBufferedResponseWriter{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (rw *hmacBufferedResponseWriter) Header() http.Header {
	return rw.header
}

func (rw *hmacBufferedResponseWriter) WriteHeader(statusCode int) {
	rw.status = statusCode
}

func (rw *hmacBufferedResponseWriter) Write(b []byte) (int, error) {
	return rw.buf.Write(b)
}

func isS2SEligibleRoute(path string) bool {
	if path == "/api/v1/auth/external-login" {
		return true
	}
	return strings.HasPrefix(path, "/api/v1/license/")
}

// s2sSignatureMiddleware verifies inbound X-Huahua-App-Id / X-Huahua-Signature requests and
// signs responses with HMAC-SHA256 so core-engine --mode server is a 100% standard reference server.
func s2sSignatureMiddleware(licEng *licensing.Engine, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if licEng == nil || strings.TrimSpace(r.Header.Get(licensing.HeaderAppID)) == "" || !isS2SEligibleRoute(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取签名请求体失败")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		_, appSecret, verifyErr := licEng.Remote().VerifyInboundSignedRequest(r, bodyBytes)
		if verifyErr != nil {
			writeLicenseErr(w, verifyErr)
			return
		}

		recWriter := newHMACBufferedResponseWriter()
		ctx := context.WithValue(r.Context(), s2sVerifiedCtxKey, true)
		next.ServeHTTP(recWriter, r.WithContext(ctx))

		reqNonce := strings.TrimSpace(r.Header.Get(licensing.HeaderNonce))
		respBytes := recWriter.buf.Bytes()
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		respNonce := licensing.RandomNonceHex()
		canonPath := licensing.CanonicalRequestPath(r.URL)
		respSig := licensing.SignResponseHMAC(appSecret, recWriter.status, canonPath, reqNonce, ts, respNonce, respBytes)

		for k, vals := range recWriter.header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set(licensing.HeaderTimestamp, ts)
		w.Header().Set(licensing.HeaderNonce, respNonce)
		w.Header().Set(licensing.HeaderSignature, respSig)
		w.WriteHeader(recWriter.status)
		_, _ = w.Write(respBytes)
	})
}

func registerM7Routes(
	mux *http.ServeMux,
	mode string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	licEng *licensing.Engine,
	siteAdminSvc *siteadmin.Service, needsEmail func(string) bool,
) {
	// 1. POST /api/v1/license/handshake
	mux.HandleFunc("/api/v1/license/handshake", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.HandshakeInput
		_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req)

		var err error
		if isS2SVerified(r) && strings.TrimSpace(req.MachineID) != "" {
			norm, ok := licensing.ValidateMachineID(req.MachineID)
			if !ok {
				writeLicenseErr(w, &licensing.LicenseError{
					HTTPStatus: http.StatusBadRequest,
					ErrorCode:  licensing.ErrCodeInvalidMachineID,
					Message:    "设备机器码格式不合法",
				})
				return
			}
			req.MachineID = norm
		} else {
			req.MachineID, err = licEng.ResolveRequestMachineID(r, req.MachineID)
			if err != nil {
				writeLicenseErr(w, err)
				return
			}
		}

		if req.UserID == "" {
			req.UserID = resolveUserID(r, "", mode)
		}
		if mode == "local" && req.FingerprintHash == "" {
			host := licEng.HostIdentity()
			req.FingerprintHash = host.FingerprintHash
			if req.OSInfo == "" {
				req.OSInfo = host.OSInfo
			}
			if req.DeviceLabel == "" {
				req.DeviceLabel = host.DeviceLabel
			}
		}
		req.ClientIP = licensing.ExtractClientIP(r)

		res, err := licEng.Handshake(r.Context(), req)
		if err != nil {
			writeLicenseErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 2. POST /api/v1/auth/external-login (Public + S2S supported)
	mux.HandleFunc("/api/v1/auth/external-login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.ExternalLoginInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "登录请求 JSON 格式无效")
			return
		}
		var machineID string
		var err error
		if isS2SVerified(r) && strings.TrimSpace(req.MachineID) != "" {
			norm, ok := licensing.ValidateMachineID(req.MachineID)
			if !ok {
				writeLicenseErr(w, &licensing.LicenseError{
					HTTPStatus: http.StatusBadRequest,
					ErrorCode:  licensing.ErrCodeInvalidMachineID,
					Message:    "设备机器码格式不合法",
				})
				return
			}
			machineID = norm
		} else {
			machineID, err = licEng.ResolveRequestMachineID(r, req.MachineID)
			if err != nil {
				writeLicenseErr(w, err)
				return
			}
		}
		req.MachineID = machineID
		req.ClientIP = licensing.ExtractClientIP(r)

		// If configured to delegate to external account server (and not handling an S2S call itself)
		adpMode := licEng.Remote().Mode()
		if !isS2SVerified(r) && (adpMode == licensing.AdapterModeRemote || adpMode == licensing.AdapterModeHybrid) {
			extRes, rErr := licEng.Remote().RemoteExternalLogin(r.Context(), req)
			if rErr == nil {
				u, token, syncErr := authSvc.SyncExternalUserAndIssueToken(extRes.UserID, extRes.Username, extRes.DisplayName, auth.Role(extRes.Role))
				if syncErr != nil {
					writeErr(w, http.StatusForbidden, syncErr.Error())
					return
				}
				memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":            true,
					"user":          u,
					"userId":        u.ID,
					"username":      u.Username,
					"displayName":   u.DisplayName,
					"role":          u.Role,
					"token":         token,
					"mode":          mode,
					"machineId":     machineID,
					"licenseStatus": extRes.LicenseStatus,
				})
				return
			}
			if adpMode == licensing.AdapterModeRemote {
				writeLicenseErr(w, rErr)
				return
			}
			var le *licensing.LicenseError
			if errors.As(rErr, &le) {
				writeLicenseErr(w, rErr)
				return
			}
			// Network transport failure in hybrid_fallback -> fallback to builtin login below
		}

		user, token, lErr := authSvc.LoginWithIP(req.Username, req.Password, req.ClientIP)
		if lErr != nil {
			if siteAdminSvc != nil {
				_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
					Username:      req.Username,
					Method:        siteadmin.LoginMethodPassword,
					ClientSurface: siteadmin.SurfaceDesktopApp,
					IP:            req.ClientIP,
					UserAgent:     r.UserAgent(),
					MachineID:     machineID,
					Success:       false,
					FailureReason: lErr.Error(),
				})
			}
			writeErr(w, auth.HTTPStatusFromError(lErr), lErr.Error())
			return
		}
		if user.Role != auth.RoleAdmin && needsEmail(user.ID) {
			writeErr(w, 403, "请先在官网使用原账号补绑邮箱")
			return
		}
		if bErr := licEng.ValidateAndBindAccountMachine(user.ID, user.Username, machineID, user.Role == auth.RoleAdmin, req.ClientIP); bErr != nil {
			if siteAdminSvc != nil {
				_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
					UserID:        user.ID,
					Username:      user.Username,
					Method:        siteadmin.LoginMethodPassword,
					ClientSurface: siteadmin.SurfaceDesktopApp,
					IP:            req.ClientIP,
					UserAgent:     r.UserAgent(),
					MachineID:     machineID,
					Success:       false,
					FailureReason: bErr.Error(),
				})
			}
			writeLicenseErr(w, bErr)
			return
		}
		if siteAdminSvc != nil {
			_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
				UserID:        user.ID,
				Username:      user.Username,
				Method:        siteadmin.LoginMethodPassword,
				ClientSurface: siteadmin.SurfaceDesktopApp,
				IP:            req.ClientIP,
				UserAgent:     r.UserAgent(),
				MachineID:     machineID,
				Success:       true,
			})
		}
		if mode == "server" {
			// 一次只允许一台主机在线：在新主机登录会让旧主机的登录态失效
			if fresh, _, cErr := authSvc.ClaimSingleDeviceSession(user.ID, machineID, token); cErr == nil {
				token = fresh
			}
		}
		memberEngine.EnsureUserAccount(user.ID, user.DisplayName)
		st, _ := licEng.GetStatus(r.Context(), machineID, user.ID, req.ClientIP)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"user":          user,
			"userId":        user.ID,
			"username":      user.Username,
			"displayName":   user.DisplayName,
			"role":          user.Role,
			"token":         token,
			"mode":          mode,
			"machineId":     machineID,
			"licenseStatus": st,
		})
	})

	// 3. POST /api/v1/license/activate
	mux.HandleFunc("/api/v1/license/activate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.ActivateInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "激活请求参数格式无效")
			return
		}
		var err error
		if isS2SVerified(r) && strings.TrimSpace(req.MachineID) != "" {
			norm, ok := licensing.ValidateMachineID(req.MachineID)
			if !ok {
				writeLicenseErr(w, &licensing.LicenseError{
					HTTPStatus: http.StatusBadRequest,
					ErrorCode:  licensing.ErrCodeInvalidMachineID,
					Message:    "设备机器码格式不合法",
				})
				return
			}
			req.MachineID = norm
		} else {
			req.MachineID, err = licEng.ResolveRequestMachineID(r, req.MachineID)
			if err != nil {
				writeLicenseErr(w, err)
				return
			}
		}
		if req.UserID == "" || (!isS2SVerified(r) && mode == "server") {
			req.UserID = resolveUserID(r, req.UserID, mode)
		}
		req.ClientIP = licensing.ExtractClientIP(r)

		res, err := licEng.Activate(r.Context(), req)
		if err != nil {
			writeLicenseErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 4. POST /api/v1/license/consume
	mux.HandleFunc("/api/v1/license/consume", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.ConsumeInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "核销请求 JSON 格式无效")
			return
		}
		var err error
		if isS2SVerified(r) && strings.TrimSpace(req.MachineID) != "" {
			norm, ok := licensing.ValidateMachineID(req.MachineID)
			if !ok {
				writeLicenseErr(w, &licensing.LicenseError{
					HTTPStatus: http.StatusBadRequest,
					ErrorCode:  licensing.ErrCodeInvalidMachineID,
					Message:    "设备机器码格式不合法",
				})
				return
			}
			req.MachineID = norm
		} else {
			req.MachineID, err = licEng.ResolveRequestMachineID(r, req.MachineID)
			if err != nil {
				writeLicenseErr(w, err)
				return
			}
		}

		p := currentPrincipal(r)
		if !isS2SVerified(r) {
			req.UserID = resolveUserID(r, req.UserID, mode)
			req.IsAdmin = p != nil && p.Role == auth.RoleAdmin && p.ID != "local-admin"
		}
		if req.LicenseCode == "" {
			req.LicenseCode = strings.TrimSpace(r.Header.Get(licensing.HeaderLicenseCode))
		}
		req.ClientIP = licensing.ExtractClientIP(r)

		res, err := licEng.CheckAndConsumeAccess(r.Context(), req, true)
		if err != nil {
			writeLicenseErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 5. GET /api/v1/license/status
	mux.HandleFunc("/api/v1/license/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		var machineID string
		var err error
		qMach := strings.TrimSpace(r.URL.Query().Get("machineId"))
		if isS2SVerified(r) && qMach != "" {
			norm, ok := licensing.ValidateMachineID(qMach)
			if !ok {
				writeLicenseErr(w, &licensing.LicenseError{
					HTTPStatus: http.StatusBadRequest,
					ErrorCode:  licensing.ErrCodeInvalidMachineID,
					Message:    "设备机器码格式不合法",
				})
				return
			}
			machineID = norm
		} else {
			machineID, err = licEng.ResolveRequestMachineID(r, qMach)
			if err != nil {
				writeLicenseErr(w, err)
				return
			}
		}
		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		st, err := licEng.GetStatus(r.Context(), machineID, userID, licensing.ExtractClientIP(r))
		if err != nil {
			writeLicenseErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	// 6. Admin Endpoints (strictly requireAdmin)
	mux.HandleFunc("/api/v1/admin/licenses/generate", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.GenerateCodesInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批量制码参数格式无效")
			return
		}
		codes, items, err := licEng.GenerateLicenses(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"codes": codes,
			"items": items,
		})
	})

	mux.HandleFunc("/api/v1/admin/licenses/list", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		licenses, machines, bindings, logs, policy := licEng.ListAdminOverview()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"licenses":        licenses,
			"machines":        machines,
			"accountBindings": bindings,
			"usageLogs":       logs,
			"policy":          policy,
		})
	})

	mux.HandleFunc("/api/v1/admin/licenses/unbind", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.UnbindInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "解绑参数格式无效")
			return
		}
		if req.UserID == "" && strings.TrimSpace(req.Username) != "" {
			if u, ok := authSvc.FindUser(req.Username); ok {
				req.UserID = u.ID
			}
		} else if req.UserID != "" {
			if u, ok := authSvc.FindUser(req.UserID); ok {
				req.UserID = u.ID
			}
		}
		lic, bind, err := licEng.Unbind(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"license":        lic,
			"accountBinding": bind,
		})
	})

	mux.HandleFunc("/api/v1/admin/licenses/machine-quota", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req licensing.MachineQuotaUpdateInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "设备配额修改参数无效")
			return
		}
		mach, policy, err := licEng.UpdateMachineQuota(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"machine": mach,
			"policy":  policy,
		})
	})

	mux.HandleFunc("/api/v1/admin/account-server/config", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method == http.MethodPost {
			var req licensing.SaveAccountServerConfigInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "外部账号服配置 JSON 无效")
				return
			}
			view, err := licEng.Remote().SaveConfig(req)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"config": view,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": licEng.Remote().PublicView(),
		})
	})

	mux.HandleFunc("/api/v1/admin/account-server/test", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var draft licensing.SaveAccountServerConfigInput
		_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&draft)
		out, err := licEng.Remote().TestConnection(r.Context(), &draft, licEng.HostIdentity())
		if err != nil {
			writeLicenseErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
}
