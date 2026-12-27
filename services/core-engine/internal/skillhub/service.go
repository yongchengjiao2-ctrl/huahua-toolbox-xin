package skillhub

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const storeSchemaVersion = 1

type persistedStore struct {
	SchemaVersion int                        `json:"schemaVersion"`
	Initialized   bool                       `json:"initialized"`
	UpdatedAt     time.Time                  `json:"updatedAt"`
	Skills        []*SkillItem               `json:"skills"`
	LikesBySkill  map[string]map[string]bool `json:"likesBySkill,omitempty"`
	// CountsReset 已把旧版本内置技能的虚构下载/导入/点赞数清掉（只保留真实操作产生的数）
	CountsReset bool `json:"countsReset,omitempty"`
}

// Service manages the Skill & Workflow SOP Hub, persistence, upload parsing,
// Yingce infinite canvas importing, and multi-format package downloads.
type Service struct {
	mu              sync.RWMutex
	storagePath     string
	yingceSkillDirs []string
	skills          map[string]*SkillItem
	likesBySkill    map[string]map[string]bool
	initialized     bool
	countsReset     bool
	onImportToRoom  OnImportToRoomFunc
	now             func() time.Time
}

// NewService creates and initializes the Skill Hub service.
// When dataDir is non-empty, state is atomically persisted under <dataDir>/skillhub/skills_store.json.
// On first boot, 8 curated built-in industry Skills & Workflow SOPs are automatically seeded.
func NewService(dataDir string) (*Service, error) {
	s := &Service{
		skills:       make(map[string]*SkillItem),
		likesBySkill: make(map[string]map[string]bool),
		now:          time.Now,
	}

	if trimmed := strings.TrimSpace(dataDir); trimmed != "" {
		dir := filepath.Join(trimmed, "skillhub")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create skillhub storage dir: %w", err)
		}
		s.storagePath = filepath.Join(dir, "skills_store.json")
		if err := s.loadFromDisk(); err != nil {
			return nil, err
		}
	}

	if !s.initialized {
		s.seedBuiltInSkills()
		s.initialized = true
		if err := s.persistLocked(); err != nil {
			return nil, fmt.Errorf("persist seeded skillhub store: %w", err)
		}
	}
	s.rebrandBuiltInSkills()
	s.ensureBGMRecommenderSeeded()
	s.ensureCuratedSkillsSeeded()
	s.resetLegacySeedCounts()

	return s, nil
}

// SetOnImportToRoom registers the callback used to write imported nodes/edges directly into a live canvas room.
func (s *Service) SetOnImportToRoom(fn OnImportToRoomFunc) {
	s.mu.Lock()
	s.onImportToRoom = fn
	s.mu.Unlock()
}

// ListSkills queries skills with optional filtering and sorting, redacting protected cloud-core secrets for non-privileged callers.
func (s *Service) ListSkills(actor Actor, filter ListFilter) []SkillItem {
	s.mu.RLock()
	defer s.mu.RUnlock()

	kindFilter := strings.ToLower(strings.TrimSpace(filter.Kind))
	catFilter := strings.TrimSpace(filter.Category)
	qFilter := strings.ToLower(strings.TrimSpace(filter.Query))
	tagFilter := strings.ToLower(strings.TrimSpace(filter.Tag))
	authorFilter := strings.TrimSpace(filter.AuthorID)
	visFilter := strings.ToLower(strings.TrimSpace(filter.Visibility))
	sortBy := strings.ToLower(strings.TrimSpace(filter.Sort))

	out := make([]SkillItem, 0, len(s.skills))
	for _, item := range s.skills {
		if item.Visibility == VisibilityLocal && !actor.IsAdmin() &&
			!(actor.UserID != "" && strings.EqualFold(actor.UserID, item.AuthorID)) {
			continue
		}
		if kindFilter != "" && strings.ToLower(item.Kind) != kindFilter {
			continue
		}
		if catFilter != "" && !strings.EqualFold(item.Category, catFilter) {
			continue
		}
		if authorFilter != "" && item.AuthorID != authorFilter {
			continue
		}
		if visFilter != "" && strings.ToLower(item.Visibility) != visFilter {
			continue
		}
		if tagFilter != "" && !hasTagFold(item.Tags, tagFilter) {
			continue
		}
		if qFilter != "" && !matchesQuery(item, qFilter) {
			continue
		}
		cloned := cloneSkillItem(item)
		redactIfCloudCore(cloned, actor)
		out = append(out, *cloned)
	}

	sort.Slice(out, func(i, j int) bool {
		switch sortBy {
		case "popular":
			si := out[i].ImportsCount*3 + out[i].Downloads*2 + out[i].Likes*5
			sj := out[j].ImportsCount*3 + out[j].Downloads*2 + out[j].Likes*5
			if si != sj {
				return si > sj
			}
		case "downloads":
			if out[i].Downloads != out[j].Downloads {
				return out[i].Downloads > out[j].Downloads
			}
		case "imports":
			if out[i].ImportsCount != out[j].ImportsCount {
				return out[i].ImportsCount > out[j].ImportsCount
			}
		case "likes":
			if out[i].Likes != out[j].Likes {
				return out[i].Likes > out[j].Likes
			}
		case "newest":
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.After(out[j].CreatedAt)
			}
		default:
			if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
				return out[i].UpdatedAt.After(out[j].UpdatedAt)
			}
		}
		return out[i].ID < out[j].ID
	})

	return out
}

// GetSkill returns a single Skill or Workflow SOP by ID (redacting raw prompts if paid_cloud_only and caller is unprivileged).
func (s *Service) GetSkill(actor Actor, id string) (*SkillItem, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "id 不能为空", nil)
	}

	s.mu.RLock()
	item, ok := s.skills[cleanID]
	if !ok {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"id": cleanID})
	}
	if item.Visibility == VisibilityLocal && !actor.IsAdmin() &&
		!(actor.UserID != "" && strings.EqualFold(actor.UserID, item.AuthorID)) {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusForbidden, ErrCodeForbidden, "该 Skill 为作者本地私存，无权访问", map[string]string{"id": cleanID})
	}
	cloned := cloneSkillItem(item)
	s.mu.RUnlock()

	redactIfCloudCore(cloned, actor)
	return cloned, nil
}

// CreateSkill validates and persists a user-uploaded Skill or Workflow SOP.
func (s *Service) CreateSkill(actor Actor, input CreateSkillInput) (*SkillItem, error) {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再上传 Skill 或流程制作规范", nil)
	}

	normalized, err := normalizeAndValidateCreateInput(input)
	if err != nil {
		return nil, err
	}

	now := s.now()
	id := "skill_" + randHex(8)
	slug := normalized.Slug
	if slug == "" {
		slug = generateSlug(normalized.Name, id[len(id)-6:])
	}

	item := &SkillItem{
		ID:             id,
		Name:           normalized.Name,
		Slug:           slug,
		Kind:           normalized.Kind,
		Category:       normalized.Category,
		Purpose:        normalized.Purpose,
		UsageGuide:     normalized.UsageGuide,
		SOPSteps:       normalized.SOPSteps,
		PromptTemplate: normalized.PromptTemplate,
		CanvasNodes:    normalized.CanvasNodes,
		CanvasEdges:    normalized.CanvasEdges,
		Tags:           normalized.Tags,
		Version:        normalized.Version,
		AuthorID:       strings.TrimSpace(actor.UserID),
		AuthorName:     actor.DisplayName(),
		Visibility:     normalized.Visibility,
		BuiltIn:        false,
		Downloads:      0,
		ImportsCount:   0,
		Likes:          0,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	s.mu.Lock()
	s.skills[item.ID] = item
	if err := s.persistLocked(); err != nil {
		delete(s.skills, item.ID)
		s.mu.Unlock()
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "保存 Skill 失败", nil)
	}
	cloned := cloneSkillItem(item)
	s.mu.Unlock()

	return cloned, nil
}

// UpdateSkill modifies an existing Skill or Workflow SOP. Strictly restricted to the original author or admin (403 otherwise).
func (s *Service) UpdateSkill(actor Actor, id string, input UpdateSkillInput) (*SkillItem, error) {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再修改 Skill", nil)
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "id 不能为空", nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, ok := s.skills[cleanID]
	if !ok {
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"id": cleanID})
	}
	if !canModifySkill(actor, existing) {
		return nil, newSkillError(http.StatusForbidden, ErrCodeForbidden, "仅作者本人或管理员有权修改该 Skill / 流程规范", map[string]string{"id": cleanID})
	}

	merged := CreateSkillInput{
		Name:           existing.Name,
		Slug:           existing.Slug,
		Kind:           existing.Kind,
		Category:       existing.Category,
		Purpose:        existing.Purpose,
		UsageGuide:     existing.UsageGuide,
		SOPSteps:       cloneSOPSteps(existing.SOPSteps),
		PromptTemplate: existing.PromptTemplate,
		CanvasNodes:    cloneTemplateNodes(existing.CanvasNodes),
		CanvasEdges:    cloneTemplateEdges(existing.CanvasEdges),
		Tags:           cloneStrings(existing.Tags),
		Version:        existing.Version,
		Visibility:     existing.Visibility,
	}

	if input.Name != nil {
		merged.Name = *input.Name
	}
	if input.Slug != nil {
		merged.Slug = *input.Slug
	}
	if input.Kind != nil {
		merged.Kind = *input.Kind
	}
	if input.Category != nil {
		merged.Category = *input.Category
	}
	if input.Purpose != nil {
		merged.Purpose = *input.Purpose
	}
	if input.UsageGuide != nil {
		merged.UsageGuide = *input.UsageGuide
	}
	if input.SOPSteps != nil {
		merged.SOPSteps = *input.SOPSteps
	}
	if input.PromptTemplate != nil {
		merged.PromptTemplate = *input.PromptTemplate
	}
	if input.CanvasNodes != nil {
		merged.CanvasNodes = *input.CanvasNodes
	}
	if input.CanvasEdges != nil {
		merged.CanvasEdges = *input.CanvasEdges
	}
	if input.Tags != nil {
		merged.Tags = *input.Tags
	}
	if input.Version != nil {
		merged.Version = *input.Version
	}
	if input.Visibility != nil {
		merged.Visibility = *input.Visibility
	}

	normalized, err := normalizeAndValidateCreateInput(merged)
	if err != nil {
		return nil, err
	}

	backup := cloneSkillItem(existing)
	existing.Name = normalized.Name
	if normalized.Slug != "" {
		existing.Slug = normalized.Slug
	}
	existing.Kind = normalized.Kind
	existing.Category = normalized.Category
	existing.Purpose = normalized.Purpose
	existing.UsageGuide = normalized.UsageGuide
	existing.SOPSteps = normalized.SOPSteps
	existing.PromptTemplate = normalized.PromptTemplate
	existing.CanvasNodes = normalized.CanvasNodes
	existing.CanvasEdges = normalized.CanvasEdges
	existing.Tags = normalized.Tags
	existing.Version = normalized.Version
	existing.Visibility = normalized.Visibility
	existing.UpdatedAt = s.now()

	if err := s.persistLocked(); err != nil {
		s.skills[cleanID] = backup
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "更新 Skill 持久化失败", nil)
	}
	return cloneSkillItem(existing), nil
}

// DeleteSkill deletes an existing Skill or Workflow SOP. Strictly restricted to the original author or admin (403 otherwise).
func (s *Service) DeleteSkill(actor Actor, id string) error {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再删除 Skill", nil)
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "id 不能为空", nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, ok := s.skills[cleanID]
	if !ok {
		return newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"id": cleanID})
	}
	if !canModifySkill(actor, existing) {
		return newSkillError(http.StatusForbidden, ErrCodeForbidden, "仅作者本人或管理员有权删除该 Skill / 流程规范", map[string]string{"id": cleanID})
	}

	prevLikes := s.likesBySkill[cleanID]
	delete(s.skills, cleanID)
	delete(s.likesBySkill, cleanID)
	if err := s.persistLocked(); err != nil {
		s.skills[cleanID] = existing
		if prevLikes != nil {
			s.likesBySkill[cleanID] = prevLikes
		}
		return newSkillError(http.StatusInternalServerError, ErrCodeInternal, "删除 Skill 持久化失败", nil)
	}
	return nil
}

