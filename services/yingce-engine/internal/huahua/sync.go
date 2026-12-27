package huahua

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SyncRequest 与 core-engine yingce_canvas_sidecar.go 的 doSyncOfficialConfig / buildSyncedModels 对齐。
type SyncRequest struct {
	ChannelName    string      `json:"channelName"`
	GatewayBaseURL string      `json:"gatewayBaseUrl"`
	GatewayAPIKey  string      `json:"gatewayApiKey"`
	Models         []SyncModel `json:"models"`
	// DefaultModels 是 能力 → 默认 modelKey（HC-07 起下发），与 models[].isDefault 表达同一件事。
	DefaultModels map[string]string `json:"defaultModels,omitempty"`
}

// SyncModel 是一个花花官方模型。价格单位是微积分，仅作展示：实际扣费在花花官方算力网关。
type SyncModel struct {
	ModelKey                     string `json:"modelKey"`
	DisplayName                  string `json:"displayName"`
	Capability                   string `json:"capability"`
	BillingMode                  string `json:"billingMode"`
	UnitPriceMicrocredits        int64  `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits  int64  `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits int64  `json:"outputTokenPriceMicrocredits"`
	// IsDefault 表示该能力的默认模型（每种能力最多一个）。
	IsDefault bool `json:"isDefault"`
	// SupportsImageInput：文本模型是否支持图片输入，由 core-engine 判断并下发（HC-13）。
	SupportsImageInput bool `json:"supportsImageInput"`
}

// SyncResult 是一次同步的结果。
type SyncResult struct {
	ChannelID      string            `json:"channelId"`
	ChannelName    string            `json:"channelName"`
	ChannelCreated bool              `json:"channelCreated"`
	ChannelUpdated bool              `json:"channelUpdated"`
	Created        []string          `json:"created"`
	Updated        []string          `json:"updated"`
	Unchanged      []string          `json:"unchanged"`
	Disabled       []string          `json:"disabled"`
	Failed         []string          `json:"failed"`
	LogicalModels  int               `json:"logicalModels"`
	Defaults       map[string]string `json:"defaults"`
	UserGroup      string            `json:"userGroup"`
	SyncedAt       time.Time         `json:"syncedAt"`
}

// ProtocolForCapability 把花花能力映射到上游请求协议。花花官方算力网关是 OpenAI 兼容接口：
// /v1/chat/completions、/v1/images/generations、/v1/videos/generations、/v1/audio/speech。
func ProtocolForCapability(capability string) model.ChannelInterfaceType {
	switch capability {
	case "image":
		return model.ChannelInterfaceOpenAIImage
	case "video":
		// 上游 xai-video 协议的提交路径是 POST /v1/videos/generations，与网关一致。
		return model.ChannelInterfaceXAIVideo
	case "audio":
		return model.ChannelInterfaceOpenAIAudio
	default:
		return model.ChannelInterfaceChatCompletion
	}
}

func normalizeSyncCapability(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "image", "video", "audio", "text":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "text"
	}
}

func (b *Bridge) handleSync(c *gin.Context) {
	if !b.secretOK(c.GetHeader(HeaderSSOSecret)) {
		abortJSON(c, http.StatusUnauthorized, "花花同步接口只接受花花工具箱的请求")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var req SyncRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		abortJSON(c, http.StatusBadRequest, "同步请求格式错误："+err.Error())
		return
	}
	result, err := b.Sync(req)
	if err != nil {
		slog.Error("huahua sync failed", "error", err)
		status := http.StatusInternalServerError
		var appErr *service.AppError
		if errors.As(err, &appErr) && appErr.Status >= 400 && appErr.Status < 500 {
			status = http.StatusBadRequest
		}
		abortJSON(c, status, "花花官方渠道同步失败："+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": result, "msg": "ok"})
}

func (b *Bridge) handleStatus(c *gin.Context) {
	if !b.secretOK(c.GetHeader(HeaderSSOSecret)) {
		abortJSON(c, http.StatusUnauthorized, "只接受花花工具箱的请求")
		return
	}
	b.syncMu.Lock()
	last := b.lastSync
	b.syncMu.Unlock()
	channelID, _ := b.officialChannelID()
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": gin.H{
		"enabled": true, "officialChannelId": channelID, "lastSync": last, "userGroup": UserGroupCode,
	}, "msg": "ok"})
}

