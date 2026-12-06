package ecosystem

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ecoRuntimeOverrides holds optional explicit paths (via Config, tests, or user mount APIs).
type ecoRuntimeOverrides struct {
	PetLibraryDir string
	LxMusicExe    string
	LxMusicData   string
	FilmExe       string
	FilmToolsDir  string
	ArcadeDir     string
	PiikExe       string
	LinksFile     string
}

func localAppDataDir() string {
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if runtime.GOOS == "windows" {
			return filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

func (s *Service) runtimeLinksCandidates() []string {
	s.mu.RLock()
	customLinks := strings.TrimSpace(s.overrides.LinksFile)
	stateDir := s.stateDir
	s.mu.RUnlock()
	return buildRuntimeLinksCandidates(customLinks, stateDir)
}

func (s *Service) runtimeLinksCandidatesLocked() []string {
	return buildRuntimeLinksCandidates(strings.TrimSpace(s.overrides.LinksFile), s.stateDir)
}

func buildRuntimeLinksCandidates(customLinks, stateDir string) []string {
	var files []string
	if customLinks != "" {
		files = append(files, customLinks)
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		files = append(files,
			filepath.Join(envData, "runtime-links.json"),
			filepath.Join(envData, "data", "runtimehub", "linkedPaths.json"),
		)
	}
	if stateDir != "" {
		parent := filepath.Dir(stateDir)
		files = append(files,
			filepath.Join(parent, "runtime-links.json"),
			filepath.Join(parent, "runtimehub", "linkedPaths.json"),
			filepath.Join(filepath.Dir(parent), "runtime-links.json"),
		)
	}
	if localApp := localAppDataDir(); localApp != "" {
		files = append(files,
			filepath.Join(localApp, "HuahuaToolboxV6", "runtime-links.json"),
			filepath.Join(localApp, "HuahuaToolboxV6", "data", "runtimehub", "linkedPaths.json"),
			filepath.Join(localApp, "花花的工具箱", "runtime-links.json"),
		)
	}
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		files = append(files, filepath.Join(filepath.Dir(exePath), "runtime-links.json"))
	}
	return dedupeStrings(files)
}

func (s *Service) readRuntimeLink(keys ...string) string {
	return readRuntimeLinkFromFiles(s.runtimeLinksCandidates(), keys...)
}

func (s *Service) readRuntimeLinkLocked(keys ...string) string {
	return readRuntimeLinkFromFiles(s.runtimeLinksCandidatesLocked(), keys...)
}

func readRuntimeLinkFromFiles(candidates []string, keys ...string) string {
	for _, file := range candidates {
		raw, err := os.ReadFile(file)
		if err != nil || len(raw) == 0 {
			continue
		}
		var root map[string]any
		if json.Unmarshal(raw, &root) != nil || root == nil {
			continue
		}
		for _, want := range keys {
			wantLow := strings.ToLower(strings.TrimSpace(want))
			if wantLow == "" {
				continue
			}
			// Flat schema: {"arcade": "C:\\..."}
			for k, v := range root {
				if strings.ToLower(strings.TrimSpace(k)) == wantLow {
					if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
						return strings.TrimSpace(str)
					}
				}
			}
			// Nested linkedPaths.json schema: {"linkedPaths": {"arcade": {"path": "..."}}}
			if nestedRaw, ok := root["linkedPaths"]; ok {
				if nested, ok := nestedRaw.(map[string]any); ok {
					for k, v := range nested {
						if strings.ToLower(strings.TrimSpace(k)) != wantLow {
							continue
						}
						if rec, ok := v.(map[string]any); ok {
							if str, ok := rec["path"].(string); ok && strings.TrimSpace(str) != "" {
								return strings.TrimSpace(str)
							}
						}
					}
				}
			}
		}
	}
	return ""
}

