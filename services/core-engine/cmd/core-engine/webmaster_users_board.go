package main

import (
	"huahua-toolbox/core-engine/internal/usportal"
	"net/http"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/webmaster"
)

// userBoardFailure 是一条登录失败记录（附带归类后的原因）。
type userBoardFailure struct {
	At      time.Time `json:"at"`
	Reason  string    `json:"reason"`
	Raw     string    `json:"raw,omitempty"`
	Surface string    `json:"surface,omitempty"`
	IP      string    `json:"ip,omitempty"`
}

// userBoardRow 是站长后台「用户」页的一行数据：注册、版本、登录、设备、失败原因与续费信息。
type userBoardRow struct {
	Email       string `json:"email,omitempty"`
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Phone       string `json:"phone,omitempty"`
	Role        string `json:"role"`
	Status      string `json:"status"`

	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`

	ClientVersion   string     `json:"clientVersion,omitempty"`
	ClientVersionAt *time.Time `json:"clientVersionAt,omitempty"`

	LastSurface   string `json:"lastSurface,omitempty"`
	LastIP        string `json:"lastIp,omitempty"`
	LastMachineID string `json:"lastMachineId,omitempty"`
	LastUserAgent string `json:"lastUserAgent,omitempty"`
	Machines      int    `json:"machines"`

	LoginCount   int                `json:"loginCount"`
	FailCount    int                `json:"failCount"`
	Failures     []userBoardFailure `json:"failures"`
	LastFailure  string             `json:"lastFailure,omitempty"`
	LastFailedAt *time.Time         `json:"lastFailedAt,omitempty"`

	// 档位：trial（首月免费）| pro_monthly | pro_yearly | studio_flagship | expired（未付费且免费期已过）
	Tier      string     `json:"tier"`
	TierName  string     `json:"tierName"`
	RenewAt   *time.Time `json:"renewAt,omitempty"` // 当前权益到期时间（首月免费结束或会员到期）
	DaysLeft  int        `json:"daysLeft"`          // 距到期剩余天数（向上取整，已过期为负）
	PaidTotal float64    `json:"paidTotalYuan"`
}

// classifyLoginFailure 把原始失败原因归类成站长能看懂的一句话。
func classifyLoginFailure(raw string) string {
	r := strings.TrimSpace(raw)
	switch {
	case r == "":
		return "未知原因"
	case strings.Contains(r, "用户名或密码错误") || strings.Contains(r, "原密码错误"):
		return "密码错误或账号不存在"
	case strings.Contains(r, "次数过多") || strings.Contains(r, "限流"):
		return "连续输错被临时限制登录"
	case strings.Contains(r, "撤销") || strings.Contains(r, "封禁") || strings.Contains(r, "禁用") || strings.Contains(r, "banned"):
		return "账号已被禁用"
	case strings.Contains(r, "另一台电脑"):
		return "账号在另一台电脑登录，被挤下线"
	case strings.Contains(r, "人机") || strings.Contains(r, "验证码") || strings.Contains(r, "机器人"):
		return "人机验证未通过"
	case strings.Contains(r, "设备") || strings.Contains(r, "机器码"):
		return "设备校验未通过"
	case strings.Contains(r, "请输入"):
		return "未填写账号或密码"
	case strings.Contains(r, "连接") || strings.Contains(r, "timeout") || strings.Contains(r, "超时"):
		return "网络或服务连接异常"
	}
	return r
}

func tierLabel(tier string) string {
	switch tier {
	case "trial":
		return "首月免费"
	case string(membership.TierProMonth):
		return "月度会员"
	case string(membership.TierProYear):
		return "年度会员"
	case string(membership.TierStudioPro):
		return "团队旗舰"
	case "expired":
		return "已到期"
	}
	return "免费"
}

func buildUserBoard(authSvc *auth.Service, memberEngine *membership.Engine, siteAdminSvc *siteadmin.Service, wm *webmaster.Service) []userBoardRow {
	now := time.Now()
	users := authSvc.ListUsers()
	logs := siteAdminSvc.LoginLogsSnapshot() // 从新到旧
	versions := map[string]webmaster.ClientVersionSeen{}
	if wm != nil {
		versions = wm.ClientVersions()
	}

	type logAgg struct {
		lastOK   *siteadmin.LoginAuditEvent
		logins   int
		fails    int
		failures []userBoardFailure
		machines map[string]bool
	}
	byUser := map[string]*logAgg{}
	keyOf := map[string]string{} // username(lower) -> userID
	for _, u := range users {
		byUser[u.ID] = &logAgg{machines: map[string]bool{}}
		keyOf[strings.ToLower(u.Username)] = u.ID
	}
	for i := range logs {
		ev := logs[i]
		uid := ev.UserID
		if uid == "" {
			uid = keyOf[strings.ToLower(strings.TrimSpace(ev.Username))]
		}
		agg := byUser[uid]
		if agg == nil {
			continue
		}
		if ev.MachineID != "" {
			agg.machines[ev.MachineID] = true
		}
		if ev.Success {
			agg.logins++
			if agg.lastOK == nil {
				cp := ev
				agg.lastOK = &cp
			}
			continue
		}
		agg.fails++
		if len(agg.failures) < 20 {
			agg.failures = append(agg.failures, userBoardFailure{
				At:      ev.CreatedAt,
				Reason:  classifyLoginFailure(ev.FailureReason),
				Raw:     ev.FailureReason,
				Surface: ev.ClientSurface,
				IP:      ev.IP,
			})
		}
	}

	rows := make([]userBoardRow, 0, len(users))
	for _, u := range users {
		row := userBoardRow{
			ID:          u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			Phone:       u.Phone,
			Role:        string(u.Role),
			Status:      string(u.Status),
			CreatedAt:   u.CreatedAt,
			LastLoginAt: u.LastLoginAt,
			Failures:    []userBoardFailure{},
		}
		if agg := byUser[u.ID]; agg != nil {
			row.LoginCount = agg.logins
			row.FailCount = agg.fails
			if agg.failures != nil {
				row.Failures = agg.failures
			}
			row.Machines = len(agg.machines)
			if len(agg.failures) > 0 {
				f := agg.failures[0]
				row.LastFailure = f.Reason
				at := f.At
				row.LastFailedAt = &at
			}
			if ok := agg.lastOK; ok != nil {
				row.LastSurface = ok.ClientSurface
				row.LastIP = ok.IP
				row.LastMachineID = ok.MachineID
				row.LastUserAgent = ok.UserAgent
				if row.LastLoginAt == nil || ok.CreatedAt.After(*row.LastLoginAt) {
					at := ok.CreatedAt
					row.LastLoginAt = &at
				}
			}
		}
		if row.LastMachineID == "" {
			row.LastMachineID = u.ActiveMachineID
		}
		if v, ok := versions[u.ID]; ok {
			row.ClientVersion = v.Version
			at := v.SeenAt
			row.ClientVersionAt = &at
			if row.LastMachineID == "" {
				row.LastMachineID = v.MachineID
			}
		}

		st, _, _, orders := memberEngine.GetState(u.ID)
		tier := "expired"
		var renew *time.Time
		if st != nil {
			if st.PaidTier != "" && st.PaidTier != membership.TierFree && st.PaidTierExpiresAt != nil && st.PaidTierExpiresAt.After(now) {
				tier = string(st.PaidTier)
				renew = st.PaidTierExpiresAt
			} else if st.TierSourceLicenseCode == "" && st.CurrentTier != "" && st.CurrentTier != membership.TierFree && st.TierExpiresAt != nil && st.TierExpiresAt.After(now) {
				tier = string(st.CurrentTier)
				renew = st.TierExpiresAt
			} else if st.TrialEndsAt != nil {
				renew = st.TrialEndsAt
				if now.Before(*st.TrialEndsAt) {
					tier = "trial"
				}
			} else if st.PaidTierExpiresAt != nil {
				renew = st.PaidTierExpiresAt
			}
		}
		// 首月免费期按真实注册时间计算。旧逻辑在首次使用时才开始计时，
		// 会让不同注册日期的用户显示同一个到期日。
		if st != nil && st.PaidTierExpiresAt == nil && (st.PaidTier == "" || st.PaidTier == membership.TierFree) &&
			(st.CurrentTier == "" || st.CurrentTier == membership.TierFree) && !u.CreatedAt.IsZero() {
			est := u.CreatedAt.Add(30 * 24 * time.Hour)
			renew = &est
			if now.Before(est) {
				tier = "trial"
			} else if tier == "trial" {
				tier = "expired"
			}
		}
		if renew == nil && !u.CreatedAt.IsZero() {
			// 兼容缺少注册时间的历史账号。
			est := u.CreatedAt.Add(30 * 24 * time.Hour)
			renew = &est
			if now.Before(est) {
				tier = "trial"
			}
		}
		if renew != nil {
			cp := *renew
			row.RenewAt = &cp
			hours := cp.Sub(now).Hours()
			if hours >= 0 {
				row.DaysLeft = int((hours + 23.999) / 24)
			} else {
				row.DaysLeft = -int((-hours + 23.999) / 24)
			}
		}
		if u.Role == auth.RoleAdmin {
			tier = "admin"
		}
		row.Tier = tier
		row.TierName = tierLabel(tier)
		if tier == "admin" {
			row.TierName = "站长"
		}
		var paidFen int64
		for _, o := range orders {
			if o == nil {
				continue
			}
			s := strings.ToLower(strings.TrimSpace(o.Status))
			if s == "paid" || s == "succeeded" || s == "credited" {
				paidFen += o.AmountFen
			}
		}
		row.PaidTotal = float64(paidFen) / 100.0
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
	return rows
}

func registerWebmasterUserBoard(mux *http.ServeMux, requireAdmin func(w http.ResponseWriter, r *http.Request) (string, string, bool), authSvc *auth.Service, memberEngine *membership.Engine, siteAdminSvc *siteadmin.Service, wm *webmaster.Service, store usportal.Store) {
	mux.HandleFunc("/api/v1/webmaster/users/board", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := requireAdmin(w, r); !ok {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		rows := buildUserBoard(authSvc, memberEngine, siteAdminSvc, wm)
		profiles, _, err := store.ListUsers(r.Context(), 0, len(rows)+100)
		if err == nil {
			emails := map[string]string{}
			for _, p := range profiles {
				if p.EmailVerified {
					emails[p.ID] = p.Email
				}
			}
			for i := range rows {
				rows[i].Email = emails[rows[i].ID]
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{
			"users":       rows,
			"generatedAt": time.Now(),
		})
	})
}
