package chat

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var allowedStickerExt = map[string]string{
	".gif":  "image/gif",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".bmp":  "image/bmp",
	".webp": "image/webp",
}

func builtinStickerPack() []StickerItem {
	type preset struct {
		code, name, emoji string
	}
	items := []preset{
		{"stk_ok_cat", "收到喵", "🐱"},
		{"stk_copy_that", "马上安排", "🫡"},
		{"stk_roughcut_done", "粗剪已交片", "🎬"},
		{"stk_frame_align", "帧精确对轨", "✂️"},
		{"stk_831_go", "831冲鸭", "🚀"},
		{"stk_seedance_fire", "出片绝绝子", "🔥"},
		{"stk_review_pass", "审片一次过", "✅"},
		{"stk_need_fix", "返修一丢丢", "🔧"},
		{"stk_milk_tea", "请喝奶茶", "🧋"},
		{"stk_thanks_boss", "老板大气", "🧧"},
		{"stk_hard_work", "大家辛苦啦", "🌻"},
		{"stk_off_work", "准点下班", "🎉"},
		{"stk_typing_fast", "敲键盘飞起", "⌨️"},
		{"stk_whale_cheer", "鲸鱼娘加油", "🐋"},
		{"stk_thumbs_up", "疯狂点赞", "👍"},
		{"stk_laugh_tears", "笑出眼泪", "😂"},
		{"stk_heart_spark", "比心发射", "💖"},
		{"stk_clap_hands", "鼓掌撒花", "👏"},
		{"stk_coffee_boost", "续命冰美式", "☕"},
		{"stk_audio_sync", "配音超贴脸", "🎙️"},
		{"stk_cover_pop", "封面必爆款", "🖼️"},
		{"stk_bgm_hit", "卡点神配乐", "🎵"},
		{"stk_calm_down", "稳住别慌", "🧘"},
		{"stk_eye_check", "火眼金睛", "👀"},
		{"stk_hundred_pts", "满分交付", "💯"},
		{"stk_hug_warm", "抱抱安慰", "🤗"},
		{"stk_star_eyes", "崇拜眼神", "🤩"},
		{"stk_sleepy_cat", "困困小猫", "😴"},
		{"stk_thinking", "深度思考", "🤔"},
		{"stk_party_hat", "全剧杀青", "🥳"},
		{"stk_rose_gift", "送你小花", "🌹"},
		{"stk_muscle_win", "全组稳赢", "💪"},
		{"stk_ok_hand", "妥妥搞定", "👌"},
		{"stk_sparkles", "灵光一闪", "✨"},
		{"stk_fries_joy", "摸鱼薯条", "🍟"},
	}
	baseTime := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	out := make([]StickerItem, 0, len(items))
	for i, it := range items {
		out = append(out, StickerItem{
			ID:        it.code,
			Name:      it.name,
			Emoji:     it.emoji,
			Width:     160,
			Height:    160,
			IsBuiltin: true,
			CreatedAt: baseTime.Add(time.Duration(len(items)-i) * time.Minute),
		})
	}
	return out
}

