package huahua_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
)

var (
	bob   = actor{uid: "u_bob", username: "bob", display: "鲍勃", role: "user"}
	carol = actor{uid: "u_carol", username: "carol", display: "卡萝", role: "user"}
)

type rosterMember struct{ uid, username, display, role string }

func teamsHeader(t *testing.T, teams ...map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"v": 1, "teams": teams})
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// hhTeam 构造一个花花团队（viewer 是当前账号）；与 core-engine yingce_teams.go 的下发格式一致。
func hhTeam(id, name, owner string, viewer string, members ...rosterMember) map[string]any {
	list := []map[string]any{}
	role := "member"
	for _, m := range members {
		list = append(list, map[string]any{"userId": m.uid, "username": m.username, "displayName": m.display, "role": m.role})
		if m.uid == viewer {
			role = m.role
		}
	}
	return map[string]any{"id": id, "huahuaTeamId": "hh:" + id, "name": name, "role": role, "ownerUserId": owner, "members": list}
}

func (a actor) withTeams(value string) http.Header {
	h := a.headers()
	h.Set(huahua.HeaderTeams, value)
	return h
}

var (
	rAlice = rosterMember{"u_alice", "alice", "爱丽丝 Alice", "owner"}
	rBob   = rosterMember{"u_bob", "bob", "鲍勃", "admin"}
	rCarol = rosterMember{"u_carol", "carol", "卡萝", "member"}
)

type teamSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	OwnerUserID   string `json:"ownerUserId"`
	Role          string `json:"role"`
	HuahuaRole    string `json:"huahuaRole"`
	HuahuaManaged bool   `json:"huahuaManaged"`
	HuahuaTeamID  string `json:"huahuaTeamId"`
}

type teamMember struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	Role       string `json:"role"`
	HuahuaRole string `json:"huahuaRole"`
	Username   string `json:"username"`
}

func listTeamsAs(t *testing.T, e *testEngine, h http.Header) []teamSummary {
	t.Helper()
	res := e.do(http.MethodGet, "/api/teams", h, nil)
	if res.Status != http.StatusOK {
		t.Fatalf("GET /api/teams = %d %s", res.Status, res.Raw)
	}
	var out []teamSummary
	res.decode(t, &out)
	return out
}

func TestParseTeamsHeader(t *testing.T) {
	if _, present, err := huahua.ParseTeamsHeader(""); present || err != nil {
		t.Fatalf("empty header should be absent, got present=%v err=%v", present, err)
	}
	if _, present, err := huahua.ParseTeamsHeader("%%%"); !present || err == nil {
		t.Fatal("garbage header should be rejected")
	}
	raw := teamsHeader(t, map[string]any{"id": "bad id!", "name": "x"}, hhTeam("team_ok", "好团队", "u_alice", "u_alice", rAlice, rosterMember{"u_x", "x", "X", "负责人"}))
	p, present, err := huahua.ParseTeamsHeader(raw)
	if err != nil || !present || len(p.Teams) != 1 || p.Teams[0].ID != "team_ok" {
		t.Fatalf("unexpected parse: %+v %v", p, err)
	}
	if got := p.Teams[0].Members[1].Role; got != huahua.TeamRoleOwner {
		t.Fatalf("负责人 should map to owner, got %q", got)
	}
	for in, want := range map[string]string{"leader": "owner", "OWNER": "owner", "admin": "admin", "管理员": "admin", "member": "member", "": "member", "weird": "member"} {
		if got := huahua.NormalizeTeamRole(in); got != want {
			t.Fatalf("NormalizeTeamRole(%q) = %q, want %q", in, got, want)
		}
	}
}

