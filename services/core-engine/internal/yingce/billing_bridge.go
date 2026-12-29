package yingce

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// UsageObserver receives settled Yingce usage events so Team Mode can attribute RMB cost per member.
type UsageObserver func(r *http.Request, userID, action, model, taskID string, usedUnits int64)

// BillingBridge reserves the unified payment/points metering interface between
// Yingce Infinite Canvas (影策无限画布) and Huahua Toolbox's membership/wallet system.
// By default (HUAHUA_YINGCE_BILLING_ENFORCE != "true"), precheck runs in pass-through
// preview mode so all Yingce features remain unlocked while preserving full billing wiring.
type BillingBridge struct {
	mu            sync.RWMutex
	membership    *membership.Engine
	enforce       bool
	usageObserver UsageObserver
}

func NewBillingBridge(mem *membership.Engine) *BillingBridge {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_BILLING_ENFORCE")))
	enforce := env == "1" || env == "true" || env == "yes"
	return &BillingBridge{
		membership: mem,
		enforce:    enforce,
	}
}

// SetUsageObserver registers an optional observer invoked on /api/v1/yingce/billing/settle.
func (b *BillingBridge) SetUsageObserver(fn UsageObserver) {
	b.mu.Lock()
	b.usageObserver = fn
	b.mu.Unlock()
}

// enforcing：站长关掉积分收费时，预检也不拦（HC-28）。
func (b *BillingBridge) enforcing() bool {
	return b.enforce && (b.membership == nil || !b.membership.FirstMonthFreeNoPoints())
}

func (b *BillingBridge) RegisterRoutes(mux *http.ServeMux, resolveUser func(r *http.Request) (userID, username, role string, ok bool)) {
	if mux == nil {
		return
	}
	writeJSON := func(w http.ResponseWriter, code int, payload any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(payload)
	}

	// GET /api/v1/yingce/billing/status — returns wallet summary & whether billing enforcement is active
	mux.HandleFunc("/api/v1/yingce/billing/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		uid, uname, role, _ := resolveUser(r)
		var balancePoints int64
		planName := "全功能开放体验期"
		if b.membership != nil && uid != "" {
			if st, _, _, _ := b.membership.GetState(uid); st != nil {
				balancePoints = st.TotalAvailableMicros() / membership.MicrocreditScale
				if st.CurrentTier != "" {
					planName = string(st.CurrentTier)
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"bridgeReady":     true,
			"enforceBilling":  b.enforcing(),
			"userId":          uid,
			"username":        uname,
			"role":            role,
			"planName":        planName,
			"balancePoints":   balancePoints,
			"checkoutPortal":  "/portal#pay",
			"billingProtocol": "huahua-yingce-billing-v1",
			"checkedAt":       time.Now().Format(time.RFC3339),
		})
	})

	// POST /api/v1/yingce/billing/precheck — called by Yingce before invoking image/video/model generation
	mux.HandleFunc("/api/v1/yingce/billing/precheck", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		uid, _, _, _ := resolveUser(r)
		var req struct {
			Action         string `json:"action"` // image_gen | video_gen | llm_chat | storyboard
			Model          string `json:"model"`
			EstimatedUnits int64  `json:"estimatedUnits"`
			TaskID         string `json:"taskId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var balancePoints int64
		if b.membership != nil && uid != "" {
			if st, _, _, _ := b.membership.GetState(uid); st != nil {
				balancePoints = st.TotalAvailableMicros() / membership.MicrocreditScale
			}
		}

		allowed := true
		reason := "当前处于全功能开放阶段，已通过画布计费预检（支付口子已联动预留）"
		if b.enforcing() && req.EstimatedUnits > 0 && balancePoints < req.EstimatedUnits {
			allowed = false
			reason = "花花积分余额不足，请前往统一收银台充值后继续生成"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"allowed":        allowed,
			"enforceBilling": b.enforcing(),
			"balancePoints":  balancePoints,
			"estimatedUnits": req.EstimatedUnits,
			"reservationId":  "yc_res_" + strings.ReplaceAll(time.Now().Format("20060102150405.000"), ".", ""),
			"reason":         reason,
			"checkoutUrl":    "/portal#pay",
		})
	})

	// POST /api/v1/yingce/billing/settle — records actual usage after Yingce task completes
	mux.HandleFunc("/api/v1/yingce/billing/settle", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		uid, _, _, _ := resolveUser(r)
		var req struct {
			ReservationID string `json:"reservationId"`
			TaskID        string `json:"taskId"`
			Action        string `json:"action"`
			Model         string `json:"model"`
			UsedUnits     int64  `json:"usedUnits"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		b.mu.RLock()
		obs := b.usageObserver
		b.mu.RUnlock()
		if obs != nil {
			refTask := strings.TrimSpace(req.TaskID)
			if refTask == "" {
				refTask = strings.TrimSpace(req.ReservationID)
			}
			obs(r, uid, req.Action, req.Model, refTask, req.UsedUnits)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"settled":        true,
			"chargedUnits":   func() int64 { if b.enforcing() { return req.UsedUnits }; return 0 }(),
			"enforceBilling": b.enforcing(),
			"reservationId":  req.ReservationID,
			"settledAt":      time.Now().Format(time.RFC3339),
		})
	})

	// POST /api/v1/yingce/billing/refund — refunds reservation if Yingce generation fails
	mux.HandleFunc("/api/v1/yingce/billing/refund", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			ReservationID string `json:"reservationId"`
			Reason        string `json:"reason"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"refunded":      true,
			"reservationId": req.ReservationID,
			"refundedAt":    time.Now().Format(time.RFC3339),
		})
	})
}
