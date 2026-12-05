package ecosystem

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/ws"
)

var (
	ErrEcoForbidden = errors.New("权限不足：无权访问或修改其他成员的桌宠与观影记录")
	ErrEcoBadInput  = errors.New("参数校验失败")
	ErrEcoNotFound  = errors.New("指定的房间或角色不存在")
)

type Actor struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
}

// ============================================================================
// 1. Desktop Pet & Whale Musume (花花桌宠 & 鲸鱼娘 · Default 205px, 120~360px)
// ============================================================================

type PetCharacter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Author  string `json:"author"`
	License string `json:"license"`
	Frames  int    `json:"frames"`
	Avatar  string `json:"avatar"` // Emoji / archetype badge for crisp rendering
	Bundled bool   `json:"bundled"`
}

type DesktopPetConfig struct {
	UserID        string    `json:"userId"`
	Enabled       bool      `json:"enabled"`
	CharacterID   string    `json:"characterId"`
	CharacterName string    `json:"characterName"`
	Action        string    `json:"action"`  // idle | wave | jump | focus
	SizePx        int       `json:"sizePx"`  // Default 205, range 120..360
	TopMost       bool      `json:"topMost"` // Native TopMost overlay window
	UpdatedAt     time.Time `json:"updatedAt"`
}

func defaultPetConfig(userID string) *DesktopPetConfig {
	return &DesktopPetConfig{
		UserID:        userID,
		Enabled:       false,
		CharacterID:   "huahua-kitten",
		CharacterName: "花花灵动小猫 · 原生看板",
		Action:        "idle",
		SizePx:        205, // DESIGN.md 5.5.74 canonical default 205px!
		TopMost:       true,
		UpdatedAt:     time.Now(),
	}
}

func featuredPetCatalog() []PetCharacter {
	return []PetCharacter{
		{ID: "huahua-kitten", Name: "花花灵动小猫 · 原生看板", Source: "Huahua Studio", Author: "Huahua Toolbox Team", License: "MIT", Frames: 48, Avatar: "🐱", Bundled: true},
		{ID: "whale-musume", Name: "鲸鱼娘 · Whale Musume 深海伴侣", Source: "Whale Musume", Author: "Whale-Musume Contributors", License: "MIT", Frames: 60, Avatar: "🐋", Bundled: true},
		{ID: "corgi-companion", Name: "柯基元气伴侣 · 摇尾陪剪", Source: "Pet Library", Author: "cxian0928-afk", License: "MIT", Frames: 48, Avatar: "🐶", Bundled: true},
		{ID: "desk-otter", Name: "桌面治愈小水獭 · 抱贝壳", Source: "Pet Library", Author: "zihualiu1997", License: "MIT", Frames: 48, Avatar: "🦦", Bundled: true},
		{ID: "dsh-default", Name: "DSH 动画伙伴 · 待机呼吸休闲", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "✨", Bundled: true},
		{ID: "dsh-juggle", Name: "DSH 动画伙伴 · 三球抛接杂耍", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "🤹", Bundled: false},
		{ID: "dsh-gomoku", Name: "DSH 动画伙伴 · 专注下五子棋", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "⚫", Bundled: false},
		{ID: "dsh-lookaround", Name: "DSH 动画伙伴 · 机警东张西望", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "👀", Bundled: false},
		{ID: "dsh-mooncake", Name: "DSH 动画伙伴 · 赏月吃月饼", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "🥮", Bundled: false},
		{ID: "dsh-dance", Name: "DSH 动画伙伴 · 轻盈律动舞步", Source: "DSH Pet", Author: "PC2005-cloud / DSH Pet contributors", License: "MIT", Frames: 48, Avatar: "💃", Bundled: false},
	}
}

// ============================================================================
// 2. Entertainment Suite: MiniGames Journal + Film Player + Piik Screen Share
// ============================================================================

