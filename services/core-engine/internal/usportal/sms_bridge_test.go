package usportal

import "testing"

func TestRetiredLoginRoutes(t *testing.T) {
	h := newTestHarness(t, nil)
	for _, route := range []string{"sms/send", "auth/sms-login", "auth/wechat/qr", "auth/wechat/bind-phone", "admin/sms-config", "auth/quick-register"} {
		if rec, _ := h.doJSON("POST", "/api/v1/portal/"+route, nil, ""); rec.Code != 410 {
			t.Errorf("%s: %d", route, rec.Code)
		}
	}
	if rec, _ := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"loginType": "sms", "smsCode": "123456"}, ""); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}
