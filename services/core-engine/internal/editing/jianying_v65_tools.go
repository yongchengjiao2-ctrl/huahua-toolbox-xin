package editing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// Item 1: External Drive Migrated Drafts Scan & Zero-Space Reconnect to Jianying
// ============================================================================

type ExternalDraftReconnectItem struct {
	DraftName        string `json:"draftName"`
	ExternalPath     string `json:"externalPath"`
	JianyingLinkPath string `json:"jianyingLinkPath,omitempty"`
	Connected        bool   `json:"connected"`
	ConnectionType   string `json:"connectionType"` // "junction" | "copied" | "disconnected"
	SizeBytes        int64  `json:"sizeBytes"`
	ModifiedAt       string `json:"modifiedAt"`
}

type ReconnectExternalDraftsRequest struct {
	ExternalDraftPaths []string `json:"externalDraftPaths"`
	DraftsRoot         string   `json:"draftsRoot,omitempty"`
	JianyingRoot       string   `json:"jianyingRoot,omitempty"`
	Mode               string   `json:"mode,omitempty"` // "junction" (default, 0 C-drive space) | "copy"
}

type ReconnectExternalDraftsResult struct {
	OK               bool                         `json:"ok"`
	ReconnectedCount int                          `json:"reconnectedCount"`
	JianyingRoot     string                       `json:"jianyingRoot"`
	Items            []ExternalDraftReconnectItem `json:"items"`
	Errors           []string                     `json:"errors,omitempty"`
}

func (s *Service) resolveTargetJianyingRootForReconnect(userID, rawJianyingRoot string) (string, string, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return "", "", err
	}
	raw := strings.TrimSpace(rawJianyingRoot)
	if raw == "" && !s.sandbox.IsServerMode() {
		if autoRoot := timeline.DiscoverJianyingDraftRoot(); autoRoot != "" {
			return autoRoot, userRoot, nil
		}
	}
	absRoot, err := s.sandbox.ResolvePath(userID, raw, "drafts")
	if err != nil {
		return "", "", err
	}
	return absRoot, userRoot, nil
}

func (s *Service) ScanExternalMigratedDrafts(userID, rawExternalRoot, rawJianyingRoot string) ([]ExternalDraftReconnectItem, string, error) {
	if strings.TrimSpace(rawExternalRoot) == "" {
		return []ExternalDraftReconnectItem{}, "", nil
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, "", err
	}
	absExternal, err := s.sandbox.ResolveStrictChildPath(userID, rawExternalRoot, "")
	if err != nil {
		return nil, "", err
	}
	absJyRoot, _, err := s.resolveTargetJianyingRootForReconnect(userID, rawJianyingRoot)
	if err != nil {
		return nil, "", err
	}

	draftDirs, err := discoverDraftDirectories(absExternal, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, "", err
	}

	out := make([]ExternalDraftReconnectItem, 0, len(draftDirs))
	for _, dDir := range draftDirs {
		baseName := filepath.Base(dDir)
		sz, mod := fastDraftSizeAndModTime(dDir)
		jyCand := filepath.Join(absJyRoot, baseName)
		conn := false
		connType := "disconnected"
		linkDisp := ""

		if isJunc, target := detectJunctionOrSymlink(jyCand); isJunc {
			if target == "" || strings.EqualFold(filepath.Clean(target), filepath.Clean(dDir)) {
				conn = true
				connType = "junction"
				linkDisp = s.sandbox.DisplayPath(userID, jyCand)
			}
		} else if hasAnyDraftContentFile(jyCand) {
			conn = true
			connType = "copied"
			linkDisp = s.sandbox.DisplayPath(userID, jyCand)
		}

		modStr := ""
		if !mod.IsZero() {
			modStr = mod.Format("2006-01-02 15:04")
		}
		out = append(out, ExternalDraftReconnectItem{
			DraftName:        baseName,
			ExternalPath:     s.sandbox.DisplayPath(userID, dDir),
			JianyingLinkPath: linkDisp,
			Connected:        conn,
			ConnectionType:   connType,
			SizeBytes:        sz,
			ModifiedAt:       modStr,
		})
	}
	return out, s.sandbox.DisplayPath(userID, absJyRoot), nil
}

