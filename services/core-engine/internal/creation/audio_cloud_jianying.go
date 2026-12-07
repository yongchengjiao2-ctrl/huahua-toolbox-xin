package creation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 9. Cloud Shared Audio & SFX Library + True Lossless Jianying Pro Integration
// ============================================================================

const (
	maxCloudAudioUploadBytes = 50 << 20 // 50 MiB hard upload limit
	jianyingCopyBufBytes     = 8 << 20  // 8 MiB streaming buffer for draft resource copy
)

var (
	cloudUploadAudioExts = map[string]string{
		".mp3":  "audio/mpeg",
		".wav":  "audio/wav",
		".m4a":  "audio/mp4",
		".flac": "audio/flac",
		".ogg":  "audio/ogg",
		".aac":  "audio/aac",
	}
	reValidCloudAudioID = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,64}$`)

	cloudAudioCategories = []string{
		"全部",
		"逆袭高燃",
		"悬疑反转",
		"虐心情感",
		"甜宠搞笑",
		"古风仙侠",
		"打斗音效",
		"转场音效",
		"环境音",
		"热剧同款",
	}
)

type CloudAudioTrack struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	Artist              string   `json:"artist,omitempty"`
	Kind                string   `json:"kind"`     // 音乐 | 音效
	Category            string   `json:"category"` // 逆袭高燃 | 悬疑反转 | 虐心情感 | 甜宠搞笑 | 古风仙侠 | 打斗音效 | 转场音效 | 环境音 | 热剧同款
	Market              string   `json:"market"`   // domestic | overseas | all
	DramaRef            string   `json:"dramaRef,omitempty"`
	BPM                 int      `json:"bpm,omitempty"`
	Tags                []string `json:"tags,omitempty"`
	Extension           string   `json:"extension"` // MP3 | WAV | M4A | FLAC | OGG | AAC
	MimeType            string   `json:"mimeType,omitempty"`
	DurationSeconds     float64  `json:"durationSeconds"`
	SampleRate          int      `json:"sampleRate,omitempty"`
	FileSizeBytes       int64    `json:"fileSizeBytes"`
	SHA256              string   `json:"sha256"`
	FileName            string   `json:"fileName,omitempty"` // controlled internal name "<id>.<ext>"
	OriginalFileName    string   `json:"originalFileName,omitempty"`
	Visibility          string   `json:"visibility,omitempty"` // "public" | "local" (empty/legacy treated as "public")
	UploaderID          string   `json:"uploaderId,omitempty"`
	UploadedBy          string   `json:"uploadedBy"`
	UploadedByName      string   `json:"uploadedByName,omitempty"`
	UploadedAt          string   `json:"uploadedAt"`
	DownloadCount       int      `json:"downloadCount"`
	JianyingImportCount int      `json:"jianyingImportCount"`
	StreamURL           string   `json:"streamUrl"`
	DownloadURL         string   `json:"downloadUrl"`
}

type cloudAudioCatalogDisk struct {
	UpdatedAt string            `json:"updatedAt"`
	Items     []CloudAudioTrack `json:"items"`
}

type CloudAudioQueryOptions struct {
	Query        string
	Kind         string // 全部 | 音乐 | 音效
	Category     string
	Market       string // all | domestic | overseas
	Sort         string // newest | downloads | jianying
	Page         int
	PageSize     int
	CallerUserID string
	IsAdmin      bool
}

type CloudAudioPage struct {
	Items      []CloudAudioTrack `json:"items"`
	Total      int               `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"pageSize"`
	TotalPages int               `json:"totalPages"`
	Meta       map[string]any    `json:"meta"`
}

type CloudAudioUploadMeta struct {
	Title      string
	Artist     string
	Kind       string
	Category   string
	Market     string
	DramaRef   string
	BPM        int
	Tags       []string
	Visibility string
}

type CloudPushLocalRequest struct {
	TrackID    string   `json:"trackId,omitempty"`
	FilePath   string   `json:"filePath,omitempty"`
	Title      string   `json:"title,omitempty"`
	Artist     string   `json:"artist,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Category   string   `json:"category,omitempty"`
	Market     string   `json:"market,omitempty"`
	DramaRef   string   `json:"dramaRef,omitempty"`
	BPM        int      `json:"bpm,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Visibility string   `json:"visibility,omitempty"`
	UserID     string   `json:"userId,omitempty"`
}

// Per-DataDir thread-safe cloud audio store registry (avoids adding fields to Service in service.go).
type cloudAudioStore struct {
	mu      sync.RWMutex
	dir     string
	loaded  bool
	catalog cloudAudioCatalogDisk
}

var (
	cloudStoresMu sync.Mutex
	cloudStores   = map[string]*cloudAudioStore{}
)

func (s *Service) audioCloudDir() string {
	dataDir := filepath.Dir(filepath.Clean(s.stateDir))
	return filepath.Join(dataDir, "audio-cloud")
}

func (s *Service) cloudStore() *cloudAudioStore {
	dir := filepath.Clean(s.audioCloudDir())
	key := strings.ToLower(dir)
	cloudStoresMu.Lock()
	defer cloudStoresMu.Unlock()
	st, ok := cloudStores[key]
	if !ok {
		st = &cloudAudioStore{dir: dir}
		cloudStores[key] = st
	}
	return st
}

func (st *cloudAudioStore) catalogFile() string {
	return filepath.Join(st.dir, "catalog.json")
}

func (st *cloudAudioStore) filesDir() string {
	return filepath.Join(st.dir, "files")
}

func (st *cloudAudioStore) ensureLoadedLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	raw, err := os.ReadFile(st.catalogFile())
	if err != nil || len(raw) == 0 {
		return
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var disk cloudAudioCatalogDisk
	if json.Unmarshal(raw, &disk) == nil {
		for i := range disk.Items {
			normalizeCloudTrackURLs(&disk.Items[i])
		}
		st.catalog = disk
	}
}

func (st *cloudAudioStore) saveLocked() error {
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return err
	}
	st.catalog.UpdatedAt = time.Now().Format(time.RFC3339)
	raw, err := json.MarshalIndent(st.catalog, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicCreation(st.catalogFile(), raw, 0o600)
}

func normalizeCloudVisibility(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "local", "private", "self":
		return "local"
	default:
		return "public"
	}
}

func canAccessCloudTrack(t CloudAudioTrack, callerUserID string, isAdmin bool) bool {
	if isAdmin {
		return true
	}
	if normalizeCloudVisibility(t.Visibility) != "local" {
		return true
	}
	ownerID := strings.TrimSpace(t.UploaderID)
	if ownerID == "" {
		ownerID = strings.TrimSpace(t.UploadedBy)
	}
	if ownerID == "" {
		return true
	}
	return ownerID == strings.TrimSpace(callerUserID)
}

func normalizeCloudTrackURLs(t *CloudAudioTrack) {
	if t == nil || t.ID == "" {
		return
	}
	t.StreamURL = "/api/v1/creation/audio-library/cloud/stream/" + t.ID
	t.DownloadURL = "/api/v1/creation/audio-library/cloud/download/" + t.ID
	if t.Visibility == "" {
		t.Visibility = "public"
	} else {
		t.Visibility = normalizeCloudVisibility(t.Visibility)
	}
	if t.UploaderID == "" && t.UploadedBy != "" {
		t.UploaderID = t.UploadedBy
	}
	if t.Market == "" {
		t.Market = "all"
	}
	if t.Kind == "" {
		if t.DurationSeconds > 0 && t.DurationSeconds < 15.0 {
			t.Kind = "音效"
		} else {
			t.Kind = "音乐"
		}
	}
	if t.Category == "" {
		t.Category = inferCloudAudioCategory(t.Title, t.Kind, t.Tags)
	}
}

func normalizeCloudMarket(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "domestic", "cn", "china", "国内", "中国":
		return "domestic"
	case "overseas", "global", "abroad", "海外", "出海":
		return "overseas"
	default:
		return "all"
	}
}

func normalizeCloudKind(raw string, durSec float64) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "音乐", "music", "BGM", "bgm":
		return "音乐"
	case "音效", "sfx", "SFX", "sound":
		return "音效"
	}
	if durSec > 0 && durSec < 15.0 {
		return "音效"
	}
	return "音乐"
}

func inferCloudAudioCategory(title, kind string, tags []string) string {
	hay := strings.ToLower(title + " " + strings.Join(tags, " "))
	switch {
	case containsAny(hay, "逆袭", "高燃", "打脸", "战鼓", "燃", "epic", "reverse"):
		return "逆袭高燃"
	case containsAny(hay, "悬疑", "反转", "暗黑", "压迫", "惊悚", "紧张", "suspense", "dark"):
		return "悬疑反转"
	case containsAny(hay, "虐心", "泪点", "抒情", "悲伤", "伤感", "离别", "piano", "sad", "emotional"):
		return "虐心情感"
	case containsAny(hay, "甜宠", "搞笑", "欢快", "沙雕", "喜剧", "撒糖", "sweet", "comedy"):
		return "甜宠搞笑"
	case containsAny(hay, "古风", "仙侠", "古筝", "笛", "武侠", "权谋", "修仙"):
		return "古风仙侠"
	case containsAny(hay, "打斗", "刀", "剑", "拳", "重击", "爆炸", "击打", "punch", "hit", "sword"):
		return "打斗音效"
	case containsAny(hay, "转场", "嗖", "呼啸", "whoosh", "riser", "transition", "boom", "drop"):
		return "转场音效"
	case containsAny(hay, "环境", "风", "雨", "雷", "脚步", "夜晚", "ambience", "rain"):
		return "环境音"
	case kind == "音效":
		return "打斗音效"
	default:
		return "热剧同款"
	}
}

func normalizeCloudCategory(raw, title, kind string, tags []string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "全部" || strings.EqualFold(s, "all") {
		return inferCloudAudioCategory(title, kind, tags)
	}
	// Map legacy local categories or mood labels cleanly if passed
	switch s {
	case "reverse_epic", "逆袭打脸·高燃卡点":
		return "逆袭高燃"
	case "suspense_twist", "悬疑反转·暗黑压迫":
		return "悬疑反转"
	case "emotional_tear", "虐心泪点·抒情氛围", "都市情感配乐":
		return "虐心情感"
	case "sweet_comedy", "甜宠搞笑·反差洗脑", "综艺卡点音效":
		return "甜宠搞笑"
	case "古风悬疑配乐":
		return "古风仙侠"
	case "影视配乐":
		return "热剧同款"
	case "精选音效":
		return "转场音效"
	}
	return s
}

func (s *Service) cloudAudioCount() int {
	st := s.cloudStore()
	st.mu.Lock()
	st.ensureLoadedLocked()
	n := 0
	for _, it := range st.catalog.Items {
		if normalizeCloudVisibility(it.Visibility) != "local" {
			n++
		}
	}
	st.mu.Unlock()
	return n
}

func (s *Service) QueryCloudAudio(opts CloudAudioQueryOptions) CloudAudioPage {
	st := s.cloudStore()
	st.mu.Lock()
	st.ensureLoadedLocked()
	rawItems := append([]CloudAudioTrack(nil), st.catalog.Items...)
	st.mu.Unlock()

	snapshot := make([]CloudAudioTrack, 0, len(rawItems))
	for _, it := range rawItems {
		if !canAccessCloudTrack(it, opts.CallerUserID, opts.IsAdmin) {
			continue
		}
		snapshot = append(snapshot, it)
	}

	page := opts.Page
	if page < 1 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 40
	}
	if pageSize > 200 {
		pageSize = 200
	}

	kind := strings.TrimSpace(opts.Kind)
	if kind == "全部" || strings.EqualFold(kind, "all") {
		kind = ""
	}
	cat := strings.TrimSpace(opts.Category)
	if cat == "全部" || strings.EqualFold(cat, "all") {
		cat = ""
	}
	market := normalizeCloudMarket(opts.Market)
	if strings.TrimSpace(opts.Market) == "" || strings.EqualFold(strings.TrimSpace(opts.Market), "all") || strings.TrimSpace(opts.Market) == "全部" {
		market = ""
	}
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(opts.Query)))

	musicCount, sfxCount, domesticCount, overseasCount := 0, 0, 0, 0
	for _, it := range snapshot {
		if it.Kind == "音效" {
			sfxCount++
		} else {
			musicCount++
		}
		if it.Market == "domestic" {
			domesticCount++
		} else if it.Market == "overseas" {
			overseasCount++
		}
	}

	filtered := make([]CloudAudioTrack, 0, len(snapshot))
	for _, it := range snapshot {
		if kind != "" && it.Kind != kind {
			continue
		}
		if cat != "" && it.Category != cat {
			continue
		}
		if market != "" && it.Market != market && it.Market != "all" {
			continue
		}
		if len(tokens) > 0 {
			blob := strings.ToLower(strings.Join([]string{
				it.Title,
				it.Artist,
				it.Kind,
				it.Category,
				it.Market,
				it.DramaRef,
				strings.Join(it.Tags, " "),
				it.Extension,
				it.UploadedByName,
				it.OriginalFileName,
			}, " "))
			matched := true
			for _, tok := range tokens {
				if !strings.Contains(blob, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		filtered = append(filtered, it)
	}

	sortBy := strings.ToLower(strings.TrimSpace(opts.Sort))
	sort.SliceStable(filtered, func(i, j int) bool {
		switch sortBy {
		case "downloads":
			if filtered[i].DownloadCount != filtered[j].DownloadCount {
				return filtered[i].DownloadCount > filtered[j].DownloadCount
			}
		case "jianying":
			if filtered[i].JianyingImportCount != filtered[j].JianyingImportCount {
				return filtered[i].JianyingImportCount > filtered[j].JianyingImportCount
			}
		}
		return filtered[i].UploadedAt > filtered[j].UploadedAt
	})

	total := len(filtered)
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	pageItems := make([]CloudAudioTrack, end-start)
	copy(pageItems, filtered[start:end])

	return CloudAudioPage{
		Items:      pageItems,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		Meta: map[string]any{
			"totalCount":    len(snapshot),
			"musicCount":    musicCount,
			"sfxCount":      sfxCount,
			"domesticCount": domesticCount,
			"overseasCount": overseasCount,
			"categories":    cloudAudioCategories,
			"localMode":     s.mode == "local",
			"cloudDir":      s.audioCloudDir(),
		},
	}
}

func (s *Service) resolveFFprobePath() string {
	if strings.TrimSpace(s.toolchain.FFprobePath) != "" {
		if fi, err := os.Stat(s.toolchain.FFprobePath); err == nil && !fi.IsDir() {
			return s.toolchain.FFprobePath
		}
	}
	tc := editing.DetectFFmpegToolchain(s.workspaceConfigDir)
	if tc.Available && strings.TrimSpace(tc.FFprobePath) != "" {
		return tc.FFprobePath
	}
	return ""
}

// validateCloudAudioHeader rejects dangerous non-audio payloads (PE/ELF/HTML/script/ZIP/PDF)
// and verifies real audio container magic headers matching ext.
func validateCloudAudioHeader(ext string, header []byte) error {
	if len(header) < 4 {
		return fmt.Errorf("%w: 音频文件内容过小或为空", ErrCreationBadInput)
	}
	// Unconditionally reject executables, scripts, HTML, XML, SVG, archives, PDFs
	trimmed := bytes.TrimSpace(header)
	lowHead := strings.ToLower(string(trimmed[:minInt(len(trimmed), 96)]))
	for _, bad := range []string{"<!doctype", "<html", "<script", "<svg", "<?xml", "<?php", "#!/", "function ", "var ", "import "} {
		if strings.HasPrefix(lowHead, bad) {
			return fmt.Errorf("%w: 检测到非音频文本/脚本内容，已拒绝上传", ErrCreationBadInput)
		}
	}
	if (len(header) >= 2 && header[0] == 'M' && header[1] == 'Z') ||
		(len(header) >= 4 && bytes.Equal(header[:4], []byte{0x7f, 'E', 'L', 'F'})) ||
		(len(header) >= 4 && bytes.Equal(header[:4], []byte("PK\x03\x04"))) ||
		(len(header) >= 5 && bytes.Equal(header[:5], []byte("%PDF-"))) {
		return fmt.Errorf("%w: 检测到可执行文件或非音频二进制格式，已拒绝上传", ErrCreationBadInput)
	}

	switch ext {
	case ".wav":
		if len(header) >= 12 && bytes.Equal(header[0:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WAVE")) {
			return nil
		}
		return fmt.Errorf("%w: 无效的 WAV 文件头（必须为 RIFF/WAVE）", ErrCreationBadInput)
	case ".flac":
		if len(header) >= 4 && bytes.Equal(header[0:4], []byte("fLaC")) {
			return nil
		}
		return fmt.Errorf("%w: 无效的 FLAC 文件头（必须为 fLaC）", ErrCreationBadInput)
	case ".ogg":
		if len(header) >= 4 && bytes.Equal(header[0:4], []byte("OggS")) {
			return nil
		}
		return fmt.Errorf("%w: 无效的 OGG 文件头（必须为 OggS）", ErrCreationBadInput)
	case ".m4a":
		if len(header) >= 12 && bytes.Equal(header[4:8], []byte("ftyp")) {
			return nil
		}
		return fmt.Errorf("%w: 无效的 M4A 文件头（缺少 ftyp 容器标识）", ErrCreationBadInput)
	case ".mp3":
		if len(header) >= 3 && bytes.Equal(header[0:3], []byte("ID3")) {
			return nil
		}
		scanMax := minInt(len(header)-3, 2048)
		for i := 0; i <= scanMax; i++ {
			b0, b1, b2 := header[i], header[i+1], header[i+2]
			// MPEG audio frame sync: 11 set bits, valid layer (not 00), valid bitrate index (not 1111), valid sample rate (not 11)
			if b0 == 0xFF && (b1&0xE0) == 0xE0 && (b1&0x06) != 0x00 && (b2&0xF0) != 0xF0 && (b2&0x0C) != 0x0C {
				return nil
			}
		}
		return fmt.Errorf("%w: 无效的 MP3 音频帧头（缺少 ID3 或 MPEG 帧同步）", ErrCreationBadInput)
	case ".aac":
		if len(header) >= 4 && bytes.Equal(header[0:4], []byte("ADIF")) {
			return nil
		}
		if len(header) >= 2 && header[0] == 0xFF && (header[1]&0xF6) == 0xF0 {
			return nil
		}
		return fmt.Errorf("%w: 无效的 AAC 文件头（缺少 ADTS/ADIF 帧同步）", ErrCreationBadInput)
	default:
		return fmt.Errorf("%w: 不支持的云端音频格式 %s（支持 .mp3/.wav/.m4a/.flac/.ogg/.aac）", ErrCreationBadInput, ext)
	}
}

type probedAudioMeta struct {
	DurationSec float64
	SampleRate  int
	HasAudio    bool
}

func (s *Service) probeAudioFileMeta(ctx context.Context, filePath, ext string) (probedAudioMeta, error) {
	if fp := s.resolveFFprobePath(); fp != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(probeCtx, fp,
			"-v", "error",
			"-print_format", "json",
			"-show_format",
			"-show_streams",
			filePath,
		)
		out, err := cmd.Output()
		if err != nil || len(out) == 0 {
			return probedAudioMeta{}, fmt.Errorf("%w: FFprobe 校验失败，上传的文件不是有效的音频流", ErrCreationBadInput)
		}
		var parsed struct {
			Streams []struct {
				CodecType  string `json:"codec_type"`
				SampleRate string `json:"sample_rate"`
				Duration   string `json:"duration"`
			} `json:"streams"`
			Format struct {
				Duration string `json:"duration"`
			} `json:"format"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			return probedAudioMeta{}, fmt.Errorf("%w: FFprobe 解析音频元数据失败", ErrCreationBadInput)
		}
		var res probedAudioMeta
		for _, st := range parsed.Streams {
			if strings.EqualFold(st.CodecType, "audio") {
				res.HasAudio = true
				if sr, err := strconv.Atoi(strings.TrimSpace(st.SampleRate)); err == nil && sr > 0 && res.SampleRate == 0 {
					res.SampleRate = sr
				}
				if d, err := strconv.ParseFloat(strings.TrimSpace(st.Duration), 64); err == nil && d > 0 && res.DurationSec == 0 {
					res.DurationSec = d
				}
			}
		}
		if d, err := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); err == nil && d > 0 {
			res.DurationSec = d
		}
		if !res.HasAudio {
			return probedAudioMeta{}, fmt.Errorf("%w: FFprobe 未检测到有效音频轨，拒绝非音频伪装文件", ErrCreationBadInput)
		}
		res.DurationSec = math.Round(math.Max(0, res.DurationSec)*100) / 100
		return res, nil
	}

	// Pure-Go fallback parser when ffprobe is unavailable or file uses minimal test fixtures
	res := probedAudioMeta{HasAudio: true}
	switch strings.ToLower(ext) {
	case ".wav":
		dur, sr := readWavMetaPureGo(filePath)
		res.DurationSec = dur
		res.SampleRate = sr
	case ".m4a", ".mp4":
		res.DurationSec = readMp4DurationSec(filePath)
	case ".flac":
		dur, sr := readFlacMetaPureGo(filePath)
		res.DurationSec = dur
		res.SampleRate = sr
	}
	res.DurationSec = math.Round(math.Max(0, res.DurationSec)*100) / 100
	return res, nil
}

