package chat

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"huahua-toolbox/core-engine/internal/ws"
)

type msgLoc struct {
	channelID string
	idx       int
}

type subEntry struct {
	conn    *ws.Conn
	userID  string
	isAdmin bool
}

type journalRecord struct {
	Op           string        `json:"op"` // msg | burst | recall | group | profile | read | dice_set | dice_clear | media
	Message      *Message      `json:"msg,omitempty"`
	Messages     []Message     `json:"msgs,omitempty"`
	MessageID    string        `json:"msgId,omitempty"`
	Group        *CustomGroup  `json:"group,omitempty"`
	Profile      *ChatProfile  `json:"profile,omitempty"`
	UserID       string        `json:"userId,omitempty"`
	ChannelID    string        `json:"channelId,omitempty"`
	SeqID        int64         `json:"seqId,omitempty"`
	DiceOverride *DiceOverride `json:"diceOverride,omitempty"`
	TargetKey    string        `json:"targetKey,omitempty"`
	Media        *MediaMeta    `json:"media,omitempty"`
}

type snapshotDump struct {
	NextSeq       int64                       `json:"nextSeq"`
	ByChannel     map[string][]Message        `json:"byChannel"`
	Groups        map[string]*CustomGroup     `json:"groups"`
	DMPeers       map[string][2]string        `json:"dmPeers"`
	ReadCursors   map[string]map[string]int64 `json:"readCursors"`
	Profiles      map[string]*ChatProfile     `json:"profiles"`
	DiceOverrides map[string]*DiceOverride    `json:"diceOverrides"`
	Media         map[string]*MediaMeta       `json:"media"`
}

// Service implements zero-blocking partitioned in-memory chat indexing + append-only WAL persistence,
// strict private/group isolation in server mode, server-side crypto/rand dice, and rich media hosting.
type Service struct {
	mu                    sync.RWMutex
	ioMu                  sync.Mutex
	mode                  string // "local" | "server"
	allowMemberMentionAll bool
	userDirectory         func() []UserDirectoryItem

	dataDir      string
	relayOnly    bool
	snapshotFile string
	journalFile  string
	legacyFile   string
	friendsFile  string
	lobbyLeft    map[string]bool
	mediaDir     string
	stickerDir   string
	stickerFile  string
	nowFunc      func() time.Time

	nextSeq         int64
	presetChannels  []Channel
	byChannel       map[string][]Message
	msgIndex        map[string]msgLoc
	clientMsgIndex  map[string]string // senderID + "\x00" + channelID + "\x00" + clientMsgID -> msgID
	groups          map[string]*CustomGroup
	groupShortIndex map[string]string // shortID -> channelID ("group:custom_<id>")
	dmPeers         map[string][2]string
	readCursors     map[string]map[string]int64
	profiles        map[string]*ChatProfile
	personalIndex   map[string]*PersonalPeer
	friends         map[string]map[string]*FriendRelation
	friendRequests  map[string]*FriendRequest
	diceOverrides   map[string]*DiceOverride
	media           map[string]*MediaMeta
	stickersByUser  map[string][]*StickerItem
	stickerIndex    map[string]*StickerItem // fileID -> StickerItem
	lanDiscovery    *LANDiscovery

	subscribers     map[string]*subEntry
	onlineConnCount map[string]int
}

func NewService(dataDir string) (*Service, error) {
	return NewServiceWithConfig(Config{
		DataDir:               dataDir,
		Mode:                  "local",
		AllowMemberMentionAll: true,
	})
}

