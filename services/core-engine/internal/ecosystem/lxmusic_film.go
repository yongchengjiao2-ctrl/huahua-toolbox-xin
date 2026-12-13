package ecosystem

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ============================================================================
// LX Music (洛雪音乐) — Root-Cause Fix for HUAHUA_MUSIC_DATA ExitCode=2 Crash
// ============================================================================

type LxMusicStatus struct {
	Detected            bool   `json:"detected"`
	ExePath             string `json:"exePath"`
	DirPath             string `json:"dirPath"`
	DataDir             string `json:"dataDir"`
	DailyDir            string `json:"dailyDir"`
	SourceFile          string `json:"sourceFile,omitempty"`
	BootstrapDetected   bool   `json:"bootstrapDetected"`
	SourcesJsonDetected bool   `json:"sourcesJsonDetected"`
	ExeSizeBytes        int64  `json:"exeSizeBytes"`
	Running             bool   `json:"running"`
	PID                 int    `json:"pid,omitempty"`
}

type LxMusicLaunchSpec struct {
	ExePath    string            `json:"exePath"`
	WorkDir    string            `json:"workDir"`
	DataDir    string            `json:"dataDir"`
	DailyDir   string            `json:"dailyDir"`
	SourceFile string            `json:"sourceFile,omitempty"`
	Env        map[string]string `json:"env"`
}

func (s *Service) resolveLxMusicDataDir() string {
	s.mu.RLock()
	override := strings.TrimSpace(s.overrides.LxMusicData)
	stateDir := s.stateDir
	s.mu.RUnlock()

	if override != "" {
		return override
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_MUSIC_DATA")); envData != "" {
		return envData
	}
	if localApp := localAppDataDir(); localApp != "" {
		return filepath.Join(localApp, "HuahuaToolbox", "Music", "Player")
	}
	return filepath.Join(stateDir, "Music", "Player")
}

func resolveLxMusicDailyDir(dataDir string) string {
	if envDaily := strings.TrimSpace(os.Getenv("HUAHUA_MUSIC_DAILY")); envDaily != "" {
		return envDaily
	}
	if strings.EqualFold(filepath.Base(dataDir), "Player") {
		return filepath.Join(filepath.Dir(dataDir), "HomeDaily")
	}
	return filepath.Join(dataDir, "daily")
}

func (s *Service) resolveLxMusicSourceFile(dataDir string) string {
	candidates := []string{
		strings.TrimSpace(os.Getenv("HUAHUA_MUSIC_SOURCE")),
		filepath.Join(dataDir, "managed-source.js"),
		filepath.Join(dataDir, "team-source.js"),
	}
	if localApp := localAppDataDir(); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "HuahuaToolbox", "Music", "managed-source.js"),
			filepath.Join(localApp, "HuahuaToolbox", "Music", "team-source.js"),
		)
	}
	for _, p := range dedupeStrings(candidates) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// GetLxMusicStatus reports real local detection state for tools\lx-music\lx-music-desktop.exe.
func (s *Service) GetLxMusicStatus() LxMusicStatus {
	exe := s.DiscoverLxMusicExe()
	dataDir := s.resolveLxMusicDataDir()
	dailyDir := resolveLxMusicDailyDir(dataDir)
	srcFile := s.resolveLxMusicSourceFile(dataDir)

	st := LxMusicStatus{
		Detected:   exe != "",
		ExePath:    exe,
		DataDir:    dataDir,
		DailyDir:   dailyDir,
		SourceFile: srcFile,
	}
	if exe != "" {
		dir := filepath.Dir(exe)
		st.DirPath = dir
		if fi, err := os.Stat(exe); err == nil {
			st.ExeSizeBytes = fi.Size()
		}
		if fi, err := os.Stat(filepath.Join(dir, "huahua-bootstrap.cjs")); err == nil && !fi.IsDir() {
			st.BootstrapDetected = true
		}
		if fi, err := os.Stat(filepath.Join(dir, "sources.json")); err == nil && !fi.IsDir() {
			st.SourcesJsonDetected = true
		}
	}
	s.procMu.Lock()
	if s.lxMusicPID > 0 && isProcessAlive(s.lxMusicPID) {
		st.Running = true
		st.PID = s.lxMusicPID
	}
	s.procMu.Unlock()
	return st
}