func readWavMetaPureGo(path string) (float64, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return 0, 0
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return 0, 0
	}
	var sampleRate, byteRate, dataSize uint32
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
				sampleRate = binary.LittleEndian.Uint32(fmtBuf[4:8])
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
	dur := 0.0
	if byteRate > 0 && dataSize > 0 {
		dur = float64(dataSize) / float64(byteRate)
	}
	return dur, int(sampleRate)
}

func readFlacMetaPureGo(path string) (float64, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	buf := make([]byte, 42)
	if _, err := io.ReadFull(f, buf); err != nil {
		return 0, 0
	}
	if string(buf[0:4]) != "fLaC" {
		return 0, 0
	}
	// STREAMINFO starts at offset 8 (after 4-byte metadata block header)
	if (buf[4] & 0x7F) != 0 {
		return 0, 0
	}
	// Bytes 18..25: 20-bit sample rate, 3-bit channels, 5-bit bps, 36-bit total samples
	sr := (int(buf[18]) << 12) | (int(buf[19]) << 4) | (int(buf[20]) >> 4)
	totalSamples := (uint64(buf[21]&0x0F) << 32) |
		(uint64(buf[22]) << 24) |
		(uint64(buf[23]) << 16) |
		(uint64(buf[24]) << 8) |
		uint64(buf[25])
	if sr > 0 && totalSamples > 0 {
		return float64(totalSamples) / float64(sr), sr
	}
	return 0, sr
}