func NewServiceWithConfig(cfg Config) (*Service, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	mediaDir := filepath.Join(cfg.DataDir, "chat_media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	stickerDir := filepath.Join(cfg.DataDir, "chat_stickers")
	if err := os.MkdirAll(stickerDir, 0o755); err != nil {
		return nil, err
	}

	presets := []Channel{
		{ID: "group:all", Name: "花花公共大厅", Kind: "group"},
	}
	if mode == "local" {
		presets = append(presets,
			Channel{ID: "dm:codex-assistant", Name: "花花 AI 创作助手", Kind: "direct"},
		)
	}

	s := &Service{
		mode:                  mode,
		relayOnly:             cfg.RelayOnly && mode == "server",
		allowMemberMentionAll: cfg.AllowMemberMentionAll || mode == "local",
		userDirectory:         cfg.UserDirectory,
		dataDir:               cfg.DataDir,
		snapshotFile:          filepath.Join(cfg.DataDir, "chat_state_v6.json"),
		journalFile:           filepath.Join(cfg.DataDir, "chat_journal_v6.jsonl"),
		legacyFile:            filepath.Join(cfg.DataDir, "chat_stream_v6.json"),
		friendsFile:           filepath.Join(cfg.DataDir, "chat_friends.json"),
		mediaDir:              mediaDir,
		stickerDir:            stickerDir,
		stickerFile:           filepath.Join(cfg.DataDir, "chat_stickers_v6.json"),
		nowFunc:               time.Now,
		presetChannels:        presets,
		byChannel:             make(map[string][]Message),
		msgIndex:              make(map[string]msgLoc),
		clientMsgIndex:        make(map[string]string),
		groups:                make(map[string]*CustomGroup),
		groupShortIndex:       make(map[string]string),
		dmPeers:               make(map[string][2]string),
		readCursors:           make(map[string]map[string]int64),
		profiles:              make(map[string]*ChatProfile),
		personalIndex:         make(map[string]*PersonalPeer),
		friends:               make(map[string]map[string]*FriendRelation),
		friendRequests:        make(map[string]*FriendRequest),
		diceOverrides:         make(map[string]*DiceOverride),
		media:                 make(map[string]*MediaMeta),
		stickersByUser:        make(map[string][]*StickerItem),
		stickerIndex:          make(map[string]*StickerItem),
		subscribers:           make(map[string]*subEntry),
		onlineConnCount:       make(map[string]int),
	}

	s.lobbyLeft = make(map[string]bool)
	if raw, err := os.ReadFile(s.friendsFile + ".lobby"); err == nil {
		if err := json.Unmarshal(raw, &s.lobbyLeft); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	journalOps := s.loadState()
	s.loadStickersState()
	s.loadFriendsState()
	if s.relayOnly {
		s.initRelayMode()
	} else if s.totalMessagesLocked() == 0 {
		s.seedWelcomeMessages()
	} else if journalOps > 1500 {
		_ = s.compactSnapshot()
	}
	if cfg.LANConfig != nil {
		s.StartLANDiscovery(*cfg.LANConfig)
	}
	return s, nil
}

func (s *Service) SetAllowMemberMentionAll(allow bool) {
	s.mu.Lock()
	s.allowMemberMentionAll = allow
	s.mu.Unlock()
}

func (s *Service) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

// SetNowFuncForTest overrides internal clock for deterministic recall expiration tests.
func (s *Service) SetNowFuncForTest(fn func() time.Time) {
	s.mu.Lock()
	s.nowFunc = fn
	s.mu.Unlock()
}

// DirectChannelID canonicalizes two user IDs in lexicographical order: "dm:<u>_<v>".
func DirectChannelID(userA, userB string) (string, error) {
	u := strings.TrimSpace(userA)
	v := strings.TrimSpace(userB)
	if u == "" || v == "" {
		return "", ErrChannelForbidden
	}
	if u > v {
		u, v = v, u
	}
	return "dm:" + u + "_" + v, nil
}

func (s *Service) seedWelcomeMessages() {
	now := time.Now()
	type seedItem struct {
		ch, sender, name, badge, text string
	}
	seeds := []seedItem{
		{"group:all", "system", "系统通知", "官方", "欢迎进入花花工具箱个人创作工作台！搜索账号或好友号就能加好友，也可以拉好友一起建群聊天。"},
	}
	if s.mode == "local" {
		seeds = append(seeds,
			seedItem{"group:all", "local-admin", "本机创作者", "创作者", "支持粘贴截图秒发、语音气泡转文字、视频流式预览、个人好友私聊与自由群聊！"},
		)
	}
	var added []Message
	for _, item := range seeds {
		s.nextSeq++
		msg := Message{
			SeqID:       s.nextSeq,
			ID:          "msg_" + randHex(6),
			ChannelID:   item.ch,
			SenderID:    item.sender,
			DisplayName: item.name,
			RoleBadge:   item.badge,
			Text:        item.text,
			CreatedAt:   now,
		}
		s.insertMessageLocked(msg)
		added = append(added, msg)
	}
	s.appendJournal(journalRecord{Op: "burst", Messages: added})
}

func (s *Service) totalMessagesLocked() int {
	total := 0
	for _, list := range s.byChannel {
		total += len(list)
	}
	return total
}

func (s *Service) insertMessageLocked(msg Message) {
	ch := msg.ChannelID
	idx := len(s.byChannel[ch])
	s.byChannel[ch] = append(s.byChannel[ch], msg)
	s.msgIndex[msg.ID] = msgLoc{channelID: ch, idx: idx}
	if msg.ClientMsgID != "" && msg.SenderID != "" {
		key := idempKey(msg.SenderID, ch, msg.ClientMsgID)
		s.clientMsgIndex[key] = msg.ID
	}
}

func idempKey(senderID, channelID, clientMsgID string) string {
	return senderID + "\x00" + channelID + "\x00" + clientMsgID
}

func (s *Service) knownUsersMapLocked() map[string]UserDirectoryItem {
	out := make(map[string]UserDirectoryItem)
	if s.userDirectory != nil {
		for _, u := range s.userDirectory() {
			if u.UserID != "" {
				out[u.UserID] = u
			}
		}
	}
	for uid, peer := range s.personalIndex {
		if peer == nil || uid == "" {
			continue
		}
		if cur, exists := out[uid]; !exists {
			out[uid] = UserDirectoryItem{
				UserID:      uid,
				Username:    peer.Username,
				DisplayName: peer.DisplayName,
				AvatarURL:   peer.AvatarURL,
				Signature:   peer.Signature,
				FriendCode:  peer.FriendCode,
				Phone:       peer.Phone,
			}
		} else {
			if cur.Username == "" {
				cur.Username = peer.Username
			}
			if cur.DisplayName == "" {
				cur.DisplayName = peer.DisplayName
			}
			if cur.AvatarURL == "" {
				cur.AvatarURL = peer.AvatarURL
			}
			if cur.Signature == "" {
				cur.Signature = peer.Signature
			}
			if cur.FriendCode == "" {
				cur.FriendCode = peer.FriendCode
			}
			if cur.Phone == "" {
				cur.Phone = peer.Phone
			}
			out[uid] = cur
		}
	}
	for uid, p := range s.profiles {
		if _, exists := out[uid]; !exists && uid != "" {
			out[uid] = UserDirectoryItem{
				UserID:      uid,
				Username:    p.Username,
				DisplayName: p.DisplayName,
				IsAdmin:     p.Role == "admin",
			}
		}
	}
	for _, sub := range s.subscribers {
		if sub.userID != "" {
			if _, exists := out[sub.userID]; !exists {
				out[sub.userID] = UserDirectoryItem{
					UserID:  sub.userID,
					IsAdmin: sub.isAdmin,
				}
			}
		}
	}
	return out
}

func (s *Service) parseDirectPeersLocked(rawChannelID string) (canonicalID, u1, u2 string, ok bool) {
	ch := strings.TrimSpace(rawChannelID)
	if !strings.HasPrefix(ch, "dm:") {
		return "", "", "", false
	}
	body := strings.TrimSpace(ch[3:])
	if body == "" {
		return "", "", "", false
	}
	if s.mode == "local" && body == "codex-assistant" {
		return "dm:codex-assistant", "local-admin", "codex-assistant", true
	}
	if peers, exists := s.dmPeers[ch]; exists {
		return ch, peers[0], peers[1], true
	}

	known := s.knownUsersMapLocked()
	// 1. Exact match against known users (handles userIds containing underscores like "usr_a1b2c3d4")
	for i := 1; i < len(body)-1; i++ {
		if body[i] == '_' || body[i] == ':' {
			left := body[:i]
			right := body[i+1:]
			if _, okL := known[left]; okL {
				if _, okR := known[right]; okR {
					a, b := left, right
					if a > b {
						a, b = b, a
					}
					return "dm:" + a + "_" + b, a, b, true
				}
			}
		}
	}

	// 2. Pattern "usr_<x>_usr_<y>" when users aren't in directory (e.g. standalone unit tests)
	if strings.HasPrefix(body, "usr_") {
		if idx := strings.Index(body[4:], "_usr_"); idx > 0 {
			left := body[:4+idx]
			right := body[4+idx+1:]
			if left != "" && right != "" {
				a, b := left, right
				if a > b {
					a, b = b, a
				}
				return "dm:" + a + "_" + b, a, b, true
			}
		}
	}

	// 3. Single underscore or colon separator "u1_u2"
	if strings.Count(body, "_") == 1 {
		parts := strings.SplitN(body, "_", 2)
		if parts[0] != "" && parts[1] != "" {
			a, b := parts[0], parts[1]
			if a > b {
				a, b = b, a
			}
			return "dm:" + a + "_" + b, a, b, true
		}
	}
	if strings.Count(body, ":") == 1 {
		parts := strings.SplitN(body, ":", 2)
		if parts[0] != "" && parts[1] != "" {
			a, b := parts[0], parts[1]
			if a > b {
				a, b = b, a
			}
			return "dm:" + a + "_" + b, a, b, true
		}
	}

	// 4. Match if one side is a known user ID
	for i := 1; i < len(body)-1; i++ {
		if body[i] == '_' {
			left := body[:i]
			right := body[i+1:]
			_, okL := known[left]
			_, okR := known[right]
			if (okL || okR) && left != "" && right != "" {
				a, b := left, right
				if a > b {
					a, b = b, a
				}
				return "dm:" + a + "_" + b, a, b, true
			}
		}
	}

	return "", "", "", false
}

func normalizeCustomChannelKey(raw string) (shortID, channelID string, isCustom bool) {
	v := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(v, "group:custom_"):
		shortID = strings.TrimPrefix(v, "group:custom_")
		if shortID != "" {
			return shortID, "group:custom_" + shortID, true
		}
	case strings.HasPrefix(v, "custom_"):
		shortID = strings.TrimPrefix(v, "custom_")
		if shortID != "" {
			return shortID, "group:custom_" + shortID, true
		}
	case strings.HasPrefix(v, "custom:"):
		shortID = strings.TrimPrefix(v, "custom:")
		if shortID != "" {
			return shortID, "group:custom_" + shortID, true
		}
	}
	return "", "", false
}

func containsUser(list []string, userID string) bool {
	if userID == "" {
		return false
	}
	for _, id := range list {
		if id == userID {
			return true
		}
	}
	return false
}

// AuthorizeChannel validates whether actor can view/send in rawChannelID and returns the canonical channelID.
func (s *Service) AuthorizeChannel(actor Actor, rawChannelID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authorizeChannelLocked(actor, rawChannelID, true)
}

func (s *Service) authorizeChannelLocked(actor Actor, rawChannelID string, registerDM bool) (string, error) {
	ch := strings.TrimSpace(rawChannelID)
	if ch == "" {
		ch = "group:all"
	}

	// 1. Official All-Staff Group
	if ch == "group:all" {
		if s.lobbyLeft[actor.UserID] {
			return "", ErrChannelForbidden
		}
		if s.mode == "server" && actor.UserID == "" {
			return "", ErrChannelForbidden
		}
		return "group:all", nil
	}

	// 2. Direct Message Channel: dm:<u>_<v>
	if strings.HasPrefix(ch, "dm:") {
		canon, u1, u2, ok := s.parseDirectPeersLocked(ch)
		if !ok {
			return "", ErrChannelForbidden
		}
		if s.mode == "local" && canon == "dm:codex-assistant" {
			return canon, nil
		}
		// Strict DM Redline: Even in server mode, ONLY the two DM participants (u1 or u2) may access!
		// Any 3rd-party user (including other members or non-participant probes) gets 403 Forbidden!
		if s.mode == "server" {
			if actor.UserID == "" || (actor.UserID != u1 && actor.UserID != u2) {
				return "", ErrChannelForbidden
			}
		} else if actor.UserID != "" && actor.UserID != "local-admin" && actor.UserID != u1 && actor.UserID != u2 {
			return "", ErrChannelForbidden
		}
		if registerDM {
			if _, exists := s.dmPeers[canon]; !exists {
				s.dmPeers[canon] = [2]string{u1, u2}
			}
		}
		return canon, nil
	}

	// 3. Custom Group Channel: group:custom_<id>
	if _, canonCustom, isCustom := normalizeCustomChannelKey(ch); isCustom {
		grp := s.groups[canonCustom]
		if grp == nil || !grp.Active {
			if s.mode == "server" && !actor.IsAdmin {
				return "", ErrChannelForbidden
			}
			return "", ErrChannelNotFound
		}
		if s.mode == "server" {
			if actor.UserID == "" || (!actor.IsAdmin && !containsUser(grp.MemberIDs, actor.UserID)) {
				return "", ErrChannelForbidden
			}
		} else if actor.UserID != "" && actor.UserID != "local-admin" && !actor.IsAdmin && !containsUser(grp.MemberIDs, actor.UserID) {
			return "", ErrChannelForbidden
		}
		return canonCustom, nil
	}

	// 4. Local-mode preset channels
	if s.mode == "local" {
		for _, p := range s.presetChannels {
			if p.ID == ch {
				return ch, nil
			}
		}
		return ch, nil
	}

	return "", ErrChannelForbidden
}

func (s *Service) canReceiveWSLocked(sub *subEntry, channelID string) bool {
	if channelID == "group:all" {
		if s.lobbyLeft[sub.userID] {
			return false
		}
		if s.mode == "server" {
			return sub.userID != ""
		}
		return true
	}
	if strings.HasPrefix(channelID, "dm:") {
		canon, u1, u2, ok := s.parseDirectPeersLocked(channelID)
		if !ok {
			return false
		}
		if s.mode == "local" && canon == "dm:codex-assistant" {
			return true
		}
		// WebSocket frames for DM are strictly unicast to the two DM participants ONLY!
		return sub.userID != "" && (sub.userID == u1 || sub.userID == u2)
	}
	if _, canonCustom, isCustom := normalizeCustomChannelKey(channelID); isCustom {
		grp := s.groups[canonCustom]
		if grp == nil || !grp.Active {
			return false
		}
		if s.mode == "local" && (sub.userID == "" || sub.userID == "local-admin") {
			return true
		}
		return sub.isAdmin || containsUser(grp.MemberIDs, sub.userID)
	}
	return s.mode == "local"
}

// CreateGroup creates a custom group ("group:custom_<id>") with initial members.
func (s *Service) CreateGroup(actor Actor, name string, memberIDs []string) (*CustomGroup, error) {
	if s.mode == "server" && actor.UserID == "" {
		return nil, ErrChannelForbidden
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("群聊名称不能为空")
	}
	if len([]rune(cleanName)) > 32 {
		cleanName = string([]rune(cleanName)[:32])
	}

	ownerID := actor.UserID
	if ownerID == "" {
		ownerID = "local-admin"
	}

	seen := make(map[string]bool)
	var members []string
	addMember := func(uid string) {
		u := strings.TrimSpace(uid)
		if u != "" && !seen[u] {
			seen[u] = true
			members = append(members, u)
		}
	}
	addMember(ownerID)
	for _, m := range memberIDs {
		addMember(m)
	}

	now := time.Now()
	shortID := randHex(6)
	channelID := "group:custom_" + shortID
	grp := &CustomGroup{
		ID:        shortID,
		ChannelID: channelID,
		Name:      cleanName,
		OwnerID:   ownerID,
		MemberIDs: members,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.mu.Lock()
	grpCopy := cloneCustomGroup(grp)
	s.groups[channelID] = grpCopy
	s.groupShortIndex[shortID] = channelID
	targets := s.snapshotAuthorizedConnsLocked(channelID)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "group", Group: grp})
	s.broadcast(targets, map[string]any{"type": "chat_group_updated", "group": grp})
	return grp, nil
}

