package usportal

import (
	"net/http"
	"testing"
)

// Phone-only provisioning must not bypass the verified email flow.
func TestLegacyPhoneProvisioningRetired(t *testing.T) {
	h := newTestHarness(t, nil)
	for _, path := range []string{"auth/quick-register", "account/secure", "sms/send", "auth/wechat/qr"} {
		rec, _ := h.doJSON(http.MethodPost, "/api/v1/portal/"+path, map[string]any{
			"username": "gg_user01", "phone": "13900001234", "password": "Random#991",
		}, "")
		if rec.Code != http.StatusGone {
			t.Errorf("%s returned %d, want 410", path, rec.Code)
		}
	}
}
