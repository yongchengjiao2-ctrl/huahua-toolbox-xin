package assethub

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const assetStoreSchemaVersion = 1

type persistedAssetStore struct {
	SchemaVersion int                          `json:"schemaVersion"`
	Initialized   bool                         `json:"initialized"`
	LocalVaultDir string                       `json:"localVaultDir,omitempty"`
	UpdatedAt     time.Time                    `json:"updatedAt"`
	Assets        []*MediaAsset                `json:"assets"`
	LikesByAsset  map[string]map[string]bool   `json:"likesByAsset,omitempty"`
	SavedByAsset  map[string]map[string]string `json:"savedByAsset,omitempty"` // assetId -> userId -> local folder path
	// CountsReset 已清掉旧版本内置素材的虚构计数
	CountsReset bool `json:"countsReset,omitempty"`
}

// Service manages the shared & local Image/Voice Asset Hub, real media storage,
// local vault export, Yingce local asset synchronization, and live Canvas node bridging.
type Service struct {
	mu                 sync.RWMutex
	dataDir            string
	storagePath        string
	mediaRootDir       string
	localVaultDir      string
	yingceAssetsDirs   []string
	assets             map[string]*MediaAsset
	likesByAsset       map[string]map[string]bool
	countsReset        bool
	savedByAsset       map[string]map[string]string
	initialized        bool
	onImportToRoom     OnImportToRoomFunc
	localMediaResolver LocalMediaResolverFunc
	now                func() time.Time
}

// NewService creates and initializes the Media Asset Hub service under <dataDir>/assethub/.
func NewService(dataDir string) (*Service, error) {
	s := &Service{
		dataDir:      strings.TrimSpace(dataDir),
		assets:       make(map[string]*MediaAsset),
		likesByAsset: make(map[string]map[string]bool),
		savedByAsset: make(map[string]map[string]string),
		now:          time.Now,
	}

	if s.dataDir != "" {
		baseDir := filepath.Join(s.dataDir, "assethub")
		mediaDir := filepath.Join(baseDir, "media")
		if err := os.MkdirAll(mediaDir, 0o755); err != nil {
			return nil, fmt.Errorf("create assethub media dir: %w", err)
		}
		s.storagePath = filepath.Join(baseDir, "assets_store.json")
		s.mediaRootDir = mediaDir
		s.localVaultDir = filepath.Join(s.dataDir, "local-assets")
		if err := s.loadFromDisk(); err != nil {
			return nil, err
		}
	}

	if !s.initialized {
		if err := s.seedBuiltInAssetsLocked(); err != nil {
			return nil, fmt.Errorf("seed built-in media assets: %w", err)
		}
		s.initialized = true
		if err := s.persistLocked(); err != nil {
			return nil, fmt.Errorf("persist seeded assethub store: %w", err)
		}
	}
	s.resetLegacySeedCounts()

	return s, nil
}

// SetOnImportToRoom registers the callback bridging Asset Hub nodes into live Collab Canvas rooms.
func (s *Service) SetOnImportToRoom(fn OnImportToRoomFunc) {
	s.mu.Lock()
	s.onImportToRoom = fn
	s.mu.Unlock()
}

// SetLocalMediaResolver registers a resolver used when saving canvas-generated media back into Asset Hub.
func (s *Service) SetLocalMediaResolver(fn LocalMediaResolverFunc) {
	s.mu.Lock()
	s.localMediaResolver = fn
	s.mu.Unlock()
}

// SetYingceAssetsDirs overrides target YingceCanvas\data\huahua-assets directories (for config & tests).
func (s *Service) SetYingceAssetsDirs(dirs []string) {
	s.mu.Lock()
	var clean []string
	for _, d := range dirs {
		if t := strings.TrimSpace(d); t != "" {
			clean = append(clean, t)
		}
	}
	s.yingceAssetsDirs = clean
	s.mu.Unlock()
}

// =============================================================================
// Query & Read Operations
// =============================================================================

func (s *Service) canViewAssetLocked(item *MediaAsset, actor Actor) bool {
	if item == nil {
		return false
	}
	if item.Visibility != VisibilityLocal {
		return true
	}
	if actor.IsAdmin() {
		return true
	}
	if actor.UserID != "" && item.AuthorID != "" && strings.EqualFold(actor.UserID, item.AuthorID) {
		return true
	}
	// In local single-user mode where both author & viewer are default local-admin
	if item.AuthorID == "local-admin" && (actor.UserID == "" || actor.UserID == "local-admin") {
		return true
	}
	return false
}

func (s *Service) canMutateAssetLocked(item *MediaAsset, actor Actor) bool {
	if item == nil {
		return false
	}
	if actor.IsAdmin() {
		return true
	}
	if actor.UserID != "" && item.AuthorID != "" && strings.EqualFold(actor.UserID, item.AuthorID) {
		return true
	}
	return false
}

func (s *Service) effectiveUserKey(actor Actor) string {
	if uid := strings.TrimSpace(actor.UserID); uid != "" {
		return uid
	}
	return "local-admin"
}

func (s *Service) decorateAssetForActorLocked(item *MediaAsset, actor Actor) *MediaAsset {
	cp := cloneMediaAsset(item)
	ukey := s.effectiveUserKey(actor)
	if likes, ok := s.likesByAsset[cp.ID]; ok && likes[ukey] {
		cp.LikedByMe = true
	}
	if saved, ok := s.savedByAsset[cp.ID]; ok {
		if path := strings.TrimSpace(saved[ukey]); path != "" {
			cp.LocalSaved = true
			cp.LocalVaultPath = path
		}
	}
	return cp
}

