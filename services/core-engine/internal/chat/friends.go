package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	reChatCNPhone   = regexp.MustCompile(`^1[3-9]\d{9}$`)
	reChatE164Phone = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)
)

// PersonalPeer represents a personal account card synchronized from auth / LAN discovery.
// Raw Phone is never serialized in JSON outputs; PhoneMasked is always exposed instead.
type PersonalPeer struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	Signature   string `json:"signature,omitempty"`
	FriendCode  string `json:"friendCode,omitempty"`
	Phone       string `json:"-"`
	PhoneMasked string `json:"phoneMasked,omitempty"`
}

// FriendRelation represents one directional edge of a bidirectional friendship.
type FriendRelation struct {
	UserID    string    `json:"userId"`
	FriendID  string    `json:"friendId"`
	Remark    string    `json:"remark,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// FriendRequest represents a friend invitation created via search, friend code, or LAN discovery.
type FriendRequest struct {
	ID             string     `json:"id"`
	FromUserID     string     `json:"fromUserId"`
	FromName       string     `json:"fromName"`
	FromAvatar     string     `json:"fromAvatar,omitempty"`
	FromFriendCode string     `json:"fromFriendCode,omitempty"`
	ToUserID       string     `json:"toUserId"`
	Greeting       string     `json:"greeting,omitempty"`
	Source         string     `json:"source"` // "search" | "lan" | "friend_code"
	Status         string     `json:"status"` // "pending" | "accepted" | "rejected"
	CreatedAt      time.Time  `json:"createdAt"`
	HandledAt      *time.Time `json:"handledAt,omitempty"`
}

// UserSearchResult is returned by SearchUsers with friendship/request status and strictly masked phone.
type UserSearchResult struct {
	UserID        string `json:"userId"`
	Username      string `json:"username"`
	DisplayName   string `json:"displayName"`
	AvatarURL     string `json:"avatarUrl,omitempty"`
	Signature     string `json:"signature,omitempty"`
	FriendCode    string `json:"friendCode,omitempty"`
	PhoneMasked   string `json:"phoneMasked,omitempty"`
	Online        bool   `json:"online"`
	IsFriend      bool   `json:"isFriend"`
	RequestStatus string `json:"requestStatus"` // "" | "pending_outgoing" | "pending_incoming" | "accepted"
	RequestID     string `json:"requestId,omitempty"`
}

// FriendProfile represents a confirmed personal friend along with their 1v1 DM channel ID.
type FriendProfile struct {
	UserID      string    `json:"userId"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Remark      string    `json:"remark,omitempty"`
	AvatarURL   string    `json:"avatarUrl,omitempty"`
	Signature   string    `json:"signature,omitempty"`
	FriendCode  string    `json:"friendCode,omitempty"`
	PhoneMasked string    `json:"phoneMasked,omitempty"`
	Online      bool      `json:"online"`
	ChannelID   string    `json:"channelId"`
	CreatedAt   time.Time `json:"createdAt"`
}

type friendsStoreDump struct {
	Relations map[string]map[string]*FriendRelation `json:"relations"`
	Requests  map[string]*FriendRequest             `json:"requests"`
	Peers     map[string]*PersonalPeer              `json:"peers"`
}

func normalizeChatPhone(raw string) (string, bool) {
	clean := strings.TrimSpace(raw)
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	if clean == "" {
		return "", false
	}
	if strings.HasPrefix(clean, "+86") {
		cn := strings.TrimPrefix(clean, "+86")
		if reChatCNPhone.MatchString(cn) {
			return cn, true
		}
		return "", false
	}
	if strings.HasPrefix(clean, "86") && len(clean) == 13 && reChatCNPhone.MatchString(clean[2:]) {
		return clean[2:], true
	}
	if reChatCNPhone.MatchString(clean) || reChatE164Phone.MatchString(clean) {
		return clean, true
	}
	return "", false
}

func maskChatPhone(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if norm, ok := normalizeChatPhone(p); ok {
		p = norm
	}
	if len(p) == 11 && reChatCNPhone.MatchString(p) {
		return p[:3] + "****" + p[7:]
	}
	if len(p) >= 8 {
		return p[:3] + "****" + p[len(p)-4:]
	}
	if len(p) >= 5 {
		return p[:2] + "****" + p[len(p)-2:]
	}
	return "****"
}

func normalizeFriendSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "lan":
		return "lan"
	case "friend_code":
		return "friend_code"
	default:
		return "search"
	}
}

func (s *Service) loadFriendsState() {
	if s.friendsFile == "" {
		return
	}
	raw, err := os.ReadFile(s.friendsFile)
	if err != nil || len(raw) == 0 {
		return
	}
	var dump friendsStoreDump
	if json.Unmarshal(raw, &dump) != nil {
		return
	}
	if dump.Relations != nil {
		for uid, rels := range dump.Relations {
			if uid == "" || rels == nil {
				continue
			}
			if s.friends[uid] == nil {
				s.friends[uid] = make(map[string]*FriendRelation)
			}
			for fid, rel := range rels {
				if fid == "" || rel == nil {
					continue
				}
				cp := *rel
				s.friends[uid][fid] = &cp
				if dmID, err := DirectChannelID(uid, fid); err == nil {
					a, b := uid, fid
					if a > b {
						a, b = b, a
					}
					s.dmPeers[dmID] = [2]string{a, b}
				}
			}
		}
	}
	if dump.Requests != nil {
		for id, req := range dump.Requests {
			if id != "" && req != nil {
				cp := *req
				s.friendRequests[id] = &cp
			}
		}
	}
	if dump.Peers != nil {
		for uid, p := range dump.Peers {
			if uid != "" && p != nil {
				cp := *p
				cp.UserID = uid
				s.personalIndex[uid] = &cp
			}
		}
	}
}

func (s *Service) marshalFriendsStateLocked() ([]byte, error) {
	return json.MarshalIndent(friendsStoreDump{
		Relations: s.friends,
		Requests:  s.friendRequests,
		Peers:     s.personalIndex,
	}, "", "  ")
}

func (s *Service) writeFriendsBytes(raw []byte) error {
	if s.friendsFile == "" || len(raw) == 0 {
		return nil
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	tmp := s.friendsFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.friendsFile)
}

// SyncPersonalUser synchronizes a personal account's latest profile (avatar, nickname, signature,
// friendCode, phone) into the chat directory and profile cache.
func (s *Service) SyncPersonalUser(card PersonalPeer) {
	uid := strings.TrimSpace(card.UserID)
	if uid == "" {
		return
	}

	s.mu.Lock()
	s.syncPersonalUserLocked(card)
	raw, err := s.marshalFriendsStateLocked()
	s.mu.Unlock()
	if err == nil {
		_ = s.writeFriendsBytes(raw)
	}
}

func (s *Service) syncPersonalUserLocked(card PersonalPeer) {
	uid := strings.TrimSpace(card.UserID)
	if uid == "" {
		return
	}
	existing := s.personalIndex[uid]
	if existing == nil {
		existing = &PersonalPeer{UserID: uid}
		s.personalIndex[uid] = existing
	}
	if v := strings.TrimSpace(card.Username); v != "" {
		existing.Username = v
	}
	if v := strings.TrimSpace(card.DisplayName); v != "" {
		existing.DisplayName = v
	}
	if v := strings.TrimSpace(card.AvatarURL); v != "" {
		existing.AvatarURL = v
	}
	if card.Signature != "" {
		existing.Signature = truncateRunes(card.Signature, 120)
	}
	if v := strings.TrimSpace(card.FriendCode); v != "" {
		existing.FriendCode = strings.ToUpper(v)
	}
	if v := strings.TrimSpace(card.Phone); v != "" {
		if norm, ok := normalizeChatPhone(v); ok {
			existing.Phone = norm
			existing.PhoneMasked = maskChatPhone(norm)
		} else {
			existing.Phone = v
			existing.PhoneMasked = maskChatPhone(v)
		}
	} else if v := strings.TrimSpace(card.PhoneMasked); v != "" {
		existing.PhoneMasked = v
	}

	// Keep ChatProfile synced without injecting legacy company group tags.
	p := s.profiles[uid]
	now := s.now()
	if p == nil {
		disp := existing.DisplayName
		if disp == "" {
			disp = existing.Username
		}
		if disp == "" {
			disp = uid
		}
		p = &ChatProfile{
			UserID:      uid,
			Username:    existing.Username,
			DisplayName: disp,
			Role:        "member",
			AvatarURL:   existing.AvatarURL,
			Signature:   existing.Signature,
			FriendCode:  existing.FriendCode,
			PhoneMasked: existing.PhoneMasked,
			StatusText:  "在线",
			LastSeenAt:  now,
			UpdatedAt:   now,
		}
		s.profiles[uid] = p
	} else {
		if existing.Username != "" {
			p.Username = existing.Username
		}
		if existing.DisplayName != "" {
			p.DisplayName = existing.DisplayName
		}
		if existing.AvatarURL != "" {
			p.AvatarURL = existing.AvatarURL
		}
		if existing.Signature != "" {
			p.Signature = existing.Signature
		}
		if existing.FriendCode != "" {
			p.FriendCode = existing.FriendCode
		}
		if existing.PhoneMasked != "" {
			p.PhoneMasked = existing.PhoneMasked
		}
		p.UpdatedAt = now
	}
}