// BuildLxMusicLaunchSpec validates lx-music-desktop.exe, ensures writable HUAHUA_MUSIC_DATA directory,
// and returns the exact launch spec with HUAHUA_MUSIC_DATA injected (preventing ExitCode=2 in huahua-bootstrap.cjs).
func (s *Service) BuildLxMusicLaunchSpec() (*LxMusicLaunchSpec, error) {
	exe := s.DiscoverLxMusicExe()
	if exe == "" {
		return nil, fmt.Errorf("%w: 未在本机检测到洛雪音乐（lx-music-desktop.exe），请先挂载或安装 tools\\lx-music 目录", ErrEcoNotFound)
	}
	dataDir := s.resolveLxMusicDataDir()
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("%w: 无法确定可写的 HUAHUA_MUSIC_DATA 数据目录", ErrEcoBadInput)
	}
	// Create HUAHUA_MUSIC_DATA, LxDatas, and daily directories before launch
	dailyDir := resolveLxMusicDailyDir(dataDir)
	for _, d := range []string{dataDir, filepath.Join(dataDir, "LxDatas"), dailyDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("创建洛雪音乐数据目录 %s 失败: %w", d, err)
		}
	}
	// Probe writeability cleanly
	probeFile := filepath.Join(dataDir, ".huahua-writable-check")
	if err := os.WriteFile(probeFile, []byte("ok"), 0o600); err != nil {
		return nil, fmt.Errorf("洛雪音乐数据目录不可写 (%s): %w", dataDir, err)
	}
	_ = os.Remove(probeFile)

	// Pre-seed license pact acceptance across all active & fallback LX Music config directories
	ensureLxMusicPactAccepted(exe, dataDir)

	srcFile := s.resolveLxMusicSourceFile(dataDir)
	env := map[string]string{
		"HUAHUA_MUSIC_DATA":  dataDir,
		"HUAHUA_MUSIC_DAILY": dailyDir,
	}
	if srcFile != "" {
		env["HUAHUA_MUSIC_SOURCE"] = srcFile
	}

	return &LxMusicLaunchSpec{
		ExePath:    exe,
		WorkDir:    filepath.Dir(exe),
		DataDir:    dataDir,
		DailyDir:   dailyDir,
		SourceFile: srcFile,
		Env:        env,
	}, nil
}

func mergeJSONFileMap(filePath string, patch func(doc map[string]any)) {
	doc := make(map[string]any)
	if raw, err := os.ReadFile(filePath); err == nil && len(raw) > 0 {
		trimmed := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
		var existing map[string]any
		if json.Unmarshal([]byte(trimmed), &existing) == nil && existing != nil {
			doc = existing
		}
	}
	patch(doc)
	if out, err := json.MarshalIndent(doc, "", "  "); err == nil {
		_ = os.WriteFile(filePath, out, 0o600)
	}
}