// Sync 覆盖式同步花花官方渠道与模型。可以重复调用；内容不变时不写库。
func (b *Bridge) Sync(req SyncRequest) (*SyncResult, error) {
	name := strings.TrimSpace(req.ChannelName)
	if name == "" {
		name = DefaultChannelName
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.GatewayBaseURL), "/")
	if baseURL == "" {
		return nil, service.BadAuthRequest("缺少 gatewayBaseUrl")
	}
	apiKey := strings.TrimSpace(req.GatewayAPIKey)
	b.rememberLedger(baseURL, apiKey) // HC-06：积分读接口经同一网关读花花账本
	models := dedupeSyncModels(req.Models)
	defaults := resolveDefaults(models, req.DefaultModels)

	b.syncMu.Lock()
	defer b.syncMu.Unlock()
	actor, err := b.systemActor()
	if err != nil {
		return nil, err
	}
	result := &SyncResult{ChannelName: name, UserGroup: UserGroupCode, Defaults: defaults, Created: []string{}, Updated: []string{}, Unchanged: []string{}, Disabled: []string{}, Failed: []string{}}

	channelID, created, updated, err := b.upsertOfficialChannel(actor, name, baseURL, apiKey)
	if err != nil {
		return nil, err
	}
	result.ChannelID, result.ChannelCreated, result.ChannelUpdated = channelID, created, updated

	if req.Models == nil {
		// 请求体没有 models 字段：只更新渠道，不动模型（空数组 [] 则表示全部下架）。
		if _, err := b.ensureUserGroup(channelID); err != nil {
			return nil, fmt.Errorf("更新花花用户分组：%w", err)
		}
		if err := b.EnforceFeatureLockdown(); err != nil {
			return nil, err
		}
		result.SyncedAt = b.now().UTC()
		b.lastSync = result
		return result, nil
	}
	var existing []model.ChannelModel
	if err := b.db.Where("channel_id = ?", channelID).Find(&existing).Error; err != nil {
		return nil, err
	}
	byKey := make(map[string]model.ChannelModel, len(existing))
	for _, item := range existing {
		byKey[item.ModelKey] = item
	}
	wanted := make(map[string]bool, len(models))
	synced := make([]model.ChannelModel, 0, len(models))
	for index, m := range models {
		m.IsDefault = defaults[m.Capability] == m.ModelKey
		wanted[m.ModelKey] = true
		current, exists := byKey[m.ModelKey]
		var currentPtr *model.ChannelModel
		if exists {
			currentPtr = &current
		}
		item, action, saveErr := b.saveModel(actor, channelID, currentPtr, m)
		if saveErr != nil {
			slog.Warn("huahua sync model failed", "model", m.ModelKey, "error", saveErr)
			result.Failed = append(result.Failed, m.ModelKey+"："+saveErr.Error())
			continue
		}
		// 排序：默认模型排在最前（上游创作端按 sortOrder 排列并默认选第一个），其余保持花花下发的顺序。
		if want := desiredSortOrder(m, index); item.SortOrder != want {
			if err := b.svc.UpdateAdminChannelModelSort(actor, channelID, item.ID, service.ChannelModelSortRequest{SortOrder: &want}); err != nil {
				result.Failed = append(result.Failed, m.ModelKey+"：排序 "+err.Error())
			} else {
				item.SortOrder = want
				if action == "unchanged" {
					action = "updated"
				}
			}
		}
		switch action {
		case "created":
			result.Created = append(result.Created, m.ModelKey)
		case "updated":
			result.Updated = append(result.Updated, m.ModelKey)
		default:
			result.Unchanged = append(result.Unchanged, m.ModelKey)
		}
		synced = append(synced, *item)
	}
	// 覆盖式：花花后台已下架的模型在官方渠道里停用（不删除，历史任务和账单仍可追溯）。
	for _, item := range existing {
		if wanted[item.ModelKey] || !item.Enabled {
			continue
		}
		if _, err := b.svc.SetAdminChannelModelEnabled(actor, channelID, item.ID, false); err != nil {
			result.Failed = append(result.Failed, item.ModelKey+"："+err.Error())
			continue
		}
		result.Disabled = append(result.Disabled, item.ModelKey)
	}
	result.LogicalModels = b.syncLogicalModels(actor, synced, existing, wanted)
	b.ensureEcommerceStages(actor, synced) // HC-17

	if _, err := b.ensureUserGroup(channelID); err != nil {
		return nil, fmt.Errorf("更新花花用户分组：%w", err)
	}
	if err := b.EnforceFeatureLockdown(); err != nil {
		return nil, err
	}
	result.SyncedAt = b.now().UTC()
	b.lastSync = result
	return result, nil
}

