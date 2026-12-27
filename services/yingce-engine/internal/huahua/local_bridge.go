package huahua

import (
	"net/http"
	"strings"
)

// TrustedHostKey 是请求上下文里「用户实际访问的域名」：core-engine 反代后 Host 变成引擎的本机地址，
// 原域名放在 X-Forwarded-Host，只有密钥校验通过才采信（handler.huahuaRequestHost 读取）。
const TrustedHostKey = "huahua.publicHost"

// IsBridgeDevicePath 判断是否为「本地连接」桌面客户端直接调用的接口（HC-23）。
// 客户端是独立程序，没有花花登录态：配对接口凭一次性设备码和设备密钥签名，/v1/* 凭设备令牌，都由上游自己校验，
// 所以不映射花花身份。网页侧的设备、任务、授权接口不在这里，仍要求花花账号。
// 与 core-engine 的 yingce_bridge_routes.go 保持一致。
func IsBridgeDevicePath(method, path string) bool {
	switch path {
	case "/api/bridge/download/skill.md":
		return method == http.MethodGet
	case "/api/bridge/device-authorizations", "/api/bridge/device-authorizations/token", "/api/bridge/device-tokens/refresh":
		return method == http.MethodPost
	}
	// 方舟真人认证完成后手机浏览器回跳，凭一次性 state 校验，手机上没有花花登录态。
	if method == http.MethodGet && strings.HasPrefix(path, "/api/ark-portraits/callback/") {
		return true
	}
	return strings.HasPrefix(path, "/api/bridge/v1/")
}
