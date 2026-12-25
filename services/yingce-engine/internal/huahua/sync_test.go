package huahua_test

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type catalogPayload struct {
	Channels []struct {
		ID     string `json:"id"`
		Models []struct {
			ModelKey    string `json:"modelKey"`
			DisplayName string `json:"displayName"`
			Capability  string `json:"capability"`
			Protocol    string `json:"protocol"`
		} `json:"models"`
	} `json:"channels"`
}

func (c catalogPayload) keysByChannel() map[string][]string {
	out := map[string][]string{}
	for _, ch := range c.Channels {
		for _, m := range ch.Models {
			out[ch.ID] = append(out[ch.ID], m.ModelKey)
		}
		sort.Strings(out[ch.ID])
	}
	return out
}

func (e *testEngine) catalog(a actor) catalogPayload {
	e.t.Helper()
	r := e.do(http.MethodGet, "/api/model-catalog", a.headers(), nil)
	if r.Status != http.StatusOK {
		e.t.Fatalf("catalog for %s: %d %s", a.uid, r.Status, r.Raw)
	}
	var payload catalogPayload
	r.decode(e.t, &payload)
	return payload
}

func (e *testEngine) sync(req huahua.SyncRequest) huahua.SyncResult {
	e.t.Helper()
	r := e.do(http.MethodPost, huahua.SyncPath, secretOnly(), req)
	if r.Status != http.StatusOK {
		e.t.Fatalf("sync: %d %s", r.Status, r.Raw)
	}
	var result huahua.SyncResult
	r.decode(e.t, &result)
	if len(result.Failed) > 0 {
		e.t.Fatalf("sync failures: %v", result.Failed)
	}
	return result
}

// createUpstreamChannel 模拟上游原有的系统渠道和模型（例如站长此前在影策后台配置过的）。
func (e *testEngine) createUpstreamChannel() string {
	e.t.Helper()
	var system model.User
	if err := e.db.Where("id = ?", huahua.SystemActorID).First(&system).Error; err != nil {
		e.t.Fatal(err)
	}
	enabled := true
	ch, err := e.svc.CreateSystemChannel(&system, service.ChannelRequest{Name: "上游旧渠道", BaseURL: "http://127.0.0.1:9/v1", APIKey: "sk-upstream-secret", Enabled: &enabled})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svc.SaveAdminChannelModel(&system, ch.ID, "", service.ChannelModelRequest{
		ModelKey: "legacy-chat", DisplayName: "旧文本模型", Capability: "text", Protocol: "chat-completion",
		BillingMode: "token", InputTokenPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 1, PriceConfigured: true, Enabled: &enabled,
		CapabilityConfig: service.DefaultModelCapabilityConfigForModel("chat-completion", "legacy-chat"),
	}); err != nil {
		e.t.Fatal(err)
	}
	return ch.ID
}

func TestSyncRequiresSecret(t *testing.T) {
	e := newTestEngine(t)
	if r := e.do(http.MethodPost, huahua.SyncPath, nil, sampleSync()); r.Status != http.StatusUnauthorized {
		t.Fatalf("sync without secret: %d %s", r.Status, r.Raw)
	}
	h := secretOnly()
	h.Set(huahua.HeaderSSOSecret, "nope")
	if r := e.do(http.MethodPost, huahua.SyncPath, h, sampleSync()); r.Status != http.StatusUnauthorized {
		t.Fatalf("sync with wrong secret: %d %s", r.Status, r.Raw)
	}
	if r := e.do(http.MethodPost, huahua.SyncPath, secretOnly(), map[string]any{"models": []any{}}); r.Status != http.StatusBadRequest {
		t.Fatalf("sync without gateway: want 400, got %d %s", r.Status, r.Raw)
	}
}