// resolveDefaults 合并 models[].isDefault 与顶层 defaultModels，得到每种能力至多一个默认模型。
// 顶层 defaultModels 优先；它指向的模型不在本次下发里时忽略。
func resolveDefaults(models []SyncModel, explicit map[string]string) map[string]string {
	present := make(map[string]string, len(models))
	for _, m := range models {
		present[m.ModelKey] = m.Capability
	}
	out := map[string]string{}
	for capability, key := range explicit {
		capability = normalizeSyncCapability(capability)
		key = strings.TrimSpace(key)
		if present[key] == capability {
			out[capability] = key
		}
	}
	for _, m := range models {
		if m.IsDefault {
			if _, taken := out[m.Capability]; !taken {
				out[m.Capability] = m.ModelKey
			}
		}
	}
	return out
}

func desiredSortOrder(m SyncModel, index int) int {
	if m.IsDefault {
		return 0
	}
	return (index + 1) * 10
}

var defaultModelTag = model.ChannelModelTag{Text: "默认", Color: "gold"}

func tagsFor(m SyncModel) []model.ChannelModelTag {
	if m.IsDefault {
		return []model.ChannelModelTag{defaultModelTag}
	}
	return []model.ChannelModelTag{}
}

func sameTags(a, b []model.ChannelModelTag) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dedupeSyncModels(input []SyncModel) []SyncModel {
	seen := map[string]bool{}
	out := make([]SyncModel, 0, len(input))
	for _, m := range input {
		m.ModelKey = strings.TrimPrefix(strings.TrimSpace(m.ModelKey), "models/")
		if m.ModelKey == "" || len(m.ModelKey) > 120 || seen[m.ModelKey] {
			continue
		}
		seen[m.ModelKey] = true
		m.Capability = normalizeSyncCapability(m.Capability)
		m.DisplayName = clampRunes(m.DisplayName, 160)
		if m.DisplayName == "" {
			m.DisplayName = m.ModelKey
		}
		out = append(out, m)
	}
	return out
}