// UploadCloudAudioFromReader validates extension, magic bytes, FFprobe audio stream, SHA-256 deduplicates,
// and stores a real audio file in <DataDir>/audio-cloud/files/<id>.<ext> + catalog.json.
func (s *Service) UploadCloudAudioFromReader(
	ctx context.Context,
	actorID, actorName, origFileName string,
	r io.Reader,
	meta CloudAudioUploadMeta,
) (*CloudAudioTrack, bool, error) {
	cleanOrig := filepath.Base(strings.TrimSpace(origFileName))
	ext := strings.ToLower(filepath.Ext(cleanOrig))
	mimeType, ok := cloudUploadAudioExts[ext]
	if !ok {
		return nil, false, fmt.Errorf("%w: 不支持的音频格式 %q（仅允许 .mp3 / .wav / .m4a / .flac / .ogg / .aac）", ErrCreationBadInput, ext)
	}

	st := s.cloudStore()
	if err := os.MkdirAll(st.filesDir(), 0o755); err != nil {
		return nil, false, err
	}

	tmpPath := filepath.Join(st.filesDir(), ".upload-"+randHex(8)+ext)
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, false, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(r, maxCloudAudioUploadBytes+1)
	var headerBuf bytes.Buffer
	buf := make([]byte, 64<<10)
	var totalBytes int64
	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			totalBytes += int64(n)
			if totalBytes > maxCloudAudioUploadBytes {
				_ = tmpFile.Close()
				return nil, false, fmt.Errorf("%w: 音频文件超过 50MB 单文件上传上限", ErrCreationBadInput)
			}
			chunk := buf[:n]
			if headerBuf.Len() < 4096 {
				need := 4096 - headerBuf.Len()
				if len(chunk) < need {
					need = len(chunk)
				}
				_, _ = headerBuf.Write(chunk[:need])
			}
			_, _ = hasher.Write(chunk)
			if _, wErr := tmpFile.Write(chunk); wErr != nil {
				_ = tmpFile.Close()
				return nil, false, wErr
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmpFile.Close()
			return nil, false, readErr
		}
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return nil, false, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, false, err
	}
	if totalBytes == 0 {
		return nil, false, fmt.Errorf("%w: 上传的音频文件为空", ErrCreationBadInput)
	}

	// 1. Validate audio magic bytes & block scripts/executables
	if err := validateCloudAudioHeader(ext, headerBuf.Bytes()); err != nil {
		return nil, false, err
	}

	// 2. Real FFprobe validation + exact duration & sampleRate extraction
	probed, err := s.probeAudioFileMeta(ctx, tmpPath, ext)
	if err != nil {
		return nil, false, err
	}

	sumHex := hex.EncodeToString(hasher.Sum(nil))
	vis := normalizeCloudVisibility(meta.Visibility)
	uid := strings.TrimSpace(actorID)
	if uid == "" {
		uid = "local-admin"
	}
	uname := strings.TrimSpace(actorName)
	if uname == "" {
		uname = uid
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureLoadedLocked()

	// 3. Real-time SHA-256 deduplication check (scoped to public tracks or same user's local tracks)
	for i := range st.catalog.Items {
		ex := &st.catalog.Items[i]
		if !strings.EqualFold(ex.SHA256, sumHex) {
			continue
		}
		exVis := normalizeCloudVisibility(ex.Visibility)
		exOwner := strings.TrimSpace(ex.UploaderID)
		if exOwner == "" {
			exOwner = strings.TrimSpace(ex.UploadedBy)
		}
		if exVis != vis {
			continue
		}
		if vis == "local" && !strings.EqualFold(exOwner, uid) {
			continue
		}
		backing := filepath.Join(st.filesDir(), ex.FileName)
		if fi, statErr := os.Stat(backing); statErr == nil && !fi.IsDir() {
			normalizeCloudTrackURLs(ex)
			cp := *ex
			return &cp, true, nil
		}
	}

	// 4. Commit file atomically to <DataDir>/audio-cloud/files/<id>.<ext>
	id := "cld_" + time.Now().Format("20060102") + "_" + randHex(5)
	fileName := id + ext
	finalPath := filepath.Join(st.filesDir(), fileName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, false, err
	}
	cleanupTmp = false

	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = strings.TrimSpace(strings.TrimSuffix(cleanOrig, filepath.Ext(cleanOrig)))
	}
	if title == "" {
		title = "云端音频_" + id
	}
	bpm := meta.BPM
	if bpm <= 0 {
		bpm = extractBPMFromName(title, cleanOrig)
	}
	cleanTags := sanitizeAudioTags(meta.Tags)
	kind := normalizeCloudKind(meta.Kind, probed.DurationSec)
	category := normalizeCloudCategory(meta.Category, title, kind, cleanTags)
	market := normalizeCloudMarket(meta.Market)

	track := CloudAudioTrack{
		ID:               id,
		Title:            title,
		Artist:           strings.TrimSpace(meta.Artist),
		Kind:             kind,
		Category:         category,
		Market:           market,
		DramaRef:         strings.TrimSpace(meta.DramaRef),
		BPM:              bpm,
		Tags:             cleanTags,
		Extension:        strings.ToUpper(strings.TrimPrefix(ext, ".")),
		MimeType:         mimeType,
		DurationSeconds:  probed.DurationSec,
		SampleRate:       probed.SampleRate,
		FileSizeBytes:    totalBytes,
		SHA256:           sumHex,
		FileName:         fileName,
		OriginalFileName: cleanOrig,
		Visibility:       vis,
		UploaderID:       uid,
		UploadedBy:       uid,
		UploadedByName:   uname,
		UploadedAt:       time.Now().Format(time.RFC3339),
	}
	normalizeCloudTrackURLs(&track)

	st.catalog.Items = append([]CloudAudioTrack{track}, st.catalog.Items...)
	if err := st.saveLocked(); err != nil {
		_ = os.Remove(finalPath)
		st.catalog.Items = st.catalog.Items[1:]
		return nil, false, err
	}
	return &track, false, nil
}

