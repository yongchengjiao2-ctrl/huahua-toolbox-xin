package adminaccess

import (
	"net/http"
	"strconv"
)

const (
	SoundConfig = "/api/v1/cut/admin/sound/config"
	SoundCheck  = "/api/v1/cut/admin/sound/check"
	SoundOrders = "/api/v1/cut/admin/sound/orders"
	SoundUsage  = "/api/v1/cut/admin/sound/usage"
	SoundUsers  = "/api/v1/cut/admin/sound/users"
)

// 改配置、换密钥和检测只有超级管理员能做；岗位只有查看权限。
func init() {
	rules[SoundConfig] = rule{"ai finance", "GET"}
	rules[SoundCheck] = rule{"super", "POST"}
	rules[SoundOrders] = rule{"finance", "GET"}
	rules[SoundUsers] = rule{"super", "GET"}
	rules[SoundUsage] = rule{"finance", "GET"}
}

// SoundDiff 记录运行模式和版本号的变化，不含配置内容。
func SoundDiff(r *http.Request, oldMode string, oldRev int64, mode string, rev int64) {
	if s := scoped(r); s != nil {
		s.diff = Diff{Before: oldMode + "@" + strconv.FormatInt(oldRev, 10), After: mode + "@" + strconv.FormatInt(rev, 10), Redacted: true}
	}
}