// upsertOfficialChannel 建立或更新花花官方系统渠道。渠道 ID 固定为 CHANNEL_HUAHUA_OFFICIAL，
// 与旧版引擎一致：老用户数据目录里的同名渠道直接沿用，core-engine 的集成测试也按这个 ID 断言。
func (b *Bridge) upsertOfficialChannel(actor *model.User, name, baseURL, apiKey string) (string, bool, bool, error) {
	created, err := b.ensureOfficialChannelRow(name)
	if err != nil {
		return "", false, false, err
	}
	enabled := true
	current, err := b.svc.SystemChannel(OfficialChannelID)
	if err != nil {
		// 已停用的渠道 SystemChannel 读不到：按原始记录处理，强制走一次更新把它重新启用。
		var raw model.ModelChannel
		if dbErr := b.db.Where("id = ?", OfficialChannelID).First(&raw).Error; dbErr != nil {
			return "", false, false, err
		}
		current = &raw
		current.APIKey = "\x00unknown"
	}
	if current.Name == name && current.BaseURL == baseURL && current.APIKey == apiKey && current.Enabled {
		return OfficialChannelID, created, false, nil
	}
	// 地址、密钥加密、网站归属、媒体传输等一律走上游的更新逻辑。
	req := service.ChannelRequest{ExpectedUpdatedAt: current.UpdatedAt, Name: name, BaseURL: baseURL, APIKey: apiKey, Enabled: &enabled}
	if _, err := b.svc.UpdateSystemChannel(actor, OfficialChannelID, req); err != nil {
		return "", false, false, err
	}
	return OfficialChannelID, created, !created, nil
}

