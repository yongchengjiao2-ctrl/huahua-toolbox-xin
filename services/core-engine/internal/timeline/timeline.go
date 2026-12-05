package timeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"unicode"
)

var (
	ErrInvalidRatio      = errors.New("不支持的画幅比例，仅支持 9:16、16:9、4:5、1:1、3:4、4:3、21:9、custom")
	ErrDialogueProtected = errors.New("对白气口保护拦截")
	ErrInvalidClipBounds = errors.New("片段时间边界无效：起点不能小于0且时长必须大于0")
	ErrTrackOverlap      = errors.New("同轨道片段时间区间冲突重叠")
	ErrInvalidSpeed      = errors.New("倍速参数无效，仅支持 0.25x ~ 8.0x")
)

const (
	MinCanvasDimension = 240
	MaxCanvasDimension = 7680
)

type OverlapPolicy string

const (
	OverlapReject    OverlapPolicy = "reject"
	OverlapRipple    OverlapPolicy = "ripple"
	OverlapOverwrite OverlapPolicy = "overwrite"
)

// SupportedRatios defines all first-class free aspect ratios in Huahua 6.0 (M27).
var SupportedRatios = []string{"9:16", "16:9", "4:5", "1:1", "3:4", "4:3", "21:9", "custom"}

// ValidateRatio checks whether the aspect ratio is supported.
func ValidateRatio(ratio string) error {
	switch strings.ToLower(strings.TrimSpace(ratio)) {
	case "9:16", "16:9", "4:5", "1:1", "3:4", "4:3", "21:9", "custom":
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidRatio, ratio)
	}
}

// ResolveCanvasDimensions returns exact even-pixel export dimensions for 1080p HD or 2K QHD across all standard ratios.
func ResolveCanvasDimensions(ratio string, quality2K bool) (int, int, error) {
	if err := ValidateRatio(ratio); err != nil {
		return 0, 0, err
	}
	switch strings.ToLower(strings.TrimSpace(ratio)) {
	case "9:16":
		if quality2K {
			return 1440, 2560, nil
		}
		return 1080, 1920, nil
	case "16:9":
		if quality2K {
			return 2560, 1440, nil
		}
		return 1920, 1080, nil
	case "4:5":
		if quality2K {
			return 1440, 1800, nil
		}
		return 1080, 1350, nil
	case "1:1":
		if quality2K {
			return 1440, 1440, nil
		}
		return 1080, 1080, nil
	case "3:4":
		if quality2K {
			return 1440, 1920, nil
		}
		return 1080, 1440, nil
	case "4:3":
		if quality2K {
			return 1920, 1440, nil
		}
		return 1440, 1080, nil
	case "21:9":
		if quality2K {
			return 3440, 1440, nil
		}
		return 2560, 1080, nil
	case "custom":
		if quality2K {
			return 1440, 2560, nil
		}
		return 1080, 1920, nil
	default:
		return 1080, 1920, nil
	}
}

func normalizeEvenCanvasDim(v int) int {
	if v < MinCanvasDimension {
		v = MinCanvasDimension
	}
	if v > MaxCanvasDimension {
		v = MaxCanvasDimension
	}
	if v%2 != 0 {
		if v < MaxCanvasDimension {
			v++
		} else {
			v--
		}
	}
	return v
}

// ResolveCustomCanvasDimensions resolves any supported aspect ratio ("9:16", "16:9", "4:5", "1:1",
// "3:4", "4:3", "21:9", "custom") and optional custom pixel dimensions (clamped to even integers
// in [240, 7680]) into exact canvas width, height, and normalized ratio string.
func ResolveCustomCanvasDimensions(aspectRatio string, customWidth, customHeight int) (width, height int, normalizedRatio string) {
	ratio := strings.ToLower(strings.TrimSpace(aspectRatio))
	hasCustomDims := customWidth > 0 && customHeight > 0

	if ratio == "custom" {
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "custom"
		}
		return 1080, 1920, "custom"
	}

	if ratio == "" && hasCustomDims {
		return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "custom"
	}

	switch ratio {
	case "9:16":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "9:16"
		}
		return 1080, 1920, "9:16"
	case "16:9":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "16:9"
		}
		return 1920, 1080, "16:9"
	case "4:5":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "4:5"
		}
		return 1080, 1350, "4:5"
	case "1:1":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "1:1"
		}
		return 1080, 1080, "1:1"
	case "3:4":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "3:4"
		}
		return 1080, 1440, "3:4"
	case "4:3":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "4:3"
		}
		return 1440, 1080, "4:3"
	case "21:9":
		if hasCustomDims {
			return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "21:9"
		}
		return 2560, 1080, "21:9"
	}

	if hasCustomDims {
		return normalizeEvenCanvasDim(customWidth), normalizeEvenCanvasDim(customHeight), "custom"
	}

	// Support arbitrary "W:H" ratio expressions (e.g. "16:10", "2:1") gracefully
	if strings.Contains(ratio, ":") {
		parts := strings.SplitN(ratio, ":", 2)
		var rw, rh int
		if _, err1 := fmt.Sscanf(strings.TrimSpace(parts[0]), "%d", &rw); err1 == nil && rw > 0 {
			if _, err2 := fmt.Sscanf(strings.TrimSpace(parts[1]), "%d", &rh); err2 == nil && rh > 0 {
				var w, h int
				if rw >= rh {
					h = 1080
					w = int(math.Round(1080.0 * float64(rw) / float64(rh)))
				} else {
					w = 1080
					h = int(math.Round(1080.0 * float64(rh) / float64(rw)))
				}
				return normalizeEvenCanvasDim(w), normalizeEvenCanvasDim(h), fmt.Sprintf("%d:%d", rw, rh)
			}
		}
	}

	return 1080, 1920, "9:16"
}

// ============================================================================
// M27: Free Subtitle Line Styling & Independent Dual-Line Height Config
// ============================================================================

// SubtitleLineStyle defines independent typography, color, outline, background, and normalized
// screen positioning for a single subtitle line (Line 1 primary vs Line 2 secondary).
type SubtitleLineStyle struct {
	FontFamily      string  `json:"fontFamily"`
	FontSize        float64 `json:"fontSize"`
	LineHeight      float64 `json:"lineHeight"`
	PosX            float64 `json:"posX"`
	PosY            float64 `json:"posY"`
	Bold            bool    `json:"bold"`
	Italic          bool    `json:"italic"`
	TextColor       string  `json:"textColor"`
	StrokeColor     string  `json:"strokeColor"`
	StrokeWidth     float64 `json:"strokeWidth"`
	BackgroundColor string  `json:"backgroundColor"`
	BackgroundAlpha float64 `json:"backgroundAlpha"`
	LetterSpacing   float64 `json:"letterSpacing"`

	posYExplicit        bool
	strokeWidthExplicit bool
	boldExplicit        bool
}

// UnmarshalJSON tracks whether zero-valued fields like posY=0.0, strokeWidth=0, or bold=false
// were explicitly provided in JSON versus omitted.
func (s *SubtitleLineStyle) UnmarshalJSON(data []byte) error {
	type alias SubtitleLineStyle
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var aux alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = SubtitleLineStyle(aux)
	for k := range raw {
		switch strings.ToLower(k) {
		case "posy":
			s.posYExplicit = true
		case "strokewidth":
			s.strokeWidthExplicit = true
		case "bold":
			s.boldExplicit = true
		}
	}
	return nil
}

// IsZero reports whether no style fields have been populated.
func (s SubtitleLineStyle) IsZero() bool {
	return strings.TrimSpace(s.FontFamily) == "" &&
		s.FontSize == 0 &&
		s.LineHeight == 0 &&
		s.PosX == 0 &&
		s.PosY == 0 &&
		!s.posYExplicit &&
		!s.Bold &&
		!s.boldExplicit &&
		!s.Italic &&
		strings.TrimSpace(s.TextColor) == "" &&
		strings.TrimSpace(s.StrokeColor) == "" &&
		s.StrokeWidth == 0 &&
		!s.strokeWidthExplicit &&
		strings.TrimSpace(s.BackgroundColor) == "" &&
		s.BackgroundAlpha == 0 &&
		s.LetterSpacing == 0
}

// SubtitleStyleConfig holds free canvas aspect ratio / resolution settings together with
// independent Line 1 (primary) and Line 2 (secondary) subtitle styles and vertical heights.
type SubtitleStyleConfig struct {
	AspectRatio  string            `json:"aspectRatio"`
	CanvasWidth  int               `json:"canvasWidth"`
	CanvasHeight int               `json:"canvasHeight"`
	Line1        SubtitleLineStyle `json:"line1"`
	Line2        SubtitleLineStyle `json:"line2"`
}

// DefaultSubtitleLine1Style returns the default style for Line 1 (primary subtitle, e.g. main Chinese line).
// PosY (-0.58) and FontSize (13.0) are intentionally distinct from Line 2 (-0.76, 9.5).
func DefaultSubtitleLine1Style() SubtitleLineStyle {
	return SubtitleLineStyle{
		FontFamily:      "思源黑体",
		FontSize:        13.0,
		LineHeight:      1.2,
		PosX:            0.0,
		PosY:            -0.58,
		Bold:            true,
		Italic:          false,
		TextColor:       "#FFFFFF",
		StrokeColor:     "#000000",
		StrokeWidth:     1.5,
		BackgroundColor: "#000000",
		BackgroundAlpha: 0.0,
		LetterSpacing:   0.0,
	}
}

// DefaultSubtitleLine2Style returns the default style for Line 2 (secondary subtitle, e.g. English or 2nd line).
// PosY (-0.76) and FontSize (9.5) are intentionally distinct from Line 1 (-0.58, 13.0).
func DefaultSubtitleLine2Style() SubtitleLineStyle {
	return SubtitleLineStyle{
		FontFamily:      "Arial",
		FontSize:        9.5,
		LineHeight:      1.2,
		PosX:            0.0,
		PosY:            -0.76,
		Bold:            false,
		Italic:          false,
		TextColor:       "#FFE45E",
		StrokeColor:     "#000000",
		StrokeWidth:     1.2,
		BackgroundColor: "#000000",
		BackgroundAlpha: 0.0,
		LetterSpacing:   0.0,
	}
}

// DefaultSubtitleStyleConfig returns the default free-canvas dual-line subtitle configuration.
func DefaultSubtitleStyleConfig() SubtitleStyleConfig {
	return SubtitleStyleConfig{
		AspectRatio:  "9:16",
		CanvasWidth:  1080,
		CanvasHeight: 1920,
		Line1:        DefaultSubtitleLine1Style(),
		Line2:        DefaultSubtitleLine2Style(),
	}
}

// NormalizeHexColor validates and normalizes a CSS hex color ("#RGB" or "#RRGGBB") to uppercase "#RRGGBB".
func NormalizeHexColor(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	if !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	hexPart := s[1:]
	if len(hexPart) == 3 {
		hexPart = string([]byte{hexPart[0], hexPart[0], hexPart[1], hexPart[1], hexPart[2], hexPart[2]})
	}
	if len(hexPart) != 6 {
		return fallback
	}
	for i := 0; i < 6; i++ {
		c := hexPart[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return fallback
		}
	}
	return "#" + strings.ToUpper(hexPart)
}

