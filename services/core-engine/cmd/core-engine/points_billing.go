package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/billingpolicy"
)

// registerPointsBilling 登记站长后台的积分收费开关（HC-28）。
// 它只改这台服务自己的账本：桌面端在本机改，影响不到云端的收费。
func registerPointsBilling(mux *http.ServeMux, mode string, sw *billingpolicy.Switch, envEnabled bool, cloudServer func() string) {
	mux.HandleFunc(adminaccess.PointsBilling, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		// 站长本人，且带登录令牌；本机未登录时的默认身份和岗位账号都不算。
		canEdit := isOfficialChannelAdmin(r, mode)
		reply := func(s billingpolicy.State) {
			cloud := ""
			if mode == "local" {
				cloud = cloudServer()
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"enabled": s.Enabled, "source": s.Source, "rev": s.Rev, "updatedAt": s.UpdatedAt, "updatedBy": s.UpdatedBy,
				"envEnabled": envEnabled, "mode": mode, "cloudServer": cloud, "canEdit": canEdit,
			})
		}
		switch r.Method {
		case http.MethodGet:
			reply(sw.State())
		case http.MethodPut:
			if !canEdit {
				writeErr(w, http.StatusForbidden, "只有站长能切换积分收费")
				return
			}
			var in struct {
				Enabled *bool  `json:"enabled"`
				Rev     *int64 `json:"rev"`
				Confirm bool   `json:"confirm"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.Enabled == nil || in.Rev == nil || !in.Confirm {
				writeErr(w, http.StatusBadRequest, "请写明开或关、当前版本，并确认影响范围")
				return
			}
			before, after, err := sw.Set(*in.Enabled, *in.Rev, currentPrincipal(r).ID)
			if errors.Is(err, billingpolicy.ErrConflict) {
				writeErr(w, http.StatusConflict, err.Error())
				return
			}
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "保存失败，积分收费没有切换")
				return
			}
			adminaccess.PointsBillingDiff(r, before.Enabled, after.Enabled)
			reply(after)
		default:
			writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET 或 PUT")
		}
	})
}
