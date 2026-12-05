package chat

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type allowedMediaSpec struct {
	contentType string
	defaultKind string
}

var allowedExtMap = map[string]allowedMediaSpec{
	// Safe raster images (SVG is strictly excluded to prevent Stored XSS!)
	".png":  {contentType: "image/png", defaultKind: "image"},
	".jpg":  {contentType: "image/jpeg", defaultKind: "image"},
	".jpeg": {contentType: "image/jpeg", defaultKind: "image"},
	".gif":  {contentType: "image/gif", defaultKind: "image"},
	".webp": {contentType: "image/webp", defaultKind: "image"},
	".bmp":  {contentType: "image/bmp", defaultKind: "image"},

	// Safe video containers
	".mp4":  {contentType: "video/mp4", defaultKind: "video"},
	".m4v":  {contentType: "video/mp4", defaultKind: "video"},
	".mov":  {contentType: "video/quicktime", defaultKind: "video"},
	".webm": {contentType: "video/webm", defaultKind: "video"},

	// Safe voice / audio containers
	".wav": {contentType: "audio/wav", defaultKind: "voice"},
	".mp3": {contentType: "audio/mpeg", defaultKind: "voice"},
	".m4a": {contentType: "audio/mp4", defaultKind: "voice"},
	".aac": {contentType: "audio/aac", defaultKind: "voice"},
	".ogg": {contentType: "audio/ogg", defaultKind: "voice"},
}