// 同步：所有者打开画布即建立团队和完整名单（还没打开过画布的成员也建好账号），角色按花花为准。
func TestTeamSyncCreatesTeamAndRoster(t *testing.T) {
	e := newTestEngine(t)
	header := teamsHeader(t, hhTeam("team_star", "星河工作室", "u_alice", "u_alice", rAlice, rBob, rCarol))
	teams := listTeamsAs(t, e, alice.withTeams(header))
	if len(teams) != 1 {
		t.Fatalf("alice teams = %+v", teams)
	}
	got := teams[0]
	if got.ID != "team_star" || got.Name != "星河工作室" || got.Role != model.TeamOwner || got.HuahuaRole != "owner" || !got.HuahuaManaged || got.HuahuaTeamID != "hh:team_star" {
		t.Fatalf("alice team = %+v", got)
	}
	res := e.do(http.MethodGet, "/api/teams/team_star/members", alice.withTeams(header), nil)
	var members []teamMember
	res.decode(t, &members)
	roles := map[string]string{}
	upstream := map[string]string{}
	for _, m := range members {
		roles[m.Username] = m.HuahuaRole
		upstream[m.Username] = m.Role
	}
	want := map[string]string{"alice": "owner", "bob": "admin", "carol": "member"}
	for name, role := range want {
		if roles[name] != role {
			t.Fatalf("member %s huahuaRole = %q want %q (all=%+v)", name, roles[name], role, members)
		}
	}
	if upstream["bob"] != model.TeamOwner || upstream["carol"] != model.TeamMember {
		t.Fatalf("upstream roles = %+v (admin should be upstream owner)", upstream)
	}
	// 鲍勃第一次打开画布：沿用同步时建好的账号，看到同一个团队，角色是管理员。
	bobHeader := teamsHeader(t, hhTeam("team_star", "星河工作室", "u_alice", "u_bob", rAlice, rBob, rCarol))
	bobTeams := listTeamsAs(t, e, bob.withTeams(bobHeader))
	if len(bobTeams) != 1 || bobTeams[0].HuahuaRole != "admin" {
		t.Fatalf("bob teams = %+v", bobTeams)
	}
	var users int64
	e.db.Model(&model.User{}).Where("username IN ?", []string{"alice", "bob", "carol"}).Count(&users)
	if users != 3 {
		t.Fatalf("expected 3 local users, got %d", users)
	}
	var sess struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	e.do(http.MethodGet, "/api/auth/session", bob.withTeams(bobHeader), nil).decode(t, &sess)
	if sess.User.ID != "u_bob" {
		t.Fatalf("bob session user = %+v", sess.User)
	}
}

// 覆盖式：花花侧改名、换角色、移除成员、换负责人，画布随之变化；账号离开花花团队后看不到它。
func TestTeamSyncOverwritesAndRemoves(t *testing.T) {
	e := newTestEngine(t)
	first := teamsHeader(t, hhTeam("team_star", "星河工作室", "u_alice", "u_alice", rAlice, rBob, rCarol))
	listTeamsAs(t, e, alice.withTeams(first))
	// 卡萝被移除、鲍勃降为成员、团队改名。
	second := teamsHeader(t, hhTeam("team_star", "星河影业", "u_alice", "u_alice", rAlice, rosterMember{"u_bob", "bob", "鲍勃", "member"}))
	teams := listTeamsAs(t, e, alice.withTeams(second))
	if teams[0].Name != "星河影业" {
		t.Fatalf("rename not synced: %+v", teams)
	}
	var members []teamMember
	e.do(http.MethodGet, "/api/teams/team_star/members", alice.withTeams(second), nil).decode(t, &members)
	if len(members) != 2 {
		t.Fatalf("carol should be removed: %+v", members)
	}
	for _, m := range members {
		if m.Username == "bob" && (m.Role != model.TeamMember || m.HuahuaRole != "member") {
			t.Fatalf("bob should be member now: %+v", m)
		}
	}
	// 卡萝自己打开画布（花花侧已不在任何团队）：看不到团队，直接访问团队画布被上游拒绝。
	none := teamsHeader(t)
	if got := listTeamsAs(t, e, carol.withTeams(none)); len(got) != 0 {
		t.Fatalf("carol should have no teams: %+v", got)
	}
	if res := e.do(http.MethodGet, "/api/teams/team_star/workspace/canvas-projects", carol.withTeams(none), nil); res.Status != http.StatusForbidden {
		t.Fatalf("removed member reading team canvas = %d %s", res.Status, res.Raw)
	}
	// 负责人转给鲍勃（花花侧操作），爱丽丝变成员。
	third := teamsHeader(t, hhTeam("team_star", "星河影业", "u_bob", "u_alice", rosterMember{"u_alice", "alice", "爱丽丝 Alice", "member"}, rosterMember{"u_bob", "bob", "鲍勃", "owner"}))
	teams = listTeamsAs(t, e, alice.withTeams(third))
	if teams[0].OwnerUserID != "u_bob" || teams[0].HuahuaRole != "member" || teams[0].Role != model.TeamMember {
		t.Fatalf("owner transfer not synced: %+v", teams)
	}
	// 爱丽丝退出花花团队：自己的成员关系结束。
	if got := listTeamsAs(t, e, alice.withTeams(none)); len(got) != 0 {
		t.Fatalf("alice left but still sees %+v", got)
	}
	// 没有团队头（旧版 core-engine）时不动团队。
	listTeamsAs(t, e, bob.withTeams(third))
	if got := listTeamsAs(t, e, bob.headers()); len(got) != 1 {
		t.Fatalf("absent header should keep teams, got %+v", got)
	}
}