// LikeSkill toggles or explicitly sets a user's like on a Skill (race-safe, deduplicated per userID).
func (s *Service) LikeSkill(actor Actor, skillID, action string) (*LikeResult, error) {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再点赞", nil)
	}
	cleanID := strings.TrimSpace(skillID)
	if cleanID == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "skillId 不能为空", nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.skills[cleanID]
	if !ok {
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"skillId": cleanID})
	}

	if s.likesBySkill[cleanID] == nil {
		s.likesBySkill[cleanID] = make(map[string]bool)
	}
	userLikes := s.likesBySkill[cleanID]
	alreadyLiked := userLikes[actor.UserID]

	mode := strings.ToLower(strings.TrimSpace(action))
	var wantLiked bool
	switch mode {
	case "like":
		wantLiked = true
	case "unlike":
		wantLiked = false
	default:
		wantLiked = !alreadyLiked
	}

	if wantLiked && !alreadyLiked {
		userLikes[actor.UserID] = true
		item.Likes++
	} else if !wantLiked && alreadyLiked {
		delete(userLikes, actor.UserID)
		if item.Likes > 0 {
			item.Likes--
		}
	}

	_ = s.persistLocked()
	return &LikeResult{
		SkillID: item.ID,
		Liked:   wantLiked,
		Likes:   item.Likes,
	}, nil
}

// ListCategories returns all built-in and user-created categories along with skill/SOP counts.
func (s *Service) ListCategories() []CategorySummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byName := make(map[string]*CategorySummary, len(DefaultCategories)+4)
	order := make([]string, 0, len(DefaultCategories)+4)
	for _, c := range DefaultCategories {
		byName[c] = &CategorySummary{Name: c}
		order = append(order, c)
	}

	var extra []string
	for _, item := range s.skills {
		cat := defaultString(item.Category, "通用工具")
		stat, ok := byName[cat]
		if !ok {
			stat = &CategorySummary{Name: cat}
			byName[cat] = stat
			extra = append(extra, cat)
		}
		stat.TotalCount++
		if item.Kind == KindWorkflowSOP {
			stat.SOPCount++
		} else {
			stat.SkillCount++
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	out := make([]CategorySummary, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out
}

// CreateSkillFromPackage parses an uploaded .md (YAML frontmatter + Markdown) or .json skill package
// and creates a validated SkillItem in the library.
func (s *Service) CreateSkillFromPackage(actor Actor, filename string, raw []byte, overrides *CreateSkillInput) (*SkillItem, error) {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再上传技能包", nil)
	}
	if len(raw) == 0 {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "上传的技能包内容不能为空", nil)
	}
	if len(raw) > MaxPackageBytes {
		return nil, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
			fmt.Sprintf("技能包体积超过上限 (%d 字节 / 最大 2MB)", len(raw)), nil)
	}

	// Strip optional UTF-8 BOM before sniffing/parsing.
	cleanRaw := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	trimmed := bytes.TrimSpace(cleanRaw)

	var parsed CreateSkillInput
	var err error

	isZIP := ext == ".zip" || isZIPBytes(raw)
	isJSON := !isZIP && (ext == ".json" || (ext == "" && len(trimmed) > 0 && trimmed[0] == '{'))
	isMD := !isZIP && (ext == ".md" || ext == ".markdown" || ext == ".txt" || (!isJSON && ext == ""))

	switch {
	case isZIP:
		parsed, err = parseZIPSkillPackage(raw)
	case isJSON:
		parsed, err = parseJSONSkillPackage(cleanRaw)
	case isMD:
		parsed, err = parseMarkdownSkillPackage(string(cleanRaw))
	default:
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("不支持的技能包格式 %q，仅支持 .zip / .md / .json 文件", ext), nil)
	}
	if err != nil {
		return nil, err
	}

	// Apply explicit multipart form overrides if caller supplied them.
	if overrides != nil {
		if strings.TrimSpace(overrides.Name) != "" {
			parsed.Name = overrides.Name
		}
		if strings.TrimSpace(overrides.Purpose) != "" {
			parsed.Purpose = overrides.Purpose
		}
		if strings.TrimSpace(overrides.UsageGuide) != "" {
			parsed.UsageGuide = overrides.UsageGuide
		}
		if strings.TrimSpace(overrides.Category) != "" {
			parsed.Category = overrides.Category
		}
		if strings.TrimSpace(overrides.Kind) != "" {
			parsed.Kind = overrides.Kind
		}
		if strings.TrimSpace(overrides.Visibility) != "" {
			parsed.Visibility = overrides.Visibility
		}
		if strings.TrimSpace(overrides.Version) != "" {
			parsed.Version = overrides.Version
		}
		if len(overrides.Tags) > 0 {
			parsed.Tags = overrides.Tags
		}
	}

	return s.CreateSkill(actor, parsed)
}

// ExportSkill packages a Skill or Workflow SOP into .zip, .md, or .json for download,
// enforcing paid_cloud_only anti-piracy protection and strict filename sanitization.
func (s *Service) ExportSkill(
	actor Actor,
	id string,
	format string,
	canDownloadCloudCore func(userID, role string, skill *SkillItem) bool,
) (*ExportedSkillArtifact, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "id 不能为空", nil)
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = ExportFormatZIP
	}
	switch fmtNorm {
	case ExportFormatZIP, ExportFormatMD, ExportFormatJSON:
	default:
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("不支持的导出格式 %q（可选: zip | md | json）", fmtNorm), nil)
	}

	s.mu.RLock()
	item, ok := s.skills[cleanID]
	if !ok {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"id": cleanID})
	}
	snapshot := cloneSkillItem(item)
	s.mu.RUnlock()

	// Anti-piracy cloud-core gate: paid_cloud_only assets CANNOT be downloaded in plaintext by unauthorized users.
	if snapshot.Visibility == VisibilityPaidCloudOnly {
		authorized := false
		if canDownloadCloudCore != nil {
			authorized = canDownloadCloudCore(actor.UserID, actor.Role, cloneSkillItem(snapshot))
		} else {
			authorized = actor.IsAdmin()
		}
		if !authorized {
			return nil, newSkillError(
				http.StatusForbidden,
				ErrCodeCloudCoreProtected,
				"该 Skill 属于商业云端受控核心规范 (paid_cloud_only)，禁止本地明文打包下载；请通过花花画布一键受控调用",
				map[string]string{
					"skillId":    snapshot.ID,
					"visibility": snapshot.Visibility,
				},
			)
		}
	}

	now := s.now()
	var (
		data        []byte
		contentType string
		ext         string
		err         error
	)

	switch fmtNorm {
	case ExportFormatMD:
		data = []byte(renderSkillMarkdown(snapshot))
		contentType = "text/markdown; charset=utf-8"
		ext = "md"
	case ExportFormatJSON:
		data, err = renderSkillJSON(snapshot, now)
		if err != nil {
			return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "生成 JSON 技能包失败", nil)
		}
		contentType = "application/json; charset=utf-8"
		ext = "json"
	case ExportFormatZIP:
		data, err = renderSkillZIP(snapshot, now)
		if err != nil {
			return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "打包 ZIP 技能包失败", nil)
		}
		contentType = "application/zip"
		ext = "zip"
	}

	asciiBase, utf8Base := sanitizeDownloadFilename(snapshot.Slug, snapshot.Name, snapshot.ID)

	downloads := 0
	s.mu.Lock()
	if cur, exists := s.skills[cleanID]; exists {
		cur.Downloads++
		downloads = cur.Downloads
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	return &ExportedSkillArtifact{
		Format:      fmtNorm,
		ContentType: contentType,
		ASCIIFile:   asciiBase + "." + ext,
		UTF8File:    utf8Base + "." + ext,
		Data:        data,
		Downloads:   downloads,
	}, nil
}

// =============================================================================
// Validation & Normalization
// =============================================================================

func normalizeAndValidateCreateInput(in CreateSkillInput) (CreateSkillInput, error) {
	out := CreateSkillInput{
		Name:           strings.TrimSpace(in.Name),
		Slug:           strings.TrimSpace(in.Slug),
		Kind:           strings.ToLower(strings.TrimSpace(in.Kind)),
		Category:       strings.TrimSpace(in.Category),
		Purpose:        strings.TrimSpace(in.Purpose),
		UsageGuide:     strings.TrimSpace(in.UsageGuide),
		PromptTemplate: strings.TrimSpace(in.PromptTemplate),
		Version:        strings.TrimSpace(in.Version),
		Visibility:     strings.ToLower(strings.TrimSpace(in.Visibility)),
	}

	var missing []string
	if out.Name == "" {
		missing = append(missing, "name（名称）")
	}
	if out.Purpose == "" {
		missing = append(missing, "purpose（用途说明）")
	}
	if out.UsageGuide == "" {
		missing = append(missing, "usageGuide（使用方法）")
	}
	if len(missing) > 0 {
		return CreateSkillInput{}, newSkillError(
			http.StatusBadRequest,
			ErrCodeInvalidRequest,
			"缺少必填字段: "+strings.Join(missing, "、"),
			map[string]any{"missingFields": missing},
		)
	}

	if utf8.RuneCountInString(out.Name) > MaxNameRunes {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("name 长度不能超过 %d 个字符", MaxNameRunes), nil)
	}
	if utf8.RuneCountInString(out.Purpose) > MaxPurposeRunes {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("purpose 长度不能超过 %d 个字符", MaxPurposeRunes), nil)
	}
	if len(out.UsageGuide) > MaxUsageGuideBytes {
		return CreateSkillInput{}, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
			"usageGuide 体积超出上限（最大 512KB）", nil)
	}
	if len(out.PromptTemplate) > MaxPromptTemplateBytes {
		return CreateSkillInput{}, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
			"promptTemplate 体积超出上限（最大 256KB）", nil)
	}

	if out.Kind == "" {
		out.Kind = KindSkill
	}
	if out.Kind != KindSkill && out.Kind != KindWorkflowSOP {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("无效的 kind %q（仅支持 skill | workflow_sop）", out.Kind), nil)
	}

	if out.Category == "" {
		out.Category = "通用工具"
	}
	if utf8.RuneCountInString(out.Category) > MaxCategoryRunes {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("category 长度不能超过 %d 个字符", MaxCategoryRunes), nil)
	}

	if out.Visibility == "" {
		out.Visibility = VisibilityPublic
	}
	switch out.Visibility {
	case VisibilityPublic, VisibilityTeam, VisibilityLocal, VisibilityPaidCloudOnly:
	default:
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("无效的 visibility %q（仅支持 public | team | local | paid_cloud_only）", out.Visibility), nil)
	}

	if out.Version == "" {
		out.Version = "1.0.0"
	}
	if out.Slug != "" {
		out.Slug = sanitizeSlug(out.Slug)
	}

	// Normalize & validate SOP steps
	if len(in.SOPSteps) > MaxSOPSteps {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("sopSteps 数量不能超过 %d 步", MaxSOPSteps), nil)
	}
	if len(in.SOPSteps) > 0 {
		out.SOPSteps = make([]SOPStep, 0, len(in.SOPSteps))
		for i, st := range in.SOPSteps {
			stepNo := st.StepNo
			if stepNo <= 0 {
				stepNo = i + 1
			}
			out.SOPSteps = append(out.SOPSteps, SOPStep{
				StepNo:           stepNo,
				Title:            strings.TrimSpace(st.Title),
				Role:             strings.TrimSpace(st.Role),
				InputSpec:        strings.TrimSpace(st.InputSpec),
				ActionDetail:     strings.TrimSpace(st.ActionDetail),
				OutputSpec:       strings.TrimSpace(st.OutputSpec),
				QualityGate:      strings.TrimSpace(st.QualityGate),
				RecommendedModel: strings.TrimSpace(st.RecommendedModel),
			})
		}
	}

	// Normalize & validate Canvas template nodes
	if len(in.CanvasNodes) > MaxCanvasNodes {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("canvasNodes 数量不能超过 %d 个", MaxCanvasNodes), nil)
	}
	if len(in.CanvasNodes) > 0 {
		out.CanvasNodes = make([]CanvasTemplateNode, 0, len(in.CanvasNodes))
		for i, n := range in.CanvasNodes {
			kind := strings.ToLower(strings.TrimSpace(n.Kind))
			if kind == "" {
				kind = "script"
			}
			if !ValidCanvasNodeKinds[kind] {
				return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
					fmt.Sprintf("canvasNodes[%d] 节点类型 %q 无效（支持: script/character/scene/storyboard/image/video/audio）", i, n.Kind), nil)
			}
			nodeID := strings.TrimSpace(n.ID)
			if nodeID == "" {
				nodeID = fmt.Sprintf("node_%d", i+1)
			}
			// Preserve strict separation between SelectedModel and OutputModel/ProducedModel.
			outputModel := strings.TrimSpace(n.OutputModel)
			if outputModel == "" {
				outputModel = strings.TrimSpace(n.ProducedModel)
			}
			var metaCopy *MediaMeta
			if n.MediaMeta != nil {
				cp := *n.MediaMeta
				metaCopy = &cp
			}
			var sbCopy *StoryboardSpec
			if n.Storyboard != nil {
				cp := *n.Storyboard
				sbCopy = &cp
			}
			out.CanvasNodes = append(out.CanvasNodes, CanvasTemplateNode{
				ID:                nodeID,
				Kind:              kind,
				Title:             strings.TrimSpace(n.Title),
				Prompt:            n.Prompt,
				SelectedModel:     strings.TrimSpace(n.SelectedModel),
				SelectedChannelID: strings.TrimSpace(n.SelectedChannelID),
				OutputModel:       outputModel,
				ProducedModel:     outputModel,
				MediaURL:          strings.TrimSpace(n.MediaURL),
				TextContent:       n.TextContent,
				MediaMeta:         metaCopy,
				Storyboard:        sbCopy,
				X:                 n.X,
				Y:                 n.Y,
				Status:            strings.ToLower(strings.TrimSpace(n.Status)),
			})
		}
	}

	// Normalize & validate Canvas template edges
	if len(in.CanvasEdges) > MaxCanvasEdges {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("canvasEdges 数量不能超过 %d 条", MaxCanvasEdges), nil)
	}
	if len(in.CanvasEdges) > 0 {
		out.CanvasEdges = make([]CanvasTemplateEdge, 0, len(in.CanvasEdges))
		for i, e := range in.CanvasEdges {
			fromID := strings.TrimSpace(e.FromID)
			toID := strings.TrimSpace(e.ToID)
			if fromID == "" || toID == "" {
				continue
			}
			edgeID := strings.TrimSpace(e.ID)
			if edgeID == "" {
				edgeID = fmt.Sprintf("edge_%d", i+1)
			}
			out.CanvasEdges = append(out.CanvasEdges, CanvasTemplateEdge{
				ID:     edgeID,
				FromID: fromID,
				ToID:   toID,
				Label:  strings.TrimSpace(e.Label),
			})
		}
	}

	// Normalize tags (deduplicated)
	if len(in.Tags) > MaxTags {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("tags 数量不能超过 %d 个", MaxTags), nil)
	}
	if len(in.Tags) > 0 {
		seen := make(map[string]bool, len(in.Tags))
		out.Tags = make([]string, 0, len(in.Tags))
		for _, t := range in.Tags {
			ct := strings.TrimSpace(t)
			if ct == "" {
				continue
			}
			if utf8.RuneCountInString(ct) > MaxTagRunes {
				ct = truncateRunes(ct, MaxTagRunes)
			}
			low := strings.ToLower(ct)
			if seen[low] {
				continue
			}
			seen[low] = true
			out.Tags = append(out.Tags, ct)
		}
	}

	return out, nil
}

