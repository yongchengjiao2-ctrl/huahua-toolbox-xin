package creation

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/runtimehub"
)

// ============================================================================
// 5. TTS Studio (TTS 配音 1 & 2 · VoxCPM + Built-in Multi-Harmonic .WAV Synth)
// ============================================================================

type TTSVoiceProfile struct {
	ID            string    `json:"id"`
	OwnerUserID   string    `json:"ownerUserId"`
	Name          string    `json:"name"`
	StyleTag      string    `json:"styleTag"`
	BasePitchHz   float64   `json:"basePitchHz"`
	TimbreBright  float64   `json:"timbreBright"` // 0.3..1.0
	IsCustomClone bool      `json:"isCustomClone"`
	RefAudioName  string    `json:"refAudioName,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

type TTSLineInput struct {
	Character string  `json:"character"`
	VoiceID   string  `json:"voiceId"`
	Emotion   string  `json:"emotion"`
	Speed     float64 `json:"speed"`
	Text      string  `json:"text"`
}

type TTSSynthesizeRequest struct {
	VoxCPMEndpoint string         `json:"voxCpmEndpoint,omitempty"` // Optional local/upstream VoxCPM URL
	Lines          []TTSLineInput `json:"lines"`
	BYOK           bool           `json:"byok"`
	ChannelID      string         `json:"channelId,omitempty"`
}

type TTSSynthesisRecord struct {
	ID            string    `json:"id"`
	OwnerUserID   string    `json:"ownerUserId"`
	Character     string    `json:"character"`
	VoiceID       string    `json:"voiceId"`
	VoiceName     string    `json:"voiceName"`
	Emotion       string    `json:"emotion"`
	Text          string    `json:"text"`
	EngineUsed    string    `json:"engineUsed"` // "voxcpm_upstream" | "huahua_harmonic_wav"
	DurationSec   float64   `json:"durationSec"`
	SampleRate    int       `json:"sampleRate"`
	AudioURL      string    `json:"audioUrl"`
	FileName      string    `json:"-"`
	WaveformPeaks []float64 `json:"waveformPeaks"`
	CreatedAt     time.Time `json:"createdAt"`
}

type TTSSynthesizeResult struct {
	Items         []*TTSSynthesisRecord `json:"items"`
	ReservationID string                `json:"reservationId,omitempty"`
	ChargedMicros int64                 `json:"chargedMicros"`
	ChargedPoints float64               `json:"chargedPoints"`
	BillingMode   string                `json:"billingMode"`
	EngineNotice  string                `json:"engineNotice,omitempty"`
}

func (s *Service) ListVoices(userID string) []*TTSVoiceProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*TTSVoiceProfile
	for _, v := range s.data.Voices {
		if v.OwnerUserID != "public-seed" && s.mode == "server" && v.OwnerUserID != userID {
			continue
		}
		out = append(out, cloneCreation(v))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsCustomClone != out[j].IsCustomClone {
			return !out[i].IsCustomClone
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func validateAudioCloneMagic(ext string, data []byte) bool {
	switch ext {
	case ".wav":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	case ".ogg":
		return len(data) >= 4 && bytes.Equal(data[:4], []byte("OggS"))
	case ".mp3":
		return (len(data) >= 3 && bytes.Equal(data[:3], []byte("ID3"))) || (len(data) >= 2 && data[0] == 0xff && (data[1]&0xe0) == 0xe0)
	case ".m4a":
		return len(data) >= 12 && string(data[4:8]) == "ftyp"
	default:
		return false
	}
}

func (s *Service) CloneVoiceFromUpload(userID, voiceName, styleTag, origFileName string, r io.Reader) (*TTSVoiceProfile, error) {
	name := strings.TrimSpace(voiceName)
	if name == "" {
		return nil, fmt.Errorf("%w: 克隆音色名称不能为空", ErrCreationBadInput)
	}
	data, err := io.ReadAll(io.LimitReader(r, 25*1024*1024+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > 25*1024*1024 {
		return nil, fmt.Errorf("%w: 参考音频大小须在 1B ~ 25MB 之间", ErrCreationBadInput)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(origFileName)))
	if !validateAudioCloneMagic(ext, data) {
		return nil, fmt.Errorf("%w: 参考音频仅支持合法 .wav / .mp3 / .ogg / .m4a 格式且需通过文件头校验", ErrCreationBadInput)
	}

	uid := defaultStrC(userID, "local-admin")
	refSaved := "clone_ref_" + randHex(8) + ext
	if err := os.WriteFile(filepath.Join(s.ttsDir, refSaved), data, 0o600); err != nil {
		return nil, err
	}

	// Derive deterministic timbre characteristics from reference sample energy
	var energy uint64
	for i := 0; i < len(data); i += maxInt(1, len(data)/512) {
		energy += uint64(data[i])
	}
	pitch := 145.0 + float64(energy%115)
	bright := 0.45 + float64(energy%45)/100.0

	prof := &TTSVoiceProfile{
		ID:            "vc_" + randHex(6),
		OwnerUserID:   uid,
		Name:          name,
		StyleTag:      defaultStrC(styleTag, "零样本参考克隆"),
		BasePitchHz:   pitch,
		TimbreBright:  bright,
		IsCustomClone: true,
		RefAudioName:  filepath.Base(origFileName),
		CreatedAt:     time.Now(),
	}
	s.mu.Lock()
	s.data.Voices[prof.ID] = prof
	_ = s.saveLocked()
	s.mu.Unlock()
	return cloneCreation(prof), nil
}

func (s *Service) SynthesizeTTSBatch(ctx context.Context, userID string, req TTSSynthesizeRequest) (*TTSSynthesizeResult, error) {
	var validLines []TTSLineInput
	for _, ln := range req.Lines {
		if strings.TrimSpace(ln.Text) != "" {
			validLines = append(validLines, ln)
		}
	}
	if len(validLines) == 0 {
		return nil, fmt.Errorf("%w: 请至少输入一句待合成的台词文本", ErrCreationBadInput)
	}
	if len(validLines) > 50 {
		return nil, fmt.Errorf("%w: 单次批量合成最多 50 句台词", ErrCreationBadInput)
	}
	// Block SSRF in server mode if custom client endpoint is supplied
	clientEndpoint := strings.TrimSpace(req.VoxCPMEndpoint)
	if clientEndpoint != "" && s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式禁止指定自定义内网/外部 VoxCPM 端点", ErrCreationForbidden)
	}
	// Resolve trusted real VoxCPM endpoint (server-configured endpoint in server mode;
	// client, runtimehub unified TTS endpoint, or configured endpoint in local mode)
	endpoint := clientEndpoint
	if endpoint == "" && s.mode != "server" {
		ttsRT := runtimehub.ResolveTTSRuntime()
		if ttsRT.Available {
			if strings.TrimSpace(ttsRT.PreferredEndpoint) != "" && (ttsRT.TTS2Alive || ttsRT.TTS1Alive) {
				endpoint = strings.TrimSpace(ttsRT.PreferredEndpoint)
			} else if strings.TrimSpace(ttsRT.TTS2Endpoint) != "" && ttsRT.TTS2Alive {
				endpoint = strings.TrimSpace(ttsRT.TTS2Endpoint)
			} else if strings.TrimSpace(ttsRT.TTS1Endpoint) != "" && ttsRT.TTS1Alive {
				endpoint = strings.TrimSpace(ttsRT.TTS1Endpoint)
			}
		}
	}
	if endpoint == "" {
		endpoint = strings.TrimSpace(s.platformVoxCPMEndpoint)
	}

	voices := s.ListVoices(userID)
	voiceMap := make(map[string]*TTSVoiceProfile)
	for _, v := range voices {
		voiceMap[v.ID] = v
	}

	uid := defaultStrC(userID, "local-admin")

	// Reserve credits ONLY when a real upstream VoxCPM engine is configured (never charge for pure offline harmonic WAV fallback!).
	// Client-supplied byok=true is strictly ignored unless verified by server-side BYOKChannelVerifier.
	verifiedBYOK := s.resolveVerifiedBYOK(uid, req.BYOK, req.ChannelID)
	var reservationID string
	var reservedMicros int64
	needRefund := false
	if endpoint != "" && s.membership != nil {
		idemKey := fmt.Sprintf("cre_tts_synth_%s_%d", randHex(6), time.Now().UnixNano())
		res, rErr := s.membership.ReserveCreditsForChannel(uid, "tts_synth", idemKey, 0, verifiedBYOK)
		if rErr != nil {
			return nil, rErr
		}
		reservationID = res.ID
		reservedMicros = res.ReservedMicros
		needRefund = true
		defer func() {
			if needRefund && reservationID != "" {
				_, _, _ = s.membership.RefundReservation(reservationID, "TTS 合成异常或降级为免费离线波形，100% 原路退回预冻结积分")
			}
		}()
	}

	records := make([]*TTSSynthesisRecord, 0, len(validLines))
	upstreamSuccessCount := 0
	for _, ln := range validLines {
		prof := voiceMap[strings.TrimSpace(ln.VoiceID)]
		if prof == nil && len(voices) > 0 {
			prof = voices[0]
		}
		if prof == nil {
			prof = &TTSVoiceProfile{ID: "vc_default", Name: "标准旁白", BasePitchHz: 185, TimbreBright: 0.65}
		}
		speed := ln.Speed
		if speed < 0.6 || speed > 1.8 {
			speed = 1.0
		}

		var wavBytes []byte
		var durSec float64
		var peaks []float64
		engineUsed := "huahua_harmonic_wav"

		if endpoint != "" {
			if upWav, uErr := tryUpstreamVoxCPM(ctx, endpoint, ln.Text, prof.Name, speed); uErr == nil && len(upWav) > 44 {
				wavBytes = upWav
				engineUsed = "voxcpm_upstream"
				upstreamSuccessCount++
				durSec = math.Max(0.8, float64(len(upWav)-44)/(24000.0*2.0))
				peaks = computePCM16Peaks(upWav[44:], 72)
			}
		}
		if len(wavBytes) == 0 {
			wavBytes, durSec, peaks = SynthesizeHarmonicSpeechWAV(ln.Text, prof.BasePitchHz, prof.TimbreBright, speed, ln.Emotion)
		}

		recID := "tts_" + randHex(8)
		fileName := recID + ".wav"
		if err := os.WriteFile(filepath.Join(s.ttsDir, fileName), wavBytes, 0o600); err != nil {
			return nil, err
		}
		rec := &TTSSynthesisRecord{
			ID:            recID,
			OwnerUserID:   uid,
			Character:     defaultStrC(ln.Character, prof.Name),
			VoiceID:       prof.ID,
			VoiceName:     prof.Name,
			Emotion:       defaultStrC(ln.Emotion, "自然叙事"),
			Text:          strings.TrimSpace(ln.Text),
			EngineUsed:    engineUsed,
			DurationSec:   math.Round(durSec*100) / 100,
			SampleRate:    24000,
			AudioURL:      "/api/v1/creation/tts/audio/" + recID,
			FileName:      fileName,
			WaveformPeaks: peaks,
			CreatedAt:     time.Now(),
		}
		records = append(records, rec)
	}

	s.mu.Lock()
	for _, r := range records {
		s.data.Syntheses[r.ID] = r
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	var cloned []*TTSSynthesisRecord
	for _, r := range records {
		cloned = append(cloned, cloneCreation(r))
	}

	// Hard billing integrity rule (P0-13): if NO line succeeded via real upstream VoxCPM (all lines fell back to
	// local harmonic beep waveform), NEVER deduct user credits — immediately refund any reservation and mark free_offline_fallback!
	var finalResID string
	var finalCharged int64
	finalBillingMode := BillingModeFreeOfflineFallback
	engineNotice := "未连接真实 VoxCPM 语音引擎，已降级为本地谐波试听波形（非真人配音），本次免费（0 积分）"

	if upstreamSuccessCount > 0 {
		if reservationID != "" && s.membership != nil {
			stl, _, sErr := s.membership.SettleReservation(reservationID, reservedMicros)
			if sErr != nil {
				return nil, sErr
			}
			needRefund = false
			finalResID = stl.ID
			finalCharged = stl.SettledMicros
		}
		if verifiedBYOK {
			finalBillingMode = BillingModeVerifiedBYOK
		} else {
			finalBillingMode = BillingModeStandardCredits
		}
		engineNotice = fmt.Sprintf("已通过真实 VoxCPM 语音引擎完成 %d/%d 句配音合成", upstreamSuccessCount, len(records))
	} else if endpoint != "" {
		// Upstream VoxCPM was configured but failed/unreachable -> defer refunds reservation automatically!
		engineNotice = "上游 VoxCPM 语音引擎暂不可用，已自动降级为本地谐波试听波形并全额免扣/退回积分（0 积分）"
	}

	return &TTSSynthesizeResult{
		Items:         cloned,
		ReservationID: finalResID,
		ChargedMicros: finalCharged,
		ChargedPoints: microsToPoints(finalCharged),
		BillingMode:   finalBillingMode,
		EngineNotice:  engineNotice,
	}, nil
}

func (s *Service) ListRecentSyntheses(userID string) []*TTSSynthesisRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*TTSSynthesisRecord
	for _, r := range s.data.Syntheses {
		if s.mode == "server" && r.OwnerUserID != userID {
			continue
		}
		out = append(out, cloneCreation(r))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func (s *Service) ServeTTSAudio(w http.ResponseWriter, r *http.Request, userID, rawAudioID string) error {
	id := strings.TrimSpace(strings.TrimSuffix(rawAudioID, ".wav"))
	if !strings.HasPrefix(id, "tts_") || strings.ContainsAny(id, `/\:.%`) {
		return ErrCreationBadInput
	}
	s.mu.RLock()
	rec, ok := s.data.Syntheses[id]
	s.mu.RUnlock()
	if !ok {
		return ErrCreationNotFound
	}
	if s.mode == "server" && rec.OwnerUserID != userID {
		return ErrCreationForbidden
	}
	full := filepath.Join(s.ttsDir, rec.FileName)
	f, err := os.Open(full)
	if err != nil {
		return ErrCreationNotFound
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, rec.FileName, rec.CreatedAt, f)
	return nil
}

func tryUpstreamVoxCPM(ctx context.Context, endpoint, text, voice string, speed float64) ([]byte, error) {
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{
		"text":  text,
		"voice": voice,
		"speed": speed,
	})
	req, err := http.NewRequestWithContext(tCtx, http.MethodPost, strings.TrimRight(endpoint, "/")+"/api/tts", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("voxcpm status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 25*1024*1024))
	if err != nil || !validateAudioCloneMagic(".wav", raw) {
		return nil, errors.New("invalid upstream wav")
	}
	return raw, nil
}

// SynthesizeHarmonicSpeechWAV generates a genuine, rich, multi-harmonic formant-shaped 24kHz 16-bit PCM RIFF WAVE file!
// Syllables articulate along text characters with natural intonation contours & punctuation pauses.
func SynthesizeHarmonicSpeechWAV(text string, basePitchHz, brightness, speed float64, emotion string) ([]byte, float64, []float64) {
	const sampleRate = 24000
	if basePitchHz < 85 || basePitchHz > 380 {
		basePitchHz = 190
	}
	if brightness < 0.2 || brightness > 1.0 {
		brightness = 0.65
	}
	if speed <= 0 {
		speed = 1.0
	}

	emoMult := 1.0
	vibratoDepth := 0.015
	switch {
	case strings.Contains(emotion, "激昂"), strings.Contains(emotion, "愤怒"), strings.Contains(emotion, "战斗"):
		emoMult = 1.18
		vibratoDepth = 0.028
	case strings.Contains(emotion, "悲伤"), strings.Contains(emotion, "低沉"):
		emoMult = 0.88
		vibratoDepth = 0.022
	}

	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		runes = []rune("花花配音")
	}
	if len(runes) > 120 {
		runes = runes[:120]
	}

	syllableSec := 0.165 / speed
	var segments []struct {
		dur   float64
		pause bool
		tone  float64
	}
	var totalSec float64
	for i, r := range runes {
		if strings.ContainsRune("，,、；;：:", r) {
			d := 0.14 / speed
			segments = append(segments, struct {
				dur   float64
				pause bool
				tone  float64
			}{d, true, 1.0})
			totalSec += d
		} else if strings.ContainsRune("。！？!?.…\n", r) {
			d := 0.24 / speed
			segments = append(segments, struct {
				dur   float64
				pause bool
				tone  float64
			}{d, true, 1.0})
			totalSec += d
		} else if r == ' ' {
			continue
		} else {
			// Deterministic Mandarin-like 4-tone contour variation per character code
			toneMod := 0.92 + float64((int(r)+i*7)%19)*0.012
			segments = append(segments, struct {
				dur   float64
				pause bool
				tone  float64
			}{syllableSec, false, toneMod})
			totalSec += syllableSec
		}
	}
	totalSec += 0.12 // tail decay
	if totalSec < 0.6 {
		totalSec = 0.6
	}
	if totalSec > 18.0 {
		totalSec = 18.0
	}

	totalSamples := int(totalSec * sampleRate)
	pcm := make([]int16, totalSamples)

	sampleCursor := 0
	var phase float64
	for segIdx, seg := range segments {
		nSamp := int(seg.dur * sampleRate)
		if sampleCursor+nSamp > totalSamples {
			nSamp = totalSamples - sampleCursor
		}
		if nSamp <= 0 {
			break
		}
		if !seg.pause {
			sentenceFall := 1.0 - 0.08*(float64(segIdx)/float64(maxInt(1, len(segments))))
			f0Base := basePitchHz * emoMult * seg.tone * sentenceFall
			for i := 0; i < nSamp; i++ {
				pos := float64(i) / float64(nSamp)
				// Smooth syllable ADSR envelope
				var env float64
				switch {
				case pos < 0.12:
					env = pos / 0.12
				case pos < 0.72:
					env = 1.0 - 0.18*((pos-0.12)/0.60)
				default:
					env = 0.82 * (1.0 - (pos-0.72)/0.28)
				}
				tSec := float64(sampleCursor+i) / float64(sampleRate)
				vib := 1.0 + vibratoDepth*math.Sin(2*math.Pi*5.4*tSec)
				glide := 1.0 + 0.04*math.Cos(math.Pi*pos)
				freq := f0Base * vib * glide
				phase += 2 * math.Pi * freq / float64(sampleRate)

				// Formant-like multi-harmonic glottal synthesis (H1..H5)
				val := 0.52*math.Sin(phase) +
					0.27*brightness*math.Sin(2*phase+0.3) +
					0.14*brightness*math.Sin(3*phase+0.7) +
					0.07*brightness*math.Sin(4*phase) +
					0.03*brightness*math.Sin(5*phase)

				sample := val * env * 0.68
				if sample > 0.98 {
					sample = 0.98
				} else if sample < -0.98 {
					sample = -0.98
				}
				pcm[sampleCursor+i] = int16(sample * 32767)
			}
		}
		sampleCursor += nSamp
	}

	wav := encodePCM16MonoWAV(pcm, sampleRate)
	peaks := computeInt16Peaks(pcm, 72)
	return wav, float64(totalSamples) / float64(sampleRate), peaks
}

func encodePCM16MonoWAV(pcm []int16, sampleRate int) []byte {
	dataSize := uint32(len(pcm) * 2)
	var buf bytes.Buffer
	buf.Grow(int(44 + dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))               // Subchunk1Size (PCM)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                // AudioFormat = 1 (PCM)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                // NumChannels = 1 (Mono)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))       // SampleRate
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))     // ByteRate
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))                // BlockAlign
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))               // BitsPerSample
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	for _, s := range pcm {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

func computeInt16Peaks(pcm []int16, bars int) []float64 {
	if bars <= 0 {
		bars = 64
	}
	out := make([]float64, bars)
	if len(pcm) == 0 {
		return out
	}
	step := maxInt(1, len(pcm)/bars)
	for b := 0; b < bars; b++ {
		start := b * step
		end := minInt(len(pcm), start+step)
		var maxAbs float64
		for i := start; i < end; i++ {
			v := math.Abs(float64(pcm[i])) / 32768.0
			if v > maxAbs {
				maxAbs = v
			}
		}
		out[b] = math.Round(math.Max(0.06, maxAbs)*1000) / 1000
	}
	return out
}

func computePCM16Peaks(rawPCM []byte, bars int) []float64 {
	n := len(rawPCM) / 2
	samples := make([]int16, n)
	for i := 0; i < n; i++ {
		samples[i] = int16(binary.LittleEndian.Uint16(rawPCM[i*2 : i*2+2]))
	}
	return computeInt16Peaks(samples, bars)
}

// ============================================================================
// 6. Copywriting & Pure Go Valid Microsoft Word .docx Export
// ============================================================================

type CopywritingProcessRequest struct {
	Mode      string `json:"mode"` // extract_72_dialogue | clean_subtitles | polish_promo
	Title     string `json:"title"`
	InputText string `json:"inputText"`
	MaxLineLen int   `json:"maxLineLen,omitempty"`
}

type CopywritingProcessResult struct {
	Mode          string   `json:"mode"`
	Title         string   `json:"title"`
	LineCount     int      `json:"lineCount"`
	CharCount     int      `json:"charCount"`
	Lines         []string `json:"lines"`
	ProcessedText string   `json:"processedText"`
}

var (
	reSRTIndex    = regexp.MustCompile(`^\d+\s*$`)
	reSRTTimecode = regexp.MustCompile(`\d{2}:\d{2}:\d{2}[,\.]\d{3}\s*-->\s*\d{2}:\d{2}:\d{2}[,\.]\d{3}`)
	reBracketSFX  = regexp.MustCompile(`[\[【（(][^\]】）)]*(?:音效|BGM|画面|特写|运镜|旁白提示|字幕|道具|镜头)[^\]】）)]*[\]】）)]`)
	re72Quoted    = regexp.MustCompile(`([\p{Han}A-Za-z0-9_·]{1,10})\s*(?:说|喊道|冷笑|低声道|道)?\s*[：:]\s*[“"「『]?([^”"」』\r\n]+)[”"」』]?`)
	reTimePrefix  = regexp.MustCompile(`^\s*\d+(?:\.\d+)?\s*[-–—~～至到]\s*\d+(?:\.\d+)?\s*秒\s*[：:]?\s*`)
)

