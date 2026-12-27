package huahua_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
)

// HC-17：花花统一管理的配置，站长直接调接口也改不了，但能读；停用账号仍可用。
func TestManagedAdminWritesAreLocked(t *testing.T) {
	e := newTestEngine(t)
	e.sync(sampleSync())
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/admin/channels"}, {http.MethodPost, "/api/admin/channels/import"}, {http.MethodPost, "/api/admin/channel-websites"},
		{http.MethodPost, "/api/admin/channel-models/batch-update"}, {http.MethodPost, "/api/admin/provider-catalog/x/install"},
		{http.MethodPost, "/api/admin/logical-models"}, {http.MethodPost, "/api/admin/request-protocols"},
		{http.MethodPost, "/api/admin/payments/products"}, {http.MethodPut, "/api/admin/membership/sales"}, {http.MethodPost, "/api/admin/redeem-batches"},
		{http.MethodPatch, "/api/admin/settings/registration"}, {http.MethodPut, "/api/admin/settings/auth-policy"}, {http.MethodPost, "/api/admin/settings/email/test"},
		{http.MethodPost, "/api/admin/sms/channels"}, {http.MethodPost, "/api/admin/system-update/start"}, {http.MethodPost, "/api/admin/user-groups"},
		{http.MethodPost, "/api/admin/users"}, {http.MethodPost, "/api/admin/users/" + alice.uid + "/credits/adjust"}, {http.MethodDelete, "/api/admin/users/" + huahua.SystemActorID},
	} {
		r := e.do(tc.method, tc.path, boss.headers(), map[string]any{})
		if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, "花花") {
			t.Errorf("站长 %s %s: want 403, got %d %s", tc.method, tc.path, r.Status, r.Raw)
		}
	}
	for _, path := range []string{"/api/admin/channel-models", "/api/admin/user-groups", "/api/admin/users"} {
		if r := e.do(http.MethodGet, path, boss.headers(), nil); r.Status != http.StatusOK {
			t.Errorf("站长读 %s: %d %s", path, r.Status, r.Raw)
		}
	}

	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	var user model.User
	if err := e.db.Where("username = ?", alice.username).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if r := e.do(http.MethodDelete, "/api/admin/users/"+user.ID, boss.headers(), nil); r.Status != http.StatusOK {
		t.Fatalf("停用账号应可用: %d %s", r.Status, r.Raw)
	}
	if r := e.do(http.MethodPatch, "/api/admin/users/"+user.ID, boss.headers(), map[string]any{"status": "active"}); r.Status != http.StatusOK {
		t.Fatalf("重新启用账号应可用: %d %s", r.Status, r.Raw)
	}
}

// HC-17：电商 Agent 默认打开，阶段模型用看图文本模型自动填好；站长改过的不动。
func TestEcommerceReadyOutOfTheBox(t *testing.T) {
	e := newTestEngine(t)
	e.sync(sampleSync())
	// 给一个文本模型打开图片输入，再同步一次。
	var text model.ChannelModel
	if err := e.db.Where("capability = ?", "text").First(&text).Error; err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{}
	if err := json.Unmarshal([]byte(text.CapabilityConfigJSON), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["text"].(map[string]any)["references"].(map[string]any)["maxImages"] = 4
	raw, _ := json.Marshal(cfg)
	e.db.Model(&model.ChannelModel{}).Where("id = ?", text.ID).Update("capability_config_json", string(raw))
	e.db.Where("key = ?", "ecommerce_agent_orchestration_v1").Delete(&model.SystemSetting{})
	e.sync(sampleSync())

	var features struct {
		Features map[string]any `json:"features"`
	}
	e.do(http.MethodGet, "/api/admin/settings/features", boss.headers(), nil).decode(t, &features)
	if features.Features["ecommerceEnabled"] != true || features.Features["ecommerceVideoEnabled"] != true {
		t.Fatalf("电商应默认打开：%v", features.Features)
	}
	var row model.SystemSetting
	if err := e.db.Where("key = ?", "ecommerce_agent_orchestration_v1").First(&row).Error; err != nil || !strings.Contains(row.ValueJSON, `"vision":{"model":{"channelModelId":"`) {
		t.Fatalf("阶段模型应自动填好：%v %s", err, row.ValueJSON)
	}
	// 站长关掉电商、换掉阶段模型后，同步不覆盖。
	if r := e.do(http.MethodPatch, "/api/admin/settings/features", boss.headers(), map[string]any{"ecommerceEnabled": false}); r.Status != http.StatusOK {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	e.db.Model(&row).Where("key = ?", row.Key).Update("value_json", `{"version":1}`)
	e.sync(sampleSync())
	e.do(http.MethodGet, "/api/admin/settings/features", boss.headers(), nil).decode(t, &features)
	var after model.SystemSetting
	e.db.Where("key = ?", row.Key).First(&after)
	if features.Features["ecommerceEnabled"] != false || after.ValueJSON != `{"version":1}` {
		t.Fatalf("站长的选择被覆盖：%v %s", features.Features["ecommerceEnabled"], after.ValueJSON)
	}
}