func clampFloat(v, minV, maxV float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// NormalizeSubtitleLineStyle merges a user-provided SubtitleLineStyle with fallback defaults while
// preserving every explicitly configured typography, color, and position value.
func NormalizeSubtitleLineStyle(in SubtitleLineStyle, def SubtitleLineStyle) SubtitleLineStyle {
	if in.IsZero() {
		out := def
		out.posYExplicit = true
		return out
	}
	out := in
	out.FontFamily = strings.TrimSpace(out.FontFamily)
	if out.FontFamily == "" {
		out.FontFamily = def.FontFamily
	}
	if out.FontSize <= 0 || math.IsNaN(out.FontSize) || math.IsInf(out.FontSize, 0) {
		out.FontSize = def.FontSize
	} else {
		out.FontSize = math.Round(clampFloat(out.FontSize, 1.0, 200.0)*100) / 100
	}
	if out.LineHeight <= 0 || math.IsNaN(out.LineHeight) || math.IsInf(out.LineHeight, 0) {
		out.LineHeight = def.LineHeight
		if out.LineHeight <= 0 {
			out.LineHeight = 1.2
		}
	} else {
		out.LineHeight = math.Round(clampFloat(out.LineHeight, 0.5, 5.0)*100) / 100
	}
	out.PosX = math.Round(clampFloat(out.PosX, -1.0, 1.0)*10000) / 10000
	if out.PosY == 0 && !out.posYExplicit {
		out.PosY = def.PosY
	} else {
		out.PosY = math.Round(clampFloat(out.PosY, -1.0, 1.0)*10000) / 10000
	}
	out.posYExplicit = true
	out.TextColor = NormalizeHexColor(out.TextColor, def.TextColor)
	rawStrokeColor := strings.TrimSpace(out.StrokeColor)
	out.StrokeColor = NormalizeHexColor(rawStrokeColor, def.StrokeColor)
	if out.StrokeWidth < 0 || math.IsNaN(out.StrokeWidth) || math.IsInf(out.StrokeWidth, 0) {
		out.StrokeWidth = 0
	} else if out.StrokeWidth == 0 && !out.strokeWidthExplicit && rawStrokeColor == "" {
		out.StrokeWidth = def.StrokeWidth
	} else {
		out.StrokeWidth = math.Round(clampFloat(out.StrokeWidth, 0.0, 20.0)*100) / 100
	}
	out.BackgroundAlpha = math.Round(clampFloat(out.BackgroundAlpha, 0.0, 1.0)*1000) / 1000
	out.BackgroundColor = NormalizeHexColor(out.BackgroundColor, def.BackgroundColor)
	out.LetterSpacing = math.Round(clampFloat(out.LetterSpacing, -10.0, 50.0)*100) / 100
	return out
}

// NormalizeSubtitleStyleConfig resolves canvas dimensions and normalizes Line 1 & Line 2 independently.
func NormalizeSubtitleStyleConfig(cfg *SubtitleStyleConfig, fallbackRatio string, fallbackWidth, fallbackHeight int) SubtitleStyleConfig {
	ratio := strings.TrimSpace(fallbackRatio)
	cw, ch := fallbackWidth, fallbackHeight
	var inL1, inL2 SubtitleLineStyle
	if cfg != nil {
		if strings.TrimSpace(cfg.AspectRatio) != "" {
			ratio = strings.TrimSpace(cfg.AspectRatio)
		}
		if cfg.CanvasWidth > 0 && cfg.CanvasHeight > 0 {
			cw = cfg.CanvasWidth
			ch = cfg.CanvasHeight
		}
		inL1 = cfg.Line1
		inL2 = cfg.Line2
	}
	w, h, normRatio := ResolveCustomCanvasDimensions(ratio, cw, ch)
	l1 := NormalizeSubtitleLineStyle(inL1, DefaultSubtitleLine1Style())
	defL2 := DefaultSubtitleLine2Style()
	// If user customized Line1.PosY right onto default Line2.PosY while leaving Line2.PosY unset,
	// shift default Line2.PosY cleanly so the two lines never accidentally collapse onto the same height.
	if inL2.PosY == 0 && !inL2.posYExplicit && math.Abs(l1.PosY-defL2.PosY) < 0.02 {
		if l1.PosY-0.16 >= -0.95 {
			defL2.PosY = math.Round((l1.PosY-0.16)*10000) / 10000
		} else {
			defL2.PosY = math.Round((l1.PosY+0.16)*10000) / 10000
		}
	}
	l2 := NormalizeSubtitleLineStyle(inL2, defL2)
	return SubtitleStyleConfig{
		AspectRatio:  normRatio,
		CanvasWidth:  w,
		CanvasHeight: h,
		Line1:        l1,
		Line2:        l2,
	}
}

// CloneSubtitleLineStylePtr returns a deep copy of a SubtitleLineStyle pointer.
func CloneSubtitleLineStylePtr(src *SubtitleLineStyle) *SubtitleLineStyle {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

// CloneSubtitleStyleConfigPtr returns a deep copy of a SubtitleStyleConfig pointer.
func CloneSubtitleStyleConfigPtr(src *SubtitleStyleConfig) *SubtitleStyleConfig {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

// SplitDualSubtitleLines splits a single subtitle text into (line1, line2) on explicit newline breaks.
// Single-line text returns (text, ""); multi-line text returns (firstLine, remainingLines).
func SplitDualSubtitleLines(text string) (line1 string, line2 string) {
	cleaned := strings.ReplaceAll(text, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	rawLines := strings.Split(cleaned, "\n")
	nonEmpty := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			nonEmpty = append(nonEmpty, t)
		}
	}
	if len(nonEmpty) == 0 {
		return "", ""
	}
	if len(nonEmpty) == 1 {
		return nonEmpty[0], ""
	}
	return nonEmpty[0], strings.Join(nonEmpty[1:], "\n")
}

// RationalTime eliminates floating-point accumulation bugs (e.g., 0.1+0.2 != 0.3 or 23.976fps = 24000/1001 drift)
// that caused audio/caption desynchronization in legacy editing pipelines.
// Value / Rate represents exact mathematical seconds.
type RationalTime struct {
	Value int64 `json:"value"`
	Rate  int64 `json:"rate"`
}

func NewRational(frames, fps int64) (RationalTime, error) {
	if fps <= 0 {
		return RationalTime{}, errors.New("frame rate must be positive")
	}
	return RationalTime{Value: frames, Rate: fps}, nil
}

// NewFrameTime constructs an exact RationalTime for fractional NTSC or integer frame rates.
// For example, 1 frame at 23.976fps (fpsNum=24000, fpsDen=1001) -> RationalTime{Value: 1001, Rate: 24000}.
func NewFrameTime(frames, fpsNum, fpsDen int64) (RationalTime, error) {
	if fpsNum <= 0 || fpsDen <= 0 {
		return RationalTime{}, errors.New("fps numerator and denominator must be positive")
	}
	g := gcdInt64(fpsNum, fpsDen)
	num := fpsNum / g
	den := fpsDen / g
	return RationalTime{Value: frames * den, Rate: num}, nil
}

// ParseFPSString parses strings like "30", "24", "25", "23.976", "24000/1001", "29.97", "30000/1001", "59.94", "60".
func ParseFPSString(raw string) (int64, int64, error) {
	s := strings.TrimSpace(raw)
	switch s {
	case "", "30", "30/1":
		return 30, 1, nil
	case "24", "24/1":
		return 24, 1, nil
	case "25", "25/1":
		return 25, 1, nil
	case "50", "50/1":
		return 50, 1, nil
	case "60", "60/1":
		return 60, 1, nil
	case "23.976", "23.98", "24000/1001":
		return 24000, 1001, nil
	case "29.97", "30000/1001":
		return 30000, 1001, nil
	case "59.94", "60000/1001":
		return 60000, 1001, nil
	}
	if strings.Contains(s, "/") {
		parts := strings.SplitN(s, "/", 2)
		var n, d int64
		if _, err := fmt.Sscanf(strings.TrimSpace(parts[0]), "%d", &n); err == nil {
			if _, err2 := fmt.Sscanf(strings.TrimSpace(parts[1]), "%d", &d); err2 == nil && n > 0 && d > 0 {
				g := gcdInt64(n, d)
				return n / g, d / g, nil
			}
		}
	}
	var iv int64
	if _, err := fmt.Sscanf(s, "%d", &iv); err == nil && iv > 0 && iv <= 240 {
		return iv, 1, nil
	}
	return 0, 0, fmt.Errorf("不支持的帧率格式: %s", raw)
}

func gcdInt64(a, b int64) int64 {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	if a == 0 {
		return 1
	}
	return a
}

func (t RationalTime) Normalized() RationalTime {
	if t.Rate <= 0 {
		return RationalTime{Value: 0, Rate: 1}
	}
	if t.Value == 0 {
		return RationalTime{Value: 0, Rate: t.Rate}
	}
	g := gcdInt64(t.Value, t.Rate)
	return RationalTime{Value: t.Value / g, Rate: t.Rate / g}
}

func (t RationalTime) Rescale(targetRate int64) RationalTime {
	if targetRate <= 0 {
		return RationalTime{Value: 0, Rate: 1}
	}
	if t.Rate <= 0 {
		return RationalTime{Value: 0, Rate: targetRate}
	}
	if t.Rate == targetRate {
		return RationalTime{Value: t.Value, Rate: targetRate}
	}
	// Overflow-safe nearest-integer rescale without float64 precision loss
	vBig := new(big.Int).Mul(big.NewInt(t.Value), big.NewInt(targetRate))
	half := big.NewInt(t.Rate / 2)
	if t.Value >= 0 {
		vBig.Add(vBig, half)
	} else {
		vBig.Sub(vBig, half)
	}
	vBig.Quo(vBig, big.NewInt(t.Rate))
	return RationalTime{Value: vBig.Int64(), Rate: targetRate}
}

// Add performs exact rational addition without float64 drift.
// When both times share the same Rate, that Rate is preserved verbatim; when rates differ (e.g. 24000 vs 30),
// exact LCM rational arithmetic is used so zero sub-frame drift ever occurs.
func (t RationalTime) Add(other RationalTime) RationalTime {
	if t.Rate <= 0 {
		return other
	}
	if other.Rate <= 0 {
		return t
	}
	if t.Rate == other.Rate {
		return RationalTime{Value: t.Value + other.Value, Rate: t.Rate}
	}
	g := gcdInt64(t.Rate, other.Rate)
	r1 := t.Rate / g
	r2 := other.Rate / g
	// Check if lcm fits comfortably within int64 (<= 1e12)
	if r1 <= 1_000_000_000_000/other.Rate {
		lcm := r1 * other.Rate
		v := t.Value*r2 + other.Value*r1
		return RationalTime{Value: v, Rate: lcm}
	}
	res := new(big.Rat).Add(new(big.Rat).SetFrac64(t.Value, t.Rate), new(big.Rat).SetFrac64(other.Value, other.Rate))
	if res.Num().IsInt64() && res.Denom().IsInt64() {
		return RationalTime{Value: res.Num().Int64(), Rate: res.Denom().Int64()}
	}
	// Fallback rescale to 3,000,000 (exact LCM of 24, 25, 30, 60, 24000, 30000, 60000, 1000000)
	return t.Rescale(3_000_000).Add(other.Rescale(3_000_000))
}

// Sub performs exact rational subtraction without float64 drift.
func (t RationalTime) Sub(other RationalTime) RationalTime {
	return t.Add(RationalTime{Value: -other.Value, Rate: other.Rate})
}

// Compare compares two RationalTimes accurately (-1 if t < other, 0 if equal, +1 if t > other).
func (t RationalTime) Compare(other RationalTime) int {
	rA := t.Rate
	if rA <= 0 {
		rA = 1
	}
	rB := other.Rate
	if rB <= 0 {
		rB = 1
	}
	if rA == rB {
		switch {
		case t.Value < other.Value:
			return -1
		case t.Value > other.Value:
			return 1
		default:
			return 0
		}
	}
	lhs := new(big.Int).Mul(big.NewInt(t.Value), big.NewInt(rB))
	rhs := new(big.Int).Mul(big.NewInt(other.Value), big.NewInt(rA))
	return lhs.Cmp(rhs)
}

// ToJianyingMicroseconds converts exact rational time to Jianying 6.0.1 draft integer microseconds (1s = 1,000,000us)
// using nearest-integer rounding on the exact accumulated rational fraction (0 cumulative drift!).
func (t RationalTime) ToJianyingMicroseconds() int64 {
	if t.Rate <= 0 || t.Value == 0 {
		return 0
	}
	return t.Rescale(1_000_000).Value
}

func (t RationalTime) ToMilliseconds() int64 {
	if t.Rate <= 0 || t.Value == 0 {
		return 0
	}
	return t.Rescale(1_000).Value
}

func (t RationalTime) SecondsFloat() float64 {
	if t.Rate <= 0 {
		return 0
	}
	return float64(t.Value) / float64(t.Rate)
}

type TrackKind string

const (
	TrackVideo     TrackKind = "video"
	TrackVoice     TrackKind = "voice"
	TrackBGM       TrackKind = "bgm"
	TrackSFX       TrackKind = "sfx"
	TrackCaption   TrackKind = "caption"
	TrackCaptionEn TrackKind = "caption_en"
)

func IsValidTrackKind(t TrackKind) bool {
	switch t {
	case TrackVideo, TrackVoice, TrackBGM, TrackSFX, TrackCaption, TrackCaptionEn:
		return true
	default:
		return false
	}
}

func isCaptionTrack(t TrackKind) bool {
	return t == TrackCaption || t == TrackCaptionEn
}

// Clip models a clip on any track with explicit LinkGroupID so trimming/splitting/moving/deleting a video clip
// deterministically updates its linked voice & caption companions unless explicitly unlinked by the user!
type Clip struct {
	ID                   string       `json:"id"`
	AssetID              string       `json:"assetId"`
	Name                 string       `json:"name"`
	Track                TrackKind    `json:"track"`
	LinkGroupID          string       `json:"linkGroupId,omitempty"`
	PrevLinkGroupID      string       `json:"prevLinkGroupId,omitempty"`
	Unlinked             bool         `json:"unlinked,omitempty"`
	TimelineIn           RationalTime `json:"timelineIn"`
	SourceIn             RationalTime `json:"sourceIn"`
	Duration             RationalTime `json:"duration"`
	Text                 string             `json:"text,omitempty"`
	TextEn               string             `json:"textEn,omitempty"`
	TextStyle            *SubtitleLineStyle `json:"textStyle,omitempty"`
	TextStyleL2          *SubtitleLineStyle `json:"textStyleL2,omitempty"`
	ShotSize             string             `json:"shotSize,omitempty"`
	GainDB               float64      `json:"gainDb,omitempty"`
	Speed                float64      `json:"speed,omitempty"`
	Transition           string       `json:"transition,omitempty"`
	TransitionDurationMs int64        `json:"transitionDurationMs,omitempty"`
}

func (c Clip) EffectiveSpeed() float64 {
	if c.Speed <= 0 {
		return 1.0
	}
	return c.Speed
}

func (c Clip) TimelineOut() RationalTime {
	return c.TimelineIn.Add(c.Duration)
}

type ShotReviewMark struct {
	ID       string       `json:"id"`
	At       RationalTime `json:"at"`
	Kind     string       `json:"kind"`               // continuity | duplicate | visual | cut
	Decision string       `json:"decision,omitempty"` // resolved | cut | keep | ""
	Evidence string       `json:"evidence,omitempty"`
	Text     string       `json:"text"`
}

type DuplicateDecisionRecord struct {
	ID               string       `json:"id"`
	At               RationalTime `json:"at"`
	KeptClipID       string       `json:"keptClipId"`
	KeptAssetID      string       `json:"keptAssetId"`
	KeptName         string       `json:"keptName"`
	DiscardedClipID  string       `json:"discardedClipId"`
	DiscardedAssetID string       `json:"discardedAssetId"`
	DiscardedName    string       `json:"discardedName"`
	Evidence         string       `json:"evidence"`
}

type timelineSnapshot struct {
	Name                    string
	Ratio                   string
	AspectRatio             string
	CanvasWidth             int
	CanvasHeight            int
	SubtitleStyle           *SubtitleStyleConfig
	Language                string
	BaseRate                int64
	FPSNum                  int64
	FPSDen                  int64
	Quality2K               bool
	ProtectDialogue         bool
	DialogueThresholdMs     int64
	FramingZoom             int
	VoiceGainDB             float64
	CaptionSize             string
	StripPunctuation        bool
	SeparateBilingualTracks bool
	GlobalSpeed             float64
	Clips                   []Clip
	ShotReviews             []ShotReviewMark
	DuplicateRecords        []DuplicateDecisionRecord
}

// Project is a convenient alias for CanonicalTimeline for external timeline/project integrations.
type Project = CanonicalTimeline

type CanonicalTimeline struct {
	ID                      string                    `json:"id"`
	Name                    string                    `json:"name"`
	Ratio                   string                    `json:"ratio"`                 // 9:16 | 16:9 | 4:5 | 1:1 | 3:4 | 4:3 | 21:9 | custom
	AspectRatio             string                    `json:"aspectRatio,omitempty"` // optional alias synced with Ratio / custom canvas
	CanvasWidth             int                       `json:"canvasWidth,omitempty"`
	CanvasHeight            int                       `json:"canvasHeight,omitempty"`
	SubtitleStyle           *SubtitleStyleConfig      `json:"subtitleStyle,omitempty"`
	Language                string                    `json:"language"` // zh | en | both
	BaseRate                int64                     `json:"baseRate"`
	FPSNum                  int64                     `json:"fpsNum"`
	FPSDen                  int64                     `json:"fpsDen"`
	Quality2K               bool                      `json:"quality2k"`
	ProtectDialogue         bool                      `json:"protectDialogue"`
	DialogueThresholdMs     int64                     `json:"dialogueThresholdMs"`
	FramingZoom             int                       `json:"framingZoom"`
	VoiceGainDB             float64                   `json:"voiceGainDb"`
	CaptionSize             string                    `json:"captionSize"`
	StripPunctuation        bool                      `json:"stripPunctuation"`
	SeparateBilingualTracks bool                      `json:"separateBilingualTracks,omitempty"`
	GlobalSpeed             float64                   `json:"globalSpeed,omitempty"`
	Revision                int64                     `json:"revision"`
	Clips                   []Clip                    `json:"clips"`
	ShotReviews             []ShotReviewMark          `json:"shotReviews,omitempty"`
	DuplicateRecords        []DuplicateDecisionRecord `json:"duplicateRecords,omitempty"`
	CanUndoFlag             bool                      `json:"canUndo"`
	CanRedoFlag             bool                      `json:"canRedo"`
	UndoDepthCount          int                       `json:"undoDepth"`
	RedoDepthCount          int                       `json:"redoDepth"`

	undoStack []timelineSnapshot
	redoStack []timelineSnapshot
}

func NewTimeline(id, name, ratio string, fps int64) *CanonicalTimeline {
	if fps <= 0 {
		fps = 30
	}
	if ratio == "" {
		ratio = "9:16"
	}
	tl, err := NewTimelineWithRationalFPS(id, name, ratio, fps, 1)
	if err != nil {
		// Fallback to 9:16 if caller passed an empty/legacy test string
		tl, _ = NewTimelineWithRationalFPS(id, name, "9:16", fps, 1)
		tl.Ratio = ratio
	}
	return tl
}

func NewTimelineWithRationalFPS(id, name, ratio string, fpsNum, fpsDen int64) (*CanonicalTimeline, error) {
	if strings.TrimSpace(ratio) == "" {
		ratio = "9:16"
	}
	if err := ValidateRatio(ratio); err != nil {
		return nil, err
	}
	if fpsNum <= 0 {
		fpsNum = 30
	}
	if fpsDen <= 0 {
		fpsDen = 1
	}
	g := gcdInt64(fpsNum, fpsDen)
	fpsNum /= g
	fpsDen /= g
	return &CanonicalTimeline{
		ID:                  id,
		Name:                strings.TrimSpace(name),
		Ratio:               strings.ToLower(strings.TrimSpace(ratio)),
		Language:            "zh",
		BaseRate:            fpsNum,
		FPSNum:              fpsNum,
		FPSDen:              fpsDen,
		DialogueThresholdMs: 60,
		FramingZoom:         105,
		VoiceGainDB:         8,
		CaptionSize:         "size10",
		StripPunctuation:    true,
		Revision:            1,
		Clips:               make([]Clip, 0),
		ShotReviews:         make([]ShotReviewMark, 0),
		DuplicateRecords:    make([]DuplicateDecisionRecord, 0),
	}, nil
}

// FrameStep returns the tick increment per 1 frame under BaseRate (e.g. 1 for 30/1, 1001 for 24000/1001).
func (tl *CanonicalTimeline) FrameStep() int64 {
	if tl.FPSDen > 0 {
		return tl.FPSDen
	}
	return 1
}

// FramesToTime converts a frame count in the timeline's native FPS into an exact RationalTime.
func (tl *CanonicalTimeline) FramesToTime(frames int64) RationalTime {
	rate := tl.BaseRate
	if rate <= 0 {
		rate = 30
	}
	return RationalTime{Value: frames * tl.FrameStep(), Rate: rate}
}

// TimeToFrames converts a RationalTime into native timeline frames (rounded to nearest frame).
func (tl *CanonicalTimeline) TimeToFrames(t RationalTime) int64 {
	rate := tl.BaseRate
	if rate <= 0 {
		rate = 30
	}
	ticks := t.Rescale(rate).Value
	step := tl.FrameStep()
	if step <= 1 {
		return ticks
	}
	if ticks >= 0 {
		return (ticks + step/2) / step
	}
	return (ticks - step/2) / step
}

func (tl *CanonicalTimeline) TotalDuration() RationalTime {
	rate := tl.BaseRate
	if rate <= 0 {
		rate = 30
	}
	maxOut := RationalTime{Value: 0, Rate: rate}
	for _, c := range tl.Clips {
		out := c.TimelineOut()
		if out.Compare(maxOut) > 0 {
			maxOut = out
		}
	}
	return maxOut
}

func (tl *CanonicalTimeline) VideoDuration() RationalTime {
	rate := tl.BaseRate
	if rate <= 0 {
		rate = 30
	}
	maxOut := RationalTime{Value: 0, Rate: rate}
	for _, c := range tl.Clips {
		if c.Track == TrackVideo {
			out := c.TimelineOut()
			if out.Compare(maxOut) > 0 {
				maxOut = out
			}
		}
	}
	return maxOut
}

func (tl *CanonicalTimeline) SetRatio(ratio string, quality2K bool) error {
	if err := ValidateRatio(ratio); err != nil {
		return err
	}
	tl.recordMutation()
	norm := strings.ToLower(strings.TrimSpace(ratio))
	tl.Ratio = norm
	tl.AspectRatio = ""
	if norm != "custom" {
		tl.CanvasWidth = 0
		tl.CanvasHeight = 0
	}
	tl.Quality2K = quality2K
	if tl.SubtitleStyle != nil {
		w, h, _ := ResolveCanvasDimensions(norm, quality2K)
		tl.SubtitleStyle.AspectRatio = norm
		tl.SubtitleStyle.CanvasWidth = w
		tl.SubtitleStyle.CanvasHeight = h
	}
	tl.bumpRevision()
	return nil
}

// SetCanvas updates the timeline's free aspect ratio and optional custom pixel dimensions (240~7680 even) atomically (Undo-safe).
func (tl *CanonicalTimeline) SetCanvas(aspectRatio string, customWidth, customHeight int) error {
	trimmed := strings.ToLower(strings.TrimSpace(aspectRatio))
	if trimmed != "" {
		if err := ValidateRatio(trimmed); err != nil {
			return err
		}
	}
	w, h, normRatio := ResolveCustomCanvasDimensions(trimmed, customWidth, customHeight)
	tl.recordMutation()
	tl.Ratio = normRatio
	tl.AspectRatio = normRatio
	tl.CanvasWidth = w
	tl.CanvasHeight = h
	if tl.SubtitleStyle != nil {
		tl.SubtitleStyle.AspectRatio = normRatio
		tl.SubtitleStyle.CanvasWidth = w
		tl.SubtitleStyle.CanvasHeight = h
	}
	tl.bumpRevision()
	return nil
}

// SetSubtitleStyle sets independent Line 1 & Line 2 subtitle styling (and optional canvas ratio/dimensions) atomically (Undo-safe).
func (tl *CanonicalTimeline) SetSubtitleStyle(cfg SubtitleStyleConfig) error {
	fallbackRatio := strings.TrimSpace(tl.AspectRatio)
	if fallbackRatio == "" {
		fallbackRatio = strings.TrimSpace(tl.Ratio)
	}
	norm := NormalizeSubtitleStyleConfig(&cfg, fallbackRatio, tl.CanvasWidth, tl.CanvasHeight)
	tl.recordMutation()
	tl.SubtitleStyle = &norm
	if strings.TrimSpace(cfg.AspectRatio) != "" || (cfg.CanvasWidth > 0 && cfg.CanvasHeight > 0) {
		tl.Ratio = norm.AspectRatio
		tl.AspectRatio = norm.AspectRatio
		tl.CanvasWidth = norm.CanvasWidth
		tl.CanvasHeight = norm.CanvasHeight
	}
	tl.bumpRevision()
	return nil
}

// EffectiveCanvasDimensions returns the concrete even-pixel width, height, and normalized aspect ratio of tl.
func (tl *CanonicalTimeline) EffectiveCanvasDimensions() (width, height int, normalizedRatio string) {
	w, h, r, err := tl.EffectiveCanvasDimensionsWithError()
	if err != nil {
		return 1080, 1920, "9:16"
	}
	return w, h, r
}

// EffectiveCanvasDimensionsWithError validates the timeline's aspect ratio and resolves concrete even-pixel dimensions.
func (tl *CanonicalTimeline) EffectiveCanvasDimensionsWithError() (width, height int, normalizedRatio string, err error) {
	effRatio := strings.ToLower(strings.TrimSpace(tl.AspectRatio))
	if effRatio == "" {
		effRatio = strings.ToLower(strings.TrimSpace(tl.Ratio))
	}
	if effRatio == "" && tl.SubtitleStyle != nil && strings.TrimSpace(tl.SubtitleStyle.AspectRatio) != "" {
		effRatio = strings.ToLower(strings.TrimSpace(tl.SubtitleStyle.AspectRatio))
	}
	if effRatio == "" {
		effRatio = "9:16"
	}
	if err := ValidateRatio(effRatio); err != nil {
		return 0, 0, "", err
	}
	cw, ch := tl.CanvasWidth, tl.CanvasHeight
	if (cw <= 0 || ch <= 0) && tl.SubtitleStyle != nil && tl.SubtitleStyle.CanvasWidth > 0 && tl.SubtitleStyle.CanvasHeight > 0 {
		stRatio := strings.ToLower(strings.TrimSpace(tl.SubtitleStyle.AspectRatio))
		if (effRatio == "custom" || stRatio == effRatio) && !tl.Quality2K {
			cw = tl.SubtitleStyle.CanvasWidth
			ch = tl.SubtitleStyle.CanvasHeight
		}
	}
	if cw > 0 && ch > 0 {
		w, h, nr := ResolveCustomCanvasDimensions(effRatio, cw, ch)
		return w, h, nr, nil
	}
	w, h, err := ResolveCanvasDimensions(effRatio, tl.Quality2K)
	if err != nil {
		return 0, 0, "", err
	}
	return w, h, effRatio, nil
}

// AppendLinkedShot appends a video shot AND its synchronized dialogue & caption clips bound by LinkGroupID,
// guaranteeing 0-microsecond drift across ripple edits and mixed frame rates.
func (tl *CanonicalTimeline) AppendLinkedShot(shotID, name string, sourceInFrames, durationFrames int64, subtitle string) error {
	return tl.AppendLinkedShotBilingual(shotID, name, tl.FramesToTime(sourceInFrames), tl.FramesToTime(durationFrames), subtitle, "", true)
}

// AppendLinkedShotRational appends a shot with arbitrary source RationalTime (e.g. mixing 23.976fps and 30fps clips on one timeline!).
func (tl *CanonicalTimeline) AppendLinkedShotRational(shotID, name string, sourceIn, duration RationalTime, subtitleZh, subtitleEn string) error {
	return tl.AppendLinkedShotBilingual(shotID, name, sourceIn, duration, subtitleZh, subtitleEn, true)
}

func (tl *CanonicalTimeline) AppendLinkedShotBilingual(shotID, name string, sourceIn, duration RationalTime, subtitleZh, subtitleEn string, hasAudio bool) error {
	if duration.Rate <= 0 || duration.Compare(RationalTime{Value: 0, Rate: 1}) <= 0 {
		return fmt.Errorf("%w: clip duration must be > 0", ErrInvalidClipBounds)
	}
	if sourceIn.Rate <= 0 {
		if sourceIn.Value == 0 {
			sourceIn.Rate = duration.Rate
		} else {
			return fmt.Errorf("%w: sourceIn rate must be > 0", ErrInvalidClipBounds)
		}
	}
	if sourceIn.Compare(RationalTime{Value: 0, Rate: 1}) < 0 {
		return fmt.Errorf("%w: sourceIn must be >= 0", ErrInvalidClipBounds)
	}
	shotID = strings.TrimSpace(shotID)
	if shotID == "" {
		shotID = fmt.Sprintf("shot_%d", tl.Revision+1)
	}
	vidID := tl.uniqueClipID("vid_" + shotID)
	vocID := tl.uniqueClipID("voc_" + shotID)
	capID := tl.uniqueClipID("cap_" + shotID)

	tl.recordMutation()

	start := tl.VideoDuration()
	groupID := "grp_" + shotID
	if tl.hasLinkGroup(groupID) {
		groupID = fmt.Sprintf("grp_%s_%d", shotID, tl.Revision+1)
	}

	tl.Clips = append(tl.Clips, Clip{
		ID: vidID, AssetID: shotID, Name: name, Track: TrackVideo,
		LinkGroupID: groupID, TimelineIn: start, SourceIn: sourceIn, Duration: duration,
	})
	if hasAudio {
		tl.Clips = append(tl.Clips, Clip{
			ID: vocID, AssetID: shotID, Name: name + " (原声)", Track: TrackVoice,
			LinkGroupID: groupID, TimelineIn: start, SourceIn: sourceIn, Duration: duration,
			GainDB: tl.VoiceGainDB,
		})
	}
	if strings.TrimSpace(subtitleZh) != "" || strings.TrimSpace(subtitleEn) != "" {
		tl.Clips = append(tl.Clips, Clip{
			ID: capID, AssetID: shotID, Name: "字幕", Track: TrackCaption,
			LinkGroupID: groupID, TimelineIn: start, SourceIn: RationalTime{Value: 0, Rate: duration.Rate}, Duration: duration,
			Text: strings.TrimSpace(subtitleZh), TextEn: strings.TrimSpace(subtitleEn),
		})
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// RippleTrimClip trims a clip's duration and automatically ripples all downstream clips AND linked group companions!
func (tl *CanonicalTimeline) RippleTrimClip(clipID string, newDurationFrames int64) error {
	return tl.RippleTrimClipWithOptions(clipID, 0, newDurationFrames, tl.ProtectDialogue, false)
}

// RippleTrimClipWithOptions supports head/tail trim, explicit LinkGroupID sync, and BugFix #5 protectDialogue guard.
func (tl *CanonicalTimeline) RippleTrimClipWithOptions(clipID string, headTrimFrames, newDurationFrames int64, protectDialogue, force bool) error {
	if newDurationFrames <= 0 {
		return fmt.Errorf("%w: trimmed duration must be >= 1 frame", ErrInvalidClipBounds)
	}
	if headTrimFrames < 0 {
		return fmt.Errorf("%w: headTrimFrames must be >= 0", ErrInvalidClipBounds)
	}
	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]
	headDelta := tl.FramesToTime(headTrimFrames)
	newDur := tl.FramesToTime(newDurationFrames)
	oldDur := target.Duration

	if headDelta.Add(newDur).Compare(oldDur) > 0 && headTrimFrames > 0 {
		return errors.New("裁切范围超出当前片段可用时长")
	}

	// BugFix #5: Dialogue breath-pause protection (protectDialogue)
	if protectDialogue && !force && (target.Track == TrackVideo || target.Track == TrackVoice) {
		cutHeadStart := target.TimelineIn
		cutHeadEnd := target.TimelineIn.Add(headDelta)
		keptSourceSpan := headDelta.Add(newDur)
		cutTailStart := target.TimelineIn.Add(keptSourceSpan)
		cutTailEnd := target.TimelineOut()
		if err := tl.checkDialogueCutViolation(cutHeadStart, cutHeadEnd); err != nil {
			return err
		}
		if cutTailEnd.Compare(cutTailStart) > 0 {
			if err := tl.checkDialogueCutViolation(cutTailStart, cutTailEnd); err != nil {
				return err
			}
		}
	}

	tl.recordMutation()
	delta := newDur.Sub(oldDur) // negative when shortening, positive when extending
	oldIn := target.TimelineIn
	oldOut := target.TimelineOut()
	newOut := oldIn.Add(newDur)
	keepStart := oldIn.Add(headDelta)
	keepEnd := keepStart.Add(newDur)
	shouldRippleTimeline := target.Track == TrackVideo
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}

	updated := make([]Clip, 0, len(tl.Clips))
	for _, c := range tl.Clips {
		isSame := c.ID == target.ID
		isLinked := !isSame && target.LinkGroupID != "" && c.LinkGroupID == target.LinkGroupID
		if isSame {
			if headTrimFrames > 0 && !isCaptionTrack(c.Track) {
				c.SourceIn = c.SourceIn.Add(headDelta)
			}
			c.Duration = newDur
			updated = append(updated, c)
			continue
		}
		if isLinked {
			// If companion shares exact same span as target (standard linked shot), sync verbatim.
			if c.TimelineIn.Compare(oldIn) == 0 && c.Duration.Compare(oldDur) == 0 {
				if headTrimFrames > 0 && !isCaptionTrack(c.Track) {
					c.SourceIn = c.SourceIn.Add(headDelta)
				}
				c.Duration = newDur
				updated = append(updated, c)
				continue
			}
			// Nested/offset linked companion (e.g. multiple subtitles linked to one video shot):
			// Intersect with kept region [keepStart, keepEnd) and shift left by headDelta.
			cStart := c.TimelineIn
			cEnd := c.TimelineOut()
			ovStart := maxRational(cStart, keepStart)
			ovEnd := minRational(cEnd, keepEnd)
			if ovEnd.Compare(ovStart) <= 0 {
				// Companion fell completely inside trimmed-away portion -> drop cleanly
				continue
			}
			if !isCaptionTrack(c.Track) && ovStart.Compare(cStart) > 0 {
				c.SourceIn = c.SourceIn.Add(ovStart.Sub(cStart))
			}
			c.TimelineIn = clampNonNegative(ovStart.Sub(headDelta), zero)
			c.Duration = ovEnd.Sub(ovStart)
			updated = append(updated, c)
			continue
		}
		if shouldRippleTimeline {
			if c.TimelineIn.Compare(oldOut) >= 0 {
				c.TimelineIn = clampNonNegative(c.TimelineIn.Add(delta), zero)
			} else if delta.Compare(zero) < 0 && c.TimelineIn.Compare(newOut) >= 0 && c.TimelineIn.Compare(oldOut) < 0 {
				// Unlinked clip starting inside trimmed-away tail region: shift to new seam or clip overlap
				if isSingleLayerTrack(c.Track) && c.TimelineOut().Compare(oldOut) <= 0 {
					continue
				}
				if c.TimelineOut().Compare(oldOut) > 0 {
					trimFront := oldOut.Sub(c.TimelineIn)
					if !isCaptionTrack(c.Track) {
						c.SourceIn = c.SourceIn.Add(trimFront)
					}
					c.Duration = c.TimelineOut().Sub(oldOut)
					c.TimelineIn = newOut
				} else {
					c.TimelineIn = newOut
				}
			} else if delta.Compare(zero) < 0 && c.TimelineIn.Compare(newOut) < 0 && c.TimelineOut().Compare(newOut) > 0 && isSingleLayerTrack(c.Track) {
				// Unlinked single-layer overlay (e.g. BGM/caption) crossing the cut region: shorten cleanly
				cutPart := minRational(c.TimelineOut(), oldOut).Sub(maxRational(c.TimelineIn, newOut))
				if cutPart.Compare(zero) > 0 && c.Duration.Compare(cutPart) > 0 {
					c.Duration = c.Duration.Sub(cutPart)
				}
			}
		}
		updated = append(updated, c)
	}
	tl.Clips = updated
	if shouldRippleTimeline {
		tl.shiftReviewMarks(oldOut, delta)
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// SplitClip splits a clip at splitOffsetFrames from the clip's start.
// BugFix #2: If the clip belongs to a LinkGroupID, its linked video/voice/caption companions are split synchronously
// into two linked groups (left group & right group) with zero microsecond drift! If unlinked, only the target clip splits.
func (tl *CanonicalTimeline) SplitClip(clipID string, splitOffsetFrames int64) (string, error) {
	if splitOffsetFrames <= 0 {
		return "", errors.New("切点偏移必须大于 0 帧")
	}
	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return "", fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]
	splitOffset := tl.FramesToTime(splitOffsetFrames)
	if splitOffset.Compare(target.Duration) >= 0 {
		return "", errors.New("切点必须位于片段内部（大于0且小于片段总长）")
	}

	tl.recordMutation()
	splitPointTimeline := target.TimelineIn.Add(splitOffset)
	rightSuffix := fmt.Sprintf("_sp%d", tl.Revision+1)
	newRightGroup := ""
	if target.LinkGroupID != "" {
		newRightGroup = target.LinkGroupID + rightSuffix
		for tl.hasLinkGroup(newRightGroup) {
			newRightGroup += "_r"
		}
	}

	nextClips := make([]Clip, 0, len(tl.Clips)+4)
	usedIDs := make(map[string]bool, len(tl.Clips)+4)
	for _, existing := range tl.Clips {
		usedIDs[existing.ID] = true
	}
	allocUniqueID := func(base string) string {
		cand := base
		for n := 2; usedIDs[cand]; n++ {
			cand = fmt.Sprintf("%s_%d", base, n)
		}
		usedIDs[cand] = true
		return cand
	}

	createdVideoID := ""

	for _, c := range tl.Clips {
		isTargetOrLinked := c.ID == target.ID || (target.LinkGroupID != "" && c.LinkGroupID == target.LinkGroupID)
		if !isTargetOrLinked {
			nextClips = append(nextClips, c)
			continue
		}
		// Companion wholly to the left of split point stays in left LinkGroupID
		if c.TimelineOut().Compare(splitPointTimeline) <= 0 {
			nextClips = append(nextClips, c)
			continue
		}
		// Companion wholly to the right of split point migrates cleanly to newRightGroup!
		if c.TimelineIn.Compare(splitPointTimeline) >= 0 {
			if newRightGroup != "" {
				c.LinkGroupID = newRightGroup
			}
			nextClips = append(nextClips, c)
			continue
		}

		leftDur := splitPointTimeline.Sub(c.TimelineIn)
		rightDur := c.Duration.Sub(leftDur)

		leftClip := cloneClip(c)
		leftClip.Duration = leftDur

		rightClip := cloneClip(c)
		rightClip.ID = allocUniqueID(c.ID + rightSuffix)
		rightClip.Name = c.Name + " (下段)"
		rightClip.TimelineIn = splitPointTimeline
		if !isCaptionTrack(c.Track) {
			rightClip.SourceIn = c.SourceIn.Add(leftDur)
		}
		rightClip.Duration = rightDur
		if newRightGroup != "" {
			rightClip.LinkGroupID = newRightGroup
		}
		if c.ID == target.ID || (createdVideoID == "" && c.Track == TrackVideo) {
			createdVideoID = rightClip.ID
		}
		nextClips = append(nextClips, leftClip, rightClip)
	}

	tl.Clips = nextClips
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return "", err
	}
	tl.bumpRevision()
	return createdVideoID, nil
}

// RemoveClipWithOptions removes a clip (and its linked group companions if linked), rippling downstream clips if video was removed.
func (tl *CanonicalTimeline) RemoveClipWithOptions(clipID string, protectDialogue, force bool) error {
	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]

	willRemoveVideo := target.Track == TrackVideo
	if target.LinkGroupID != "" {
		for _, c := range tl.Clips {
			if c.LinkGroupID == target.LinkGroupID && c.Track == TrackVideo {
				willRemoveVideo = true
				target = c
				break
			}
		}
	}

	if protectDialogue && !force && (target.Track == TrackVideo || target.Track == TrackVoice) {
		if err := tl.checkDialogueCutViolation(target.TimelineIn, target.TimelineOut()); err != nil {
			return err
		}
	}

	tl.recordMutation()
	removedIn := target.TimelineIn
	removedOut := target.TimelineOut()
	removedDur := target.Duration
	negDelta := RationalTime{Value: -removedDur.Value, Rate: removedDur.Rate}
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}

	kept := make([]Clip, 0, len(tl.Clips))
	for _, c := range tl.Clips {
		if c.ID == clipID || (target.LinkGroupID != "" && c.LinkGroupID == target.LinkGroupID) {
			continue
		}
		if willRemoveVideo {
			cIn := c.TimelineIn
			cOut := c.TimelineOut()
			switch {
			case cIn.Compare(removedOut) >= 0:
				// Downstream clip -> ripple left cleanly
				c.TimelineIn = clampNonNegative(cIn.Add(negDelta), zero)
			case cOut.Compare(removedIn) <= 0:
				// Upstream clip -> untouched
			case cIn.Compare(removedIn) >= 0 && cOut.Compare(removedOut) <= 0:
				// Unlinked clip wholly inside the rippled-out span -> remove cleanly on single-layer tracks to avoid colliding with rippled downstream clips
				if isSingleLayerTrack(c.Track) {
					continue
				}
				c.TimelineIn = removedIn
			case cIn.Compare(removedIn) < 0 && cOut.Compare(removedOut) > 0:
				// Unlinked clip spanning across the entire removed interval (e.g. full-length BGM) -> shorten by removedDur
				if c.Duration.Compare(removedDur) > 0 {
					c.Duration = c.Duration.Sub(removedDur)
				} else {
					continue
				}
			case cIn.Compare(removedIn) < 0 && cOut.Compare(removedIn) > 0 && cOut.Compare(removedOut) <= 0:
				// Unlinked clip trailing into the removed span -> trim tail at cut seam
				c.Duration = removedIn.Sub(cIn)
			case cIn.Compare(removedIn) >= 0 && cIn.Compare(removedOut) < 0 && cOut.Compare(removedOut) > 0:
				// Unlinked clip starting inside removed span and extending past it -> trim head to seam
				cutFront := removedOut.Sub(cIn)
				if !isCaptionTrack(c.Track) {
					c.SourceIn = c.SourceIn.Add(cutFront)
				}
				c.TimelineIn = removedIn
				c.Duration = cOut.Sub(removedOut)
			}
		}
		kept = append(kept, c)
	}
	tl.Clips = kept
	if willRemoveVideo {
		tl.removeAndShiftReviews(removedIn, removedOut, negDelta)
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// ReorderVideoClip moves a video clip to targetVideoIndex and shifts its linked voice & caption companions
// by the exact RationalTime delta while keeping unlinked tracks untouched!
func (tl *CanonicalTimeline) ReorderVideoClip(clipID string, targetVideoIndex int) error {
	videoIndices := make([]int, 0)
	for i, c := range tl.Clips {
		if c.Track == TrackVideo {
			videoIndices = append(videoIndices, i)
		}
	}
	// Always order videos chronologically by TimelineIn before computing indices
	sort.SliceStable(videoIndices, func(i, j int) bool {
		return tl.Clips[videoIndices[i]].TimelineIn.Compare(tl.Clips[videoIndices[j]].TimelineIn) < 0
	})
	movePos := -1
	for pos, sliceIdx := range videoIndices {
		if tl.Clips[sliceIdx].ID == clipID {
			movePos = pos
			break
		}
	}
	if movePos < 0 {
		return fmt.Errorf("video clip not found: %s", clipID)
	}
	if targetVideoIndex < 0 || targetVideoIndex >= len(videoIndices) {
		return fmt.Errorf("invalid target video index: %d", targetVideoIndex)
	}
	if movePos == targetVideoIndex {
		return nil
	}

	tl.recordMutation()
	orderedVideos := make([]Clip, len(videoIndices))
	oldStartByGroup := make(map[string]RationalTime)
	for pos, sliceIdx := range videoIndices {
		vc := tl.Clips[sliceIdx]
		orderedVideos[pos] = vc
		if vc.LinkGroupID != "" {
			oldStartByGroup[vc.LinkGroupID] = vc.TimelineIn
		}
	}

	moved := orderedVideos[movePos]
	orderedVideos = append(orderedVideos[:movePos], orderedVideos[movePos+1:]...)
	reordered := make([]Clip, 0, len(orderedVideos)+1)
	reordered = append(reordered, orderedVideos[:targetVideoIndex]...)
	reordered = append(reordered, moved)
	reordered = append(reordered, orderedVideos[targetVideoIndex:]...)

	cursor := RationalTime{Value: 0, Rate: tl.effectiveRate()}
	newStartByGroup := make(map[string]RationalTime)
	for i := range reordered {
		reordered[i].TimelineIn = cursor
		if reordered[i].LinkGroupID != "" {
			newStartByGroup[reordered[i].LinkGroupID] = cursor
		}
		cursor = cursor.Add(reordered[i].Duration)
	}

	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}
	// Rebuild Clips: put reordered videos first in timeline order, then update linked companions
	nonVideos := make([]Clip, 0, len(tl.Clips)-len(reordered))
	for _, c := range tl.Clips {
		if c.Track == TrackVideo {
			continue
		}
		if c.LinkGroupID != "" {
			if oldIn, ok1 := oldStartByGroup[c.LinkGroupID]; ok1 {
				if newIn, ok2 := newStartByGroup[c.LinkGroupID]; ok2 {
					delta := newIn.Sub(oldIn)
					c.TimelineIn = clampNonNegative(c.TimelineIn.Add(delta), zero)
				}
			}
		}
		nonVideos = append(nonVideos, c)
	}

	tl.Clips = append(reordered, nonVideos...)
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// SetClipLink explicitly unlinks or relinks a clip and its synchronized companions (BugFix #2).
func (tl *CanonicalTimeline) SetClipLink(clipID string, linked bool) error {
	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]
	if !linked && target.LinkGroupID == "" {
		return nil
	}
	if linked && target.LinkGroupID != "" && !target.Unlinked {
		return nil
	}

	tl.recordMutation()
	if !linked {
		grp := target.LinkGroupID
		for i := range tl.Clips {
			if tl.Clips[i].LinkGroupID == grp {
				tl.Clips[i].PrevLinkGroupID = grp
				tl.Clips[i].LinkGroupID = ""
				tl.Clips[i].Unlinked = true
			}
		}
	} else {
		grp := target.LinkGroupID
		if grp == "" {
			grp = target.PrevLinkGroupID
		}
		if grp == "" {
			grp = fmt.Sprintf("grp_relink_%s_%d", target.ID, tl.Revision+1)
		}
		for i := range tl.Clips {
			c := &tl.Clips[i]
			if c.ID == target.ID || (target.PrevLinkGroupID != "" && c.PrevLinkGroupID == target.PrevLinkGroupID) ||
				(c.LinkGroupID == "" && c.TimelineIn.Compare(target.TimelineIn) == 0 && c.Duration.Compare(target.Duration) == 0 &&
					(c.Track == TrackVideo || c.Track == TrackVoice || c.Track == TrackCaption || c.Track == TrackCaptionEn)) {
				c.LinkGroupID = grp
				c.Unlinked = false
			}
		}
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// UpsertCaption creates or updates a Chinese/English/Bilingual subtitle clip on TrackCaption.
func (tl *CanonicalTimeline) UpsertCaption(id string, startFrames, durationFrames int64, zh, en, linkGroupID string) (Clip, error) {
	if startFrames < 0 || durationFrames <= 0 {
		return Clip{}, errors.New("字幕起点不能小于0且时长必须大于0帧")
	}
	zh = strings.TrimSpace(zh)
	en = strings.TrimSpace(en)
	if zh == "" && en == "" {
		return Clip{}, errors.New("中英文字幕内容不能同时为空")
	}
	start := tl.FramesToTime(startFrames)
	dur := tl.FramesToTime(durationFrames)
	end := start.Add(dur)

	// Reject overlapping captions on TrackCaption
	for _, c := range tl.Clips {
		if c.Track == TrackCaption && c.ID != id {
			if start.Compare(c.TimelineOut()) < 0 && c.TimelineIn.Compare(end) < 0 {
				return Clip{}, fmt.Errorf("字幕区间与已有字幕 [%s] 重叠", c.ID)
			}
		}
	}

	tl.recordMutation()
	if id == "" {
		id = fmt.Sprintf("cap_u%d", tl.Revision+1)
	}
	idx := tl.findClipIndex(id)
	clip := Clip{
		ID:          id,
		AssetID:     "caption_text",
		Name:        "字幕",
		Track:       TrackCaption,
		LinkGroupID: strings.TrimSpace(linkGroupID),
		Unlinked:    strings.TrimSpace(linkGroupID) == "",
		TimelineIn:  start,
		SourceIn:    RationalTime{Value: 0, Rate: tl.BaseRate},
		Duration:    dur,
		Text:        zh,
		TextEn:      en,
	}
	if idx >= 0 {
		if clip.LinkGroupID == "" && !tl.Clips[idx].Unlinked {
			clip.LinkGroupID = tl.Clips[idx].LinkGroupID
			clip.Unlinked = tl.Clips[idx].Unlinked
		}
		tl.Clips[idx] = clip
	} else {
		tl.Clips = append(tl.Clips, clip)
	}
	tl.bumpRevision()
	return clip, tl.ValidateInvariants()
}

// UpsertAudioClip adds or updates a BGM or SFX clip on TrackBGM / TrackSFX.
func (tl *CanonicalTimeline) UpsertAudioClip(id, assetID, name string, track TrackKind, startFrames, sourceInFrames, durationFrames int64, gainDB float64) (Clip, error) {
	if track != TrackBGM && track != TrackSFX && track != TrackVoice {
		return Clip{}, errors.New("音频轨道类型必须为 bgm、sfx 或 voice")
	}
	if startFrames < 0 || sourceInFrames < 0 || durationFrames <= 0 {
		return Clip{}, errors.New("音频时间与时长范围无效")
	}
	start := tl.FramesToTime(startFrames)
	srcIn := tl.FramesToTime(sourceInFrames)
	dur := tl.FramesToTime(durationFrames)
	end := start.Add(dur)

	if track == TrackBGM {
		for _, c := range tl.Clips {
			if c.Track == TrackBGM && c.ID != id {
				if start.Compare(c.TimelineOut()) < 0 && c.TimelineIn.Compare(end) < 0 {
					return Clip{}, fmt.Errorf("背景音乐轨不能与已有配乐 [%s] 重叠", c.Name)
				}
			}
		}
	}

	tl.recordMutation()
	if id == "" {
		id = fmt.Sprintf("%s_%d", track, tl.Revision+1)
	}
	clip := Clip{
		ID:         id,
		AssetID:    assetID,
		Name:       name,
		Track:      track,
		Unlinked:   true,
		TimelineIn: start,
		SourceIn:   srcIn,
		Duration:   dur,
		GainDB:     gainDB,
	}
	idx := tl.findClipIndex(id)
	if idx >= 0 {
		tl.Clips[idx] = clip
	} else {
		tl.Clips = append(tl.Clips, clip)
	}
	tl.bumpRevision()
	return clip, tl.ValidateInvariants()
}

// ResolveAdjacentDuplicate compares two adjacent candidate video clips, validates the evidence rationale,
// keeps the chosen candidate, ripples the timeline cleanly, and logs an auditable DuplicateDecisionRecord.
func (tl *CanonicalTimeline) ResolveAdjacentDuplicate(firstClipID, alternateClipID, keepClipID, evidence string) (*DuplicateDecisionRecord, error) {
	evidence = strings.TrimSpace(evidence)
	if len([]rune(evidence)) < 12 || len([]rune(evidence)) > 350 {
		return nil, errors.New("相邻重复候选须先比对画面与对白，并填写 12~350 字的取舍依据")
	}
	if keepClipID != firstClipID && keepClipID != alternateClipID {
		return nil, errors.New("保留镜头必须属于所选的两个相邻候选之一")
	}

	videos := make([]Clip, 0)
	for _, c := range tl.Clips {
		if c.Track == TrackVideo {
			videos = append(videos, c)
		}
	}
	sort.SliceStable(videos, func(i, j int) bool {
		return videos[i].TimelineIn.Compare(videos[j].TimelineIn) < 0
	})
	posFirst, posAlt := -1, -1
	for i, c := range videos {
		if c.ID == firstClipID {
			posFirst = i
		}
		if c.ID == alternateClipID {
			posAlt = i
		}
	}
	if posFirst < 0 || posAlt < 0 {
		return nil, errors.New("未找到指定的候选视频片段")
	}
	if posAlt != posFirst+1 && posFirst != posAlt+1 {
		return nil, errors.New("仅支持相邻重复候选镜头组比对优选")
	}

	var keptClip, dropClip Clip
	if keepClipID == firstClipID {
		keptClip = videos[posFirst]
		dropClip = videos[posAlt]
	} else {
		keptClip = videos[posAlt]
		dropClip = videos[posFirst]
	}

	// Ensure dropping dropClip does not orphan cross-span unlinked captions
	dropIn := dropClip.TimelineIn
	dropOut := dropClip.TimelineOut()
	for _, c := range tl.Clips {
		if c.Track == TrackCaption && (dropClip.LinkGroupID == "" || c.LinkGroupID != dropClip.LinkGroupID) {
			if c.TimelineIn.Compare(dropOut) < 0 && c.TimelineOut().Compare(dropIn) > 0 {
				if c.TimelineIn.Compare(dropIn) < 0 || c.TimelineOut().Compare(dropOut) > 0 {
					return nil, errors.New("待删除候选包含跨镜头未解绑字幕，请先核对字幕边界")
				}
			}
		}
	}

	tl.recordMutation()
	negDelta := RationalTime{Value: -dropClip.Duration.Value, Rate: dropClip.Duration.Rate}
	survivors := make([]Clip, 0, len(tl.Clips))
	for _, c := range tl.Clips {
		if c.ID == dropClip.ID || (dropClip.LinkGroupID != "" && c.LinkGroupID == dropClip.LinkGroupID) {
			continue
		}
		if c.TimelineIn.Compare(dropOut) >= 0 {
			c.TimelineIn = c.TimelineIn.Add(negDelta)
		}
		survivors = append(survivors, c)
	}
	tl.Clips = survivors
	tl.removeAndShiftReviews(dropIn, dropOut, negDelta)

	atTime := keptClip.TimelineIn
	if dropIn.Compare(atTime) < 0 {
		atTime = dropIn
	}
	rec := DuplicateDecisionRecord{
		ID:               fmt.Sprintf("dup_%d", tl.Revision+1),
		At:               atTime,
		KeptClipID:       keptClip.ID,
		KeptAssetID:      keptClip.AssetID,
		KeptName:         keptClip.Name,
		DiscardedClipID:  dropClip.ID,
		DiscardedAssetID: dropClip.AssetID,
		DiscardedName:    dropClip.Name,
		Evidence:         evidence,
	}
	tl.DuplicateRecords = append(tl.DuplicateRecords, rec)
	tl.ShotReviews = append(tl.ShotReviews, ShotReviewMark{
		ID:       fmt.Sprintf("rev_%d", tl.Revision+1),
		At:       atTime,
		Kind:     "duplicate",
		Decision: "resolved",
		Evidence: evidence,
		Text:     fmt.Sprintf("采用【%s】，移除重复候选【%s】：%s", keptClip.Name, dropClip.Name, evidence),
	})
	sort.Slice(tl.ShotReviews, func(i, j int) bool {
		return tl.ShotReviews[i].At.Compare(tl.ShotReviews[j].At) < 0
	})
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return nil, err
	}
	tl.bumpRevision()
	return &rec, nil
}

// ============================================================================
// M16 Hardened NLE Operations: Overlap Policies, Move, Gap Close, Speed, Range
// ============================================================================

// PlaceClip inserts a clip onto its target track with strict boundary validation (>=0 start, >0 duration)
// and explicit same-track overlap policy:
// - OverlapReject:    rejects with ErrTrackOverlap if any clip on the same track overlaps [in, out)
// - OverlapRipple:    inserts without swallowing any clip; if landing inside an existing clip, splits it cleanly
//                     and ripples overlapping & downstream clips (plus linked companions) forward!
// - OverlapOverwrite: cleanly trims/splits/removes overlapped portions on the same track (updating SourceIn!).
func (tl *CanonicalTimeline) PlaceClip(clip Clip, policy OverlapPolicy) (Clip, error) {
	if !IsValidTrackKind(clip.Track) {
		return Clip{}, fmt.Errorf("%w: 不支持的轨道类型 %q", ErrInvalidClipBounds, clip.Track)
	}
	if policy == "" {
		policy = OverlapReject
	}
	if policy != OverlapReject && policy != OverlapRipple && policy != OverlapOverwrite {
		return Clip{}, fmt.Errorf("不支持的同轨重叠策略 %q（仅支持 reject | ripple | overwrite）", policy)
	}
	if err := tl.normalizeAndValidateClipBounds(&clip); err != nil {
		return Clip{}, err
	}

	tl.recordMutation()

	if strings.TrimSpace(clip.ID) == "" {
		clip.ID = tl.uniqueClipID(fmt.Sprintf("%s_%d", clip.Track, tl.Revision+1))
	} else if tl.findClipIndex(clip.ID) >= 0 {
		tl.rollbackMutation()
		return Clip{}, fmt.Errorf("片段 ID 已存在: %s", clip.ID)
	}

	if err := tl.placeClipLocked(clip, policy, nil); err != nil {
		tl.rollbackMutation()
		return Clip{}, err
	}

	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return Clip{}, err
	}
	tl.bumpRevision()
	return clip, nil
}

// MoveClip moves an existing clip (and its linked group companions, unless unlinked) to newStart
// with strict >= 0 boundary guards and explicit overlap policy (reject | ripple | overwrite).
func (tl *CanonicalTimeline) MoveClip(clipID string, newStart RationalTime, policy OverlapPolicy) error {
	if policy == "" {
		policy = OverlapReject
	}
	if policy != OverlapReject && policy != OverlapRipple && policy != OverlapOverwrite {
		return fmt.Errorf("不支持的同轨重叠策略 %q（仅支持 reject | ripple | overwrite）", policy)
	}
	if newStart.Rate <= 0 {
		if newStart.Value == 0 {
			newStart.Rate = tl.effectiveRate()
		} else {
			return fmt.Errorf("%w: 目标时间点帧率无效", ErrInvalidClipBounds)
		}
	}
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}
	if newStart.Compare(zero) < 0 {
		return fmt.Errorf("%w: 禁止将片段移动到负起点 (%.3fs)", ErrInvalidClipBounds, newStart.SecondsFloat())
	}

	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]
	delta := newStart.Sub(target.TimelineIn)
	if delta.Compare(zero) == 0 {
		return nil
	}

	// Collect moving group (target + linked companions) and verify none would become negative!
	movingIDs := make(map[string]bool)
	movingClips := make([]Clip, 0, 4)
	for _, c := range tl.Clips {
		if c.ID == target.ID || (target.LinkGroupID != "" && !target.Unlinked && c.LinkGroupID == target.LinkGroupID) {
			shifted := c.TimelineIn.Add(delta)
			if shifted.Compare(zero) < 0 {
				return fmt.Errorf("%w: 关联片段 %s 移动后起点小于0", ErrInvalidClipBounds, c.ID)
			}
			c.TimelineIn = shifted
			movingIDs[c.ID] = true
			movingClips = append(movingClips, c)
		}
	}

	tl.recordMutation()

	// Remove moving clips temporarily from timeline
	remaining := make([]Clip, 0, len(tl.Clips)-len(movingClips))
	for _, c := range tl.Clips {
		if !movingIDs[c.ID] {
			remaining = append(remaining, c)
		}
	}
	tl.Clips = remaining

	// Re-place primary clip first, then linked companions
	primaryIdx := 0
	for i := range movingClips {
		if movingClips[i].ID == target.ID {
			primaryIdx = i
			break
		}
	}
	orderedMoving := make([]Clip, 0, len(movingClips))
	orderedMoving = append(orderedMoving, movingClips[primaryIdx])
	for i := range movingClips {
		if i != primaryIdx {
			orderedMoving = append(orderedMoving, movingClips[i])
		}
	}

	for i, mc := range orderedMoving {
		// When moving a linked group with ripple policy, apply ripple once on the primary clip
		// and place companions cleanly without double-rippling the whole timeline.
		effPolicy := policy
		if i > 0 && policy == OverlapRipple {
			effPolicy = OverlapReject
			// If a companion collides on caption/bgm track during linked ripple move, shift that track cleanly
			if tl.hasSameTrackOverlap(mc.Track, mc.TimelineIn, mc.TimelineOut(), "") {
				effPolicy = OverlapRipple
			}
		}
		if err := tl.placeClipLocked(mc, effPolicy, movingIDs); err != nil {
			tl.rollbackMutation()
			return err
		}
	}

	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// MoveClipFrames is a convenience wrapper around MoveClip using native timeline frame counts.
