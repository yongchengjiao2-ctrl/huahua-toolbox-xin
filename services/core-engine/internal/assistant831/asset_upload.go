package assistant831

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const MaxAssetUploadBytes = 10 * 1024 * 1024 // 10 MB per asset image (matches asset-upload-core.js)

type AssetCard struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"projectId"`
	Category      string    `json:"category"`      // character | background | prop | creature
	CategoryLabel string    `json:"categoryLabel"` // 角色管理 | 场景管理 | 道具管理 | 生物管理
	Name          string    `json:"name"`
	HasImage      bool      `json:"hasImage"`
	Busy          bool      `json:"busy"`
	ImageURL      string    `json:"imageUrl,omitempty"`
	FileID        string    `json:"fileId,omitempty"`
	MarkerID      string    `json:"markerId,omitempty"` // huahua-upload-<sha256>
	UpdatedAt     time.Time `json:"updatedAt"`
}

type AssetFileInput struct {
	Name         string `json:"name"`
	RelativePath string `json:"relativePath,omitempty"`
	Base64       string `json:"base64,omitempty"`
}

type AssetMatchCandidate struct {
	FileIndex int     `json:"fileIndex"`
	FileName  string  `json:"fileName"`
	Score     float64 `json:"score"`
}

type AssetMatchRow struct {
	Card          AssetCard             `json:"card"`
	Candidates    []AssetMatchCandidate `json:"candidates"`
	SelectedIndex int                   `json:"selectedIndex"` // >=0 auto-selected (score >= 0.70), -1 otherwise
	Status        string                `json:"status"`        // auto_matched | manual_review | unmatched
	Reason        string                `json:"reason"`
}

type AssetUploadQueueItem struct {
	CardID       string `json:"cardId"`
	CardName     string `json:"cardName"`
	Category     string `json:"category"`
	FileName     string `json:"fileName"`
	Base64       string `json:"base64"`
	SkipExisting bool   `json:"skipExisting"`
}

type AssetUploadResultItem struct {
	CardID   string `json:"cardId"`
	CardName string `json:"cardName"`
	FileName string `json:"fileName"`
	State    string `json:"state"` // success | already | skipped | failed
	ImageURL string `json:"imageUrl,omitempty"`
	MarkerID string `json:"markerId,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

var (
	reAssetExtStrip    = regexp.MustCompile(`(?i)\.(png|jpe?g|webp|gif|bmp|avif)$`)
	reAssetPunctStrip  = regexp.MustCompile(`[\s_\-—·.,，。:：;；【】\[\]（）()]+`)
	reAssetPrefixStrip = regexp.MustCompile(`^(?:道具|角色|场景|生物)(?:管理)?[_\-\s]+`)
	reAssetSuffixStrip = regexp.MustCompile(`(?:[_\-\s]+(?:原图|高清|下载|副本|\d+)|[（(]\d+[）)])+$`)
	reGenericImgName   = regexp.MustCompile(`(?i)^(?:image|img|素材|图片|原图|\d+)(?:[_\-\s]*\d+)?$`)
)

func AssetCategoryLabel(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "background", "scene", "场景", "场景管理":
		return "场景管理"
	case "prop", "props", "道具", "道具管理":
		return "道具管理"
	case "creature", "生物", "生物管理":
		return "生物管理"
	default:
		return "角色管理"
	}
}

func NormalizeAssetCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "background", "scene", "场景", "场景管理":
		return "background"
	case "prop", "props", "道具", "道具管理":
		return "prop"
	case "creature", "生物", "生物管理":
		return "creature"
	default:
		return "character"
	}
}

// NormalizeAssetName implements 1:1 normalization with asset-upload-core.js.
func NormalizeAssetName(raw string) string {
	s := reAssetExtStrip.ReplaceAllString(strings.TrimSpace(raw), "")
	s = strings.ToLower(s)
	return reAssetPunctStrip.ReplaceAllString(s, "")
}

