package editing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// R4: Real Media HTTP Range 206 Streaming, H.264 Compat Cache, FFmpeg Frame
// Extraction, 16kHz PCM Audio Waveforms, Real MP4 Render w/ M27 Dual-Line ASS,
// and Jianying 6.0.1 root_meta_info.json Registration
// ============================================================================

var (
	mediaCompatMu    sync.Mutex
	mediaCompatLocks = make(map[string]*sync.Mutex)

	mediaCodecMu    sync.RWMutex
	mediaCodecCache = make(map[string]string)

	waveformCacheMu sync.RWMutex
	waveformCache   = make(map[string][]float64)
)

func lockForCompatKey(key string) *sync.Mutex {
	mediaCompatMu.Lock()
	defer mediaCompatMu.Unlock()
	m, ok := mediaCompatLocks[key]
	if !ok {
		m = &sync.Mutex{}
		mediaCompatLocks[key] = m
	}
	return m
}

func (s *Service) resolveProjectAssetFile(userID, projectID, assetOrClipID string) (*EditProject, ProbedMedia, string, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, ProbedMedia{}, "", err
	}
	s.mu.Lock()
	proj, err := s.requireOwnedProjectLocked(userID, projectID)
	if err != nil {
		s.mu.Unlock()
		return nil, ProbedMedia{}, "", err
	}
	lookupID := strings.TrimSpace(assetOrClipID)
	asset, ok := proj.Assets[lookupID]
	if !ok && proj.Timeline != nil {
		for _, c := range proj.Timeline.Clips {
			if c.ID == lookupID && c.AssetID != "" {
				if a, found := proj.Assets[c.AssetID]; found {
					asset = a
					ok = true
					break
				}
			}
		}
	}
	projCopy := s.sanitizeProjectForClient(userID, proj)
	s.mu.Unlock()

	if !ok {
		return nil, ProbedMedia{}, "", fmt.Errorf("工程中未找到指定媒体素材: %s", lookupID)
	}
	absPath := strings.TrimSpace(asset.Path)
	if s.sandbox.IsServerMode() {
		verified, exists := s.sandbox.CheckEmbeddedMaterialFile(userID, absPath)
		if !exists {
			return nil, ProbedMedia{}, "", ErrSandboxForbidden
		}
		absPath = verified
	} else {
		if !isRegularFile(absPath) {
			return nil, ProbedMedia{}, "", fmt.Errorf("媒体文件不存在或已被移动: %s", filepath.Base(absPath))
		}
	}
	return projCopy, asset, absPath, nil
}

func contentTypeForMediaPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".ts":
		return "video/mp2t"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a", ".aac":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func probeVideoCodec(ctx context.Context, tc FFmpegToolchain, absPath string, mtimeNano int64) string {
	cacheKey := fmt.Sprintf("%s|%d", absPath, mtimeNano)
	mediaCodecMu.RLock()
	if c, ok := mediaCodecCache[cacheKey]; ok {
		mediaCodecMu.RUnlock()
		return c
	}
	mediaCodecMu.RUnlock()

	if !tc.Available || tc.FFprobePath == "" {
		return ""
	}
	pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pCtx, tc.FFprobePath,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=codec_name",
		"-of", "default=noprint_wrappers=1:nokey=1",
		absPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	codec := strings.ToLower(strings.TrimSpace(string(out)))
	mediaCodecMu.Lock()
	if len(mediaCodecCache) > 256 {
		mediaCodecCache = make(map[string]string)
	}
	mediaCodecCache[cacheKey] = codec
	mediaCodecMu.Unlock()
	return codec
}

