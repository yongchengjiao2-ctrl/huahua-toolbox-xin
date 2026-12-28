package huahua_test

import (
	"testing"

	"yingce/backend/internal/huahua"
)

// HC-23：只有桌面客户端自己用的接口免花花身份，网页侧的设备、任务、授权接口仍要登录。
func TestBridgeDevicePath(t *testing.T) {
	for _, item := range [][2]string{{"GET", "/api/bridge/download/skill.md"}, {"POST", "/api/bridge/device-authorizations"}, {"POST", "/api/bridge/device-authorizations/token"}, {"POST", "/api/bridge/device-tokens/refresh"}, {"GET", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/v1/mcp/canvases"}, {"POST", "/api/bridge/v1/mcp/canvases/c1/ops"}, {"PUT", "/api/bridge/v1/artifacts/a1/upload"}, {"GET", "/api/ark-portraits/callback/state1"}} {
		if !huahua.IsBridgeDevicePath(item[0], item[1]) {
			t.Errorf("%v 应按设备接口放行", item)
		}
	}
	for _, item := range [][2]string{{"GET", "/api/bridge/devices"}, {"POST", "/api/bridge/jobs"}, {"POST", "/api/bridge/session-grants"}, {"POST", "/api/bridge/device-authorizations/approve"}, {"GET", "/api/bridge/device-authorizations/preview"}, {"GET", "/api/admin/users"}, {"POST", "/api/ark-portraits/sessions"}, {"GET", "/api/bridge/v1"}, {"POST", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/v1/other"}, {"GET", "/api/bridge/v1/whoami/x"}} {
		if huahua.IsBridgeDevicePath(item[0], item[1]) {
			t.Errorf("%v 不应跳过花花身份", item)
		}
	}
}
