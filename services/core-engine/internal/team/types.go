package team

import (
	"context"
	"errors"
	"time"
)

const (
	HeaderTeamMemberID  = "X-Huahua-Team-Member-Id"
	HeaderTeamSeatToken = "X-Huahua-Team-Seat-Token"
	HeaderMachineID     = "X-Huahua-Machine-Id"
	HeaderWorkspaceMode = "X-Huahua-Workspace-Mode"
)

const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"

	MemberStatusActive   = "active"
	MemberStatusDisabled = "disabled"

	EntryTypeSpend  = "spend"
	EntryTypeTopup  = "topup"
	EntryTypeRefund = "refund"
	EntryTypeAdjust = "adjust"
)

var (
	ErrTeamNotFound     = errors.New("当前账号尚未开通团队模式")
	ErrTeamDisabled     = errors.New("团队模式已关闭")
	ErrMemberNotFound   = errors.New("团队成员席位不存在")
	ErrMemberDisabled   = errors.New("该成员席位已停用")
	ErrInvalidPIN       = errors.New("席位 PIN 码错误，请重新输入")
	ErrSeatLimitReached = errors.New("团队成员或同时在线设备数已达席位上限")
	ErrInviteNotFound   = errors.New("邀请码无效或对应团队未开启")
	ErrForbiddenAction  = errors.New("无权执行该团队管理操作")
)

type operatorCtxKey struct{}

// OperatorInfo identifies the verified operating team seat attached to a request context.
type OperatorInfo struct {
	TeamID      string `json:"teamId"`
	OwnerUserID string `json:"ownerUserId"`
	MemberID    string `json:"memberId"`
	MemberName  string `json:"memberName"`
	SeatCode    string `json:"seatCode"`
	Role        string `json:"role"`
	MachineID   string `json:"machineId"`
	Verified    bool   `json:"verified"`
}

// WithOperator binds an operating team member onto ctx for downstream spend attribution.
func WithOperator(ctx context.Context, op OperatorInfo) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, operatorCtxKey{}, op)
}

// OperatorFromContext retrieves the operating team seat from ctx if present.
func OperatorFromContext(ctx context.Context) (OperatorInfo, bool) {
	if ctx == nil {
		return OperatorInfo{}, false
	}
	op, ok := ctx.Value(operatorCtxKey{}).(OperatorInfo)
	if !ok || op.TeamID == "" {
		return OperatorInfo{}, false
	}
	return op, true
}

// Config configures the SQLite-backed Team Service.
type Config struct {
	DataDir string
	DBPath  string // Optional explicit path (also overridable via HUAHUA_TEAM_DB_PATH)
	Now     func() time.Time
}

// Team represents a shared Huahua account workspace persisted in SQLite `teams`.
type Team struct {
	ID               string `json:"id"`
	OwnerUserID      string `json:"ownerUserId"`
	Name             string `json:"name"`
	InviteCode       string `json:"inviteCode"`
	Enabled          bool   `json:"enabled"`
	MaxSeats         int    `json:"maxSeats"`
	PointsPerYuan    int64  `json:"pointsPerYuan"`
	MonthlyBudgetFen int64  `json:"monthlyBudgetFen"`
	ShareDramas      bool   `json:"shareDramas"`
	ShareAudio       bool   `json:"shareAudio"`
	ShareSkills      bool   `json:"shareSkills"`
	ShareCanvas      bool   `json:"shareCanvas"`
	ShareScripts     bool   `json:"shareScripts"`
	CreatedAt        string `json:"createdAt"`
	UpdatedAt        string `json:"updatedAt"`
}

// TeamMember represents one named seat inside `team_members`.
type TeamMember struct {
	ID               string  `json:"id"`
	TeamID           string  `json:"teamId"`
	DisplayName      string  `json:"displayName"`
	Role             string  `json:"role"`
	SeatCode         string  `json:"seatCode"`
	HasPIN           bool    `json:"hasPin"`
	BoundUserID      string  `json:"boundUserId,omitempty"`
	MachineID        string  `json:"machineId,omitempty"`
	MonthlyBudgetFen int64   `json:"monthlyBudgetFen"`
	Status           string  `json:"status"`
	LastActiveAt     string  `json:"lastActiveAt,omitempty"`
	CreatedAt        string  `json:"createdAt"`
	MonthSpendFen    int64   `json:"monthSpendFen"`
	MonthSpendYuan   float64 `json:"monthSpendYuan"`
}