func (s *Service) isFriendLocked(userA, userB string) bool {
	if userA == "" || userB == "" {
		return false
	}
	m := s.friends[userA]
	if m == nil {
		return false
	}
	_, ok := m[userB]
	return ok
}

// IsFriend returns whether two users have a confirmed bidirectional friendship.
func (s *Service) IsFriend(userA, userB string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isFriendLocked(strings.TrimSpace(userA), strings.TrimSpace(userB))
}

func (s *Service) requestRelationStatusLocked(requesterID, targetID string) (status string, reqID string) {
	if s.isFriendLocked(requesterID, targetID) {
		return "accepted", ""
	}
	for _, r := range s.friendRequests {
		if r == nil || r.Status != "pending" {
			continue
		}
		if r.FromUserID == requesterID && r.ToUserID == targetID {
			return "pending_outgoing", r.ID
		}
		if r.FromUserID == targetID && r.ToUserID == requesterID {
			return "pending_incoming", r.ID
		}
	}
	return "", ""
}

func (s *Service) gatherAllPeersLocked() map[string]*PersonalPeer {
	peers := make(map[string]*PersonalPeer)
	merge := func(p PersonalPeer) {
		uid := strings.TrimSpace(p.UserID)
		if uid == "" {
			return
		}
		cur := peers[uid]
		if cur == nil {
			cp := p
			cp.UserID = uid
			if cp.Phone != "" && cp.PhoneMasked == "" {
				cp.PhoneMasked = maskChatPhone(cp.Phone)
			}
			peers[uid] = &cp
			return
		}
		if p.Username != "" {
			cur.Username = p.Username
		}
		if p.DisplayName != "" {
			cur.DisplayName = p.DisplayName
		}
		if p.AvatarURL != "" {
			cur.AvatarURL = p.AvatarURL
		}
		if p.Signature != "" {
			cur.Signature = p.Signature
		}
		if p.FriendCode != "" {
			cur.FriendCode = strings.ToUpper(p.FriendCode)
		}
		if p.Phone != "" {
			cur.Phone = p.Phone
			cur.PhoneMasked = maskChatPhone(p.Phone)
		} else if p.PhoneMasked != "" && cur.PhoneMasked == "" {
			cur.PhoneMasked = p.PhoneMasked
		}
	}

	if s.userDirectory != nil {
		for _, d := range s.userDirectory() {
			if d.UserID == "" {
				continue
			}
			normP := d.Phone
			if np, ok := normalizeChatPhone(d.Phone); ok {
				normP = np
			}
			merge(PersonalPeer{
				UserID:      d.UserID,
				Username:    d.Username,
				DisplayName: d.DisplayName,
				AvatarURL:   d.AvatarURL,
				Signature:   d.Signature,
				FriendCode:  strings.ToUpper(d.FriendCode),
				Phone:       normP,
				PhoneMasked: maskChatPhone(normP),
			})
		}
	}
	for uid, p := range s.profiles {
		if p == nil || uid == "" {
			continue
		}
		merge(PersonalPeer{
			UserID:      uid,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			AvatarURL:   p.AvatarURL,
			Signature:   p.Signature,
			FriendCode:  strings.ToUpper(p.FriendCode),
			PhoneMasked: p.PhoneMasked,
		})
	}
	for _, p := range s.personalIndex {
		if p != nil {
			merge(*p)
		}
	}
	if s.lanDiscovery != nil {
		for _, lp := range s.lanDiscovery.Peers("") {
			merge(PersonalPeer{
				UserID:      lp.UserID,
				Username:    lp.Username,
				DisplayName: lp.DisplayName,
				AvatarURL:   lp.AvatarURL,
				FriendCode:  strings.ToUpper(lp.FriendCode),
			})
		}
	}
	return peers
}

