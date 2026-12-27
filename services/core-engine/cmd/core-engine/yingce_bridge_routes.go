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
	"strings"
)

// isYingceBridgeDevicePath 与引擎 internal/huahua/local_bridge.go 的 IsBridgeDevicePath 保持一致。
func isYingceBridgeDevicePath(method, path string) bool {
	switch path {
	case "/api/bridge/download/skill.md":
		return method == http.MethodGet
	case "/api/bridge/device-authorizations", "/api/bridge/device-authorizations/token", "/api/bridge/device-tokens/refresh":
		return method == http.MethodPost
	}
	return strings.HasPrefix(path, "/api/bridge/v1/")
}

func registerYingceBridgeRoutes(mux *http.ServeMux, ensure func(*http.Request) (*httputil.ReverseProxy, error), ssoSecret string) {
	mux.HandleFunc("/bridge/pair", func(w http.ResponseWriter, r *http.Request) {
		target := "/yingce-canvas/bridge/pair"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
	})
	mux.HandleFunc("/api/bridge/", func(w http.ResponseWriter, r *http.Request) {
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
	})
}