// ValidateSafeMediaFileID strictly blocks path traversal (../, \, /, encoded dots, null bytes).
func ValidateSafeMediaFileID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 96 {
		return "", ErrMediaNotFound
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "..") ||
		strings.Contains(lower, "/") ||
		strings.Contains(lower, `\`) ||
		strings.Contains(lower, "%") ||
		strings.Contains(lower, ":") ||
		strings.ContainsRune(lower, 0) {
		return "", ErrMediaInvalid
	}
	if !strings.HasPrefix(trimmed, "med_") {
		return "", ErrMediaNotFound
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if _, ok := allowedExtMap[ext]; !ok {
		return "", ErrMediaInvalid
	}
	base := strings.TrimSuffix(strings.TrimPrefix(trimmed, "med_"), ext)
	if len(base) < 8 || len(base) > 40 {
		return "", ErrMediaNotFound
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", ErrMediaInvalid
		}
	}
	return trimmed, nil
}

// validatePositiveMagicBytes enforces strict positive binary header signatures per extension,
// defeating <img onerror>, whitespace-padded HTML/JS, ZIP polyglots, PE/ELF binaries, and plain text.
func validatePositiveMagicBytes(ext string, data []byte) bool {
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
	case ".wav":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	case ".ogg":
		return len(data) >= 4 && bytes.Equal(data[:4], []byte("OggS"))
	case ".webm":
		return len(data) >= 4 && bytes.Equal(data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3})
	case ".mp4", ".m4v", ".mov", ".m4a":
		if len(data) < 12 {
			return false
		}
		boxSize := binary.BigEndian.Uint32(data[:4])
		boxType := string(data[4:8])
		if boxType == "ftyp" {
			return boxSize >= 8 && boxSize <= 4096
		}
		switch boxType {
		case "moov", "mdat", "wide", "free", "skip":
			return boxSize == 0 || boxSize == 1 || (boxSize >= 8 && uint64(boxSize) <= uint64(len(data))*16+4096)
		default:
			return false
		}
	case ".mp3", ".aac":
		if len(data) >= 3 && bytes.Equal(data[:3], []byte("ID3")) {
			return true
		}
		return len(data) >= 2 && data[0] == 0xff && (data[1]&0xe0) == 0xe0
	default:
		return false
	}
}

func inspectAndClassifyMedia(originalName, requestedKind string, data []byte) (ext, contentType, mediaKind string, err error) {
	if len(data) == 0 {
		return "", "", "", ErrMediaInvalid
	}
	if int64(len(data)) > MaxMediaUploadBytes {
		return "", "", "", ErrMediaTooLarge
	}

	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	ext = strings.ToLower(filepath.Ext(cleanOrig))
	spec, ok := allowedExtMap[ext]
	if !ok {
		return "", "", "", ErrMediaInvalid
	}

	// Positive binary magic-byte whitelist verification at offset 0
	if !validatePositiveMagicBytes(ext, data) {
		return "", "", "", ErrMediaInvalid
	}

	contentType = spec.contentType
	kind := strings.ToLower(strings.TrimSpace(requestedKind))
	switch kind {
	case "image", "video", "voice", "sticker":
		mediaKind = kind
	default:
		mediaKind = spec.defaultKind
	}

	// Browser MediaRecorder often produces .webm Opus audio for voice bubbles
	if ext == ".webm" && mediaKind == "voice" {
		contentType = "audio/webm"
	}
	return ext, contentType, mediaKind, nil
}

// SaveMedia validates size, positive magic-bytes, and channel permissions before persisting to mediaDir.
func (s *Service) SaveMedia(actor Actor, channelID, originalName, requestedKind string, durationSec float64, transcript string, r io.Reader) (*MediaMeta, error) {
	normChannel, err := s.AuthorizeChannel(actor, channelID)
	if err != nil {
		return nil, err
	}

	limited := io.LimitReader(r, MaxMediaUploadBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxMediaUploadBytes {
		return nil, ErrMediaTooLarge
	}

	ext, contentType, mediaKind, err := inspectAndClassifyMedia(originalName, requestedKind, data)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(s.mediaDir, 0o755); err != nil {
		return nil, err
	}

	fileID := "med_" + randHex(12) + ext
	fullPath := filepath.Join(s.mediaDir, fileID)
	tmpPath := fullPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	if cleanOrig == "" || cleanOrig == "." || cleanOrig == "/" {
		cleanOrig = fileID
	}
	if len([]rune(cleanOrig)) > 120 {
		cleanOrig = string([]rune(cleanOrig)[:120])
	}
	cleanTranscript := strings.TrimSpace(transcript)
	if len([]rune(cleanTranscript)) > 500 {
		cleanTranscript = string([]rune(cleanTranscript)[:500])
	}

	now := time.Now()
	meta := &MediaMeta{
		FileID:       fileID,
		ChannelID:    normChannel,
		UploaderID:   actor.UserID,
		MediaKind:    mediaKind,
		OriginalName: cleanOrig,
		ContentType:  contentType,
		SizeBytes:    int64(len(data)),
		DurationSec:  durationSec,
		Transcript:   cleanTranscript,
		URL:          "/api/v1/chat/media/" + fileID,
		CreatedAt:    now,
	}

	s.mu.Lock()
	metaCopy := *meta
	s.media[fileID] = &metaCopy
	s.mu.Unlock()

	s.appendJournal(journalRecord{
		Op:    "media",
		Media: meta,
	})
	return meta, nil
}

// ServeMedia streams an uploaded chat attachment with Range support, nosniff + strict CSP, and channel authorization.
func (s *Service) ServeMedia(w http.ResponseWriter, r *http.Request, actor Actor, rawFileID string) error {
	fileID, err := ValidateSafeMediaFileID(rawFileID)
	if err != nil {
		return err
	}

	s.mu.RLock()
	meta := s.media[fileID]
	var metaSnap MediaMeta
	if meta != nil {
		metaSnap = *meta
	}
	s.mu.RUnlock()

	if meta == nil {
		return ErrMediaNotFound
	}

	// Enforce private channel isolation on media attachments!
	if _, authErr := s.AuthorizeChannel(actor, metaSnap.ChannelID); authErr != nil {
		return ErrMediaForbidden
	}

	cleanDir := filepath.Clean(s.mediaDir)
	fullPath := filepath.Clean(filepath.Join(cleanDir, fileID))
	if !strings.HasPrefix(fullPath, cleanDir+string(os.PathSeparator)) {
		return ErrMediaInvalid
	}

	f, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrMediaNotFound
		}
		return err
	}
	defer f.Close()

	// Mandatory anti-XSS security headers
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", metaSnap.ContentType)

	http.ServeContent(w, r, fileID, metaSnap.CreatedAt, f)
	return nil
}
