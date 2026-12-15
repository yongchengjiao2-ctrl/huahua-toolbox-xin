package sfxseed

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) *http.Response

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func response(code int, s string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(s)), Header: make(http.Header)}
}
func testInput() Input {
	return Input{APIKey: "fake", RequestID: "test", Mode: "text", Prompt: "rain", DurationUs: 4e6, Tracks: 1}
}
func wave() []byte {
	b := make([]byte, 44+32000)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for k, v := range map[int]int{4: len(b) - 8, 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 16<<16 | 2, 40: 32000} {
		binary.LittleEndian.PutUint32(b[k:], uint32(v))
	}
	b[44] = 1
	return b
}

const asset = "https://" + audioHost + "/Audio/a.wav?sig=private"
const success = `{"id":"cg-test","content":{"audios":[{"url":"` + asset + `"}]},"output_format":"wav","usage":{"duration_ms":2010,"final_duration_ms":2000}}`

func TestModes(t *testing.T) {
	for _, mode := range []string{"text", "video", "separate"} {
		t.Run(mode, func(t *testing.T) {
			in := testInput()
			in.Mode = mode
			body := success
			switch mode {
			case "video":
				in.MIME = "video/mp4"
				in.MediaBase64 = base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x14ftypisom0000mp42"))
				in.StageVideo = func(context.Context, []byte) (string, error) { return "tos://bucket/key.mp4", nil }
			case "separate":
				in.MIME = "audio/wav"
				in.Tracks = 2
				in.MediaBase64 = base64.StdEncoding.EncodeToString(wave())
				body = strings.Replace(success, `"}]`, `"},{"url":"https://`+audioHost+`/Audio/b.wav"}]`, 1)
			}
			calls := 0
			res, err := submit(t.Context(), in, fakeTransport(func(r *http.Request) *http.Response {
				calls++
				if calls == 1 {
					if r.Method != "POST" || r.URL.String() != endpoint || r.Header.Get("Authorization") != "Bearer fake" {
						t.Fatal("bad POST")
					}
					var p struct {
						Content []map[string]any
						Format  string `json:"output_format"`
					}
					if json.NewDecoder(r.Body).Decode(&p) != nil || p.Format != "wav" || p.Content[0]["type"] != "text" {
						t.Fatal("bad payload")
					}
					if mode == "text" && len(p.Content) != 1 || mode == "video" && (p.Content[1]["role"] != "reference_video" || p.Content[1]["video_url"].(map[string]any)["url"] != "tos://bucket/key.mp4") || mode == "separate" && (p.Content[1]["role"] != "separate_audio" || p.Content[1]["audio_url"].(map[string]any)["url"] != "data:audio/wav;base64,"+in.MediaBase64) {
						t.Fatal("wrong role or source")
					}
					return response(200, body)
				}
				if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.URL.Host != audioHost {
					t.Fatal("unsafe GET")
				}
				return response(200, string(wave()))
			}))
			if err != nil || res.Status != "ready" || res.DurationMs != 2010 || len(res.Outputs) != in.Tracks || calls != 1+in.Tracks {
				t.Fatal(err, res.Status, calls)
			}
		})
	}
}
func TestUnsafeOrUncertain(t *testing.T) {
	for _, bad := range []string{"http://" + audioHost + "/a.wav", "https://" + audioHost + ".evil/a.wav", "https://user@" + audioHost + "/a.wav", "https://127.0.0.1/a.wav", "https://" + audioHost + ":444/a.wav", "https://" + audioHost + "/%2e%2e/a.wav", "https://" + audioHost + "/a.mp3"} {
		checkUnknown(t, strings.Replace(success, asset, bad, 1), 0)
	}
	checkUnknown(t, strings.Replace(success, "2010", "0", 1), 0)
	checkUnknown(t, strings.Replace(success, "2010", "360001", 1), 0)
	checkUnknown(t, `{"status":"pending"}`, 0)
	checkUnknown(t, success, 302)
	checkUnknown(t, success, 200)
}
func checkUnknown(t *testing.T, body string, code int) {
	t.Helper()
	calls := 0
	res, err := submit(t.Context(), testInput(), fakeTransport(func(r *http.Request) *http.Response {
		calls++
		if calls == 1 {
			return response(200, body)
		}
		if calls > 2 || code == 0 {
			t.Fatal("unexpected download")
		}
		v := response(code, "RIFF fake")
		v.Header.Set("Location", "https://evil.test/private")
		return v
	}))
	if err == nil || strings.Contains(err.Error(), "private") || len(res.Outputs) != 0 {
		t.Fatal("unsafe result")
	}
}
func TestBadPCM(t *testing.T) {
	for _, index := range []int{0, 4, 8, 12, 16, 20, 22, 28, 32, 34, 36, 40} {
		b := wave()
		b[index] ^= 127
		if wavMicros(b) != 0 {
			t.Fatal(index)
		}
	}
}
func TestLocalRejection(t *testing.T) {
	in := testInput()
	in.BaseURL = "https://evil.test"
	reject := fakeTransport(func(*http.Request) *http.Response { panic("unexpected request") })
	for _, mode := range []string{"text", "video", "separate"} {
		in.Mode = mode
		r, e := submit(t.Context(), in, reject)
		if e != nil || r.Status != "failed" {
			t.Fatal(mode)
		}
		in.BaseURL = ""
	}
	for _, id := range []string{"", "cg-test"} {
		if _, e := Query(t.Context(), in, id); e == nil {
			t.Fatal(id)
		}
	}
}
func TestFailure(t *testing.T) {
	for _, code := range []int{400, 503} {
		res, e := submit(t.Context(), testInput(), fakeTransport(func(*http.Request) *http.Response {
			return response(code, fmt.Sprintf(`{"error":{"code":"E%d"}}`, code))
		}))
		if (code == 400) != (e == nil && res.Status == "failed") {
			t.Fatal(code)
		}
	}
}

func TestSeparationAtomic(t *testing.T) {
	in := testInput()
	in.Mode = "separate"
	in.Tracks = 2
	in.MIME = "audio/wav"
	in.MediaBase64 = base64.StdEncoding.EncodeToString(wave())
	for _, two := range []bool{false, true} {
		calls := 0
		res, e := submit(t.Context(), in, fakeTransport(func(*http.Request) *http.Response {
			calls++
			switch calls {
			case 1:
				body := success
				if two {
					body = strings.Replace(success, `"}]`, `"},{"url":"https://`+audioHost+`/Audio/b.wav"}]`, 1)
				}
				return response(200, body)
			case 2:
				return response(200, string(wave()))
			default:
				return response(200, "<html>")
			}
		}))
		if e == nil || len(res.Outputs) != 0 || res.DurationMs != 2010 || two && calls != 3 || !two && calls != 1 {
			t.Fatal(calls)
		}
	}
}

func TestVideoStaging(t *testing.T) {
	in := testInput()
	in.Mode = "video"
	in.MIME = "video/mp4"
	in.MediaBase64 = base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x14ftypisom0000mp42"))
	if payload(t.Context(), in) != nil {
		t.Fatal("missing staging")
	}
	in.StageVideo = func(context.Context, []byte) (string, error) { return "https://untrusted.test/key.mp4", nil }
	if payload(t.Context(), in) != nil {
		t.Fatal("unexpected video source")
	}
}
