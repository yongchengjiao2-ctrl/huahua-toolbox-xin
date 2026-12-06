package ecosystem

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rawPetLibraryEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	License  string `json:"license"`
	Author   string `json:"author"`
	URL      string `json:"url"`
	BlobSha1 string `json:"blobSha1"`
	Sha256   string `json:"sha256"`
	Frames   int    `json:"frames"`
	Columns  int    `json:"columns"`
	Kind     string `json:"kind"`
	Bundled  string `json:"bundled"`
}

type PetLibraryCategory struct {
	Name       string `json:"name"`
	TotalCount int    `json:"totalCount"`
	ReadyCount int    `json:"readyCount"`
}

type PetLibraryResponse struct {
	Detected         bool                 `json:"detected"`
	PetLibraryDir    string               `json:"petLibraryDir"`
	CatalogCount     int                  `json:"catalogCount"`
	BundledCount     int                  `json:"bundledCount"`
	LocalReadyCount  int                  `json:"localReadyCount"`
	TotalCount       int                  `json:"totalCount"`
	MatchedCount     int                  `json:"matchedCount"`
	Categories       []PetLibraryCategory `json:"categories"`
	Characters       []PetCharacter       `json:"characters"`
	FallbackAsset    string               `json:"fallbackAsset"`
	State            *DesktopPetConfig    `json:"state,omitempty"`
}

func desktopPetCachePath(id string) string {
	localApp := localAppDataDir()
	if localApp == "" || strings.TrimSpace(id) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(localApp, "HuahuaToolbox", "DesktopPets", "cache", hex.EncodeToString(sum[:])+".png")
}