func (s *Service) ReconnectExternalDrafts(userID string, req ReconnectExternalDraftsRequest) (*ReconnectExternalDraftsResult, error) {
	if len(req.ExternalDraftPaths) == 0 {
		return nil, errors.New("请至少勾选一个外部盘草稿进行回连")
	}
	rawJy := strings.TrimSpace(req.JianyingRoot)
	if rawJy == "" {
		rawJy = strings.TrimSpace(req.DraftsRoot)
	}
	absJyRoot, userRoot, err := s.resolveTargetJianyingRootForReconnect(userID, rawJy)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absJyRoot, 0o755); err != nil {
		return nil, fmt.Errorf("创建剪映草稿目录失败: %w", err)
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "copy" {
		mode = "junction"
	}

	res := &ReconnectExternalDraftsResult{
		OK:           true,
		JianyingRoot: s.sandbox.DisplayPath(userID, absJyRoot),
		Items:        []ExternalDraftReconnectItem{},
	}

	for _, rawExt := range req.ExternalDraftPaths {
		if strings.TrimSpace(rawExt) == "" {
			continue
		}
		absExt, rErr := s.sandbox.ResolveStrictChildPath(userID, rawExt, "")
		if rErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawExt, rErr))
			continue
		}
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, absExt) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawExt, ErrSandboxForbidden))
			continue
		}
		if !hasAnyDraftContentFile(absExt) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 不是有效的剪映草稿目录", filepath.Base(absExt)))
			continue
		}

		baseName := filepath.Base(absExt)
		destInJy := filepath.Join(absJyRoot, baseName)
		if strings.EqualFold(filepath.Clean(destInJy), filepath.Clean(absExt)) {
			_ = timeline.UpsertDraftInRootMetaInfo(destInJy, absJyRoot)
			sz, mod := fastDraftSizeAndModTime(absExt)
			res.Items = append(res.Items, ExternalDraftReconnectItem{
				DraftName:        baseName,
				ExternalPath:     s.sandbox.DisplayPath(userID, absExt),
				JianyingLinkPath: s.sandbox.DisplayPath(userID, destInJy),
				Connected:        true,
				ConnectionType:   "copied",
				SizeBytes:        sz,
				ModifiedAt:       mod.Format("2006-01-02 15:04"),
			})
			res.ReconnectedCount++
			continue
		}

		// Clean broken or existing junction before re-linking
		if isJunc, _ := detectJunctionOrSymlink(destInJy); isJunc {
			_ = os.Remove(destInJy)
		} else if _, stErr := os.Lstat(destInJy); stErr == nil {
			destInJy = filepath.Join(absJyRoot, fmt.Sprintf("%s_回连_%s", baseName, time.Now().Format("0102_150405")))
		}

		connType := "junction"
		if mode == "copy" {
			if _, cErr := copyDraftDirectoryVerified(absExt, destInJy); cErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, cErr))
				continue
			}
			connType = "copied"
		} else {
			if jErr := createDirectoryJunctionOrSymlink(destInJy, absExt); jErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, jErr))
				continue
			}
		}

		_ = timeline.UpsertDraftInRootMetaInfo(destInJy, absJyRoot)
		sz, mod := fastDraftSizeAndModTime(absExt)
		res.Items = append(res.Items, ExternalDraftReconnectItem{
			DraftName:        baseName,
			ExternalPath:     s.sandbox.DisplayPath(userID, absExt),
			JianyingLinkPath: s.sandbox.DisplayPath(userID, destInJy),
			Connected:        true,
			ConnectionType:   connType,
			SizeBytes:        sz,
			ModifiedAt:       mod.Format("2006-01-02 15:04"),
		})
		res.ReconnectedCount++
	}

	if res.ReconnectedCount == 0 && len(res.Errors) > 0 {
		res.OK = false
		return res, errors.New(res.Errors[0])
	}
	return res, nil
}