// ListAssets returns visible Image & Voice assets filtered by kind, category, scope, tag, query, and sort.
func (s *Service) ListAssets(actor Actor, filter ListFilter) []MediaAsset {
	s.mu.RLock()
	defer s.mu.RUnlock()

	kindF := strings.ToLower(strings.TrimSpace(filter.Kind))
	catF := strings.TrimSpace(filter.Category)
	qF := strings.ToLower(strings.TrimSpace(filter.Query))
	tagF := strings.ToLower(strings.TrimSpace(filter.Tag))
	visF := strings.ToLower(strings.TrimSpace(filter.Visibility))
	scopeF := strings.ToLower(strings.TrimSpace(filter.Scope))
	authorF := strings.TrimSpace(filter.AuthorID)
	sortBy := strings.ToLower(strings.TrimSpace(filter.Sort))
	ukey := s.effectiveUserKey(actor)

	out := make([]MediaAsset, 0, len(s.assets))
	for _, item := range s.assets {
		if !s.canViewAssetLocked(item, actor) {
			continue
		}
		if kindF != "" && strings.ToLower(item.Kind) != kindF {
			continue
		}
		if catF != "" && !strings.EqualFold(item.Category, catF) {
			continue
		}
		if authorF != "" && !strings.EqualFold(item.AuthorID, authorF) {
			continue
		}
		if visF != "" && strings.ToLower(item.Visibility) != visF {
			continue
		}
		isSavedLocally := false
		if savedMap, ok := s.savedByAsset[item.ID]; ok && strings.TrimSpace(savedMap[ukey]) != "" {
			isSavedLocally = true
		}
		switch scopeF {
		case "shared":
			if item.Visibility == VisibilityLocal {
				continue
			}
		case "local":
			if item.Visibility != VisibilityLocal && !isSavedLocally {
				continue
			}
		}
		if tagF != "" && !hasTagFold(item.Tags, tagF) {
			continue
		}
		if qF != "" && !matchesAssetQuery(item, qF) {
			continue
		}
		out = append(out, *s.decorateAssetForActorLocked(item, actor))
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

// GetAsset returns a single MediaAsset by ID if visible to actor.
func (s *Service) GetAsset(actor Actor, id string) (*MediaAsset, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "assetId 不能为空", nil)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.assets[cleanID]
	if !ok {
		return nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的媒体资产不存在", map[string]string{"id": cleanID})
	}
	if !s.canViewAssetLocked(item, actor) {
		return nil, newAssetError(http.StatusForbidden, ErrCodeForbidden, "该资产为作者本地私存，无权访问", map[string]string{"id": cleanID})
	}
	return s.decorateAssetForActorLocked(item, actor), nil
}

// ListCategories returns aggregated counts per category for images and voices.
func (s *Service) ListCategories(actor Actor, kindFilter string) []CategorySummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	kf := strings.ToLower(strings.TrimSpace(kindFilter))
	type catKey struct {
		kind string
		name string
	}
	counts := make(map[catKey]int)
	var ordered []catKey
	addKey := func(k, name string) {
		key := catKey{kind: k, name: name}
		if _, exists := counts[key]; !exists {
			counts[key] = 0
			ordered = append(ordered, key)
		}
	}

	if kf == "" || kf == KindImage {
		for _, c := range DefaultImageCategories {
			addKey(KindImage, c)
		}
	}
	if kf == "" || kf == KindVoice {
		for _, c := range DefaultVoiceCategories {
			addKey(KindVoice, c)
		}
	}

	for _, item := range s.assets {
		if !s.canViewAssetLocked(item, actor) {
			continue
		}
		if kf != "" && item.Kind != kf {
			continue
		}
		cat := strings.TrimSpace(item.Category)
		if cat == "" {
			cat = defaultCategoryForKind(item.Kind)
		}
		key := catKey{kind: item.Kind, name: cat}
		if _, exists := counts[key]; !exists {
			ordered = append(ordered, key)
		}
		counts[key]++
	}

	out := make([]CategorySummary, 0, len(ordered))
	for _, k := range ordered {
		out = append(out, CategorySummary{
			Name:       k.name,
			Kind:       k.kind,
			TotalCount: counts[k],
		})
	}
	return out
}

