package cutgw

import (
	"net/http"
	"os"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
)

// Mount 用工具箱现有的账号和积分系统挂载网关；core-engine（HUAHUA_MODE=server）只需在注册路由处加一行：
//
//	if mode == "server" { _, _ = cutgw.Mount(mux, cfg.DataDir, authSvc, memberEngine) }
//
// 只认 JWT（不走本机 local-admin 回退），Key 用 HUAHUA_MASTER_KEY 加密保存。
func Mount(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine) (*Gateway, error) {
	st, err := NewStore(dataDir, os.Getenv("HUAHUA_MASTER_KEY"))
	if err != nil {
		return nil, err
	}
	g := New(st, RouteOptions{
		Billing: MembershipBilling{E: mem},
		ResolveUser: func(r *http.Request) (string, bool, bool) {
			tok := auth.ExtractTokenFromRequest(r)
			if tok == "" {
				return "", false, false
			}
			_, u, err := authSvc.AuthenticateToken(tok)
			if err != nil || u == nil {
				return "", false, false
			}
			return u.ID, u.Role == auth.RoleAdmin, true
		},
	})
	g.RegisterRoutes(mux)
	return g, nil
}
