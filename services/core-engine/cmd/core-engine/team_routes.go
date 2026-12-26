package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/skillhub"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/team"
	"huahua-toolbox/core-engine/internal/yingce"
)

func initAndRegisterTeam(
	mux *http.ServeMux,
	dataDir string,
	mode string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	licEng *licensing.Engine,
	yingceBilling *yingce.BillingBridge,
	studioSvc *studio.Service,
	createSvc *creation.Service,
	skillSvc *skillhub.Service,
	collabHub *collab.Hub,
	a831Svc *assistant831.Service,
	requireUserIdentity func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool),
) (*team.Service, error) {
	teamSvc, err := team.NewService(team.Config{DataDir: dataDir})
	if err != nil {
		return nil, fmt.Errorf("init team sqlite service: %w", err)
	}
	setYingceTeamSeatSource(teamSvc) // HC-09：花花画布团队角色读取席位上的“管理员”

	// Hook 1: Membership settle/refund/recharge -> Team SQLite spend ledger
	if memberEngine != nil {
		memberEngine.SetSpendObserver(teamSvc.ObserveMembershipEvent)
	}
	// Hook 2: Licensing single-machine check -> allow multi-device shared login up to team maxSeats
	if licEng != nil {
		licEng.SetMultiSeatChecker(teamSvc.CanShareAccountMachine)
	}
	// Hook 3: Yingce billing settle -> attribute RMB cost to operating team member
	if yingceBilling != nil {
		yingceBilling.SetUsageObserver(teamSvc.ObserveYingceUsage)
	}

	teamSvc.RegisterRoutes(mux, team.RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, string, bool) {
			uid, uname, role, ok := requireUserIdentity(w, r)
			if !ok {
				return "", "", "", "", false
			}
			disp := uname
			if authSvc != nil {
				if u, found := authSvc.FindUser(uid); found && u != nil && strings.TrimSpace(u.DisplayName) != "" {
					disp = u.DisplayName
				}
			}
			return uid, uname, disp, role, true
		},
		ResolveMachineID: func(r *http.Request) string {
			if licEng != nil {
				if mid, err := licEng.ResolveRequestMachineID(r, ""); err == nil && mid != "" {
					return mid
				}
			}
			return strings.TrimSpace(r.Header.Get(team.HeaderMachineID))
		},
		ResolveClientIP: licensing.ExtractClientIP,
		GetSharedBalance: func(ownerUserID string, pointsPerYuan int64) *team.SharedBalanceSnapshot {
			if memberEngine == nil || strings.TrimSpace(ownerUserID) == "" {
				return nil
			}
			st, plan, _, _ := memberEngine.GetState(ownerUserID)
			if st == nil {
				return nil
			}
			if pointsPerYuan <= 0 {
				pointsPerYuan = 100
			}
			totalMicros := st.TotalAvailableMicros()
			totalPoints := math.Round(float64(totalMicros)*100.0/float64(membership.MicrocreditScale)) / 100.0
			estYuan := math.Round(totalPoints*100.0/float64(pointsPerYuan)) / 100.0
			return &team.SharedBalanceSnapshot{
				OwnerUserID:          ownerUserID,
				PlanName:             plan.Name,
				SubAvailableMicros:   st.SubAvailableMicros,
				TopupAvailableMicros: st.TopupAvailableMicros,
				TotalAvailableMicros: totalMicros,
				TotalPoints:          totalPoints,
				EstimatedYuan:        estYuan,
				GiftBalanceFen:       st.GiftBalanceFen,
				Scale:                membership.MicrocreditScale,
			}
		},
		GetLiveResources: func(ownerUserID string, t *team.Team) []team.LiveResourceBucket {
			shareDramas, shareAudio, shareSkills, shareCanvas, shareScripts := true, true, true, true, true
			if t != nil {
				shareDramas = t.ShareDramas
				shareAudio = t.ShareAudio
				shareSkills = t.ShareSkills
				shareCanvas = t.ShareCanvas
				shareScripts = t.ShareScripts
			}

			dramasCount, tasksCount, memosCount := 0, 0, 0
			if studioSvc != nil {
				dramasCount = len(studioSvc.Reports(ownerUserID).ListDramaRegistry("", false))
				ownerActor := studio.Actor{UserID: ownerUserID, Username: ownerUserID, IsAdmin: true}
				if tasks, err := studioSvc.ListDailyWork(ownerActor, "", ""); err == nil {
					tasksCount = len(tasks)
				}
				memosCount = len(studioSvc.ListMemos(ownerActor, "all", "", ""))
			}

			audioTotal, audioCloud := 0, 0
			if createSvc != nil {
				meta := createSvc.AudioLibraryMeta()
				if v, ok := meta["totalCount"].(int); ok {
					audioTotal = v
				}
				if v, ok := meta["cloudCount"].(int); ok {
					audioCloud = v
				}
			}

			skillsCount := 0
			if skillSvc != nil {
				skillsCount = len(skillSvc.ListSkills(skillhub.Actor{
					UserID:   ownerUserID,
					Username: ownerUserID,
					Role:     "admin",
					LoggedIn: true,
				}, skillhub.ListFilter{}))
			}

			canvasRooms := 0
			if collabHub != nil {
				canvasRooms = len(collabHub.ListRooms())
			}

			scriptsCount := 0
			if a831Svc != nil {
				scriptsCount = len(a831Svc.ListProjects(ownerUserID))
			}

			audioExtra := fmt.Sprintf("含 %d 首服务端云音频", audioCloud)
			if audioCloud == 0 {
				audioExtra = "支持全队上传与共享配乐音效"
			}

			return []team.LiveResourceBucket{
				{
					Type:        "dramas",
					Title:       "共享剧集台账与任务",
					Description: "全队共享在制短剧台账、今日剪辑排期与团队备忘",
					Count:       dramasCount,
					Enabled:     shareDramas,
					ToolID:      "drama-registry",
					Extra:       fmt.Sprintf("%d 条任务 · %d 条备忘", tasksCount, memosCount),
				},
				{
					Type:        "audio",
					Title:       "服务端共享音乐音效库",
					Description: "多人共用统一配乐、打斗音效与云端音频索引",
					Count:       audioTotal + audioCloud,
					Enabled:     shareAudio,
					ToolID:      "audio-library",
					Extra:       audioExtra,
				},
				{
					Type:        "skills",
					Title:       "共享资产与 Skill 技能库",
					Description: "团队沉淀的剪辑 Skill、提示词模板与 AI 扩展一键共用",
					Count:       skillsCount,
					Enabled:     shareSkills,
					ToolID:      "skill-hub",
					Extra:       "支持一键同步到影策与剪辑流",
				},
				{
					Type:        "canvas",
					Title:       "共享影策无限画布房间",
					Description: "多人同屏协同分镜、资产出图与实时画布协作",
					Count:       canvasRooms,
					Enabled:     shareCanvas,
					ToolID:      "yingce-collab-canvas",
					Extra:       "成员操作自动计入各自费用账单",
				},
				{
					Type:        "scripts",
					Title:       "共享 831 剧本与资产项目",
					Description: "团队统一管理 831 剧本采集、分集与角色资产图",
					Count:       scriptsCount,
					Enabled:     shareScripts,
					ToolID:      "831-episode-download",
					Extra:       "共用主账号 831 工作台资产",
				},
			}
		},
	})

	return teamSvc, nil
}