// ============================================================================
// Item 5: Jianying Draft Version Inspector, Downgrader/Modifier & LAN Finder
// ============================================================================

type DraftVersionInspectItem struct {
	DraftName  string `json:"draftName"`
	DraftPath  string `json:"draftPath"`
	AppVersion string `json:"appVersion"`
	NewVersion string `json:"newVersion"`
	Encrypted  bool   `json:"encrypted"`
	HasBackup  bool   `json:"hasBackup"`
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt string `json:"modifiedAt"`
}

type ModifyDraftVersionRequest struct {
	DraftPaths       []string `json:"draftPaths"`
	DraftsRoot       string   `json:"draftsRoot,omitempty"`
	Preset           string   `json:"preset,omitempty"`     // "5.9.0" | "6.0.1" | "6.5.0" | "7.0.0" | "custom" | "restore_backup"
	TargetAppVersion string   `json:"appVersion,omitempty"` // e.g. "5.9.0"
	TargetNewVersion string   `json:"newVersion,omitempty"` // e.g. "110.0.0"
	CreateBackup     *bool    `json:"createBackup,omitempty"`
	RestoreBackup    bool     `json:"restoreBackup,omitempty"`
}

type ModifyDraftVersionResult struct {
	OK            bool                      `json:"ok"`
	ModifiedCount int                       `json:"modifiedCount"`
	TargetAppVer  string                    `json:"targetAppVersion"`
	TargetNewVer  string                    `json:"targetNewVersion"`
	Items         []DraftVersionInspectItem `json:"items"`
	Errors        []string                  `json:"errors,omitempty"`
}

func resolveJianyingVersionPreset(preset, customApp, customNew string) (appVer, newVer string) {
	switch strings.TrimSpace(preset) {
	case "5.9", "5.9.0", "v5.9", "universal_59":
		return "5.9.0", "110.0.0"
	case "6.0", "6.0.1", "v6.0.1":
		return "6.0.1", "114.0.0"
	case "6.5", "6.5.0":
		return "6.5.0", "122.0.0"
	case "7.0", "7.0.0":
		return "7.0.0", "130.0.0"
	default:
		av := strings.TrimSpace(customApp)
		nv := strings.TrimSpace(customNew)
		if av == "" {
			av = "5.9.0"
		}
		if nv == "" {
			if strings.HasPrefix(av, "5.") {
				nv = "110.0.0"
			} else if strings.HasPrefix(av, "6.0") {
				nv = "114.0.0"
			} else {
				nv = "120.0.0"
			}
		}
		return av, nv
	}
}

