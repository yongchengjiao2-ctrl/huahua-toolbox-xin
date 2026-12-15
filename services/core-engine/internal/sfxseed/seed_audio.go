package sfxseed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	origin    = "https://ark.cn-beijing.volces.com"
	endpoint  = origin + "/api/v3/contents/generations"
	audioHost = "ark-acg-cn-beijing.tos-cn-beijing.volces.com"
	maxWAV    = 90 << 20
)

type Input struct {
	BaseURL, APIKey, Model, RequestID, Mode, Prompt, MediaBase64, MIME string
	DurationUs                                                         int64
	Tracks                                                             int
	// StageVideo must be supplied by the server and return an authorized TOS object.
	StageVideo func(context.Context, []byte) (string, error) `json:"-"`
}
type Output struct{ Name, MIME, DataBase64 string }
type Result struct {
	JobID, Status string
	Outputs       []Output
	DurationMs    int64
}

var (
	failed    = Result{Status: "failed"}
	uncertain = errors.New("seed audio: unconfirmed result, do not resubmit")
	objectURI = regexp.MustCompile("^tos://[a-z0-9-]{3,63}/[a-zA-Z0-9_/-]+[.]mp4$")
	safeID    = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")
)

// Query never replays the synchronous generation POST.
func Query(context.Context, Input, string) (Result, error) {
	return Result{}, errors.New("seed audio: synchronous API has no task lookup")
}

func payload(ctx context.Context, in Input) []byte {
	switch strings.TrimSuffix(in.BaseURL, "/") {
	case "", origin, origin + "/api/v3", endpoint:
	default:
		return nil
	}
	if in.Model == "" {
		in.Model = "doubao-seed-audio-1-5-261128"
	}
	if !safeID.MatchString(in.Model) ||
		strings.TrimSpace(in.APIKey) == "" ||
		strings.ContainsAny(in.APIKey, "\r\n") ||
		in.RequestID == "" ||
		(in.Mode == "text" && strings.TrimSpace(in.Prompt) == "") ||
		!utf8.ValidString(in.Prompt) ||
		in.DurationUs <= 0 ||
		in.DurationUs > 360e6 ||
		in.Tracks < 1 ||
		in.Tracks > 6 ||
		(in.Mode != "separate" && in.Tracks != 1) {
		return nil
	}
	prompt := in.Prompt
	switch in.Mode {
	case "text":
		prompt = fmt.Sprintf("目标时长 %.3f 秒。%s", float64(in.DurationUs)/1e6, prompt)
	case "separate":
		prompt = fmt.Sprintf("请分成%d轨。%s", in.Tracks, prompt)
	case "video":
		if strings.TrimSpace(prompt) == "" {
			prompt = "根据画面生成同步环境音与动作音效。"
		}
	default:
		return nil
	}
	if utf8.RuneCountInString(prompt) > 10000 {
		return nil
	}
	content := []any{map[string]string{"type": "text", "text": prompt}}
	if in.Mode == "text" {
		if in.MediaBase64 != "" || in.MIME != "" {
			return nil
		}
	} else {
		if len(in.MediaBase64) > base64.StdEncoding.EncodedLen(maxWAV) || strings.ContainsAny(in.MediaBase64, "\r\n") {
			return nil
		}
		data, err := base64.StdEncoding.Strict().DecodeString(in.MediaBase64)
		if err != nil {
			return nil
		}
		kind, role, src := "audio_url", "separate_audio", ""
		if in.Mode == "video" {
			if in.MIME != "video/mp4" || in.StageVideo == nil || in.DurationUs < 4e6 || http.DetectContentType(data) != "video/mp4" {
				return nil
			}
			src, err = in.StageVideo(ctx, data)
			if err != nil || !objectURI.MatchString(src) {
				return nil
			}
			kind, role = "video_url", "reference_video"
		} else {
			if in.MIME != "audio/wav" || wavMicros(data) < 2e6 {
				return nil
			}
			src = "data:audio/wav;base64," + in.MediaBase64
		}
		content = append(content, map[string]any{"type": kind, "role": role, kind: map[string]string{"url": src}})
	}
	body, _ := json.Marshal(map[string]any{"model": in.Model, "content": content, "output_format": "wav", "audio_config": map[string]int{"sample_rate": 44100}, "watermark": true})
	return body
}