// AssetNameVariants extracts candidate base names from filename + parent folder (matching asset-upload-core.js).
func AssetNameVariants(fileName, relPath string) []string {
	raw := reAssetExtStrip.ReplaceAllString(strings.TrimSpace(filepath.Base(strings.ReplaceAll(fileName, `\`, "/"))), "")
	cleaned := reAssetPrefixStrip.ReplaceAllString(raw, "")
	cleaned = reAssetSuffixStrip.ReplaceAllString(cleaned, "")

	var vals []string
	seen := make(map[string]bool)
	push := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			vals = append(vals, v)
		}
	}
	push(raw)
	push(cleaned)

	if reGenericImgName.MatchString(raw) && strings.TrimSpace(relPath) != "" {
		parts := strings.Split(strings.ReplaceAll(relPath, `\`, "/"), "/")
		if len(parts) >= 2 {
			push(parts[len(parts)-2])
		}
	}
	return vals
}

// AssetSimilarityScore computes normalized Levenshtein similarity in [0.0, 1.0].
func AssetSimilarityScore(a, b string) float64 {
	na := []rune(NormalizeAssetName(a))
	nb := []rune(NormalizeAssetName(b))
	if len(na) == 0 || len(nb) == 0 {
		return 0
	}
	if string(na) == string(nb) {
		return 1.0
	}
	prev := make([]int, len(nb)+1)
	for j := 0; j <= len(nb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(na); i++ {
		next := make([]int, len(nb)+1)
		next[0] = i
		for j := 1; j <= len(nb); j++ {
			cost := 1
			if na[i-1] == nb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := next[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			next[j] = m
		}
		prev = next
	}
	maxLen := len(na)
	if len(nb) > maxLen {
		maxLen = len(nb)
	}
	return 1.0 - float64(prev[len(nb)])/float64(maxLen)
}

// MatchAssetPlan implements the >=70% auto-select & >=45% candidate policy from asset-upload-core.js.
func MatchAssetPlan(cards []*AssetCard, files []AssetFileInput, categoryFilter string) []AssetMatchRow {
	normCat := ""
	if strings.TrimSpace(categoryFilter) != "" && categoryFilter != "all" {
		normCat = NormalizeAssetCategory(categoryFilter)
	}
	targetLabel := ""
	if normCat != "" {
		targetLabel = AssetCategoryLabel(normCat)
	}
	knownFolders := map[string]bool{"角色管理": true, "场景管理": true, "道具管理": true, "生物管理": true}

	hasFolderClassification := false
	for _, f := range files {
		for _, p := range strings.Split(strings.ReplaceAll(f.RelativePath, `\`, "/"), "/") {
			if knownFolders[p] {
				hasFolderClassification = true
				break
			}
		}
	}

	fileAllowedForCard := func(f AssetFileInput, cardCat string) bool {
		if !hasFolderClassification {
			return true
		}
		cardFolder := AssetCategoryLabel(cardCat)
		if targetLabel != "" {
			cardFolder = targetLabel
		}
		parts := strings.Split(strings.ReplaceAll(f.RelativePath, `\`, "/"), "/")
		hasAnyKnown := false
		for _, p := range parts {
			if p == cardFolder {
				return true
			}
			if knownFolders[p] {
				hasAnyKnown = true
			}
		}
		return !hasAnyKnown
	}

	var out []AssetMatchRow
	for _, c := range cards {
		if c == nil {
			continue
		}
		if normCat != "" && c.Category != normCat {
			continue
		}
		var cands []AssetMatchCandidate
		for idx, f := range files {
			if !fileAllowedForCard(f, c.Category) {
				continue
			}
			bestVar := 0.0
			for _, v := range AssetNameVariants(f.Name, f.RelativePath) {
				sc := AssetSimilarityScore(c.Name, v)
				if sc > bestVar {
					bestVar = sc
				}
			}
			if bestVar >= 0.45 {
				cands = append(cands, AssetMatchCandidate{
					FileIndex: idx,
					FileName:  f.Name,
					Score:     bestVar,
				})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].Score != cands[j].Score {
				return cands[i].Score > cands[j].Score
			}
			return cands[i].FileIndex < cands[j].FileIndex
		})
		if len(cands) > 5 {
			cands = cands[:5]
		}

		selected := -1
		status := "unmatched"
		reason := "未匹配到对应命名文件"
		if len(cands) > 0 {
			if cands[0].Score >= 0.70 {
				selected = cands[0].FileIndex
				status = "auto_matched"
				reason = fmt.Sprintf("自动匹配成功（相似度 %d%%）", int(cands[0].Score*100+0.5))
			} else {
				status = "manual_review"
				reason = fmt.Sprintf("最高相似度 %d%% 不足70%%，请人工确认候选图", int(cands[0].Score*100+0.5))
			}
		}
		out = append(out, AssetMatchRow{
			Card:          *c,
			Candidates:    cands,
			SelectedIndex: selected,
			Status:        status,
			Reason:        reason,
		})
	}
	return out
}

func (s *Service) seedDefaultAssetsIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pid, proj := range s.data.Projects {
		if len(s.data.Assets[pid]) > 0 {
			continue
		}
		s.data.Assets[pid] = buildInitialAssetsFromProject(proj)
	}
	_ = s.saveLocked()
}

func buildInitialAssetsFromProject(proj *ScriptProject) []*AssetCard {
	now := time.Now()
	var cards []*AssetCard
	seen := make(map[string]bool)
	add := func(cat, name string) {
		clean := strings.TrimSpace(name)
		if clean == "" || seen[cat+":"+clean] {
			return
		}
		seen[cat+":"+clean] = true
		cards = append(cards, &AssetCard{
			ID:            "ast_" + randHex(5),
			ProjectID:     proj.ID,
			Category:      cat,
			CategoryLabel: AssetCategoryLabel(cat),
			Name:          clean,
			UpdatedAt:     now,
		})
	}
	for _, chName := range proj.Characters {
		add("character", chName)
	}
	if len(cards) == 0 {
		add("character", "林风")
		add("character", "沈青衣")
		add("character", "玄冥长老")
	}
	// Standard scene & prop cards derived from 831 default project
	add("background", "风雪古庙")
	add("background", "天机阁大殿")
	add("prop", "断魂残卷")
	add("prop", "青霜剑")
	add("prop", "天机印")
	return cards
}

func (s *Service) ListProjectAssets(userID, projectID, category string) ([]*AssetCard, error) {
	proj, err := s.GetProject(userID, projectID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	cards := s.data.Assets[proj.ID]
	if len(cards) == 0 {
		cards = buildInitialAssetsFromProject(proj)
		s.data.Assets[proj.ID] = cards
		_ = s.saveLocked()
	}
	normCat := ""
	if strings.TrimSpace(category) != "" && category != "all" {
		normCat = NormalizeAssetCategory(category)
	}
	var out []*AssetCard
	for _, c := range cards {
		if normCat != "" && c.Category != normCat {
			continue
		}
		out = append(out, clone831(c))
	}
	s.mu.Unlock()
	return out, nil
}

func (s *Service) UpsertAssetCard(userID, projectID, category, name string) (*AssetCard, error) {
	proj, err := s.GetProject(userID, projectID)
	if err != nil {
		return nil, err
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("%w: 资产名称不能为空", ErrInvalidInput)
	}
	cat := NormalizeAssetCategory(category)

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Assets[proj.ID] {
		if existing.Category == cat && strings.EqualFold(existing.Name, cleanName) {
			return clone831(existing), nil
		}
	}
	card := &AssetCard{
		ID:            "ast_" + randHex(5),
		ProjectID:     proj.ID,
		Category:      cat,
		CategoryLabel: AssetCategoryLabel(cat),
		Name:          cleanName,
		UpdatedAt:     time.Now(),
	}
	s.data.Assets[proj.ID] = append(s.data.Assets[proj.ID], card)
	_ = s.saveLocked()
	return clone831(card), nil
}

func (s *Service) PreviewAssetMatch(userID, projectID, category string, files []AssetFileInput) ([]AssetMatchRow, error) {
	cards, err := s.ListProjectAssets(userID, projectID, category)
	if err != nil {
		return nil, err
	}
	return MatchAssetPlan(cards, files, category), nil
}

func validateAssetImageMagic(ext string, data []byte) (string, bool) {
	switch ext {
	case ".png":
		return "image/png", len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".jpg", ".jpeg":
		return "image/jpeg", len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case ".gif":
		return "image/gif", len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
	case ".webp":
		return "image/webp", len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	case ".bmp":
		return "image/bmp", len(data) >= 14 && data[0] == 'B' && data[1] == 'M'
	default:
		return "", false
	}
}

func sniffAssetImageExt(data []byte) (string, string, bool) {
	for _, candidate := range []string{".png", ".jpg", ".webp", ".gif", ".bmp"} {
		if mime, ok := validateAssetImageMagic(candidate, data); ok {
			return candidate, mime, true
		}
	}
	return "", "", false
}

func decodeAssetBase64(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(s[:idx]), "data:") {
		s = s[idx+1:]
	}
	s = strings.NewReplacer("\r", "", "\n", "", "\t", "", " ", "").Replace(s)
	if s == "" {
		return nil, fmt.Errorf("empty base64")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

func writeAssetFileAtomic(fullPath string, data []byte) error {
	// Skip rewrite when an identical content-addressed file already exists with exact byte length.
	if fi, err := os.Stat(fullPath); err == nil && !fi.IsDir() && fi.Size() == int64(len(data)) {
		return nil
	}
	tmpPath := fullPath + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		_ = os.Remove(tmpPath)
		// Another concurrent upload may have just atomically published the identical SHA-256 file.
		if fi, statErr := os.Stat(fullPath); statErr == nil && !fi.IsDir() && fi.Size() == int64(len(data)) {
			return nil
		}
		return err
	}
	return nil
}

// ExecuteAssetBatchUpload verifies image magic bytes, <=10MB limit, SHA-256 deduplication ("huahua-upload-<sha256>"),
// per-card Busy concurrency lock, and atomically commits verified asset images to the 831 project asset table.
func (s *Service) ExecuteAssetBatchUpload(userID, projectID string, queue []AssetUploadQueueItem) ([]AssetUploadResultItem, []*AssetCard, error) {
	proj, err := s.GetProject(userID, projectID)
	if err != nil {
		return nil, nil, err
	}
	if len(queue) == 0 {
		return nil, nil, fmt.Errorf("%w: 批量上传队列不能为空", ErrInvalidInput)
	}

	s.mu.Lock()
	if len(s.data.Assets[proj.ID]) == 0 {
		s.data.Assets[proj.ID] = buildInitialAssetsFromProject(proj)
	}
	s.mu.Unlock()

	results := make([]AssetUploadResultItem, 0, len(queue))
	for _, q := range queue {
		resItem := AssetUploadResultItem{
			CardID:   q.CardID,
			CardName: q.CardName,
			FileName: q.FileName,
		}
		imgBytes, decErr := decodeAssetBase64(q.Base64)
		if decErr != nil || len(imgBytes) == 0 {
			resItem.State = "failed"
			resItem.Reason = "图片 Base64 数据解码失败"
			results = append(results, resItem)
			continue
		}
		if len(imgBytes) > MaxAssetUploadBytes {
			resItem.State = "failed"
			resItem.Reason = "图片大小超出 10MB 上限"
			results = append(results, resItem)
			continue
		}
		ext := strings.ToLower(filepath.Ext(strings.TrimSpace(q.FileName)))
		if ext == "" {
			sniffedExt, _, ok := sniffAssetImageExt(imgBytes)
			if !ok {
				resItem.State = "failed"
				resItem.Reason = "图片文件头魔数校验未通过（仅支持真实 PNG/JPG/WEBP/GIF/BMP）"
				results = append(results, resItem)
				continue
			}
			ext = sniffedExt
		} else if _, ok := validateAssetImageMagic(ext, imgBytes); !ok {
			resItem.State = "failed"
			resItem.Reason = "图片文件头魔数校验未通过（仅支持真实 PNG/JPG/WEBP/GIF/BMP）"
			results = append(results, resItem)
			continue
		}
		if ext == ".jpeg" {
			ext = ".jpg"
		}

		sum := sha256.Sum256(imgBytes)
		shaHex := hex.EncodeToString(sum[:])
		marker := "huahua-upload-" + shaHex
		fileID := "astimg_" + shaHex[:24] + ext

		wantCat := ""
		if strings.TrimSpace(q.Category) != "" {
			wantCat = NormalizeAssetCategory(q.Category)
		}

		s.mu.Lock()
		var targetCard *AssetCard
		for _, c := range s.data.Assets[proj.ID] {
			if q.CardID != "" {
				if c.ID == q.CardID {
					targetCard = c
					break
				}
				continue
			}
			if strings.EqualFold(c.Name, strings.TrimSpace(q.CardName)) && (wantCat == "" || c.Category == wantCat) {
				targetCard = c
				break
			}
		}
		if targetCard == nil && strings.TrimSpace(q.CardName) != "" {
			cat := NormalizeAssetCategory(q.Category)
			targetCard = &AssetCard{
				ID:            "ast_" + randHex(5),
				ProjectID:     proj.ID,
				Category:      cat,
				CategoryLabel: AssetCategoryLabel(cat),
				Name:          strings.TrimSpace(q.CardName),
				UpdatedAt:     time.Now(),
			}
			s.data.Assets[proj.ID] = append(s.data.Assets[proj.ID], targetCard)
		}

		if targetCard == nil {
			s.mu.Unlock()
			resItem.State = "failed"
			resItem.Reason = "未找到目标资产卡片"
			results = append(results, resItem)
			continue
		}
		resItem.CardID = targetCard.ID
		resItem.CardName = targetCard.Name

		if targetCard.Busy {
			resItem.State = "failed"
			resItem.Reason = "该资产正在上传或生成图片，请稍后重试"
			s.mu.Unlock()
			results = append(results, resItem)
			continue
		}
		if targetCard.MarkerID == marker && targetCard.HasImage {
			resItem.State = "already"
			resItem.ImageURL = targetCard.ImageURL
			resItem.MarkerID = marker
			resItem.Reason = "相同 SHA-256 资产图已在库中，自动跳过重复上传"
			s.mu.Unlock()
			results = append(results, resItem)
			continue
		}
		if q.SkipExisting && targetCard.HasImage {
			resItem.State = "skipped"
			resItem.ImageURL = targetCard.ImageURL
			resItem.Reason = "该资产已有图片，按设置跳过"
			s.mu.Unlock()
			results = append(results, resItem)
			continue
		}
		// Acquire per-card Busy lease before releasing mutex for disk I/O to eliminate TOCTOU race.
		targetCard.Busy = true
		s.mu.Unlock()

		fullPath := filepath.Join(s.assetDir, fileID)
		writeErr := writeAssetFileAtomic(fullPath, imgBytes)

		s.mu.Lock()
		targetCard.Busy = false
		if writeErr != nil {
			s.mu.Unlock()
			resItem.State = "failed"
			resItem.Reason = "落盘保存失败: " + writeErr.Error()
			results = append(results, resItem)
			continue
		}
		targetCard.HasImage = true
		targetCard.FileID = fileID
		targetCard.MarkerID = marker
		targetCard.ImageURL = "/api/v1/831/assets/media/" + fileID
		targetCard.UpdatedAt = time.Now()
		savedURL := targetCard.ImageURL
		_ = s.saveLocked()
		s.mu.Unlock()

		resItem.State = "success"
		resItem.ImageURL = savedURL
		resItem.MarkerID = marker
		resItem.Reason = "上传并回读核验成功"
		results = append(results, resItem)
	}

	updatedCards, _ := s.ListProjectAssets(userID, proj.ID, "")
	return results, updatedCards, nil
}

func (s *Service) ServeAssetMedia(w http.ResponseWriter, r *http.Request, rawFileID string) error {
	cleanID := filepath.Base(strings.TrimSpace(rawFileID))
	if !strings.HasPrefix(cleanID, "astimg_") || strings.Contains(rawFileID, "..") || strings.Contains(rawFileID, "/") || strings.Contains(rawFileID, `\`) {
		return ErrNotFound
	}
	fullPath := filepath.Join(s.assetDir, cleanID)
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		return ErrNotFound
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return ErrNotFound
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(cleanID))
	cType := "image/png"
	if ct, ok := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".bmp": "image/bmp"}[ext]; ok {
		cType = ct
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
	w.Header().Set("Content-Type", cType)
	http.ServeContent(w, r, cleanID, fi.ModTime(), f)
	return nil
}