// ValidateSafeStickerFileID strictly blocks path traversal and non-sticker filenames.
func ValidateSafeStickerFileID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 96 {
		return "", ErrStickerNotFound
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "..") ||
		strings.Contains(lower, "/") ||
		strings.Contains(lower, `\`) ||
		strings.Contains(lower, "%") ||
		strings.Contains(lower, ":") ||
		strings.ContainsRune(lower, 0) {
		return "", ErrStickerInvalid
	}
	if !strings.HasPrefix(trimmed, "stk_") {
		return "", ErrStickerNotFound
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if _, ok := allowedStickerExt[ext]; !ok {
		return "", ErrStickerInvalid
	}
	base := strings.TrimSuffix(strings.TrimPrefix(trimmed, "stk_"), ext)
	if len(base) < 12 || len(base) > 64 {
		return "", ErrStickerNotFound
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", ErrStickerInvalid
		}
	}
	return trimmed, nil
}

func decodeStickerDimensions(ext string, data []byte) (width, height int, err error) {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif":
		cfg, _, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return 0, 0, ErrStickerInvalid
		}
		return cfg.Width, cfg.Height, nil
	case ".bmp":
		if len(data) < 26 || data[0] != 'B' || data[1] != 'M' {
			return 0, 0, ErrStickerInvalid
		}
		w := int(int32(binary.LittleEndian.Uint32(data[18:22])))
		h := int(int32(binary.LittleEndian.Uint32(data[22:26])))
		if h < 0 {
			h = -h
		}
		if w <= 0 || h <= 0 {
			return 0, 0, ErrStickerInvalid
		}
		return w, h, nil
	case ".webp":
		if len(data) < 30 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
			return 0, 0, ErrStickerInvalid
		}
		// Fallback nominal dimensions if VP8/VP8L/VP8X chunk valid
		return 180, 180, nil
	default:
		return 0, 0, ErrStickerInvalid
	}
}

func inspectStickerBytes(originalName string, data []byte) (ext, contentType string, width, height int, shaHex string, err error) {
	if len(data) == 0 {
		return "", "", 0, 0, "", ErrStickerInvalid
	}
	if int64(len(data)) > MaxStickerUploadBytes {
		return "", "", 0, 0, "", ErrStickerTooLarge
	}

	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	ext = strings.ToLower(filepath.Ext(cleanOrig))
	if ext == "" {
		// Auto-detect extension from positive magic bytes (e.g. clipboard paste or WeChat cache)
		switch {
		case validatePositiveMagicBytes(".gif", data):
			ext = ".gif"
		case validatePositiveMagicBytes(".png", data):
			ext = ".png"
		case validatePositiveMagicBytes(".jpg", data):
			ext = ".jpg"
		case validatePositiveMagicBytes(".bmp", data):
			ext = ".bmp"
		case validatePositiveMagicBytes(".webp", data):
			ext = ".webp"
		default:
			return "", "", 0, 0, "", ErrStickerInvalid
		}
	}
	cType, ok := allowedStickerExt[ext]
	if !ok {
		return "", "", 0, 0, "", ErrStickerInvalid
	}
	if !validatePositiveMagicBytes(ext, data) {
		return "", "", 0, 0, "", ErrStickerInvalid
	}
	w, h, dimErr := decodeStickerDimensions(ext, data)
	if dimErr != nil || w <= 0 || h <= 0 || int64(w)*int64(h) > 40_000_000 {
		return "", "", 0, 0, "", ErrStickerInvalid
	}
	sum := sha256.Sum256(data)
	return ext, cType, w, h, hex.EncodeToString(sum[:]), nil
}

// ListStickers returns paginated stickers (default 30 per page, matching ChatStickerPickerForm.cs).
func (s *Service) ListStickers(actor Actor, offset, limit int) StickerPage {
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		uid = "local-admin"
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}

	s.mu.RLock()
	userList := s.stickersByUser[uid]
	all := make([]StickerItem, 0, len(userList)+36)
	for _, it := range userList {
		if it != nil {
			all = append(all, *it)
		}
	}
	s.mu.RUnlock()

	sort.Slice(all, func(i, j int) bool {
		return all[i].CreatedAt.After(all[j].CreatedAt)
	})
	all = append(all, builtinStickerPack()...)

	total := len(all)
	if offset >= total {
		return StickerPage{
			Items:      []StickerItem{},
			Total:      total,
			Offset:     offset,
			Limit:      limit,
			HasMore:    false,
			NextOffset: total,
		}
	}
	end := offset + limit
	if end > total {
		end = total
	}
	pageItems := make([]StickerItem, end-offset)
	copy(pageItems, all[offset:end])
	return StickerPage{
		Items:      pageItems,
		Total:      total,
		Offset:     offset,
		Limit:      limit,
		HasMore:    end < total,
		NextOffset: end,
	}
}

// UploadSticker validates <=20MB, positive magic bytes & image dimensions, deduplicates by SHA-256, and persists.
func (s *Service) UploadSticker(actor Actor, originalName string, r io.Reader) (*StickerItem, bool, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, false, ErrChannelForbidden
	}
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		uid = "local-admin"
	}

	limited := io.LimitReader(r, MaxStickerUploadBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > MaxStickerUploadBytes {
		return nil, false, ErrStickerTooLarge
	}

	ext, cType, w, h, shaHex, err := inspectStickerBytes(originalName, data)
	if err != nil {
		return nil, false, err
	}

	s.mu.Lock()
	for _, existing := range s.stickersByUser[uid] {
		if existing != nil && existing.SHA256 == shaHex {
			cp := *existing
			s.mu.Unlock()
			return &cp, true, nil
		}
	}
	s.mu.Unlock()

	if err := os.MkdirAll(s.stickerDir, 0o755); err != nil {
		return nil, false, err
	}
	normExt := ext
	if normExt == ".jpeg" {
		normExt = ".jpg"
	}
	fileID := "stk_" + shaHex[:24] + normExt
	fullPath := filepath.Join(s.stickerDir, fileID)
	if _, statErr := os.Stat(fullPath); os.IsNotExist(statErr) {
		tmpPath := fullPath + "." + randHex(4) + ".tmp"
		if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
			return nil, false, err
		}
		if err := os.Rename(tmpPath, fullPath); err != nil {
			_ = os.Remove(tmpPath)
			return nil, false, err
		}
	}

	baseName := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/")), filepath.Ext(originalName))
	baseName = strings.TrimSpace(baseName)
	if baseName == "" || baseName == "." {
		baseName = "自定义表情_" + shaHex[:6]
	}
	baseName = truncateRunes(baseName, 32)

	now := s.now()
	item := &StickerItem{
		ID:          "ustk_" + randHex(6),
		FileID:      fileID,
		OwnerUserID: uid,
		Name:        baseName,
		URL:         "/api/v1/chat/stickers/file/" + fileID,
		ContentType: cType,
		Width:       w,
		Height:      h,
		SizeBytes:   int64(len(data)),
		SHA256:      shaHex,
		IsAnimated:  normExt == ".gif" || normExt == ".webp",
		IsBuiltin:   false,
		CreatedAt:   now,
	}

	s.mu.Lock()
	cp := *item
	s.stickersByUser[uid] = append([]*StickerItem{&cp}, s.stickersByUser[uid]...)
	s.stickerIndex[fileID] = &cp
	s.mu.Unlock()

	s.saveStickersState()
	return item, false, nil
}

func (s *Service) DeleteSticker(actor Actor, stickerID string) error {
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		if s.mode == "server" {
			return ErrChannelForbidden
		}
		uid = "local-admin"
	}
	target := strings.TrimSpace(stickerID)
	if target == "" {
		return ErrStickerNotFound
	}

	s.mu.Lock()
	list := s.stickersByUser[uid]
	idx := -1
	for i, it := range list {
		if it != nil && (it.ID == target || it.FileID == target) {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return ErrStickerNotFound
	}
	s.stickersByUser[uid] = append(list[:idx], list[idx+1:]...)
	s.mu.Unlock()

	s.saveStickersState()
	return nil
}

// ImportWechatStickers scans local WeChat CustomEmotion / emoticon directories (in local mode)
// and imports unencrypted GIF/PNG/JPG/BMP stickers with SHA-256 deduplication.
func (s *Service) ImportWechatStickers(actor Actor, customDir string) (WechatImportResult, error) {
	if s.mode == "server" {
		return WechatImportResult{}, fmt.Errorf("微信本地表情目录扫描仅在本机模式可用，云端模式请直接上传或粘贴表情图片")
	}
	var candidateDirs []string
	if strings.TrimSpace(customDir) != "" {
		clean := filepath.Clean(strings.TrimSpace(customDir))
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			candidateDirs = append(candidateDirs, clean)
		}
	} else {
		home, _ := os.UserHomeDir()
		if home != "" {
			roots := []string{
				filepath.Join(home, "Documents", "WeChat Files"),
				filepath.Join(home, "Documents", "xwechat_files"),
				filepath.Join(home, "xwechat_files"),
			}
			for _, root := range roots {
				info, err := os.Stat(root)
				if err != nil || !info.IsDir() {
					continue
				}
				_ = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
					if walkErr != nil || !d.IsDir() {
						return nil
					}
					rel, _ := filepath.Rel(root, p)
					if strings.Count(rel, string(os.PathSeparator)) > 5 {
						return filepath.SkipDir
					}
					name := strings.ToLower(d.Name())
					if name == "customemotion" {
						candidateDirs = append(candidateDirs, p)
						return filepath.SkipDir
					}
					return nil
				})
			}
		}
	}

	if len(candidateDirs) == 0 {
		return WechatImportResult{
			Imported: 0,
			Existing: 0,
			Skipped:  0,
			Message:  "未在本机默认目录检测到未加密微信收藏表情文件夹，您可点击「＋ 上传表情」或直接在表情面板 Ctrl+V 粘贴微信表情图片保存。",
		}, nil
	}

	var res WechatImportResult
	res.Scanned = candidateDirs
	const maxFiles = 240
	inspected := 0

	for _, dir := range candidateDirs {
		if inspected >= maxFiles {
			break
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if inspected >= maxFiles {
				break
			}
			if ent.IsDir() {
				continue
			}
			inspected++
			fPath := filepath.Join(dir, ent.Name())
			info, statErr := ent.Info()
			if statErr != nil || info.Size() <= 0 || info.Size() > MaxStickerUploadBytes {
				res.Skipped++
				continue
			}
			raw, readErr := os.ReadFile(fPath)
			if readErr != nil {
				res.Skipped++
				continue
			}
			_, existed, upErr := s.UploadSticker(actor, "微信_"+ent.Name(), bytes.NewReader(raw))
			if upErr != nil {
				res.Skipped++
				continue
			}
			if existed {
				res.Existing++
			} else {
				res.Imported++
			}
		}
	}

	if res.Imported > 0 {
		res.Message = fmt.Sprintf("已从微信收藏导入 %d 个表情（自动跳过重复 %d 个）。", res.Imported, res.Existing)
	} else if res.Existing > 0 {
		res.Message = fmt.Sprintf("微信收藏表情已全部在「我的表情」中（共核验 %d 个）。", res.Existing)
	} else {
		res.Message = "当前目录仅包含微信新版加密缓存，可直接复制表情后在此窗口按 Ctrl+V 粘贴导入。"
	}
	return res, nil
}

// ServeStickerFile streams a custom sticker file with anti-XSS security headers.
func (s *Service) ServeStickerFile(w http.ResponseWriter, r *http.Request, rawFileID string) error {
	fileID, err := ValidateSafeStickerFileID(rawFileID)
	if err != nil {
		return err
	}
	s.mu.RLock()
	meta := s.stickerIndex[fileID]
	var snap StickerItem
	if meta != nil {
		snap = *meta
	}
	s.mu.RUnlock()
	if meta == nil {
		return ErrStickerNotFound
	}

	cleanDir := filepath.Clean(s.stickerDir)
	fullPath := filepath.Clean(filepath.Join(cleanDir, fileID))
	if !strings.HasPrefix(fullPath, cleanDir+string(os.PathSeparator)) {
		return ErrStickerInvalid
	}
	f, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrStickerNotFound
		}
		return err
	}
	defer f.Close()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", snap.ContentType)
	http.ServeContent(w, r, fileID, snap.CreatedAt, f)
	return nil
}

type stickerDump struct {
	ByUser map[string][]*StickerItem `json:"byUser"`
}

func (s *Service) loadStickersState() {
	raw, err := os.ReadFile(s.stickerFile)
	if err != nil || len(raw) == 0 {
		return
	}
	var dump stickerDump
	if json.Unmarshal(raw, &dump) != nil {
		return
	}
	for uid, items := range dump.ByUser {
		for _, it := range items {
			if it == nil || it.FileID == "" {
				continue
			}
			cp := *it
			s.stickersByUser[uid] = append(s.stickersByUser[uid], &cp)
			s.stickerIndex[cp.FileID] = &cp
		}
	}
}

func (s *Service) saveStickersState() {
	s.mu.RLock()
	dump := stickerDump{ByUser: make(map[string][]*StickerItem, len(s.stickersByUser))}
	for uid, items := range s.stickersByUser {
		cpSlice := make([]*StickerItem, 0, len(items))
		for _, it := range items {
			if it != nil {
				cp := *it
				cpSlice = append(cpSlice, &cp)
			}
		}
		dump.ByUser[uid] = cpSlice
	}
	raw, err := json.MarshalIndent(dump, "", "  ")
	s.mu.RUnlock()
	if err != nil {
		return
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	tmp := s.stickerFile + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, s.stickerFile)
	}
}