// PushLocalAudioToCloud pushes a verified track from the 26,942+ index or whitelisted local audio folder to the shared cloud library.
func (s *Service) PushLocalAudioToCloud(ctx context.Context, actorID, actorName string, req CloudPushLocalRequest) (*CloudAudioTrack, bool, error) {
	if reqUID := strings.TrimSpace(req.UserID); reqUID != "" && (strings.TrimSpace(actorID) == "" || (s.mode == "local" && actorID == "local-admin")) {
		actorID = reqUID
		if strings.TrimSpace(actorName) == "" || actorName == "local-admin" {
			actorName = reqUID
		}
	}
	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()
	allowedRoots := append([]string(nil), s.audioAllowedRoots...)
	var item *AudioLibraryItem
	if tid := strings.TrimSpace(req.TrackID); tid != "" {
		if found, ok := s.audioIndexByID[tid]; ok && found != nil {
			cp := *found
			item = &cp
		}
	}
	s.audioMu.RUnlock()

	var fullPath, sourceRoot string
	meta := CloudAudioUploadMeta{
		Title:      strings.TrimSpace(req.Title),
		Artist:     strings.TrimSpace(req.Artist),
		Kind:       strings.TrimSpace(req.Kind),
		Category:   strings.TrimSpace(req.Category),
		Market:     strings.TrimSpace(req.Market),
		DramaRef:   strings.TrimSpace(req.DramaRef),
		BPM:        req.BPM,
		Tags:       req.Tags,
		Visibility: strings.TrimSpace(req.Visibility),
	}

	if item != nil {
		fullPath = item.FullPath
		sourceRoot = item.SourceRoot
		if meta.Title == "" {
			meta.Title = item.Name
		}
		if meta.Kind == "" && (item.Kind == "音乐" || item.Kind == "音效") {
			meta.Kind = item.Kind
		}
		if meta.Category == "" {
			meta.Category = item.Category
		}
		if meta.BPM <= 0 {
			meta.BPM = item.BPM
		}
	} else if fp := strings.TrimSpace(req.FilePath); fp != "" {
		if s.mode == "server" {
			return nil, false, fmt.Errorf("%w: 云端多租户模式禁止直接读取宿主机路径，请使用文件上传接口", ErrCreationForbidden)
		}
		fullPath = fp
	} else {
		return nil, false, fmt.Errorf("%w: 请提供有效的本地音轨 ID (trackId) 或白名单内音频文件路径", ErrCreationBadInput)
	}

	f, resolvedPath, _, _, err := openAudioFileWithFailover(fullPath, sourceRoot, allowedRoots)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	return s.UploadCloudAudioFromReader(ctx, actorID, actorName, filepath.Base(resolvedPath), f, meta)
}

