package usportal

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/payment"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

type mediaConfig struct {
	Music string
	Films []string
}
type mediaSettings struct {
	mu    sync.RWMutex
	data  mediaConfig
	slots chan struct{}
}

func (s *Service) mediaFile() string { return filepath.Join(s.cfg.DataDir, "webmaster_media.enc") }
func (s *Service) initMedia() error {
	s.media.slots = make(chan struct{}, 12)
	b, err := os.ReadFile(s.mediaFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := payment.DecryptConfigMap(s.oauthCfg.masterKey, "webmaster-media", string(b))
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(m["data"]), &s.media.data)
}

func (s *Service) handleMediaAdmin(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireAdmin(r); err != nil {
		writeAnyErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.media.mu.Lock()
	defer s.media.mu.Unlock()
	cfg := s.media.data
	switch r.Method {
	case "GET":
	case "PUT":
		var req struct {
			Music *string
			Films *[]string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req) != nil {
			mailError(w, 400, "文件太大或格式不正确")
			return
		}
		if req.Music != nil {
			script := *req.Music
			if script != "" && (len(script) > 4<<20 || !utf8.ValidString(script) || !strings.Contains(script, "@name") || !strings.Contains(script, "lx") || strings.ContainsRune(script, 0)) {
				mailError(w, 400, "请选择含 @name 和 lx 标识的洛雪 JS 脚本，最大 4 MB")
				return
			}
			cfg.Music = script
		}
		if req.Films != nil {
			if len(*req.Films) > 20 {
				mailError(w, 400, "最多配置 20 个影视接口")
				return
			}
			seen := map[string]bool{}
			for _, v := range *req.Films {
				u, err := url.Parse(v)
				if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(v) > 2048 || seen[v] || (u.Port() != "" && u.Port() != "443") {
					mailError(w, 400, "请填写不重复的 HTTPS 影视接口，每行一个")
					return
				}
				seen[v] = true
			}
			cfg.Films = *req.Films
		}
		if s.MediaImpact != nil && !s.confirmMediaRemoval(w, r, legacySources(s.media.data), legacySources(cfg)) {
			return
		}
		raw, _ := json.Marshal(cfg)
		enc, _, err := payment.EncryptConfigMap(s.oauthCfg.masterKey, "webmaster-media", payment.Config{"data": string(raw)})
		path := s.mediaFile()
		if err != nil || os.WriteFile(path+".tmp", []byte(enc), 0600) != nil || os.Rename(path+".tmp", path) != nil {
			mailError(w, 500, "保存失败")
			return
		}
		s.media.data = cfg
	default:
		mailError(w, 405, "不支持此操作")
		return
	}
	digest := ""
	if cfg.Music != "" {
		digest = fmt.Sprintf("%x", sha256.Sum256([]byte(cfg.Music)))
	}
	writeJSON(w, 200, map[string]any{"musicHash": digest, "bytes": len(cfg.Music), "films": cfg.Films})
}

func (s *Service) handleMusicFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		w.WriteHeader(401)
		return
	}
	if _, err := s.authenticateStrict(r); err != nil {
		writeAnyErr(w, err)
		return
	}
	s.media.mu.RLock()
	script := s.media.data.Music
	s.media.mu.RUnlock()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=team-source.js")
	if script == "" {
		w.WriteHeader(204)
		return
	}
	tag := fmt.Sprintf("\"%x\"", sha256.Sum256([]byte(script)))
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(304)
		return
	}
	io.WriteString(w, script)
}

type channel struct{ Name, Url, Kind string }

func (s *Service) channelList(r *http.Request) ([]channel, string) {
	cfg, err := s.store.GetSiteConfig(r.Context())
	if err != nil || cfg == nil {
		return nil, ""
	}
	return s.effectiveChannels(cfg)
}
func (s *Service) effectiveChannels(cfg *SiteConfig) ([]channel, string) {
	defaults := DefaultSiteConfig(s.now())
	raw, music := cfg.FilmSources, cfg.MusicSources
	if raw == "" {
		raw = defaults.FilmSources
	}
	if music == "" {
		music = defaults.MusicSources
	}
	var rows []channel
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return nil, ""
	}
	return rows, music
}
func (s *Service) playerChannels(r *http.Request) (string, string) {
	rows, music := s.channelList(r)
	for i, c := range rows {
		rows[i] = channel{fmt.Sprintf("线路 %d", i+1), "https://huahua-toolbox.duckdns.org/api/v1/media/film?ref=" + filmID(c.Url), c.Kind}
	}
	raw, _ := json.Marshal(rows)
	return string(raw), music
}
func (s *Service) handleChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	film, music := s.playerChannels(r)
	if music == "" {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"siteConfig": map[string]string{"filmSources": film, "musicSources": music}})
}

func filmID(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v)))[:24] }
func (s *Service) handleFilm(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	s.media.mu.RLock()
	legacy := s.media.data.Films
	s.media.mu.RUnlock()
	rows, _ := s.channelList(r)
	films := []string{}
	kinds := map[string]string{}
	for _, row := range rows {
		films = append(films, row.Url)
		kinds[row.Url] = row.Kind
	}
	for _, old := range legacy {
		if kinds[old] == "" {
			films = append(films, old)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/api/v1/media/catalog" {
		ids := []string{}
		for _, v := range films {
			if kinds[v] != "cms-xml" {
				ids = append(ids, filmID(v))
			}
		}
		writeJSON(w, 200, ids)
		return
	}
	q := r.URL.Query()
	var target string
	for _, v := range films {
		if q.Get("ref") == filmID(v) {
			target = v
			break
		}
	}
	if target == "" {
		w.WriteHeader(404)
		return
	}
	if len(r.URL.RawQuery) > 2048 || (q.Get("ac") != "list" && q.Get("ac") != "detail" && !(kinds[target] == "cms-xml" && q.Get("ac") == "videolist")) {
		w.WriteHeader(400)
		return
	}
	select {
	case s.media.slots <- struct{}{}:
		defer func() { <-s.media.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	u, err := url.Parse(target)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || !u.IsAbs() || (u.Port() != "" && u.Port() != "443") {
		w.WriteHeader(400)
		return
	}
	args := u.Query()
	for _, key := range []string{"ac", "wd", "ids", "pg", "t"} {
		if q.Get(key) != "" {
			args.Set(key, q.Get(key))
		}
	}
	u.RawQuery = args.Encode()
	req, err := http.NewRequestWithContext(r.Context(), "GET", u.String(), nil)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := publicSMSClient.Do(req)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		w.WriteHeader(502)
		return
	}
	if kinds[target] == "cms-xml" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Content-Type", "application/octet-stream")
		io.Copy(w, io.LimitReader(res.Body, 12<<20))
		return
	}
	var payload map[string]json.RawMessage
	if json.NewDecoder(io.LimitReader(res.Body, 12<<20)).Decode(&payload) != nil || (payload["list"] == nil && payload["class"] == nil) {
		w.WriteHeader(502)
		return
	}
	out := map[string]json.RawMessage{}
	for _, k := range []string{"class", "list", "page", "pagecount", "limit", "total"} {
		if v, ok := payload[k]; ok {
			out[k] = v
		}
	}
	writeJSON(w, 200, out)
}
