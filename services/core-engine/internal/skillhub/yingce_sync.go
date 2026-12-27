package skillhub

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	maxZIPSkillEntries      = 128
	maxZIPUncompressedBytes = MaxPackageBytes * 4 // 8 MiB decompressed anti-zip-bomb cap
)

// YingceSyncResult describes the disk artifact written to YingceCanvas\data\skill-packages\.
type YingceSyncResult struct {
	SkillID     string    `json:"skillId"`
	SkillName   string    `json:"skillName"`
	Slug        string    `json:"slug"`
	MD5         string    `json:"md5"`
	PackagePath string    `json:"packagePath"`
	SyncedPaths []string  `json:"syncedPaths"`
	SizeBytes   int       `json:"sizeBytes"`
	SyncedAt    time.Time `json:"syncedAt"`
}

// YingceSyncStatus summarizes detected YingceCanvas skill-packages directories on this machine.
type YingceSyncStatus struct {
	Detected          bool     `json:"detected"`
	PrimaryDir        string   `json:"primaryDir"`
	DetectedDirs      []string `json:"detectedDirs"`
	ExistingPkgCount  int      `json:"existingPkgCount"`
}

// SetYingceSkillPackagesDirs explicitly overrides target YingceCanvas skill-packages directories (useful in config & tests).
func (s *Service) SetYingceSkillPackagesDirs(dirs []string) {
	s.mu.Lock()
	var clean []string
	for _, d := range dirs {
		if t := strings.TrimSpace(d); t != "" {
			clean = append(clean, t)
		}
	}
	s.yingceSkillDirs = clean
	s.mu.Unlock()
}

func skillhubLocalAppData() string {
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if runtime.GOOS == "windows" {
			return filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

func readYingcePathFromRuntimeLinks() string {
	var files []string
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		files = append(files,
			filepath.Join(envData, "runtime-links.json"),
			filepath.Join(envData, "data", "runtimehub", "linkedPaths.json"),
		)
	}
	if localApp := skillhubLocalAppData(); localApp != "" {
		files = append(files,
			filepath.Join(localApp, "HuahuaToolboxV6", "runtime-links.json"),
			filepath.Join(localApp, "HuahuaToolboxV6", "data", "runtimehub", "linkedPaths.json"),
		)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil || doc == nil {
			continue
		}
		if v, ok := doc["yingce"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if nested, ok := doc["linkedPaths"].(map[string]any); ok {
			if rec, ok := nested["yingce"].(map[string]any); ok {
				if p, ok := rec["path"].(string); ok && strings.TrimSpace(p) != "" {
					return strings.TrimSpace(p)
				}
			}
		}
	}
	return ""
}

// DetectYingceSkillPackagesDirs discovers real YingceCanvas\data\skill-packages and probed tools\yingce data paths.
func (s *Service) DetectYingceSkillPackagesDirs() []string {
	s.mu.RLock()
	override := append([]string(nil), s.yingceSkillDirs...)
	s.mu.RUnlock()
	if len(override) > 0 {
		return override
	}

	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		clean := strings.TrimSpace(p)
		if clean == "" {
			return
		}
		abs, err := filepath.Abs(clean)
		if err == nil {
			clean = abs
		}
		key := strings.ToLower(filepath.Clean(clean))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, clean)
	}

	if envPkg := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_SKILL_PACKAGES_DIR")); envPkg != "" {
		add(envPkg)
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DATA_DIR")); envData != "" {
		add(filepath.Join(envData, "skill-packages"))
	}

	// Canonical YingceCanvas desktop data dir: %LOCALAPPDATA%\YingceCanvas\data\skill-packages
	if localApp := skillhubLocalAppData(); localApp != "" {
		canonical := filepath.Join(localApp, "YingceCanvas", "data", "skill-packages")
		add(canonical)
	}

	// Also probe tools\yingce data directory if present on disk
	yingceRoots := []string{
		readYingcePathFromRuntimeLinks(),
		strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DIR")),
		strings.TrimSpace(os.Getenv("YINGCE_DIR")),
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		yingceRoots = append(yingceRoots, filepath.Join(filepath.Dir(exe), "tools", "yingce"))
	}
	if localApp := skillhubLocalAppData(); localApp != "" {
		yingceRoots = append(yingceRoots,
			filepath.Join(localApp, "花花的工具箱", "tools", "yingce"),
			filepath.Join(localApp, "HuahuaToolboxV6", "tools", "yingce"),
		)
	}
	for _, root := range yingceRoots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		if fi, err := os.Stat(root); err == nil && fi.IsDir() {
			dataDir := filepath.Join(root, "data")
			if dfi, derr := os.Stat(dataDir); derr == nil && dfi.IsDir() {
				add(filepath.Join(dataDir, "skill-packages"))
			}
		}
	}

	return out
}