// UpdateGroup updates a custom group's name and/or member list. Only the group owner or an admin may modify it!
func (s *Service) UpdateGroup(actor Actor, groupOrChannelID string, newName *string, replaceMembers, addMembers, removeMembers []string) (*CustomGroup, error) {
	key := strings.TrimSpace(groupOrChannelID)
	if key == "" {
		return nil, ErrChannelNotFound
	}

	s.mu.Lock()
	canon := key
	if _, c, isCustom := normalizeCustomChannelKey(key); isCustom {
		canon = c
	} else if mapped, ok := s.groupShortIndex[key]; ok {
		canon = mapped
	} else {
		canon = "group:custom_" + key
	}

	grp := s.groups[canon]
	if grp == nil || !grp.Active {
		s.mu.Unlock()
		if s.mode == "server" && !actor.IsAdmin {
			return nil, ErrGroupManageForbidden
		}
		return nil, ErrChannelNotFound
	}

	// Security Redline: Only group owner or admin can add/remove members or rename group!
	if s.mode == "server" && !actor.IsAdmin && (actor.UserID == "" || grp.OwnerID != actor.UserID) {
		s.mu.Unlock()
		return nil, ErrGroupManageForbidden
	}
	if s.mode == "local" && actor.UserID != "" && actor.UserID != "local-admin" && !actor.IsAdmin && grp.OwnerID != actor.UserID {
		s.mu.Unlock()
		return nil, ErrGroupManageForbidden
	}

	if newName != nil {
		trimmed := strings.TrimSpace(*newName)
		if trimmed == "" {
			s.mu.Unlock()
			return nil, fmt.Errorf("群聊名称不能为空")
		}
		if len([]rune(trimmed)) > 32 {
			trimmed = string([]rune(trimmed)[:32])
		}
		grp.Name = trimmed
	}

	var nextMembers []string
	if replaceMembers != nil {
		nextMembers = append(nextMembers, replaceMembers...)
	} else {
		nextMembers = append(nextMembers, grp.MemberIDs...)
	}
	if len(addMembers) > 0 {
		nextMembers = append(nextMembers, addMembers...)
	}
	removeSet := make(map[string]bool, len(removeMembers))
	for _, r := range removeMembers {
		trimmed := strings.TrimSpace(r)
		if trimmed != "" && trimmed != grp.OwnerID {
			removeSet[trimmed] = true
		}
	}

	seen := make(map[string]bool)
	var deduped []string
	addClean := func(uid string) {
		u := strings.TrimSpace(uid)
		if u != "" && !removeSet[u] && !seen[u] {
			seen[u] = true
			deduped = append(deduped, u)
		}
	}
	addClean(grp.OwnerID)
	for _, m := range nextMembers {
		addClean(m)
	}
	grp.MemberIDs = deduped
	grp.UpdatedAt = time.Now()

	out := cloneCustomGroup(grp)
	targets := s.snapshotAuthorizedConnsLocked(canon)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "group", Group: out})
	s.broadcast(targets, map[string]any{"type": "chat_group_updated", "group": out})
	return out, nil
}

func cloneCustomGroup(g *CustomGroup) *CustomGroup {
	if g == nil {
		return nil
	}
	cp := *g
	cp.MemberIDs = make([]string, len(g.MemberIDs))
	copy(cp.MemberIDs, g.MemberIDs)
	return &cp
}

func (s *Service) Channels() []Channel {
	return s.ChannelsForActor(Actor{UserID: "local-admin", IsAdmin: true})
}

// ChannelsForActor returns all authorized channels for actor with accurate unreadCount & hasMentionUnread.
func (s *Service) ChannelsForActor(actor Actor) []Channel {
	s.mu.RLock()
	defer s.mu.RUnlock()

	knownUsers := s.knownUsersMapLocked()
	var out []Channel

	// 1. Preset channels (group:all + local presets in local mode)
	for _, preset := range s.presetChannels {
		if preset.ID == "group:all" && s.lobbyLeft[actor.UserID] {
			continue
		}
		ch := preset
		s.populateChannelStatsLocked(&ch, actor.UserID)
		out = append(out, ch)
	}

	// 2. Custom groups visible to actor
	var customList []*CustomGroup
	for _, grp := range s.groups {
		if grp == nil || !grp.Active {
			continue
		}
		if s.mode == "server" && !actor.IsAdmin && !containsUser(grp.MemberIDs, actor.UserID) {
			continue
		}
		if s.mode == "local" && actor.UserID != "" && actor.UserID != "local-admin" && !actor.IsAdmin && !containsUser(grp.MemberIDs, actor.UserID) {
			continue
		}
		customList = append(customList, grp)
	}
	sort.Slice(customList, func(i, j int) bool {
		return customList[i].CreatedAt.Before(customList[j].CreatedAt)
	})
	for _, grp := range customList {
		membersCopy := make([]string, len(grp.MemberIDs))
		copy(membersCopy, grp.MemberIDs)
		ch := Channel{
			ID:        grp.ChannelID,
			GroupID:   grp.ID,
			Name:      grp.Name,
			Kind:      "custom",
			OwnerID:   grp.OwnerID,
			MemberIDs: membersCopy,
		}
		s.populateChannelStatsLocked(&ch, actor.UserID)
		out = append(out, ch)
	}

	// 3. Direct message channels involving actor.UserID
	if actor.UserID != "" {
		var dmIDs []string
		seenDM := make(map[string]bool)
		for dmID, peers := range s.dmPeers {
			if peers[0] == actor.UserID || peers[1] == actor.UserID {
				seenDM[dmID] = true
				dmIDs = append(dmIDs, dmID)
			}
		}
		for chID := range s.byChannel {
			if strings.HasPrefix(chID, "dm:") && !seenDM[chID] {
				canon, u1, u2, ok := s.parseDirectPeersLocked(chID)
				if ok && (u1 == actor.UserID || u2 == actor.UserID) && !seenDM[canon] {
					seenDM[canon] = true
					dmIDs = append(dmIDs, canon)
				}
			}
		}
		sort.Strings(dmIDs)
		for _, dmID := range dmIDs {
			if s.mode == "local" && dmID == "dm:codex-assistant" {
				continue // already in presets
			}
			_, u1, u2, ok := s.parseDirectPeersLocked(dmID)
			if !ok {
				continue
			}
			peerID := u1
			if peerID == actor.UserID {
				peerID = u2
			}
			peerName := peerID
			if prof := s.profiles[peerID]; prof != nil && prof.DisplayName != "" {
				peerName = prof.DisplayName
			} else if dirItem, ok := knownUsers[peerID]; ok && dirItem.DisplayName != "" {
				peerName = dirItem.DisplayName
			}
			ch := Channel{
				ID:         dmID,
				Name:       peerName,
				Kind:       "direct",
				PeerUserID: peerID,
				PeerOnline: s.onlineConnCount[peerID] > 0,
			}
			s.populateChannelStatsLocked(&ch, actor.UserID)
			out = append(out, ch)
		}
	}

	return out
}

func (s *Service) populateChannelStatsLocked(ch *Channel, userID string) {
	msgs := s.byChannel[ch.ID]
	var lastRead int64
	if userID != "" {
		if m := s.readCursors[userID]; m != nil {
			lastRead = m[ch.ID]
		}
	}
	ch.LastReadSeqID = lastRead
	if len(msgs) == 0 {
		return
	}
	last := msgs[len(msgs)-1]
	ch.LastSeqID = last.SeqID
	ts := last.CreatedAt
	ch.LastMessageAt = &ts
	ch.LastPreview = formatMessagePreview(last)

	if userID == "" {
		return
	}
	// Binary search first message with SeqID > lastRead: O(log M)
	startIdx := sort.Search(len(msgs), func(i int) bool {
		return msgs[i].SeqID > lastRead
	})
	unread := 0
	mentionUnread := false
	for i := startIdx; i < len(msgs); i++ {
		m := msgs[i]
		if m.Recalled || m.SenderID == userID || m.SenderID == "system" {
			continue
		}
		unread++
		if m.MentionAll || containsUser(m.MentionUserIDs, userID) {
			mentionUnread = true
		}
	}
	ch.UnreadCount = unread
	ch.HasMentionUnread = mentionUnread
}