// ensureLxMusicPactAccepted pre-seeds `"common.isAgreePact": true` in config_v2.json and
// `{"common":{"isAgreePact":true},"setting":{"isAgreePact":true}}` in config.json (merging
// non-destructively into existing JSON) across all LX Music data directories.
func ensureLxMusicPactAccepted(exePath, dataDir string) {
	var lxDatasDirs []string
	if strings.TrimSpace(dataDir) != "" {
		lxDatasDirs = append(lxDatasDirs, filepath.Join(strings.TrimSpace(dataDir), "LxDatas"))
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		lxDatasDirs = append(lxDatasDirs, filepath.Join(appData, "lx-music-desktop", "LxDatas"))
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		lxDatasDirs = append(lxDatasDirs, filepath.Join(localApp, "HuahuaToolbox", "Music", "Player", "LxDatas"))
	}
	if strings.TrimSpace(exePath) != "" {
		portableDir := filepath.Join(filepath.Dir(strings.TrimSpace(exePath)), "portable")
		if fi, err := os.Stat(portableDir); err == nil && fi.IsDir() {
			lxDatasDirs = append(lxDatasDirs, filepath.Join(portableDir, "LxDatas"))
		}
	}

	for _, dir := range dedupeStrings(lxDatasDirs) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			continue
		}
		mergeJSONFileMap(filepath.Join(dir, "config_v2.json"), func(doc map[string]any) {
			doc["common.isAgreePact"] = true
			if settingMap, ok := doc["setting"].(map[string]any); ok && settingMap != nil {
				settingMap["common.isAgreePact"] = true
			}
		})
		mergeJSONFileMap(filepath.Join(dir, "config.json"), func(doc map[string]any) {
			commonMap, ok := doc["common"].(map[string]any)
			if !ok || commonMap == nil {
				commonMap = make(map[string]any)
			}
			commonMap["isAgreePact"] = true
			doc["common"] = commonMap

			settingMap, ok := doc["setting"].(map[string]any)
			if !ok || settingMap == nil {
				settingMap = make(map[string]any)
			}
			settingMap["isAgreePact"] = true
			doc["setting"] = settingMap
		})
	}
}

// LaunchLxMusic starts the real standalone lx-music-desktop.exe with HUAHUA_MUSIC_DATA properly injected.
func (s *Service) LaunchLxMusic() (*LxMusicStatus, *LxMusicLaunchSpec, error) {
	spec, err := s.BuildLxMusicLaunchSpec()
	if err != nil {
		return nil, nil, err
	}

	cmd := exec.Command(spec.ExePath)
	cmd.Dir = spec.WorkDir
	cmd.Env = mergeProcessEnv(os.Environ(), spec.Env)

	if err := cmd.Start(); err != nil {
		return nil, spec, fmt.Errorf("启动洛雪音乐失败: %w", err)
	}

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	s.procMu.Lock()
	s.lxMusicPID = pid
	s.procMu.Unlock()

	// Reap asynchronously so finished processes don't linger
	go func(c *exec.Cmd, p int) {
		_ = c.Wait()
		s.procMu.Lock()
		if s.lxMusicPID == p {
			s.lxMusicPID = 0
		}
		s.procMu.Unlock()
	}(cmd, pid)

	st := s.GetLxMusicStatus()
	st.Running = true
	st.PID = pid
	return &st, spec, nil
}

// MountLxMusicPath validates a user-chosen directory/exe for lx-music-desktop.exe and saves it to runtime-links.json.
func (s *Service) MountLxMusicPath(rawPath string) (*LxMusicStatus, error) {
	exe := normalizeExePath(rawPath, "lx-music-desktop.exe", "lx-music")
	if exe == "" {
		return nil, fmt.Errorf("%w: 所选路径中未找到 lx-music-desktop.exe", ErrEcoBadInput)
	}
	s.mu.Lock()
	s.overrides.LxMusicExe = exe
	s.mu.Unlock()
	_ = s.saveRuntimeLink("lx-music", exe)
	st := s.GetLxMusicStatus()
	return &st, nil
}

// SetLxMusicOverrides configures explicit exe/dataDir overrides for testing.
func (s *Service) SetLxMusicOverrides(exePath, dataDir string) {
	s.mu.Lock()
	s.overrides.LxMusicExe = strings.TrimSpace(exePath)
	s.overrides.LxMusicData = strings.TrimSpace(dataDir)
	s.mu.Unlock()
}

type LxMusicPlayResult struct {
	Query         string `json:"query"`
	Title         string `json:"title"`
	Artist        string `json:"artist,omitempty"`
	LxDetected    bool   `json:"lxDetected"`
	LxLaunched    bool   `json:"lxLaunched"`
	HandoffFile   string `json:"handoffFile,omitempty"`
	PreviewURL    string `json:"previewUrl,omitempty"`
	ArtworkURL    string `json:"artworkUrl,omitempty"`
	MatchedTrack  string `json:"matchedTrack,omitempty"`
	MatchedArtist string `json:"matchedArtist,omitempty"`
	Message       string `json:"message"`
}

