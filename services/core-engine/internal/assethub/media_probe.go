package assethub

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"net/http"
	"path/filepath"
	"strings"
)

type probedMediaMeta struct {
	MIMEType    string
	Format      string
	Width       int
	Height      int
	DurationSec float64
	SampleRate  int
	Channels    int
}

var imageExtMIME = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".bmp":  "image/bmp",
	".svg":  "image/svg+xml",
	".avif": "image/avif",
}

var voiceExtMIME = map[string]string{
	".wav":  "audio/wav",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".flac": "audio/flac",
	".ogg":  "audio/ogg",
	".aac":  "audio/aac",
	".webm": "audio/webm",
	".opus": "audio/opus",
}

var videoExtMIME = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
}

// DetectAssetKindByExt classifies a filename extension as "image", "voice", "video", or "".
func DetectAssetKindByExt(filename string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	if _, ok := imageExtMIME[ext]; ok {
		return KindImage
	}
	if _, ok := voiceExtMIME[ext]; ok {
		return KindVoice
	}
	if _, ok := videoExtMIME[ext]; ok {
		return KindVideo
	}
	return ""
}

func probeMediaBytes(kind, filename, hintedMIME string, data []byte, hintedDuration float64) (probedMediaMeta, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	meta := probedMediaMeta{
		MIMEType: strings.TrimSpace(hintedMIME),
		Format:   strings.TrimPrefix(ext, "."),
	}

	switch kind {
	case KindImage:
		if mime, ok := imageExtMIME[ext]; ok {
			meta.MIMEType = mime
		} else if meta.MIMEType == "" || !strings.HasPrefix(strings.ToLower(meta.MIMEType), "image/") {
			return meta, newAssetError(http.StatusUnsupportedMediaType, ErrCodeUnsupportedMedia,
				"仅支持 PNG / JPG / WEBP / GIF / BMP / SVG 格式图片", map[string]string{"filename": filename})
		}
		if meta.Format == "" {
			meta.Format = strings.TrimPrefix(meta.MIMEType, "image/")
		}
		// Probe PNG / JPEG / GIF dimensions via Go stdlib
		if cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			meta.Width = cfg.Width
			meta.Height = cfg.Height
			if fmtName != "" {
				meta.Format = fmtName
			}
		} else if w, h, ok := probeWebPDimensions(data); ok {
			meta.Width = w
			meta.Height = h
			meta.Format = "webp"
		}
		return meta, nil

	case KindVoice:
		if mime, ok := voiceExtMIME[ext]; ok {
			meta.MIMEType = mime
		} else if meta.MIMEType == "" || !strings.HasPrefix(strings.ToLower(meta.MIMEType), "audio/") {
			return meta, newAssetError(http.StatusUnsupportedMediaType, ErrCodeUnsupportedMedia,
				"仅支持 WAV / MP3 / M4A / FLAC / OGG / AAC / WEBM 格式声音音频", map[string]string{"filename": filename})
		}
		if meta.Format == "" {
			meta.Format = strings.TrimPrefix(meta.MIMEType, "audio/")
		}
		if dur, sr, ch, ok := probeWAVMetadata(data); ok {
			meta.DurationSec = dur
			meta.SampleRate = sr
			meta.Channels = ch
			meta.Format = "wav"
		} else if dur, sr, ch, ok := probeFLACMetadata(data); ok {
			meta.DurationSec = dur
			meta.SampleRate = sr
			meta.Channels = ch
			meta.Format = "flac"
		} else if hintedDuration > 0 {
			meta.DurationSec = math.Round(hintedDuration*100) / 100
		} else if len(data) > 0 {
			// Rough conservative fallback for compressed audio (~128kbps = 16KB/s) when client didn't pass duration
			est := float64(len(data)) / 16000.0
			if est < 0.5 {
				est = 0.5
			}
			meta.DurationSec = math.Round(est*10) / 10
		}
		if hintedDuration > 0 && meta.DurationSec <= 0 {
			meta.DurationSec = math.Round(hintedDuration*100) / 100
		}
		return meta, nil

	case KindVideo:
		if mime, ok := videoExtMIME[ext]; ok {
			meta.MIMEType = mime
		} else if meta.MIMEType == "" || !strings.HasPrefix(strings.ToLower(meta.MIMEType), "video/") {
			return meta, newAssetError(http.StatusUnsupportedMediaType, ErrCodeUnsupportedMedia,
				"仅支持 MP4 / MOV / WEBM / MKV 格式视频", map[string]string{"filename": filename})
		}
		if meta.Format == "" {
			meta.Format = strings.TrimPrefix(meta.MIMEType, "video/")
		}
		if hintedDuration > 0 {
			meta.DurationSec = math.Round(hintedDuration*100) / 100
		}
		return meta, nil

	default:
		return meta, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "不支持的资产类型，必须为 image、voice 或 video", nil)
	}
}