type GameScoreEntry struct {
	ID          string    `json:"id"`
	GameID      string    `json:"gameId"` // huahua_2048 | huahua_snake
	UserID      string    `json:"userId"`
	DisplayName string    `json:"displayName"`
	Score       int       `json:"score"`
	MaxTileOrLv int       `json:"maxTileOrLv,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type FilmWatchProgress struct {
	VideoKey     string    `json:"videoKey"`
	Title        string    `json:"title"`
	PositionSec  float64   `json:"positionSec"`
	DurationSec  float64   `json:"durationSec"`
	PlaybackRate float64   `json:"playbackRate"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type PiikRoomInfo struct {
	RoomID       string    `json:"roomId"`
	Title        string    `json:"title"`
	HostUserID   string    `json:"hostUserId"`
	HostName     string    `json:"hostName"`
	OnlinePeers  int       `json:"onlinePeers"`
	HasLiveFrame bool      `json:"hasLiveFrame"`
	CreatedAt    time.Time `json:"createdAt"`
}

type piikPeer struct {
	peerID      string
	userID      string
	displayName string
	conn        *ws.Conn
}

type piikRoomState struct {
	info        PiikRoomInfo
	peers       map[string]*piikPeer
	latestFrame []byte // Cached JSON frame message for instant late-joiner preview
}

type Config struct {
	DataDir            string
	Mode               string
	WorkspaceConfigDir string
	PetCatalogPath     string // Optional; auto-resolves portable config/pet-catalog.json
}

type persistentEcoState struct {
	PetConfigs    map[string]*DesktopPetConfig             `json:"petConfigs"`
	GameScores    []*GameScoreEntry                        `json:"gameScores"`
	FilmProgress  map[string]map[string]*FilmWatchProgress `json:"filmProgress"` // userId -> videoKey -> progress
	DdzRooms      map[string]*DdzRoom                      `json:"ddzRooms,omitempty"`
	MonopolyRooms map[string]*MonopolyRoom                 `json:"monopolyRooms,omitempty"`
}

type Service struct {
	mu             sync.RWMutex
	mode           string
	stateDir       string
	stateFile      string
	petCatalogPath string
	petOnce        sync.Once
	allPets        []PetCharacter
	piikMu         sync.Mutex
	piikRooms      map[string]*piikRoomState
	data           persistentEcoState
}

func NewService(cfg Config) (*Service, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	stateDir := filepath.Join(cfg.DataDir, "ecosystem_v6")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}
	catPath := strings.TrimSpace(cfg.PetCatalogPath)
	if catPath == "" {
		exePath, _ := os.Executable()
		exeDir := filepath.Dir(exePath)
		candidates := []string{}
		if strings.TrimSpace(cfg.WorkspaceConfigDir) != "" {
			candidates = append(candidates, filepath.Join(cfg.WorkspaceConfigDir, "pet-catalog.json"))
		}
		candidates = append(candidates,
			filepath.Join(exeDir, "config", "pet-catalog.json"),
			filepath.Join(".", "config", "pet-catalog.json"),
			filepath.Join("..", "..", "..", "config", "pet-catalog.json"),
			filepath.Join("..", "..", "..", "..", "config", "pet-catalog.json"),
		)
		for _, c := range candidates {
			if info, statErr := os.Stat(c); statErr == nil && !info.IsDir() {
				catPath = c
				break
			}
		}
	}

	s := &Service{
		mode:           mode,
		stateDir:       stateDir,
		stateFile:      filepath.Join(stateDir, "ecosystem_state.json"),
		petCatalogPath: catPath,
		piikRooms:      make(map[string]*piikRoomState),
		data: persistentEcoState{
			PetConfigs:    make(map[string]*DesktopPetConfig),
			GameScores:    make([]*GameScoreEntry, 0, 64),
			FilmProgress:  make(map[string]map[string]*FilmWatchProgress),
			DdzRooms:      make(map[string]*DdzRoom),
			MonopolyRooms: make(map[string]*MonopolyRoom),
		},
	}
	// Seed default Piik team room
	s.piikRooms["piik-studio-main"] = &piikRoomState{
		info: PiikRoomInfo{
			RoomID:     "piik-studio-main",
			Title:      "漫剧审片与剪辑低延迟桌面共享室",
			HostUserID: "local-admin",
			HostName:   "花花工作室公共大厅",
			CreatedAt:  time.Now(),
		},
		peers: make(map[string]*piikPeer),
	}
	_ = s.load()
	s.seedDefaultsIfEmpty()
	return s, nil
}