// ensureOfficialChannelRow 保证固定 ID 的官方渠道记录存在（含被软删除后恢复）。新建时只写占位，
// 随后由 UpdateSystemChannel 按上游规则填好地址和加密后的密钥。
func (b *Bridge) ensureOfficialChannelRow(name string) (bool, error) {
	var existing model.ModelChannel
	err := b.db.Unscoped().Where("id = ?", OfficialChannelID).First(&existing).Error
	switch {
	case err == nil:
		updates := map[string]any{}
		if existing.DeletedAt.Valid {
			updates["deleted_at"] = nil
		}
		if existing.Scope != model.ChannelScopeSystem {
			updates["scope"] = model.ChannelScopeSystem
		}
		if len(updates) > 0 {
			updates["updated_at"] = b.now()
			if err := b.db.Unscoped().Model(&model.ModelChannel{}).Where("id = ?", OfficialChannelID).Updates(updates).Error; err != nil {
				return false, err
			}
		}
		return false, nil
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return false, err
	}
	now := b.now()
	row := model.ModelChannel{
		ID: OfficialChannelID, UserID: SystemActorID, Scope: model.ChannelScopeSystem, Enabled: false,
		Name: name, BaseURL: "", APIFormat: "openai", ModelsJSON: "[]", HeadersJSON: "[]",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := b.db.Create(&row).Error; err != nil {
		return false, err
	}
	return true, nil
}

// officialChannelID 返回花花官方渠道 ID；还没同步过时返回空串。
func (b *Bridge) officialChannelID() (string, error) {
	var count int64
	if err := b.db.Model(&model.ModelChannel{}).Where("id = ? AND scope = ?", OfficialChannelID, model.ChannelScopeSystem).Count(&count).Error; err != nil {
		return "", err
	}
	if count == 0 {
		return "", nil
	}
	return OfficialChannelID, nil
}

// saveModel 新建或更新一个官方渠道模型；内容不变时不写库，避免每次同步都抬高价格版本。
func (b *Bridge) saveModel(actor *model.User, channelID string, current *model.ChannelModel, m SyncModel) (*model.ChannelModel, string, error) {
	protocol := ProtocolForCapability(m.Capability)
	if current != nil && current.Enabled && current.DisplayName == m.DisplayName && current.Capability == m.Capability &&
		current.Protocol == protocol && sameTags(current.Tags, tagsFor(m)) && b.pricesMatch(current, m) && !imageTierMissing(current) && !textVisionStale(current, m.SupportsImageInput) {
		return current, "unchanged", nil
	}
	enabled := true
	explicit := false
	billingModes := []string{billingModeFor(m), "fixed_request"}
	var lastErr error
	for i, mode := range billingModes {
		if i > 0 && mode == billingModes[0] {
			continue
		}
		req := service.ChannelModelRequest{
			ProtocolSelectionExplicit: &explicit,
			ModelKey:                  m.ModelKey,
			ProviderModelKey:          m.ModelKey,
			DisplayName:               m.DisplayName,
			Tags:                      tagsFor(m),
			Description:               "花花官方统一算力网关提供，按花花积分计费",
			Capability:                m.Capability,
			Protocol:                  string(protocol),
			Enabled:                   &enabled,
			PriceConfigured:           true,
		}
		if m.Capability != "audio" {
			// 能力参数（上下文、尺寸、时长、比例等）用上游按协议给出的默认预设。
			req.CapabilityConfig = capabilityConfigFor(string(protocol), m.ModelKey, m.SupportsImageInput)
		}
		applyPrices(&req, mode, m)
		id := ""
		if current != nil {
			id = current.ID
			req.ExpectedUpdatedAt = current.UpdatedAt
			req.ExpectedPriceVersion = current.PriceVersion
		}
		item, err := b.svc.SaveAdminChannelModel(actor, channelID, id, req)
		if err == nil {
			if current == nil {
				return item, "created", nil
			}
			return item, "updated", nil
		}
		lastErr = err
	}
	return nil, "", lastErr
}

func billingModeFor(m SyncModel) string {
	mode := strings.TrimSpace(m.BillingMode)
	switch m.Capability {
	case "text":
		if mode == "" {
			return "token"
		}
	case "video":
		if mode == "" {
			return "per_second"
		}
	}
	if mode == "" {
		return "fixed_request"
	}
	return mode
}

func applyPrices(req *service.ChannelModelRequest, mode string, m SyncModel) {
	req.BillingMode = mode
	switch mode {
	case "token":
		req.InputTokenPriceMicrocredits = positiveOr(m.InputTokenPriceMicrocredits, m.UnitPriceMicrocredits)
		req.OutputTokenPriceMicrocredits = positiveOr(m.OutputTokenPriceMicrocredits, req.InputTokenPriceMicrocredits)
	default:
		req.UnitPriceMicrocredits = positiveOr(m.UnitPriceMicrocredits, m.InputTokenPriceMicrocredits)
	}
}

func positiveOr(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 1
}

// pricesMatch 判断已存模型的价格档是否与同步内容一致（同步写入的是单个默认价格档）。
func (b *Bridge) pricesMatch(current *model.ChannelModel, m SyncModel) bool {
	want := service.ChannelModelRequest{}
	applyPrices(&want, billingModeFor(m), m)
	if current.BillingMode != want.BillingMode {
		// 首选计费方式被上游拒绝时会退回 fixed_request。
		fallback := service.ChannelModelRequest{}
		applyPrices(&fallback, "fixed_request", m)
		if current.BillingMode != fallback.BillingMode {
			return false
		}
		want = fallback
	}
	return current.UnitPriceMicrocredits == want.UnitPriceMicrocredits &&
		current.InputTokenPriceMicrocredits == want.InputTokenPriceMicrocredits &&
		current.OutputTokenPriceMicrocredits == want.OutputTokenPriceMicrocredits
}

var logicalCodeSanitizer = regexp.MustCompile(`[^a-z0-9._-]+`)

// LogicalModelCode 是官方渠道模型投影出的上游前台模型编码。
func LogicalModelCode(modelKey string) string {
	code := logicalCodeSanitizer.ReplaceAllString(strings.ToLower(strings.TrimSpace(modelKey)), "-")
	code = strings.Trim(code, "-")
	code = "huahua-" + code
	if len(code) > 80 {
		code = code[:71] + "-" + shortHash(modelKey)
	}
	return code
}

// syncLogicalModels 把官方渠道模型投影为上游“前台模型”（逻辑模型），路由只指向官方渠道模型。
// 投影失败不影响渠道模型同步（创作端目录以渠道模型为准），只记日志。返回启用中的投影数量。
func (b *Bridge) syncLogicalModels(actor *model.User, synced []model.ChannelModel, existing []model.ChannelModel, wanted map[string]bool) int {
	active := 0
	for _, cm := range synced {
		var current model.LogicalModel
		err := b.db.Where("source_channel_model_id = ? AND archived_at IS NULL", cm.ID).First(&current).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Warn("huahua logical model lookup failed", "model", cm.ModelKey, "error", err)
			continue
		}
		id := ""
		if err == nil {
			id = current.ID
			if current.Enabled && current.Name == cm.DisplayName && current.UpdatedAt.After(cm.UpdatedAt) {
				active++
				continue
			}
		}
		req := service.LogicalModelRequest{
			Code: LogicalModelCode(cm.ModelKey), Name: cm.DisplayName, Capability: cm.Capability,
			Description: cm.Description, Enabled: true, SourceChannelModelID: cm.ID,
		}
		if _, saveErr := b.svc.SaveAdminLogicalModel(actor, id, req); saveErr != nil {
			slog.Warn("huahua logical model projection failed", "model", cm.ModelKey, "error", saveErr)
			continue
		}
		active++
	}
	// 停用已下架模型的投影。
	for _, cm := range existing {
		if wanted[cm.ModelKey] {
			continue
		}
		var current model.LogicalModel
		if err := b.db.Where("source_channel_model_id = ? AND archived_at IS NULL AND enabled = ?", cm.ID, true).First(&current).Error; err != nil {
			continue
		}
		if err := b.db.Model(&model.LogicalModel{}).Where("id = ?", current.ID).Updates(map[string]any{"enabled": false, "updated_at": b.now()}).Error; err != nil {
			slog.Warn("huahua logical model disable failed", "model", cm.ModelKey, "error", err)
		}
	}
	return active
}

