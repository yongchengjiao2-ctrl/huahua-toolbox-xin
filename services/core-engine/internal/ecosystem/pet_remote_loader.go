package ecosystem

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxRemotePetBytes = 12 << 20 // 12 MiB cap per spritesheet

var (
	petDownloadMu       sync.Mutex
	petDownloadInflight = map[string]*sync.Mutex{}
)

func (s *Service) petCacheFilePath(id string) string {
	if p := desktopPetCachePath(id); p != "" {
		return p
	}
	s.mu.RLock()
	stDir := s.stateDir
	s.mu.RUnlock()
	if strings.TrimSpace(stDir) == "" || strings.TrimSpace(id) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(stDir, "pet-cache", hex.EncodeToString(sum[:])+".png")
}

func isSafePublicPetURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}

func newPetDownloadClient() *http.Client {
	dialer := &net.Dialer{Timeout: 6 * time.Second}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				ip := ipAddr.IP
				if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
					return nil, fmt.Errorf("blocked private ip %s", ip.String())
				}
			}
			for _, ipAddr := range ips {
				if conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port)); dErr == nil {
					return conn, nil
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Timeout: 12 * time.Second, Transport: tr}
}

// ensurePetSpriteDownloaded downloads a remote pet PNG spritesheet on demand and caches it atomically to disk.
func (s *Service) ensurePetSpriteDownloaded(found *PetCharacter) (string, error) {
	if found == nil || strings.TrimSpace(found.RemoteURL) == "" {
		return "", fmt.Errorf("无远程桌宠资源地址")
	}
	cachePath := s.petCacheFilePath(found.ID)
	if cachePath == "" {
		return "", fmt.Errorf("无法定位桌宠缓存目录")
	}
	if fi, err := os.Stat(cachePath); err == nil && !fi.IsDir() && fi.Size() > 64 {
		return cachePath, nil
	}
	if !isSafePublicPetURL(found.RemoteURL) {
		return "", fmt.Errorf("桌宠资源地址不合法")
	}

	petDownloadMu.Lock()
	lock := petDownloadInflight[found.ID]
	if lock == nil {
		lock = &sync.Mutex{}
		petDownloadInflight[found.ID] = lock
	}
	petDownloadMu.Unlock()

	lock.Lock()
	defer lock.Unlock()

	if fi, err := os.Stat(cachePath); err == nil && !fi.IsDir() && fi.Size() > 64 {
		return cachePath, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, found.RemoteURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "HuahuaToolbox-PetLoader/6.1")
	resp, err := newPetDownloadClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRemotePetBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) < 64 || len(raw) > maxRemotePetBytes {
		return "", fmt.Errorf("下载文件尺寸无效")
	}
	// Verify PNG signature
	if !bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "", fmt.Errorf("远程桌宠文件非标准 PNG")
	}

	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return "", err
	}
	tmp := cachePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, cachePath); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}

	s.mu.Lock()
	for i := range s.allPets {
		if s.allPets[i].ID == found.ID {
			s.allPets[i].LocalReady = true
			break
		}
	}
	delete(s.petPreviewCache, found.ID+"|frame")
	delete(s.petPreviewCache, found.ID+"|sheet")
	s.mu.Unlock()
	return cachePath, nil
}

// EnsurePetsReady triggers on-demand sprite download for one or more pet IDs and returns readiness results.
func (s *Service) EnsurePetsReady(ids []string) map[string]any {
	s.ensurePetsLoaded()
	if len(ids) > 24 {
		ids = ids[:24]
	}
	results := make(map[string]any, len(ids))
	readyCount := 0
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		s.mu.RLock()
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
		if found == nil {
			results[id] = map[string]any{"ready": false, "error": "not_found"}
			continue
		}
		if lp := resolvePetLocalSpritePath(libDir, found.ID, found.BundledFile); lp != "" {
			readyCount++
			results[id] = map[string]any{"ready": true, "source": "local", "path": lp}
			continue
		}
		if cp := s.petCacheFilePath(found.ID); cp != "" {
			if fi, err := os.Stat(cp); err == nil && !fi.IsDir() && fi.Size() > 64 {
				readyCount++
				results[id] = map[string]any{"ready": true, "source": "cache", "path": cp}
				continue
			}
		}
		if found.RemoteURL != "" {
			if p, err := s.ensurePetSpriteDownloaded(found); err == nil && p != "" {
				readyCount++
				results[id] = map[string]any{"ready": true, "source": "downloaded", "path": p}
				continue
			} else {
				results[id] = map[string]any{"ready": false, "source": "procedural", "error": err.Error()}
				continue
			}
		}
		// Built-in procedural/bundled pets are always usable
		readyCount++
		results[id] = map[string]any{"ready": true, "source": "builtin"}
	}
	return map[string]any{
		"ok":         true,
		"readyCount": readyCount,
		"results":    results,
	}
}

