package studio

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ============================================================================
// 5. Personal & Team Memo (个人与团队备忘录 · OwnerUserID 403 Isolation)
// ============================================================================

type MemoAttachment struct {
	FileID       string    `json:"fileId"`
	MemoID       string    `json:"memoId"`
	OwnerUserID  string    `json:"ownerUserId"`
	OriginalName string    `json:"originalName"`
	ContentType  string    `json:"contentType"`
	Kind         string    `json:"kind"` // image | pdf
	SizeBytes    int64     `json:"sizeBytes"`
	URL          string    `json:"url"`
	CreatedAt    time.Time `json:"createdAt"`
}

type MemoItem struct {
	ID          string            `json:"id"`
	OwnerUserID string            `json:"ownerUserId"`
	OwnerName   string            `json:"ownerName"`
	Title       string            `json:"title"`
	Content     string            `json:"content"`
	ContentHTML string            `json:"contentHtml,omitempty"`
	Format      string            `json:"format,omitempty"` // markdown | richtext
	Tags        []string          `json:"tags"`
	Pinned      bool              `json:"pinned"`
	Shared      bool              `json:"shared"`
	SharedAt    *time.Time        `json:"sharedAt,omitempty"`
	ShareNote   string            `json:"shareNote,omitempty"`
	Rev         int64             `json:"rev"`
	DeletedAt   *time.Time        `json:"deletedAt,omitempty"`
	Attachments []*MemoAttachment `json:"attachments"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

var memoAllowedExts = map[string]struct {
	contentType string
	kind        string
}{
	".png":  {contentType: "image/png", kind: "image"},
	".jpg":  {contentType: "image/jpeg", kind: "image"},
	".jpeg": {contentType: "image/jpeg", kind: "image"},
	".gif":  {contentType: "image/gif", kind: "image"},
	".webp": {contentType: "image/webp", kind: "image"},
	".bmp":  {contentType: "image/bmp", kind: "image"},
	".pdf":  {contentType: "application/pdf", kind: "pdf"},
	".docx": {contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", kind: "file"},
	".xlsx": {contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", kind: "file"},
	".pptx": {contentType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", kind: "file"},
	".zip":  {contentType: "application/zip", kind: "file"},
	".txt":  {contentType: "text/plain; charset=utf-8", kind: "file"},
	".md":   {contentType: "text/markdown; charset=utf-8", kind: "file"},
	".csv":  {contentType: "text/csv; charset=utf-8", kind: "file"},
	".mp3":  {contentType: "audio/mpeg", kind: "audio"},
	".wav":  {contentType: "audio/wav", kind: "audio"},
	".mp4":  {contentType: "video/mp4", kind: "video"},
}

func validateMemoMagicBytes(ext string, data []byte) bool {
	switch ext {
	case ".png":
		return len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".jpg", ".jpeg":
		return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case ".gif":
		return len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
	case ".webp":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	case ".bmp":
		return len(data) >= 14 && data[0] == 'B' && data[1] == 'M'
	case ".pdf":
		return len(data) >= 5 && bytes.Equal(data[:5], []byte("%PDF-"))
	case ".docx", ".xlsx", ".pptx", ".zip":
		return len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && (data[2] == 0x03 || data[2] == 0x05 || data[2] == 0x07)
	case ".wav":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	case ".mp3":
		return len(data) >= 3 && (bytes.Equal(data[:3], []byte("ID3")) || (data[0] == 0xff && (data[1]&0xe0) == 0xe0))
	case ".mp4":
		return len(data) >= 8 && bytes.Equal(data[4:8], []byte("ftyp"))
	case ".txt", ".md", ".csv":
		// Reject binary NUL bytes
		return len(data) > 0 && !bytes.ContainsRune(data, 0)
	default:
		return false
	}
}

func canReadMemo(mode string, actor Actor, m *MemoItem) bool {
	if m.Shared {
		return true
	}
	if mode != "server" {
		return true
	}
	// Strict Red-Line: In --mode server, private memos (!Shared) are strictly isolated by OwnerUserID!
	// Even other users (or admins without explicit sharing) get 403 Forbidden!
	return actor.UserID != "" && m.OwnerUserID == actor.UserID
}

func canWriteMemo(mode string, actor Actor, m *MemoItem) bool {
	if mode != "server" {
		return true
	}
	return actor.UserID != "" && m.OwnerUserID == actor.UserID
}

func (s *Service) ListMemos(actor Actor, scope, tagFilter, query string) []*MemoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sc := strings.ToLower(strings.TrimSpace(scope)) // "mine" | "team" | "all"
	tag := strings.TrimSpace(tagFilter)
	q := strings.ToLower(strings.TrimSpace(query))

	var out []*MemoItem
	for _, m := range s.data.Memos {
		if m == nil || m.DeletedAt != nil {
			continue
		}
		if !canReadMemo(s.mode, actor, m) {
			continue
		}
		if sc == "mine" && s.mode == "server" && m.OwnerUserID != actor.UserID {
			continue
		}
		if sc == "team" && !m.Shared {
			continue
		}
		if tag != "" {
			matchedTag := false
			for _, t := range m.Tags {
				if strings.EqualFold(t, tag) {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(m.Title + "\n" + m.Content + "\n" + strings.Join(m.Tags, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, cloneJSON(m))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) GetMemo(actor Actor, memoID string) (*MemoItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.data.Memos[strings.TrimSpace(memoID)]
	if !ok {
		return nil, ErrStudioNotFound
	}
	if !canReadMemo(s.mode, actor, m) {
		return nil, ErrStudioForbidden
	}
	return cloneJSON(m), nil
}

type SaveMemoRequest struct {
	ID             string   `json:"id,omitempty"`
	Title          string   `json:"title"`
	Content        string   `json:"content"`
	ContentHTML    string   `json:"contentHtml,omitempty"`
	Format         string   `json:"format,omitempty"`
	Tags           []string `json:"tags"`
	Pinned         *bool    `json:"pinned,omitempty"`
	ExpectedRev    int64    `json:"expectedRev,omitempty"`
	StrictConflict bool     `json:"strictConflict,omitempty"`
}

func memoAttachmentMarkdownLine(att *MemoAttachment) string {
	if att == nil {
		return ""
	}
	if att.Kind == "image" {
		return fmt.Sprintf("![%s](%s)", att.OriginalName, att.URL)
	}
	if att.Kind == "pdf" {
		return fmt.Sprintf("[📄 %s](%s)", att.OriginalName, att.URL)
	}
	return fmt.Sprintf("[📎 %s](%s)", att.OriginalName, att.URL)
}

func mergeMissingAttachmentsIntoContent(content string, atts []*MemoAttachment, staleRev bool, now time.Time) string {
	if len(atts) == 0 {
		return content
	}
	merged := content
	for _, att := range atts {
		if att == nil || att.URL == "" {
			continue
		}
		// Always preserve attachments if this save came from a stale revision (e.g. 650ms debounce race!)
		// or if the attachment was uploaded within the last 15 seconds.
		recentUpload := !att.CreatedAt.IsZero() && now.Sub(att.CreatedAt) <= 15*time.Second
		if !staleRev && !recentUpload {
			continue
		}
		if !strings.Contains(merged, att.URL) {
			line := memoAttachmentMarkdownLine(att)
			if line != "" {
				merged = strings.TrimRight(merged, "\n")
				if merged != "" {
					merged += "\n\n"
				}
				merged += line + "\n"
			}
		}
	}
	return merged
}

func (s *Service) SaveMemo(actor Actor, req SaveMemoRequest) (*MemoItem, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	title := strings.TrimSpace(req.Title)
	content := req.Content
	if title == "" {
		firstLine := strings.TrimSpace(strings.Split(content, "\n")[0])
		firstLine = strings.TrimLeft(firstLine, "#*>- ")
		if len([]rune(firstLine)) > 36 {
			firstLine = string([]rune(firstLine)[:36])
		}
		title = defaultStr(firstLine, "未命名备忘录")
	}

	var cleanTags []string
	seen := make(map[string]bool)
	for _, t := range req.Tags {
		ct := strings.TrimSpace(t)
		if ct != "" && !seen[strings.ToLower(ct)] {
			seen[strings.ToLower(ct)] = true
			cleanTags = append(cleanTags, ct)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	if strings.TrimSpace(req.ID) != "" {
		m, ok := s.data.Memos[strings.TrimSpace(req.ID)]
		if !ok {
			return nil, ErrStudioNotFound
		}
		if !canWriteMemo(s.mode, actor, m) {
			return nil, ErrStudioForbidden
		}
		staleRev := req.ExpectedRev > 0 && req.ExpectedRev < m.Rev
		if staleRev && req.StrictConflict {
			return nil, fmt.Errorf("%w: 当前版本 rev=%d，提交基线 rev=%d", ErrMemoConflict, m.Rev, req.ExpectedRev)
		}
		// Atomic merge guard: never wipe out freshly inserted image/PDF attachments on debounce save race!
		mergedContent := mergeMissingAttachmentsIntoContent(content, m.Attachments, staleRev, now)

		m.Title = title
		m.Content = mergedContent
		if req.ContentHTML != "" || req.Format == "richtext" {
			m.ContentHTML = req.ContentHTML
		}
		if strings.TrimSpace(req.Format) != "" {
			m.Format = strings.TrimSpace(req.Format)
		}
		if req.Tags != nil {
			m.Tags = cleanTags
		}
		if req.Pinned != nil {
			m.Pinned = *req.Pinned
		}
		m.Rev++
		m.UpdatedAt = now
		_ = s.saveLocked()
		return cloneJSON(m), nil
	}

	uid := defaultStr(actor.UserID, "local-admin")
	m := &MemoItem{
		ID:          "memo_" + randHex(8),
		OwnerUserID: uid,
		OwnerName:   defaultStr(actor.DisplayName, uid),
		Title:       title,
		Content:     content,
		ContentHTML: req.ContentHTML,
		Format:      defaultStr(req.Format, "markdown"),
		Tags:        cleanTags,
		Pinned:      req.Pinned != nil && *req.Pinned,
		Rev:         1,
		Attachments: []*MemoAttachment{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.data.Memos[m.ID] = m
	_ = s.saveLocked()
	return cloneJSON(m), nil
}

func (s *Service) SetMemoShared(actor Actor, memoID string, shared bool, shareNote string) (*MemoItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.data.Memos[strings.TrimSpace(memoID)]
	if !ok {
		return nil, ErrStudioNotFound
	}
	if !canWriteMemo(s.mode, actor, m) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()
	m.Shared = shared
	if shared {
		m.SharedAt = &now
		m.ShareNote = strings.TrimSpace(shareNote)
	} else {
		m.SharedAt = nil
		m.ShareNote = ""
	}
	m.UpdatedAt = now
	_ = s.saveLocked()
	return cloneJSON(m), nil
}

func (s *Service) DeleteMemo(actor Actor, memoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.data.Memos[strings.TrimSpace(memoID)]
	if !ok {
		return ErrStudioNotFound
	}
	if !canWriteMemo(s.mode, actor, m) {
		return ErrStudioForbidden
	}
	for _, att := range m.Attachments {
		delete(s.data.MemoMedia, att.FileID)
		_ = os.Remove(filepath.Join(s.mediaDir, att.FileID))
	}
	delete(s.data.Memos, m.ID)
	return s.saveLocked()
}

func (s *Service) UploadMemoAttachment(actor Actor, memoID, originalName string, r io.Reader) (*MemoAttachment, *MemoItem, error) {
	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	ext := strings.ToLower(filepath.Ext(cleanOrig))
	spec, ok := memoAllowedExts[ext]
	if !ok {
		return nil, nil, ErrMediaInvalid
	}

	// Read first 512 bytes for magic-byte inspection without buffering 100MB in RAM!
	headBuf := make([]byte, 512)
	headN, headErr := io.ReadFull(r, headBuf)
	if headErr != nil && headErr != io.EOF && headErr != io.ErrUnexpectedEOF {
		return nil, nil, headErr
	}
	headData := headBuf[:headN]
	if len(headData) == 0 {
		return nil, nil, ErrMediaInvalid
	}
	if !validateMemoMagicBytes(ext, headData) {
		return nil, nil, ErrMediaInvalid
	}

	// Validate memo existence & permission before streaming up to 100MB to disk.
	s.mu.RLock()
	mCheck, exists := s.data.Memos[strings.TrimSpace(memoID)]
	var canWrite bool
	if exists && mCheck != nil {
		canWrite = canWriteMemo(s.mode, actor, mCheck)
	}
	s.mu.RUnlock()
	if !exists || mCheck == nil {
		return nil, nil, ErrStudioNotFound
	}
	if !canWrite {
		return nil, nil, ErrStudioForbidden
	}

	fileID := "matt_" + randHex(10) + ext
	fullPath := filepath.Join(s.mediaDir, fileID)
	tmpPath := fullPath + "." + randHex(4) + ".tmp"
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	cleanupTmp := func() {
		_ = outFile.Close()
		_ = os.Remove(tmpPath)
	}

	writtenHead, wErr := outFile.Write(headData)
	if wErr != nil {
		cleanupTmp()
		return nil, nil, wErr
	}
	totalWritten := int64(writtenHead)
	if headErr == nil {
		copyBuf := make([]byte, 256*1024)
		remainingLimit := MaxMemoAttachmentBytes - totalWritten + 1
		nRest, copyErr := io.CopyBuffer(outFile, io.LimitReader(r, remainingLimit), copyBuf)
		if copyErr != nil {
			cleanupTmp()
			return nil, nil, copyErr
		}
		totalWritten += nRest
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, nil, err
	}
	if totalWritten > MaxMemoAttachmentBytes {
		_ = os.Remove(tmpPath)
		return nil, nil, ErrMediaTooLarge
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	m, exists := s.data.Memos[strings.TrimSpace(memoID)]
	if !exists || m == nil {
		_ = os.Remove(fullPath)
		return nil, nil, ErrStudioNotFound
	}
	if !canWriteMemo(s.mode, actor, m) {
		_ = os.Remove(fullPath)
		return nil, nil, ErrStudioForbidden
	}

	now := time.Now()
	att := &MemoAttachment{
		FileID:       fileID,
		MemoID:       m.ID,
		OwnerUserID:  m.OwnerUserID,
		OriginalName: defaultStr(cleanOrig, fileID),
		ContentType:  spec.contentType,
		Kind:         spec.kind,
		SizeBytes:    totalWritten,
		URL:          "/api/v1/studio/memos/media/" + fileID,
		CreatedAt:    now,
	}
	m.Attachments = append(m.Attachments, att)
	line := memoAttachmentMarkdownLine(att)
	if line != "" && !strings.Contains(m.Content, att.URL) {
		trimmed := strings.TrimRight(m.Content, "\n")
		if trimmed != "" {
			m.Content = trimmed + "\n\n" + line + "\n"
		} else {
			m.Content = line + "\n"
		}
	}
	m.Rev++
	m.UpdatedAt = now
	s.data.MemoMedia[fileID] = att
	_ = s.saveLocked()
	return cloneJSON(att), cloneJSON(m), nil
}

func (s *Service) ServeMemoAttachment(w http.ResponseWriter, r *http.Request, actor Actor, rawFileID string) error {
	trimmed := strings.TrimSpace(rawFileID)
	if trimmed == "" || strings.ContainsAny(trimmed, `/\:%`) || strings.Contains(trimmed, "..") || !strings.HasPrefix(trimmed, "matt_") {
		return ErrMediaInvalid
	}
	s.mu.RLock()
	att, ok := s.data.MemoMedia[trimmed]
	var memo *MemoItem
	if ok {
		memo = s.data.Memos[att.MemoID]
	}
	var attSnap MemoAttachment
	var allowed bool
	if ok && memo != nil {
		attSnap = *att
		allowed = canReadMemo(s.mode, actor, memo)
	}
	s.mu.RUnlock()

	if !ok || memo == nil {
		return ErrStudioNotFound
	}
	if !allowed {
		return ErrStudioForbidden
	}

	cleanDir := filepath.Clean(s.mediaDir)
	fullPath := filepath.Clean(filepath.Join(cleanDir, trimmed))
	if !strings.HasPrefix(fullPath, cleanDir+string(os.PathSeparator)) {
		return ErrMediaInvalid
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()

	safeDispName := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(defaultStr(attSnap.OriginalName, trimmed))
	encodedDispName := url.PathEscape(safeDispName)

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Type", attSnap.ContentType)

	// CRITICAL FIX: Never emit 'sandbox' in CSP for PDF/image previews — Chromium/Edge PDF Viewer
	// refuses to render PDFs inside sandboxed responses! Use safe inline disposition + MIME allowlist instead.
	switch attSnap.Kind {
	case "pdf":
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'self'; frame-ancestors 'self'")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, safeDispName, encodedDispName))
	case "image":
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; frame-ancestors 'self'")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, safeDispName, encodedDispName))
	case "audio", "video":
		w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; frame-ancestors 'self'")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, safeDispName, encodedDispName))
	default:
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeDispName, encodedDispName))
	}
	http.ServeContent(w, r, trimmed, attSnap.CreatedAt, f)
	return nil
}

// ============================================================================
// 6. Drama Metrics Daily Report (剧集数据日报 · 5.5.98 V4.1/V4.3 Iron Rules)
// ============================================================================

type DramaSnapshot struct {
	Date                  string    `json:"date"` // YYYY-MM-DD
	Favorites             *int64    `json:"favorites,omitempty"`
	Heat                  *int64    `json:"heat,omitempty"`
	Likes                 *int64    `json:"likes,omitempty"`
	Reservations          *int64    `json:"reservations,omitempty"`
	ReservationUnverified bool      `json:"reservationUnverified,omitempty"`
	// PlayCount is preserved on disk for historical data integrity,
	// but omitted from standard client views & exports per V4.1 rule unless verified!
	PlayCount             *int64    `json:"playCount,omitempty"`
	PlayCountVerified     bool      `json:"playCountVerified,omitempty"`
	RankLabel             string    `json:"rankLabel,omitempty"`
	SourcePlatform        string    `json:"sourcePlatform,omitempty"`
	MatchedURL            string    `json:"matchedUrl,omitempty"`
	UpdatedAt             time.Time `json:"updatedAt"`
}

type DramaEntry struct {
	ID             string           `json:"id"`
	Key            string           `json:"key"` // Canonical: <Title>#S<Season>
	Group          string           `json:"group"`
	Title          string           `json:"title"`
	Season         int              `json:"season"`
	ShareLink      string           `json:"shareLink,omitempty"`
	ReservationURL string           `json:"reservationUrl,omitempty"`
	CoverURL       string           `json:"coverUrl,omitempty"`
	SeriesID       string           `json:"seriesId,omitempty"`
	SourcePlatform string           `json:"sourcePlatform,omitempty"`
	RankLabel      string           `json:"rankLabel,omitempty"`
	ReleaseDate    string           `json:"releaseDate,omitempty"` // YYYY-MM-DD
	RenewalDate    string           `json:"renewalDate,omitempty"` // YYYY-MM-DD (版权/投放续期到期日)
	SourceTitle    string           `json:"sourceTitle,omitempty"`
	LastFetchError string           `json:"lastFetchError,omitempty"`
	LastFetchedAt  *time.Time       `json:"lastFetchedAt,omitempty"`
	Snapshots      []*DramaSnapshot `json:"snapshots"`
	CreatedAt      time.Time        `json:"createdAt"`
	UpdatedAt      time.Time        `json:"updatedAt"`
}

func canonicalDramaKey(title string, season int) string {
	clean := strings.TrimSpace(title)
	if season <= 0 {
		season = 1
	}
	return fmt.Sprintf("%s#S%d", clean, season)
}

// sanitizeDramaForView enforces 5.5.98 V4.1: hide unverified PlayCount field by default while never deleting it on disk!
func sanitizeDramaForView(d *DramaEntry, showUnverifiedPlayCount bool) *DramaEntry {
	cp := cloneJSON(d)
	if !showUnverifiedPlayCount {
		for _, snap := range cp.Snapshots {
			if !snap.PlayCountVerified {
				snap.PlayCount = nil
			}
		}
	}
	sort.Slice(cp.Snapshots, func(i, j int) bool {
		return cp.Snapshots[i].Date < cp.Snapshots[j].Date
	})
	return cp
}

func (s *Service) ListDramaMetrics(groupFilter string, showUnverifiedPlayCount bool) []*DramaEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	gf := strings.TrimSpace(groupFilter)
	var out []*DramaEntry
	for _, d := range s.data.Dramas {
		if gf != "" && gf != "all" && d.Group != gf {
			continue
		}
		out = append(out, sanitizeDramaForView(d, showUnverifiedPlayCount))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].Season < out[j].Season
	})
	return out
}

type RecordDramaSnapshotInput struct {
	Group                  string `json:"group"`
	Title                  string `json:"title"`
	Season                 int    `json:"season"`
	ShareLink              string `json:"shareLink,omitempty"`
	Date                   string `json:"date"` // YYYY-MM-DD
	Favorites              *int64 `json:"favorites,omitempty"`
	Heat                   *int64 `json:"heat,omitempty"`
	Reservations           *int64 `json:"reservations,omitempty"`
	MissingReservationZero bool   `json:"missingReservationZero"` // V4.2/V4.3: record 0 + mark "未核验" when reservation is absent
}

func (s *Service) RecordDramaSnapshot(in RecordDramaSnapshotInput) (*DramaEntry, bool, error) {
	title, explicitSeason := normalizeDramaTitleAndSeason(in.Title, in.Season)
	if title == "" {
		return nil, false, fmt.Errorf("%w: 完整剧名不能为空", ErrStudioBadInput)
	}
	if explicitSeason <= 0 {
		return nil, false, fmt.Errorf("%w: 必须提供明确的季数 (如 第1季、第2季)", ErrStudioBadInput)
	}
	dateStr := strings.TrimSpace(in.Date)
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	entry, createdNew := s.upsertDramaSnapshotLocked(in.Group, title, explicitSeason, in.ShareLink, dateStr, in.Favorites, in.Heat, in.Reservations, in.MissingReservationZero)
	_ = s.saveLocked()
	return sanitizeDramaForView(entry, false), createdNew, nil
}

func (s *Service) upsertDramaSnapshotLocked(group, title string, season int, shareLink, dateStr string, fav, heat, resv *int64, missingResvZero bool) (*DramaEntry, bool) {
	key := canonicalDramaKey(title, season)
	now := time.Now()
	var target *DramaEntry
	for _, d := range s.data.Dramas {
		if d.Key == key {
			target = d
			break
		}
	}
	createdNew := false
	if target == nil {
		createdNew = true
		target = &DramaEntry{
			ID:        "drm_" + randHex(8),
			Key:       key,
			Group:     defaultStr(group, "连载主力剧"),
			Title:     title,
			Season:    season,
			ShareLink: strings.TrimSpace(shareLink),
			Snapshots: []*DramaSnapshot{},
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.data.Dramas[target.ID] = target
	} else {
		if strings.TrimSpace(group) != "" {
			target.Group = strings.TrimSpace(group)
		}
		// 5.5.97 rule: never overwrite saved ShareLink with an empty string!
		if strings.TrimSpace(shareLink) != "" {
			target.ShareLink = strings.TrimSpace(shareLink)
		}
	}

	// Same-day same-drama+season deduplication & merge (never delete historical snapshots!)
	var daySnap *DramaSnapshot
	for _, snap := range target.Snapshots {
		if snap.Date == dateStr {
			daySnap = snap
			break
		}
	}
	if daySnap == nil {
		daySnap = &DramaSnapshot{
			Date:      dateStr,
			UpdatedAt: now,
		}
		target.Snapshots = append(target.Snapshots, daySnap)
	}

	if fav != nil {
		v := *fav
		daySnap.Favorites = &v
	}
	if heat != nil {
		v := *heat
		daySnap.Heat = &v
	}
	if resv != nil {
		v := *resv
		daySnap.Reservations = &v
		daySnap.ReservationUnverified = false
	} else if missingResvZero && daySnap.Reservations == nil {
		zero := int64(0)
		daySnap.Reservations = &zero
		daySnap.ReservationUnverified = true
	}
	daySnap.UpdatedAt = now
	target.UpdatedAt = now

	sort.Slice(target.Snapshots, func(i, j int) bool {
		return target.Snapshots[i].Date < target.Snapshots[j].Date
	})
	return target, createdNew
}

var (
	reSeasonCN  = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十百]+)\s*季`)
	reSeasonEn  = regexp.MustCompile(`(?i)\bS([0-9]{1,2})\b`)
	reMetricFav = regexp.MustCompile(`(?:收藏|追剧)\s*[:：=]?\s*([0-9]+(?:\.[0-9]+)?\s*[万亿wW]?)`)
	reMetricHt  = regexp.MustCompile(`热度\s*[:：=]?\s*([0-9]+(?:\.[0-9]+)?\s*[万亿wW]?)`)
	reMetricRsv = regexp.MustCompile(`预约\s*[:：=]?\s*([0-9]+(?:\.[0-9]+)?\s*[万亿wW]?)`)
	reDateISO   = regexp.MustCompile(`\b(20[0-9]{2}-[0-9]{2}-[0-9]{2})\b`)
)

