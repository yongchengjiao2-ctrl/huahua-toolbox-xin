package membership

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	AccountScopePersonal = "personal"
	AccountScopeTeam     = "team"

	TeamRoleLeader = "leader"
	TeamRoleMember = "member"

	TeamStatusActive    = "active"
	TeamStatusSuspended = "suspended"

	BillingPrefTeamFirst    = "team_first"
	BillingPrefTeamOnly     = "team_only"
	BillingPrefPersonalOnly = "personal_only"
)

var (
	ErrTeamNotFound      = errors.New("小组不存在")
	ErrTeamForbidden     = errors.New("无权执行该小组管理操作（仅小组统一负责人或平台管理员可操作）")
	ErrTeamSuspended     = errors.New("该小组当前已被停用")
	ErrTeamMemberExists  = errors.New("该用户已在当前小组中")
	ErrTeamMemberMissing = errors.New("该用户不在当前小组中")
	ErrInviteCodeInvalid = errors.New("小组邀请码无效或已失效")
)

var shanghaiLoc = time.FixedZone("CST", 8*3600)

func dayMonthKeys(t time.Time) (string, string) {
	local := t.In(shanghaiLoc)
	return local.Format("2006-01-02"), local.Format("2006-01")
}

// TeamMember tracks a member's role, enable switch, and unified leader-configured quota caps & live consumption.
type TeamMember struct {
	UserID      string `json:"userId"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`    // "leader" | "member"
	Enabled     bool   `json:"enabled"` // Leader one-click enable/disable switch for spending team pool

	// Hard caps configured by the unified group leader (0 = unlimited, >0 = microcredits cap)
	DailyLimitMicros   int64 `json:"dailyLimitMicros"`
	MonthlyLimitMicros int64 `json:"monthlyLimitMicros"`
	TotalLimitMicros   int64 `json:"totalLimitMicros"`

	// Live tracked usage & in-flight reservations
	DailyKey              string `json:"dailyKey"`
	DailyUsedMicros       int64  `json:"dailyUsedMicros"`
	DailyReservedMicros   int64  `json:"dailyReservedMicros"`
	MonthlyKey            string `json:"monthlyKey"`
	MonthlyUsedMicros     int64  `json:"monthlyUsedMicros"`
	MonthlyReservedMicros int64  `json:"monthlyReservedMicros"`
	TotalUsedMicros       int64  `json:"totalUsedMicros"`
	TotalReservedMicros   int64  `json:"totalReservedMicros"`

	Note      string    `json:"note,omitempty"`
	JoinedAt  time.Time `json:"joinedAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TeamGroup represents an organization / studio group ("小组") managed by a unified leader ("统一负责人")
// sharing a central credit & bonus-fen pool with per-member quota governance.
type TeamGroup struct {
	ID                   string                 `json:"id"`
	Name                 string                 `json:"name"`
	Description          string                 `json:"description,omitempty"`
	InviteCode           string                 `json:"inviteCode"`
	LeaderUserID         string                 `json:"leaderUserId"`
	LeaderName           string                 `json:"leaderName"`
	Status               string                 `json:"status"`      // "active" | "suspended"
	DiscountBps          int64                  `json:"discountBps"` // e.g. 8500 = 8.5折, 10000 = 100%
	PoolAvailableMicros  int64                  `json:"poolAvailableMicros"`
	PoolReservedMicros   int64                  `json:"poolReservedMicros"`
	GiftBalanceFen       int64                  `json:"giftBalanceFen"`
	TotalRechargedMicros int64                  `json:"totalRechargedMicros"`
	TotalConsumedMicros  int64                  `json:"totalConsumedMicros"`
	Lots                 []*CreditLot           `json:"lots"`
	Members              map[string]*TeamMember `json:"members"`
	CreatedBy            string                 `json:"createdBy"` // "self_service" | "admin"
	Version              int64                  `json:"version"`
	CreatedAt            time.Time              `json:"createdAt"`
	UpdatedAt            time.Time              `json:"updatedAt"`
}

// TeamLedgerEntry records every credit/recharge/reserve/settle/refund mutation on a TeamGroup's shared pool.
type TeamLedgerEntry struct {
	ID                  string    `json:"id"`
	TeamID              string    `json:"teamId"`
	TeamName            string    `json:"teamName"`
	UserID              string    `json:"userId"`
	ActorName           string    `json:"actorName"`
	Type                string    `json:"type"` // create | recharge | transfer_in | admin_grant | reserve | settle | refund
	DeltaMicros         int64     `json:"deltaMicros"`
	DeltaBonusFen       int64     `json:"deltaBonusFen,omitempty"`
	PoolAfterMicros     int64     `json:"poolAfterMicros"`
	ReservedAfterMicros int64     `json:"reservedAfterMicros"`
	BonusFenAfter       int64     `json:"bonusFenAfter,omitempty"`
	Scene               string    `json:"scene,omitempty"`
	ReferenceID         string    `json:"referenceId,omitempty"`
	Note                string    `json:"note"`
	CreatedAt           time.Time `json:"createdAt"`
}

// TeamSummaryView provides a clean client/UI view of a team and the caller's membership & quota inside it.
type TeamSummaryView struct {
	ID                   string        `json:"id"`
	Name                 string        `json:"name"`
	Description          string        `json:"description,omitempty"`
	InviteCode           string        `json:"inviteCode,omitempty"` // Full code visible to leader/admin, masked for regular members unless leader allows
	LeaderUserID         string        `json:"leaderUserId"`
	LeaderName           string        `json:"leaderName"`
	Status               string        `json:"status"`
	DiscountBps          int64         `json:"discountBps"`
	PoolAvailableMicros  int64         `json:"poolAvailableMicros"`
	PoolReservedMicros   int64         `json:"poolReservedMicros"`
	GiftBalanceFen       int64         `json:"giftBalanceFen"`
	TotalRechargedMicros int64         `json:"totalRechargedMicros"`
	TotalConsumedMicros  int64         `json:"totalConsumedMicros"`
	MemberCount          int           `json:"memberCount"`
	MyRole               string        `json:"myRole,omitempty"`
	MyMember             *TeamMember   `json:"myMember,omitempty"`
	Members              []*TeamMember `json:"members,omitempty"` // Populated for leader/admin or team detail view
	CreatedBy            string        `json:"createdBy"`
	CreatedAt            time.Time     `json:"createdAt"`
	UpdatedAt            time.Time     `json:"updatedAt"`
}

type CreateTeamInput struct {
	Name                string `json:"name"`
	Description         string `json:"description"`
	LeaderUserID        string `json:"leaderUserId"`
	LeaderName          string `json:"leaderName"`
	InitialTransferPts  int64  `json:"initialTransferPoints"` // For self-service: transfer from leader's independent Topup
	AdminGrantPoints    int64  `json:"adminGrantPoints"`      // For admin create: direct platform grant to team pool
	AdminGrantBonusFen  int64  `json:"adminGrantBonusFen"`
	DiscountBps         int64  `json:"discountBps"`
	CreatedByAdminActor string `json:"-"`
}

type UpdateMemberQuotaInput struct {
	TeamID             string `json:"teamId"`
	MemberUserID       string `json:"memberUserId"`
	Enabled            *bool  `json:"enabled,omitempty"`
	DailyLimitPoints   *int64 `json:"dailyLimitPoints,omitempty"`
	MonthlyLimitPoints *int64 `json:"monthlyLimitPoints,omitempty"`
	TotalLimitPoints   *int64 `json:"totalLimitPoints,omitempty"`
	Note               *string `json:"note,omitempty"`
}

func (e *Engine) ensureTeamMapsLocked() {
	if e.data.Teams == nil {
		e.data.Teams = make(map[string]*TeamGroup)
	}
	if e.data.TeamLedgers == nil {
		e.data.TeamLedgers = make([]TeamLedgerEntry, 0, 64)
	}
}

func (e *Engine) generateUniqueInviteCodeLocked() string {
	for {
		raw := "HHT-" + strings.ToUpper(newID("")[:6])
		conflict := false
		for _, t := range e.data.Teams {
			if t != nil && strings.EqualFold(t.InviteCode, raw) {
				conflict = true
				break
			}
		}
		if !conflict {
			return raw
		}
	}
}

func (e *Engine) rolloverMemberPeriodsLocked(m *TeamMember, now time.Time) {
	if m == nil {
		return
	}
	dKey, mKey := dayMonthKeys(now)
	if m.DailyKey != dKey {
		m.DailyKey = dKey
		m.DailyUsedMicros = 0
		m.DailyReservedMicros = 0
	}
	if m.MonthlyKey != mKey {
		m.MonthlyKey = mKey
		m.MonthlyUsedMicros = 0
		m.MonthlyReservedMicros = 0
	}
}

func (e *Engine) recomputeTeamBalancesLocked(t *TeamGroup, now time.Time) {
	if t == nil {
		return
	}
	var avail int64
	for _, lot := range t.Lots {
		if lot == nil {
			continue
		}
		if lot.ExpiresAt != nil && now.After(*lot.ExpiresAt) && lot.RemainingMicros > 0 {
			lot.RemainingMicros = 0
		}
		if lot.RemainingMicros > 0 {
			avail += lot.RemainingMicros
		}
	}
	t.PoolAvailableMicros = avail
	if t.PoolReservedMicros < 0 {
		t.PoolReservedMicros = 0
	}
}

func (e *Engine) appendTeamLedgerLocked(t *TeamGroup, userID, actorName, entryType string, deltaMicros, deltaBonusFen int64, scene, ref, note string, now time.Time) {
	e.ensureTeamMapsLocked()
	e.data.TeamLedgers = append(e.data.TeamLedgers, TeamLedgerEntry{
		ID:                  newID("tled"),
		TeamID:              t.ID,
		TeamName:            t.Name,
		UserID:              userID,
		ActorName:           defaultTierStr(actorName),
		Type:                entryType,
		DeltaMicros:         deltaMicros,
		DeltaBonusFen:       deltaBonusFen,
		PoolAfterMicros:     t.PoolAvailableMicros,
		ReservedAfterMicros: t.PoolReservedMicros,
		BonusFenAfter:       t.GiftBalanceFen,
		Scene:               scene,
		ReferenceID:         ref,
		Note:                note,
		CreatedAt:           now,
	})
}

func (e *Engine) toTeamSummaryLocked(t *TeamGroup, viewerUserID string, isAdmin bool, includeMembers bool, now time.Time) *TeamSummaryView {
	if t == nil {
		return nil
	}
	e.recomputeTeamBalancesLocked(t, now)
	var myRole string
	var myMemberCopy *TeamMember
	if viewerUserID != "" && t.Members != nil {
		if m, ok := t.Members[viewerUserID]; ok && m != nil {
			e.rolloverMemberPeriodsLocked(m, now)
			myRole = m.Role
			cp := *m
			myMemberCopy = &cp
		}
	}
	isLeader := isAdmin || (viewerUserID != "" && t.LeaderUserID == viewerUserID) || myRole == TeamRoleLeader

	invite := ""
	if isLeader {
		invite = t.InviteCode
	} else if len(t.InviteCode) > 6 {
		invite = t.InviteCode[:4] + "****"
	}

	view := &TeamSummaryView{
		ID:                   t.ID,
		Name:                 t.Name,
		Description:          t.Description,
		InviteCode:           invite,
		LeaderUserID:         t.LeaderUserID,
		LeaderName:           t.LeaderName,
		Status:               t.Status,
		DiscountBps:          t.DiscountBps,
		PoolAvailableMicros:  t.PoolAvailableMicros,
		PoolReservedMicros:   t.PoolReservedMicros,
		GiftBalanceFen:       t.GiftBalanceFen,
		TotalRechargedMicros: t.TotalRechargedMicros,
		TotalConsumedMicros:  t.TotalConsumedMicros,
		MemberCount:          len(t.Members),
		MyRole:               myRole,
		MyMember:             myMemberCopy,
		CreatedBy:            t.CreatedBy,
		CreatedAt:            t.CreatedAt,
		UpdatedAt:            t.UpdatedAt,
	}

	if includeMembers && (isLeader || myMemberCopy != nil) {
		members := make([]*TeamMember, 0, len(t.Members))
		for _, m := range t.Members {
			if m == nil {
				continue
			}
			e.rolloverMemberPeriodsLocked(m, now)
			cp := *m
			if !isLeader && cp.UserID != viewerUserID {
				// Non-leader members see basic roster without sensitive notes
				cp.Note = ""
			}
			members = append(members, &cp)
		}
		sort.Slice(members, func(i, j int) bool {
			if members[i].Role != members[j].Role {
				return members[i].Role == TeamRoleLeader
			}
			return members[i].JoinedAt.Before(members[j].JoinedAt)
		})
		view.Members = members
	}
	return view
}

// CreateTeam creates a new group with a unified leader ("统一负责人").
// Supports both self-service creation (with optional personal Topup transfer) and admin creation (with direct grant).
func (e *Engine) CreateTeam(actorUserID string, isAdmin bool, in CreateTeamInput) (*TeamSummaryView, error) {
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 48 {
		return nil, errors.New("小组名称长度需在 2 ~ 48 个字符之间")
	}
	if in.InitialTransferPts < 0 || in.AdminGrantPoints < 0 || in.AdminGrantBonusFen < 0 {
		return nil, errors.New("初始划转或发放额度不能为负数")
	}
	if !isAdmin && (in.AdminGrantPoints > 0 || in.AdminGrantBonusFen > 0) {
		return nil, ErrTeamForbidden
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	leaderID := strings.TrimSpace(in.LeaderUserID)
	if !isAdmin || leaderID == "" {
		leaderID = strings.TrimSpace(actorUserID)
	}
	if leaderID == "" {
		return nil, errors.New("必须指定有效的小组统一负责人账号")
	}

	leaderUser := e.getOrCreateUserLocked(leaderID)
	e.purgeExpiredLotsLocked(leaderUser, now)
	leaderName := strings.TrimSpace(in.LeaderName)
	if leaderName == "" {
		leaderName = leaderUser.DisplayName
	}
	if leaderName == "" {
		leaderName = leaderID
	}

	// Determine team discount (inherit leader's effective plan discount if better, or explicit admin discount)
	leaderPlan, _ := e.effectivePlanForUserLocked(leaderUser, now)
	discountBps := leaderPlan.DiscountBps
	if discountBps <= 0 || discountBps > 10000 {
		discountBps = 10000
	}
	if isAdmin && in.DiscountBps >= 1000 && in.DiscountBps <= 10000 {
		discountBps = in.DiscountBps
	}

	// If self-service initial transfer is requested, deduct ONLY from independent non-license BucketTopup lots!
	var initialLots []*CreditLot
	var initialMicros int64
	if in.InitialTransferPts > 0 {
		if leaderID != actorUserID && !isAdmin {
			return nil, ErrTeamForbidden
		}
		transferMicros := in.InitialTransferPts * MicrocreditScale
		if err := e.deductIndependentTopupLocked(leaderUser, transferMicros); err != nil {
			return nil, err
		}
		initialLots = append(initialLots, &CreditLot{
			ID:              newID("tlot"),
			Bucket:          BucketTopup,
			InitialMicros:   transferMicros,
			RemainingMicros: transferMicros,
			SourceNote:      fmt.Sprintf("负责人 [%s] 建组划入永久积分", leaderName),
			CreatedAt:       now,
		})
		initialMicros += transferMicros
	}

	var grantBonusFen int64
	if isAdmin && (in.AdminGrantPoints > 0 || in.AdminGrantBonusFen > 0) {
		grantMicros := in.AdminGrantPoints * MicrocreditScale
		if grantMicros > 0 {
			initialLots = append(initialLots, &CreditLot{
				ID:              newID("tlot"),
				Bucket:          BucketTopup,
				InitialMicros:   grantMicros,
				RemainingMicros: grantMicros,
				SourceNote:      fmt.Sprintf("后台管理员 [%s] 建组发放团队算力池", defaultTierStr(in.CreatedByAdminActor)),
				CreatedAt:       now,
			})
			initialMicros += grantMicros
		}
		grantBonusFen = in.AdminGrantBonusFen
	}

	dKey, mKey := dayMonthKeys(now)
	createdBy := "self_service"
	if isAdmin && strings.TrimSpace(in.CreatedByAdminActor) != "" {
		createdBy = "admin"
	}

	teamID := newID("team")
	team := &TeamGroup{
		ID:                   teamID,
		Name:                 name,
		Description:          strings.TrimSpace(in.Description),
		InviteCode:           e.generateUniqueInviteCodeLocked(),
		LeaderUserID:         leaderID,
		LeaderName:           leaderName,
		Status:               TeamStatusActive,
		DiscountBps:          discountBps,
		PoolAvailableMicros:  initialMicros,
		GiftBalanceFen:       grantBonusFen,
		TotalRechargedMicros: initialMicros,
		Lots:                 initialLots,
		Members: map[string]*TeamMember{
			leaderID: {
				UserID:      leaderID,
				DisplayName: leaderName,
				Role:        TeamRoleLeader,
				Enabled:     true,
				DailyKey:    dKey,
				MonthlyKey:  mKey,
				JoinedAt:    now,
				UpdatedAt:   now,
				Note:        "小组统一负责人",
			},
		},
		CreatedBy: createdBy,
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	e.data.Teams[teamID] = team

	// Bind leader's active team if not yet set
	if leaderUser.ActiveTeamID == "" {
		leaderUser.ActiveTeamID = teamID
	}
	if leaderUser.BillingPreference == "" {
		leaderUser.BillingPreference = BillingPrefTeamFirst
	}
	if in.InitialTransferPts > 0 {
		e.recomputeBalancesLocked(leaderUser)
		leaderUser.Version++
		leaderUser.UpdatedAt = now
		e.appendLedgerLocked(leaderUser, "team_transfer_out", -(in.InitialTransferPts * MicrocreditScale), "team_fund", teamID,
			fmt.Sprintf("建组【%s】划入小组共享资金池 (-%d 永久积分)", name, in.InitialTransferPts))
	}

	e.appendTeamLedgerLocked(team, leaderID, leaderName, "create", initialMicros, grantBonusFen, "team_create", teamID,
		fmt.Sprintf("创建小组【%s】（统一负责人：%s，初始算力池：%d 积分）", name, leaderName, initialMicros/MicrocreditScale), now)

	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// deductIndependentTopupLocked deducts amountMicros strictly from non-license permanent BucketTopup lots.
// Security invariant: machine-bound HHCODE license credits or expiring subscription credits can NEVER be laundered into a shared team pool.
func (e *Engine) deductIndependentTopupLocked(u *UserMembershipState, amountMicros int64) error {
	if amountMicros <= 0 {
		return errors.New("划转积分必须大于 0")
	}
	var eligible []*CreditLot
	var totalEligible int64
	for _, lot := range u.Lots {
		if lot != nil && lot.Bucket == BucketTopup && lot.RemainingMicros > 0 && strings.TrimSpace(lot.SourceLicenseCode) == "" && lot.ExpiresAt == nil {
			eligible = append(eligible, lot)
			totalEligible += lot.RemainingMicros
		}
	}
	if totalEligible < amountMicros {
		return fmt.Errorf("可划转的个人永久充值积分不足（需要 %.2f 积分，当前可划转永久积分 %.2f；注：体验期积分与一机一码随码绑定积分不可转入共享小组池）",
			float64(amountMicros)/float64(MicrocreditScale),
			float64(totalEligible)/float64(MicrocreditScale))
	}
	sort.Slice(eligible, func(i, j int) bool {
		return eligible[i].CreatedAt.Before(eligible[j].CreatedAt)
	})
	rem := amountMicros
	for _, lot := range eligible {
		if rem == 0 {
			break
		}
		take := lot.RemainingMicros
		if take > rem {
			take = rem
		}
		lot.RemainingMicros -= take
		rem -= take
	}
	return nil
}

// FundTeamFromPersonal transfers permanent topup points from the leader's (or member's, if leader) personal balance into the team pool.
func (e *Engine) FundTeamFromPersonal(actorUserID string, isAdmin bool, teamID string, points int64, note string) (*TeamSummaryView, *UserMembershipState, error) {
	if points <= 0 {
		return nil, nil, errors.New("划入小组池的积分必须大于 0")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, nil, ErrTeamNotFound
	}
	if team.LeaderUserID != actorUserID && !isAdmin {
		return nil, nil, ErrTeamForbidden
	}
	if team.Status != TeamStatusActive {
		return nil, nil, ErrTeamSuspended
	}

	u := e.getOrCreateUserLocked(actorUserID)
	e.purgeExpiredLotsLocked(u, now)
	micros := points * MicrocreditScale
	if err := e.deductIndependentTopupLocked(u, micros); err != nil {
		return nil, nil, err
	}

	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now

	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = fmt.Sprintf("负责人 [%s] 划入永久算力积分", u.DisplayName)
	}

	team.Lots = append(team.Lots, &CreditLot{
		ID:              newID("tlot"),
		Bucket:          BucketTopup,
		InitialMicros:   micros,
		RemainingMicros: micros,
		SourceNote:      cleanNote,
		CreatedAt:       now,
	})
	team.TotalRechargedMicros += micros
	e.recomputeTeamBalancesLocked(team, now)
	team.Version++
	team.UpdatedAt = now

	e.appendLedgerLocked(u, "team_transfer_out", -micros, "team_fund", team.ID,
		fmt.Sprintf("向小组【%s】资金池划入 %d 永久积分", team.Name, points))
	e.appendTeamLedgerLocked(team, actorUserID, u.DisplayName, "transfer_in", micros, 0, "team_fund", u.UserID,
		fmt.Sprintf("%s (+%d 积分)", cleanNote, points), now)

	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), cloneUser(u), nil
}

// AdminGrantTeamCredits allows platform super-admins to directly grant or deduct points & bonusFen on a TeamGroup pool.
func (e *Engine) AdminGrantTeamCredits(teamID string, points int64, bonusFen int64, note, adminActor string) (*TeamSummaryView, error) {
	if points == 0 && bonusFen == 0 {
		return nil, errors.New("发放积分或赠金不能同时为 0")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	e.recomputeTeamBalancesLocked(team, now)

	deltaMicros := points * MicrocreditScale
	if deltaMicros > 0 {
		team.Lots = append(team.Lots, &CreditLot{
			ID:              newID("tlot"),
			Bucket:          BucketTopup,
			InitialMicros:   deltaMicros,
			RemainingMicros: deltaMicros,
			SourceNote:      fmt.Sprintf("管理员 [%s] 后台划拨: %s", defaultTierStr(adminActor), defaultTierStr(note)),
			CreatedAt:       now,
		})
		team.TotalRechargedMicros += deltaMicros
	} else if deltaMicros < 0 {
		needDeduct := -deltaMicros
		if team.PoolAvailableMicros < needDeduct {
			return nil, fmt.Errorf("小组当前可用余额不足以扣减（可用 %.2f 积分）", float64(team.PoolAvailableMicros)/float64(MicrocreditScale))
		}
		rem := needDeduct
		for _, lot := range team.Lots {
			if rem == 0 {
				break
			}
			if lot == nil || lot.RemainingMicros <= 0 {
				continue
			}
			take := lot.RemainingMicros
			if take > rem {
				take = rem
			}
			lot.RemainingMicros -= take
			rem -= take
		}
	}

	if bonusFen != 0 {
		team.GiftBalanceFen += bonusFen
		if team.GiftBalanceFen < 0 {
			team.GiftBalanceFen = 0
		}
	}

	e.recomputeTeamBalancesLocked(team, now)
	team.Version++
	team.UpdatedAt = now

	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = "平台管理员后台额度调配"
	}
	e.appendTeamLedgerLocked(team, "admin", defaultTierStr(adminActor), "admin_grant", deltaMicros, bonusFen, "admin_grant", team.ID,
		fmt.Sprintf("%s（积分变动 %+d，赠金变动 ¥%+.2f）", cleanNote, points, float64(bonusFen)/100.0), now)

	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, "", true, true, now), nil
}

// JoinTeamByInviteCode adds a user into a team via its invite code and sets it as their active team.
func (e *Engine) JoinTeamByInviteCode(userID, username, displayName, inviteCode string) (*TeamSummaryView, error) {
	code := strings.ToUpper(strings.TrimSpace(inviteCode))
	if code == "" {
		return nil, ErrInviteCodeInvalid
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, errors.New("请先登录账号后再加入小组")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	var target *TeamGroup
	for _, t := range e.data.Teams {
		if t != nil && strings.EqualFold(strings.TrimSpace(t.InviteCode), code) {
			target = t
			break
		}
	}
	if target == nil {
		return nil, ErrInviteCodeInvalid
	}
	if target.Status != TeamStatusActive {
		return nil, ErrTeamSuspended
	}
	if target.Members == nil {
		target.Members = make(map[string]*TeamMember)
	}

	u := e.getOrCreateUserLocked(uid)
	disp := strings.TrimSpace(displayName)
	if disp == "" {
		disp = u.DisplayName
	}
	if disp == "" {
		disp = uid
	}

	if existing, ok := target.Members[uid]; ok && existing != nil {
		u.ActiveTeamID = target.ID
		if u.BillingPreference == "" {
			u.BillingPreference = BillingPrefTeamFirst
		}
		_ = e.saveLocked()
		return e.toTeamSummaryLocked(target, uid, false, true, now), nil
	}

	dKey, mKey := dayMonthKeys(now)
	target.Members[uid] = &TeamMember{
		UserID:      uid,
		Username:    strings.TrimSpace(username),
		DisplayName: disp,
		Role:        TeamRoleMember,
		Enabled:     true,
		DailyKey:    dKey,
		MonthlyKey:  mKey,
		JoinedAt:    now,
		UpdatedAt:   now,
	}
	target.Version++
	target.UpdatedAt = now

	u.ActiveTeamID = target.ID
	if u.BillingPreference == "" || u.BillingPreference == BillingPrefPersonalOnly {
		u.BillingPreference = BillingPrefTeamFirst
	}
	u.UpdatedAt = now

	e.appendTeamLedgerLocked(target, uid, disp, "member_join", 0, 0, "team_member", uid,
		fmt.Sprintf("成员【%s】通过邀请码加入小组", disp), now)
	_ = e.saveLocked()
	return e.toTeamSummaryLocked(target, uid, false, true, now), nil
}

// AddTeamMemberDirect allows the unified leader or admin to add a member directly by userId with initial quota caps.
func (e *Engine) AddTeamMemberDirect(actorUserID string, isAdmin bool, teamID, memberUserID, memberUsername, memberDisplayName string, dailyLimitPts, monthlyLimitPts, totalLimitPts int64) (*TeamSummaryView, error) {
	uid := strings.TrimSpace(memberUserID)
	if uid == "" {
		return nil, errors.New("请提供要添加的成员账号")
	}
	if dailyLimitPts < 0 || monthlyLimitPts < 0 || totalLimitPts < 0 {
		return nil, errors.New("成员配额上限不能为负数")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	if team.LeaderUserID != actorUserID && !isAdmin {
		return nil, ErrTeamForbidden
	}
	if team.Members == nil {
		team.Members = make(map[string]*TeamMember)
	}
	if _, exists := team.Members[uid]; exists {
		return nil, ErrTeamMemberExists
	}

	u := e.getOrCreateUserLocked(uid)
	disp := strings.TrimSpace(memberDisplayName)
	if disp == "" {
		disp = u.DisplayName
	}
	if disp == "" {
		disp = uid
	}
	dKey, mKey := dayMonthKeys(now)
	team.Members[uid] = &TeamMember{
		UserID:             uid,
		Username:           strings.TrimSpace(memberUsername),
		DisplayName:        disp,
		Role:               TeamRoleMember,
		Enabled:            true,
		DailyLimitMicros:   dailyLimitPts * MicrocreditScale,
		MonthlyLimitMicros: monthlyLimitPts * MicrocreditScale,
		TotalLimitMicros:   totalLimitPts * MicrocreditScale,
		DailyKey:           dKey,
		MonthlyKey:         mKey,
		JoinedAt:           now,
		UpdatedAt:          now,
	}
	team.Version++
	team.UpdatedAt = now

	if u.ActiveTeamID == "" {
		u.ActiveTeamID = team.ID
		if u.BillingPreference == "" {
			u.BillingPreference = BillingPrefTeamFirst
		}
	}

	e.appendTeamLedgerLocked(team, actorUserID, team.LeaderName, "member_add", 0, 0, "team_member", uid,
		fmt.Sprintf("负责人直接添加组员【%s】", disp), now)
	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// UpdateTeamMemberQuota lets the unified leader (or admin) configure daily/monthly/total caps and enable/disable switch for a member.
func (e *Engine) UpdateTeamMemberQuota(actorUserID string, isAdmin bool, in UpdateMemberQuotaInput) (*TeamSummaryView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(in.TeamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	if team.LeaderUserID != actorUserID && !isAdmin {
		return nil, ErrTeamForbidden
	}
	m, exists := team.Members[strings.TrimSpace(in.MemberUserID)]
	if !exists || m == nil {
		return nil, ErrTeamMemberMissing
	}
	e.rolloverMemberPeriodsLocked(m, now)

	if in.DailyLimitPoints != nil {
		if *in.DailyLimitPoints < 0 {
			return nil, errors.New("每日配额上限不能为负数")
		}
		m.DailyLimitMicros = *in.DailyLimitPoints * MicrocreditScale
	}
	if in.MonthlyLimitPoints != nil {
		if *in.MonthlyLimitPoints < 0 {
			return nil, errors.New("每月配额上限不能为负数")
		}
		m.MonthlyLimitMicros = *in.MonthlyLimitPoints * MicrocreditScale
	}
	if in.TotalLimitPoints != nil {
		if *in.TotalLimitPoints < 0 {
			return nil, errors.New("累计总配额上限不能为负数")
		}
		m.TotalLimitMicros = *in.TotalLimitPoints * MicrocreditScale
	}
	if in.Enabled != nil {
		if m.UserID == team.LeaderUserID && !*in.Enabled && !isAdmin {
			return nil, errors.New("不能停用小组统一负责人自身的权限")
		}
		m.Enabled = *in.Enabled
	}
	if in.Note != nil {
		m.Note = strings.TrimSpace(*in.Note)
	}
	m.UpdatedAt = now
	team.Version++
	team.UpdatedAt = now

	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// RemoveTeamMember removes a member from the team (or allows a non-leader member to leave voluntarily).
func (e *Engine) RemoveTeamMember(actorUserID string, isAdmin bool, teamID, targetUserID string) (*TeamSummaryView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	targetUID := strings.TrimSpace(targetUserID)
	isSelfLeave := actorUserID != "" && actorUserID == targetUID
	if team.LeaderUserID != actorUserID && !isAdmin && !isSelfLeave {
		return nil, ErrTeamForbidden
	}
	if targetUID == team.LeaderUserID {
		return nil, errors.New("统一负责人不可直接移出小组，请先移交小组负责人身份")
	}
	m, exists := team.Members[targetUID]
	if !exists || m == nil {
		return nil, ErrTeamMemberMissing
	}

	delete(team.Members, targetUID)
	team.Version++
	team.UpdatedAt = now

	if u, ok := e.data.Users[targetUID]; ok && u != nil && u.ActiveTeamID == team.ID {
		u.ActiveTeamID = ""
		// Pick another active team if user still belongs to one
		for _, other := range e.data.Teams {
			if other != nil && other.Status == TeamStatusActive && other.Members[targetUID] != nil {
				u.ActiveTeamID = other.ID
				break
			}
		}
		u.UpdatedAt = now
	}

	actionNote := fmt.Sprintf("负责人移除组员【%s】", m.DisplayName)
	if isSelfLeave {
		actionNote = fmt.Sprintf("组员【%s】主动退出小组", m.DisplayName)
	}
	e.appendTeamLedgerLocked(team, actorUserID, m.DisplayName, "member_remove", 0, 0, "team_member", targetUID, actionNote, now)
	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// TransferTeamLeader reassigns the unified leader ("统一负责人") of a TeamGroup.
func (e *Engine) TransferTeamLeader(actorUserID string, isAdmin bool, teamID, newLeaderUserID, newLeaderName string) (*TeamSummaryView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	if team.LeaderUserID != actorUserID && !isAdmin {
		return nil, ErrTeamForbidden
	}
	nextID := strings.TrimSpace(newLeaderUserID)
	if nextID == "" {
		return nil, errors.New("请指定新负责人账号")
	}

	nextUser := e.getOrCreateUserLocked(nextID)
	disp := strings.TrimSpace(newLeaderName)
	if disp == "" {
		disp = nextUser.DisplayName
	}
	if disp == "" {
		disp = nextID
	}

	if oldLeader, ok := team.Members[team.LeaderUserID]; ok && oldLeader != nil {
		oldLeader.Role = TeamRoleMember
		oldLeader.UpdatedAt = now
	}
	dKey, mKey := dayMonthKeys(now)
	if nextMem, ok := team.Members[nextID]; ok && nextMem != nil {
		nextMem.Role = TeamRoleLeader
		nextMem.Enabled = true
		if disp != "" {
			nextMem.DisplayName = disp
		}
		nextMem.UpdatedAt = now
	} else {
		team.Members[nextID] = &TeamMember{
			UserID:      nextID,
			DisplayName: disp,
			Role:        TeamRoleLeader,
			Enabled:     true,
			DailyKey:    dKey,
			MonthlyKey:  mKey,
			JoinedAt:    now,
			UpdatedAt:   now,
			Note:        "小组统一负责人",
		}
	}

	oldLeaderID := team.LeaderUserID
	team.LeaderUserID = nextID
	team.LeaderName = disp
	team.Version++
	team.UpdatedAt = now

	if nextUser.ActiveTeamID == "" {
		nextUser.ActiveTeamID = team.ID
	}

	e.appendTeamLedgerLocked(team, actorUserID, disp, "leader_transfer", 0, 0, "team_leader", nextID,
		fmt.Sprintf("小组统一负责人由 [%s] 变更为 [%s]", oldLeaderID, disp), now)
	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// UpdateTeamSettings updates team name, description, status (admin only for status), or regenerates invite code.
func (e *Engine) UpdateTeamSettings(actorUserID string, isAdmin bool, teamID, name, description, status string, resetInviteCode bool, discountBps int64) (*TeamSummaryView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, ErrTeamNotFound
	}
	if team.LeaderUserID != actorUserID && !isAdmin {
		return nil, ErrTeamForbidden
	}

	if trimmedName := strings.TrimSpace(name); trimmedName != "" {
		if len([]rune(trimmedName)) < 2 || len([]rune(trimmedName)) > 48 {
			return nil, errors.New("小组名称长度需在 2 ~ 48 个字符之间")
		}
		team.Name = trimmedName
	}
	if description != "" {
		team.Description = strings.TrimSpace(description)
	}
	if resetInviteCode {
		team.InviteCode = e.generateUniqueInviteCodeLocked()
	}
	if isAdmin {
		st := strings.ToLower(strings.TrimSpace(status))
		if st == TeamStatusActive || st == TeamStatusSuspended {
			team.Status = st
		}
		if discountBps >= 1000 && discountBps <= 10000 {
			team.DiscountBps = discountBps
		}
	}
	team.Version++
	team.UpdatedAt = now
	_ = e.saveLocked()
	return e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now), nil
}

// SetUserTeamBillingPreference switches the user's active team & deduction priority ("team_first" | "team_only" | "personal_only").
func (e *Engine) SetUserTeamBillingPreference(userID, activeTeamID, preference string) (*UserMembershipState, *TeamSummaryView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	u := e.getOrCreateUserLocked(userID)
	pref := strings.ToLower(strings.TrimSpace(preference))
	switch pref {
	case "", BillingPrefTeamFirst:
		pref = BillingPrefTeamFirst
	case BillingPrefTeamOnly, BillingPrefPersonalOnly:
	default:
		return nil, nil, errors.New("无效的扣费偏好（支持 team_first / team_only / personal_only）")
	}

	var activeSummary *TeamSummaryView
	tid := strings.TrimSpace(activeTeamID)
	if pref == BillingPrefPersonalOnly && tid == "" {
		u.ActiveTeamID = ""
		activeSummary = nil
	} else if tid != "" {
		team, ok := e.data.Teams[tid]
		if !ok || team == nil {
			return nil, nil, ErrTeamNotFound
		}
		if team.Members[u.UserID] == nil {
			return nil, nil, ErrTeamMemberMissing
		}
		u.ActiveTeamID = team.ID
		activeSummary = e.toTeamSummaryLocked(team, u.UserID, false, true, now)
	} else if u.ActiveTeamID != "" {
		if team := e.data.Teams[u.ActiveTeamID]; team != nil && team.Members[u.UserID] != nil {
			activeSummary = e.toTeamSummaryLocked(team, u.UserID, false, true, now)
		} else {
			u.ActiveTeamID = ""
		}
	}

	u.BillingPreference = pref
	u.Version++
	u.UpdatedAt = now
	_ = e.saveLocked()
	return cloneUser(u), activeSummary, nil
}

// ListUserTeams returns all teams the user belongs to, their active team detail, and recent team ledger entries.
func (e *Engine) ListUserTeams(userID string) ([]*TeamSummaryView, *TeamSummaryView, []TeamLedgerEntry) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	u := e.getOrCreateUserLocked(userID)
	var teams []*TeamSummaryView
	for _, t := range e.data.Teams {
		if t == nil || t.Members[u.UserID] == nil {
			continue
		}
		teams = append(teams, e.toTeamSummaryLocked(t, u.UserID, false, true, now))
	}
	sort.Slice(teams, func(i, j int) bool {
		if teams[i].ID == u.ActiveTeamID {
			return true
		}
		if teams[j].ID == u.ActiveTeamID {
			return false
		}
		return teams[i].CreatedAt.After(teams[j].CreatedAt)
	})

	var active *TeamSummaryView
	if u.ActiveTeamID != "" {
		for _, tv := range teams {
			if tv.ID == u.ActiveTeamID {
				active = tv
				break
			}
		}
	}
	if active == nil && len(teams) > 0 && u.BillingPreference != BillingPrefPersonalOnly {
		active = teams[0]
		u.ActiveTeamID = active.ID
		_ = e.saveLocked()
	}

	var ledgers []TeamLedgerEntry
	if active != nil {
		isLeader := active.LeaderUserID == u.UserID || active.MyRole == TeamRoleLeader
		for i := len(e.data.TeamLedgers) - 1; i >= 0 && len(ledgers) < 60; i-- {
			entry := e.data.TeamLedgers[i]
			if entry.TeamID != active.ID {
				continue
			}
			if isLeader || entry.UserID == u.UserID || entry.Type == "recharge" || entry.Type == "admin_grant" || entry.Type == "transfer_in" {
				ledgers = append(ledgers, entry)
			}
		}
	}
	return teams, active, ledgers
}

// GetTeamDetail returns full team summary and ledgers for a specific team (authorized for members, leader, or admin).
func (e *Engine) GetTeamDetail(actorUserID string, isAdmin bool, teamID string) (*TeamSummaryView, []TeamLedgerEntry, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	team, ok := e.data.Teams[strings.TrimSpace(teamID)]
	if !ok || team == nil {
		return nil, nil, ErrTeamNotFound
	}
	mem := team.Members[actorUserID]
	if !isAdmin && mem == nil {
		return nil, nil, ErrTeamForbidden
	}
	isLeader := isAdmin || team.LeaderUserID == actorUserID || (mem != nil && mem.Role == TeamRoleLeader)
	summary := e.toTeamSummaryLocked(team, actorUserID, isAdmin, true, now)

	var ledgers []TeamLedgerEntry
	for i := len(e.data.TeamLedgers) - 1; i >= 0 && len(ledgers) < 100; i-- {
		entry := e.data.TeamLedgers[i]
		if entry.TeamID != team.ID {
			continue
		}
		if isLeader || entry.UserID == actorUserID {
			ledgers = append(ledgers, entry)
		}
	}
	return summary, ledgers, nil
}

// ListAllTeamsAdmin returns all teams across the platform for super-admin governance.
func (e *Engine) ListAllTeamsAdmin() []*TeamSummaryView {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureTeamMapsLocked()
	now := e.now()

	out := make([]*TeamSummaryView, 0, len(e.data.Teams))
	for _, t := range e.data.Teams {
		if t != nil {
			out = append(out, e.toTeamSummaryLocked(t, "", true, true, now))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// tryReserveFromTeamLocked attempts to reserve credits from a TeamGroup pool, enforcing status, member switch, and daily/monthly/total caps.
func (e *Engine) tryReserveFromTeamLocked(u *UserMembershipState, team *TeamGroup, appID, scene, idempotencyKey string, customBaseMicros int64, now time.Time) (*BillingReservation, error) {
	if team == nil {
		return nil, ErrTeamNotFound
	}
	if team.Status != TeamStatusActive {
		return nil, fmt.Errorf("所属小组【%s】当前已被停用，请联系负责人或管理员", team.Name)
	}
	mem, ok := team.Members[u.UserID]
	if !ok || mem == nil {
		return nil, fmt.Errorf("您不在小组【%s】成员名单中", team.Name)
	}
	if !mem.Enabled {
		return nil, fmt.Errorf("您在小组【%s】的算力调用权限已被统一负责人停用", team.Name)
	}

	e.recomputeTeamBalancesLocked(team, now)
	e.rolloverMemberPeriodsLocked(mem, now)

	base := customBaseMicros
	if base <= 0 {
		if configured, exists := e.scenePricing[scene]; exists {
			base = configured
		} else {
			base = 5 * MicrocreditScale
		}
	}
	// Apply the better discount between user's personal plan and team's discount!
	userPlan, _ := e.effectivePlanForUserLocked(u, now)
	discountBps := userPlan.DiscountBps
	if discountBps <= 0 {
		discountBps = 10000
	}
	if team.DiscountBps > 0 && team.DiscountBps < discountBps {
		discountBps = team.DiscountBps
	}
	required := (base * discountBps) / 10000
	free := e.freeFlag.Free()
	if free {
		// HC-28：首月全开放时小组积分池同样不扣，也不受成员额度限制（以前只免了个人钱包）。
		base, required, discountBps = 0, 0, 10000
	}

	// Enforce per-member Daily / Monthly / Total quota caps (including in-flight reservations to prevent concurrent burst bypass!)
	if !free && mem.DailyLimitMicros > 0 && mem.DailyUsedMicros+mem.DailyReservedMicros+required > mem.DailyLimitMicros {
		return nil, fmt.Errorf("已达小组【%s】负责人设定的今日配额上限（今日已用/冻结 %.2f，上限 %.2f 积分）",
			team.Name,
			float64(mem.DailyUsedMicros+mem.DailyReservedMicros)/float64(MicrocreditScale),
			float64(mem.DailyLimitMicros)/float64(MicrocreditScale))
	}
	if !free && mem.MonthlyLimitMicros > 0 && mem.MonthlyUsedMicros+mem.MonthlyReservedMicros+required > mem.MonthlyLimitMicros {
		return nil, fmt.Errorf("已达小组【%s】负责人设定的本月配额上限（本月已用/冻结 %.2f，上限 %.2f 积分）",
			team.Name,
			float64(mem.MonthlyUsedMicros+mem.MonthlyReservedMicros)/float64(MicrocreditScale),
			float64(mem.MonthlyLimitMicros)/float64(MicrocreditScale))
	}
	if !free && mem.TotalLimitMicros > 0 && mem.TotalUsedMicros+mem.TotalReservedMicros+required > mem.TotalLimitMicros {
		return nil, fmt.Errorf("已达小组【%s】负责人设定的累计总配额上限（累计已用/冻结 %.2f，上限 %.2f 积分）",
			team.Name,
			float64(mem.TotalUsedMicros+mem.TotalReservedMicros)/float64(MicrocreditScale),
			float64(mem.TotalLimitMicros)/float64(MicrocreditScale))
	}
	if team.PoolAvailableMicros < required {
		return nil, fmt.Errorf("小组【%s】共享算力资金池余额不足（需要 %.2f 积分，小组池剩余 %.2f 积分），请联系统一负责人 [%s] 充值",
			team.Name,
			float64(required)/float64(MicrocreditScale),
			float64(team.PoolAvailableMicros)/float64(MicrocreditScale),
			team.LeaderName)
	}

	candidates := make([]*CreditLot, 0, len(team.Lots))
	for _, lot := range team.Lots {
		if lot != nil && lot.RemainingMicros > 0 {
			candidates = append(candidates, lot)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Bucket != b.Bucket {
			return a.Bucket == BucketSubscription
		}
		if a.ExpiresAt != nil && b.ExpiresAt != nil {
			return a.ExpiresAt.Before(*b.ExpiresAt)
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})

	rem := required
	var allocs []LotAllocation
	for _, lot := range candidates {
		if rem == 0 {
			break
		}
		take := lot.RemainingMicros
		if take > rem {
			take = rem
		}
		lot.RemainingMicros -= take
		rem -= take
		allocs = append(allocs, LotAllocation{
			LotID:  lot.ID,
			Bucket: lot.Bucket,
			Micros: take,
		})
	}

	team.PoolReservedMicros += required
	e.recomputeTeamBalancesLocked(team, now)
	team.Version++
	team.UpdatedAt = now

	dKey, mKey := dayMonthKeys(now)
	mem.DailyReservedMicros += required
	mem.MonthlyReservedMicros += required
	mem.TotalReservedMicros += required
	mem.UpdatedAt = now

	res := &BillingReservation{
		AppID:            appID,
		ID:               newID("res"),
		UserID:           u.UserID,
		AccountScope:     AccountScopeTeam,
		TeamID:           team.ID,
		TeamName:         team.Name,
		ReservedDayKey:   dKey,
		ReservedMonthKey: mKey,
		IdempotencyKey:   idempotencyKey,
		Scene:            scene,
		BaseMicros:       base,
		DiscountBps:      discountBps,
		ReservedMicros:   required,
		Allocations:      allocs,
		Status:           ReservationActive,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	e.data.Reservations[res.ID] = res

	note := fmt.Sprintf("小组算力预冻结 [%s] · 小组【%s】(折扣 %.1f折)", scene, team.Name, float64(discountBps)/1000.0)
	e.appendTeamLedgerLocked(team, u.UserID, mem.DisplayName, "reserve", -required, 0, scene, res.ID, note, now)
	e.appendLedgerWithTeamLocked(u, "team_reserve", 0, -required, team.ID, team.Name, scene, res.ID, note)
	_ = e.saveLocked()
	return cloneReservation(res), nil
}

func (e *Engine) returnToTeamLotsLocked(t *TeamGroup, allocs []LotAllocation, amount int64, now time.Time) {
	rem := amount
	for i := len(allocs) - 1; i >= 0 && rem > 0; i-- {
		give := allocs[i].Micros
		if give > rem {
			give = rem
		}
		matched := false
		for _, lot := range t.Lots {
			if lot != nil && lot.ID == allocs[i].LotID {
				lot.RemainingMicros += give
				matched = true
				break
			}
		}
		if !matched {
			t.Lots = append(t.Lots, &CreditLot{
				ID:              newID("tlot"),
				Bucket:          allocs[i].Bucket,
				InitialMicros:   give,
				RemainingMicros: give,
				SourceNote:      "小组预冻结冲正退回",
				CreatedAt:       now,
			})
		}
		rem -= give
	}
}

func cloneTeamSummary(v *TeamSummaryView) *TeamSummaryView {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	var cp TeamSummaryView
	_ = json.Unmarshal(raw, &cp)
	return &cp
}