func needsCompatTranscode(absPath, codec string, forceCompat bool) bool {
	if forceCompat {
		return true
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	if ext != ".mp4" && ext != ".m4v" && ext != ".webm" {
		return true
	}
	if codec == "" {
		return false
	}
	switch codec {
	case "h264", "avc1", "vp8", "vp9", "av1":
		return false
	default:
		return true
	}
}

func (s *Service) ensureCompatibleH264Preview(ctx context.Context, absPath string, asset ProbedMedia) (string, error) {
	tc := s.Toolchain()
	if !tc.Available || tc.FFmpegPath == "" {
		return absPath, nil
	}
	cacheDir := filepath.Join(s.stateDir, "compat_cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return absPath, err
	}
	key := strings.TrimSpace(asset.SHA256)
	if len(key) > 24 {
		key = key[:24]
	}
	if key == "" {
		key = sanitizeFileName(asset.ID)
	}
	target := filepath.Join(cacheDir, key+".mp4")
	if isRegularFile(target) {
		return target, nil
	}

	mu := lockForCompatKey(key)
	mu.Lock()
	defer mu.Unlock()
	if isRegularFile(target) {
		return target, nil
	}

	tmp := filepath.Join(cacheDir, key+"."+newHexID(4)+".tmp.mp4")
	defer func() { _ = os.Remove(tmp) }()

	tCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(tCtx, tc.FFmpegPath,
		"-nostdin", "-hide_banner", "-v", "error", "-y",
		"-i", absPath,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-vf", "scale='min(1280,iw)':-2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast", "-crf", "22",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		tmp,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("兼容 H.264 预览转码失败: %v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}
	return target, nil
}

// ServeProjectMediaStream streams a project's media asset with real HTTP 206 Partial Content
// Range support via http.ServeContent and automatic H.264 browser compatibility caching.
func (s *Service) ServeProjectMediaStream(w http.ResponseWriter, r *http.Request, userID, projectID, assetID string) {
	_, asset, absPath, err := s.resolveProjectAssetFile(userID, projectID, assetID)
	if err != nil {
		writeEditingJSONError(w, err)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil {
		writeEditingJSONError(w, err)
		return
	}

	servePath := absPath
	if asset.Kind == "video" {
		forceCompat := r.URL.Query().Get("compat") == "1" || strings.EqualFold(r.URL.Query().Get("compat"), "true")
		codec := probeVideoCodec(r.Context(), s.Toolchain(), absPath, info.ModTime().UnixNano())
		if needsCompatTranscode(absPath, codec, forceCompat) {
			if compatPath, cErr := s.ensureCompatibleH264Preview(r.Context(), absPath, asset); cErr == nil && isRegularFile(compatPath) {
				servePath = compatPath
				if st, sErr := os.Stat(servePath); sErr == nil {
					info = st
				}
			}
		}
	}

	f, err := os.Open(servePath)
	if err != nil {
		writeEditingJSONError(w, err)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", contentTypeForMediaPath(servePath))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(servePath), info.ModTime(), f)
}

// RenderProjectFrameJPEG extracts a genuine JPEG frame at the requested timeline or source timestamp
// using FFmpeg, caching decoded thumbnails for fast timeline filmstrips and Codex visual inspection.
func (s *Service) RenderProjectFrameJPEG(ctx context.Context, userID, projectID string, atSec float64, assetID string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if math.IsNaN(atSec) || math.IsInf(atSec, 0) || atSec < 0 {
		atSec = 0
	}
	tc := s.Toolchain()
	if !tc.Available || tc.FFmpegPath == "" {
		return nil, errors.New("未检测到 FFmpeg，无法抽取视频帧")
	}

	var absPath string
	var sourcePos float64
	var cacheKeyID string

	if strings.TrimSpace(assetID) != "" {
		_, asset, resolved, err := s.resolveProjectAssetFile(userID, projectID, assetID)
		if err != nil {
			return nil, err
		}
		if asset.Kind != "video" && asset.Kind != "image" {
			return nil, errors.New("仅支持从视频或图片素材抽取画面帧")
		}
		absPath = resolved
		sourcePos = atSec
		if asset.DurationSec > 0.05 && sourcePos >= asset.DurationSec {
			sourcePos = math.Max(0, asset.DurationSec-0.04)
		}
		cacheKeyID = defaultText(asset.SHA256, asset.ID)
	} else {
		if _, err := s.sandbox.UserRoot(userID); err != nil {
			return nil, err
		}
		s.mu.Lock()
		proj, err := s.requireOwnedProjectLocked(userID, projectID)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		vids := proj.Timeline.OrderedVideoClips()
		if len(vids) == 0 {
			s.mu.Unlock()
			return nil, errors.New("当前时间线没有视频片段")
		}
		var chosen *timeline.Clip
		for i := range vids {
			st := vids[i].TimelineIn.SecondsFloat()
			ed := vids[i].TimelineOut().SecondsFloat()
			if atSec >= st-1e-4 && atSec < ed+1e-4 {
				chosen = &vids[i]
				break
			}
		}
		if chosen == nil {
			chosen = &vids[len(vids)-1]
		}
		asset, hasAsset := proj.Assets[chosen.AssetID]
		s.mu.Unlock()

		if !hasAsset {
			return nil, fmt.Errorf("片段 [%s] 未绑定真实本地视频素材 (assetId=%s)", chosen.Name, chosen.AssetID)
		}
		absPath = strings.TrimSpace(asset.Path)
		if s.sandbox.IsServerMode() {
			verified, ok := s.sandbox.CheckEmbeddedMaterialFile(userID, absPath)
			if !ok {
				return nil, ErrSandboxForbidden
			}
			absPath = verified
		} else if !isRegularFile(absPath) {
			return nil, fmt.Errorf("视频文件不存在: %s", filepath.Base(absPath))
		}
		offsetInClip := math.Max(0, atSec-chosen.TimelineIn.SecondsFloat())
		sourcePos = chosen.SourceIn.SecondsFloat() + offsetInClip*chosen.EffectiveSpeed()
		if asset.DurationSec > 0.05 && sourcePos >= asset.DurationSec {
			sourcePos = math.Max(0, asset.DurationSec-0.04)
		}
		cacheKeyID = defaultText(asset.SHA256, asset.ID)
	}

	if len(cacheKeyID) > 20 {
		cacheKeyID = cacheKeyID[:20]
	}
	frameBucket := int64(math.Round(sourcePos * 24.0))
	thumbDir := filepath.Join(s.stateDir, "thumb_cache")
	thumbFile := filepath.Join(thumbDir, fmt.Sprintf("%s_f%d.jpg", sanitizeFileName(cacheKeyID), frameBucket))
	if cached, err := os.ReadFile(thumbFile); err == nil && len(cached) > 100 && cached[0] == 0xFF && cached[1] == 0xD8 {
		return cached, nil
	}

	decodeAt := func(pos float64) ([]byte, error) {
		fCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(fCtx, tc.FFmpegPath,
			"-nostdin", "-hide_banner", "-v", "error",
			"-ss", fmt.Sprintf("%.6f", math.Max(0, pos)),
			"-i", absPath,
			"-frames:v", "1",
			"-vf", "scale=640:640:force_original_aspect_ratio=decrease",
			"-f", "image2pipe",
			"-c:v", "mjpeg",
			"-q:v", "3",
			"pipe:1",
		)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("FFmpeg 抽帧失败: %v (%s)", err, strings.TrimSpace(errBuf.String()))
		}
		return outBuf.Bytes(), nil
	}

	jpegBytes, err := decodeAt(sourcePos)
	if (err != nil || len(jpegBytes) < 100) && sourcePos > 0.1 {
		jpegBytes, err = decodeAt(math.Max(0, sourcePos-0.25))
	}
	if err != nil {
		return nil, err
	}
	if len(jpegBytes) < 100 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return nil, errors.New("该时间位置未能解码出有效 JPEG 画面")
	}

	if os.MkdirAll(thumbDir, 0o755) == nil {
		tmp := thumbFile + "." + newHexID(4) + ".tmp"
		if os.WriteFile(tmp, jpegBytes, 0o644) == nil {
			_ = os.Rename(tmp, thumbFile)
		}
	}
	return jpegBytes, nil
}

// ExtractAudioWaveformPeaks decodes real 16kHz mono signed 16-bit PCM audio via FFmpeg
// and returns normalized waveform peaks in [0.0, 1.0].
func (s *Service) ExtractAudioWaveformPeaks(ctx context.Context, userID, projectID, assetID string, bucketCount int) ([]float64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if bucketCount <= 0 {
		bucketCount = 180
	}
	if bucketCount < 16 {
		bucketCount = 16
	}
	if bucketCount > 600 {
		bucketCount = 600
	}

	_, asset, absPath, err := s.resolveProjectAssetFile(userID, projectID, assetID)
	if err != nil {
		return nil, err
	}
	if asset.Kind != "audio" && !asset.HasAudio {
		return nil, errors.New("指定素材不包含有效音频轨道")
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}

	cacheKey := fmt.Sprintf("%s|%d|%d|%d", absPath, info.ModTime().UnixNano(), info.Size(), bucketCount)
	waveformCacheMu.RLock()
	if cached, ok := waveformCache[cacheKey]; ok {
		cp := append([]float64(nil), cached...)
		waveformCacheMu.RUnlock()
		return cp, nil
	}
	waveformCacheMu.RUnlock()

	tc := s.Toolchain()
	if !tc.Available || tc.FFmpegPath == "" {
		return nil, errors.New("未检测到 FFmpeg，无法提取 16kHz PCM 音频波形")
	}

	wCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(wCtx, tc.FFmpegPath,
		"-nostdin", "-hide_banner", "-v", "error",
		"-i", absPath,
		"-map", "0:a:0",
		"-ac", "1",
		"-ar", "16000",
		"-f", "s16le",
		"pipe:1",
	)
	var pcmBuf, errBuf bytes.Buffer
	cmd.Stdout = &pcmBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("FFmpeg 解码 16kHz PCM 失败: %v (%s)", err, strings.TrimSpace(errBuf.String()))
	}

	raw := pcmBuf.Bytes()
	sampleCount := len(raw) / 2
	if sampleCount == 0 {
		return nil, errors.New("音频 PCM 解码为空")
	}

	actualBuckets := bucketCount
	if sampleCount < actualBuckets {
		actualBuckets = sampleCount
	}
	rawPeaks := make([]int32, actualBuckets)
	var globalMax int32 = 3500

	for b := 0; b < actualBuckets; b++ {
		startIdx := (b * sampleCount) / actualBuckets
		endIdx := ((b + 1) * sampleCount) / actualBuckets
		if endIdx <= startIdx {
			endIdx = startIdx + 1
		}
		var maxAbs int32
		for idx := startIdx; idx < endIdx && idx < sampleCount; idx++ {
			v := int16(binary.LittleEndian.Uint16(raw[idx*2 : idx*2+2]))
			av := int32(v)
			if av < 0 {
				av = -av
			}
			if av > maxAbs {
				maxAbs = av
			}
		}
		rawPeaks[b] = maxAbs
		if maxAbs > globalMax {
			globalMax = maxAbs
		}
	}

	peaks := make([]float64, actualBuckets)
	for i, pk := range rawPeaks {
		val := float64(pk) / float64(globalMax)
		if val > 1.0 {
			val = 1.0
		}
		peaks[i] = math.Round(val*1000) / 1000
	}

	waveformCacheMu.Lock()
	if len(waveformCache) > 120 {
		waveformCache = make(map[string][]float64)
	}
	waveformCache[cacheKey] = append([]float64(nil), peaks...)
	waveformCacheMu.Unlock()

	return peaks, nil
}

