package cut

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCloudWallet(t *testing.T) {
	now := time.Now().UTC()
	account, code := "u1", 200
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			writeJSON(w, 401, map[string]string{"error": "请登录"})
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/membership/state" {
			return
		}
		paths = append(paths, r.URL.RequestURI())
		if code != 200 {
			writeJSON(w, code, map[string]string{"error": "无权查看"})
			return
		}
		entry := func(uid, kind string, delta, reserved int64, age time.Duration) map[string]any {
			return map[string]any{"userId": uid, "type": kind, "deltaMicros": delta, "deltaReservedMicros": reserved, "createdAt": now.Add(-age), "note": "内部备注"}
		}
		writeJSON(w, 200, map[string]any{
			"user": map[string]any{"userId": account, "subAvailableMicros": 1_000_000, "topupAvailableMicros": 4_500_000, "reservedMicros": 2_000_000},
			"ledgers": []any{
				entry("u1", "reserve", -5_000_000, 5_000_000, time.Hour),
				entry("u1", "settle", 1_000_000, -5_000_000, time.Hour), // held 5, returned 1: spent 4
				entry("u1", "refund", 3_000_000, -3_000_000, time.Hour), // never spent
				entry("u1", "points_refund", 500_000, 0, time.Hour),     // the site gave 0.5 back
				entry("u1", "team_settle", 0, 0, time.Hour),             // paid by the team
				entry("u1", "settle", 0, -9_000_000, 31*24*time.Hour),   // too old
				entry("u2", "settle", 0, -7_000_000, time.Hour),         // somebody else
				entry("u1", "adjustment", -93_000_000, 0, 40*24*time.Hour),
				entry("u1", "topup", 1180_000_000, 0, time.Hour), // listed as an order
				entry("u2", "adjustment", 8_000_000, 0, time.Hour),
			},
			"orders": []any{
				map[string]any{"id": "o1", "userId": "u1", "productName": "1000 积分", "provider": "alipay", "status": "credited", "grantMicros": 1180_000_000, "amountFen": 9800, "createdAt": now, "payCodeUrl": "https://pay.invalid/secret", "providerTradeNo": "trade-secret"},
				map[string]any{"id": "o2", "userId": "u2", "productName": "别人的", "provider": "alipay", "status": "credited"},
			},
		})
	}))
	defer srv.Close()
	e := openTestEngine(t)
	e.AI.CloudURL = srv.URL
	h := NewServer(e, "local", "").Handler()
	const path = "/api/cut/cloud/wallet"
	if code, _ := rechargeCall(t, h, "GET", path, nil); code != 401 || len(paths) != 0 {
		t.Fatal("wallet without login", code, paths)
	}
	e.AI.CloudTok = "tok"
	status, out := rechargeCall(t, h, "GET", path, nil)
	if status != 200 || !reflect.DeepEqual(paths, []string{"/api/v1/membership/state?history=1"}) {
		t.Fatal(status, out, paths)
	}
	want := map[string]any{"balanceMicros": 5_500_000.0, "reservedMicros": 2_000_000.0, "used30dMicros": 3_500_000.0, "orders": []any{
		map[string]any{"id": "o1", "title": "1000 积分", "provider": "alipay", "status": "credited", "points": 1180.0, "amountFen": 9800.0, "createdAt": now.Format(time.RFC3339Nano)},
	}, "changes": []any{ // no notes: they may be internal
		map[string]any{"id": "", "kind": "points_refund", "micros": 500_000.0, "createdAt": now.Add(-time.Hour).Format(time.RFC3339Nano)},
		map[string]any{"id": "", "kind": "adjustment", "micros": -93_000_000.0, "createdAt": now.Add(-40 * 24 * time.Hour).Format(time.RFC3339Nano)},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("%v", out)
	}
	// Never show a wallet which is not the signed-in account's.
	e.AI.cloudUser = &CloudUser{ID: "u1"}
	account = "u2"
	if status, out = rechargeCall(t, h, "GET", path, nil); status == 200 || strings.Contains(string(mustJSON(out)), "别人的") {
		t.Fatal(status, out)
	}
	code = 403
	if status, out = rechargeCall(t, h, "GET", path, nil); status != 403 || out["error"] != "无权查看" {
		t.Fatal(status, out)
	}
	if status, _ = rechargeCall(t, h, "POST", path, map[string]any{}); status == 200 {
		t.Fatal("wallet accepts writes")
	}
}

func TestReceiptNames(t *testing.T) {
	e := openTestEngine(t)
	p, err := e.CreateProject("夏日海边", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/receipts") {
			return
		}
		writeJSON(w, 200, map[string]any{"items": []any{
			map[string]any{"receiptId": "task:1", "skillName": "字幕制作", "projectId": p.ID},
			map[string]any{"receiptId": "task:2", "projectId": "made-elsewhere"},
			map[string]any{"receiptId": "direct"},
		}})
	}))
	defer srv.Close()
	e.AI.CloudURL, e.AI.CloudTok = srv.URL, "tok"
	_, out := rechargeCall(t, NewServer(e, "local", "").Handler(), "GET", "/api/cut/cloud/receipts", nil)
	var got struct{ Items []map[string]any }
	b, _ := json.Marshal(out)
	if json.Unmarshal(b, &got) != nil || len(got.Items) != 3 {
		t.Fatal(string(b))
	}
	if got.Items[0]["skillName"] != "字幕制作" || got.Items[0]["projectName"] != "夏日海边" {
		t.Fatal(got.Items[0])
	}
	for _, row := range got.Items[1:] {
		if _, exists := row["projectName"]; exists {
			t.Fatal("unknown draft must be omitted", row)
		}
		if _, exists := row["skillName"]; exists {
			t.Fatal("unknown Skill must be omitted", row)
		}
	}
}
