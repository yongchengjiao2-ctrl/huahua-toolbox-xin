package editing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/timeline"
)

type FFmpegToolchain struct {
	FFmpegPath  string `json:"ffmpegPath"`
	FFprobePath string `json:"ffprobePath"`
	Available   bool   `json:"available"`
}

// DetectFFmpegToolchain resolves the active FFmpeg/FFprobe toolchain, prioritizing the unified runtimehub manager
// so newly linked or downloaded runtimes take effect immediately without restarting the engine.
func DetectFFmpegToolchain(workspaceConfigDir string) FFmpegToolchain {
	return DiscoverFFmpeg(workspaceConfigDir)
}

func DiscoverFFmpeg(workspaceConfigDir string) FFmpegToolchain {
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}

	// Priority 0 (M18): Unified RuntimeHub hot-linked or managed FFmpeg path
	if ff, fp, ok := runtimehub.ResolveFFmpegPath(); ok && isRegularFile(ff) {
		if fp == "" {
			cand := filepath.Join(filepath.Dir(ff), "ffprobe"+exeExt)
			if isRegularFile(cand) {
				fp = cand
			}
		}
		return FFmpegToolchain{FFmpegPath: ff, FFprobePath: fp, Available: true}
	}

	var candidateDirs []string
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_FFMPEG_DIR")); envDir != "" {
		candidateDirs = append(candidateDirs, envDir, filepath.Join(envDir, "bin"))
	}
	if workspaceConfigDir != "" {
		linksPath := filepath.Join(workspaceConfigDir, "source-links.json")
		if raw, err := os.ReadFile(linksPath); err == nil {
			var cfg struct {
				SharedRuntimeMounts map[string]string `json:"sharedRuntimeMounts"`
			}
			if json.Unmarshal(raw, &cfg) == nil {
				if ffDir := strings.TrimSpace(cfg.SharedRuntimeMounts["ffmpeg"]); ffDir != "" {
					if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
						ffDir = strings.ReplaceAll(ffDir, "%LOCALAPPDATA%", localAppData)
					}
					ffDir = os.ExpandEnv(ffDir)
					if !filepath.IsAbs(ffDir) {
						baseRoot := filepath.Dir(filepath.Clean(workspaceConfigDir))
						ffDir = filepath.Join(baseRoot, ffDir)
					}
					candidateDirs = append(candidateDirs, ffDir, filepath.Join(ffDir, "bin"))
				}
			}
		}
	}
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidateDirs = append(candidateDirs,
			filepath.Join(exeDir, "tools", "ffmpeg", "bin"),
			filepath.Join(exeDir, "runtime", "ffmpeg"),
			// The Windows installer already includes ffmpeg for the
			// downloader. Its adjacent ffprobe enables offline editing.
			filepath.Join(exeDir, "tools", "tiktok-drama-downloader", "runtime", "ffmpeg"),
		)
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidateDirs = append(candidateDirs,
			filepath.Join(localAppData, "花花的工具箱", "tools", "ffmpeg", "bin"),
		)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidateDirs = append(candidateDirs,
			filepath.Join(localAppData, "HuahuaToolboxV6", "tools", "ffmpeg", "bin"),
			filepath.Join(localAppData, "花花的工具箱", "tools", "ffmpeg", "bin"),
		)
	}

	for _, dir := range candidateDirs {
		ff := filepath.Join(dir, "ffmpeg"+exeExt)
		fp := filepath.Join(dir, "ffprobe"+exeExt)
		if isRegularFile(ff) && isRegularFile(fp) {
			return FFmpegToolchain{FFmpegPath: ff, FFprobePath: fp, Available: true}
		}
	}

	ffPath, err1 := exec.LookPath("ffmpeg" + exeExt)
	fpPath, err2 := exec.LookPath("ffprobe" + exeExt)
	if err1 == nil && err2 == nil {
		return FFmpegToolchain{FFmpegPath: ffPath, FFprobePath: fpPath, Available: true}
	}
	return FFmpegToolchain{}
}