type reply struct {
	ID     string
	Status string
	Format string `json:"output_format"`
	Error  *struct{ Code string }
	Usage  struct {
		Duration int64 `json:"duration_ms"`
	}
	Content struct{ Audios []struct{ URL string } }
}

func Submit(ctx context.Context, in Input) (Result, error) {
	return submit(ctx, in, &http.Transport{TLSHandshakeTimeout: 10 * time.Second, DisableKeepAlives: true})
}

func submit(ctx context.Context, in Input, transport http.RoundTripper) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	body := payload(ctx, in)
	if body == nil {
		return failed, nil
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+in.APIKey)
	code, b, err := read(ctx, client, req, 1<<20)
	if err != nil {
		return Result{}, err
	}
	var r reply
	if json.Unmarshal(b, &r) != nil {
		return Result{}, uncertain
	}
	if r.Error != nil && r.Error.Code != "" && r.Usage.Duration == 0 && len(r.Content.Audios) == 0 && (code == 200 ||
		code == 400 ||
		code == 401 ||
		code == 403 ||
		code == 404 ||
		code == 429) {
		return failed, nil
	}
	if code != 200 || r.Error != nil || !safeID.MatchString(r.ID) || r.Status != "" && r.Status != "succeeded" {
		return Result{}, uncertain
	}
	res := Result{JobID: r.ID, DurationMs: r.Usage.Duration}
	if r.Format != "wav" || len(r.Content.Audios) != in.Tracks || res.DurationMs <= 0 || res.DurationMs > 360000*int64(in.Tracks) {
		return res, uncertain
	}
	seen := map[string]bool{}
	for _, a := range r.Content.Audios {
		u, e := url.Parse(a.URL)
		if e != nil ||
			u.Scheme != "https" ||
			u.Host != audioHost ||
			u.User != nil ||
			u.Fragment != "" ||
			u.RawPath != "" ||
			!strings.HasSuffix(u.Path, ".wav") ||
			strings.ContainsAny(u.Path, "\\%") ||
			strings.Contains(u.Path, "..") ||
			seen[u.Path] {
			return res, uncertain
		}
		seen[u.Path] = true
	}
	var outputs []Output
	for i, a := range r.Content.Audios {
		get, e := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
		if e != nil {
			return res, uncertain
		}
		code, data, e := read(ctx, client, get, maxWAV)
		if e != nil {
			return res, e
		}
		if code != 200 || wavMicros(data) == 0 {
			return res, uncertain
		}
		outputs = append(outputs, Output{fmt.Sprintf("seed-%02d.wav", i+1), "audio/wav", base64.StdEncoding.EncodeToString(data)})
	}
	res.Outputs = outputs
	res.Status = "ready"
	return res, nil
}

// Never expose provider bodies, signed URLs or credential-bearing errors.
func read(ctx context.Context, c *http.Client, req *http.Request, limit int64) (int, []byte, error) {
	resp, e := c.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, uncertain
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return 0, nil, uncertain
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || int64(len(b)) > limit {
		return 0, nil, uncertain
	}
	return resp.StatusCode, b, nil
}

// wavMicros accepts complete 16-bit PCM mono/stereo RIFF files only.
func wavMicros(b []byte) int64 {
	le := binary.LittleEndian
	if len(b) < 44 || len(b) > maxWAV || string(b[:4]) != "RIFF" || int(le.Uint32(b[4:])) != len(b)-8 || string(b[8:12]) != "WAVE" {
		return 0
	}
	var rate, align, size int64
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return 0
		}
		n := int(le.Uint32(b[4:]))
		end := 8 + n + n%2
		if end > len(b) {
			return 0
		}
		p := b[8 : 8+n]
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || n < 16 || le.Uint16(p) != 1 || le.Uint16(p[14:]) != 16 {
				return 0
			}
			align = int64(le.Uint16(p[2:])) * 2
			hz := int64(le.Uint32(p[4:]))
			rate = hz * align
			if (align != 2 && align != 4) || hz < 8000 || hz > 96000 || int64(le.Uint16(p[12:])) != align || int64(le.Uint32(p[8:])) != rate {
				return 0
			}
		case "data":
			if rate == 0 || size != 0 || n == 0 || int64(n)%align != 0 {
				return 0
			}
			size = int64(n)
		}
		b = b[end:]
	}
	if size == 0 || size > 360*rate {
		return 0
	}
	return size * 1e6 / rate
}