func (s *Service) checkUserOwnership(actor Actor, targetUserID string) (string, error) {
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		if s.mode == "server" {
			return "", ErrEcoForbidden
		}
		uid = "local-admin"
	}
	reqUID := strings.TrimSpace(targetUserID)
	if reqUID != "" && reqUID != uid {
		if s.mode == "server" {
			return "", ErrEcoForbidden
		}
		uid = reqUID
	}
	return uid, nil
}

// --- Desktop Pet Catalog & State ---

func (s *Service) ensurePetsLoaded() {
	s.petOnce.Do(func() {
		base := featuredPetCatalog()
		seen := make(map[string]bool)
		for _, p := range base {
			seen[p.ID] = true
		}
		if s.petCatalogPath != "" {
			if raw, err := os.ReadFile(s.petCatalogPath); err == nil {
				var ext []struct {
					ID      string `json:"id"`
					Name    string `json:"name"`
					Source  string `json:"source"`
					Author  string `json:"author"`
					License string `json:"license"`
					Frames  int    `json:"frames"`
					Bundled string `json:"bundled"`
				}
				if json.Unmarshal(raw, &ext) == nil {
					for _, e := range ext {
						if e.ID == "" || seen[e.ID] {
							continue
						}
						seen[e.ID] = true
						base = append(base, PetCharacter{
							ID:      e.ID,
							Name:    e.Name,
							Source:  defaultStrE(e.Source, "DSH Pet"),
							Author:  defaultStrE(e.Author, "Open Source Contributors"),
							License: defaultStrE(e.License, "MIT"),
							Frames:  maxIntE(12, e.Frames),
							Avatar:  "🐾",
							Bundled: e.Bundled != "",
						})
					}
				}
			}
		}
		s.allPets = base
	})
}

func (s *Service) SearchPets(query string, limit int) ([]PetCharacter, int) {
	s.ensurePetsLoaded()
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []PetCharacter
	matchedTotal := 0
	for _, p := range s.allPets {
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Source+" "+p.Author+" "+p.ID), q) {
			continue
		}
		matchedTotal++
		if len(out) < limit {
			out = append(out, p)
		}
	}
	return out, len(s.allPets)
}

func (s *Service) GetPetState(actor Actor, targetUserID string) (*DesktopPetConfig, error) {
	uid, err := s.checkUserOwnership(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, ok := s.data.PetConfigs[uid]
	if !ok {
		cfg = defaultPetConfig(uid)
		s.data.PetConfigs[uid] = cfg
		_ = s.saveLocked()
	}
	return cloneEco(cfg), nil
}

type UpdatePetRequest struct {
	TargetUserID string `json:"userId,omitempty"`
	Enabled      *bool  `json:"enabled,omitempty"`
	CharacterID  string `json:"characterId,omitempty"`
	Action       string `json:"action,omitempty"`
	SizePx       *int   `json:"sizePx,omitempty"`
	TopMost      *bool  `json:"topMost,omitempty"`
}

func (s *Service) UpdatePetState(actor Actor, req UpdatePetRequest) (*DesktopPetConfig, error) {
	uid, err := s.checkUserOwnership(actor, req.TargetUserID)
	if err != nil {
		return nil, err
	}
	s.ensurePetsLoaded()

	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, ok := s.data.PetConfigs[uid]
	if !ok {
		cfg = defaultPetConfig(uid)
		s.data.PetConfigs[uid] = cfg
	}

	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.CharacterID) != "" {
		cid := strings.TrimSpace(req.CharacterID)
		foundName := ""
		for _, p := range s.allPets {
			if p.ID == cid {
				foundName = p.Name
				break
			}
		}
		if foundName == "" {
			return nil, fmt.Errorf("%w: 未知的桌宠角色 %s", ErrEcoNotFound, cid)
		}
		cfg.CharacterID = cid
		cfg.CharacterName = foundName
	}
	if strings.TrimSpace(req.Action) != "" {
		act := strings.ToLower(strings.TrimSpace(req.Action))
		switch act {
		case "idle", "wave", "jump", "focus":
			cfg.Action = act
		default:
			return nil, fmt.Errorf("%w: 不支持的桌宠动作 %s", ErrEcoBadInput, act)
		}
	}
	if req.SizePx != nil {
		sz := *req.SizePx
		if sz < 120 {
			sz = 120
		}
		if sz > 360 {
			sz = 360
		}
		cfg.SizePx = sz
	}
	if req.TopMost != nil {
		cfg.TopMost = *req.TopMost
	}
	cfg.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return cloneEco(cfg), nil
}

