package timeline

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrDraftLocked          = errors.New("检测到剪映草稿锁文件，草稿可能正在编辑中，已阻止覆盖以保护原稿")
	ErrJianyingProcessBusy  = errors.New("检测到剪映专业版 (JianyingPro) 正在运行且目标草稿已存在，为防覆盖损坏请先关闭剪映或勾选另存新草稿")
)

type MediaAssetMeta struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Path        string  `json:"path"`
	Kind        string  `json:"kind"` // video | audio | image
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	DurationUs  int64   `json:"durationUs"`
	HasAudio    bool    `json:"hasAudio"`
	FPSNum      int64   `json:"fpsNum,omitempty"`
	FPSDen      int64   `json:"fpsDen,omitempty"`
}

type JianyingTimeRange struct {
	Start    int64 `json:"start"`
	Duration int64 `json:"duration"`
}

type JianyingCanvasConfig struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Ratio  string `json:"ratio"`
}

type JianyingVideoMaterial struct {
	ID              string `json:"id"`
	LocalMaterialID string `json:"local_material_id,omitempty"`
	MaterialName    string `json:"material_name"`
	Path            string `json:"path"`
	Type            string `json:"type"` // "video" | "photo"
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	Duration        int64  `json:"duration"` // microseconds
	HasAudio        bool   `json:"has_audio"`
}

