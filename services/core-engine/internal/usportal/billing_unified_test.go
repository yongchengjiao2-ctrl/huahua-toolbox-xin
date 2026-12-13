package usportal

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func doJSONReq(t *testing.T, mux *http.ServeMux, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestUnifiedBillingStatementAndBonusAdmin(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. Login as bootstrap admin
	loginRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/auth/login", "", map[string]any{
		"account":  "rootadmin",
		"password": "AdminPass#2026",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var adminLogin struct {
		AccessToken string `json:"accessToken"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &adminLogin)
	if adminLogin.AccessToken == "" {
		t.Fatalf("missing admin access token")
	}

	// 2. Admin updates catalog: pack_98 -> ¥88 + ¥25 bonusFen, welcomePoints=120, welcomeBonusFen=500 (¥5)
	welcomePts := int64(120)
	welcomeGift := int64(500)
	updRec := doJSONReq(t, h.mux, http.MethodPut, "/api/v1/portal/admin/membership/catalog", adminLogin.AccessToken, map[string]any{
		"welcomePoints":   welcomePts,
		"welcomeBonusFen": welcomeGift,
		"products": []map[string]any{
			{
				"id":          "pack_98",
				"name":        "98元特惠能量包",
				"kind":        "topup",
				"amountFen":   8800,
				"points":      1100,
				"bonusPoints": 220,
				"bonusFen":    2500,
				"badge":       "加赠 ¥25",
				"enabled":     true,
			},
		},
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("admin update catalog failed: %d %s", updRec.Code, updRec.Body.String())
	}

	// 3. Public catalog immediately reflects updated pricing, bonusFen, and welcome gift
	catRec := doJSONReq(t, h.mux, http.MethodGet, "/api/v1/portal/pay/catalog", "", nil)
	if catRec.Code != http.StatusOK {
		t.Fatalf("public catalog failed: %d", catRec.Code)
	}
	var catResp struct {
		WelcomePoints   int64 `json:"welcomePoints"`
		WelcomeBonusFen int64 `json:"welcomeBonusFen"`
		Products        []struct {
			ID          string `json:"id"`
			AmountFen   int64  `json:"amountFen"`
			BonusPoints int64  `json:"bonusPoints"`
			BonusFen    int64  `json:"bonusFen"`
		} `json:"products"`
	}
	_ = json.Unmarshal(catRec.Body.Bytes(), &catResp)
	if catResp.WelcomePoints != 120 || catResp.WelcomeBonusFen != 500 {
		t.Fatalf("unexpected welcome settings: %+v", catResp)
	}
	foundPack98 := false
	for _, p := range catResp.Products {
		if p.ID == "pack_98" {
			foundPack98 = true
			if p.AmountFen != 8800 || p.BonusFen != 2500 || p.BonusPoints != 220 {
				t.Fatalf("pack_98 mismatch: %+v", p)
			}
		}
	}
	if !foundPack98 {
		t.Fatalf("pack_98 missing from catalog")
	}

	// 4. Register a regular member via SMS -> receives welcome points + ¥5 welcome gift
	regRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/auth/register", "", map[string]any{
		"username":    "creator_bill_01",
		"password":    "CreatorPass#123",
		"email":       "bill@example.org",
		"emailCode":   h.emailCode("bill@example.org"),
		"displayName": "账单测试导演",
	})
	if regRec.Code != http.StatusOK {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var userReg struct {
		AccessToken string `json:"accessToken"`
		User        struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &userReg)

	// Non-admin must be blocked from catalog editing (403)
	forbidRec := doJSONReq(t, h.mux, http.MethodPut, "/api/v1/portal/admin/membership/catalog", userReg.AccessToken, map[string]any{
		"welcomeBonusFen": 999999,
	})
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin catalog update, got %d", forbidRec.Code)
	}

	// 5. Create 1 Web order (pack_98) and 1 Desktop App order (pack_30), then confirm both via sandbox
	webOrdRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/pay/create", userReg.AccessToken, map[string]any{
		"productId":     "pack_98",
		"channel":       "local_sandbox",
		"clientChannel": "web",
	})
	if webOrdRec.Code != http.StatusOK {
		t.Fatalf("web order create failed: %d %s", webOrdRec.Code, webOrdRec.Body.String())
	}
	var webOrd struct {
		OrderID   string `json:"orderId"`
		AmountFen int64  `json:"amountFen"`
		BonusFen  int64  `json:"bonusFen"`
	}
	_ = json.Unmarshal(webOrdRec.Body.Bytes(), &webOrd)
	if webOrd.AmountFen != 8800 || webOrd.BonusFen != 2500 {
		t.Fatalf("unexpected web order amounts: %+v", webOrd)
	}
	if _, _, err := h.payGw.ConfirmLocalSandbox(webOrd.OrderID, true); err != nil {
		t.Fatalf("confirm web order failed: %v", err)
	}

	appOrdRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/pay/create", userReg.AccessToken, map[string]any{
		"productId":     "pack_30",
		"channel":       "local_sandbox",
		"clientChannel": "desktop_app",
	})
	if appOrdRec.Code != http.StatusOK {
		t.Fatalf("desktop app order create failed: %d %s", appOrdRec.Code, appOrdRec.Body.String())
	}
	var appOrd struct {
		OrderID  string `json:"orderId"`
		BonusFen int64  `json:"bonusFen"`
	}
	_ = json.Unmarshal(appOrdRec.Body.Bytes(), &appOrd)
	if _, _, err := h.payGw.ConfirmLocalSandbox(appOrd.OrderID, true); err != nil {
		t.Fatalf("confirm desktop order failed: %v", err)
	}

	// 6. Admin directly grants 50 points + ¥10 bonusFen to the creator
	grantRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/admin/membership/grant", adminLogin.AccessToken, map[string]any{
		"userId":   userReg.User.ID,
		"points":   50,
		"bonusFen": 1000,
		"note":     "首发导演补贴",
	})
	if grantRec.Code != http.StatusOK {
		t.Fatalf("admin grant failed: %d %s", grantRec.Code, grantRec.Body.String())
	}

	for _, kind := range []string{"month", "points"} {
		payload := map[string]any{"kind": kind, "userId": userReg.User.ID}
		if kind == "points" {
			payload["points"] = 10
		}
		rec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/admin/membership/grant", adminLogin.AccessToken, payload)
		if rec.Code != 200 {
			t.Fatalf("failed %s: %d", kind, rec.Code)
		}
	}
	// 7. Fetch unified Web + Desktop App billing statement
	stmtRec := doJSONReq(t, h.mux, http.MethodGet, "/api/v1/portal/billing/statement", userReg.AccessToken, nil)
	if stmtRec.Code != http.StatusOK {
		t.Fatalf("billing statement failed: %d %s", stmtRec.Code, stmtRec.Body.String())
	}
	var stmt struct {
		OK      bool `json:"ok"`
		Unified bool `json:"unified"`
		Wallet  struct {
			TotalPoints    float64 `json:"totalPoints"`
			GiftBalanceFen int64   `json:"giftBalanceFen"`
		} `json:"wallet"`
		Summary struct {
			TotalOrders   int   `json:"totalOrders"`
			PaidOrders    int   `json:"paidOrders"`
			WebOrders     int   `json:"webOrders"`
			AppOrders     int   `json:"appOrders"`
			TotalPaidFen  int64 `json:"totalPaidFen"`
			TotalBonusFen int64 `json:"totalBonusFen"`
		} `json:"summary"`
		Orders []struct {
			OrderID       string `json:"orderId"`
			ClientChannel string `json:"clientChannel"`
			AmountCents   int64  `json:"amountCents"`
			BonusFen      int64  `json:"bonusFen"`
			Status        string `json:"status"`
		} `json:"orders"`
		Ledgers []map[string]any `json:"ledgers"`
	}
	_ = json.Unmarshal(stmtRec.Body.Bytes(), &stmt)

	if !stmt.OK || !stmt.Unified {
		t.Fatalf("expected unified statement ok=true: %s", stmtRec.Body.String())
	}
	if stmt.Summary.TotalOrders != 2 || stmt.Summary.PaidOrders != 2 || stmt.Summary.WebOrders != 1 || stmt.Summary.AppOrders != 1 {
		t.Fatalf("expected 1 web + 1 app paid orders, got %+v", stmt.Summary)
	}
	// Paid: 8800 (pack_98 custom) + 3000 (pack_30 default) = 11800
	if stmt.Summary.TotalPaidFen != 11800 {
		t.Fatalf("expected totalPaidFen=11800, got %d", stmt.Summary.TotalPaidFen)
	}
	// Gift balance: 500 (welcome) + 2500 (pack_98) + 300 (pack_30 default) + 1000 (admin grant) = 4300
	if stmt.Wallet.GiftBalanceFen != 4300 {
		t.Fatalf("expected giftBalanceFen=4300, got %d", stmt.Wallet.GiftBalanceFen)
	}
	if stmt.Summary.TotalBonusFen != 4300 {
		t.Fatalf("expected summary.totalBonusFen=4300, got %d", stmt.Summary.TotalBonusFen)
	}
	if len(stmt.Ledgers) < 4 {
		t.Fatalf("expected at least 4 ledger entries (welcome + web + app + admin grant), got %d", len(stmt.Ledgers))
	}

	// 8. Quick password registration works with ZERO external SMS gateway & immediately receives welcome gift!
	qRec := doJSONReq(t, h.mux, http.MethodPost, "/api/v1/portal/auth/register", "", map[string]any{
		"username":    "nosms_director",
		"password":    "QuickPass#2026",
		"displayName": "免短信导演",
		"email":       "director@example.com", "emailCode": h.emailCode("director@example.com"),
	})
	if qRec.Code != http.StatusOK {
		t.Fatalf("quick register failed: %d %s", qRec.Code, qRec.Body.String())
	}
	var qResp struct {
		AccessToken string `json:"accessToken"`
		User        struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	_ = json.Unmarshal(qRec.Body.Bytes(), &qResp)
	if qResp.AccessToken == "" || qResp.User.Username != "nosms_director" {
		t.Fatalf("unexpected quick register response: %s", qRec.Body.String())
	}
	qStmtRec := doJSONReq(t, h.mux, http.MethodGet, "/api/v1/portal/billing/statement", qResp.AccessToken, nil)
	if qStmtRec.Code != http.StatusOK {
		t.Fatalf("quick user billing statement failed: %d %s", qStmtRec.Code, qStmtRec.Body.String())
	}
	var qStmt struct {
		Wallet struct {
			TotalPoints    float64 `json:"totalPoints"`
			GiftBalanceFen int64   `json:"giftBalanceFen"`
		} `json:"wallet"`
	}
	_ = json.Unmarshal(qStmtRec.Body.Bytes(), &qStmt)
	if qStmt.Wallet.TotalPoints != 120 || qStmt.Wallet.GiftBalanceFen != 500 {
		t.Fatalf("expected quick-registered user to get 120 pts & 500 bonusFen, got %+v", qStmt.Wallet)
	}
}