// ensureUserGroup 保证花花用户分组存在，并且只绑定花花官方渠道。channelID 为空时只建分组不改绑定。
func (b *Bridge) ensureUserGroup(channelID string) (*model.UserGroup, error) {
	actor, err := b.systemActor()
	if err != nil {
		return nil, err
	}
	var group model.UserGroup
	err = b.db.Where("code = ?", UserGroupCode).First(&group).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		req := service.UserGroupRequest{
			Code: UserGroupCode, Name: "花花用户", Description: "花花工具箱单点登录用户：只可使用花花官方统一算力网关",
			BadgeStyle: "none", AllChannels: false, ChannelIDs: nonEmpty(channelID),
		}
		b.copyDefaultGroupRates(&req)
		view, createErr := b.svc.CreateUserGroup(actor, req)
		if createErr != nil {
			return nil, createErr
		}
		return &view.UserGroup, nil
	}
	if channelID == "" {
		return &group, nil
	}
	var bindings []model.UserGroupChannel
	if err := b.db.Where("group_id = ?", group.ID).Find(&bindings).Error; err != nil {
		return nil, err
	}
	if !group.AllChannels && len(bindings) == 1 && bindings[0].ChannelID == channelID {
		return &group, nil
	}
	var overrides []model.UserGroupModelOverride
	_ = json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides)
	req := service.UserGroupRequest{
		Code: group.Code, Name: group.Name, Description: group.Description, BadgeLabel: group.BadgeLabel, BadgeStyle: group.BadgeStyle,
		SortOrder: group.SortOrder, RatioBasisPoints: group.RatioBasisPoints, PointsPerUSD: group.PointsPerUSD, PointsPerCNY: group.PointsPerCNY,
		AllChannels: false, ChannelIDs: []string{channelID}, ModelOverrides: overrides,
	}
	view, err := b.svc.UpdateUserGroup(actor, group.ID, req)
	if err != nil {
		return nil, err
	}
	return &view.UserGroup, nil
}

func (b *Bridge) copyDefaultGroupRates(req *service.UserGroupRequest) {
	req.RatioBasisPoints = 10_000
	var def model.UserGroup
	if err := b.db.Where("code = ?", model.DefaultUserGroupCode).First(&def).Error; err == nil {
		req.RatioBasisPoints, req.PointsPerUSD, req.PointsPerCNY = def.RatioBasisPoints, def.PointsPerUSD, def.PointsPerCNY
	}
	if req.RatioBasisPoints <= 0 {
		req.RatioBasisPoints = 10_000
	}
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