// probeWebPDimensions parses VP8/VP8L/VP8X WebP headers in pure Go without external libraries.
func probeWebPDimensions(b []byte) (int, int, bool) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(b[12:16])
	switch chunk {
	case "VP8X":
		if len(b) < 30 {
			return 0, 0, false
		}
		w := int(b[24]) | int(b[25])<<8 | int(b[26])<<16
		h := int(b[27]) | int(b[28])<<8 | int(b[29])<<16
		return w + 1, h + 1, w >= 0 && h >= 0
	case "VP8 ":
		if len(b) < 30 {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(b[26:28])) & 0x3fff
		h := int(binary.LittleEndian.Uint16(b[28:30])) & 0x3fff
		return w, h, w > 0 && h > 0
	case "VP8L":
		if len(b) < 25 || b[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}

// probeWAVMetadata parses RIFF/WAVE fmt and data chunks for exact sample rate, channels, and duration.
func probeWAVMetadata(b []byte) (durationSec float64, sampleRate int, channels int, ok bool) {
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, 0, 0, false
	}
	var byteRate uint32
	var dataSize uint32
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := binary.LittleEndian.Uint32(b[pos+4 : pos+8])
		pos += 8
		if pos+int(size) > len(b) {
			if id == "data" && pos < len(b) {
				dataSize = uint32(len(b) - pos)
			}
			break
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				channels = int(binary.LittleEndian.Uint16(b[pos+2 : pos+4]))
				sampleRate = int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
				byteRate = binary.LittleEndian.Uint32(b[pos+8 : pos+12])
			}
		case "data":
			dataSize = size
		}
		pos += int(size)
		if size%2 == 1 {
			pos++
		}
	}
	if byteRate == 0 || sampleRate == 0 {
		return 0, 0, 0, false
	}
	dur := float64(dataSize) / float64(byteRate)
	return math.Round(dur*100) / 100, sampleRate, channels, true
}

// probeFLACMetadata parses FLAC STREAMINFO block for exact sample rate, channels, and duration.
func probeFLACMetadata(b []byte) (durationSec float64, sampleRate int, channels int, ok bool) {
	if len(b) < 42 || string(b[0:4]) != "fLaC" {
		return 0, 0, 0, false
	}
	blockType := b[4] & 0x7f
	if blockType != 0 {
		return 0, 0, 0, false
	}
	// STREAMINFO starts at byte 8 (34 bytes); sampleRate/channels/totalSamples live at bytes 18..25
	v := binary.BigEndian.Uint64(b[18:26])
	sampleRate = int((v >> 44) & 0xfffff)
	channels = int((v>>41)&0x7) + 1
	totalSamples := v & 0xfffffffff
	if sampleRate <= 0 {
		return 0, 0, 0, false
	}
	dur := float64(totalSamples) / float64(sampleRate)
	return math.Round(dur*100) / 100, sampleRate, channels, true
}

func inferAspectRatio(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	r := float64(w) / float64(h)
	switch {
	case math.Abs(r-16.0/9.0) < 0.08:
		return "16:9"
	case math.Abs(r-9.0/16.0) < 0.08:
		return "9:16"
	case math.Abs(r-1.0) < 0.06:
		return "1:1"
	case math.Abs(r-3.0/4.0) < 0.06:
		return "3:4"
	case math.Abs(r-4.0/3.0) < 0.06:
		return "4:3"
	case math.Abs(r-2.35) < 0.12:
		return "2.35:1"
	default:
		return ""
	}
}