func (s *Service) saveRuntimeLink(key, targetPath string) error {
	key = strings.ToLower(strings.TrimSpace(key))
	targetPath = strings.TrimSpace(targetPath)
	if key == "" || targetPath == "" {
		return ErrEcoBadInput
	}
	s.mu.RLock()
	customLinks := strings.TrimSpace(s.overrides.LinksFile)
	stateDir := s.stateDir
	s.mu.RUnlock()

	linksFile := customLinks
	if linksFile == "" {
		if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
			linksFile = filepath.Join(envData, "runtime-links.json")
		} else if stateDir != "" {
			linksFile = filepath.Join(filepath.Dir(stateDir), "runtime-links.json")
		} else if localApp := localAppDataDir(); localApp != "" {
			linksFile = filepath.Join(localApp, "HuahuaToolboxV6", "runtime-links.json")
		}
	}
	if linksFile == "" {
		return ErrEcoBadInput
	}
	if err := os.MkdirAll(filepath.Dir(linksFile), 0o755); err != nil {
		return err
	}
	data := make(map[string]any)
	if raw, err := os.ReadFile(linksFile); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &data)
	}
	data[key] = targetPath
	data["updatedAt"] = time.Now().UTC().Format(time.RFC3339)

	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := linksFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, linksFile); err != nil {
		_ = os.Remove(linksFile)
		if err2 := os.Rename(tmp, linksFile); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

func toolRootCandidates(subPath string) []string {
	var out []string
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		exeDir := filepath.Dir(exePath)
		out = append(out,
			filepath.Join(exeDir, "tools", subPath),
			filepath.Join(filepath.Dir(exeDir), "tools", subPath),
			filepath.Join(exeDir, subPath),
		)
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		cur := cwd
		for i := 0; i < 6 && cur != ""; i++ {
			out = append(out, filepath.Join(cur, "tools", subPath))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		out = append(out,
			filepath.Join(envData, "runtimes", subPath),
			filepath.Join(envData, "tools", subPath),
		)
	}
	if localApp := localAppDataDir(); localApp != "" {
		out = append(out,
			filepath.Join(localApp, "花花的工具箱", "tools", subPath),
			filepath.Join(localApp, "HuahuaToolboxV6", "tools", subPath),
			filepath.Join(localApp, "HuahuaToolboxV6", "runtimes", subPath),
		)
	}
	return dedupeStrings(out)
}

// DiscoverPetLibraryDir resolves the real tools\pet-library directory containing catalog.json and RGBA sprite PNGs.
func (s *Service) DiscoverPetLibraryDir() string {
	s.mu.RLock()
	dir := s.discoverPetLibraryDirLocked()
	s.mu.RUnlock()
	return dir
}

func (s *Service) discoverPetLibraryDirLocked() string {
	override := strings.TrimSpace(s.overrides.PetLibraryDir)
	candidates := []string{
		override,
		s.readRuntimeLinkLocked("pet-library", "pet_library", "petlibrary"),
		strings.TrimSpace(os.Getenv("HUAHUA_PET_LIBRARY_DIR")),
	}
	candidates = append(candidates, toolRootCandidates("pet-library")...)

	for _, raw := range dedupeStrings(candidates) {
		if dir := normalizePetLibraryDir(raw); dir != "" {
			return dir
		}
	}
	return ""
}

func normalizePetLibraryDir(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}
	tryDirs := []string{
		clean,
		filepath.Join(clean, "tools", "pet-library"),
		filepath.Join(clean, "pet-library"),
	}
	for _, d := range tryDirs {
		if fi, err := os.Stat(filepath.Join(d, "catalog.json")); err == nil && !fi.IsDir() {
			if abs, err := filepath.Abs(d); err == nil {
				return abs
			}
			return d
		}
	}
	return ""
}

// DiscoverFallbackKittenPNG locates the bundled transparent golden tabby cat PNG (huahua-wave-256.png).
func (s *Service) DiscoverFallbackKittenPNG() string {
	var candidates []string
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "ui", "brand", "huahua-wave-256.png"),
			filepath.Join(exeDir, "brand", "huahua-wave-256.png"),
			filepath.Join(exeDir, "assets", "huahua-wave-256.png"),
		)
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		cur := cwd
		for i := 0; i < 6 && cur != ""; i++ {
			candidates = append(candidates,
				filepath.Join(cur, "apps", "workspace-ui", "public", "brand", "huahua-wave-256.png"),
				filepath.Join(cur, "apps", "workspace-web", "brand", "huahua-wave-256.png"),
				filepath.Join(cur, "ui", "brand", "huahua-wave-256.png"),
			)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	for _, p := range dedupeStrings(candidates) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// DiscoverLxMusicExe locates lx-music-desktop.exe across app tools, runtime-links.json, and legacy install dirs.
func (s *Service) DiscoverLxMusicExe() string {
	s.mu.RLock()
	override := strings.TrimSpace(s.overrides.LxMusicExe)
	s.mu.RUnlock()

	candidates := []string{
		override,
		s.readRuntimeLink("lx-music", "lxmusic"),
		strings.TrimSpace(os.Getenv("HUAHUA_LXMUSIC_DIR")),
	}
	candidates = append(candidates, toolRootCandidates("lx-music")...)
	if localApp := localAppDataDir(); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "Programs", "lx-music-desktop", "lx-music-desktop.exe"),
		)
	}
	for _, envProg := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := strings.TrimSpace(os.Getenv(envProg)); base != "" {
			candidates = append(candidates, filepath.Join(base, "lx-music-desktop", "lx-music-desktop.exe"))
		}
	}
	for _, raw := range dedupeStrings(candidates) {
		if exe := normalizeExePath(raw, "lx-music-desktop.exe", "lx-music"); exe != "" {
			return exe
		}
	}
	return ""
}

