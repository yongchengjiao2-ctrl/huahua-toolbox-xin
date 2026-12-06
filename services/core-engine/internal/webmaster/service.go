package webmaster

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const MaxSupportMediaBytes = 10 << 20 // 10 MiB

var (
	ErrBadInput     = errors.New("请求参数无效")
	ErrUnauthorized = errors.New("未登录或会话无效")
	ErrForbidden    = errors.New("无权执行此操作")
	ErrNotFound     = errors.New("目标记录不存在")
	ErrMediaInvalid = errors.New("仅支持上传真实 PNG/JPG/WebP/GIF/BMP 图片文件")
	ErrMediaTooBig  = errors.New("单张图片大小不能超过 10MB")
)

type persistedState struct {
	SchemaVersion   int                           `json:"schemaVersion"`
	ContactProfile  ContactProfile                `json:"contactProfile"`
	ContactTickets  map[string]*ContactTicket     `json:"contactTickets"`
	Announcements   []*AnnouncementPost           `json:"announcements"`
	SupportSessions map[string]*SupportSession    `json:"supportSessions"`
	SupportMessages map[string][]*SupportMessage  `json:"supportMessages"`
	SupportMedia    map[string]*SupportMediaMeta  `json:"supportMedia"`
}

type Config struct {
	DataDir string
	Now     func() time.Time
}

type Service struct {
	mu          sync.RWMutex
	dataDir     string
	stateFile   string
	mediaDir    string
	startedAt   time.Time
	now         func() time.Time
	state       persistedState
	hub         *SupportHub
}

func NewService(cfg Config) (*Service, error) {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = "."
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	mediaDir := filepath.Join(dataDir, "webmaster_support_media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	svc := &Service{
		dataDir:   dataDir,
		stateFile: filepath.Join(dataDir, "webmaster_state.json"),
		mediaDir:  mediaDir,
		startedAt: now,
		now:       nowFn,
		state:     defaultPersistedState(now),
		hub:       newSupportHub(),
	}
	_ = svc.loadFromDisk()
	return svc, nil
}

func (s *Service) Shutdown() {
	if s != nil && s.hub != nil {
		s.hub.CloseAll()
	}
}

func (s *Service) Hub() *SupportHub {
	return s.hub
}

func defaultPersistedState(now time.Time) persistedState {
	return persistedState{
		SchemaVersion: 1,
		ContactProfile: ContactProfile{
			BrandTitle:        "花花工具箱 · 官方客服与商务中心",
			WelcomeText:       "遇到软件使用问题、充值账单疑问、团队定制或商务合作？您可以直接发起实时在线沟通，或通过以下官方渠道联系站长。",
			SupportWeChat:     "huahua_studio_vip",
			SupportWeChatNote: "添加时请备注「花花工具箱 + 用户名」优先通过",
			WeChatQRURL:       "",
			OfficialQQGroup:   "831668899",
			SupportEmail:      "support@huahua-toolbox.example",
			BusinessEmail:     "bd@huahua-toolbox.example",
			Hotline:           "在线客服实时响应",
			WorkingHours:      "周一至周日 09:30 - 22:30（节假日正常值班）",
			CommunityURL:      "/website/#faq",
			CompanyName:       "Huahua Studio · 花花短剧漫剧工业工作台",
			ICPNumber:         "",
			AutoWelcomeMessage: "你好呀 👋 这里是花花工具箱站长在线客服！请直接发送您遇到的问题、订单号或截图，站长看到后会第一时间实时回复您～",
			QuickQuestions: []string{
				"客户端如何绑定一机一码与离线使用？",
				"网页充值的积分和会员在桌面端通用吗？",
				"831 剧本下载或剪映草稿导出遇到问题",
				"团队批量采购 / 商务合作咨询",
			},
			CannedReplies: []string{
				"您好！已收到您的消息，站长正在为您核查，请稍候～",
				"网页端与 Windows 桌面端使用同一账号体系，充值后在客户端点击右上角头像刷新即可实时同步会员与赠金余额。",
				"麻烦您提供一下客户端左下角或设置页显示的「设备机器码（HHM-...）」或现场截图，我马上帮您处理！",
				"该问题已记录并排入修复队列，修复完成后系统会自动向您推送回执通知，感谢您的反馈！",
				"已为您处理完毕，您可以重新刷新或重启工具箱验证一下，有任何问题随时在这里告诉我！",
			},
			UpdatedBy: "system",
			UpdatedAt: now,
		},
		ContactTickets: make(map[string]*ContactTicket),
		Announcements: []*AnnouncementPost{
			{
				ID:            "ann_init_1",
				Version:       1,
				Title:         "花花工具箱全端统一账号与实时客服已上线",
				MarqueeText:   "支持网页与桌面端同一账号、同一份实时账单；遇到任何问题可随时点击「在线客服」或「Bug 反馈」直连站长！",
				Content:       "欢迎使用花花工具箱！\n1. 网页官网与 Windows 客户端现已全面打通统一账号、充值赠金与实时对账单；\n2. 新增「实时在线沟通」、「联系我们」与「Bug 反馈回执中心」，站长实时在线响应您的每一条建议；\n3. 如需检查软件新版本，可在顶部菜单点击「检查更新」体验 SHA-256 校验一键升级。",
				Category:      "version",
				Level:         "important",
				PopupOnBoot:   false,
				ShowOnWebsite: true,
				Pinned:        true,
				Published:     true,
				ActionLabel:   "查看更新详情",
				ActionURL:     "#changelog",
				Author:        "站长",
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		},
		SupportSessions: make(map[string]*SupportSession),
		SupportMessages: make(map[string][]*SupportMessage),
		SupportMedia:    make(map[string]*SupportMediaMeta),
	}
}

func (s *Service) loadFromDisk() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistedState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if loaded.ContactProfile.BrandTitle != "" {
		s.state.ContactProfile = loaded.ContactProfile
	}
	if len(s.state.ContactProfile.QuickQuestions) == 0 {
		s.state.ContactProfile.QuickQuestions = defaultPersistedState(s.now()).ContactProfile.QuickQuestions
	}
	if len(s.state.ContactProfile.CannedReplies) == 0 {
		s.state.ContactProfile.CannedReplies = defaultPersistedState(s.now()).ContactProfile.CannedReplies
	}
	if loaded.ContactTickets != nil {
		s.state.ContactTickets = loaded.ContactTickets
	}
	if len(loaded.Announcements) > 0 {
		s.state.Announcements = loaded.Announcements
	}
	if loaded.SupportSessions != nil {
		s.state.SupportSessions = loaded.SupportSessions
	}
	if loaded.SupportMessages != nil {
		s.state.SupportMessages = loaded.SupportMessages
	}
	if loaded.SupportMedia != nil {
		s.state.SupportMedia = loaded.SupportMedia
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func cleanStr(v, fallback string) string {
	t := strings.TrimSpace(v)
	if t == "" {
		return fallback
	}
	return t
}

func normalizeSurface(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SurfaceDesktopApp, "desktop", "app", "shell":
		return SurfaceDesktopApp
	case SurfaceWorkspaceWeb, "workspace":
		return SurfaceWorkspaceWeb
	default:
		return SurfaceWebsite
	}
}

func sanitizeVisitorID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 80 {
		return ""
	}
	var sb strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			sb.WriteRune(r)
		}
	}
	out := sb.String()
	if len(out) < 4 {
		return ""
	}
	return out
}