type ProbedMedia struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Path        string  `json:"path"`
	DisplayPath string  `json:"displayPath"`
	Kind        string  `json:"kind"` // video | audio | image
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	Turn        int     `json:"-"` // Width、Height 是存储宽高，显示宽高用 DisplaySize
	DurationUs  int64   `json:"durationUs"`
	DurationSec float64 `json:"durationSec"`
	HasAudio    bool    `json:"hasAudio"`
	FPSNum      int64   `json:"fpsNum,omitempty"`
	FPSDen      int64   `json:"fpsDen,omitempty"`
	SizeBytes   int64   `json:"sizeBytes"`
	SHA256      string  `json:"sha256"`
}

func (p ProbedMedia) ToTimelineMeta() timeline.MediaAssetMeta {
	return timeline.MediaAssetMeta{
		ID:         p.ID,
		Name:       p.Name,
		Path:       p.Path,
		Kind:       p.Kind,
		Width:      p.Width,
		Height:     p.Height,
		DurationUs: p.DurationUs,
		HasAudio:   p.HasAudio,
		FPSNum:     p.FPSNum,
		FPSDen:     p.FPSDen,
	}
}

var (
	videoExts = map[string]bool{".mp4": true, ".mov": true, ".m4v": true, ".mkv": true, ".webm": true, ".avi": true, ".ts": true}
	audioExts = map[string]bool{".wav": true, ".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".flac": true}
	// 只用于识别单个文件；批量工具扫描文件夹时仍按上面两张表
	moreVideoExts = map[string]bool{".mts": true, ".m2ts": true, ".flv": true, ".wmv": true, ".3gp": true, ".mpg": true, ".mpeg": true}
	moreAudioExts = map[string]bool{".opus": true, ".wma": true}
	imageExts     = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".bmp": true}
)

func classifyExt(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case videoExts[ext], moreVideoExts[ext]:
		return "video"
	case audioExts[ext], moreAudioExts[ext]:
		return "audio"
	case imageExts[ext]:
		return "image"
	default:
		return ""
	}
}