func (tl *CanonicalTimeline) MoveClipFrames(clipID string, newStartFrames int64, policy OverlapPolicy) error {
	if newStartFrames < 0 {
		return fmt.Errorf("%w: 目标起点帧数不能为负数 (%d)", ErrInvalidClipBounds, newStartFrames)
	}
	return tl.MoveClip(clipID, tl.FramesToTime(newStartFrames), policy)
}

// CloseVideoGaps removes any unintended black-frame gaps on TrackVideo by snapping each video clip
// flush against the previous clip's out-point (starting at 0) and shifting linked companions synchronously.
// Returns the number of gaps closed.
func (tl *CanonicalTimeline) CloseVideoGaps() int {
	videos := make([]Clip, 0)
	for _, c := range tl.Clips {
		if c.Track == TrackVideo {
			videos = append(videos, c)
		}
	}
	if len(videos) == 0 {
		return 0
	}
	sort.SliceStable(videos, func(i, j int) bool {
		return videos[i].TimelineIn.Compare(videos[j].TimelineIn) < 0
	})

	rate := tl.effectiveRate()
	cursor := RationalTime{Value: 0, Rate: rate}
	gapsFound := 0
	shiftByGroup := make(map[string]RationalTime)
	newVideoStart := make(map[string]RationalTime)
	for _, v := range videos {
		if v.TimelineIn.Compare(cursor) > 0 {
			gapsFound++
			delta := cursor.Sub(v.TimelineIn) // negative shift
			if v.LinkGroupID != "" {
				shiftByGroup[v.LinkGroupID] = delta
			}
		}
		newVideoStart[v.ID] = cursor
		cursor = cursor.Add(v.Duration)
	}
	if gapsFound == 0 {
		return 0
	}

	tl.recordMutation()
	zero := RationalTime{Value: 0, Rate: rate}
	for i := range tl.Clips {
		c := &tl.Clips[i]
		if c.Track == TrackVideo {
			c.TimelineIn = newVideoStart[c.ID]
		} else if c.LinkGroupID != "" {
			if delta, ok := shiftByGroup[c.LinkGroupID]; ok {
				c.TimelineIn = clampNonNegative(c.TimelineIn.Add(delta), zero)
			}
		}
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return 0
	}
	tl.bumpRevision()
	return gapsFound
}