func canModifySkill(actor Actor, item *SkillItem) bool {
	if !actor.LoggedIn {
		return false
	}
	if actor.IsAdmin() {
		return true
	}
	return strings.TrimSpace(actor.UserID) != "" && item.AuthorID == actor.UserID
}

func redactIfCloudCore(item *SkillItem, actor Actor) {
	if item == nil || item.Visibility != VisibilityPaidCloudOnly {
		return
	}
	if actor.IsAdmin() || (actor.LoggedIn && actor.UserID == item.AuthorID) {
		return
	}
	if item.PromptTemplate != "" {
		item.PromptTemplate = "[云端核心受控资产：已隐藏本地明文提示词，请通过花花画布一键受控调用]"
	}
	for i := range item.CanvasNodes {
		if item.CanvasNodes[i].Prompt != "" {
			item.CanvasNodes[i].Prompt = "[云端核心受控节点：仅限花花画布受控运行]"
		}
	}
}

// =============================================================================
// Package Parsers (.md with YAML frontmatter & .json)
// =============================================================================

func parseJSONSkillPackage(raw []byte) (CreateSkillInput, error) {
	// Support both direct CreateSkillInput/SkillItem JSON and ExportedSkillBundle wrapper {"skill": {...}}.
	var envelope struct {
		Skill *CreateSkillInput `json:"skill"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Skill != nil &&
		(strings.TrimSpace(envelope.Skill.Name) != "" || strings.TrimSpace(envelope.Skill.Purpose) != "" || strings.TrimSpace(envelope.Skill.UsageGuide) != "") {
		return *envelope.Skill, nil
	}

	var direct CreateSkillInput
	if err := json.Unmarshal(raw, &direct); err != nil {
		return CreateSkillInput{}, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest,
			fmt.Sprintf("JSON 技能包解析失败: %v", err), nil)
	}
	return direct, nil
}

// parseMarkdownSkillPackage parses a Markdown skill file with optional YAML frontmatter (`--- ... ---`)
// and standard Markdown headings (用途说明 / 使用方法 / 核心提示词模板 / SOP 表格).
func parseMarkdownSkillPackage(content string) (CreateSkillInput, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	fm := make(map[string]string)
	var fmTags []string
	body := normalized

	if strings.HasPrefix(normalized, "---\n") || normalized == "---" {
		rest := strings.TrimPrefix(normalized, "---\n")
		lines := strings.Split(rest, "\n")
		endIdx := -1
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "---" || trimmed == "..." {
				endIdx = i
				break
			}
		}
		if endIdx >= 0 {
			fmLines := lines[:endIdx]
			body = strings.Join(lines[endIdx+1:], "\n")
			fm, fmTags = parseYAMLFrontmatter(fmLines)
		}
	}

	body = strings.TrimSpace(body)
	sections := extractMarkdownSections(body)

	out := CreateSkillInput{
		Name:           firstNonEmpty(fm["name"], fm["title"], sections.h1Title),
		Slug:           fm["slug"],
		Kind:           firstNonEmpty(fm["kind"], fm["type"]),
		Category:       fm["category"],
		Purpose:        firstNonEmpty(fm["purpose"], fm["description"], sections.purpose),
		UsageGuide:     firstNonEmpty(fm["usageguide"], fm["usage_guide"], fm["usage"], sections.usageGuide, body),
		PromptTemplate: firstNonEmpty(fm["prompttemplate"], fm["prompt_template"], sections.promptTemplate),
		Version:        fm["version"],
		Visibility:     fm["visibility"],
		Tags:           fmTags,
		SOPSteps:       sections.sopSteps,
	}

	if len(out.Tags) == 0 && fm["tags"] != "" {
		for _, p := range strings.Split(fm["tags"], ",") {
			if ct := strings.TrimSpace(p); ct != "" {
				out.Tags = append(out.Tags, ct)
			}
		}
	}
	if out.Kind == "" && len(out.SOPSteps) > 0 && containsAny(strings.ToLower(out.Name), "sop", "规范", "流程") {
		out.Kind = KindWorkflowSOP
	}

	return out, nil
}

func parseYAMLFrontmatter(lines []string) (map[string]string, []string) {
	kv := make(map[string]string)
	var tags []string

	for i := 0; i < len(lines); i++ {
		rawLine := lines[i]
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		colonIdx := strings.Index(rawLine, ":")
		if colonIdx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(rawLine[:colonIdx]))
		val := strings.TrimSpace(rawLine[colonIdx+1:])

		// Handle YAML block scalars: |, >, |-, >-
		if val == "|" || val == "|-" || val == ">" || val == ">-" {
			fold := strings.HasPrefix(val, ">")
			var blockLines []string
			baseIndent := -1
			for j := i + 1; j < len(lines); j++ {
				nextLine := lines[j]
				if strings.TrimSpace(nextLine) == "" {
					blockLines = append(blockLines, "")
					i = j
					continue
				}
				indent := countLeadingSpaces(nextLine)
				if indent == 0 {
					break
				}
				if baseIndent < 0 || indent < baseIndent {
					baseIndent = indent
				}
				if len(nextLine) >= baseIndent {
					blockLines = append(blockLines, nextLine[baseIndent:])
				} else {
					blockLines = append(blockLines, strings.TrimSpace(nextLine))
				}
				i = j
			}
			sep := "\n"
			if fold {
				sep = " "
			}
			kv[key] = strings.TrimSpace(strings.Join(blockLines, sep))
			continue
		}

		// Handle YAML list values (e.g. tags:\n  - a\n  - b)
		if val == "" {
			var listVals []string
			for j := i + 1; j < len(lines); j++ {
				lt := strings.TrimSpace(lines[j])
				if strings.HasPrefix(lt, "- ") {
					item := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(lt, "- ")))
					if item != "" {
						listVals = append(listVals, item)
					}
					i = j
				} else if lt == "" {
					i = j
				} else {
					break
				}
			}
			if key == "tags" {
				tags = append(tags, listVals...)
			} else if len(listVals) > 0 {
				kv[key] = strings.Join(listVals, ", ")
			}
			continue
		}

		// Handle inline arrays: [a, b, c]
		if key == "tags" && strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
			inner := strings.TrimSpace(val[1 : len(val)-1])
			for _, part := range strings.Split(inner, ",") {
				if item := unquoteYAML(strings.TrimSpace(part)); item != "" {
					tags = append(tags, item)
				}
			}
			continue
		}

		kv[key] = unquoteYAML(val)
	}

	return kv, tags
}

type parsedMarkdownSections struct {
	h1Title        string
	purpose        string
	usageGuide     string
	promptTemplate string
	sopSteps       []SOPStep
}

func extractMarkdownSections(body string) parsedMarkdownSections {
	var res parsedMarkdownSections
	lines := strings.Split(body, "\n")

	currentSection := ""
	var sectionBuf strings.Builder
	flush := func() {
		text := strings.TrimSpace(sectionBuf.String())
		sectionBuf.Reset()
		if text == "" || currentSection == "" {
			return
		}
		hLower := strings.ToLower(currentSection)
		switch {
		case res.purpose == "" && containsAny(hLower, "用途", "purpose", "简介", "概述"):
			res.purpose = text
		case res.usageGuide == "" && containsAny(hLower, "使用方法", "使用指南", "usage", "操作步骤"):
			res.usageGuide = text
		case res.promptTemplate == "" && containsAny(hLower, "提示词", "prompt"):
			res.promptTemplate = stripMarkdownCodeFence(text)
		case len(res.sopSteps) == 0 && containsAny(hLower, "sop", "流程", "制作规范", "规范清单"):
			res.sopSteps = parseSOPMarkdownTable(text)
		}
	}

	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(trimmed, "# ") && res.h1Title == "" {
			res.h1Title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			continue
		}
		if !inFence && strings.HasPrefix(trimmed, "## ") {
			flush()
			currentSection = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if currentSection != "" {
			sectionBuf.WriteString(line)
			sectionBuf.WriteByte('\n')
		}
	}
	flush()
	return res
}

func parseSOPMarkdownTable(text string) []SOPStep {
	lines := strings.Split(text, "\n")
	var steps []SOPStep
	headerSeen := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "|") || !strings.HasSuffix(t, "|") {
			continue
		}
		cols := splitMarkdownRow(t)
		if len(cols) < 3 {
			continue
		}
		// Skip separator row like | --- | --- |
		if isMarkdownTableSeparator(cols) {
			headerSeen = true
			continue
		}
		if !headerSeen {
			// Header row
			continue
		}
		stepNo, err := strconv.Atoi(strings.TrimSpace(cols[0]))
		if err != nil || stepNo <= 0 {
			stepNo = len(steps) + 1
		}
		getCol := func(idx int) string {
			if idx < len(cols) {
				return strings.TrimSpace(cols[idx])
			}
			return ""
		}
		steps = append(steps, SOPStep{
			StepNo:           stepNo,
			Title:            getCol(1),
			Role:             getCol(2),
			InputSpec:        getCol(3),
			ActionDetail:     getCol(4),
			OutputSpec:       getCol(5),
			QualityGate:      getCol(6),
			RecommendedModel: getCol(7),
		})
	}
	return steps
}

// =============================================================================
// Exporters (.md / .json / .zip)
// =============================================================================

func renderSkillMarkdown(skill *SkillItem) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("id: " + yamlQuote(skill.ID) + "\n")
	b.WriteString("name: " + yamlQuote(skill.Name) + "\n")
	b.WriteString("slug: " + yamlQuote(skill.Slug) + "\n")
	b.WriteString("kind: " + yamlQuote(skill.Kind) + "\n")
	b.WriteString("category: " + yamlQuote(skill.Category) + "\n")
	b.WriteString("version: " + yamlQuote(skill.Version) + "\n")
	b.WriteString("visibility: " + yamlQuote(skill.Visibility) + "\n")
	b.WriteString("author: " + yamlQuote(skill.AuthorName) + "\n")
	b.WriteString("purpose: " + yamlQuote(skill.Purpose) + "\n")
	if len(skill.Tags) > 0 {
		quoted := make([]string, len(skill.Tags))
		for i, t := range skill.Tags {
			quoted[i] = yamlQuote(t)
		}
		b.WriteString("tags: [" + strings.Join(quoted, ", ") + "]\n")
	}
	b.WriteString("---\n\n")

	b.WriteString("# " + skill.Name + "\n\n")
	b.WriteString(fmt.Sprintf("> 类型: `%s` | 分类: `%s` | 版本: `v%s` | 作者: `%s`\n\n",
		skill.Kind, skill.Category, skill.Version, skill.AuthorName))

	b.WriteString("## 用途说明\n\n")
	b.WriteString(skill.Purpose + "\n\n")

	b.WriteString("## 使用方法\n\n")
	b.WriteString(skill.UsageGuide + "\n\n")

	if strings.TrimSpace(skill.PromptTemplate) != "" {
		b.WriteString("## 核心提示词模板\n\n")
		b.WriteString("```text\n")
		b.WriteString(skill.PromptTemplate)
		if !strings.HasSuffix(skill.PromptTemplate, "\n") {
			b.WriteByte('\n')
		}
		b.WriteString("```\n\n")
	}

	if len(skill.SOPSteps) > 0 {
		b.WriteString("## 流程制作方式方法规范 (SOP 清单)\n\n")
		b.WriteString(renderSOPTable(skill.SOPSteps))
		b.WriteByte('\n')
	}

	if len(skill.CanvasNodes) > 0 {
		b.WriteString("## 花花画布节点模板\n\n")
		b.WriteString("| 节点 ID | 类型 | 标题 | 选用模型 (selectedModel) | 产出模型 (outputModel) | 坐标 |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, n := range skill.CanvasNodes {
			b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | (%.0f, %.0f) |\n",
				escapeMDCell(n.ID), escapeMDCell(n.Kind), escapeMDCell(n.Title),
				escapeMDCell(defaultString(n.SelectedModel, "-")),
				escapeMDCell(defaultString(n.OutputModel, "待生成")),
				n.X, n.Y))
		}
		b.WriteByte('\n')
	}

	return b.String()
}

