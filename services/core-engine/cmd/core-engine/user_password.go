package main

import (
	"crypto/rand"
	"encoding/json"
	"log"
	"math/big"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/usportal"
)

const (
	userPasswordPath = "/api/v1/admin/users/reset-password"
	// 去掉 0/O、1/l/I 等念出来或抄写时容易混的字符。
	tempPasswordChars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	tempPasswordLen   = 14
)

func newTempPassword() (string, error) {
	out := make([]byte, tempPasswordLen)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(tempPasswordChars))))
		if err != nil {
			return "", err
		}
		out[i] = tempPasswordChars[n.Int64()]
	}
	return string(out), nil
}

// registerUserPassword 只给真正的站长用。路径不在 adminaccess 规则里，岗位账号在中间件就被拒绝；
// 这里不用 requireAdmin，因为它也接受岗位授权。
func registerUserPassword(mux *http.ServeMux, portal *usportal.Service) {
	mux.HandleFunc(userPasswordPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, msg string) { writeJSON(w, status, map[string]any{"ok": false, "error": msg}) }
		actor := currentPrincipal(r)
		if actor == nil {
			fail(http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		if actor.Role != auth.RoleAdmin {
			fail(http.StatusForbidden, "只有站长可以重置用户密码")
			return
		}
		if r.Method != http.MethodPost {
			fail(http.StatusMethodNotAllowed, "需要 POST")
			return
		}
		var req struct {
			UserID   string  `json:"userId"`
			Password *string `json:"password"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
			fail(http.StatusBadRequest, "请求格式无效")
			return
		}
		generated := req.Password == nil
		if generated {
			password, err := newTempPassword()
			if err != nil {
				fail(http.StatusInternalServerError, "临时密码生成失败，请重试")
				return
			}
			req.Password = &password
		}
		user, err := portal.AdminResetPassword(r.Context(), actor.ID, req.UserID, *req.Password)
		if err != nil {
			status, msg := usportal.PasswordErrorStatus(err)
			fail(status, msg)
			return
		}
		adminaccess.TargetDiff(r, req.UserID)
		log.Printf("站长 %s 重置了账号 %s 的密码，该账号原登录全部失效", actor.ID, req.UserID)
		out := map[string]any{"ok": true, "user": user}
		if generated {
			out["password"] = *req.Password
		}
		writeJSON(w, http.StatusOK, out)
	})
}