// SearchUsers searches personal users by username, displayName, friendCode (HH-XXXXXX), or exact phone number.
// Returned results always include isFriend/requestStatus and strictly mask phone numbers (e.g. 138****8888).
func (s *Service) SearchUsers(requesterID, query string) []UserSearchResult {
	q := strings.TrimSpace(query)
	if q == "" {
		return []UserSearchResult{}
	}
	reqUID := strings.TrimSpace(requesterID)
	qLower := strings.ToLower(q)
	qUpper := strings.ToUpper(q)
	qCompactCode := strings.ReplaceAll(qUpper, "-", "")
	qPhone, phoneOK := normalizeChatPhone(q)

	type scored struct {
		item  UserSearchResult
		score int
	}

	s.mu.RLock()
	peers := s.gatherAllPeersLocked()
	var matched []scored
	for uid, peer := range peers {
		if uid == "" || uid == reqUID {
			continue
		}
		if s.mode == "server" && uid == "local-admin" {
			continue
		}

		score := 0
		fcUpper := strings.ToUpper(peer.FriendCode)
		fcCompact := strings.ReplaceAll(fcUpper, "-", "")
		unameLower := strings.ToLower(peer.Username)
		dispLower := strings.ToLower(peer.DisplayName)

		switch {
		case fcUpper != "" && (fcUpper == qUpper || fcCompact == qCompactCode):
			score = 100
		case phoneOK && peer.Phone != "" && peer.Phone == qPhone:
			score = 95
		case unameLower != "" && unameLower == qLower:
			score = 90
		case dispLower != "" && dispLower == qLower:
			score = 85
		case (unameLower != "" && strings.Contains(unameLower, qLower)) ||
			(dispLower != "" && strings.Contains(dispLower, qLower)):
			score = 60
		case len(qCompactCode) >= 4 && fcCompact != "" && strings.Contains(fcCompact, qCompactCode):
			score = 50
		}

		if score == 0 {
			continue
		}

		isFr := s.isFriendLocked(reqUID, uid)
		reqStatus, reqID := s.requestRelationStatusLocked(reqUID, uid)
		masked := peer.PhoneMasked
		if masked == "" && peer.Phone != "" {
			masked = maskChatPhone(peer.Phone)
		}
		disp := peer.DisplayName
		if disp == "" {
			disp = peer.Username
		}
		if disp == "" {
			disp = uid
		}

		matched = append(matched, scored{
			score: score,
			item: UserSearchResult{
				UserID:        uid,
				Username:      peer.Username,
				DisplayName:   disp,
				AvatarURL:     peer.AvatarURL,
				Signature:     peer.Signature,
				FriendCode:    peer.FriendCode,
				PhoneMasked:   masked,
				Online:        s.onlineConnCount[uid] > 0,
				IsFriend:      isFr,
				RequestStatus: reqStatus,
				RequestID:     reqID,
			},
		})
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].score != matched[j].score {
			return matched[i].score > matched[j].score
		}
		if matched[i].item.Online != matched[j].item.Online {
			return matched[i].item.Online
		}
		return matched[i].item.DisplayName < matched[j].item.DisplayName
	})

	if len(matched) > 30 {
		matched = matched[:30]
	}
	out := make([]UserSearchResult, 0, len(matched))
	for _, m := range matched {
		out = append(out, m.item)
	}
	return out
}