// SetGlobalSpeed scales the entire timeline's playback speed (e.g. 1.15x faster, 0.8x slower),
// keeping video/voice/caption tracks 100% synchronized with zero gaps and full Undo/Redo support.
func (tl *CanonicalTimeline) SetGlobalSpeed(speed float64) error {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.25 || speed > 8.0 {
		return fmt.Errorf("%w: got %.3f", ErrInvalidSpeed, speed)
	}
	tl.recordMutation()

	prevGlobal := tl.GlobalSpeed
	if prevGlobal <= 0 {
		prevGlobal = 1.0
	}
	// Scale factor relative to current timeline duration
	relFactor := speed / prevGlobal
	if math.Abs(relFactor-1.0) < 1e-6 {
		tl.GlobalSpeed = speed
		tl.bumpRevision()
		return nil
	}

	rate := tl.effectiveRate()
	scaleRational := func(t RationalTime) RationalTime {
		us := float64(t.ToJianyingMicroseconds()) / relFactor
		newUs := int64(math.Round(us))
		if newUs < 0 {
			newUs = 0
		}
		return RationalTime{Value: newUs, Rate: 1_000_000}
	}

	// First scale video clips and pack continuously to eliminate any rounding black-frame gaps
	vidIdxs := make([]int, 0)
	for i, c := range tl.Clips {
		if c.Track == TrackVideo {
			vidIdxs = append(vidIdxs, i)
		}
	}
	sort.SliceStable(vidIdxs, func(i, j int) bool {
		return tl.Clips[vidIdxs[i]].TimelineIn.Compare(tl.Clips[vidIdxs[j]].TimelineIn) < 0
	})

	oldVidSpan := make(map[string][2]RationalTime)
	newVidSpan := make(map[string][2]RationalTime)
	cursor := RationalTime{Value: 0, Rate: 1_000_000}
	for _, idx := range vidIdxs {
		c := &tl.Clips[idx]
		oldIn := c.TimelineIn
		oldDur := c.Duration
		newDur := scaleRational(oldDur)
		if newDur.Value < 1_000 {
			newDur.Value = 1_000
		}
		if c.LinkGroupID != "" {
			oldVidSpan[c.LinkGroupID] = [2]RationalTime{oldIn, oldDur}
			newVidSpan[c.LinkGroupID] = [2]RationalTime{cursor, newDur}
		}
		c.TimelineIn = cursor
		c.Duration = newDur
		c.Speed = math.Round(c.EffectiveSpeed()*relFactor*10000) / 10000
		cursor = cursor.Add(newDur)
	}

	// Synchronize companions and unlinked tracks
	for i := range tl.Clips {
		c := &tl.Clips[i]
		if c.Track == TrackVideo {
			continue
		}
		if c.LinkGroupID != "" {
			if oldSpan, ok := oldVidSpan[c.LinkGroupID]; ok {
				newSpan := newVidSpan[c.LinkGroupID]
				if c.TimelineIn.Compare(oldSpan[0]) == 0 && c.Duration.Compare(oldSpan[1]) == 0 {
					c.TimelineIn = newSpan[0]
					c.Duration = newSpan[1]
				} else {
					relOff := scaleRational(c.TimelineIn.Sub(oldSpan[0]))
					c.TimelineIn = newSpan[0].Add(relOff)
					nd := scaleRational(c.Duration)
					if nd.Value < 1_000 {
						nd.Value = 1_000
					}
					c.Duration = nd
				}
				if !isCaptionTrack(c.Track) {
					c.Speed = math.Round(c.EffectiveSpeed()*relFactor*10000) / 10000
				}
				continue
			}
		}
		c.TimelineIn = scaleRational(c.TimelineIn)
		nd := scaleRational(c.Duration)
		if nd.Value < 1_000 {
			nd.Value = 1_000
		}
		c.Duration = nd
		if !isCaptionTrack(c.Track) {
			c.Speed = math.Round(c.EffectiveSpeed()*relFactor*10000) / 10000
		}
	}

	for i := range tl.ShotReviews {
		tl.ShotReviews[i].At = scaleRational(tl.ShotReviews[i].At)
	}

	// Prevent minor rounding collisions on single-layer non-video tracks (caption/bgm)
	tl.resolveMicroRoundingOverlaps(rate)
	tl.GlobalSpeed = math.Round(speed*10000) / 10000
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// SetClipSpeed sets playback speed on a single clip (and its linked group), rippling downstream video clips cleanly.
func (tl *CanonicalTimeline) SetClipSpeed(clipID string, speed float64) error {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.25 || speed > 8.0 {
		return fmt.Errorf("%w: got %.3f", ErrInvalidSpeed, speed)
	}
	idx := tl.findClipIndex(clipID)
	if idx < 0 {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	target := tl.Clips[idx]
	curSpeed := target.EffectiveSpeed()
	relFactor := speed / curSpeed
	newUs := int64(math.Round(float64(target.Duration.ToJianyingMicroseconds()) / relFactor))
	if newUs < 1_000 {
		newUs = 1_000
	}
	newDur := RationalTime{Value: newUs, Rate: 1_000_000}
	delta := newDur.Sub(target.Duration)
	oldOut := target.TimelineOut()
	shouldRipple := target.Track == TrackVideo
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}

	tl.recordMutation()
	for i := range tl.Clips {
		c := &tl.Clips[i]
		isSameOrLinked := c.ID == target.ID || (target.LinkGroupID != "" && c.LinkGroupID == target.LinkGroupID)
		if isSameOrLinked {
			if c.TimelineIn.Compare(target.TimelineIn) == 0 && c.Duration.Compare(target.Duration) == 0 {
				c.Duration = newDur
			} else {
				subUs := int64(math.Round(float64(c.Duration.ToJianyingMicroseconds()) / relFactor))
				if subUs < 1_000 {
					subUs = 1_000
				}
				c.Duration = RationalTime{Value: subUs, Rate: 1_000_000}
			}
			if !isCaptionTrack(c.Track) {
				c.Speed = math.Round(speed*10000) / 10000
			}
			continue
		}
		if shouldRipple && c.TimelineIn.Compare(oldOut) >= 0 {
			c.TimelineIn = clampNonNegative(c.TimelineIn.Add(delta), zero)
		}
	}
	if shouldRipple {
		tl.shiftReviewMarks(oldOut, delta)
	}
	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// SetClipGain updates the audio gain (dB) on a clip or on all voice clips if clipID == "".
func (tl *CanonicalTimeline) SetClipGain(clipID string, gainDB float64) error {
	if gainDB < -60 || gainDB > 24 {
		return errors.New("音量增益超出合理范围 (-60dB ~ +24dB)")
	}
	tl.recordMutation()
	if strings.TrimSpace(clipID) == "" {
		tl.VoiceGainDB = gainDB
		for i := range tl.Clips {
			if tl.Clips[i].Track == TrackVoice {
				tl.Clips[i].GainDB = gainDB
			}
		}
	} else {
		idx := tl.findClipIndex(clipID)
		if idx < 0 {
			tl.rollbackMutation()
			return fmt.Errorf("clip not found: %s", clipID)
		}
		tl.Clips[idx].GainDB = gainDB
	}
	tl.bumpRevision()
	return nil
}

// SetClipTransition applies a transition effect to a video clip (or all video clips when clipID == "").
func (tl *CanonicalTimeline) SetClipTransition(clipID, transition string, durationMs int64) error {
	transition = strings.TrimSpace(transition)
	if transition == "" {
		return errors.New("转场名称不能为空")
	}
	if durationMs <= 0 {
		durationMs = 500
	}
	if durationMs > 5000 {
		durationMs = 5000
	}
	tl.recordMutation()
	if strings.TrimSpace(clipID) == "" {
		count := 0
		for i := range tl.Clips {
			if tl.Clips[i].Track == TrackVideo {
				tl.Clips[i].Transition = transition
				tl.Clips[i].TransitionDurationMs = durationMs
				count++
			}
		}
		if count == 0 {
			tl.rollbackMutation()
			return errors.New("当前时间线没有视频片段可添加转场")
		}
	} else {
		idx := tl.findClipIndex(clipID)
		if idx < 0 {
			tl.rollbackMutation()
			return fmt.Errorf("clip not found: %s", clipID)
		}
		tl.Clips[idx].Transition = transition
		tl.Clips[idx].TransitionDurationMs = durationMs
	}
	tl.bumpRevision()
	return nil
}

// KeepTimelineRange slices the entire timeline to retain ONLY [winStart, winEnd),
// shifting retained clips cleanly to start at 0 with exact SourceIn advancement and Undo/Redo support.
func (tl *CanonicalTimeline) KeepTimelineRange(winStart, winEnd RationalTime, protectDialogue, force bool) error {
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}
	if winStart.Compare(zero) < 0 {
		return fmt.Errorf("%w: 保留起点不能小于0", ErrInvalidClipBounds)
	}
	if winEnd.Compare(winStart) <= 0 {
		return fmt.Errorf("%w: 保留终点必须大于起点", ErrInvalidClipBounds)
	}
	total := tl.TotalDuration()
	if winStart.Compare(total) >= 0 {
		return fmt.Errorf("%w: 保留起点超出时间线总时长", ErrInvalidClipBounds)
	}
	if winEnd.Compare(total) > 0 {
		winEnd = total
	}

	if protectDialogue && !force {
		if winStart.Compare(zero) > 0 {
			if err := tl.checkDialogueCutViolation(zero, winStart); err != nil {
				return err
			}
		}
		if winEnd.Compare(total) < 0 {
			if err := tl.checkDialogueCutViolation(winEnd, total); err != nil {
				return err
			}
		}
	}

	tl.recordMutation()
	kept := make([]Clip, 0, len(tl.Clips))
	for _, c := range tl.Clips {
		cIn := c.TimelineIn
		cOut := c.TimelineOut()
		ovIn := maxRational(cIn, winStart)
		ovOut := minRational(cOut, winEnd)
		if ovOut.Compare(ovIn) <= 0 {
			continue
		}
		cutHead := ovIn.Sub(cIn)
		if !isCaptionTrack(c.Track) && cutHead.Compare(zero) > 0 {
			c.SourceIn = c.SourceIn.Add(cutHead)
		}
		c.TimelineIn = ovIn.Sub(winStart)
		c.Duration = ovOut.Sub(ovIn)
		kept = append(kept, c)
	}
	tl.Clips = kept

	keptRevs := make([]ShotReviewMark, 0, len(tl.ShotReviews))
	for _, r := range tl.ShotReviews {
		if r.At.Compare(winStart) >= 0 && r.At.Compare(winEnd) <= 0 {
			r.At = r.At.Sub(winStart)
			keptRevs = append(keptRevs, r)
		}
	}
	tl.ShotReviews = keptRevs

	if err := tl.ValidateInvariants(); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// TrimTimelineHead cuts cutDur off the very beginning of the timeline (e.g. "把开头裁掉2秒") and shifts everything left to 0.
func (tl *CanonicalTimeline) TrimTimelineHead(cutDur RationalTime, protectDialogue, force bool) error {
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}
	if cutDur.Compare(zero) <= 0 {
		return fmt.Errorf("%w: 裁切时长必须大于0", ErrInvalidClipBounds)
	}
	total := tl.TotalDuration()
	if cutDur.Compare(total) >= 0 {
		return fmt.Errorf("%w: 裁切时长超出或等于时间线总时长", ErrInvalidClipBounds)
	}
	return tl.KeepTimelineRange(cutDur, total, protectDialogue, force)
}

// UpdateSettings executes a settings mutation atomically with Undo/Redo snapshot support.
func (tl *CanonicalTimeline) UpdateSettings(fn func(t *CanonicalTimeline) error) error {
	if fn == nil {
		return nil
	}
	tl.recordMutation()
	if err := fn(tl); err != nil {
		tl.rollbackMutation()
		return err
	}
	effRatio := strings.TrimSpace(tl.AspectRatio)
	if effRatio == "" {
		effRatio = strings.TrimSpace(tl.Ratio)
	}
	if err := ValidateRatio(effRatio); err != nil {
		tl.rollbackMutation()
		return err
	}
	tl.bumpRevision()
	return nil
}

// OrderedVideoClips returns a copy of TrackVideo clips sorted strictly by TimelineIn.
func (tl *CanonicalTimeline) OrderedVideoClips() []Clip {
	out := make([]Clip, 0)
	for _, c := range tl.Clips {
		if c.Track == TrackVideo {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].TimelineIn.Compare(out[j].TimelineIn) < 0
	})
	return out
}