func formatMessagePreview(m Message) string {
	if m.Recalled {
		return "[该消息已撤回]"
	}
	switch m.MediaKind {
	case "dice":
		return fmt.Sprintf("🎲 掷骰子：%d 点", m.DiceValue)
	case "image":
		if t := strings.TrimSpace(m.Text); t != "" && t != "[图片]" {
			return "[图片] " + truncateRunes(t, 24)
		}
		return "[图片]"
	case "video":
		if m.MediaName != "" {
			return "[视频] " + truncateRunes(m.MediaName, 24)
		}
		return "[视频]"
	case "voice":
		if m.MediaDuration > 0 {
			return fmt.Sprintf("[语音 %.0f″]", m.MediaDuration)
		}
		return "[语音消息]"
	case "sticker":
		return "[表情贴纸]"
	default:
		return truncateRunes(m.Text, 32)
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

// MarkRead advances (userID, channelID) read cursor monotonically and clears unread counts.
func (s *Service) MarkRead(actor Actor, rawChannelID string, seqID int64) (Channel, error) {
	canon, err := s.AuthorizeChannel(actor, rawChannelID)
	if err != nil {
		return Channel{}, err
	}
	uid := actor.UserID
	if uid == "" {
		uid = "local-admin"
	}

	s.mu.Lock()
	msgs := s.byChannel[canon]
	targetSeq := seqID
	if targetSeq <= 0 && len(msgs) > 0 {
		targetSeq = msgs[len(msgs)-1].SeqID
	}
	if s.readCursors[uid] == nil {
		s.readCursors[uid] = make(map[string]int64)
	}
	if targetSeq > s.readCursors[uid][canon] {
		s.readCursors[uid][canon] = targetSeq
	}
	appliedSeq := s.readCursors[uid][canon]
	targets := s.snapshotUserConnsLocked(uid)
	ch := Channel{ID: canon}
	s.populateChannelStatsLocked(&ch, uid)
	s.mu.Unlock()

	s.appendJournal(journalRecord{
		Op:        "read",
		UserID:    uid,
		ChannelID: canon,
		SeqID:     appliedSeq,
	})
	s.broadcast(targets, map[string]any{"type": "chat_read", "channel": ch})
	return ch, nil
}

// QueryHistory preserves backward compatibility for local/internal callers.
func (s *Service) QueryHistory(channelID string, beforeSeq int64, limit int, keyword string) []Message {
	msgs, _ := s.QueryHistoryAuthorized(Actor{UserID: "local-admin", IsAdmin: true}, channelID, beforeSeq, limit, keyword)
	return msgs
}

// QueryHistoryAuthorized enforces strict channel isolation and executes O(1) / O(log N) partitioned slice windowing.
func (s *Service) QueryHistoryAuthorized(actor Actor, rawChannelID string, beforeSeq int64, limit int, keyword string) ([]Message, error) {
	canon, err := s.AuthorizeChannel(actor, rawChannelID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))

	s.mu.RLock()
	defer s.mu.RUnlock()

	msgs := s.byChannel[canon]
	if len(msgs) == 0 {
		return []Message{}, nil
	}

	endBound := len(msgs)
	if beforeSeq > 0 {
		// O(log N) binary search for first message with SeqID >= beforeSeq
		endBound = sort.Search(len(msgs), func(i int) bool {
			return msgs[i].SeqID >= beforeSeq
		})
	}
	if endBound <= 0 {
		return []Message{}, nil
	}

	// Fast O(1) slice window when no keyword filter is applied!
	if kw == "" {
		start := endBound - limit
		if start < 0 {
			start = 0
		}
		out := make([]Message, endBound-start)
		copy(out, msgs[start:endBound])
		return out, nil
	}

	var matched []Message
	for i := endBound - 1; i >= 0 && len(matched) < limit; i-- {
		m := msgs[i]
		if matchesKeyword(m, kw) {
			matched = append(matched, m)
		}
	}
	for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
		matched[i], matched[j] = matched[j], matched[i]
	}
	return matched, nil
}

// SearchAuthorized searches messages within a single authorized channel OR across all channels actor is permitted to read.
// It NEVER leaks messages from other users' private DMs or unauthorized custom groups!
func (s *Service) SearchAuthorized(actor Actor, rawChannelID, keyword string, limit int) ([]Message, error) {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	// Single-channel search: strictly authorize first (returns 403 on unauthorized DM/group!)
	if strings.TrimSpace(rawChannelID) != "" {
		if kw == "" {
			return []Message{}, nil
		}
		return s.QueryHistoryAuthorized(actor, rawChannelID, 0, limit, kw)
	}
	if kw == "" {
		return []Message{}, nil
	}

	// Cross-channel search: gather ONLY channels strictly readable by actor!
	// Note: Even for admins, cross-channel search NEVER includes 3rd-party DMs where actor is not a participant!
	channels := s.ChannelsForActor(actor)
	s.mu.RLock()
	defer s.mu.RUnlock()

	var matched []Message
	for _, ch := range channels {
		msgs := s.byChannel[ch.ID]
		for i := len(msgs) - 1; i >= 0; i-- {
			if matchesKeyword(msgs[i], kw) {
				matched = append(matched, msgs[i])
			}
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].SeqID > matched[j].SeqID
	})
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, nil
}

func matchesKeyword(m Message, kw string) bool {
	if m.Recalled {
		return false
	}
	return strings.Contains(strings.ToLower(m.Text), kw) ||
		strings.Contains(strings.ToLower(m.Transcript), kw) ||
		strings.Contains(strings.ToLower(m.MediaName), kw) ||
		strings.Contains(strings.ToLower(m.DisplayName), kw)
}

var parenMentionIDRe = regexp.MustCompile(`\(([^()\s]{2,64})\)`)

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

type mentionAlias struct {
	runes  []rune
	raw    string
	userID string
}

func (s *Service) extractMentionsLocked(channelID, text string, explicit []string, senderID string) []string {
	seen := make(map[string]bool)
	var out []string

	known := s.knownUsersMapLocked()
	canBeMentionedInChannel := func(uid string) bool {
		if uid == "" || uid == senderID {
			return false
		}
		if strings.HasPrefix(channelID, "dm:") {
			_, u1, u2, ok := s.parseDirectPeersLocked(channelID)
			if ok {
				return uid == u1 || uid == u2
			}
		}
		if _, canonCustom, isCustom := normalizeCustomChannelKey(channelID); isCustom {
			if grp := s.groups[canonCustom]; grp != nil && grp.Active {
				if dir, ok := known[uid]; ok && dir.IsAdmin {
					return true
				}
				return containsUser(grp.MemberIDs, uid)
			}
		}
		return true
	}

	add := func(uid string) {
		clean := strings.TrimSpace(uid)
		if clean == "" || seen[clean] {
			return
		}
		// Resolve username to userID if caller passed a username in explicit list
		if _, ok := known[clean]; !ok {
			for k, u := range known {
				if u.Username != "" && strings.EqualFold(u.Username, clean) {
					clean = k
					break
				}
			}
		}
		if !canBeMentionedInChannel(clean) {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}

	for _, id := range explicit {
		add(id)
	}
	if strings.TrimSpace(text) == "" {
		return out
	}

	// 1. Match any @...(<userId>) on the same line, even if DisplayName contains spaces or parentheses
	// e.g. "@Bob Member(usr_xxx)" or "@系统管理员 (admin)(usr_xxx)"
	for _, loc := range parenMentionIDRe.FindAllStringSubmatchIndex(text, -1) {
		if len(loc) < 4 {
			continue
		}
		matchStart := loc[0]
		candidateID := text[loc[2]:loc[3]]
		prefix := text[:matchStart]
		lastAt := strings.LastIndexByte(prefix, '@')
		if lastAt < 0 || strings.ContainsRune(prefix[lastAt:], '\n') {
			continue
		}
		if _, isKnown := known[candidateID]; isKnown || strings.HasPrefix(candidateID, "usr_") || candidateID == "local-admin" {
			add(candidateID)
		}
	}

	// 2. Scan natural text @<username> and @<displayName> (longest-match-first + word-boundary check)
	var aliases []mentionAlias
	seenAlias := make(map[string]bool)
	pushAlias := func(raw, uid string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed) + "\x00" + uid
		if seenAlias[key] {
			return
		}
		seenAlias[key] = true
		aliases = append(aliases, mentionAlias{
			runes:  []rune(trimmed),
			raw:    trimmed,
			userID: uid,
		})
	}
	for uid, u := range known {
		pushAlias(u.Username, uid)
		pushAlias(u.DisplayName, uid)
		pushAlias(uid, uid)
	}
	for uid, p := range s.profiles {
		if p != nil {
			pushAlias(p.Username, uid)
			pushAlias(p.DisplayName, uid)
		}
	}
	sort.Slice(aliases, func(i, j int) bool {
		return len(aliases[i].runes) > len(aliases[j].runes)
	})

	textRunes := []rune(text)
	for i := 0; i < len(textRunes); i++ {
		if textRunes[i] != '@' {
			continue
		}
		// Skip email-like patterns such as foo@bob.com where '@' is preceded by ASCII word char
		if i > 0 && isASCIIWordRune(textRunes[i-1]) {
			continue
		}
		after := textRunes[i+1:]
		if len(after) == 0 {
			continue
		}
		afterStr := string(after)
		if strings.HasPrefix(afterStr, "所有人") || strings.HasPrefix(afterStr, "全员") {
			continue
		}
		for _, al := range aliases {
			n := len(al.runes)
			if len(after) < n {
				continue
			}
			if !strings.EqualFold(string(after[:n]), al.raw) {
				continue
			}
			// Boundary check: prevent "@bob" from falsely matching "@bobby" or "@bob_2"
			if len(after) > n {
				lastAliasRune := al.runes[n-1]
				nextRune := after[n]
				if isASCIIWordRune(lastAliasRune) && (isASCIIWordRune(nextRune) || nextRune == '-') {
					continue
				}
			}
			add(al.userID)
			break
		}
	}

	return out
}