// SendFriendRequest creates a friend request after enforcing self-check, already-friends idempotency,
// and duplicate-pending prevention, persisting to chat_friends.json and notifying the recipient over WebSocket.
func (s *Service) SendFriendRequest(from PersonalPeer, toUserID, greeting, source string) (*FriendRequest, error) {
	fromID := strings.TrimSpace(from.UserID)
	toID := strings.TrimSpace(toUserID)
	if fromID == "" || toID == "" {
		return nil, fmt.Errorf("发起者与目标用户 ID 不能为空")
	}
	if fromID == toID {
		return nil, ErrFriendSelfForbidden
	}

	cleanGreeting := truncateRunes(greeting, 80)
	cleanSource := normalizeFriendSource(source)

	s.mu.Lock()
	s.syncPersonalUserLocked(from)

	if s.isFriendLocked(fromID, toID) {
		s.mu.Unlock()
		return nil, ErrAlreadyFriends
	}
	for _, existing := range s.friendRequests {
		if existing != nil && existing.Status == "pending" && existing.FromUserID == fromID && existing.ToUserID == toID {
			cp := *existing
			s.mu.Unlock()
			return &cp, ErrFriendRequestExists
		}
	}

	fromPeer := s.personalIndex[fromID]
	fromName := strings.TrimSpace(from.DisplayName)
	fromAvatar := strings.TrimSpace(from.AvatarURL)
	fromCode := strings.ToUpper(strings.TrimSpace(from.FriendCode))
	if fromPeer != nil {
		if fromName == "" {
			fromName = fromPeer.DisplayName
		}
		if fromName == "" {
			fromName = fromPeer.Username
		}
		if fromAvatar == "" {
			fromAvatar = fromPeer.AvatarURL
		}
		if fromCode == "" {
			fromCode = fromPeer.FriendCode
		}
	}
	if fromName == "" {
		fromName = fromID
	}

	now := s.now()
	req := &FriendRequest{
		ID:             "freq_" + randHex(8),
		FromUserID:     fromID,
		FromName:       fromName,
		FromAvatar:     fromAvatar,
		FromFriendCode: fromCode,
		ToUserID:       toID,
		Greeting:       cleanGreeting,
		Source:         cleanSource,
		Status:         "pending",
		CreatedAt:      now,
	}
	s.friendRequests[req.ID] = req
	reqCopy := *req
	raw, marshalErr := s.marshalFriendsStateLocked()
	notifyConns := s.snapshotUserConnsLocked(toID)
	s.mu.Unlock()

	if marshalErr == nil {
		_ = s.writeFriendsBytes(raw)
	}
	s.broadcast(notifyConns, map[string]any{
		"type":    "chat_friend_request",
		"request": reqCopy,
	})
	return &reqCopy, nil
}

// ListFriendRequests returns incoming and outgoing friend requests for userID (pending first, newest first).
func (s *Service) ListFriendRequests(userID string) (incoming []FriendRequest, outgoing []FriendRequest) {
	uid := strings.TrimSpace(userID)
	incoming = []FriendRequest{}
	outgoing = []FriendRequest{}
	if uid == "" {
		return incoming, outgoing
	}

	s.mu.RLock()
	for _, r := range s.friendRequests {
		if r == nil {
			continue
		}
		if r.ToUserID == uid {
			incoming = append(incoming, *r)
		} else if r.FromUserID == uid {
			outgoing = append(outgoing, *r)
		}
	}
	s.mu.RUnlock()

	sortReqs := func(list []FriendRequest) {
		sort.Slice(list, func(i, j int) bool {
			iPend := list[i].Status == "pending"
			jPend := list[j].Status == "pending"
			if iPend != jPend {
				return iPend
			}
			return list[i].CreatedAt.After(list[j].CreatedAt)
		})
	}
	sortReqs(incoming)
	sortReqs(outgoing)
	return incoming, outgoing
}

