package usportal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// MediaSource deliberately excludes raw addresses, scripts, and credentials.
type MediaSource struct{ ID, Kind, Name, Origin string }

func (s *Service) siteSources(cfg *SiteConfig) []MediaSource {
	films, music := s.effectiveChannels(cfg)
	var sources []MediaSource
	for _, id := range strings.Split(music, ",") {
		if id != "" {
			sources = append(sources, MediaSource{"music.lx." + id, "music", "洛雪音源 · " + id, "播放器音源"})
		}
	}
	for i, f := range films {
		sources = append(sources, MediaSource{"film." + filmID(f.Url), "film", fmt.Sprintf("花花影视 · 线路 %d", i+1), f.Kind})
	}
	return sources
}

func legacySources(data mediaConfig) []MediaSource {
	var sources []MediaSource
	if data.Music != "" {
		sources = append(sources, MediaSource{"music.team", "music", "团队音源", "洛雪授权下载"})
	}
	for i, v := range data.Films {
		sources = append(sources, MediaSource{"film." + filmID(v), "film", fmt.Sprintf("历史片源 %d", i+1), "历史接口"})
	}
	return sources
}

func (s *Service) MediaSources(ctx context.Context) ([]MediaSource, error) {
	cfg, err := s.store.GetSiteConfig(ctx)
	if err != nil || cfg == nil {
		return nil, errors.New("cannot read site channels")
	}
	sources := s.siteSources(cfg)
	if len(sources) == 0 {
		return nil, errors.New("invalid site channels")
	}
	s.media.mu.RLock()
	defer s.media.mu.RUnlock()
	seen := map[string]bool{}
	for _, v := range sources {
		seen[v.ID] = true
	}
	for _, v := range legacySources(s.media.data) {
		if !seen[v.ID] {
			sources = append(sources, v)
		}
	}
	return sources, nil
}

// The acknowledgment binds the current source list, replacement list and affected
// references. A stale editor must review changes again. Never delete local media.
func (s *Service) confirmMediaRemoval(w http.ResponseWriter, r *http.Request, old, next []MediaSource) bool {
	keep := map[string]bool{}
	for _, v := range next {
		keep[v.ID] = true
	}
	var removed []MediaSource
	for _, v := range old {
		if !keep[v.ID] {
			removed = append(removed, v)
		}
	}
	if len(removed) == 0 {
		return true
	}
	affected, err := s.MediaImpact(removed)
	if err != nil {
		mailError(w, 503, "无法核对资源引用，未保存")
		return false
	}
	raw, err := json.Marshal([]any{old, next, affected})
	if err != nil {
		mailError(w, 500, "资源检查失败，未保存")
		return false
	}
	revision := fmt.Sprintf("%x", sha256.Sum256(raw))
	if r.Header.Get("X-Media-Impact") == revision {
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 409, map[string]any{"error": "移除资源前请确认影响范围", "impact": affected, "impactRevision": revision})
	return false
}