func (tl *CanonicalTimeline) placeClipLocked(clip Clip, policy OverlapPolicy, ignoreIDs map[string]bool) error {
	cIn := clip.TimelineIn
	cOut := clip.TimelineOut()
	zero := RationalTime{Value: 0, Rate: tl.effectiveRate()}

	hasConflict := false
	for _, existing := range tl.Clips {
		if existing.Track != clip.Track || existing.ID == clip.ID || ignoreIDs[existing.ID] {
			continue
		}
		if cIn.Compare(existing.TimelineOut()) < 0 && existing.TimelineIn.Compare(cOut) < 0 {
			hasConflict = true
			if policy == OverlapReject {
				return fmt.Errorf("%w：轨道 [%s] 区间 %.3fs~%.3fs 与片段 [%s] (%.3fs~%.3fs) 重叠",
					ErrTrackOverlap, clip.Track, cIn.SecondsFloat(), cOut.SecondsFloat(),
					existing.ID, existing.TimelineIn.SecondsFloat(), existing.TimelineOut().SecondsFloat())
			}
		}
	}

	if !hasConflict {
		tl.Clips = append(tl.Clips, clip)
		return nil
	}

	switch policy {
	case OverlapRipple:
		// If inserting inside the middle of an existing clip on the same track, split that clip cleanly at cIn first
		// so zero content is swallowed, then shift the right half & all downstream clips forward by clip.Duration!
		shift := clip.Duration
		splitGroups := make(map[string]string) // oldLinkGroup -> newRightGroup
		alreadyShiftedIDs := make(map[string]bool)
		next := make([]Clip, 0, len(tl.Clips)+3)
		for _, ex := range tl.Clips {
			if ex.Track == clip.Track && !ignoreIDs[ex.ID] && ex.TimelineIn.Compare(cIn) < 0 && ex.TimelineOut().Compare(cIn) > 0 {
				leftDur := cIn.Sub(ex.TimelineIn)
				rightDur := ex.Duration.Sub(leftDur)
				left := cloneClip(ex)
				left.Duration = leftDur

				right := cloneClip(ex)
				right.ID = tl.uniqueClipID(ex.ID + fmt.Sprintf("_ins%d", tl.Revision+1))
				right.TimelineIn = cIn.Add(shift)
				if !isCaptionTrack(ex.Track) {
					right.SourceIn = ex.SourceIn.Add(leftDur)
				}
				right.Duration = rightDur
				if ex.LinkGroupID != "" {
					rg := ex.LinkGroupID + fmt.Sprintf("_ins%d", tl.Revision+1)
					splitGroups[ex.LinkGroupID] = rg
					right.LinkGroupID = rg
				}
				alreadyShiftedIDs[right.ID] = true
				next = append(next, left, right)
				continue
			}
			next = append(next, ex)
		}

		// Shift overlapping/downstream clips on this track (and if TrackVideo, downstream clips on all tracks + split linked companions)
		finalClips := make([]Clip, 0, len(next)+3)
		for _, ex := range next {
			if ignoreIDs[ex.ID] || alreadyShiftedIDs[ex.ID] {
				finalClips = append(finalClips, ex)
				continue
			}
			// Handle linked companions of a clip that got split at cIn
			if newRG, wasSplit := splitGroups[ex.LinkGroupID]; wasSplit && ex.Track != clip.Track {
				if ex.TimelineIn.Compare(cIn) < 0 && ex.TimelineOut().Compare(cIn) > 0 {
					leftDur := cIn.Sub(ex.TimelineIn)
					rightDur := ex.Duration.Sub(leftDur)
					left := cloneClip(ex)
					left.Duration = leftDur
					right := cloneClip(ex)
					right.ID = tl.uniqueClipID(ex.ID + fmt.Sprintf("_ins%d", tl.Revision+1))
					right.TimelineIn = cIn.Add(shift)
					if !isCaptionTrack(ex.Track) {
						right.SourceIn = ex.SourceIn.Add(leftDur)
					}
					right.Duration = rightDur
					right.LinkGroupID = newRG
					finalClips = append(finalClips, left, right)
					continue
				}
				if ex.TimelineIn.Compare(cIn) >= 0 {
					ex.LinkGroupID = newRG
					ex.TimelineIn = ex.TimelineIn.Add(shift)
					finalClips = append(finalClips, ex)
					continue
				}
				finalClips = append(finalClips, ex)
				continue
			}

			if ex.Track == clip.Track {
				if ex.TimelineIn.Compare(cIn) >= 0 {
					ex.TimelineIn = ex.TimelineIn.Add(shift)
				}
			} else if clip.Track == TrackVideo && ex.TimelineIn.Compare(cIn) >= 0 {
				ex.TimelineIn = ex.TimelineIn.Add(shift)
			}
			finalClips = append(finalClips, ex)
		}
		if clip.Track == TrackVideo {
			tl.shiftReviewMarks(cIn, shift)
		}
		finalClips = append(finalClips, clip)
		tl.Clips = finalClips
		return nil

	case OverlapOverwrite:
		// Surgically trim/split/delete only the overlapped segments on the same track.
		next := make([]Clip, 0, len(tl.Clips)+2)
		for _, ex := range tl.Clips {
			if ex.Track != clip.Track || ignoreIDs[ex.ID] {
				next = append(next, ex)
				continue
			}
			exIn := ex.TimelineIn
			exOut := ex.TimelineOut()
			if exOut.Compare(cIn) <= 0 || exIn.Compare(cOut) >= 0 {
				// No overlap
				next = append(next, ex)
				continue
			}
			// Case 1: completely covered -> drop old clip
			if exIn.Compare(cIn) >= 0 && exOut.Compare(cOut) <= 0 {
				continue
			}
			// Case 2: old clip spans across both sides of new clip -> split into left & right remnants
			if exIn.Compare(cIn) < 0 && exOut.Compare(cOut) > 0 {
				left := cloneClip(ex)
				left.Duration = cIn.Sub(exIn)

				right := cloneClip(ex)
				right.ID = tl.uniqueClipID(ex.ID + fmt.Sprintf("_ov%d", tl.Revision+1))
				right.TimelineIn = cOut
				right.Duration = exOut.Sub(cOut)
				if !isCaptionTrack(ex.Track) {
					right.SourceIn = ex.SourceIn.Add(cOut.Sub(exIn))
				}
				if right.LinkGroupID != "" {
					right.LinkGroupID = right.LinkGroupID + fmt.Sprintf("_ov%d", tl.Revision+1)
				}
				next = append(next, left, right)
				continue
			}
			// Case 3: old clip exposed on left -> trim tail to cIn
			if exIn.Compare(cIn) < 0 && exOut.Compare(cIn) > 0 {
				ex.Duration = cIn.Sub(exIn)
				if ex.Duration.Compare(zero) > 0 {
					next = append(next, ex)
				}
				continue
			}
			// Case 4: old clip exposed on right -> trim head to cOut and advance SourceIn
			if exIn.Compare(cOut) < 0 && exOut.Compare(cOut) > 0 {
				cutHead := cOut.Sub(exIn)
				if !isCaptionTrack(ex.Track) {
					ex.SourceIn = ex.SourceIn.Add(cutHead)
				}
				ex.TimelineIn = cOut
				ex.Duration = exOut.Sub(cOut)
				if ex.Duration.Compare(zero) > 0 {
					next = append(next, ex)
				}
				continue
			}
		}
		next = append(next, clip)
		tl.Clips = next
		return nil
	}
	return nil
}

