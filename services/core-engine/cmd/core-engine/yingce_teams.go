package main

// HC-09 · 花花团队 → 花花画布团队。
//
// 1. 团队与成员同步：反代每个 /yingce-canvas/api/* 请求时，除了 X-Huahua-User-ID 等身份头，再注入
//    X-Huahua-Teams（base64url 编码的 JSON）：当前账号所在的花花小组（membership.TeamGroup）、
//    它在每个小组里的角色、以及小组的完整成员名单。引擎（services/yingce-engine/internal/huahua/teams.go）
//    只在密钥正确时信任这个头，据此覆盖式建立/同步上游团队与成员。
//    角色：小组统一负责人 = 所有者(owner)；负责人名下团队席位（internal/team）里绑定到该账号的“管理员”席位 = 管理员(admin)；其余 = 成员(member)。
// 2. 团队钱包：画布的 GET /teams/{id}/wallet、/wallet/ledger、/teams/credit-overview 由 core-engine 直接用
//    花花积分账本（小组积分池）回答，不进引擎；用户以反代解析出的花花身份（与 SSO 头同一来源）识别。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"huahua-toolbox/core-engine/internal/membership"
)

const huahuaTeamsHeader = "X-Huahua-Teams"

// yingceTeamSeatSource 是 internal/team 的只读查询（启动时由 initAndRegisterTeam 设置，可能为空）。
type yingceTeamSeatSource interface {
	BoundSeatRole(ownerUserID, boundUserID string) string
}

var (
	yingceTeamSeatsMu sync.RWMutex
	yingceTeamSeats   yingceTeamSeatSource
)

func setYingceTeamSeatSource(src yingceTeamSeatSource) {
	yingceTeamSeatsMu.Lock()
	yingceTeamSeats = src
	yingceTeamSeatsMu.Unlock()
}

func currentYingceTeamSeats() yingceTeamSeatSource {
	yingceTeamSeatsMu.RLock()
	defer yingceTeamSeatsMu.RUnlock()
	return yingceTeamSeats
}

var canvasTeamIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,36}$`)

// canvasTeamID 把花花小组 ID 映射为上游团队 ID（上游限 36 位）：安全的短 ID 原样使用，否则取哈希。
func canvasTeamID(huahuaTeamID string) string {
	id := strings.TrimSpace(huahuaTeamID)
	if canvasTeamIDPattern.MatchString(id) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return "hht-" + hex.EncodeToString(sum[:])[:32]
}

type huahuaTeamMemberPayload struct {
	UserID      string `json:"userId"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Role        string `json:"role"`
}

type huahuaTeamPayload struct {
	ID            string                    `json:"id"`
	HuahuaTeamID  string                    `json:"huahuaTeamId"`
	Name          string                    `json:"name"`
	Role          string                    `json:"role"`
	OwnerUserID   string                    `json:"ownerUserId"`
	Members       []huahuaTeamMemberPayload `json:"members"`
	PoolAvailable int64                     `json:"poolAvailableMicros"`
}

type huahuaTeamsPayload struct {
	V     int                 `json:"v"`
	Teams []huahuaTeamPayload `json:"teams"`
}

// huahuaTeamRole 把花花小组成员映射为画布团队角色。
func huahuaTeamRole(t *membership.TeamSummaryView, m *membership.TeamMember) string {
	if m == nil || t == nil {
		return "member"
	}
	if m.UserID == t.LeaderUserID || m.Role == membership.TeamRoleLeader {
		return "owner"
	}
	if seats := currentYingceTeamSeats(); seats != nil && strings.EqualFold(seats.BoundSeatRole(t.LeaderUserID, m.UserID), "admin") {
		return "admin"
	}
	return "member"
}