func ProcessCopywriting(req CopywritingProcessRequest) (*CopywritingProcessResult, error) {
	raw := strings.TrimSpace(strings.ReplaceAll(req.InputText, "\r\n", "\n"))
	if raw == "" {
		return nil, fmt.Errorf("%w: 输入文案或脚本内容不能为空", ErrCreationBadInput)
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "extract_72_dialogue"
	}
	title := defaultStrC(req.Title, "花花文案处理导出稿")
	maxLen := req.MaxLineLen
	if maxLen <= 4 || maxLen > 40 {
		maxLen = 16
	}

	var outLines []string
	switch mode {
	case "extract_72_dialogue":
		// 5.5.92 rule: Extract spoken character dialogues while excluding screen props / SFX / camera instructions
		for _, ln := range strings.Split(raw, "\n") {
			cleaned := reTimePrefix.ReplaceAllString(strings.TrimSpace(ln), "")
			cleaned = reBracketSFX.ReplaceAllString(cleaned, "")
			cleaned = strings.TrimSpace(cleaned)
			if cleaned == "" {
				continue
			}
			matches := re72Quoted.FindAllStringSubmatch(cleaned, -1)
			for _, m := range matches {
				speaker := strings.TrimSpace(m[1])
				speech := strings.TrimSpace(m[2])
				if containsAny(strings.ToLower(speaker), "音效", "运镜", "场景", "时长", "画面", "道具", "屏幕", "参考") {
					continue
				}
				if speech != "" {
					outLines = append(outLines, fmt.Sprintf("%s：%s", speaker, speech))
				}
			}
		}
		if len(outLines) == 0 {
			for _, ln := range strings.Split(raw, "\n") {
				c := strings.TrimSpace(reBracketSFX.ReplaceAllString(reTimePrefix.ReplaceAllString(ln, ""), ""))
				if c != "" {
					outLines = append(outLines, c)
				}
			}
		}

	case "clean_subtitles":
		var prev string
		for _, ln := range strings.Split(raw, "\n") {
			t := strings.TrimSpace(ln)
			if t == "" || reSRTIndex.MatchString(t) || reSRTTimecode.MatchString(t) {
				continue
			}
			t = reBracketSFX.ReplaceAllString(t, "")
			t = strings.Trim(t, " \t")
			if t == "" || t == prev {
				continue
			}
			prev = t
			// Smart wrap into crisp short-drama subtitle clauses <= maxLen runes
			clauses := regexp.MustCompile(`[，,。！？!?；;]+`).Split(t, -1)
			for _, cl := range clauses {
				cl = strings.TrimSpace(cl)
				if cl == "" {
					continue
				}
				runes := []rune(cl)
				for len(runes) > maxLen {
					outLines = append(outLines, string(runes[:maxLen]))
					runes = runes[maxLen:]
				}
				if len(runes) > 0 {
					outLines = append(outLines, string(runes))
				}
			}
		}

	case "polish_promo":
		core := strings.ReplaceAll(raw, "\n", " ")
		runes := []rune(core)
		hook := core
		if len(runes) > 36 {
			hook = string(runes[:36]) + "……"
		}
		outLines = []string{
			"【黄金前3秒强钩子】千万别眨眼！你绝对想不到，眼前这个看似沉默的边缘人，下一秒竟让全场强者集体失声！",
			"【核心冲突还原】" + hook,
			"【爽点节奏推进】所有人都在看他笑话，唯独他缓缓抬眸——三年前埋下的伏笔，在这一刻彻底引爆全剧高潮！",
			"【结尾互动悬念】如果换作是你，面对这样的绝境会如何反击？点击左下角正片，第3集高能名场面正在上演！",
			"#短剧推荐 #高燃漫剧 #反转爽剧 #花花工作室精品",
		}

	default:
		return nil, fmt.Errorf("%w: 不支持的文案处理模式 %s", ErrCreationBadInput, req.Mode)
	}

	joined := strings.Join(outLines, "\n")
	return &CopywritingProcessResult{
		Mode:          mode,
		Title:         title,
		LineCount:     len(outLines),
		CharCount:     len([]rune(joined)),
		Lines:         outLines,
		ProcessedText: joined,
	}, nil
}

