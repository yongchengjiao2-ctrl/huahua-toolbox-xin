package timeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// JianyingCodecInfo describes the discovered jy-draftc.exe binary and JianyingPro DLL directory
// required to decrypt / encrypt protected Jianying drafts without losing unknown fields.
type JianyingCodecInfo struct {
	ExePath     string `json:"exePath"`
	JianyingDir string `json:"jianyingDir"`
	Available   bool   `json:"available"`
	CanCrypto   bool   `json:"canCrypto"`
}

var (
	jyCodecCacheMu sync.RWMutex
	jyCodecCache   = make(map[string]struct {
		info      JianyingCodecInfo
		expiresAt time.Time
	})
)

// RawJianyingDraft holds a 100% lossless raw JSON representation of a Jianying draft
// (preserving all effects, filters, animations, stickers, keyframes, audio fades, curves, and unknown keys).
type RawJianyingDraft struct {
	DraftDir    string            `json:"draftDir"`
	ContentFile string            `json:"contentFile"` // absolute path to draft_content.json or draft_info.json
	FileName    string            `json:"fileName"`    // "draft_content.json" or "draft_info.json"
	Encrypted   bool              `json:"encrypted"`
	Doc         map[string]any    `json:"doc"`
	Codec       JianyingCodecInfo `json:"codec"`
}

// RawJianyingSummary extracts typed inspection metrics from a lossless raw draft document.
type RawJianyingSummary struct {
	ID               string
	Name             string
	Ratio            string
	Width            int
	Height           int
	FPS              float64
	DurationUs       int64
	VideoSegments    int
	AudioSegments    int
	SubtitleSegments int
	InUseMaterialIDs map[string]bool
	Encrypted        bool
	ContentFileName  string
}