// 团队的创建、邀请、移除、退出、转让、解散、额度划转都交给花花工具箱。
func TestTeamManagementRedirectsToToolbox(t *testing.T) {
	e := newTestEngine(t)
	header := teamsHeader(t, hhTeam("team_star", "星河工作室", "u_alice", "u_alice", rAlice, rBob, rCarol))
	listTeamsAs(t, e, alice.withTeams(header))
	var members []teamMember
	e.do(http.MethodGet, "/api/teams/team_star/members", alice.withTeams(header), nil).decode(t, &members)
	carolMembership := ""
	for _, m := range members {
		if m.Username == "carol" {
			carolMembership = m.ID
		}
	}
	cases := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/teams", map[string]string{"name": "自建团队"}},
		{http.MethodPost, "/api/teams/team_star/groups", map[string]string{"name": "剪辑组"}},
		{http.MethodDelete, "/api/teams/team_star", nil},
		{http.MethodPost, "/api/teams/team_star/transfer-ownership", map[string]string{"membershipId": carolMembership}},
		{http.MethodGet, "/api/teams/team_star/invite-candidates?q=a", nil},
		{http.MethodPost, "/api/teams/team_star/invitations", map[string]string{"inviteeUserId": "u_x"}},
		{http.MethodDelete, "/api/teams/team_star/members/" + carolMembership, nil},
		{http.MethodPost, "/api/teams/team_star/leave", nil},
		{http.MethodPost, "/api/teams/team_star/wallet/fund", map[string]any{"amountMicrocredits": 1, "idempotencyKey": "k"}},
		{http.MethodPost, "/api/teams/team_star/members/" + carolMembership + "/allocate", map[string]any{"amountMicrocredits": 1, "idempotencyKey": "k"}},
		{http.MethodPost, "/api/team-invitations/inv1/accept", nil},
	}
	for _, tc := range cases {
		res := e.do(tc.method, tc.path, alice.withTeams(header), tc.body)
		if res.Status != http.StatusForbidden || !strings.Contains(res.Raw, "huahua_team_managed") || !strings.Contains(res.Msg, "花花工具箱") {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, res.Status, res.Raw)
		}
		if strings.HasPrefix(tc.path, "/api/teams/team_star") && !strings.Contains(res.Raw, `"teamId":"hh:team_star"`) {
			t.Fatalf("%s %s should carry huahua teamId for open-team: %s", tc.method, tc.path, res.Raw)
		}
	}
	if got := listTeamsAs(t, e, alice.withTeams(header)); len(got) != 1 {
		t.Fatalf("team must survive blocked management: %+v", got)
	}
}