func parseChineseInt(raw string) int {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	digits := map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	if raw == "十" {
		return 10
	}
	runes := []rune(raw)
	if len(runes) == 1 {
		return digits[runes[0]]
	}
	if len(runes) == 2 && runes[0] == '十' {
		return 10 + digits[runes[1]]
	}
	if len(runes) == 2 && runes[1] == '十' {
		return digits[runes[0]] * 10
	}
	if len(runes) == 3 && runes[1] == '十' {
		return digits[runes[0]]*10 + digits[runes[2]]
	}
	return 0
}

func normalizeDramaTitleAndSeason(rawTitle string, explicitSeason int) (string, int) {
	t := strings.TrimSpace(rawTitle)
	season := explicitSeason
	if m := reSeasonCN.FindStringSubmatch(t); len(m) == 2 {
		parsed := parseChineseInt(m[1])
		if season <= 0 && parsed > 0 {
			season = parsed
		}
		t = strings.TrimSpace(reSeasonCN.ReplaceAllString(t, ""))
	} else if m := reSeasonEn.FindStringSubmatch(t); len(m) == 2 {
		parsed, _ := strconv.Atoi(m[1])
		if season <= 0 && parsed > 0 {
			season = parsed
		}
		t = strings.TrimSpace(reSeasonEn.ReplaceAllString(t, ""))
	}
	t = strings.Trim(t, "《》「」【】-—·:：,， ")
	return t, season
}