func (s *Service) resolveWritableYingceSkillDirs() []string {
	s.mu.RLock()
	override := append([]string(nil), s.yingceSkillDirs...)
	storagePath := s.storagePath
	s.mu.RUnlock()

	if len(override) > 0 {
		return override
	}
	if envPkg := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_SKILL_PACKAGES_DIR")); envPkg != "" {
		return []string{envPkg}
	}
	// Protect user's live %LOCALAPPDATA%\YingceCanvas\data\skill-packages during automated `go test` runs
	// unless explicitly overridden via SetYingceSkillPackagesDirs or HUAHUA_YINGCE_SKILL_PACKAGES_DIR.
	if testing.Testing() {
		if storagePath != "" {
			return []string{filepath.Join(filepath.Dir(storagePath), "YingceCanvas", "data", "skill-packages")}
		}
		return nil
	}
	return s.DetectYingceSkillPackagesDirs()
}

// GetYingceSyncStatus reports detected YingceCanvas skill-packages locations and existing package count.
func (s *Service) GetYingceSyncStatus() YingceSyncStatus {
	dirs := s.DetectYingceSkillPackagesDirs()
	st := YingceSyncStatus{
		DetectedDirs: dirs,
	}
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			if !st.Detected {
				st.Detected = true
				st.PrimaryDir = d
			}
			if entries, err := os.ReadDir(d); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						st.ExistingPkgCount++
					}
				}
			}
		}
	}
	if st.PrimaryDir == "" && len(dirs) > 0 {
		st.PrimaryDir = dirs[0]
	}
	return st
}

// SyncSkillToYingceDisk writes a Yingce-compatible skill package ZIP to
// <YingceCanvas>\data\skill-packages\<slug>\<md5>.zip so the native YingceCanvas desktop app
// recognizes and loads the Skill immediately.
func (s *Service) SyncSkillToYingceDisk(actor Actor, skillID string) (*YingceSyncResult, error) {
	id := strings.TrimSpace(skillID)
	if id == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "skillId 不能为空", nil)
	}

	s.mu.RLock()
	item, ok := s.skills[id]
	if !ok {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"skillId": id})
	}
	snapshot := cloneSkillItem(item)
	s.mu.RUnlock()

	if snapshot.Visibility == VisibilityPaidCloudOnly && !actor.IsAdmin() {
		return nil, newSkillError(http.StatusForbidden, ErrCodeCloudCoreProtected,
			"商业云端核心规范仅支持云端受控调用，禁止落盘明文包", map[string]string{"skillId": id})
	}

	return s.writeSkillPackageToYingceDirs(snapshot)
}