func resolvePetLocalSpritePath(libDir string, id, bundledFile string) string {
	if libDir != "" && bundledFile != "" && filepath.Base(bundledFile) == bundledFile {
		p := filepath.Join(libDir, bundledFile)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	// Compatibility aliases for bundled sprites
	if libDir != "" {
		var alias string
		switch id {
		case "corgi-companion":
			alias = "corgi-companion--cxian0928-afk.png"
		case "desk-otter":
			alias = "desk-otter--zihualiu1997.png"
		case "dsh-default", "default-dsh":
			alias = "default-dsh.png"
		}
		if alias != "" {
			p := filepath.Join(libDir, alias)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	if cached := desktopPetCachePath(id); cached != "" {
		if fi, err := os.Stat(cached); err == nil && !fi.IsDir() {
			return cached
		}
	}
	return ""
}

func (s *Service) reloadPetLibraryLocked() {
	libDir := s.discoverPetLibraryDirLocked()
	s.petLibDir = libDir
	s.petPreviewCache = make(map[string][]byte)

	catalogFile := ""
	if libDir != "" {
		cand := filepath.Join(libDir, "catalog.json")
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			catalogFile = cand
		}
	}
	if catalogFile == "" && s.petCatalogPath != "" {
		catalogFile = s.petCatalogPath
	}

	var ext []rawPetLibraryEntry
	if catalogFile != "" {
		if raw, err := os.ReadFile(catalogFile); err == nil {
			clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
			_ = json.Unmarshal(clean, &ext)
		}
	}

	s.petCatalogCount = len(ext)

	// Start with canonical Huahua built-in entries (preserves huahua-kitten & whale-musume compatibility)
	// followed by all real 469 pet-library entries (prioritizing locally ready bundled RGBA sprites first).
	var readyList []PetCharacter
	var remoteList []PetCharacter
	seen := make(map[string]bool, len(ext)+16)

	fallbackPNG := s.DiscoverFallbackKittenPNG()
	huahua := PetCharacter{
		ID:          "huahua-kitten",
		Name:        "花花金渐层小猫 · 原生看板",
		Source:      "Huahua Studio",
		Category:    "Huahua Studio",
		Author:      "Huahua Toolbox Team",
		License:     "MIT",
		Frames:      1,
		Columns:     1,
		Kind:        "builtin",
		Avatar:      "🐱",
		Bundled:     true,
		LocalReady:  fallbackPNG != "",
		PreviewURL:  "/api/v1/ecosystem/pets/preview?id=huahua-kitten&mode=frame",
		SpriteURL:   "/api/v1/ecosystem/pets/preview?id=huahua-kitten&mode=sheet",
	}
	whale := PetCharacter{
		ID:         "whale-musume",
		Name:       "鲸鱼娘 · Whale Musume 深海伴侣",
		Source:     "Whale Musume",
		Category:   "Huahua Studio",
		Author:     "Whale-Musume Contributors",
		License:    "MIT",
		Frames:     60,
		Columns:    8,
		Kind:       "builtin",
		Avatar:     "🐋",
		Bundled:    true,
		LocalReady: fallbackPNG != "",
		PreviewURL: "/api/v1/ecosystem/pets/preview?id=whale-musume&mode=frame",
		SpriteURL:  "/api/v1/ecosystem/pets/preview?id=whale-musume&mode=sheet",
	}
	seen[huahua.ID] = true
	seen[whale.ID] = true
	readyList = append(readyList, huahua, whale)

	for _, e := range ext {
		id := strings.TrimSpace(e.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		src := defaultStrE(e.Source, "DSH Pet")
		cols := e.Columns
		if cols <= 0 {
			cols = 8
		}
		frames := maxIntE(1, e.Frames)
		kind := defaultStrE(e.Kind, "atlas")
		localPath := resolvePetLocalSpritePath(libDir, id, strings.TrimSpace(e.Bundled))
		localReady := localPath != ""
		bundled := strings.TrimSpace(e.Bundled) != ""
		avatar := "🐾"
		lowID := strings.ToLower(id)
		switch {
		case strings.Contains(lowID, "corgi"):
			avatar = "🐶"
		case strings.Contains(lowID, "otter"):
			avatar = "🦦"
		case strings.Contains(lowID, "cat") || strings.Contains(lowID, "neko") || strings.Contains(lowID, "dsh"):
			avatar = "🐱"
		}
		pc := PetCharacter{
			ID:          id,
			Name:        defaultStrE(e.Name, id),
			Source:      src,
			Category:    src,
			Author:      defaultStrE(e.Author, "Open Source Contributors"),
			License:     defaultStrE(e.License, "MIT"),
			Frames:      frames,
			Columns:     cols,
			Kind:        kind,
			Avatar:      avatar,
			Bundled:     bundled,
			BundledFile: strings.TrimSpace(e.Bundled),
			RemoteURL:   strings.TrimSpace(e.URL),
			LocalReady:  localReady,
			PreviewURL:  "/api/v1/ecosystem/pets/preview?id=" + url.QueryEscape(id) + "&mode=frame",
			SpriteURL:   "/api/v1/ecosystem/pets/preview?id=" + url.QueryEscape(id) + "&mode=sheet",
		}
		if localReady || bundled {
			readyList = append(readyList, pc)
		} else {
			remoteList = append(remoteList, pc)
		}
	}

	// Keep compatibility with legacy alias IDs if they weren't present in catalog
	for _, legacy := range featuredPetCatalog() {
		if seen[legacy.ID] {
			continue
		}
		seen[legacy.ID] = true
		localPath := resolvePetLocalSpritePath(libDir, legacy.ID, "")
		legacy.Category = legacy.Source
		legacy.LocalReady = localPath != ""
		legacy.Columns = 8
		if legacy.ID == "corgi-companion" {
			legacy.BundledFile = "corgi-companion--cxian0928-afk.png"
			legacy.Kind = "atlas"
			legacy.Frames = 72
		} else if legacy.ID == "desk-otter" {
			legacy.BundledFile = "desk-otter--zihualiu1997.png"
			legacy.Kind = "atlas"
			legacy.Frames = 72
		}
		legacy.PreviewURL = "/api/v1/ecosystem/pets/preview?id=" + url.QueryEscape(legacy.ID) + "&mode=frame"
		legacy.SpriteURL = "/api/v1/ecosystem/pets/preview?id=" + url.QueryEscape(legacy.ID) + "&mode=sheet"
		if legacy.LocalReady {
			readyList = append(readyList, legacy)
		} else {
			remoteList = append(remoteList, legacy)
		}
	}

	s.allPets = append(readyList, remoteList...)
}

// ListPetLibrary searches & filters the real 469-pet catalog with category stats and real asset readiness.
func (s *Service) ListPetLibrary(query, category string, localOnly bool, offset, limit int) PetLibraryResponse {
	s.ensurePetsLoaded()
	if limit <= 0 || limit > 500 {
		limit = 60
	}
	if offset < 0 {
		offset = 0
	}
	q := strings.ToLower(strings.TrimSpace(query))
	catFilter := strings.ToLower(strings.TrimSpace(category))

	s.mu.RLock()
	pets := s.allPets
	libDir := s.petLibDir
	catCount := s.petCatalogCount
	s.mu.RUnlock()

	catMap := make(map[string]*PetLibraryCategory)
	bundledCount := 0
	localReadyCount := 0
	var matched []PetCharacter

	for _, p := range pets {
		catName := defaultStrE(p.Category, p.Source)
		cs, ok := catMap[catName]
		if !ok {
			cs = &PetLibraryCategory{Name: catName}
			catMap[catName] = cs
		}
		cs.TotalCount++
		if p.LocalReady {
			cs.ReadyCount++
			localReadyCount++
		}
		if p.Bundled {
			bundledCount++
		}

		if localOnly && !p.LocalReady {
			continue
		}
		if catFilter != "" && catFilter != "all" {
			if strings.ToLower(catName) != catFilter && strings.ToLower(p.Source) != catFilter {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(p.Name + " " + p.Source + " " + p.Author + " " + p.ID + " " + p.BundledFile)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		matched = append(matched, p)
	}

	var cats []PetLibraryCategory
	for _, c := range catMap {
		cats = append(cats, *c)
	}
	sort.Slice(cats, func(i, j int) bool {
		if cats[i].ReadyCount != cats[j].ReadyCount {
			return cats[i].ReadyCount > cats[j].ReadyCount
		}
		return cats[i].TotalCount > cats[j].TotalCount
	})

	start := offset
	if start > len(matched) {
		start = len(matched)
	}
	end := start + limit
	if end > len(matched) {
		end = len(matched)
	}
	page := make([]PetCharacter, 0, end-start)
	page = append(page, matched[start:end]...)

	return PetLibraryResponse{
		Detected:        libDir != "",
		PetLibraryDir:   libDir,
		CatalogCount:    catCount,
		BundledCount:    bundledCount,
		LocalReadyCount: localReadyCount,
		TotalCount:      len(pets),
		MatchedCount:    len(matched),
		Categories:      cats,
		Characters:      page,
		FallbackAsset:   "/brand/huahua-wave-256.png",
	}
}

// MountPetLibraryDir validates a user-chosen pet-library directory, persists it into runtime-links.json, and reloads the catalog.
func (s *Service) MountPetLibraryDir(rawPath string) (string, int, error) {
	norm := normalizePetLibraryDir(rawPath)
	if norm == "" {
		return "", 0, fmt.Errorf("%w: 所选目录中未找到有效的 pet-library/catalog.json", ErrEcoBadInput)
	}
	s.mu.Lock()
	s.overrides.PetLibraryDir = norm
	s.reloadPetLibraryLocked()
	count := s.petCatalogCount
	s.mu.Unlock()
	_ = s.saveRuntimeLink("pet-library", norm)
	return norm, count, nil
}

// SetPetLibraryDir sets an explicit pet-library override (used by tests and programmatic wiring) and refreshes catalog.
func (s *Service) SetPetLibraryDir(dir string) {
	s.mu.Lock()
	s.overrides.PetLibraryDir = strings.TrimSpace(dir)
	s.reloadPetLibraryLocked()
	s.mu.Unlock()
}

// RenderPetPreviewPNG returns real RGBA PNG bytes for a pet's cropped first frame (mode="frame")
// or full spritesheet (mode="sheet"), falling back gracefully to huahua-wave-256.png when a remote sprite isn't locally cached.
func (s *Service) RenderPetPreviewPNG(petID, mode string) ([]byte, string, error) {
	s.ensurePetsLoaded()
	id := strings.TrimSpace(petID)
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "sheet" {
		m = "frame"
	}

	cacheKey := id + "|" + m
	s.mu.RLock()
	if cached, ok := s.petPreviewCache[cacheKey]; ok && len(cached) > 0 {
		s.mu.RUnlock()
		return cached, "image/png", nil
	}
	libDir := s.petLibDir
	var found *PetCharacter
	for i := range s.allPets {
		if s.allPets[i].ID == id {
			cp := s.allPets[i]
			found = &cp
			break
		}
	}
	s.mu.RUnlock()

	var localFile string
	if found != nil {
		localFile = resolvePetLocalSpritePath(libDir, found.ID, found.BundledFile)
		if localFile == "" {
			if cp := s.petCacheFilePath(found.ID); cp != "" {
				if fi, err := os.Stat(cp); err == nil && !fi.IsDir() && fi.Size() > 64 {
					localFile = cp
				}
			}
		}
		// Automatically fetch & cache remote pet sprite PNG on first request so all 469 pets actually link & open!
		if localFile == "" && strings.TrimSpace(found.RemoteURL) != "" {
			if downloaded, dErr := s.ensurePetSpriteDownloaded(found); dErr == nil && downloaded != "" {
				localFile = downloaded
			}
		}
	}

	// If local RGBA spritesheet exists, serve full sheet or cropped frame-0 PNG
	if localFile != "" {
		raw, err := os.ReadFile(localFile)
		if err == nil && len(raw) > 0 {
			if m == "sheet" {
				return raw, "image/png", nil
			}
			cropped, cropErr := cropFirstSpriteFramePNG(raw, found)
			if cropErr == nil && len(cropped) > 0 {
				s.mu.Lock()
				if s.petPreviewCache == nil {
					s.petPreviewCache = make(map[string][]byte)
				}
				if len(s.petPreviewCache) < 256 {
					s.petPreviewCache[cacheKey] = cropped
				}
				s.mu.Unlock()
				return cropped, "image/png", nil
			}
			return raw, "image/png", nil
		}
	}

	// Canonical Huahua kitten uses the real brand PNG when available
	if id == "" || id == "huahua-kitten" {
		if fb := s.DiscoverFallbackKittenPNG(); fb != "" {
			if raw, err := os.ReadFile(fb); err == nil && len(raw) > 0 {
				return raw, "image/png", nil
			}
		}
	}

	// For default-dsh use bundled default-dsh.png if present
	if (id == "dsh-default" || id == "default-dsh") && libDir != "" {
		if raw, err := os.ReadFile(filepath.Join(libDir, "default-dsh.png")); err == nil && len(raw) > 0 {
			if m == "sheet" {
				return raw, "image/png", nil
			}
			if cropped, err2 := cropFirstSpriteFramePNG(raw, &PetCharacter{Columns: 8, Frames: 48, Kind: "video"}); err2 == nil {
				return cropped, "image/png", nil
			}
			return raw, "image/png", nil
		}
	}

	// Distinct procedural character sprite fallback (never collapses all 469 pets to the exact same cat!)
	if proc, pErr := renderProceduralPetPNG(id, found); pErr == nil && len(proc) > 0 {
		s.mu.Lock()
		if s.petPreviewCache == nil {
			s.petPreviewCache = make(map[string][]byte)
		}
		if len(s.petPreviewCache) < 256 {
			s.petPreviewCache[cacheKey] = proc
		}
		s.mu.Unlock()
		return proc, "image/png", nil
	}

	// Ultimate fallback
	if fb := s.DiscoverFallbackKittenPNG(); fb != "" {
		if raw, err := os.ReadFile(fb); err == nil && len(raw) > 0 {
			return raw, "image/png", nil
		}
	}

	return nil, "", fmt.Errorf("%w: 未找到桌宠预览图资源", ErrEcoNotFound)
}

func cropFirstSpriteFramePNG(raw []byte, meta *PetCharacter) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image")
	}

	cols := 8
	frames := 48
	kind := "video"
	if meta != nil {
		if meta.Columns > 0 {
			cols = meta.Columns
		}
		if meta.Frames > 0 {
			frames = meta.Frames
		}
		if meta.Kind != "" {
			kind = meta.Kind
		}
	}
	if w < cols*8 {
		cols = 1
	}

	cellW := w / cols
	rowCount := 1
	cellH := h
	if kind == "atlas" {
		rowCount = 9
		if h >= 208*rowCount {
			cellH = 208
		} else {
			cellH = h / rowCount
		}
	} else {
		rowCount = int(math.Ceil(float64(maxIntE(1, frames)) / float64(cols)))
		if rowCount < 1 {
			rowCount = 1
		}
		cellH = h / rowCount
	}
	if cellW < 1 || cellH < 1 {
		return raw, nil
	}

	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)

	// Find first cell with visible alpha pixels
	pickX, pickY := 0, 0
	foundVisible := false
	for idx := 0; idx < rowCount*cols; idx++ {
		cx := (idx % cols) * cellW
		cy := (idx / cols) * cellH
		if cy+cellH > h || cx+cellW > w {
			continue
		}
		if cellHasVisiblePixels(rgba, cx, cy, cellW, cellH) {
			pickX, pickY = cx, cy
			foundVisible = true
			break
		}
	}
	if !foundVisible {
		pickX, pickY = 0, 0
	}

	// Tightly crop transparent padding around the chosen cell
	minX, minY := cellW, cellH
	maxX, maxY := -1, -1
	for y := 0; y < cellH; y++ {
		for x := 0; x < cellW; x++ {
			off := rgba.PixOffset(pickX+x, pickY+y)
			if rgba.Pix[off+3] >= 12 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}

	if maxX < minX || maxY < minY {
		minX, minY, maxX, maxY = 0, 0, cellW-1, cellH-1
	} else {
		// Small 4px breathing padding
		if minX > 4 {
			minX -= 4
		} else {
			minX = 0
		}
		if minY > 4 {
			minY -= 4
		} else {
			minY = 0
		}
		if maxX+4 < cellW {
			maxX += 4
		} else {
			maxX = cellW - 1
		}
		if maxY+4 < cellH {
			maxY += 4
		} else {
			maxY = cellH - 1
		}
	}

	cw := maxX - minX + 1
	ch := maxY - minY + 1
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(dst, dst.Bounds(), rgba, image.Pt(pickX+minX, pickY+minY), draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func cellHasVisiblePixels(rgba *image.NRGBA, cx, cy, cw, ch int) bool {
	for y := 0; y < ch; y += 2 {
		for x := 0; x < cw; x += 2 {
			off := rgba.PixOffset(cx+x, cy+y)
			if rgba.Pix[off+3] >= 16 {
				return true
			}
		}
	}
	return false
}