func (tl *CanonicalTimeline) normalizeAndValidateClipBounds(clip *Clip) error {
	rate := tl.effectiveRate()
	if clip.TimelineIn.Rate <= 0 {
		if clip.TimelineIn.Value == 0 {
			clip.TimelineIn.Rate = rate
		} else {
			return fmt.Errorf("%w: TimelineIn 帧率必须大于 0", ErrInvalidClipBounds)
		}
	}
	if clip.SourceIn.Rate <= 0 {
		if clip.SourceIn.Value == 0 {
			clip.SourceIn.Rate = rate
		} else {
			return fmt.Errorf("%w: SourceIn 帧率必须大于 0", ErrInvalidClipBounds)
		}
	}
	if clip.Duration.Rate <= 0 {
		return fmt.Errorf("%w: Duration 帧率必须大于 0", ErrInvalidClipBounds)
	}
	zero := RationalTime{Value: 0, Rate: rate}
	if clip.TimelineIn.Compare(zero) < 0 {
		return fmt.Errorf("%w: 禁止创建负起点片段 (%.3fs)", ErrInvalidClipBounds, clip.TimelineIn.SecondsFloat())
	}
	if clip.SourceIn.Compare(zero) < 0 {
		return fmt.Errorf("%w: 片段素材入点 SourceIn 不能为负", ErrInvalidClipBounds)
	}
	if clip.Duration.Compare(zero) <= 0 {
		return fmt.Errorf("%w: 片段时长必须大于 0", ErrInvalidClipBounds)
	}
	if clip.Speed != 0 && (math.IsNaN(clip.Speed) || math.IsInf(clip.Speed, 0) || clip.Speed < 0.25 || clip.Speed > 8.0) {
		return fmt.Errorf("%w: got %.3f", ErrInvalidSpeed, clip.Speed)
	}
	return nil
}

