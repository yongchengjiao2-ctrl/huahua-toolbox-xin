package ecosystem

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func writeWave2JSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeWave2Err(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, ErrEcoForbidden):
		code = http.StatusForbidden
	case errors.Is(err, ErrEcoNotFound):
		code = http.StatusNotFound
	case errors.Is(err, ErrEcoBadInput):
		code = http.StatusBadRequest
	default:
		code = http.StatusInternalServerError
	}
	writeWave2JSON(w, code, map[string]any{
		"ok":    false,
		"error": err.Error(),
	})
}

func (s *Service) resolveWave2Actor(r *http.Request) Actor {
	uid := strings.TrimSpace(r.Header.Get("X-Huahua-User-Id"))
	uname := strings.TrimSpace(r.Header.Get("X-Huahua-Username"))
	if uid == "" {
		authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
			tok := strings.TrimSpace(authHdr[7:])
			if parts := strings.Split(tok, "."); len(parts) == 3 {
				if payload, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
					var claims struct {
						UserID   string `json:"userId"`
						Sub      string `json:"sub"`
						Username string `json:"username"`
					}
					if json.Unmarshal(payload, &claims) == nil {
						uid = defaultStrE(claims.UserID, claims.Sub)
						if uname == "" {
							uname = strings.TrimSpace(claims.Username)
						}
					}
				}
			}
		}
	}
	if uid == "" && s.mode != "server" {
		uid = "local-admin"
	}
	if uname == "" {
		uname = uid
	}
	return Actor{
		UserID:      uid,
		Username:    uname,
		DisplayName: uname,
	}
}