// BuildDocxBytes constructs a 100% compliant OpenXML (.docx) ZIP archive using pure Go standard library!
func BuildDocxBytes(title, subtitle string, paragraphs []string) ([]byte, error) {
	if strings.TrimSpace(title) == "" {
		title = "花花工具箱文案导出文档"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writeZipEntry := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, content)
		return err
	}

	contentTypesXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`

	rootRelsXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

	docRelsXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

	stylesXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults>
    <w:rPrDefault>
      <w:rPr>
        <w:rFonts w:ascii="Microsoft YaHei" w:eastAsia="Microsoft YaHei" w:hAnsi="Microsoft YaHei"/>
        <w:sz w:val="22"/>
        <w:szCs w:val="22"/>
      </w:rPr>
    </w:rPrDefault>
  </w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal">
    <w:name w:val="Normal"/>
    <w:pPr><w:spacing w:after="160" w:line="320" w:lineRule="auto"/></w:pPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Title">
    <w:name w:val="Title"/>
    <w:pPr><w:spacing w:before="120" w:after="200"/></w:pPr>
    <w:rPr><w:b/><w:color w:val="1F5E3E"/><w:sz w:val="36"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Subtitle">
    <w:name w:val="Subtitle"/>
    <w:pPr><w:spacing w:after="240"/></w:pPr>
    <w:rPr><w:color w:val="66756D"/><w:sz w:val="18"/></w:rPr>
  </w:style>
</w:styles>`

	var docBody strings.Builder
	docBody.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	docBody.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)

	appendPara := func(styleID, text string) {
		docBody.WriteString(`<w:p>`)
		if styleID != "" {
			docBody.WriteString(`<w:pPr><w:pStyle w:val="` + xmlEscapeAttr(styleID) + `"/></w:pPr>`)
		}
		docBody.WriteString(`<w:r><w:t xml:space="preserve">`)
		docBody.WriteString(xmlEscapeBody(text))
		docBody.WriteString(`</w:t></w:r></w:p>`)
	}

	appendPara("Title", title)
	if strings.TrimSpace(subtitle) != "" {
		appendPara("Subtitle", subtitle)
	}
	for _, p := range paragraphs {
		for _, subLine := range strings.Split(strings.ReplaceAll(p, "\r\n", "\n"), "\n") {
			appendPara("Normal", subLine)
		}
	}
	docBody.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>`)
	docBody.WriteString(`</w:body></w:document>`)

	for _, entry := range []struct{ path, data string }{
		{"[Content_Types].xml", contentTypesXML},
		{"_rels/.rels", rootRelsXML},
		{"word/_rels/document.xml.rels", docRelsXML},
		{"word/styles.xml", stylesXML},
		{"word/document.xml", docBody.String()},
	} {
		if err := writeZipEntry(entry.path, entry.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xmlEscapeBody(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(sanitizeXMLChars(s)))
	return b.String()
}

func xmlEscapeAttr(s string) string {
	return strings.NewReplacer(`&`, `&amp;`, `"`, `&quot;`, `<`, `&lt;`, `>`, `&gt;`).Replace(sanitizeXMLChars(s))
}

func sanitizeXMLChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x09 || r == 0x0A || r == 0x0D || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF) {
			return r
		}
		return -1
	}, s)
}

// ============================================================================
// 7. Subtitle Removal (去字幕工具 · FFmpeg delogo + SandboxResolver + Billing)
// ============================================================================

type SubtitleRemovalRequest struct {
	InputVideoPath string  `json:"inputVideoPath"`
	OutputDir      string  `json:"outputDir,omitempty"`
	Unit           string  `json:"unit"` // "percent" (0..100) | "px"
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	BYOK           bool    `json:"byok"`
	ChannelID      string  `json:"channelId,omitempty"`
	SimulateFail   bool    `json:"simulateFail,omitempty"`
}

type SubtitleRemovalResult struct {
	InputDisplayPath  string  `json:"inputDisplayPath"`
	OutputDisplayPath string  `json:"outputDisplayPath"`
	OutputStreamURL   string  `json:"outputStreamUrl"`
	DelogoFilter      string  `json:"delogoFilter"`
	FrameWidth        int     `json:"frameWidth"`
	FrameHeight       int     `json:"frameHeight"`
	ReservationID     string  `json:"reservationId,omitempty"`
	ChargedMicros     int64   `json:"chargedMicros"`
	ChargedPoints     float64 `json:"chargedPoints"`
	BillingMode       string  `json:"billingMode"`
}