// =============================================================================
// 1. Announcements Studio (Authoring, History & Dual-End Sync)
// =============================================================================

func normalizeAnnCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "version", "release", "版本":
		return "version"
	case "promo", "activity", "福利", "活动":
		return "promo"
	case "maintenance", "ops", "维护":
		return "maintenance"
	default:
		return "notice"
	}
}

func normalizeAnnLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "urgent", "critical":
		return "urgent"
	case "important", "warn", "warning":
		return "important"
	default:
		return "info"
	}
}

func (s *Service) ListAnnouncements(onlyPublished bool) []*AnnouncementPost {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*AnnouncementPost, 0, len(s.state.Announcements))
	for _, a := range s.state.Announcements {
		if a == nil {
			continue
		}
		if onlyPublished && !a.Published {
			continue
		}
		cp := *a
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		if out[i].Version != out[j].Version {
			return out[i].Version > out[j].Version
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) GetPublicAnnouncements() (websiteActive *AnnouncementPost, clientActive *AnnouncementPost, history []*AnnouncementPost) {
	list := s.ListAnnouncements(true)
	for _, a := range list {
		if websiteActive == nil && a.ShowOnWebsite {
			cp := *a
			websiteActive = &cp
		}
		if clientActive == nil {
			cp := *a
			clientActive = &cp
		}
	}
	if len(list) > 20 {
		list = list[:20]
	}
	return websiteActive, clientActive, list
}

func (s *Service) PublishAnnouncement(author string, in PublishAnnouncementInput, forcedVersion int) (*AnnouncementPost, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	marquee := strings.TrimSpace(in.MarqueeText)
	if title == "" && content == "" {
		return nil, fmt.Errorf("%w: 请填写公告标题或正文内容", ErrBadInput)
	}
	if len([]rune(title)) > 160 || len([]rune(content)) > 20000 || len([]rune(marquee)) > 500 {
		return nil, fmt.Errorf("%w: 公告字数超出限制（标题≤160字，跑马灯≤500字，正文≤20000字）", ErrBadInput)
	}
	if title == "" {
		title = "花花工具箱官方公告"
	}
	if marquee == "" {
		runes := []rune(strings.ReplaceAll(content, "\n", " "))
		if len(runes) > 96 {
			marquee = string(runes[:96]) + "…"
		} else {
			marquee = string(runes)
		}
	}
	actionURL := strings.TrimSpace(in.ActionURL)
	if actionURL != "" {
		low := strings.ToLower(actionURL)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "/") && !strings.HasPrefix(low, "#") {
			return nil, fmt.Errorf("%w: 跳转链接仅支持 http(s)://、站内路径 / 或锚点 #", ErrBadInput)
		}
	}

	now := s.now()
	s.mu.Lock()
	maxVer := 0
	var existing *AnnouncementPost
	targetID := strings.TrimSpace(in.ID)
	for _, a := range s.state.Announcements {
		if a == nil {
			continue
		}
		if a.Version > maxVer {
			maxVer = a.Version
		}
		if targetID != "" && a.ID == targetID {
			existing = a
		}
	}

	popup := true
	if in.PopupOnBoot != nil {
		popup = *in.PopupOnBoot
	} else if existing != nil {
		popup = existing.PopupOnBoot
	}
	showWeb := true
	if in.ShowOnWebsite != nil {
		showWeb = *in.ShowOnWebsite
	} else if existing != nil {
		showWeb = existing.ShowOnWebsite
	}
	pinned := false
	if in.Pinned != nil {
		pinned = *in.Pinned
	} else if existing != nil {
		pinned = existing.Pinned
	}
	published := true
	if in.Published != nil {
		published = *in.Published
	}

	nextVer := maxVer + 1
	if forcedVersion > nextVer {
		nextVer = forcedVersion
	}

	var result *AnnouncementPost
	if existing != nil {
		existing.Version = nextVer
		existing.Title = title
		existing.MarqueeText = marquee
		existing.Content = content
		existing.Category = normalizeAnnCategory(in.Category)
		existing.Level = normalizeAnnLevel(in.Level)
		existing.PopupOnBoot = popup
		existing.ShowOnWebsite = showWeb
		existing.Pinned = pinned
		existing.Published = published
		existing.ActionLabel = strings.TrimSpace(in.ActionLabel)
		existing.ActionURL = actionURL
		existing.Author = cleanStr(author, "站长")
		existing.UpdatedAt = now
		cp := *existing
		result = &cp
	} else {
		post := &AnnouncementPost{
			ID:            "ann_" + randHex(8),
			Version:       nextVer,
			Title:         title,
			MarqueeText:   marquee,
			Content:       content,
			Category:      normalizeAnnCategory(in.Category),
			Level:         normalizeAnnLevel(in.Level),
			PopupOnBoot:   popup,
			ShowOnWebsite: showWeb,
			Pinned:        pinned,
			Published:     published,
			ActionLabel:   strings.TrimSpace(in.ActionLabel),
			ActionURL:     actionURL,
			Author:        cleanStr(author, "站长"),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		s.state.Announcements = append([]*AnnouncementPost{post}, s.state.Announcements...)
		if len(s.state.Announcements) > 100 {
			s.state.Announcements = s.state.Announcements[:100]
		}
		cp := *post
		result = &cp
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	if result.Published {
		s.hub.BroadcastAll(map[string]any{
			"type":         "announcement.published",
			"announcement": result,
		})
	}
	return result, nil
}

func (s *Service) DeleteAnnouncement(id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return ErrBadInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, a := range s.state.Announcements {
		if a != nil && a.ID == cleanID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	s.state.Announcements = append(s.state.Announcements[:idx], s.state.Announcements[idx+1:]...)
	return s.saveLocked()
}

// =============================================================================
// 2. Contact Us Profile & Inquiry Tickets
// =============================================================================

func (s *Service) GetContactProfile() ContactProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.state.ContactProfile
	cp.QuickQuestions = append([]string(nil), s.state.ContactProfile.QuickQuestions...)
	cp.CannedReplies = append([]string(nil), s.state.ContactProfile.CannedReplies...)
	return cp
}

func (s *Service) GetPublicContactView() PublicContactView {
	prof := s.GetContactProfile()
	return PublicContactView{
		BrandTitle:         prof.BrandTitle,
		WelcomeText:        prof.WelcomeText,
		SupportWeChat:      prof.SupportWeChat,
		SupportWeChatNote:  prof.SupportWeChatNote,
		WeChatQRURL:        prof.WeChatQRURL,
		OfficialQQGroup:    prof.OfficialQQGroup,
		SupportEmail:       prof.SupportEmail,
		BusinessEmail:      prof.BusinessEmail,
		Hotline:            prof.Hotline,
		WorkingHours:       prof.WorkingHours,
		CommunityURL:       prof.CommunityURL,
		CompanyName:        prof.CompanyName,
		ICPNumber:          prof.ICPNumber,
		AutoWelcomeMessage: prof.AutoWelcomeMessage,
		QuickQuestions:     prof.QuickQuestions,
		AdminOnline:        s.hub.IsAdminOnline(),
		UpdatedAt:          prof.UpdatedAt,
	}
}

func (s *Service) UpdateContactProfile(actor string, next ContactProfile) (ContactProfile, error) {
	if qr := strings.TrimSpace(next.WeChatQRURL); qr != "" {
		low := strings.ToLower(qr)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "/") && !strings.HasPrefix(low, "data:image/") {
			return ContactProfile{}, fmt.Errorf("%w: 二维码图片地址仅支持 http(s)://、站内路径 / 或 data:image/", ErrBadInput)
		}
	}
	if comm := strings.TrimSpace(next.CommunityURL); comm != "" {
		low := strings.ToLower(comm)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "/") && !strings.HasPrefix(low, "#") {
			return ContactProfile{}, fmt.Errorf("%w: 社区链接仅支持 http(s)://、站内路径 / 或锚点 #", ErrBadInput)
		}
	}

	s.mu.Lock()
	cur := s.state.ContactProfile
	if strings.TrimSpace(next.BrandTitle) != "" {
		cur.BrandTitle = strings.TrimSpace(next.BrandTitle)
	}
	if strings.TrimSpace(next.WelcomeText) != "" {
		cur.WelcomeText = strings.TrimSpace(next.WelcomeText)
	}
	cur.SupportWeChat = strings.TrimSpace(next.SupportWeChat)
	cur.SupportWeChatNote = strings.TrimSpace(next.SupportWeChatNote)
	cur.WeChatQRURL = strings.TrimSpace(next.WeChatQRURL)
	cur.OfficialQQGroup = strings.TrimSpace(next.OfficialQQGroup)
	cur.SupportEmail = strings.TrimSpace(next.SupportEmail)
	cur.BusinessEmail = strings.TrimSpace(next.BusinessEmail)
	cur.Hotline = strings.TrimSpace(next.Hotline)
	cur.WorkingHours = strings.TrimSpace(next.WorkingHours)
	cur.CommunityURL = strings.TrimSpace(next.CommunityURL)
	cur.CompanyName = strings.TrimSpace(next.CompanyName)
	cur.ICPNumber = strings.TrimSpace(next.ICPNumber)
	if strings.TrimSpace(next.AutoWelcomeMessage) != "" {
		cur.AutoWelcomeMessage = strings.TrimSpace(next.AutoWelcomeMessage)
	}
	if next.QuickQuestions != nil {
		cleaned := make([]string, 0, len(next.QuickQuestions))
		for _, q := range next.QuickQuestions {
			if t := strings.TrimSpace(q); t != "" && len(cleaned) < 12 {
				cleaned = append(cleaned, t)
			}
		}
		if len(cleaned) > 0 {
			cur.QuickQuestions = cleaned
		}
	}
	if next.CannedReplies != nil {
		cleaned := make([]string, 0, len(next.CannedReplies))
		for _, r := range next.CannedReplies {
			if t := strings.TrimSpace(r); t != "" && len(cleaned) < 20 {
				cleaned = append(cleaned, t)
			}
		}
		if len(cleaned) > 0 {
			cur.CannedReplies = cleaned
		}
	}
	cur.UpdatedBy = cleanStr(actor, "admin")
	cur.UpdatedAt = s.now()
	s.state.ContactProfile = cur
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return ContactProfile{}, err
	}
	s.mu.Unlock()
	return s.GetContactProfile(), nil
}

func normalizeTicketCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "business", "商务合作":
		return "business"
	case "billing", "充值账单":
		return "billing"
	case "custom", "定制开发":
		return "custom"
	case "other", "其他":
		return "other"
	default:
		return "support"
	}
}

func (s *Service) SubmitContactTicket(userID, username, visitorID, clientIP string, in SubmitContactTicketInput) (*ContactTicket, error) {
	subj := strings.TrimSpace(in.Subject)
	content := strings.TrimSpace(in.Content)
	contactWay := strings.TrimSpace(in.ContactWay)
	if subj == "" && content != "" {
		runes := []rune(content)
		if len(runes) > 28 {
			subj = string(runes[:28]) + "…"
		} else {
			subj = content
		}
	}
	if content == "" || contactWay == "" {
		return nil, fmt.Errorf("%w: 请填写您的联系方式（微信/手机/邮箱）与留言内容", ErrBadInput)
	}
	if len([]rune(subj)) > 160 || len([]rune(content)) > 8000 || len([]rune(contactWay)) > 160 {
		return nil, fmt.Errorf("%w: 留言字数超出上限", ErrBadInput)
	}

	now := s.now()
	t := &ContactTicket{
		ID:            "tkt_" + randHex(8),
		VisitorID:     sanitizeVisitorID(visitorID),
		UserID:        strings.TrimSpace(userID),
		Username:      strings.TrimSpace(username),
		AuthorName:    cleanStr(in.AuthorName, cleanStr(username, "访客用户")),
		Category:      normalizeTicketCategory(in.Category),
		ContactWay:    contactWay,
		Subject:       subj,
		Content:       content,
		ClientSurface: normalizeSurface(in.ClientSurface),
		IP:            strings.TrimSpace(clientIP),
		Status:        "open",
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	s.mu.Lock()
	s.state.ContactTickets[t.ID] = t
	_ = s.saveLocked()
	cp := *t
	s.mu.Unlock()

	s.hub.BroadcastToAdmins(map[string]any{
		"type":   "contact.ticket_created",
		"ticket": cp,
	})
	return &cp, nil
}

func (s *Service) ListContactTickets(isAdmin bool, userID, visitorID, statusFilter string) []*ContactTicket {
	cleanUID := strings.TrimSpace(userID)
	cleanVis := sanitizeVisitorID(visitorID)
	stFilter := strings.ToLower(strings.TrimSpace(statusFilter))

	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ContactTicket, 0, len(s.state.ContactTickets))
	for _, t := range s.state.ContactTickets {
		if t == nil {
			continue
		}
		if !isAdmin {
			owned := (cleanUID != "" && t.UserID == cleanUID) || (cleanVis != "" && t.VisitorID == cleanVis)
			if !owned {
				continue
			}
		}
		if stFilter != "" && stFilter != "all" && t.Status != stFilter {
			continue
		}
		cp := *t
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) ReplyContactTicket(adminName string, in ReplyContactTicketInput) (*ContactTicket, error) {
	reply := strings.TrimSpace(in.Reply)
	if reply == "" {
		return nil, fmt.Errorf("%w: 请填写回复内容", ErrBadInput)
	}
	st := strings.ToLower(strings.TrimSpace(in.Status))
	switch st {
	case "in_progress":
		st = "in_progress"
	case "open":
		st = "open"
	default:
		st = "resolved"
	}

	s.mu.Lock()
	t, ok := s.state.ContactTickets[strings.TrimSpace(in.TicketID)]
	if !ok || t == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.now()
	t.Status = st
	t.AdminReply = reply
	t.RepliedBy = cleanStr(adminName, "站长")
	t.RepliedAt = &now
	t.UserUnread = true
	t.UpdatedAt = now
	_ = s.saveLocked()
	cp := *t
	s.mu.Unlock()

	s.hub.BroadcastToAdmins(map[string]any{
		"type":   "contact.ticket_updated",
		"ticket": cp,
	})
	return &cp, nil
}

// =============================================================================
// 3. Real-Time Live Support Chat (User <-> Webmaster)
// =============================================================================

type StartSessionInput struct {
	UserID         string
	VisitorID      string
	Username       string
	DisplayName    string
	AvatarURL      string
	ContactHint    string
	MembershipTier string
	ClientSurface  string
	MachineID      string
	AppVersion     string
	ClientIP       string
	SubjectTag     string
}

func buildOwnerKey(userID, visitorID string) string {
	if u := strings.TrimSpace(userID); u != "" && u != "local-admin" {
		return "u:" + u
	}
	if v := sanitizeVisitorID(visitorID); v != "" {
		return "v:" + v
	}
	if strings.TrimSpace(userID) == "local-admin" {
		return "u:local-admin"
	}
	return ""
}

func (s *Service) EnsureSupportSession(in StartSessionInput) (*SupportSession, []*SupportMessage, error) {
	ownerKey := buildOwnerKey(in.UserID, in.VisitorID)
	if ownerKey == "" {
		return nil, nil, fmt.Errorf("%w: 缺少访客会话标识或登录身份", ErrBadInput)
	}
	now := s.now()
	_, onlineMap := s.hub.Stats()

	s.mu.Lock()
	var sess *SupportSession
	for _, existing := range s.state.SupportSessions {
		if existing != nil && existing.OwnerKey == ownerKey {
			sess = existing
			break
		}
	}

	welcomeMsg := strings.TrimSpace(s.state.ContactProfile.AutoWelcomeMessage)
	if sess == nil {
		disp := cleanStr(in.DisplayName, cleanStr(in.Username, ""))
		if disp == "" {
			if vis := sanitizeVisitorID(in.VisitorID); vis != "" {
				suffix := vis
				if len(suffix) > 6 {
					suffix = suffix[len(suffix)-6:]
				}
				disp = "访客 #" + strings.ToUpper(suffix)
			} else {
				disp = "花花用户"
			}
		}
		sess = &SupportSession{
			ID:                 "sup_" + randHex(8),
			OwnerKey:           ownerKey,
			UserID:             strings.TrimSpace(in.UserID),
			VisitorID:          sanitizeVisitorID(in.VisitorID),
			Username:           strings.TrimSpace(in.Username),
			DisplayName:        disp,
			AvatarURL:          strings.TrimSpace(in.AvatarURL),
			ContactHint:        strings.TrimSpace(in.ContactHint),
			MembershipTier:     cleanStr(in.MembershipTier, "免费体验版"),
			ClientSurface:      normalizeSurface(in.ClientSurface),
			MachineID:          strings.TrimSpace(in.MachineID),
			AppVersion:         strings.TrimSpace(in.AppVersion),
			LastIP:             strings.TrimSpace(in.ClientIP),
			SubjectTag:         strings.TrimSpace(in.SubjectTag),
			Status:             "open",
			LastMessagePreview: "开启实时在线沟通",
			LastMessageAt:      now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		s.state.SupportSessions[sess.ID] = sess
		if welcomeMsg != "" {
			greeting := &SupportMessage{
				ID:         "smsg_" + randHex(8),
				SessionID:  sess.ID,
				SenderRole: "admin",
				SenderID:   "system-welcome",
				SenderName: "花花站长客服",
				Content:    welcomeMsg,
				CreatedAt:  now,
			}
			s.state.SupportMessages[sess.ID] = []*SupportMessage{greeting}
			sess.LastMessagePreview = welcomeMsg
		}
		_ = s.saveLocked()
	} else {
		changed := false
		if strings.TrimSpace(in.UserID) != "" && sess.UserID == "" {
			sess.UserID = strings.TrimSpace(in.UserID)
			changed = true
		}
		if strings.TrimSpace(in.Username) != "" {
			sess.Username = strings.TrimSpace(in.Username)
			changed = true
		}
		if strings.TrimSpace(in.DisplayName) != "" && (strings.HasPrefix(sess.DisplayName, "访客") || sess.DisplayName != strings.TrimSpace(in.DisplayName)) {
			sess.DisplayName = strings.TrimSpace(in.DisplayName)
			changed = true
		}
		if strings.TrimSpace(in.AvatarURL) != "" {
			sess.AvatarURL = strings.TrimSpace(in.AvatarURL)
			changed = true
		}
		if strings.TrimSpace(in.ContactHint) != "" {
			sess.ContactHint = strings.TrimSpace(in.ContactHint)
			changed = true
		}
		if strings.TrimSpace(in.MembershipTier) != "" {
			sess.MembershipTier = strings.TrimSpace(in.MembershipTier)
			changed = true
		}
		if strings.TrimSpace(in.ClientSurface) != "" {
			sess.ClientSurface = normalizeSurface(in.ClientSurface)
			changed = true
		}
		if strings.TrimSpace(in.MachineID) != "" {
			sess.MachineID = strings.TrimSpace(in.MachineID)
			changed = true
		}
		if strings.TrimSpace(in.ClientIP) != "" {
			sess.LastIP = strings.TrimSpace(in.ClientIP)
			changed = true
		}
		if strings.TrimSpace(in.SubjectTag) != "" {
			sess.SubjectTag = strings.TrimSpace(in.SubjectTag)
			changed = true
		}
		if changed {
			sess.UpdatedAt = now
			_ = s.saveLocked()
		}
	}

	sessCopy := *sess
	sessCopy.UserOnline = onlineMap[sess.ID]
	msgs := cloneMessages(s.state.SupportMessages[sess.ID])
	s.mu.Unlock()
	return &sessCopy, msgs, nil
}

func cloneMessages(src []*SupportMessage) []*SupportMessage {
	out := make([]*SupportMessage, 0, len(src))
	for _, m := range src {
		if m != nil {
			cp := *m
			out = append(out, &cp)
		}
	}
	return out
}

func (s *Service) AuthorizeSessionAccess(sessionID string, isAdmin bool, userID, visitorID string) (*SupportSession, error) {
	cleanID := strings.TrimSpace(sessionID)
	if cleanID == "" {
		return nil, ErrBadInput
	}
	_, onlineMap := s.hub.Stats()
	ownerKey := buildOwnerKey(userID, visitorID)

	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.state.SupportSessions[cleanID]
	if !ok || sess == nil {
		return nil, ErrNotFound
	}
	if !isAdmin {
		matched := (ownerKey != "" && sess.OwnerKey == ownerKey) ||
			(strings.TrimSpace(userID) != "" && sess.UserID == strings.TrimSpace(userID)) ||
			(sanitizeVisitorID(visitorID) != "" && sess.VisitorID == sanitizeVisitorID(visitorID))
		if !matched {
			return nil, ErrForbidden
		}
	}
	cp := *sess
	cp.UserOnline = onlineMap[sess.ID]
	return &cp, nil
}

func (s *Service) ListSupportSessions(statusFilter, search string) []*SupportSession {
	st := strings.ToLower(strings.TrimSpace(statusFilter))
	q := strings.ToLower(strings.TrimSpace(search))
	_, onlineMap := s.hub.Stats()

	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*SupportSession, 0, len(s.state.SupportSessions))
	for _, sess := range s.state.SupportSessions {
		if sess == nil {
			continue
		}
		if st != "" && st != "all" {
			if st == "unread" {
				if sess.UnreadForAdmin <= 0 {
					continue
				}
			} else if st == "active" {
				if sess.Status == "resolved" {
					continue
				}
			} else if sess.Status != st {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(sess.DisplayName + " " + sess.Username + " " + sess.UserID + " " + sess.ContactHint + " " + sess.LastMessagePreview + " " + sess.MachineID)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		cp := *sess
		cp.UserOnline = onlineMap[sess.ID]
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].UnreadForAdmin > 0) != (out[j].UnreadForAdmin > 0) {
			return out[i].UnreadForAdmin > 0
		}
		return out[i].LastMessageAt.After(out[j].LastMessageAt)
	})
	return out
}