func (tl *CanonicalTimeline) hasSameTrackOverlap(track TrackKind, start, end RationalTime, excludeID string) bool {
	for _, c := range tl.Clips {
		if c.Track != track || (excludeID != "" && c.ID == excludeID) {
			continue
		}
		if start.Compare(c.TimelineOut()) < 0 && c.TimelineIn.Compare(end) < 0 {
			return true
		}
	}
	return false
}

func (tl *CanonicalTimeline) resolveMicroRoundingOverlaps(rate int64) {
	singleTracks := []TrackKind{TrackCaption, TrackCaptionEn, TrackBGM}
	for _, trk := range singleTracks {
		idxs := make([]int, 0)
		for i, c := range tl.Clips {
			if c.Track == trk {
				idxs = append(idxs, i)
			}
		}
		sort.SliceStable(idxs, func(i, j int) bool {
			return tl.Clips[idxs[i]].TimelineIn.Compare(tl.Clips[idxs[j]].TimelineIn) < 0
		})
		for k := 1; k < len(idxs); k++ {
			prev := &tl.Clips[idxs[k-1]]
			cur := &tl.Clips[idxs[k]]
			if cur.TimelineIn.Compare(prev.TimelineOut()) < 0 {
				if cur.TimelineIn.Compare(prev.TimelineIn) > 0 {
					prev.Duration = cur.TimelineIn.Sub(prev.TimelineIn)
				} else {
					cur.TimelineIn = prev.TimelineOut()
				}
			}
		}
	}
	_ = rate
}

func (tl *CanonicalTimeline) effectiveRate() int64 {
	if tl.BaseRate > 0 {
		return tl.BaseRate
	}
	return 30
}

func (tl *CanonicalTimeline) uniqueClipID(base string) string {
	used := make(map[string]bool, len(tl.Clips))
	for _, c := range tl.Clips {
		used[c.ID] = true
	}
	if !used[base] {
		return base
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s_%d", base, n)
		if !used[cand] {
			return cand
		}
	}
}

func (tl *CanonicalTimeline) hasLinkGroup(groupID string) bool {
	for _, c := range tl.Clips {
		if c.LinkGroupID == groupID {
			return true
		}
	}
	return false
}

func isSingleLayerTrack(t TrackKind) bool {
	return t == TrackVideo || t == TrackCaption || t == TrackCaptionEn || t == TrackBGM
}

func maxRational(a, b RationalTime) RationalTime {
	if a.Compare(b) >= 0 {
		return a
	}
	return b
}

func minRational(a, b RationalTime) RationalTime {
	if a.Compare(b) <= 0 {
		return a
	}
	return b
}

func clampNonNegative(t, zero RationalTime) RationalTime {
	if t.Compare(zero) < 0 {
		return zero
	}
	return t
}

func isInMapValues(m map[string]string, val string) (string, bool) {
	if val == "" {
		return "", false
	}
	for k, v := range m {
		if v == val {
			return k, true
		}
	}
	return "", false
}

// Undo restores the exact previous deep-copied snapshot and pushes current state onto redoStack.
func (tl *CanonicalTimeline) Undo() bool {
	if len(tl.undoStack) == 0 {
		return false
	}
	current := tl.captureSnapshot()
	tl.redoStack = append(tl.redoStack, current)
	if len(tl.redoStack) > 60 {
		tl.redoStack = tl.redoStack[1:]
	}

	prev := tl.undoStack[len(tl.undoStack)-1]
	tl.undoStack = tl.undoStack[:len(tl.undoStack)-1]
	tl.restoreSnapshot(prev)
	tl.Revision++
	tl.syncStackFlags()
	return true
}

// Redo re-applies the most recently undone deep-copied snapshot.
func (tl *CanonicalTimeline) Redo() bool {
	if len(tl.redoStack) == 0 {
		return false
	}
	current := tl.captureSnapshot()
	tl.undoStack = append(tl.undoStack, current)
	if len(tl.undoStack) > 60 {
		tl.undoStack = tl.undoStack[1:]
	}

	next := tl.redoStack[len(tl.redoStack)-1]
	tl.redoStack = tl.redoStack[:len(tl.redoStack)-1]
	tl.restoreSnapshot(next)
	tl.Revision++
	tl.syncStackFlags()
	return true
}