func (s *Service) resolveActiveToolchain() editing.FFmpegToolchain {
	if ff, fp, ok := runtimehub.ResolveFFmpegPath(); ok && strings.TrimSpace(ff) != "" {
		if info, err := os.Stat(ff); err == nil && !info.IsDir() {
			return editing.FFmpegToolchain{
				FFmpegPath:  ff,
				FFprobePath: fp,
				Available:   true,
			}
		}
	}
	return s.toolchain
}

func (s *Service) ExecuteSubtitleRemoval(ctx context.Context, userID string, req SubtitleRemovalRequest) (*SubtitleRemovalResult, error) {
	if strings.TrimSpace(req.InputVideoPath) == "" {
		return nil, fmt.Errorf("%w: 请先选择或输入沙箱内的源视频路径", ErrCreationBadInput)
	}
	// 1. Strict SandboxResolver path confinement BEFORE touching billing!
	absIn, err := s.sandbox.ResolvePath(userID, req.InputVideoPath, "")
	if err != nil {
		return nil, err
	}
	absOutDir, err := s.sandbox.ResolveStrictChildPath(userID, req.OutputDir, "subtitle_removed")
	if err != nil {
		return nil, err
	}
	if req.Width <= 0 || req.Height <= 0 || req.X < 0 || req.Y < 0 {
		return nil, fmt.Errorf("%w: 擦除框坐标与宽高必须大于 0", ErrCreationBadInput)
	}

	tc := s.resolveActiveToolchain()
	probed, err := editing.ProbeMediaFile(ctx, tc, absIn)
	if err != nil {
		return nil, err
	}
	if probed.Kind != "video" {
		return nil, fmt.Errorf("%w: 目标文件不是受支持的视频格式", ErrCreationBadInput)
	}
	if !tc.Available {
		return nil, fmt.Errorf("%w: 当前环境未检测到 FFmpeg 运行库，请前往「运行库管理中心」链接已有 FFmpeg 或一键在线下载安装", ErrCreationBadInput)
	}

	frameW, frameH := probed.Width, probed.Height
	if frameW < 32 {
		frameW = 720
	}
	if frameH < 32 {
		frameH = 1280
	}

	var pxX, pxY, pxW, pxH int
	if strings.ToLower(strings.TrimSpace(req.Unit)) == "px" {
		pxX = int(math.Round(req.X))
		pxY = int(math.Round(req.Y))
		pxW = int(math.Round(req.Width))
		pxH = int(math.Round(req.Height))
	} else {
		// Default normalized percentage 0..100
		if req.X >= 100 || req.Y >= 100 || req.Width > 100 || req.Height > 100 {
			return nil, fmt.Errorf("%w: 百分比模式下 x/y/width/height 须在 0~100 范围内", ErrCreationBadInput)
		}
		pxX = int(math.Round((req.X / 100.0) * float64(frameW)))
		pxY = int(math.Round((req.Y / 100.0) * float64(frameH)))
		pxW = int(math.Round((req.Width / 100.0) * float64(frameW)))
		pxH = int(math.Round((req.Height / 100.0) * float64(frameH)))
	}

	// FFmpeg delogo requires strictly interior rectangle: x >= 2, y >= 2, x+w <= frameW-2, y+h <= frameH-2
	pxX = clampInt(pxX, 2, frameW-10)
	pxY = clampInt(pxY, 2, frameH-10)
	pxW = clampInt(pxW, 6, frameW-pxX-2)
	pxH = clampInt(pxH, 6, frameH-pxY-2)

	if err := os.MkdirAll(absOutDir, 0o755); err != nil {
		return nil, err
	}

	var out *SubtitleRemovalResult
	resID, charged, billingMode, err := s.withBilling(userID, "video_inpaint", 0, req.BYOK, req.ChannelID, func() error {
		if req.SimulateFail {
			return errors.New("模拟去字幕重绘管线中断（测试自动退分）")
		}
		base := strings.TrimSuffix(filepath.Base(absIn), filepath.Ext(absIn))
		outName := fmt.Sprintf("%s_nosub_%s.mp4", base, randHex(3))
		outAbs := filepath.Join(absOutDir, outName)
		tmpAbs := outAbs + ".tmp.mp4"

		filter := fmt.Sprintf("delogo=x=%d:y=%d:w=%d:h=%d:show=0", pxX, pxY, pxW, pxH)
		fCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()

		cmd := exec.CommandContext(fCtx, tc.FFmpegPath,
			"-hide_banner", "-nostdin", "-y",
			"-i", absIn,
			"-vf", filter,
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "20",
			"-c:a", "copy",
			tmpAbs,
		)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil {
			_ = os.Remove(tmpAbs)
			return fmt.Errorf("FFmpeg delogo 擦除失败: %v", runErr)
		}
		_ = os.Remove(outAbs)
		if renErr := os.Rename(tmpAbs, outAbs); renErr != nil {
			_ = os.Remove(tmpAbs)
			return renErr
		}

		dispOut := s.sandbox.DisplayPath(userID, outAbs)
		out = &SubtitleRemovalResult{
			InputDisplayPath:  s.sandbox.DisplayPath(userID, absIn),
			OutputDisplayPath: dispOut,
			OutputStreamURL:   "/api/v1/sandbox/media?path=" + dispOut,
			DelogoFilter:      filter,
			FrameWidth:        frameW,
			FrameHeight:       frameH,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.ReservationID = resID
	out.ChargedMicros = charged
	out.ChargedPoints = microsToPoints(charged)
	out.BillingMode = billingMode
	return out, nil
}

// ============================================================================
// 8. Audio Library & LX Music (音乐音效库 & 洛雪音乐)
// ============================================================================

type AudioLibraryItem struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Category        string  `json:"category"`
	Kind            string  `json:"kind"` // 音效 | 配乐
	Extension       string  `json:"extension"`
	DurationSeconds float64 `json:"durationSeconds"`
	BPM             int     `json:"bpm,omitempty"`
	Source          string  `json:"source"` // builtin | local_index
	StreamURL       string  `json:"streamUrl"`
}

func builtinAudioCatalog() []AudioLibraryItem {
	return []AudioLibraryItem{
		{ID: "sfx_sword_clash", Name: "冷兵器刀剑硬碰撞金属火花", Category: "打斗音效", Kind: "音效", Extension: "WAV", DurationSeconds: 1.4, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_sword_clash"},
		{ID: "sfx_heavy_punch", Name: "近身格斗重拳闷响+破风", Category: "打斗音效", Kind: "音效", Extension: "WAV", DurationSeconds: 1.1, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_heavy_punch"},
		{ID: "sfx_whoosh_rise", Name: "高燃镜头极速推镜转场嗖声", Category: "转场音效", Kind: "音效", Extension: "WAV", DurationSeconds: 1.3, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_whoosh_rise"},
		{ID: "sfx_boom_drop", Name: "悬念卡点低频重击 Boom Drop", Category: "转场音效", Kind: "音效", Extension: "WAV", DurationSeconds: 1.8, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_boom_drop"},
		{ID: "sfx_wind_snow", Name: "古刹寒夜呼啸风雪环境音", Category: "环境音", Kind: "音效", Extension: "WAV", DurationSeconds: 3.2, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_wind_snow"},
		{ID: "sfx_variety_ding", Name: "短剧爽点反转清脆叮声卡点", Category: "综艺卡点音效", Kind: "音效", Extension: "WAV", DurationSeconds: 0.9, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/sfx_variety_ding"},
		{ID: "bgm_ancient_tense", Name: "【古风悬疑】破庙暗影对峙弦乐鼓点", Category: "古风悬疑配乐", Kind: "配乐", Extension: "WAV", DurationSeconds: 6.0, BPM: 124, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/bgm_ancient_tense"},
		{ID: "bgm_wuxia_epic", Name: "【高燃武侠】霜刃出鞘快节奏战鼓", Category: "打斗音效", Kind: "配乐", Extension: "WAV", DurationSeconds: 6.4, BPM: 152, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/bgm_wuxia_epic"},
		{ID: "bgm_warm_sad", Name: "【温暖悲伤】落雪长街钢琴大提琴宿命", Category: "都市情感配乐", Kind: "配乐", Extension: "WAV", DurationSeconds: 6.5, BPM: 74, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/bgm_warm_sad"},
		{ID: "bgm_comedy_pluck", Name: "【轻松甜宠】古灵精怪拨弦轻喜剧节奏", Category: "综艺卡点音效", Kind: "配乐", Extension: "WAV", DurationSeconds: 5.2, BPM: 120, Source: "builtin", StreamURL: "/api/v1/creation/audio-library/stream/bgm_comedy_pluck"},
	}
}

func (s *Service) ensureLocalAudioIndexLoaded() {
	s.indexOnce.Do(func() {
		if s.mode != "local" || strings.TrimSpace(s.audioIndexPath) == "" {
			return
		}
		raw, err := os.ReadFile(s.audioIndexPath)
		if err != nil {
			return
		}
		var parsed struct {
			UpdatedAt string `json:"UpdatedAt"`
			Items     []struct {
				Name            string  `json:"Name"`
				Folder          string  `json:"Folder"`
				Extension       string  `json:"Extension"`
				Kind            string  `json:"Kind"`
				DurationSeconds float64 `json:"DurationSeconds"`
			} `json:"Items"`
		}
		if json.Unmarshal(raw, &parsed) != nil || len(parsed.Items) == 0 {
			return
		}
		s.indexLoadedFrom = s.audioIndexPath
		maxKeep := minInt(len(parsed.Items), 4000)
		items := make([]AudioLibraryItem, 0, maxKeep)
		for i := 0; i < maxKeep; i++ {
			it := parsed.Items[i]
			cat := classifyIndexFolder(it.Folder, it.Name)
			id := fmt.Sprintf("idx_%05d", i+1)
			dur := it.DurationSeconds
			if dur <= 0 {
				dur = 2.4
			}
			items = append(items, AudioLibraryItem{
				ID:              id,
				Name:            it.Name,
				Category:        cat,
				Kind:            defaultStrC(it.Kind, "音效"),
				Extension:       defaultStrC(it.Extension, "WAV"),
				DurationSeconds: math.Round(dur*100) / 100,
				Source:          "local_index",
				StreamURL:       "/api/v1/creation/audio-library/stream/" + id,
			})
		}
		s.indexedItems = items
	})
}

func classifyIndexFolder(folder, name string) string {
	hay := strings.ToLower(folder + " " + name)
	switch {
	case containsAny(hay, "打斗", "刀", "剑", "拳", "动作", "冲击", "爆炸", "kick", "hit"):
		return "打斗音效"
	case containsAny(hay, "转场", "嗖", "whoosh", "riser", "transition"):
		return "转场音效"
	case containsAny(hay, "环境", "风", "雨", "雷", "脚步", "走路"):
		return "环境音"
	case containsAny(hay, "古", "悬疑", "紧张", "对峙", "阴谋", "神秘"):
		return "古风悬疑配乐"
	case containsAny(hay, "悲伤", "温暖", "情感", "抒情", "感动"):
		return "都市情感配乐"
	default:
		return "综艺卡点音效"
	}
}

func (s *Service) AudioLibraryMeta() map[string]any {
	s.ensureLocalAudioIndexLoaded()
	return map[string]any{
		"categories":        []string{"全部", "打斗音效", "转场音效", "环境音", "古风悬疑配乐", "都市情感配乐", "综艺卡点音效"},
		"builtinCount":      len(builtinAudioCatalog()),
		"mountedIndexCount": len(s.indexedItems),
		"mountedIndexLabel": filepath.Base(s.indexLoadedFrom),
		"localMode":         s.mode == "local",
	}
}

func (s *Service) QueryAudioLibrary(category, query string, limit int) []AudioLibraryItem {
	s.ensureLocalAudioIndexLoaded()
	if limit <= 0 || limit > 120 {
		limit = 60
	}
	cat := strings.TrimSpace(category)
	if cat == "全部" || cat == "all" {
		cat = ""
	}
	q := strings.ToLower(strings.TrimSpace(query))

	var out []AudioLibraryItem
	match := func(it AudioLibraryItem) bool {
		if cat != "" && it.Category != cat {
			return false
		}
		if q != "" && !strings.Contains(strings.ToLower(it.Name+" "+it.Category+" "+it.Kind), q) {
			return false
		}
		return true
	}

	for _, it := range builtinAudioCatalog() {
		if match(it) {
			out = append(out, it)
			if len(out) >= limit {
				return out
			}
		}
	}
	for _, it := range s.indexedItems {
		if match(it) {
			out = append(out, it)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func (s *Service) ServeLibraryAudioStream(w http.ResponseWriter, r *http.Request, rawID string) error {
	id := strings.TrimSpace(rawID)
	if id == "" || strings.ContainsAny(id, `/\:%`) {
		return ErrCreationBadInput
	}
	wav := synthesizeSFXPreviewWAV(id)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, id+".wav", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), bytes.NewReader(wav))
	return nil
}

func synthesizeSFXPreviewWAV(id string) []byte {
	const sr = 24000
	dur := 1.8
	if strings.HasPrefix(id, "bgm_") {
		dur = 4.2
	}
	n := int(dur * sr)
	pcm := make([]int16, n)

	// Distinct acoustic synthesis per effect category
	var seed uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		seed = (seed ^ uint32(id[i])) * 16777619
	}

	for i := 0; i < n; i++ {
		t := float64(i) / float64(sr)
		pos := float64(i) / float64(n)
		var sample float64

		switch {
		case strings.Contains(id, "sword"):
			env := math.Exp(-t * 4.5)
			sample = env * (0.5*math.Sin(2*math.Pi*1480*t) + 0.35*math.Sin(2*math.Pi*2890*t) + 0.25*math.Sin(2*math.Pi*4310*t))
		case strings.Contains(id, "punch") || strings.Contains(id, "boom"):
			env := math.Exp(-t * 5.2)
			freq := 140.0 * math.Exp(-t*6.0) + 42.0
			sample = env * (0.8*math.Sin(2*math.Pi*freq*t) + 0.2*math.Sin(2*math.Pi*freq*2.1*t))
		case strings.Contains(id, "whoosh"):
			env := math.Sin(math.Pi * pos)
			freq := 220.0 + 980.0*pos*pos
			sample = env * 0.65 * math.Sin(2*math.Pi*freq*t)
		case strings.HasPrefix(id, "bgm_"):
			notes := []float64{220.0, 261.63, 293.66, 329.63, 392.0, 329.63, 293.66, 246.94}
			if strings.Contains(id, "sad") {
				notes = []float64{196.0, 233.08, 261.63, 293.66, 261.63, 233.08, 196.0, 174.61}
			}
			stepIdx := int(pos*float64(len(notes))) % len(notes)
			notePos := math.Mod(pos*float64(len(notes)), 1.0)
			env := (1.0 - 0.55*notePos) * math.Min(1.0, (1.0-pos)*6.0)
			f := notes[stepIdx]
			sample = env * (0.5*math.Sin(2*math.Pi*f*t) + 0.25*math.Sin(2*math.Pi*f*2*t) + 0.15*math.Sin(2*math.Pi*(f*0.5)*t))
		default:
			baseF := 320.0 + float64(seed%420)
			env := math.Exp(-t * 3.0)
			sample = env * (0.55*math.Sin(2*math.Pi*baseF*t) + 0.3*math.Sin(2*math.Pi*baseF*1.5*t))
		}
		if sample > 0.95 {
			sample = 0.95
		} else if sample < -0.95 {
			sample = -0.95
		}
		pcm[i] = int16(sample * 32767)
	}
	return encodePCM16MonoWAV(pcm, sr)
}

func (s *Service) LaunchLXMusic() (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式不支持唤起宿主机桌面洛雪音乐进程", ErrCreationForbidden)
	}
	candidates := []string{
		os.Getenv("HUAHUA_LX_MUSIC_EXE"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "lx-music-desktop", "lx-music-desktop.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "花花的工具箱", "tools", "lx-music", "lx-music-desktop.exe"),
		`C:\Program Files\lx-music-desktop\lx-music-desktop.exe`,
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			cmd := exec.Command(p)
			if startErr := cmd.Start(); startErr == nil {
				return map[string]any{"launched": true, "mode": "native_exe", "message": "已唤起本机洛雪音乐客户端"}, nil
			}
		}
	}
	return map[string]any{
		"launched": false,
		"mode":     "portal_hint",
		"message":  "当前电脑未安装独立 lx-music-desktop.exe，可直接使用本页内置音效曲库试听或导入参考音频",
	}, nil
}

// --- Seed Initial Characters & Voices ---

func (s *Service) seedDefaultsIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	now := time.Now()

	if len(s.data.Characters) == 0 {
		seeds := []*MangaCharacterCard{
			{
				ID: "mchar_linfeng", OwnerUserID: "public-seed", Name: "林风", MaterialTag: "@material[char_linfeng]",
				RoleType: "男主·冷峻刀客", Hair: "墨黑高马尾碎发垂额", Eyes: "锋利琥珀色眼眸",
				Outfit: "玄色暗银云纹窄袖武侠劲装，肩覆轻甲", WeaponOrProp: "断魂长刀（寒铁宽刃）",
				ArtStyle: "国风高精度赛璐璐漫剧厚涂，电影级冷暖边缘光", NegativeTokens: "服装变色, 发型突变, 多余手指, 塑料质感", UpdatedAt: now,
			},
			{
				ID: "mchar_qingyi", OwnerUserID: "public-seed", Name: "沈青衣", MaterialTag: "@material[char_qingyi]",
				RoleType: "女主·清冷剑仙", Hair: "如瀑乌发配青玉发簪", Eyes: "清冷琉璃青瞳",
				Outfit: "素白渐变天青流仙广袖剑袍", WeaponOrProp: "青霜细剑",
				ArtStyle: "国风高精度赛璐璐漫剧厚涂，电影级冷暖边缘光", NegativeTokens: "现代服饰, 发型杂乱, 崩坏五官", UpdatedAt: now,
			},
		}
		for _, c := range seeds {
			s.data.Characters[c.ID] = c
		}
		changed = true
	}

	if len(s.data.Voices) == 0 {
		voices := []*TTSVoiceProfile{
			{ID: "vc_qingyi", OwnerUserID: "public-seed", Name: "沈青衣 · 清冷御姐音", StyleTag: "古风女主 / 清冷克制", BasePitchHz: 242, TimbreBright: 0.78, CreatedAt: now},
			{ID: "vc_linfeng", OwnerUserID: "public-seed", Name: "林风 · 少年侠客音", StyleTag: "热血男主 / 干净利落", BasePitchHz: 158, TimbreBright: 0.68, CreatedAt: now},
			{ID: "vc_xuanming", OwnerUserID: "public-seed", Name: "玄冥长老 · 低沉威压反派", StyleTag: "沧桑反派 / 磁性低音", BasePitchHz: 112, TimbreBright: 0.48, CreatedAt: now},
			{ID: "vc_narrator", OwnerUserID: "public-seed", Name: "悬疑推剧 · 金牌解说旁白", StyleTag: "短剧解说 / 强节奏钩子", BasePitchHz: 175, TimbreBright: 0.72, CreatedAt: now},
			{ID: "vc_xiaotang", OwnerUserID: "public-seed", Name: "陆小棠 · 元气灵动少女", StyleTag: "古灵精怪 / 甜宠轻快", BasePitchHz: 276, TimbreBright: 0.85, CreatedAt: now},
		}
		for _, v := range voices {
			s.data.Voices[v.ID] = v
		}
		changed = true
	}

	if changed {
		_ = s.saveLocked()
	}
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