func parseMetricCount(raw string) (*int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "未核验" {
		return nil, false
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "亿"):
		mult = 100_000_000
		s = strings.TrimSpace(strings.TrimSuffix(s, "亿"))
	case strings.HasSuffix(s, "万"), strings.HasSuffix(strings.ToLower(s), "w"):
		mult = 10_000
		s = strings.TrimSpace(strings.TrimRight(s, "万wW"))
	}
	s = strings.ReplaceAll(s, ",", "")
	val, err := strconv.ParseFloat(s, 64)
	if err != nil || val < 0 {
		return nil, false
	}
	out := int64(math.Round(val * mult))
	return &out, true
}

type BatchImportResult struct {
	ImportedLines int           `json:"importedLines"`
	NewDramas     int           `json:"newDramas"`
	MergedDays    int           `json:"mergedDays"`
	SkippedLines  []string      `json:"skippedLines,omitempty"`
	Dramas        []*DramaEntry `json:"dramas"`
}

func (s *Service) ImportDramaMetricsBatch(rawText, defaultDate, defaultGroup string, missingResvZero bool) (*BatchImportResult, error) {
	if strings.TrimSpace(rawText) == "" {
		return nil, fmt.Errorf("%w: 导入内容不能为空", ErrStudioBadInput)
	}
	dateFallback := defaultStr(defaultDate, time.Now().Format("2006-01-02"))
	groupFallback := defaultStr(defaultGroup, "连载主力剧")

	s.mu.Lock()
	defer s.mu.Unlock()

	res := &BatchImportResult{}
	lines := strings.Split(strings.ReplaceAll(rawText, "\r\n", "\n"), "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Skip CSV header row
		if strings.Contains(line, "剧名") && (strings.Contains(line, "热度") || strings.Contains(line, "收藏")) {
			continue
		}

		// Format A: CSV row (date,title,season,favorites,heat,reservations OR title,season,favorites,heat,reservations)
		if strings.Contains(line, ",") || strings.Contains(line, "\t") {
			sep := ","
			if strings.Contains(line, "\t") && !strings.Contains(line, ",") {
				sep = "\t"
			}
			cols := strings.Split(line, sep)
			if len(cols) >= 4 {
				idx := 0
				rowDate := dateFallback
				if reDateISO.MatchString(strings.TrimSpace(cols[0])) {
					rowDate = strings.TrimSpace(cols[0])
					idx = 1
				}
				if len(cols)-idx >= 3 {
					rawTitle := cols[idx]
					rawSeason, _ := strconv.Atoi(strings.TrimSpace(cols[idx+1]))
					title, season := normalizeDramaTitleAndSeason(rawTitle, rawSeason)
					if title != "" && season > 0 {
						var fav, heat, resv *int64
						if len(cols) > idx+2 {
							fav, _ = parseMetricCount(cols[idx+2])
						}
						if len(cols) > idx+3 {
							heat, _ = parseMetricCount(cols[idx+3])
						}
						if len(cols) > idx+4 {
							resv, _ = parseMetricCount(cols[idx+4])
						}
						_, isNew := s.upsertDramaSnapshotLocked(groupFallback, title, season, "", rowDate, fav, heat, resv, missingResvZero)
						res.ImportedLines++
						if isNew {
							res.NewDramas++
						} else {
							res.MergedDays++
						}
						continue
					}
				}
			}
		}

		// Format B: Natural language line (e.g. "杀手第五季 收藏5.7万 热度3884万")
		rowDate := dateFallback
		if dm := reDateISO.FindStringSubmatch(line); len(dm) == 2 {
			rowDate = dm[1]
			line = strings.Replace(line, dm[1], " ", 1)
		}
		var fav, heat, resv *int64
		if m := reMetricFav.FindStringSubmatch(line); len(m) == 2 {
			fav, _ = parseMetricCount(m[1])
			line = reMetricFav.ReplaceAllString(line, " ")
		}
		if m := reMetricHt.FindStringSubmatch(line); len(m) == 2 {
			heat, _ = parseMetricCount(m[1])
			line = reMetricHt.ReplaceAllString(line, " ")
		}
		if m := reMetricRsv.FindStringSubmatch(line); len(m) == 2 {
			resv, _ = parseMetricCount(m[1])
			line = reMetricRsv.ReplaceAllString(line, " ")
		}

		title, season := normalizeDramaTitleAndSeason(line, 0)
		if title == "" || season <= 0 || (fav == nil && heat == nil && resv == nil) {
			res.SkippedLines = append(res.SkippedLines, rawLine)
			continue
		}
		_, isNew := s.upsertDramaSnapshotLocked(groupFallback, title, season, "", rowDate, fav, heat, resv, missingResvZero)
		res.ImportedLines++
		if isNew {
			res.NewDramas++
		} else {
			res.MergedDays++
		}
	}

	_ = s.saveLocked()

	var all []*DramaEntry
	for _, d := range s.data.Dramas {
		all = append(all, sanitizeDramaForView(d, false))
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Key < all[j].Key })
	res.Dramas = all
	return res, nil
}