// RespondFriendRequest accepts or rejects a pending incoming friend request.
// When accepted, it establishes a bidirectional friendship, automatically creates/opens the 1v1 DM channel,
// persists to chat_friends.json, and notifies both peers over WebSocket.
func (s *Service) RespondFriendRequest(userID, requestID string, accept bool) (*FriendRequest, *Channel, error) {
	uid := strings.TrimSpace(userID)
	rid := strings.TrimSpace(requestID)
	if uid == "" || rid == "" {
		return nil, nil, ErrFriendRequestNotFound
	}

	s.mu.Lock()
	req := s.friendRequests[rid]
	if req == nil {
		s.mu.Unlock()
		return nil, nil, ErrFriendRequestNotFound
	}
	if req.ToUserID != uid {
		s.mu.Unlock()
		return nil, nil, ErrFriendRequestForbidden
	}
	if req.Status != "pending" {
		s.mu.Unlock()
		return nil, nil, ErrFriendRequestNotFound
	}

	now := s.now()
	req.HandledAt = &now

	if !accept {
		req.Status = "rejected"
		reqCopy := *req
		raw, marshalErr := s.marshalFriendsStateLocked()
		conns := s.snapshotUserConnsLocked(req.FromUserID, req.ToUserID)
		s.mu.Unlock()
		if marshalErr == nil {
			_ = s.writeFriendsBytes(raw)
		}
		s.broadcast(conns, map[string]any{
			"type":    "chat_friend_updated",
			"action":  "rejected",
			"request": reqCopy,
		})
		return &reqCopy, nil, nil
	}

	// Accept: create bidirectional friendship + auto-open 1v1 DM channel!
	req.Status = "accepted"
	// Also resolve any reverse pending request between the same pair.
	for _, other := range s.friendRequests {
		if other != nil && other.Status == "pending" && other.FromUserID == req.ToUserID && other.ToUserID == req.FromUserID {
			other.Status = "accepted"
			other.HandledAt = &now
		}
	}

	if s.friends[req.FromUserID] == nil {
		s.friends[req.FromUserID] = make(map[string]*FriendRelation)
	}
	if s.friends[req.ToUserID] == nil {
		s.friends[req.ToUserID] = make(map[string]*FriendRelation)
	}
	s.friends[req.FromUserID][req.ToUserID] = &FriendRelation{
		UserID:    req.FromUserID,
		FriendID:  req.ToUserID,
		CreatedAt: now,
	}
	s.friends[req.ToUserID][req.FromUserID] = &FriendRelation{
		UserID:    req.ToUserID,
		FriendID:  req.FromUserID,
		CreatedAt: now,
	}

	dmID, _ := DirectChannelID(req.FromUserID, req.ToUserID)
	a, b := req.FromUserID, req.ToUserID
	if a > b {
		a, b = b, a
	}
	if dmID != "" {
		s.dmPeers[dmID] = [2]string{a, b}
	}

	peerName := req.FromName
	if peerName == "" {
		peerName = req.FromUserID
	}
	if peer := s.personalIndex[req.FromUserID]; peer != nil && peer.DisplayName != "" {
		peerName = peer.DisplayName
	} else if prof := s.profiles[req.FromUserID]; prof != nil && prof.DisplayName != "" {
		peerName = prof.DisplayName
	}

	dmCh := Channel{
		ID:         dmID,
		Name:       peerName,
		Kind:       "direct",
		PeerUserID: req.FromUserID,
		PeerOnline: s.onlineConnCount[req.FromUserID] > 0,
	}
	s.populateChannelStatsLocked(&dmCh, uid)

	reqCopy := *req
	raw, marshalErr := s.marshalFriendsStateLocked()
	conns := s.snapshotUserConnsLocked(req.FromUserID, req.ToUserID)
	s.mu.Unlock()

	if marshalErr == nil {
		_ = s.writeFriendsBytes(raw)
	}
	s.broadcast(conns, map[string]any{
		"type":      "chat_friend_updated",
		"action":    "accepted",
		"request":   reqCopy,
		"channelId": dmID,
		"channel":   dmCh,
	})
	return &reqCopy, &dmCh, nil
}