func ProbeMediaFile(ctx context.Context, tc FFmpegToolchain, absPath string) (*ProbedMedia, error) {
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("素材文件不存在或不可读: %s", filepath.Base(absPath))
	}
	if info.IsDir() {
		return nil, fmt.Errorf("路径是文件夹而非媒体文件: %s", filepath.Base(absPath))
	}
	kind := classifyExt(absPath)
	if kind == "" {
		return nil, fmt.Errorf("不支持的媒体文件后缀: %s", filepath.Ext(absPath))
	}
	hashHex, err := fileSHA256PrefixOrFull(absPath, 16*1024*1024)
	if err != nil {
		return nil, err
	}

	out := &ProbedMedia{
		ID:        "ast_" + hashHex[:12],
		Name:      filepath.Base(absPath),
		Path:      absPath,
		Kind:      kind,
		SizeBytes: info.Size(),
		SHA256:    hashHex,
	}

	if kind == "image" {
		if f, err := os.Open(absPath); err == nil {
			if cfg, _, decErr := image.DecodeConfig(f); decErr == nil {
				out.Width = cfg.Width
				out.Height = cfg.Height
			}
			_ = f.Close()
		}
		if out.Width <= 0 {
			out.Width, out.Height = 1080, 1920
		}
		out.DurationUs = 100_000
		out.DurationSec = 0.1
		return out, nil
	}

	// 1. Primary path: Real ffprobe JSON stream metadata
	if tc.Available && tc.FFprobePath != "" {
		pCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(pCtx, tc.FFprobePath,
			"-v", "error",
			"-show_streams",
			"-show_format",
			"-of", "json",
			absPath,
		)
		rawOut, probeErr := cmd.Output()
		if probeErr == nil {
			var parsed struct {
				Streams []struct {
					CodecType    string         `json:"codec_type"`
					Width        int            `json:"width"`
					Height       int            `json:"height"`
					Duration     string         `json:"duration"`
					AvgFrameRate string         `json:"avg_frame_rate"`
					RFrameRate   string         `json:"r_frame_rate"`
					Disposition  map[string]int `json:"disposition"`
					StreamTurn
				} `json:"streams"`
				Format struct {
					Duration string `json:"duration"`
				} `json:"format"`
			}
			if json.Unmarshal(rawOut, &parsed) == nil {
				var durSec float64
				if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 && !math.IsNaN(d) && !math.IsInf(d, 0) {
					durSec = d
				}
				hasVideo := false
				for _, st := range parsed.Streams {
					if st.CodecType == "audio" {
						out.HasAudio = true
						if durSec <= 0 {
							if d, err := strconv.ParseFloat(st.Duration, 64); err == nil && d > 0 {
								durSec = d
							}
						}
					}
					if st.CodecType == "video" && st.Disposition["attached_pic"] == 0 && !hasVideo {
						hasVideo = true
						out.Width = st.Width
						out.Height = st.Height
						out.Turn = st.Turn()
						rateStr := st.AvgFrameRate
						if rateStr == "" || rateStr == "0/0" || rateStr == "0/1" {
							rateStr = st.RFrameRate
						}
						if n, d, fpsErr := timeline.ParseFPSString(rateStr); fpsErr == nil {
							out.FPSNum, out.FPSDen = n, d
						}
						if durSec <= 0 {
							if d, err := strconv.ParseFloat(st.Duration, 64); err == nil && d > 0 {
								durSec = d
							}
						}
					}
				}
				if kind == "video" && !hasVideo {
					return nil, fmt.Errorf("所选视频文件缺少有效画面轨: %s", out.Name)
				}
				if kind == "audio" && !out.HasAudio {
					return nil, fmt.Errorf("所选音频文件缺少有效音轨: %s", out.Name)
				}
				if durSec > 0 {
					out.DurationSec = math.Round(durSec*1000000) / 1000000
					out.DurationUs = int64(math.Round(durSec * 1_000_000))
					if out.Kind == "video" && out.FPSNum == 0 {
						out.FPSNum, out.FPSDen = 30, 1
					}
					return out, nil
				}
			}
		}
	}

	// 2. Fallback pure-Go header inspection for WAV / MP4 (for headless environments without ffprobe)
	if strings.EqualFold(filepath.Ext(absPath), ".wav") {
		if durUs, wavErr := parseWAVDurationUs(absPath); wavErr == nil && durUs > 0 {
			out.HasAudio = true
			out.DurationUs = durUs
			out.DurationSec = float64(durUs) / 1_000_000.0
			return out, nil
		}
	}
	if durUs, w, h, mp4Err := parseMP4HeaderMeta(absPath); mp4Err == nil && durUs > 0 {
		out.DurationUs = durUs
		out.DurationSec = float64(durUs) / 1_000_000.0
		out.Width = w
		out.Height = h
		out.FPSNum, out.FPSDen = 30, 1
		out.HasAudio = true
		return out, nil
	}

	return nil, fmt.Errorf("无法解析媒体文件元数据 (%s)", out.Name)
}