// --- MiniGames Score Journal ---

var supportedGameIDs = map[string]bool{
	"huahua_2048":    true,
	"huahua_snake":   true,
	"doudizhu":       true,
	"board_monopoly": true,
	"tank_battle":    true,
	"match3":         true,
	"tetris":         true,
	"fc_emulator":    true,
}

func (s *Service) recordGameScoreLocked(actor Actor, gameID string, score, maxTileOrLv int) (*GameScoreEntry, error) {
	gid := strings.ToLower(strings.TrimSpace(gameID))
	if !supportedGameIDs[gid] {
		return nil, fmt.Errorf("%w: 不支持的游戏类型 %s", ErrEcoBadInput, gameID)
	}
	if score < -100_000 || score > 5_000_000 {
		return nil, fmt.Errorf("%w: 分数数值超出合法范围", ErrEcoBadInput)
	}
	uid := defaultStrE(actor.UserID, "local-admin")
	entry := &GameScoreEntry{
		ID:          "gsc_" + randHex(6),
		GameID:      gid,
		UserID:      uid,
		DisplayName: defaultStrE(actor.DisplayName, uid),
		Score:       score,
		MaxTileOrLv: maxTileOrLv,
		CreatedAt:   time.Now(),
	}
	s.data.GameScores = append(s.data.GameScores, entry)
	// Keep journal compact while preserving top records
	if len(s.data.GameScores) > 800 {
		sort.Slice(s.data.GameScores, func(i, j int) bool {
			return s.data.GameScores[i].Score > s.data.GameScores[j].Score
		})
		s.data.GameScores = s.data.GameScores[:500]
	}
	return entry, nil
}

func (s *Service) SubmitGameScore(actor Actor, gameID string, score, maxTileOrLv int) (*GameScoreEntry, map[string][]*GameScoreEntry, error) {
	s.mu.Lock()
	entry, err := s.recordGameScoreLocked(actor, gameID, score, maxTileOrLv)
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	_ = s.saveLocked()
	entryCopy := cloneEco(entry)
	boards := s.buildLeaderboardsLocked()
	s.mu.Unlock()

	return entryCopy, boards, nil
}

func (s *Service) GetLeaderboards() map[string][]*GameScoreEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.buildLeaderboardsLocked()
}

func (s *Service) buildLeaderboardsLocked() map[string][]*GameScoreEntry {
	boards := map[string][]*GameScoreEntry{
		"huahua_2048":    {},
		"huahua_snake":   {},
		"doudizhu":       {},
		"board_monopoly": {},
		"tank_battle":    {},
		"match3":         {},
		"tetris":         {},
		"fc_emulator":    {},
	}
	for _, sc := range s.data.GameScores {
		if sc == nil {
			continue
		}
		boards[sc.GameID] = append(boards[sc.GameID], cloneEco(sc))
	}
	for k, list := range boards {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Score != list[j].Score {
				return list[i].Score > list[j].Score
			}
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		})
		if len(list) > 15 {
			list = list[:15]
		}
		boards[k] = list
	}
	return boards
}

// --- Huahua Film Player Progress Memory ---