type JianyingAudioMaterial struct {
	ID              string `json:"id"`
	LocalMaterialID string `json:"local_material_id,omitempty"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	Type            string `json:"type"` // "extract_music" | "music" | "sound"
	Duration        int64  `json:"duration"`
}

type JianyingTextMaterial struct {
	ID              string  `json:"id"`
	Type            string  `json:"type"` // "subtitle"
	Content         string  `json:"content"`
	RecognizeText   string  `json:"recognize_text"`
	FontTitle       string  `json:"font_title"`
	FontSize        float64 `json:"font_size"`
	Bold            bool    `json:"bold"`
	Italic          bool    `json:"italic"`
	TextColor       string  `json:"text_color"`
	BorderColor     string  `json:"border_color"`
	BorderWidth     float64 `json:"border_width"`
	BackgroundColor string  `json:"background_color"`
	BackgroundAlpha float64 `json:"background_alpha"`
	Alignment       int     `json:"alignment"`
	CheckFlag       int     `json:"check_flag"`
	LetterSpacing   float64 `json:"letter_spacing"`
	LineSpacing     float64 `json:"line_spacing"`
	ShadowAlpha     float64 `json:"shadow_alpha"`
}

type JianyingMaterials struct {
	Videos []JianyingVideoMaterial `json:"videos"`
	Audios []JianyingAudioMaterial `json:"audios"`
	Texts  []JianyingTextMaterial  `json:"texts"`
	Speeds []map[string]any        `json:"speeds"`
}

type JianyingClipTransform struct {
	Scale struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"scale"`
	Transform struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"transform"`
	Alpha float64 `json:"alpha"`
}

type JianyingSegment struct {
	ID                   string                 `json:"id"`
	MaterialID           string                 `json:"material_id"`
	TargetTimerange      JianyingTimeRange      `json:"target_timerange"`
	SourceTimerange      *JianyingTimeRange     `json:"source_timerange,omitempty"`
	Volume               float64                `json:"volume"`
	Speed                float64                `json:"speed,omitempty"`
	ExtraMaterialRefs    []string               `json:"extra_material_refs,omitempty"`
	Transition           string                 `json:"transition,omitempty"`
	TransitionDurationUs int64                  `json:"transition_duration_us,omitempty"`
	Visible              bool                   `json:"visible"`
	RenderIndex          int                    `json:"render_index"`
	LinkGroupID          string                 `json:"link_group_id,omitempty"`
	Clip                 *JianyingClipTransform `json:"clip,omitempty"`
}

type JianyingTrack struct {
	ID        string            `json:"id"`
	Type      string            `json:"type"` // "video" | "audio" | "text"
	Name      string            `json:"name,omitempty"`
	Attribute int               `json:"attribute"`
	Flag      int               `json:"flag"`
	Segments  []JianyingSegment `json:"segments"`
}

type JianyingDraftContent struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Version      int                  `json:"version"`
	NewVersion   string               `json:"new_version"`
	Platform     map[string]any       `json:"platform"`
	Config       map[string]any       `json:"config,omitempty"`
	FPS          float64              `json:"fps"`
	Duration     int64                `json:"duration"` // exact microseconds
	CanvasConfig JianyingCanvasConfig `json:"canvas_config"`
	Materials    JianyingMaterials    `json:"materials"`
	Tracks       []JianyingTrack      `json:"tracks"`
}

type JianyingDraftMetaInfo struct {
	DraftID          string           `json:"draft_id"`
	DraftName        string           `json:"draft_name"`
	DraftNewVersion  string           `json:"draft_new_version,omitempty"`
	DraftFoldPath    string           `json:"draft_fold_path"`
	DraftRootPath    string           `json:"draft_root_path"`
	DraftJSONFile    string           `json:"draft_json_file,omitempty"`
	DraftIsInvisible bool             `json:"draft_is_invisible"`
	TmDuration       int64            `json:"tm_duration"`
	TmDraftCreate    int64            `json:"tm_draft_create"`
	TmDraftModified  int64            `json:"tm_draft_modified"`
	DraftCloudCapcut bool             `json:"draft_cloud_capcut_purchase_info"`
	DraftMaterials   []map[string]any `json:"draft_materials"`
}

type JianyingExportOptions struct {
	DraftName          string
	TargetDir          string
	DisplayDraftDir    string
	SandboxRoot        string
	AllowOverwrite     bool
	AllowWhileRunning  bool
	ForceUnlock        bool
	CheckJianyingAlive func() bool
	AspectRatio        string               // optional canvas ratio override ("9:16"|"16:9"|"4:5"|"1:1"|"3:4"|"4:3"|"21:9"|"custom")
	CanvasWidth        int                  // optional custom canvas width (240..7680 even)
	CanvasHeight       int                  // optional custom canvas height (240..7680 even)
	SubtitleStyle      *SubtitleStyleConfig // optional independent Line 1 & Line 2 subtitle style override
}

type JianyingExportResult struct {
	DraftName        string                 `json:"draftName"`
	DraftDir         string                 `json:"draftDir"`
	ContentFile      string                 `json:"contentFile"`
	MetaFile         string                 `json:"metaFile"`
	VirtualStoreFile string                 `json:"virtualStoreFile,omitempty"`
	CopiedMediaCount int                    `json:"copiedMediaCount,omitempty"`
	DurationUs       int64                  `json:"durationUs"`
	VideoSegments    int                    `json:"videoSegments"`
	AudioSegments    int                    `json:"audioSegments"`
	TextSegments     int                    `json:"textSegments"`
	DraftContent     *JianyingDraftContent  `json:"draftContent"`
	DraftMetaInfo    *JianyingDraftMetaInfo `json:"draftMetaInfo"`
}

var captionFontSizeMap = map[string]float64{
	"small":  5.0,
	"normal": 6.0,
	"large":  7.0,
	"extra":  8.0,
	"size10": 10.0,
}

func dbToLinearGain(db float64) float64 {
	if db == 0 {
		return 1.0
	}
	v := math.Pow(10.0, db/20.0)
	if v < 0 {
		return 0
	}
	if v > 4.0 {
		return 4.0
	}
	return math.Round(v*10000) / 10000
}

// DefaultIsJianyingRunning checks whether JianyingPro.exe is currently running on Windows.
func DefaultIsJianyingRunning() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq JianyingPro.exe", "/NH")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "jianyingpro.exe")
}

func hexToNormalizedRGB(hexStr string, fallback [3]float64) [3]float64 {
	norm := NormalizeHexColor(hexStr, "")
	if len(norm) != 7 {
		return fallback
	}
	r, err1 := strconv.ParseUint(norm[1:3], 16, 8)
	g, err2 := strconv.ParseUint(norm[3:5], 16, 8)
	b, err3 := strconv.ParseUint(norm[5:7], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return fallback
	}
	return [3]float64{
		math.Round((float64(r)/255.0)*10000) / 10000,
		math.Round((float64(g)/255.0)*10000) / 10000,
		math.Round((float64(b)/255.0)*10000) / 10000,
	}
}

// BuildJianyingDraft compiles a CanonicalTimeline into a standard Jianying 6.0.1 draft bundle
// with exact microsecond target_timerange / source_timerange, free aspect ratio / custom canvas,
// and independent Line 1 & Line 2 subtitle typography & vertical positioning.
func BuildJianyingDraft(tl *CanonicalTimeline, assets map[string]MediaAssetMeta, draftName, draftDir string) (*JianyingDraftContent, *JianyingDraftMetaInfo, error) {
	if tl == nil {
		return nil, nil, errors.New("timeline is nil")
	}
	if err := tl.ValidateInvariants(); err != nil {
		return nil, nil, err
	}
	width, height, canvasRatio, err := tl.EffectiveCanvasDimensionsWithError()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(draftName) == "" {
		draftName = tl.Name
	}
	if strings.TrimSpace(draftName) == "" {
		draftName = "花花剪辑草稿"
	}

	fps := 30.0
	if tl.FPSNum > 0 && tl.FPSDen > 0 {
		fps = math.Round((float64(tl.FPSNum)/float64(tl.FPSDen))*1000) / 1000
	} else if tl.BaseRate > 0 {
		fps = float64(tl.BaseRate)
	}

	zoomScale := 1.0
	if tl.FramingZoom > 0 && tl.FramingZoom != 100 {
		zoomScale = float64(tl.FramingZoom) / 100.0
	}

	baseL1 := DefaultSubtitleLine1Style()
	baseL2 := DefaultSubtitleLine2Style()
	if tl.SubtitleStyle != nil {
		normStyle := NormalizeSubtitleStyleConfig(tl.SubtitleStyle, canvasRatio, width, height)
		baseL1 = normStyle.Line1
		baseL2 = normStyle.Line2
	} else if tl.CaptionSize != "" && tl.CaptionSize != "size10" {
		if legacySize := captionFontSizeMap[tl.CaptionSize]; legacySize > 0 {
			baseL1.FontSize = legacySize
			enFont := math.Round(legacySize*0.82*10) / 10
			if enFont < 4.5 {
				enFont = 4.5
			}
			baseL2.FontSize = enFont
		}
	}

	resolveLine1Style := func(c Clip) SubtitleLineStyle {
		if c.TextStyle != nil {
			return NormalizeSubtitleLineStyle(*c.TextStyle, baseL1)
		}
		return baseL1
	}
	resolveLine2Style := func(c Clip) SubtitleLineStyle {
		if c.TextStyleL2 != nil {
			return NormalizeSubtitleLineStyle(*c.TextStyleL2, baseL2)
		}
		if c.Track == TrackCaptionEn && c.TextStyle != nil {
			return NormalizeSubtitleLineStyle(*c.TextStyle, baseL2)
		}
		return baseL2
	}

	vidMatMap := make(map[string]JianyingVideoMaterial)
	audMatMap := make(map[string]JianyingAudioMaterial)
	var textMats []JianyingTextMaterial
	speedMats := make([]map[string]any, 0)

	var videoSegs []JianyingSegment
	var voiceSegs []JianyingSegment
	var bgmSegs []JianyingSegment
	var sfxSegs []JianyingSegment
	var textSegs []JianyingSegment
	var textEnSegs []JianyingSegment
	var textLine2Segs []JianyingSegment

	// Track which link groups have a dedicated voice track so video segments only mute embedded audio when a separate voice track exists.
	voiceGroupSet := make(map[string]bool)
	hasSeparateEnTrack := tl.SeparateBilingualTracks && strings.EqualFold(strings.TrimSpace(tl.Language), "both")
	hasAnyEnText := false
	for _, c := range tl.Clips {
		if c.Track == TrackVoice && c.LinkGroupID != "" {
			voiceGroupSet[c.LinkGroupID] = true
		}
		if c.Track == TrackCaptionEn && (strings.TrimSpace(c.TextEn) != "" || strings.TrimSpace(c.Text) != "") {
			hasSeparateEnTrack = true
			hasAnyEnText = true
		}
		if c.Track == TrackCaption && strings.TrimSpace(c.TextEn) != "" {
			hasAnyEnText = true
		}
	}
	if !hasAnyEnText {
		hasSeparateEnTrack = false
	}

	// Sort clips by TimelineIn for deterministic segment ordering on every track
	sortedClips := make([]Clip, len(tl.Clips))
	copy(sortedClips, tl.Clips)
	sort.SliceStable(sortedClips, func(i, j int) bool {
		return sortedClips[i].TimelineIn.Compare(sortedClips[j].TimelineIn) < 0
	})

	var maxEndUs int64 = 0

	appendSubtitleMaterialAndSeg := func(segID, matID, renderedText string, startUs, durUs int64, st SubtitleLineStyle, renderIdx int, linkGroupID string, dest *[]JianyingSegment) {
		if strings.TrimSpace(renderedText) == "" {
			return
		}
		textRGB := hexToNormalizedRGB(st.TextColor, [3]float64{1, 1, 1})
		styleEntry := map[string]any{
			"fill": map[string]any{
				"content": map[string]any{
					"render_type": "solid",
					"solid": map[string]any{
						"alpha": 1.0,
						"color": []float64{textRGB[0], textRGB[1], textRGB[2]},
					},
				},
			},
			"font": map[string]any{
				"id":   "",
				"path": st.FontFamily,
			},
			"size":   st.FontSize,
			"bold":   st.Bold,
			"italic": st.Italic,
			"range":  []int{0, len([]rune(renderedText))},
		}
		if st.StrokeWidth > 0 {
			strokeRGB := hexToNormalizedRGB(st.StrokeColor, [3]float64{0, 0, 0})
			styleEntry["strokes"] = []map[string]any{
				{
					"width": st.StrokeWidth,
					"content": map[string]any{
						"solid": map[string]any{
							"alpha": 1.0,
							"color": []float64{strokeRGB[0], strokeRGB[1], strokeRGB[2]},
						},
					},
				},
			}
		}
		contentPayload, _ := json.Marshal(map[string]any{
			"text":   renderedText,
			"styles": []map[string]any{styleEntry},
		})

		lineSpacing := math.Round((st.LineHeight-1.0)*1000) / 1000
		textMats = append(textMats, JianyingTextMaterial{
			ID:              matID,
			Type:            "subtitle",
			Content:         string(contentPayload),
			RecognizeText:   renderedText,
			FontTitle:       st.FontFamily,
			FontSize:        st.FontSize,
			Bold:            st.Bold,
			Italic:          st.Italic,
			TextColor:       st.TextColor,
			BorderColor:     st.StrokeColor,
			BorderWidth:     st.StrokeWidth,
			BackgroundColor: st.BackgroundColor,
			BackgroundAlpha: st.BackgroundAlpha,
			Alignment:       1,
			CheckFlag:       7,
			LetterSpacing:   st.LetterSpacing,
			LineSpacing:     lineSpacing,
			ShadowAlpha:     0.85,
		})
		tr := &JianyingClipTransform{Alpha: 1.0}
		tr.Scale.X = 1.0
		tr.Scale.Y = 1.0
		tr.Transform.X = st.PosX
		tr.Transform.Y = st.PosY
		*dest = append(*dest, JianyingSegment{
			ID:              segID,
			MaterialID:      matID,
			TargetTimerange: JianyingTimeRange{Start: startUs, Duration: durUs},
			Volume:          1.0,
			Visible:         true,
			RenderIndex:     renderIdx,
			LinkGroupID:     linkGroupID,
			Clip:            tr,
		})
	}

	for _, c := range sortedClips {
		// Compute startUs and endUs directly from exact RationalTime boundaries -> ZERO cumulative drift!
		startUs := c.TimelineIn.ToJianyingMicroseconds()
		endUs := c.TimelineOut().ToJianyingMicroseconds()
		durUs := endUs - startUs
		if durUs <= 0 {
			durUs = 1
			endUs = startUs + 1
		}
		if endUs > maxEndUs {
			maxEndUs = endUs
		}

		effSpeed := c.EffectiveSpeed()
		srcStartUs := c.SourceIn.ToJianyingMicroseconds()
		srcEndUs := c.SourceIn.Add(c.Duration).ToJianyingMicroseconds()
		srcDurUs := srcEndUs - srcStartUs
		if effSpeed != 1.0 {
			srcDurUs = int64(math.Round(float64(durUs) * effSpeed))
		}
		if srcDurUs <= 0 {
			srcDurUs = durUs
		}

		var speedRefs []string
		if effSpeed != 1.0 && !isCaptionTrack(c.Track) {
			spdID := "spd_" + sanitizeID(c.ID)
			speedMats = append(speedMats, map[string]any{
				"id":          spdID,
				"type":        "speed",
				"mode":        0,
				"speed":       effSpeed,
				"curve_speed": nil,
			})
			speedRefs = []string{spdID}
		}

		meta, hasMeta := assets[c.AssetID]
		assetPath := strings.TrimSpace(meta.Path)
		assetName := strings.TrimSpace(meta.Name)
		if assetName == "" {
			assetName = c.Name
		}

		switch c.Track {
		case TrackVideo:
			matID := "mat_v_" + sanitizeID(c.AssetID)
			if _, exists := vidMatMap[matID]; !exists {
				mw, mh := meta.Width, meta.Height
				if mw <= 0 || mh <= 0 {
					mw, mh = width, height
				}
				mdur := meta.DurationUs
				if mdur < srcStartUs+srcDurUs {
					mdur = srcStartUs + srcDurUs
				}
				matType := "video"
				if meta.Kind == "image" {
					matType = "photo"
				}
				vidMatMap[matID] = JianyingVideoMaterial{
					ID:           matID,
					MaterialName: assetName,
					Path:         assetPath,
					Type:         matType,
					Width:        mw,
					Height:       mh,
					Duration:     mdur,
					HasAudio:     !hasMeta || meta.HasAudio,
				}
			}
			tr := &JianyingClipTransform{Alpha: 1.0}
			tr.Scale.X = zoomScale
			tr.Scale.Y = zoomScale
			// Mute embedded video audio only when a separate voice track handles this LinkGroupID;
			// otherwise preserve embedded video audio if present so videos never silently lose sound!
			vol := 0.0
			if (c.LinkGroupID == "" || !voiceGroupSet[c.LinkGroupID]) && (!hasMeta || meta.HasAudio) {
				vol = dbToLinearGain(c.GainDB)
			}
			seg := JianyingSegment{
				ID:                "seg_" + sanitizeID(c.ID),
				MaterialID:        matID,
				TargetTimerange:   JianyingTimeRange{Start: startUs, Duration: durUs},
				SourceTimerange:   &JianyingTimeRange{Start: srcStartUs, Duration: srcDurUs},
				Volume:            vol,
				ExtraMaterialRefs: speedRefs,
				Visible:           true,
				LinkGroupID:       c.LinkGroupID,
				Clip:              tr,
			}
			if effSpeed != 1.0 {
				seg.Speed = effSpeed
			}
			if strings.TrimSpace(c.Transition) != "" {
				seg.Transition = strings.TrimSpace(c.Transition)
				if c.TransitionDurationMs > 0 {
					seg.TransitionDurationUs = c.TransitionDurationMs * 1000
				} else {
					seg.TransitionDurationUs = 500_000
				}
			}
			videoSegs = append(videoSegs, seg)

		case TrackVoice, TrackBGM, TrackSFX:
			matID := fmt.Sprintf("mat_a_%s_%s", c.Track, sanitizeID(c.AssetID))
			if _, exists := audMatMap[matID]; !exists {
				mdur := meta.DurationUs
				if mdur < srcStartUs+srcDurUs {
					mdur = srcStartUs + srcDurUs
				}
				audType := "sound"
				if c.Track == TrackVoice {
					audType = "extract_music"
				} else if c.Track == TrackBGM {
					audType = "music"
				}
				audMatMap[matID] = JianyingAudioMaterial{
					ID:       matID,
					Name:     assetName,
					Path:     assetPath,
					Type:     audType,
					Duration: mdur,
				}
			}
			gain := c.GainDB
			if c.Track == TrackVoice && gain == 0 && tl.VoiceGainDB != 0 {
				gain = tl.VoiceGainDB
			}
			seg := JianyingSegment{
				ID:                "seg_" + sanitizeID(c.ID),
				MaterialID:        matID,
				TargetTimerange:   JianyingTimeRange{Start: startUs, Duration: durUs},
				SourceTimerange:   &JianyingTimeRange{Start: srcStartUs, Duration: srcDurUs},
				Volume:            dbToLinearGain(gain),
				ExtraMaterialRefs: speedRefs,
				Visible:           true,
				LinkGroupID:       c.LinkGroupID,
			}
			if effSpeed != 1.0 {
				seg.Speed = effSpeed
			}
			switch c.Track {
			case TrackVoice:
				voiceSegs = append(voiceSegs, seg)
			case TrackBGM:
				bgmSegs = append(bgmSegs, seg)
			case TrackSFX:
				sfxSegs = append(sfxSegs, seg)
			}

		case TrackCaption:
			isBilingualLang := strings.EqualFold(strings.TrimSpace(tl.Language), "both")
			splitBilingualLines := isBilingualLang && (hasSeparateEnTrack || tl.SubtitleStyle != nil || c.TextStyleL2 != nil)
			if splitBilingualLines {
				zhOut := FormatSubtitleLine(c.Text, tl.StripPunctuation)
				if zhOut == "" && strings.TrimSpace(c.Text) != "" {
					zhOut = strings.TrimSpace(c.Text)
				}
				enOut := FormatSubtitleLine(c.TextEn, tl.StripPunctuation)
				if enOut == "" && strings.TrimSpace(c.TextEn) != "" {
					enOut = strings.TrimSpace(c.TextEn)
				}
				if zhOut != "" {
					appendSubtitleMaterialAndSeg(
						"seg_"+sanitizeID(c.ID)+"_zh",
						"mat_t_"+sanitizeID(c.ID)+"_zh",
						zhOut, startUs, durUs, resolveLine1Style(c), 14000, c.LinkGroupID, &textSegs,
					)
				}
				if enOut != "" {
					appendSubtitleMaterialAndSeg(
						"seg_"+sanitizeID(c.ID)+"_en",
						"mat_t_"+sanitizeID(c.ID)+"_en",
						enOut, startUs, durUs, resolveLine2Style(c), 14001, c.LinkGroupID, &textEnSegs,
					)
				}
				continue
			}

			rendered := ComposeCaptionText(c.Text, c.TextEn, tl.Language, tl.StripPunctuation)
			if rendered == "" {
				// Prevent silent subtitle loss if original text consisted solely of punctuation/symbols
				rendered = ComposeCaptionText(c.Text, c.TextEn, tl.Language, false)
			}
			if rendered == "" {
				continue
			}
			// Monolingual dual-line subtitle: render Line 1 & Line 2 on independent tracks with distinct heights & styles!
			if !isBilingualLang {
				l1Text, l2Text := SplitDualSubtitleLines(rendered)
				if l1Text != "" && l2Text != "" {
					appendSubtitleMaterialAndSeg(
						"seg_"+sanitizeID(c.ID)+"_l1",
						"mat_t_"+sanitizeID(c.ID)+"_l1",
						l1Text, startUs, durUs, resolveLine1Style(c), 14000, c.LinkGroupID, &textSegs,
					)
					appendSubtitleMaterialAndSeg(
						"seg_"+sanitizeID(c.ID)+"_l2",
						"mat_t_"+sanitizeID(c.ID)+"_l2",
						l2Text, startUs, durUs, resolveLine2Style(c), 14001, c.LinkGroupID, &textLine2Segs,
					)
					continue
				}
			}
			appendSubtitleMaterialAndSeg(
				"seg_"+sanitizeID(c.ID),
				"mat_t_"+sanitizeID(c.ID),
				rendered, startUs, durUs, resolveLine1Style(c), 14000, c.LinkGroupID, &textSegs,
			)

		case TrackCaptionEn:
			rawEn := strings.TrimSpace(c.TextEn)
			if rawEn == "" {
				rawEn = strings.TrimSpace(c.Text)
			}
			enOut := FormatSubtitleLine(rawEn, tl.StripPunctuation)
			if enOut == "" {
				enOut = rawEn
			}
			if enOut == "" {
				continue
			}
			appendSubtitleMaterialAndSeg(
				"seg_"+sanitizeID(c.ID),
				"mat_t_"+sanitizeID(c.ID),
				enOut, startUs, durUs, resolveLine2Style(c), 14001, c.LinkGroupID, &textEnSegs,
			)
		}
	}

	videos := make([]JianyingVideoMaterial, 0, len(vidMatMap))
	for _, v := range vidMatMap {
		videos = append(videos, v)
	}
	sort.Slice(videos, func(i, j int) bool { return videos[i].ID < videos[j].ID })

	audios := make([]JianyingAudioMaterial, 0, len(audMatMap))
	for _, a := range audMatMap {
		audios = append(audios, a)
	}
	sort.Slice(audios, func(i, j int) bool { return audios[i].ID < audios[j].ID })

	var tracks []JianyingTrack
	tracks = append(tracks, JianyingTrack{
		ID:       "trk_video_main",
		Type:     "video",
		Name:     "主画面轨",
		Segments: nonNilSegs(videoSegs),
	})
	if len(voiceSegs) > 0 {
		tracks = append(tracks, JianyingTrack{
			ID:       "trk_audio_voice",
			Type:     "audio",
			Name:     "原声对白轨",
			Segments: voiceSegs,
		})
	}
	if len(bgmSegs) > 0 {
		tracks = append(tracks, JianyingTrack{
			ID:       "trk_audio_bgm",
			Type:     "audio",
			Name:     "背景音乐轨",
			Segments: bgmSegs,
		})
	}
	if len(sfxSegs) > 0 {
		tracks = append(tracks, JianyingTrack{
			ID:       "trk_audio_sfx",
			Type:     "audio",
			Name:     "动作音效轨",
			Segments: sfxSegs,
		})
	}
	if len(textSegs) > 0 {
		trkID := "trk_text_caption"
		trkName := "字幕轨"
		if len(textEnSegs) > 0 {
			trkID = "trk_text_caption_zh"
			trkName = "中文主字幕轨"
		} else if len(textLine2Segs) > 0 {
			trkName = "主字幕轨 (第一行)"
		} else if strings.EqualFold(strings.TrimSpace(tl.Language), "zh") {
			trkName = "中文字幕轨"
		} else if strings.EqualFold(strings.TrimSpace(tl.Language), "en") {
			trkName = "英文字幕轨"
		}
		tracks = append(tracks, JianyingTrack{
			ID:       trkID,
			Type:     "text",
			Name:     trkName,
			Segments: textSegs,
		})
	}
	if len(textEnSegs) > 0 {
		enTrkName := "英文副字幕轨"
		if len(textSegs) == 0 {
			enTrkName = "英文字幕轨"
		}
		tracks = append(tracks, JianyingTrack{
			ID:       "trk_text_caption_en",
			Type:     "text",
			Name:     enTrkName,
			Segments: textEnSegs,
		})
	}
	if len(textLine2Segs) > 0 {
		tracks = append(tracks, JianyingTrack{
			ID:       "trk_text_caption_line2",
			Type:     "text",
			Name:     "副字幕轨 (第二行)",
			Segments: textLine2Segs,
		})
	}

	draftID := "jy6_" + sanitizeID(tl.ID)
	nowUs := time.Now().UnixMicro()

	content := &JianyingDraftContent{
		ID:         draftID,
		Name:       draftName,
		Version:    360000,
		NewVersion: "75.0.0",
		Platform: map[string]any{
			"app_id":      3704,
			"app_source":  "lv",
			"app_version": "6.0.1",
			"os":          runtime.GOOS,
		},
		Config: map[string]any{
			"adjust_max_index":          1,
			"combination_max_index":     1,
			"maintrack_adsorb":          true,
			"material_save_mode":        0,
			"original_sound_last_index": 1,
			"subtitle_sync":             true,
			"system_font_list":          []any{},
		},
		FPS:      fps,
		Duration: maxEndUs,
		CanvasConfig: JianyingCanvasConfig{
			Width:  width,
			Height: height,
			Ratio:  canvasRatio,
		},
		Materials: JianyingMaterials{
			Videos: videos,
			Audios: audios,
			Texts:  nonNilTexts(textMats),
			Speeds: speedMats,
		},
		Tracks: tracks,
	}

	cleanFold := ""
	cleanRoot := ""
	cleanJSONFile := ""
	if strings.TrimSpace(draftDir) != "" {
		cleanFold = filepath.ToSlash(filepath.Clean(draftDir))
		cleanRoot = filepath.ToSlash(filepath.Dir(filepath.Clean(draftDir)))
		cleanJSONFile = filepath.ToSlash(filepath.Join(filepath.Clean(draftDir), "draft_content.json"))
	}
	meta := &JianyingDraftMetaInfo{
		DraftID:          draftID,
		DraftName:        draftName,
		DraftNewVersion:  "75.0.0",
		DraftFoldPath:    cleanFold,
		DraftRootPath:    cleanRoot,
		DraftJSONFile:    cleanJSONFile,
		DraftIsInvisible: false,
		TmDuration:       maxEndUs,
		TmDraftCreate:    nowUs,
		TmDraftModified:  nowUs,
		DraftCloudCapcut: false,
		DraftMaterials:   defaultJianyingDraftMaterialGroups(),
	}
	populateJianyingMediaBin(content, meta)
	return content, meta, nil
}

// ExportJianyingDraftAtomic writes draft_content.json and draft_meta_info.json atomically via a temporary
// staging directory and enforces lock-file & JianyingPro running-process protection before overwriting!
func ExportJianyingDraftAtomic(tl *CanonicalTimeline, assets map[string]MediaAssetMeta, opts JianyingExportOptions) (*JianyingExportResult, error) {
	targetDir := strings.TrimSpace(opts.TargetDir)
	if targetDir == "" {
		return nil, errors.New("草稿导出目标目录不能为空")
	}
	targetDir = filepath.Clean(targetDir)
	if targetDir == "." || targetDir == ".." {
		return nil, errors.New("草稿导出目标目录无效，不能为当前工作根目录 (.)")
	}
	parentDir := filepath.Dir(targetDir)
	if parentDir == targetDir {
		return nil, errors.New("草稿导出目标目录不能为磁盘根目录")
	}
	if strings.TrimSpace(opts.SandboxRoot) != "" {
		sbRoot := filepath.Clean(opts.SandboxRoot)
		relTarget, err1 := filepath.Rel(sbRoot, targetDir)
		if err1 != nil || relTarget == "." || relTarget == ".." || strings.HasPrefix(relTarget, ".."+string(filepath.Separator)) {
			return nil, errors.New("安全沙箱拦截：导出草稿目标目录必须位于用户沙箱子目录内")
		}
		relParent, err2 := filepath.Rel(sbRoot, parentDir)
		if err2 != nil || relParent == ".." || strings.HasPrefix(relParent, ".."+string(filepath.Separator)) {
			return nil, errors.New("安全沙箱拦截：导出草稿父目录越界")
		}
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建草稿父目录失败: %w", err)
	}

	// Check if target draft directory already exists
	targetExists := false
	if info, err := os.Stat(targetDir); err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("导出目标路径不是目录: %s", targetDir)
		}
		targetExists = true
	}

	if targetExists {
		// 1. Check draft lock files (.lock, draft.lock, .jianying.lock, ~lock)
		if !opts.ForceUnlock && HasDraftLockFile(targetDir) {
			return nil, ErrDraftLocked
		}
		// 2. Check JianyingPro running status before overwriting existing draft
		checkAlive := opts.CheckJianyingAlive
		if checkAlive == nil {
			checkAlive = DefaultIsJianyingRunning
		}
		if !opts.AllowWhileRunning && checkAlive() {
			return nil, ErrJianyingProcessBusy
		}
		if !opts.AllowOverwrite {
			return nil, fmt.Errorf("目标草稿已存在 (%s)，请开启允许覆盖或指定新草稿名", filepath.Base(targetDir))
		}
	}

	draftName := strings.TrimSpace(opts.DraftName)
	if draftName == "" {
		draftName = filepath.Base(targetDir)
	}

	metaFoldDir := targetDir
	if strings.TrimSpace(opts.DisplayDraftDir) != "" {
		metaFoldDir = opts.DisplayDraftDir
	}
	exportTL := tl
	if tl != nil && (strings.TrimSpace(opts.AspectRatio) != "" || opts.CanvasWidth > 0 || opts.CanvasHeight > 0 || opts.SubtitleStyle != nil) {
		exportTL = tl.Clone()
		if opts.SubtitleStyle != nil {
			if sErr := exportTL.SetSubtitleStyle(*opts.SubtitleStyle); sErr != nil {
				return nil, sErr
			}
		}
		if strings.TrimSpace(opts.AspectRatio) != "" || (opts.CanvasWidth > 0 && opts.CanvasHeight > 0) {
			if cErr := exportTL.SetCanvas(opts.AspectRatio, opts.CanvasWidth, opts.CanvasHeight); cErr != nil {
				return nil, cErr
			}
		}
	}
	content, meta, err := BuildJianyingDraft(exportTL, assets, draftName, metaFoldDir)
	if err != nil {
		return nil, err
	}

	stageDir := filepath.Join(parentDir, ".huahua-jy-stage-"+randHex(8))
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建原子暂存目录失败: %w", err)
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	// Copy real local media files into stable draft subfolder so Jianying 6.0.1 never loses links
	copiedMedia := 0
	if strings.TrimSpace(opts.DisplayDraftDir) == "" {
		var copyErr error
		copiedMedia, copyErr = stageStableDraftMedia(content, stageDir, metaFoldDir)
		if copyErr != nil {
			return nil, fmt.Errorf("稳定拷贝本地媒体到草稿目录失败: %w", copyErr)
		}
	}
	virtualStore := populateJianyingMediaBin(content, meta)

	contentBytes, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		return nil, err
	}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	virtualStoreBytes, err := json.MarshalIndent(virtualStore, "", "  ")
	if err != nil {
		return nil, err
	}

	if err := writeFileSynced(filepath.Join(stageDir, "draft_content.json"), contentBytes); err != nil {
		return nil, err
	}
	if err := writeFileSynced(filepath.Join(stageDir, "draft_meta_info.json"), metaBytes); err != nil {
		return nil, err
	}
	if err := writeFileSynced(filepath.Join(stageDir, "draft_virtual_store.json"), virtualStoreBytes); err != nil {
		return nil, err
	}

	// Atomic directory swap
	if targetExists {
		backupDir := filepath.Join(parentDir, ".huahua-jy-bak-"+randHex(8))
		if err := os.Rename(targetDir, backupDir); err != nil {
			return nil, fmt.Errorf("草稿目录正在被系统进程占用，无法安全替换: %w", err)
		}
		if err := os.Rename(stageDir, targetDir); err != nil {
			// Roll back original directory immediately
			_ = os.Rename(backupDir, targetDir)
			return nil, fmt.Errorf("提交新草稿失败，已自动回滚原草稿: %w", err)
		}
		cleanupStage = false
		_ = os.RemoveAll(backupDir)
	} else {
		if err := os.Rename(stageDir, targetDir); err != nil {
			return nil, fmt.Errorf("原子提交草稿目录失败: %w", err)
		}
		cleanupStage = false
	}

	var audioSegCount int
	for _, trk := range content.Tracks {
		if trk.Type == "audio" {
			audioSegCount += len(trk.Segments)
		}
	}
	var videoSegCount, textSegCount int
	for _, trk := range content.Tracks {
		if trk.Type == "video" {
			videoSegCount += len(trk.Segments)
		} else if trk.Type == "text" {
			textSegCount += len(trk.Segments)
		}
	}

	return &JianyingExportResult{
		DraftName:        draftName,
		DraftDir:         targetDir,
		ContentFile:      filepath.Join(targetDir, "draft_content.json"),
		MetaFile:         filepath.Join(targetDir, "draft_meta_info.json"),
		VirtualStoreFile: filepath.Join(targetDir, "draft_virtual_store.json"),
		CopiedMediaCount: copiedMedia,
		DurationUs:       content.Duration,
		VideoSegments:    videoSegCount,
		AudioSegments:    audioSegCount,
		TextSegments:     textSegCount,
		DraftContent:     content,
		DraftMetaInfo:    meta,
	}, nil
}

// ExportJianyingDraft exports a Jianying 6.0.1 draft bundle atomically with full support for
// free aspect ratios, custom canvas dimensions, and independent Line 1 & Line 2 subtitle styles.
func ExportJianyingDraft(tl *CanonicalTimeline, assets map[string]MediaAssetMeta, opts JianyingExportOptions) (*JianyingExportResult, error) {
	return ExportJianyingDraftAtomic(tl, assets, opts)
}

// HasDraftLockFile detects active lock markers inside a Jianying draft directory.
func HasDraftLockFile(draftDir string) bool {
	lockNames := []string{".lock", "draft.lock", ".jianying.lock", "draft_content.json.lock", "~lock"}
	for _, name := range lockNames {
		if _, err := os.Stat(filepath.Join(draftDir, name)); err == nil {
			return true
		}
	}
	entries, err := os.ReadDir(draftDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		lower := strings.ToLower(e.Name())
		if strings.HasSuffix(lower, ".lock") || strings.HasPrefix(lower, ".~lock") {
			return true
		}
	}
	return false
}

func writeFileSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func randHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "id"
	}
	return b.String()
}

func nonNilSegs(in []JianyingSegment) []JianyingSegment {
	if in == nil {
		return []JianyingSegment{}
	}
	return in
}

func nonNilTexts(in []JianyingTextMaterial) []JianyingTextMaterial {
	if in == nil {
		return []JianyingTextMaterial{}
	}
	return in
}

// ============================================================================
// Jianying 6.0.1 Complete Material Groups, Virtual Store & Root Registration
// ============================================================================

func defaultJianyingDraftMaterialGroups() []map[string]any {
	return []map[string]any{
		{"type": 0, "value": []any{}},
		{"type": 1, "value": []any{}},
		{"type": 2, "value": []any{}},
		{"type": 3, "value": []any{}},
		{"type": 6, "value": []any{}},
		{"type": 7, "value": []any{}},
		{"type": 8, "value": []any{}},
	}
}

func makeVirtualNode(nowSec int64, id, displayName string) map[string]any {
	return map[string]any{
		"creation_time":  nowSec,
		"display_name":   displayName,
		"filter_type":    0,
		"id":             id,
		"import_time":    nowSec,
		"import_time_us": nowSec * 1_000_000,
		"sort_sub_type":  0,
		"sort_type":      0,
	}
}

// populateJianyingMediaBin builds Jianying 6.0.1 draft_materials (type 0..8) and draft_virtual_store.json
// folder hierarchy so imported media appears cleanly in Jianying's import bin.
func populateJianyingMediaBin(content *JianyingDraftContent, meta *JianyingDraftMetaInfo) map[string]any {
	nowSec := time.Now().Unix()
	rootID := "vs_root_" + randHex(6)
	epID := "vs_ep_" + randHex(6)

	nodes := []map[string]any{
		makeVirtualNode(nowSec, "", ""),
		makeVirtualNode(nowSec, rootID, "导入"),
		makeVirtualNode(nowSec, epID, defaultNonEmpty(meta.DraftName, "本集素材")),
	}
	links := []map[string]any{
		{"child_id": rootID, "parent_id": ""},
		{"child_id": epID, "parent_id": rootID},
	}
	folderIDs := make(map[string]string)
	ensureFolder := func(name string) string {
		if fid, ok := folderIDs[name]; ok {
			return fid
		}
		fid := "vs_fld_" + randHex(6)
		folderIDs[name] = fid
		nodes = append(nodes, makeVirtualNode(nowSec, fid, name))
		links = append(links, map[string]any{"child_id": fid, "parent_id": epID})
		return fid
	}

	entries := make([]any, 0, len(content.Materials.Videos)+len(content.Materials.Audios))
	seenByPath := make(map[string]string)

	for i := range content.Materials.Videos {
		m := &content.Materials.Videos[i]
		p := strings.TrimSpace(m.Path)
		if p == "" {
			continue
		}
		normKey := strings.ToLower(filepath.ToSlash(p))
		if existingID, ok := seenByPath[normKey]; ok {
			m.LocalMaterialID = existingID
			continue
		}
		mid := "lm_v_" + sanitizeID(m.ID)
		seenByPath[normKey] = mid
		m.LocalMaterialID = mid

		fldID := ensureFolder("视频素材")
		links = append(links, map[string]any{"child_id": mid, "parent_id": fldID})
		metaType := "video"
		if m.Type == "photo" {
			metaType = "photo"
		}
		entries = append(entries, map[string]any{
			"id":                  mid,
			"file_Path":           p,
			"extra_info":          defaultNonEmpty(m.MaterialName, filepath.Base(p)),
			"metetype":            metaType,
			"type":                0,
			"item_source":         1,
			"width":               m.Width,
			"height":              m.Height,
			"duration":            m.Duration,
			"create_time":         nowSec,
			"import_time":         nowSec,
			"import_time_ms":      nowSec * 1_000_000,
			"md5":                 "",
			"ai_group_type":       "",
			"enter_from":          0,
			"roughcut_time_range": map[string]any{"start": 0, "duration": m.Duration},
			"sub_time_range":      map[string]any{"start": -1, "duration": -1},
		})
	}

	for i := range content.Materials.Audios {
		m := &content.Materials.Audios[i]
		p := strings.TrimSpace(m.Path)
		if p == "" {
			continue
		}
		normKey := strings.ToLower(filepath.ToSlash(p))
		if existingID, ok := seenByPath[normKey]; ok {
			m.LocalMaterialID = existingID
			continue
		}
		mid := "lm_a_" + sanitizeID(m.ID)
		seenByPath[normKey] = mid
		m.LocalMaterialID = mid

		folderName := "配乐音效"
		if m.Type == "extract_music" {
			folderName = "原声音频"
		}
		fldID := ensureFolder(folderName)
		links = append(links, map[string]any{"child_id": mid, "parent_id": fldID})
		entries = append(entries, map[string]any{
			"id":                  mid,
			"file_Path":           p,
			"extra_info":          defaultNonEmpty(m.Name, filepath.Base(p)),
			"metetype":            "music",
			"type":                0,
			"item_source":         1,
			"width":               0,
			"height":              0,
			"duration":            m.Duration,
			"create_time":         nowSec,
			"import_time":         nowSec,
			"import_time_ms":      nowSec * 1_000_000,
			"md5":                 "",
			"ai_group_type":       "",
			"enter_from":          0,
			"roughcut_time_range": map[string]any{"start": 0, "duration": m.Duration},
			"sub_time_range":      map[string]any{"start": -1, "duration": -1},
		})
	}

	if len(meta.DraftMaterials) == 0 {
		meta.DraftMaterials = defaultJianyingDraftMaterialGroups()
	}
	for i := range meta.DraftMaterials {
		if t, ok := meta.DraftMaterials[i]["type"].(int); ok && t == 0 {
			meta.DraftMaterials[i]["value"] = entries
			break
		}
	}

	return map[string]any{
		"draft_materials": []any{},
		"draft_virtual_store": []map[string]any{
			{"type": 0, "value": nodes},
			{"type": 1, "value": links},
			{"type": 2, "value": []any{}},
		},
	}
}

func stageStableDraftMedia(content *JianyingDraftContent, stageDir, finalDraftDir string) (int, error) {
	copied := 0
	copiedMap := make(map[string]string) // normalized source path -> final stable slash path

	copyOne := func(matID, rawPath string) (string, error) {
		src := strings.TrimSpace(rawPath)
		if src == "" {
			return rawPath, nil
		}
		info, err := os.Stat(src)
		if err != nil || info.IsDir() {
			return rawPath, nil
		}
		absSrc, err := filepath.Abs(src)
		if err != nil {
			absSrc = filepath.Clean(src)
		}
		key := strings.ToLower(absSrc)
		if dstFinal, ok := copiedMap[key]; ok {
			return dstFinal, nil
		}
		subName := sanitizeID(matID)
		baseName := filepath.Base(absSrc)
		stageDst := filepath.Join(stageDir, "Resources", "media", subName, baseName)
		if err := os.MkdirAll(filepath.Dir(stageDst), 0o755); err != nil {
			return "", err
		}
		if err := copyFileToPath(absSrc, stageDst); err != nil {
			return "", err
		}
		finalDst := filepath.ToSlash(filepath.Join(filepath.Clean(finalDraftDir), "Resources", "media", subName, baseName))
		copiedMap[key] = finalDst
		copied++
		return finalDst, nil
	}

	for i := range content.Materials.Videos {
		nextPath, err := copyOne(content.Materials.Videos[i].ID, content.Materials.Videos[i].Path)
		if err != nil {
			return copied, err
		}
		content.Materials.Videos[i].Path = nextPath
	}
	for i := range content.Materials.Audios {
		nextPath, err := copyOne(content.Materials.Audios[i].ID, content.Materials.Audios[i].Path)
		if err != nil {
			return copied, err
		}
		content.Materials.Audios[i].Path = nextPath
	}
	return copied, nil
}

func copyFileToPath(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp-" + randHex(4)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func copyDirRecursive(srcDir, dstDir string) error {
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFileToPath(path, target)
	})
}

func stripUTF8BOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func relocateJSONValue(val any, oldPrefixSlash, newPrefixSlash string) any {
	switch x := val.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = relocateJSONValue(v, oldPrefixSlash, newPrefixSlash)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = relocateJSONValue(v, oldPrefixSlash, newPrefixSlash)
		}
		return out
	case string:
		norm := filepath.ToSlash(x)
		oldWithSlash := strings.TrimRight(oldPrefixSlash, "/") + "/"
		if len(norm) >= len(oldWithSlash) && strings.EqualFold(norm[:len(oldWithSlash)], oldWithSlash) {
			return strings.TrimRight(newPrefixSlash, "/") + "/" + norm[len(oldWithSlash):]
		}
		if strings.EqualFold(norm, strings.TrimRight(oldPrefixSlash, "/")) {
			return strings.TrimRight(newPrefixSlash, "/")
		}
		return x
	default:
		return val
	}
}

// RegisterDraftInJianyingRoot copies (if needed) an exported Jianying 6.0.1 draft directory into
// jianyingRootDir, backs up the previous root_meta_info.json, and atomically updates root_meta_info.json
// so the draft appears immediately inside Jianying Pro 6.0.1's draft list.
func RegisterDraftInJianyingRoot(sourceDraftDir, jianyingRootDir string) (string, error) {
	srcClean := strings.TrimSpace(sourceDraftDir)
	rootClean := strings.TrimSpace(jianyingRootDir)
	if srcClean == "" {
		return "", errors.New("源草稿目录不能为空")
	}
	if rootClean == "" {
		rootClean = DiscoverJianyingDraftRoot()
	}
	if rootClean == "" {
		return "", errors.New("未指定且未自动检测到剪映 6.0.1 草稿根目录 (com.lveditor.draft)")
	}

	absSrc, err := filepath.Abs(filepath.Clean(srcClean))
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(filepath.Clean(rootClean))
	if err != nil {
		return "", err
	}
	contentFileName := "draft_content.json"
	if _, err := os.Stat(filepath.Join(absSrc, "draft_content.json")); err != nil {
		if _, err2 := os.Stat(filepath.Join(absSrc, "draft_info.json")); err2 == nil {
			contentFileName = "draft_info.json"
		} else if _, err3 := os.Stat(filepath.Join(absSrc, "draft_meta_info.json")); err3 != nil {
			return "", fmt.Errorf("源草稿目录缺少 draft_content.json / draft_info.json: %s", absSrc)
		}
	}
	srcMeta := loadOrSynthesizeDraftMetaMap(absSrc, contentFileName)
	draftID, _ := srcMeta["draft_id"].(string)
	if strings.TrimSpace(draftID) == "" {
		draftID = "jy6_" + randHex(6)
		srcMeta["draft_id"] = draftID
	}

	if strings.EqualFold(absSrc, absRoot) {
		return "", errors.New("剪映草稿根目录不能与源草稿目录相同")
	}
	if relRootToSrc, rErr := filepath.Rel(absSrc, absRoot); rErr == nil && relRootToSrc != ".." && !strings.HasPrefix(relRootToSrc, ".."+string(filepath.Separator)) {
		return "", errors.New("剪映草稿根目录不能位于源草稿目录内部")
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return "", fmt.Errorf("创建剪映草稿根目录失败: %w", err)
	}

	indexPath := filepath.Join(absRoot, "root_meta_info.json")
	var oldIndexBytes []byte
	var indexDoc map[string]any
	if rawIdx, rErr := os.ReadFile(indexPath); rErr == nil {
		oldIndexBytes = rawIdx
		if uErr := json.Unmarshal(stripUTF8BOM(rawIdx), &indexDoc); uErr != nil || indexDoc == nil {
			return "", fmt.Errorf("现有剪映索引 root_meta_info.json 格式损坏: %w", uErr)
		}
	} else if os.IsNotExist(rErr) {
		indexDoc = map[string]any{
			"all_draft_store": []any{},
			"draft_ids":       0,
			"root_path":       filepath.ToSlash(absRoot),
		}
	} else {
		return "", fmt.Errorf("读取剪映索引失败: %w", rErr)
	}

	storeRaw, ok := indexDoc["all_draft_store"]
	if !ok || storeRaw == nil {
		indexDoc["all_draft_store"] = []any{}
		storeRaw = indexDoc["all_draft_store"]
	}
	storeList, ok := storeRaw.([]any)
	if !ok {
		return "", errors.New("剪映索引 root_meta_info.json 的 all_draft_store 格式不兼容")
	}

	// Determine destination folder: if source is already a direct child of absRoot, register in place;
	// otherwise copy atomically into absRoot/<baseName>.
	inPlace := strings.EqualFold(filepath.Dir(absSrc), absRoot)
	destDir := absSrc
	if !inPlace {
		candidate := filepath.Join(absRoot, filepath.Base(absSrc))
		// Idempotent return if exact same draft_id already registered at destination
		for _, item := range storeList {
			if row, ok := item.(map[string]any); ok {
				rid, _ := row["draft_id"].(string)
				rfold, _ := row["draft_fold_path"].(string)
				if rid == draftID && strings.EqualFold(filepath.ToSlash(filepath.Clean(rfold)), filepath.ToSlash(candidate)) {
					if _, sErr := os.Stat(filepath.Join(candidate, contentFileName)); sErr == nil {
						return candidate, nil
					}
				}
			}
		}
		if _, statErr := os.Stat(candidate); statErr == nil {
			candidate = filepath.Join(absRoot, filepath.Base(absSrc)+"_"+randHex(3))
		}
		stageCopy := filepath.Join(absRoot, ".huahua-reg-stage-"+randHex(6))
		if err := copyDirRecursive(absSrc, stageCopy); err != nil {
			_ = os.RemoveAll(stageCopy)
			return "", fmt.Errorf("复制草稿到剪映目录失败: %w", err)
		}
		if err := os.Rename(stageCopy, candidate); err != nil {
			_ = os.RemoveAll(stageCopy)
			return "", fmt.Errorf("提交草稿目录到剪映失败: %w", err)
		}
		destDir = candidate

		oldSlash := filepath.ToSlash(absSrc)
		newSlash := filepath.ToSlash(destDir)
		for _, jsonName := range []string{"draft_content.json", "draft_info.json", "draft_virtual_store.json"} {
			fp := filepath.Join(destDir, jsonName)
			if raw, rErr := os.ReadFile(fp); rErr == nil {
				var parsed any
				if json.Unmarshal(stripUTF8BOM(raw), &parsed) == nil {
					relocated := relocateJSONValue(parsed, oldSlash, newSlash)
					if outBytes, mErr := json.MarshalIndent(relocated, "", "  "); mErr == nil {
						_ = writeFileAtomicSynced(fp, outBytes)
					}
				}
			}
		}
		if relocatedMeta, ok := relocateJSONValue(srcMeta, oldSlash, newSlash).(map[string]any); ok {
			srcMeta = relocatedMeta
		}
	}

	destSlash := filepath.ToSlash(destDir)
	rootSlash := filepath.ToSlash(absRoot)
	jsonSlash := filepath.ToSlash(filepath.Join(destDir, contentFileName))
	srcMeta["draft_fold_path"] = destSlash
	srcMeta["draft_root_path"] = rootSlash
	srcMeta["draft_json_file"] = jsonSlash
	if _, hasVer := srcMeta["draft_new_version"]; !hasVer {
		srcMeta["draft_new_version"] = "75.0.0"
	}
	if _, hasInv := srcMeta["draft_is_invisible"]; !hasInv {
		srcMeta["draft_is_invisible"] = false
	}

	if updatedMetaBytes, err := json.MarshalIndent(srcMeta, "", "  "); err == nil {
		if err := writeFileAtomicSynced(filepath.Join(destDir, "draft_meta_info.json"), updatedMetaBytes); err != nil {
			return "", fmt.Errorf("更新目标 draft_meta_info.json 失败: %w", err)
		}
	}

	// Backup existing root_meta_info.json before updating
	if len(oldIndexBytes) > 0 {
		backupDir := filepath.Join(absRoot, ".huahua-index-backup")
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return "", fmt.Errorf("创建剪映索引备份目录失败: %w", err)
		}
		backupFile := filepath.Join(backupDir, fmt.Sprintf("root_meta_info_%d_%s.json", time.Now().Unix(), randHex(4)))
		if err := writeFileSynced(backupFile, oldIndexBytes); err != nil {
			return "", fmt.Errorf("备份原 root_meta_info.json 失败: %w", err)
		}
		// Optimistic concurrency guard: verify index did not change while staging
		if currentBytes, rErr := os.ReadFile(indexPath); rErr == nil && !bytes.Equal(currentBytes, oldIndexBytes) {
			return "", fmt.Errorf("剪映索引正在被外部程序修改，已保留草稿文件于 %s，请关闭剪映后重试登记", destDir)
		}
	}

	// Build summary entry for root_meta_info.json (strip bulky draft_materials array)
	summary := make(map[string]any, len(srcMeta))
	for k, v := range srcMeta {
		if k == "draft_materials" {
			continue
		}
		summary[k] = v
	}
	if _, ok := summary["draft_cover"]; !ok {
		summary["draft_cover"] = "draft_cover.jpg"
	}

	// Deduplicate any stale entry with same draft_id or fold path, prepend fresh summary
	filtered := make([]any, 0, len(storeList)+1)
	filtered = append(filtered, summary)
	for _, item := range storeList {
		if row, ok := item.(map[string]any); ok {
			rid, _ := row["draft_id"].(string)
			rfold, _ := row["draft_fold_path"].(string)
			if rid == draftID || strings.EqualFold(filepath.ToSlash(filepath.Clean(rfold)), destSlash) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	indexDoc["all_draft_store"] = filtered
	indexDoc["root_path"] = rootSlash

	// Preserve Jianying's draft_ids schema (supports both []any list and numeric counter)
	switch idsVal := indexDoc["draft_ids"].(type) {
	case []any:
		nextIDs := make([]any, 0, len(idsVal)+1)
		nextIDs = append(nextIDs, draftID)
		for _, v := range idsVal {
			if s, ok := v.(string); ok && s == draftID {
				continue
			}
			nextIDs = append(nextIDs, v)
		}
		indexDoc["draft_ids"] = nextIDs
	case float64:
		indexDoc["draft_ids"] = len(filtered)
	case int:
		indexDoc["draft_ids"] = len(filtered)
	default:
		indexDoc["draft_ids"] = len(filtered)
	}

	outIdxBytes, err := json.MarshalIndent(indexDoc, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeFileAtomicSynced(indexPath, outIdxBytes); err != nil {
		return "", fmt.Errorf("原子写入 root_meta_info.json 失败: %w", err)
	}
	return destDir, nil
}

func loadOrSynthesizeDraftMetaMap(draftDir, contentFileName string) map[string]any {
	var srcMeta map[string]any
	if metaRaw, err := os.ReadFile(filepath.Join(draftDir, "draft_meta_info.json")); err == nil {
		_ = json.Unmarshal(stripUTF8BOM(metaRaw), &srcMeta)
	}
	if srcMeta == nil {
		srcMeta = make(map[string]any)
	}
	nowMicro := time.Now().UnixMicro()
	if fi, err := os.Stat(draftDir); err == nil {
		nowMicro = fi.ModTime().UnixMicro()
	}
	if id, _ := srcMeta["draft_id"].(string); strings.TrimSpace(id) == "" {
		srcMeta["draft_id"] = "jy6_" + randHex(6)
	}
	if name, _ := srcMeta["draft_name"].(string); strings.TrimSpace(name) == "" {
		srcMeta["draft_name"] = filepath.Base(draftDir)
	}
	if _, ok := srcMeta["tm_draft_create"]; !ok {
		srcMeta["tm_draft_create"] = nowMicro
	}
	if _, ok := srcMeta["tm_draft_modified"]; !ok {
		srcMeta["tm_draft_modified"] = nowMicro
	}
	if _, ok := srcMeta["tm_duration"]; !ok {
		// Try reading duration from plain JSON content if available
		if rawC, err := os.ReadFile(filepath.Join(draftDir, contentFileName)); err == nil {
			if doc, dErr := DecodeLosslessJSONObject(rawC); dErr == nil {
				if dur := jsonInt64Value(doc["duration"]); dur > 0 {
					srcMeta["tm_duration"] = dur
				}
			}
		}
		if _, ok2 := srcMeta["tm_duration"]; !ok2 {
			srcMeta["tm_duration"] = int64(0)
		}
	}
	return srcMeta
}

func jsonInt64Value(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

// UpsertDraftInRootMetaInfo registers draftDir in-place inside `<jianyingRootDir>/root_meta_info.json`
// (`all_draft_store`) WITHOUT copying or duplicating the draft folder (ideal for junction-migrated drafts,
// restored drafts, and Open-in-Jianying).
func UpsertDraftInRootMetaInfo(draftDir, jianyingRootDir string) error {
	draftClean := strings.TrimSpace(draftDir)
	if draftClean == "" {
		return errors.New("草稿目录不能为空")
	}
	absDraft, err := filepath.Abs(filepath.Clean(draftClean))
	if err != nil {
		return err
	}
	rootClean := strings.TrimSpace(jianyingRootDir)
	if rootClean == "" {
		rootClean = filepath.Dir(absDraft)
	}
	absRoot, err := filepath.Abs(filepath.Clean(rootClean))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return err
	}

	contentFileName := "draft_content.json"
	if _, err := os.Stat(filepath.Join(absDraft, "draft_content.json")); err != nil {
		if _, err2 := os.Stat(filepath.Join(absDraft, "draft_info.json")); err2 == nil {
			contentFileName = "draft_info.json"
		}
	}
	srcMeta := loadOrSynthesizeDraftMetaMap(absDraft, contentFileName)
	draftID, _ := srcMeta["draft_id"].(string)
	destSlash := filepath.ToSlash(absDraft)
	rootSlash := filepath.ToSlash(absRoot)
	srcMeta["draft_fold_path"] = destSlash
	srcMeta["draft_root_path"] = rootSlash
	srcMeta["draft_json_file"] = filepath.ToSlash(filepath.Join(absDraft, contentFileName))
	srcMeta["tm_draft_modified"] = time.Now().UnixMicro()
	if _, hasVer := srcMeta["draft_new_version"]; !hasVer {
		srcMeta["draft_new_version"] = "75.0.0"
	}
	if _, hasInv := srcMeta["draft_is_invisible"]; !hasInv {
		srcMeta["draft_is_invisible"] = false
	}
	if updatedMetaBytes, mErr := json.MarshalIndent(srcMeta, "", "  "); mErr == nil {
		_ = writeFileAtomicSynced(filepath.Join(absDraft, "draft_meta_info.json"), updatedMetaBytes)
	}

	indexPath := filepath.Join(absRoot, "root_meta_info.json")
	var indexDoc map[string]any
	if rawIdx, rErr := os.ReadFile(indexPath); rErr == nil && len(bytes.TrimSpace(rawIdx)) > 0 {
		_ = json.Unmarshal(stripUTF8BOM(rawIdx), &indexDoc)
	}
	if indexDoc == nil {
		indexDoc = map[string]any{
			"all_draft_store": []any{},
			"draft_ids":       0,
			"root_path":       rootSlash,
		}
	}

	var storeList []any
	if existing, ok := indexDoc["all_draft_store"].([]any); ok {
		storeList = existing
	}

	summary := make(map[string]any, len(srcMeta))
	for k, v := range srcMeta {
		if k == "draft_materials" {
			continue
		}
		summary[k] = v
	}
	if _, ok := summary["draft_cover"]; !ok {
		summary["draft_cover"] = "draft_cover.jpg"
	}

	filtered := make([]any, 0, len(storeList)+1)
	filtered = append(filtered, summary)
	for _, item := range storeList {
		if row, ok := item.(map[string]any); ok {
			rid, _ := row["draft_id"].(string)
			rfold, _ := row["draft_fold_path"].(string)
			if (draftID != "" && rid == draftID) || strings.EqualFold(filepath.ToSlash(filepath.Clean(rfold)), destSlash) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	indexDoc["all_draft_store"] = filtered
	indexDoc["root_path"] = rootSlash

	switch idsVal := indexDoc["draft_ids"].(type) {
	case []any:
		nextIDs := make([]any, 0, len(idsVal)+1)
		nextIDs = append(nextIDs, draftID)
		for _, v := range idsVal {
			if s, ok := v.(string); ok && s == draftID {
				continue
			}
			nextIDs = append(nextIDs, v)
		}
		indexDoc["draft_ids"] = nextIDs
	default:
		indexDoc["draft_ids"] = len(filtered)
	}

	outBytes, err := json.MarshalIndent(indexDoc, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicSynced(indexPath, outBytes)
}

// RemoveDraftFromRootMetaInfo removes any stale entry matching draftDir or draftID from `<jianyingRootDir>/root_meta_info.json`.
func RemoveDraftFromRootMetaInfo(draftDir, draftID, jianyingRootDir string) error {
	rootClean := strings.TrimSpace(jianyingRootDir)
	if rootClean == "" && strings.TrimSpace(draftDir) != "" {
		rootClean = filepath.Dir(filepath.Clean(draftDir))
	}
	if rootClean == "" {
		return nil
	}
	absRoot, err := filepath.Abs(filepath.Clean(rootClean))
	if err != nil {
		return err
	}
	indexPath := filepath.Join(absRoot, "root_meta_info.json")
	rawIdx, err := os.ReadFile(indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var indexDoc map[string]any
	if err := json.Unmarshal(stripUTF8BOM(rawIdx), &indexDoc); err != nil || indexDoc == nil {
		return nil
	}
	storeList, ok := indexDoc["all_draft_store"].([]any)
	if !ok {
		return nil
	}

	var targetSlash, targetBase string
	if strings.TrimSpace(draftDir) != "" {
		if absD, aErr := filepath.Abs(filepath.Clean(draftDir)); aErr == nil {
			targetSlash = filepath.ToSlash(absD)
			targetBase = filepath.Base(absD)
		}
	}

	changed := false
	filtered := make([]any, 0, len(storeList))
	var removedIDs = make(map[string]bool)
	if strings.TrimSpace(draftID) != "" {
		removedIDs[strings.TrimSpace(draftID)] = true
	}

	for _, item := range storeList {
		row, ok := item.(map[string]any)
		if !ok {
			filtered = append(filtered, item)
			continue
		}
		rid, _ := row["draft_id"].(string)
		rfold, _ := row["draft_fold_path"].(string)
		rfoldClean := filepath.ToSlash(filepath.Clean(rfold))
		match := (rid != "" && removedIDs[rid]) ||
			(targetSlash != "" && strings.EqualFold(rfoldClean, targetSlash)) ||
			(targetBase != "" && strings.EqualFold(filepath.ToSlash(filepath.Join(absRoot, targetBase)), rfoldClean))
		if match {
			if rid != "" {
				removedIDs[rid] = true
			}
			changed = true
			continue
		}
		filtered = append(filtered, item)
	}
	if !changed {
		return nil
	}
	indexDoc["all_draft_store"] = filtered
	if idsList, ok := indexDoc["draft_ids"].([]any); ok {
		nextIDs := make([]any, 0, len(idsList))
		for _, v := range idsList {
			if s, ok := v.(string); ok && removedIDs[s] {
				continue
			}
			nextIDs = append(nextIDs, v)
		}
		indexDoc["draft_ids"] = nextIDs
	} else {
		indexDoc["draft_ids"] = len(filtered)
	}
	outBytes, err := json.MarshalIndent(indexDoc, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicSynced(indexPath, outBytes)
}

func parseCustomDraftPathsFromConfigFile(cfgPath string) []string {
	raw, err := os.ReadFile(cfgPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	content := strings.TrimSpace(string(stripUTF8BOM(raw)))
	if content == "" {
		return nil
	}
	var paths []string
	// 1. JSON object config (globalSetting / settings.json)
	var doc map[string]any
	if json.Unmarshal([]byte(content), &doc) == nil && doc != nil {
		var walk func(m map[string]any)
		walk = func(m map[string]any) {
			for k, v := range m {
				kl := strings.ToLower(strings.TrimSpace(k))
				if kl == "current_custom_draft_path" || kl == "custom_draft_path" || kl == "customdraftpath" || kl == "draft_root_path" {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
						paths = append(paths, filepath.FromSlash(strings.TrimSpace(s)))
					}
				} else if sub, ok := v.(map[string]any); ok && sub != nil {
					walk(sub)
				}
			}
		}
		walk(doc)
	}
	// 2. INI / key=value globalSetting lines
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "[") {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:eq]))
		val := strings.Trim(strings.TrimSpace(trimmed[eq+1:]), `"'`)
		if val == "" {
			continue
		}
		if key == "current_custom_draft_path" || key == "custom_draft_path" || key == "customdraftpath" || key == "draft_path" {
			paths = append(paths, filepath.FromSlash(val))
		}
	}
	return paths
}

