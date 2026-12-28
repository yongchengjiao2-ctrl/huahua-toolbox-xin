package huahua

import "regexp"

// TrustedHostKey 是请求上下文里「用户实际访问的域名」：core-engine 反代后 Host 变成引擎的本机地址，
// 原域名放在 X-Forwarded-Host，只有密钥校验通过才采信（handler.huahuaRequestHost 读取）。
const TrustedHostKey = "huahua.publicHost"

var bridgeDevicePaths = map[string]*regexp.Regexp{
	"GET":  regexp.MustCompile(`^/api/(?:bridge/(?:download/skill\.md|v1/(?:connect|whoami|artifacts/[\w-]+/download|mcp/(?:canvases(?:/[^/]+)?|assets|tasks/[^/]+)))|ark-portraits/callback/[^/]+)$`),
	"POST": regexp.MustCompile(`^/api/bridge/(?:device-authorizations(?:/token)?|device-tokens/refresh|v1/(?:unpair|mcp/canvases/[^/]+/ops))$`),
	"PUT":  regexp.MustCompile(`^/api/bridge/v1/artifacts/[\w-]+/upload$`),
}

// IsBridgeDevicePath 判断是否为「本地连接」桌面客户端直接调用的接口（HC-23）。
// 客户端是独立程序，没有花花登录态：逐个列出，不写前缀。配对接口凭一次性设备码和设备密钥签名，/v1/* 凭设备令牌，都由上游自己校验，
// 所以不映射花花身份。网页侧的设备、任务、授权接口不在这里，仍要求花花账号。
// 与 core-engine 的 yingce_bridge_routes.go 保持一致。
func IsBridgeDevicePath(method, path string) bool {
	pattern := bridgeDevicePaths[method]
	return pattern != nil && pattern.MatchString(path)
}