func renderSOPChecklistMarkdown(skill *SkillItem) string {
	var b strings.Builder
	b.WriteString("# SOP 流程制作方式方法规范清单 · " + skill.Name + "\n\n")
	b.WriteString(fmt.Sprintf("- **Skill ID**: `%s`\n", skill.ID))
	b.WriteString(fmt.Sprintf("- **规范分类**: %s\n", skill.Category))
	b.WriteString(fmt.Sprintf("- **版本**: v%s\n", skill.Version))
	b.WriteString(fmt.Sprintf("- **核心用途**: %s\n\n", skill.Purpose))

	if len(skill.SOPSteps) > 0 {
		b.WriteString("## 标准执行步骤与质检门禁\n\n")
		b.WriteString(renderSOPTable(skill.SOPSteps))
		b.WriteString("\n## 团队交付核对清单\n\n")
		for _, st := range skill.SOPSteps {
			b.WriteString(fmt.Sprintf("- [ ] **Step %d · %s**（责任角色：%s / 推荐模型：%s）— 质检门禁：%s\n",
				st.StepNo, st.Title, defaultString(st.Role, "制作人"),
				defaultString(st.RecommendedModel, "按需选用"), defaultString(st.QualityGate, "人工复核通过")))
		}
	} else {
		b.WriteString("## 通用执行规范\n\n")
		b.WriteString(skill.UsageGuide + "\n\n")
		b.WriteString("## 花花画布执行核对清单\n\n")
		b.WriteString("- [ ] Step 1 · 在花花画布填入项目原始剧本/需求输入节点\n")
		b.WriteString("- [ ] Step 2 · 校验 Skill 提示词与规则参数节点\n")
		b.WriteString("- [ ] Step 3 · 确认目标节点 `selectedModel`（选用模型）并执行生成与人工质检\n")
	}
	return b.String()
}

func renderSOPTable(steps []SOPStep) string {
	var b strings.Builder
	b.WriteString("| 步骤 | 节点名称 | 负责角色 | 输入规范 | 操作细则 | 输出产物 | 质检门禁 | 推荐模型 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, st := range steps {
		b.WriteString(fmt.Sprintf("| %d | %s | %s | %s | %s | %s | %s | %s |\n",
			st.StepNo,
			escapeMDCell(st.Title),
			escapeMDCell(st.Role),
			escapeMDCell(st.InputSpec),
			escapeMDCell(st.ActionDetail),
			escapeMDCell(st.OutputSpec),
			escapeMDCell(st.QualityGate),
			escapeMDCell(st.RecommendedModel),
		))
	}
	return b.String()
}

func renderCanvasTemplateExport(skill *SkillItem, now time.Time) *CanvasTemplateExport {
	payload := buildCanvasPayloadFromSkill(skill, "template-preview", 0, 0, now)
	return &CanvasTemplateExport{
		SchemaVersion:    "yingce.canvas-template/v1",
		SkillID:          skill.ID,
		SkillName:        skill.Name,
		SkillKind:        skill.Kind,
		AutoSynthesized:  payload.AutoSynthesized,
		MediaInfoVisible: payload.MediaInfoVisible,
		Nodes:            payload.Nodes,
		Edges:            payload.Edges,
	}
}

func renderSkillJSON(skill *SkillItem, now time.Time) ([]byte, error) {
	bundle := ExportedSkillBundle{
		SchemaVersion:  "huahua.skill/v1",
		ExportedAt:     now,
		Skill:          *cloneSkillItem(skill),
		CanvasTemplate: renderCanvasTemplateExport(skill, now),
	}
	return json.MarshalIndent(bundle, "", "  ")
}

func renderSkillZIP(skill *SkillItem, now time.Time) ([]byte, error) {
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
		{name: "SKILL.md", data: []byte(renderSkillMarkdown(skill))},
		{name: "skill.json", data: skillJSONBytes},
		{name: "yingce-canvas-template.json", data: canvasTplBytes},
		{name: "SOP-规范清单.md", data: []byte(renderSOPChecklistMarkdown(skill))},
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

// sanitizeDownloadFilename strips path traversal, control characters, and header-injection characters.
// Returns (asciiFallbackBase, utf8SafeBase) without file extension.
func sanitizeDownloadFilename(slug, name, fallbackID string) (string, string) {
	cleanUTF8 := func(raw string) string {
		s := strings.TrimSpace(raw)
		// Strip path separators & traversal tokens first.
		s = strings.ReplaceAll(s, "..", "_")
		var b strings.Builder
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				continue
			}
			switch r {
			case '/', '\\', ':', '*', '?', '"', '\'', '<', '>', '|', ';', '\r', '\n', '\t':
				b.WriteByte('-')
			default:
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' || r == ' ' {
					b.WriteRune(r)
				}
			}
		}
		out := strings.Trim(strings.TrimSpace(b.String()), ".-_")
		if utf8.RuneCountInString(out) > 64 {
			out = truncateRunes(out, 64)
		}
		return out
	}

	utf8Base := cleanUTF8(name)
	if utf8Base == "" {
		utf8Base = cleanUTF8(slug)
	}
	if utf8Base == "" {
		utf8Base = cleanUTF8(fallbackID)
	}
	if utf8Base == "" {
		utf8Base = "huahua-skill"
	}

	asciiBase := sanitizeSlug(firstNonEmpty(slug, name, fallbackID))
	if asciiBase == "" {
		asciiBase = sanitizeSlug(fallbackID)
	}
	if asciiBase == "" {
		asciiBase = "huahua-skill"
	}
	return asciiBase, utf8Base
}

// =============================================================================
// Persistence (Atomic JSON Store)
// =============================================================================

func (s *Service) loadFromDisk() error {
	raw, err := os.ReadFile(s.storagePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read skillhub store: %w", err)
	}
	var snap persistedStore
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("decode skillhub store: %w", err)
	}
	s.initialized = snap.Initialized
	s.countsReset = snap.CountsReset
	for _, item := range snap.Skills {
		if item == nil || strings.TrimSpace(item.ID) == "" {
			continue
		}
		s.skills[item.ID] = item
	}
	if snap.LikesBySkill != nil {
		s.likesBySkill = snap.LikesBySkill
	}
	return nil
}

func (s *Service) persistLocked() error {
	if s.storagePath == "" {
		return nil
	}
	skillsList := make([]*SkillItem, 0, len(s.skills))
	for _, item := range s.skills {
		skillsList = append(skillsList, item)
	}
	sort.Slice(skillsList, func(i, j int) bool { return skillsList[i].ID < skillsList[j].ID })

	snap := persistedStore{
		SchemaVersion: storeSchemaVersion,
		Initialized:   s.initialized,
		UpdatedAt:     s.now(),
		Skills:        skillsList,
		LikesBySkill:  s.likesBySkill,
		CountsReset:   s.countsReset,
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storagePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.storagePath)
}

// =============================================================================
// Built-In Curated Seed Skills & Industry Workflow SOPs (8 Production Kits)
// =============================================================================

// rebrandBuiltInSkills 把旧版本已经写进技能库文件的内置技能文案改成花花画布（HC-20）。
// 只处理内置技能，用户自己的技能一个字都不动。
func (s *Service) rebrandBuiltInSkills() {
	replacer := strings.NewReplacer("影策多人协作画布", "花花画布", "影策无限画布", "花花画布", "影策云端画布", "花花画布", "影策画布", "花花画布", "影策", "花花画布")
	for id, item := range s.skills {
		if item == nil || !item.BuiltIn {
			continue
		}
		raw, err := json.Marshal(item)
		if err != nil || !bytes.Contains(raw, []byte("影策")) {
			continue
		}
		var next SkillItem
		if json.Unmarshal([]byte(replacer.Replace(string(raw))), &next) == nil {
			s.skills[id] = &next
		}
	}
}

