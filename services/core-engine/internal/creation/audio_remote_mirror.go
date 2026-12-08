package creation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AudioMirrorConfig controls nationwide Internet distribution for the 26,000+ Music & SFX Library
// so external users who are NOT on the studio's local LAN SMB share can browse, preview, cache,
// and losslessly insert every track into Jianying Pro.
type AudioMirrorConfig struct {
	CDNBaseURL        string `json:"cdnBaseUrl"`
	OfficialServerURL string `json:"officialServerUrl"`
	ServerFilesDir    string `json:"serverFilesDir"`
	AutoSyncIndex     bool   `json:"autoSyncIndex"`
	UpdatedAt         string `json:"updatedAt,omitempty"`
}

func (s *Service) audioLibraryDataDir() string {
	dataDir := filepath.Dir(filepath.Clean(s.stateDir))
	return filepath.Join(dataDir, "audio-library")
}

func (s *Service) audioLocalCacheDir() string {
	dataDir := filepath.Dir(filepath.Clean(s.stateDir))
	return filepath.Join(dataDir, "audio-cache")
}

func (s *Service) audioMirrorConfigFile() string {
	return filepath.Join(s.audioLibraryDataDir(), "remote_mirror.json")
}

func (s *Service) GetAudioMirrorConfig() AudioMirrorConfig {
	cfg := AudioMirrorConfig{
		CDNBaseURL:        strings.TrimRight(strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_CDN_BASE_URL")), "/"),
		OfficialServerURL: strings.TrimRight(strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_REMOTE_SERVER")), "/"),
		ServerFilesDir:    strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_LIBRARY_DIR")),
		AutoSyncIndex:     true,
	}
	if cfg.ServerFilesDir == "" {
		cfg.ServerFilesDir = s.audioLibraryDataDir()
	}

	raw, err := os.ReadFile(s.audioMirrorConfigFile())
	if err == nil && len(raw) > 0 {
		var saved AudioMirrorConfig
		if json.Unmarshal(raw, &saved) == nil {
			if strings.TrimSpace(saved.CDNBaseURL) != "" {
				cfg.CDNBaseURL = strings.TrimRight(strings.TrimSpace(saved.CDNBaseURL), "/")
			}
			if strings.TrimSpace(saved.OfficialServerURL) != "" {
				cfg.OfficialServerURL = strings.TrimRight(strings.TrimSpace(saved.OfficialServerURL), "/")
			}
			if strings.TrimSpace(saved.ServerFilesDir) != "" {
				cfg.ServerFilesDir = strings.TrimSpace(saved.ServerFilesDir)
			}
			cfg.AutoSyncIndex = saved.AutoSyncIndex
			cfg.UpdatedAt = saved.UpdatedAt
		}
	}
	return cfg
}

func (s *Service) SaveAudioMirrorConfig(in AudioMirrorConfig) (AudioMirrorConfig, error) {
	cur := s.GetAudioMirrorConfig()
	cur.CDNBaseURL = strings.TrimRight(strings.TrimSpace(in.CDNBaseURL), "/")
	cur.OfficialServerURL = strings.TrimRight(strings.TrimSpace(in.OfficialServerURL), "/")
	if strings.TrimSpace(in.ServerFilesDir) != "" {
		cur.ServerFilesDir = filepath.Clean(strings.TrimSpace(in.ServerFilesDir))
	}
	cur.AutoSyncIndex = in.AutoSyncIndex
	cur.UpdatedAt = time.Now().Format(time.RFC3339)

	if cur.CDNBaseURL != "" && !strings.HasPrefix(strings.ToLower(cur.CDNBaseURL), "https://") && !strings.HasPrefix(strings.ToLower(cur.CDNBaseURL), "http://") {
		return cur, fmt.Errorf("%w: CDN / 对象存储根地址必须以 https:// 或 http:// 开头", ErrCreationBadInput)
	}
	if cur.OfficialServerURL != "" && !strings.HasPrefix(strings.ToLower(cur.OfficialServerURL), "https://") && !strings.HasPrefix(strings.ToLower(cur.OfficialServerURL), "http://") {
		return cur, fmt.Errorf("%w: 云端曲库服务器地址必须以 https:// 或 http:// 开头", ErrCreationBadInput)
	}

	if err := os.MkdirAll(filepath.Dir(s.audioMirrorConfigFile()), 0o755); err != nil {
		return cur, err
	}
	raw, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return cur, err
	}
	if err := writeFileAtomicCreation(s.audioMirrorConfigFile(), raw, 0o600); err != nil {
		return cur, err
	}
	return cur, nil
}

// sanitizeAudioRelPath normalizes Windows/Unix relative paths inside the audio library and rejects traversal.
func sanitizeAudioRelPath(rawRel string) (string, bool) {
	s := strings.TrimSpace(strings.Trim(rawRel, `"`))
	if s == "" || strings.Contains(s, "\x00") {
		return "", false
	}
	slash := strings.ReplaceAll(s, `\`, "/")
	slash = strings.TrimLeft(slash, "/")
	if slash == "" {
		return "", false
	}
	parts := strings.Split(slash, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", false
		}
		cleanParts = append(cleanParts, p)
	}
	if len(cleanParts) == 0 {
		return "", false
	}
	joined := strings.Join(cleanParts, "/")
	ext := strings.ToLower(filepath.Ext(joined))
	if _, ok := supportedAudioExts[ext]; !ok {
		return "", false
	}
	return joined, true
}

func deriveRelativePathFromItem(item *AudioLibraryItem) string {
	if item == nil {
		return ""
	}
	if rel, ok := sanitizeAudioRelPath(item.RelativePath); ok {
		return rel
	}
	if item.FullPath != "" && item.SourceRoot != "" {
		fp := strings.ReplaceAll(normalizeComparablePath(item.FullPath), `\`, "/")
		sr := strings.TrimRight(strings.ReplaceAll(normalizeComparablePath(item.SourceRoot), `\`, "/"), "/")
		if sr != "" && len(fp) > len(sr)+1 && strings.EqualFold(fp[:len(sr)], sr) && fp[len(sr)] == '/' {
			if rel, ok := sanitizeAudioRelPath(fp[len(sr)+1:]); ok {
				return rel
			}
		}
	}
	ext := "." + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(item.Extension), "."))
	if _, ok := supportedAudioExts[ext]; !ok && item.FullPath != "" {
		ext = strings.ToLower(filepath.Ext(item.FullPath))
	}
	if _, ok := supportedAudioExts[ext]; !ok {
		ext = ".mp3"
	}
	baseName := strings.TrimSpace(item.Name) + ext
	if item.Folder != "" {
		if rel, ok := sanitizeAudioRelPath(item.Folder + "/" + baseName); ok {
			return rel
		}
	}
	if rel, ok := sanitizeAudioRelPath(baseName); ok {
		return rel
	}
	return ""
}

// openLibraryItemFileWithCloudFallback resolves a track via:
// 1. Direct local disk or dual-active LAN SMB share (0ms in studio LAN)
// 2. Server-hosted audio mirror directory (/data/audio-library/<RelativePath>)
// 3. Client local on-demand cache (<DataDir>/audio-cache/<id>.<ext>)
// 4. Remote HTTPS CDN / Object Storage (<cdnBaseUrl>/<RelativePath>) or Official Huahua Cloud Server stream-v2, caching locally!
func (s *Service) openLibraryItemFileWithCloudFallback(ctx context.Context, item *AudioLibraryItem, allowedRoots []string) (*os.File, string, string, bool, error) {
	if item == nil {
		return nil, "", "", false, ErrCreationNotFound
	}

	var firstErr error
	if strings.TrimSpace(item.FullPath) != "" {
		f, resolvedPath, mimeType, failoverUsed, err := openAudioFileWithFailover(item.FullPath, item.SourceRoot, allowedRoots)
		if err == nil {
			return f, resolvedPath, mimeType, failoverUsed, nil
		}
		if errors.Is(err, ErrCreationForbidden) {
			return nil, "", "", false, err
		}
		firstErr = err
	}

	relSlash := deriveRelativePathFromItem(item)
	ext := strings.ToLower(filepath.Ext(relSlash))
	if _, ok := supportedAudioExts[ext]; !ok {
		ext = "." + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(item.Extension), "."))
	}
	mimeType, ok := supportedAudioExts[ext]
	if !ok {
		ext = ".mp3"
		mimeType = "audio/mpeg"
	}

	cfg := s.GetAudioMirrorConfig()

	// 2. Check ServerFilesDir (/data/audio-library/<RelativePath>)
	if relSlash != "" && strings.TrimSpace(cfg.ServerFilesDir) != "" {
		hostRoot := filepath.Clean(cfg.ServerFilesDir)
		cand := filepath.Join(hostRoot, filepath.FromSlash(relSlash))
		if isPathStrictlyWithinRoot(cand, hostRoot) {
			if f, err := os.Open(cand); err == nil {
				if fi, stErr := f.Stat(); stErr == nil && !fi.IsDir() {
					return f, cand, mimeType, true, nil
				}
				_ = f.Close()
			}
		}
	}

	// 3. Check local disk cache (<DataDir>/audio-cache/<safeID>/<originalBaseName>)
	safeID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, strings.TrimSpace(item.ID))
	if safeID == "" {
		safeID = "track"
	}
	origBase := ""
	if relSlash != "" {
		origBase = filepath.Base(filepath.FromSlash(relSlash))
	}
	origBase = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r < 32 {
			return '_'
		}
		return r
	}, strings.TrimSpace(origBase))
	if origBase == "" || origBase == "." || origBase == ".." {
		origBase = safeID + ext
	} else if !strings.HasSuffix(strings.ToLower(origBase), ext) {
		origBase += ext
	}
	cachePath := filepath.Join(s.audioLocalCacheDir(), safeID, origBase)
	if f, err := os.Open(cachePath); err == nil {
		if fi, stErr := f.Stat(); stErr == nil && !fi.IsDir() && fi.Size() > 0 {
			return f, cachePath, mimeType, true, nil
		}
		_ = f.Close()
	}

	// 4. Remote HTTPS CDN / Official Server on-demand fetch + atomic local cache
	var candidateURLs []string
	if cfg.CDNBaseURL != "" && relSlash != "" {
		segs := strings.Split(relSlash, "/")
		for i, seg := range segs {
			segs[i] = url.PathEscape(seg)
		}
		candidateURLs = append(candidateURLs, cfg.CDNBaseURL+"/"+strings.Join(segs, "/"))
	}
	if s.mode == "local" && cfg.OfficialServerURL != "" && item.ID != "" {
		candidateURLs = append(candidateURLs, cfg.OfficialServerURL+"/api/v1/creation/audio-library/stream-v2/"+url.PathEscape(item.ID))
	}

	if len(candidateURLs) > 0 {
		if ctx == nil {
			ctx = context.Background()
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()

		client := &http.Client{Timeout: 25 * time.Second}
		for _, remoteURL := range candidateURLs {
			req, rErr := http.NewRequestWithContext(fetchCtx, http.MethodGet, remoteURL, nil)
			if rErr != nil {
				continue
			}
			resp, dErr := client.Do(req)
			if dErr != nil || resp == nil {
				continue
			}
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
				_ = resp.Body.Close()
				continue
			}
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "application/json") || strings.Contains(ct, "text/html") {
				_ = resp.Body.Close()
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxCloudAudioUploadBytes+1))
			_ = resp.Body.Close()
			if readErr != nil || len(data) == 0 || int64(len(data)) > maxCloudAudioUploadBytes {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err == nil {
				if writeFileAtomicCreation(cachePath, data, 0o600) == nil {
					if f, oErr := os.Open(cachePath); oErr == nil {
						return f, cachePath, mimeType, true, nil
					}
				}
			}
		}
	}

	if firstErr != nil {
		return nil, "", "", false, firstErr
	}
	return nil, "", "", false, fmt.Errorf("%w: 该音轨未包含有效源文件路径且未命中云端曲库镜像", ErrCreationNotFound)
}

// ExportAudioIndexBytes exports the server's loaded audio catalog as rawAudioIndexFile JSON
// so any Huahua desktop client nationwide can sync the full 26,000+ track catalog over HTTPS.
func (s *Service) ExportAudioIndexBytes() ([]byte, int, error) {
	s.ensureLocalAudioIndexLoaded()

	// Prefer serving original raw index file directly if present on disk
	for _, cand := range s.resolvePrimaryAudioIndexPaths() {
		if raw, err := os.ReadFile(cand); err == nil && len(raw) > 2 {
			raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
			s.audioMu.RLock()
			cnt := len(s.indexedItems)
			s.audioMu.RUnlock()
			return raw, cnt, nil
		}
	}

	s.audioMu.RLock()
	items := append([]AudioLibraryItem(nil), s.indexedItems...)
	roots := append([]string(nil), s.audioAllowedRoots...)
	s.audioMu.RUnlock()

	var out rawAudioIndexFile
	out.RootPaths = roots
	if len(roots) > 0 {
		out.RootPath = roots[0]
	}
	out.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	out.UpdatedBy = "huahua-cloud-mirror"
	for _, it := range items {
		out.Items = append(out.Items, struct {
			Name            string  `json:"Name"`
			FullPath        string  `json:"FullPath"`
			SourceRoot      string  `json:"SourceRoot"`
			RelativePath    string  `json:"RelativePath"`
			Folder          string  `json:"Folder"`
			Extension       string  `json:"Extension"`
			Kind            string  `json:"Kind"`
			DurationSeconds float64 `json:"DurationSeconds"`
			WaveformData    string  `json:"WaveformData"`
			SearchText      string  `json:"SearchText"`
		}{
			Name:            it.Name,
			FullPath:        it.FullPath,
			SourceRoot:      it.SourceRoot,
			RelativePath:    deriveRelativePathFromItem(&it),
			Folder:          it.Folder,
			Extension:       it.Extension,
			Kind:            it.Kind,
			DurationSeconds: it.DurationSeconds,
			WaveformData:    it.WaveformData,
		})
	}
	raw, err := json.Marshal(out)
	return raw, len(items), err
}

// SyncAudioIndexFromCloud downloads the official server's audio catalog index into local DataDir and reloads.
func (s *Service) SyncAudioIndexFromCloud(ctx context.Context, remoteServerURL string) (map[string]any, error) {
	cfg := s.GetAudioMirrorConfig()
	targetOrigin := strings.TrimRight(strings.TrimSpace(remoteServerURL), "/")
	if targetOrigin == "" {
		targetOrigin = cfg.OfficialServerURL
	}
	if targetOrigin == "" {
		return nil, fmt.Errorf("%w: 请提供云端曲库服务器地址", ErrCreationBadInput)
	}
	if !strings.HasPrefix(strings.ToLower(targetOrigin), "https://") && !strings.HasPrefix(strings.ToLower(targetOrigin), "http://") {
		return nil, fmt.Errorf("%w: 服务器地址必须以 https:// 或 http:// 开头", ErrCreationBadInput)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	syncCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(syncCtx, http.MethodGet, targetOrigin+"/api/v1/creation/audio-library/export-index", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接云端曲库失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("云端曲库返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var parsed rawAudioIndexFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析云端曲库索引失败: %w", err)
	}

	// Persist OfficialServerURL so subsequent track streams/Jianying imports automatically pull from this server
	if cfg.OfficialServerURL == "" {
		cfg.OfficialServerURL = targetOrigin
		_, _ = s.SaveAudioMirrorConfig(cfg)
	}

	destIndex := filepath.Join(s.stateDir, "audio-index.json")
	if err := os.MkdirAll(filepath.Dir(destIndex), 0o755); err != nil {
		return nil, err
	}
	if err := writeFileAtomicCreation(destIndex, raw, 0o600); err != nil {
		return nil, err
	}
	meta := s.ReloadAudioLibrary()
	return map[string]any{
		"ok":          true,
		"syncedCount": len(parsed.Items),
		"serverUrl":   targetOrigin,
		"meta":        meta,
	}, nil
}