// 团队画布权限：三种角色都能看、建、改；只有所有者和管理员能删。
func TestTeamCanvasPermissionsFollowHuahuaRoles(t *testing.T) {
	e := newTestEngine(t)
	roster := []rosterMember{rAlice, rBob, rCarol}
	headerFor := func(viewer string) string {
		return teamsHeader(t, hhTeam("team_star", "星河工作室", "u_alice", viewer, roster...))
	}
	people := map[string]actor{"u_alice": alice, "u_bob": bob, "u_carol": carol}
	for uid, a := range people {
		listTeamsAs(t, e, a.withTeams(headerFor(uid)))
	}
	base := "/api/teams/team_star/workspace/canvas-projects/"
	newCanvas := func(a actor, uid, id string) {
		t.Helper()
		body := map[string]any{"mutationId": "create-" + id, "operations": []any{map[string]any{"type": "create_canvas", "id": id, "patch": map[string]any{"title": "团队画布 " + id}}}}
		res := e.do(http.MethodPatch, base+id+"/operations", a.withTeams(headerFor(uid)), body)
		if res.Status != http.StatusOK {
			t.Fatalf("%s create canvas %s = %d %s", a.username, id, res.Status, res.Raw)
		}
	}
	listCanvases := func(a actor, uid string) int {
		t.Helper()
		res := e.do(http.MethodGet, "/api/teams/team_star/workspace/canvas-projects", a.withTeams(headerFor(uid)), nil)
		if res.Status != http.StatusOK {
			t.Fatalf("%s list = %d %s", a.username, res.Status, res.Raw)
		}
		return strings.Count(res.Raw, `"title":"团队画布 `)
	}
	newCanvas(carol, "u_carol", "c-carol")
	newCanvas(alice, "u_alice", "c-alice")
	for uid, a := range people {
		if n := listCanvases(a, uid); n != 2 {
			t.Fatalf("%s sees %d team canvases, want 2", a.username, n)
		}
	}
	// 成员不能删（自己建的也不行），管理员和所有者可以。
	res := e.do(http.MethodDelete, base+"c-carol", carol.withTeams(headerFor("u_carol")), nil)
	if res.Status != http.StatusForbidden || !strings.Contains(res.Raw, "huahua_team_role") {
		t.Fatalf("member delete = %d %s", res.Status, res.Raw)
	}
	if res := e.do(http.MethodPost, "/api/teams/team_star/workspace/assets/batch-delete", carol.withTeams(headerFor("u_carol")), []string{"a1"}); res.Status != http.StatusForbidden {
		t.Fatalf("member batch-delete assets = %d %s", res.Status, res.Raw)
	}
	if res := e.do(http.MethodDelete, base+"c-carol", bob.withTeams(headerFor("u_bob")), nil); res.Status != http.StatusOK {
		t.Fatalf("admin delete = %d %s", res.Status, res.Raw)
	}
	if res := e.do(http.MethodDelete, base+"c-alice", alice.withTeams(headerFor("u_alice")), nil); res.Status != http.StatusOK {
		t.Fatalf("owner delete = %d %s", res.Status, res.Raw)
	}
	// 管理员可以批量整理团队素材（上游“仅所有者”的接口）。
	if res := e.do(http.MethodPost, "/api/teams/team_star/workspace/assets/batch-delete", bob.withTeams(headerFor("u_bob")), []string{"missing"}); res.Status == http.StatusForbidden {
		t.Fatalf("admin batch-delete assets should pass role checks: %d %s", res.Status, res.Raw)
	}
	// 团队外的账号看不到团队画布。
	outsider := actor{uid: "u_out", username: "outsider", display: "路人", role: "user"}
	if res := e.do(http.MethodGet, "/api/teams/team_star/workspace/canvas-projects", outsider.withTeams(teamsHeader(t)), nil); res.Status != http.StatusForbidden {
		t.Fatalf("outsider = %d %s", res.Status, res.Raw)
	}
}

func TestTeamsFeatureLockedOn(t *testing.T) {
	e := newTestEngine(t)
	res := e.do(http.MethodGet, "/api/features", alice.headers(), nil)
	var out struct {
		Features map[string]any `json:"features"`
	}
	res.decode(t, &out)
	if out.Features["teamsEnabled"] != true {
		t.Fatalf("teamsEnabled should be locked on: %s", res.Raw)
	}
}