func (s *Service) seedBuiltInSkills() {
	baseTime := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	seeds := []*SkillItem{
		// 1. Seedance 2.0 连续15秒武侠/现代打戏分镜 Skill
		{
			ID:       "seed-skill-seedance2-action-15s",
			Name:     "Seedance 2.0 连续15秒武侠/现代打戏分镜 Skill",
			Slug:     "seedance2-action-15s-storyboard",
			Kind:     KindSkill,
			Category: "打戏提示词",
			Purpose:  "将武侠剑斗或现代格斗剧情拆解为前后严格连贯的 15 秒连续动作分镜，锁死角色服饰武器与起手/收势首尾帧，一键在花花画布串联 Seedance 2.0 高燃出片。",
			UsageGuide: `### 适用场景
- 高燃短剧打斗戏、古风剑斗、现代天台追逐/近身格斗。
- 需要严格控制 15 秒内「起手蓄势 -> 招式碰撞 -> 击退定格」完整物理打击感。

### 操作步骤
1. 点击「一键导入花花画布」，画布将自动展开 7 节点串联流水线（剧本输入 -> 角色/场景双锚点 -> 0s首帧 & 15s尾帧 -> 分镜控制器 -> Seedance 2.0 成片）。
2. 在「动作剧情输入节点」填写双方角色身份、兵器、胜负走向与环境氛围。
3. 分别生成角色定妆与场景光影后，产出 0 秒起手首帧与 15 秒收势尾帧并确认兵器左右手一致。
4. 在 Seedance 2.0 视频节点保留默认 15s 分段节奏提示词并提交渲染。`,
			PromptTemplate: `[Seedance 2.0 · 15s 连续打戏分镜指令]
画面风格：电影级写实光影，高快门动作抓拍，9:16 竖屏强纵深构图，禁止慢动作拖沓与肢体畸变。
[0-5s 起手蓄势] 人物保持首帧站位与兵器握持手势，眼神凌厉锁定对手，低机位推镜头切入，脚下水花/尘土随蹬地瞬间炸裂。
[5-10s 招式对撞与位移] 侧跟拍环绕运镜，双武器高速交锋迸发火星与气浪，中近景与特写快速衔接，衣袂与发丝符合物理惯性。
[10-15s 击退定格与余韵] 一方格挡反震将对手逼退三步，镜头急拉至中景定格在尾帧构图，兵器寒光闪烁，雨丝/尘埃缓慢沉降。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "动作节点拆解", Role: "动作编导", InputSpec: "原剧本打斗段落", ActionDetail: "按 0-5s/5-10s/10-15s 三段式切分起手、交锋、收势招式与受力反馈", OutputSpec: "15秒动作分镜提示词", QualityGate: "招式因果连贯、无瞬移跳轴", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "角色兵器与场景锁锚", Role: "美术设定", InputSpec: "角色人设+场地描述", ActionDetail: "锁定主角与反派服饰、兵器材质及雨夜/天台主光源方向", OutputSpec: "角色锚点图+场景锚点图", QualityGate: "服饰纹理与武器长度保持一致", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "0s首帧与15s尾帧定稿", Role: "分镜画师", InputSpec: "双锚点参考图", ActionDetail: "生成 0s 起手首帧与 15s 收势定格尾帧并绑定至分镜控制器", OutputSpec: "首尾帧 9:16 关键帧", QualityGate: "人物面部、左右手持械无反转", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 4, Title: "Seedance 2.0 连续15秒出片", Role: "视频制作", InputSpec: "首尾帧+分段提示词", ActionDetail: "以首尾帧强约束驱动 Seedance 2.0 渲染 15 秒连续高燃打戏", OutputSpec: "1080x1920 15s MP4 成片", QualityGate: "打击感清晰、无穿模/多余肢体", RecommendedModel: "seedance-2.0"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s1_script", Kind: "script", Title: "1. 打戏剧情与动作拆解", Prompt: "输入双方角色、武器、地形及15秒内必达的胜负动作节点。", SelectedModel: "deepseek-r1", OutputModel: "", TextContent: "示例：雨夜青石竹林，玄衣剑客迎战双刀刺客，15秒内完成拔剑格挡、回旋破防、震退收剑。", X: 0, Y: 120, Status: "idle"},
				{ID: "s1_char", Kind: "character", Title: "2A. 角色与兵器一致性锚点", Prompt: "高清电影级角色定妆照，明确玄衣剑客佩剑样式与刺客双弯刀细节，写实布料质感。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 360, Y: 0, Status: "idle"},
				{ID: "s1_scene", Kind: "scene", Title: "2B. 打斗空间与逆光光影锚点", Prompt: "暴雨夜竹林青石小径，冷青色月光逆光勾边，地面湿滑反光与飞溅水雾。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 360, Y: 240, Status: "idle"},
				{ID: "s1_kf_first", Kind: "image", Title: "3A. 0s 起手蓄势首帧", Prompt: "严格继承角色与场景锚点，0秒拔剑出鞘瞬间低机位广角构图，剑锋拉出雨幕水线。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 720, Y: 0, Status: "idle"},
				{ID: "s1_kf_last", Kind: "image", Title: "3B. 15s 收势定格尾帧", Prompt: "严格继承角色与场景锚点，15秒格挡震退对手后收剑入势，雨滴静止悬空感。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 720, Y: 240, Status: "idle"},
				{ID: "s1_sb", Kind: "storyboard", Title: "4. Seedance 2.0 15s 动作分镜控制", Prompt: "绑定 0s 首帧与 15s 尾帧，执行 0-5s起手/5-10s环绕交锋/10-15s急拉定格运镜。", SelectedModel: "seedance-2.0", OutputModel: "", Storyboard: &StoryboardSpec{FirstFrameNodeID: "s1_kf_first", LastFrameNodeID: "s1_kf_last", CameraMotion: "环绕", ShotSize: "中景", DurationSec: 15, AspectRatio: "9:16"}, X: 1080, Y: 120, Status: "idle"},
				{ID: "s1_video", Kind: "video", Title: "5. Seedance 2.0 15s 打戏成片", Prompt: "严格按照首尾帧与15秒三段式招式提示词渲染高帧率连续武侠打戏。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 15, MIMEType: "video/mp4", Format: "mp4"}, X: 1440, Y: 120, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e1_1", FromID: "s1_script", ToID: "s1_char", Label: "人物兵器设定"},
				{ID: "e1_2", FromID: "s1_script", ToID: "s1_scene", Label: "环境地形设定"},
				{ID: "e1_3", FromID: "s1_char", ToID: "s1_kf_first", Label: "角色锁锚"},
				{ID: "e1_4", FromID: "s1_scene", ToID: "s1_kf_first", Label: "场景锁锚"},
				{ID: "e1_5", FromID: "s1_char", ToID: "s1_kf_last", Label: "角色锁锚"},
				{ID: "e1_6", FromID: "s1_scene", ToID: "s1_kf_last", Label: "场景锁锚"},
				{ID: "e1_7", FromID: "s1_kf_first", ToID: "s1_sb", Label: "0s 首帧绑定"},
				{ID: "e1_8", FromID: "s1_kf_last", ToID: "s1_sb", Label: "15s 尾帧绑定"},
				{ID: "e1_9", FromID: "s1_sb", ToID: "s1_video", Label: "分镜参数直出视频"},
			},
			Tags:         []string{"Seedance 2.0", "打戏", "15秒分镜", "武侠", "首尾帧"},
			Version:      "2.1.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime,
			UpdatedAt:    baseTime.Add(7 * 24 * time.Hour),
		},

		// 2. 短剧角色三视图与一致性资产锁定 Skill
		{
			ID:       "seed-skill-character-3view-lock",
			Name:     "短剧角色三视图与一致性资产锁定 Skill",
			Slug:     "short-drama-character-3view-lock",
			Kind:     KindSkill,
			Category: "角色一致性",
			Purpose:  "针对短剧跨集跨镜头「换脸/换装跑偏」痛点，标准化生成正面/侧面/背面三视图、情绪九宫格与常服换装验证表，沉淀团队级可复用角色锁定资产。",
			UsageGuide: `### 适用场景
- 60-100 集长短剧、漫剧项目开机前的主角/配角定妆建库。
- 多人协作时避免不同画师或分镜师画出不同长相的主角。

### 使用方法
1. 导入画布后，在「角色人设卡」填写年龄、五官识别特征（如泪痣、眉形、发色）与核心配饰。
2. 生成纯灰背景无影棚光的「正/侧/背三视图」作为全剧基准资产。
3. 联动生成「6种核心情绪微表情」与「日常/战损/礼服三套换装一致性测试图」。`,
			PromptTemplate: `角色三视图标准定妆设定表（Character Turnaround Sheet）：同一角色正面站立、90度正侧面、完整背面三视图并排呈现，纯中性浅灰棚拍背景，均匀漫射柔光，等身高比例基准线对齐，清晰展示发际线、耳饰、领口刺绣、鞋履与身材比例，写实电影级皮肤纹理，禁止视角透视畸变与多余配饰变化。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "特征锚点文本标准化", Role: "制片/导演", InputSpec: "剧本人物小传", ActionDetail: "提炼 5 项不可变五官与造型特征词并固化为英文/中文双语特征标签", OutputSpec: "角色设定卡文本", QualityGate: "特征词无歧义、无冲突形容词", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "正侧背三视图定妆", Role: "角色主美", InputSpec: "角色设定卡", ActionDetail: "生成纯灰底无影棚光正/侧/背全身三视图，锁定头身比与服装结构", OutputSpec: "角色三视图定妆图", QualityGate: "三视角五官、发型、衣领完全一致", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "情绪微表情表生成", Role: "角色主美", InputSpec: "三视图定妆图", ActionDetail: "生成冷静、大怒、含泪、冷笑、惊恐、温柔六种核心短剧表情特写", OutputSpec: "表情一致性参考表", QualityGate: "大情绪下不崩脸、年龄感稳定", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 4, Title: "跨造型换装回归验证", Role: "美术质检", InputSpec: "三视图+新服装描述", ActionDetail: "测试切换西装/战损/古装场景，核验面部相似度 >= 92%", OutputSpec: "入库角色锁定资产包", QualityGate: "五官与发际线零漂移方可入库", RecommendedModel: "flux-pro-1.1"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s2_script", Kind: "script", Title: "1. 角色人设与五官锚点卡", Prompt: "定义主角骨相、瞳色、发型、核心标记与服装色板。", SelectedModel: "deepseek-r1", OutputModel: "", TextContent: "示例：女主林晚，24岁，鹅蛋脸、右眼下细小泪痣、黑长微卷低马尾、米白羊绒大衣配银色细表。", X: 0, Y: 100, Status: "idle"},
				{ID: "s2_3view", Kind: "character", Title: "2. 正/侧/背标准三视图", Prompt: "Character turnaround sheet, front/side/back full body views on neutral light gray studio background, consistent face and outfit.", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1920, Height: 1080, MIMEType: "image/png", Format: "png"}, X: 380, Y: 100, Status: "idle"},
				{ID: "s2_expr", Kind: "image", Title: "3. 六情绪微表情参考表", Prompt: "基于角色三视图，生成愤怒、含泪、冷笑、惊愕、坚定、微笑六宫格近景特写，保持严格人脸一致。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1536, Height: 1024, MIMEType: "image/png", Format: "png"}, X: 760, Y: 0, Status: "idle"},
				{ID: "s2_outfit", Kind: "image", Title: "4. 跨场景换装一致性验收", Prompt: "锁定三视图人脸，切换晚宴黑礼服与雨夜战损造型进行双图对比验收。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 760, Y: 220, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e2_1", FromID: "s2_script", ToID: "s2_3view", Label: "特征锚点词"},
				{ID: "e2_2", FromID: "s2_3view", ToID: "s2_expr", Label: "人脸参考锁锚"},
				{ID: "e2_3", FromID: "s2_3view", ToID: "s2_outfit", Label: "体态与面部锁锚"},
			},
			Tags:         []string{"角色一致性", "三视图", "定妆资产", "短剧", "Flux"},
			Version:      "1.4.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(1 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(6 * 24 * time.Hour),
		},

		// 3. 爆款海外漫剧从剧本到 9:16 粗剪全流程制作规范 (SOP)
		{
			ID:       "seed-sop-overseas-comic-916",
			Name:     "爆款海外漫剧从剧本到 9:16 粗剪全流程制作规范 (SOP)",
			Slug:     "overseas-comic-drama-916-sop",
			Kind:     KindWorkflowSOP,
			Category: "海外漫剧规范",
			Purpose:  "覆盖北美/东南亚爆款漫剧（TikTok / ReelShort / YouTube Shorts）从本土化剧本改编、角色定画风、9:16 竖屏分镜、批量生视频到英文配音与粗剪卡点的端到端工业化 SOP。",
			UsageGuide: `### 适用对象
- 出海漫剧制作团队、AI 漫剧工作室与个人创作者。

### 核心执行标准
- **单集时长**：65-85 秒，前 3 秒必须出现视觉/台词强冲突，结尾 5 秒必须截断在反转钩子（Cliffhanger）。
- **构图安全区**：严格 9:16（1080×1920），顶部 14% 与底部 22% 留白给平台标题、字幕及互动按钮，人物眼睛位于上三分线。
- **出片流水线**：一键导入画布后按 6 个工序节点依次流转，每个质检门禁通过后再推进下一步，大幅降低返工成本。`,
			PromptTemplate: `Overseas vertical 9:16 comic drama style, crisp Korean webtoon / high-contrast cinematic anime shading, expressive eyes, dramatic rim lighting, clean composition with bottom 22% safe area reserved for English subtitles.`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "出海本土化剧本与爽点改写", Role: "海外编剧", InputSpec: "中文网文/原剧本", ActionDetail: "替换文化梗为欧美/东南亚高共鸣设定（豪门、狼人、复仇逆袭），每15秒埋设情绪起伏与台词金句", OutputSpec: "分集英文+中文对照剧本", QualityGate: "前3秒有冲突、结尾有强悬念、口语地道", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "韩漫/美漫统一画风与主角定锚", Role: "漫剧主美", InputSpec: "本土化人设", ActionDetail: "锁定厚涂韩漫/赛璐璐风格线稿粗细、阴影色温与主角三视图", OutputSpec: "风格基准图+角色定妆库", QualityGate: "全剧笔触与色温统一，无写实/二次元混杂", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "9:16 竖屏漫画分镜与安全区构图", Role: "分镜导演", InputSpec: "分集剧本+角色库", ActionDetail: "拆解 14-18 个竖屏分镜，标注景别递进与字幕安全区避让", OutputSpec: "带安全区标注的分镜表", QualityGate: "人物面部不落入底部22%遮挡区", RecommendedModel: "deepseek-r1"},
				{StepNo: 4, Title: "关键帧批量生图与动态视频化", Role: "AI 视频师", InputSpec: "分镜表+关键帧", ActionDetail: "优先使用图生视频生成 3-5 秒微动效/情绪爆发镜头，复杂打斗使用首尾帧控镜", OutputSpec: "1080x1920 无水印视频素材", QualityGate: "口型/眼神自然，无闪烁与文字乱码", RecommendedModel: "seedance-2.0"},
				{StepNo: 5, Title: "多角色英文配音与双语字幕对齐", Role: "音频后期", InputSpec: "英文对白脚本", ActionDetail: "按角色声线克隆配音并注入呼吸感与情绪停顿，产出双语 SRT 字幕", OutputSpec: "分轨 WAV 配音 + SRT", QualityGate: "英文字幕单行 <= 42 字符、音画误差 <= 80ms", RecommendedModel: "cosyvoice-v2"},
				{StepNo: 6, Title: "9:16 粗剪卡点与留存率质检", Role: "剪辑指导", InputSpec: "视频素材+音轨+字幕", ActionDetail: "按 0.8-2.2 秒快切节奏拼剪，叠加转场音效与高潮重低音卡点", OutputSpec: "可投放 9:16 粗剪母版", QualityGate: "前3秒完播测试达标、无黑帧/穿帮", RecommendedModel: "jianying-draft-export"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s3_script", Kind: "script", Title: "1. 出海本土化分集剧本", Prompt: "将故事改写为欧美爆款竖屏漫剧剧本，包含前3秒钩子与结尾悬念。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 80, Status: "idle"},
				{ID: "s3_char", Kind: "character", Title: "2. 韩漫/出海主角画风锁锚", Prompt: "High-contrast Korean webtoon character portrait, sharp rim light, consistent hairstyle and costume.", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 350, Y: 80, Status: "idle"},
				{ID: "s3_sb", Kind: "storyboard", Title: "3. 9:16 安全区分镜拆解", Prompt: "按单集 16 镜拆解景别、情绪、台词时长，确保底部 22% 字幕安全区留白。", SelectedModel: "deepseek-r1", OutputModel: "", Storyboard: &StoryboardSpec{CameraMotion: "推镜头", ShotSize: "近景", DurationSec: 5, AspectRatio: "9:16"}, X: 700, Y: 80, Status: "idle"},
				{ID: "s3_vid", Kind: "video", Title: "4. 9:16 动态漫批量出片", Prompt: "基于关键帧生成高质感漫剧动态镜头，突出眼神光与衣摆飘动。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 5, MIMEType: "video/mp4", Format: "mp4"}, X: 1050, Y: 0, Status: "idle"},
				{ID: "s3_aud", Kind: "audio", Title: "5. 英文角色配音与情绪音效", Prompt: "匹配分集英文情绪台词与高潮悬念 BGM 节拍。", SelectedModel: "cosyvoice-v2", OutputModel: "", MediaMeta: &MediaMeta{DurationSec: 75, MIMEType: "audio/wav", Format: "wav"}, X: 1050, Y: 180, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e3_1", FromID: "s3_script", ToID: "s3_char", Label: "人设与画风"},
				{ID: "e3_2", FromID: "s3_char", ToID: "s3_sb", Label: "角色视觉锚定"},
				{ID: "e3_3", FromID: "s3_sb", ToID: "s3_vid", Label: "分镜提示词"},
				{ID: "e3_4", FromID: "s3_script", ToID: "s3_aud", Label: "英文对白脚本"},
			},
			Tags:         []string{"海外漫剧", "SOP", "9:16", "出海", "全流程规范"},
			Version:      "3.0.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(2 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(8 * 24 * time.Hour),
		},

		// 4. 831 分镜 7.2 版拆解与批量生视频质检 SOP
		{
			ID:       "seed-sop-831-v72-batch-qa",
			Name:     "831 分镜 7.2 版拆解与批量生视频质检 SOP",
			Slug:     "831-storyboard-v72-batch-qa-sop",
			Kind:     KindWorkflowSOP,
			Category: "分镜剧本",
			Purpose:  "结合花花工具箱 831 分镜 7.2 版核心方法论（8秒节奏钩子、3级景别递进、1个情绪爆点），规范大批量分镜拆解、首尾帧锁定、批量生视频抽卡与四维质检回填流程。",
			UsageGuide: `### 831 分镜 7.2 核心法则
- **8（8秒法则）**：每 8 秒必须有一次视觉信息增量或反转，杜绝超过 4 秒的静止站桩镜头。
- **3（3景别递进）**：建立「全景交代空间 -> 中景推进冲突 -> 特写放大情绪」的三连镜组合。
- **1（1核心爆点）**：每个场次只服务一个情绪锚点，不分散观众注意力。

### 批量生视频四维质检表
1. **人脸/服饰一致性**：与角色三视图对比无明显跑偏。
2. **肢体与道具物理**：手指数量、持械方向、物体不凭空消失。
3. **运镜与节奏**：推拉摇移符合分镜表指定方向，不乱晃。
4. **画面纯净度**：无乱码字幕、无边缘畸变闪烁，不合格镜号打回单镜重绘。`,
			PromptTemplate: `请按【831 分镜 7.2 规范】将以下剧本拆解为标准分镜表 JSON/Markdown：
每场输出字段：镜号 | 时长(秒) | 景别(全景/中景/近景/特写) | 运镜(推/拉/跟拍/环绕/固定) | 画面主体与动作 | 光影与色温 | 首帧提示词 | 视频动态提示词 | 831节奏核验标签。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "831-7.2 智能分镜拆解", Role: "分镜编导", InputSpec: "场次剧本", ActionDetail: "调用 831 分镜 7.2 模板按 8秒节奏/3景别递进/1核心情绪爆点生成逐镜表格", OutputSpec: "标准化 831 分镜表", QualityGate: "平均单镜 <= 3.5 秒、景别交替合理", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "首帧批量抽卡与锁锚预审", Role: "生图美术", InputSpec: "831 分镜表 + 资产库", ActionDetail: "绑定角色/场景参考图批量生成全部首帧，优先剔除多指/换脸废片", OutputSpec: "过审首帧素材集", QualityGate: "100% 首帧人物和场景色调统一", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "批量图生视频参数锁定", Role: "AI 视频操作员", InputSpec: "过审首帧 + 动态提示词", ActionDetail: "统一 9:16 分辨率、帧率与运动幅度参数，批量提交视频生成队列", OutputSpec: "初版批量视频片段", QualityGate: "队列零漏镜、参数版本完全一致", RecommendedModel: "seedance-2.0"},
				{StepNo: 4, Title: "四维质检打标（人/物/镜/净）", Role: "视频质检 QC", InputSpec: "初版视频片段", ActionDetail: "逐镜核查人脸稳定度、手部道具物理、运镜方向与画面纯净度，标记 PASS/FAIL", OutputSpec: "QC 质检报告与返工清单", QualityGate: "一次通过率 >= 80%，FAIL 镜号必须标明原因", RecommendedModel: "manual-qc-checklist"},
				{StepNo: 5, Title: "FAIL 镜头定向重绘回填", Role: "AI 视频操作员", InputSpec: "QC 返工清单", ActionDetail: "对 FAIL 镜号收紧提示词/补齐尾帧约束后重绘，复检通过后归档交付剪辑", OutputSpec: "全镜 PASS 交付包", QualityGate: "全片 100% 镜头通过四维质检", RecommendedModel: "seedance-2.0"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s4_script", Kind: "script", Title: "1. 场次剧本输入", Prompt: "粘贴当前场次剧本（建议 300-800 字）。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 80, Status: "idle"},
				{ID: "s4_sb", Kind: "storyboard", Title: "2. 831 分镜 7.2 拆解表", Prompt: "严格按 831-7.2 规则输出全景/中景/特写三景别递进分镜表与首帧/动态提示词。", SelectedModel: "deepseek-r1", OutputModel: "", Storyboard: &StoryboardSpec{CameraMotion: "推镜头", ShotSize: "全景", DurationSec: 4, AspectRatio: "9:16"}, X: 360, Y: 80, Status: "idle"},
				{ID: "s4_img", Kind: "image", Title: "3. 首帧批量定妆抽卡", Prompt: "承接 831 分镜首帧提示词，执行一致性首帧批量出图与预审。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 720, Y: 80, Status: "idle"},
				{ID: "s4_vid", Kind: "video", Title: "4. 批量生视频与四维质检交付", Prompt: "以过审首帧驱动图生视频，执行人脸/肢体/运镜/纯净度四维质检。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 5, MIMEType: "video/mp4", Format: "mp4"}, X: 1080, Y: 80, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e4_1", FromID: "s4_script", ToID: "s4_sb", Label: "831规则拆解"},
				{ID: "e4_2", FromID: "s4_sb", ToID: "s4_img", Label: "首帧提示词"},
				{ID: "e4_3", FromID: "s4_img", ToID: "s4_vid", Label: "过审首帧直出视频"},
			},
			Tags:         []string{"831分镜", "7.2版", "批量生视频", "质检SOP", "分镜剧本"},
			Version:      "7.2.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(3 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(9 * 24 * time.Hour),
		},

		// 5. 高点击率短剧封面与黄金前三秒首帧制作方法规范
		{
			ID:       "seed-sop-ctr-cover-first3s",
			Name:     "高点击率短剧封面与黄金前三秒首帧制作方法规范",
			Slug:     "high-ctr-cover-and-golden-3s-sop",
			Kind:     KindWorkflowSOP,
			Category: "视频生图工作流",
			Purpose:  "系统化解决短剧与漫剧「有内容没人点、前3秒划走率高」问题，规范高 CTR 封面构图公式、强对比情绪主视觉与黄金前三秒开篇强钩子首帧制作标准。",
			UsageGuide: `### 高点击率封面 3 大视觉公式
1. **双人强对峙构图**：左弱右强或前景特写+背景悬念人物，眼神直接看向镜头或对方形成张力。
2. **高对比情绪光影**：冷暖撞色（如琥珀暖光 vs 暗夜冷青），人物面部提亮 + 背景压暗 30% 突出主体。
3. **标题留白安全区**：顶部或下方预留 25% 干净负空间用于放置大号高对比剧名与爆点副标。

### 黄金前三秒开篇首帧规范
- 第 0.1 秒即进入动作最高点或反差特写（如巴掌悬空、婚书撕裂、刀锋逼近），禁止空镜慢摇超过 0.5 秒！`,
			PromptTemplate: `High-CTR vertical 3:4 & 9:16 drama poster key visual, extreme emotional tension close-up, dramatic warm-vs-cool cinema lighting, razor-sharp focus on protagonist's expressive eyes, clean negative space at lower third for bold typography, 8K film grain.`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "核心卖点与视觉冲突提炼", Role: "投放编导", InputSpec: "整剧简介+目标受众", ActionDetail: "提炼 1 句 8 字以内核心钩子与最具反差的视觉名场面", OutputSpec: "封面与前3秒创意简报", QualityGate: "1秒内能看懂人物关系与冲突类型", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "A/B 双方向封面主视觉出图", Role: "视觉设计", InputSpec: "角色定妆+创意简报", ActionDetail: "分别产出「情绪特写版」与「双人对峙版」两套高对比封面底图", OutputSpec: "3:4 / 9:16 双版本封面图", QualityGate: "缩略图 200px 宽度下主体依然清晰", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "标题安全区与移动端小图验收", Role: "视觉设计", InputSpec: "封面底图", ActionDetail: "检查上下留白区、对比度与平台角标避让，确认文字不压人脸", OutputSpec: "定稿投放封面", QualityGate: "小图可读性与色彩饱和度达标", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 4, Title: "黄金前三秒开篇首帧设计", Role: "分镜画师", InputSpec: "第1集前3秒动作", ActionDetail: "定格冲突最高点画面作为开篇首帧，与封面保持强视觉呼应", OutputSpec: "黄金第1帧 9:16 关键帧", QualityGate: "0.1秒抓眼球、与封面零割裂感", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 5, Title: "前3秒强动势钩子视频渲染", Role: "AI 视频师", InputSpec: "黄金第1帧+急推运镜", ActionDetail: "生成 3 秒强情绪冲击开篇镜头，配合重击音效抓留存", OutputSpec: "前3秒钩子视频片段", QualityGate: "开篇无卡顿、前3秒留存预期 >= 65%", RecommendedModel: "seedance-2.0"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s5_brief", Kind: "script", Title: "1. 卖点钩子与视觉冲突简报", Prompt: "输入剧名、核心逆袭/反转冲突及目标投放平台。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 100, Status: "idle"},
				{ID: "s5_cover", Kind: "image", Title: "2. 高 CTR 封面主视觉（A/B版）", Prompt: "电影级双人强对峙竖屏海报，冷暖撞色光影，预留底部25%大字标题负空间。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1440, MIMEType: "image/png", Format: "png"}, X: 360, Y: 0, Status: "idle"},
				{ID: "s5_first3s_img", Kind: "image", Title: "3. 黄金前三秒开篇冲突首帧", Prompt: "与封面统一角色光影，定格第1集最激烈反差瞬间近景特写。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 360, Y: 220, Status: "idle"},
				{ID: "s5_first3s_vid", Kind: "video", Title: "4. 黄金前三秒强钩子镜头", Prompt: "急推镜头+人物眼神骤变与爆发动作，3秒内建立极致悬念。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 3, MIMEType: "video/mp4", Format: "mp4"}, X: 740, Y: 220, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e5_1", FromID: "s5_brief", ToID: "s5_cover", Label: "封面视觉方向"},
				{ID: "e5_2", FromID: "s5_brief", ToID: "s5_first3s_img", Label: "前3秒冲突设定"},
				{ID: "e5_3", FromID: "s5_first3s_img", ToID: "s5_first3s_vid", Label: "开篇首帧直出"},
			},
			Tags:         []string{"高点击率封面", "黄金前三秒", "CTR", "投放素材", "SOP"},
			Version:      "1.3.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(4 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(7 * 24 * time.Hour),
		},

		// 6. 多情绪对白 TTS 克隆与 BGM 情绪卡点配乐 Skill
		{
			ID:       "seed-skill-tts-bgm-sync",
			Name:     "多情绪对白 TTS 克隆与 BGM 情绪卡点配乐 Skill",
			Slug:     "multi-emotion-tts-bgm-sync-skill",
			Kind:     KindSkill,
			Category: "通用工具",
			Purpose:  "将平面文字剧本转化为带情绪强度、气口停顿与环境音标注的多角色 TTS 克隆配音脚本，并自动规划 BGM 情绪进出点与重拍卡点时间轴。",
			UsageGuide: `### 适用场景
- AI 短剧、漫剧、有声小说视频化项目的配音与配乐提效。
- 解决 AI 配音「像念稿、无呼吸停顿、音乐盖过人声」三大顽疾。

### 使用方法
1. 一键导入画布，在「剧本情绪标注节点」粘贴对白正文。
2. 系统输出带 [愤怒/强气口/停顿0.4s] 标记的分角色配音表与 BGM 曲线建议。
3. 在 TTS 克隆节点选用角色参考音色生成分轨人声，同步生成对应情绪 BGM，控制人声 -14 LUFS、BGM 闪避至 -26 LUFS。`,
			PromptTemplate: `请将以下对白拆解为多情绪 TTS 与 BGM 卡点制作脚本：
每句输出：[角色名] | [情绪标签: 压抑/爆发/哽咽/讽刺/温柔] | [语速倍率 0.85-1.25] | [停顿与呼吸标记] | [对白文本] | [BGM 情绪节点与重击卡点提示]。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "台词情绪与气口停顿标注", Role: "配音导演", InputSpec: "分集对白剧本", ActionDetail: "标注每句对白的情绪起伏、重音词、哽咽/冷笑气口及句间停顿毫秒数", OutputSpec: "情绪标注配音脚本", QualityGate: "无平铺直叙长句，情绪转折点清晰", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "角色音色克隆与分轨 TTS 合成", Role: "音频师", InputSpec: "10秒角色干声样本+标注脚本", ActionDetail: "按角色分轨合成多情绪 WAV 干声，单句过平则调整语速与情绪强度重抽", OutputSpec: "分角色无损 WAV 干声", QualityGate: "无机械电音、咬字准确、情绪贴脸", RecommendedModel: "cosyvoice-v2"},
				{StepNo: 3, Title: "情绪 BGM 生成与高潮卡点设计", Role: "配乐师", InputSpec: "情绪曲线与反转时间点", ActionDetail: "匹配悬疑铺垫/反转骤停/高潮燃曲三段式配乐，在反转前 0.3s 做静音抽空", OutputSpec: "情绪 BGM 与音效素材", QualityGate: "鼓点与情绪反转画面精确对齐", RecommendedModel: "suno-v4"},
				{StepNo: 4, Title: "响度平衡与声画同步核验", Role: "混音后期", InputSpec: "人声分轨+BGM+粗剪画面", ActionDetail: "执行人声优先闪避压缩（人声 -14 LUFS / BGM -26 LUFS）并核验口型对齐", OutputSpec: "成片混音母带", QualityGate: "手机外放人声通透不刺耳、无破音", RecommendedModel: "ffmpeg-loudnorm"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s6_script", Kind: "script", Title: "1. 台词情绪与气口标注脚本", Prompt: "为对白标注角色、情绪强度、语速、气口停顿及 BGM 进出点。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 100, Status: "idle"},
				{ID: "s6_tts", Kind: "audio", Title: "2A. 多角色音色克隆 TTS 配音", Prompt: "按情绪与气口标注生成高表现力角色对白分轨 WAV。", SelectedModel: "cosyvoice-v2", OutputModel: "", MediaMeta: &MediaMeta{DurationSec: 45, MIMEType: "audio/wav", Format: "wav"}, X: 380, Y: 0, Status: "idle"},
				{ID: "s6_bgm", Kind: "audio", Title: "2B. 情绪 BGM 与卡点音效", Prompt: "生成悬疑铺垫转高潮爆发配乐，预留反转骤停留白与重击低音。", SelectedModel: "suno-v4", OutputModel: "", MediaMeta: &MediaMeta{DurationSec: 60, MIMEType: "audio/wav", Format: "wav"}, X: 380, Y: 200, Status: "idle"},
				{ID: "s6_preview", Kind: "video", Title: "3. 声画卡点混音预览", Prompt: "汇总人声分轨与情绪 BGM 匹配画面节奏输出预览成片。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 45, MIMEType: "video/mp4", Format: "mp4"}, X: 760, Y: 100, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e6_1", FromID: "s6_script", ToID: "s6_tts", Label: "情绪对白指令"},
				{ID: "e6_2", FromID: "s6_script", ToID: "s6_bgm", Label: "情绪节奏曲线"},
				{ID: "e6_3", FromID: "s6_tts", ToID: "s6_preview", Label: "人声分轨"},
				{ID: "e6_4", FromID: "s6_bgm", ToID: "s6_preview", Label: "BGM 卡点轨"},
			},
			Tags:         []string{"TTS克隆", "多情绪配音", "BGM卡点", "音频后期", "Skill"},
			Version:      "1.2.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(5 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(6 * 24 * time.Hour),
		},

		// 7. 长剧集自由分集与海外双语字幕校对规范 (SOP)
		{
			ID:       "seed-sop-episode-split-bilingual",
			Name:     "长剧集自由分集与海外双语字幕校对规范 (SOP)",
			Slug:     "long-series-episode-split-bilingual-srt-sop",
			Kind:     KindWorkflowSOP,
			Category: "剪辑成片SOP",
			Purpose:  "规范长篇剧本/成片的自由分集悬念切点设计，以及出海多语种（中英/中泰/中日/中西）双语字幕的术语统一、行长限制、时间轴精度与平台安全区校对标准。",
			UsageGuide: `### 自由分集切点黄金标准
- **单集区间**：严格控制在 60-110 秒之间（付费卡点集可拉长至 120 秒）。
- **卡点位置**：必须在「身份即将揭穿 / 危机爆发瞬间 / 核心反转前 1 秒」切集，严禁在和平转场后切集。

### 海外双语字幕硬性校对标准
- **单行字数**：中文 <= 16 字，英文 <= 42 字符（最多两行，禁止三行遮挡画面）。
- **术语词典**：人名、地名、家族/门派称谓全剧 100% 统一，禁止同一角色上下集译名不同。
- **时间轴误差**：入点/出点与语音波形误差 <= 80ms，单条字幕停留 >= 1.0 秒以便阅读。`,
			PromptTemplate: `请对以下长剧集脚本执行【自由分集切点规划 + 海外双语术语表抽取】：
1. 标出每一集的起止句、时长预估与结尾悬念卡点类型（危机/反转/身份揭晓）。
2. 输出全剧专有名词双语对照词典（人名/头衔/地名/专属梗）与精简口语化双语字幕文本。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "长剧集自由分集与卡点标注", Role: "后期总编", InputSpec: "完整长剧剧本/粗剪全片", ActionDetail: "按 60-110 秒节奏切分集数，确保每集末尾精准截断在情绪悬念最高点", OutputSpec: "分集切点时间码表", QualityGate: "每集均具备独立钩子与付费转化张力", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "全剧专有名词术语库锁定", Role: "译审组长", InputSpec: "全剧人物/地点清单", ActionDetail: "统一角色译名、称谓敬语与文化意象译法，生成全剧冻结术语表", OutputSpec: "双语术语冻结词典 CSV/JSON", QualityGate: "全剧 100% 专有名词无二义性", RecommendedModel: "deepseek-r1"},
				{StepNo: 3, Title: "口语化翻译与单行字数精简", Role: "海外译员", InputSpec: "原字幕 + 术语词典", ActionDetail: "意译为符合目标市场习惯的精炼口语，严格控制英文 <= 42 字符/行、中文 <= 16 字/行", OutputSpec: "双语精校 SRT 初稿", QualityGate: "无生硬机翻味、无超行折行溢出", RecommendedModel: "deepseek-r1"},
				{StepNo: 4, Title: "语音波形时间轴毫秒级对齐", Role: "字幕后期", InputSpec: "精校 SRT + 混音音轨", ActionDetail: "对照人声波形微调入出点，切镜处提前 2 帧收字避免跨镜残留", OutputSpec: "时间轴精对齐双语 SRT", QualityGate: "音画偏差 <= 80ms、单条驻留 >= 1.0s", RecommendedModel: "whisper-align"},
				{StepNo: 5, Title: "安全区压制与成片抽检交付", Role: "终审 QC", InputSpec: "双语成片样片", ActionDetail: "叠加 TikTok/ReelShort UI 遮罩检验双语字幕位置与描边可读性", OutputSpec: "全剧可上架多语种交付母版", QualityGate: "亮/暗背景下字幕清晰可读、零错别字", RecommendedModel: "ffmpeg-sub-burn"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s7_split", Kind: "script", Title: "1. 长剧自由分集切点大纲", Prompt: "按 60-110 秒及末尾悬念卡点原则拆分剧集清单与付费卡点集。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 80, Status: "idle"},
				{ID: "s7_bilingual", Kind: "script", Title: "2. 术语冻结与双语 SRT 校对", Prompt: "抽取全剧专有名词术语表并输出符合单行字数限制的中英双语字幕。", SelectedModel: "deepseek-r1", OutputModel: "", X: 380, Y: 80, Status: "idle"},
				{ID: "s7_sync", Kind: "audio", Title: "3. 语音波形时间轴对齐核验", Prompt: "对齐双语字幕与配音音轨，确保入出点误差 <= 80ms。", SelectedModel: "cosyvoice-v2", OutputModel: "", MediaMeta: &MediaMeta{DurationSec: 90, MIMEType: "audio/wav", Format: "wav"}, X: 760, Y: 80, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e7_1", FromID: "s7_split", ToID: "s7_bilingual", Label: "分集台词文本"},
				{ID: "e7_2", FromID: "s7_bilingual", ToID: "s7_sync", Label: "精校双语 SRT"},
			},
			Tags:         []string{"自由分集", "双语字幕", "SRT校对", "出海剪辑", "SOP"},
			Version:      "1.5.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(6 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(8 * 24 * time.Hour),
		},

		// 8. 无限画布多人协作角色-场景-分镜流水线模板 Skill
		{
			ID:       "seed-skill-collab-pipeline-template",
			Name:     "无限画布多人协作角色-场景-分镜流水线模板 Skill",
			Slug:     "infinite-canvas-team-collab-pipeline",
			Kind:     KindSkill,
			Category: "视频生图工作流",
			Purpose:  "面向 3-8 人短剧/漫剧协作团队，一键在花花画布铺设「总控剧本 -> 并行角色库 + 场景库 -> 汇聚分镜 -> 关键帧 -> 视频/音频双线并行交付」标准 DAG 协作流水线。",
			UsageGuide: `### 多人协作分工规范
- **导演/编剧（Owner）**：维护「1. 总控剧本节点」并锁定审批后的分镜表。
- **角色美术（Editor A）**：认领并锁定「2A. 角色一致性资产库」节点。
- **场景美术（Editor B）**：认领并锁定「2B. 核心场景光影库」节点。
- **分镜与视频组（Editor C）**：等 2A/2B 节点状态变为 Ready 后，一键拉起分镜与视频成片节点。
- **音频后期（Editor D）**：并行制作配音与配乐节点，最后统一合流交付！

### 使用方法
1. 房主点击「一键导入花花画布」，系统自动按防重叠坐标落位全套 6 节点协作拓扑。
2. 通过房间邀请码分配 Editor/Commenter 角色，修改节点前先点击加锁防冲突。`,
			PromptTemplate: `【花花画布团队协作流水线协议】
1. 上游资产未通过批注确认前，下游节点保持 idle 状态。
2. 严禁混用 selectedModel（选用模型）与 outputModel（产出模型），所有关键帧必须开启媒体信息透明核验。
3. 每次里程碑定稿前在画布右上角保存历史快照，支持任意节点一键回滚。`,
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "总控剧本建房与邀请码分发", Role: "导演(Owner)", InputSpec: "定稿场次剧本", ActionDetail: "导入本协作流水线模板并生成 Editor/Commenter 邀请码邀请成员入房", OutputSpec: "在线协作画布房间", QualityGate: "全员角色权限配置准确、节点坐标无重叠", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "角色库与场景库双线并行搭建", Role: "角色美术+场景美术", InputSpec: "总控剧本节点", ActionDetail: "两位美术分别锁定 2A 角色节点与 2B 场景节点并行出图定妆", OutputSpec: "冻结角色与场景资产", QualityGate: "色温光影体系一致、导演批注通过", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 3, Title: "资产合流分镜与关键帧制作", Role: "分镜师", InputSpec: "角色资产+场景资产", ActionDetail: "在分镜节点关联角色与场景产出统一光影的关键帧序列", OutputSpec: "过审关键帧与分镜表", QualityGate: "连贯性零跳轴、景别节奏完整", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 4, Title: "视频渲染与配音配乐双轨冲刺", Role: "视频师+音频师", InputSpec: "关键帧+台词脚本", ActionDetail: "视频节点批量渲染成片，同时音频节点并行完成 TTS 与 BGM 制作", OutputSpec: "画面视频轨+混音音频轨", QualityGate: "视频无畸变、音频响度合规", RecommendedModel: "seedance-2.0"},
				{StepNo: 5, Title: "画布快照归档与成片交付", Role: "制片/导演", InputSpec: "全部 Ready 节点", ActionDetail: "保存里程碑历史快照并导出画布工程包与剪辑成片交付包", OutputSpec: "完整工程快照+交付包", QualityGate: "全节点状态 Ready、批注 100% 已解决", RecommendedModel: "yingce-collab-hub"},
			},
			CanvasNodes: []CanvasTemplateNode{
				{ID: "s8_master_script", Kind: "script", Title: "1. 总控剧本与分工说明（导演）", Prompt: "输入本集总控剧本、美术基调与各岗位截止时间。", SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 140, Status: "idle"},
				{ID: "s8_char_pool", Kind: "character", Title: "2A. 角色一致性资产库（角色美术）", Prompt: "并行锁定全剧主角与配角三视图定妆资产。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}, X: 360, Y: 0, Status: "idle"},
				{ID: "s8_scene_pool", Kind: "scene", Title: "2B. 核心场景光影库（场景美术）", Prompt: "并行建立主场景白天/夜晚/雨雪光影基准参考图。", SelectedModel: "flux-pro-1.1", OutputModel: "", MediaMeta: &MediaMeta{Width: 1920, Height: 1080, MIMEType: "image/png", Format: "png"}, X: 360, Y: 280, Status: "idle"},
				{ID: "s8_storyboard", Kind: "storyboard", Title: "3. 资产合流分镜总表（分镜师）", Prompt: "汇合角色与场景资产，编排连续分镜运镜与关键帧构图。", SelectedModel: "deepseek-r1", OutputModel: "", Storyboard: &StoryboardSpec{CameraMotion: "跟拍", ShotSize: "中景", DurationSec: 5, AspectRatio: "9:16"}, X: 740, Y: 140, Status: "idle"},
				{ID: "s8_video_out", Kind: "video", Title: "4A. 批量视频成片渲染（视频师）", Prompt: "承接过审分镜与关键帧，执行高一致性批量出片。", SelectedModel: "seedance-2.0", OutputModel: "", MediaMeta: &MediaMeta{Width: 1080, Height: 1920, DurationSec: 10, MIMEType: "video/mp4", Format: "mp4"}, X: 1120, Y: 40, Status: "idle"},
				{ID: "s8_audio_out", Kind: "audio", Title: "4B. 配音与情绪配乐轨（音频师）", Prompt: "承接总控剧本台词与分镜时长，并行产出角色配音与配乐。", SelectedModel: "cosyvoice-v2", OutputModel: "", MediaMeta: &MediaMeta{DurationSec: 60, MIMEType: "audio/wav", Format: "wav"}, X: 1120, Y: 240, Status: "idle"},
			},
			CanvasEdges: []CanvasTemplateEdge{
				{ID: "e8_1", FromID: "s8_master_script", ToID: "s8_char_pool", Label: "人物设定分发"},
				{ID: "e8_2", FromID: "s8_master_script", ToID: "s8_scene_pool", Label: "场景设定分发"},
				{ID: "e8_3", FromID: "s8_char_pool", ToID: "s8_storyboard", Label: "角色资产合流"},
				{ID: "e8_4", FromID: "s8_scene_pool", ToID: "s8_storyboard", Label: "场景资产合流"},
				{ID: "e8_5", FromID: "s8_storyboard", ToID: "s8_video_out", Label: "分镜直出视频"},
				{ID: "e8_6", FromID: "s8_storyboard", ToID: "s8_audio_out", Label: "时长与情绪同步"},
			},
			Tags:         []string{"多人协作", "无限画布", "DAG流水线", "团队模板", "花花画布"},
			Version:      "2.0.0",
			AuthorID:     "system-huahua",
			AuthorName:   "花花官方教研团队",
			Visibility:   VisibilityPublic,
			BuiltIn:      true,
			Downloads:    0,
			ImportsCount: 0,
			Likes:        0,
			CreatedAt:    baseTime.Add(7 * 24 * time.Hour),
			UpdatedAt:    baseTime.Add(10 * 24 * time.Hour),
		},
	}

	for _, item := range seeds {
		s.skills[item.ID] = item
	}
}