// SpendLedgerEntry represents an immutable spend/topup/refund record in `team_spend_ledger`.
type SpendLedgerEntry struct {
	ID                 string  `json:"id"`
	TeamID             string  `json:"teamId"`
	OwnerUserID        string  `json:"ownerUserId"`
	MemberID           string  `json:"memberId"`
	MemberName         string  `json:"memberName"`
	SeatCode           string  `json:"seatCode,omitempty"`
	MachineID          string  `json:"machineId,omitempty"`
	EntryType          string  `json:"entryType"`
	ToolID             string  `json:"toolId"`
	ToolName           string  `json:"toolName"`
	Scene              string  `json:"scene"`
	ActionDesc         string  `json:"actionDesc"`
	PointsMicros       int64   `json:"pointsMicros"`
	Points             float64 `json:"points"`
	AmountFen          int64   `json:"amountFen"`
	AmountYuan         float64 `json:"amountYuan"`
	BalanceAfterMicros int64   `json:"balanceAfterMicros"`
	RefID              string  `json:"refId,omitempty"`
	CreatedAt          string  `json:"createdAt"`
}

// SharedResource represents a registered team resource in `team_shared_resources`.
type SharedResource struct {
	ID              string `json:"id"`
	TeamID          string `json:"teamId"`
	ResourceType    string `json:"resourceType"`
	ResourceID      string `json:"resourceId"`
	Title           string `json:"title"`
	OwnerMemberID   string `json:"ownerMemberId,omitempty"`
	OwnerMemberName string `json:"ownerMemberName,omitempty"`
	MetaJSON        string `json:"metaJson,omitempty"`
	UpdatedAt       string `json:"updatedAt"`
	CreatedAt       string `json:"createdAt"`
}

// DeviceSeat represents an active machine slot in `team_device_seats`.
type DeviceSeat struct {
	TeamID      string `json:"teamId"`
	MachineID   string `json:"machineId"`
	MemberID    string `json:"memberId"`
	MemberName  string `json:"memberName,omitempty"`
	SeatCode    string `json:"seatCode,omitempty"`
	DeviceLabel string `json:"deviceLabel,omitempty"`
	LastIP      string `json:"lastIp,omitempty"`
	LastSeenAt  string `json:"lastSeenAt"`
}

// DatabaseStatus exposes live SQLite metadata to the frontend Team Workspace.
type DatabaseStatus struct {
	Engine      string `json:"engine"`
	JournalMode string `json:"journalMode"`
	Path        string `json:"path"`
	FileName    string `json:"fileName"`
	SizeBytes   int64  `json:"sizeBytes"`
	Ready       bool   `json:"ready"`
}

// SharedBalanceSnapshot summarizes the master Huahua account's shared credit pool.
type SharedBalanceSnapshot struct {
	OwnerUserID          string  `json:"ownerUserId"`
	PlanName             string  `json:"planName"`
	SubAvailableMicros   int64   `json:"subAvailableMicros"`
	TopupAvailableMicros int64   `json:"topupAvailableMicros"`
	TotalAvailableMicros int64   `json:"totalAvailableMicros"`
	TotalPoints          float64 `json:"totalPoints"`
	EstimatedYuan        float64 `json:"estimatedYuan"`
	GiftBalanceFen       int64   `json:"giftBalanceFen"`
	Scale                int64   `json:"scale"`
}

// LiveResourceBucket reports live counts pulled from core services for the Shared Resource Hub.
type LiveResourceBucket struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Count       int    `json:"count"`
	Enabled     bool   `json:"enabled"`
	ToolID      string `json:"toolId"`
	Extra       string `json:"extra,omitempty"`
}

