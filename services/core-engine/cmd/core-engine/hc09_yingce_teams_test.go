package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/team"
)

type fakeSeatRoles map[string]string

func (f fakeSeatRoles) BoundSeatRole(owner, bound string) string { return f[owner+"/"+bound] }

func hc09Setup(t *testing.T) (*yingceSidecarManager, string) {
	t.Helper()
	eng, err := membership.NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	created, err := eng.CreateTeam("admin", true, membership.CreateTeamInput{Name: "星河工作室", LeaderUserID: "u_alice", LeaderName: "爱丽丝", AdminGrantPoints: 500})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AddTeamMemberDirect("u_alice", false, created.ID, "u_bob", "bob", "鲍勃", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AddTeamMemberDirect("u_alice", false, created.ID, "u_carol", "carol", "卡萝", 0, 50, 0); err != nil {
		t.Fatal(err)
	}
	setYingceTeamSeatSource(fakeSeatRoles{"u_alice/u_bob": "admin"})
	t.Cleanup(func() { setYingceTeamSeatSource(nil) })
	return &yingceSidecarManager{memberEngine: eng}, created.ID
}

func TestHC09CanvasTeamID(t *testing.T) {
	if got := canvasTeamID("team_abc123"); got != "team_abc123" {
		t.Fatalf("safe id should be kept, got %q", got)
	}
	long := canvasTeamID(strings.Repeat("x", 40))
	if !strings.HasPrefix(long, "hht-") || len(long) != 36 || long != canvasTeamID(strings.Repeat("x", 40)) {
		t.Fatalf("long id should hash to stable 36 chars, got %q", long)
	}
	if got := canvasTeamID("团队/1"); !strings.HasPrefix(got, "hht-") {
		t.Fatalf("unsafe id should be hashed, got %q", got)
	}
}

func TestHC09TeamsHeaderCarriesRosterAndRoles(t *testing.T) {
	mgr, teamID := hc09Setup(t)
	decode := func(uid string) huahuaTeamsPayload {
		raw, err := base64.RawURLEncoding.DecodeString(mgr.huahuaTeamsHeaderValue(uid))
		if err != nil {
			t.Fatal(err)
		}
		var p huahuaTeamsPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for uid, want := range map[string]string{"u_alice": "owner", "u_bob": "admin", "u_carol": "member"} {
		p := decode(uid)
		if p.V != 1 || len(p.Teams) != 1 {
			t.Fatalf("%s payload = %+v", uid, p)
		}
		got := p.Teams[0]
		if got.ID != canvasTeamID(teamID) || got.HuahuaTeamID != teamID || got.Name != "星河工作室" || got.OwnerUserID != "u_alice" || got.Role != want {
			t.Fatalf("%s team = %+v, want role %s", uid, got, want)
		}
		roles := map[string]string{}
		for _, m := range got.Members {
			roles[m.UserID] = m.Role
		}
		if roles["u_alice"] != "owner" || roles["u_bob"] != "admin" || roles["u_carol"] != "member" || len(roles) != 3 {
			t.Fatalf("roster roles = %+v", roles)
		}
	}
	if p := decode("u_outsider"); len(p.Teams) != 0 {
		t.Fatalf("outsider should have no teams: %+v", p)
	}
	// 没有席位来源（internal/team 未初始化）时，管理员退化为成员。
	setYingceTeamSeatSource(nil)
	if p := decode("u_bob"); p.Teams[0].Role != "member" {
		t.Fatalf("without seat source bob = %s", p.Teams[0].Role)
	}
	// 被移出小组后，头里不再有这个团队。
	if _, err := mgr.memberEngine.RemoveTeamMember("u_alice", false, teamID, "u_carol"); err != nil {
		t.Fatal(err)
	}
	if p := decode("u_carol"); len(p.Teams) != 0 {
		t.Fatalf("removed member still has %+v", p)
	}
}

func hc09Get(t *testing.T, mgr *yingceSidecarManager, uid, apiSub string) (bool, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/yingce-canvas/api"+apiSub, nil)
	rec := httptest.NewRecorder()
	handled := mgr.serveHuahuaTeamAPI(rec, req, strings.SplitN(apiSub, "?", 2)[0], uid)
	if !handled {
		return false, nil
	}
	var env map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s: %v %s", apiSub, err, rec.Body.String())
	}
	if rec.Code != http.StatusOK || env["code"].(float64) != 0 {
		t.Fatalf("%s = %d %s", apiSub, rec.Code, rec.Body.String())
	}
	return true, env["data"].(map[string]any)
}

func TestHC09TeamWalletReadsHuahuaPool(t *testing.T) {
	mgr, teamID := hc09Setup(t)
	cid := canvasTeamID(teamID)
	const scale = float64(membership.MicrocreditScale)

	_, owner := hc09Get(t, mgr, "u_alice", "/teams/"+cid+"/wallet")
	if owner["poolAvailableMicrocredits"].(float64) != 500*scale {
		t.Fatalf("pool = %v", owner["poolAvailableMicrocredits"])
	}
	hh := owner["huahua"].(map[string]any)
	if hh["role"] != "owner" || hh["managedBy"] != "huahua" || hh["huahuaTeamId"] != teamID || len(hh["members"].([]any)) != 3 || len(hh["ledger"].([]any)) == 0 {
		t.Fatalf("owner huahua view = %+v", hh)
	}
	if owner["myAccount"].(map[string]any)["availableMicrocredits"].(float64) != 500*scale {
		t.Fatalf("owner usable = %+v", owner["myAccount"])
	}

	_, member := hc09Get(t, mgr, "u_carol", "/teams/"+cid+"/wallet")
	mhh := member["huahua"].(map[string]any)
	if mhh["role"] != "member" || len(mhh["members"].([]any)) != 0 {
		t.Fatalf("member should not see member list: %+v", mhh)
	}
	// 卡萝的月额度 50 积分：可用 = min(池 500, 额度 50)。
	if got := member["myAccount"].(map[string]any)["availableMicrocredits"].(float64); got != 50*scale {
		t.Fatalf("carol usable = %v", got)
	}
	_, admin := hc09Get(t, mgr, "u_bob", "/teams/"+cid+"/wallet")
	if admin["huahua"].(map[string]any)["role"] != "admin" || len(admin["huahua"].(map[string]any)["members"].([]any)) != 3 {
		t.Fatalf("admin view = %+v", admin["huahua"])
	}

	// 负责人从花花侧追加积分，画布钱包立刻反映。
	if _, err := mgr.memberEngine.AdminGrantTeamCredits(teamID, 100, 0, "test", "admin"); err != nil {
		t.Fatal(err)
	}
	_, after := hc09Get(t, mgr, "u_alice", "/teams/"+cid+"/wallet")
	if after["poolAvailableMicrocredits"].(float64) != 600*scale {
		t.Fatalf("pool after grant = %v", after["poolAvailableMicrocredits"])
	}

	handled, ledger := hc09Get(t, mgr, "u_alice", "/teams/"+cid+"/wallet/ledger?page=1&pageSize=1")
	if !handled || ledger["total"].(float64) < 2 || len(ledger["entries"].([]any)) != 1 {
		t.Fatalf("ledger = %+v", ledger)
	}

	// HC-23：总览里带上花花角色，界面才能分清所有者和管理员（两者在引擎里都是 owner）
	_, mine := hc09Get(t, mgr, "u_alice", "/teams/credit-overview")
	if s := mine["spaces"].([]any)[0].(map[string]any); s["role"] != "owner" || s["huahuaRole"] != "owner" {
		t.Fatalf("所有者的总览角色不对：%v", s)
	}
	_, overview := hc09Get(t, mgr, "u_carol", "/teams/credit-overview")
	spaces := overview["spaces"].([]any)
	if len(spaces) != 1 || spaces[0].(map[string]any)["teamId"] != cid || spaces[0].(map[string]any)["poolAvailableMicrocredits"].(float64) != 600*scale {
		t.Fatalf("overview = %+v", overview)
	}

	// 不在小组里的账号、不是花花小组映射来的团队、写操作：交给引擎按上游规则处理。
	if handled, _ := hc09Get(t, mgr, "u_outsider", "/teams/"+cid+"/wallet"); handled {
		t.Fatal("outsider wallet must not be answered by core-engine")
	}
	if handled, _ := hc09Get(t, mgr, "u_alice", "/teams/legacy-upstream-team/wallet"); handled {
		t.Fatal("unknown team must pass through")
	}
	if handled, _ := hc09Get(t, mgr, "u_alice", "/teams/"+cid+"/members"); handled {
		t.Fatal("members must pass through to engine")
	}
}

// internal/team 的只读查询：只认负责人名下、已开启团队里绑定到该账号的启用席位。
func TestHC09BoundSeatRole(t *testing.T) {
	svc, err := team.NewService(team.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	enabled := true
	tm, _, err := svc.UpsertTeam("u_alice", "爱丽丝", team.UpsertTeamInput{Enabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddMember(tm.ID, team.AddMemberInput{DisplayName: "鲍勃", Role: "admin", BoundUserID: "u_bob"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddMember(tm.ID, team.AddMemberInput{DisplayName: "卡萝", Role: "member", BoundUserID: "u_carol"}); err != nil {
		t.Fatal(err)
	}
	if got := svc.BoundSeatRole("u_alice", "u_bob"); got != "admin" {
		t.Fatalf("bob = %q", got)
	}
	if got := svc.BoundSeatRole("u_alice", "u_carol"); got != "member" {
		t.Fatalf("carol = %q", got)
	}
	if got := svc.BoundSeatRole("u_other", "u_bob"); got != "" {
		t.Fatalf("other owner = %q", got)
	}
	if got := svc.BoundSeatRole("u_alice", "u_nobody"); got != "" {
		t.Fatalf("unbound = %q", got)
	}
}
