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

// 整个声音设计后台只给站长，岗位账号一律 403。
func init() {
	rules[SoundConfig] = rule{"super", "GET PUT"}
	rules[SoundCheck] = rule{"super", "POST"}
	rules[SoundOrders] = rule{"super", "GET"}
	rules[SoundUsage] = rule{"super", "GET"}
	rules[SoundUsers] = rule{"super", "GET"}
}

// SoundDiff 记录运行模式和版本号的变化，不含配置内容。
func SoundDiff(r *http.Request, oldMode string, oldRev int64, mode string, rev int64) {
	if s := scoped(r); s != nil {
		s.diff = Diff{Before: oldMode + "@" + strconv.FormatInt(oldRev, 10), After: mode + "@" + strconv.FormatInt(rev, 10), Redacted: true}
	}
}
