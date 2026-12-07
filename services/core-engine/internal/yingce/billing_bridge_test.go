package yingce

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestYingceBillingBridgeEndpoints(t *testing.T) {
	mem, err := membership.NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("membership init: %v", err)
	}
	mem.EnsureUserAccount("u_yc", "画布创作者")

	bridge := NewBillingBridge(mem)
	mux := http.NewServeMux()
	bridge.RegisterRoutes(mux, func(r *http.Request) (string, string, string, bool) {
		return "u_yc", "画布创作者", "member", true
	})

	// 1. Status check
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/yingce/billing/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status returned %d", rec.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["bridgeReady"] != true || st["billingProtocol"] != "huahua-yingce-billing-v1" {
		t.Fatalf("unexpected billing status: %+v", st)
	}

	// 2. Precheck (pass-through when enforceBilling=false)
	body, _ := json.Marshal(map[string]any{"action": "image_gen", "model": "seedream-4", "estimatedUnits": 10})
	recPre := httptest.NewRecorder()
	mux.ServeHTTP(recPre, httptest.NewRequest(http.MethodPost, "/api/v1/yingce/billing/precheck", bytes.NewReader(body)))
	if recPre.Code != http.StatusOK {
		t.Fatalf("precheck returned %d", recPre.Code)
	}
	var pre map[string]any
	_ = json.Unmarshal(recPre.Body.Bytes(), &pre)
	if pre["allowed"] != true || pre["reservationId"] == "" {
		t.Fatalf("unexpected precheck: %+v", pre)
	}

	// 3. Settle
	settleBody, _ := json.Marshal(map[string]any{"reservationId": pre["reservationId"], "usedUnits": 10})
	recSet := httptest.NewRecorder()
	mux.ServeHTTP(recSet, httptest.NewRequest(http.MethodPost, "/api/v1/yingce/billing/settle", bytes.NewReader(settleBody)))
	if recSet.Code != http.StatusOK {
		t.Fatalf("settle returned %d", recSet.Code)
	}
}