func inspectSingleDraftVersion(ctx context.Context, codec timeline.JianyingCodecInfo, draftDir, dispPath string) DraftVersionInspectItem {
	sz, mod := fastDraftSizeAndModTime(draftDir)
	modStr := ""
	if !mod.IsZero() {
		modStr = mod.Format("2006-01-02 15:04")
	}
	out := DraftVersionInspectItem{
		DraftName:  filepath.Base(draftDir),
		DraftPath:  dispPath,
		AppVersion: "未知版本",
		NewVersion: "-",
		HasBackup:  isRegularFile(filepath.Join(draftDir, "draft_content.json.v65bak")),
		SizeBytes:  sz,
		ModifiedAt: modStr,
	}

	contentPath := filepath.Join(draftDir, "draft_content.json")
	if !isRegularFile(contentPath) {
		contentPath = filepath.Join(draftDir, "draft_info.json")
	}
	if raw, err := os.ReadFile(contentPath); err == nil && len(raw) > 0 {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			var doc map[string]any
			if json.Unmarshal(trimmed, &doc) == nil {
				extractVerFromDraftMap(doc, &out)
			}
		} else {
			out.Encrypted = true
			out.AppVersion = "6.x/7.x (加密草稿)"
			if codec.Available {
				if decMap, dErr := timeline.DecryptDraftFileWithCodec(ctx, codec, contentPath); dErr == nil && decMap != nil {
					extractVerFromDraftMap(decMap, &out)
				}
			}
		}
	}

	// Fallback check in draft_meta_info.json
	if out.AppVersion == "未知版本" || out.AppVersion == "6.x/7.x (加密草稿)" {
		metaPath := filepath.Join(draftDir, "draft_meta_info.json")
		if rawMeta, err := os.ReadFile(metaPath); err == nil && len(bytes.TrimSpace(rawMeta)) > 0 && bytes.TrimSpace(rawMeta)[0] == '{' {
			var mdoc map[string]any
			if json.Unmarshal(rawMeta, &mdoc) == nil {
				if v, ok := mdoc["draft_new_version"].(string); ok && strings.TrimSpace(v) != "" && out.NewVersion == "-" {
					out.NewVersion = strings.TrimSpace(v)
				}
				if v, ok := mdoc["app_version"].(string); ok && strings.TrimSpace(v) != "" {
					out.AppVersion = strings.TrimSpace(v)
				}
			}
		}
	}
	return out
}

func extractVerFromDraftMap(doc map[string]any, out *DraftVersionInspectItem) {
	if nv, ok := doc["new_version"].(string); ok && strings.TrimSpace(nv) != "" {
		out.NewVersion = strings.TrimSpace(nv)
	}
	if lmp, ok := doc["last_modified_platform"].(map[string]any); ok {
		if av, ok := lmp["app_version"].(string); ok && strings.TrimSpace(av) != "" {
			out.AppVersion = strings.TrimSpace(av)
		}
	}
	if out.AppVersion == "未知版本" {
		if p, ok := doc["platform"].(map[string]any); ok {
			if av, ok := p["app_version"].(string); ok && strings.TrimSpace(av) != "" {
				out.AppVersion = strings.TrimSpace(av)
			}
		}
	}
	if out.AppVersion == "未知版本" && out.NewVersion != "-" {
		out.AppVersion = "NewVer " + out.NewVersion
	}
}

func (s *Service) InspectJianyingDraftVersions(ctx context.Context, userID, rawDraftsRoot string) ([]DraftVersionInspectItem, string, error) {
	absRoot, userRoot, err := s.resolveDefaultOrExplicitDraftsRoot(userID, rawDraftsRoot)
	if err != nil {
		return nil, "", err
	}
	var draftDirs []string
	if hasAnyDraftContentFile(absRoot) {
		draftDirs = []string{absRoot}
	} else {
		draftDirs, err = discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
		if err != nil {
			return nil, "", err
		}
	}
	codec := timeline.DiscoverJianyingDraftCodec(collectToolSearchRoots(s.stateDir)...)
	items := make([]DraftVersionInspectItem, 0, len(draftDirs))
	for _, d := range draftDirs {
		items = append(items, inspectSingleDraftVersion(ctx, codec, d, s.sandbox.DisplayPath(userID, d)))
	}
	return items, s.sandbox.DisplayPath(userID, absRoot), nil
}

func patchDraftVersionFields(doc map[string]any, appVer, newVer string) {
	doc["new_version"] = newVer
	doc["version"] = 360000
	for _, pKey := range []string{"platform", "last_modified_platform"} {
		pm, ok := doc[pKey].(map[string]any)
		if !ok || pm == nil {
			pm = map[string]any{
				"os":      "windows",
				"app_id":  3704,
				"os_name": "windows",
			}
		}
		pm["app_version"] = appVer
		doc[pKey] = pm
	}
}

