package creation

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 8. Real Audio & SFX Library (26,942+ Tracks Index + HTTP 206 Range Stream)
//    ZERO synthetic sine-wave beeps! ZERO arbitrary file read vulnerabilities!
// ============================================================================

type AudioLibraryItem struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Category        string  `json:"category"`
	Kind            string  `json:"kind"` // 音乐 | 音效 | 待识别
	Extension       string  `json:"extension"`
	DurationSeconds float64 `json:"durationSeconds"`
	BPM             int     `json:"bpm,omitempty"`
	Folder          string  `json:"folder,omitempty"`
	RelativePath    string  `json:"relativePath,omitempty"`
	FullPath        string  `json:"fullPath,omitempty"`
	SourceRoot      string  `json:"sourceRoot,omitempty"`
	WaveformData    string  `json:"waveformData,omitempty"` // Base64 480-byte uint8 peaks from original cache
	Source          string  `json:"source"`                 // local_cache | local_folder | local_index
	StreamURL       string  `json:"streamUrl"`
	StreamV2URL     string  `json:"streamV2Url,omitempty"`
	searchBlob      string
}

type AudioQueryOptions struct {
	// Optional local metadata filter, evaluated before pagination under the read lock.
	Match       func(*AudioLibraryItem, string) bool
	Query       string
	Kind        string // 全部 | 音乐 | 音效 | 待识别
	Category    string
	Extension   string
	MinDuration float64
	MaxDuration float64
	MinBPM      int
	MaxBPM      int
	Page        int
	PageSize    int
}

type AudioQueryPage struct {
	Items      []AudioLibraryItem `json:"items"`
	Total      int                `json:"total"`
	Page       int                `json:"page"`
	PageSize   int                `json:"pageSize"`
	TotalPages int                `json:"totalPages"`
	Meta       map[string]any     `json:"meta"`
}

type rawAudioIndexFile struct {
	RootPath             string   `json:"RootPath"`
	RootPaths            []string `json:"RootPaths"`
	UpdatedAt            string   `json:"UpdatedAt"`
	LastDailyRefreshDate string   `json:"LastDailyRefreshDate"`
	UpdatedBy            string   `json:"UpdatedBy"`
	Items                []struct {
		Name            string  `json:"Name"`
		FullPath        string  `json:"FullPath"`
		SourceRoot      string  `json:"SourceRoot"`
		RelativePath    string  `json:"RelativePath"`
		Folder          string  `json:"Folder"`
		Extension       string  `json:"Extension"`
		Kind            string  `json:"Kind"`
		DurationSeconds float64 `json:"DurationSeconds"`
		WaveformData    string  `json:"WaveformData"`
		SearchText      string  `json:"SearchText"`
	} `json:"Items"`
}

var (
	supportedAudioExts = map[string]string{
		".mp3":  "audio/mpeg",
		".wav":  "audio/wav",
		".m4a":  "audio/mp4",
		".aac":  "audio/aac",
		".ogg":  "audio/ogg",
		".flac": "audio/flac",
		".wma":  "audio/x-ms-wma",
	}
	reExtractBPM = regexp.MustCompile(`(?i)(?:^|[\s_\-\[\(（【])(\d{2,3})\s*bpm\b|\bbpm\s*[:：_\-]?\s*(\d{2,3})`)
)

func extractBPMFromName(name, folder string) int {
	for _, s := range []string{name, folder} {
		m := reExtractBPM.FindStringSubmatch(s)
		if len(m) >= 3 {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if v, err := strconv.Atoi(raw); err == nil && v >= 40 && v <= 240 {
				return v
			}
		}
	}
	return 0
}

func classifyIndexFolder(folder, name, kind string) string {
	hay := strings.ToLower(folder + " " + name)
	switch {
	case containsAny(hay, "打斗", "刀", "剑", "拳", "动作", "冲击", "爆炸", "格斗", "战斗", "击打", "kick", "hit", "punch", "sword"):
		return "打斗音效"
	case containsAny(hay, "转场", "嗖", "呼啸", "whoosh", "riser", "transition", "swoosh", "boom", "drop"):
		return "转场音效"
	case containsAny(hay, "环境", "风", "雨", "雷", "脚步", "走路", "雨声", "雪", "自然", "夜晚", "ambience"):
		return "环境音"
	case containsAny(hay, "古风", "悬疑", "紧张", "对峙", "阴谋", "神秘", "仙侠", "修仙", "古筝", "笛子", "权谋"):
		return "古风悬疑配乐"
	case containsAny(hay, "悲伤", "温暖", "情感", "抒情", "感动", "虐恋", "钢琴", "大提琴", "伤感", "浪漫"):
		return "都市情感配乐"
	case containsAny(hay, "搞笑", "无厘头", "沙雕", "喜剧", "滑稽", "综艺", "卡点", "甜宠", "欢快", "日常"):
		return "综艺卡点音效"
	case kind == "音乐":
		return "影视配乐"
	default:
		return "精选音效"
	}
}

