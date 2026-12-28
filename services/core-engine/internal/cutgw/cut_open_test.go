package cutgw

import (
	_ "unsafe" // go:linkname

	"huahua-toolbox/core-engine/internal/cut"
)

// openCutEngine 打开一个云端开放的剪辑引擎。正式构建没有这个入口（cut.TestCloudLockCannotBeOpened 把守），
// 所以只能在测试文件里链接到内部函数。
//
//go:linkname openCutEngine huahua-toolbox/core-engine/internal/cut.newEngine
func openCutEngine(dataDir, version string, cloudFixture bool) (*cut.Engine, error)