// ============================================================================
// Real FFmpeg MP4 Rendering (Video Concat + Multi-Track Audio Mix + M27 Dual-Line ASS Burn-In)
// ============================================================================

type RenderMP4Request struct {
	ProjectID     string                        `json:"projectId"`
	OutputDir     string                        `json:"outputDir,omitempty"`
	Filename      string                        `json:"filename,omitempty"`
	AspectRatio   string                        `json:"aspectRatio,omitempty"`
	CanvasWidth   int                           `json:"canvasWidth,omitempty"`
	CanvasHeight  int                           `json:"canvasHeight,omitempty"`
	StyleConfig   *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`
	SubtitleStyle *timeline.SubtitleStyleConfig `json:"subtitleStyle,omitempty"`
	BurnSubtitles *bool                         `json:"burnSubtitles,omitempty"`
}

type RenderMP4Result struct {
	OK           bool    `json:"ok"`
	ProjectID    string  `json:"projectId"`
	Filename     string  `json:"filename"`
	OutputPath   string  `json:"outputPath"`
	DisplayPath  string  `json:"displayPath"`
	DownloadURL  string  `json:"downloadUrl"`
	SizeBytes    int64   `json:"sizeBytes"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	AspectRatio  string  `json:"aspectRatio"`
	DurationSec  float64 `json:"durationSec"`
	FPS          float64 `json:"fps"`
	SubtitleMode string  `json:"subtitleMode,omitempty"`
	CaptionCount int     `json:"captionCount"`
	ASSPath      string  `json:"assPath,omitempty"`
	ASSContent   string  `json:"assContent,omitempty"`
}