// Send preserves backward compatibility for simple text callers/tests.
func (s *Service) Send(channelID, senderID, displayName, roleBadge, text string) Message {
	msg, _ := s.SendRich(Actor{
		UserID:      senderID,
		DisplayName: displayName,
		RoleBadge:   roleBadge,
		IsAdmin:     true,
	}, SendInput{
		ChannelID:   channelID,
		DisplayName: displayName,
		RoleBadge:   roleBadge,
		Text:        text,
	})
	if msg == nil {
		return Message{}
	}
	return *msg
}

// SendRich handles idempotent clientMsgId, strict channel ACL, @mentions, quote replies, media attachments, and crypto/rand dice!
func (s *Service) SendRich(actor Actor, input SendInput) (*Message, error) {
	canon, err := s.AuthorizeChannel(actor, input.ChannelID)
	if err != nil {
		return nil, err
	}

	senderID := strings.TrimSpace(actor.UserID)
	if senderID == "" {
		senderID = "local-admin"
	}
	clientMsgID := strings.TrimSpace(input.ClientMsgID)
	if len(clientMsgID) > 96 {
		clientMsgID = clientMsgID[:96]
	}

	// 1. Fast idempotency check BEFORE mutating state or consuming one-shot dice override!
	if clientMsgID != "" {
		s.mu.RLock()
		if existingID, ok := s.clientMsgIndex[idempKey(senderID, canon, clientMsgID)]; ok {
			if loc, locOK := s.msgIndex[existingID]; locOK {
				existing := s.byChannel[loc.channelID][loc.idx]
				s.mu.RUnlock()
				return &existing, nil
			}
		}
		s.mu.RUnlock()
	}

	mediaKind := strings.ToLower(strings.TrimSpace(input.MediaKind))
	text := strings.TrimSpace(input.Text)

	// Group-only Dice rule: 1v1 private DMs cannot roll dice (matches MainForm.TeamChat.cs)!
	if mediaKind == "dice" && strings.HasPrefix(canon, "dm:") {
		return nil, ErrDiceDirectForbidden
	}

	// Block plain-text spoofing or pasting of server dice results (including zero-width/whitespace/ASCII colon bypasses)!
	if mediaKind != "dice" && isSpoofedDiceText(text) {
		return nil, ErrDiceSpoofForbidden
	}

	mentionAll := input.MentionAll || strings.Contains(text, "@所有人") || strings.Contains(text, "@全员")
	if strings.HasPrefix(canon, "dm:") {
		mentionAll = false
	}

	s.mu.Lock()
	// Re-check idempotency under write lock to prevent race duplicates
	if clientMsgID != "" {
		if existingID, ok := s.clientMsgIndex[idempKey(senderID, canon, clientMsgID)]; ok {
			if loc, locOK := s.msgIndex[existingID]; locOK {
				existing := s.byChannel[loc.channelID][loc.idx]
				s.mu.Unlock()
				return &existing, nil
			}
		}
	}

	// Check @mentionAll permission in server mode
	if mentionAll && s.mode == "server" && !s.allowMemberMentionAll && !actor.IsAdmin {
		isGroupOwner := false
		if grp := s.groups[canon]; grp != nil && grp.OwnerID == senderID {
			isGroupOwner = true
		}
		if !isGroupOwner {
			s.mu.Unlock()
			return nil, ErrMentionAllForbidden
		}
	}

	// Validate media attachment ownership/channel if mediaFileId or /api/v1/chat/media/ URL is referenced
	mediaFileID := strings.TrimSpace(input.MediaFileID)
	mediaURL := strings.TrimSpace(input.MediaURL)
	mediaName := strings.TrimSpace(input.MediaName)
	mediaDur := input.MediaDuration
	transcript := strings.TrimSpace(input.Transcript)

	if mediaFileID == "" && strings.HasPrefix(mediaURL, "/api/v1/chat/media/") {
		mediaFileID = strings.TrimPrefix(mediaURL, "/api/v1/chat/media/")
	}
	if mediaFileID != "" {
		meta := s.media[mediaFileID]
		if meta == nil {
			s.mu.Unlock()
			return nil, ErrMediaNotFound
		}
		if meta.ChannelID != canon {
			s.mu.Unlock()
			return nil, ErrMediaForbidden
		}
		mediaURL = meta.URL
		if mediaKind == "" {
			mediaKind = meta.MediaKind
		}
		if mediaName == "" {
			mediaName = meta.OriginalName
		}
		if mediaDur <= 0 {
			mediaDur = meta.DurationSec
		}
		if transcript == "" {
			transcript = meta.Transcript
		}
	} else if mediaURL != "" && strings.HasPrefix(strings.ToLower(mediaURL), "/api/v1/chat/stickers/file/") {
		stkFileID := strings.TrimPrefix(mediaURL, "/api/v1/chat/stickers/file/")
		if _, vErr := ValidateSafeStickerFileID(stkFileID); vErr != nil {
			s.mu.Unlock()
			return nil, ErrStickerInvalid
		}
		if s.stickerIndex[stkFileID] == nil {
			s.mu.Unlock()
			return nil, ErrStickerNotFound
		}
		if mediaKind == "" {
			mediaKind = "sticker"
		}
	} else if mediaURL != "" && mediaKind != "sticker" {
		// Prevent arbitrary external javascript:/data:text/html URLs in mediaUrl!
		lowerURL := strings.ToLower(mediaURL)
		if !strings.HasPrefix(lowerURL, "/api/v1/chat/media/") && !strings.HasPrefix(lowerURL, "/api/v1/yingce/media/") {
			s.mu.Unlock()
			return nil, ErrMediaInvalid
		}
	} else if mediaURL != "" && mediaKind == "sticker" {
		lowerURL := strings.ToLower(mediaURL)
		if !strings.HasPrefix(lowerURL, "/api/v1/chat/media/") && !strings.HasPrefix(lowerURL, "/api/v1/chat/stickers/file/") {
			s.mu.Unlock()
			return nil, ErrStickerInvalid
		}
	}

	// Handle server-authoritative Dice roll (1~6 via crypto/rand, or one-shot admin override)
	var diceValue int
	var consumedOverrideKey string
	if mediaKind == "dice" {
		diceValue, consumedOverrideKey = s.rollDiceLocked(senderID, actor.Username)
		text = fmt.Sprintf("🎲 掷骰子：%d 点", diceValue)
	}

	if mediaKind == "" && text == "" {
		s.mu.Unlock()
		return nil, fmt.Errorf("消息内容不能为空")
	}

	// Resolve Quote Reply within the SAME channel only (prevents cross-channel quote snooping!)
	var replyPreview *ReplyPreview
	replyToID := strings.TrimSpace(input.ReplyToID)
	if replyToID != "" {
		if loc, ok := s.msgIndex[replyToID]; ok && loc.channelID == canon {
			ref := s.byChannel[loc.channelID][loc.idx]
			if !ref.Recalled {
				replyPreview = &ReplyPreview{
					MessageID:   ref.ID,
					SenderID:    ref.SenderID,
					DisplayName: ref.DisplayName,
					Text:        formatMessagePreview(ref),
					MediaKind:   ref.MediaKind,
				}
			}
		} else {
			replyToID = ""
		}
	}

	prof := s.ensureProfileLocked(actor)
	dispName := strings.TrimSpace(actor.DisplayName)
	if dispName == "" && prof != nil && prof.DisplayName != "" {
		dispName = prof.DisplayName
	}
	if dispName == "" {
		dispName = strings.TrimSpace(input.DisplayName)
	}
	if dispName == "" {
		dispName = "本机创作者"
	}
	badge := strings.TrimSpace(input.RoleBadge)
	if badge == "" {
		badge = strings.TrimSpace(actor.RoleBadge)
	}
	if badge == "" {
		if actor.IsAdmin {
			badge = "管理员"
		} else {
			badge = "创作者"
		}
	}

	mentions := s.extractMentionsLocked(canon, text, input.MentionUserIDs, senderID)
	s.nextSeq++
	now := s.now()
	msg := Message{
		SeqID:          s.nextSeq,
		ID:             "msg_" + randHex(8),
		ClientMsgID:    clientMsgID,
		ChannelID:      canon,
		SenderID:       senderID,
		DisplayName:    dispName,
		RoleBadge:      badge,
		GroupName:      prof.GroupName,
		AvatarURL:      prof.AvatarURL,
		Text:           text,
		ReplyToID:      replyToID,
		ReplyPreview:   replyPreview,
		MentionUserIDs: mentions,
		MentionAll:     mentionAll,
		MediaKind:      mediaKind,
		MediaURL:       mediaURL,
		MediaFileID:    mediaFileID,
		MediaName:      mediaName,
		MediaDuration:  mediaDur,
		Transcript:     transcript,
		StickerCode:    strings.TrimSpace(input.StickerCode),
		DiceValue:      diceValue,
		CreatedAt:      now,
	}
	s.insertMessageLocked(msg)

	// Sender has automatically read up to their own sent message
	if s.readCursors[senderID] == nil {
		s.readCursors[senderID] = make(map[string]int64)
	}
	if msg.SeqID > s.readCursors[senderID][canon] {
		s.readCursors[senderID][canon] = msg.SeqID
	}

	targets := s.snapshotAuthorizedConnsLocked(canon)
	var mentionTargets []*ws.Conn
	if mentionAll || len(mentions) > 0 {
		mentionTargets = s.snapshotMentionConnsLocked(canon, senderID, mentionAll, mentions)
	}
	s.mu.Unlock()

	if consumedOverrideKey != "" {
		s.appendJournal(journalRecord{Op: "dice_clear", TargetKey: consumedOverrideKey})
	}
	s.appendJournal(journalRecord{Op: "msg", Message: &msg})

	s.broadcast(targets, map[string]any{"type": "chat_message", "message": msg})
	if len(mentionTargets) > 0 {
		s.broadcast(mentionTargets, map[string]any{
			"type":      "chat_mention",
			"channelId": canon,
			"message":   msg,
		})
	}
	return &msg, nil
}