// UpsertTeamInput configures or enables Team Mode for an owner account.
type UpsertTeamInput struct {
	Name             *string `json:"name,omitempty"`
	Enabled          *bool   `json:"enabled,omitempty"`
	MaxSeats         *int    `json:"maxSeats,omitempty"`
	PointsPerYuan    *int64  `json:"pointsPerYuan,omitempty"`
	MonthlyBudgetFen *int64  `json:"monthlyBudgetFen,omitempty"`
	ShareDramas      *bool   `json:"shareDramas,omitempty"`
	ShareAudio       *bool   `json:"shareAudio,omitempty"`
	ShareSkills      *bool   `json:"shareSkills,omitempty"`
	ShareCanvas      *bool   `json:"shareCanvas,omitempty"`
	ShareScripts     *bool   `json:"shareScripts,omitempty"`
	MachineID        string  `json:"machineId,omitempty"`
	DeviceLabel      string  `json:"deviceLabel,omitempty"`
	ClientIP         string  `json:"clientIp,omitempty"`
}

// AddMemberInput creates a named team seat.
type AddMemberInput struct {
	DisplayName      string `json:"displayName"`
	Role             string `json:"role,omitempty"`
	PIN              string `json:"pin,omitempty"`
	BoundUserID      string `json:"boundUserId,omitempty"`
	MonthlyBudgetFen int64  `json:"monthlyBudgetFen,omitempty"`
}

// UpdateMemberInput edits a team seat's profile, budget, role, status, or PIN.
type UpdateMemberInput struct {
	DisplayName      *string `json:"displayName,omitempty"`
	Role             *string `json:"role,omitempty"`
	PIN              *string `json:"pin,omitempty"`
	ClearPIN         bool    `json:"clearPin,omitempty"`
	MonthlyBudgetFen *int64  `json:"monthlyBudgetFen,omitempty"`
	Status           *string `json:"status,omitempty"`
}

// RecordExpenseInput inserts an expense/topup/refund/adjust entry attributed to a team member.
type RecordExpenseInput struct {
	TeamID             string    `json:"teamId,omitempty"`
	OwnerUserID        string    `json:"ownerUserId,omitempty"`
	MemberID           string    `json:"memberId,omitempty"`
	MachineID          string    `json:"machineId,omitempty"`
	EntryType          string    `json:"entryType,omitempty"` // spend | topup | refund | adjust
	ToolID             string    `json:"toolId,omitempty"`
	ToolName           string    `json:"toolName,omitempty"`
	Scene              string    `json:"scene,omitempty"`
	ActionDesc         string    `json:"actionDesc,omitempty"`
	PointsMicros       int64     `json:"pointsMicros,omitempty"`
	Points             float64   `json:"points,omitempty"`
	AmountFen          int64     `json:"amountFen,omitempty"`
	AmountYuan         float64   `json:"amountYuan,omitempty"`
	BalanceAfterMicros int64     `json:"balanceAfterMicros,omitempty"`
	RefID              string    `json:"refId,omitempty"`
	CreatedAt          time.Time `json:"-"`
}

// LedgerFilter filters paginated ledger queries and CSV exports.
type LedgerFilter struct {
	MemberID  string
	ToolID    string
	EntryType string
	Query     string
	From      string
	To        string
	Limit     int
	Offset    int
}

// MemberSpendSummary holds SQL-aggregated spend metrics for one team member.
type MemberSpendSummary struct {
	MemberID         string  `json:"memberId"`
	DisplayName      string  `json:"displayName"`
	Role             string  `json:"role"`
	SeatCode         string  `json:"seatCode"`
	Status           string  `json:"status"`
	SpendFen         int64   `json:"spendFen"`
	SpendYuan        float64 `json:"spendYuan"`
	SpendPoints      float64 `json:"spendPoints"`
	TopupFen         int64   `json:"topupFen"`
	RefundFen        int64   `json:"refundFen"`
	TxCount          int64   `json:"txCount"`
	SharePct         float64 `json:"sharePct"`
	MonthlyBudgetFen int64   `json:"monthlyBudgetFen"`
	BudgetUsedPct    float64 `json:"budgetUsedPct"`
	OverBudget       bool    `json:"overBudget"`
	TopTool          string  `json:"topTool"`
	LastSpendAt      string  `json:"lastSpendAt,omitempty"`
}

