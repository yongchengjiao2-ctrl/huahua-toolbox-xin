package huahua

// HC-09 · 花花团队 → 画布团队。
//
// core-engine 在每个反代请求上注入 X-Huahua-Teams（base64url 编码的 JSON，见
// services/core-engine/cmd/core-engine/yingce_teams.go）：当前账号所在的花花小组、它在每个小组的角色和小组完整名单。
// 只有密钥正确的请求才会走到这里（总中间件先校验密钥）。本文件负责：
//   - 覆盖式同步：按名单建立/更新上游团队（teams）与成员（team_memberships）；名单里没有的成员结束成员关系；
//     当前账号已不在的花花团队，结束它的成员关系。上游团队 ID = core-engine 给的画布团队 ID。
//   - 角色：花花 所有者 / 管理员 / 成员。上游只有 owner / member：所有者和管理员都写成上游 owner
//     （上游“仅所有者”的素材整理等能力对两者开放），花花角色另存在 huahua_team_roles，用于权限判断和界面显示。
//   - 权限：团队的创建、邀请、移除成员、退出、转让、解散、额度划转一律由花花工具箱管理（403，reason=huahua_team_managed，
//     前端据此请宿主打开工具箱团队管理）；花花团队里的“成员”不能删除团队画布、团队素材和素材文件夹。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// HeaderTeams 是 core-engine 注入的“所在花花团队”头。
	HeaderTeams = "X-Huahua-Teams"

	TeamRoleOwner  = "owner"
	TeamRoleAdmin  = "admin"
	TeamRoleMember = "member"

	teamManagedReason = "huahua_team_managed"
	teamRoleReason    = "huahua_team_role"

	// TeamManagedMessage 是团队管理类操作的统一提示。
	TeamManagedMessage = "花花画布的团队由花花工具箱统一管理：创建团队、邀请或移除成员、退出团队、积分划转请在花花工具箱「会员中心 → 团队」中操作"
	// TeamMemberDeleteMessage 是团队“成员”删除团队内容时的提示。
	TeamMemberDeleteMessage = "团队画布和团队素材只能由团队所有者或管理员删除"
)

// TeamLink 记录由花花团队映射来的上游团队。
type TeamLink struct {
	TeamID       string    `gorm:"primaryKey;size:36"`
	HuahuaTeamID string    `gorm:"size:160;not null;index"`
	UpdatedAt    time.Time `gorm:"not null"`
}

func (TeamLink) TableName() string { return "huahua_team_links" }