func TestSyncCreatesOfficialChannelAndMapsCapabilities(t *testing.T) {
	e := newTestEngine(t)
	upstreamID := e.createUpstreamChannel()
	result := e.sync(sampleSync())
	if !result.ChannelCreated || result.ChannelID == "" || len(result.Created) != 4 {
		t.Fatalf("unexpected first sync: %+v", result)
	}
	var channel model.ModelChannel
	if err := e.db.Where("id = ?", result.ChannelID).First(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if channel.Scope != model.ChannelScopeSystem || channel.Name != huahua.DefaultChannelName || !channel.Enabled {
		t.Fatalf("channel %+v", channel)
	}
	if channel.APIKey == "hhgw_test_gateway_key" {
		t.Fatal("gateway key must be stored encrypted")
	}
	var items []model.ChannelModel
	e.db.Where("channel_id = ?", result.ChannelID).Find(&items)
	protocols := map[string]string{}
	for _, item := range items {
		protocols[item.ModelKey] = item.Capability + "/" + string(item.Protocol)
	}
	want := map[string]string{
		"gpt-4.1":             "text/chat-completion",
		"gpt-image-1":         "image/openai-image",
		"doubao-seedance-2.0": "video/xai-video",
		"gpt-4o-mini-tts":     "audio/openai-audio",
	}
	for key, value := range want {
		if protocols[key] != value {
			t.Fatalf("%s mapped to %q, want %q (all %v)", key, protocols[key], value, protocols)
		}
	}
	if result.LogicalModels == 0 {
		t.Fatalf("expected logical model projections, got %+v", result)
	}
	var logical []model.LogicalModel
	e.db.Where("code LIKE ?", "huahua-%").Find(&logical)
	if len(logical) != result.LogicalModels {
		t.Fatalf("logical models %d vs result %d", len(logical), result.LogicalModels)
	}

	// 普通用户只看到花花官方渠道；上游原有渠道仍在但不可见。
	userCatalog := e.catalog(alice).keysByChannel()
	if len(userCatalog) != 1 || len(userCatalog[result.ChannelID]) != 4 {
		t.Fatalf("user catalog %v", userCatalog)
	}
	if _, visible := userCatalog[upstreamID]; visible {
		t.Fatal("upstream channel must be hidden from users")
	}
	// 站长仍能看到全部渠道（画布运维）。
	adminCatalog := e.catalog(boss).keysByChannel()
	if len(adminCatalog[upstreamID]) != 1 || len(adminCatalog[result.ChannelID]) != 4 {
		t.Fatalf("admin catalog %v", adminCatalog)
	}
	var upstreamCount int64
	e.db.Model(&model.ModelChannel{}).Where("id = ?", upstreamID).Count(&upstreamCount)
	if upstreamCount != 1 {
		t.Fatal("upstream channel must not be deleted")
	}
}

func TestSyncIsIdempotentAndOverwrites(t *testing.T) {
	e := newTestEngine(t)
	first := e.sync(sampleSync())
	var before []model.ChannelModel
	e.db.Where("channel_id = ?", first.ChannelID).Order("model_key").Find(&before)

	second := e.sync(sampleSync())
	if second.ChannelID != first.ChannelID || second.ChannelCreated || second.ChannelUpdated || len(second.Unchanged) != 4 || len(second.Created)+len(second.Updated) != 0 {
		t.Fatalf("second sync should be a no-op: %+v", second)
	}
	var after []model.ChannelModel
	e.db.Where("channel_id = ?", first.ChannelID).Order("model_key").Find(&after)
	for i := range before {
		if before[i].PriceVersion != after[i].PriceVersion || !before[i].UpdatedAt.Equal(after[i].UpdatedAt) {
			t.Fatalf("no-op sync rewrote %s", before[i].ModelKey)
		}
	}

	// core-engine 重启后网关密钥会换：渠道被更新而不是新建。
	next := sampleSync()
	next.GatewayAPIKey = "hhgw_rotated"
	next.GatewayBaseURL = "http://127.0.0.1:18400/api/v1/yingce/official-gateway/v1"
	// 站长后台下架一个模型、改了一个模型名、新上架一个模型。
	next.Models = append([]huahua.SyncModel{}, next.Models[:3]...)
	next.Models[0].DisplayName = "GPT-4.1 改名"
	next.Models = append(next.Models, huahua.SyncModel{ModelKey: "deepseek-v3", DisplayName: "DeepSeek-V3", Capability: "text", BillingMode: "token", InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 2_000_000})
	third := e.sync(next)
	if third.ChannelID != first.ChannelID || !third.ChannelUpdated {
		t.Fatalf("channel should be updated in place: %+v", third)
	}
	if strings.Join(third.Disabled, ",") != "gpt-4o-mini-tts" || strings.Join(third.Created, ",") != "deepseek-v3" || strings.Join(third.Updated, ",") != "gpt-4.1" {
		t.Fatalf("overwrite result %+v", third)
	}
	channel, err := e.svc.SystemChannel(first.ChannelID)
	if err != nil {
		t.Fatal(err)
	}
	if channel.APIKey != "hhgw_rotated" || !strings.Contains(channel.BaseURL, "18400") {
		t.Fatalf("channel not updated: %s %s", channel.BaseURL, channel.APIKey)
	}
	keys := e.catalog(alice).keysByChannel()[first.ChannelID]
	if strings.Join(keys, ",") != "deepseek-v3,doubao-seedance-2.0,gpt-4.1,gpt-image-1" {
		t.Fatalf("catalog after overwrite: %v", keys)
	}
	// 重新上架：再次启用。
	fourth := e.sync(sampleSync())
	if !containsString(fourth.Updated, "gpt-4o-mini-tts") || strings.Join(fourth.Disabled, ",") != "deepseek-v3" {
		t.Fatalf("re-enable result %+v", fourth)
	}
}

func TestOfficialChannelIsReadonlyInCanvasAdmin(t *testing.T) {
	e := newTestEngine(t)
	result := e.sync(sampleSync())
	for _, tc := range []struct{ method, path string }{
		{http.MethodPatch, "/api/admin/channels/" + result.ChannelID},
		{http.MethodDelete, "/api/admin/channels/" + result.ChannelID},
		{http.MethodPost, "/api/admin/channels/" + result.ChannelID + "/models"},
		{http.MethodPost, "/api/admin/channels/" + result.ChannelID + "/duplicate"},
	} {
		r := e.do(tc.method, tc.path, boss.headers(), map[string]any{})
		if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, "花花站长后台") {
			t.Fatalf("%s %s: want 403, got %d %s", tc.method, tc.path, r.Status, r.Raw)
		}
	}
	// 站长仍可以读取官方渠道。
	if r := e.do(http.MethodGet, "/api/admin/channels", boss.headers(), nil); r.Status != http.StatusOK {
		t.Fatalf("admin list channels: %d %s", r.Status, r.Raw)
	}
	// 渠道列表不向普通用户泄漏网关密钥。
	if r := e.do(http.MethodGet, "/api/model-catalog", alice.headers(), nil); strings.Contains(r.Raw, "hhgw_test_gateway_key") || strings.Contains(r.Raw, "18321") {
		t.Fatalf("catalog leaks gateway credentials: %s", r.Raw)
	}
}

