package main

import (
	"os"
	"testing"
)

// 集成测试需要大量临时账号，这里放开服务器模式的用户名直接注册；
// TestServerModeRejectsDirectRegister 会单独关掉它，确认正式行为仍是 410。
func TestMain(m *testing.M) {
	serverDirectRegisterForTests = true
	os.Exit(m.Run())
}