// ListFriends returns all confirmed friends of userID with latest avatar, friendCode, masked phone,
// live online indicator, and canonical 1v1 DM channelId.
func (s *Service) ListFriends(userID string) []FriendProfile {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return []FriendProfile{}
	}

	s.mu.RLock()
	rels := s.friends[uid]
	if len(rels) == 0 {
		s.mu.RUnlock()
		return []FriendProfile{}
	}
	peers := s.gatherAllPeersLocked()
	out := make([]FriendProfile, 0, len(rels))
	for fid, rel := range rels {
		if rel == nil || fid == "" {
			continue
		}
		dmID, _ := DirectChannelID(uid, fid)
		fp := FriendProfile{
			UserID:      fid,
			DisplayName: fid,
			Remark:      rel.Remark,
			Online:      s.onlineConnCount[fid] > 0,
			ChannelID:   dmID,
			CreatedAt:   rel.CreatedAt,
		}
		if peer := peers[fid]; peer != nil {
			fp.Username = peer.Username
			if peer.DisplayName != "" {
				fp.DisplayName = peer.DisplayName
			} else if peer.Username != "" {
				fp.DisplayName = peer.Username
			}
			fp.AvatarURL = peer.AvatarURL
			fp.Signature = peer.Signature
			fp.FriendCode = peer.FriendCode
			if peer.PhoneMasked != "" {
				fp.PhoneMasked = peer.PhoneMasked
			} else if peer.Phone != "" {
				fp.PhoneMasked = maskChatPhone(peer.Phone)
			}
		}
		out = append(out, fp)
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].DisplayName < out[j].DisplayName
	})
	return out
}

// RemoveFriend removes the bidirectional friendship between userID and friendID.
func (s *Service) RemoveFriend(userID, friendID string) error {
	uid := strings.TrimSpace(userID)
	fid := strings.TrimSpace(friendID)
	if uid == "" || fid == "" {
		return ErrFriendNotFound
	}

	s.mu.Lock()
	if !s.isFriendLocked(uid, fid) && !s.isFriendLocked(fid, uid) {
		s.mu.Unlock()
		return ErrFriendNotFound
	}
	if s.friends[uid] != nil {
		delete(s.friends[uid], fid)
	}
	if s.friends[fid] != nil {
		delete(s.friends[fid], uid)
	}
	raw, marshalErr := s.marshalFriendsStateLocked()
	conns := s.snapshotUserConnsLocked(uid, fid)
	s.mu.Unlock()

	if marshalErr == nil {
		_ = s.writeFriendsBytes(raw)
	}
	s.broadcast(conns, map[string]any{
		"type":     "chat_friend_updated",
		"action":   "removed",
		"userId":   uid,
		"friendId": fid,
	})
	return nil
}