func (s *Service) rollDiceLocked(userID, username string) (int, string) {
	if userID != "" {
		if ov, ok := s.diceOverrides[strings.ToLower(userID)]; ok && ov != nil && ov.Value >= 1 && ov.Value <= 6 {
			key := strings.ToLower(userID)
			delete(s.diceOverrides, key)
			return ov.Value, key
		}
	}
	if username != "" {
		uKey := "user:" + strings.ToLower(strings.TrimSpace(username))
		if ov, ok := s.diceOverrides[uKey]; ok && ov != nil && ov.Value >= 1 && ov.Value <= 6 {
			delete(s.diceOverrides, uKey)
			return ov.Value, uKey
		}
	}
	// Resolve username from directory if override was set by username or userId
	if s.userDirectory != nil {
		for _, u := range s.userDirectory() {
			if u.UserID == userID && u.Username != "" {
				uKey := "user:" + strings.ToLower(u.Username)
				if ov, ok := s.diceOverrides[uKey]; ok && ov != nil && ov.Value >= 1 && ov.Value <= 6 {
					delete(s.diceOverrides, uKey)
					return ov.Value, uKey
				}
			}
		}
	}
	n, err := rand.Int(rand.Reader, big.NewInt(6))
	if err != nil {
		return int(time.Now().UnixNano()%6) + 1, ""
	}
	return int(n.Int64()) + 1, ""
}

// SetDiceOverride sets or clears a one-shot dice value (1~6) for a target member. Admin only!
func (s *Service) SetDiceOverride(actor Actor, targetUserID, targetUsername string, value int) (*DiceOverride, error) {
	if !actor.IsAdmin {
		return nil, ErrDiceOverrideForbidden
	}
	tID := strings.TrimSpace(targetUserID)
	tUser := strings.ToLower(strings.TrimSpace(targetUsername))
	if tID == "" && tUser == "" {
		return nil, fmt.Errorf("请指定目标成员 userId 或 username")
	}

	s.mu.Lock()
	if tID == "" && s.userDirectory != nil {
		for _, u := range s.userDirectory() {
			if strings.EqualFold(u.Username, tUser) {
				tID = u.UserID
				break
			}
		}
	}
	key := strings.ToLower(tID)
	if key == "" {
		key = "user:" + tUser
	}

	if value == 0 {
		delete(s.diceOverrides, key)
		s.mu.Unlock()
		s.appendJournal(journalRecord{Op: "dice_clear", TargetKey: key})
		return nil, nil
	}
	if value < 1 || value > 6 {
		s.mu.Unlock()
		return nil, ErrDiceInvalidValue
	}

	ov := &DiceOverride{
		TargetUserID:   tID,
		TargetUsername: tUser,
		Value:          value,
		SetByUserID:    actor.UserID,
		SetAt:          time.Now(),
	}
	ovCopy := *ov
	s.diceOverrides[key] = &ovCopy
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "dice_set", TargetKey: key, DiceOverride: ov})
	return ov, nil
}

func (s *Service) ListDiceOverrides(actor Actor) ([]DiceOverride, error) {
	if !actor.IsAdmin {
		return nil, ErrDiceOverrideForbidden
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]DiceOverride, 0, len(s.diceOverrides))
	for _, ov := range s.diceOverrides {
		if ov != nil {
			out = append(out, *ov)
		}
	}
	return out, nil
}

// Contacts returns all known personal users merged with their chat profiles & live WebSocket online status.
func (s *Service) Contacts() []ChatProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()

	known := s.knownUsersMapLocked()
	var list []ChatProfile
	for uid, dir := range known {
		if s.mode == "server" && uid == "local-admin" {
			continue
		}
		var p ChatProfile
		if stored := s.profiles[uid]; stored != nil {
			p = *stored
		} else {
			role := "member"
			if dir.IsAdmin {
				role = "admin"
			}
			p = ChatProfile{
				UserID:      uid,
				Username:    dir.Username,
				DisplayName: dir.DisplayName,
				Role:        role,
				AvatarURL:   dir.AvatarURL,
				Signature:   dir.Signature,
				FriendCode:  dir.FriendCode,
				PhoneMasked: maskChatPhone(dir.Phone),
			}
		}
		if peer := s.personalIndex[uid]; peer != nil {
			if peer.Username != "" {
				p.Username = peer.Username
			}
			if peer.DisplayName != "" {
				p.DisplayName = peer.DisplayName
			}
			if peer.AvatarURL != "" {
				p.AvatarURL = peer.AvatarURL
			}
			if peer.Signature != "" {
				p.Signature = peer.Signature
			}
			if peer.FriendCode != "" {
				p.FriendCode = peer.FriendCode
			}
			if peer.PhoneMasked != "" {
				p.PhoneMasked = peer.PhoneMasked
			}
		}
		if p.Username == "" {
			p.Username = dir.Username
		}
		if p.DisplayName == "" {
			p.DisplayName = dir.DisplayName
		}
		if p.AvatarURL == "" && dir.AvatarURL != "" {
			p.AvatarURL = dir.AvatarURL
		}
		if p.Signature == "" && dir.Signature != "" {
			p.Signature = dir.Signature
		}
		if p.FriendCode == "" && dir.FriendCode != "" {
			p.FriendCode = dir.FriendCode
		}
		if p.PhoneMasked == "" && dir.Phone != "" {
			p.PhoneMasked = maskChatPhone(dir.Phone)
		}
		if dir.IsAdmin {
			p.Role = "admin"
		}
		p.Online = s.onlineConnCount[uid] > 0
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Online != list[j].Online {
			return list[i].Online
		}
		return list[i].DisplayName < list[j].DisplayName
	})
	return list
}

func (s *Service) GetProfile(actor Actor) ChatProfile {
	s.mu.Lock()
	p := *s.ensureProfileLocked(actor)
	p.Online = s.onlineConnCount[p.UserID] > 0
	s.mu.Unlock()
	return p
}

func (s *Service) UpdateProfile(actor Actor, in ProfileUpdateInput) (ChatProfile, error) {
	if s.mode == "server" && actor.UserID == "" {
		return ChatProfile{}, ErrChannelForbidden
	}
	s.mu.Lock()
	p := s.ensureProfileLocked(actor)
	if in.DisplayName != nil {
		v := truncateRunes(*in.DisplayName, 24)
		if v != "" {
			p.DisplayName = v
		}
	}
	if in.GroupName != nil {
		p.GroupName = truncateRunes(*in.GroupName, 16)
	}
	if in.TeamRole != nil {
		p.TeamRole = truncateRunes(*in.TeamRole, 16)
	}
	if in.AvatarURL != nil {
		v := strings.TrimSpace(*in.AvatarURL)
		if v == "" ||
			strings.HasPrefix(v, "/api/v1/chat/media/") ||
			strings.HasPrefix(v, "/api/v1/auth/avatar/") ||
			strings.HasPrefix(v, "preset:") {
			p.AvatarURL = v
		}
	}
	if in.StatusText != nil {
		p.StatusText = truncateRunes(*in.StatusText, 24)
	}
	if in.Signature != nil {
		p.Signature = truncateRunes(*in.Signature, 120)
	}
	p.UpdatedAt = time.Now()
	p.LastSeenAt = p.UpdatedAt
	snap := *p
	snap.Online = s.onlineConnCount[p.UserID] > 0
	conns := s.snapshotAllAuthenticatedConnsLocked()
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "profile", Profile: &snap})
	s.broadcast(conns, map[string]any{"type": "chat_presence", "profile": snap})
	return snap, nil
}