// huahuaTeamsFor 列出 uid 所在的、处于启用状态的花花小组（含完整名单）。
func (m *yingceSidecarManager) huahuaTeamsFor(uid string) []huahuaTeamPayload {
	out := []huahuaTeamPayload{}
	if m == nil || m.memberEngine == nil || strings.TrimSpace(uid) == "" {
		return out
	}
	teams, _, _ := m.memberEngine.ListUserTeams(uid)
	for _, t := range teams {
		if t == nil || t.Status != membership.TeamStatusActive {
			continue
		}
		item := huahuaTeamPayload{
			ID: canvasTeamID(t.ID), HuahuaTeamID: t.ID, Name: t.Name, Role: "member",
			OwnerUserID: t.LeaderUserID, PoolAvailable: t.PoolAvailableMicros,
		}
		for _, mem := range t.Members {
			if mem == nil || strings.TrimSpace(mem.UserID) == "" {
				continue
			}
			role := huahuaTeamRole(t, mem)
			item.Members = append(item.Members, huahuaTeamMemberPayload{UserID: mem.UserID, Username: mem.Username, DisplayName: mem.DisplayName, Role: role})
			if mem.UserID == uid {
				item.Role = role
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// huahuaTeamsHeaderValue 是注入给引擎的 X-Huahua-Teams 值。
func (m *yingceSidecarManager) huahuaTeamsHeaderValue(uid string) string {
	raw, _ := json.Marshal(huahuaTeamsPayload{V: 1, Teams: m.huahuaTeamsFor(uid)})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// findHuahuaTeamForCanvas 按画布团队 ID 找到 uid 所在的花花小组（不在其中返回 nil）。
func (m *yingceSidecarManager) findHuahuaTeamForCanvas(uid, canvasID string) *membership.TeamSummaryView {
	if m == nil || m.memberEngine == nil {
		return nil
	}
	teams, _, _ := m.memberEngine.ListUserTeams(uid)
	for _, t := range teams {
		if t != nil && canvasTeamID(t.ID) == canvasID {
			return t
		}
	}
	return nil
}

func writeCanvasEnvelope(w http.ResponseWriter, status int, data any, msg string) {
	code := 0
	if status >= 400 {
		code = status
	}
	if msg == "" {
		msg = "ok"
	}
	writeJSON(w, status, map[string]any{"code": code, "data": data, "msg": msg})
}

func remainingQuota(limit, used, reserved int64) (int64, bool) {
	if limit <= 0 {
		return 0, false
	}
	left := limit - used - reserved
	if left < 0 {
		left = 0
	}
	return left, true
}

// huahuaMemberUsable 是成员当前还能从小组积分池使用的积分：池余额与负责人设置的日/月/总额度取最小。
func huahuaMemberUsable(t *membership.TeamSummaryView, mem *membership.TeamMember) int64 {
	if t == nil || mem == nil || !mem.Enabled {
		return 0
	}
	usable := t.PoolAvailableMicros
	for _, q := range [][3]int64{
		{mem.DailyLimitMicros, mem.DailyUsedMicros, mem.DailyReservedMicros},
		{mem.MonthlyLimitMicros, mem.MonthlyUsedMicros, mem.MonthlyReservedMicros},
		{mem.TotalLimitMicros, mem.TotalUsedMicros, mem.TotalReservedMicros},
	} {
		if left, limited := remainingQuota(q[0], q[1], q[2]); limited && left < usable {
			usable = left
		}
	}
	if usable < 0 {
		usable = 0
	}
	return usable
}

var huahuaTeamLedgerLabels = map[string]string{
	"create": "创建小组", "recharge": "充值", "transfer_in": "负责人转入", "admin_grant": "平台发放",
	"reserve": "任务冻结", "settle": "任务结算", "refund": "任务退回",
	"member_add": "添加成员", "member_join": "成员加入", "member_remove": "移除成员", "leader_transfer": "转让负责人", "admin": "平台调整",
}

func huahuaLedgerCanvasType(t string) string {
	switch t {
	case "reserve":
		return "reserve"
	case "settle":
		return "consume"
	case "refund":
		return "refund"
	}
	return "team_transfer"
}

// huahuaTeamWalletView 是画布团队钱包（与上游 TeamWallet 字段兼容，另带 huahua 段给花花版钱包页）。
func (m *yingceSidecarManager) huahuaTeamWalletView(uid string, t *membership.TeamSummaryView, ledgers []membership.TeamLedgerEntry) map[string]any {
	canvasID := canvasTeamID(t.ID)
	var mine *membership.TeamMember
	for _, mem := range t.Members {
		if mem != nil && mem.UserID == uid {
			mine = mem
		}
	}
	if mine == nil {
		mine = t.MyMember
	}
	role := huahuaTeamRole(t, mine)
	manager := role == "owner" || role == "admin"
	poolAccount := map[string]any{
		"id": "huahua-pool:" + canvasID, "kind": "team_pool", "teamId": canvasID,
		"availableMicrocredits": t.PoolAvailableMicros, "reservedMicrocredits": t.PoolReservedMicros, "version": 0,
	}
	myReserved := int64(0)
	if mine != nil {
		myReserved = mine.TotalReservedMicros
	}
	myAccount := map[string]any{
		"id": "huahua-member:" + canvasID + ":" + uid, "kind": "team_member", "teamId": canvasID,
		"availableMicrocredits": huahuaMemberUsable(t, mine), "reservedMicrocredits": myReserved, "version": 0,
	}
	quota := map[string]any{}
	if mine != nil {
		quota = map[string]any{
			"enabled":          mine.Enabled,
			"dailyLimitMicros": mine.DailyLimitMicros, "dailyUsedMicros": mine.DailyUsedMicros,
			"monthlyLimitMicros": mine.MonthlyLimitMicros, "monthlyUsedMicros": mine.MonthlyUsedMicros,
			"totalLimitMicros": mine.TotalLimitMicros, "totalUsedMicros": mine.TotalUsedMicros,
		}
	}
	members := []map[string]any{}
	if manager {
		for _, mem := range t.Members {
			if mem == nil {
				continue
			}
			members = append(members, map[string]any{
				"userId": mem.UserID, "displayName": firstNonEmptyString(mem.DisplayName, mem.Username, mem.UserID),
				"role": huahuaTeamRole(t, mem), "enabled": mem.Enabled,
				"usableMicros":      huahuaMemberUsable(t, mem),
				"monthlyUsedMicros": mem.MonthlyUsedMicros, "monthlyLimitMicros": mem.MonthlyLimitMicros,
				"totalUsedMicros": mem.TotalUsedMicros,
			})
		}
	}
	ledger := make([]map[string]any, 0, len(ledgers))
	for _, e := range ledgers {
		label := huahuaTeamLedgerLabels[e.Type]
		if label == "" {
			label = e.Type
		}
		ledger = append(ledger, map[string]any{
			"id": e.ID, "type": e.Type, "typeLabel": label, "actorName": e.ActorName, "userId": e.UserID,
			"deltaMicros": e.DeltaMicros, "poolAfterMicros": e.PoolAfterMicros, "reservedAfterMicros": e.ReservedAfterMicros,
			"scene": e.Scene, "note": e.Note, "createdAt": e.CreatedAt,
		})
	}
	return map[string]any{
		"pool":                      poolAccount,
		"poolAvailableMicrocredits": t.PoolAvailableMicros,
		"myAccount":                 myAccount,
		"huahua": map[string]any{
			"managedBy":            "huahua",
			"teamId":               canvasID,
			"huahuaTeamId":         t.ID,
			"teamName":             t.Name,
			"leaderName":           t.LeaderName,
			"role":                 role,
			"scale":                membership.MicrocreditScale,
			"poolAvailableMicros":  t.PoolAvailableMicros,
			"poolReservedMicros":   t.PoolReservedMicros,
			"giftBalanceFen":       t.GiftBalanceFen,
			"totalRechargedMicros": t.TotalRechargedMicros,
			"totalConsumedMicros":  t.TotalConsumedMicros,
			"discountBps":          t.DiscountBps,
			"memberCount":          t.MemberCount,
			"myUsableMicros":       huahuaMemberUsable(t, mine),
			"myQuota":              quota,
			"members":              members,
			"ledger":               ledger,
		},
	}
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// serveHuahuaTeamAPI 处理团队钱包类请求；返回 true 表示已经回答，不再反代给引擎。
func (m *yingceSidecarManager) serveHuahuaTeamAPI(w http.ResponseWriter, r *http.Request, apiSub, uid string) bool {
	if r.Method != http.MethodGet || m == nil || m.memberEngine == nil || strings.TrimSpace(uid) == "" {
		return false
	}
	if apiSub == "/teams/credit-overview" {
		st, _, _, _ := m.memberEngine.GetState(uid)
		personal := map[string]any{"availableMicrocredits": int64(0), "reservedMicrocredits": int64(0)}
		if st != nil {
			personal = map[string]any{"availableMicrocredits": st.TotalAvailableMicros(), "reservedMicrocredits": st.ReservedMicros}
		}
		spaces := []map[string]any{}
		teams, _, _ := m.memberEngine.ListUserTeams(uid)
		for _, t := range teams {
			if t == nil || t.Status != membership.TeamStatusActive {
				continue
			}
			var mine *membership.TeamMember
			for _, mem := range t.Members {
				if mem != nil && mem.UserID == uid {
					mine = mem
				}
			}
			role := "member"
			if huahuaTeamRole(t, mine) != "member" {
				role = "owner"
			}
			reserved := int64(0)
			if mine != nil {
				reserved = mine.TotalReservedMicros
			}
			spaces = append(spaces, map[string]any{
				"teamId": canvasTeamID(t.ID), "name": t.Name, "role": role,
				"availableMicrocredits": huahuaMemberUsable(t, mine), "reservedMicrocredits": reserved,
				"poolAvailableMicrocredits": t.PoolAvailableMicros,
			})
		}
		writeCanvasEnvelope(w, http.StatusOK, map[string]any{"personal": personal, "spaces": spaces}, "")
		return true
	}
	rest, ok := strings.CutPrefix(apiSub, "/teams/")
	if !ok {
		return false
	}
	canvasID, tail, _ := strings.Cut(rest, "/")
	if tail != "wallet" && tail != "wallet/ledger" {
		return false
	}
	t := m.findHuahuaTeamForCanvas(uid, canvasID)
	if t == nil {
		// 不是花花小组映射来的团队（例如升级前用户自建的上游团队）：交给引擎按上游规则处理。
		return false
	}
	_, ledgers, err := m.memberEngine.GetTeamDetail(uid, false, t.ID)
	if err != nil {
		writeCanvasEnvelope(w, http.StatusForbidden, nil, err.Error())
		return true
	}
	view := m.huahuaTeamWalletView(uid, t, ledgers)
	if tail == "wallet" {
		writeCanvasEnvelope(w, http.StatusOK, view, "")
		return true
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	entries := []map[string]any{}
	for _, e := range ledgers {
		entries = append(entries, map[string]any{
			"id": e.ID, "userId": e.UserID, "type": huahuaLedgerCanvasType(e.Type), "accountId": "huahua-pool:" + canvasID,
			"amountMicrocredits": e.DeltaMicros, "availableDeltaMicrocredits": e.DeltaMicros, "reservedDeltaMicrocredits": int64(0),
			"availableAfterMicrocredits": e.PoolAfterMicros, "reservedAfterMicrocredits": e.ReservedAfterMicros,
			"scene": e.Scene, "note": firstNonEmptyString(huahuaTeamLedgerLabels[e.Type], e.Note), "createdAt": e.CreatedAt,
		})
	}
	total := len(entries)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeCanvasEnvelope(w, http.StatusOK, map[string]any{"entries": entries[start:end], "total": total, "page": page, "limit": size}, "")
	return true
}
