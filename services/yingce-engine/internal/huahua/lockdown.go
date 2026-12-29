package huahua

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	accountManagedMessage          = "花花画布使用花花工具箱账号登录，注册、登录、找回密码和账号绑定请在花花工具箱中操作"
	paymentManagedMessage          = "花花画布的积分、充值和会员统一使用花花工具箱的积分账户，请到花花工具箱充值中心操作"
	channelManagedMessage          = "模型通道与密钥由花花总控后台统一配置，用户端仅需选择常用模型"
	customChannelMessage           = "花花画布不支持自建渠道和自填 Key，模型由花花官方统一算力网关提供"
	adminOnlyMessage               = "画布后台仅对花花站长开放"
	officialChannelReadonlyMessage = "花花官方渠道由花花站长后台统一管理并自动同步，请在花花站长后台修改"
)

// lockdownMessage 判断请求是否属于花花模式下关闭的入口；对所有角色一律生效。
func lockdownMessage(method, path string) (string, bool) {
	p := strings.TrimRight(path, "/")
	// 账号：注册、登录、验证码、找回密码、第三方登录与绑定。
	switch p {
	case "/api/auth/register", "/api/auth/login", "/api/auth/email-code",
		"/api/auth/password-reset-code", "/api/auth/password-reset",
		"/api/auth/verification", "/api/auth/verification/login", "/api/auth/verification/bind",
		"/api/auth/profile/password", "/api/auth/profile/email-code", "/api/auth/profile/email",
		"/oauth/linuxdo/callback":
		return accountManagedMessage, true
	}
	for _, prefix := range []string{
		"/api/auth/linuxdo/", "/api/auth/oidc/", "/api/auth/wechat/",
		"/api/auth/profile/wechat/", "/api/auth/profile/linuxdo/",
	} {
		if strings.HasPrefix(p+"/", prefix) {
			return accountManagedMessage, true
		}
	}
	// 上游支付、充值、会员购买、兑换码、签到、邀请返佣。
	if p == "/api/payments" || strings.HasPrefix(p, "/api/payments/") ||
		p == "/api/wallet/redeem" || p == "/api/wallet/checkin" ||
		p == "/api/referral" || strings.HasPrefix(p, "/api/referral/") ||
		(strings.HasPrefix(p, "/api/teams/") && strings.HasSuffix(p, "/wallet/recharge")) {
		return paymentManagedMessage, true
	}
	// 用户自建渠道与自填 Key。
	if p == "/api/ai/custom" || p == "/api/ai/models" {
		return customChannelMessage, true
	}
	return "", false
}

func isAdminPath(path string) bool {
	return path == "/api/admin" || strings.HasPrefix(path, "/api/admin/")
}