func (s *Service) RenderProjectMP4(ctx context.Context, userID string, req RenderMP4Request) (*RenderMP4Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tc := s.Toolchain()
	if !tc.Available || tc.FFmpegPath == "" {
		return nil, errors.New("未检测到 FFmpeg，无法导出 MP4 成片")
	}

	outDir, err := s.sandbox.ResolvePath(userID, req.OutputDir, "renders")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建成片输出目录失败: %w", err)
	}

	s.mu.Lock()
	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	projID := proj.ID
	tl := proj.Timeline.Clone()
	assetsCopy := make(map[string]ProbedMedia, len(proj.Assets))
	for k, v := range proj.Assets {
		assetsCopy[k] = v
	}
	s.mu.Unlock()

	// Apply M27 free aspect ratio / custom canvas / dual-line subtitle style overrides
	styleOverride := req.StyleConfig
	if styleOverride == nil {
		styleOverride = req.SubtitleStyle
	}
	if styleOverride != nil {
		if err := tl.SetSubtitleStyle(*styleOverride); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(req.AspectRatio) != "" || (req.CanvasWidth > 0 && req.CanvasHeight > 0) {
		if err := tl.SetCanvas(req.AspectRatio, req.CanvasWidth, req.CanvasHeight); err != nil {
			return nil, err
		}
	}

	width, height, normRatio, err := tl.EffectiveCanvasDimensionsWithError()
	if err != nil {
		return nil, err
	}
	fps := 30.0
	if tl.FPSNum > 0 && tl.FPSDen > 0 {
		fps = math.Round((float64(tl.FPSNum)/float64(tl.FPSDen))*1000) / 1000
	} else if tl.BaseRate > 0 {
		fps = float64(tl.BaseRate)
	}

	vids := tl.OrderedVideoClips()
	if len(vids) == 0 {
		return nil, errors.New("当前时间线没有视频片段，请先导入视频素材或添加分镜")
	}

	// Prepare verified local path resolver for project assets
	resolveAssetDiskPath := func(assetID string) (ProbedMedia, string, bool) {
		a, ok := assetsCopy[assetID]
		if !ok || strings.TrimSpace(a.Path) == "" {
			return ProbedMedia{}, "", false
		}
		p := strings.TrimSpace(a.Path)
		if s.sandbox.IsServerMode() {
			verified, okFile := s.sandbox.CheckEmbeddedMaterialFile(userID, p)
			return a, verified, okFile
		}
		return a, p, isRegularFile(p)
	}

	workDir, err := os.MkdirTemp(outDir, ".render-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时渲染目录失败: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	runFFmpeg := func(args []string, timeout time.Duration) error {
		fCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(fCtx, tc.FFmpegPath, append([]string{"-nostdin", "-hide_banner", "-v", "error", "-y"}, args...)...)
		cmd.Dir = workDir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("FFmpeg 编码失败: %v (%s)", err, truncatePreview(strings.TrimSpace(stderr.String()), 320))
		}
		return nil
	}

	zoom := 1.0
	if tl.FramingZoom > 100 && tl.FramingZoom <= 180 {
		zoom = float64(tl.FramingZoom) / 100.0
	}
	zw := int(math.Round(float64(width)*zoom/2.0)) * 2
	zh := int(math.Round(float64(height)*zoom/2.0)) * 2
	if zw < width {
		zw = width
	}
	if zh < height {
		zh = height
	}

	// 1. Encode normalized video segments (respecting clip gaps with black frames so timeline timing is exact)
	var clipEntries strings.Builder
	var videoCursorSec float64 = 0
	segIdx := 0

	appendBlackVideo := func(durSec float64) error {
		if durSec <= 0.005 {
			return nil
		}
		segIdx++
		segName := fmt.Sprintf("vseg-%04d.mkv", segIdx)
		err := runFFmpeg([]string{
			"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x10141c:s=%dx%d:r=%.3f:d=%.6f", width, height, fps, durSec),
			"-an",
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "18", "-pix_fmt", "yuv420p",
			segName,
		}, 90*time.Second)
		if err != nil {
			return err
		}
		clipEntries.WriteString(fmt.Sprintf("file '%s'\nduration %.6f\n", segName, durSec))
		return nil
	}

	for _, c := range vids {
		clipStart := c.TimelineIn.SecondsFloat()
		clipDur := c.Duration.SecondsFloat()
		if clipDur <= 0.005 {
			continue
		}
		if clipStart > videoCursorSec+0.005 {
			if err := appendBlackVideo(clipStart - videoCursorSec); err != nil {
				return nil, err
			}
			videoCursorSec = clipStart
		}

		segIdx++
		segName := fmt.Sprintf("vseg-%04d.mkv", segIdx)
		asset, diskPath, hasFile := resolveAssetDiskPath(c.AssetID)
		speed := c.EffectiveSpeed()
		srcIn := c.SourceIn.SecondsFloat()

		if hasFile && asset.Kind == "video" {
			vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", zw, zh, width, height)
			if math.Abs(speed-1.0) > 1e-4 {
				vf = fmt.Sprintf("setpts=PTS/%.6f,%s", speed, vf)
			}
			vf = fmt.Sprintf("%s,fps=%.3f,tpad=stop_mode=clone:stop_duration=0.10,format=yuv420p", vf, fps)
			err := runFFmpeg([]string{
				"-ss", fmt.Sprintf("%.6f", srcIn),
				"-i", diskPath,
				"-an", "-map", "0:v:0",
				"-t", fmt.Sprintf("%.6f", clipDur),
				"-vf", vf,
				"-c:v", "libx264", "-preset", "ultrafast", "-crf", "16", "-pix_fmt", "yuv420p",
				segName,
			}, maxDuration(120*time.Second, time.Duration(clipDur*10)*time.Second))
			if err != nil {
				return nil, err
			}
		} else if hasFile && asset.Kind == "image" {
			vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,fps=%.3f,format=yuv420p", zw, zh, width, height, fps)
			err := runFFmpeg([]string{
				"-loop", "1", "-i", diskPath,
				"-an", "-t", fmt.Sprintf("%.6f", clipDur),
				"-vf", vf,
				"-c:v", "libx264", "-preset", "ultrafast", "-crf", "16", "-pix_fmt", "yuv420p",
				segName,
			}, 90*time.Second)
			if err != nil {
				return nil, err
			}
		} else {
			if err := runFFmpeg([]string{
				"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x161d29:s=%dx%d:r=%.3f:d=%.6f", width, height, fps, clipDur),
				"-an",
				"-c:v", "libx264", "-preset", "ultrafast", "-crf", "18", "-pix_fmt", "yuv420p",
				segName,
			}, 90*time.Second); err != nil {
				return nil, err
			}
		}

		clipEntries.WriteString(fmt.Sprintf("file '%s'\nduration %.6f\n", segName, clipDur))
		videoCursorSec = clipStart + clipDur
	}

	totalDurSec := math.Max(videoCursorSec, tl.TotalDuration().SecondsFloat())
	if totalDurSec <= 0.01 {
		return nil, errors.New("时间线总时长无效，无法渲染 MP4")
	}
	if err := os.WriteFile(filepath.Join(workDir, "clips.txt"), []byte(clipEntries.String()), 0o644); err != nil {
		return nil, err
	}

	// 2. Build primary voice/original audio bed (aligned with silence gaps so A/V stays 100% locked)
	type audioSegSpec struct {
		startSec float64
		durSec   float64
		srcInSec float64
		diskPath string
		gainDB   float64
		speed    float64
	}
	var voiceSpecs []audioSegSpec
	voiceGroupSet := make(map[string]bool)
	for _, c := range tl.Clips {
		if c.Track == timeline.TrackVoice {
			if c.LinkGroupID != "" {
				voiceGroupSet[c.LinkGroupID] = true
			}
			if a, p, ok := resolveAssetDiskPath(c.AssetID); ok && (a.Kind == "audio" || a.HasAudio) {
				gain := c.GainDB
				if gain == 0 && tl.VoiceGainDB != 0 {
					gain = tl.VoiceGainDB
				}
				voiceSpecs = append(voiceSpecs, audioSegSpec{
					startSec: c.TimelineIn.SecondsFloat(),
					durSec:   c.Duration.SecondsFloat(),
					srcInSec: c.SourceIn.SecondsFloat(),
					diskPath: p,
					gainDB:   gain,
					speed:    c.EffectiveSpeed(),
				})
			}
		}
	}
	// Include embedded audio from video clips that don't have a detached voice clip
	for _, c := range vids {
		if c.LinkGroupID != "" && voiceGroupSet[c.LinkGroupID] {
			continue
		}
		if a, p, ok := resolveAssetDiskPath(c.AssetID); ok && a.HasAudio {
			gain := c.GainDB
			if gain == 0 && tl.VoiceGainDB != 0 {
				gain = tl.VoiceGainDB
			}
			voiceSpecs = append(voiceSpecs, audioSegSpec{
				startSec: c.TimelineIn.SecondsFloat(),
				durSec:   c.Duration.SecondsFloat(),
				srcInSec: c.SourceIn.SecondsFloat(),
				diskPath: p,
				gainDB:   gain,
				speed:    c.EffectiveSpeed(),
			})
		}
	}
	sort.SliceStable(voiceSpecs, func(i, j int) bool { return voiceSpecs[i].startSec < voiceSpecs[j].startSec })

	var voiceEntries strings.Builder
	voiceIdx := 0
	var voiceCursor float64 = 0

	writeVoiceChunk := func(args []string, durSec float64) error {
		if durSec <= 0.002 {
			return nil
		}
		voiceIdx++
		name := fmt.Sprintf("voice-%04d.wav", voiceIdx)
		fullArgs := append(append([]string{}, args...),
			"-t", fmt.Sprintf("%.6f", durSec),
			"-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le",
			name,
		)
		if err := runFFmpeg(fullArgs, 90*time.Second); err != nil {
			return err
		}
		voiceEntries.WriteString(fmt.Sprintf("file '%s'\n", name))
		return nil
	}

	silenceInput := []string{"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo"}
	for _, vs := range voiceSpecs {
		if vs.durSec <= 0.005 {
			continue
		}
		if vs.startSec > voiceCursor+0.005 {
			if err := writeVoiceChunk(silenceInput, vs.startSec-voiceCursor); err != nil {
				return nil, err
			}
			voiceCursor = vs.startSec
		}
		af := fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false:latency=true,apad", vs.gainDB)
		if math.Abs(vs.speed-1.0) > 1e-4 && vs.speed >= 0.5 && vs.speed <= 2.0 {
			af = fmt.Sprintf("atempo=%.4f,%s", vs.speed, af)
		}
		err := writeVoiceChunk([]string{
			"-ss", fmt.Sprintf("%.6f", vs.srcInSec),
			"-i", vs.diskPath,
			"-map", "0:a:0",
			"-af", af,
		}, vs.durSec)
		if err != nil {
			// Fallback to silence if specific stream lacks decodable audio
			if sErr := writeVoiceChunk(silenceInput, vs.durSec); sErr != nil {
				return nil, sErr
			}
		}
		voiceCursor = math.Max(voiceCursor, vs.startSec+vs.durSec)
	}
	if totalDurSec > voiceCursor+0.005 || voiceIdx == 0 {
		rem := totalDurSec - voiceCursor
		if rem < 0.05 {
			rem = totalDurSec
		}
		if err := writeVoiceChunk(silenceInput, rem); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(workDir, "voice.txt"), []byte(voiceEntries.String()), 0o644); err != nil {
		return nil, err
	}

	// 3. Collect real BGM / SFX audio overlays
	type overlayAudio struct {
		path     string
		startSec float64
		durSec   float64
		srcInSec float64
		gainDB   float64
		isMusic  bool
	}
	var extraAudios []overlayAudio
	for _, c := range tl.Clips {
		if c.Track != timeline.TrackBGM && c.Track != timeline.TrackSFX {
			continue
		}
		a, p, ok := resolveAssetDiskPath(c.AssetID)
		if !ok || (a.Kind != "audio" && !a.HasAudio) {
			continue
		}
		dur := c.Duration.SecondsFloat()
		if dur <= 0.01 {
			continue
		}
		gain := c.GainDB
		if gain == 0 {
			if c.Track == timeline.TrackBGM {
				gain = -14.0
			} else {
				gain = -6.0
			}
		}
		extraAudios = append(extraAudios, overlayAudio{
			path:     p,
			startSec: math.Max(0, c.TimelineIn.SecondsFloat()),
			durSec:   dur,
			srcInSec: math.Max(0, c.SourceIn.SecondsFloat()),
			gainDB:   gain,
			isMusic:  c.Track == timeline.TrackBGM,
		})
	}

	// 4. Generate M27 dual-line independent ASS subtitle file (PlayResX/PlayResY + Line1 & Line2 independent styles/heights!)
	burnSubs := true
	if req.BurnSubtitles != nil {
		burnSubs = *req.BurnSubtitles
	}
	cues, resolvedSubMode := buildTimelineRenderSubtitleCues(tl)
	styleCfg := timeline.DefaultSubtitleStyleConfig()
	if tl.SubtitleStyle != nil {
		styleCfg = timeline.NormalizeSubtitleStyleConfig(tl.SubtitleStyle, normRatio, width, height)
	} else {
		styleCfg = timeline.NormalizeSubtitleStyleConfig(&styleCfg, normRatio, width, height)
	}

	assContent := ""
	hasBurnedASS := false
	if len(cues) > 0 {
		assContent = RenderAlignedASS(cues, resolvedSubMode, styleCfg, tl.StripPunctuation, false)
		if burnSubs {
			if err := os.WriteFile(filepath.Join(workDir, "captions.ass"), []byte(assContent), 0o644); err != nil {
				return nil, fmt.Errorf("写入 M27 ASS 字幕失败: %w", err)
			}
			hasBurnedASS = true
		}
	}

	// 5. Final FFmpeg filter_complex assembly & MP4 encode
	finalArgs := []string{
		"-f", "concat", "-safe", "1", "-i", "clips.txt",
		"-f", "concat", "-safe", "1", "-i", "voice.txt",
	}
	var filters []string
	for idx, ea := range extraAudios {
		inIdx := idx + 2
		finalArgs = append(finalArgs, "-i", ea.path)
		fade := 0.01
		if ea.isMusic || ea.durSec >= 4.0 {
			fade = 0.45
		}
		if fade > ea.durSec/4.0 {
			fade = ea.durSec / 4.0
		}
		delayMs := int64(math.Round(ea.startSec * 1000.0))
		filters = append(filters, fmt.Sprintf(
			"[%d:a:0]atrim=start=%.6f:duration=%.6f,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo,volume=%.2fdB,afade=t=in:d=%.4f,afade=t=out:st=%.4f:d=%.4f,adelay=%d:all=1[a%d]",
			inIdx, ea.srcInSec, ea.durSec, ea.gainDB, fade, math.Max(0, ea.durSec-fade), fade, delayMs, inIdx,
		))
	}
	audioMap := "1:a:0"
	if len(extraAudios) > 0 {
		var mixIn strings.Builder
		mixIn.WriteString("[1:a:0]")
		for idx := range extraAudios {
			mixIn.WriteString(fmt.Sprintf("[a%d]", idx+2))
		}
		filters = append(filters, fmt.Sprintf("%samix=inputs=%d:duration=first:normalize=0,alimiter=limit=0.96:latency=1[mix]", mixIn.String(), len(extraAudios)+1))
		audioMap = "[mix]"
	}
	videoMap := "0:v:0"
	if hasBurnedASS {
		filters = append(filters, "[0:v:0]ass=captions.ass[v]")
		videoMap = "[v]"
	}
	if len(filters) > 0 {
		if err := os.WriteFile(filepath.Join(workDir, "mix.txt"), []byte(strings.Join(filters, ";")), 0o644); err != nil {
			return nil, err
		}
		finalArgs = append(finalArgs, "-filter_complex_script", "mix.txt")
	}

	finalArgs = append(finalArgs,
		"-map", videoMap,
		"-map", audioMap,
		"-t", fmt.Sprintf("%.6f", totalDurSec),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "19", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k",
		"-movflags", "+faststart",
		"result.mp4",
	)
	if err := runFFmpeg(finalArgs, maxDuration(180*time.Second, time.Duration(totalDurSec*12)*time.Second)); err != nil {
		return nil, err
	}

	baseName := sanitizeFileName(req.Filename)
	if baseName == "" {
		title := sanitizeFileName(tl.Name)
		if title == "" {
			title = "花花成片"
		}
		baseName = fmt.Sprintf("%s_r%d_%s.mp4", title, tl.Revision, newHexID(3))
	}
	if !strings.HasSuffix(strings.ToLower(baseName), ".mp4") {
		baseName += ".mp4"
	}

	finalPath := filepath.Join(outDir, baseName)
	if err := os.Rename(filepath.Join(workDir, "result.mp4"), finalPath); err != nil {
		// Cross-device rename fallback
		rawOut, rErr := os.ReadFile(filepath.Join(workDir, "result.mp4"))
		if rErr != nil {
			return nil, rErr
		}
		if wErr := os.WriteFile(finalPath, rawOut, 0o644); wErr != nil {
			return nil, wErr
		}
	}

	assOutPath := ""
	if assContent != "" {
		assOutPath = strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + ".ass"
		_ = os.WriteFile(assOutPath, []byte(assContent), 0o644)
	}

	outW, outH := width, height
	outDur := totalDurSec
	var outSize int64
	if st, sErr := os.Stat(finalPath); sErr == nil {
		outSize = st.Size()
	}
	if pm, pErr := ProbeMediaFile(ctx, tc, finalPath); pErr == nil && pm != nil {
		if pm.Width > 0 && pm.Height > 0 {
			outW, outH = pm.Width, pm.Height
		}
		if pm.DurationSec > 0 {
			outDur = pm.DurationSec
		}
		if pm.SizeBytes > 0 {
			outSize = pm.SizeBytes
		}
	}

	dispPath := s.sandbox.DisplayPath(userID, finalPath)
	outPathResp := finalPath
	assPathResp := assOutPath
	if s.sandbox.IsServerMode() {
		outPathResp = dispPath
		if assOutPath != "" {
			assPathResp = s.sandbox.DisplayPath(userID, assOutPath)
		}
	}

	return &RenderMP4Result{
		OK:           true,
		ProjectID:    projID,
		Filename:     baseName,
		OutputPath:   outPathResp,
		DisplayPath:  dispPath,
		DownloadURL:  fmt.Sprintf("/api/v1/editing/projects/%s/renders/%s", url.PathEscape(projID), url.PathEscape(baseName)),
		SizeBytes:    outSize,
		Width:        outW,
		Height:       outH,
		AspectRatio:  normRatio,
		DurationSec:  math.Round(outDur*1000) / 1000,
		FPS:          fps,
		SubtitleMode: resolvedSubMode,
		CaptionCount: len(cues),
		ASSPath:      assPathResp,
		ASSContent:   assContent,
	}, nil
}