func (s *Service) ExportDramaMetricsCSV() ([]byte, error) {
	dramas := s.ListDramaMetrics("", false)
	var buf bytes.Buffer
	// Write UTF-8 BOM so Excel opens Chinese characters cleanly
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"分组", "完整剧名", "季数", "快照日期", "收藏数", "热度值", "预约数", "预约口径状态"})
	for _, d := range dramas {
		for _, snap := range d.Snapshots {
			favStr := "-"
			if snap.Favorites != nil {
				favStr = strconv.FormatInt(*snap.Favorites, 10)
			}
			heatStr := "-"
			if snap.Heat != nil {
				heatStr = strconv.FormatInt(*snap.Heat, 10)
			}
			resvStr := "-"
			resvState := "已核验"
			if snap.Reservations != nil {
				resvStr = strconv.FormatInt(*snap.Reservations, 10)
				if snap.ReservationUnverified {
					resvState = "未核验(缺失记0)"
				}
			} else {
				resvState = "未采集"
			}
			_ = cw.Write([]string{
				sanitizeCSVCell(d.Group),
				sanitizeCSVCell(d.Title),
				sanitizeCSVCell(fmt.Sprintf("第%d季", d.Season)),
				sanitizeCSVCell(snap.Date),
				favStr,
				heatStr,
				resvStr,
				sanitizeCSVCell(resvState),
			})
		}
	}
	cw.Flush()
	return buf.Bytes(), cw.Error()
}