// PlayTrackInLxMusic launches/signals local built-in LX Music with the target track query
// AND looks up a real playable preview stream so clicking a hot song plays immediately.
func (s *Service) PlayTrackInLxMusic(title, artist, query string) *LxMusicPlayResult {
	return s.PlayTrackInLxMusicWithOptions(title, artist, query, false)
}

func cleanLxQueryTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.Index(s, "·"); idx > 1 {
		s = strings.TrimSpace(s[:idx])
	}
	if idx := strings.IndexByte(s, '('); idx > 2 {
		if head := strings.TrimSpace(s[:idx]); len([]rune(head)) >= 2 {
			s = head
		}
	}
	if idx := strings.Index(s, "（"); idx > 2 {
		if head := strings.TrimSpace(s[:idx]); len([]rune(head)) >= 2 {
			s = head
		}
	}
	return s
}

func isSyntheticStudioArtist(artist string) bool {
	a := strings.ToLower(strings.TrimSpace(artist))
	if a == "" {
		return true
	}
	for _, tag := range []string{
		"工坊", "配乐", "短剧", "热歌", "音效", "工作室", "曲库", "原声", "纯音乐",
		"tiktok", "bgm", "drift", "nocturne", "studio", "workshop", "sound",
	} {
		if strings.Contains(a, tag) {
			return true
		}
	}
	return false
}