func (s *Service) ensureProfileLocked(actor Actor) *ChatProfile {
	uid := actor.UserID
	if uid == "" {
		uid = "local-admin"
	}
	if p := s.profiles[uid]; p != nil {
		if actor.Username != "" && p.Username == "" {
			p.Username = actor.Username
		}
		if actor.DisplayName != "" && p.DisplayName == "" {
			p.DisplayName = actor.DisplayName
		}
		return p
	}
	role := "member"
	if actor.IsAdmin {
		role = "admin"
	}
	disp := actor.DisplayName
	if disp == "" {
		disp = uid
	}
	now := time.Now()
	p := &ChatProfile{
		UserID:      uid,
		Username:    actor.Username,
		DisplayName: disp,
		Role:        role,
		StatusText:  "在线",
		LastSeenAt:  now,
		UpdatedAt:   now,
	}
	s.profiles[uid] = p
	return p
}

// BenchmarkBurst generates N synthetic mixed-height messages in memory + single batch WAL append.
func (s *Service) BenchmarkBurst(channelID string, count int) int {
	if channelID == "" {
		channelID = "group:all"
	}
	if count <= 0 {
		count = 1000
	}
	if count > 10000 {
		count = 10000
	}
	s.mu.Lock()
	now := time.Now()
	added := make([]Message, 0, count)
	var lastMsg Message
	for i := 1; i <= count; i++ {
		s.nextSeq++
		sampleText := "高频并发消息流压测样本 #" + itoa(int(s.nextSeq)) + " —— 动态行高虚拟视口仅挂载可见气泡，滚动零卡顿！"
		if i%5 == 0 {
			sampleText += "\n[多行分镜对轨备注] 镜头A特写衔接镜头B动作轴线，保持 30FPS 整数帧对齐，ResizeObserver 实时缓存行高修正滚动锚点。"
		}
		lastMsg = Message{
			SeqID:       s.nextSeq,
			ID:          "bench_" + randHex(6),
			ChannelID:   channelID,
			SenderID:    "stress-bot",
			DisplayName: "压测机器人",
			RoleBadge:   "60FPS压测",
			Text:        sampleText,
			CreatedAt:   now,
		}
		s.insertMessageLocked(lastMsg)
		added = append(added, lastMsg)
	}
	total := len(s.byChannel[channelID])
	conns := s.snapshotAuthorizedConnsLocked(channelID)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "burst", Messages: added})
	s.broadcast(conns, map[string]any{
		"type":      "chat_burst_done",
		"channelId": channelID,
		"added":     count,
		"latest":    lastMsg,
		"total":     total,
	})
	return total
}

func (s *Service) Recall(messageID string) bool {
	return s.RecallAuthorized(messageID, "", true) == nil
}

// RecallAuthorized enforces that:
// - Regular members can ONLY recall their own message AND within 3 minutes (180s) of CreatedAt (returns ErrRecallExpired after 3m).
// - Admins (isAdmin == true) can recall ANY member's message at ANY time without time limit!
// Recalled content is scrubbed from memory & search, and broadcast ONLY to authorized channel peers!
func (s *Service) RecallAuthorized(messageID, actorUserID string, isAdmin bool) error {
	return s.RecallByActor(Actor{UserID: actorUserID, IsAdmin: isAdmin}, messageID)
}

func (s *Service) RecallByActor(actor Actor, messageID string) error {
	targetID := strings.TrimSpace(messageID)
	if targetID == "" {
		return ErrMessageNotFound
	}
	s.mu.Lock()
	loc, exists := s.msgIndex[targetID]
	if !exists {
		s.mu.Unlock()
		return ErrMessageNotFound
	}
	msg := &s.byChannel[loc.channelID][loc.idx]
	actorUserID := strings.TrimSpace(actor.UserID)
	if !actor.IsAdmin {
		if actorUserID == "" || msg.SenderID != actorUserID {
			s.mu.Unlock()
			return ErrRecallForbidden
		}
		if s.now().Sub(msg.CreatedAt) > MemberRecallWindow {
			s.mu.Unlock()
			return ErrRecallExpired
		}
	}
	recallerName := strings.TrimSpace(msg.DisplayName)
	if actor.IsAdmin && actorUserID != "" && actorUserID != msg.SenderID {
		adminName := strings.TrimSpace(actor.DisplayName)
		if adminName == "" {
			if p := s.profiles[actorUserID]; p != nil && p.DisplayName != "" {
				adminName = p.DisplayName
			} else {
				adminName = "管理员"
			}
		}
		recallerName = fmt.Sprintf("管理员(%s)", adminName)
	}
	if recallerName == "" {
		recallerName = "成员"
	}
	recalledText := fmt.Sprintf("%s 撤回了一条消息", recallerName)
	msg.Recalled = true
	msg.RecalledBy = recallerName
	msg.Text = recalledText
	msg.Transcript = ""
	msg.MediaKind = ""
	msg.MediaURL = ""
	msg.MediaFileID = ""
	msg.MediaName = ""
	msg.StickerCode = ""
	msg.ReplyPreview = nil
	channelID := loc.channelID
	conns := s.snapshotAuthorizedConnsLocked(channelID)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "recall", MessageID: targetID, ChannelID: channelID, UserID: recallerName})
	s.broadcast(conns, map[string]any{
		"type":       "chat_recall",
		"channelId":  channelID,
		"messageId":  targetID,
		"recalledBy": recallerName,
		"text":       recalledText,
	})
	return nil
}

func (s *Service) ServeWS(conn *ws.Conn) {
	s.ServeWSActor(conn, Actor{UserID: "local-admin", IsAdmin: true})
}

func (s *Service) ServeWSUser(conn *ws.Conn, userID string) {
	s.ServeWSActor(conn, Actor{UserID: userID})
}

func (s *Service) ServeWSActor(conn *ws.Conn, actor Actor) {
	subID := "sub_" + randHex(6)
	uid := strings.TrimSpace(actor.UserID)

	s.mu.Lock()
	s.subscribers[subID] = &subEntry{
		conn:    conn,
		userID:  uid,
		isAdmin: actor.IsAdmin,
	}
	var onlineBroadcast *ChatProfile
	var allConns []*ws.Conn
	if uid != "" {
		prev := s.onlineConnCount[uid]
		s.onlineConnCount[uid] = prev + 1
		p := s.ensureProfileLocked(actor)
		p.LastSeenAt = time.Now()
		if prev == 0 {
			cp := *p
			cp.Online = true
			onlineBroadcast = &cp
			allConns = s.snapshotAllAuthenticatedConnsLocked()
		}
	}
	s.mu.Unlock()

	if onlineBroadcast != nil {
		s.broadcast(allConns, map[string]any{"type": "chat_presence", "profile": onlineBroadcast})
	}

	defer func() {
		s.mu.Lock()
		_, stillPresent := s.subscribers[subID]
		delete(s.subscribers, subID)
		var offlineBroadcast *ChatProfile
		var notifyConns []*ws.Conn
		if stillPresent && uid != "" {
			rem := s.onlineConnCount[uid] - 1
			if rem <= 0 {
				delete(s.onlineConnCount, uid)
				if p := s.profiles[uid]; p != nil {
					p.LastSeenAt = time.Now()
					cp := *p
					cp.Online = false
					offlineBroadcast = &cp
					notifyConns = s.snapshotAllAuthenticatedConnsLocked()
				}
			} else {
				s.onlineConnCount[uid] = rem
			}
		}
		s.mu.Unlock()
		if offlineBroadcast != nil {
			s.broadcast(notifyConns, map[string]any{"type": "chat_presence", "profile": offlineBroadcast})
		}
		_ = conn.Close()
	}()

	for {
		raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		// Optional lightweight WS ping/typing/read frames from client
		if len(raw) > 0 && len(raw) < 2048 {
			var frame struct {
				Type      string `json:"type"`
				ChannelID string `json:"channelId"`
				SeqID     int64  `json:"seqId"`
			}
			if json.Unmarshal(raw, &frame) == nil {
				if frame.Type == "ping" {
					resp, _ := json.Marshal(map[string]any{"type": "pong", "ts": time.Now().UnixMilli()})
					_ = conn.WriteText(resp)
				} else if frame.Type == "read" && frame.ChannelID != "" {
					_, _ = s.MarkRead(actor, frame.ChannelID, frame.SeqID)
				}
			}
		}
	}
}

func (s *Service) DisconnectUser(userID string) int {
	if userID == "" {
		return 0
	}
	s.mu.Lock()
	var targets []*ws.Conn
	for id, entry := range s.subscribers {
		if entry.userID == userID {
			targets = append(targets, entry.conn)
			delete(s.subscribers, id)
		}
	}
	delete(s.onlineConnCount, userID)
	var offlineBroadcast *ChatProfile
	var notifyConns []*ws.Conn
	if p := s.profiles[userID]; p != nil {
		p.LastSeenAt = time.Now()
		cp := *p
		cp.Online = false
		offlineBroadcast = &cp
		notifyConns = s.snapshotAllAuthenticatedConnsLocked()
	}
	s.mu.Unlock()

	revokedMsg, _ := json.Marshal(map[string]any{"type": "auth_revoked", "message": "当前账号已被管理员撤销或令牌已失效"})
	for _, c := range targets {
		_ = c.WriteText(revokedMsg)
		_ = c.Close()
	}
	if offlineBroadcast != nil {
		s.broadcast(notifyConns, map[string]any{"type": "chat_presence", "profile": offlineBroadcast})
	}
	return len(targets)
}

func (s *Service) snapshotAuthorizedConnsLocked(channelID string) []*ws.Conn {
	out := make([]*ws.Conn, 0, len(s.subscribers))
	for _, entry := range s.subscribers {
		if s.canReceiveWSLocked(entry, channelID) {
			out = append(out, entry.conn)
		}
	}
	return out
}