// RegisterWave2EcosystemRoutes mounts all R8 real ecosystem endpoints onto mux:
//   - 469-pet sprite library catalog, frame-0/sheet PNG streaming & path mount
//   - LX Music status/mount & fixed HUAHUA_MUSIC_DATA launcher
//   - Standalone HuahuaFilm.exe status, launcher & boss-key window restore
//   - 316MB Arcade catalog, 517 real FC .nes ROM index & binary streamer, static asset host, RA2 Republic & verified score
//   - 105MB Piik LAN real private IPv4 NIC enumerator, process lifecycle & scannable QR SVG
//
// Designed for 1-line mounting in cmd/core-engine/main.go:
//   ecoSvc.RegisterWave2EcosystemRoutes(mux, authWrap)
func (s *Service) RegisterWave2EcosystemRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	if mux == nil {
		return
	}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap != nil {
			return authWrap(h)
		}
		return h
	}
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, wrap(h))
	}

	// =========================================================================
	// 1. 469 Real Desktop Pet Sprite Library
	// =========================================================================
	handle("/api/v1/ecosystem/pets/library", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		localOnly := q.Get("localOnly") == "1" || strings.EqualFold(q.Get("localOnly"), "true")
		res := s.ListPetLibrary(q.Get("q"), q.Get("category"), localOnly, offset, limit)
		if st, err := s.GetPetState(s.resolveWave2Actor(r), q.Get("userId")); err == nil {
			res.State = st
		}
		writeWave2JSON(w, http.StatusOK, res)
	})

	// Sprite preview PNG stream (kept accessible for <img> & <canvas> elements with strict catalog-only mapping)
	mux.HandleFunc("/api/v1/ecosystem/pets/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		q := r.URL.Query()
		raw, ct, err := s.RenderPetPreviewPNG(q.Get("id"), q.Get("mode"))
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(raw)
		}
	})

	handle("/api/v1/ecosystem/pets/mount", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			writeWave2Err(w, fmt.Errorf("%w: 请求 JSON 无效", ErrEcoBadInput))
			return
		}
		dir, count, err := s.MountPetLibraryDir(req.Path)
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"petLibraryDir": dir,
			"catalogCount":  count,
		})
	})

	handle("/api/v1/ecosystem/pets/ensure", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			ID  string   `json:"id"`
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeWave2Err(w, fmt.Errorf("%w: 请求 JSON 无效", ErrEcoBadInput))
			return
		}
		ids := req.IDs
		if strings.TrimSpace(req.ID) != "" {
			ids = append(ids, strings.TrimSpace(req.ID))
		}
		writeWave2JSON(w, http.StatusOK, s.EnsurePetsReady(ids))
	})

	// =========================================================================
	// 2. LX Music (HUAHUA_MUSIC_DATA Crash Fix + Direct Play/Search Bridge)
	// =========================================================================
	lxMusicStatusHandler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": s.GetLxMusicStatus(),
		})
	}
	handle("/api/v1/ecosystem/lx-music/status", lxMusicStatusHandler)
	handle("/api/v1/ecosystem/lxmusic/status", lxMusicStatusHandler)

	handle("/api/v1/ecosystem/lx-music/play", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			Title      string `json:"title"`
			Artist     string `json:"artist"`
			Query      string `json:"query"`
			SkipLaunch  bool   `json:"skipLaunch"`
			PreviewOnly bool   `json:"previewOnly"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeWave2Err(w, fmt.Errorf("%w: 播放请求参数无效", ErrEcoBadInput))
			return
		}
		var res *LxMusicPlayResult
		if req.PreviewOnly {
			res = s.PreviewTrack(req.Title, req.Artist, req.Query)
		} else {
			res = s.PlayTrackInLxMusicWithOptions(req.Title, req.Artist, req.Query, req.SkipLaunch)
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	})

	handle("/api/v1/ecosystem/lx-music/launch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		st, spec, err := s.LaunchLxMusic()
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"status":   st,
			"launched": spec,
		})
	})

	handle("/api/v1/ecosystem/lx-music/mount", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			writeWave2Err(w, fmt.Errorf("%w: 请求 JSON 无效", ErrEcoBadInput))
			return
		}
		st, err := s.MountLxMusicPath(req.Path)
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": st,
		})
	})

	// =========================================================================
	// 3. Standalone Huahua Film (HuahuaFilm.exe + Boss-Key Restore)
	// =========================================================================
	handle("/api/v1/ecosystem/film/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": s.GetHuahuaFilmStatus(),
		})
	})

	handle("/api/v1/ecosystem/film/launch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		st, err := s.LaunchHuahuaFilm()
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": st,
		})
	})

	handle("/api/v1/ecosystem/film/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		st, err := s.RestoreHuahuaFilmWindow()
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"restored": true,
			"status":   st,
		})
	})

	// =========================================================================
	// 4. 316MB Real Arcade (517 FC .nes ROMs, Tank bridge.js, Cocos/Moyu & RA2)
	// =========================================================================
	handle("/api/v1/ecosystem/arcade/catalog", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, s.GetArcadeCatalog())
	})

	handle("/api/v1/ecosystem/arcade/fc/roms", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		compatOnly := q.Get("compatibleOnly") == "1" || strings.EqualFold(q.Get("compatibleOnly"), "true")
		writeWave2JSON(w, http.StatusOK, s.ListFcRoms(q.Get("q"), compatOnly, offset, limit))
	})

	handle("/api/v1/ecosystem/arcade/fc/rom", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		raw, name, err := s.ReadFcRomBytes(r.URL.Query().Get("file"))
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, name, url.PathEscape(name)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(raw)
		}
	})

	// Real static file host for embedded games (JSNES, tank.html, bridge.js, cocos/*, moyu/*, happy/*).
	// Read-only, strictly whitelisted extensions, path-traversal isolated to tools/arcade/.
	mux.HandleFunc("/api/v1/ecosystem/arcade/static/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/api/v1/ecosystem/arcade/static/")
		s.ServeArcadeStatic(w, r, rel)
	})

	handle("/api/v1/ecosystem/arcade/republic/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"republic": s.GetRepublicStatus(),
		})
	})

	handle("/api/v1/ecosystem/arcade/republic/launch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		st, err := s.LaunchRepublicGame()
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"republic": st,
		})
	})

	handle("/api/v1/ecosystem/arcade/score", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req VerifiedArcadeScoreReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeWave2Err(w, fmt.Errorf("%w: 分数上报 JSON 格式无效", ErrEcoBadInput))
			return
		}
		entry, boards, err := s.SubmitVerifiedArcadeScore(s.resolveWave2Actor(r), req)
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"entry":        entry,
			"leaderboards": boards,
		})
	})

	// =========================================================================
	// 5. 105MB Real Piik LAN Screen & File Sharing (Private IPv4 + QR SVG)
	// =========================================================================
	handle("/api/v1/ecosystem/piik/lan/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"piik": s.GetPiikLANStatus(),
		})
	})

	handle("/api/v1/ecosystem/piik/lan/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		var req struct {
			LANAddress string `json:"lanAddress"`
			Port       int    `json:"port"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
		st, err := s.StartPiikLAN(req.LANAddress, req.Port)
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"piik": st,
		})
	})

	handle("/api/v1/ecosystem/piik/lan/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST required"})
			return
		}
		writeWave2JSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"piik": s.StopPiikLAN(),
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/piik/lan/qr", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeWave2JSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "GET required"})
			return
		}
		target := strings.TrimSpace(r.URL.Query().Get("url"))
		if target == "" {
			st := s.GetPiikLANStatus()
			target = st.LANURL
		}
		if target == "" {
			writeWave2Err(w, fmt.Errorf("%w: 缺少局域网分享地址", ErrEcoBadInput))
			return
		}
		svg, err := RenderQRCodeSVG(target)
		if err != nil {
			writeWave2Err(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, svg)
	})
}