func dirHasJianyingIndexOrDraft(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "root_meta_info.json")); err == nil {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	checked := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		checked++
		if checked > 40 {
			break
		}
		sub := filepath.Join(dir, e.Name())
		for _, marker := range []string{"draft_content.json", "draft_info.json", "draft_meta_info.json"} {
			if fi, sErr := os.Stat(filepath.Join(sub, marker)); sErr == nil && !fi.IsDir() {
				return true
			}
		}
	}
	return false
}

// DiscoverAllJianyingDraftRoots auto-discovers all configured and existing Jianying Pro / CapCut draft roots
// (including user custom draft paths from globalSetting, standard AppData/Documents paths, and C:\..G:\ drives),
// ordered with populated draft roots (having root_meta_info.json or draft folders) first.
func DiscoverAllJianyingDraftRoots() []string {
	var rawCandidates []string
	if envRoot := strings.TrimSpace(os.Getenv("HUAHUA_JIANYING_DRAFT_ROOT")); envRoot != "" {
		for _, part := range strings.Split(envRoot, string(os.PathListSeparator)) {
			if strings.TrimSpace(part) != "" {
				rawCandidates = append(rawCandidates, strings.TrimSpace(part))
			}
		}
	}

	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	home, _ := os.UserHomeDir()

	// Parse Jianying Pro & CapCut globalSetting config files for custom draft directories
	var cfgFiles []string
	if localApp != "" {
		for _, appName := range []string{"JianyingPro", "CapCut"} {
			cfgDir := filepath.Join(localApp, appName, "User Data", "Config")
			cfgFiles = append(cfgFiles,
				filepath.Join(cfgDir, "globalSetting"),
				filepath.Join(cfgDir, "globalSetting.json"),
				filepath.Join(cfgDir, "global_setting.json"),
				filepath.Join(cfgDir, "settings.json"),
			)
			if entries, err := os.ReadDir(cfgDir); err == nil {
				for _, e := range entries {
					if !e.IsDir() && (strings.Contains(strings.ToLower(e.Name()), "setting") || strings.HasSuffix(strings.ToLower(e.Name()), ".ini") || strings.HasSuffix(strings.ToLower(e.Name()), ".json")) {
						cfgFiles = append(cfgFiles, filepath.Join(cfgDir, e.Name()))
					}
				}
			}
		}
	}
	if appData != "" {
		for _, appName := range []string{"JianyingPro", "CapCut"} {
			cfgFiles = append(cfgFiles,
				filepath.Join(appData, appName, "globalSetting"),
				filepath.Join(appData, appName, "Config", "globalSetting"),
				filepath.Join(appData, appName, "User Data", "Config", "globalSetting"),
			)
		}
	}
	for _, cf := range cfgFiles {
		rawCandidates = append(rawCandidates, parseCustomDraftPathsFromConfigFile(cf)...)
	}

	// Standard Jianying Pro & CapCut directories
	if localApp != "" {
		rawCandidates = append(rawCandidates,
			filepath.Join(localApp, "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
			filepath.Join(localApp, "JianyingPro Drafts"),
			filepath.Join(localApp, "CapCut", "User Data", "Projects", "com.lveditor.draft"),
			filepath.Join(localApp, "CapCut Drafts"),
		)
	}
	if home != "" {
		rawCandidates = append(rawCandidates,
			filepath.Join(home, "AppData", "Local", "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
			filepath.Join(home, "Documents", "JianyingPro Drafts"),
			filepath.Join(home, "AppData", "Local", "CapCut", "User Data", "Projects", "com.lveditor.draft"),
			filepath.Join(home, "Documents", "CapCut Drafts"),
		)
	}
	if runtime.GOOS == "windows" {
		for _, drive := range []string{`C:\`, `D:\`, `E:\`, `F:\`, `G:\`} {
			if fi, err := os.Stat(drive); err != nil || !fi.IsDir() {
				continue
			}
			for _, folder := range []string{
				"JianyingPro Drafts",
				"剪映草稿",
				"JianyingDrafts",
				"CapCut Drafts",
				"花花迁移草稿",
				"HuahuaMigratedDrafts",
			} {
				rawCandidates = append(rawCandidates, filepath.Join(drive, folder))
			}
		}
	}

	seen := make(map[string]bool)
	var populated []string
	var fallbackDirs []string
	for _, c := range rawCandidates {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		cleaned := filepath.Clean(trimmed)
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		fi, err := os.Stat(cleaned)
		if err != nil || !fi.IsDir() {
			continue
		}
		seen[key] = true
		if dirHasJianyingIndexOrDraft(cleaned) {
			populated = append(populated, cleaned)
		} else {
			fallbackDirs = append(fallbackDirs, cleaned)
		}
	}
	return append(populated, fallbackDirs...)
}

// DiscoverJianyingDraftRoot auto-detects the primary local Jianying Pro / CapCut draft directory.
func DiscoverJianyingDraftRoot() string {
	roots := DiscoverAllJianyingDraftRoots()
	if len(roots) > 0 {
		return roots[0]
	}
	return ""
}

// DiscoverJianyingProExe auto-detects the installed JianyingPro.exe binary on Windows (or HUAHUA_JIANYING_EXE override).
func DiscoverJianyingProExe() string {
	if envExe := strings.TrimSpace(os.Getenv("HUAHUA_JIANYING_EXE")); envExe != "" {
		if info, err := os.Stat(envExe); err == nil && !info.IsDir() {
			return filepath.Clean(envExe)
		}
	}
	if runtime.GOOS != "windows" {
		return ""
	}
	var candidates []string
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "JianyingPro", "Apps", "JianyingPro.exe"),
			filepath.Join(localApp, "JianyingPro", "JianyingPro.exe"),
		)
		appsDir := filepath.Join(localApp, "JianyingPro", "Apps")
		if entries, err := os.ReadDir(appsDir); err == nil {
			var subNames []string
			for _, e := range entries {
				if e.IsDir() {
					subNames = append(subNames, e.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(subNames)))
			for _, sub := range subNames {
				candidates = append(candidates, filepath.Join(appsDir, sub, "JianyingPro.exe"))
			}
		}
		candidates = append(candidates,
			filepath.Join(localApp, "CapCut", "Apps", "CapCut.exe"),
			filepath.Join(localApp, "CapCut", "CapCut.exe"),
		)
	}
	if progFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); progFiles != "" {
		candidates = append(candidates, filepath.Join(progFiles, "JianyingPro", "JianyingPro.exe"))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return filepath.Clean(c)
		}
	}
	return ""
}

// LaunchJianyingPro launches the installed Jianying Pro 6.0.1 executable in the background.
func LaunchJianyingPro() (string, error) {
	exe := DiscoverJianyingProExe()
	if exe == "" {
		return "", errors.New("未在本机检测到剪映专业版 (JianyingPro.exe)")
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return exe, fmt.Errorf("拉起剪映专业版失败: %w", err)
	}
	return exe, nil
}

func writeFileAtomicSynced(path string, data []byte) error {
	tmp := path + ".tmp-" + randHex(6)
	if err := writeFileSynced(tmp, data); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// On Windows if target exists and Rename fails transiently, remove backup or retry cleanly
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

func defaultNonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return fallback
}