func (s *Service) GetSupportMessages(sessionID string, isAdmin bool, userID, visitorID string) (*SupportSession, []*SupportMessage, error) {
	sess, err := s.AuthorizeSessionAccess(sessionID, isAdmin, userID, visitorID)
	if err != nil {
		return nil, nil, err
	}
	s.mu.RLock()
	msgs := cloneMessages(s.state.SupportMessages[sess.ID])
	s.mu.RUnlock()
	return sess, msgs, nil
}

func (s *Service) SendSupportMessage(sessionID, senderRole, senderID, senderName, content, imageURL string, isAdmin bool, userID, visitorID string) (*SupportSession, *SupportMessage, error) {
	cleanContent := strings.TrimSpace(content)
	cleanImg := strings.TrimSpace(imageURL)
	if cleanContent == "" && cleanImg == "" {
		return nil, nil, fmt.Errorf("%w: 消息内容或截图不能为空", ErrBadInput)
	}
	if len([]rune(cleanContent)) > 5000 {
		return nil, nil, fmt.Errorf("%w: 单条消息不能超过 5000 字", ErrBadInput)
	}
	if cleanImg != "" && !strings.HasPrefix(cleanImg, "/api/v1/site/support/media/") {
		return nil, nil, fmt.Errorf("%w: 非法图片附件路径", ErrBadInput)
	}

	if _, err := s.AuthorizeSessionAccess(sessionID, isAdmin, userID, visitorID); err != nil {
		return nil, nil, err
	}

	_, onlineMap := s.hub.Stats()
	now := s.now()

	s.mu.Lock()
	sess := s.state.SupportSessions[strings.TrimSpace(sessionID)]
	if sess == nil {
		s.mu.Unlock()
		return nil, nil, ErrNotFound
	}
	role := "user"
	if isAdmin || senderRole == "admin" {
		role = "admin"
	}
	disp := cleanStr(senderName, sess.DisplayName)
	if role == "admin" {
		disp = cleanStr(senderName, "花花站长")
	}
	msg := &SupportMessage{
		ID:         "smsg_" + randHex(8),
		SessionID:  sess.ID,
		SenderRole: role,
		SenderID:   strings.TrimSpace(senderID),
		SenderName: disp,
		Content:    cleanContent,
		ImageURL:   cleanImg,
		CreatedAt:  now,
	}
	list := append(s.state.SupportMessages[sess.ID], msg)
	if len(list) > 500 {
		list = list[len(list)-500:]
	}
	s.state.SupportMessages[sess.ID] = list

	preview := cleanContent
	if preview == "" && cleanImg != "" {
		preview = "[图片截图]"
	}
	if runes := []rune(preview); len(runes) > 72 {
		preview = string(runes[:72]) + "…"
	}
	sess.LastMessagePreview = preview
	sess.LastMessageAt = now
	sess.UpdatedAt = now
	if role == "admin" {
		sess.UnreadForAdmin = 0
		sess.UnreadForUser++
		if sess.Status != "resolved" {
			sess.Status = "replied"
		}
	} else {
		sess.UnreadForUser = 0
		sess.UnreadForAdmin++
		sess.Status = "waiting_admin"
	}
	_ = s.saveLocked()
	sessCopy := *sess
	sessCopy.UserOnline = onlineMap[sess.ID]
	msgCopy := *msg
	s.mu.Unlock()

	s.hub.BroadcastToSession(sessCopy.ID, map[string]any{
		"type":      "support.message",
		"sessionId": sessCopy.ID,
		"session":   sessCopy,
		"message":   msgCopy,
	})
	return &sessCopy, &msgCopy, nil
}