// renderProceduralPetPNG creates a unique, cute, transparent-background RGBA character sprite PNG
// keyed deterministically by pet ID so every character is visually distinct even offline without remote PNG packs.
func renderProceduralPetPNG(petID string, meta *PetCharacter) ([]byte, error) {
	const size = 160
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(petID))))
	palettes := [][3]color.NRGBA{
		{{246, 174, 86, 255}, {255, 226, 179, 255}, {92, 54, 24, 255}},   // Golden cat
		{{78, 168, 222, 255}, {198, 236, 255, 255}, {24, 62, 102, 255}},  // Ocean whale
		{{235, 146, 82, 255}, {255, 244, 230, 255}, {98, 52, 28, 255}},   // Corgi
		{{164, 128, 98, 255}, {236, 220, 200, 255}, {68, 48, 36, 255}},   // Otter
		{{162, 122, 232, 255}, {232, 220, 255, 255}, {58, 38, 102, 255}}, // Lavender spirit
		{{92, 198, 152, 255}, {214, 248, 232, 255}, {28, 86, 62, 255}},   // Mint frog/slime
		{{238, 118, 142, 255}, {255, 222, 230, 255}, {110, 36, 54, 255}}, // Sakura bunny
		{{118, 134, 156, 255}, {226, 232, 240, 255}, {36, 44, 58, 255}},  // Silver tabby
	}
	palIdx := int(sum[0]) % len(palettes)
	low := strings.ToLower(petID)
	switch {
	case strings.Contains(low, "whale"):
		palIdx = 1
	case strings.Contains(low, "corgi") || strings.Contains(low, "dog") || strings.Contains(low, "shiba"):
		palIdx = 2
	case strings.Contains(low, "otter"):
		palIdx = 3
	case strings.Contains(low, "huahua") || strings.Contains(low, "kitten"):
		palIdx = 0
	}
	bodyCol, bellyCol, inkCol := palettes[palIdx][0], palettes[palIdx][1], palettes[palIdx][2]
	blushCol := color.NRGBA{255, 142, 156, 170}
	whiteCol := color.NRGBA{255, 255, 255, 255}

	fillEllipse := func(cx, cy, rx, ry float64, c color.NRGBA) {
		for y := int(cy - ry - 1); y <= int(cy+ry+1); y++ {
			if y < 0 || y >= size {
				continue
			}
			for x := int(cx - rx - 1); x <= int(cx+rx+1); x++ {
				if x < 0 || x >= size {
					continue
				}
				dx := (float64(x) - cx) / rx
				dy := (float64(y) - cy) / ry
				if dx*dx+dy*dy <= 1.0 {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}
	fillTri := func(ax, ay, bx, by, cx, cy float64, c color.NRGBA) {
		minX := int(math.Floor(math.Min(ax, math.Min(bx, cx))))
		maxX := int(math.Ceil(math.Max(ax, math.Max(bx, cx))))
		minY := int(math.Floor(math.Min(ay, math.Min(by, cy))))
		maxY := int(math.Ceil(math.Max(ay, math.Max(by, cy))))
		sign := func(px, py, x1, y1, x2, y2 float64) float64 {
			return (px-x2)*(y1-y2) - (x1-x2)*(py-y2)
		}
		for y := minY; y <= maxY; y++ {
			if y < 0 || y >= size {
				continue
			}
			for x := minX; x <= maxX; x++ {
				if x < 0 || x >= size {
					continue
				}
				d1 := sign(float64(x), float64(y), ax, ay, bx, by)
				d2 := sign(float64(x), float64(y), bx, by, cx, cy)
				d3 := sign(float64(x), float64(y), cx, cy, ax, ay)
				hasNeg := d1 < 0 || d2 < 0 || d3 < 0
				hasPos := d1 > 0 || d2 > 0 || d3 > 0
				if !(hasNeg && hasPos) {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}

	// Ground soft shadow
	fillEllipse(80, 142, 42, 9, color.NRGBA{0, 0, 0, 48})

	// Ears style varies by character hash (pointed cat/fox ears, rounded bear/otter ears, or fin/halo)
	earStyle := int(sum[1]) % 3
	if strings.Contains(low, "whale") {
		earStyle = 2
	} else if strings.Contains(low, "otter") {
		earStyle = 1
	}
	switch earStyle {
	case 0: // Pointed ears
		fillTri(38, 66, 50, 22, 72, 54, bodyCol)
		fillTri(122, 66, 110, 22, 88, 54, bodyCol)
		fillTri(46, 58, 52, 32, 66, 54, bellyCol)
		fillTri(114, 58, 108, 32, 94, 54, bellyCol)
	case 1: // Rounded ears
		fillEllipse(48, 42, 16, 16, bodyCol)
		fillEllipse(112, 42, 16, 16, bodyCol)
		fillEllipse(48, 42, 9, 9, bellyCol)
		fillEllipse(112, 42, 9, 9, bellyCol)
	default: // Fin + crest / whale tail
		fillEllipse(80, 32, 18, 10, bellyCol)
		fillTri(122, 96, 150, 74, 146, 116, bodyCol)
	}

	// Cute round body & head
	fillEllipse(80, 106, 44, 34, bodyCol)
	fillEllipse(80, 76, 48, 40, bodyCol)
	// Belly & muzzle patch
	fillEllipse(80, 112, 26, 20, bellyCol)
	fillEllipse(80, 88, 22, 15, bellyCol)

	// Paws
	fillEllipse(52, 132, 13, 9, bellyCol)
	fillEllipse(108, 132, 13, 9, bellyCol)

	// Eyes with bright catchlights
	fillEllipse(61, 74, 7.5, 8.5, inkCol)
	fillEllipse(99, 74, 7.5, 8.5, inkCol)
	fillEllipse(58.5, 71, 2.5, 2.5, whiteCol)
	fillEllipse(96.5, 71, 2.5, 2.5, whiteCol)

	// Blush cheeks & cute nose
	fillEllipse(49, 85, 8, 5, blushCol)
	fillEllipse(111, 85, 8, 5, blushCol)
	fillEllipse(80, 83, 4.5, 3.2, inkCol)

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