func (s *Service) ListFilmProgress(actor Actor, targetUserID string) ([]*FilmWatchProgress, error) {
	uid, err := s.checkUserOwnership(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.data.FilmProgress[uid]
	var out []*FilmWatchProgress
	for _, p := range m {
		out = append(out, cloneEco(p))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (s *Service) SaveFilmProgress(actor Actor, targetUserID string, in FilmWatchProgress) (*FilmWatchProgress, error) {
	uid, err := s.checkUserOwnership(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(in.VideoKey)
	if key == "" {
		return nil, fmt.Errorf("%w: 视频标识 videoKey 不能为空", ErrEcoBadInput)
	}
	if in.PositionSec < 0 {
		in.PositionSec = 0
	}
	if in.PlaybackRate <= 0 || in.PlaybackRate > 4.0 {
		in.PlaybackRate = 1.0
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.FilmProgress[uid] == nil {
		s.data.FilmProgress[uid] = make(map[string]*FilmWatchProgress)
	}
	rec := &FilmWatchProgress{
		VideoKey:     key,
		Title:        defaultStrE(in.Title, key),
		PositionSec:  in.PositionSec,
		DurationSec:  in.DurationSec,
		PlaybackRate: in.PlaybackRate,
		UpdatedAt:    time.Now(),
	}
	s.data.FilmProgress[uid][key] = rec
	_ = s.saveLocked()
	return cloneEco(rec), nil
}

// --- Piik Team Screen Share Signaling & Frame Relay Hub ---

func (s *Service) ListPiikRooms() []PiikRoomInfo {
	s.piikMu.Lock()
	defer s.piikMu.Unlock()
	var out []PiikRoomInfo
	for _, rm := range s.piikRooms {
		cp := rm.info
		cp.OnlinePeers = len(rm.peers)
		cp.HasLiveFrame = len(rm.latestFrame) > 0
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (s *Service) CreatePiikRoom(actor Actor, title string) (PiikRoomInfo, error) {
	t := strings.TrimSpace(title)
	if t == "" {
		return PiikRoomInfo{}, fmt.Errorf("%w: 屏幕共享房间名称不能为空", ErrEcoBadInput)
	}
	s.piikMu.Lock()
	defer s.piikMu.Unlock()
	roomID := "piik-" + randHex(4)
	rm := &piikRoomState{
		info: PiikRoomInfo{
			RoomID:     roomID,
			Title:      t,
			HostUserID: defaultStrE(actor.UserID, "local-admin"),
			HostName:   defaultStrE(actor.DisplayName, "主持人"),
			CreatedAt:  time.Now(),
		},
		peers: make(map[string]*piikPeer),
	}
	s.piikRooms[roomID] = rm
	return rm.info, nil
}

func (s *Service) ServePiikWS(conn *ws.Conn, actor Actor, rawRoomID string) {
	roomID := strings.TrimSpace(rawRoomID)
	if roomID == "" {
		roomID = "piik-studio-main"
	}
	peerID := "p_" + randHex(5)
	peer := &piikPeer{
		peerID:      peerID,
		userID:      defaultStrE(actor.UserID, "local-admin"),
		displayName: defaultStrE(actor.DisplayName, "团队成员"),
		conn:        conn,
	}

	s.piikMu.Lock()
	rm, exists := s.piikRooms[roomID]
	if !exists {
		rm = &piikRoomState{
			info: PiikRoomInfo{
				RoomID:     roomID,
				Title:      "临时共享房间 " + roomID,
				HostUserID: peer.userID,
				HostName:   peer.displayName,
				CreatedAt:  time.Now(),
			},
			peers: make(map[string]*piikPeer),
		}
		s.piikRooms[roomID] = rm
	}
	rm.peers[peerID] = peer
	cachedFrame := rm.latestFrame
	welcomePayload := s.buildPiikStatePayloadLocked(rm, peerID)
	s.piikMu.Unlock()

	_ = conn.WriteText(welcomePayload)
	if len(cachedFrame) > 0 {
		_ = conn.WriteText(cachedFrame)
	}
	s.broadcastPiikPeers(roomID)

	defer func() {
		s.piikMu.Lock()
		if r, ok := s.piikRooms[roomID]; ok {
			delete(r.peers, peerID)
		}
		s.piikMu.Unlock()
		_ = conn.Close()
		s.broadcastPiikPeers(roomID)
	}()

	for {
		rawMsg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if len(rawMsg) > 2*1024*1024 {
			continue
		}
		var env map[string]any
		if json.Unmarshal(rawMsg, &env) != nil {
			continue
		}
		msgType, _ := env["type"].(string)
		env["senderPeerId"] = peerID
		env["senderUserId"] = peer.userID
		env["senderName"] = peer.displayName
		env["timestamp"] = time.Now().UnixMilli()

		outBytes, err := json.Marshal(env)
		if err != nil {
			continue
		}

		targetPeerID, _ := env["targetPeerId"].(string)

		s.piikMu.Lock()
		r, ok := s.piikRooms[roomID]
		var recipients []*ws.Conn
		if ok {
			if msgType == "screen_frame" {
				r.latestFrame = outBytes
			} else if msgType == "stop_share" {
				r.latestFrame = nil
			}
			for pid, p := range r.peers {
				if pid == peerID {
					continue
				}
				if targetPeerID != "" && pid != targetPeerID {
					continue
				}
				recipients = append(recipients, p.conn)
			}
		}
		s.piikMu.Unlock()

		for _, rc := range recipients {
			_ = rc.WriteText(outBytes)
		}
	}
}

func (s *Service) DisconnectUser(userID string) {
	if strings.TrimSpace(userID) == "" {
		return
	}
	var toClose []*ws.Conn
	s.piikMu.Lock()
	for _, rm := range s.piikRooms {
		for pid, p := range rm.peers {
			if p.userID == userID {
				toClose = append(toClose, p.conn)
				delete(rm.peers, pid)
			}
		}
	}
	s.piikMu.Unlock()
	for _, c := range toClose {
		_ = c.Close()
	}
}

func (s *Service) buildPiikStatePayloadLocked(rm *piikRoomState, selfPeerID string) []byte {
	var peers []map[string]string
	for _, p := range rm.peers {
		peers = append(peers, map[string]string{
			"peerId":      p.peerID,
			"userId":      p.userID,
			"displayName": p.displayName,
		})
	}
	raw, _ := json.Marshal(map[string]any{
		"type":       "piik_welcome",
		"roomId":     rm.info.RoomID,
		"roomTitle":  rm.info.Title,
		"selfPeerId": selfPeerID,
		"peers":      peers,
	})
	return raw
}

func (s *Service) broadcastPiikPeers(roomID string) {
	s.piikMu.Lock()
	rm, ok := s.piikRooms[roomID]
	if !ok {
		s.piikMu.Unlock()
		return
	}
	var peers []map[string]string
	var conns []*ws.Conn
	for _, p := range rm.peers {
		peers = append(peers, map[string]string{
			"peerId":      p.peerID,
			"userId":      p.userID,
			"displayName": p.displayName,
		})
		conns = append(conns, p.conn)
	}
	s.piikMu.Unlock()

	msg, _ := json.Marshal(map[string]any{
		"type":   "piik_peers",
		"roomId": roomID,
		"peers":  peers,
	})
	for _, c := range conns {
		_ = c.WriteText(msg)
	}
}

// --- Persistence & Seed ---

func (s *Service) seedDefaultsIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data.GameScores) == 0 {
		now := time.Now()
		s.data.GameScores = []*GameScoreEntry{
			{ID: "gsc_seed_1", GameID: "huahua_2048", UserID: "seed-1", DisplayName: "陈子昂·剪辑组", Score: 2480, MaxTileOrLv: 256, CreatedAt: now.Add(-2 * time.Hour)},
			{ID: "gsc_seed_2", GameID: "huahua_2048", UserID: "seed-2", DisplayName: "苏沐晴·原画组", Score: 1640, MaxTileOrLv: 128, CreatedAt: now.Add(-1 * time.Hour)},
			{ID: "gsc_seed_3", GameID: "huahua_snake", UserID: "seed-3", DisplayName: "李星楠·后期组", Score: 320, MaxTileOrLv: 4, CreatedAt: now.Add(-90 * time.Minute)},
			{ID: "gsc_seed_4", GameID: "huahua_snake", UserID: "seed-4", DisplayName: "陆小棠·配音组", Score: 210, MaxTileOrLv: 3, CreatedAt: now.Add(-45 * time.Minute)},
		}
		_ = s.saveLocked()
	}
}

func (s *Service) load() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistentEcoState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.PetConfigs != nil {
		s.data.PetConfigs = loaded.PetConfigs
	}
	if loaded.GameScores != nil {
		s.data.GameScores = loaded.GameScores
	}
	if loaded.FilmProgress != nil {
		s.data.FilmProgress = loaded.FilmProgress
	}
	if loaded.DdzRooms != nil {
		s.data.DdzRooms = loaded.DdzRooms
	}
	if loaded.MonopolyRooms != nil {
		for _, rm := range loaded.MonopolyRooms {
			if rm != nil {
				if rm.Finished {
					rm.Settled = true
				}
				syncMonopolyRoomDerivedFieldsLocked(rm)
			}
		}
		s.data.MonopolyRooms = loaded.MonopolyRooms
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.stateFile); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func cloneEco[T any](v T) T {
	raw, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultStrE(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func maxIntE(a, b int) int {
	if a > b {
		return a
	}
	return b
}
