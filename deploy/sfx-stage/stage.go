package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const limit = 35 << 20
const path = "/v1/sfx-stage"

type stage struct {
	store   objectStore
	bucket  string
	token   [32]byte
	expires int64
	slots   chan struct{}
	now     func() time.Time
	probe   func(context.Context, []byte) bool
	mu      sync.Mutex
	pending map[string]int64
	minute  int64
	count   int
	checked atomic.Int64
	blocked atomic.Bool
}

func newStage(store objectStore, bucket, token string, expires int64) *stage {
	return &stage{store: store, bucket: bucket, token: sha256.Sum256([]byte("Bearer " + token)), expires: expires, slots: make(chan struct{}, 3), pending: map[string]int64{}, now: time.Now, probe: validVideo}
}

func (s *stage) track(key string, expiry int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.pending[key]; !ok || expiry < old {
		s.pending[key] = expiry
	}
}

func (s *stage) scan(ctx context.Context) {
	// Cleanup stays operational even if an upload credential expires or ACL drifts.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if s.store.list(ctx, s.track) != nil || s.store.check(ctx) != nil {
		s.checked.Store(0)
		log.Print("staging storage check failed")
		return
	}
	s.checked.Store(s.now().Unix())
}

func (s *stage) clean(ctx context.Context) {
	now := s.now().Unix()
	s.mu.Lock()
	var due []string
	for key, deadline := range s.pending {
		if deadline <= now {
			due = append(due, key)
		}
	}
	s.mu.Unlock()
	failed := false
	for _, key := range due {
		if ctx.Err() != nil {
			return
		}
		one, done := context.WithTimeout(ctx, 5*time.Second)
		err := s.store.remove(one, key)
		done()
		if err != nil {
			failed = true
			s.blocked.Store(true)
			continue
		}
		s.mu.Lock()
		delete(s.pending, key)
		s.mu.Unlock()
	}
	if failed {
		log.Print("staging deletion overdue, retry pending")
	}
	s.blocked.Store(failed)
}

func (s *stage) ready() bool {
	now, checked := s.now().Unix(), s.checked.Load()
	return !s.blocked.Load() && checked > 0 && now >= checked && now-checked < 90 && now < s.expires
}

func (s *stage) allow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	minute := s.now().Unix() / 60
	if minute != s.minute {
		s.minute = minute
		s.count = 0
	}
	if s.count >= 30 || len(s.pending) >= 500 {
		return false
	}
	s.count++
	return true
}

func (s *stage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	reject := func(code int) { http.Error(w, http.StatusText(code), code) }
	if r.TLS == nil || r.URL.IsAbs() || r.RequestURI != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		reject(400)
		return
	}
	if r.URL.Path == "/readyz" && r.Method == "GET" {
		if s.ready() {
			w.WriteHeader(204)
		} else {
			reject(503)
		}
		return
	}
	if r.URL.Path != path {
		reject(404)
		return
	}
	if r.Method != "POST" {
		reject(405)
		return
	}
	start := s.now()
	sum := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare(sum[:], s.token[:]) != 1 || start.Unix() >= s.expires {
		reject(401)
		return
	}
	if !s.ready() {
		reject(503)
		return
	}
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "video/mp4" || len(r.Header.Values("Content-Encoding")) != 0 {
		reject(415)
		return
	}
	ttl, err := strconv.Atoi(r.Header.Get("X-Expiry-Seconds"))
	if len(r.Header.Values("X-Expiry-Seconds")) != 1 || ttl < 1 || ttl > 900 || err != nil || strconv.Itoa(ttl) != r.Header.Get("X-Expiry-Seconds") {
		reject(400)
		return
	}
	if r.ContentLength <= 0 || len(r.TransferEncoding) != 0 {
		reject(411)
		return
	}
	if r.ContentLength > limit {
		reject(413)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		reject(429)
		return
	}
	if !s.allow() {
		reject(429)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || int64(len(body)) != r.ContentLength {
		reject(400)
		return
	}
	if http.DetectContentType(body) != "video/mp4" || !s.probe(r.Context(), body) {
		reject(422)
		return
	}
	deadline := start.Add(time.Duration(ttl) * time.Second).Unix()
	if deadline <= s.now().Unix()+1 || !s.ready() {
		reject(408)
		return
	}
	key := fmt.Sprintf("%s%d-%x.mp4", prefix, deadline, randBytes())
	ctx, cancel := context.WithTimeout(r.Context(), min(50*time.Second, time.Duration(deadline-s.now().Unix())*time.Second))
	defer cancel()
	// On uncertain completion, delete by the generated key even if PUT returned an error.
	if s.store.put(ctx, key, body) != nil {
		s.track(key, 0)
		reject(502)
		return
	}
	s.track(key, deadline)
	remaining := int64(time.Unix(deadline, 0).Sub(s.now()) / time.Second)
	if remaining < 1 || remaining > int64(ttl) || !s.ready() || ctx.Err() != nil {
		s.track(key, 0)
		reject(504)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"uri": "tos://" + s.bucket + "/" + key, "ttlSeconds": remaining})
}

func randBytes() []byte { b := make([]byte, 16); rand.Read(b); return b }

// ffprobe may only read the MP4 on stdin. No file paths or networks allowed.
func validVideo(parent context.Context, b []byte) bool {
	if !containerOK(b) {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "pipe", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", "pipe:0", "-show_entries", "stream=codec_type,codec_name,width,height,duration,avg_frame_rate", "-of", "json")
	cmd.Stdin = bytes.NewReader(b)
	var output boundedOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil {
		return false
	}
	var report struct {
		Streams []struct {
			Type          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			Width, Height int
			Duration      string
			Rate          string `json:"avg_frame_rate"`
		}
	}
	if json.Unmarshal(output.buf.Bytes(), &report) != nil || len(report.Streams) != 1 {
		return false
	}
	st := report.Streams[0]
	dur, err := strconv.ParseFloat(st.Duration, 64)
	if err != nil || !(dur >= 4 && dur <= 60) {
		return false
	}
	num, den, ok := strings.Cut(st.Rate, "/")
	n, e := strconv.ParseUint(num, 10, 32)
	d, f := strconv.ParseUint(den, 10, 32)
	if !ok || e != nil || f != nil || d == 0 || n < 12*d || n > 60*d {
		return false
	}
	w, h := st.Width, st.Height
	return st.Type == "video" && st.Codec == "h264" && w >= 300 && w <= 6000 && h >= 300 && h <= 6000 && w*h >= 172800 && w*h <= 2086876 && w*5 >= 2*h && w*2 <= 5*h
}

type boundedOutput struct{ buf bytes.Buffer }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 64<<10 {
		return 0, errors.New("probe output limit")
	}
	return b.buf.Write(data)
}

// Only accept complete, non-fragmented MP4 proxies. Trailing junk, open-ended
// boxes, missing media, and partial uploads must not pass a metadata-only probe.
func containerOK(data []byte) bool {
	ft, moov, mdat := 0, 0, 0
	for len(data) > 0 {
		if len(data) < 8 {
			return false
		}
		size := int(binary.BigEndian.Uint32(data[:4]))
		if size < 8 || size > len(data) {
			return false
		}
		switch string(data[4:8]) {
		case "ftyp":
			ft++
		case "moov":
			moov++
		case "free":
		case "mdat":
			if size <= 8 {
				return false
			}
			mdat++
		default:
			return false
		}
		data = data[size:]
	}
	return ft == 1 && moov == 1 && mdat == 1
}