func (s *Service) MarkSessionRead(sessionID string, isAdmin bool, userID, visitorID string) (*SupportSession, error) {
	if _, err := s.AuthorizeSessionAccess(sessionID, isAdmin, userID, visitorID); err != nil {
		return nil, err
	}
	_, onlineMap := s.hub.Stats()
	s.mu.Lock()
	sess := s.state.SupportSessions[strings.TrimSpace(sessionID)]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if isAdmin {
		sess.UnreadForAdmin = 0
	} else {
		sess.UnreadForUser = 0
	}
	_ = s.saveLocked()
	sessCopy := *sess
	sessCopy.UserOnline = onlineMap[sess.ID]
	s.mu.Unlock()

	s.hub.BroadcastToSession(sessCopy.ID, map[string]any{
		"type":    "support.session_updated",
		"session": sessCopy,
	})
	return &sessCopy, nil
}

func (s *Service) UpdateSessionStatus(sessionID, status string) (*SupportSession, error) {
	st := strings.ToLower(strings.TrimSpace(status))
	switch st {
	case "open", "waiting_admin", "replied", "resolved":
	default:
		st = "resolved"
	}
	_, onlineMap := s.hub.Stats()
	s.mu.Lock()
	sess := s.state.SupportSessions[strings.TrimSpace(sessionID)]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	sess.Status = st
	if st == "resolved" {
		sess.UnreadForAdmin = 0
	}
	sess.UpdatedAt = s.now()
	_ = s.saveLocked()
	sessCopy := *sess
	sessCopy.UserOnline = onlineMap[sess.ID]
	s.mu.Unlock()

	s.hub.BroadcastToSession(sessCopy.ID, map[string]any{
		"type":    "support.session_updated",
		"session": sessCopy,
	})
	return &sessCopy, nil
}

func validateSupportImageMagic(ext string, data []byte) (string, bool) {
	switch ext {
	case ".png":
		return "image/png", len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".jpg", ".jpeg":
		return "image/jpeg", len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case ".gif":
		return "image/gif", len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
	case ".webp":
		return "image/webp", len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	case ".bmp":
		return "image/bmp", len(data) >= 14 && data[0] == 'B' && data[1] == 'M'
	default:
		return "", false
	}
}

func (s *Service) UploadSupportMedia(ownerKey, originalName string, r io.Reader) (*SupportMediaMeta, error) {
	if strings.TrimSpace(ownerKey) == "" {
		return nil, ErrUnauthorized
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxSupportMediaBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, ErrMediaInvalid
	}
	if int64(len(data)) > MaxSupportMediaBytes {
		return nil, ErrMediaTooBig
	}
	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	ext := strings.ToLower(filepath.Ext(cleanOrig))
	if ext == "" {
		ext = ".png"
	}
	cType, ok := validateSupportImageMagic(ext, data)
	if !ok {
		return nil, ErrMediaInvalid
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	fileID := "supimg_" + randHex(10) + ext
	fullPath := filepath.Join(s.mediaDir, fileID)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		return nil, err
	}
	meta := &SupportMediaMeta{
		FileID:       fileID,
		OwnerKey:     ownerKey,
		OriginalName: cleanOrig,
		ContentType:  cType,
		SizeBytes:    int64(len(data)),
		URL:          "/api/v1/site/support/media/" + fileID,
		CreatedAt:    s.now(),
	}
	s.mu.Lock()
	s.state.SupportMedia[fileID] = meta
	_ = s.saveLocked()
	cp := *meta
	s.mu.Unlock()
	return &cp, nil
}