func (s *Service) writeSkillPackageToYingceDirs(snapshot *SkillItem) (*YingceSyncResult, error) {
	dirs := s.resolveWritableYingceSkillDirs()
	if len(dirs) == 0 {
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "未能解析花花画布 skill-packages 落盘目录", nil)
	}

	now := s.now()
	zipBytes, err := renderYingceCompatibleZIP(snapshot, now)
	if err != nil {
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("构建花花画布 Skill ZIP 包失败: %v", err), nil)
	}
	sum := md5.Sum(zipBytes)
	md5Hex := hex.EncodeToString(sum[:])

	slug := sanitizeSlug(firstNonEmpty(snapshot.Slug, snapshot.ID, snapshot.Name))
	if slug == "" {
		slug = "huahua-skill-" + md5Hex[:8]
	}

	var synced []string
	var lastErr error
	for _, baseDir := range dirs {
		pkgDir := filepath.Join(baseDir, slug)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			lastErr = err
			continue
		}
		targetZip := filepath.Join(pkgDir, md5Hex+".zip")
		tmpZip := targetZip + "." + randHex(4) + ".tmp"
		if err := os.WriteFile(tmpZip, zipBytes, 0o644); err != nil {
			lastErr = err
			continue
		}
		if err := os.Rename(tmpZip, targetZip); err != nil {
			_ = os.Remove(targetZip)
			if err2 := os.Rename(tmpZip, targetZip); err2 != nil {
				_ = os.Remove(tmpZip)
				lastErr = err2
				continue
			}
		}
		// Clean stale older hash ZIPs in this skill's directory so Yingce reads the latest version
		if entries, err := os.ReadDir(pkgDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.HasSuffix(strings.ToLower(name), ".zip") && !strings.EqualFold(name, md5Hex+".zip") {
					_ = os.Remove(filepath.Join(pkgDir, name))
				}
			}
		}
		synced = append(synced, targetZip)
	}

	if len(synced) == 0 {
		if lastErr == nil {
			lastErr = fmt.Errorf("no writable skill-packages directory")
		}
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("同步 Skill 包至花花画布目录失败: %v", lastErr), nil)
	}

	return &YingceSyncResult{
		SkillID:     snapshot.ID,
		SkillName:   snapshot.Name,
		Slug:        slug,
		MD5:         md5Hex,
		PackagePath: synced[0],
		SyncedPaths: synced,
		SizeBytes:   len(zipBytes),
		SyncedAt:    now,
	}, nil
}