// --- Seed Initial Realistic Data ---

func (s *Service) seedDefaultsIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	now := time.Now()
	today := now.Format("2006-01-02")
	d1 := now.AddDate(0, 0, -2).Format("2006-01-02")
	d2 := now.AddDate(0, 0, -1).Format("2006-01-02")

	if len(s.data.Dramas) == 0 {
		i64 := func(v int64) *int64 { return &v }
		legacyPlay := int64(98500000)
		dA, _ := s.upsertDramaSnapshotLocked("连载主力剧", "绝色生娇", 1, "https://hongguo.demo/jueshengjiao-s1", d1, i64(540), i64(13200000), nil, true)
		// Seed a historical unverified playCount on disk to prove V4.1 hides it while preserving it!
		if len(dA.Snapshots) > 0 {
			dA.Snapshots[0].PlayCount = &legacyPlay
			dA.Snapshots[0].PlayCountVerified = false
		}
		s.upsertDramaSnapshotLocked("连载主力剧", "绝色生娇", 1, "", d2, i64(585), i64(13900000), nil, true)
		s.upsertDramaSnapshotLocked("连载主力剧", "绝色生娇", 1, "", today, i64(612), i64(14530000), nil, true)

		s.upsertDramaSnapshotLocked("连载主力剧", "杀手", 5, "https://hongguo.demo/killer-s5", d1, i64(52000), i64(36100000), nil, true)
		s.upsertDramaSnapshotLocked("连载主力剧", "杀手", 5, "", d2, i64(54800), i64(37450000), nil, true)
		s.upsertDramaSnapshotLocked("连载主力剧", "杀手", 5, "", today, i64(57000), i64(38840000), nil, true)

		s.upsertDramaSnapshotLocked("待播预约季", "杀手", 6, "https://hongguo.demo/killer-s6", d2, nil, nil, i64(168000), false)
		s.upsertDramaSnapshotLocked("待播预约季", "杀手", 6, "", today, nil, nil, i64(176000), false)

		s.upsertDramaSnapshotLocked("新剧追踪", "开局捡了把噬魂刀", 1, "", d2, i64(1620), i64(15800000), nil, true)
		s.upsertDramaSnapshotLocked("新剧追踪", "开局捡了把噬魂刀", 1, "", today, i64(1971), i64(17080000), nil, true)
		changed = true
	}

	if len(s.data.Memos) == 0 && s.mode == "local" {
		sharedAt := now
		m1 := &MemoItem{
			ID:          "memo_seed_team",
			OwnerUserID: "local-admin",
			OwnerName:   "本机创作者",
			Title:       "【团队规范】通用831专用分镜7.2版与粗剪交付清单",
			Content:     "### 831 生产与成片核对规范\n- **模板要求**：时长统计与定时续点统一选择 `通用831专用分镜7.2版`，末秒必须清晰标注（如 `0—6.5秒`）。\n- **参考图上限**：单镜头参考图不超过 `9` 张，超出将自动预检拦截。\n- **成片规格**：第 2–10 集保持 150–179 秒，横屏统一 `2560×1440` 2K 输出。",
			Tags:        []string{"团队规范", "831分镜", "成片交付"},
			Pinned:      true,
			Shared:      true,
			SharedAt:    &sharedAt,
			ShareNote:   "全组置顶制作标准",
			Attachments: []*MemoAttachment{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		m2 := &MemoItem{
			ID:          "memo_seed_priv",
			OwnerUserID: "local-admin",
			OwnerName:   "本机创作者",
			Title:       "个人排期随手记 · 第34集打戏返修点",
			Content:     "- 34-2 第 4 镜头火花特效偏弱，需补 Seedance 2.0 剑刃碰撞粒子提示词\n- 34-3 补录沈青衣清冷御姐音色 2 句对白",
			Tags:        []string{"个人待办", "打戏返修"},
			Pinned:      false,
			Shared:      false,
			Attachments: []*MemoAttachment{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		s.data.Memos[m1.ID] = m1
		s.data.Memos[m2.ID] = m2
		changed = true
	}

	if len(s.data.DailyTasks) == 0 && s.mode == "local" {
		t1 := &DailyWorkTask{
			ID:                 "dw_seed_1",
			Date:               today,
			AssigneeID:         "local-admin",
			AssigneeName:       "本机创作者",
			Title:              "《风雪断魂刀》第34~36集 831 分镜时长核验与粗剪对齐",
			Detail:             "核对 34-1 至 36-3 共 9 个片段末秒时长，导出 9:16 剪映双语草稿",
			DramaName:          "风雪断魂刀",
			Priority:           "high",
			CheckedAt:          &now,
			MorningSubmittedAt: &now,
			UpdatedAt:          now,
		}
		t1.recomputeStatus()
		s.data.DailyTasks[t1.ID] = t1
		changed = true
	}

	if len(s.data.RegistryItems) == 0 {
		yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
		nextWeek := now.AddDate(0, 0, 5).Format("2006-01-02")
		r1 := &DramaRegistryItem{
			ID:                "reg_seed_1",
			Title:             "风雪断魂刀",
			Season:            1,
			TotalEpisodes:     80,
			DeliveredEpisodes: 36,
			AssetArtist:       "苏沐晴",
			Animator:          "陈子昂",
			Reviewer:          "林组长",
			Stage:             "review",
			StageLabel:        "审片中",
			DueDate:           nextWeek,
			Notes:             "主力武侠漫剧，第 34-36 集进入逐帧审片",
			CreatedBy:         "系统初始化",
			UpdatedAt:         now,
		}
		r2 := &DramaRegistryItem{
			ID:                "reg_seed_2",
			Title:             "绝色生娇",
			Season:            2,
			TotalEpisodes:     60,
			DeliveredEpisodes: 18,
			AssetArtist:       "周小棠",
			Animator:          "李星楠",
			Reviewer:          "张蓉蓉",
			Stage:             "roughcut",
			StageLabel:        "粗剪中",
			DueDate:           yesterday,
			IsOverdue:         true,
			Notes:             "第 19-25 集待补配音波形对齐（逾期提醒演示）",
			CreatedBy:         "系统初始化",
			UpdatedAt:         now,
		}
		s.data.RegistryItems[r1.ID] = r1
		s.data.RegistryItems[r2.ID] = r2
		changed = true
	}

	if len(s.data.ReviewSessions) == 0 {
		_, tc1 := formatFrameTimecode(1420, 30)
		_, tc2 := formatFrameTimecode(4860, 30)
		sess := &ReviewSession{
			ID:           "rev_seed_ep01",
			OwnerUserID:  "local-admin",
			DramaTitle:   "风雪断魂刀",
			EpisodeLabel: "第01集·风雪破庙审片",
			VideoPath:    "",
			FPS:          30,
			Annotations: []*ReviewAnnotation{
				{
					ID:          "ann_seed_1",
					TimestampMs: 1420,
					FrameNumber: 43,
					Timecode:    tc1,
					Category:    "画面细节",
					Content:     "拔剑瞬间刀锋寒光角度略偏，建议补一帧冲击闪光强化力量感",
					AuthorID:    "local-admin",
					AuthorName:  "林组长",
					Status:      "pending_fix",
					StatusLabel: "待修改",
					CreatedAt:   now,
					UpdatedAt:   now,
				},
				{
					ID:           "ann_seed_2",
					TimestampMs:  4860,
					FrameNumber:  146,
					Timecode:     tc2,
					Category:     "字幕核对",
					Content:      "“寒冰之冠”字幕入点提前了 4 帧，已对齐重导",
					AuthorID:     "local-admin",
					AuthorName:   "陈子昂",
					Status:       "fixed",
					StatusLabel:  "已返修",
					RevisionNote: "已在花花分轨时间线对齐第146帧",
					CreatedAt:    now,
					UpdatedAt:    now,
				},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.data.ReviewSessions[sess.ID] = sess
		changed = true
	}

	if changed {
		_ = s.saveLocked()
	}
}