// ResolveMediaFile verifies access and returns the disk path and metadata for streaming/downloading a file.
func (s *Service) ResolveMediaFile(actor Actor, assetID, fileID string) (string, AssetFile, *MediaAsset, error) {
	aid := strings.TrimSpace(assetID)
	fid := strings.TrimSpace(fileID)
	if aid == "" || strings.ContainsAny(aid, `/\`) || strings.Contains(aid, "..") {
		return "", AssetFile{}, nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "无效的 assetId", nil)
	}
	if fid != "" && (strings.ContainsAny(fid, `/\`) || strings.Contains(fid, "..")) {
		return "", AssetFile{}, nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "无效的 fileId", nil)
	}

	s.mu.RLock()
	item, ok := s.assets[aid]
	if !ok {
		s.mu.RUnlock()
		return "", AssetFile{}, nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的媒体资产不存在", nil)
	}
	if !s.canViewAssetLocked(item, actor) {
		s.mu.RUnlock()
		return "", AssetFile{}, nil, newAssetError(http.StatusForbidden, ErrCodeForbidden, "该资产为作者本地私存，无权访问", nil)
	}
	snapshot := cloneMediaAsset(item)
	mediaRoot := s.mediaRootDir
	s.mu.RUnlock()

	if len(snapshot.Files) == 0 {
		return "", AssetFile{}, nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "该资产不包含媒体文件", nil)
	}

	var chosen *AssetFile
	if fid == "" {
		chosen = &snapshot.Files[0]
		for i := range snapshot.Files {
			if snapshot.Files[i].ID == snapshot.CoverFileID {
				chosen = &snapshot.Files[i]
				break
			}
		}
	} else {
		for i := range snapshot.Files {
			if snapshot.Files[i].ID == fid {
				chosen = &snapshot.Files[i]
				break
			}
		}
	}
	if chosen == nil {
		return "", AssetFile{}, nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的资产文件不存在", nil)
	}

	fullPath := filepath.Join(mediaRoot, snapshot.ID, chosen.StoredName)
	cleanRoot := filepath.Clean(mediaRoot) + string(filepath.Separator)
	cleanFull := filepath.Clean(fullPath)
	if !strings.HasPrefix(cleanFull, cleanRoot) {
		return "", AssetFile{}, nil, newAssetError(http.StatusForbidden, ErrCodeForbidden, "非法媒体路径", nil)
	}
	if _, err := os.Stat(cleanFull); err != nil {
		return "", AssetFile{}, nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "媒体文件未在磁盘找到", nil)
	}
	return cleanFull, *chosen, snapshot, nil
}

// =============================================================================
// Create / Update / Visibility / Delete Operations
// =============================================================================

// CreateAssetFromUploads persists one or more uploaded images or voice audio files as a new MediaAsset.
func (s *Service) CreateAssetFromUploads(actor Actor, input CreateAssetInput, uploads []UploadedMediaFile) (*MediaAsset, error) {
	if !actor.LoggedIn {
		return nil, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再上传资产", nil)
	}
	if len(uploads) == 0 {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请至少上传一个图片或声音文件", nil)
	}
	if len(uploads) > MaxFilesPerAsset {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("单条资产最多支持 %d 个文件", MaxFilesPerAsset), nil)
	}

	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if kind == "" {
		kind = DetectAssetKindByExt(uploads[0].Filename)
	}
	if kind != KindImage && kind != KindVoice && kind != KindVideo {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "资产类型必须为 image（资产图）、voice（声音）或 video（视频）", nil)
	}

	maxSize := int64(MaxImageFileBytes)
	if kind == KindVoice {
		maxSize = int64(MaxVoiceFileBytes)
	} else if kind == KindVideo {
		maxSize = int64(MaxVideoFileBytes)
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		base := filepath.Base(uploads[0].Filename)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	name = truncateRunes(strings.TrimSpace(name), MaxNameRunes)
	if name == "" {
		switch kind {
		case KindImage:
			name = "未命名资产图"
		case KindVideo:
			name = "未命名视频"
		default:
			name = "未命名声音"
		}
	}

	category := truncateRunes(strings.TrimSpace(input.Category), MaxCategoryRunes)
	if category == "" {
		category = defaultCategoryForKind(kind)
	}
	visibility := normalizeVisibility(input.Visibility)
	canvasNodeKind := normalizeCanvasNodeKind(kind, category, input.CanvasNodeKind)
	recommendedModel := strings.TrimSpace(input.RecommendedModel)
	if recommendedModel == "" {
		switch kind {
		case KindImage:
			recommendedModel = "gpt-image-1"
		case KindVideo:
			recommendedModel = ""
		default:
			recommendedModel = "Index-TTS2"
		}
	}

	assetID := "ast_" + kind[:3] + "_" + randHex(8)
	slug := slugify(name)
	now := s.now()

	var assetFiles []AssetFile
	var totalBytes int64
	var primaryWidth, primaryHeight int
	var primaryDuration float64
	var primarySampleRate, primaryChannels int

	assetMediaDir := ""
	if s.mediaRootDir != "" {
		assetMediaDir = filepath.Join(s.mediaRootDir, assetID)
		if err := os.MkdirAll(assetMediaDir, 0o755); err != nil {
			return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("创建资产目录失败: %v", err), nil)
		}
	}

	for idx, up := range uploads {
		if len(up.Data) == 0 {
			continue
		}
		if int64(len(up.Data)) > maxSize {
			if assetMediaDir != "" {
				_ = os.RemoveAll(assetMediaDir)
			}
			return nil, newAssetError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
				fmt.Sprintf("文件 %s 超出大小上限（%d MiB）", up.Filename, maxSize>>20), nil)
		}
		probed, err := probeMediaBytes(kind, up.Filename, up.MIMEType, up.Data, up.DurationSec)
		if err != nil {
			if assetMediaDir != "" {
				_ = os.RemoveAll(assetMediaDir)
			}
			return nil, err
		}

		fid := fmt.Sprintf("f%02d_%s", idx+1, randHex(4))
		ext := strings.ToLower(filepath.Ext(strings.TrimSpace(up.Filename)))
		if ext == "" {
			ext = "." + probed.Format
		}
		storedName := fid + ext
		if assetMediaDir != "" {
			if err := os.WriteFile(filepath.Join(assetMediaDir, storedName), up.Data, 0o644); err != nil {
				_ = os.RemoveAll(assetMediaDir)
				return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("写入资产文件失败: %v", err), nil)
			}
		}

		sum := sha256.Sum256(up.Data)
		safeOrigName := sanitizeFilename(up.Filename, storedName)
		af := AssetFile{
			ID:          fid,
			Filename:    safeOrigName,
			StoredName:  storedName,
			MIMEType:    probed.MIMEType,
			Format:      probed.Format,
			SizeBytes:   int64(len(up.Data)),
			SHA256:      hex.EncodeToString(sum[:]),
			Width:       probed.Width,
			Height:      probed.Height,
			DurationSec: probed.DurationSec,
			SampleRate:  probed.SampleRate,
			Channels:    probed.Channels,
			MediaURL:    fmt.Sprintf("/api/v1/assets/media/%s/%s", assetID, fid),
			RoleLabel:   strings.TrimSpace(up.RoleLabel),
		}
		if idx == 0 {
			primaryWidth = af.Width
			primaryHeight = af.Height
			primaryDuration = af.DurationSec
			primarySampleRate = af.SampleRate
			primaryChannels = af.Channels
		}
		totalBytes += af.SizeBytes
		assetFiles = append(assetFiles, af)
	}

	if len(assetFiles) == 0 {
		if assetMediaDir != "" {
			_ = os.RemoveAll(assetMediaDir)
		}
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "上传文件内容为空", nil)
	}

	aspect := strings.TrimSpace(input.AspectRatio)
	if aspect == "" && kind == KindImage {
		aspect = inferAspectRatio(primaryWidth, primaryHeight)
	}

	var vmeta *VoiceMeta
	if kind == KindVoice {
		if input.VoiceMeta != nil {
			cp := *input.VoiceMeta
			vmeta = &cp
		} else {
			vmeta = &VoiceMeta{}
		}
		if vmeta.DurationSec <= 0 {
			vmeta.DurationSec = primaryDuration
		}
		if vmeta.SampleRate <= 0 {
			vmeta.SampleRate = primarySampleRate
		}
		if vmeta.Channels <= 0 {
			vmeta.Channels = primaryChannels
		}
		if vmeta.Language == "" {
			vmeta.Language = "中文"
		}
	}

	item := &MediaAsset{
		ID:               assetID,
		Slug:             slug,
		Kind:             kind,
		Name:             name,
		Category:         category,
		Description:      truncateRunes(strings.TrimSpace(input.Description), MaxDescRunes),
		Prompt:           truncateRunes(strings.TrimSpace(input.Prompt), MaxPromptRunes),
		RecommendedModel: recommendedModel,
		CanvasNodeKind:   canvasNodeKind,
		AspectRatio:      aspect,
		VoiceMeta:        vmeta,
		Tags:             normalizeTags(input.Tags),
		Visibility:       visibility,
		Source:           normalizeAssetSource(input.Source),
		Files:            assetFiles,
		CoverFileID:      assetFiles[0].ID,
		MediaURL:         assetFiles[0].MediaURL,
		Width:            primaryWidth,
		Height:           primaryHeight,
		DurationSec:      primaryDuration,
		SizeBytes:        totalBytes,
		AuthorID:         s.effectiveUserKey(actor),
		AuthorName:       actor.DisplayName(),
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	s.mu.Lock()
	s.assets[item.ID] = item
	if err := s.persistLocked(); err != nil {
		delete(s.assets, item.ID)
		s.mu.Unlock()
		return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("保存资产库数据失败: %v", err), nil)
	}
	s.mu.Unlock()

	// Automatically write to personal local vault when visibility is local OR caller checked saveLocal.
	if input.SaveLocal || visibility == VisibilityLocal {
		_, _ = s.SaveToLocalVault(actor, item.ID)
	}

	return s.GetAsset(actor, item.ID)
}

// CreateAssetFromCanvas saves a canvas node's existing image/audio (via local resolver or data URI) into Asset Hub.
func (s *Service) CreateAssetFromCanvas(actor Actor, input CreateAssetInput, sourceMediaURL, fallbackFilename string) (*MediaAsset, error) {
	if !actor.LoggedIn {
		return nil, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再将画布内容存入资产库", nil)
	}
	rawURL := strings.TrimSpace(sourceMediaURL)
	if rawURL == "" {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "节点缺少媒体地址 mediaUrl", nil)
	}

	var data []byte
	var filename string
	var mimeType string

	if strings.HasPrefix(rawURL, "data:") {
		comma := strings.IndexByte(rawURL, ',')
		if comma <= 5 {
			return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "无效的 data URI", nil)
		}
		header := rawURL[5:comma]
		payload := rawURL[comma+1:]
		if !strings.Contains(header, ";base64") {
			return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "仅支持 base64 编码的 data URI", nil)
		}
		mimeType = strings.Split(header, ";")[0]
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "base64 解码失败", nil)
		}
		data = decoded
		filename = fallbackFilename
		if filename == "" {
			filename = "canvas_asset" + extFromMIME(mimeType, input.Kind)
		}
	} else if strings.HasPrefix(rawURL, "/api/v1/assets/media/") {
		// Copy from an existing asset file in Asset Hub
		parts := strings.Split(strings.TrimPrefix(strings.Split(rawURL, "?")[0], "/api/v1/assets/media/"), "/")
		if len(parts) >= 2 {
			fp, af, _, err := s.ResolveMediaFile(actor, parts[0], parts[1])
			if err != nil {
				return nil, err
			}
			b, err := os.ReadFile(fp)
			if err != nil {
				return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "读取原媒体文件失败", nil)
			}
			data = b
			filename = af.Filename
			mimeType = af.MIMEType
		}
	} else {
		s.mu.RLock()
		resolver := s.localMediaResolver
		s.mu.RUnlock()
		if resolver != nil {
			if b, fn, mt, ok := resolver(rawURL); ok && len(b) > 0 {
				data = b
				filename = fn
				mimeType = mt
			}
		}
	}

	if len(data) == 0 {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"无法读取该画布节点的本机媒体文件（请先确认该节点已生成图片或音频）", map[string]string{"mediaUrl": rawURL})
	}
	if filename == "" {
		filename = fallbackFilename
	}
	if filename == "" {
		filename = "canvas_asset" + extFromMIME(mimeType, input.Kind)
	}

	return s.CreateAssetFromUploads(actor, input, []UploadedMediaFile{{
		Filename: filename,
		MIMEType: mimeType,
		Data:     data,
	}})
}

// UpdateAsset updates metadata and sharing visibility of an asset owned by actor (or admin).
func (s *Service) UpdateAsset(actor Actor, id string, input UpdateAssetInput) (*MediaAsset, error) {
	if !actor.LoggedIn {
		return nil, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再编辑资产", nil)
	}
	cleanID := strings.TrimSpace(id)
	s.mu.Lock()
	item, ok := s.assets[cleanID]
	if !ok {
		s.mu.Unlock()
		return nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的媒体资产不存在", nil)
	}
	if !s.canMutateAssetLocked(item, actor) {
		s.mu.Unlock()
		return nil, newAssetError(http.StatusForbidden, ErrCodeForbidden, "仅作者或管理员可编辑此资产", nil)
	}

	if input.Name != nil {
		if v := truncateRunes(strings.TrimSpace(*input.Name), MaxNameRunes); v != "" {
			item.Name = v
			item.Slug = slugify(v)
		}
	}
	if input.Category != nil {
		if v := truncateRunes(strings.TrimSpace(*input.Category), MaxCategoryRunes); v != "" {
			item.Category = v
		}
	}
	if input.Description != nil {
		item.Description = truncateRunes(strings.TrimSpace(*input.Description), MaxDescRunes)
	}
	if input.Prompt != nil {
		item.Prompt = truncateRunes(strings.TrimSpace(*input.Prompt), MaxPromptRunes)
	}
	if input.RecommendedModel != nil {
		item.RecommendedModel = strings.TrimSpace(*input.RecommendedModel)
	}
	if input.CanvasNodeKind != nil {
		item.CanvasNodeKind = normalizeCanvasNodeKind(item.Kind, item.Category, *input.CanvasNodeKind)
	}
	if input.AspectRatio != nil {
		item.AspectRatio = strings.TrimSpace(*input.AspectRatio)
	}
	if input.VoiceMeta != nil && item.Kind == KindVoice {
		cp := *input.VoiceMeta
		if cp.DurationSec <= 0 {
			cp.DurationSec = item.DurationSec
		}
		item.VoiceMeta = &cp
	}
	if input.Tags != nil {
		item.Tags = normalizeTags(*input.Tags)
	}
	if input.Visibility != nil {
		item.Visibility = normalizeVisibility(*input.Visibility)
	}
	item.UpdatedAt = s.now()
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("保存资产修改失败: %v", err), nil)
	}
	out := s.decorateAssetForActorLocked(item, actor)
	s.mu.Unlock()
	return out, nil
}

// SetVisibility switches an asset between "local" (本地私存), "team" (团队共享), and "public" (公开共享).
func (s *Service) SetVisibility(actor Actor, id, visibility string) (*MediaAsset, error) {
	v := normalizeVisibility(visibility)
	return s.UpdateAsset(actor, id, UpdateAssetInput{Visibility: &v})
}

// DeleteAsset removes an asset and its disk media files (author or admin only).
func (s *Service) DeleteAsset(actor Actor, id string) error {
	if !actor.LoggedIn {
		return newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再删除资产", nil)
	}
	cleanID := strings.TrimSpace(id)
	s.mu.Lock()
	item, ok := s.assets[cleanID]
	if !ok {
		s.mu.Unlock()
		return newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的媒体资产不存在", nil)
	}
	if !s.canMutateAssetLocked(item, actor) {
		s.mu.Unlock()
		return newAssetError(http.StatusForbidden, ErrCodeForbidden, "仅作者或管理员可删除此资产", nil)
	}
	delete(s.assets, cleanID)
	delete(s.likesByAsset, cleanID)
	delete(s.savedByAsset, cleanID)
	mediaRoot := s.mediaRootDir
	err := s.persistLocked()
	s.mu.Unlock()

	if mediaRoot != "" {
		_ = os.RemoveAll(filepath.Join(mediaRoot, cleanID))
	}
	if err != nil {
		return newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("删除资产失败: %v", err), nil)
	}
	return nil
}

// ToggleLike toggles like state for the caller and persists likes count.
func (s *Service) ToggleLike(actor Actor, id string) (*MediaAsset, bool, error) {
	if !actor.LoggedIn {
		return nil, false, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再点赞", nil)
	}
	cleanID := strings.TrimSpace(id)
	ukey := s.effectiveUserKey(actor)

	s.mu.Lock()
	item, ok := s.assets[cleanID]
	if !ok || !s.canViewAssetLocked(item, actor) {
		s.mu.Unlock()
		return nil, false, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的媒体资产不存在", nil)
	}
	if s.likesByAsset[cleanID] == nil {
		s.likesByAsset[cleanID] = make(map[string]bool)
	}
	liked := !s.likesByAsset[cleanID][ukey]
	if liked {
		s.likesByAsset[cleanID][ukey] = true
		item.Likes++
	} else {
		delete(s.likesByAsset[cleanID], ukey)
		if item.Likes > 0 {
			item.Likes--
		}
	}
	_ = s.persistLocked()
	out := s.decorateAssetForActorLocked(item, actor)
	s.mu.Unlock()
	return out, liked, nil
}

// BuildDownloadPayload returns either a single raw file or a ZIP bundle for multi-file assets and increments Downloads.
func (s *Service) BuildDownloadPayload(actor Actor, assetID, fileID string) (filename, contentType string, data []byte, err error) {
	aid := strings.TrimSpace(assetID)
	fid := strings.TrimSpace(fileID)

	if fid != "" {
		fp, af, item, rerr := s.ResolveMediaFile(actor, aid, fid)
		if rerr != nil {
			return "", "", nil, rerr
		}
		b, rerr := os.ReadFile(fp)
		if rerr != nil {
			return "", "", nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "读取下载文件失败", nil)
		}
		s.incrementDownloads(item.ID)
		return af.Filename, af.MIMEType, b, nil
	}

	item, gerr := s.GetAsset(actor, aid)
	if gerr != nil {
		return "", "", nil, gerr
	}
	if len(item.Files) == 1 {
		fp, af, _, rerr := s.ResolveMediaFile(actor, aid, item.Files[0].ID)
		if rerr != nil {
			return "", "", nil, rerr
		}
		b, rerr := os.ReadFile(fp)
		if rerr != nil {
			return "", "", nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "读取下载文件失败", nil)
		}
		s.incrementDownloads(item.ID)
		return af.Filename, af.MIMEType, b, nil
	}

	// Multi-file asset -> pack clean ZIP with all files + asset.json metadata
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, f := range item.Files {
		fp, _, _, rerr := s.ResolveMediaFile(actor, aid, f.ID)
		if rerr != nil {
			continue
		}
		b, rerr := os.ReadFile(fp)
		if rerr != nil {
			continue
		}
		entryName := fmt.Sprintf("%02d_%s", i+1, sanitizeFilename(f.Filename, f.StoredName))
		w, werr := zw.Create(entryName)
		if werr == nil {
			_, _ = w.Write(b)
		}
	}
	if metaBytes, merr := json.MarshalIndent(item, "", "  "); merr == nil {
		if w, werr := zw.Create("asset.json"); werr == nil {
			_, _ = w.Write(metaBytes)
		}
	}
	_ = zw.Close()

	s.incrementDownloads(item.ID)
	return fmt.Sprintf("%s.zip", slugify(item.Name)), "application/zip", buf.Bytes(), nil
}

func (s *Service) incrementDownloads(assetID string) {
	s.mu.Lock()
	if cur, ok := s.assets[assetID]; ok {
		cur.Downloads++
		_ = s.persistLocked()
	}
	s.mu.Unlock()
}

// =============================================================================
// Local Vault Retention (留存到本地资产库)
// =============================================================================

// GetLocalVaultInfo returns current local vault path, saved count, and detected Yingce assets dir.
func (s *Service) GetLocalVaultInfo(actor Actor) LocalVaultInfo {
	s.mu.RLock()
	vaultDir := s.localVaultDir
	ukey := s.effectiveUserKey(actor)
	savedCount := 0
	for id, m := range s.savedByAsset {
		if item, ok := s.assets[id]; ok && s.canViewAssetLocked(item, actor) {
			if strings.TrimSpace(m[ukey]) != "" {
				savedCount++
			}
		}
	}
	s.mu.RUnlock()

	if vaultDir == "" {
		vaultDir = filepath.Join(defaultLocalAppData(), "HuahuaToolboxV6", "local-assets")
	}
	yDirs := s.DetectYingceAssetsDirs()
	yDetected := false
	yPrimary := ""
	for _, d := range yDirs {
		if fi, err := os.Stat(filepath.Dir(d)); err == nil && fi.IsDir() {
			yDetected = true
			yPrimary = d
			break
		}
	}
	if yPrimary == "" && len(yDirs) > 0 {
		yPrimary = yDirs[0]
	}

	return LocalVaultInfo{
		Dir:             vaultDir,
		ImagesDir:       filepath.Join(vaultDir, "images"),
		VoicesDir:       filepath.Join(vaultDir, "voices"),
		SavedCount:      savedCount,
		YingceDetected:  yDetected,
		YingceAssetsDir: yPrimary,
		YingceDirs:      yDirs,
	}
}

// SetLocalVaultDir updates the user's preferred local retention directory.
func (s *Service) SetLocalVaultDir(actor Actor, dir string) (LocalVaultInfo, error) {
	if !actor.LoggedIn {
		return LocalVaultInfo{}, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再修改本地资产库路径", nil)
	}
	clean := strings.TrimSpace(dir)
	if clean == "" {
		return LocalVaultInfo{}, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "目录路径不能为空", nil)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return LocalVaultInfo{}, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "无效目录路径", nil)
	}
	if err := os.MkdirAll(filepath.Join(abs, "images"), 0o755); err != nil {
		return LocalVaultInfo{}, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("无法创建目录: %v", err), nil)
	}
	if err := os.MkdirAll(filepath.Join(abs, "voices"), 0o755); err != nil {
		return LocalVaultInfo{}, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("无法创建目录: %v", err), nil)
	}

	s.mu.Lock()
	s.localVaultDir = abs
	_ = s.persistLocked()
	s.mu.Unlock()
	return s.GetLocalVaultInfo(actor), nil
}

// SaveToLocalVault copies the asset's real image/audio file(s) and asset.json sidecar into
// the user's persistent local asset vault directory so it is permanently kept offline on disk.
func (s *Service) SaveToLocalVault(actor Actor, assetID string) (*LocalSaveResult, error) {
	item, err := s.GetAsset(actor, assetID)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	vaultDir := s.localVaultDir
	mediaRoot := s.mediaRootDir
	s.mu.RUnlock()

	if vaultDir == "" {
		vaultDir = filepath.Join(defaultLocalAppData(), "HuahuaToolboxV6", "local-assets")
	}

	subFolder := "images"
	if item.Kind == KindVoice {
		subFolder = "voices"
	}
	shortID := item.ID
	if len(shortID) > 12 {
		shortID = shortID[len(shortID)-8:]
	}
	targetFolder := filepath.Join(vaultDir, subFolder, fmt.Sprintf("%s_%s", slugify(item.Name), shortID))
	if err := os.MkdirAll(targetFolder, 0o755); err != nil {
		return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("创建本地留存目录失败: %v", err), nil)
	}

	var savedFiles []string
	for _, f := range item.Files {
		src := filepath.Join(mediaRoot, item.ID, f.StoredName)
		b, rerr := os.ReadFile(src)
		if rerr != nil {
			continue
		}
		dstName := sanitizeFilename(f.Filename, f.StoredName)
		dst := filepath.Join(targetFolder, dstName)
		if werr := os.WriteFile(dst, b, 0o644); werr != nil {
			return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, fmt.Sprintf("写入本地文件失败: %v", werr), nil)
		}
		savedFiles = append(savedFiles, dst)
	}

	metaBytes, _ := json.MarshalIndent(item, "", "  ")
	metaPath := filepath.Join(targetFolder, "asset.json")
	_ = os.WriteFile(metaPath, metaBytes, 0o644)

	ukey := s.effectiveUserKey(actor)
	s.mu.Lock()
	if s.savedByAsset[item.ID] == nil {
		s.savedByAsset[item.ID] = make(map[string]string)
	}
	s.savedByAsset[item.ID][ukey] = targetFolder
	_ = s.persistLocked()
	s.mu.Unlock()

	return &LocalSaveResult{
		AssetID:    item.ID,
		AssetName:  item.Name,
		Kind:       item.Kind,
		FolderPath: targetFolder,
		SavedFiles: savedFiles,
		SavedAt:    s.now(),
	}, nil
}

// =============================================================================
// Yingce Infinite Canvas Sync & Live Collab Canvas Import
// =============================================================================

// DetectYingceAssetsDirs probes YingceCanvas\data\huahua-assets directories cleanly.
func (s *Service) DetectYingceAssetsDirs() []string {
	s.mu.RLock()
	override := append([]string(nil), s.yingceAssetsDirs...)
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
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
		k := strings.ToLower(filepath.Clean(clean))
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, clean)
	}

	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_ASSETS_DIR")); envDir != "" {
		add(envDir)
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DATA_DIR")); envData != "" {
		add(filepath.Join(envData, "huahua-assets"))
	}
	if localApp := defaultLocalAppData(); localApp != "" {
		add(filepath.Join(localApp, "YingceCanvas", "data", "huahua-assets"))
	}
	for _, root := range []string{
		strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DIR")),
		strings.TrimSpace(os.Getenv("YINGCE_DIR")),
	} {
		if root != "" {
			if fi, err := os.Stat(filepath.Join(root, "data")); err == nil && fi.IsDir() {
				add(filepath.Join(root, "data", "huahua-assets"))
			}
		}
	}
	return out
}

func (s *Service) resolveWritableYingceAssetsDirs() []string {
	s.mu.RLock()
	override := append([]string(nil), s.yingceAssetsDirs...)
	storagePath := s.storagePath
	s.mu.RUnlock()

	if len(override) > 0 {
		return override
	}
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_ASSETS_DIR")); envDir != "" {
		return []string{envDir}
	}
	if testing.Testing() {
		if storagePath != "" {
			return []string{filepath.Join(filepath.Dir(storagePath), "YingceCanvas", "data", "huahua-assets")}
		}
		return nil
	}
	return s.DetectYingceAssetsDirs()
}

// SyncAssetToYingceDisk writes the asset's media files + manifest into YingceCanvas\data\huahua-assets\.
func (s *Service) SyncAssetToYingceDisk(actor Actor, assetID string) (*YingceAssetSyncResult, error) {
	item, err := s.GetAsset(actor, assetID)
	if err != nil {
		return nil, err
	}

	dirs := s.resolveWritableYingceAssetsDirs()
	if len(dirs) == 0 {
		return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "未能解析花花画布资产落盘目录", nil)
	}

	s.mu.RLock()
	mediaRoot := s.mediaRootDir
	s.mu.RUnlock()

	sub := "images"
	if item.Kind == KindVoice {
		sub = "voices"
	}
	shortID := item.ID
	if len(shortID) > 12 {
		shortID = shortID[len(shortID)-8:]
	}
	folderSlug := fmt.Sprintf("%s_%s", slugify(item.Name), shortID)

	var syncedPaths []string
	var primaryPath, primaryFolder string

	for _, base := range dirs {
		targetDir := filepath.Join(base, sub, folderSlug)
		if mkErr := os.MkdirAll(targetDir, 0o755); mkErr != nil {
			continue
		}
		for idx, f := range item.Files {
			src := filepath.Join(mediaRoot, item.ID, f.StoredName)
			b, rerr := os.ReadFile(src)
			if rerr != nil {
				continue
			}
			dst := filepath.Join(targetDir, sanitizeFilename(f.Filename, f.StoredName))
			if werr := os.WriteFile(dst, b, 0o644); werr != nil {
				continue
			}
			syncedPaths = append(syncedPaths, dst)
			if primaryPath == "" && idx == 0 {
				primaryPath = dst
				primaryFolder = targetDir
			}
		}
		metaBytes, _ := json.MarshalIndent(item, "", "  ")
		_ = os.WriteFile(filepath.Join(targetDir, "asset.json"), metaBytes, 0o644)
	}

	if len(syncedPaths) == 0 {
		return nil, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "同步媒体资产到花花画布目录失败", nil)
	}

	return &YingceAssetSyncResult{
		AssetID:     item.ID,
		AssetName:   item.Name,
		Kind:        item.Kind,
		PrimaryPath: primaryPath,
		FolderPath:  primaryFolder,
		SyncedPaths: syncedPaths,
		SyncedAt:    s.now(),
	}, nil
}

// ImportAssetToCanvas materializes an Image or Voice asset into ready-to-use Canvas node(s),
// writes them into the live Collab Canvas room, and syncs real files into Yingce local asset directory.
func (s *Service) ImportAssetToCanvas(actor Actor, req CanvasImportRequest, onImport OnImportToRoomFunc) (*CanvasImportResult, error) {
	item, err := s.GetAsset(actor, req.AssetID)
	if err != nil {
		return nil, err
	}
	if req.RecordOnly {
		res := &CanvasImportResult{AssetID: item.ID, AssetName: item.Name, AssetKind: item.Kind, Nodes: []CanvasImportNode{}, Edges: []CanvasImportEdge{}, ImportedAt: s.now()}
		s.mu.Lock()
		defer s.mu.Unlock()
		if cur, ok := s.assets[item.ID]; ok {
			cur.ImportsCount++
			res.ImportsCount = cur.ImportsCount
			_ = s.persistLocked()
		}
		return res, nil
	}
	roomID := strings.TrimSpace(req.TargetRoomID)
	if roomID == "" {
		roomID = "room-main-studio"
	}

	selectedFiles := item.Files
	if fid := strings.TrimSpace(req.FileID); fid != "" {
		selectedFiles = nil
		for _, f := range item.Files {
			if f.ID == fid {
				selectedFiles = []AssetFile{f}
				break
			}
		}
		if len(selectedFiles) == 0 {
			return nil, newAssetError(http.StatusNotFound, ErrCodeNotFound, "指定的子文件不存在", nil)
		}
	}

	nodeKind := normalizeCanvasNodeKind(item.Kind, item.Category, req.CanvasNodeKind)
	if strings.TrimSpace(req.CanvasNodeKind) == "" && strings.TrimSpace(item.CanvasNodeKind) != "" {
		nodeKind = normalizeCanvasNodeKind(item.Kind, item.Category, item.CanvasNodeKind)
	}

	anchorX := req.AnchorX
	anchorY := req.AnchorY
	if anchorX == 0 && anchorY == 0 {
		anchorX = 180
		anchorY = 180
	}

	updatedBy := actor.DisplayName()
	nodes := make([]CanvasImportNode, 0, len(selectedFiles))
	edges := make([]CanvasImportEdge, 0)

	for idx, f := range selectedFiles {
		title := item.Name
		if len(selectedFiles) > 1 {
			label := f.RoleLabel
			if label == "" {
				label = fmt.Sprintf("图 %d", idx+1)
			}
			title = fmt.Sprintf("%s · %s", item.Name, label)
		}

		prompt := item.Prompt
		textContent := item.Description
		if item.Kind == KindVoice {
			var lines []string
			if item.VoiceMeta != nil {
				var attrs []string
				if item.VoiceMeta.Gender != "" {
					attrs = append(attrs, "声线："+item.VoiceMeta.Gender)
				}
				if item.VoiceMeta.Style != "" {
					attrs = append(attrs, "风格："+item.VoiceMeta.Style)
				}
				if item.VoiceMeta.Emotion != "" {
					attrs = append(attrs, "情绪："+item.VoiceMeta.Emotion)
				}
				if item.VoiceMeta.Language != "" {
					attrs = append(attrs, "语种："+item.VoiceMeta.Language)
				}
				if len(attrs) > 0 {
					lines = append(lines, strings.Join(attrs, " · "))
				}
				if item.VoiceMeta.SampleText != "" {
					lines = append(lines, "参考台词："+item.VoiceMeta.SampleText)
					if prompt == "" {
						prompt = item.VoiceMeta.SampleText
					}
				}
			}
			if item.Description != "" {
				lines = append(lines, item.Description)
			}
			textContent = strings.Join(lines, "\n")
		} else if prompt == "" {
			prompt = item.Description
		}

		node := CanvasImportNode{
			ID:            "yc_ast_" + randHex(8),
			Kind:          nodeKind,
			Title:         title,
			Prompt:        prompt,
			SelectedModel: item.RecommendedModel,
			ProducedModel: "花花资产库",
			MediaURL:      f.MediaURL,
			TextContent:   textContent,
			MediaMeta: &NodeMediaMeta{
				Width:       f.Width,
				Height:      f.Height,
				SizeBytes:   f.SizeBytes,
				DurationSec: f.DurationSec,
				MIMEType:    f.MIMEType,
				Format:      f.Format,
			},
			X:         anchorX + float64(idx%3)*340,
			Y:         anchorY + float64(idx/3)*300,
			Status:    "ready",
			UpdatedBy: updatedBy,
		}
		nodes = append(nodes, node)
		if idx > 0 {
			edges = append(edges, CanvasImportEdge{
				ID:     "yc_aedge_" + randHex(6),
				FromID: nodes[0].ID,
				ToID:   node.ID,
				Label:  "同组视图",
			})
		}
	}

	res := &CanvasImportResult{
		AssetID:      item.ID,
		AssetName:    item.Name,
		AssetKind:    item.Kind,
		TargetRoomID: roomID,
		Nodes:        nodes,
		Edges:        edges,
		ImportedAt:   s.now(),
	}

	s.mu.RLock()
	cb := onImport
	if cb == nil {
		cb = s.onImportToRoom
	}
	s.mu.RUnlock()

	if cb != nil {
		if err := cb(roomID, s.effectiveUserKey(actor), nodes, edges); err != nil {
			return nil, newAssetError(http.StatusBadGateway, ErrCodeImportFailed, fmt.Sprintf("写入画布房间失败: %v", err), nil)
		}
		res.ImportedToRoom = true
	}

	wantSync := req.SyncYingce == nil || *req.SyncYingce
	if wantSync {
		if syncRes, syncErr := s.SyncAssetToYingceDisk(actor, item.ID); syncErr == nil && syncRes != nil {
			res.SyncedToYingce = true
			res.YingceAssetPath = syncRes.PrimaryPath
			res.YingceSyncedPaths = syncRes.SyncedPaths
		} else if syncErr != nil {
			res.YingceSyncWarning = syncErr.Error()
		}
	}

	s.mu.Lock()
	if cur, ok := s.assets[item.ID]; ok {
		cur.ImportsCount++
		res.ImportsCount = cur.ImportsCount
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	return res, nil
}

// =============================================================================
// Persistence & Built-in Showcase Seeding
// =============================================================================

func (s *Service) loadFromDisk() error {
	if s.storagePath == "" {
		return nil
	}
	raw, err := os.ReadFile(s.storagePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read assethub store: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var doc persistedAssetStore
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("decode assethub store: %w", err)
	}
	s.initialized = doc.Initialized
	s.countsReset = doc.CountsReset
	if strings.TrimSpace(doc.LocalVaultDir) != "" {
		s.localVaultDir = strings.TrimSpace(doc.LocalVaultDir)
	}
	for _, a := range doc.Assets {
		if a != nil && a.ID != "" {
			s.assets[a.ID] = a
		}
	}
	if doc.LikesByAsset != nil {
		s.likesByAsset = doc.LikesByAsset
	}
	if doc.SavedByAsset != nil {
		s.savedByAsset = doc.SavedByAsset
	}
	return nil
}

func (s *Service) persistLocked() error {
	if s.storagePath == "" {
		return nil
	}
	list := make([]*MediaAsset, 0, len(s.assets))
	for _, a := range s.assets {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })

	doc := persistedAssetStore{
		SchemaVersion: assetStoreSchemaVersion,
		Initialized:   s.initialized,
		LocalVaultDir: s.localVaultDir,
		UpdatedAt:     s.now(),
		Assets:        list,
		LikesByAsset:  s.likesByAsset,
		SavedByAsset:  s.savedByAsset,
		CountsReset:   s.countsReset,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storagePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.storagePath)
}

func (s *Service) seedBuiltInAssetsLocked() error {
	now := s.now()
	type seedDef struct {
		id               string
		kind             string
		name             string
		category         string
		desc             string
		prompt           string
		model            string
		nodeKind         string
		tags             []string
		voiceMeta        *VoiceMeta
		filename         string
		mimeType         string
		data             []byte
		roleLabel        string
		likes, downloads int
		imports          int
	}

	seeds := []seedDef{
		{
			id:        "builtin_asset_img_char_linqingwan",
			kind:      KindImage,
			name:      "林清婉 · 古风女主角色三视图示范卡",
			category:  "角色设定",
			desc:      "包含正面/侧面/背面构图参考与黛青+鎏金主色卡，一键连入画布即可作为角色一致性参考节点，也支持保存本地离线复用。",
			prompt:    "国风漫剧女主林清婉，三视图角色设定表，黛青色长衫配鎏金腰带，胭脂披帛，柔和棚拍光，五官一致，高清平涂厚涂风格 --ar 16:9",
			model:     "gpt-image-1",
			nodeKind:  "character",
			tags:      []string{"角色三视图", "古风女主", "一致性参考", "官方示范"},
			filename:  "linqingwan_turnaround_sheet.png",
			mimeType:  "image/png",
			data:      generateStarterArtworkPNG("character", 960, 600),
			roleLabel: "三视图色卡",
			likes:     0,
			downloads: 0,
			imports:   0,
		},
		{
			id:        "builtin_asset_img_scene_cyberrain",
			kind:      KindImage,
			name:      "霓虹赛博雨夜长街 · 场景光影参考图",
			category:  "场景原画",
			desc:      "赛博都市雨夜湿润柏油反光与洋红/青蓝霓虹灯牌氛围基准图，可直接放入画布作为场景锚点统一全集色调。",
			prompt:    "赛博朋克雨夜都市长街，洋红与青色全息灯牌，湿润路面霓虹倒影，远景暖金光晕，电影级体积雾与景深 --ar 16:9",
			model:     "gpt-image-1",
			nodeKind:  "scene",
			tags:      []string{"场景原画", "赛博雨夜", "光影氛围", "色调锚点"},
			filename:  "cyber_rain_alley_ref.png",
			mimeType:  "image/png",
			data:      generateStarterArtworkPNG("scene", 960, 600),
			roleLabel: "主场景氛围",
			likes:     0,
			downloads: 0,
			imports:   0,
		},
		{
			id:       "builtin_asset_voice_narrator_warm",
			kind:     KindVoice,
			name:     "温柔御姐旁白 · 标准配音音色样本",
			category: "旁白解说",
			desc:     "干净无底噪 24kHz 声音示范样本，含标准参考台词文本，支持在线试听、留存本地以及一键导入画布音频节点或配音克隆。",
			prompt:   "温柔克制略带磁性，语速平稳，适合古风/都市短剧开篇旁白与情绪独白。",
			model:    "Index-TTS2",
			nodeKind: "audio",
			tags:     []string{"女声旁白", "御姐音色", "克隆干声", "24kHz"},
			voiceMeta: &VoiceMeta{
				Gender:     "女声",
				Style:      "温柔御姐",
				Emotion:    "自然克制",
				Language:   "中文",
				SampleText: "那年长安雪落满城，谁也没想到，命运的齿轮就在这一刻悄然转动。",
			},
			filename:  "warm_narrator_voice_sample.wav",
			mimeType:  "audio/wav",
			data:      generateStarterWAV("voice", 3.6),
			roleLabel: "参考干声",
			likes:     0,
			downloads: 0,
			imports:   0,
		},
		{
			id:       "builtin_asset_voice_sfx_suspense",
			kind:     KindVoice,
			name:     "悬疑反转低频冲击 · 短剧卡点音效",
			category: "专属音效",
			desc:     "适用于短剧前 3 秒黄金钩子、人物回头定格与反转字幕弹出的低频冲击音效，支持一键连入画布音轨或留存本地。",
			prompt:   "黄金前三秒反转重音，配合特写镜头推镜与悬疑文字入场。",
			model:    "VoxCPM2",
			nodeKind: "audio",
			tags:     []string{"反转音效", "黄金三秒", "低频冲击", "卡点"},
			voiceMeta: &VoiceMeta{
				Gender:     "音效",
				Style:      "悬疑冲击",
				Emotion:    "紧张反转",
				Language:   "纯音效",
				SampleText: "【适用场景】人物反转特写 / 揭晓身份瞬间 / 悬疑章节转场",
			},
			filename:  "suspense_impact_riser.wav",
			mimeType:  "audio/wav",
			data:      generateStarterWAV("sfx", 2.4),
			roleLabel: "转场音效",
			likes:     0,
			downloads: 0,
			imports:   0,
		},
	}

	for i, sd := range seeds {
		probed, err := probeMediaBytes(sd.kind, sd.filename, sd.mimeType, sd.data, 0)
		if err != nil {
			return err
		}
		fid := "f01_seed"
		ext := strings.ToLower(filepath.Ext(sd.filename))
		storedName := fid + ext
		if s.mediaRootDir != "" {
			dir := filepath.Join(s.mediaRootDir, sd.id)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, storedName), sd.data, 0o644); err != nil {
				return err
			}
		}
		sum := sha256.Sum256(sd.data)
		af := AssetFile{
			ID:          fid,
			Filename:    sd.filename,
			StoredName:  storedName,
			MIMEType:    probed.MIMEType,
			Format:      probed.Format,
			SizeBytes:   int64(len(sd.data)),
			SHA256:      hex.EncodeToString(sum[:]),
			Width:       probed.Width,
			Height:      probed.Height,
			DurationSec: probed.DurationSec,
			SampleRate:  probed.SampleRate,
			Channels:    probed.Channels,
			MediaURL:    fmt.Sprintf("/api/v1/assets/media/%s/%s", sd.id, fid),
			RoleLabel:   sd.roleLabel,
		}
		var vmeta *VoiceMeta
		if sd.voiceMeta != nil {
			cp := *sd.voiceMeta
			cp.DurationSec = af.DurationSec
			cp.SampleRate = af.SampleRate
			cp.Channels = af.Channels
			vmeta = &cp
		}
		ts := now.Add(-time.Duration(len(seeds)-i) * time.Minute)
		s.assets[sd.id] = &MediaAsset{
			ID:               sd.id,
			Slug:             slugify(sd.name),
			Kind:             sd.kind,
			Name:             sd.name,
			Category:         sd.category,
			Description:      sd.desc,
			Prompt:           sd.prompt,
			RecommendedModel: sd.model,
			CanvasNodeKind:   sd.nodeKind,
			AspectRatio:      inferAspectRatio(af.Width, af.Height),
			VoiceMeta:        vmeta,
			Tags:             sd.tags,
			Visibility:       VisibilityPublic,
			BuiltIn:          true,
			Files:            []AssetFile{af},
			CoverFileID:      fid,
			MediaURL:         af.MediaURL,
			Width:            af.Width,
			Height:           af.Height,
			DurationSec:      af.DurationSec,
			SizeBytes:        af.SizeBytes,
			AuthorID:         "huahua-official",
			AuthorName:       "花花官方素材库",
			Downloads:        sd.downloads,
			ImportsCount:     sd.imports,
			Likes:            sd.likes,
			CreatedAt:        ts,
			UpdatedAt:        ts,
		}
	}
	return nil
}

// =============================================================================
// Helper Functions
// =============================================================================

func defaultCategoryForKind(kind string) string {
	if kind == KindVoice {
		return "角色配音"
	}
	if kind == KindVideo {
		return "视频片段"
	}
	return "角色设定"
}

func normalizeVisibility(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case VisibilityLocal, "private", "self":
		return VisibilityLocal
	case VisibilityTeam:
		return VisibilityTeam
	default:
		return VisibilityPublic
	}
}

func normalizeCanvasNodeKind(kind, category, requested string) string {
	if kind == KindVoice {
		return "audio"
	}
	if kind == KindVideo {
		return "video"
	}
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case "character", "scene", "image", "storyboard":
		return strings.ToLower(strings.TrimSpace(requested))
	}
	switch strings.TrimSpace(category) {
	case "角色设定":
		return "character"
	case "场景原画":
		return "scene"
	case "分镜参考":
		return "storyboard"
	default:
		return "image"
	}
}

func normalizeTags(raw []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, t := range raw {
		clean := truncateRunes(strings.TrimPrefix(strings.TrimSpace(t), "#"), MaxTagRunes)
		if clean == "" {
			continue
		}
		k := strings.ToLower(clean)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, clean)
		if len(out) >= MaxTags {
			break
		}
	}
	return out
}

func hasTagFold(tags []string, target string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), target) {
			return true
		}
	}
	return false
}

func matchesAssetQuery(item *MediaAsset, q string) bool {
	if strings.Contains(strings.ToLower(item.Name), q) ||
		strings.Contains(strings.ToLower(item.Category), q) ||
		strings.Contains(strings.ToLower(item.Description), q) ||
		strings.Contains(strings.ToLower(item.Prompt), q) ||
		strings.Contains(strings.ToLower(item.AuthorName), q) {
		return true
	}
	if item.VoiceMeta != nil {
		if strings.Contains(strings.ToLower(item.VoiceMeta.Gender), q) ||
			strings.Contains(strings.ToLower(item.VoiceMeta.Style), q) ||
			strings.Contains(strings.ToLower(item.VoiceMeta.Emotion), q) ||
			strings.Contains(strings.ToLower(item.VoiceMeta.SampleText), q) {
			return true
		}
	}
	for _, t := range item.Tags {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

func cloneMediaAsset(in *MediaAsset) *MediaAsset {
	if in == nil {
		return nil
	}
	cp := *in
	if in.VoiceMeta != nil {
		vm := *in.VoiceMeta
		cp.VoiceMeta = &vm
	}
	if len(in.Tags) > 0 {
		cp.Tags = append([]string(nil), in.Tags...)
	}
	if len(in.Files) > 0 {
		cp.Files = append([]AssetFile(nil), in.Files...)
	}
	if in.Source != nil {
		src := *in.Source
		cp.Source = &src
	}
	return &cp
}

// normalizeAssetSource trims and bounds the optional "saved from" metadata; empty input yields nil.
func normalizeAssetSource(in *AssetSource) *AssetSource {
	if in == nil {
		return nil
	}
	out := &AssetSource{
		App:        truncateRunes(strings.TrimSpace(in.App), 64),
		CanvasID:   truncateRunes(strings.TrimSpace(in.CanvasID), 128),
		CanvasName: truncateRunes(strings.TrimSpace(in.CanvasName), MaxNameRunes),
		NodeID:     truncateRunes(strings.TrimSpace(in.NodeID), 128),
		Model:      truncateRunes(strings.TrimSpace(in.Model), 128),
	}
	if *out == (AssetSource{}) {
		return nil
	}
	return out
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "asset"
	}
	return res
}

func sanitizeFilename(raw, fallback string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == ".." {
		return fallback
	}
	var b strings.Builder
	for _, r := range base {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b.WriteByte('_')
		default:
			if r >= 32 {
				b.WriteRune(r)
			}
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return fallback
	}
	return res
}

func extFromMIME(mimeType, kind string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4", "audio/m4a":
		return ".m4a"
	case "audio/flac":
		return ".flac"
	case "audio/ogg":
		return ".ogg"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	}
	if kind == KindVoice {
		return ".wav"
	}
	if kind == KindVideo {
		return ".mp4"
	}
	return ".png"
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

func randHex(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func defaultLocalAppData() string {
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if runtime.GOOS == "windows" {
			return filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(home, ".local", "share")
	}
	return os.TempDir()
}
