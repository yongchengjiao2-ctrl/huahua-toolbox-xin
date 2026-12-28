package main

// HC-23：「本地连接」桌面客户端（yingce-bridge）的根路径接口。
// 客户端只认「站点根地址」，固定请求 <站点>/api/bridge/…，配对时在浏览器打开 <站点>/bridge/pair?code=…
// （上游前后端同源、部署在根路径的约定）。花花把画布挂在 /yingce-canvas 下，不转发的话配对第一步就是 404。
//
// 只转发客户端自己用的接口：配对凭一次性设备码和设备密钥签名，/v1/* 凭设备令牌，都由引擎校验。
// 不注入任何花花身份，也丢掉浏览器带来的 Cookie；网页侧的设备、任务、授权接口仍走 /yingce-canvas/api/bridge/*。

import (
	"net/http"
	"net/http/httputil"
	"regexp"
	"strings"
)

// yingceDevicePaths 逐个列出客户端调用的接口：配对、令牌续期、长连接、本机 MCP、产物上传下载，
// 以及方舟真人认证完成后手机浏览器的回跳（凭一次性 state 校验，手机上没有花花登录态；上游要求回调只能填站点根地址）。
// 登录网关据此放行，凭证由引擎校验，所以只写精确的方法和路径，不写前缀。与引擎 internal/huahua/local_bridge.go 保持一致。
var yingceDevicePaths = map[string]*regexp.Regexp{
	"GET":  regexp.MustCompile(`^/api/(?:bridge/(?:download/skill\.md|v1/(?:connect|whoami|artifacts/[\w-]+/download|mcp/(?:canvases(?:/[^/]+)?|assets|tasks/[^/]+)))|ark-portraits/callback/[^/]+)$`),
	"POST": regexp.MustCompile(`^/api/bridge/(?:device-authorizations(?:/token)?|device-tokens/refresh|v1/(?:unpair|mcp/canvases/[^/]+/ops))$`),
	"PUT":  regexp.MustCompile(`^/api/bridge/v1/artifacts/[\w-]+/upload$`),
}

func isYingceBridgeDevicePath(method, path string) bool {
	pattern := yingceDevicePaths[method]
	return pattern != nil && pattern.MatchString(path)
}

// yingceSignedResource 是引擎签名的素材地址，自带签名和有效期。
var yingceSignedResource = regexp.MustCompile(`^/api/public/resources/[\w-]+/file(?:/[^/]+)?$`)

// isCanvasSelfAuthRequest 判断请求是否由画布引擎自己校验凭证（签名、设备令牌、一次性状态码），登录网关不拦。
// 画布的其余接口都在 /yingce-canvas 下，由那里按登录身份处理。
func isCanvasSelfAuthRequest(method, path string) bool {
	if (method == http.MethodGet || method == http.MethodHead) && yingceSignedResource.MatchString(path) {
		return true
	}
	return isYingceBridgeDevicePath(method, path)
}

func registerYingceBridgeRoutes(mux *http.ServeMux, ensure func(*http.Request) (*httputil.ReverseProxy, error), ssoSecret string) {
	for _, page := range []string{"/bridge/pair", "/ark-portrait/result"} { // 配对页、真人认证结果页
		mux.HandleFunc(page, func(w http.ResponseWriter, r *http.Request) {
			target := "/yingce-canvas" + page
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
		})
	}
	forward := func(w http.ResponseWriter, r *http.Request) {
		if !isYingceBridgeDevicePath(r.Method, r.URL.Path) {
			writeCanvasEnvelope(w, http.StatusNotFound, nil, "接口不存在")
			return
		}
		proxy, err := ensure(r)
		if err != nil || proxy == nil {
			writeCanvasEnvelope(w, http.StatusServiceUnavailable, nil, "花花画布引擎未就绪，请稍后重试")
			return
		}
		outReq := r.Clone(r.Context())
		outReq.RequestURI = ""
		for name := range outReq.Header {
			if strings.HasPrefix(name, "X-Huahua-") || name == "Cookie" || name == "X-Forwarded-Host" {
				outReq.Header.Del(name)
			}
		}
		outReq.Header.Set("X-Huahua-SSO-Secret", ssoSecret)
		outReq.Header.Set("X-Forwarded-Host", r.Host) // 引擎据此给出上传、下载地址
		proxy.ServeHTTP(w, outReq)
	}
	mux.HandleFunc("/api/bridge/", forward)
	mux.HandleFunc("/api/ark-portraits/callback/", forward)
}