func (s *Service) resolveCloudTrackFile(rawID string) (*CloudAudioTrack, string, error) {
	id := strings.TrimSpace(rawID)
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\:%`+"\x00") {
		return nil, "", fmt.Errorf("%w: 拒绝包含非法路径字符的云端音频请求", ErrCreationForbidden)
	}
	if !reValidCloudAudioID.MatchString(id) {
		return nil, "", ErrCreationBadInput
	}
	st := s.cloudStore()
	st.mu.Lock()
	st.ensureLoadedLocked()
	var found *CloudAudioTrack
	for i := range st.catalog.Items {
		if st.catalog.Items[i].ID == id {
			cp := st.catalog.Items[i]
			found = &cp
			break
		}
	}
	st.mu.Unlock()
	if found == nil {
		return nil, "", ErrCreationNotFound
	}
	baseName := filepath.Base(strings.TrimSpace(found.FileName))
	if baseName == "" || baseName == "." || baseName == ".." || strings.ContainsAny(baseName, `/\:`) {
		return nil, "", ErrCreationForbidden
	}
	fullPath := filepath.Join(st.filesDir(), baseName)
	if !isPathStrictlyWithinRoot(fullPath, st.filesDir()) {
		return nil, "", ErrCreationForbidden
	}
	return found, fullPath, nil
}

// ServeCloudAudioStream serves a cloud-shared audio track with RFC 7233 HTTP 206 Partial Content Range support.
func (s *Service) ServeCloudAudioStream(w http.ResponseWriter, r *http.Request, rawID string) error {
	track, fullPath, err := s.resolveCloudTrackFile(rawID)
	if err != nil {
		return err
	}
	if s.mode == "server" {
		callerUID := strings.TrimSpace(r.Header.Get("X-Huahua-User-Id"))
		isAdmin := strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Huahua-User-Role")), "admin")
		if !canAccessCloudTrack(*track, callerUID, isAdmin) {
			return fmt.Errorf("%w: 该音频为上传者个人私存，无权访问", ErrCreationForbidden)
		}
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return ErrCreationNotFound
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return ErrCreationNotFound
	}

	mimeType := track.MimeType
	if mimeType == "" {
		mimeType = cloudUploadAudioExts[strings.ToLower(filepath.Ext(fullPath))]
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, filepath.Base(fullPath), fi.ModTime(), f)
	return nil
}

// ServeCloudAudioDownload serves a cloud audio track as a safe attachment and atomically increments downloadCount.
func (s *Service) ServeCloudAudioDownload(w http.ResponseWriter, r *http.Request, rawID string) error {
	track, fullPath, err := s.resolveCloudTrackFile(rawID)
	if err != nil {
		return err
	}
	if s.mode == "server" {
		callerUID := strings.TrimSpace(r.Header.Get("X-Huahua-User-Id"))
		isAdmin := strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Huahua-User-Role")), "admin")
		if !canAccessCloudTrack(*track, callerUID, isAdmin) {
			return fmt.Errorf("%w: 该音频为上传者个人私存，无权下载", ErrCreationForbidden)
		}
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return ErrCreationNotFound
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return ErrCreationNotFound
	}

	// Increment download counter atomically (skip HEAD or non-zero Range follow-up chunks)
	rng := strings.TrimSpace(r.Header.Get("Range"))
	if r.Method == http.MethodGet && (rng == "" || strings.HasPrefix(strings.ToLower(rng), "bytes=0-")) {
		s.incrementCloudAudioStat(track.ID, true, false)
	}

	ext := strings.ToLower(filepath.Ext(fullPath))
	displayBase := sanitizeAudioFileName(track.Title)
	if displayBase == "" {
		displayBase = track.ID
	}
	utf8FileName := displayBase + ext
	asciiFallback := sanitizeASCIIFileName(displayBase) + ext
	encodedUTF8 := url.PathEscape(utf8FileName)

	mimeType := track.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiFallback, encodedUTF8))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, utf8FileName, fi.ModTime(), f)
	return nil
}

func (s *Service) incrementCloudAudioStat(id string, incDownload, incJianying bool) {
	st := s.cloudStore()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureLoadedLocked()
	changed := false
	for i := range st.catalog.Items {
		if st.catalog.Items[i].ID == id {
			if incDownload {
				st.catalog.Items[i].DownloadCount++
			}
			if incJianying {
				st.catalog.Items[i].JianyingImportCount++
			}
			changed = true
			break
		}
	}
	if changed {
		_ = st.saveLocked()
	}
}

// DeleteCloudAudio deletes a cloud audio entry; strictly permitted only for the uploader or an admin.
func (s *Service) DeleteCloudAudio(actorID, actorRole, rawID string) error {
	id := strings.TrimSpace(rawID)
	if !reValidCloudAudioID.MatchString(id) {
		return ErrCreationBadInput
	}
	uid := strings.TrimSpace(actorID)
	isAdmin := strings.EqualFold(strings.TrimSpace(actorRole), "admin") ||
		(s.mode == "local" && (uid == "" || uid == "local-admin"))

	st := s.cloudStore()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureLoadedLocked()

	idx := -1
	for i := range st.catalog.Items {
		if st.catalog.Items[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrCreationNotFound
	}
	target := st.catalog.Items[idx]
	ownerID := strings.TrimSpace(target.UploaderID)
	if ownerID == "" {
		ownerID = strings.TrimSpace(target.UploadedBy)
	}
	if !isAdmin && (uid == "" || !strings.EqualFold(ownerID, uid)) {
		return fmt.Errorf("%w: 仅上传者或管理员可以删除该云端共享音轨", ErrCreationForbidden)
	}

	st.catalog.Items = append(st.catalog.Items[:idx], st.catalog.Items[idx+1:]...)
	if err := st.saveLocked(); err != nil {
		return err
	}
	if base := filepath.Base(strings.TrimSpace(target.FileName)); base != "" && base != "." && base != ".." {
		p := filepath.Join(st.filesDir(), base)
		if isPathStrictlyWithinRoot(p, st.filesDir()) {
			_ = os.Remove(p)
		}
	}
	return nil
}

// ============================================================================
// Trending Short-Drama Music Cross-Matcher (Cloud + 26,942 Local Index)
// ============================================================================

type TrendingMatchInput struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Artist       string   `json:"artist,omitempty"`
	LinkedDramas []string `json:"linkedDramas,omitempty"`
}

type TrendingMatchResult struct {
	Matched    bool              `json:"matched"`
	SourceType string            `json:"sourceType,omitempty"` // "cloud" | "local"
	CloudTrack *CloudAudioTrack  `json:"cloudTrack,omitempty"`
	LocalTrack *AudioLibraryItem `json:"localTrack,omitempty"`
}

func normalizeMatchNeedle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer(
		" ", "", "\t", "", "-", "", "_", "", "—", "", "·", "",
		"(", "", ")", "", "（", "", "）", "", "《", "", "》", "",
		"[", "", "]", "", "【", "", "】", "", "：", "", ":", "",
		"！", "", "!", "", "？", "", "?", "", ",", "", "，", "",
	)
	return replacer.Replace(s)
}

// MatchTrendingTracks quickly cross-matches trending domestic/overseas drama BGM titles
// against BOTH the Cloud Shared Library (prioritized) and the 26,942+ Local Index.
func (s *Service) MatchTrendingTracks(inputs []TrendingMatchInput) map[string]TrendingMatchResult {
	return s.MatchTrendingTracksForActor(inputs, "", false)
}

// MatchTrendingTracksForActor cross-matches trending drama BGM titles while filtering out
// another user's private local-visibility cloud tracks.
func (s *Service) MatchTrendingTracksForActor(inputs []TrendingMatchInput, callerUserID string, isAdmin bool) map[string]TrendingMatchResult {
	out := make(map[string]TrendingMatchResult, len(inputs))
	if len(inputs) == 0 {
		return out
	}

	st := s.cloudStore()
	st.mu.Lock()
	st.ensureLoadedLocked()
	rawCloud := append([]CloudAudioTrack(nil), st.catalog.Items...)
	st.mu.Unlock()

	cloudItems := make([]CloudAudioTrack, 0, len(rawCloud))
	for _, c := range rawCloud {
		if canAccessCloudTrack(c, callerUserID, isAdmin) {
			cloudItems = append(cloudItems, c)
		}
	}

	type normCloud struct {
		idx   int
		title string
		blob  string
	}
	normClouds := make([]normCloud, len(cloudItems))
	for i, c := range cloudItems {
		normClouds[i] = normCloud{
			idx:   i,
			title: normalizeMatchNeedle(c.Title),
			blob:  normalizeMatchNeedle(c.Title + " " + c.Artist + " " + c.DramaRef + " " + strings.Join(c.Tags, " ")),
		}
	}

	s.ensureLocalAudioIndexLoaded()
	s.audioMu.RLock()
	localItems := s.indexedItems
	for _, inp := range inputs {
		key := strings.TrimSpace(inp.ID)
		if key == "" {
			key = strings.TrimSpace(inp.Title)
		}
		if key == "" {
			continue
		}
		needle := normalizeMatchNeedle(inp.Title)
		if len([]rune(needle)) < 2 {
			continue
		}

		// 1. Prioritize Cloud Shared Library (always online & downloadable for all users)
		var matchedCloud *CloudAudioTrack
		for _, nc := range normClouds {
			if nc.title == "" {
				continue
			}
			if nc.title == needle || strings.Contains(nc.title, needle) || (len([]rune(nc.title)) >= 2 && strings.Contains(needle, nc.title)) || strings.Contains(nc.blob, needle) {
				cp := cloudItems[nc.idx]
				matchedCloud = &cp
				break
			}
		}
		if matchedCloud != nil {
			out[key] = TrendingMatchResult{
				Matched:    true,
				SourceType: "cloud",
				CloudTrack: matchedCloud,
			}
			continue
		}

		// 2. Fallback to Local 26,942+ Audio Index
		lowTitle := strings.ToLower(strings.TrimSpace(inp.Title))
		for i := range localItems {
			it := &localItems[i]
			if strings.Contains(it.searchBlob, lowTitle) || strings.Contains(normalizeMatchNeedle(it.Name), needle) {
				cp := *it
				out[key] = TrendingMatchResult{
					Matched:    true,
					SourceType: "local",
					LocalTrack: &cp,
				}
				break
			}
		}
	}
	s.audioMu.RUnlock()
	return out
}

// ============================================================================
// True Deep Integration with Jianying Pro Drafts (Lossless Raw JSON!)
// ============================================================================

type JianyingDraftItem struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	DraftDir         string  `json:"draftDir"`
	UpdatedAt        string  `json:"updatedAt"`
	DurationSec      float64 `json:"durationSec"`
	AudioTrackCount  int     `json:"audioTrackCount"`
	HasEncryptedMeta bool    `json:"hasEncryptedMeta"`
	updatedUnix      int64
}

type JianyingDraftListResult struct {
	OK                bool                `json:"ok"`
	LocalMode         bool                `json:"localMode"`
	Detected          bool                `json:"detected"`
	DraftsRoot        string              `json:"draftsRoot"`
	JianyingExe       string              `json:"jianyingExe"`
	JianyingInstalled bool                `json:"jianyingInstalled"`
	JianyingRunning   bool                `json:"jianyingRunning"`
	CodecAvailable    bool                `json:"codecAvailable"`
	CanCrypto         bool                `json:"canCrypto"`
	Drafts            []JianyingDraftItem `json:"drafts"`
	Message           string              `json:"message,omitempty"`
}

type JianyingInsertAudioRequest struct {
	SourceType      string   `json:"sourceType"` // "cloud" | "local"
	TrackID         string   `json:"trackId"`
	DraftDir        string   `json:"draftDir"`
	InsertAtSeconds float64  `json:"insertAtSeconds,omitempty"`
	Mode            string   `json:"mode,omitempty"`   // "append_end" (default) | "at_time"
	Volume          *float64 `json:"volume,omitempty"` // default 1.0, range 0..4
	OpenJianying    bool     `json:"openJianying,omitempty"`
	Title           string   `json:"title,omitempty"`
}

type JianyingInsertAudioResult struct {
	OK               bool    `json:"ok"`
	DraftName        string  `json:"draftName"`
	DraftDir         string  `json:"draftDir"`
	BackupPath       string  `json:"backupPath"`
	CopiedAudioPath  string  `json:"copiedAudioPath"`
	MaterialID       string  `json:"materialId"`
	SegmentID        string  `json:"segmentId"`
	InsertStartSec   float64 `json:"insertStartSec"`
	DurationSec      float64 `json:"durationSec"`
	TrackIndex       int     `json:"trackIndex"`
	CreatedNewTrack  bool    `json:"createdNewTrack"`
	EncryptedDraft   bool    `json:"encryptedDraft"`
	JianyingLaunched bool    `json:"jianyingLaunched"`
}

func (s *Service) jianyingSearchRoots() []string {
	var roots []string
	dataDir := filepath.Dir(filepath.Clean(s.stateDir))
	if dataDir != "" {
		roots = append(roots, dataDir)
	}
	if s.workspaceConfigDir != "" {
		roots = append(roots, filepath.Dir(filepath.Clean(s.workspaceConfigDir)))
	}
	return roots
}

func discoverJianyingDraftsRootExtended(customRoot string) string {
	if c := strings.TrimSpace(strings.Trim(customRoot, `"`)); c != "" {
		cleaned := filepath.Clean(c)
		if fi, err := os.Stat(cleaned); err == nil && fi.IsDir() {
			return cleaned
		}
	}
	if root := timeline.DiscoverJianyingDraftRoot(); root != "" {
		return root
	}
	// Extra common Windows drive roots used by editors
	if runtime.GOOS == "windows" {
		for _, cand := range []string{
			`D:\JianyingPro Drafts`,
			`E:\JianyingPro Drafts`,
			`F:\JianyingPro Drafts`,
			`C:\JianyingPro Drafts`,
		} {
			if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func isFilePlainJSONObject(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 32)
	n, _ := f.Read(buf)
	if n == 0 {
		return false
	}
	clean := bytes.TrimSpace(bytes.TrimPrefix(buf[:n], []byte{0xEF, 0xBB, 0xBF}))
	return len(clean) > 0 && clean[0] == '{'
}

type rootMetaDraftEntry struct {
	ID         string
	Name       string
	DurationUs int64
	ModUnix    int64
}

func loadRootMetaIndexMap(draftsRoot string) map[string]rootMetaDraftEntry {
	res := make(map[string]rootMetaDraftEntry)
	raw, err := os.ReadFile(filepath.Join(draftsRoot, "root_meta_info.json"))
	if err != nil || len(raw) == 0 {
		return res
	}
	doc, err := timeline.DecodeLosslessJSONObject(raw)
	if err != nil {
		return res
	}
	list, ok := doc["all_draft_store"].([]any)
	if !ok {
		return res
	}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		fold, _ := m["draft_fold_path"].(string)
		if strings.TrimSpace(fold) == "" {
			continue
		}
		id, _ := m["draft_id"].(string)
		name, _ := m["draft_name"].(string)
		durUs, _ := jsonAnyToInt64(m["tm_duration"])
		modRaw, _ := jsonAnyToInt64(m["tm_draft_modified"])
		// tm_draft_modified in Jianying is microseconds since epoch (or seconds)
		modUnix := modRaw
		if modUnix > 1e14 {
			modUnix = modUnix / 1_000_000
		} else if modUnix > 1e11 {
			modUnix = modUnix / 1_000
		}
		ent := rootMetaDraftEntry{
			ID:         strings.TrimSpace(id),
			Name:       strings.TrimSpace(name),
			DurationUs: durUs,
			ModUnix:    modUnix,
		}
		res[strings.ToLower(filepath.Clean(fold))] = ent
		res[strings.ToLower(filepath.Base(filepath.Clean(fold)))] = ent
	}
	return res
}

