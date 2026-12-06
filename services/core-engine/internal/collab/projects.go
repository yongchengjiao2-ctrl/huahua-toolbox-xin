package collab

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrProjectNotFound  = errors.New("漫剧项目不存在")
	ErrProjectForbidden = errors.New("您尚未加入该项目协作权限，请联系项目负责人添加账号")
	ErrProjectBadInput  = errors.New("项目或分集参数不合法")
)

type ProjectMember struct {
	UserID      string    `json:"userId"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Role        RoomRole  `json:"role"` // owner | editor | commenter | viewer
	AddedAt     time.Time `json:"addedAt"`
}

type ProjectEpisode struct {
	EpisodeNo    int       `json:"episodeNo"`
	Title        string    `json:"title"`
	RoomID       string    `json:"roomId"`
	NovelText    string    `json:"novelText"`
	OriginalText string    `json:"originalText"`
	ScriptText   string    `json:"scriptText"`
	Status       string    `json:"status"` // draft | working | done
	UpdatedAt    time.Time `json:"updatedAt"`
}

type DramaProject struct {
	ID            string                  `json:"id"`
	Title         string                  `json:"title"`
	TotalEpisodes int                     `json:"totalEpisodes"`
	AspectRatio   string                  `json:"aspectRatio"` // 9:16 | 16:9
	OwnerUserID   string                  `json:"ownerUserId"`
	OwnerName     string                  `json:"ownerName"`
	Members       map[string]ProjectMember `json:"members"`
	Episodes      map[int]*ProjectEpisode  `json:"episodes"`
	CreatedAt     time.Time               `json:"createdAt"`
	UpdatedAt     time.Time               `json:"updatedAt"`
}

type persistedProjectsFile struct {
	SchemaVersion int                      `json:"schemaVersion"`
	UpdatedAt     time.Time                `json:"updatedAt"`
	Projects      map[string]*DramaProject `json:"projects"`
}

type ProjectStore struct {
	mu          sync.RWMutex
	mode        string
	storagePath string
	projects    map[string]*DramaProject
}

func NewProjectStore(dataDir, mode string) (*ProjectStore, error) {
	if mode != "server" {
		mode = "local"
	}
	dir := strings.TrimSpace(dataDir)
	var storagePath string
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create collab projects data dir: %w", err)
		}
		storagePath = filepath.Join(dir, "collab_projects.json")
	}
	ps := &ProjectStore{
		mode:        mode,
		storagePath: storagePath,
		projects:    make(map[string]*DramaProject),
	}
	if err := ps.loadLocked(); err != nil {
		return nil, err
	}
	if len(ps.projects) == 0 {
		ps.seedDemoProjectLocked()
		_ = ps.saveLocked()
	}
	return ps, nil
}

func EpisodeRoomID(projectID string, epNo int) string {
	return fmt.Sprintf("ep_%s_%03d", projectID, epNo)
}

func normalizeAspectRatio(v string) string {
	clean := strings.TrimSpace(v)
	switch clean {
	case "16:9", "9:16", "1:1", "3:4", "4:3":
		return clean
	default:
		return "9:16"
	}
}

func normalizeProjectRole(r RoomRole) RoomRole {
	switch r {
	case RoleOwner, RoleEditor, RoleCommenter, RoleViewer:
		return r
	default:
		return RoleEditor
	}
}

func (ps *ProjectStore) seedDemoProjectLocked() {
	now := time.Now()
	const pid = "proj_fengxue_demo"
	proj := &DramaProject{
		ID:            pid,
		Title:         "风雪断魂刀",
		TotalEpisodes: 12,
		AspectRatio:   "9:16",
		OwnerUserID:   "local-admin",
		OwnerName:     "创作者",
		Members: map[string]ProjectMember{
			"local-admin": {
				UserID:      "local-admin",
				Username:    "admin",
				DisplayName: "创作者",
				Role:        RoleOwner,
				AddedAt:     now,
			},
		},
		Episodes: map[int]*ProjectEpisode{
			1: {
				EpisodeNo: 1,
				Title:     "第01集",
				RoomID:    EpisodeRoomID(pid, 1),
				NovelText: "大雪封山之夜，破庙木门被一记刀风劈裂。林风按住腰间断魂刀缓缓起身，门外玄冥堂众刺客火把通明。角落里的白衣少女沈青衣悄然捏碎袖中玉符，低声道：再拖十息，雪崩便至。",
				OriginalText: "【原创改编·第01集】\n暴雪如刃，山巅古刹残烛将熄。沈青衣指尖暗扣玄铁寒令，目光越过门槛望向重重火把。林风并未回身，只将半截古刀横于膝前——今夜不是他死，便是整个玄冥堂葬身雪海。",
				ScriptText: "第01集 破庙夜战\n场次：1-1\n人物：林风（黑衣冷峻刀客，腰佩断魂古刀）、沈青衣（白衣女剑客，左腕系银铃）\n画面：[全景] 暴雪夜破庙木门碎裂，火光刺破雪幕，林风持刀独立中央。\n林风：这么急着送死？\n画面：[近景] 沈青衣袖中指节收紧，寒玉碎裂泛起蓝光。\n沈青衣：别硬拼，拖住三息。\n画面：[特写] 断魂刀出鞘三寸，冷光照亮林风眉梢杀意。",
				Status:    "working",
				UpdatedAt: now,
			},
			2: {
				EpisodeNo: 2,
				Title:     "第02集",
				RoomID:    EpisodeRoomID(pid, 2),
				NovelText: "十余名刺客扑入大殿，刀网罩向林风咽喉。林风反手挥刀震碎梁柱，积雪轰然倾泻而下。",
				ScriptText: "第02集 雪崩绝杀\n场次：2-1\n人物：林风、沈青衣、玄冥长老\n画面：[中景] 刀光交错火星四溅，林风侧身避开暗箭，反劈承重木柱。\n玄冥长老：拦住他！别让他毁了佛龛！",
				Status:    "draft",
				UpdatedAt: now,
			},
			3: {
				EpisodeNo: 3,
				Title:     "第03集",
				RoomID:    EpisodeRoomID(pid, 3),
				Status:    "draft",
				UpdatedAt: now,
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	ps.projects[pid] = proj
}

func cloneProject(p *DramaProject) *DramaProject {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Members = make(map[string]ProjectMember, len(p.Members))
	for k, v := range p.Members {
		cp.Members[k] = v
	}
	cp.Episodes = make(map[int]*ProjectEpisode, len(p.Episodes))
	for k, ep := range p.Episodes {
		if ep == nil {
			continue
		}
		epCopy := *ep
		cp.Episodes[k] = &epCopy
	}
	return &cp
}

func (ps *ProjectStore) resolveRoleLocked(p *DramaProject, userID string, isAdmin bool) (RoomRole, bool) {
	if p == nil {
		return "", false
	}
	uid := strings.TrimSpace(userID)
	if uid != "" {
		if p.OwnerUserID == uid {
			return RoleOwner, true
		}
		if m, ok := p.Members[uid]; ok {
			return normalizeProjectRole(m.Role), true
		}
	}
	if ps.mode != "server" {
		if uid == "" || uid == "local-admin" {
			return RoleOwner, true
		}
		return RoleEditor, true
	}
	if isAdmin {
		return RoleOwner, true
	}
	return "", false
}

func (ps *ProjectStore) memberSnapshotsLocked(p *DramaProject) map[string]ProjectMemberSnapshot {
	out := make(map[string]ProjectMemberSnapshot, len(p.Members))
	for uid, m := range p.Members {
		out[uid] = ProjectMemberSnapshot{
			UserID:      m.UserID,
			DisplayName: defaultCollabStr(m.DisplayName, m.Username),
			Role:        normalizeProjectRole(m.Role),
		}
	}
	return out
}

func (ps *ProjectStore) ListForUser(userID string, isAdmin bool) []*DramaProject {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	out := make([]*DramaProject, 0, len(ps.projects))
	for _, p := range ps.projects {
		if _, ok := ps.resolveRoleLocked(p, userID, isAdmin); ok {
			out = append(out, cloneProject(p))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (ps *ProjectStore) GetForUser(projectID, userID string, isAdmin bool) (*DramaProject, RoomRole, error) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	p, ok := ps.projects[strings.TrimSpace(projectID)]
	if !ok || p == nil {
		return nil, "", ErrProjectNotFound
	}
	role, allowed := ps.resolveRoleLocked(p, userID, isAdmin)
	if !allowed {
		return nil, "", ErrProjectForbidden
	}
	return cloneProject(p), role, nil
}

func (ps *ProjectStore) CreateProject(title string, totalEpisodes int, aspectRatio string, owner ProjectMember, extraMembers []ProjectMember) (*DramaProject, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return nil, fmt.Errorf("%w：项目名称不能为空", ErrProjectBadInput)
	}
	if totalEpisodes <= 0 {
		totalEpisodes = 10
	}
	if totalEpisodes > 300 {
		totalEpisodes = 300
	}
	if strings.TrimSpace(owner.UserID) == "" {
		owner.UserID = "local-admin"
	}
	if strings.TrimSpace(owner.DisplayName) == "" {
		owner.DisplayName = defaultCollabStr(owner.Username, owner.UserID)
	}
	now := time.Now()
	pid := "proj_" + shortHex(4)

	members := map[string]ProjectMember{
		owner.UserID: {
			UserID:      owner.UserID,
			Username:    owner.Username,
			DisplayName: owner.DisplayName,
			Role:        RoleOwner,
			AddedAt:     now,
		},
	}
	for _, m := range extraMembers {
		uid := strings.TrimSpace(m.UserID)
		if uid == "" || uid == owner.UserID {
			continue
		}
		members[uid] = ProjectMember{
			UserID:      uid,
			Username:    m.Username,
			DisplayName: defaultCollabStr(m.DisplayName, m.Username),
			Role:        normalizeProjectRole(m.Role),
			AddedAt:     now,
		}
	}

	initEps := 3
	if totalEpisodes < initEps {
		initEps = totalEpisodes
	}
	episodes := make(map[int]*ProjectEpisode, initEps)
	for i := 1; i <= initEps; i++ {
		episodes[i] = &ProjectEpisode{
			EpisodeNo: i,
			Title:     fmt.Sprintf("第%02d集", i),
			RoomID:    EpisodeRoomID(pid, i),
			Status:    "draft",
			UpdatedAt: now,
		}
	}

	proj := &DramaProject{
		ID:            pid,
		Title:         cleanTitle,
		TotalEpisodes: totalEpisodes,
		AspectRatio:   normalizeAspectRatio(aspectRatio),
		OwnerUserID:   owner.UserID,
		OwnerName:     owner.DisplayName,
		Members:       members,
		Episodes:      episodes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	ps.mu.Lock()
	ps.projects[pid] = proj
	err := ps.saveLocked()
	cp := cloneProject(proj)
	ps.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return cp, nil
}

func (ps *ProjectStore) UpsertMember(projectID, actorUserID string, isAdmin bool, member ProjectMember, remove bool, hub *Hub) (*DramaProject, error) {
	cleanPID := strings.TrimSpace(projectID)
	targetUID := strings.TrimSpace(member.UserID)
	if cleanPID == "" || targetUID == "" {
		return nil, fmt.Errorf("%w：缺少项目或成员账号标识", ErrProjectBadInput)
	}

	ps.mu.Lock()
	p, ok := ps.projects[cleanPID]
	if !ok || p == nil {
		ps.mu.Unlock()
		return nil, ErrProjectNotFound
	}
	role, allowed := ps.resolveRoleLocked(p, actorUserID, isAdmin)
	if !allowed || (role != RoleOwner && !isAdmin && ps.mode == "server") {
		ps.mu.Unlock()
		return nil, fmt.Errorf("%w：仅项目负责人或管理员可管理项目协作成员", ErrPermissionDenied)
	}
	if p.Members == nil {
		p.Members = make(map[string]ProjectMember)
	}
	if remove {
		if targetUID == p.OwnerUserID {
			ps.mu.Unlock()
			return nil, fmt.Errorf("%w：不能移除项目负责人", ErrProjectBadInput)
		}
		delete(p.Members, targetUID)
	} else {
		if targetUID == p.OwnerUserID {
			member.Role = RoleOwner
		} else {
			member.Role = normalizeProjectRole(member.Role)
		}
		if member.AddedAt.IsZero() {
			member.AddedAt = time.Now()
		}
		member.DisplayName = defaultCollabStr(member.DisplayName, member.Username)
		p.Members[targetUID] = member
	}
	p.UpdatedAt = time.Now()
	err := ps.saveLocked()
	cp := cloneProject(p)
	snaps := ps.memberSnapshotsLocked(p)
	ps.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if hub != nil {
		for _, ep := range cp.Episodes {
			if ep != nil && ep.RoomID != "" {
				hub.SetRoomMembers(ep.RoomID, cp.OwnerUserID, cp.OwnerName, snaps)
			}
		}
	}
	return cp, nil
}

func (ps *ProjectStore) OpenEpisode(projectID string, epNo int, title string, actor ProjectMember, isAdmin bool, hub *Hub) (*DramaProject, *ProjectEpisode, *RoomSnapshot, RoomRole, error) {
	if epNo <= 0 || epNo > 500 {
		return nil, nil, nil, "", fmt.Errorf("%w：集数范围须在 1~500 之间", ErrProjectBadInput)
	}
	ps.mu.Lock()
	p, ok := ps.projects[strings.TrimSpace(projectID)]
	if !ok || p == nil {
		ps.mu.Unlock()
		return nil, nil, nil, "", ErrProjectNotFound
	}
	role, allowed := ps.resolveRoleLocked(p, actor.UserID, isAdmin)
	if !allowed {
		ps.mu.Unlock()
		return nil, nil, nil, "", ErrProjectForbidden
	}
	if p.Episodes == nil {
		p.Episodes = make(map[int]*ProjectEpisode)
	}
	now := time.Now()
	ep, exists := p.Episodes[epNo]
	createdEp := false
	if !exists || ep == nil {
		epTitle := strings.TrimSpace(title)
		if epTitle == "" {
			epTitle = fmt.Sprintf("第%02d集", epNo)
		}
		ep = &ProjectEpisode{
			EpisodeNo: epNo,
			Title:     epTitle,
			RoomID:    EpisodeRoomID(p.ID, epNo),
			Status:    "draft",
			UpdatedAt: now,
		}
		p.Episodes[epNo] = ep
		if epNo > p.TotalEpisodes {
			p.TotalEpisodes = epNo
		}
		p.UpdatedAt = now
		createdEp = true
	} else if strings.TrimSpace(title) != "" && strings.TrimSpace(title) != ep.Title {
		ep.Title = strings.TrimSpace(title)
		ep.UpdatedAt = now
		p.UpdatedAt = now
	}
	if createdEp {
		_ = ps.saveLocked()
	}
	projCopy := cloneProject(p)
	epCopy := *ep
	memberSnaps := ps.memberSnapshotsLocked(p)
	ps.mu.Unlock()

	var roomSnap *RoomSnapshot
	if hub != nil {
		var err error
		roomName := fmt.Sprintf("%s · %s", projCopy.Title, epCopy.Title)
		roomSnap, err = hub.EnsureEpisodeRoom(epCopy.RoomID, roomName, projCopy.OwnerUserID, projCopy.OwnerName, memberSnaps)
		if err != nil {
			return nil, nil, nil, "", err
		}
		// Seed initial canvas nodes on first open when episode already has script/novel content
		if len(roomSnap.Nodes) == 0 && (strings.TrimSpace(epCopy.ScriptText) != "" || projCopy.ID == "proj_fengxue_demo") {
			seedText := defaultCollabStr(epCopy.ScriptText, epCopy.OriginalText)
			if seedText == "" {
				seedText = epCopy.NovelText
			}
			var initNodes []*CanvasNode
			var initEdges []*CanvasEdge
			if strings.TrimSpace(epCopy.ScriptText) != "" {
				initNodes, initEdges = ParseScriptToCanvasNodes(projCopy.Title, epNo, epCopy.ScriptText, projCopy.AspectRatio)
			} else {
				initNodes, initEdges = BuildTemplateNodes("episode_full_pipeline", projCopy.Title, epNo, projCopy.AspectRatio)
			}
			if len(initNodes) > 0 {
				actorDisp := defaultCollabStr(actor.DisplayName, actor.UserID)
				if res, impErr := hub.ImportNodesAndEdgesForUser(epCopy.RoomID, actor.UserID, actorDisp, isAdmin, initNodes, initEdges); impErr == nil && res != nil && res.State != nil {
					roomSnap = res.State
				}
			}
		}
		sanitizeRoomSnapshotForRole(roomSnap, role, isAdmin)
	}
	return projCopy, &epCopy, roomSnap, role, nil
}

func (ps *ProjectStore) GetEpisode(projectID string, epNo int, userID string, isAdmin bool) (*DramaProject, *ProjectEpisode, RoomRole, error) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	p, ok := ps.projects[strings.TrimSpace(projectID)]
	if !ok || p == nil {
		return nil, nil, "", ErrProjectNotFound
	}
	role, allowed := ps.resolveRoleLocked(p, userID, isAdmin)
	if !allowed {
		return nil, nil, "", ErrProjectForbidden
	}
	ep := p.Episodes[epNo]
	if ep == nil {
		return cloneProject(p), &ProjectEpisode{
			EpisodeNo: epNo,
			Title:     fmt.Sprintf("第%02d集", epNo),
			RoomID:    EpisodeRoomID(p.ID, epNo),
			Status:    "draft",
		}, role, nil
	}
	epCopy := *ep
	return cloneProject(p), &epCopy, role, nil
}

func (ps *ProjectStore) UpdateEpisodeScript(projectID string, epNo int, novelText, originalText, scriptText, status string, actor ProjectMember, isAdmin bool) (*ProjectEpisode, error) {
	if epNo <= 0 || epNo > 500 {
		return nil, fmt.Errorf("%w：集数范围须在 1~500 之间", ErrProjectBadInput)
	}
	ps.mu.Lock()
	p, ok := ps.projects[strings.TrimSpace(projectID)]
	if !ok || p == nil {
		ps.mu.Unlock()
		return nil, ErrProjectNotFound
	}
	role, allowed := ps.resolveRoleLocked(p, actor.UserID, isAdmin)
	if !allowed || (role != RoleOwner && role != RoleEditor && !isAdmin) {
		ps.mu.Unlock()
		return nil, fmt.Errorf("%w：仅项目编辑成员或负责人可保存本集剧本", ErrPermissionDenied)
	}
	if p.Episodes == nil {
		p.Episodes = make(map[int]*ProjectEpisode)
	}
	now := time.Now()
	ep := p.Episodes[epNo]
	if ep == nil {
		ep = &ProjectEpisode{
			EpisodeNo: epNo,
			Title:     fmt.Sprintf("第%02d集", epNo),
			RoomID:    EpisodeRoomID(p.ID, epNo),
			Status:    "working",
			UpdatedAt: now,
		}
		p.Episodes[epNo] = ep
		if epNo > p.TotalEpisodes {
			p.TotalEpisodes = epNo
		}
	}
	if novelText != "" {
		ep.NovelText = novelText
	}
	if originalText != "" {
		ep.OriginalText = originalText
	}
	if scriptText != "" {
		ep.ScriptText = scriptText
	}
	if status == "draft" || status == "working" || status == "done" {
		ep.Status = status
	} else if ep.Status == "draft" && (ep.ScriptText != "" || ep.OriginalText != "") {
		ep.Status = "working"
	}
	ep.UpdatedAt = now
	p.UpdatedAt = now
	err := ps.saveLocked()
	epCopy := *ep
	ps.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &epCopy, nil
}

func (ps *ProjectStore) loadLocked() error {
	if ps.storagePath == "" {
		return nil
	}
	raw, err := os.ReadFile(ps.storagePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var pf persistedProjectsFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return nil
	}
	if pf.Projects != nil {
		ps.projects = pf.Projects
	}
	return nil
}

func (ps *ProjectStore) saveLocked() error {
	if ps.storagePath == "" {
		return nil
	}
	pf := persistedProjectsFile{
		SchemaVersion: 1,
		UpdatedAt:     time.Now(),
		Projects:      ps.projects,
	}
	raw, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	tmp := ps.storagePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ps.storagePath)
}

// =============================================================================
// Novel Adaptation & Script-to-Canvas Builders
// =============================================================================

var (
	reScriptSceneHead = regexp.MustCompile(`^(?:场次[:：]\s*|第\s*\d+\s*场|[0-9]+-[0-9]+)`)
	reScriptCharDecl  = regexp.MustCompile(`^(?:人物|角色)[:：]\s*(.+)$`)
	reScriptDialogue  = regexp.MustCompile(`^([^：:\[\]（）()]{1,12})[：:]\s*(.+)$`)
)

// BuildOfflineAdaptation produces a structured original novel rewrite or episode storyboard script
// when no external LLM channel is bound yet, ensuring zero dead-ends in local or sandbox deployments.
func BuildOfflineAdaptation(mode, projectTitle string, epNo int, sourceText string) string {
	cleanSrc := strings.TrimSpace(sourceText)
	if cleanSrc == "" {
		cleanSrc = "暴雪夜，主角握紧兵器推开古庙大门，危机一触即发。"
	}
	sentences := splitAdaptationSentences(cleanSrc)
	if mode == "adapt_original" {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("【原创改编 · 《%s》第%02d集】\n", defaultCollabStr(projectTitle, "未命名漫剧"), epNo))
		sb.WriteString("开篇定调：冷冽高对比视觉氛围，三秒内抛出核心冲突。\n\n")
		for idx, seg := range sentences {
			if idx >= 8 {
				break
			}
			sb.WriteString(fmt.Sprintf("%d. %s\n", idx+1, rewriteSentenceAsVisualProse(seg, idx)))
		}
		sb.WriteString("\n【结尾钩子】对方瞳孔骤缩，暗器已抵住咽喉，下集即时爆发反转。")
		return sb.String()
	}

	// adapt_script: Standard Episode Storyboard Script (ready for canvas push & 831 upload)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("第%02d集 %s\n", epNo, defaultCollabStr(projectTitle, "分集剧本")))
	sb.WriteString(fmt.Sprintf("场次：%d-01\n", epNo))
	sb.WriteString("人物：主角（冷峻果断，主视觉核心）、对手（压迫感反派）\n")
	for idx, seg := range sentences {
		if idx >= 6 {
			break
		}
		shotType := "中景"
		switch idx % 3 {
		case 0:
			shotType = "全景"
		case 2:
			shotType = "特写"
		}
		if idx == 3 {
			sb.WriteString(fmt.Sprintf("\n场次：%d-02\n", epNo))
		}
		sb.WriteString(fmt.Sprintf("画面：[%s] %s\n", shotType, seg))
		if m := reScriptDialogue.FindStringSubmatch(seg); len(m) == 3 {
			sb.WriteString(fmt.Sprintf("%s：%s\n", strings.TrimSpace(m[1]), strings.TrimSpace(m[2])))
		} else if idx%2 == 0 {
			sb.WriteString("主角：既然来了，今日就做个了断。\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

func splitAdaptationSentences(src string) []string {
	replacer := strings.NewReplacer("\r\n", "\n", "。", "。\n", "！", "！\n", "？", "？\n")
	rawLines := strings.Split(replacer.Replace(src), "\n")
	out := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "第") && strings.Contains(t, "集") && len([]rune(t)) < 16 {
			continue
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		out = append(out, src)
	}
	return out
}

func rewriteSentenceAsVisualProse(seg string, idx int) string {
	prefixes := []string{
		"镜头低位推进，空气骤然凝固——",
		"寒光一闪而过，光影在眉眼间剧烈晃动：",
		"风声戛然而止，双方气息瞬间交锋：",
		"退路已断，余波震得尘雪四散：",
	}
	return prefixes[idx%len(prefixes)] + strings.TrimSpace(seg)
}

// ParseScriptToCanvasNodes converts an episode's script into a structured, non-overlapping node graph
// inside that episode's collaborative canvas room.
func ParseScriptToCanvasNodes(projectTitle string, epNo int, scriptText, aspectRatio string) ([]*CanvasNode, []*CanvasEdge) {
	ratio := normalizeAspectRatio(aspectRatio)
	clean := strings.TrimSpace(scriptText)
	if clean == "" {
		return BuildTemplateNodes("episode_full_pipeline", projectTitle, epNo, ratio)
	}

	lines := strings.Split(strings.ReplaceAll(clean, "\r\n", "\n"), "\n")
	var chars []string
	var shots []string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if m := reScriptCharDecl.FindStringSubmatch(t); len(m) == 2 {
			for _, part := range strings.FieldsFunc(m[1], func(r rune) bool {
				return r == '、' || r == ',' || r == '，'
			}) {
				name := strings.TrimSpace(strings.Split(strings.Split(part, "（")[0], "(")[0])
				if name != "" {
					chars = appendUniqueStr(chars, name)
				}
			}
			continue
		}
		if strings.HasPrefix(t, "画面：") || strings.HasPrefix(t, "画面:") || reScriptSceneHead.MatchString(t) {
			prompt := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "画面："), "画面:"))
			if prompt != "" && !reScriptSceneHead.MatchString(t) {
				shots = append(shots, prompt)
			}
			continue
		}
		if m := reScriptDialogue.FindStringSubmatch(t); len(m) == 3 {
			spk := strings.TrimSpace(m[1])
			if spk != "场次" && spk != "时间" && spk != "地点" && spk != "剧名" && spk != "旁白" {
				chars = appendUniqueStr(chars, spk)
			}
			shots = append(shots, t)
		}
	}
	if len(chars) == 0 {
		chars = []string{"主角"}
	}
	if len(shots) == 0 {
		shots = splitAdaptationSentences(clean)
	}
	if len(shots) > 4 {
		shots = shots[:4]
	}

	nodes := make([]*CanvasNode, 0, 8)
	edges := make([]*CanvasEdge, 0, 10)

	scriptID := fmt.Sprintf("ep%d_script", epNo)
	nodes = append(nodes, &CanvasNode{
		ID:            scriptID,
		Kind:          "script",
		Title:         fmt.Sprintf("第%02d集剧本总纲", epNo),
		Prompt:        fmt.Sprintf("《%s》第%02d集分镜脚本", defaultCollabStr(projectTitle, "漫剧项目"), epNo),
		SelectedModel: "deepseek-chat",
		TextContent:   clean,
		X:             60,
		Y:             140,
		Status:        "ready",
	})

	charIDs := make([]string, 0, len(chars))
	for i, cName := range chars {
		if i >= 2 {
			break
		}
		cid := fmt.Sprintf("ep%d_char_%d", epNo, i+1)
		charIDs = append(charIDs, cid)
		nodes = append(nodes, &CanvasNode{
			ID:            cid,
			Kind:          "character",
			Title:         "角色 · " + cName,
			Prompt:        fmt.Sprintf("%s 角色设定三视图，%s 电影级漫剧质感，特征一致", cName, ratio),
			SelectedModel: "jimeng-image-3.0",
			X:             400,
			Y:             float64(60 + i*240),
			Status:        "idle",
		})
		edges = append(edges, &CanvasEdge{
			ID:     fmt.Sprintf("edge_ep%d_sc_%d", epNo, i+1),
			FromID: scriptID,
			ToID:   cid,
			Label:  "角色锚点",
		})
	}

	for i, shotPrompt := range shots {
		sid := fmt.Sprintf("ep%d_shot_%d", epNo, i+1)
		nodes = append(nodes, &CanvasNode{
			ID:            sid,
			Kind:          "storyboard",
			Title:         fmt.Sprintf("分镜 %02d-%d", epNo, i+1),
			Prompt:        shotPrompt,
			SelectedModel: "doubao-seedance-2.0",
			Storyboard: &StoryboardSpec{
				CameraMotion: "推镜头",
				ShotSize:     "近景",
				DurationSec:  5,
				AspectRatio:  ratio,
			},
			X:      760,
			Y:      float64(40 + i*190),
			Status: "idle",
		})
		if len(charIDs) > 0 {
			edges = append(edges, &CanvasEdge{
				ID:     fmt.Sprintf("edge_ep%d_cs_%d", epNo, i+1),
				FromID: charIDs[i%len(charIDs)],
				ToID:   sid,
				Label:  "角色出镜",
			})
		} else {
			edges = append(edges, &CanvasEdge{
				ID:     fmt.Sprintf("edge_ep%d_ss_%d", epNo, i+1),
				FromID: scriptID,
				ToID:   sid,
				Label:  "分镜拆解",
			})
		}
	}

	return nodes, edges
}

// BuildTemplateNodes builds reusable workflow graphs inside an episode canvas room.
func BuildTemplateNodes(templateID, projectTitle string, epNo int, aspectRatio string) ([]*CanvasNode, []*CanvasEdge) {
	ratio := normalizeAspectRatio(aspectRatio)
	suffix := shortHex(2)
	title := defaultCollabStr(projectTitle, "漫剧项目")
	switch strings.TrimSpace(templateID) {
	case "novel_to_original":
		n1 := "tpl_novel_" + suffix
		n2 := "tpl_orig_" + suffix
		n3 := "tpl_hook_" + suffix
		return []*CanvasNode{
				{ID: n1, Kind: "script", Title: fmt.Sprintf("原著小说 · 第%02d集", epNo), Prompt: "粘贴小说原始片段，保留关键冲突与人物关系", SelectedModel: "deepseek-chat", X: 60, Y: 140, Status: "idle"},
				{ID: n2, Kind: "script", Title: "AI 改编原创小说", Prompt: fmt.Sprintf("将《%s》第%02d集原著洗稿改编为高张力漫剧原创文本，增强画面动作感", title, epNo), SelectedModel: "deepseek-chat", X: 420, Y: 140, Status: "idle"},
				{ID: n3, Kind: "storyboard", Title: "原创金句与开篇卡点", Prompt: "提炼前三秒强钩子与结尾悬念反转画面", SelectedModel: "deepseek-chat", Storyboard: &StoryboardSpec{DurationSec: 5, AspectRatio: ratio, ShotSize: "特写", CameraMotion: "推镜头"}, X: 780, Y: 140, Status: "idle"},
			}, []*CanvasEdge{
				{ID: "e_" + suffix + "_1", FromID: n1, ToID: n2, Label: "改编原创"},
				{ID: "e_" + suffix + "_2", FromID: n2, ToID: n3, Label: "提炼钩子"},
			}
	case "novel_to_script":
		n1 := "tpl_src_" + suffix
		n2 := "tpl_scr_" + suffix
		n3 := "tpl_chr_" + suffix
		n4 := "tpl_sbd_" + suffix
		return []*CanvasNode{
				{ID: n1, Kind: "script", Title: fmt.Sprintf("小说文本 · 第%02d集", epNo), Prompt: "输入改编后的小说章节正文", SelectedModel: "deepseek-chat", X: 60, Y: 160, Status: "idle"},
				{ID: n2, Kind: "script", Title: "小说改分集剧本", Prompt: fmt.Sprintf("按《%s》标准拆出第%02d集场次、人物对白与画面动作词", title, epNo), SelectedModel: "deepseek-chat", X: 410, Y: 160, Status: "idle"},
				{ID: n3, Kind: "character", Title: "本集出场角色卡", Prompt: "提取本集核心角色外貌与服装一致性锚点", SelectedModel: "jimeng-image-3.0", X: 760, Y: 60, Status: "idle"},
				{ID: n4, Kind: "storyboard", Title: "分镜出片序列", Prompt: "承接剧本画面词与角色锚点生成分镜视频", SelectedModel: "doubao-seedance-2.0", Storyboard: &StoryboardSpec{FirstFrameNodeID: n3, DurationSec: 5, AspectRatio: ratio, ShotSize: "中景", CameraMotion: "推镜头"}, X: 760, Y: 280, Status: "idle"},
			}, []*CanvasEdge{
				{ID: "e_" + suffix + "_1", FromID: n1, ToID: n2, Label: "拆解剧本"},
				{ID: "e_" + suffix + "_2", FromID: n2, ToID: n3, Label: "提取人设"},
				{ID: "e_" + suffix + "_3", FromID: n2, ToID: n4, Label: "分镜脚本"},
			}
	default: // episode_full_pipeline
		n1 := "tpl_ep_scr_" + suffix
		n2 := "tpl_ep_chr_" + suffix
		n3 := "tpl_ep_scn_" + suffix
		n4 := "tpl_ep_vid_" + suffix
		n5 := "tpl_ep_aud_" + suffix
		return []*CanvasNode{
				{ID: n1, Kind: "script", Title: fmt.Sprintf("第%02d集剧本", epNo), Prompt: fmt.Sprintf("《%s》第%02d集分集剧本与场次设定", title, epNo), SelectedModel: "deepseek-chat", X: 60, Y: 160, Status: "idle"},
				{ID: n2, Kind: "character", Title: "角色一致性定妆", Prompt: "主角造型与服饰参考三视图", SelectedModel: "jimeng-image-3.0", X: 400, Y: 60, Status: "idle"},
				{ID: n3, Kind: "scene", Title: "主场景光影锚点", Prompt: "核心场景构图与主光影基调", SelectedModel: "flux-1.1-pro", X: 400, Y: 280, Status: "idle"},
				{ID: n4, Kind: "video", Title: "分镜成片渲染", Prompt: "融合角色与场景生成连贯动态镜头", SelectedModel: "doubao-seedance-2.0", X: 760, Y: 80, Status: "idle"},
				{ID: n5, Kind: "audio", Title: "角色配音与音效", Prompt: "本集台词克隆配音与情绪配乐", SelectedModel: "cosyvoice-v2", X: 760, Y: 280, Status: "idle"},
			}, []*CanvasEdge{
				{ID: "e_" + suffix + "_1", FromID: n1, ToID: n2, Label: "角色"},
				{ID: "e_" + suffix + "_2", FromID: n1, ToID: n3, Label: "场景"},
				{ID: "e_" + suffix + "_3", FromID: n2, ToID: n4, Label: "定妆"},
				{ID: "e_" + suffix + "_4", FromID: n3, ToID: n4, Label: "场景"},
				{ID: "e_" + suffix + "_5", FromID: n1, ToID: n5, Label: "台词"},
			}
	}
}

func appendUniqueStr(list []string, val string) []string {
	for _, item := range list {
		if item == val {
			return list
		}
	}
	return append(list, val)
}
