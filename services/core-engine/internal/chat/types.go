package chat

import (
	"errors"
	"time"
)

var (
	ErrMessageNotFound        = errors.New("消息不存在")
	ErrRecallForbidden        = errors.New("无权撤回他人消息：仅发送者本人或管理员可撤回")
	ErrRecallExpired          = errors.New("发送超过3分钟，无法撤回")
	ErrChannelForbidden       = errors.New("无权访问该聊天频道或私密会话")
	ErrChannelNotFound        = errors.New("聊天频道或群聊不存在")
	ErrGroupManageForbidden   = errors.New("无权管理该自定义群聊成员或名称")
	ErrMentionAllForbidden    = errors.New("仅管理员或群主可发送 @全员 提醒")
	ErrDiceOverrideForbidden  = errors.New("仅管理员可设置骰子点数预设")
	ErrDiceInvalidValue       = errors.New("骰子点数必须在 1 到 6 之间")
	ErrDiceDirectForbidden    = errors.New("骰子只能在群聊中使用，私聊不支持掷骰子")
	ErrDiceSpoofForbidden     = errors.New("骰子结果由服务端防作弊随机生成，不能手动伪造发送")
	ErrMediaInvalid           = errors.New("不支持或存在安全风险的多媒体附件格式")
	ErrMediaTooLarge          = errors.New("多媒体附件超过 32MB 大小上限")
	ErrMediaNotFound          = errors.New("多媒体附件不存在")
	ErrMediaForbidden         = errors.New("无权访问该私密会话的多媒体附件")
	ErrStickerInvalid         = errors.New("不支持的表情图片格式或文件头魔数/尺寸校验未通过")
	ErrStickerTooLarge        = errors.New("表情图片超过 20MB 大小上限")
	ErrStickerNotFound        = errors.New("表情图片不存在")
	ErrFriendSelfForbidden    = errors.New("不能添加自己为好友")
	ErrAlreadyFriends         = errors.New("对方已经是您的好友")
	ErrFriendRequestExists    = errors.New("已发送过好友申请，请等待对方确认")
	ErrFriendRequestNotFound  = errors.New("好友申请不存在或已处理")
	ErrFriendRequestForbidden = errors.New("无权处理他人的好友申请")
	ErrFriendNotFound         = errors.New("好友关系不存在")
	ErrNotFriendForGroup      = errors.New("仅可拉取自己的好友加入个人群聊")
)

const (
	MaxMediaUploadBytes   = 32 << 20 // 32 MB
	MaxStickerUploadBytes = 20 << 20 // 20 MB (matches ChatStickerPickerForm.cs)
	MemberRecallWindow    = 3 * time.Minute
)

type Actor struct {
	UserID      string
	Username    string
	DisplayName string
	RoleBadge   string
	IsAdmin     bool
}

type UserDirectoryItem struct {
	UserID      string
	Username    string
	DisplayName string
	AvatarURL   string
	Signature   string
	FriendCode  string
	Phone       string
	IsAdmin     bool
}

type Config struct {
	DataDir               string
	Mode                  string // "local" | "server"
	AllowMemberMentionAll bool
	UserDirectory         func() []UserDirectoryItem
	LANConfig             *LANDiscoveryConfig
	// RelayOnly：服务器只中转聊天，不把聊天内容写入磁盘（仅 server 模式生效）。
	RelayOnly bool
}

type ReplyPreview struct {
	MessageID   string `json:"messageId"`
	SenderID    string `json:"senderId"`
	DisplayName string `json:"displayName"`
	Text        string `json:"text"`
	MediaKind   string `json:"mediaKind,omitempty"`
}

// Message represents an immutable/sequenced chat message in partitioned memory + append-only WAL.
type Message struct {
	SeqID          int64         `json:"seqId"`
	ID             string        `json:"id"`
	ClientMsgID    string        `json:"clientMsgId,omitempty"`
	ChannelID      string        `json:"channelId"`
	SenderID       string        `json:"senderId"`
	DisplayName    string        `json:"displayName"`
	RoleBadge      string        `json:"roleBadge"`
	GroupName      string        `json:"groupName,omitempty"`
	AvatarURL      string        `json:"avatarUrl,omitempty"`
	Text           string        `json:"text"`
	ReplyToID      string        `json:"replyToId,omitempty"`
	ReplyPreview   *ReplyPreview `json:"replyPreview,omitempty"`
	MentionUserIDs []string      `json:"mentionUserIds,omitempty"`
	MentionAll     bool          `json:"mentionAll,omitempty"`
	MediaKind      string        `json:"mediaKind,omitempty"` // image | video | voice | sticker | dice
	MediaURL       string        `json:"mediaUrl,omitempty"`
	MediaFileID    string        `json:"mediaFileId,omitempty"`
	MediaName      string        `json:"mediaName,omitempty"`
	MediaDuration  float64       `json:"mediaDuration,omitempty"`
	Transcript     string        `json:"transcript,omitempty"`
	StickerCode    string        `json:"stickerCode,omitempty"`
	DiceValue      int           `json:"diceValue,omitempty"`
	Recalled       bool          `json:"recalled"`
	RecalledBy     string        `json:"recalledBy,omitempty"`
	CreatedAt      time.Time     `json:"createdAt"`
}

