package main

import (
	"net/http"
	"os"
	_ "unsafe" // go:linkname

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

// 检查云端功能本身的测试在这里打开云端。正式构建没有这些入口：剪辑端由 cut.TestCloudLockCannotBeOpened 把守，
// 服务端只会用 cutgw.Mount。所以这里只能在测试文件里链接到内部函数。

//go:linkname openCutEngine huahua-toolbox/core-engine/internal/cut.newEngine
func openCutEngine(dataDir, version string, cloudFixture bool) (*cut.Engine, error)

//go:linkname initCutRuntime huahua-toolbox/core-engine/internal/cutgw.(*Gateway).initRuntime
func initCutRuntime(g *cutgw.Gateway, dir string, users *auth.Service, managed bool) error

// buildCloudApp 和 BuildApp 相同，只是剪辑网关没有「仅本机 MCP」的锁定。
// billing 对应部署是否允许计费；managed 对应后台能否切换运行模式。
func buildCloudApp(cfg AppConfig, billing, managed bool) (*AppComponents, error) {
	return buildAppWithGateway(cfg, func(mux *http.ServeMux, dir string, users *auth.Service, mem *membership.Engine) (*cutgw.Gateway, error) {
		store, err := cutgw.NewStore(dir, os.Getenv("HUAHUA_MASTER_KEY"))
		if err != nil {
			return nil, err
		}
		gw := cutgw.New(store, cutgw.RouteOptions{Locked: !billing, Billing: cutgw.MembershipBilling{E: mem}, ResolveUser: func(r *http.Request) (string, bool, bool) {
			_, u, err := users.AuthenticateToken(auth.ExtractTokenFromRequest(r))
			if err != nil || u == nil {
				return "", false, false
			}
			return u.ID, u.Role == auth.RoleAdmin || adminaccess.Granted(r, u.ID), true
		}})
		if err := initCutRuntime(gw, dir, users, managed); err != nil {
			return nil, err
		}
		gw.RegisterRoutes(mux)
		return gw, nil
	})
}