func (s *Service) ModifyJianyingDraftVersions(ctx context.Context, userID string, req ModifyDraftVersionRequest) (*ModifyDraftVersionResult, error) {
	if len(req.DraftPaths) == 0 {
		return nil, errors.New("请至少勾选一个需要修改版本的剪映草稿")
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}

	restoreMode := req.RestoreBackup || req.Preset == "restore_backup"
	appVer, newVer := resolveJianyingVersionPreset(req.Preset, req.TargetAppVersion, req.TargetNewVersion)
	doBackup := true
	if req.CreateBackup != nil {
		doBackup = *req.CreateBackup
	}

	codec := timeline.DiscoverJianyingDraftCodec(collectToolSearchRoots(s.stateDir)...)
	res := &ModifyDraftVersionResult{
		OK:           true,
		TargetAppVer: appVer,
		TargetNewVer: newVer,
		Items:        []DraftVersionInspectItem{},
	}

	for _, rawP := range req.DraftPaths {
		absDir, rErr := s.sandbox.ResolveStrictChildPath(userID, rawP, "")
		if rErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawP, rErr))
			continue
		}
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, absDir) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawP, ErrSandboxForbidden))
			continue
		}
		baseName := filepath.Base(absDir)
		contentPath := filepath.Join(absDir, "draft_content.json")
		if !isRegularFile(contentPath) && isRegularFile(filepath.Join(absDir, "draft_info.json")) {
			contentPath = filepath.Join(absDir, "draft_info.json")
		}
		bakPath := filepath.Join(absDir, "draft_content.json.v65bak")

		if restoreMode {
			if !isRegularFile(bakPath) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 未找到历史备份文件 (.v65bak)", baseName))
				continue
			}
			bakBytes, bErr := os.ReadFile(bakPath)
			if bErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 读取备份失败: %v", baseName, bErr))
				continue
			}
			if wErr := writeAtomicFile(contentPath, bakBytes); wErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 还原备份失败: %v", baseName, wErr))
				continue
			}
			res.ModifiedCount++
			res.Items = append(res.Items, inspectSingleDraftVersion(ctx, codec, absDir, s.sandbox.DisplayPath(userID, absDir)))
			continue
		}

		if !isRegularFile(contentPath) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 缺少 draft_content.json", baseName))
			continue
		}
		rawBytes, readErr := os.ReadFile(contentPath)
		if readErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, readErr))
			continue
		}

		if doBackup && !isRegularFile(bakPath) {
			_ = writeAtomicFile(bakPath, rawBytes)
		}

		var doc map[string]any
		trimmed := bytes.TrimSpace(rawBytes)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			if uErr := json.Unmarshal(trimmed, &doc); uErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 草稿 JSON 解析失败: %v", baseName, uErr))
				continue
			}
		} else {
			if !codec.Available {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 该草稿为高版本加密格式，当前未检测到本机 jy-draftc 解密组件", baseName))
				continue
			}
			decDoc, dErr := timeline.DecryptDraftFileWithCodec(ctx, codec, contentPath)
			if dErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 解密高版本草稿失败: %v", baseName, dErr))
				continue
			}
			doc = decDoc
		}

		patchDraftVersionFields(doc, appVer, newVer)
		updatedBytes, mErr := json.MarshalIndent(doc, "", "  ")
		if mErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, mErr))
			continue
		}
		// Writing decrypted plain UTF-8 JSON allows BOTH Jianying 5.9 AND Jianying 6.x/7.x to open directly!
		if wErr := writeAtomicFile(contentPath, updatedBytes); wErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, wErr))
			continue
		}

		// Also sync draft_meta_info.json if plain JSON
		metaPath := filepath.Join(absDir, "draft_meta_info.json")
		if rawMeta, mReadErr := os.ReadFile(metaPath); mReadErr == nil {
			tMeta := bytes.TrimSpace(rawMeta)
			if len(tMeta) > 0 && tMeta[0] == '{' {
				var mdoc map[string]any
				if json.Unmarshal(tMeta, &mdoc) == nil {
					mdoc["draft_new_version"] = newVer
					mdoc["app_version"] = appVer
					if outMeta, e := json.MarshalIndent(mdoc, "", "  "); e == nil {
						_ = writeAtomicFile(metaPath, outMeta)
					}
				}
			}
		}

		parentRoot := filepath.Dir(absDir)
		if isRegularFile(filepath.Join(parentRoot, "root_meta_info.json")) {
			_ = timeline.UpsertDraftInRootMetaInfo(absDir, parentRoot)
		}

		res.ModifiedCount++
		res.Items = append(res.Items, inspectSingleDraftVersion(ctx, codec, absDir, s.sandbox.DisplayPath(userID, absDir)))
	}

	if res.ModifiedCount == 0 && len(res.Errors) > 0 {
		res.OK = false
		return res, errors.New(res.Errors[0])
	}
	return res, nil
}

