package main

import (
	"os"
	"strings"
	"testing"
)

// HC-14：引擎启动参数不得整体放开内网（SSRF），只放行本机。
func TestYingceSidecarDoesNotOpenPrivateNetwork(t *testing.T) {
	source, err := os.ReadFile("yingce_canvas_sidecar.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(source), `"CANVAS_ALLOW_PRIVATE_UPSTREAMS=true"`) {
		t.Fatal("sidecar 不得设置 CANVAS_ALLOW_PRIVATE_UPSTREAMS=true")
	}
	if !strings.Contains(string(source), `"CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=127.0.0.1,localhost"`) {
		t.Fatal("官方网关所在的本机地址必须放行")
	}
}