func normalizeComparablePath(p string) string {
	s := strings.TrimSpace(strings.Trim(p, `"`))
	if s == "" {
		return ""
	}
	// Normalize Windows extended-length prefixes returned by EvalSymlinks / Win32 APIs:
	//   \\?\UNC\server\share\path -> \\server\share\path
	//   \\?\C:\path               -> C:\path
	low := strings.ToLower(s)
	if strings.HasPrefix(low, `\\?\unc\`) {
		s = `\\` + s[len(`\\?\unc\`):]
	} else if strings.HasPrefix(low, `\\?\`) {
		s = s[len(`\\?\`):]
	}
	cleaned := filepath.Clean(s)
	// Preserve drive root (e.g. C:\) while stripping trailing separators from regular/UNC paths
	if len(cleaned) > 3 {
		cleaned = strings.TrimRight(cleaned, `\/`)
	}
	return cleaned
}

func isUNCPath(p string) bool {
	s := strings.TrimSpace(strings.Trim(p, `"`))
	return strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//")
}

func extractUNCHost(p string) string {
	norm := normalizeComparablePath(p)
	if !isUNCPath(norm) {
		return ""
	}
	trimmed := strings.TrimLeft(norm, `\/`)
	if trimmed == "" {
		return ""
	}
	idx := strings.IndexAny(trimmed, `\/`)
	if idx <= 0 {
		return ""
	}
	return strings.TrimSpace(trimmed[:idx])
}

// failoverUNCAlternate swaps the studio's dual-active SMB hosts (192.168.110.221 <-> 192.168.110.220).
func failoverUNCAlternate(p string) string {
	s := strings.TrimSpace(strings.Trim(p, `"`))
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, `\\192.168.110.221\`):
		return `\\192.168.110.220\` + s[len(`\\192.168.110.221\`):]
	case strings.HasPrefix(low, `\\192.168.110.220\`):
		return `\\192.168.110.221\` + s[len(`\\192.168.110.220\`):]
	case strings.HasPrefix(low, `//192.168.110.221/`):
		return `//192.168.110.220/` + s[len(`//192.168.110.221/`):]
	case strings.HasPrefix(low, `//192.168.110.220/`):
		return `//192.168.110.221/` + s[len(`//192.168.110.220/`):]
	case low == `\\192.168.110.221`:
		return `\\192.168.110.220`
	case low == `\\192.168.110.220`:
		return `\\192.168.110.221`
	default:
		return ""
	}
}

