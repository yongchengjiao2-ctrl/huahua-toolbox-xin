package ecosystem

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// ============================================================================
// 316MB Real Arcade Engine: 517 FC .nes ROMs, Tank bridge.js, Cocos/Moyu & RA2
// ============================================================================

type FcRomEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	File       string `json:"file"` // e.g. "roms/luyu(275).nes"
	SizeBytes  int64  `json:"sizeBytes"`
	PrgKB      int    `json:"prgKb"`
	ChrKB      int    `json:"chrKb"`
	ValidInes  bool   `json:"validInes"`
	Compatible bool   `json:"compatible"`
	RomURL     string `json:"romUrl"`
}

type FcRomListResponse struct {
	Detected        bool         `json:"detected"`
	ArcadeDir       string       `json:"arcadeDir"`
	JsnesReady      bool         `json:"jsnesReady"`
	EmulatorURL     string       `json:"emulatorUrl"`
	TotalCount      int          `json:"totalCount"`
	CompatibleCount int          `json:"compatibleCount"`
	MatchedCount    int          `json:"matchedCount"`
	Roms            []FcRomEntry `json:"roms"`
}

type ArcadeGameEntry struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // tank | cocos | happy | moyu | mini | web | fc | republic
	Icon        string `json:"icon"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RelPath     string `json:"relPath"`
	EntryURL    string `json:"entryUrl"`
	Leaderboard string `json:"leaderboardKey,omitempty"`
	Scored      bool   `json:"scored"`
	Available   bool   `json:"available"`
}

type ArcadeCatalogResponse struct {
	Detected        bool              `json:"detected"`
	ArcadeDir       string            `json:"arcadeDir"`
	TotalFcRoms     int               `json:"totalFcRoms"`
	CompatibleFc    int               `json:"compatibleFcRoms"`
	TankReady       bool              `json:"tankReady"`
	BridgeReady     bool              `json:"bridgeReady"`
	FcEmulatorReady bool              `json:"fcEmulatorReady"`
	RepublicReady   bool              `json:"republicReady"`
	TankEntryURL    string            `json:"tankEntryUrl"`
	FcEntryURL      string            `json:"fcEntryUrl"`
	Games           []ArcadeGameEntry `json:"games"`
}

type RepublicStatus struct {
	Detected        bool   `json:"detected"`
	ArcadeDir       string `json:"arcadeDir"`
	ManifestPath    string `json:"manifestPath,omitempty"`
	RepairScript    string `json:"repairScript,omitempty"`
	RepairScriptTxt string `json:"repairScriptText,omitempty"`
	Build           string `json:"build,omitempty"`
	ManifestFiles   int    `json:"manifestFiles"`
	InstalledExe    string `json:"installedExe,omitempty"`
	Installed       bool   `json:"installed"`
}

type VerifiedArcadeScoreReq struct {
	GameID      string `json:"gameId"`
	Score       int    `json:"score"`
	Level       int    `json:"level,omitempty"`
	Done        bool   `json:"done"`
	SessionID   string `json:"sessionId,omitempty"`
	Source      string `json:"source,omitempty"` // "bridge" | "runtime"
	DisplayName string `json:"displayName,omitempty"`
}

// canonicalBridgeJS mirrors the exact v5 tools/arcade/bridge.js protocol for fallback when tools/arcade is absent.
const canonicalBridgeJS = `// Huahua Arcade real gameplay telemetry bridge (window.arcadeRead -> parent.postMessage)
(()=>{const params=new URLSearchParams(location.search);if(params.get('arcade')!=='1')return;
document.documentElement.classList.add('arcade-embedded');
const style=document.createElement('style');style.textContent='.arcade-embedded body{margin:0}';document.head.append(style);
window.arcadeParams=params;let frozen=false;const held={};
window.addEventListener('keydown',e=>{held[e.key.toLowerCase()]=true;});
window.addEventListener('keyup',e=>{held[e.key.toLowerCase()]=false;});
window.addEventListener('blur',()=>{Object.keys(held).forEach(k=>held[k]=false);});
window.addEventListener('message',e=>{if(e.source!==parent||e.origin!==location.origin||!e.data||!e.data.arcadeControl)return;frozen=!!e.data.freeze;window.arcadeFrozen=frozen;window.arcadeRoom=e.data.room;if(typeof window.arcadeReceive==='function')window.arcadeReceive(e.data.room);});
setInterval(()=>{const read=window.arcadeRead;if(typeof read!=='function')return;const data=read()||{};data.arcadeState=true;data.source='bridge';data.keys=frozen?0:((held.w||held.arrowup?1:0)|(held.s||held.arrowdown?2:0)|(held.a||held.arrowleft?4:0)|(held.d||held.arrowright?8:0)|(held[' ']||held.j?16:0));parent.postMessage(data,location.origin);},100);
})();
`

func builtinArcadeDefinitions() []ArcadeGameEntry {
	return []ArcadeGameEntry{
		{ID: "tank", Category: "tank", Icon: "🛡️", Name: "经典坦克大战", Description: "WASD / 方向键移动，空格开火，通过 bridge.js 实时回传真实得分与通关状态。", RelPath: "tank.html", Leaderboard: "tank_battle", Scored: true},
		{ID: "penguin", Category: "cocos", Icon: "🐧", Name: "企鹅击打 (Cocos)", Description: "点击让企鹅落下，再次点击挥棒；按飞行距离计分。", RelPath: "cocos/Penguin_II/index.html", Leaderboard: "match3", Scored: true},
		{ID: "jumping", Category: "cocos", Icon: "⬛", Name: "左右跳跃 (Cocos)", Description: "点击左右两侧跳跃避障，按成功躲避次数计分。", RelPath: "cocos/JumpingGo/index.html", Leaderboard: "match3", Scored: true},
		{ID: "waterdrop", Category: "cocos", Icon: "💧", Name: "水滴消除 (Cocos)", Description: "点击水滴引爆连锁；每关1000分，剩余水滴每滴100分。", RelPath: "cocos/WaterDropAttack/index.html", Leaderboard: "match3", Scored: true},
		{ID: "findthings", Category: "cocos", Icon: "🔎", Name: "找物品 (Cocos)", Description: "找出任务要求的物品；每次正确找到获得100分。", RelPath: "cocos/FindYourSister/index.html", Leaderboard: "match3", Scored: true},
		{ID: "happy", Category: "happy", Icon: "🍀", Name: "开心消消乐 (原版20关)", Description: "20关动物三消，特殊连锁与障碍挑战。", RelPath: "happy/index.html", Leaderboard: "match3", Scored: true},
		{ID: "stars", Category: "web", Icon: "🌙", Name: "小熊猫摘星星", Description: "鼠标左右移动，点击起跳，连续踩星挑战最高分。", RelPath: "web_games-main/star-collector/index.html", Leaderboard: "huahua_2048", Scored: true},
		{ID: "snake_arcade", Category: "mini", Icon: "🐍", Name: "原版街机贪吃蛇", Description: "方向键控制，吃食物变长，通过 bridge.js 回传真实分数。", RelPath: "mini-games-main/games/snake-game.html", Leaderboard: "huahua_snake", Scored: true},
		{ID: "blocks_arcade", Category: "mini", Icon: "🧩", Name: "原版方块消除", Description: "方向键移动旋转，空格落下，消行累积真实得分。", RelPath: "mini-games-main/games/block-game.html", Leaderboard: "tetris", Scored: true},
		{ID: "typing", Category: "mini", Icon: "⌨️", Name: "打字练习", Description: "按屏幕提示打字，正确输入与连击获得分数。", RelPath: "mini-games-main/games/typing-game.html", Leaderboard: "huahua_2048", Scored: true},
		{ID: "voxel", Category: "mini", Icon: "🌳", Name: "方块世界 (3D)", Description: "WASD移动，鼠标查看，右键建造。每个新位置计1分。", RelPath: "mini-games-main/games/voxel-craft.html", Leaderboard: "huahua_2048", Scored: true},
		{ID: "moyu2", Category: "moyu", Icon: "🔢", Name: "摸鱼 · 响应式 2048", Description: "方向键合并数字，累计合并得分。", RelPath: "moyu/2/index.html", Leaderboard: "huahua_2048", Scored: true},
		{ID: "moyu4", Category: "moyu", Icon: "🌉", Name: "摸鱼 · 圣诞老人过桥", Description: "按住伸长桥梁，松开过桥；完美落点加分。", RelPath: "moyu/4/index.html", Leaderboard: "huahua_2048", Scored: true},
		{ID: "moyu5", Category: "moyu", Icon: "⚔️", Name: "摸鱼 · 切方块", Description: "拖动鼠标切开方块，按原游戏得分竞赛。", RelPath: "moyu/5/index.html", Leaderboard: "tetris", Scored: true},
		{ID: "moyu6", Category: "moyu", Icon: "🔨", Name: "摸鱼 · 打地鼠", Description: "点击出现的地鼠，按本局命中数量计分。", RelPath: "moyu/6/index.html", Leaderboard: "match3", Scored: true},
		{ID: "moyu7", Category: "moyu", Icon: "🏃", Name: "摸鱼 · JS 闯关小游戏", Description: "方向键移动跳跃，收集金币，每枚100分。", RelPath: "moyu/7/index.html", Leaderboard: "fc_emulator", Scored: true},
		{ID: "moyu8", Category: "moyu", Icon: "🏗️", Name: "摸鱼 · 盖塔楼", Description: "点击或空格叠放楼层，按成功楼层计分。", RelPath: "moyu/8/index.html", Leaderboard: "tetris", Scored: true},
		{ID: "moyu26", Category: "moyu", Icon: "✊", Name: "摸鱼 · 石头剪刀布", Description: "选择石头、剪刀或布，按本轮对电脑胜场计分。", RelPath: "moyu/26/index.html", Leaderboard: "match3", Scored: true},
		{ID: "moyu51", Category: "moyu", Icon: "🃏", Name: "摸鱼 · 纸牌记忆游戏", Description: "翻开卡片寻找相同图案，每对100分。", RelPath: "moyu/51/zhipaijiyi.html", Leaderboard: "match3", Scored: true},
		{ID: "moyu57", Category: "moyu", Icon: "♟️", Name: "摸鱼 · 中国象棋", Description: "经典中国象棋休闲对弈。", RelPath: "moyu/57/index.html", Scored: false},
		{ID: "moyu56", Category: "moyu", Icon: "🕹️", Name: "摸鱼 · 小霸王游戏机", Description: "内置 JSNES 怀旧街机体验。", RelPath: "moyu/56/index.html", Leaderboard: "fc_emulator", Scored: false},
		{ID: "moyu1", Category: "moyu", Icon: "🦁", Name: "摸鱼 · 爱吹风的小狮子", Description: "轻松解压互动小游戏。", RelPath: "moyu/1/index.html", Scored: false},
		{ID: "moyu52", Category: "moyu", Icon: "🎲", Name: "摸鱼 · 骰子游戏", Description: "经典摇骰子休闲小游戏。", RelPath: "moyu/52/index.html", Scored: false},
		{ID: "moyu9", Category: "moyu", Icon: "🐤", Name: "摸鱼 · 三只小鸡", Description: "经典休闲小游戏。", RelPath: "moyu/9/index.html", Scored: false},
	}
}

func (s *Service) SetArcadeDir(dir string) {
	s.mu.Lock()
	s.overrides.ArcadeDir = strings.TrimSpace(dir)
	s.fcRomsCache = nil
	s.fcRomsDir = ""
	s.mu.Unlock()
}

func (s *Service) loadFcRomsLocked(arcadeDir string) []FcRomEntry {
	if arcadeDir == "" {
		return nil
	}
	if s.fcRomsDir == arcadeDir && len(s.fcRomsCache) > 0 {
		return s.fcRomsCache
	}
	fcDir := filepath.Join(arcadeDir, "fcgame")
	compatMap := make(map[string]bool)
	hasCompat := false

	if raw, err := os.ReadFile(filepath.Join(fcDir, "compatibility.json")); err == nil {
		clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		var doc struct {
			Results []struct {
				File string `json:"file"`
				OK   bool   `json:"ok"`
			} `json:"results"`
		}
		if json.Unmarshal(clean, &doc) == nil && len(doc.Results) > 0 {
			hasCompat = true
			for _, r := range doc.Results {
				compatMap[filepath.ToSlash(strings.TrimSpace(r.File))] = r.OK
			}
		}
	}

	type rawCatItem struct {
		Name string `json:"name"`
		File string `json:"file"`
	}
	var catItems []rawCatItem
	if raw, err := os.ReadFile(filepath.Join(fcDir, "catalog.json")); err == nil {
		clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		_ = json.Unmarshal(clean, &catItems)
	}

	seen := make(map[string]bool, len(catItems)+64)
	out := make([]FcRomEntry, 0, len(catItems))

	addEntry := func(name, relFile string) {
		normRel := filepath.ToSlash(strings.TrimLeft(strings.TrimSpace(relFile), "/\\"))
		if !strings.HasPrefix(strings.ToLower(normRel), "roms/") {
			normRel = "roms/" + filepath.Base(normRel)
		}
		lowKey := strings.ToLower(normRel)
		if seen[lowKey] || !strings.HasSuffix(lowKey, ".nes") {
			return
		}
		fullPath := filepath.Join(fcDir, filepath.FromSlash(normRel))
		fi, err := os.Stat(fullPath)
		if err != nil || fi.IsDir() || fi.Size() <= 16 {
			return
		}
		seen[lowKey] = true
		prgKB, chrKB, validInes := inspectInesHeader(fullPath)
		compatible := true
		if hasCompat {
			if ok, exists := compatMap[normRel]; exists {
				compatible = ok
			}
		}
		if !validInes {
			compatible = false
		}
		base := strings.TrimSuffix(filepath.Base(normRel), filepath.Ext(normRel))
		out = append(out, FcRomEntry{
			ID:         base,
			Name:       defaultStrE(name, base),
			File:       normRel,
			SizeBytes:  fi.Size(),
			PrgKB:      prgKB,
			ChrKB:      chrKB,
			ValidInes:  validInes,
			Compatible: compatible,
			RomURL:     "/api/v1/ecosystem/arcade/fc/rom?file=" + url.QueryEscape(normRel),
		})
	}

	for _, c := range catItems {
		addEntry(c.Name, c.File)
	}
	// Also scan fcgame/roms/*.nes so any ROM not listed in catalog.json is still discovered
	romsDir := filepath.Join(fcDir, "roms")
	if entries, err := os.ReadDir(romsDir); err == nil {
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			if strings.HasSuffix(strings.ToLower(de.Name()), ".nes") {
				addEntry(strings.TrimSuffix(de.Name(), filepath.Ext(de.Name())), "roms/"+de.Name())
			}
		}
	}

	s.fcRomsDir = arcadeDir
	s.fcRomsCache = out
	return out
}

func inspectInesHeader(filePath string) (prgKB, chrKB int, valid bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	var hdr [16]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return 0, 0, false
	}
	if hdr[0] == 0x4E && hdr[1] == 0x45 && hdr[2] == 0x53 && hdr[3] == 0x1A {
		return int(hdr[4]) * 16, int(hdr[5]) * 8, true
	}
	return 0, 0, false
}

// ListFcRoms lists real .nes ROMs scanned from tools\arcade\fcgame\roms\.
func (s *Service) ListFcRoms(query string, compatibleOnly bool, offset, limit int) FcRomListResponse {
	arcadeDir := s.DiscoverArcadeDir()
	if limit <= 0 || limit > 600 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	s.mu.Lock()
	all := s.loadFcRomsLocked(arcadeDir)
	s.mu.Unlock()

	jsnesReady := false
	if arcadeDir != "" {
		if _, err := os.Stat(filepath.Join(arcadeDir, "moyu", "56", "vendor", "jsnes", "jsnes.min.js")); err == nil {
			if _, err2 := os.Stat(filepath.Join(arcadeDir, "fcgame", "index.html")); err2 == nil {
				jsnesReady = true
			}
		}
	}

	q := strings.ToLower(strings.TrimSpace(query))
	compatCount := 0
	matched := make([]FcRomEntry, 0, len(all))
	for _, r := range all {
		if r.Compatible {
			compatCount++
		}
		if compatibleOnly && !r.Compatible {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Name+" "+r.File+" "+r.ID), q) {
			continue
		}
		matched = append(matched, r)
	}

	start := offset
	if start > len(matched) {
		start = len(matched)
	}
	end := start + limit
	if end > len(matched) {
		end = len(matched)
	}

	return FcRomListResponse{
		Detected:        arcadeDir != "",
		ArcadeDir:       arcadeDir,
		JsnesReady:      jsnesReady,
		EmulatorURL:     "/api/v1/ecosystem/arcade/static/fcgame/index.html",
		TotalCount:      len(all),
		CompatibleCount: compatCount,
		MatchedCount:    len(matched),
		Roms:            append([]FcRomEntry(nil), matched[start:end]...),
	}
}

// ReadFcRomBytes reads the FULL real binary bytes of a .nes ROM inside tools\arcade\fcgame\roms\.
// Strictly guards against directory traversal and rejects non-.nes files.
func (s *Service) ReadFcRomBytes(relFile string) ([]byte, string, error) {
	arcadeDir := s.DiscoverArcadeDir()
	if arcadeDir == "" {
		return nil, "", fmt.Errorf("%w: 本机未检测到 tools\\arcade 游戏资产目录", ErrEcoNotFound)
	}
	cleaned := strings.TrimSpace(relFile)
	if cleaned == "" {
		return nil, "", fmt.Errorf("%w: 缺少 ROM 文件名参数 file", ErrEcoBadInput)
	}
	cleaned = strings.ReplaceAll(cleaned, "\\", "/")
	if strings.Contains(cleaned, "..") || strings.HasPrefix(cleaned, "/") {
		return nil, "", fmt.Errorf("%w: 非法的 ROM 路径", ErrEcoForbidden)
	}
	base := path.Base(cleaned)
	if !strings.HasSuffix(strings.ToLower(base), ".nes") {
		return nil, "", fmt.Errorf("%w: 仅允许读取 .nes 卡带文件", ErrEcoBadInput)
	}
	romsRoot, err := filepath.Abs(filepath.Join(arcadeDir, "fcgame", "roms"))
	if err != nil {
		return nil, "", err
	}
	target, err := filepath.Abs(filepath.Join(romsRoot, base))
	if err != nil {
		return nil, "", err
	}
	relCheck, err := filepath.Rel(romsRoot, target)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return nil, "", fmt.Errorf("%w: ROM 路径越界", ErrEcoForbidden)
	}
	fi, err := os.Stat(target)
	if err != nil || fi.IsDir() {
		return nil, "", fmt.Errorf("%w: 指定的 FC 卡带文件不存在 (%s)", ErrEcoNotFound, base)
	}
	if fi.Size() <= 16 {
		return nil, "", fmt.Errorf("%w: 卡带文件不完整（小于 iNES 文件头）", ErrEcoBadInput)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return nil, "", err
	}
	return raw, base, nil
}

// GetArcadeCatalog returns the complete real 316MB arcade library status (FC 517 + Tank + Cocos + Happy + Moyu + RA2).
func (s *Service) GetArcadeCatalog() ArcadeCatalogResponse {
	arcadeDir := s.DiscoverArcadeDir()
	fcRes := s.ListFcRoms("", false, 0, 1)

	defs := builtinArcadeDefinitions()
	games := make([]ArcadeGameEntry, 0, len(defs))
	for _, g := range defs {
		avail := false
		if arcadeDir != "" {
			if fi, err := os.Stat(filepath.Join(arcadeDir, filepath.FromSlash(g.RelPath))); err == nil && !fi.IsDir() {
				avail = true
			}
		}
		g.Available = avail
		g.EntryURL = "/api/v1/ecosystem/arcade/static/" + g.RelPath + "?arcade=1"
		games = append(games, g)
	}

	tankReady := false
	bridgeReady := false
	republicReady := false
	if arcadeDir != "" {
		if _, err := os.Stat(filepath.Join(arcadeDir, "tank.html")); err == nil {
			tankReady = true
		}
		if _, err := os.Stat(filepath.Join(arcadeDir, "bridge.js")); err == nil {
			bridgeReady = true
		}
		if _, err := os.Stat(filepath.Join(arcadeDir, "republic", "install-manifest.json")); err == nil {
			republicReady = true
		}
	}

	return ArcadeCatalogResponse{
		Detected:        arcadeDir != "",
		ArcadeDir:       arcadeDir,
		TotalFcRoms:     fcRes.TotalCount,
		CompatibleFc:    fcRes.CompatibleCount,
		TankReady:       tankReady,
		BridgeReady:     bridgeReady,
		FcEmulatorReady: fcRes.JsnesReady,
		RepublicReady:   republicReady,
		TankEntryURL:    "/api/v1/ecosystem/arcade/static/tank.html?arcade=1",
		FcEntryURL:      "/api/v1/ecosystem/arcade/static/fcgame/index.html?mode=1",
		Games:           games,
	}
}

// GetRepublicStatus inspects RA2 Republic of China manifest, compatibility repair script, and installed Game.exe.
func (s *Service) GetRepublicStatus() RepublicStatus {
	arcadeDir := s.DiscoverArcadeDir()
	st := RepublicStatus{
		Detected:  false,
		ArcadeDir: arcadeDir,
	}
	if arcadeDir != "" {
		mfPath := filepath.Join(arcadeDir, "republic", "install-manifest.json")
		if raw, err := os.ReadFile(mfPath); err == nil {
			st.Detected = true
			st.ManifestPath = mfPath
			var mf struct {
				Build string            `json:"Build"`
				Files []json.RawMessage `json:"Files"`
			}
			if json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &mf) == nil {
				st.Build = mf.Build
				st.ManifestFiles = len(mf.Files)
			}
		}
		psPath := filepath.Join(arcadeDir, "republic", "repair-compatibility.ps1")
		if raw, err := os.ReadFile(psPath); err == nil {
			st.RepairScript = psPath
			st.RepairScriptTxt = string(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
		}
	}
	// Check local installed RA2 Game.exe
	var exeCands []string
	if localApp := localAppDataDir(); localApp != "" {
		exeCands = append(exeCands,
			filepath.Join(localApp, "HuahuaToolbox", "Republic", "Game.exe"),
			filepath.Join(localApp, "HuahuaToolbox", "RepublicOfChina", "Game.exe"),
			filepath.Join(localApp, "HuahuaToolboxV6", "Republic", "Game.exe"),
		)
	}
	if arcadeDir != "" {
		exeCands = append(exeCands, filepath.Join(arcadeDir, "republic", "Game.exe"))
	}
	for _, p := range dedupeStrings(exeCands) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			st.InstalledExe = p
			st.Installed = true
			break
		}
	}
	return st
}

// LaunchRepublicGame starts installed RA2 Game.exe if present on this machine.
func (s *Service) LaunchRepublicGame() (*RepublicStatus, error) {
	st := s.GetRepublicStatus()
	if !st.Installed || st.InstalledExe == "" {
		return &st, fmt.Errorf("%w: 本机尚未安装共和国之辉主程序 (Game.exe)，请在桌面端打开「共和国之辉 · 局域网组队」窗口自动从团队共享盘安装", ErrEcoNotFound)
	}
	cmd := exec.Command(st.InstalledExe)
	cmd.Dir = filepath.Dir(st.InstalledExe)
	if err := cmd.Start(); err != nil {
		return &st, fmt.Errorf("启动共和国之辉失败: %w", err)
	}
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return &st, nil
}

// SubmitVerifiedArcadeScore validates and records genuine arcade gameplay scores (e.g. from Tank bridge.js).
// Rejects zero/negative scores and synthetic/random score sources.
func (s *Service) SubmitVerifiedArcadeScore(actor Actor, req VerifiedArcadeScoreReq) (*GameScoreEntry, map[string][]*GameScoreEntry, error) {
	if req.Score <= 0 {
		return nil, nil, fmt.Errorf("%w: 真实游戏得分必须大于 0，请先开始游玩并击毁目标后再登记战绩", ErrEcoBadInput)
	}
	src := strings.ToLower(strings.TrimSpace(req.Source))
	if src == "random" || src == "fake" || src == "mock" {
		return nil, nil, fmt.Errorf("%w: 拒绝伪造随机分数上报，仅接受真实游戏运行态得分", ErrEcoBadInput)
	}
	gid := strings.ToLower(strings.TrimSpace(req.GameID))
	if gid == "" {
		gid = "tank_battle"
	}
	if strings.TrimSpace(req.DisplayName) != "" && strings.TrimSpace(actor.DisplayName) == "" {
		actor.DisplayName = strings.TrimSpace(req.DisplayName)
	}
	lv := req.Level
	if lv <= 0 {
		lv = 1
	}
	return s.SubmitGameScore(actor, gid, req.Score, lv)
}

var allowedArcadeStaticExts = map[string]string{
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".js":   "application/javascript; charset=utf-8",
	".mjs":  "application/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".nes":  "application/octet-stream",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".woff": "font/woff",
	".woff2": "font/woff2",
	".ttf":  "font/ttf",
	".wasm": "application/wasm",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".ps1":  "text/plain; charset=utf-8",
	".xml":  "application/xml; charset=utf-8",
	".plist": "application/xml; charset=utf-8",
	".fnt":  "text/plain; charset=utf-8",
	".atlas": "text/plain; charset=utf-8",
	".bin":  "application/octet-stream",
}

// ServeArcadeStatic safely serves real files from tools\arcade\ (tank.html, bridge.js, fcgame/*, cocos/*, moyu/*, happy/*).
func (s *Service) ServeArcadeStatic(w http.ResponseWriter, r *http.Request, relPath string) {
	cleaned := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.Contains(cleaned, "..") {
		http.Error(w, "invalid arcade path", http.StatusBadRequest)
		return
	}

	arcadeDir := s.DiscoverArcadeDir()
	// Fallback canonical bridge.js if arcadeDir wasn't found locally
	if cleaned == "bridge.js" && arcadeDir == "" {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, canonicalBridgeJS)
		return
	}
	if arcadeDir == "" {
		http.Error(w, "tools/arcade not detected", http.StatusNotFound)
		return
	}

	rootAbs, err := filepath.Abs(arcadeDir)
	if err != nil {
		http.Error(w, "arcade root error", http.StatusInternalServerError)
		return
	}
	targetAbs, err := filepath.Abs(filepath.Join(rootAbs, filepath.FromSlash(cleaned)))
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	relCheck, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		http.Error(w, "forbidden path", http.StatusForbidden)
		return
	}

	fi, err := os.Stat(targetAbs)
	if err != nil {
		if cleaned == "bridge.js" {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			_, _ = io.WriteString(w, canonicalBridgeJS)
			return
		}
		http.Error(w, "asset not found", http.StatusNotFound)
		return
	}
	if fi.IsDir() {
		targetAbs = filepath.Join(targetAbs, "index.html")
		fi, err = os.Stat(targetAbs)
		if err != nil || fi.IsDir() {
			http.Error(w, "index not found", http.StatusNotFound)
			return
		}
	}

	ext := strings.ToLower(filepath.Ext(targetAbs))
	ct, allowed := allowedArcadeStaticExts[ext]
	if !allowed {
		http.Error(w, "file type not allowed", http.StatusForbidden)
		return
	}
	if ct == "" {
		ct = mime.TypeByExtension(ext)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, targetAbs)
}

// ListArcadeCategories returns distinct game categories sorted stably.
func ListArcadeCategories(games []ArcadeGameEntry) []string {
	seen := make(map[string]bool)
	var out []string
	for _, g := range games {
		if !seen[g.Category] {
			seen[g.Category] = true
			out = append(out, g.Category)
		}
	}
	sort.Strings(out)
	return out
}
