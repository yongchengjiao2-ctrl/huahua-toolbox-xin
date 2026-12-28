package cut

import (
	"os"
	"testing"
)

// openTestEngine 和 testEngine 一样，只是云端开放：给检查云端功能本身的测试用。
// 开关跟着这一个引擎走，不影响同时跑的锁定测试。
func openTestEngine(t *testing.T) *Engine {
	t.Helper()
	if _, ok := os.LookupEnv("HUAHUA_CUT_CLOUD_URL"); !ok {
		t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9") // 测试不连官方云端
	}
	e, err := openEngineAt(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// openEngineAt 在已有目录上打开（模拟重启），云端开放。
func openEngineAt(dir, version string) (*Engine, error) { return newEngine(dir, version, true) }