// teamOperatorMiddleware resolves verified team seat headers & bound teammate identities
// onto r.Context() for all /api/* requests so downstream spend hooks & resolveUserID work seamlessly.
func teamOperatorMiddleware(teamSvc *team.Service, mode string, next http.Handler) http.Handler {
	if teamSvc == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		var callerUID string
		if p := currentPrincipal(r); p != nil {
			callerUID = p.ID
		} else if mode != "server" {
			callerUID = "local-admin"
		}
		if callerUID != "" {
			isPersonal := strings.EqualFold(strings.TrimSpace(r.Header.Get(team.HeaderWorkspaceMode)), "personal") || teamSvc.IsPersonalMode(callerUID)
			if !isPersonal {
				if t, _, err := teamSvc.ResolveTeamForUser(callerUID); err == nil && t != nil && t.Enabled {
					op := teamSvc.ResolveRequestOperator(
						t,
						callerUID,
						r.Header.Get(team.HeaderTeamMemberID),
						r.Header.Get(team.HeaderTeamSeatToken),
						r.Header.Get(team.HeaderMachineID),
					)
					if op.MemberID != "" && (op.Verified || r.Method != http.MethodGet) {
						teamSvc.TouchRequestOperator(t.OwnerUserID, op)
					}
					r = r.WithContext(team.WithOperator(r.Context(), op))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