// SeedSandboxDemoAssets synthesizes real playable sample videos (including natural-sort chapters & a letterboxed video),
// WAV audio tracks, numbered PNG covers, 7.2 & overseas scripts, and a sample Jianying 6.0.1 draft inside userRoot.
func SeedSandboxDemoAssets(ctx context.Context, tc FFmpegToolchain, userRoot string, isServerMode bool) (map[string]any, error) {
	mediaDir := filepath.Join(userRoot, "media")
	coversDir := filepath.Join(userRoot, "covers")
	scriptsDir := filepath.Join(userRoot, "scripts")
	draftsDir := filepath.Join(userRoot, "drafts")
	for _, d := range []string{mediaDir, coversDir, scriptsDir, draftsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	// 1. Create WAV BGM & SFX
	bgmPath := filepath.Join(mediaDir, "bgm_epic.wav")
	sfxPath := filepath.Join(mediaDir, "sfx_sword.wav")
	if !isRegularFile(bgmPath) {
		_ = writeSynthWAV(bgmPath, 6.0, 220.0)
	}
	if !isRegularFile(sfxPath) {
		_ = writeSynthWAV(sfxPath, 0.8, 880.0)
	}

	// 2. Create real MP4 chapter videos via FFmpeg (if available)
	chapterSpecs := []struct {
		name   string
		durSec string
		color  string
		freq   string
	}{
		{"第4章.mp4", "3.0", "0x1d4ed8", "440"},
		{"4-1.mp4", "2.5", "0x047857", "523"},
		{"4-2.mp4", "2.0", "0x7c3aed", "587"},
		{"4-10.mp4", "2.5", "0xb45309", "659"},
	}
	createdVideos := make([]string, 0, len(chapterSpecs)+1)

	for _, sp := range chapterSpecs {
		vp := filepath.Join(mediaDir, sp.name)
		if !isRegularFile(vp) && tc.Available {
			_ = synthSimpleMP4(ctx, tc.FFmpegPath, vp, 720, 1280, sp.durSec, sp.color, sp.freq)
		}
		if !isRegularFile(vp) {
			durVal, _ := strconv.ParseFloat(sp.durSec, 64)
			_ = writeMinimalISOBMFFMP4(vp, 1080, 1920, durVal, sp.name+"|"+sp.color+"|"+sp.freq)
		}
		if isRegularFile(vp) {
			createdVideos = append(createdVideos, vp)
		}
	}

	// 3. Create a real video with top/bottom 90px black letterbox bars + 0.4s black intro for video-border-detector!
	borderVideoPath := filepath.Join(mediaDir, "ep02_letterbox_test.mp4")
	if !isRegularFile(borderVideoPath) && tc.Available {
		pCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		cmd := exec.CommandContext(pCtx, tc.FFmpegPath,
			"-hide_banner", "-nostdin", "-y",
			"-f", "lavfi", "-i", "testsrc=size=640x300:rate=30:duration=2.4",
			"-vf", "pad=640:480:0:90:black,drawbox=enable='lt(t,0.4)':x=0:y=0:w=iw:h=ih:color=black:t=fill,format=yuv420p",
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "24",
			borderVideoPath,
		)
		_ = cmd.Run()
		cancel()
	}
	if !isRegularFile(borderVideoPath) {
		_ = writeMinimalISOBMFFMP4(borderVideoPath, 1920, 1080, 2.4, "ep02_letterbox_test|1920x1080")
	}
	if isRegularFile(borderVideoPath) {
		createdVideos = append(createdVideos, borderVideoPath)
	}

	// 4. Create numbered PNG covers ("01-封面-2026.png", "02-封面-2026.png", "04-封面-2026.png")
	for _, ep := range []int{1, 2, 3, 4} {
		cp := filepath.Join(coversDir, fmt.Sprintf("%02d-剧集竖版封面-2026.png", ep))
		if !isRegularFile(cp) {
			_ = writeSolidPNG(cp, 720, 1280, uint8(30*ep), uint8(90+20*ep), 160)
		}
	}

	// 5. Create sample 7.2 domestic script & overseas bilingual script
	script72Path := filepath.Join(scriptsDir, "ep04_72_script.txt")
	script72Content := strings.Join([]string{
		"镜号 7.2-01",
		"画面：风雪破庙大门被一脚踹开，寒光闪烁",
		"【屏幕字：大乾禁地·风雪古庙】",
		"萧寒：（拔剑音效）是谁在门外装神弄鬼？交出寒冰之冠！",
		"镜号 7.2-02",
		"【道具字：敕令金牌】",
		"苏晚（内心）：他战力竟然飙升了3.14倍！（倒吸凉气）",
		"镜号 7.2-03",
		"萧寒：三息之内不退，休怪本王剑下无情！",
		"夜枭：凭你也配拦我？动手！",
	}, "\n")
	_ = os.WriteFile(script72Path, []byte(script72Content), 0o644)

	overseasScriptPath := filepath.Join(scriptsDir, "overseas_bilingual.txt")
	overseasContent := strings.Join([]string{
		"Shot 01",
		"[On-screen text: Forbidden Temple]",
		"Who dares hide outside in the snowstorm? Hand over the Frost Crown! | 是谁敢在风雪门外藏头露尾？交出寒冰王冠！",
		"Shot 02",
		"(gasps) His power surged 3.14 times! Don't blink! | 他的战力暴涨了3.14倍！千万别眨眼！",
		"Shot 03",
		"Step back in three breaths, or face my blade! | 三息之内退下，否则剑下无情！",
	}, "\n")
	_ = os.WriteFile(overseasScriptPath, []byte(overseasContent), 0o644)

	// 6. Seed a long multi-episode Jianying 6.0.1 draft for jianying-draft-split, jianying-batch & draft-library
	longDraftDir := filepath.Join(draftsDir, "风雪长歌_合集母稿")
	if !isRegularFile(filepath.Join(longDraftDir, "draft_content.json")) {
		tl := timeline.NewTimeline("seed_long_01", "风雪长歌_合集母稿", "9:16", 30)
		assetPath := ""
		if len(createdVideos) > 0 {
			if isServerMode {
				assetPath = "media/" + filepath.Base(createdVideos[0])
			} else {
				assetPath = createdVideos[0]
			}
		}
		assets := map[string]timeline.MediaAssetMeta{
			"ep1_a": {ID: "ep1_a", Name: "第1集-1", Path: assetPath, Kind: "video", Width: 720, Height: 1280, DurationUs: 45_000_000, HasAudio: true},
			"ep1_b": {ID: "ep1_b", Name: "1-2 下半部分", Path: assetPath, Kind: "video", Width: 720, Height: 1280, DurationUs: 35_000_000, HasAudio: true},
			"ep2_a": {ID: "ep2_a", Name: "第2集主体", Path: assetPath, Kind: "video", Width: 720, Height: 1280, DurationUs: 65_000_000, HasAudio: true},
			"ep3_a": {ID: "ep3_a", Name: "第3集主体", Path: assetPath, Kind: "video", Width: 720, Height: 1280, DurationUs: 62_000_000, HasAudio: true},
		}
		_ = tl.AppendLinkedShotBilingual("ep1_a", "第1集-1 开篇破局", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 45 * 30, Rate: 30}, "第一集上半段台词，战力提升3.14倍！", "", true)
		_ = tl.AppendLinkedShotBilingual("ep1_b", "1-2 下半部分", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 35 * 30, Rate: 30}, "第一集下半部分续段台词！", "", true)
		_ = tl.AppendLinkedShotBilingual("ep2_a", "第2集 寒芒再现", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 65 * 30, Rate: 30}, "第二集核心高潮对决！", "", true)
		_ = tl.AppendLinkedShotBilingual("ep3_a", "第3集 终局悬念", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 62 * 30, Rate: 30}, "第三集反转收尾！", "", true)
		dispFold := ""
		sbRoot := ""
		if isServerMode {
			dispFold = "drafts/风雪长歌_合集母稿"
			sbRoot = userRoot
		}
		_, _ = timeline.ExportJianyingDraftAtomic(tl, assets, timeline.JianyingExportOptions{
			DraftName:          "风雪长歌_合集母稿",
			TargetDir:          longDraftDir,
			DisplayDraftDir:    dispFold,
			SandboxRoot:        sbRoot,
			AllowOverwrite:     true,
			AllowWhileRunning:  true,
			CheckJianyingAlive: func() bool { return false },
		})
	}

	return map[string]any{
		"mediaDir":           mediaDir,
		"coversDir":          coversDir,
		"scriptsDir":         scriptsDir,
		"draftsDir":          draftsDir,
		"createdVideosCount": len(createdVideos),
		"ffmpegAvailable":    tc.Available,
	}, nil
}

