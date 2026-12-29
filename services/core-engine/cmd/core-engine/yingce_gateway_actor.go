package main

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
)

// HC-21：官方网关按真实操作者计费。
//
// 画布引擎调官方网关用的是同一把内部网关 Key（只在内存、随 huahua-sync 下发），操作者写在 X-Huahua-Acting-User，
// 团队任务另带 X-Huahua-Team-Id。规则：
//   - 只有网关 Key 校验通过才读操作者头；拿普通登录令牌的请求带了这个头也不看，按令牌本人计费；
//   - 缺操作者直接拒绝，两种模式都一样。以前按「最近一个访问画布的账号」兜底，多账号同时用会记到别人账上；
//   - server 模式下操作者必须是本站启用中的账号。
const (
	headerActingUser = "X-Huahua-Acting-User"
	headerActingTeam = "X-Huahua-Team-Id"
)

type yingceGatewayCaller struct {
	userID       string
	displayName  string
	account      *auth.UserAccount // 本机查不到时为 nil（本机模式登录的是云端账号）
	cloudServer  string
	requireLogin bool
	offlineReads bool
	userToken    string // 操作者自己的工具箱令牌，仅本机模式接云端时用
}

// authenticateYingceInternalGateway 校验请求是否来自本进程拉起的画布引擎。返回 false 时必须按普通请求鉴权。
func authenticateYingceInternalGateway(r *http.Request) (yingceGatewayCaller, bool) {
	mgr := currentYingceSidecar()
	if mgr == nil || mgr.gatewaySecret == "" {
		return yingceGatewayCaller{}, false
	}
	tok := strings.TrimSpace(auth.ExtractTokenFromRequest(r))
	if tok == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(mgr.gatewaySecret)) != 1 {
		return yingceGatewayCaller{}, false
	}
	caller := yingceGatewayCaller{userID: strings.TrimSpace(r.Header.Get(headerActingUser)), displayName: "花花画布创作者"}
	if caller.userID == "" {
		return caller, true
	}
	if mgr.authSvc != nil {
		// FindUser 也认用户名；操作者必须是账号 ID，避免同名混淆。
		if u, ok := mgr.authSvc.FindUser(caller.userID); ok && u != nil && u.ID == caller.userID {
			caller.account = u
			if u.DisplayName != "" {
				caller.displayName = u.DisplayName
			}
		}
	}
	session := mgr.cloudSession(caller.userID)
	if session.server != "" && mgr.allowedCanvasServer(session.server) {
		caller.userToken = session.token
		caller.cloudServer = session.server
	} else if session.requireLogin || session.ownerHash != "" {
		caller.requireLogin = true
		caller.offlineReads = session.ownerHash != "" && session.server == "" && caller.account != nil && caller.account.Status == auth.StatusActive
	}
	return caller, true
}

// reject 返回非 0 状态码表示这次引擎请求不能处理。模型列表不涉及计费，不要求操作者。
func (c yingceGatewayCaller) reject(mode, method, subpath string) (int, string) {
	if c.userID == "" {
		if method == http.MethodGet && strings.TrimRight(subpath, "/") == "/v1/models" {
			return 0, ""
		}
		return http.StatusForbidden, "缺少操作者，官方算力网关已拒绝这次请求，没有扣费"
	}
	if mode == "server" && (c.account == nil || c.account.Status != auth.StatusActive) {
		return http.StatusForbidden, "操作者账号不存在或已停用，官方算力网关已拒绝这次请求，没有扣费"
	}
	return 0, ""
}
