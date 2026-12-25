// Package huahua 是花花工具箱与画布引擎（上游 open-ai-canvas 后端）之间的对接层。
//
// 引擎由花花 core-engine 作为 sidecar 拉起，core-engine 反代 /yingce-canvas/api/* 到引擎 /api/*，
// 并在每个请求上注入 X-Huahua-* 身份头和共享密钥 X-Huahua-SSO-Secret。本包负责：
//   - 单点登录：校验密钥，按花花账号自动建立/对应本地用户与会话，角色映射；
//   - POST /api/internal/huahua-sync：把花花站长后台的官方渠道与模型覆盖式同步进引擎；
//   - 关闭注册、找回密码、短信/邮箱登录、用户自建渠道、上游支付充值；
//   - 站长（管理员）以外的账号访问 /api/admin/* 一律拒绝。
//
// 只有设置了环境变量 HUAHUA_YINGCE_SSO_SECRET 时才启用；未设置时引擎保持上游原样行为。
package huahua

import (
	"os"
	"strings"
)

const (
	// EnvSSOSecret 是 core-engine 下发给引擎的共享密钥环境变量。
	EnvSSOSecret = "HUAHUA_YINGCE_SSO_SECRET"

	HeaderSSOSecret   = "X-Huahua-SSO-Secret"
	HeaderUserID      = "X-Huahua-User-ID"
	HeaderUsername    = "X-Huahua-Username"
	HeaderDisplayName = "X-Huahua-Display-Name"
	HeaderRole        = "X-Huahua-Role"
	// HeaderExpectedUser 是上游前端用于检测账号切换的请求头。
	HeaderExpectedUser = "X-Canvas-Expected-User"

	// IdentityProvider 是 user_identities 表里花花账号的 provider 值，subject 为花花用户 ID。
	IdentityProvider = "huahua"
	// UserGroupCode 是花花普通用户所在的上游用户分组：只绑定花花官方渠道。
	UserGroupCode = "huahua"
	// SystemActorID 是执行同步等后台操作的内部管理员账号，不能登录。
	SystemActorID = "huahua-system"

	// SyncPath 是 core-engine 下发官方渠道与模型的内部接口。
	SyncPath = "/api/internal/huahua-sync"
	// StatusPath 返回对接层状态（需要密钥），用于排障和端到端测试。
	StatusPath = "/api/internal/huahua-status"

	// OfficialChannelID 是花花官方渠道的固定 ID，与旧版 yingce-engine 相同（见 HC-02-旧引擎接口.md）。
	OfficialChannelID = "CHANNEL_HUAHUA_OFFICIAL"
	// DefaultChannelName 是官方渠道的默认名称。
	DefaultChannelName = "花花官方统一算力网关"
)

// Config 是对接层配置。
type Config struct {
	// SSOSecret 为空表示未启用花花对接。
	SSOSecret string
}

// ConfigFromEnv 读取环境变量。
func ConfigFromEnv() Config {
	return Config{SSOSecret: strings.TrimSpace(os.Getenv(EnvSSOSecret))}
}

// Enabled 表示是否启用花花对接。
func (c Config) Enabled() bool { return c.SSOSecret != "" }

// IsAdminRole 判断花花传来的角色是否是管理员类角色（站长）。
func IsAdminRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", "administrator", "webmaster", "site_admin", "siteadmin", "superadmin", "super_admin", "owner", "root", "站长", "管理员":
		return true
	default:
		return false
	}
}