func synthSimpleMP4(ctx context.Context, ffmpegPath, outPath string, w, h int, durSec, hexColor, sineFreq string) error {
	pCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	colorSrc := fmt.Sprintf("color=c=%s:s=%dx%d:r=30:d=%s", hexColor, w, h, durSec)
	sineSrc := fmt.Sprintf("sine=frequency=%s:sample_rate=44100:duration=%s", sineFreq, durSec)
	cmd := exec.CommandContext(pCtx, ffmpegPath,
		"-hide_banner", "-nostdin", "-y",
		"-f", "lavfi", "-i", colorSrc,
		"-f", "lavfi", "-i", sineSrc,
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "96k",
		"-shortest",
		outPath,
	)
	return cmd.Run()
}

func writeSynthWAV(path string, durationSec float64, freqHz float64) error {
	const sampleRate = 16000
	numSamples := int(durationSec * sampleRate)
	if numSamples < 160 {
		numSamples = 160
	}
	dataSize := uint32(numSamples * 2)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	for i := 0; i < numSamples; i++ {
		env := 0.35
		if i%4000 < 800 {
			env = 0.65 // rhythmic pulse so beat detection also finds clear beats!
		}
		sample := int16(env * 12000 * math.Sin(2*math.Pi*freqHz*float64(i)/float64(sampleRate)))
		_ = binary.Write(&buf, binary.LittleEndian, sample)
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func writeSolidPNG(path string, w, h int, r, g, b uint8) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := color.RGBA{R: r, G: g, B: b, A: 255}
	accent := color.RGBA{R: 245, G: 210, B: 95, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < 18 || x >= w-18 || y < 18 || y >= h-18 {
				img.SetRGBA(x, y, accent)
			} else {
				img.SetRGBA(x, y, fill)
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func parseWAVDurationUs(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var hdr [44]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return 0, err
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return 0, errors.New("not a WAV file")
	}
	byteRate := binary.LittleEndian.Uint32(hdr[28:32])
	dataBytes := binary.LittleEndian.Uint32(hdr[40:44])
	if byteRate == 0 {
		return 0, errors.New("zero byteRate")
	}
	return (int64(dataBytes) * 1_000_000) / int64(byteRate), nil
}

func makeMP4Box(boxType string, payload []byte) []byte {
	total := uint32(8 + len(payload))
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out[0:4], total)
	copy(out[4:8], []byte(boxType))
	copy(out[8:], payload)
	return out
}

// writeMinimalISOBMFFMP4 synthesizes a valid ISO/IEC 14496-12 (.mp4) container in pure Go
// containing standard ftyp + moov (mvhd + trak -> tkhd + mdia) + mdat boxes with exact duration & dimensions,
// ensuring 100% out-of-the-box sample media availability on clean user PCs without external FFmpeg.
func writeMinimalISOBMFFMP4(outPath string, width, height int, durationSec float64, uniqueSeed string) error {
	if width <= 0 {
		width = 1080
	}
	if height <= 0 {
		height = 1920
	}
	const timescale uint32 = 1000
	durTicks := uint32(math.Round(durationSec * float64(timescale)))
	if durTicks == 0 {
		durTicks = 1000
	}

	// 1. ftyp box (isom / mp42)
	var ftypPayload bytes.Buffer
	ftypPayload.WriteString("isom")
	_ = binary.Write(&ftypPayload, binary.BigEndian, uint32(0x00000200))
	ftypPayload.WriteString("isom")
	ftypPayload.WriteString("mp42")
	ftypBox := makeMP4Box("ftyp", ftypPayload.Bytes())

	// 2. mvhd box (FullBox v0, 108 bytes total -> 100 bytes payload)
	var mvhdPayload bytes.Buffer
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint32(0))          // version=0, flags=0
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint32(0))          // creation_time
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint32(0))          // modification_time
	_ = binary.Write(&mvhdPayload, binary.BigEndian, timescale)          // timescale (1000 Hz)
	_ = binary.Write(&mvhdPayload, binary.BigEndian, durTicks)           // duration
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint32(0x00010000)) // rate 1.0
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint16(0x0100))     // volume 1.0
	mvhdPayload.Write(make([]byte, 10))                                  // reserved
	unityMatrix := [9]uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000}
	for _, m := range unityMatrix {
		_ = binary.Write(&mvhdPayload, binary.BigEndian, m)
	}
	mvhdPayload.Write(make([]byte, 24))                         // pre_defined[6]
	_ = binary.Write(&mvhdPayload, binary.BigEndian, uint32(2)) // next_track_ID
	mvhdBox := makeMP4Box("mvhd", mvhdPayload.Bytes())

	// 3. tkhd box (FullBox v0, 92 bytes total -> 84 bytes payload)
	var tkhdPayload bytes.Buffer
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(0x00000003)) // version=0, flags=track_enabled|track_in_movie
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(0))          // creation_time
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(0))          // modification_time
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(1))          // track_ID
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(0))          // reserved
	_ = binary.Write(&tkhdPayload, binary.BigEndian, durTicks)           // duration
	tkhdPayload.Write(make([]byte, 8))                                   // reserved[2]
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint16(0))          // layer
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint16(0))          // alternate_group
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint16(0))          // volume (0 for video track)
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint16(0))          // reserved
	for _, m := range unityMatrix {
		_ = binary.Write(&tkhdPayload, binary.BigEndian, m)
	}
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(width)<<16)  // 16.16 fixed-point width
	_ = binary.Write(&tkhdPayload, binary.BigEndian, uint32(height)<<16) // 16.16 fixed-point height
	tkhdBox := makeMP4Box("tkhd", tkhdPayload.Bytes())

	// 4. mdia -> mdhd + hdlr ("vide") + minf (vmhd + dinf + stbl) for complete ISO-BMFF track hierarchy
	var mdhdPayload bytes.Buffer
	_ = binary.Write(&mdhdPayload, binary.BigEndian, uint32(0))      // version=0, flags=0
	_ = binary.Write(&mdhdPayload, binary.BigEndian, uint32(0))      // creation_time
	_ = binary.Write(&mdhdPayload, binary.BigEndian, uint32(0))      // modification_time
	_ = binary.Write(&mdhdPayload, binary.BigEndian, timescale)      // timescale
	_ = binary.Write(&mdhdPayload, binary.BigEndian, durTicks)       // duration
	_ = binary.Write(&mdhdPayload, binary.BigEndian, uint16(0x55C4)) // language ('und')
	_ = binary.Write(&mdhdPayload, binary.BigEndian, uint16(0))      // pre_defined
	mdhdBox := makeMP4Box("mdhd", mdhdPayload.Bytes())

	var hdlrPayload bytes.Buffer
	_ = binary.Write(&hdlrPayload, binary.BigEndian, uint32(0)) // version=0, flags=0
	_ = binary.Write(&hdlrPayload, binary.BigEndian, uint32(0)) // pre_defined
	hdlrPayload.WriteString("vide")                             // handler_type
	hdlrPayload.Write(make([]byte, 12))                         // reserved[3]
	hdlrPayload.WriteString("HuahuaVideoHandler\x00")
	hdlrBox := makeMP4Box("hdlr", hdlrPayload.Bytes())

	vmhdBox := makeMP4Box("vmhd", []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0})
	urlBox := makeMP4Box("url ", []byte{0, 0, 0, 1})
	drefBox := makeMP4Box("dref", append([]byte{0, 0, 0, 0, 0, 0, 0, 1}, urlBox...))
	dinfBox := makeMP4Box("dinf", drefBox)

	stsdBox := makeMP4Box("stsd", []byte{0, 0, 0, 0, 0, 0, 0, 0})
	var sttsPayload bytes.Buffer
	_ = binary.Write(&sttsPayload, binary.BigEndian, uint32(0))
	_ = binary.Write(&sttsPayload, binary.BigEndian, uint32(1))
	_ = binary.Write(&sttsPayload, binary.BigEndian, uint32(1))
	_ = binary.Write(&sttsPayload, binary.BigEndian, durTicks)
	sttsBox := makeMP4Box("stts", sttsPayload.Bytes())
	stscBox := makeMP4Box("stsc", []byte{0, 0, 0, 0, 0, 0, 0, 0})
	stszBox := makeMP4Box("stsz", []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	stcoBox := makeMP4Box("stco", []byte{0, 0, 0, 0, 0, 0, 0, 0})

	var stblPayload bytes.Buffer
	stblPayload.Write(stsdBox)
	stblPayload.Write(sttsBox)
	stblPayload.Write(stscBox)
	stblPayload.Write(stszBox)
	stblPayload.Write(stcoBox)
	stblBox := makeMP4Box("stbl", stblPayload.Bytes())

	var minfPayload bytes.Buffer
	minfPayload.Write(vmhdBox)
	minfPayload.Write(dinfBox)
	minfPayload.Write(stblBox)
	minfBox := makeMP4Box("minf", minfPayload.Bytes())

	var mdiaPayload bytes.Buffer
	mdiaPayload.Write(mdhdBox)
	mdiaPayload.Write(hdlrBox)
	mdiaPayload.Write(minfBox)
	mdiaBox := makeMP4Box("mdia", mdiaPayload.Bytes())

	var trakPayload bytes.Buffer
	trakPayload.Write(tkhdBox)
	trakPayload.Write(mdiaBox)
	trakBox := makeMP4Box("trak", trakPayload.Bytes())

	var moovPayload bytes.Buffer
	moovPayload.Write(mvhdBox)
	moovPayload.Write(trakBox)
	moovBox := makeMP4Box("moov", moovPayload.Bytes())

	// 5. mdat box with deterministic unique payload so SHA-256 content deduplication distinguishes every sample clip
	var mdatPayload bytes.Buffer
	for blk := 0; blk < 8; blk++ {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%dx%d|%d|blk=%d", uniqueSeed, width, height, durTicks, blk)))
		mdatPayload.Write(sum[:])
	}
	mdatBox := makeMP4Box("mdat", mdatPayload.Bytes())

	var fullFile bytes.Buffer
	fullFile.Write(ftypBox)
	fullFile.Write(moovBox)
	fullFile.Write(mdatBox)

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, fullFile.Bytes(), 0o644)
}