func buildTimelineRenderSubtitleCues(tl *timeline.CanonicalTimeline) ([]AlignedBilingualCue, string) {
	lang := strings.ToLower(strings.TrimSpace(tl.Language))
	resolvedMode := "bilingual"
	switch lang {
	case "zh":
		resolvedMode = "zh_only"
	case "en":
		resolvedMode = "en_only"
	default:
		resolvedMode = "bilingual"
	}

	type cueKey struct {
		startMs int64
		endMs   int64
	}
	merged := make(map[cueKey]*AlignedBilingualCue)
	var keys []cueKey

	for _, c := range tl.Clips {
		if c.Track != timeline.TrackCaption && c.Track != timeline.TrackCaptionEn {
			continue
		}
		stMs := c.TimelineIn.ToMilliseconds()
		edMs := c.TimelineOut().ToMilliseconds()
		if edMs <= stMs {
			continue
		}
		k := cueKey{startMs: stMs, endMs: edMs}
		item, exists := merged[k]
		if !exists {
			item = &AlignedBilingualCue{StartMs: stMs, EndMs: edMs}
			merged[k] = item
			keys = append(keys, k)
		}
		if c.Track == timeline.TrackCaption {
			if t := strings.TrimSpace(c.Text); t != "" {
				item.ZhText = t
			}
			if e := strings.TrimSpace(c.TextEn); e != "" {
				item.EnText = e
			}
		} else if c.Track == timeline.TrackCaptionEn {
			e := strings.TrimSpace(c.TextEn)
			if e == "" {
				e = strings.TrimSpace(c.Text)
			}
			if e != "" {
				item.EnText = e
			}
		}
	}

	sort.Slice(keys, func(i, j int) bool {
		if keys[i].startMs != keys[j].startMs {
			return keys[i].startMs < keys[j].startMs
		}
		return keys[i].endMs < keys[j].endMs
	})

	out := make([]AlignedBilingualCue, 0, len(keys))
	for i, k := range keys {
		it := merged[k]
		if strings.TrimSpace(it.ZhText) == "" && strings.TrimSpace(it.EnText) == "" {
			continue
		}
		it.Index = i + 1
		out = append(out, *it)
	}
	return out, resolvedMode
}