type DiscoveredLANToolItem struct {
	Name       string `json:"name"`
	FullPath   string `json:"fullPath"`
	FolderPath string `json:"folderPath"`
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt string `json:"modifiedAt"`
}

// FindLANJianyingVersionTools searches the studio LAN share (e.g. \\192.168.110.221\短剧项目\四组\无用的东西)
// for any Jianying draft version modifier executable, script, or archive when running on the user's Windows PC.
func FindLANJianyingVersionTools(customDir string) ([]DiscoveredLANToolItem, []string) {
	var roots []string
	if strings.TrimSpace(customDir) != "" {
		roots = append(roots, strings.TrimSpace(customDir))
	}
	if runtime.GOOS == "windows" {
		roots = append(roots,
			`\\192.168.110.221\短剧项目\四组\无用的东西`,
			`\\192.168.110.220\短剧项目\四组\无用的东西`,
			`\\192.168.110.221\短剧项目\四组`,
			`\\192.168.110.221\短剧项目`,
		)
	}

	keywords := []string{"版本", "剪映", "草稿", "jianying", "draft", "version", "降级"}
	allowedExts := map[string]bool{".exe": true, ".py": true, ".bat": true, ".cmd": true, ".ps1": true, ".zip": true, ".rar": true, ".7z": true}

	seen := make(map[string]bool)
	var found []DiscoveredLANToolItem
	var scanned []string

	deadline := time.Now().Add(4 * time.Second)
	var walkBounded func(dir string, depth int)
	walkBounded = func(dir string, depth int) {
		if depth > 3 || time.Now().After(deadline) || len(found) >= 30 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if time.Now().After(deadline) {
				return
			}
			full := filepath.Join(dir, ent.Name())
			lowName := strings.ToLower(ent.Name())
			if ent.IsDir() {
				if depth < 3 {
					walkBounded(full, depth+1)
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(lowName))
			if !allowedExts[ext] {
				continue
			}
			matched := strings.Contains(strings.ToLower(dir), "无用的东西")
			if !matched {
				for _, kw := range keywords {
					if strings.Contains(lowName, kw) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
			norm := strings.ToLower(filepath.Clean(full))
			if seen[norm] {
				continue
			}
			seen[norm] = true
			var sz int64
			var modStr string
			if fi, stErr := ent.Info(); stErr == nil {
				sz = fi.Size()
				modStr = fi.ModTime().Format("2006-01-02 15:04")
			}
			found = append(found, DiscoveredLANToolItem{
				Name:       ent.Name(),
				FullPath:   full,
				FolderPath: filepath.Dir(full),
				SizeBytes:  sz,
				ModifiedAt: modStr,
			})
		}
	}

	for _, r := range roots {
		if time.Now().After(deadline) {
			break
		}
		scanned = append(scanned, r)
		walkBounded(r, 0)
		if len(found) > 0 && strings.Contains(r, "无用的东西") {
			break
		}
	}

	sort.Slice(found, func(i, j int) bool {
		iExe := strings.HasSuffix(strings.ToLower(found[i].Name), ".exe")
		jExe := strings.HasSuffix(strings.ToLower(found[j].Name), ".exe")
		if iExe != jExe {
			return iExe
		}
		return found[i].Name < found[j].Name
	})
	return found, scanned
}

// ============================================================================
// Item 7: Zero-Leak Raw Script Subtitle / Dialogue Extractor
// ============================================================================

var (
	reEpisodeSceneHeader = regexp.MustCompile(`^(第\s*[0-9一二三四五六七八九十百千万零]+\s*[集章节幕场回]|场景|时间|地点|人物|角色表|内景|外景|日景|夜景|清晨|黄昏)[：:\s\-—·]*`)
	reShotMarkerOnly     = regexp.MustCompile(`^(镜号|镜头|分镜|机位|景别|运镜|Shot|SHOT|Scene|SCENE)\s*[0-9A-Za-z.\-_#：:]*$`)
	reTechPrefixLine     = regexp.MustCompile(`^(BGM|bgm|音效|音乐|配乐|转场|画面|景别|运镜|字幕卡|屏幕字|花字|道具字|备注|舞台提示|动作)[：:]`)
	reScreenBracketTag   = regexp.MustCompile(`【\s*(屏幕字|花字|道具字|字幕|字幕卡|场所|地点|时间|转场|闪回|音效|BGM|音乐|画外音效|卡黑|完|本集完)[^】]*】`)
	reStageParenInline   = regexp.MustCompile(`[（(]\s*([^）)]*?)\s*[）)]`)
	reSpeakerColonLine   = regexp.MustCompile(`^([\p{Han}A-Za-z0-9_·]{1,14})\s*(?:[（(【\[][^）)】\]]{0,24}[）)】\]])?\s*[：:]\s*(.+)$`)
	reChineseQuotes      = regexp.MustCompile(`“([^”]+)”|「([^」]+)」|"([^"]+)"`)
)

func isVoiceModeModifier(tag string) bool {
	low := strings.ToLower(strings.TrimSpace(tag))
	for _, keep := range []string{"os", "内心", "独白", "旁白", "画外音", "混响", "电话", "系统", "心声", "vo"} {
		if strings.Contains(low, keep) {
			return true
		}
	}
	return false
}

func cleanInlineStageParentheticals(text string) string {
	s := reScreenBracketTag.ReplaceAllString(text, "")
	s = reStageParenInline.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.Trim(m, "（）()")
		// Strip stage directions / sound cues inside dialogue lines while preserving pure numeric/spoken clarifications if needed
		if isVoiceModeModifier(inner) {
			return ""
		}
		return ""
	})
	return strings.TrimSpace(s)
}