// DiscoverJianyingDrafts discovers installed Jianying Pro & all real drafts under the auto-detected or custom root.
func (s *Service) DiscoverJianyingDrafts(customRoot string) JianyingDraftListResult {
	if s.mode == "server" {
		return JianyingDraftListResult{
			OK:        true,
			LocalMode: false,
			Detected:  false,
			Drafts:    []JianyingDraftItem{},
			Message:   "当前处于云端服务器模式；请先下载音轨到本地，或在桌面本机模式下直连本机剪映草稿",
		}
	}

	root := discoverJianyingDraftsRootExtended(customRoot)
	jyExe := timeline.DiscoverJianyingProExe()
	codec := timeline.DiscoverJianyingDraftCodec(s.jianyingSearchRoots()...)
	res := JianyingDraftListResult{
		OK:                true,
		LocalMode:         true,
		Detected:          root != "",
		DraftsRoot:        root,
		JianyingExe:       jyExe,
		JianyingInstalled: jyExe != "",
		JianyingRunning:   timeline.DefaultIsJianyingRunning(),
		CodecAvailable:    codec.Available,
		CanCrypto:         codec.CanCrypto,
		Drafts:            []JianyingDraftItem{},
	}
	if root == "" {
		res.Message = "未自动检测到剪映草稿目录，可点击路径选择器手动指定 JianyingPro Drafts 目录"
		return res
	}

	metaMap := loadRootMetaIndexMap(root)
	entries, err := os.ReadDir(root)
	if err != nil {
		res.Message = "读取剪映草稿目录失败：" + err.Error()
		return res
	}

	// Also handle case where user selected a single draft folder directly instead of the root!
	if contentFile, _, fErr := timeline.FindDraftContentFile(root); fErr == nil && contentFile != "" {
		if it, ok := inspectSingleJianyingDraftQuick(root, contentFile, metaMap); ok {
			res.Drafts = append(res.Drafts, it)
			return res
		}
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "__") {
			continue
		}
		subDir := filepath.Join(root, name)
		contentFile, _, err := timeline.FindDraftContentFile(subDir)
		if err != nil {
			continue
		}
		if it, ok := inspectSingleJianyingDraftQuick(subDir, contentFile, metaMap); ok {
			res.Drafts = append(res.Drafts, it)
		}
	}

	sort.SliceStable(res.Drafts, func(i, j int) bool {
		if res.Drafts[i].updatedUnix != res.Drafts[j].updatedUnix {
			return res.Drafts[i].updatedUnix > res.Drafts[j].updatedUnix
		}
		return res.Drafts[i].Name < res.Drafts[j].Name
	})
	return res
}