// DiscoverJianyingDraftCodec scans workspace tools, executable directory, and %LOCALAPPDATA%\花花的工具箱\tools
// for jy-draftc.exe and the matching JianyingPro installation folder containing videoeditor.dll.
// Results are cached for 30s keyed by environment + extraSearchRoots to eliminate redundant disk walks during batch scans.
func DiscoverJianyingDraftCodec(extraSearchRoots ...string) JianyingCodecInfo {
	cacheKey := strings.Join([]string{
		os.Getenv("HUAHUA_JY_DRAFTC_PATH"),
		os.Getenv("JY_INSTALL_DIR"),
		os.Getenv("HUAHUA_JIANYING_EXE"),
		os.Getenv("LOCALAPPDATA"),
		strings.Join(extraSearchRoots, "\x00"),
	}, "\x1f")

	jyCodecCacheMu.RLock()
	if cached, ok := jyCodecCache[cacheKey]; ok && time.Now().Before(cached.expiresAt) {
		jyCodecCacheMu.RUnlock()
		return cached.info
	}
	jyCodecCacheMu.RUnlock()

	info := JianyingCodecInfo{}
	var candidates []string

	if envExe := strings.TrimSpace(os.Getenv("HUAHUA_JY_DRAFTC_PATH")); envExe != "" {
		candidates = append(candidates, envExe)
	}
	for _, root := range extraSearchRoots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		candidates = append(candidates,
			filepath.Join(root, "tools", "jianying-draft-split", "codec", "jy-draftc.exe"),
			filepath.Join(root, "jianying-draft-split", "codec", "jy-draftc.exe"),
			filepath.Join(root, "codec", "jy-draftc.exe"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "tools", "jianying-draft-split", "codec", "jy-draftc.exe"),
			filepath.Join(filepath.Dir(exeDir), "tools", "jianying-draft-split", "codec", "jy-draftc.exe"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		cur := wd
		for i := 0; i < 5; i++ {
			candidates = append(candidates, filepath.Join(cur, "tools", "jianying-draft-split", "codec", "jy-draftc.exe"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "花花的工具箱", "tools", "jianying-draft-split", "codec", "jy-draftc.exe"),
			filepath.Join(localApp, "HuahuaToolboxV6", "tools", "jianying-draft-split", "codec", "jy-draftc.exe"),
		)
	}

	for _, cand := range candidates {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			info.ExePath = filepath.Clean(cand)
			info.Available = true
			break
		}
	}

	info.JianyingDir = discoverJianyingDLLDir()
	info.CanCrypto = info.Available && info.JianyingDir != ""

	jyCodecCacheMu.Lock()
	jyCodecCache[cacheKey] = struct {
		info      JianyingCodecInfo
		expiresAt time.Time
	}{
		info:      info,
		expiresAt: time.Now().Add(30 * time.Second),
	}
	jyCodecCacheMu.Unlock()
	return info
}

func discoverJianyingDLLDir() string {
	if envDir := strings.TrimSpace(os.Getenv("JY_INSTALL_DIR")); envDir != "" {
		if hasVideoEditorDLL(envDir) {
			return envDir
		}
		if sub := findVideoEditorDLLSubdir(envDir); sub != "" {
			return sub
		}
	}
	if exe := DiscoverJianyingProExe(); exe != "" {
		appDir := filepath.Dir(exe)
		if hasVideoEditorDLL(appDir) {
			return appDir
		}
		if sub := findVideoEditorDLLSubdir(appDir); sub != "" {
			return sub
		}
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		appsDir := filepath.Join(localApp, "JianyingPro", "Apps")
		if hasVideoEditorDLL(appsDir) {
			return appsDir
		}
		if sub := findVideoEditorDLLSubdir(appsDir); sub != "" {
			return sub
		}
	}
	return ""
}

func hasVideoEditorDLL(dir string) bool {
	for _, name := range []string{"videoeditor.dll", "VECreator.dll"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func findVideoEditorDLLSubdir(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	// Prefer latest version folder first
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, name := range dirs {
		sub := filepath.Join(root, name)
		if hasVideoEditorDLL(sub) {
			return sub
		}
	}
	return ""
}

// FindDraftContentFile locates draft_content.json or draft_info.json inside draftDir.
func FindDraftContentFile(draftDir string) (string, string, error) {
	// Prefer draft_content.json first for Jianying 6.0.1 compatibility, then draft_info.json.
	for _, name := range []string{"draft_content.json", "draft_info.json"} {
		p := filepath.Join(draftDir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, name, nil
		}
	}
	return "", "", fmt.Errorf("未找到有效剪映草稿内容文件 draft_content.json 或 draft_info.json (%s)", filepath.Base(draftDir))
}

// DecodeLosslessJSONObject parses raw JSON bytes into map[string]any using json.Number so large microsecond
// integers and floating point fields never lose precision.
func DecodeLosslessJSONObject(raw []byte) (map[string]any, error) {
	clean := bytes.TrimSpace(stripUTF8BOM(raw))
	if len(clean) == 0 || clean[0] != '{' {
		return nil, errors.New("not a plain JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("empty JSON object")
	}
	return doc, nil
}

// MarshalLosslessJSON serializes a raw map[string]any without HTML escaping (preserving `<`, `>`, `&` in text/style JSON).
func MarshalLosslessJSON(doc any, indent bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// LoadRawJianyingDraft loads a Jianying draft into a 100% lossless map[string]any.
// If the draft file is encrypted (newer Jianying format), it transparently invokes jy-draftc.exe -dc.
func LoadRawJianyingDraft(draftDir string, extraSearchRoots ...string) (*RawJianyingDraft, error) {
	contentPath, fileName, err := FindDraftContentFile(draftDir)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(contentPath)
	if err != nil {
		return nil, err
	}

	if doc, decErr := DecodeLosslessJSONObject(rawBytes); decErr == nil {
		return &RawJianyingDraft{
			DraftDir:    draftDir,
			ContentFile: contentPath,
			FileName:    fileName,
			Encrypted:   false,
			Doc:         doc,
		}, nil
	}

	codec := DiscoverJianyingDraftCodec(extraSearchRoots...)
	// Non-plain JSON: attempt decryption via jy-draftc.exe
	if !codec.Available {
		return nil, fmt.Errorf("草稿 [%s] 为加密格式，但未找到 jy-draftc.exe 解码器组件", filepath.Base(draftDir))
	}
	if codec.JianyingDir == "" {
		return nil, fmt.Errorf("草稿 [%s] 为加密格式，但本机未找到含 videoeditor.dll 的剪映安装目录", filepath.Base(draftDir))
	}

	doc, err := DecryptDraftFileWithCodec(context.Background(), codec, contentPath)
	if err != nil {
		return nil, fmt.Errorf("解密剪映草稿 [%s] 失败: %w", filepath.Base(draftDir), err)
	}
	return &RawJianyingDraft{
		DraftDir:    draftDir,
		ContentFile: contentPath,
		FileName:    fileName,
		Encrypted:   true,
		Doc:         doc,
		Codec:       codec,
	}, nil
}

// DecryptDraftFileWithCodec decrypts a single Jianying draft JSON file into a lossless map[string]any via jy-draftc.exe.
func DecryptDraftFileWithCodec(ctx context.Context, codec JianyingCodecInfo, srcFile string) (map[string]any, error) {
	if !codec.CanCrypto {
		return nil, errors.New("jy-draftc.exe 或剪映安装目录 (videoeditor.dll) 未就绪，无法解密草稿")
	}
	tmpDir, err := os.MkdirTemp("", "huahua-jydraft-dec-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	outPath := filepath.Join(tmpDir, "decoded.json")
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, codec.ExePath, "-dc", srcFile, "--jy-dir", codec.JianyingDir, "-o", outPath)
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("jy-draftc -dc 失败: %w (%s)", err, strings.TrimSpace(string(outBytes)))
	}
	plainBytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("读取解密后的草稿 JSON 失败: %w", err)
	}
	return DecodeLosslessJSONObject(plainBytes)
}

// EncryptDraftFileWithCodec encrypts plain JSON bytes using jy-draftc.exe -ec into dstFile atomically.
func EncryptDraftFileWithCodec(ctx context.Context, codec JianyingCodecInfo, plainBytes []byte, dstFile string) error {
	if !codec.CanCrypto {
		return errors.New("jy-draftc.exe 或剪映安装目录 (videoeditor.dll) 未就绪，无法加密写回草稿")
	}
	tmpDir, err := os.MkdirTemp("", "huahua-jydraft-enc-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	plainTmp := filepath.Join(tmpDir, "plain.json")
	encTmp := filepath.Join(tmpDir, "encrypted.json")
	if err := os.WriteFile(plainTmp, plainBytes, 0o644); err != nil {
		return err
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, codec.ExePath, "-ec", plainTmp, "--jy-dir", codec.JianyingDir, "-o", encTmp)
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("jy-draftc -ec 失败: %w (%s)", err, strings.TrimSpace(string(outBytes)))
	}
	encData, err := os.ReadFile(encTmp)
	if err != nil {
		return err
	}
	return writeFileAtomicSynced(dstFile, encData)
}

// SaveRawJianyingDraft writes the raw lossless JSON back atomically, re-encrypting if the original was encrypted.
func SaveRawJianyingDraft(raw *RawJianyingDraft) error {
	if raw == nil || raw.Doc == nil || strings.TrimSpace(raw.ContentFile) == "" {
		return errors.New("无效的原始草稿对象")
	}
	data, err := MarshalLosslessJSON(raw.Doc, true)
	if err != nil {
		return err
	}
	if raw.Encrypted {
		if !raw.Codec.CanCrypto {
			return errors.New("原草稿为加密格式，缺少 jy-draftc.exe / 剪映安装目录，已拒绝降级覆盖")
		}
		return EncryptDraftFileWithCodec(context.Background(), raw.Codec, data, raw.ContentFile)
	}
	return writeFileAtomicSynced(raw.ContentFile, data)
}

// SummarizeRawDraft extracts key inspection stats from a raw draft map without modifying it.
func SummarizeRawDraft(raw *RawJianyingDraft) RawJianyingSummary {
	sum := RawJianyingSummary{
		InUseMaterialIDs: make(map[string]bool),
		FPS:              30.0,
	}
	if raw == nil || raw.Doc == nil {
		return sum
	}
	doc := raw.Doc
	sum.Encrypted = raw.Encrypted
	sum.ContentFileName = raw.FileName
	sum.ID = rawString(doc["id"])
	sum.Name = rawString(doc["name"])
	if dur, ok := rawInt64(doc["duration"]); ok {
		sum.DurationUs = dur
	}
	if fps, ok := rawFloat64(doc["fps"]); ok && fps > 0 {
		sum.FPS = fps
	}
	if cc, ok := doc["canvas_config"].(map[string]any); ok {
		sum.Ratio = rawString(cc["ratio"])
		if w, ok := rawInt64(cc["width"]); ok {
			sum.Width = int(w)
		}
		if h, ok := rawInt64(cc["height"]); ok {
			sum.Height = int(h)
		}
	}
	for _, trk := range rawMapSlice(doc["tracks"]) {
		tType := rawString(trk["type"])
		segs := rawMapSlice(trk["segments"])
		switch tType {
		case "video":
			sum.VideoSegments += len(segs)
		case "audio":
			sum.AudioSegments += len(segs)
		case "text":
			sum.SubtitleSegments += len(segs)
		}
		for _, seg := range segs {
			if mid := rawString(seg["material_id"]); mid != "" {
				sum.InUseMaterialIDs[mid] = true
			}
		}
	}
	return sum
}

// RawSetCanvas updates canvas_config.ratio / width / height in place while preserving all other fields.
func RawSetCanvas(doc map[string]any, ratio string, width, height int) {
	cc, ok := doc["canvas_config"].(map[string]any)
	if !ok || cc == nil {
		cc = map[string]any{}
		doc["canvas_config"] = cc
	}
	cc["ratio"] = ratio
	cc["width"] = width
	cc["height"] = height
}

// RawApplyVideoScale sets uniform clip.scale.x and clip.scale.y on video track segments without wiping
// transform, rotation, alpha, keyframes, effects, or unknown keys.
func RawApplyVideoScale(doc map[string]any, scale float64) int {
	updated := 0
	for _, trk := range rawMapSlice(doc["tracks"]) {
		if rawString(trk["type"]) != "video" {
			continue
		}
		for _, seg := range rawMapSlice(trk["segments"]) {
			clip, ok := seg["clip"].(map[string]any)
			if !ok || clip == nil {
				clip = map[string]any{
					"alpha":     1.0,
					"transform": map[string]any{"x": 0.0, "y": 0.0},
				}
				seg["clip"] = clip
			}
			sc, ok := clip["scale"].(map[string]any)
			if !ok || sc == nil {
				sc = map[string]any{}
				clip["scale"] = sc
			}
			sc["x"] = scale
			sc["y"] = scale
			updated++
		}
	}
	return updated
}

// RawApplyAudioGain updates segment volume on audio tracks in place while preserving fades and audio effects.
func RawApplyAudioGain(doc map[string]any, gainDB float64) int {
	vol := dbToLinearGain(gainDB)
	updated := 0
	for _, trk := range rawMapSlice(doc["tracks"]) {
		if rawString(trk["type"]) != "audio" {
			continue
		}
		for _, seg := range rawMapSlice(trk["segments"]) {
			seg["volume"] = vol
			updated++
		}
	}
	return updated
}

// RawRelocateMaterials walks materials.videos / audios / images / photos and updates path via mapper,
// leaving all other material attributes completely untouched.
func RawRelocateMaterials(doc map[string]any, mapper func(category, matID, origPath string) (string, bool)) int {
	mats, ok := doc["materials"].(map[string]any)
	if !ok || mats == nil {
		return 0
	}
	changed := 0
	for _, cat := range []string{"videos", "audios", "images", "photos"} {
		for _, item := range rawMapSlice(mats[cat]) {
			mid := rawString(item["id"])
			for _, pathKey := range []string{"path", "media_path"} {
				orig := rawString(item[pathKey])
				if strings.TrimSpace(orig) == "" {
					continue
				}
				if next, ok := mapper(cat, mid, orig); ok && next != orig {
					item[pathKey] = next
					changed++
				}
			}
		}
	}
	return changed
}

// RawCleanSubtitles applies punctuation cleanup and/or unified font size to materials.texts in place,
// preserving existing text style dicts (fonts, shadows, strokes, background, alignment, etc.).
func RawCleanSubtitles(doc map[string]any, cleanPunctuation bool, unifiedFontSize float64) int {
	mats, ok := doc["materials"].(map[string]any)
	if !ok || mats == nil {
		return 0
	}
	cleanedCount := 0
	for _, tm := range rawMapSlice(mats["texts"]) {
		origText := RawExtractTextMaterialString(tm)
		newText := origText
		if cleanPunctuation && origText != "" {
			newText = FormatSubtitleLine(origText, true)
			if newText != origText {
				cleanedCount++
			}
		}
		curSize, _ := rawFloat64(tm["font_size"])
		if unifiedFontSize > 0 {
			curSize = unifiedFontSize
			tm["font_size"] = unifiedFontSize
		}
		if newText == origText && unifiedFontSize <= 0 {
			continue
		}
		if newText != "" {
			tm["recognize_text"] = newText
		}
		// Update embedded JSON content losslessly (preserving existing styles!)
		contentRaw := rawString(tm["content"])
		var contentObj map[string]any
		if decObj, err := DecodeLosslessJSONObject([]byte(contentRaw)); err == nil {
			contentObj = decObj
		} else {
			contentObj = map[string]any{
				"styles": []any{
					map[string]any{
						"fill":  map[string]any{"content": map[string]any{"solid": map[string]any{"color": []any{1.0, 1.0, 1.0}}}},
						"size":  curSize,
						"range": []any{0, len([]rune(newText))},
					},
				},
			}
		}
		contentObj["text"] = newText
		if styles := rawMapSlice(contentObj["styles"]); len(styles) > 0 {
			runeLen := len([]rune(newText))
			for idx, st := range styles {
				if unifiedFontSize > 0 {
					st["size"] = unifiedFontSize
				}
				if idx == 0 && len(styles) == 1 {
					st["range"] = []any{0, runeLen}
				}
			}
		}
		if encoded, err := MarshalLosslessJSON(contentObj, false); err == nil {
			tm["content"] = string(encoded)
		}
	}
	return cleanedCount
}

// RawExtractTextMaterialString reads the human-readable text from a raw materials.texts entry.
func RawExtractTextMaterialString(tm map[string]any) string {
	if r := strings.TrimSpace(rawString(tm["recognize_text"])); r != "" {
		return r
	}
	raw := rawString(tm["content"])
	if obj, err := DecodeLosslessJSONObject([]byte(raw)); err == nil {
		if t := rawString(obj["text"]); t != "" {
			return t
		}
	}
	return raw
}

// RawSliceDraftWindow creates a 100% lossless sliced copy of motherDoc covering [winStartUs, winEndUs).
// All unknown top-level keys, track attributes, segment fields (clip, keyframes, effects, extra_material_refs),
// and referenced materials across EVERY material category (videos, audios, texts, video_effects, transitions,
// material_animations, stickers, speeds, sound_channel_mappings, loudnesses, audio_fades, etc.) are preserved!
func RawSliceDraftWindow(motherDoc map[string]any, epName string, winStartUs, winEndUs int64) map[string]any {
	return RawSliceDraftMultiWindows(motherDoc, epName, [][2]int64{{winStartUs, winEndUs}})
}

// RawSliceDraftMultiWindows creates a 100% lossless gapless multi-window splice of motherDoc.
func RawSliceDraftMultiWindows(motherDoc map[string]any, epName string, windows [][2]int64) map[string]any {
	cloned := deepCloneJSONValue(motherDoc).(map[string]any)
	cloned["id"] = "jy6_ep_" + randHex(6)
	cloned["name"] = epName

	usedIDs := make(map[string]bool)
	origTracks := rawMapSlice(motherDoc["tracks"])
	newTracks := make([]any, 0, len(origTracks))

	for _, trk := range origTracks {
		trkCopy := deepCloneJSONValue(trk).(map[string]any)
		origSegs := rawMapSlice(trk["segments"])
		var outSegs []any

		var outCursorUs int64
		for wIdx, win := range windows {
			winStart, winEnd := win[0], win[1]
			if winEnd <= winStart {
				continue
			}
			for _, seg := range origSegs {
				tr, ok := seg["target_timerange"].(map[string]any)
				if !ok {
					continue
				}
				sStart, ok1 := rawInt64(tr["start"])
				sDur, ok2 := rawInt64(tr["duration"])
				if !ok1 || !ok2 || sDur <= 0 {
					continue
				}
				sEnd := sStart + sDur
				ovStart := sStart
				if winStart > ovStart {
					ovStart = winStart
				}
				ovEnd := sEnd
				if winEnd < ovEnd {
					ovEnd = winEnd
				}
				if ovEnd <= ovStart {
					continue
				}

				cutHead := ovStart - sStart
				dur := ovEnd - ovStart
				segCopy := deepCloneJSONValue(seg).(map[string]any)
				baseID := rawString(seg["id"])
				if len(windows) == 1 {
					segCopy["id"] = baseID + "_ep"
				} else {
					segCopy["id"] = fmt.Sprintf("%s_w%d", baseID, wIdx+1)
				}
				segCopy["target_timerange"] = map[string]any{
					"start":    outCursorUs + (ovStart - winStart),
					"duration": dur,
				}
				if srcTR, ok := seg["source_timerange"].(map[string]any); ok && srcTR != nil {
					srcStart, _ := rawInt64(srcTR["start"])
					srcDur, _ := rawInt64(srcTR["duration"])
					// Account for non-1x speed ratio between source and target timerange
					scaledHead := cutHead
					scaledDur := dur
					if sDur > 0 && srcDur > 0 && srcDur != sDur {
						ratio := float64(srcDur) / float64(sDur)
						scaledHead = int64(math.Round(float64(cutHead) * ratio))
						scaledDur = int64(math.Round(float64(dur) * ratio))
						if scaledDur <= 0 {
							scaledDur = 1
						}
					}
					segCopy["source_timerange"] = map[string]any{
						"start":    srcStart + scaledHead,
						"duration": scaledDur,
					}
				}
				// Shift common_keyframes time_offset when head is trimmed
				if cutHead > 0 {
					shiftSegmentKeyframes(segCopy, cutHead, dur)
				}

				// Record all referenced material IDs (primary + extra_material_refs)
				if mid := rawString(segCopy["material_id"]); mid != "" {
					usedIDs[mid] = true
				}
				if refs, ok := segCopy["extra_material_refs"].([]any); ok {
					for _, r := range refs {
						if rid := rawString(r); rid != "" {
							usedIDs[rid] = true
						}
					}
				}
				if refs, ok := segCopy["extra_material_refs"].([]string); ok {
					for _, rid := range refs {
						if rid != "" {
							usedIDs[rid] = true
						}
					}
				}

				outSegs = append(outSegs, segCopy)
			}
			outCursorUs += winEnd - winStart
		}
		if outSegs == nil {
			outSegs = []any{}
		}
		trkCopy["segments"] = outSegs
		newTracks = append(newTracks, trkCopy)
	}

	var totalDurUs int64
	for _, win := range windows {
		if win[1] > win[0] {
			totalDurUs += win[1] - win[0]
		}
	}
	cloned["duration"] = totalDurUs
	cloned["tracks"] = newTracks

	// Filter materials: keep every referenced entry across ALL categories (including effects/filters/animations/stickers/etc.)
	// Also keep any entry without an "id" key or category-level metadata untouched so nothing unexpected is dropped!
	if mats, ok := cloned["materials"].(map[string]any); ok && mats != nil {
		// Expand transitive references inside material entries (e.g., animations referencing inner resources)
		collectTransitiveMaterialRefs(mats, usedIDs)
		for cat, val := range mats {
			arr, ok := val.([]any)
			if !ok {
				continue
			}
			kept := make([]any, 0, len(arr))
			for _, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					kept = append(kept, item)
					continue
				}
				id := rawString(m["id"])
				// Keep referenced IDs; for non-media global effect/canvas/metadata buckets keep if referenced OR if bucket isn't primary media
				if id == "" || usedIDs[id] {
					kept = append(kept, m)
				} else if cat != "videos" && cat != "audios" && cat != "texts" && cat != "images" && cat != "photos" {
					// Preserve auxiliary categories (e.g., global filters/canvases/effects) if no segment-scoped pruning needed
					// Only prune known segment-referenced categories when empty? Better: keep referenced + unreferenced auxiliary?
					// If an auxiliary entry has an id and is referenced by extra_material_refs it was already kept above;
					// if it is a draft-level resource (like canvas/smart_crop/ai_translate) keep it safely!
					if !isSegmentScopedAuxCategory(cat) {
						kept = append(kept, m)
					}
				}
			}
			mats[cat] = kept
		}
	}

	return cloned
}

func isSegmentScopedAuxCategory(cat string) bool {
	switch cat {
	case "speeds", "sound_channel_mappings", "loudnesses", "beats", "vocal_separations":
		return true
	default:
		return false
	}
}

func collectTransitiveMaterialRefs(mats map[string]any, usedIDs map[string]bool) {
	changed := true
	for pass := 0; pass < 4 && changed; pass++ {
		changed = false
		for _, val := range mats {
			for _, m := range rawMapSlice(val) {
				id := rawString(m["id"])
				if id == "" || !usedIDs[id] {
					continue
				}
				for k, v := range m {
					if strings.HasSuffix(k, "_id") || strings.HasSuffix(k, "_ids") || k == "extra_material_refs" {
						switch tv := v.(type) {
						case string:
							if tv != "" && !usedIDs[tv] {
								usedIDs[tv] = true
								changed = true
							}
						case []any:
							for _, sub := range tv {
								if s := rawString(sub); s != "" && !usedIDs[s] {
									usedIDs[s] = true
									changed = true
								}
							}
						}
					}
				}
			}
		}
	}
}

func shiftSegmentKeyframes(seg map[string]any, cutHeadUs, newDurUs int64) {
	kfs, ok := seg["common_keyframes"].([]any)
	if !ok {
		return
	}
	for _, kfAny := range kfs {
		kf, ok := kfAny.(map[string]any)
		if !ok {
			continue
		}
		list, ok := kf["keyframe_list"].([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, ptAny := range list {
			pt, ok := ptAny.(map[string]any)
			if !ok {
				continue
			}
			off, ok := rawInt64(pt["time_offset"])
			if !ok {
				kept = append(kept, pt)
				continue
			}
			shifted := off - cutHeadUs
			if shifted < 0 {
				shifted = 0
			}
			if shifted <= newDurUs {
				pt["time_offset"] = shifted
				kept = append(kept, pt)
			}
		}
		kf["keyframe_list"] = kept
	}
}

var portablePathKeys = map[string]bool{
	"path":                    true,
	"media_path":              true,
	"file_path":               true,
	"resource_path":           true,
	"font_path":               true,
	"audio_path":              true,
	"video_path":              true,
	"image_path":              true,
	"static_cover_image_path": true,
	"draft_cover":             true,
	"cover_path":              true,
	"local_path":              true,
	"material_path":           true,
	"draft_json_file":         true,
}

// RawRemapAllPathFields recursively walks a lossless JSON tree and applies mapper to every string
// whose parent object key is a known Jianying file path key.
func RawRemapAllPathFields(val any, mapper func(key, orig string) string) {
	switch tv := val.(type) {
	case map[string]any:
		for k, v := range tv {
			if s, ok := v.(string); ok && portablePathKeys[k] && strings.TrimSpace(s) != "" {
				tv[k] = mapper(k, s)
			} else {
				RawRemapAllPathFields(v, mapper)
			}
		}
	case []any:
		for _, item := range tv {
			RawRemapAllPathFields(item, mapper)
		}
	}
}

// RawExtractMainVideoSegments returns ordered (startUs, endUs, materialID, materialName, mediaPath)
// tuples from the primary video track of a raw Jianying draft.
type RawVideoSegmentInfo struct {
	ID           string
	MaterialID   string
	MaterialName string
	MediaPath    string
	StartUs      int64
	EndUs        int64
	SrcStartUs   int64
	SrcDurUs     int64
	HasSource    bool
	Volume       float64
	Visible      bool
}

func RawExtractMainVideoSegments(doc map[string]any) ([]RawVideoSegmentInfo, int64) {
	matName := make(map[string]string)
	matPath := make(map[string]string)
	if mats, ok := doc["materials"].(map[string]any); ok {
		for _, cat := range []string{"videos", "images", "photos"} {
			for _, m := range rawMapSlice(mats[cat]) {
				id := rawString(m["id"])
				if id == "" {
					continue
				}
				name := rawString(m["material_name"])
				if name == "" {
					name = rawString(m["name"])
				}
				matName[id] = name
				p := rawString(m["path"])
				if p == "" {
					p = rawString(m["media_path"])
				}
				matPath[id] = p
			}
		}
	}

	var out []RawVideoSegmentInfo
	for _, trk := range rawMapSlice(doc["tracks"]) {
		if rawString(trk["type"]) != "video" {
			continue
		}
		segs := rawMapSlice(trk["segments"])
		if len(segs) == 0 {
			continue
		}
		for _, seg := range segs {
			tr, ok := seg["target_timerange"].(map[string]any)
			if !ok {
				continue
			}
			st, _ := rawInt64(tr["start"])
			dur, _ := rawInt64(tr["duration"])
			if dur <= 0 {
				continue
			}
			mid := rawString(seg["material_id"])
			vol := 1.0
			if v, ok := rawFloat64(seg["volume"]); ok {
				vol = v
			}
			vis := true
			if b, ok := seg["visible"].(bool); ok {
				vis = b
			}
			info := RawVideoSegmentInfo{
				ID:           rawString(seg["id"]),
				MaterialID:   mid,
				MaterialName: matName[mid],
				MediaPath:    matPath[mid],
				StartUs:      st,
				EndUs:        st + dur,
				Volume:       vol,
				Visible:      vis,
			}
			if str, ok := seg["source_timerange"].(map[string]any); ok && str != nil {
				ss, ok1 := rawInt64(str["start"])
				sd, ok2 := rawInt64(str["duration"])
				if ok1 && ok2 && sd > 0 {
					info.SrcStartUs = ss
					info.SrcDurUs = sd
					info.HasSource = true
				}
			}
			out = append(out, info)
		}
		break
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartUs < out[j].StartUs })
	totalUs, _ := rawInt64(doc["duration"])
	if len(out) > 0 && out[len(out)-1].EndUs > totalUs {
		totalUs = out[len(out)-1].EndUs
	}
	return out, totalUs
}

// RawExtractMediaEntries returns all (category, id, path, name) tuples from videos/audios/images/photos.
type RawMediaEntry struct {
	Category string
	ID       string
	Path     string
	Name     string
}

func RawExtractMediaEntries(doc map[string]any) []RawMediaEntry {
	var out []RawMediaEntry
	mats, ok := doc["materials"].(map[string]any)
	if !ok || mats == nil {
		return out
	}
	for _, cat := range []string{"videos", "audios", "images", "photos"} {
		for _, m := range rawMapSlice(mats[cat]) {
			p := rawString(m["path"])
			if p == "" {
				p = rawString(m["media_path"])
			}
			nm := rawString(m["material_name"])
			if nm == "" {
				nm = rawString(m["name"])
			}
			out = append(out, RawMediaEntry{
				Category: cat,
				ID:       rawString(m["id"]),
				Path:     p,
				Name:     nm,
			})
		}
	}
	return out
}

func deepCloneJSONValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(tv))
		for k, val := range tv {
			cp[k] = deepCloneJSONValue(val)
		}
		return cp
	case []any:
		cp := make([]any, len(tv))
		for i, val := range tv {
			cp[i] = deepCloneJSONValue(val)
		}
		return cp
	default:
		return v
	}
}

func rawMapSlice(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok && m != nil {
			out = append(out, m)
		}
	}
	return out
}

func rawString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func rawInt64(v any) (int64, bool) {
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

func rawFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return f, true
		}
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}
