package huahua

import (
	"net/http"
	"strings"
)

// HC-17：画布运维（上游 /admin）里由花花统一管理的配置，对站长也只读。
// 前端已把这些页面换成说明页（apps/huahua-canvas-ui/src/huahua/admin-ops.tsx），这里保证直接调接口也改不了：
// 改了要么没有任何效果（上游积分、支付、注册），要么会和花花的下发配置打架（渠道、模型、用户分组、在线升级）。

const (
	adminModelManagedMessage   = "模型、请求协议和售价由花花站长后台「花花画布 → 模型与同步」统一配置并自动同步，请在花花站长后台修改"
	adminUpgradeManagedMessage = "花花画布随花花工具箱安装包一起升级，不支持在这里单独在线更新"
)

var adminManagedPrefixes = []struct{ prefix, message string }{
	// 渠道、模型、协议、上游价格
	{"/api/admin/channels", adminModelManagedMessage},
	{"/api/admin/channel-websites", adminModelManagedMessage},
	{"/api/admin/channel-models", adminModelManagedMessage},
	{"/api/admin/provider-catalog", adminModelManagedMessage},
	{"/api/admin/logical-models", adminModelManagedMessage},
	{"/api/admin/model-pricings", adminModelManagedMessage},
	{"/api/admin/model-group-order", adminModelManagedMessage},
	{"/api/admin/request-protocols", adminModelManagedMessage},
	// 积分、支付、会员、兑换码、返佣、用户分组
	{"/api/admin/payments", paymentManagedMessage},
	{"/api/admin/membership", paymentManagedMessage},
	{"/api/admin/redeem-batches", paymentManagedMessage},
	{"/api/admin/referral", paymentManagedMessage},
	{"/api/admin/billing-orders", paymentManagedMessage},
	{"/api/admin/user-groups", paymentManagedMessage},
	{"/api/admin/settings/referral", paymentManagedMessage},
	{"/api/admin/settings/credits", paymentManagedMessage},
	{"/api/admin/settings/billing-auto-refund", paymentManagedMessage},
	// 账号：注册、第三方登录、验证码、短信、邮件
	{"/api/admin/settings/registration", accountManagedMessage},
	{"/api/admin/settings/linuxdo", accountManagedMessage},
	{"/api/admin/settings/wechat", accountManagedMessage},
	{"/api/admin/settings/captcha", accountManagedMessage},
	{"/api/admin/settings/auth-policy", accountManagedMessage},
	{"/api/admin/settings/email", accountManagedMessage},
	{"/api/admin/sms", accountManagedMessage},
	// 上游在线升级
	{"/api/admin/system-update", adminUpgradeManagedMessage},
}

// adminManagedWrite 判断站长的写请求是否属于花花统一管理的配置；读请求一律放行。
func adminManagedWrite(method, path string) (string, bool) {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return "", false
	}
	p := strings.TrimRight(path, "/")
	for _, item := range adminManagedPrefixes {
		if p == item.prefix || strings.HasPrefix(p, item.prefix+"/") {
			return item.message, true
		}
	}
	// 画布账号由单点登录建立；积分在花花账本里。停用、启用账号仍可用。
	if p == "/api/admin/users" {
		return accountManagedMessage, true
	}
	if rest, ok := strings.CutPrefix(p, "/api/admin/users/"); ok {
		if strings.HasSuffix(rest, "/credits/adjust") {
			return paymentManagedMessage, true
		}
		if rest == SystemActorID || strings.HasPrefix(rest, SystemActorID+"/") {
			return "这是花花工具箱同步用的内部账号，不能修改或停用", true
		}
	}
	return "", false
}