// =============================================================================
// Internal Helpers
// =============================================================================

func cloneSkillItem(in *SkillItem) *SkillItem {
	if in == nil {
		return nil
	}
	cp := *in
	cp.SOPSteps = cloneSOPSteps(in.SOPSteps)
	cp.CanvasNodes = cloneTemplateNodes(in.CanvasNodes)
	cp.CanvasEdges = cloneTemplateEdges(in.CanvasEdges)
	cp.Tags = cloneStrings(in.Tags)
	return &cp
}

func cloneSOPSteps(in []SOPStep) []SOPStep {
	if len(in) == 0 {
		return nil
	}
	out := make([]SOPStep, len(in))
	copy(out, in)
	return out
}

func cloneTemplateNodes(in []CanvasTemplateNode) []CanvasTemplateNode {
	if len(in) == 0 {
		return nil
	}
	out := make([]CanvasTemplateNode, len(in))
	for i, n := range in {
		cp := n
		if n.MediaMeta != nil {
			m := *n.MediaMeta
			cp.MediaMeta = &m
		}
		if n.Storyboard != nil {
			sb := *n.Storyboard
			cp.Storyboard = &sb
		}
		out[i] = cp
	}
	return out
}

func cloneTemplateEdges(in []CanvasTemplateEdge) []CanvasTemplateEdge {
	if len(in) == 0 {
		return nil
	}
	out := make([]CanvasTemplateEdge, len(in))
	copy(out, in)
	return out
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func hasTagFold(tags []string, wantLower string) bool {
	for _, t := range tags {
		if strings.ToLower(strings.TrimSpace(t)) == wantLower {
			return true
		}
	}
	return false
}

func matchesQuery(item *SkillItem, qLower string) bool {
	if strings.Contains(strings.ToLower(item.Name), qLower) ||
		strings.Contains(strings.ToLower(item.Purpose), qLower) ||
		strings.Contains(strings.ToLower(item.UsageGuide), qLower) ||
		strings.Contains(strings.ToLower(item.Category), qLower) ||
		strings.Contains(strings.ToLower(item.AuthorName), qLower) ||
		strings.Contains(strings.ToLower(item.Slug), qLower) {
		return true
	}
	for _, t := range item.Tags {
		if strings.Contains(strings.ToLower(t), qLower) {
			return true
		}
	}
	return false
}

func generateSlug(name, suffix string) string {
	base := sanitizeSlug(name)
	if base == "" {
		base = "skill"
	}
	if suffix != "" {
		return base + "-" + suffix
	}
	return base
}

func sanitizeSlug(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func randHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultString(val, fallback string) string {
	if t := strings.TrimSpace(val); t != "" {
		return t
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func countLeadingSpaces(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			n++
		} else if s[i] == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func unquoteYAML(s string) string {
	t := strings.TrimSpace(s)
	if len(t) >= 2 {
		if (t[0] == '"' && t[len(t)-1] == '"') || (t[0] == '\'' && t[len(t)-1] == '\'') {
			if t[0] == '"' {
				if uq, err := strconv.Unquote(t); err == nil {
					return uq
				}
			}
			return strings.ReplaceAll(t[1:len(t)-1], "''", "'")
		}
	}
	return t
}

func yamlQuote(s string) string {
	escaped := strings.ReplaceAll(s, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
	escaped = strings.ReplaceAll(escaped, "\r", "")
	escaped = strings.ReplaceAll(escaped, "\n", "\\n")
	return `"` + escaped + `"`
}

func escapeMDCell(s string) string {
	out := strings.ReplaceAll(s, "\r", "")
	out = strings.ReplaceAll(out, "\n", "<br>")
	out = strings.ReplaceAll(out, "|", "\\|")
	return strings.TrimSpace(out)
}

func stripMarkdownCodeFence(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return t
	}
	lines := strings.Split(t, "\n")
	if len(lines) < 2 {
		return t
	}
	end := len(lines) - 1
	for end > 0 && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	if strings.HasPrefix(strings.TrimSpace(lines[end]), "```") {
		return strings.TrimSpace(strings.Join(lines[1:end], "\n"))
	}
	return strings.TrimSpace(strings.Join(lines[1:], "\n"))
}

func splitMarkdownRow(row string) []string {
	inner := strings.TrimSpace(row)
	inner = strings.TrimPrefix(inner, "|")
	inner = strings.TrimSuffix(inner, "|")
	parts := strings.Split(inner, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(strings.ReplaceAll(parts[i], "<br>", "\n"))
	}
	return parts
}

func isMarkdownTableSeparator(cols []string) bool {
	if len(cols) == 0 {
		return false
	}
	for _, c := range cols {
		trimmed := strings.Trim(strings.TrimSpace(c), ":-")
		if trimmed != "" {
			return false
		}
	}
	return true
}
