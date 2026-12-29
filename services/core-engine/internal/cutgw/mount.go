package cutgw

import (
	"context"
	"net/http"
	"os"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
)

// Mount 用工具箱现有的账号和积分系统挂载网关；core-engine（HUAHUA_MODE=server）只需在注册路由处加一行：
//
//	if mode == "server" { _, _ = cutgw.Mount(mux, cfg.DataDir, authSvc, memberEngine) }
//
// 只认 JWT（不走本机 local-admin 回退），Key 用 HUAHUA_MASTER_KEY 加密保存。
func Mount(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine) (*Gateway, error) {
	return mountGateway(mux, dataDir, authSvc, mem, false)
}

// MountDevelopment permits local synthetic SFX routes. Never use in production.
func MountDevelopment(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine) (*Gateway, error) {
	return mountGateway(mux, dataDir, authSvc, mem, true)
}
func mountGateway(mux *http.ServeMux, dataDir string, authSvc *auth.Service, mem *membership.Engine, mock bool) (*Gateway, error) {
	// Server builds cannot opt into provider billing via legacy environment flags.
	st, err := NewStore(dataDir, os.Getenv("HUAHUA_MASTER_KEY"))
	if err != nil {
		return nil, err
	}
	g := New(st, RouteOptions{
		Locked: !mock, AllowMockSFX: mock, Billing: MembershipBilling{E: mem},
		ResolveUser: func(r *http.Request) (string, bool, bool) {
			tok := auth.ExtractTokenFromRequest(r)
			if tok == "" {
				return "", false, false
			}
			_, u, err := authSvc.AuthenticateToken(tok)
			if err != nil || u == nil {
				return "", false, false
			}
			return u.ID, u.Role == auth.RoleAdmin || adminaccess.Granted(r, u.ID), true
		},
	})
	g.mcpOnly = !mock
	// Control only the dialog audience. Keep legacy billing and workers locked.
	g.dialogOnly = !mock && os.Getenv("HUAHUA_CUT_AI_RUNTIME") == "dialog"
	if err := g.initRuntime(dataDir, authSvc, g.dialogOnly); err != nil {
		return nil, err
	}
	if g.legacyLocked() {
		g.RegisterRoutes(mux)
		return g, nil
	}
	if err := g.initQueue(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.sfx.cancel = cancel
	g.sfx.workers.Add(1)
	go func() { defer g.sfx.workers.Done(); g.runQueue(ctx) }()
	g.RegisterRoutes(mux)
	return g, nil
}