// TeamRole 记录花花团队角色（所有者 / 管理员 / 成员）。
type TeamRole struct {
	TeamID    string    `gorm:"primaryKey;size:36"`
	UserID    string    `gorm:"primaryKey;size:36"`
	Role      string    `gorm:"size:16;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (TeamRole) TableName() string { return "huahua_team_roles" }

// TeamsPayload 是 X-Huahua-Teams 解码后的内容。
type TeamsPayload struct {
	V     int          `json:"v"`
	Teams []TeamRecord `json:"teams"`
}

// TeamRecord 是一个花花团队。
type TeamRecord struct {
	ID           string         `json:"id"`
	HuahuaTeamID string         `json:"huahuaTeamId"`
	Name         string         `json:"name"`
	Role         string         `json:"role"`
	OwnerUserID  string         `json:"ownerUserId"`
	Members      []TeamMemberIn `json:"members"`
}

// TeamMemberIn 是花花团队名单里的一个成员（UserID 是花花用户 ID）。
type TeamMemberIn struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

// ParseTeamsHeader 解码 X-Huahua-Teams。present=false 表示没有这个头（旧版 core-engine），此时不动团队。
func ParseTeamsHeader(value string) (payload TeamsPayload, present bool, err error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return TeamsPayload{}, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
	if err != nil {
		return TeamsPayload{}, true, errors.New("团队信息格式不正确")
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return TeamsPayload{}, true, errors.New("团队信息格式不正确")
	}
	clean := payload.Teams[:0]
	for _, t := range payload.Teams {
		t.ID = strings.TrimSpace(t.ID)
		if t.ID == "" || len(t.ID) > 36 || !localUserIDPattern.MatchString(t.ID) {
			continue
		}
		t.Role = NormalizeTeamRole(t.Role)
		for i := range t.Members {
			t.Members[i].Role = NormalizeTeamRole(t.Members[i].Role)
		}
		clean = append(clean, t)
	}
	payload.Teams = clean
	return payload, true, nil
}

// NormalizeTeamRole 把花花团队角色规范为 owner / admin / member。
func NormalizeTeamRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "leader", "所有者", "负责人":
		return TeamRoleOwner
	case "admin", "manager", "管理员":
		return TeamRoleAdmin
	}
	return TeamRoleMember
}

// upstreamTeamRole：上游只有 owner / member，花花管理员按 owner 写入。
func upstreamTeamRole(role string) string {
	if role == TeamRoleOwner || role == TeamRoleAdmin {
		return model.TeamOwner
	}
	return model.TeamMember
}

type teamState struct {
	mu   sync.Mutex
	last map[string]string // 花花用户 ID → 上次同步的头内容哈希
}

func (b *Bridge) migrateTeamTables() error {
	return b.db.AutoMigrate(&TeamLink{}, &TeamRole{})
}

// SyncTeams 按 X-Huahua-Teams 覆盖式同步当前账号的团队。内容与上次相同时直接返回。
func (b *Bridge) SyncTeams(ident Identity, user *model.User, headerValue string) error {
	payload, present, err := ParseTeamsHeader(headerValue)
	if !present {
		return nil
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(user.ID + "\x00" + strings.TrimSpace(headerValue)))
	key := hex.EncodeToString(sum[:])
	b.teams.mu.Lock()
	defer b.teams.mu.Unlock()
	if b.teams.last == nil {
		b.teams.last = map[string]string{}
	}
	if b.teams.last[ident.UserID] == key {
		return nil
	}
	if err := b.syncTeamsLocked(ident, user, payload); err != nil {
		return err
	}
	b.teams.last[ident.UserID] = key
	return nil
}

// forgetTeamSync 让下一次请求重新同步（测试和排障用）。
func (b *Bridge) forgetTeamSync() {
	b.teams.mu.Lock()
	b.teams.last = map[string]string{}
	b.teams.mu.Unlock()
}

func (b *Bridge) syncTeamsLocked(ident Identity, user *model.User, payload TeamsPayload) error {
	now := b.now()
	keep := map[string]bool{}
	for _, t := range payload.Teams {
		// 名单里的花花账号先对应到本地用户（还没打开过画布的成员也建好账号，不建会话）。
		locals := map[string]string{ident.UserID: user.ID}
		b.userMu.Lock()
		for _, m := range t.Members {
			if _, ok := locals[m.UserID]; ok || strings.TrimSpace(m.UserID) == "" {
				continue
			}
			local, err := b.ensureRosterUser(m)
			if err != nil {
				b.userMu.Unlock()
				return err
			}
			locals[m.UserID] = local.ID
		}
		b.userMu.Unlock()
		roster := map[string]string{} // 本地用户 ID → 花花角色
		for _, m := range t.Members {
			if local := locals[m.UserID]; local != "" {
				roster[local] = m.Role
			}
		}
		// 名单里总有当前账号自己（core-engine 只下发它所在的团队）。
		if _, ok := roster[user.ID]; !ok {
			roster[user.ID] = t.Role
		}
		owner := locals[t.OwnerUserID]
		if owner == "" {
			for local, role := range roster {
				if role == TeamRoleOwner {
					owner = local
				}
			}
		}
		if owner == "" {
			owner = user.ID
		}
		if err := b.db.Transaction(func(tx *gorm.DB) error { return b.upsertTeam(tx, t, owner, roster, now) }); err != nil {
			return err
		}
		keep[t.ID] = true
	}
	// 当前账号已不在的花花团队：结束它的成员关系。
	var stale []string
	if err := b.db.Model(&model.TeamMembership{}).
		Joins("JOIN huahua_team_links l ON l.team_id = team_memberships.team_id").
		Where("team_memberships.user_id = ? AND team_memberships.status = ?", user.ID, model.TeamActive).
		Pluck("team_memberships.team_id", &stale).Error; err != nil {
		return err
	}
	for _, teamID := range stale {
		if keep[teamID] {
			continue
		}
		if err := b.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&model.TeamMembership{}).Where("team_id = ? AND user_id = ? AND status = ?", teamID, user.ID, model.TeamActive).
				Updates(map[string]any{"status": model.TeamLeft, "ended_at": now}).Error; err != nil {
				return err
			}
			return tx.Where("team_id = ? AND user_id = ?", teamID, user.ID).Delete(&TeamRole{}).Error
		}); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bridge) upsertTeam(tx *gorm.DB, t TeamRecord, owner string, roster map[string]string, now time.Time) error {
	name := clampRunes(t.Name, 80)
	if name == "" {
		name = "花花团队"
	}
	var team model.Team
	err := tx.Where("id = ?", t.ID).Take(&team).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		team = model.Team{ID: t.ID, Name: name, OwnerUserID: owner, Status: model.TeamActive, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&team).Error; err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		updates := map[string]any{}
		if team.Name != name {
			updates["name"] = name
		}
		if team.OwnerUserID != owner {
			updates["owner_user_id"] = owner
		}
		if team.Status != model.TeamActive {
			updates["status"] = model.TeamActive
		}
		if team.ParentID != "" {
			updates["parent_id"] = ""
		}
		if len(updates) > 0 {
			updates["updated_at"] = now
			if err := tx.Model(&model.Team{}).Where("id = ?", t.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
	}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "team_id"}}, DoUpdates: clause.AssignmentColumns([]string{"huahua_team_id", "updated_at"})}).
		Create(&TeamLink{TeamID: t.ID, HuahuaTeamID: firstNonEmpty(t.HuahuaTeamID, t.ID), UpdatedAt: now}).Error; err != nil {
		return err
	}
	repo := repository.New(tx)
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.CreditAccount{Kind: model.CreditAccountTeamPool, TeamID: t.ID}).Error; err != nil {
		return err
	}
	var active []model.TeamMembership
	if err := tx.Where("team_id = ? AND status = ?", t.ID, model.TeamActive).Find(&active).Error; err != nil {
		return err
	}
	existing := map[string]model.TeamMembership{}
	for _, m := range active {
		if _, ok := roster[m.UserID]; !ok {
			if err := tx.Model(&model.TeamMembership{}).Where("id = ?", m.ID).Updates(map[string]any{"status": model.TeamLeft, "ended_at": now}).Error; err != nil {
				return err
			}
			continue
		}
		existing[m.UserID] = m
	}
	if err := tx.Where("team_id = ?", t.ID).Delete(&TeamRole{}).Error; err != nil {
		return err
	}
	for local, role := range roster {
		want := upstreamTeamRole(role)
		if m, ok := existing[local]; ok {
			if m.Role != want {
				if err := tx.Model(&model.TeamMembership{}).Where("id = ?", m.ID).Update("role", want).Error; err != nil {
					return err
				}
			}
		} else {
			m := model.TeamMembership{ID: kernel.NewID(), TeamID: t.ID, UserID: local, Role: want, Status: model.TeamActive, CreatedAt: now}
			if err := tx.Create(&m).Error; err != nil {
				return err
			}
			if err := repo.OpenTeamWallets(t.ID, m.ID, false); err != nil {
				return err
			}
		}
		if err := tx.Create(&TeamRole{TeamID: t.ID, UserID: local, Role: role, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// ensureRosterUser 为名单里的花花账号找到/建立本地用户；已有账号不改它的资料和角色（以本人登录时的身份头为准）。
func (b *Bridge) ensureRosterUser(m TeamMemberIn) (*model.User, error) {
	var link model.UserIdentity
	err := b.db.Where("provider = ? AND subject = ?", IdentityProvider, m.UserID).First(&link).Error
	if err == nil {
		var user model.User
		if err := b.db.Where("id = ?", link.UserID).First(&user).Error; err == nil {
			return &user, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	ident := Identity{UserID: m.UserID, Username: firstNonEmpty(m.Username, m.UserID), DisplayName: firstNonEmpty(m.DisplayName, m.Username, m.UserID), Role: "user"}
	return b.ensureUser(ident)
}

// TeamRoleOf 返回 userID（本地用户）在花花团队 teamID 里的角色；不是花花映射来的团队返回 managed=false。
func (b *Bridge) TeamRoleOf(teamID, userID string) (role string, managed bool) {
	var link TeamLink
	if err := b.db.Where("team_id = ?", teamID).Take(&link).Error; err != nil {
		return "", false
	}
	var r TeamRole
	if err := b.db.Where("team_id = ? AND user_id = ?", teamID, userID).Take(&r).Error; err != nil {
		return "", true
	}
	return r.Role, true
}

// HuahuaTeamIDOf 返回画布团队对应的花花团队 ID（不是映射来的返回空串）。
func (b *Bridge) HuahuaTeamIDOf(teamID string) string {
	var link TeamLink
	if err := b.db.Where("team_id = ?", teamID).Take(&link).Error; err != nil {
		return ""
	}
	return link.HuahuaTeamID
}

// teamPathParts 拆出 /api/teams/:teamId/<rest>；不是团队路径时 ok=false。
func teamPathParts(path string) (teamID, rest string, ok bool) {
	tail, found := strings.CutPrefix(path, "/api/teams/")
	if !found || tail == "" {
		return "", "", false
	}
	teamID, rest, _ = strings.Cut(tail, "/")
	return teamID, rest, teamID != ""
}

// isTeamManagementRequest：团队管理类操作，一律交给花花工具箱。
func isTeamManagementRequest(method, path string) (teamID string, managed bool) {
	if method == http.MethodPost && (path == "/api/teams" || path == "/api/teams/") {
		return "", true
	}
	if strings.HasPrefix(path, "/api/team-invitations/") && method == http.MethodPost {
		return "", true
	}
	teamID, rest, ok := teamPathParts(path)
	if !ok || teamID == "credit-overview" {
		return "", false
	}
	switch {
	case rest == "" && method == http.MethodDelete,
		rest == "groups" && method == http.MethodPost,
		rest == "transfer-ownership",
		rest == "invite-candidates",
		rest == "invitations" || strings.HasPrefix(rest, "invitations/"),
		strings.HasPrefix(rest, "members/") && method == http.MethodDelete,
		strings.HasPrefix(rest, "members/") && (strings.HasSuffix(rest, "/allocate") || strings.HasSuffix(rest, "/reclaim")),
		rest == "leave",
		strings.HasPrefix(rest, "wallet/") && method != http.MethodGet:
		return teamID, true
	}
	return "", false
}

// isTeamContentDelete：删除团队画布、团队素材、素材文件夹。
func isTeamContentDelete(method, path string) (teamID string, ok bool) {
	teamID, rest, found := teamPathParts(path)
	if !found {
		return "", false
	}
	switch {
	case method == http.MethodDelete && (strings.HasPrefix(rest, "workspace/canvas-projects/") ||
		strings.HasPrefix(rest, "workspace/assets/") || strings.HasPrefix(rest, "workspace/asset-folders/")):
		return teamID, true
	case method == http.MethodPost && rest == "workspace/assets/batch-delete":
		return teamID, true
	}
	return "", false
}

func abortTeam(c *gin.Context, status int, msg, reason string, data any) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "data": data, "msg": msg, "reason": reason})
}

// enforceTeams 在同步之后、交给上游之前检查团队权限；返回 false 表示已拒绝。
func (b *Bridge) enforceTeams(c *gin.Context, user *model.User) bool {
	method, path := c.Request.Method, c.Request.URL.Path
	if teamID, blocked := isTeamManagementRequest(method, path); blocked {
		abortTeam(c, http.StatusForbidden, TeamManagedMessage, teamManagedReason, gin.H{"action": "huahua:open-team", "teamId": b.HuahuaTeamIDOf(teamID)})
		return false
	}
	if teamID, del := isTeamContentDelete(method, path); del {
		if role, managed := b.TeamRoleOf(teamID, user.ID); managed && role != TeamRoleOwner && role != TeamRoleAdmin {
			abortTeam(c, http.StatusForbidden, TeamMemberDeleteMessage, teamRoleReason, gin.H{"teamId": b.HuahuaTeamIDOf(teamID), "role": role})
			return false
		}
	}
	return true
}

// ---- 响应补充：团队列表、团队详情、成员列表带上花花角色 ----

type captureWriter struct {
	gin.ResponseWriter
	body   []byte
	status int
}

func (w *captureWriter) Write(p []byte) (int, error) {
	w.body = append(w.body, p...)
	return len(p), nil
}
func (w *captureWriter) WriteString(s string) (int, error) {
	w.body = append(w.body, s...)
	return len(s), nil
}
func (w *captureWriter) WriteHeader(code int) { w.status = code }
func (w *captureWriter) WriteHeaderNow()      {}
func (w *captureWriter) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
func (w *captureWriter) Written() bool { return w.status != 0 || len(w.body) > 0 }
func (w *captureWriter) Size() int     { return len(w.body) }

// teamDecorateKind：0 不处理；1 团队列表；2 单个团队；3 成员列表。
func teamDecorateKind(method, path string) (int, string) {
	if method != http.MethodGet {
		return 0, ""
	}
	if path == "/api/teams" {
		return 1, ""
	}
	teamID, rest, ok := teamPathParts(path)
	if !ok || teamID == "credit-overview" {
		return 0, ""
	}
	switch rest {
	case "":
		return 2, teamID
	case "members":
		return 3, teamID
	}
	return 0, ""
}

// runDecorated 执行后续处理器并给团队相关 JSON 补上 huahuaRole / huahuaManaged / huahuaTeamId。
func (b *Bridge) runDecorated(c *gin.Context, user *model.User) bool {
	kind, teamID := teamDecorateKind(c.Request.Method, c.Request.URL.Path)
	if kind == 0 {
		return false
	}
	orig := c.Writer
	cw := &captureWriter{ResponseWriter: orig}
	c.Writer = cw
	c.Next()
	c.Writer = orig
	body := cw.body
	if cw.Status() < 300 {
		if decorated, err := b.decorateTeamJSON(kind, teamID, user, body); err == nil {
			body = decorated
		}
	}
	orig.Header().Del("Content-Length")
	orig.WriteHeader(cw.Status())
	_, _ = orig.Write(body)
	return true
}

func (b *Bridge) decorateTeamJSON(kind int, teamID string, user *model.User, body []byte) ([]byte, error) {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	raw, ok := env["data"]
	if !ok {
		return body, nil
	}
	decorateTeam := func(item map[string]any) {
		id, _ := item["id"].(string)
		if role, managed := b.TeamRoleOf(id, user.ID); managed {
			item["huahuaManaged"] = true
			item["huahuaRole"] = role
			item["huahuaTeamId"] = b.HuahuaTeamIDOf(id)
		}
	}
	var out any
	switch kind {
	case 1:
		var items []map[string]any
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for _, item := range items {
			decorateTeam(item)
		}
		out = items
	case 2:
		var item map[string]any
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		decorateTeam(item)
		out = item
	case 3:
		var items []map[string]any
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		if _, managed := b.TeamRoleOf(teamID, user.ID); managed {
			var roles []TeamRole
			if err := b.db.Where("team_id = ?", teamID).Find(&roles).Error; err != nil {
				return nil, err
			}
			byUser := map[string]string{}
			for _, r := range roles {
				byUser[r.UserID] = r.Role
			}
			for _, item := range items {
				uid, _ := item["userId"].(string)
				if role := byUser[uid]; role != "" {
					item["huahuaRole"] = role
				}
			}
		}
		out = items
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	env["data"] = encoded
	return json.Marshal(env)
}