// ============================================================================
// Jianying 6.0.1 Export + Real root_meta_info.json Registration & Launch
// ============================================================================

type RegisterJianyingRequest struct {
	ProjectID         string                        `json:"projectId"`
	DraftName         string                        `json:"draftName,omitempty"`
	DraftDir          string                        `json:"draftDir,omitempty"`
	OutputParentDir   string                        `json:"outputParentDir,omitempty"`
	JianyingRootDir   string                        `json:"jianyingRootDir,omitempty"`
	AllowOverwrite    bool                          `json:"allowOverwrite"`
	AllowWhileRunning bool                          `json:"allowWhileRunning"`
	LaunchApp         bool                          `json:"launchApp"`
	AspectRatio       string                        `json:"aspectRatio,omitempty"`
	CanvasWidth       int                           `json:"canvasWidth,omitempty"`
	CanvasHeight      int                           `json:"canvasHeight,omitempty"`
	StyleConfig       *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`
	SubtitleStyle     *timeline.SubtitleStyleConfig `json:"subtitleStyle,omitempty"`
}

type RegisterJianyingResult struct {
	OK               bool                           `json:"ok"`
	Export           *timeline.JianyingExportResult `json:"export,omitempty"`
	RegisteredDir    string                         `json:"registeredDir"`
	JianyingRootDir  string                         `json:"jianyingRootDir"`
	RootMetaInfoFile string                         `json:"rootMetaInfoFile"`
	Launched         bool                           `json:"launched"`
	LaunchExe        string                         `json:"launchExe,omitempty"`
	LaunchNote       string                         `json:"launchNote,omitempty"`
}

// RegisterProjectDraftToJianying exports (if needed) a Jianying 6.0.1 draft with M27 canvas/subtitle
// styles and registers it atomically in Jianying's root_meta_info.json (backing up the old index).
func (s *Service) RegisterProjectDraftToJianying(ctx context.Context, userID string, req RegisterJianyingRequest) (*RegisterJianyingResult, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}

	var expRes *timeline.JianyingExportResult
	var srcDraftDir string

	if strings.TrimSpace(req.DraftDir) != "" {
		resolved, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "")
		if err != nil {
			return nil, err
		}
		srcDraftDir = resolved
	} else {
		exp, err := s.ExportProjectJianyingDraft(userID, ExportDraftRequest{
			ProjectID:         req.ProjectID,
			DraftName:         req.DraftName,
			OutputParentDir:   req.OutputParentDir,
			AllowOverwrite:    true,
			AllowWhileRunning: req.AllowWhileRunning,
			AspectRatio:       req.AspectRatio,
			CanvasWidth:       req.CanvasWidth,
			CanvasHeight:      req.CanvasHeight,
			StyleConfig:       req.StyleConfig,
			SubtitleStyle:     req.SubtitleStyle,
		})
		if err != nil {
			return nil, err
		}
		expRes = exp
		if s.sandbox.IsServerMode() {
			resolved, rErr := s.sandbox.ResolvePath(userID, exp.DraftDir, "drafts")
			if rErr != nil {
				return nil, rErr
			}
			srcDraftDir = resolved
		} else {
			srcDraftDir = exp.DraftDir
		}
	}

	var jyRoot string
	if s.sandbox.IsServerMode() {
		// In multi-tenant server mode, keep registration strictly inside user's sandbox
		resolvedRoot, err := s.sandbox.ResolvePath(userID, req.JianyingRootDir, "jianying_root")
		if err != nil {
			return nil, err
		}
		jyRoot = resolvedRoot
	} else {
		jyRoot = strings.TrimSpace(req.JianyingRootDir)
		if jyRoot == "" {
			jyRoot = timeline.DiscoverJianyingDraftRoot()
		}
		if jyRoot == "" {
			return nil, errors.New("未自动检测到本机剪映 6.0.1 草稿根目录 (com.lveditor.draft)，请手动传入 jianyingRootDir")
		}
	}

	regDir, err := timeline.RegisterDraftInJianyingRoot(srcDraftDir, jyRoot)
	if err != nil {
		return nil, err
	}

	res := &RegisterJianyingResult{
		OK:               true,
		Export:           expRes,
		RegisteredDir:    regDir,
		JianyingRootDir:  jyRoot,
		RootMetaInfoFile: filepath.Join(jyRoot, "root_meta_info.json"),
	}
	if s.sandbox.IsServerMode() {
		res.RegisteredDir = s.sandbox.DisplayPath(userID, regDir)
		res.JianyingRootDir = s.sandbox.DisplayPath(userID, jyRoot)
		res.RootMetaInfoFile = s.sandbox.DisplayPath(userID, filepath.Join(jyRoot, "root_meta_info.json"))
	} else if req.LaunchApp {
		exe, lErr := timeline.LaunchJianyingPro()
		if lErr == nil {
			res.Launched = true
			res.LaunchExe = exe
		} else {
			res.LaunchNote = lErr.Error()
		}
	}
	return res, nil
}

// ============================================================================
// Unified HTTP Route Registrar (Single-Line Mount for cmd/core-engine!)
// ============================================================================

// RegisterMediaAndRenderRoutes registers all R4 media streaming (HTTP 206 Range), frame JPEG,
// 16kHz PCM audio waveform, real FFmpeg MP4 render, Jianying 6.0.1 registration, Codex login,
// Codex MCP JSON-RPC, and Codex live SSE streaming routes onto mux.
func (s *Service) RegisterMediaAndRenderRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	if mux == nil {
		return
	}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap != nil {
			return authWrap(h)
		}
		return h
	}

	// Subtree routes under /api/v1/editing/projects/{id}/...
	// Exact routes (/projects/detail, /projects/op, /projects/import-media, /projects/export-jianying)
	// take precedence in net/http ServeMux without conflict.
	mux.HandleFunc("/api/v1/editing/projects/", wrap(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/editing/projects/")
		parts := strings.Split(trimmed, "/")
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
			writeEditingJSON(w, http.StatusNotFound, map[string]any{"error": "未知工程媒体或渲染路由"})
			return
		}
		projectID, _ := url.PathUnescape(parts[0])
		action := parts[1]

		switch action {
		case "media":
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET or HEAD required"})
				return
			}
			if len(parts) < 3 || strings.TrimSpace(parts[2]) == "" {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 assetId 参数"})
				return
			}
			assetID, _ := url.PathUnescape(parts[2])
			s.ServeProjectMediaStream(w, r, uid, projectID, assetID)

		case "frame":
			if r.Method != http.MethodGet {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
				return
			}
			atSec, _ := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("at")), 64)
			assetID := strings.TrimSpace(r.URL.Query().Get("assetId"))
			jpegBytes, err := s.RenderProjectFrameJPEG(r.Context(), uid, projectID, atSec, assetID)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			if strings.EqualFold(r.URL.Query().Get("format"), "json") {
				writeEditingJSON(w, http.StatusOK, map[string]any{
					"ok":       true,
					"mimeType": "image/jpeg",
					"at":       atSec,
					"image":    base64.StdEncoding.EncodeToString(jpegBytes),
				})
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "private, max-age=120")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(jpegBytes)

		case "waveform":
			if r.Method != http.MethodGet {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
				return
			}
			assetID := strings.TrimSpace(r.URL.Query().Get("assetId"))
			if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
				assetID, _ = url.PathUnescape(parts[2])
			}
			buckets, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("buckets")))
			peaks, err := s.ExtractAudioWaveformPeaks(r.Context(), uid, projectID, assetID, buckets)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"assetId": assetID,
				"peaks":   peaks,
				"levels":  peaks,
			})

		case "render-mp4":
			if r.Method != http.MethodPost {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
				return
			}
			var req RenderMP4Request
			_ = json.NewDecoder(r.Body).Decode(&req)
			req.ProjectID = projectID
			res, err := s.RenderProjectMP4(r.Context(), uid, req)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "render": res})

		case "renders":
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET or HEAD required"})
				return
			}
			if len(parts) < 3 || strings.TrimSpace(parts[2]) == "" {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少文件名"})
				return
			}
			fileName, _ := url.PathUnescape(parts[2])
			cleanName := filepath.Base(strings.TrimSpace(fileName))
			if cleanName == "" || cleanName == "." || cleanName == ".." || strings.ContainsAny(cleanName, `/\`) {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "非法文件名"})
				return
			}
			rendersDir, err := s.sandbox.ResolvePath(uid, "", "renders")
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			target := filepath.Join(rendersDir, cleanName)
			if !isWithinRoot(rendersDir, target) || !isRegularFile(target) {
				writeEditingJSON(w, http.StatusNotFound, map[string]any{"error": "未找到导出的 MP4 文件"})
				return
			}
			f, err := os.Open(target)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			defer f.Close()
			st, _ := f.Stat()
			w.Header().Set("Content-Type", contentTypeForMediaPath(target))
			w.Header().Set("Accept-Ranges", "bytes")
			if r.URL.Query().Get("download") == "1" {
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, cleanName))
			}
			http.ServeContent(w, r, cleanName, st.ModTime(), f)

		case "register-jianying":
			if r.Method != http.MethodPost {
				writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
				return
			}
			var req RegisterJianyingRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			req.ProjectID = projectID
			res, err := s.RegisterProjectDraftToJianying(r.Context(), uid, req)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, res)

		default:
			writeEditingJSON(w, http.StatusNotFound, map[string]any{"error": "未知工程子路由: " + action})
		}
	}))

	// Flat convenience routes for MP4 render, Jianying 6.0.1 registration & env detection
	mux.HandleFunc("/api/v1/editing/projects/render-mp4", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var req RenderMP4Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数格式无效"})
			return
		}
		res, err := s.RenderProjectMP4(r.Context(), uid, req)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "render": res})
	}))

	mux.HandleFunc("/api/v1/editing/projects/register-jianying", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var req RegisterJianyingRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数格式无效"})
			return
		}
		res, err := s.RegisterProjectDraftToJianying(r.Context(), uid, req)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/editing/jianying/env", wrap(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.resolveHTTPActor(w, r); !ok {
			return
		}
		draftRoot := ""
		var draftRoots []string
		exePath := ""
		if !s.sandbox.IsServerMode() {
			draftRoots = timeline.DiscoverAllJianyingDraftRoots()
			if len(draftRoots) > 0 {
				draftRoot = draftRoots[0]
			} else {
				draftRoot = timeline.DiscoverJianyingDraftRoot()
			}
			exePath = timeline.DiscoverJianyingProExe()
		}
		if draftRoots == nil {
			draftRoots = []string{}
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{
			"ok":                 true,
			"draftRoot":          draftRoot,
			"draftRoots":         draftRoots,
			"jianyingDraftRoots": draftRoots,
			"exePath":            exePath,
			"installed":          exePath != "",
			"draftRootFound":     draftRoot != "",
		})
	}))

	// Codex CLI login trigger, MCP JSON-RPC endpoint, and SSE live execution stream
	mux.HandleFunc("/api/v1/editing/codex/login", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		if _, ok := s.resolveHTTPActor(w, r); !ok {
			return
		}
		var cfg CodexBridgeConfig
		_ = json.NewDecoder(r.Body).Decode(&cfg)
		status, err := TriggerCodexLogin(r.Context(), cfg)
		if err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error(), "status": status})
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
	}))

	mux.HandleFunc("/api/v1/editing/codex/mcp", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
		var raw bytes.Buffer
		if _, err := raw.ReadFrom(http.MaxBytesReader(w, r.Body, 4<<20)); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "读取 MCP JSON-RPC 请求失败"})
			return
		}
		respBytes, err := s.HandleCodexMCPJSONRPC(r.Context(), uid, projectID, raw.Bytes())
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respBytes)
	}))

	mux.HandleFunc("/api/v1/editing/codex/stream", wrap(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		s.ServeCodexSSEStream(w, r, uid)
	}))

	mux.HandleFunc("/api/v1/editing/codex/cancel", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var req struct {
			RunID    string `json:"runId"`
			Rollback bool   `json:"rollback"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "参数格式无效"})
			return
		}
		proj, err := s.CancelCodexLiveRun(uid, req.RunID, req.Rollback)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "project": proj})
	}))
}

func (s *Service) resolveHTTPActor(w http.ResponseWriter, r *http.Request) (string, bool) {
	if hdr := strings.TrimSpace(r.Header.Get("X-Huahua-User-Id")); hdr != "" {
		return hdr, true
	}
	if s.sandbox.IsServerMode() {
		writeEditingJSON(w, http.StatusUnauthorized, map[string]any{"error": "需要登录后访问项目媒体与渲染接口"})
		return "", false
	}
	if q := strings.TrimSpace(r.URL.Query().Get("userId")); q != "" {
		return q, true
	}
	return "local-admin", true
}

func writeEditingJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeEditingJSONError(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, ErrSandboxForbidden), errors.Is(err, ErrProjectForbidden):
		code = http.StatusForbidden
	case errors.Is(err, ErrProjectNotFound):
		code = http.StatusNotFound
	case errors.Is(err, timeline.ErrDraftLocked), errors.Is(err, timeline.ErrJianyingProcessBusy), errors.Is(err, timeline.ErrDialogueProtected), errors.Is(err, ErrDuplicateRequest):
		code = http.StatusConflict
	}
	writeEditingJSON(w, code, map[string]any{"error": err.Error()})
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