// renderYingceCompatibleZIP builds a ZIP package recognized natively by YingceCanvas
// (SKILL.md with Yingce YAML frontmatter + optional template.md) AND portable with Huahua SkillHub
// (skill.json + yingce-canvas-template.json + SOP-规范清单.md).
func renderYingceCompatibleZIP(skill *SkillItem, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	skillJSONBytes, err := renderSkillJSON(skill, now)
	if err != nil {
		return nil, err
	}
	canvasTplBytes, err := json.MarshalIndent(renderCanvasTemplateExport(skill, now), "", "  ")
	if err != nil {
		return nil, err
	}

	entries := []struct {
		name string
		data []byte
	}{
		{name: "SKILL.md", data: []byte(renderYingceSkillMD(skill))},
		{name: "skill.json", data: skillJSONBytes},
		{name: "yingce-canvas-template.json", data: canvasTplBytes},
		{name: "SOP-规范清单.md", data: []byte(renderSOPChecklistMarkdown(skill))},
	}
	if strings.TrimSpace(skill.PromptTemplate) != "" {
		entries = append(entries, struct {
			name string
			data []byte
		}{name: "template.md", data: []byte(strings.TrimSpace(skill.PromptTemplate) + "\n")})
	}

	modTime := skill.UpdatedAt
	if modTime.IsZero() {
		modTime = now
	}
	for _, entry := range entries {
		hdr := &zip.FileHeader{
			Name:     entry.name,
			Method:   zip.Deflate,
			Modified: modTime,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(entry.data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderYingceSkillMD(skill *SkillItem) string {
	var b strings.Builder
	slug := firstNonEmpty(skill.Slug, skill.ID)
	tag := "huahua"
	if len(skill.Tags) > 0 {
		tag = skill.Tags[0]
	}
	b.WriteString("---\n")
	b.WriteString("name: " + yamlQuote(skill.Name) + "\n")
	b.WriteString("description: " + yamlQuote(skill.Purpose) + "\n")
	b.WriteString("slug: " + yamlQuote(slug) + "\n")
	b.WriteString("kind: " + yamlQuote(skill.Kind) + "\n")
	b.WriteString("category: " + yamlQuote(skill.Category) + "\n")
	b.WriteString("purpose: " + yamlQuote(skill.Purpose) + "\n")
	b.WriteString("version: " + yamlQuote(firstNonEmpty(skill.Version, "1.0.0")) + "\n")
	b.WriteString("metadata:\n")
	b.WriteString("  version: " + yamlQuote(firstNonEmpty(skill.Version, "1.0.0")) + "\n")
	b.WriteString("  author: " + yamlQuote(firstNonEmpty(skill.AuthorName, "花花工作室")) + "\n")
	b.WriteString("  owner: huahua-skillhub\n")
	b.WriteString("  skillId: " + yamlQuote(slug) + "\n")
	b.WriteString("  tag: " + yamlQuote(tag) + "\n")
	if len(skill.Tags) > 0 {
		b.WriteString("tags:\n")
		for _, t := range skill.Tags {
			b.WriteString("  - " + yamlQuote(t) + "\n")
		}
	}
	b.WriteString("---\n\n")
	b.WriteString("# " + skill.Name + "\n\n")
	b.WriteString("## 用途说明\n\n")
	b.WriteString(strings.TrimSpace(skill.Purpose) + "\n\n")
	b.WriteString("## 使用方法\n\n")
	b.WriteString(strings.TrimSpace(skill.UsageGuide) + "\n")
	if strings.TrimSpace(skill.PromptTemplate) != "" {
		b.WriteString("\n## 核心提示词模板\n\n```\n")
		b.WriteString(strings.TrimSpace(skill.PromptTemplate))
		b.WriteString("\n```\n")
	}
	return b.String()
}

// =============================================================================
// Real ZIP Skill Package Upload Parser (Anti-Zip-Bomb + Yingce/SkillHub Compatible)
// =============================================================================

func isZIPBytes(raw []byte) bool {
	return len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && (raw[2] == 0x03 || raw[2] == 0x05)
}

func parseZIPSkillPackage(raw []byte) (CreateSkillInput, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("ZIP 技能包格式无效: %v", err), nil)
	}
	if len(zr.File) == 0 {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"ZIP 技能包内没有任何文件", nil)
	}
	if len(zr.File) > maxZIPSkillEntries {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("ZIP 技能包条目数超过上限 (%d)", maxZIPSkillEntries), nil)
	}

	var totalRead int64
	var jsonBytes []byte
	var canvasBytes []byte
	var skillMD string
	var templateMD string
	var fallbackMD string

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		norm := path.Clean("/" + strings.ReplaceAll(f.Name, "\\", "/"))
		norm = strings.TrimPrefix(norm, "/")
		if strings.Contains(f.Name, "..") || strings.HasPrefix(norm, "__MACOSX/") {
			continue
		}
		base := strings.ToLower(path.Base(norm))
		ext := strings.ToLower(path.Ext(base))
		if ext != ".json" && ext != ".md" && ext != ".markdown" && ext != ".txt" {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
				fmt.Sprintf("读取 ZIP 条目 %s 失败: %v", f.Name, err), nil)
		}
		remain := int64(maxZIPUncompressedBytes) - totalRead
		if remain <= 0 {
			_ = rc.Close()
			return CreateSkillInput{}, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
				"ZIP 技能包解压体积超过 8MB 安全上限，已拦截", nil)
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, remain+1))
		_ = rc.Close()
		if readErr != nil {
			return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
				fmt.Sprintf("解压 ZIP 条目 %s 失败: %v", f.Name, readErr), nil)
		}
		totalRead += int64(len(content))
		if totalRead > int64(maxZIPUncompressedBytes) {
			return CreateSkillInput{}, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
				"ZIP 技能包解压体积超过 8MB 安全上限，已拦截", nil)
		}
		clean := bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})

		switch {
		case base == "skill.json" || base == "manifest.json":
			if len(jsonBytes) == 0 {
				jsonBytes = clean
			}
		case base == "yingce-canvas-template.json" || base == "canvas-workflow.json":
			if len(canvasBytes) == 0 {
				canvasBytes = clean
			}
		case base == "skill.md":
			if skillMD == "" {
				skillMD = string(clean)
			}
		case base == "template.md":
			if templateMD == "" {
				templateMD = strings.TrimSpace(string(clean))
			}
		case ext == ".md" || ext == ".markdown":
			if fallbackMD == "" && !strings.Contains(base, "checklist") && !strings.Contains(base, "规范清单") {
				fallbackMD = string(clean)
			}
		case ext == ".json":
			if len(jsonBytes) == 0 {
				jsonBytes = clean
			}
		}
	}

	if len(jsonBytes) == 0 && skillMD == "" && fallbackMD == "" {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"ZIP 技能包中未找到 SKILL.md 或 skill.json 定义文件", nil)
	}

	var out CreateSkillInput
	if len(jsonBytes) > 0 {
		parsedJSON, err := parseJSONSkillPackage(jsonBytes)
		if err != nil && skillMD == "" && fallbackMD == "" {
			return CreateSkillInput{}, err
		}
		if err == nil {
			out = parsedJSON
		}
	}

	mdSource := firstNonEmpty(skillMD, fallbackMD)
	if mdSource != "" {
		parsedMD, err := parseMarkdownSkillPackage(mdSource)
		if err == nil {
			out.Name = firstNonEmpty(out.Name, parsedMD.Name)
			out.Slug = firstNonEmpty(out.Slug, parsedMD.Slug)
			out.Kind = firstNonEmpty(out.Kind, parsedMD.Kind)
			out.Category = firstNonEmpty(out.Category, parsedMD.Category)
			out.Purpose = firstNonEmpty(out.Purpose, parsedMD.Purpose)
			out.UsageGuide = firstNonEmpty(out.UsageGuide, parsedMD.UsageGuide)
			out.PromptTemplate = firstNonEmpty(out.PromptTemplate, parsedMD.PromptTemplate)
			out.Version = firstNonEmpty(out.Version, parsedMD.Version)
			out.Visibility = firstNonEmpty(out.Visibility, parsedMD.Visibility)
			if len(out.Tags) == 0 && len(parsedMD.Tags) > 0 {
				out.Tags = parsedMD.Tags
			}
			if len(out.SOPSteps) == 0 && len(parsedMD.SOPSteps) > 0 {
				out.SOPSteps = parsedMD.SOPSteps
			}
		}
	}

	if templateMD != "" && strings.TrimSpace(out.PromptTemplate) == "" {
		out.PromptTemplate = templateMD
	}

	if len(canvasBytes) > 0 && len(out.CanvasNodes) == 0 {
		var tpl CanvasTemplateExport
		if json.Unmarshal(canvasBytes, &tpl) == nil && len(tpl.Nodes) > 0 {
			for _, n := range tpl.Nodes {
				out.CanvasNodes = append(out.CanvasNodes, CanvasTemplateNode{
					ID:                firstNonEmpty(n.SourceTemplateNodeID, n.ID),
					Kind:              n.Kind,
					Title:             n.Title,
					Prompt:            n.Prompt,
					SelectedModel:     n.SelectedModel,
					SelectedChannelID: n.SelectedChannelID,
					OutputModel:       "",
					TextContent:       n.TextContent,
					MediaMeta:         n.MediaMeta,
					Storyboard:        n.Storyboard,
					X:                 n.X,
					Y:                 n.Y,
					Status:            "idle",
				})
			}
			for _, e := range tpl.Edges {
				out.CanvasEdges = append(out.CanvasEdges, CanvasTemplateEdge{
					ID:     e.ID,
					FromID: e.FromID,
					ToID:   e.ToID,
					Label:  e.Label,
				})
			}
		}
	}

	return out, nil
}