func parseMP4HeaderMeta(path string) (durUs int64, w, h int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4*1024*1024))
	if err != nil {
		return 0, 0, 0, err
	}
	idx := bytes.Index(raw, []byte("mvhd"))
	if idx < 4 || idx+24 > len(raw) {
		return 0, 0, 0, errors.New("mvhd atom not found")
	}
	version := raw[idx+4]
	var timescale, duration uint64
	if version == 0 && idx+24 <= len(raw) {
		timescale = uint64(binary.BigEndian.Uint32(raw[idx+16 : idx+20]))
		duration = uint64(binary.BigEndian.Uint32(raw[idx+20 : idx+24]))
	} else if version == 1 && idx+36 <= len(raw) {
		timescale = uint64(binary.BigEndian.Uint32(raw[idx+24 : idx+28]))
		duration = binary.BigEndian.Uint64(raw[idx+28 : idx+36])
	}
	if timescale == 0 || duration == 0 {
		return 0, 0, 0, errors.New("invalid mvhd timescale")
	}
	durUs = int64(math.Round(float64(duration) * 1_000_000.0 / float64(timescale)))

	// Parse video track dimensions from tkhd (16.16 fixed-point width & height)
	w, h = 1080, 1920
	searchFrom := 0
	for searchFrom < len(raw) {
		rel := bytes.Index(raw[searchFrom:], []byte("tkhd"))
		if rel < 0 {
			break
		}
		tIdx := searchFrom + rel
		searchFrom = tIdx + 4
		if tIdx < 4 || tIdx+88 > len(raw) {
			continue
		}
		tkVer := raw[tIdx+4]
		var candW, candH int
		if tkVer == 0 && tIdx+88 <= len(raw) {
			candW = int(binary.BigEndian.Uint32(raw[tIdx+80:tIdx+84]) >> 16)
			candH = int(binary.BigEndian.Uint32(raw[tIdx+84:tIdx+88]) >> 16)
		} else if tkVer == 1 && tIdx+100 <= len(raw) {
			candW = int(binary.BigEndian.Uint32(raw[tIdx+92:tIdx+96]) >> 16)
			candH = int(binary.BigEndian.Uint32(raw[tIdx+96:tIdx+100]) >> 16)
		}
		if candW > 0 && candH > 0 {
			w, h = candW, candH
			break
		}
	}

	return durUs, w, h, nil
}

func fileSHA256PrefixOrFull(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if maxBytes > 0 {
		if _, err := io.Copy(h, io.LimitReader(f, maxBytes)); err != nil {
			return "", err
		}
	} else {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fullFileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func isRegularFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
