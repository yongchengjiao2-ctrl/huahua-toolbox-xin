package adminaccess

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	ac "huahua-toolbox/core-engine/internal/admincontract"
	"huahua-toolbox/core-engine/internal/auth"
)

type Identity func(*http.Request) (id string, super bool)

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func reject(w http.ResponseWriter, status int, code, msg string) {
	respond(w, status, map[string]ac.Problem{"error": {Code: code, Message: msg}})
}
func unavailable(w http.ResponseWriter) {
	reject(w, 503, "audit_unavailable", "权限或审计存储不可用")
}

type resultWriter struct {
	http.ResponseWriter
	status int
}

func (w *resultWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *resultWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *resultWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Store) Middleware(mux *http.ServeMux, identity Identity, users *auth.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !protected(path, r.Method) {
			mux.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		id, super := identity(r)
		if id == "" {
			// Existing self-authenticated endpoints retain their own 401/S2S handling.
			if path == Roles || path == Audit || path == Export || path == Self || path == WalletChanges || path == "/api/v1/admin/membership/grant" || path == "/api/v1/portal/admin/membership/grant" {
				reject(w, 401, "unauthorized", "请先登录")
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		role := "super"
		if !super {
			var err error
			role, err = roleFor(s.db, id)
			if err != nil {
				unavailable(w)
				return
			}
		}
		rule, known := rules[path]
		if path == Features && r.Method == "GET" {
			rule.roles += " finance"
		}
		action := path
		if !known {
			// Only use the server's route pattern. Dynamic tails may contain private identifiers.
			_, action = mux.Handler(r)
			if !strings.HasPrefix(action, "/api/v1/") {
				action = "other"
			}
		}
		method := r.Method
		if !contains("GET HEAD POST PUT PATCH DELETE", method) {
			method = "other"
		}
		e := Entry{At: time.Now().UTC(), Actor: id, Role: role, Action: method + " " + action, Reason: "access"}
		if !super && !(known && contains(rule.roles, role) && contains(rule.methods, r.Method)) {
			e.Status = 403
			e.Reason = "permission_denied"
			if _, err := record(s.db, e); err != nil {
				unavailable(w)
				return
			}
			reject(w, 403, "forbidden", "没有此操作权限")
			return
		}
		if path == Self || path == Roles || path == Audit || path == Export {
			if !contains(rule.methods, r.Method) {
				reject(w, 405, "method_not_allowed", "请求方法不支持")
				return
			}
			if path == Roles && r.Method == "PUT" {
				s.changeRole(w, r, users, e)
				return
			}
			if path == Self {
				respond(w, 200, map[string]any{"userId": id, "role": role, "cutReadOnly": s.CutReadOnly})
				return
			}
			if path == Roles {
				target := r.URL.Query().Get("userId")
				user, ok := users.FindUser(target)
				if !ok || target != user.ID {
					reject(w, 404, "not_found", "账号不存在")
					return
				}
				assigned := "super"
				if user.Role != auth.RoleAdmin {
					var err error
					assigned, err = roleFor(s.db, target)
					if err != nil {
						unavailable(w)
						return
					}
				}
				respond(w, 200, map[string]string{"userId": target, "role": assigned})
				return
			}
			s.history(w, r, e)
			return
		}
		sc := &scope{actor: id, role: role, path: path, method: r.Method, delegated: !super}
		if r.Method == "GET" || r.Method == "HEAD" {
			mux.ServeHTTP(w, withScope(r, sc))
			return
		}
		e.Reason = r.Header.Get("X-Admin-Reason")
		if e.Reason == "" && super {
			e.Reason = "legacy"
		}
		if !contains("support billing correction configuration publishing maintenance", e.Reason) && !(e.Reason == "legacy" && super) {
			e.Status = 400
			e.Reason = "invalid_reason"
			if _, err := record(s.db, e); err != nil {
				unavailable(w)
				return
			}
			reject(w, 400, "reason_required", "请提供有效操作原因代码")
			return
		}
		// Reserve an audit row before invoking the legacy handler. A crash leaves status 0.
		row, err := record(s.db, e)
		if err != nil {
			unavailable(w)
			return
		}
		out := &resultWriter{ResponseWriter: w}
		mux.ServeHTTP(out, withScope(r, sc))
		e.Status = out.status
		if e.Status == 0 {
			e.Status = 200
		}
		if e.Status >= 200 && e.Status < 300 {
			e.Diff = sc.diff
			if e.Diff == (Diff{}) {
				e.Diff.Redacted = true
			}
		}
		raw, err := json.Marshal(e)
		if err == nil {
			_, err = s.db.Exec("UPDATE audit SET entry=? WHERE id=?", string(raw), row)
		}
		if err != nil {
			log.Printf("admin audit result incomplete: %d", row)
		}
	})
}

func (s *Store) changeRole(w http.ResponseWriter, r *http.Request, users *auth.Service, e Entry) {
	var input struct {
		UserID string `json:"userId"`
		Role   string `json:"role"`
		Reason string `json:"reason"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !contains("onboarding reassignment offboarding correction", input.Reason) || !contains(rules[Self].roles+" none", input.Role) {
		reject(w, 400, "invalid_assignment", "请检查用户 ID、角色和变更原因")
		return
	}
	user, ok := users.FindUser(input.UserID)
	if !ok || user.ID != input.UserID || user.Role != auth.RoleMember || user.ID == e.Actor {
		reject(w, 400, "invalid_target", "只能按普通账号 ID 分配岗位")
		return
	}
	e.Reason = input.Reason
	if err := s.assign(e, user.ID, input.Role); err != nil {
		unavailable(w)
		return
	}
	respond(w, 200, map[string]string{"userId": user.ID, "role": input.Role})
}

func (s *Store) history(w http.ResponseWriter, r *http.Request, e Entry) {
	p, ok := ac.ParsePagination(r.URL.Query())
	if !ok {
		reject(w, 400, "invalid_query", "分页参数无效")
		return
	}
	items, total, err := s.list(p.Page, p.PageSize)
	if err != nil {
		unavailable(w)
		return
	}
	if r.URL.Path == Export {
		e.Status = 200
		e.Reason = "audit_export"
		if _, err = record(s.db, e); err != nil {
			unavailable(w)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="admin-audit.json"`)
	}
	respond(w, 200, map[string]any{"page": p.Page, "pageSize": p.PageSize, "total": total, "items": items})
}