// ToolSpendSummary holds SQL-aggregated spend metrics for one tool.
type ToolSpendSummary struct {
	ToolID      string  `json:"toolId"`
	ToolName    string  `json:"toolName"`
	SpendFen    int64   `json:"spendFen"`
	SpendYuan   float64 `json:"spendYuan"`
	SpendPoints float64 `json:"spendPoints"`
	TxCount     int64   `json:"txCount"`
	SharePct    float64 `json:"sharePct"`
}

// DailySpendPoint holds SQL-aggregated daily spend totals for trend charts.
type DailySpendPoint struct {
	Date      string  `json:"date"`
	SpendFen  int64   `json:"spendFen"`
	SpendYuan float64 `json:"spendYuan"`
	TopupFen  int64   `json:"topupFen"`
	RefundFen int64   `json:"refundFen"`
	TxCount   int64   `json:"txCount"`
}

// ExpenseSummary is the full financial report returned by GET /api/v1/team/expenses/summary.
type ExpenseSummary struct {
	TeamID            string               `json:"teamId"`
	Range             string               `json:"range"`
	From              string               `json:"from,omitempty"`
	To                string               `json:"to,omitempty"`
	PointsPerYuan     int64                `json:"pointsPerYuan"`
	TotalSpendFen     int64                `json:"totalSpendFen"`
	TotalSpendYuan    float64              `json:"totalSpendYuan"`
	TotalSpendPoints  float64              `json:"totalSpendPoints"`
	TotalTopupFen     int64                `json:"totalTopupFen"`
	TotalTopupYuan    float64              `json:"totalTopupYuan"`
	TotalRefundFen    int64                `json:"totalRefundFen"`
	TotalRefundYuan   float64              `json:"totalRefundYuan"`
	NetSpendFen       int64                `json:"netSpendFen"`
	NetSpendYuan      float64              `json:"netSpendYuan"`
	TxCount           int64                `json:"txCount"`
	ActiveMemberCount int64                `json:"activeMemberCount"`
	MonthlyBudgetFen  int64                `json:"monthlyBudgetFen"`
	BudgetUsedPct     float64              `json:"budgetUsedPct"`
	OverBudget        bool                 `json:"overBudget"`
	Members           []MemberSpendSummary `json:"members"`
	Tools             []ToolSpendSummary   `json:"tools"`
	DailyTrend        []DailySpendPoint    `json:"dailyTrend"`
}

// RegisterResourceInput upserts a shared resource record into `team_shared_resources`.
type RegisterResourceInput struct {
	ResourceType    string `json:"resourceType"`
	ResourceID      string `json:"resourceId"`
	Title           string `json:"title"`
	OwnerMemberID   string `json:"ownerMemberId,omitempty"`
	OwnerMemberName string `json:"ownerMemberName,omitempty"`
	MetaJSON        string `json:"metaJson,omitempty"`
}

// TeamStateResponse is returned by GET /api/v1/team/state.
type TeamStateResponse struct {
	OK            bool                   `json:"ok"`
	Enabled       bool                   `json:"enabled"`
	PersonalMode  bool                   `json:"personalMode"`
	Team          *Team                  `json:"team"`
	Members       []TeamMember           `json:"members"`
	ActiveSeat    *TeamMember            `json:"activeSeat,omitempty"`
	Devices       []DeviceSeat           `json:"devices"`
	Database      DatabaseStatus         `json:"database"`
	SharedBalance *SharedBalanceSnapshot `json:"sharedBalance,omitempty"`
	CallerUserID  string                 `json:"callerUserId"`
	OwnerUserID   string                 `json:"ownerUserId"`
	IsOwner       bool                   `json:"isOwner"`
}
