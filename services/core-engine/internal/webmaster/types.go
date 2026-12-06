package webmaster

import (
	"net/http"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
)

const (
	SurfaceWebsite      = "website"
	SurfaceDesktopApp   = "desktop_app"
	SurfaceWorkspaceWeb = "workspace_web"

	SeverityUrgent  = "urgent"
	SeverityWarning = "warning"
	SeverityHealthy = "healthy"
)

// ContactProfile stores public-facing "Contact Us" details, live support greeting, quick FAQ chips, and webmaster canned replies.
type ContactProfile struct {
	BrandTitle         string    `json:"brandTitle"`
	WelcomeText        string    `json:"welcomeText"`
	SupportWeChat      string    `json:"supportWeChat"`
	SupportWeChatNote  string    `json:"supportWeChatNote"`
	WeChatQRURL        string    `json:"wechatQrUrl"`
	OfficialQQGroup    string    `json:"officialQqGroup"`
	SupportEmail       string    `json:"supportEmail"`
	BusinessEmail      string    `json:"businessEmail"`
	Hotline            string    `json:"hotline"`
	WorkingHours       string    `json:"workingHours"`
	CommunityURL       string    `json:"communityUrl"`
	CompanyName        string    `json:"companyName"`
	ICPNumber          string    `json:"icpNumber"`
	AutoWelcomeMessage string    `json:"autoWelcomeMessage"`
	QuickQuestions     []string  `json:"quickQuestions"`
	CannedReplies      []string  `json:"cannedReplies,omitempty"`
	UpdatedBy          string    `json:"updatedBy,omitempty"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// PublicContactView strips internal-only CannedReplies when returned to public/visitor clients.
type PublicContactView struct {
	BrandTitle         string    `json:"brandTitle"`
	WelcomeText        string    `json:"welcomeText"`
	SupportWeChat      string    `json:"supportWeChat"`
	SupportWeChatNote  string    `json:"supportWeChatNote"`
	WeChatQRURL        string    `json:"wechatQrUrl"`
	OfficialQQGroup    string    `json:"officialQqGroup"`
	SupportEmail       string    `json:"supportEmail"`
	BusinessEmail      string    `json:"businessEmail"`
	Hotline            string    `json:"hotline"`
	WorkingHours       string    `json:"workingHours"`
	CommunityURL       string    `json:"communityUrl"`
	CompanyName        string    `json:"companyName"`
	ICPNumber          string    `json:"icpNumber"`
	AutoWelcomeMessage string    `json:"autoWelcomeMessage"`
	QuickQuestions     []string  `json:"quickQuestions"`
	AdminOnline        bool      `json:"adminOnline"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// ContactTicket models a user-submitted "Contact Us / Business Cooperation / Leave a Message" inquiry.
type ContactTicket struct {
	ID            string     `json:"id"`
	VisitorID     string     `json:"visitorId,omitempty"`
	UserID        string     `json:"userId,omitempty"`
	Username      string     `json:"username,omitempty"`
	AuthorName    string     `json:"authorName"`
	Category      string     `json:"category"` // support | business | billing | custom | other
	ContactWay    string     `json:"contactWay"`
	Subject       string     `json:"subject"`
	Content       string     `json:"content"`
	ClientSurface string     `json:"clientSurface"` // website | desktop_app | workspace_web
	IP            string     `json:"ip,omitempty"`
	Status        string     `json:"status"` // open | in_progress | resolved
	AdminReply    string     `json:"adminReply,omitempty"`
	RepliedBy     string     `json:"repliedBy,omitempty"`
	RepliedAt     *time.Time `json:"repliedAt,omitempty"`
	UserUnread    bool       `json:"userUnread"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type SubmitContactTicketInput struct {
	AuthorName    string `json:"authorName"`
	Category      string `json:"category"`
	ContactWay    string `json:"contactWay"`
	Subject       string `json:"subject"`
	Content       string `json:"content"`
	ClientSurface string `json:"clientSurface"`
}

type ReplyContactTicketInput struct {
	TicketID string `json:"ticketId"`
	Status   string `json:"status"` // in_progress | resolved
	Reply    string `json:"reply"`
}

// AnnouncementPost represents a rich cross-surface announcement authored by the webmaster.
type AnnouncementPost struct {
	ID            string    `json:"id"`
	Version       int       `json:"version"`
	Title         string    `json:"title"`
	MarqueeText   string    `json:"marqueeText"`
	Content       string    `json:"content"`
	Category      string    `json:"category"` // version | notice | promo | maintenance
	Level         string    `json:"level"`    // info | important | urgent
	PopupOnBoot   bool      `json:"popupOnBoot"`
	ShowOnWebsite bool      `json:"showOnWebsite"`
	Pinned        bool      `json:"pinned"`
	Published     bool      `json:"published"`
	ActionLabel   string    `json:"actionLabel,omitempty"`
	ActionURL     string    `json:"actionUrl,omitempty"`
	Author        string    `json:"author"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type PublishAnnouncementInput struct {
	ID            string `json:"id,omitempty"`
	Title         string `json:"title"`
	MarqueeText   string `json:"marqueeText"`
	Content       string `json:"content"`
	Category      string `json:"category"`
	Level         string `json:"level"`
	PopupOnBoot   *bool  `json:"popupOnBoot"`
	ShowOnWebsite *bool  `json:"showOnWebsite"`
	Pinned        *bool  `json:"pinned"`
	Published     *bool  `json:"published"`
	ActionLabel   string `json:"actionLabel"`
	ActionURL     string `json:"actionUrl"`
}

// SupportSession models a real-time 1:1 live chat conversation between a user/visitor and the webmaster.
type SupportSession struct {
	ID                 string    `json:"id"`
	OwnerKey           string    `json:"ownerKey,omitempty"` // "u:<userID>" or "v:<visitorID>"
	UserID             string    `json:"userId,omitempty"`
	VisitorID          string    `json:"visitorId,omitempty"`
	Username           string    `json:"username,omitempty"`
	DisplayName        string    `json:"displayName"`
	AvatarURL          string    `json:"avatarUrl,omitempty"`
	ContactHint        string    `json:"contactHint,omitempty"`
	MembershipTier     string    `json:"membershipTier,omitempty"`
	ClientSurface      string    `json:"clientSurface"` // website | desktop_app | workspace_web
	MachineID          string    `json:"machineId,omitempty"`
	AppVersion         string    `json:"appVersion,omitempty"`
	LastIP             string    `json:"lastIp,omitempty"`
	SubjectTag         string    `json:"subjectTag,omitempty"`
	Status             string    `json:"status"` // open | waiting_admin | replied | resolved
	UnreadForAdmin     int       `json:"unreadForAdmin"`
	UnreadForUser      int       `json:"unreadForUser"`
	UserOnline         bool      `json:"userOnline"`
	LastMessagePreview string    `json:"lastMessagePreview"`
	LastMessageAt      time.Time `json:"lastMessageAt"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// SupportMessage represents a single message in a live support session.
type SupportMessage struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"sessionId"`
	SenderRole string    `json:"senderRole"` // user | admin | system
	SenderID   string    `json:"senderId,omitempty"`
	SenderName string    `json:"senderName"`
	Content    string    `json:"content"`
	ImageURL   string    `json:"imageUrl,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// SupportMediaMeta tracks uploaded screenshots inside live support chat.
type SupportMediaMeta struct {
	FileID       string    `json:"fileId"`
	OwnerKey     string    `json:"ownerKey"`
	OriginalName string    `json:"originalName"`
	ContentType  string    `json:"contentType"`
	SizeBytes    int64     `json:"sizeBytes"`
	URL          string    `json:"url"`
	CreatedAt    time.Time `json:"createdAt"`
}

// MaintenanceItem identifies an actionable maintenance check across all subsystems.
type MaintenanceItem struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // user_inbox | payment_billing | website_auth | release_ops | security_risk | ai_infra
	Severity    string `json:"severity"` // urgent | warning | healthy
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	MetricBadge string `json:"metricBadge,omitempty"`
	TargetTab   string `json:"targetTab"`
	ActionLabel string `json:"actionLabel"`
}

// ActivityFeedItem represents a unified cross-module live event for the webmaster feed.
type ActivityFeedItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // login | order | download | bug | support | contact | announcement
	Tone      string    `json:"tone"` // info | success | warning | danger | accent
	Title     string    `json:"title"`
	Subtitle  string    `json:"subtitle,omitempty"`
	Surface   string    `json:"surface,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ExternalTelemetry is collected on-demand from all core-engine subsystems to build the live dashboard.
type ExternalTelemetry struct {
	RuntimeMode   string
	ServerVersion string
	DataDir       string
	PublicURL     string

	// Users & Auth
	TotalUsers        int
	ActiveUsers       int
	DisabledUsers     int
	WeChatBoundUsers  int
	GoogleBoundUsers  int
	PhoneVerified     int
	TodayLogins       int
	TotalLogins       int
	FailedLogins      int
	BotSuspectLogins  int
	LoginsBySurface   map[string]int
	BannedUsers       int
	FlaggedBotUsers   int
	FlaggedBotIPs     int
	ForceHumanUsers   int

	// Revenue, Membership & Payment
	TotalOrders             int
	PaidOrders              int
	PendingOrders           int
	TotalRevenueYuan        float64
	TodayRevenueYuan        float64
	WebsiteOrders           int
	DesktopOrders           int
	TotalGrantedBonusYuan   float64
	TierCounts              map[string]int
	ConfiguredPayProviders  []string
	TotalPayProviders       int
	PaymentSandboxEnabled   bool

	// Devices, Licenses & 45-Tool Entitlements
	TotalMachines      int
	FrozenMachines     int
	TotalLicenses      int
	ActivatedLicenses  int
	TotalTools         int
	FreeForeverTools   int
	TrialTools         int
	PaidOnlyTools      int
	StandaloneTools    int

	// Releases, AI Channels, Skills & DramaIntel
	LatestReleaseVersion   string
	LatestReleaseFileName  string
	LatestReleaseSHA256    string
	TotalReleases          int
	TotalDownloads         int64
	TodayDownloads         int64
	RequireLoginToDownload bool
	YingceTotalPlugins     int
	YingceSystemChannels   int
	YingceEnabledChannels  int
	SkillCount             int
	CollabRoomCount        int
	DramaSchedulerRunning  bool

	// Website & Portal Config
	SiteName               string
	Subtitle               string
	PortalAnnouncement     string
	RegionTag              string
	DownloadWinURL         string
	DownloadMacURL         string
	PortalSupportContact   string
	AllowFreeRegister      bool
	RequireWeChatPhoneBind bool
	WeChatOAuthReady       bool
	WeChatDevMock          bool
	GoogleOAuthReady       bool
	AntiBotEnabled         bool
	AntiBotProvider        string
	AntiBotBlockedCount    int
	DBDriver               string
	DBFallbackActive       bool
	DBFallbackReason       string

	// External Recent Activities & Studio Bugs
	ExternalActivities []ActivityFeedItem
	AllBugReports      []*studio.BugReport
}

type DashboardKPIs struct {
	TotalUsers            int            `json:"totalUsers"`
	ActiveUsers           int            `json:"activeUsers"`
	DisabledUsers         int            `json:"disabledUsers"`
	WeChatBoundUsers      int            `json:"wechatBoundUsers"`
	GoogleBoundUsers      int            `json:"googleBoundUsers"`
	PhoneVerifiedUsers    int            `json:"phoneVerifiedUsers"`
	TodayLogins           int            `json:"todayLogins"`
	TotalLogins           int            `json:"totalLogins"`
	FailedLogins          int            `json:"failedLogins"`
	LoginsBySurface       map[string]int `json:"loginsBySurface"`
	TotalOrders           int            `json:"totalOrders"`
	PaidOrders            int            `json:"paidOrders"`
	PendingOrders         int            `json:"pendingOrders"`
	TotalRevenueYuan      float64        `json:"totalRevenueYuan"`
	TodayRevenueYuan      float64        `json:"todayRevenueYuan"`
	WebsiteOrders         int            `json:"websiteOrders"`
	DesktopOrders         int            `json:"desktopOrders"`
	TotalGrantedBonusYuan float64        `json:"totalGrantedBonusYuan"`
	TierCounts            map[string]int `json:"tierCounts"`
	TotalMachines         int            `json:"totalMachines"`
	FrozenMachines        int            `json:"frozenMachines"`
	TotalLicenses         int            `json:"totalLicenses"`
	ActivatedLicenses     int            `json:"activatedLicenses"`
	TotalTools            int            `json:"totalTools"`
	FreeForeverTools      int            `json:"freeForeverTools"`
	TrialTools            int            `json:"trialTools"`
	PaidOnlyTools         int            `json:"paidOnlyTools"`
	StandaloneTools       int            `json:"standaloneTools"`
	LatestReleaseVersion  string         `json:"latestReleaseVersion"`
	TotalDownloads        int64          `json:"totalDownloads"`
	TodayDownloads        int64          `json:"todayDownloads"`
	YingceTotalPlugins    int            `json:"yingceTotalPlugins"`
	YingceEnabledChannels int            `json:"yingceEnabledChannels"`
	SkillCount            int            `json:"skillCount"`
	CollabRoomCount       int            `json:"collabRoomCount"`

	// Live Webmaster Inbox Counters
	OpenBugs                int `json:"openBugs"`
	InProgressBugs          int `json:"inProgressBugs"`
	FixedBugs               int `json:"fixedBugs"`
	TotalBugs               int `json:"totalBugs"`
	WaitingSupportSessions  int `json:"waitingSupportSessions"`
	ActiveSupportSessions   int `json:"activeSupportSessions"`
	OnlineSupportUsers      int `json:"onlineSupportUsers"`
	AdminOnlineCount        int `json:"adminOnlineCount"`
	OpenContactTickets      int `json:"openContactTickets"`
	TotalContactTickets     int `json:"totalContactTickets"`
	PublishedAnnouncements  int `json:"publishedAnnouncements"`
	CurrentAnnouncementVer  int `json:"currentAnnouncementVer"`
	UrgentMaintenanceCount  int `json:"urgentMaintenanceCount"`
	WarningMaintenanceCount int `json:"warningMaintenanceCount"`
}

type WebsiteInfoSummary struct {
	SiteName               string   `json:"siteName"`
	Subtitle               string   `json:"subtitle"`
	Announcement           string   `json:"announcement"`
	RegionTag              string   `json:"regionTag"`
	PublicURL              string   `json:"publicUrl"`
	DownloadWinURL         string   `json:"downloadWinUrl"`
	DownloadMacURL         string   `json:"downloadMacUrl"`
	LatestReleaseVersion   string   `json:"latestReleaseVersion"`
	LatestReleaseFileName  string   `json:"latestReleaseFileName"`
	LatestReleaseSHA256    string   `json:"latestReleaseSha256"`
	SupportContact         string   `json:"supportContact"`
	SupportWeChat          string   `json:"supportWeChat"`
	OfficialQQGroup        string   `json:"officialQqGroup"`
	WorkingHours           string   `json:"workingHours"`
	AllowFreeRegister      bool     `json:"allowFreeRegister"`
	RequireWeChatPhoneBind bool     `json:"requireWeChatPhoneBind"`
	RequireLoginToDownload bool     `json:"requireLoginToDownload"`
	PaymentSandboxEnabled  bool     `json:"paymentSandboxEnabled"`
	ConfiguredPayProviders []string `json:"configuredPayProviders"`
	TotalPayProviders      int      `json:"totalPayProviders"`
	WeChatOAuthReady       bool     `json:"wechatOAuthReady"`
	WeChatDevMock          bool     `json:"wechatDevMock"`
	GoogleOAuthReady       bool     `json:"googleOAuthReady"`
	AntiBotEnabled         bool     `json:"antiBotEnabled"`
	AntiBotProvider        string   `json:"antiBotProvider"`
	DBDriver               string   `json:"dbDriver"`
	DBFallbackActive       bool     `json:"dbFallbackActive"`
}

type RuntimeHealthSummary struct {
	Mode          string  `json:"mode"`
	Version       string  `json:"version"`
	UptimeSeconds int64   `json:"uptimeSeconds"`
	Goroutines    int     `json:"goroutines"`
	MemoryAllocMB float64 `json:"memoryAllocMb"`
	DataDir       string  `json:"dataDir"`
}

type WebmasterDashboard struct {
	GeneratedAt      time.Time            `json:"generatedAt"`
	Runtime          RuntimeHealthSummary `json:"runtime"`
	KPIs             DashboardKPIs        `json:"kpis"`
	Website          WebsiteInfoSummary   `json:"website"`
	MaintenanceItems []MaintenanceItem    `json:"maintenanceItems"`
	RecentActivities []ActivityFeedItem   `json:"recentActivities"`
}

// RouteOptions injects auth callbacks and live subsystem hooks from main.go.
type RouteOptions struct {
	Mode              string
	RequireAdmin      func(w http.ResponseWriter, r *http.Request) (userID, username string, ok bool)
	OptionalAuth      func(r *http.Request) (userID, username, role string, loggedIn bool)
	ResolveUserDetail func(userID string) (displayName, avatarURL, tierName string)
	TelemetryProvider func() ExternalTelemetry
	Studio            *studio.Service
	OnSyncSiteAnn     func(marqueeOrContent string)
}