func buildLxMusicSchemeURL(title, artist, fallbackQuery string) string {
	name := cleanLxQueryTitle(title)
	if name == "" {
		name = cleanLxQueryTitle(fallbackQuery)
	}
	if name == "" {
		name = strings.TrimSpace(fallbackQuery)
	}
	data := map[string]any{
		"name":      name,
		"playLater": false,
	}
	if cleanArtist := cleanLxQueryTitle(artist); cleanArtist != "" && !isSyntheticStudioArtist(cleanArtist) {
		data["singer"] = cleanArtist
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	// Positional lxmusic://music/searchPlay?data=... URL understood by LX Music Desktop v2
	return "lxmusic://music/searchPlay?data=" + strings.ReplaceAll(urlQueryEscapeRFC3986(string(raw)), "+", "%20")
}

func urlQueryEscapeRFC3986(raw string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// PreviewTrack only resolves an in-app preview stream. It never launches LX Music
// and never writes a play-request handoff file, so a background LX instance stays silent.
func (s *Service) PreviewTrack(title, artist, query string) *LxMusicPlayResult {
	q := strings.TrimSpace(query)
	t := strings.TrimSpace(title)
	a := strings.TrimSpace(artist)
	if q == "" {
		q = strings.TrimSpace(t + " " + a)
	}
	if t == "" {
		t = q
	}
	res := &LxMusicPlayResult{Query: q, Title: t, Artist: a}
	if q == "" {
		return res
	}
	cleanTitle := cleanLxQueryTitle(t)
	prevURL, artURL, mTrack, mArtist := lookupITunesAudioPreview(q)
	if prevURL == "" && cleanTitle != "" && cleanTitle != q {
		prevURL, artURL, mTrack, mArtist = lookupITunesAudioPreview(cleanTitle)
	}
	res.PreviewURL = prevURL
	res.ArtworkURL = artURL
	res.MatchedTrack = mTrack
	res.MatchedArtist = mArtist
	if prevURL != "" {
		res.Message = "在线试听"
	} else {
		res.Message = "未找到试听音源"
	}
	return res
}

func (s *Service) PlayTrackInLxMusicWithOptions(title, artist, query string, skipLaunch bool) *LxMusicPlayResult {
	q := strings.TrimSpace(query)
	t := strings.TrimSpace(title)
	a := strings.TrimSpace(artist)
	if q == "" {
		q = strings.TrimSpace(t + " " + a)
	}
	if t == "" {
		t = q
	}
	res := &LxMusicPlayResult{
		Query:  q,
		Title:  t,
		Artist: a,
	}

	cleanTitle := cleanLxQueryTitle(t)
	if cleanTitle == "" {
		cleanTitle = t
	}
	searchKeyword := cleanTitle
	if cleanArtist := cleanLxQueryTitle(a); cleanArtist != "" && !isSyntheticStudioArtist(cleanArtist) && !strings.Contains(strings.ToLower(cleanTitle), strings.ToLower(cleanArtist)) {
		searchKeyword = strings.TrimSpace(cleanTitle + " " + cleanArtist)
	}
	schemeURL := buildLxMusicSchemeURL(t, a, q)
	payload, _ := json.MarshalIndent(map[string]any{
		"query":       searchKeyword,
		"rawQuery":    q,
		"title":       cleanTitle,
		"artist":      cleanLxQueryTitle(a),
		"autoPlay":    true,
		"schemeUrl":   schemeURL,
		"requestedAt": time.Now().Format(time.RFC3339),
	}, "", "  ")

	ensureLxMusicPactAccepted(s.DiscoverLxMusicExe(), s.resolveLxMusicDataDir())
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		playerDir := filepath.Join(localApp, "HuahuaToolbox", "Music", "Player")
		if os.MkdirAll(playerDir, 0o755) == nil {
			playerHandoff := filepath.Join(playerDir, "huahua-play-request.json")
			if os.WriteFile(playerHandoff, payload, 0o600) == nil {
				res.HandoffFile = playerHandoff
			}
		}
	}

	// 1. Write handoff request file & (only if skipLaunch is false) launch/focus local LX Music desktop app
	if spec, err := s.BuildLxMusicLaunchSpec(); err == nil && spec != nil {
		res.LxDetected = true
		handoffPath := filepath.Join(spec.DataDir, "huahua-play-request.json")
		if os.WriteFile(handoffPath, payload, 0o600) == nil {
			res.HandoffFile = handoffPath
		}
		if !skipLaunch {
			env := map[string]string{}
			for k, v := range spec.Env {
				env[k] = v
			}
			env["HUAHUA_MUSIC_SEARCH"] = searchKeyword
			env["HUAHUA_MUSIC_AUTOPLAY"] = "1"
			var cmd *exec.Cmd
			if schemeURL != "" && searchKeyword != "" {
				cmd = exec.Command(spec.ExePath, "-search="+searchKeyword, schemeURL)
			} else if schemeURL != "" {
				cmd = exec.Command(spec.ExePath, schemeURL)
			} else {
				cmd = exec.Command(spec.ExePath)
			}
			cmd.Dir = spec.WorkDir
			cmd.Env = mergeProcessEnv(os.Environ(), env)
			if startErr := cmd.Start(); startErr == nil {
				res.LxLaunched = true
				pid := 0
				if cmd.Process != nil {
					pid = cmd.Process.Pid
				}
				s.procMu.Lock()
				s.lxMusicPID = pid
				s.procMu.Unlock()
				go func(c *exec.Cmd, p int) {
					_ = c.Wait()
					s.procMu.Lock()
					if s.lxMusicPID == p {
						s.lxMusicPID = 0
					}
					s.procMu.Unlock()
				}(cmd, pid)
			}
		}
	}

	// 2. Also resolve a real playable audio preview via public iTunes Search API (with clean title fallback)
	if q != "" {
		prevURL, artURL, mTrack, mArtist := lookupITunesAudioPreview(q)
		if prevURL == "" && cleanTitle != "" && cleanTitle != q {
			prevURL, artURL, mTrack, mArtist = lookupITunesAudioPreview(cleanTitle)
		}
		if prevURL != "" {
			res.PreviewURL = prevURL
			res.ArtworkURL = artURL
			res.MatchedTrack = mTrack
			res.MatchedArtist = mArtist
		}
	}

	switch {
	case (res.LxLaunched || skipLaunch) && res.PreviewURL != "":
		res.Message = "已唤起本机洛雪音乐搜索「" + cleanTitle + "」并同步开启试听"
	case res.LxLaunched || (skipLaunch && res.LxDetected):
		res.Message = "已唤起本机洛雪音乐并自动搜索播放「" + cleanTitle + "」"
	case res.PreviewURL != "":
		res.Message = "已为您匹配到在线试听音源"
	default:
		res.Message = "已复制曲目「" + cleanTitle + "」，正在联动洛雪音乐搜索播放"
	}
	return res
}

// ============================================================================
// Huahua Film (花花影视 · 原生独立版 HuahuaFilm.exe + 老板键恢复)
// ============================================================================

type HuahuaFilmStatus struct {
	Detected             bool   `json:"detected"`
	ExeDetected          bool   `json:"exeDetected"`
	ToolsDetected        bool   `json:"toolsDetected"`
	ExePath              string `json:"exePath"`
	ToolsDir             string `json:"toolsDir"`
	SourcesPath          string `json:"sourcesPath,omitempty"`
	SourceCount          int    `json:"sourceCount"`
	Running              bool   `json:"running"`
	PID                  int    `json:"pid,omitempty"`
	BossRestoreSupported bool   `json:"bossRestoreSupported"`
	LastRestoreAt        string `json:"lastRestoreAt,omitempty"`
}

func (s *Service) GetHuahuaFilmStatus() HuahuaFilmStatus {
	exe, toolsDir := s.DiscoverHuahuaFilm()
	st := HuahuaFilmStatus{
		Detected:             exe != "" || toolsDir != "",
		ExeDetected:          exe != "",
		ToolsDetected:        toolsDir != "",
		ExePath:              exe,
		ToolsDir:             toolsDir,
		BossRestoreSupported: true,
	}
	if toolsDir != "" {
		srcPath := filepath.Join(toolsDir, "sources.json")
		if raw, err := os.ReadFile(srcPath); err == nil {
			st.SourcesPath = srcPath
			var arr []map[string]any
			if json.Unmarshal(raw, &arr) == nil {
				st.SourceCount = len(arr)
			}
		}
	}
	s.procMu.Lock()
	if s.filmPID > 0 && isProcessAlive(s.filmPID) {
		st.Running = true
		st.PID = s.filmPID
	}
	if !s.filmLastRestore.IsZero() {
		st.LastRestoreAt = s.filmLastRestore.Format(time.RFC3339)
	}
	s.procMu.Unlock()
	return st
}

// LaunchHuahuaFilm launches the real standalone HuahuaFilm.exe desktop application.
func (s *Service) LaunchHuahuaFilm() (*HuahuaFilmStatus, error) {
	exe, _ := s.DiscoverHuahuaFilm()
	if exe == "" {
		return nil, fmt.Errorf("%w: 未在本机检测到独立版花花影视程序 (HuahuaFilm.exe)", ErrEcoNotFound)
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动独立版花花影视失败: %w", err)
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	s.procMu.Lock()
	s.filmPID = pid
	s.procMu.Unlock()

	go func(c *exec.Cmd, p int) {
		_ = c.Wait()
		s.procMu.Lock()
		if s.filmPID == p {
			s.filmPID = 0
		}
		s.procMu.Unlock()
	}(cmd, pid)

	st := s.GetHuahuaFilmStatus()
	st.Running = true
	st.PID = pid
	return &st, nil
}

// RestoreHuahuaFilmWindow records a boss-key restore event and re-invokes HuahuaFilm.exe if detected
// (HuahuaFilm.exe single-instance handler restores any boss-key hidden window automatically).
func (s *Service) RestoreHuahuaFilmWindow() (*HuahuaFilmStatus, error) {
	s.procMu.Lock()
	s.filmLastRestore = time.Now()
	s.procMu.Unlock()

	exe, _ := s.DiscoverHuahuaFilm()
	if exe != "" {
		cmd := exec.Command(exe, "--restore")
		cmd.Dir = filepath.Dir(exe)
		_ = cmd.Start()
		go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	}
	st := s.GetHuahuaFilmStatus()
	return &st, nil
}

func mergeProcessEnv(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(overrides))
	upperKeys := make(map[string]bool, len(overrides))
	for k := range overrides {
		upperKeys[strings.ToUpper(k)] = true
	}
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			if upperKeys[strings.ToUpper(kv[:idx])] {
				continue
			}
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	return err == nil && p != nil
}
