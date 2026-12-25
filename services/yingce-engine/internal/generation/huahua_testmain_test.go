package generation

import (
	"os"
	"testing"

	"yingce/backend/internal/testpaths"
)

// TestMain 由花花画布添加（HC-02b）：上游布局下业务代码会从工作目录往上找到
// plugin-packages；花花画布把它放在 plugins/huahua-canvas-packages，这里替测试
// 进程设好 CANVAS_OFFICIAL_PLUGIN_DIR（已设置时不覆盖）。只影响测试。
func TestMain(m *testing.M) {
	testpaths.SetupOfficialPluginEnv()
	os.Exit(m.Run())
}