// Clone returns a complete deep copy of the CanonicalTimeline (excluding transient references).
func (tl *CanonicalTimeline) Clone() *CanonicalTimeline {
	raw, _ := json.Marshal(tl)
	var cp CanonicalTimeline
	_ = json.Unmarshal(raw, &cp)
	cp.undoStack = make([]timelineSnapshot, len(tl.undoStack))
	for i := range tl.undoStack {
		cp.undoStack[i] = cloneSnapshot(tl.undoStack[i])
	}
	cp.redoStack = make([]timelineSnapshot, len(tl.redoStack))
	for i := range tl.redoStack {
		cp.redoStack[i] = cloneSnapshot(tl.redoStack[i])
	}
	cp.syncStackFlags()
	return &cp
}

// ValidateInvariants prevents overlapping single-layer clips, duplicate IDs, or negative timestamps from ever corrupting a draft.
func (tl *CanonicalTimeline) ValidateInvariants() error {
	zero := RationalTime{Value: 0, Rate: 1}
	seenIDs := make(map[string]bool, len(tl.Clips))
	bySingleTrack := map[TrackKind][]Clip{
		TrackVideo:     nil,
		TrackCaption:   nil,
		TrackCaptionEn: nil,
		TrackBGM:       nil,
	}

	for _, c := range tl.Clips {
		if strings.TrimSpace(c.ID) == "" {
			return fmt.Errorf("%w: clip ID cannot be empty", ErrInvalidClipBounds)
		}
		if seenIDs[c.ID] {
			return fmt.Errorf("duplicate clip ID detected: %s", c.ID)
		}
		seenIDs[c.ID] = true

		if c.TimelineIn.Compare(zero) < 0 || c.Duration.Compare(zero) <= 0 {
			return fmt.Errorf("%w: invalid clip bounds on %s", ErrInvalidClipBounds, c.ID)
		}
		if c.SourceIn.Compare(zero) < 0 {
			return fmt.Errorf("%w: negative sourceIn on %s", ErrInvalidClipBounds, c.ID)
		}
		if c.Speed != 0 && (math.IsNaN(c.Speed) || math.IsInf(c.Speed, 0) || c.Speed < 0.25 || c.Speed > 8.0) {
			return fmt.Errorf("%w: clip %s speed %.3f", ErrInvalidSpeed, c.ID, c.Speed)
		}
		if isSingleLayerTrack(c.Track) {
			bySingleTrack[c.Track] = append(bySingleTrack[c.Track], c)
		}
	}

	for _, trk := range []TrackKind{TrackVideo, TrackCaption, TrackCaptionEn, TrackBGM} {
		list := bySingleTrack[trk]
		if len(list) < 2 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].TimelineIn.Compare(list[j].TimelineIn) < 0
		})
		for i := 1; i < len(list); i++ {
			prevOut := list[i-1].TimelineOut()
			if list[i].TimelineIn.Compare(prevOut) < 0 {
				return fmt.Errorf("%w: %s track overlap detected at clip %s (in=%dus < prevOut=%dus of %s)",
					ErrTrackOverlap, trk, list[i].ID, list[i].TimelineIn.ToJianyingMicroseconds(),
					prevOut.ToJianyingMicroseconds(), list[i-1].ID)
			}
		}
	}
	return nil
}

func (tl *CanonicalTimeline) checkDialogueCutViolation(cutStart, cutEnd RationalTime) error {
	if cutEnd.Compare(cutStart) <= 0 {
		return nil
	}
	threshMs := tl.DialogueThresholdMs
	if threshMs <= 0 {
		threshMs = 60
	}
	threshold := RationalTime{Value: threshMs, Rate: 1000}

	for _, c := range tl.Clips {
		if !isCaptionTrack(c.Track) || (strings.TrimSpace(c.Text) == "" && strings.TrimSpace(c.TextEn) == "") {
			continue
		}
		ovStart := cutStart
		if c.TimelineIn.Compare(ovStart) > 0 {
			ovStart = c.TimelineIn
		}
		ovEnd := cutEnd
		if c.TimelineOut().Compare(ovEnd) < 0 {
			ovEnd = c.TimelineOut()
		}
		if ovEnd.Compare(ovStart) > 0 {
			overlap := ovEnd.Sub(ovStart)
			if overlap.Compare(threshold) > 0 {
				preview := c.Text
				if preview == "" {
					preview = c.TextEn
				}
				return fmt.Errorf("%w：该裁切会截断已对齐台词「%s」（位于 %.2fs，截断 %dms > %dms 气口保护阈值），请改切气口或显式开启强制裁切",
					ErrDialogueProtected, preview, c.TimelineIn.SecondsFloat(), overlap.ToMilliseconds(), threshMs)
			}
		}
	}
	return nil
}

func (tl *CanonicalTimeline) findClipIndex(clipID string) int {
	for i := range tl.Clips {
		if tl.Clips[i].ID == clipID {
			return i
		}
	}
	return -1
}

func (tl *CanonicalTimeline) shiftReviewMarks(afterOrAt, delta RationalTime) {
	for i := range tl.ShotReviews {
		if tl.ShotReviews[i].At.Compare(afterOrAt) >= 0 {
			shifted := tl.ShotReviews[i].At.Add(delta)
			if shifted.Compare(RationalTime{Value: 0, Rate: 1}) < 0 {
				shifted = RationalTime{Value: 0, Rate: tl.BaseRate}
			}
			tl.ShotReviews[i].At = shifted
		}
	}
}

func (tl *CanonicalTimeline) removeAndShiftReviews(removedIn, removedOut, negDelta RationalTime) {
	kept := make([]ShotReviewMark, 0, len(tl.ShotReviews))
	for _, r := range tl.ShotReviews {
		if r.At.Compare(removedIn) >= 0 && r.At.Compare(removedOut) < 0 {
			continue
		}
		if r.At.Compare(removedOut) >= 0 {
			r.At = r.At.Add(negDelta)
		}
		kept = append(kept, r)
	}
	tl.ShotReviews = kept
}

func (tl *CanonicalTimeline) recordMutation() {
	snap := tl.captureSnapshot()
	tl.undoStack = append(tl.undoStack, snap)
	if len(tl.undoStack) > 60 {
		tl.undoStack = tl.undoStack[1:]
	}
	// New user edit invalidates forward redo history cleanly
	tl.redoStack = nil
}

// rollbackMutation restores the immediately preceding snapshot when an operation fails mid-flight,
// guaranteeing 100% atomic timeline state and clean Undo/Redo history.
func (tl *CanonicalTimeline) rollbackMutation() {
	if len(tl.undoStack) == 0 {
		return
	}
	prev := tl.undoStack[len(tl.undoStack)-1]
	tl.undoStack = tl.undoStack[:len(tl.undoStack)-1]
	tl.restoreSnapshot(prev)
	tl.syncStackFlags()
}

func (tl *CanonicalTimeline) bumpRevision() {
	tl.Revision++
	tl.syncStackFlags()
}

func (tl *CanonicalTimeline) syncStackFlags() {
	tl.UndoDepthCount = len(tl.undoStack)
	tl.RedoDepthCount = len(tl.redoStack)
	tl.CanUndoFlag = tl.UndoDepthCount > 0
	tl.CanRedoFlag = tl.RedoDepthCount > 0
}

func cloneClip(c Clip) Clip {
	cp := c
	cp.TextStyle = CloneSubtitleLineStylePtr(c.TextStyle)
	cp.TextStyleL2 = CloneSubtitleLineStylePtr(c.TextStyleL2)
	return cp
}

func cloneClips(src []Clip) []Clip {
	out := make([]Clip, len(src))
	for i := range src {
		out[i] = cloneClip(src[i])
	}
	return out
}

func (tl *CanonicalTimeline) captureSnapshot() timelineSnapshot {
	clipsCopy := cloneClips(tl.Clips)
	reviewsCopy := make([]ShotReviewMark, len(tl.ShotReviews))
	copy(reviewsCopy, tl.ShotReviews)
	dupsCopy := make([]DuplicateDecisionRecord, len(tl.DuplicateRecords))
	copy(dupsCopy, tl.DuplicateRecords)
	return timelineSnapshot{
		Name:                    tl.Name,
		Ratio:                   tl.Ratio,
		AspectRatio:             tl.AspectRatio,
		CanvasWidth:             tl.CanvasWidth,
		CanvasHeight:            tl.CanvasHeight,
		SubtitleStyle:           CloneSubtitleStyleConfigPtr(tl.SubtitleStyle),
		Language:                tl.Language,
		BaseRate:                tl.BaseRate,
		FPSNum:                  tl.FPSNum,
		FPSDen:                  tl.FPSDen,
		Quality2K:               tl.Quality2K,
		ProtectDialogue:         tl.ProtectDialogue,
		DialogueThresholdMs:     tl.DialogueThresholdMs,
		FramingZoom:             tl.FramingZoom,
		VoiceGainDB:             tl.VoiceGainDB,
		CaptionSize:             tl.CaptionSize,
		StripPunctuation:        tl.StripPunctuation,
		SeparateBilingualTracks: tl.SeparateBilingualTracks,
		GlobalSpeed:             tl.GlobalSpeed,
		Clips:                   clipsCopy,
		ShotReviews:             reviewsCopy,
		DuplicateRecords:        dupsCopy,
	}
}

func cloneSnapshot(s timelineSnapshot) timelineSnapshot {
	cp := s
	cp.SubtitleStyle = CloneSubtitleStyleConfigPtr(s.SubtitleStyle)
	cp.Clips = cloneClips(s.Clips)
	cp.ShotReviews = make([]ShotReviewMark, len(s.ShotReviews))
	copy(cp.ShotReviews, s.ShotReviews)
	cp.DuplicateRecords = make([]DuplicateDecisionRecord, len(s.DuplicateRecords))
	copy(cp.DuplicateRecords, s.DuplicateRecords)
	return cp
}

func (tl *CanonicalTimeline) restoreSnapshot(s timelineSnapshot) {
	cp := cloneSnapshot(s)
	tl.Name = cp.Name
	tl.Ratio = cp.Ratio
	tl.AspectRatio = cp.AspectRatio
	tl.CanvasWidth = cp.CanvasWidth
	tl.CanvasHeight = cp.CanvasHeight
	tl.SubtitleStyle = cp.SubtitleStyle
	tl.Language = cp.Language
	tl.BaseRate = cp.BaseRate
	tl.FPSNum = cp.FPSNum
	tl.FPSDen = cp.FPSDen
	tl.Quality2K = cp.Quality2K
	tl.ProtectDialogue = cp.ProtectDialogue
	tl.DialogueThresholdMs = cp.DialogueThresholdMs
	tl.FramingZoom = cp.FramingZoom
	tl.VoiceGainDB = cp.VoiceGainDB
	tl.CaptionSize = cp.CaptionSize
	tl.StripPunctuation = cp.StripPunctuation
	tl.SeparateBilingualTracks = cp.SeparateBilingualTracks
	tl.GlobalSpeed = cp.GlobalSpeed
	tl.Clips = cp.Clips
	tl.ShotReviews = cp.ShotReviews
	tl.DuplicateRecords = cp.DuplicateRecords
}

// FormatSubtitleLine cleans a single-language subtitle string following Huahua's broadcast subtitle spec:
// - When stripPunct is true:
//   1. Removes English contraction apostrophes inside words (don't -> dont).
//   2. Converts decimal dots between digits (e.g. 3.14 -> "3点14" when CJK is present, or "3 point 14" for English).
//   3. Strips punctuation characters while keeping single spaces between ASCII words.
func FormatSubtitleLine(text string, stripPunct bool) string {
	if !stripPunct {
		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		out := make([]string, 0, len(lines))
		for _, l := range lines {
			f := strings.Join(strings.Fields(l), " ")
			if f != "" {
				out = append(out, f)
			}
		}
		return strings.Join(out, "\n")
	}

	hasCJK := false
	for _, r := range text {
		if r >= 0x3400 && r <= 0x9FFF {
			hasCJK = true
			break
		}
	}

	runes := []rune(strings.ReplaceAll(text, "\r\n", "\n"))
	// Pass 1: handle apostrophes inside ASCII words & decimal points between digits
	pass1 := make([]rune, 0, len(runes)+8)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if (ch == '\'' || ch == '’') && i > 0 && i+1 < len(runes) && isASCIILetter(runes[i-1]) && isASCIILetter(runes[i+1]) {
			continue
		}
		if (ch == '.' || ch == '．') && i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]) {
			if hasCJK {
				pass1 = append(pass1, '点')
			} else {
				pass1 = append(pass1, []rune(" point ")...)
			}
			continue
		}
		pass1 = append(pass1, ch)
	}

	// Pass 2: strip remaining Unicode punctuation
	pass2 := make([]rune, 0, len(pass1))
	for i := 0; i < len(pass1); i++ {
		ch := pass1[i]
		if ch == '\n' {
			pass2 = append(pass2, ch)
			continue
		}
		if unicode.IsPunct(ch) || ch == '～' || ch == '~' {
			if i > 0 && i+1 < len(pass1) && isASCIIAlnum(pass1[i-1]) && isASCIIAlnum(pass1[i+1]) {
				pass2 = append(pass2, ' ')
			}
			continue
		}
		pass2 = append(pass2, ch)
	}

	lines := strings.Split(string(pass2), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		f := strings.Join(strings.Fields(l), " ")
		if f != "" {
			out = append(out, f)
		}
	}
	return strings.Join(out, "\n")
}

// ComposeCaptionText renders Chinese, English, or Bilingual caption text according to language ("zh"|"en"|"both").
func ComposeCaptionText(zh, en, language string, stripPunct bool) string {
	zhClean := FormatSubtitleLine(zh, stripPunct)
	enClean := FormatSubtitleLine(en, stripPunct)
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "en":
		if enClean != "" {
			return enClean
		}
		return zhClean
	case "both":
		if zhClean != "" && enClean != "" {
			return zhClean + "\n" + enClean
		}
		if zhClean != "" {
			return zhClean
		}
		return enClean
	default: // "zh"
		if zhClean != "" {
			return zhClean
		}
		return enClean
	}
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isASCIIAlnum(r rune) bool {
	return isASCIILetter(r) || (r >= '0' && r <= '9')
}