// CreatePersonalGroup allows ANY regular personal user (no admin privilege required!) to freely create
// a group chat by selecting their friends (including friends added via account search or LAN discovery).
func (s *Service) CreatePersonalGroup(creator PersonalPeer, name string, friendIDs []string) (*Channel, error) {
	creatorID := strings.TrimSpace(creator.UserID)
	if creatorID == "" {
		return nil, ErrChannelForbidden
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("群聊名称不能为空")
	}
	if len([]rune(cleanName)) > 32 {
		cleanName = string([]rune(cleanName)[:32])
	}

	s.mu.Lock()
	s.syncPersonalUserLocked(creator)

	seen := map[string]bool{creatorID: true}
	members := []string{creatorID}
	for _, rawFID := range friendIDs {
		fid := strings.TrimSpace(rawFID)
		if fid == "" || seen[fid] {
			continue
		}
		if !s.isFriendLocked(creatorID, fid) {
			s.mu.Unlock()
			return nil, ErrNotFriendForGroup
		}
		seen[fid] = true
		members = append(members, fid)
	}

	now := s.now()
	shortID := randHex(6)
	channelID := "group:custom_" + shortID
	grp := &CustomGroup{
		ID:        shortID,
		ChannelID: channelID,
		Name:      cleanName,
		OwnerID:   creatorID,
		MemberIDs: members,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.groups[channelID] = cloneCustomGroup(grp)
	s.groupShortIndex[shortID] = channelID

	membersCopy := make([]string, len(members))
	copy(membersCopy, members)
	ch := Channel{
		ID:        channelID,
		GroupID:   shortID,
		Name:      cleanName,
		Kind:      "custom",
		OwnerID:   creatorID,
		MemberIDs: membersCopy,
	}
	s.populateChannelStatsLocked(&ch, creatorID)

	targets := s.snapshotAuthorizedConnsLocked(channelID)
	rawFriends, marshalErr := s.marshalFriendsStateLocked()
	s.mu.Unlock()

	if marshalErr == nil {
		_ = s.writeFriendsBytes(rawFriends)
	}
	s.appendJournal(journalRecord{Op: "group", Group: grp})
	s.broadcast(targets, map[string]any{"type": "chat_group_updated", "group": grp, "channel": ch})
	return &ch, nil
}

// InviteFriendsToGroup allows any current group member to invite their own confirmed friends into the group.
func (s *Service) InviteFriendsToGroup(actor Actor, groupOrChannelID string, friendIDs []string) (*Channel, error) {
	actorID := strings.TrimSpace(actor.UserID)
	key := strings.TrimSpace(groupOrChannelID)
	if actorID == "" {
		return nil, ErrChannelForbidden
	}
	if key == "" {
		return nil, ErrChannelNotFound
	}

	s.mu.Lock()
	canon := s.resolveCustomGroupKeyLocked(key)
	grp := s.groups[canon]
	if grp == nil || !grp.Active {
		s.mu.Unlock()
		return nil, ErrChannelNotFound
	}
	if !containsUser(grp.MemberIDs, actorID) && !actor.IsAdmin {
		s.mu.Unlock()
		return nil, ErrChannelForbidden
	}

	seen := make(map[string]bool, len(grp.MemberIDs))
	for _, m := range grp.MemberIDs {
		seen[m] = true
	}
	for _, rawFID := range friendIDs {
		fid := strings.TrimSpace(rawFID)
		if fid == "" || seen[fid] {
			continue
		}
		if !s.isFriendLocked(actorID, fid) {
			s.mu.Unlock()
			return nil, ErrNotFriendForGroup
		}
		seen[fid] = true
		grp.MemberIDs = append(grp.MemberIDs, fid)
	}
	grp.UpdatedAt = s.now()

	grpCopy := cloneCustomGroup(grp)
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
	s.populateChannelStatsLocked(&ch, actorID)
	targets := s.snapshotAuthorizedConnsLocked(canon)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "group", Group: grpCopy})
	s.broadcast(targets, map[string]any{"type": "chat_group_updated", "group": grpCopy, "channel": ch})
	return &ch, nil
}

// LeavePersonalGroup allows any member to leave a personal group.
// If the owner leaves, ownership transfers to the next member; if no members remain, the group is deactivated.
func (s *Service) LeavePersonalGroup(actor Actor, groupOrChannelID string) error {
	actorID := strings.TrimSpace(actor.UserID)
	key := strings.TrimSpace(groupOrChannelID)
	if actorID == "" {
		return ErrChannelForbidden
	}
	if key == "" {
		return ErrChannelNotFound
	}

	s.mu.Lock()
	canon := s.resolveCustomGroupKeyLocked(key)
	grp := s.groups[canon]
	if grp == nil || !grp.Active {
		s.mu.Unlock()
		return ErrChannelNotFound
	}
	if !containsUser(grp.MemberIDs, actorID) {
		s.mu.Unlock()
		return ErrChannelForbidden
	}

	prevMembers := make([]string, len(grp.MemberIDs))
	copy(prevMembers, grp.MemberIDs)

	nextMembers := make([]string, 0, len(grp.MemberIDs)-1)
	for _, m := range grp.MemberIDs {
		if m != actorID {
			nextMembers = append(nextMembers, m)
		}
	}
	grp.MemberIDs = nextMembers
	if len(nextMembers) == 0 {
		grp.Active = false
	} else if grp.OwnerID == actorID {
		grp.OwnerID = nextMembers[0]
	}
	grp.UpdatedAt = s.now()

	grpCopy := cloneCustomGroup(grp)
	targets := s.snapshotUserConnsLocked(prevMembers...)
	s.mu.Unlock()

	s.appendJournal(journalRecord{Op: "group", Group: grpCopy})
	s.broadcast(targets, map[string]any{
		"type":       "chat_group_updated",
		"group":      grpCopy,
		"leftUserId": actorID,
	})
	return nil
}

func (s *Service) resolveCustomGroupKeyLocked(key string) string {
	if _, c, isCustom := normalizeCustomChannelKey(key); isCustom {
		return c
	}
	if mapped, ok := s.groupShortIndex[key]; ok {
		return mapped
	}
	return "group:custom_" + key
}