func inspectSingleJianyingDraftQuick(draftDir, contentFile string, metaMap map[string]rootMetaDraftEntry) (JianyingDraftItem, bool) {
	fi, err := os.Stat(contentFile)
	if err != nil || fi.IsDir() {
		return JianyingDraftItem{}, false
	}
	folderName := filepath.Base(draftDir)
	item := JianyingDraftItem{
		ID:          folderName,
		Name:        folderName,
		DraftDir:    filepath.Clean(draftDir),
		UpdatedAt:   fi.ModTime().Format("2006-01-02 15:04:05"),
		updatedUnix: fi.ModTime().Unix(),
	}

	// Merge root_meta_info.json metadata if available
	if ent, ok := metaMap[strings.ToLower(filepath.Clean(draftDir))]; ok {
		if ent.ID != "" {
			item.ID = ent.ID
		}
		if ent.Name != "" {
			item.Name = ent.Name
		}
		if ent.DurationUs > 0 {
			item.DurationSec = math.Round((float64(ent.DurationUs)/1_000_000.0)*100) / 100
		}
		if ent.ModUnix > item.updatedUnix {
			item.updatedUnix = ent.ModUnix
			item.UpdatedAt = time.Unix(ent.ModUnix, 0).Format("2006-01-02 15:04:05")
		}
	} else if ent, ok := metaMap[strings.ToLower(folderName)]; ok {
		if ent.ID != "" {
			item.ID = ent.ID
		}
		if ent.Name != "" {
			item.Name = ent.Name
		}
		if ent.DurationUs > 0 {
			item.DurationSec = math.Round((float64(ent.DurationUs)/1_000_000.0)*100) / 100
		}
	}

	plainContent := isFilePlainJSONObject(contentFile)
	metaFile := filepath.Join(draftDir, "draft_meta_info.json")
	plainMeta := true
	if _, mErr := os.Stat(metaFile); mErr == nil {
		plainMeta = isFilePlainJSONObject(metaFile)
	}
	item.HasEncryptedMeta = !plainContent || !plainMeta

	if plainContent {
		if raw, rErr := os.ReadFile(contentFile); rErr == nil {
			if doc, dErr := timeline.DecodeLosslessJSONObject(raw); dErr == nil {
				if id, ok := doc["id"].(string); ok && strings.TrimSpace(id) != "" {
					item.ID = strings.TrimSpace(id)
				}
				if nm, ok := doc["name"].(string); ok && strings.TrimSpace(nm) != "" {
					item.Name = strings.TrimSpace(nm)
				}
				if durUs, ok := jsonAnyToInt64(doc["duration"]); ok && durUs > 0 {
					item.DurationSec = math.Round((float64(durUs)/1_000_000.0)*100) / 100
				}
				if trks, ok := doc["tracks"].([]any); ok {
					cnt := 0
					for _, tAny := range trks {
						if tm, ok := tAny.(map[string]any); ok {
							if tp, _ := tm["type"].(string); tp == "audio" {
								cnt++
							}
						}
					}
					item.AudioTrackCount = cnt
				}
			}
		}
	}
	return item, true
}

// InsertAudioIntoJianyingDraft copies the real audio into <draftDir>/Resources/huahua_audio/,
// backs up draft_content.json into <draftDir>/.huahua-backup/, and losslessly writes both
// materials.audios and the target audio track segment via internal/timeline raw JSON.
func (s *Service) InsertAudioIntoJianyingDraft(ctx context.Context, req JianyingInsertAudioRequest) (*JianyingInsertAudioResult, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式无法直接写入宿主机剪映草稿，请先下载到本地使用", ErrCreationForbidden)
	}
	draftDir := strings.TrimSpace(strings.Trim(req.DraftDir, `"`))
	if draftDir == "" || strings.Contains(draftDir, "\x00") {
		return nil, fmt.Errorf("%w: 请先选择目标剪映草稿目录", ErrCreationBadInput)
	}
	draftDir = filepath.Clean(draftDir)
	fi, err := os.Stat(draftDir)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%w: 目标剪映草稿目录不存在：%s", ErrCreationBadInput, draftDir)
	}
	contentFile, contentName, err := timeline.FindDraftContentFile(draftDir)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrCreationBadInput, err.Error())
	}

	sourceType := strings.ToLower(strings.TrimSpace(req.SourceType))
	if sourceType == "" {
		if strings.HasPrefix(strings.TrimSpace(req.TrackID), "cld_") {
			sourceType = "cloud"
		} else {
			sourceType = "local"
		}
	}

	// 1. Validate & open real source audio
	var srcFile *os.File
	var srcExt string
	var displayTitle string
	var trackKind string
	var trackCategory string
	var catalogDurationSec float64
	var cloudTrackID string

	switch sourceType {
	case "cloud":
		tr, fullPath, rErr := s.resolveCloudTrackFile(req.TrackID)
		if rErr != nil {
			return nil, rErr
		}
		f, oErr := os.Open(fullPath)
		if oErr != nil {
			return nil, ErrCreationNotFound
		}
		srcFile = f
		srcExt = strings.ToLower(filepath.Ext(fullPath))
		displayTitle = defaultStrC(req.Title, tr.Title)
		trackKind = tr.Kind
		trackCategory = tr.Category
		catalogDurationSec = tr.DurationSeconds
		cloudTrackID = tr.ID
	case "local":
		s.ensureLocalAudioIndexLoaded()
		s.audioMu.RLock()
		item, ok := s.audioIndexByID[strings.TrimSpace(req.TrackID)]
		allowedRoots := append([]string(nil), s.audioAllowedRoots...)
		s.audioMu.RUnlock()
		if !ok || item == nil {
			return nil, ErrCreationNotFound
		}
		f, resolvedPath, _, _, oErr := openAudioFileWithFailover(item.FullPath, item.SourceRoot, allowedRoots)
		if oErr != nil {
			return nil, oErr
		}
		srcFile = f
		srcExt = strings.ToLower(filepath.Ext(resolvedPath))
		displayTitle = defaultStrC(req.Title, item.Name)
		trackKind = item.Kind
		trackCategory = item.Category
		catalogDurationSec = item.DurationSeconds
	default:
		return nil, fmt.Errorf("%w: 不支持的 sourceType（仅支持 cloud / local）", ErrCreationBadInput)
	}
	defer srcFile.Close()

	if srcExt == "" {
		srcExt = ".mp3"
	}

	// 2. Stream copy audio file (8MB buffer) into <draftDir>/Resources/huahua_audio/<safeName>.<ext>
	resAudioDir := filepath.Join(draftDir, "Resources", "huahua_audio")
	if err := os.MkdirAll(resAudioDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建剪映草稿音频资源目录失败: %w", err)
	}
	safeBase := sanitizeAudioFileName(displayTitle)
	if safeBase == "" {
		safeBase = "huahua_audio_" + randHex(4)
	}
	copiedPath, err := streamCopyAudio8MB(srcFile, resAudioDir, safeBase, srcExt)
	if err != nil {
		return nil, fmt.Errorf("复制音频到剪映草稿目录失败: %w", err)
	}

	// 3. Probe exact duration in microseconds (ffprobe -> pure-Go -> catalog fallback)
	durSec := 0.0
	if probed, pErr := s.probeAudioFileMeta(ctx, copiedPath, srcExt); pErr == nil && probed.DurationSec > 0 {
		durSec = probed.DurationSec
	}
	if durSec <= 0 && catalogDurationSec > 0 {
		durSec = catalogDurationSec
	}
	if durSec <= 0 {
		durSec = 3.0
	}
	durationUs := int64(math.Round(durSec * 1_000_000.0))
	if durationUs <= 0 {
		durationUs = 1_000_000
	}

	// 4. Backup original draft_content.json to <draftDir>/.huahua-backup/draft_content.<ts>.json BEFORE mutating
	origRawBytes, err := os.ReadFile(contentFile)
	if err != nil {
		return nil, fmt.Errorf("读取剪映草稿文件失败: %w", err)
	}
	backupDir := filepath.Join(draftDir, ".huahua-backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建草稿备份目录失败: %w", err)
	}
	stem := strings.TrimSuffix(contentName, filepath.Ext(contentName))
	if stem == "" {
		stem = "draft_content"
	}
	backupPath := filepath.Join(backupDir, fmt.Sprintf("%s.%s.json", stem, time.Now().Format("20060102_150405")))
	if err := writeFileAtomicCreation(backupPath, origRawBytes, 0o644); err != nil {
		return nil, fmt.Errorf("备份剪映原草稿失败: %w", err)
	}

	// 5. Load lossless raw JSON via internal/timeline (auto-decrypts via jy-draftc.exe when encrypted!)
	rawDraft, err := timeline.LoadRawJianyingDraft(draftDir, s.jianyingSearchRoots()...)
	if err != nil {
		return nil, fmt.Errorf("加载剪映草稿失败: %w", err)
	}

	doc := rawDraft.Doc
	mats, ok := doc["materials"].(map[string]any)
	if !ok || mats == nil {
		mats = map[string]any{}
		doc["materials"] = mats
	}
	audiosArr, _ := mats["audios"].([]any)

	matID := "hh_aud_mat_" + randHex(6)
	segID := "hh_aud_seg_" + randHex(6)
	audioType := "music"
	if trackKind == "音效" {
		audioType = "sound"
	}
	audioMat := map[string]any{
		"id":                matID,
		"local_material_id": matID,
		"name":              displayTitle,
		"path":              filepath.ToSlash(copiedPath),
		"type":              audioType,
		"duration":          durationUs,
		"category_name":     defaultStrC(trackCategory, "花花音乐音效库"),
		"source_platform":   0,
	}
	mats["audios"] = append(audiosArr, audioMat)

	// Volume: default 1.0, clamped 0.0..4.0
	vol := 1.0
	if req.Volume != nil {
		vol = *req.Volume
		if math.IsNaN(vol) || math.IsInf(vol, 0) {
			vol = 1.0
		}
		if vol < 0 {
			vol = 0
		}
		if vol > 4.0 {
			vol = 4.0
		}
		vol = math.Round(vol*1000) / 1000
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "at_time" {
		mode = "append_end"
	}

	tracksArr, _ := doc["tracks"].([]any)
	var startUs int64
	targetTrackIdx := -1
	createdNewTrack := false

	if mode == "append_end" {
		// Append to the end of the last existing audio track, or create a new audio track
		for idx, tAny := range tracksArr {
			tm, ok := tAny.(map[string]any)
			if !ok {
				continue
			}
			if tp, _ := tm["type"].(string); tp == "audio" {
				targetTrackIdx = idx
			}
		}
		if targetTrackIdx >= 0 {
			tm := tracksArr[targetTrackIdx].(map[string]any)
			segs, _ := tm["segments"].([]any)
			var maxEnd int64
			for _, sAny := range segs {
				if sm, ok := sAny.(map[string]any); ok {
					if tr, ok := sm["target_timerange"].(map[string]any); ok {
						st, _ := jsonAnyToInt64(tr["start"])
						du, _ := jsonAnyToInt64(tr["duration"])
						if st+du > maxEnd {
							maxEnd = st + du
						}
					}
				}
			}
			startUs = maxEnd
		} else {
			startUs = 0
		}
	} else {
		// Insert at specified timestamp: find an existing audio track without overlap, else create an independent audio track!
		startUs = int64(math.Round(math.Max(0, req.InsertAtSeconds) * 1_000_000.0))
		endUs := startUs + durationUs
		for idx, tAny := range tracksArr {
			tm, ok := tAny.(map[string]any)
			if !ok {
				continue
			}
			if tp, _ := tm["type"].(string); tp != "audio" {
				continue
			}
			if !audioTrackHasOverlap(tm, startUs, endUs) {
				targetTrackIdx = idx
				break
			}
		}
	}

	newSeg := map[string]any{
		"id":          segID,
		"material_id": matID,
		"target_timerange": map[string]any{
			"start":    startUs,
			"duration": durationUs,
		},
		"source_timerange": map[string]any{
			"start":    int64(0),
			"duration": durationUs,
		},
		"volume":              vol,
		"speed":               1.0,
		"visible":             true,
		"render_index":        0,
		"extra_material_refs": []any{},
	}

	if targetTrackIdx >= 0 {
		tm := tracksArr[targetTrackIdx].(map[string]any)
		segs, _ := tm["segments"].([]any)
		segs = append(segs, newSeg)
		// Keep segments sorted by target_timerange.start for clean timeline ordering
		sort.SliceStable(segs, func(i, j int) bool {
			return segmentStartUs(segs[i]) < segmentStartUs(segs[j])
		})
		tm["segments"] = segs
	} else {
		newTrack := map[string]any{
			"id":        "hh_trk_audio_" + randHex(4),
			"type":      "audio",
			"name":      "花花音乐音效轨",
			"attribute": 0,
			"flag":      0,
			"segments":  []any{newSeg},
		}
		tracksArr = append(tracksArr, newTrack)
		targetTrackIdx = len(tracksArr) - 1
		createdNewTrack = true
	}
	doc["tracks"] = tracksArr

	// Extend draft total duration only if the newly inserted audio goes past the end
	curDurUs, _ := jsonAnyToInt64(doc["duration"])
	if startUs+durationUs > curDurUs {
		doc["duration"] = startUs + durationUs
	}

	// 6. Save raw JSON back atomically (re-encrypts automatically if original was encrypted!)
	if err := timeline.SaveRawJianyingDraft(rawDraft); err != nil {
		return nil, fmt.Errorf("保存剪映草稿失败: %w", err)
	}

	// 7. Increment cloud track Jianying import stat
	if cloudTrackID != "" {
		s.incrementCloudAudioStat(cloudTrackID, false, true)
	}

	draftName, _ := doc["name"].(string)
	if strings.TrimSpace(draftName) == "" {
		draftName = filepath.Base(draftDir)
	}

	launched := false
	if req.OpenJianying && s.mode == "local" {
		if _, lErr := timeline.LaunchJianyingPro(); lErr == nil {
			launched = true
		}
	}

	return &JianyingInsertAudioResult{
		OK:               true,
		DraftName:        draftName,
		DraftDir:         draftDir,
		BackupPath:       backupPath,
		CopiedAudioPath:  copiedPath,
		MaterialID:       matID,
		SegmentID:        segID,
		InsertStartSec:   math.Round((float64(startUs)/1_000_000.0)*1000) / 1000,
		DurationSec:      math.Round((float64(durationUs)/1_000_000.0)*1000) / 1000,
		TrackIndex:       targetTrackIdx,
		CreatedNewTrack:  createdNewTrack,
		EncryptedDraft:   rawDraft.Encrypted,
		JianyingLaunched: launched,
	}, nil
}

