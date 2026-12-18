package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleBucket = "fixture-bucket"
const sampleToken = "test-only-stage-token"

type fake struct {
	keys                    map[string][]byte
	badACL, down, uncertain bool
}

func (f *fake) check(context.Context) error {
	if f.badACL {
		return errPolicy
	}
	return nil
}
func (f *fake) put(_ context.Context, key string, b []byte) error {
	f.keys[key] = b
	if f.uncertain {
		return errors.New("simulated lost PUT")
	}
	return nil
}
func (f *fake) remove(_ context.Context, key string) error {
	if f.down {
		return errors.New("simulated outage")
	}
	delete(f.keys, key)
	return nil
}
func (f *fake) list(_ context.Context, add func(string, int64)) error {
	for k := range f.keys {
		var d int64
		fmt.Sscanf(k, prefix+"%d-", &d)
		add(k, d)
	}
	return nil
}
func fixture(t *testing.T) (*stage, *fake, *time.Time) {
	now := time.Unix(1800000000, 0)
	f := &fake{keys: map[string][]byte{}}
	s := newStage(f, sampleBucket, sampleToken, now.Unix()+3600)
	s.now = func() time.Time { return now }
	s.scan(t.Context())
	return s, f, &now
}

func sample(t *testing.T, seconds string, audio bool) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fixture.mp4")
	args := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=red:size=640x360:rate=25:duration=" + seconds}
	if audio {
		args = append(args, "-f", "lavfi", "-i", "sine=duration="+seconds, "-c:a", "aac")
	}
	args = append(args, "-c:v", "libx264", "-threads", "1", "-map_metadata", "-1", file)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func request(b []byte) *http.Request {
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+sampleToken)
	req.Header.Set("Content-Type", "video/mp4")
	req.Header.Set("X-Expiry-Seconds", "900")
	return req
}
func TestTLSStageAndRestore(t *testing.T) {
	s, f, now := fixture(t)
	srv := httptest.NewTLSServer(s)
	defer srv.Close()
	data := sample(t, "4", false)
	req, _ := http.NewRequest("POST", srv.URL+path, bytes.NewReader(data))
	req.Header = request(data).Header
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var receipt struct {
		URI string
		TTL int `json:"ttlSeconds"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&receipt) != nil || receipt.TTL != 900 {
		t.Fatalf("upload %d %+v", resp.StatusCode, receipt)
	}
	key := strings.TrimPrefix(receipt.URI, "tos://"+sampleBucket+"/")
	if !keyPattern.MatchString(key) || !bytes.Equal(data, f.keys[key]) {
		t.Fatal("wrong key or media")
	}
	*now = now.Add(899 * time.Second)
	s.clean(t.Context())
	if len(f.keys) != 1 {
		t.Fatal("deleted before deadline")
	}
	*now = now.Add(time.Second)
	fresh := newStage(f, sampleBucket, sampleToken, now.Unix()+500)
	fresh.now = s.now
	fresh.scan(t.Context())
	f.down = true
	fresh.clean(t.Context())
	if fresh.ready() || len(f.keys) != 1 {
		t.Fatal("failed delete not retained")
	}
	f.down = false
	fresh.clean(t.Context())
	if !fresh.ready() || len(f.keys) != 0 {
		t.Fatal("retry failed")
	}
}

func TestReject(t *testing.T) {
	data := sample(t, "4", false)
	s, f, now := fixture(t)
	tests := []struct {
		name  string
		code  int
		apply func(*http.Request)
	}{
		{"http", 400, func(r *http.Request) { r.TLS = nil }},
		{"method", 405, func(r *http.Request) { r.Method = "GET" }},
		{"query", 400, func(r *http.Request) { r.URL.RawQuery = "url=https://example.invalid" }},
		{"wrong-path", 404, func(r *http.Request) { r.URL.Path = "/else"; r.RequestURI = "/else" }},
		{"anonymous", 401, func(r *http.Request) { r.Header.Del("Authorization") }},
		{"wrong-auth", 401, func(r *http.Request) { r.Header.Set("Authorization", "Bearer invalid") }},
		{"duplicate-auth", 401, func(r *http.Request) { r.Header.Add("Authorization", "Bearer extra") }},
		{"mime", 415, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }},
		{"ttl-low", 400, func(r *http.Request) { r.Header.Set("X-Expiry-Seconds", "0") }},
		{"ttl-high", 400, func(r *http.Request) { r.Header.Set("X-Expiry-Seconds", "901") }},
		{"ttl-duplicate", 400, func(r *http.Request) { r.Header.Add("X-Expiry-Seconds", "5") }},
		{"size", 413, func(r *http.Request) { r.ContentLength = limit + 1 }},
		{"unknown-length", 411, func(r *http.Request) { r.ContentLength = -1 }},
		{"expired", 401, func(r *http.Request) { s.expires = now.Unix() }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := request(data)
			tc.apply(req)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code != tc.code || len(f.keys) != 0 || strings.Contains(w.Body.String(), sampleToken) {
				t.Fatalf("status %d", w.Code)
			}
		})
	}
}

func TestMediaAndFailure(t *testing.T) {
	s, f, now := fixture(t)
	for _, b := range [][]byte{sample(t, "4", true), sample(t, "3", false), []byte("not a movie"), sample(t, "4", false)[:96]} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, request(b))
		if w.Code != 422 || len(f.keys) > 0 {
			t.Fatalf("invalid input accepted %d", w.Code)
		}
	}
	data := sample(t, "4", false)
	f.uncertain = true
	w := httptest.NewRecorder()
	s.ServeHTTP(w, request(data))
	if w.Code != 502 || len(f.keys) != 1 || strings.Contains(w.Body.String(), "tos://") {
		t.Fatal("uncertain PUT")
	}
	s.clean(t.Context())
	if len(f.keys) != 0 {
		t.Fatal("leak")
	}
	f.badACL = true
	s.scan(t.Context())
	if s.ready() {
		t.Fatal("bad ACL")
	}
	f.badACL = false
	s.scan(t.Context())
	s.probe = func(context.Context, []byte) bool { *now = now.Add(5 * time.Second); return true }
	req := request(data)
	req.Header.Set("X-Expiry-Seconds", "4")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 408 || len(f.keys) > 0 {
		t.Fatal("expired request")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func TestOfficialSDK(t *testing.T) {
	ctx := t.Context()
	key := prefix + "1800000000-" + strings.Repeat("a", 32) + ".mp4"
	body := []byte("fake-transport-only")
	policy := false
	grant := "CanonicalUser"
	version := ""
	writes, deletes, pages := 0, 0, 0
	sdk, err := newStore(sampleBucket, "synthetic-access", "synthetic-secret", roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != sampleBucket+"."+endpoint || !strings.HasPrefix(r.Header.Get("Authorization"), "TOS4-HMAC-SHA256 ") {
			t.Fatal("unsigned or incorrect host")
		}
		q := r.URL.Query()
		code := 200
		raw := ""
		switch {
		case q.Has("policy"):
			if policy {
				raw = `{"Statement":[{"Effect":"Allow","Principal":"*"}]}`
			} else {
				code = 404
				raw = `{"Code":"NoSuchBucketPolicy"}`
			}
		case q.Has("versioning"):
			raw = fmt.Sprintf(`{"Status":%q}`, version)
		case q.Has("acl"):
			raw = fmt.Sprintf(`{"Owner":{"ID":"owner"},"Grants":[{"Grantee":{"Type":%q,"ID":"owner"},"Permission":"FULL_CONTROL"}]}`, grant)
		case r.Method == "PUT":
			writes++
			data, _ := io.ReadAll(r.Body)
			if r.URL.Path != "/"+key || r.Header.Get("X-Tos-Acl") != "private" || r.Header.Get("X-Tos-Object-Expires") != "1" || r.Header.Get("X-Tos-Forbid-Overwrite") != "true" || r.Header.Get("Content-Type") != "video/mp4" || !bytes.Equal(data, body) {
				t.Fatal("incorrect upload contract")
			}
		case r.Method == "DELETE":
			if r.URL.Path != "/"+key {
				t.Fatal("wrong object")
			}
			code = 204
			deletes++
		case r.Method == "GET" && q.Get("prefix") == prefix:
			pages++
			if q.Get("marker") == "" {
				raw = `{"IsTruncated":true,"NextMarker":"next","Contents":[{"Key":"other/value.mp4"}]}`
			} else {
				raw = fmt.Sprintf(`{"Contents":[{"Key":%q}]}`, key)
			}
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(raw)), Request: r, ContentLength: int64(len(raw))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err = sdk.check(ctx); err != nil {
		t.Fatal("private policy", err)
	}
	policy = true
	if sdk.check(ctx) == nil {
		t.Fatal("policy granted")
	}
	policy = false
	grant = "Group"
	if sdk.check(ctx) == nil {
		t.Fatal("nonowner grant")
	}
	grant = "CanonicalUser"
	version = "Enabled"
	if sdk.check(ctx) == nil {
		t.Fatal("versioned bucket")
	}
	if err = sdk.put(ctx, key, body); err != nil {
		t.Fatal(err)
	}
	var found string
	if err = sdk.list(ctx, func(k string, d int64) {
		found = k
		if k != key || d != 1800000000 {
			t.Fatal("wrong list entry")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err = sdk.remove(ctx, key); err != nil {
		t.Fatal(err)
	}
	if sdk.remove(ctx, "../foreign") == nil || sdk.put(ctx, "foreign", body) == nil || found != key || pages != 2 || writes != 1 || deletes != 1 {
		t.Fatal("bad SDK operations", pages, writes, deletes)
	}
}

func TestThrottleAndCleanupOnly(t *testing.T) {
	s, f, now := fixture(t)
	data := sample(t, "4", false)
	s.probe = func(context.Context, []byte) bool { return true }
	send := func() int { w := httptest.NewRecorder(); s.ServeHTTP(w, request(data)); return w.Code }
	for i := 0; i < cap(s.slots); i++ {
		s.slots <- struct{}{}
	}
	if send() != 429 || len(f.keys) != 0 {
		t.Fatal("missing concurrency limit")
	}
	for len(s.slots) > 0 {
		<-s.slots
	}
	for i := 0; i < 30; i++ {
		if send() != 200 {
			t.Fatal("unexpected throttle")
		}
	}
	if send() != 429 || len(f.keys) != 30 {
		t.Fatal("rate limit or key collision")
	}
	*now = now.Add(901 * time.Second)
	if send() != 503 {
		t.Fatal("stale preflight")
	}
	s.expires = now.Unix()
	s.scan(t.Context())
	s.clean(t.Context())
	if len(f.keys) != 0 || send() != 401 {
		t.Fatal("expired bearer must not disable cleanup")
	}
}
func TestProxyDurationLimit(t *testing.T) {
	if !validVideo(t.Context(), sample(t, "60", false)) || validVideo(t.Context(), sample(t, "61", false)) {
		t.Fatal("duration boundary")
	}
}