// generateStarterArtworkPNG renders a crisp stylized reference PNG (pure Go, zero external deps)
// so built-in showcase image assets immediately render real, downloadable, canvas-importable artwork.
func generateStarterArtworkPNG(variant string, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	switch variant {
	case "character":
		// Three-panel character turnaround reference sheet palette (Front / Side / Back silhouettes + color swatches)
		for y := 0; y < h; y++ {
			ty := float64(y) / float64(h)
			for x := 0; x < w; x++ {
				tx := float64(x) / float64(w)
				// Warm celadon-ivory studio backdrop gradient
				r := uint8(242 - ty*26 + math.Sin(tx*3.14)*8)
				g := uint8(236 - ty*22 + math.Cos(ty*2.5)*6)
				b := uint8(226 - ty*12)
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		// Subtle 3-column turnaround guide frames
		pad := 28
		gap := 18
		colW := (w - pad*2 - gap*2) / 3
		frameTop := 36
		frameBot := h - 72
		accentCols := []color.RGBA{
			{R: 58, G: 112, B: 118, A: 255}, // 黛青
			{R: 196, G: 138, B: 74, A: 255}, // 鎏金
			{R: 138, G: 84, B: 102, A: 255}, // 胭脂
		}
		for i := 0; i < 3; i++ {
			x0 := pad + i*(colW+gap)
			x1 := x0 + colW
			fillRect(img, x0, frameTop, x1, frameBot, color.RGBA{R: 252, G: 249, B: 244, A: 255})
			drawBorder(img, x0, frameTop, x1, frameBot, color.RGBA{R: 214, G: 204, B: 190, A: 255}, 2)
			// Stylized character silhouette + flowing hanfu cape inside each view
			cx := (x0 + x1) / 2
			headY := frameTop + (frameBot-frameTop)/4
			headR := colW / 6
			fillCircle(img, cx, headY, headR, color.RGBA{R: 52, G: 44, B: 54, A: 255})
			fillCircle(img, cx, headY+3, headR-5, color.RGBA{R: 248, G: 224, B: 208, A: 255})
			// Flowing robe trapezoid
			robeTop := headY + headR + 6
			robeBot := frameBot - 22
			for y := robeTop; y < robeBot; y++ {
				p := float64(y-robeTop) / float64(robeBot-robeTop)
				halfW := int(float64(colW)*0.16 + p*float64(colW)*0.24)
				c := accentCols[i]
				// Soft vertical shading
				shade := 0.85 + 0.15*math.Sin(p*3.14)
				rc := color.RGBA{
					R: uint8(math.Min(255, float64(c.R)*shade)),
					G: uint8(math.Min(255, float64(c.G)*shade)),
					B: uint8(math.Min(255, float64(c.B)*shade)),
					A: 255,
				}
				fillRect(img, cx-halfW, y, cx+halfW, y+1, rc)
			}
			// Golden waist sash
			sashY := robeTop + (robeBot-robeTop)/3
			fillRect(img, cx-colW/5, sashY, cx+colW/5, sashY+8, color.RGBA{R: 222, G: 168, B: 82, A: 255})
		}
		// Bottom palette swatch strip (color consistency reference)
		swatches := []color.RGBA{
			{R: 58, G: 112, B: 118, A: 255},
			{R: 222, G: 168, B: 82, A: 255},
			{R: 248, G: 224, B: 208, A: 255},
			{R: 52, G: 44, B: 54, A: 255},
			{R: 138, G: 84, B: 102, A: 255},
		}
		sw := 52
		for idx, swCol := range swatches {
			sx := pad + idx*(sw+12)
			fillRect(img, sx, h-52, sx+sw, h-24, swCol)
			drawBorder(img, sx, h-52, sx+sw, h-24, color.RGBA{R: 180, G: 170, B: 158, A: 255}, 1)
		}

	default:
		// Cyberpunk neon rainy alley cinematic scene atmosphere card
		horizon := int(float64(h) * 0.62)
		for y := 0; y < h; y++ {
			ty := float64(y) / float64(h)
			for x := 0; x < w; x++ {
				tx := float64(x) / float64(w)
				if y < horizon {
					r := uint8(16 + ty*42 + math.Pow(math.Max(0, 1-math.Abs(tx-0.5)*2), 2)*52)
					g := uint8(20 + ty*28 + math.Sin(tx*3.14)*24)
					b := uint8(46 + ty*68)
					img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
				} else {
					// Wet asphalt neon reflection
					dist := float64(y-horizon) / float64(h-horizon)
					wave := math.Sin(float64(y)*0.35+tx*18) * 14
					r := uint8(clampF(18+dist*26+(1-math.Abs(tx-0.32)*2.6)*95+wave, 12, 240))
					g := uint8(clampF(20+dist*22+(1-math.Abs(tx-0.68)*2.6)*110+wave, 14, 240))
					b := uint8(clampF(38+dist*35+(1-math.Abs(tx-0.5)*1.8)*120, 24, 255))
					img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
				}
			}
		}
		// City silhouette towers + glowing neon signs
		towers := [][4]int{
			{0, 60, w / 5, horizon},
			{w / 5, 110, w*2/5 - 30, horizon},
			{w*3/5 + 30, 95, w * 4 / 5, horizon},
			{w * 4 / 5, 45, w, horizon},
		}
		for _, t := range towers {
			fillRect(img, t[0], t[1], t[2], t[3], color.RGBA{R: 14, G: 16, B: 30, A: 255})
			// Lit apartment windows
			for wy := t[1] + 18; wy < t[3]-24; wy += 24 {
				for wx := t[0] + 14; wx < t[2]-18; wx += 22 {
					if (wx+wy)%3 == 0 {
						fillRect(img, wx, wy, wx+10, wy+12, color.RGBA{R: 250, G: 196, B: 112, A: 255})
					}
				}
			}
		}
		// Magenta & cyan holographic neon signs
		fillRect(img, w/5+10, horizon-135, w/5+72, horizon-78, color.RGBA{R: 238, G: 72, B: 148, A: 255})
		fillRect(img, w*3/5-48, horizon-150, w*3/5+22, horizon-96, color.RGBA{R: 48, G: 218, B: 232, A: 255})
		// Distant glowing moon/portal halo at vanishing point
		fillCircle(img, w/2, horizon-68, 42, color.RGBA{R: 255, G: 176, B: 96, A: 220})
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// generateStarterWAV creates a clean, warm, musical PCM WAV sample (pure Go) so built-in
// voice/SFX showcase assets immediately play smoothly in HTML5 <audio> and Canvas audio nodes.
func generateStarterWAV(variant string, durationSec float64) []byte {
	const sampleRate = 24000
	const channels = 1
	const bitsPerSample = 16
	numSamples := int(float64(sampleRate) * durationSec)
	pcm := make([]byte, numSamples*2)

	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		var sample float64
		if variant == "sfx" {
			// Cinematic suspense riser + warm low impact whoosh
			env := math.Exp(-t*1.15) * math.Min(1.0, t*18.0)
			sub := math.Sin(2*math.Pi*(95.0-t*22.0)*t) * 0.55
			shimmer := math.Sin(2*math.Pi*440.0*t) * math.Exp(-t*2.4) * 0.20
			fifth := math.Sin(2*math.Pi*659.25*t) * math.Exp(-t*2.8) * 0.14
			sample = (sub + shimmer + fifth) * env
		} else {
			// Pleasant warm vocal-formant-like harmonic melody chord progression
			notes := []float64{261.63, 329.63, 392.00, 493.88}
			seg := int(t / (durationSec / float64(len(notes))))
			if seg >= len(notes) {
				seg = len(notes) - 1
			}
			f0 := notes[seg]
			localT := t - float64(seg)*(durationSec/float64(len(notes)))
			segLen := durationSec / float64(len(notes))
			env := math.Sin(math.Pi * math.Min(1.0, localT/segLen))
			vibrato := 1.0 + 0.004*math.Sin(2*math.Pi*5.2*t)
			s1 := math.Sin(2*math.Pi*f0*vibrato*t) * 0.42
			s2 := math.Sin(2*math.Pi*f0*2.0*vibrato*t) * 0.18
			s3 := math.Sin(2*math.Pi*f0*3.0*vibrato*t) * 0.07
			sample = (s1 + s2 + s3) * env * 0.85
		}
		if sample > 0.98 {
			sample = 0.98
		} else if sample < -0.98 {
			sample = -0.98
		}
		v := int16(sample * 32767.0)
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], uint16(v))
	}

	var buf bytes.Buffer
	dataLen := uint32(len(pcm))
	byteRate := uint32(sampleRate * channels * bitsPerSample / 8)
	blockAlign := uint16(channels * bitsPerSample / 8)

	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, byteRate)
	_ = binary.Write(&buf, binary.LittleEndian, blockAlign)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(bitsPerSample))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataLen)
	buf.Write(pcm)
	return buf.Bytes()
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func drawBorder(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA, thick int) {
	fillRect(img, x0, y0, x1, y0+thick, c)
	fillRect(img, x0, y1-thick, x1, y1, c)
	fillRect(img, x0, y0, x0+thick, y1, c)
	fillRect(img, x1-thick, y0, x1, y1, c)
}

func fillCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	b := img.Bounds()
	r2 := r * r
	for y := cy - r; y <= cy+r; y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		dy := y - cy
		for x := cx - r; x <= cx+r; x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			dx := x - cx
			if dx*dx+dy*dy <= r2 {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