func (s *Service) snapshotMentionConnsLocked(channelID, senderID string, mentionAll bool, mentionUserIDs []string) []*ws.Conn {
	var out []*ws.Conn
	for _, entry := range s.subscribers {
		if entry.userID == "" || entry.userID == senderID {
			continue
		}
		if !s.canReceiveWSLocked(entry, channelID) {
			continue
		}
		if mentionAll || containsUser(mentionUserIDs, entry.userID) {
			out = append(out, entry.conn)
		}
	}
	return out
}

func (s *Service) snapshotAllAuthenticatedConnsLocked() []*ws.Conn {
	out := make([]*ws.Conn, 0, len(s.subscribers))
	for _, entry := range s.subscribers {
		if s.mode == "local" || entry.userID != "" {
			out = append(out, entry.conn)
		}
	}
	return out
}

func (s *Service) snapshotUserConnsLocked(userIDs ...string) []*ws.Conn {
	if len(userIDs) == 0 {
		return nil
	}
	wanted := make(map[string]struct{}, len(userIDs))
	for _, uid := range userIDs {
		if trimmed := strings.TrimSpace(uid); trimmed != "" {
			wanted[trimmed] = struct{}{}
		}
	}
	var out []*ws.Conn
	for _, entry := range s.subscribers {
		if _, ok := wanted[entry.userID]; ok {
			out = append(out, entry.conn)
		}
	}
	return out
}

func (s *Service) broadcast(conns []*ws.Conn, payload any) {
	if len(conns) == 0 {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	for _, c := range conns {
		_ = c.WriteText(raw)
	}
}

// appendJournal writes an O(1) append-only JSONL record outside s.mu (zero read/write lock blocking)
// and closes the file descriptor immediately so Windows temporary directories never hold locks.
func (s *Service) appendJournal(rec journalRecord) {
	if s.relayOnly && !relayPersistsOp(rec.Op) {
		return
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')

	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	f, err := os.OpenFile(s.journalFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()
}

func (s *Service) loadState() int {
	// 1. Load compacted snapshot if present; otherwise migrate legacy chat_stream_v6.json if present
	if raw, err := os.ReadFile(s.snapshotFile); err == nil && len(raw) > 0 {
		var snap snapshotDump
		if json.Unmarshal(raw, &snap) == nil {
			s.nextSeq = snap.NextSeq
			for ch, msgs := range snap.ByChannel {
				for _, m := range msgs {
					m.ChannelID = ch
					s.insertMessageLocked(m)
					if m.SeqID > s.nextSeq {
						s.nextSeq = m.SeqID
					}
				}
			}
			for k, g := range snap.Groups {
				if g != nil {
					s.groups[k] = g
					s.groupShortIndex[g.ID] = k
				}
			}
			for k, p := range snap.DMPeers {
				s.dmPeers[k] = p
			}
			for u, cm := range snap.ReadCursors {
				s.readCursors[u] = cm
			}
			for u, p := range snap.Profiles {
				if p != nil {
					p.Online = false
					s.profiles[u] = p
				}
			}
			for k, ov := range snap.DiceOverrides {
				if ov != nil {
					s.diceOverrides[k] = ov
				}
			}
			for fid, meta := range snap.Media {
				if meta != nil {
					s.media[fid] = meta
				}
			}
		}
	} else if legacyRaw, err := os.ReadFile(s.legacyFile); err == nil && len(legacyRaw) > 0 {
		var legacy struct {
			NextSeq  int64     `json:"nextSeq"`
			Messages []Message `json:"messages"`
		}
		if json.Unmarshal(legacyRaw, &legacy) == nil {
			s.nextSeq = legacy.NextSeq
			for _, m := range legacy.Messages {
				if m.ChannelID == "" {
					m.ChannelID = "group:all"
				}
				s.insertMessageLocked(m)
				if m.SeqID > s.nextSeq {
					s.nextSeq = m.SeqID
				}
			}
		}
	}

	// 2. Replay append-only WAL journal
	ops := 0
	jf, err := os.Open(s.journalFile)
	if err != nil {
		return 0
	}
	defer jf.Close()

	scanner := bufio.NewScanner(jf)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		rawLine := scanner.Bytes()
		if len(rawLine) == 0 {
			continue
		}
		var rec journalRecord
		if json.Unmarshal(rawLine, &rec) != nil {
			continue
		}
		ops++
		switch rec.Op {
		case "msg":
			if rec.Message != nil {
				m := *rec.Message
				if _, exists := s.msgIndex[m.ID]; !exists {
					s.insertMessageLocked(m)
					if m.SeqID > s.nextSeq {
						s.nextSeq = m.SeqID
					}
				}
			}
		case "burst":
			for _, m := range rec.Messages {
				if _, exists := s.msgIndex[m.ID]; !exists {
					s.insertMessageLocked(m)
					if m.SeqID > s.nextSeq {
						s.nextSeq = m.SeqID
					}
				}
			}
		case "recall":
			if loc, ok := s.msgIndex[rec.MessageID]; ok {
				msg := &s.byChannel[loc.channelID][loc.idx]
				recaller := strings.TrimSpace(rec.UserID)
				if recaller == "" {
					recaller = strings.TrimSpace(msg.DisplayName)
				}
				if recaller == "" {
					recaller = "成员"
				}
				msg.Recalled = true
				msg.RecalledBy = recaller
				msg.Text = fmt.Sprintf("%s 撤回了一条消息", recaller)
				msg.Transcript = ""
				msg.MediaKind = ""
				msg.MediaURL = ""
				msg.MediaFileID = ""
				msg.MediaName = ""
				msg.StickerCode = ""
				msg.ReplyPreview = nil
			}
		case "group":
			if rec.Group != nil {
				cp := cloneCustomGroup(rec.Group)
				s.groups[cp.ChannelID] = cp
				s.groupShortIndex[cp.ID] = cp.ChannelID
			}
		case "profile":
			if rec.Profile != nil {
				cp := *rec.Profile
				cp.Online = false
				s.profiles[cp.UserID] = &cp
			}
		case "read":
			if rec.UserID != "" && rec.ChannelID != "" {
				if s.readCursors[rec.UserID] == nil {
					s.readCursors[rec.UserID] = make(map[string]int64)
				}
				if rec.SeqID > s.readCursors[rec.UserID][rec.ChannelID] {
					s.readCursors[rec.UserID][rec.ChannelID] = rec.SeqID
				}
			}
		case "dice_set":
			if rec.TargetKey != "" && rec.DiceOverride != nil {
				cp := *rec.DiceOverride
				s.diceOverrides[rec.TargetKey] = &cp
			}
		case "dice_clear":
			if rec.TargetKey != "" {
				delete(s.diceOverrides, rec.TargetKey)
			}
		case "media":
			if rec.Media != nil {
				cp := *rec.Media
				s.media[cp.FileID] = &cp
			}
		}
	}
	return ops
}

func (s *Service) compactSnapshot() error {
	s.mu.RLock()
	trimmedByChannel := make(map[string][]Message, len(s.byChannel))
	mediaDump := s.media
	readDump := s.readCursors
	if s.relayOnly {
		mediaDump = map[string]*MediaMeta{}
		readDump = map[string]map[string]int64{}
	}
	for ch, msgs := range s.byChannel {
		if s.relayOnly {
			break
		}
		if len(msgs) > 25000 {
			msgs = msgs[len(msgs)-25000:]
		}
		cp := make([]Message, len(msgs))
		copy(cp, msgs)
		trimmedByChannel[ch] = cp
	}
	snap := snapshotDump{
		NextSeq:       s.nextSeq,
		ByChannel:     trimmedByChannel,
		Groups:        s.groups,
		DMPeers:       s.dmPeers,
		ReadCursors:   readDump,
		Profiles:      s.profiles,
		DiceOverrides: s.diceOverrides,
		Media:         mediaDump,
	}
	raw, err := json.Marshal(snap)
	s.mu.RUnlock()
	if err != nil {
		return err
	}

	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	tmp := s.snapshotFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.snapshotFile); err != nil {
		return err
	}
	return os.WriteFile(s.journalFile, nil, 0o600)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// isSpoofedDiceText strips zero-width/format chars (\u200B-\u200F, \uFEFF, \u2060, etc.), control chars,
// variation selectors, and whitespace, normalizes ASCII ':' to fullwidth '：', and blocks forged dice strings.
func isSpoofedDiceText(raw string) bool {
	if raw == "" {
		return false
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if r >= 0xFE00 && r <= 0xFE0F {
			continue
		}
		if r == ':' {
			b.WriteRune('：')
			continue
		}
		b.WriteRune(r)
	}
	norm := b.String()
	return strings.Contains(norm, "🎲掷骰子：") || strings.Contains(norm, "掷骰子：")
}

// SetLobbyJoined changes only the caller's public lobby membership.
func (s *Service) SetLobbyJoined(actor Actor, joined bool) error {
	uid := actor.UserID
	if uid == "" {
		return ErrChannelForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]bool, len(s.lobbyLeft))
	for id, left := range s.lobbyLeft {
		if left {
			next[id] = true
		}
	}
	if joined {
		delete(next, uid)
	} else {
		next[uid] = true
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	path := s.friendsFile + ".lobby"
	if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		return err
	}
	s.lobbyLeft = next
	return nil
}