type SendInput struct {
	ChannelID      string   `json:"channelId"`
	ClientMsgID    string   `json:"clientMsgId"`
	DisplayName    string   `json:"displayName"`
	RoleBadge      string   `json:"roleBadge"`
	Text           string   `json:"text"`
	ReplyToID      string   `json:"replyToId"`
	MentionUserIDs []string `json:"mentionUserIds"`
	MentionAll     bool     `json:"mentionAll"`
	MediaKind      string   `json:"mediaKind"` // "" | image | video | voice | sticker | dice
	MediaFileID    string   `json:"mediaFileId"`
	MediaURL       string   `json:"mediaUrl"`
	MediaName      string   `json:"mediaName"`
	MediaDuration  float64  `json:"mediaDuration"`
	Transcript     string   `json:"transcript"`
	StickerCode    string   `json:"stickerCode"`
	// Client-supplied DiceValue is intentionally ignored by server to prevent cheating!
	DiceValue int `json:"diceValue,omitempty"`
}

type CustomGroup struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channelId"` // "group:custom_<id>"
	Name      string    `json:"name"`
	OwnerID   string    `json:"ownerId"`
	MemberIDs []string  `json:"memberIds"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Channel struct {
	ID               string     `json:"id"`
	GroupID          string     `json:"groupId,omitempty"`
	Name             string     `json:"name"`
	Kind             string     `json:"kind"` // group | custom | direct
	OwnerID          string     `json:"ownerId,omitempty"`
	MemberIDs        []string   `json:"memberIds,omitempty"`
	PeerUserID       string     `json:"peerUserId,omitempty"`
	PeerOnline       bool       `json:"peerOnline,omitempty"`
	LastSeqID        int64      `json:"lastSeqId"`
	LastReadSeqID    int64      `json:"lastReadSeqId"`
	UnreadCount      int        `json:"unreadCount"`
	HasMentionUnread bool       `json:"hasMentionUnread"`
	LastPreview      string     `json:"lastPreview,omitempty"`
	LastMessageAt    *time.Time `json:"lastMessageAt,omitempty"`
}

type ChatProfile struct {
	UserID      string    `json:"userId"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"` // admin | member
	TeamRole    string    `json:"teamRole,omitempty"`
	GroupName   string    `json:"groupName,omitempty"`
	FriendCode  string    `json:"friendCode,omitempty"`
	PhoneMasked string    `json:"phoneMasked,omitempty"`
	AvatarURL   string    `json:"avatarUrl,omitempty"`
	StatusText  string    `json:"statusText,omitempty"`
	Signature   string    `json:"signature,omitempty"`
	Online      bool      `json:"online"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type ProfileUpdateInput struct {
	DisplayName *string `json:"displayName,omitempty"`
	TeamRole    *string `json:"teamRole,omitempty"`
	GroupName   *string `json:"groupName,omitempty"`
	AvatarURL   *string `json:"avatarUrl,omitempty"`
	StatusText  *string `json:"statusText,omitempty"`
	Signature   *string `json:"signature,omitempty"`
}

type DiceOverride struct {
	TargetUserID   string    `json:"targetUserId"`
	TargetUsername string    `json:"targetUsername,omitempty"`
	Value          int       `json:"value"` // 1~6
	SetByUserID    string    `json:"setByUserId"`
	SetAt          time.Time `json:"setAt"`
}

type MediaMeta struct {
	FileID       string    `json:"fileId"`
	ChannelID    string    `json:"channelId"`
	UploaderID   string    `json:"uploaderId"`
	MediaKind    string    `json:"mediaKind"` // image | video | voice | sticker
	OriginalName string    `json:"originalName"`
	ContentType  string    `json:"contentType"`
	SizeBytes    int64     `json:"sizeBytes"`
	DurationSec  float64   `json:"durationSec,omitempty"`
	Transcript   string    `json:"transcript,omitempty"`
	URL          string    `json:"url"`
	CreatedAt    time.Time `json:"createdAt"`
}

type StickerItem struct {
	ID          string    `json:"id"`
	FileID      string    `json:"fileId,omitempty"`
	OwnerUserID string    `json:"ownerUserId,omitempty"`
	Name        string    `json:"name"`
	URL         string    `json:"url,omitempty"`
	Emoji       string    `json:"emoji,omitempty"`
	ContentType string    `json:"contentType,omitempty"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	SizeBytes   int64     `json:"sizeBytes,omitempty"`
	SHA256      string    `json:"sha256,omitempty"`
	IsAnimated  bool      `json:"isAnimated"`
	IsBuiltin   bool      `json:"isBuiltin"`
	CreatedAt   time.Time `json:"createdAt"`
}

type StickerPage struct {
	Items      []StickerItem `json:"items"`
	Total      int           `json:"total"`
	Offset     int           `json:"offset"`
	Limit      int           `json:"limit"`
	HasMore    bool          `json:"hasMore"`
	NextOffset int           `json:"nextOffset"`
}

type WechatImportResult struct {
	Imported int      `json:"imported"`
	Existing int      `json:"existing"`
	Skipped  int      `json:"skipped"`
	Message  string   `json:"message"`
	Scanned  []string `json:"scanned,omitempty"`
}