func audioTrackHasOverlap(track map[string]any, startUs, endUs int64) bool {
	segs, _ := track["segments"].([]any)
	for _, sAny := range segs {
		sm, ok := sAny.(map[string]any)
		if !ok {
			continue
		}
		tr, ok := sm["target_timerange"].(map[string]any)
		if !ok {
			continue
		}
		s, _ := jsonAnyToInt64(tr["start"])
		d, _ := jsonAnyToInt64(tr["duration"])
		if d <= 0 {
			continue
		}
		if startUs < s+d && endUs > s {
			return true
		}
	}
	return false
}

func segmentStartUs(segAny any) int64 {
	sm, ok := segAny.(map[string]any)
	if !ok {
		return 0
	}
	tr, ok := sm["target_timerange"].(map[string]any)
	if !ok {
		return 0
	}
	st, _ := jsonAnyToInt64(tr["start"])
	return st
}

func streamCopyAudio8MB(src io.Reader, destDir, safeBase, ext string) (string, error) {
	tmpPath := filepath.Join(destDir, ".copy-"+randHex(6)+ext)
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	hasher := sha256.New()
	buf := make([]byte, jianyingCopyBufBytes)
	_, copyErr := io.CopyBuffer(io.MultiWriter(out, hasher), src, buf)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return "", copyErr
		}
		if syncErr != nil {
			return "", syncErr
		}
		return "", closeErr
	}
	newHash := hex.EncodeToString(hasher.Sum(nil))

	cand := filepath.Join(destDir, safeBase+ext)
	if _, statErr := os.Stat(cand); statErr == nil {
		// If identical audio file already exists in Resources/huahua_audio, reuse cleanly!
		if oldHash, hErr := fileSHA256(cand); hErr == nil && oldHash == newHash {
			_ = os.Remove(tmpPath)
			return cand, nil
		}
		cand = filepath.Join(destDir, safeBase+"_"+newHash[:6]+ext)
		if _, statErr2 := os.Stat(cand); statErr2 == nil {
			_ = os.Remove(tmpPath)
			return cand, nil
		}
	}
	if err := os.Rename(tmpPath, cand); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return cand, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ============================================================================
// Shared Safe Helpers
// ============================================================================

func writeFileAtomicCreation(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp-" + randHex(5)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

func sanitizeAudioFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7F {
			continue
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', ';':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	for strings.Contains(clean, "..") {
		clean = strings.ReplaceAll(clean, "..", "_")
	}
	clean = strings.Trim(clean, ". _")
	runes := []rune(clean)
	if len(runes) > 80 {
		clean = string(runes[:80])
	}
	return clean
}

func sanitizeASCIIFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "huahua_audio"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func sanitizeAudioTags(tags []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, raw := range tags {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
		}) {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			low := strings.ToLower(t)
			if !seen[low] {
				seen[low] = true
				out = append(out, t)
				if len(out) >= 12 {
					return out
				}
			}
		}
	}
	return out
}

func jsonAnyToInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil {
			return int64(math.Round(f)), true
		}
	case float64:
		return int64(math.Round(n)), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

// LaunchJianyingForAudio allows the Audio Library UI to launch installed Jianying Pro directly in local mode.
func (s *Service) LaunchJianyingForAudio() (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端模式无法唤起本机剪映专业版", ErrCreationForbidden)
	}
	exe, err := timeline.LaunchJianyingPro()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrCreationBadInput, err.Error())
	}
	return map[string]any{
		"ok":          true,
		"jianyingExe": exe,
		"message":     "已启动剪映专业版",
	}, nil
}

// Ensure errors import is used cleanly
var _ = errors.Is