func (s *Service) ServeSupportMedia(w http.ResponseWriter, r *http.Request, rawFileID string) error {
	cleanID := filepath.Base(strings.TrimSpace(rawFileID))
	if !strings.HasPrefix(cleanID, "supimg_") || strings.Contains(rawFileID, "..") || strings.Contains(rawFileID, "/") || strings.Contains(rawFileID, `\`) {
		return ErrNotFound
	}
	s.mu.RLock()
	meta := s.state.SupportMedia[cleanID]
	s.mu.RUnlock()
	if meta == nil {
		return ErrNotFound
	}
	f, err := os.Open(filepath.Join(s.mediaDir, cleanID))
	if err != nil {
		return ErrNotFound
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
	w.Header().Set("Content-Type", meta.ContentType)
	http.ServeContent(w, r, cleanID, meta.CreatedAt, f)
	return nil
}

// =============================================================================
// 4. Real-Time Unified Dashboard & Smart Maintenance Radar
// =============================================================================

func (s *Service) BuildDashboard(ext ExternalTelemetry) WebmasterDashboard {
	now := s.now()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	allocMB := math.Round((float64(mem.Alloc)/(1024*1024))*100) / 100

	adminOnlineCount, onlineSessions := s.hub.Stats()

	s.mu.RLock()
	contactProf := s.state.ContactProfile
	waitingSupport := 0
	activeSupport := 0
	var supportFeed []ActivityFeedItem
	for _, sess := range s.state.SupportSessions {
		if sess == nil {
			continue
		}
		if sess.Status != "resolved" {
			activeSupport++
		}
		if sess.UnreadForAdmin > 0 || sess.Status == "waiting_admin" {
			waitingSupport++
		}
		supportFeed = append(supportFeed, ActivityFeedItem{
			ID:        "act_sup_" + sess.ID,
			Kind:      "support",
			Tone:      map[bool]string{true: "accent", false: "info"}[sess.UnreadForAdmin > 0],
			Title:     fmt.Sprintf("实时沟通 · %s", sess.DisplayName),
			Subtitle:  sess.LastMessagePreview,
			Surface:   sess.ClientSurface,
			CreatedAt: sess.LastMessageAt,
		})
	}

	openTickets := 0
	totalTickets := len(s.state.ContactTickets)
	var ticketFeed []ActivityFeedItem
	for _, tk := range s.state.ContactTickets {
		if tk == nil {
			continue
		}
		if tk.Status == "open" || tk.Status == "in_progress" {
			openTickets++
		}
		ticketFeed = append(ticketFeed, ActivityFeedItem{
			ID:        "act_tkt_" + tk.ID,
			Kind:      "contact",
			Tone:      map[bool]string{true: "warning", false: "success"}[tk.Status == "open"],
			Title:     fmt.Sprintf("联系留言 · %s（%s）", tk.Subject, tk.AuthorName),
			Subtitle:  tk.ContactWay,
			Surface:   tk.ClientSurface,
			CreatedAt: tk.CreatedAt,
		})
	}

	publishedAnns := 0
	latestAnnVer := 0
	var latestAnn *AnnouncementPost
	for _, a := range s.state.Announcements {
		if a == nil {
			continue
		}
		if a.Published {
			publishedAnns++
			if a.Version > latestAnnVer {
				latestAnnVer = a.Version
				cp := *a
				latestAnn = &cp
			}
		}
	}
	s.mu.RUnlock()

	openBugs := 0
	inProgressBugs := 0
	fixedBugs := 0
	var bugFeed []ActivityFeedItem
	for _, b := range ext.AllBugReports {
		if b == nil {
			continue
		}
		switch b.Status {
		case "fixed", "closed":
			fixedBugs++
		case "in_progress":
			inProgressBugs++
		default:
			openBugs++
		}
		bugFeed = append(bugFeed, ActivityFeedItem{
			ID:        "act_bug_" + b.ID,
			Kind:      "bug",
			Tone:      map[bool]string{true: "danger", false: "success"}[b.Status == "open"],
			Title:     fmt.Sprintf("Bug 反馈 · %s", b.Title),
			Subtitle:  fmt.Sprintf("%s · %s · 提交人：%s", b.Module, b.StatusLabel, b.AuthorName),
			Surface:   b.ClientSurface,
			CreatedAt: b.CreatedAt,
		})
	}

	// Build prioritized Maintenance Radar across ALL subsystems!
	var maint []MaintenanceItem

	// Check 1: Waiting Real-Time Support Messages
	if waitingSupport > 0 {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_support_waiting",
			Category:    "user_inbox",
			Severity:    SeverityUrgent,
			Title:       fmt.Sprintf("有 %d 位用户正在「实时沟通台」等待站长回复", waitingSupport),
			Detail:      "来自官网或桌面客户端的实时咨询消息尚未回复，及时响应可显著提升付费转化与留存。",
			MetricBadge: fmt.Sprintf("%d 会话待回", waitingSupport),
			TargetTab:   "support",
			ActionLabel: "立即前往回复",
		})
	} else {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_support_ok",
			Category:    "user_inbox",
			Severity:    SeverityHealthy,
			Title:       "实时用户沟通台零积压",
			Detail:      fmt.Sprintf("当前活跃会话 %d 个，在线用户 %d 人，全部咨询已及时响应。", activeSupport, len(onlineSessions)),
			MetricBadge: "0 待办",
			TargetTab:   "support",
			ActionLabel: "进入沟通台",
		})
	}

	// Check 2: Open Bug Reports
	if openBugs > 0 || inProgressBugs > 0 {
		sev := SeverityWarning
		if openBugs > 0 {
			sev = SeverityUrgent
		}
		maint = append(maint, MaintenanceItem{
			ID:          "maint_bugs_pending",
			Category:    "user_inbox",
			Severity:    sev,
			Title:       fmt.Sprintf("有 %d 条待处理、%d 条处理中的 Bug 反馈需跟进", openBugs, inProgressBugs),
			Detail:      "用户已上传复现步骤与现场诊断摘要，处理后发送回执将自动推送通知至用户客户端与网页。",
			MetricBadge: fmt.Sprintf("%d 待修复", openBugs+inProgressBugs),
			TargetTab:   "bugs",
			ActionLabel: "处理 Bug 反馈",
		})
	} else {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_bugs_ok",
			Category:    "user_inbox",
			Severity:    SeverityHealthy,
			Title:       "Bug 反馈工单已全部清零",
			Detail:      fmt.Sprintf("累计已修复归档 %d 条问题反馈。", fixedBugs),
			MetricBadge: "全部已办结",
			TargetTab:   "bugs",
			ActionLabel: "查看历史反馈",
		})
	}

	// Check 3: Pending Contact Us Inquiries
	if openTickets > 0 {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_contact_pending",
			Category:    "user_inbox",
			Severity:    SeverityWarning,
			Title:       fmt.Sprintf("收到 %d 条「联系我们 / 商务合作」新留言待跟进", openTickets),
			Detail:      "请查看用户留下的微信号、手机号或邮箱并填写处理回复。",
			MetricBadge: fmt.Sprintf("%d 条未结", openTickets),
			TargetTab:   "contact",
			ActionLabel: "查看留言工单",
		})
	}

	// Check 4: Payment Sandbox & Channel Readiness
	if ext.RuntimeMode == "server" && ext.PaymentSandboxEnabled {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_pay_sandbox_on",
			Category:    "payment_billing",
			Severity:    SeverityUrgent,
			Title:       "云端服务模式当前开启了「沙盒测试支付」，正式运营请立即关闭",
			Detail:      "开启沙盒测试时允许模拟回调入账，正式对外收费前请务必在支付渠道配置页关闭沙盒开关。",
			MetricBadge: "高危开关开启",
			TargetTab:   "payments",
			ActionLabel: "关闭支付沙盒",
		})
	}
	if len(ext.ConfiguredPayProviders) == 0 {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_pay_unconfigured",
			Category:    "payment_billing",
			Severity:    SeverityWarning,
			Title:       "尚未启用任何真实收款渠道（微信 / 支付宝 / 易支付 / 虎皮椒 / 支付FM）",
			Detail:      "配置至少 1 个商户收款密钥后，官网与客户端收银台将自动开放扫码充值。",
			MetricBadge: fmt.Sprintf("0 / %d 已启用", ext.TotalPayProviders),
			TargetTab:   "payments",
			ActionLabel: "配置收款渠道",
		})
	} else {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_pay_ready",
			Category:    "payment_billing",
			Severity:    SeverityHealthy,
			Title:       fmt.Sprintf("已启用 %d 个真实支付收款渠道", len(ext.ConfiguredPayProviders)),
			Detail:      "已就绪渠道：" + strings.Join(ext.ConfiguredPayProviders, "、"),
			MetricBadge: "收银台正常",
			TargetTab:   "payments",
			ActionLabel: "对账与管理",
		})
	}

	// Check 5: Contact Profile Default Placeholder Check
	if strings.Contains(contactProf.SupportEmail, ".example") || strings.TrimSpace(contactProf.SupportWeChat) == "" {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_contact_placeholder",
			Category:    "website_auth",
			Severity:    SeverityWarning,
			Title:       "「联系我们」对外客服邮箱或微信号仍为示例值，建议替换为真实联系方式",
			Detail:      "修改后将实时同步至官网「联系我们」板块与桌面客户端客服名片。",
			MetricBadge: "待完善名片",
			TargetTab:   "contact",
			ActionLabel: "修改联系信息",
		})
	}

	// Check 6: OAuth Readiness & DevMock Check
	if ext.RuntimeMode == "server" && ext.WeChatDevMock {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_wx_devmock",
			Category:    "website_auth",
			Severity:    SeverityUrgent,
			Title:       "微信扫码登录仍开启「测试模拟扫码 (DevMock)」，生产环境请关闭",
			Detail:      "请在第三方登录页填入真实微信开放平台 AppID/AppSecret 并关闭测试模拟。",
			MetricBadge: "模拟扫码开启",
			TargetTab:   "payments",
			ActionLabel: "检查登录配置",
		})
	} else if !ext.WeChatOAuthReady && !ext.GoogleOAuthReady {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_oauth_optional",
			Category:    "website_auth",
			Severity:    SeverityWarning,
			Title:       "微信扫码与 Google 邮箱一键登录尚未配置密钥",
			Detail:      "账号密码注册登录正常可用；配置微信或 Google OAuth 后可进一步降低新用户注册门槛。",
			MetricBadge: "可选增强",
			TargetTab:   "payments",
			ActionLabel: "配置快捷登录",
		})
	}

	// Check 7: Software Installer Release & SHA-256 Check
	if strings.TrimSpace(ext.LatestReleaseSHA256) == "" {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_release_missing",
			Category:    "release_ops",
			Severity:    SeverityWarning,
			Title:       "尚未上传托管正式版安装包（Setup.exe），桌面端自更新源待挂载",
			Detail:      "上传新版安装包后将自动计算 SHA-256 防篡改指纹，供官网下载与客户端一键自更新使用。",
			MetricBadge: "未托管安装包",
			TargetTab:   "website",
			ActionLabel: "上传安装包",
		})
	} else {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_release_ok",
			Category:    "release_ops",
			Severity:    SeverityHealthy,
			Title:       fmt.Sprintf("正式版安装包 v%s 在线分发与 SHA-256 校验正常", ext.LatestReleaseVersion),
			Detail:      fmt.Sprintf("文件：%s · 累计下载 %d 次（今日 %d 次）", ext.LatestReleaseFileName, ext.TotalDownloads, ext.TodayDownloads),
			MetricBadge: "v" + ext.LatestReleaseVersion,
			TargetTab:   "website",
			ActionLabel: "版本与下载管理",
		})
	}

	// Check 8: Announcement Freshness
	if latestAnn == nil {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_ann_empty",
			Category:    "website_auth",
			Severity:    SeverityWarning,
			Title:       "当前没有已发布的全端系统公告",
			Detail:      "前往「公告撰写与发布」书写版本动态、维护通知或充值活动，一键同步官网与客户端。",
			MetricBadge: "暂无公告",
			TargetTab:   "announcements",
			ActionLabel: "去写公告",
		})
	} else if now.Sub(latestAnn.UpdatedAt) > 30*24*time.Hour {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_ann_stale",
			Category:    "website_auth",
			Severity:    SeverityWarning,
			Title:       "距离上一次发布全端公告已超过 30 天，建议更新近期产品动态",
			Detail:      fmt.Sprintf("当前公告：「%s」（v%d）", latestAnn.Title, latestAnn.Version),
			MetricBadge: fmt.Sprintf("v%d", latestAnn.Version),
			TargetTab:   "announcements",
			ActionLabel: "撰写新公告",
		})
	} else {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_ann_ok",
			Category:    "website_auth",
			Severity:    SeverityHealthy,
			Title:       fmt.Sprintf("全端系统公告已生效：「%s」", latestAnn.Title),
			Detail:      fmt.Sprintf("版本 v%d · 官网横幅：%v · 客户端弹窗：%v", latestAnn.Version, latestAnn.ShowOnWebsite, latestAnn.PopupOnBoot),
			MetricBadge: fmt.Sprintf("v%d 生效中", latestAnn.Version),
			TargetTab:   "announcements",
			ActionLabel: "编辑或发新公告",
		})
	}

	// Check 9: Risk Control, Frozen Devices & Bot Suspects
	if ext.FlaggedBotIPs > 0 || ext.FlaggedBotUsers > 0 || ext.FrozenMachines > 0 {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_security_flags",
			Category:    "security_risk",
			Severity:    SeverityWarning,
			Title:       fmt.Sprintf("安全风控巡检：%d 个风险 IP、%d 个疑似机器人账号、%d 台冻结设备", ext.FlaggedBotIPs, ext.FlaggedBotUsers, ext.FrozenMachines),
			Detail:      "建议定期复核异常登录审计日志、反机器人黑名单与一机一码设备状态。",
			MetricBadge: "需安全复核",
			TargetTab:   "users",
			ActionLabel: "查看风控与设备",
		})
	}

	// Check 10: AI Yingce Channels & Database Fallback
	if ext.DBFallbackActive {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_db_fallback",
			Category:    "ai_infra",
			Severity:    SeverityUrgent,
			Title:       "外部 SQL 数据库连接异常，当前已自动降级为本地安全文件存储",
			Detail:      cleanStr(ext.DBFallbackReason, "请检查 HUAHUA_DB_DSN 数据库连接串与网络连通性。"),
			MetricBadge: "存储降级保护",
			TargetTab:   "website",
			ActionLabel: "检查基础设施",
		})
	}
	if ext.YingceEnabledChannels == 0 {
		maint = append(maint, MaintenanceItem{
			ID:          "maint_yingce_channels",
			Category:    "ai_infra",
			Severity:    SeverityWarning,
			Title:       fmt.Sprintf("已加载 %d 个多模态模型插件，尚未配置系统公共算力 API 渠道", ext.YingceTotalPlugins),
			Detail:      "如需为团队或会员提供开箱即用的云端生图/生视频算力，可在模型渠道中配置系统密钥。",
			MetricBadge: fmt.Sprintf("%d 插件就绪", ext.YingceTotalPlugins),
			TargetTab:   "entitlements",
			ActionLabel: "查看能力矩阵",
		})
	}

	severityRank := map[string]int{
		SeverityUrgent:  0,
		SeverityWarning: 1,
		SeverityHealthy: 2,
	}
	sort.SliceStable(maint, func(i, j int) bool {
		return severityRank[maint[i].Severity] < severityRank[maint[j].Severity]
	})

	urgentCount := 0
	warnCount := 0
	for _, m := range maint {
		if m.Severity == SeverityUrgent {
			urgentCount++
		} else if m.Severity == SeverityWarning {
			warnCount++
		}
	}

	// Merge Recent Activities
	allFeed := make([]ActivityFeedItem, 0, len(ext.ExternalActivities)+len(supportFeed)+len(ticketFeed)+len(bugFeed))
	allFeed = append(allFeed, ext.ExternalActivities...)
	allFeed = append(allFeed, supportFeed...)
	allFeed = append(allFeed, ticketFeed...)
	allFeed = append(allFeed, bugFeed...)
	sort.Slice(allFeed, func(i, j int) bool {
		return allFeed[i].CreatedAt.After(allFeed[j].CreatedAt)
	})
	if len(allFeed) > 25 {
		allFeed = allFeed[:25]
	}

	annSummary := ext.PortalAnnouncement
	if latestAnn != nil && latestAnn.Title != "" {
		annSummary = latestAnn.Title + " — " + latestAnn.MarqueeText
	}

	loginsBySurface := ext.LoginsBySurface
	if loginsBySurface == nil {
		loginsBySurface = map[string]int{}
	}
	tierCounts := ext.TierCounts
	if tierCounts == nil {
		tierCounts = map[string]int{}
	}

	return WebmasterDashboard{
		GeneratedAt: now,
		Runtime: RuntimeHealthSummary{
			Mode:          ext.RuntimeMode,
			Version:       ext.ServerVersion,
			UptimeSeconds: int64(now.Sub(s.startedAt).Seconds()),
			Goroutines:    runtime.NumGoroutine(),
			MemoryAllocMB: allocMB,
			DataDir:       ext.DataDir,
		},
		KPIs: DashboardKPIs{
			TotalUsers:              ext.TotalUsers,
			ActiveUsers:             ext.ActiveUsers,
			DisabledUsers:           ext.DisabledUsers,
			WeChatBoundUsers:        ext.WeChatBoundUsers,
			GoogleBoundUsers:        ext.GoogleBoundUsers,
			PhoneVerifiedUsers:      ext.PhoneVerified,
			TodayLogins:             ext.TodayLogins,
			TotalLogins:             ext.TotalLogins,
			FailedLogins:            ext.FailedLogins,
			LoginsBySurface:         loginsBySurface,
			TotalOrders:             ext.TotalOrders,
			PaidOrders:              ext.PaidOrders,
			PendingOrders:           ext.PendingOrders,
			TotalRevenueYuan:        ext.TotalRevenueYuan,
			TodayRevenueYuan:        ext.TodayRevenueYuan,
			WebsiteOrders:           ext.WebsiteOrders,
			DesktopOrders:           ext.DesktopOrders,
			TotalGrantedBonusYuan:   ext.TotalGrantedBonusYuan,
			TierCounts:              tierCounts,
			TotalMachines:           ext.TotalMachines,
			FrozenMachines:          ext.FrozenMachines,
			TotalLicenses:           ext.TotalLicenses,
			ActivatedLicenses:       ext.ActivatedLicenses,
			TotalTools:              ext.TotalTools,
			FreeForeverTools:        ext.FreeForeverTools,
			TrialTools:              ext.TrialTools,
			PaidOnlyTools:           ext.PaidOnlyTools,
			StandaloneTools:         ext.StandaloneTools,
			LatestReleaseVersion:    ext.LatestReleaseVersion,
			TotalDownloads:          ext.TotalDownloads,
			TodayDownloads:          ext.TodayDownloads,
			YingceTotalPlugins:      ext.YingceTotalPlugins,
			YingceEnabledChannels:   ext.YingceEnabledChannels,
			SkillCount:              ext.SkillCount,
			CollabRoomCount:         ext.CollabRoomCount,
			OpenBugs:                openBugs,
			InProgressBugs:          inProgressBugs,
			FixedBugs:               fixedBugs,
			TotalBugs:               len(ext.AllBugReports),
			WaitingSupportSessions:  waitingSupport,
			ActiveSupportSessions:   activeSupport,
			OnlineSupportUsers:      len(onlineSessions),
			AdminOnlineCount:        adminOnlineCount,
			OpenContactTickets:      openTickets,
			TotalContactTickets:     totalTickets,
			PublishedAnnouncements:  publishedAnns,
			CurrentAnnouncementVer:  latestAnnVer,
			UrgentMaintenanceCount:  urgentCount,
			WarningMaintenanceCount: warnCount,
		},
		Website: WebsiteInfoSummary{
			SiteName:               ext.SiteName,
			Subtitle:               ext.Subtitle,
			Announcement:           annSummary,
			RegionTag:              ext.RegionTag,
			PublicURL:              ext.PublicURL,
			DownloadWinURL:         ext.DownloadWinURL,
			DownloadMacURL:         ext.DownloadMacURL,
			LatestReleaseVersion:   ext.LatestReleaseVersion,
			LatestReleaseFileName:  ext.LatestReleaseFileName,
			LatestReleaseSHA256:    ext.LatestReleaseSHA256,
			SupportContact:         cleanStr(contactProf.SupportEmail, ext.PortalSupportContact),
			SupportWeChat:          contactProf.SupportWeChat,
			OfficialQQGroup:        contactProf.OfficialQQGroup,
			WorkingHours:           contactProf.WorkingHours,
			AllowFreeRegister:      ext.AllowFreeRegister,
			RequireWeChatPhoneBind: ext.RequireWeChatPhoneBind,
			RequireLoginToDownload: ext.RequireLoginToDownload,
			PaymentSandboxEnabled:  ext.PaymentSandboxEnabled,
			ConfiguredPayProviders: ext.ConfiguredPayProviders,
			TotalPayProviders:      ext.TotalPayProviders,
			WeChatOAuthReady:       ext.WeChatOAuthReady,
			WeChatDevMock:          ext.WeChatDevMock,
			GoogleOAuthReady:       ext.GoogleOAuthReady,
			AntiBotEnabled:         ext.AntiBotEnabled,
			AntiBotProvider:        ext.AntiBotProvider,
			DBDriver:               ext.DBDriver,
			DBFallbackActive:       ext.DBFallbackActive,
		},
		MaintenanceItems: maint,
		RecentActivities: allFeed,
	}
}