func TestStatusEndpoint(t *testing.T) {
	e := newTestEngine(t)
	if r := e.do(http.MethodGet, huahua.StatusPath, nil, nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("status without secret: %d", r.Status)
	}
	result := e.sync(sampleSync())
	r := e.do(http.MethodGet, huahua.StatusPath, secretOnly(), nil)
	if r.Status != http.StatusOK || !strings.Contains(r.Raw, result.ChannelID) {
		t.Fatalf("status: %d %s", r.Status, r.Raw)
	}
}

func TestLogicalModelCode(t *testing.T) {
	cases := map[string]string{
		"gpt-4.1":                  "huahua-gpt-4.1",
		"Doubao Seedance/2.0":      "huahua-doubao-seedance-2.0",
		"claude-sonnet-4-20250514": "huahua-claude-sonnet-4-20250514",
	}
	for in, want := range cases {
		if got := huahua.LogicalModelCode(in); got != want {
			t.Fatalf("%s => %s, want %s", in, got, want)
		}
	}
	if got := huahua.LogicalModelCode(strings.Repeat("a", 200)); len(got) > 80 {
		t.Fatalf("code too long: %d", len(got))
	}
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func TestSyncDefaultModelsSortFirstAndTagged(t *testing.T) {
	e := newTestEngine(t)
	req := sampleSync()
	req.Models = append(req.Models, huahua.SyncModel{ModelKey: "deepseek-v3", DisplayName: "DeepSeek-V3", Capability: "text", BillingMode: "token", InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 2_000_000, IsDefault: true})
	req.Models[1].IsDefault = true // gpt-image-1
	req.DefaultModels = map[string]string{"text": "deepseek-v3", "image": "gpt-image-1", "video": "not-synced"}
	result := e.sync(req)
	if result.Defaults["text"] != "deepseek-v3" || result.Defaults["image"] != "gpt-image-1" || result.Defaults["video"] != "" {
		t.Fatalf("defaults %v", result.Defaults)
	}
	check := func(wantDefault map[string]string) {
		t.Helper()
		var items []model.ChannelModel
		e.db.Where("channel_id = ? AND enabled = ?", result.ChannelID, true).Find(&items)
		for _, item := range items {
			isDefault := wantDefault[item.Capability] == item.ModelKey
			tagged := len(item.Tags) == 1 && item.Tags[0].Text == "默认"
			if isDefault != (item.SortOrder == 0) || isDefault != tagged {
				t.Fatalf("%s: default=%v sortOrder=%d tags=%v", item.ModelKey, isDefault, item.SortOrder, item.Tags)
			}
		}
	}
	check(map[string]string{"text": "deepseek-v3", "image": "gpt-image-1"})
	// 站长改默认模型：旧默认去掉标签、排到后面，新默认排第一。
	req.Models[len(req.Models)-1].IsDefault = false
	req.DefaultModels = map[string]string{"text": "gpt-4.1"}
	req.Models[1].IsDefault = false
	second := e.sync(req)
	if second.Defaults["text"] != "gpt-4.1" || len(second.Defaults) != 1 {
		t.Fatalf("defaults %v", second.Defaults)
	}
	check(map[string]string{"text": "gpt-4.1"})
	// 再同步一次完全不变。
	third := e.sync(req)
	if len(third.Updated) != 0 || len(third.Created) != 0 {
		t.Fatalf("expected no-op, got %+v", third)
	}
}

func TestSyncUsesLegacyChannelIDAndAdoptsOldRow(t *testing.T) {
	e := newTestEngine(t)
	// 旧版引擎的数据目录里已有 CHANNEL_HUAHUA_OFFICIAL 和它的一个模型（被软删除过也要能恢复）。
	old := model.ModelChannel{ID: huahua.OfficialChannelID, UserID: "legacy", Scope: model.ChannelScopeSystem, Enabled: true, Name: "旧名字", BaseURL: "http://127.0.0.1:1/v1", APIFormat: "openai"}
	if err := e.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Delete(&old).Error; err != nil {
		t.Fatal(err)
	}
	result := e.sync(sampleSync())
	if result.ChannelID != huahua.OfficialChannelID || result.ChannelCreated {
		t.Fatalf("should adopt legacy channel: %+v", result)
	}
	var channels []model.ModelChannel
	e.db.Where("scope = ?", model.ChannelScopeSystem).Find(&channels)
	official := 0
	for _, ch := range channels {
		if ch.Name == huahua.DefaultChannelName {
			official++
		}
	}
	if official != 1 {
		t.Fatalf("expected exactly one official channel, got %d", official)
	}
	r := e.do(http.MethodGet, "/api/model-catalog", alice.headers(), nil)
	if !strings.Contains(r.Raw, huahua.OfficialChannelID) || !strings.Contains(r.Raw, "gpt-4.1") {
		t.Fatalf("catalog should contain CHANNEL_HUAHUA_OFFICIAL and gpt-4.1: %s", r.Raw[:min(len(r.Raw), 300)])
	}
}

func TestSyncFreshInstallUsesFixedChannelID(t *testing.T) {
	e := newTestEngine(t)
	result := e.sync(sampleSync())
	if result.ChannelID != huahua.OfficialChannelID || !result.ChannelCreated {
		t.Fatalf("%+v", result)
	}
	channel, err := e.svc.SystemChannel(huahua.OfficialChannelID)
	if err != nil {
		t.Fatal(err)
	}
	if channel.APIKey != "hhgw_test_gateway_key" || channel.WebsiteID == "" {
		t.Fatalf("channel should be completed by upstream update path: key=%q website=%q", channel.APIKey, channel.WebsiteID)
	}
}

func TestSyncWithoutModelsFieldKeepsModels(t *testing.T) {
	e := newTestEngine(t)
	e.sync(sampleSync())
	r := e.do(http.MethodPost, huahua.SyncPath, secretOnly(), map[string]any{"channelName": huahua.DefaultChannelName, "gatewayBaseUrl": "http://127.0.0.1:18321/api/v1/yingce/official-gateway/v1", "gatewayApiKey": "hhgw_test_gateway_key"})
	if r.Status != http.StatusOK {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if keys := e.catalog(alice).keysByChannel()[huahua.OfficialChannelID]; len(keys) != 4 {
		t.Fatalf("models must stay when field absent: %v", keys)
	}
	// 空数组 = 全部下架。
	empty := sampleSync()
	empty.Models = []huahua.SyncModel{}
	result := e.sync(empty)
	if len(result.Disabled) != 4 {
		t.Fatalf("empty list should disable all: %+v", result)
	}
	if keys := e.catalog(alice).keysByChannel()[huahua.OfficialChannelID]; len(keys) != 0 {
		t.Fatalf("all models should be hidden: %v", keys)
	}
}