// DiscoverHuahuaFilm locates standalone HuahuaFilm.exe and tools\huahua-film directory.
func (s *Service) DiscoverHuahuaFilm() (exePath string, toolsDir string) {
	s.mu.RLock()
	overrideExe := strings.TrimSpace(s.overrides.FilmExe)
	overrideTools := strings.TrimSpace(s.overrides.FilmToolsDir)
	s.mu.RUnlock()

	exeCandidates := []string{
		overrideExe,
		s.readRuntimeLink("huahua-film", "film"),
		strings.TrimSpace(os.Getenv("HUAHUA_FILM_EXE")),
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		d := filepath.Dir(exe)
		exeCandidates = append(exeCandidates,
			filepath.Join(d, "HuahuaFilm.exe"),
			filepath.Join(d, "tools", "huahua-film", "HuahuaFilm.exe"),
			filepath.Join(filepath.Dir(d), "HuahuaFilm.exe"),
		)
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		cur := cwd
		for i := 0; i < 6 && cur != ""; i++ {
			exeCandidates = append(exeCandidates,
				filepath.Join(cur, "HuahuaFilm.exe"),
				filepath.Join(cur, "build", "bin", "HuahuaFilm.exe"),
				filepath.Join(cur, "build", "stage", "app", "HuahuaFilm.exe"),
				filepath.Join(cur, "apps", "huahua-film", "bin", "Release", "net48", "HuahuaFilm.exe"),
			)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if localApp := localAppDataDir(); localApp != "" {
		exeCandidates = append(exeCandidates,
			filepath.Join(localApp, "HuahuaToolboxV6", "HuahuaFilm.exe"),
			filepath.Join(localApp, "花花的工具箱", "HuahuaFilm.exe"),
			filepath.Join(localApp, "花花的工具箱", "tools", "huahua-film", "HuahuaFilm.exe"),
		)
	}
	for _, raw := range dedupeStrings(exeCandidates) {
		if found := normalizeExePath(raw, "HuahuaFilm.exe", "huahua-film"); found != "" {
			exePath = found
			break
		}
	}

	toolsCandidates := []string{
		overrideTools,
		s.readRuntimeLink("huahua-film-tools"),
	}
	toolsCandidates = append(toolsCandidates, toolRootCandidates("huahua-film")...)
	for _, raw := range dedupeStrings(toolsCandidates) {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		if fi, err := os.Stat(clean); err == nil && fi.IsDir() {
			if _, err2 := os.Stat(filepath.Join(clean, "sources.json")); err2 == nil {
				if abs, err3 := filepath.Abs(clean); err3 == nil {
					toolsDir = abs
				} else {
					toolsDir = clean
				}
				break
			}
			if _, err2 := os.Stat(filepath.Join(clean, "index.html")); err2 == nil {
				if abs, err3 := filepath.Abs(clean); err3 == nil {
					toolsDir = abs
				} else {
					toolsDir = clean
				}
				break
			}
		}
	}
	return exePath, toolsDir
}

// DiscoverArcadeDir locates the real 316MB tools\arcade directory.
func (s *Service) DiscoverArcadeDir() string {
	s.mu.RLock()
	override := strings.TrimSpace(s.overrides.ArcadeDir)
	s.mu.RUnlock()

	candidates := []string{
		override,
		s.readRuntimeLink("arcade", "arcade-games"),
		strings.TrimSpace(os.Getenv("HUAHUA_ARCADE_DIR")),
	}
	candidates = append(candidates, toolRootCandidates("arcade")...)
	for _, raw := range dedupeStrings(candidates) {
		if dir := normalizeArcadeDir(raw); dir != "" {
			return dir
		}
	}
	return ""
}

func normalizeArcadeDir(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}
	tryDirs := []string{
		clean,
		filepath.Join(clean, "tools", "arcade"),
		filepath.Join(clean, "arcade"),
	}
	for _, d := range tryDirs {
		// Valid arcade dir contains fcgame/ or tank.html or index.html
		for _, marker := range []string{
			filepath.Join(d, "fcgame", "roms"),
			filepath.Join(d, "fcgame", "catalog.json"),
			filepath.Join(d, "tank.html"),
			filepath.Join(d, "index.html"),
		} {
			if _, err := os.Stat(marker); err == nil {
				if abs, err2 := filepath.Abs(d); err2 == nil {
					return abs
				}
				return d
			}
		}
	}
	return ""
}

// DiscoverPiikExe locates the real 105MB tools\piik\piik-app.exe executable.
func (s *Service) DiscoverPiikExe() string {
	s.mu.RLock()
	override := strings.TrimSpace(s.overrides.PiikExe)
	s.mu.RUnlock()

	candidates := []string{
		override,
		s.readRuntimeLink("piik", "piik-lan"),
		strings.TrimSpace(os.Getenv("HUAHUA_PIIK_DIR")),
	}
	candidates = append(candidates, toolRootCandidates("piik")...)
	for _, raw := range dedupeStrings(candidates) {
		if exe := normalizeExePath(raw, "piik-app.exe", "piik"); exe != "" {
			return exe
		}
	}
	return ""
}

func normalizeExePath(raw, exeName, toolSubdir string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		if strings.EqualFold(filepath.Base(clean), exeName) {
			if abs, err := filepath.Abs(clean); err == nil {
				return abs
			}
			return clean
		}
		clean = filepath.Dir(clean)
	}
	tryPaths := []string{
		filepath.Join(clean, exeName),
		filepath.Join(clean, "tools", toolSubdir, exeName),
		filepath.Join(clean, toolSubdir, exeName),
	}
	for _, p := range tryPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return ""
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, raw := range in {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(trimmed))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}