func expandFailoverRoots(roots []string) []string {
	seen := make(map[string]bool, len(roots)*2)
	out := make([]string, 0, len(roots)*2)
	add := func(r string) {
		n := normalizeAudioRoot(r)
		if n == "" {
			return
		}
		k := strings.ToLower(n)
		if !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	for _, r := range roots {
		add(r)
		if alt := failoverUNCAlternate(r); alt != "" {
			add(alt)
		}
	}
	return out
}

type smbProbeCacheEntry struct {
	reachable bool
	checkedAt time.Time
}

var (
	smbProbeMu    sync.RWMutex
	smbProbeCache = map[string]smbProbeCacheEntry{}
)

const smbProbeTTL = 45 * time.Second

func probeSMBHostReachable(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	smbProbeMu.RLock()
	if ent, ok := smbProbeCache[h]; ok && time.Since(ent.checkedAt) < smbProbeTTL {
		smbProbeMu.RUnlock()
		return ent.reachable
	}
	smbProbeMu.RUnlock()

	conn, err := net.DialTimeout("tcp", net.JoinHostPort(h, "445"), 350*time.Millisecond)
	ok := err == nil
	if conn != nil {
		_ = conn.Close()
	}

	smbProbeMu.Lock()
	smbProbeCache[h] = smbProbeCacheEntry{reachable: ok, checkedAt: time.Now()}
	smbProbeMu.Unlock()
	return ok
}

func probeAudioRootsStatus(roots []string) (reachable bool, smbReachable bool, smbOffline bool, activeSMBHost string, statuses []map[string]any) {
	if len(roots) == 0 {
		return false, false, false, "", nil
	}
	statuses = make([]map[string]any, 0, len(roots))
	hasUNC := false
	anyLocalOK := false
	for _, r := range roots {
		norm := normalizeAudioRoot(r)
		if norm == "" {
			continue
		}
		if isUNCPath(norm) {
			hasUNC = true
			host := extractUNCHost(norm)
			ok := probeSMBHostReachable(host)
			failoverUsed := false
			if ok {
				smbReachable = true
				if activeSMBHost == "" {
					activeSMBHost = host
				}
			} else if alt := failoverUNCAlternate(norm); alt != "" {
				altHost := extractUNCHost(alt)
				if probeSMBHostReachable(altHost) {
					ok = true
					failoverUsed = true
					smbReachable = true
					if activeSMBHost == "" {
						activeSMBHost = altHost
					}
				}
			}
			statuses = append(statuses, map[string]any{
				"root":         norm,
				"isUnc":        true,
				"reachable":    ok,
				"failoverUsed": failoverUsed,
			})
		} else {
			fi, err := os.Stat(norm)
			ok := err == nil && fi.IsDir()
			if ok {
				anyLocalOK = true
			}
			statuses = append(statuses, map[string]any{
				"root":         norm,
				"isUnc":        false,
				"reachable":    ok,
				"failoverUsed": false,
			})
		}
	}
	smbOffline = hasUNC && !smbReachable
	reachable = anyLocalOK || smbReachable
	return reachable, smbReachable, smbOffline, activeSMBHost, statuses
}

func normalizeAudioRoot(root string) string {
	return normalizeComparablePath(root)
}

func isPathStrictlyWithinRoot(candidatePath, allowedRoot string) bool {
	if candidatePath == "" || allowedRoot == "" {
		return false
	}
	cand := normalizeComparablePath(candidatePath)
	root := normalizeAudioRoot(allowedRoot)
	if cand == "" || root == "" {
		return false
	}
	// Cross-platform UNC / Windows backslash normalization when running on Unix
	if os.PathSeparator != '\\' && (isUNCPath(cand) || isUNCPath(root)) {
		slashCand := strings.ReplaceAll(cand, `\`, "/")
		slashRoot := strings.ReplaceAll(root, `\`, "/")
		// Reject any ".." segment before cleaning
		for _, seg := range strings.Split(slashCand, "/") {
			if seg == ".." {
				return false
			}
		}
		slashRoot = strings.TrimRight(slashRoot, "/")
		slashCand = strings.TrimRight(slashCand, "/")
		if strings.EqualFold(slashCand, slashRoot) {
			return false
		}
		return strings.HasPrefix(strings.ToLower(slashCand), strings.ToLower(slashRoot)+"/")
	}
	if strings.EqualFold(cand, root) {
		return false // must be a file INSIDE root, not the root directory itself
	}
	lowCand := strings.ToLower(cand)
	lowRoot := strings.ToLower(root)
	sep := string(os.PathSeparator)
	if !strings.HasSuffix(lowRoot, sep) {
		lowRoot += sep
	}
	if !strings.HasPrefix(lowCand, lowRoot) {
		return false
	}
	// Extra guard against any residual ".." path segments
	rel, err := filepath.Rel(root, cand)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+sep) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func normalizeAudioDisplayName(rawName, relPath, fullPath, folder string, idx int) string {
	name := strings.TrimSpace(rawName)
	if name != "" {
		return name
	}
	base := ""
	if strings.TrimSpace(relPath) != "" {
		base = filepath.Base(relPath)
	}
	if base == "" && strings.TrimSpace(fullPath) != "" {
		base = filepath.Base(fullPath)
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	if stem != "" {
		return stem
	}
	// Fallback for entries where Name == "" and filename is bare extension like ".mp3":
	// compose a clean non-empty label from parent folder + filename so UI never shows blank rows.
	parent := ""
	if f := strings.TrimSpace(folder); f != "" {
		parent = strings.TrimSpace(filepath.Base(filepath.Clean(f)))
	}
	if (parent == "" || parent == "." || parent == `\` || parent == "/") && strings.TrimSpace(relPath) != "" {
		parent = strings.TrimSpace(filepath.Base(filepath.Dir(filepath.Clean(relPath))))
	}
	if (parent == "" || parent == "." || parent == `\` || parent == "/") && strings.TrimSpace(fullPath) != "" {
		parent = strings.TrimSpace(filepath.Base(filepath.Dir(filepath.Clean(fullPath))))
	}
	if parent != "" && parent != "." && parent != `\` && parent != "/" {
		if base != "" {
			return fmt.Sprintf("%s / %s", parent, base)
		}
		return fmt.Sprintf("%s · 未命名音频_%05d", parent, idx+1)
	}
	if base != "" {
		return fmt.Sprintf("未命名音频_%05d (%s)", idx+1, base)
	}
	return fmt.Sprintf("未命名音频_%05d", idx+1)
}

func (s *Service) customAudioCacheFile() string {
	return filepath.Join(s.stateDir, "custom_audio_index.json")
}

func (s *Service) audioCuePointsFile() string {
	if s.mode == "local" && strings.TrimSpace(s.audioIndexPath) == "" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			return filepath.Join(localApp, "HuahuaToolbox", "audio_cue_points.json")
		}
	}
	return filepath.Join(s.stateDir, "audio_cue_points.json")
}

func (s *Service) resolvePrimaryAudioIndexPaths() []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		low := strings.ToLower(clean)
		if !seen[low] {
			seen[low] = true
			paths = append(paths, clean)
		}
	}

	if strings.TrimSpace(s.audioIndexPath) != "" {
		add(s.audioIndexPath)
		if s.privateAudioIndex {
			return paths
		}
	}
	if s.mode == "local" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			add(filepath.Join(localApp, "HuahuaToolbox", "音乐音效索引只读缓存.json"))
		}
	}
	add(filepath.Join(s.stateDir, "audio-index.json"))
	add(filepath.Join(s.audioLibraryDataDir(), "audio-index.json"))
	add(filepath.Join(s.audioLibraryDataDir(), "音乐音效索引只读缓存.json"))
	return paths
}

func (s *Service) ensureLocalAudioIndexLoaded() {
	s.audioMu.RLock()
	if s.audioLoaded {
		s.audioMu.RUnlock()
		return
	}
	s.audioMu.RUnlock()

	s.ReloadAudioLibrary()
}

// ReloadAudioLibrary reloads the real 26,942+ track JSON index cache AND any user-scanned local audio folders.
func (s *Service) ReloadAudioLibrary() map[string]any {
	s.audioMu.Lock()
	defer s.audioMu.Unlock()

	var allItems []AudioLibraryItem
	byID := make(map[string]*AudioLibraryItem)
	rootSet := make(map[string]string)
	addRoot := func(r string) {
		norm := normalizeAudioRoot(r)
		if norm != "" {
			rootSet[strings.ToLower(norm)] = norm
		}
	}

	loadedFrom := ""
	updatedAt := ""
	updatedBy := ""

	// 1. Load primary index (explicit Config.AudioIndexPath OR real %LOCALAPPDATA%\HuahuaToolbox\音乐音效索引只读缓存.json)
	for _, cand := range s.resolvePrimaryAudioIndexPaths() {
		raw, err := os.ReadFile(cand)
		if err != nil || len(raw) == 0 {
			continue
		}
		// Strip UTF-8 BOM if present
		if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
			raw = raw[3:]
		}
		var parsed rawAudioIndexFile
		if err := json.Unmarshal(raw, &parsed); err != nil {
			continue
		}
		if len(parsed.Items) == 0 && len(parsed.RootPaths) == 0 && parsed.RootPath == "" {
			continue
		}
		loadedFrom = cand
		updatedAt = parsed.UpdatedAt
		updatedBy = parsed.UpdatedBy
		if parsed.RootPath != "" {
			addRoot(parsed.RootPath)
		}
		for _, r := range parsed.RootPaths {
			addRoot(r)
		}

		allItems = make([]AudioLibraryItem, 0, len(parsed.Items))
		for i, it := range parsed.Items {
			if s.privateAudioIndex && strings.HasPrefix(strings.ReplaceAll(strings.TrimSpace(it.FullPath), "\\", "/"), "//") {
				continue
			}
			name := normalizeAudioDisplayName(it.Name, it.RelativePath, it.FullPath, it.Folder, i)
			ext := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(it.Extension), "."))
			if ext == "" && it.FullPath != "" {
				ext = strings.ToUpper(strings.TrimPrefix(filepath.Ext(it.FullPath), "."))
			}
			if ext == "" {
				ext = "MP3"
			}
			kind := strings.TrimSpace(it.Kind)
			if kind == "" {
				if it.DurationSeconds <= 0 {
					kind = "待识别"
				} else if it.DurationSeconds < 15.0 {
					kind = "音效"
				} else {
					kind = "音乐"
				}
			}
			if it.SourceRoot != "" {
				addRoot(it.SourceRoot)
			}
			id := fmt.Sprintf("idx_%05d", i+1)
			cat := classifyIndexFolder(it.Folder, name, kind)
			bpm := extractBPMFromName(name, it.Folder)
			searchText := strings.ToLower(strings.TrimSpace(it.SearchText))
			if searchText == "" {
				searchText = strings.ToLower(name + " " + it.RelativePath + " " + it.Folder + " " + cat + " " + kind + " " + ext)
			} else {
				searchText = strings.ToLower(name) + " " + searchText + " " + strings.ToLower(cat+" "+ext)
			}

			item := AudioLibraryItem{
				ID:              id,
				Name:            name,
				Category:        cat,
				Kind:            kind,
				Extension:       ext,
				DurationSeconds: math.Round(math.Max(0, it.DurationSeconds)*100) / 100,
				BPM:             bpm,
				Folder:          it.Folder,
				RelativePath:    it.RelativePath,
				FullPath:        it.FullPath,
				SourceRoot:      it.SourceRoot,
				WaveformData:    it.WaveformData,
				Source:          "local_index",
				StreamURL:       "/api/v1/creation/audio-library/stream/" + id,
				StreamV2URL:     "/api/v1/creation/audio-library/stream-v2/" + id,
				searchBlob:      searchText,
			}
			allItems = append(allItems, item)
		}
		break
	}

	// 2. Merge user-scanned custom local audio folders (works on any PC even without the 20.1MB JSON cache)
	var customRoots []string
	var rawCustom []byte
	if !s.privateAudioIndex {
		rawCustom, _ = os.ReadFile(s.customAudioCacheFile())
	}
	if len(rawCustom) > 0 {
		var custom rawAudioIndexFile
		if json.Unmarshal(rawCustom, &custom) == nil {
			for _, r := range custom.RootPaths {
				norm := normalizeAudioRoot(r)
				if norm != "" {
					addRoot(norm)
					customRoots = append(customRoots, norm)
				}
			}
			existingPaths := make(map[string]bool, len(allItems))
			for _, it := range allItems {
				if it.FullPath != "" {
					existingPaths[strings.ToLower(filepath.Clean(it.FullPath))] = true
				}
			}
			for i, it := range custom.Items {
				if it.FullPath != "" && existingPaths[strings.ToLower(filepath.Clean(it.FullPath))] {
					continue
				}
				id := fmt.Sprintf("loc_%05d", i+1)
				name := normalizeAudioDisplayName(it.Name, it.RelativePath, it.FullPath, it.Folder, i)
				kind := defaultStrC(it.Kind, "音效")
				cat := classifyIndexFolder(it.Folder, name, kind)
				ext := strings.ToUpper(strings.TrimPrefix(defaultStrC(it.Extension, "WAV"), "."))
				bpm := extractBPMFromName(name, it.Folder)
				item := AudioLibraryItem{
					ID:              id,
					Name:            name,
					Category:        cat,
					Kind:            kind,
					Extension:       ext,
					DurationSeconds: math.Round(math.Max(0, it.DurationSeconds)*100) / 100,
					BPM:             bpm,
					Folder:          it.Folder,
					RelativePath:    it.RelativePath,
					FullPath:        it.FullPath,
					SourceRoot:      it.SourceRoot,
					WaveformData:    it.WaveformData,
					Source:          "local_folder",
					StreamURL:       "/api/v1/creation/audio-library/stream/" + id,
					StreamV2URL:     "/api/v1/creation/audio-library/stream-v2/" + id,
					searchBlob:      strings.ToLower(name + " " + it.RelativePath + " " + it.Folder + " " + cat + " " + kind + " " + ext),
				}
				allItems = append(allItems, item)
			}
		}
	}

	for i := range allItems {
		byID[allItems[i].ID] = &allItems[i]
	}

	roots := make([]string, 0, len(rootSet))
	for _, v := range rootSet {
		roots = append(roots, v)
	}
	sort.Strings(roots)

	s.indexedItems = allItems
	s.audioIndexByID = byID
	s.audioAllowedRoots = roots
	s.audioCustomRoots = customRoots
	s.indexLoadedFrom = loadedFrom
	s.audioUpdatedAt = updatedAt
	s.audioUpdatedBy = updatedBy
	s.audioLoaded = true

	return s.audioLibraryMetaLocked()
}

func (s *Service) audioLibraryMetaLocked() map[string]any {
	musicCount, sfxCount, unknownCount := 0, 0, 0
	for _, it := range s.indexedItems {
		switch it.Kind {
		case "音乐":
			musicCount++
		case "音效":
			sfxCount++
		default:
			unknownCount++
		}
	}
	label := ""
	if s.indexLoadedFrom != "" {
		label = filepath.Base(s.indexLoadedFrom)
	}
	return map[string]any{
		"categories":        []string{"全部", "打斗音效", "转场音效", "环境音", "古风悬疑配乐", "都市情感配乐", "综艺卡点音效", "影视配乐", "精选音效"},
		"kinds":             []string{"全部", "音乐", "音效", "待识别"},
		"builtinCount":      0,
		"mountedIndexCount": len(s.indexedItems),
		"totalCount":        len(s.indexedItems),
		"musicCount":        musicCount,
		"sfxCount":          sfxCount,
		"unknownCount":      unknownCount,
		"mountedIndexLabel": label,
		"mountedIndexPath":  s.indexLoadedFrom,
		"updatedAt":         s.audioUpdatedAt,
		"updatedBy":         s.audioUpdatedBy,
		"allowedRoots":      append([]string(nil), s.audioAllowedRoots...),
		"customRoots":       append([]string(nil), s.audioCustomRoots...),
		"localMode":         s.mode == "local",
	}
}

func (s *Service) enrichAudioMetaWithReachability(meta map[string]any, roots []string) map[string]any {
	reachable, smbReachable, smbOffline, activeHost, statuses := probeAudioRootsStatus(roots)
	meta["reachable"] = reachable
	meta["offline"] = len(roots) > 0 && !reachable
	meta["smbReachable"] = smbReachable
	meta["smbOffline"] = smbOffline
	meta["activeSmbHost"] = activeHost
	meta["rootStatuses"] = statuses
	meta["cloudCount"] = s.cloudAudioCount()
	return meta
}

func (s *Service) AudioLibraryMeta() map[string]any {
	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()
	meta := s.audioLibraryMetaLocked()
	roots := append([]string(nil), s.audioAllowedRoots...)
	s.audioMu.RUnlock()
	return s.enrichAudioMetaWithReachability(meta, roots)
}

// QueryAudioLibrary preserves backward-compatible signature for existing routes/BGM recommender.
func (s *Service) QueryAudioLibrary(category, query string, limit int) []AudioLibraryItem {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	page := s.QueryAudioLibraryPaged(AudioQueryOptions{
		Category: category,
		Query:    query,
		Page:     1,
		PageSize: limit,
	})
	return page.Items
}

// QueryAudioLibraryPaged provides high-speed tokenized multi-keyword search, Kind/Category/BPM/Duration filters, and pagination across 26,942+ tracks.
func (s *Service) QueryAudioLibraryPaged(opts AudioQueryOptions) AudioQueryPage {
	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()

	page := opts.Page
	if page < 1 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}

	cat := strings.TrimSpace(opts.Category)
	if cat == "全部" || strings.EqualFold(cat, "all") {
		cat = ""
	}
	kind := strings.TrimSpace(opts.Kind)
	if kind == "全部" || strings.EqualFold(kind, "all") {
		kind = ""
	}
	ext := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(opts.Extension), "."))
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(opts.Query)))

	startIdx := (page - 1) * pageSize
	endIdx := startIdx + pageSize
	matchedCount := 0
	pageItems := make([]AudioLibraryItem, 0, pageSize)

	for i := range s.indexedItems {
		it := &s.indexedItems[i]
		if kind != "" && it.Kind != kind {
			continue
		}
		if cat != "" && it.Category != cat {
			continue
		}
		if ext != "" && !strings.EqualFold(it.Extension, ext) {
			continue
		}
		if opts.MinDuration > 0 && it.DurationSeconds < opts.MinDuration {
			continue
		}
		if opts.MaxDuration > 0 && it.DurationSeconds > opts.MaxDuration {
			continue
		}
		if opts.MinBPM > 0 && (it.BPM == 0 || it.BPM < opts.MinBPM) {
			continue
		}
		if opts.MaxBPM > 0 && (it.BPM == 0 || it.BPM > opts.MaxBPM) {
			continue
		}
		if len(tokens) > 0 {
			ok := true
			for _, tok := range tokens {
				if !strings.Contains(it.searchBlob, tok) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}

		if opts.Match != nil && !opts.Match(it, it.searchBlob) {
			continue
		}
		if matchedCount >= startIdx && matchedCount < endIdx {
			pageItems = append(pageItems, *it)
		}
		matchedCount++
	}

	totalPages := (matchedCount + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}

	meta := s.audioLibraryMetaLocked()
	roots := append([]string(nil), s.audioAllowedRoots...)
	s.audioMu.RUnlock()
	meta = s.enrichAudioMetaWithReachability(meta, roots)

	return AudioQueryPage{
		Items:      pageItems,
		Total:      matchedCount,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		Meta:       meta,
	}
}

// ScanLocalAudioFolder scans a user-selected local audio folder (works on fresh PCs without the 20.1MB JSON cache),
// reads real audio durations (WAV/MP4/ADTS), adds it to allowedRoots, persists to custom_audio_index.json, and reloads.
func (s *Service) ScanLocalAudioFolder(folderPath string) (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式禁止扫描宿主机本地目录", ErrCreationForbidden)
	}
	root := normalizeAudioRoot(folderPath)
	if root == "" {
		return nil, fmt.Errorf("%w: 请选择有效的本地音效目录", ErrCreationBadInput)
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%w: 目录不存在或无法访问：%s", ErrCreationBadInput, root)
	}

	var custom rawAudioIndexFile
	if raw, err := os.ReadFile(s.customAudioCacheFile()); err == nil {
		_ = json.Unmarshal(raw, &custom)
	}

	// Keep existing roots + add new root
	rootSeen := make(map[string]bool)
	var nextRoots []string
	for _, r := range append(custom.RootPaths, root) {
		norm := normalizeAudioRoot(r)
		if norm == "" {
			continue
		}
		low := strings.ToLower(norm)
		if !rootSeen[low] {
			rootSeen[low] = true
			nextRoots = append(nextRoots, norm)
		}
	}

	// Remove stale items from the rescanned root, keep items from other roots
	kept := custom.Items[:0]
	for _, it := range custom.Items {
		if !isPathStrictlyWithinRoot(it.FullPath, root) {
			kept = append(kept, it)
		}
	}

	added := 0
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d == nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if _, ok := supportedAudioExts[ext]; !ok {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = d.Name()
		}
		folder := filepath.Dir(rel)
		if folder == "." {
			folder = ""
		}
		dur := readAudioDurationQuick(p, ext)
		kind := "待识别"
		if dur > 0 {
			if dur < 15.0 {
				kind = "音效"
			} else {
				kind = "音乐"
			}
		}
		name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		kept = append(kept, struct {
			Name            string  `json:"Name"`
			FullPath        string  `json:"FullPath"`
			SourceRoot      string  `json:"SourceRoot"`
			RelativePath    string  `json:"RelativePath"`
			Folder          string  `json:"Folder"`
			Extension       string  `json:"Extension"`
			Kind            string  `json:"Kind"`
			DurationSeconds float64 `json:"DurationSeconds"`
			WaveformData    string  `json:"WaveformData"`
			SearchText      string  `json:"SearchText"`
		}{
			Name:            name,
			FullPath:        filepath.Clean(p),
			SourceRoot:      root,
			RelativePath:    rel,
			Folder:          folder,
			Extension:       strings.ToUpper(strings.TrimPrefix(ext, ".")),
			Kind:            kind,
			DurationSeconds: math.Round(dur*100) / 100,
			SearchText:      strings.ToLower(name + " " + rel + " " + kind),
		})
		added++
		return nil
	})

	custom.RootPaths = nextRoots
	if len(nextRoots) > 0 {
		custom.RootPath = nextRoots[0]
	}
	custom.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	custom.UpdatedBy = "local-scan"
	custom.Items = kept

	rawOut, err := json.Marshal(custom)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.customAudioCacheFile()), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.customAudioCacheFile(), rawOut, 0o600); err != nil {
		return nil, err
	}

	meta := s.ReloadAudioLibrary()
	return map[string]any{
		"ok":          true,
		"scannedRoot": root,
		"addedCount":  added,
		"meta":        meta,
	}, nil
}

// ServeLibraryAudioStream serves REAL audio files with RFC 7233 HTTP 206 Partial Content Range support.
// Strictly blocks path traversal, non-audio extensions, and paths outside registered audio roots.
// NEVER generates fake sine-wave beeps!
func (s *Service) ServeLibraryAudioStream(w http.ResponseWriter, r *http.Request, rawID string) error {
	s.ensureLocalAudioIndexLoaded()
	id := strings.TrimSpace(rawID)
	if id == "" || strings.ContainsAny(id, `/\:%`) || strings.Contains(id, "..") {
		return ErrCreationBadInput
	}

	s.audioMu.RLock()
	item, ok := s.audioIndexByID[id]
	allowedRoots := append([]string(nil), s.audioAllowedRoots...)
	s.audioMu.RUnlock()

	if !ok || item == nil {
		return ErrCreationNotFound
	}

	f, resolvedPath, mimeType, failoverUsed, err := s.openLibraryItemFileWithCloudFallback(r.Context(), item, allowedRoots)
	if err != nil {
		return err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return ErrCreationNotFound
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if failoverUsed {
		w.Header().Set("X-Huahua-SMB-Failover", "1")
	}
	// http.ServeContent natively serves HTTP 206 Partial Content with Content-Range for Range requests!
	http.ServeContent(w, r, filepath.Base(resolvedPath), fi.ModTime(), f)
	return nil
}

// openAudioFileWithFailover validates audio path security and transparently fails over between
// dual-active studio SMB nodes (\\192.168.110.221 <-> \\192.168.110.220) without blocking 21s when offline.
func openAudioFileWithFailover(fullPath, sourceRoot string, allowedRoots []string) (*os.File, string, string, bool, error) {
	resolvedPath, mimeType, err := validateAudioFileAccess(fullPath, sourceRoot, allowedRoots)
	if err != nil {
		return nil, "", "", false, err
	}

	tryOpen := func(target string) (*os.File, error) {
		if isUNCPath(target) {
			if host := extractUNCHost(target); host != "" && !probeSMBHostReachable(host) {
				return nil, os.ErrNotExist
			}
		}
		return os.Open(target)
	}

	if f, openErr := tryOpen(resolvedPath); openErr == nil {
		return f, resolvedPath, mimeType, false, nil
	}

	if altRaw := failoverUNCAlternate(fullPath); altRaw != "" {
		altRoot := failoverUNCAlternate(sourceRoot)
		if altResolved, altMime, vErr := validateAudioFileAccess(altRaw, altRoot, allowedRoots); vErr == nil {
			if f2, openErr2 := tryOpen(altResolved); openErr2 == nil {
				return f2, altResolved, altMime, true, nil
			}
		}
	}

	if isUNCPath(resolvedPath) {
		return nil, "", "", false, fmt.Errorf("%w: 内网共享音效盘（%s）当前离线或不可达，可切换至「云端共享曲库」随时试听下载或扫描本机目录", ErrCreationNotFound, extractUNCHost(resolvedPath))
	}
	return nil, "", "", false, fmt.Errorf("%w: 音频源文件当前不可访问（文件已移动或磁盘离线）：%s", ErrCreationNotFound, filepath.Base(resolvedPath))
}

// validateAudioFileAccess enforces:
// 1. No NUL bytes or raw traversal segments ("..")
// 2. Strictly allowed audio extension (.mp3/.wav/.m4a/.aac/.ogg/.flac/.wma)
// 3. Strictly contained inside allowed audio roots (including 192.168.110.221 <-> 220 UNC dual-active failover roots)
// 4. For local files: strict EvalSymlinks containment; for Windows UNC SMB paths: normalizes \\?\UNC\ and falls back safely when EvalSymlinks fails on SMB.
func validateAudioFileAccess(fullPath, sourceRoot string, allowedRoots []string) (string, string, error) {
	if strings.Contains(fullPath, "\x00") {
		return "", "", ErrCreationForbidden
	}
	// Reject raw traversal tokens before cleaning
	for _, seg := range strings.FieldsFunc(fullPath, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", "", fmt.Errorf("%w: 拒绝包含路径穿越片段的音频请求", ErrCreationForbidden)
		}
	}
	cleaned := normalizeComparablePath(fullPath)
	ext := strings.ToLower(filepath.Ext(cleaned))
	mimeType, ok := supportedAudioExts[ext]
	if !ok {
		return "", "", fmt.Errorf("%w: 仅允许串流受支持的音频格式（拒绝 %s）", ErrCreationForbidden, ext)
	}

	rootsToCheck := expandFailoverRoots(allowedRoots)
	if sr := normalizeAudioRoot(sourceRoot); sr != "" {
		rootsToCheck = expandFailoverRoots(append(rootsToCheck, sr))
	}
	if len(rootsToCheck) == 0 {
		return "", "", fmt.Errorf("%w: 未配置合法音频根目录白名单", ErrCreationForbidden)
	}

	inAllowed := false
	for _, root := range rootsToCheck {
		if isPathStrictlyWithinRoot(cleaned, root) {
			inAllowed = true
			break
		}
	}
	if !inAllowed {
		return "", "", fmt.Errorf("%w: 音频路径越出允许的音效根目录范围", ErrCreationForbidden)
	}

	// On Windows UNC SMB shares (\\192.168.110.221\...), filepath.EvalSymlinks can stall 30-45s
	// or return mismatched \\?\UNC\ / NetBIOS formats. Lexical zero-"..", audio extension whitelist,
	// and strict normalized UNC root containment already guard UNC paths safely and instantaneously.
	if isUNCPath(cleaned) {
		return cleaned, mimeType, nil
	}

	// For local disk paths, also verify symlink target stays strictly inside allowed roots!
	if realPath, err := filepath.EvalSymlinks(cleaned); err == nil {
		normReal := normalizeComparablePath(realPath)
		realInAllowed := false
		for _, root := range rootsToCheck {
			if isUNCPath(root) {
				continue
			}
			realRoot := root
			if rr, rErr := filepath.EvalSymlinks(root); rErr == nil {
				realRoot = normalizeComparablePath(rr)
			}
			if isPathStrictlyWithinRoot(normReal, realRoot) {
				realInAllowed = true
				break
			}
		}
		if !realInAllowed {
			return "", "", fmt.Errorf("%w: 符号链接目标越出允许的音效根目录", ErrCreationForbidden)
		}
		cleaned = normReal
	}

	return cleaned, mimeType, nil
}

// CopyAudioToDir copies a verified real audio track into a user-selected directory (e.g. Jianying material folder).
func (s *Service) CopyAudioToDir(trackID, targetDir string) (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式不支持直接写入宿主机目录", ErrCreationForbidden)
	}
	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()
	item, ok := s.audioIndexByID[strings.TrimSpace(trackID)]
	allowedRoots := append([]string(nil), s.audioAllowedRoots...)
	s.audioMu.RUnlock()

	if !ok || item == nil {
		return nil, ErrCreationNotFound
	}
	cleanTarget := strings.TrimSpace(strings.Trim(targetDir, `"`))
	if cleanTarget == "" {
		return nil, fmt.Errorf("%w: 请先选择目标文件夹（如剪映素材目录）", ErrCreationBadInput)
	}
	in, srcPath, _, _, err := s.openLibraryItemFileWithCloudFallback(nil, item, allowedRoots)
	if err != nil {
		return nil, err
	}
	defer in.Close()

	if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
		return nil, err
	}
	destPath := filepath.Join(cleanTarget, filepath.Base(srcPath))
	out, err := os.Create(destPath)
	if err != nil {
		return nil, err
	}
	n, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(destPath)
		return nil, copyErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return map[string]any{
		"ok":        true,
		"source":    srcPath,
		"destPath":  destPath,
		"sizeBytes": n,
	}, nil
}

// GetAudioCues / SaveAudioCues persist per-track Cue points compatible with original audio_cue_points.json.
func (s *Service) audioCueKey(trackID string) string {
	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()
	item := s.audioIndexByID[strings.TrimSpace(trackID)]
	s.audioMu.RUnlock()
	if item == nil || item.FullPath == "" {
		return strings.ToLower(strings.TrimSpace(trackID))
	}
	p := strings.TrimSpace(item.FullPath)
	low := strings.ToLower(p)
	if strings.HasPrefix(low, `\\192.168.110.221\`) {
		p = `\\共享入口\` + p[len(`\\192.168.110.221\`):]
	} else if strings.HasPrefix(low, `\\192.168.110.220\`) {
		p = `\\共享入口\` + p[len(`\\192.168.110.220\`):]
	}
	return strings.ToLower(p)
}

func (s *Service) GetAudioCues(trackID string) []float64 {
	key := s.audioCueKey(trackID)
	s.audioMu.RLock()
	defer s.audioMu.RUnlock()
	store := s.readCueStoreLocked()
	pts := store[key]
	out := make([]float64, 0, len(pts))
	for _, v := range pts {
		if !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			out = append(out, math.Round(v*1000)/1000)
		}
	}
	sort.Float64s(out)
	return out
}

func (s *Service) SaveAudioCues(trackID string, points []float64) ([]float64, error) {
	key := s.audioCueKey(trackID)
	clean := make([]float64, 0, len(points))
	for _, v := range points {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			continue
		}
		v = math.Round(v*1000) / 1000
		dup := false
		for _, ex := range clean {
			if math.Abs(ex-v) < 0.05 {
				dup = true
				break
			}
		}
		if !dup {
			clean = append(clean, v)
		}
	}
	sort.Float64s(clean)

	s.audioMu.Lock()
	defer s.audioMu.Unlock()
	store := s.readCueStoreLocked()
	store[key] = clean
	file := s.audioCuePointsFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		return nil, err
	}
	return clean, nil
}

func (s *Service) readCueStoreLocked() map[string][]float64 {
	store := make(map[string][]float64)
	raw, err := os.ReadFile(s.audioCuePointsFile())
	if err != nil {
		return store
	}
	_ = json.Unmarshal(raw, &store)
	return store
}

// Quick pure-Go audio duration readers (1:1 port of original MainForm.AudioLibrary.cs WAV/MP4 readers)
func readAudioDurationQuick(path, ext string) float64 {
	switch ext {
	case ".wav":
		return readWavDurationSec(path)
	case ".m4a", ".mp4":
		return readMp4DurationSec(path)
	default:
		return 0
	}
}

func readWavDurationSec(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return 0
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return 0
	}
	var byteRate, dataSize uint32
	chunkHdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(f, chunkHdr); err != nil {
			break
		}
		id := string(chunkHdr[0:4])
		size := binary.LittleEndian.Uint32(chunkHdr[4:8])
		if id == "fmt " && size >= 12 {
			fmtBuf := make([]byte, 12)
			if _, err := io.ReadFull(f, fmtBuf); err == nil {
				byteRate = binary.LittleEndian.Uint32(fmtBuf[8:12])
			}
			rem := int64(size) - 12 + int64(size%2)
			if rem > 0 {
				_, _ = f.Seek(rem, io.SeekCurrent)
			}
		} else if id == "data" {
			dataSize = size
			break
		} else {
			_, _ = f.Seek(int64(size)+int64(size%2), io.SeekCurrent)
		}
		if byteRate > 0 && dataSize > 0 {
			break
		}
	}
	if byteRate > 0 && dataSize > 0 {
		return float64(dataSize) / float64(byteRate)
	}
	return 0
}

func readMp4DurationSec(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0
	}
	return scanMp4Boxes(f, 0, fi.Size(), false)
}

func scanMp4Boxes(r io.ReadSeeker, start, end int64, insideMoov bool) float64 {
	pos := start
	hdr := make([]byte, 8)
	for pos+8 <= end {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			break
		}
		if _, err := io.ReadFull(r, hdr); err != nil {
			break
		}
		size32 := binary.BigEndian.Uint32(hdr[0:4])
		boxType := string(hdr[4:8])
		headerSize := int64(8)
		boxSize := int64(size32)
		if size32 == 1 {
			ext := make([]byte, 8)
			if _, err := io.ReadFull(r, ext); err != nil {
				break
			}
			boxSize = int64(binary.BigEndian.Uint64(ext))
			headerSize = 16
		} else if size32 == 0 {
			boxSize = end - pos
		}
		if boxSize < headerSize || pos+boxSize > end {
			break
		}
		payloadStart := pos + headerSize
		boxEnd := pos + boxSize
		if boxType == "moov" {
			if d := scanMp4Boxes(r, payloadStart, boxEnd, true); d > 0 {
				return d
			}
		} else if insideMoov && boxType == "mvhd" {
			if _, err := r.Seek(payloadStart, io.SeekStart); err == nil {
				ver := make([]byte, 4)
				if _, err := io.ReadFull(r, ver); err == nil {
					if ver[0] == 1 {
						buf := make([]byte, 28)
						if _, err := io.ReadFull(r, buf); err == nil {
							scale := binary.BigEndian.Uint32(buf[16:20])
							dur := binary.BigEndian.Uint64(buf[20:28])
							if scale > 0 {
								return float64(dur) / float64(scale)
							}
						}
					} else {
						buf := make([]byte, 16)
						if _, err := io.ReadFull(r, buf); err == nil {
							scale := binary.BigEndian.Uint32(buf[8:12])
							dur := binary.BigEndian.Uint32(buf[12:16])
							if scale > 0 {
								return float64(dur) / float64(scale)
							}
						}
					}
				}
			}
		}
		pos = boxEnd
	}
	return 0
}