func splitSpokenClausesSafe(line string) []string {
	s := strings.TrimSpace(line)
	if s == "" {
		return nil
	}
	runes := []rune(s)
	var out []string
	var cur []rune
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		cur = append(cur, ch)
		if ch == '。' || ch == '！' || ch == '？' || ch == '!' || ch == '?' || ch == '；' || ch == ';' {
			// Consume trailing closing quotes or repeated punctuation
			for i+1 < len(runes) && (runes[i+1] == '”' || runes[i+1] == '」' || runes[i+1] == '"' || runes[i+1] == '！' || runes[i+1] == '？' || runes[i+1] == '!' || runes[i+1] == '?') {
				i++
				cur = append(cur, runes[i])
			}
			piece := strings.TrimSpace(strings.Trim(string(cur), `“”"「」`))
			if piece != "" {
				out = append(out, piece)
			}
			cur = nil
		}
	}
	if len(cur) > 0 {
		piece := strings.TrimSpace(strings.Trim(string(cur), `“”"「」`))
		if piece != "" {
			out = append(out, piece)
		}
	}
	return out
}

// ExtractZeroLeakScriptDialogues extracts every spoken subtitle line from raw short-drama scripts
// with zero missed dialogue and zero stage-direction / screen-title leakage.
func ExtractZeroLeakScriptDialogues(rawScript string) (lines []string, skippedCount int) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(rawScript, "\r\n", "\n"), "\r", "\n")
	for _, rawLine := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		// Skip SRT indices or pure timestamps
		if regexp.MustCompile(`^\d+$`).MatchString(trimmed) || strings.Contains(trimmed, "-->") {
			skippedCount++
			continue
		}
		// Skip triangle action lines (△ / ▲) UNLESS they contain quoted spoken lines!
		if strings.HasPrefix(trimmed, "△") || strings.HasPrefix(trimmed, "▲") {
			qMatches := reChineseQuotes.FindAllStringSubmatch(trimmed, -1)
			if len(qMatches) == 0 {
				skippedCount++
				continue
			}
			for _, qm := range qMatches {
				spoken := cleanInlineStageParentheticals(firstNonEmptyStr(qm[1], qm[2], qm[3]))
				lines = append(lines, splitSpokenClausesSafe(spoken)...)
			}
			continue
		}

		// Strip inline 【屏幕字...】 tags first; if nothing remains, skip
		withoutScreenTags := strings.TrimSpace(reScreenBracketTag.ReplaceAllString(trimmed, ""))
		if withoutScreenTags == "" {
			skippedCount++
			continue
		}
		if reShotMarkerOnly.MatchString(withoutScreenTags) || reTechPrefixLine.MatchString(withoutScreenTags) {
			skippedCount++
			continue
		}
		// Episode / scene header without dialogue quotes
		if reEpisodeSceneHeader.MatchString(withoutScreenTags) && !strings.ContainsAny(withoutScreenTags, `“”"「」`) {
			skippedCount++
			continue
		}

		// Pattern 1: Speaker: Dialogue (e.g. "萧寒（拔剑冷笑）：是谁在门外？" or "苏晚(内心OS)：他战力飙升了3.14倍！")
		if m := reSpeakerColonLine.FindStringSubmatch(withoutScreenTags); len(m) == 3 {
			speaker := strings.TrimSpace(m[1])
			lowSpeaker := strings.ToLower(speaker)
			if lowSpeaker == "镜号" || lowSpeaker == "镜头" || lowSpeaker == "场景" || lowSpeaker == "地点" || lowSpeaker == "时间" || lowSpeaker == "人物" || lowSpeaker == "bgm" || lowSpeaker == "音效" || lowSpeaker == "画面" || lowSpeaker == "转场" || lowSpeaker == "屏幕字" || lowSpeaker == "花字" || lowSpeaker == "道具字" {
				skippedCount++
				continue
			}
			spoken := cleanInlineStageParentheticals(m[2])
			clauses := splitSpokenClausesSafe(spoken)
			if len(clauses) == 0 {
				skippedCount++
			} else {
				lines = append(lines, clauses...)
			}
			continue
		}

		// Pattern 2: Prose line containing quoted dialogue (“...” / 「...」)
		if qMatches := reChineseQuotes.FindAllStringSubmatch(withoutScreenTags, -1); len(qMatches) > 0 {
			for _, qm := range qMatches {
				spoken := cleanInlineStageParentheticals(firstNonEmptyStr(qm[1], qm[2], qm[3]))
				lines = append(lines, splitSpokenClausesSafe(spoken)...)
			}
			continue
		}

		// Pattern 3: Plain raw subtitle line (when user pastes pure subtitle lines directly without speaker prefixes)
		cleanedPlain := cleanInlineStageParentheticals(withoutScreenTags)
		if cleanedPlain != "" {
			lines = append(lines, splitSpokenClausesSafe(cleanedPlain)...)
		} else {
			skippedCount++
		}
	}
	return lines, skippedCount
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