// isUserChannelWrite 与 core-engine 的拦截保持一致：普通用户不能写 /api/channels*。
func isUserChannelWrite(method, path string) bool {
	if !(path == "/api/channels" || strings.HasPrefix(path, "/api/channels/")) {
		return false
	}
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// isOfficialChannelWrite 阻止在画布后台改动或删除花花官方渠道及其模型（只读）。
func (b *Bridge) isOfficialChannelWrite(method, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	const prefix = "/api/admin/channels/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	channelID := strings.SplitN(strings.TrimPrefix(path, prefix), "/", 2)[0]
	if channelID == "" {
		return false
	}
	official, err := b.officialChannelID()
	return err == nil && official != "" && channelID == official
}

// serveAuthSettings 报告所有自助账号入口均关闭，前端据此隐藏注册、找回密码、短信/邮箱登录。
func (b *Bridge) serveAuthSettings(c *gin.Context) {
	settings, err := b.svc.PublicAuthSettings()
	if err != nil || settings == nil {
		settings = &service.PublicAuthSettings{}
	}
	result := *settings
	result.SMSLogin, result.SMSPasswordReset, result.EmailLogin = false, false, false
	result.SMSRegistration, result.EmailRegistration, result.SMSAndEmailRegistration = false, false, false
	result.SMSBindingAvailable, result.EmailBindingAvailable = false, false
	result.FirstUser, result.RegistrationEnabled = false, false
	result.LinuxDOEnabled, result.WechatEnabled, result.OIDCEnabled = false, false, false
	result.EmailEnabled, result.EmailCodeRequired, result.EmailRequired, result.EmailVerificationRequired = false, false, false, false
	result.LoginMode = "modal"
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": result, "msg": "ok"})
	c.Abort()
}

// lockedFeatures 是花花模式锁定的功能开关（json 字段名）。
var lockedFeatures = map[string]bool{
	"welcomeEnabled":        false, // 画布嵌在花花工具箱里打开，不显示上游的欢迎/落地页（与旧引擎一致）
	"creditsEnabled":        false, // 积分走花花账本与官方算力网关，引擎内不重复计费
	"customChannelsEnabled": false, // 不允许自建渠道、自填 Key
	"frontendModelsEnabled": false, // 不允许浏览器直连模型
	"teamsEnabled":          true,  // HC-09：团队来自花花团队（自动同步），团队空间始终可用
}

// huahuaFeatureDefaults 是花花版与上游默认值不同、但站长可以改的开关（HC-11）。
// 只在第一次（标记 huahuaFeatureDefaultsKey 不存在时）写入一次；之后站长关掉就一直关着。
// 图片 / 视频工作台：上游默认关闭等站长开；花花的模型与计费都已由官方网关统一配置好，工作台的出品场景也是内置的，
// 默认关闭会让侧栏「图片生成 / 视频生成」和创作首页的两个工作台卡片对所有用户都打不开。
var huahuaFeatureDefaults = map[string]bool{
	"imageWorkbenchEnabled": true,
	"videoWorkbenchEnabled": true,
}

const huahuaFeatureDefaultsKey = "huahua_feature_defaults_v1"

// huahuaFeatureDefaultsV2（HC-17）：电商 Agent 与商品视频。上游默认关闭，是因为要站长先选阶段模型；
// 花花的模型统一下发，阶段模型由 ensureEcommerceStages 自动选好，所以默认打开。规则同上：只写一次，站长关掉就一直关着。
var huahuaFeatureDefaultsV2 = map[string]bool{
	"ecommerceEnabled":      true,
	"ecommerceVideoEnabled": true,
}

const huahuaFeatureDefaultsV2Key = "huahua_feature_defaults_v2"

// EnforceFeatureLockdown 把花花模式要求关闭的功能写入上游功能开关；其余开关保持站长的设置。
func (b *Bridge) EnforceFeatureLockdown() error {
	var setting model.SystemSetting
	err := b.db.Where(&model.SystemSetting{Key: featureAvailabilityKey}).First(&setting).Error
	values := map[string]any{}
	switch {
	case err == nil:
		if strings.TrimSpace(setting.ValueJSON) != "" {
			if jsonErr := json.Unmarshal([]byte(setting.ValueJSON), &values); jsonErr != nil {
				values = map[string]any{}
			}
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
		encoded, _ := json.Marshal(platform.DefaultFeatureAvailability())
		_ = json.Unmarshal(encoded, &values)
		setting = model.SystemSetting{Key: featureAvailabilityKey}
	default:
		return err
	}
	if len(values) == 0 {
		encoded, _ := json.Marshal(platform.DefaultFeatureAvailability())
		_ = json.Unmarshal(encoded, &values)
	}
	changed := setting.ValueJSON == ""
	var applied []string // 本次要写入标记的默认值批次
	for _, batch := range []struct {
		key    string
		values map[string]bool
	}{{huahuaFeatureDefaultsKey, huahuaFeatureDefaults}, {huahuaFeatureDefaultsV2Key, huahuaFeatureDefaultsV2}} {
		var marker model.SystemSetting
		markerErr := b.db.Where(&model.SystemSetting{Key: batch.key}).First(&marker).Error
		if markerErr == nil {
			continue
		}
		if !errors.Is(markerErr, gorm.ErrRecordNotFound) {
			return markerErr
		}
		applied = append(applied, batch.key)
		for key, want := range batch.values {
			if current, ok := values[key].(bool); !ok || current != want {
				values[key] = want
				changed = true
			}
		}
	}
	for key, want := range lockedFeatures {
		if current, ok := values[key].(bool); !ok || current != want {
			values[key] = want
			changed = true
		}
	}
	if changed {
		encoded, err := json.Marshal(values)
		if err != nil {
			return err
		}
		setting.ValueJSON = string(encoded)
		setting.UpdatedBy = SystemActorID
		if err := b.db.Save(&setting).Error; err != nil {
			return err
		}
	}
	for _, key := range applied {
		if err := b.db.Save(&model.SystemSetting{Key: key, ValueJSON: `{"applied":true}`, UpdatedBy: SystemActorID}).Error; err != nil {
			return err
		}
	}
	return nil
}

const featureAvailabilityKey = "feature_availability"
