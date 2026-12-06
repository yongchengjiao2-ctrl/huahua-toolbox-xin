package skillhub

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// MaxBundlePackageBytes supports dedicated asset & skill installation bundles up to 512 MiB.
	MaxBundlePackageBytes int64 = 512 << 20
	maxBundleEntryRead    int64 = 8 << 20
	maxBundleExtractTotal int64 = 1024 << 20
)

type bundleManifestJSON struct {
	Name        string                 `json:"name"`
	Version     string                 `json:"version"`
	Description string                 `json:"description"`
	Skills      []CreateSkillInput     `json:"skills"`
	Skill       *CreateSkillInput      `json:"skill,omitempty"`
	Characters  []BundleCharacterAsset `json:"characters"`
}

type persistedBundlesFile struct {
	SchemaVersion int               `json:"schemaVersion"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Bundles       []InstalledBundle `json:"bundles"`
}

func (s *Service) bundlesDir() string {
	if strings.TrimSpace(s.storagePath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.storagePath), "bundles")
}

func (s *Service) bundlesStorePath() string {
	if strings.TrimSpace(s.storagePath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.storagePath), "bundles_store.json")
}

func (s *Service) loadBundlesLocked() []InstalledBundle {
	p := s.bundlesStorePath()
	if p == "" {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var pf persistedBundlesFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return nil
	}
	return pf.Bundles
}

func (s *Service) saveBundlesLocked(list []InstalledBundle) error {
	p := s.bundlesStorePath()
	if p == "" {
		return nil
	}
	pf := persistedBundlesFile{
		SchemaVersion: 1,
		UpdatedAt:     s.now(),
		Bundles:       list,
	}
	raw, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s *Service) ListInstalledBundles() []InstalledBundle {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.loadBundlesLocked()
	sort.Slice(list, func(i, j int) bool {
		return list[i].InstalledAt.After(list[j].InstalledAt)
	})
	return list
}

func isBundleAssetExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".mp3", ".wav", ".ogg", ".m4a", ".mp4", ".mov":
		return true
	default:
		return false
	}
}

func cleanSafeRelZipPath(rawName string) (string, bool) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(rawName), "\\", "/")
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = path.Clean(cleaned)
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", false
	}
	return cleaned, true
}

// InstallBundleFromFile imports a dedicated Huahua asset/skill installation package (.zip / .hhpkg / .json / .md)
// from a local/temp file path without holding large binaries in memory.
func (s *Service) InstallBundleFromFile(
	actor Actor,
	sourceFilename string,
	filePath string,
	onChars OnInstallCharactersFunc,
) (*BundleInstallResult, error) {
	if !actor.LoggedIn || strings.TrimSpace(actor.UserID) == "" {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再导入专用资产与 Skill 安装包", nil)
	}
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "无法读取安装包文件", nil)
	}
	if stat.Size() == 0 {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "安装包文件不能为空", nil)
	}
	if stat.Size() > MaxBundlePackageBytes {
		return nil, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "安装包体积超过 512MB 上限", nil)
	}

	bundleID := "bnd_" + randHex(6)
	bundleName := strings.TrimSpace(strings.TrimSuffix(filepath.Base(sourceFilename), filepath.Ext(sourceFilename)))
	if bundleName == "" {
		bundleName = "专用资产与Skill库"
	}
	bundleVersion := "1.0.0"

	var (
		parsedSkills []CreateSkillInput
		parsedChars  []BundleCharacterAsset
		assetFiles   []string
		assetDir     string
	)

	// Sniff first bytes for ZIP signature
	f, err := os.Open(filePath)
	if err != nil {
		return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "打开安装包失败", nil)
	}
	var head [4]byte
	nHead, _ := io.ReadFull(f, head[:])
	_ = f.Close()

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(sourceFilename)))
	isZIP := ext == ".zip" || ext == ".hhpkg" || (nHead >= 4 && head[0] == 'P' && head[1] == 'K' && (head[2] == 3 || head[2] == 5))

	if isZIP {
		zr, zErr := zip.OpenReader(filePath)
		if zErr != nil {
			return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("压缩安装包解析失败: %v", zErr), nil)
		}
		defer zr.Close()

		baseDir := s.bundlesDir()
		if baseDir != "" {
			assetDir = filepath.Join(baseDir, bundleID, "assets")
		}

		var totalExtracted int64
		for _, entry := range zr.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			relPath, okPath := cleanSafeRelZipPath(entry.Name)
			if !okPath || strings.HasPrefix(path.Base(relPath), "._") || strings.Contains(relPath, "__MACOSX") {
				continue
			}
			entryExt := strings.ToLower(path.Ext(relPath))
			baseName := strings.ToLower(path.Base(relPath))

			if isBundleAssetExt(entryExt) && assetDir != "" {
				if totalExtracted+int64(entry.UncompressedSize64) > maxBundleExtractTotal {
					return nil, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "安装包解压总体积超出 1GB 安全上限", nil)
				}
				destPath := filepath.Join(assetDir, filepath.FromSlash(relPath))
				if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
					continue
				}
				rc, err := entry.Open()
				if err != nil {
					continue
				}
				outFile, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
				if err != nil {
					_ = rc.Close()
					continue
				}
				copied, copyErr := io.CopyN(outFile, rc, maxBundleExtractTotal-totalExtracted)
				_ = outFile.Close()
				_ = rc.Close()
				if copyErr == nil || errors.Is(copyErr, io.EOF) {
					totalExtracted += copied
					assetFiles = append(assetFiles, relPath)
				}
				continue
			}

			// Parse JSON or Markdown skill/character manifests (bounded read)
			if entryExt == ".json" || entryExt == ".md" || entryExt == ".markdown" {
				rc, err := entry.Open()
				if err != nil {
					continue
				}
				rawEntry, readErr := io.ReadAll(io.LimitReader(rc, maxBundleEntryRead+1))
				_ = rc.Close()
				if readErr != nil || int64(len(rawEntry)) > maxBundleEntryRead {
					continue
				}
				cleanBytes := bytes.TrimSpace(bytes.TrimPrefix(rawEntry, []byte{0xEF, 0xBB, 0xBF}))
				if entryExt == ".json" {
					if baseName == "manifest.json" || baseName == "bundle.json" || baseName == "characters.json" || baseName == "assets.json" || (len(cleanBytes) > 0 && cleanBytes[0] == '[') {
						mSkills, mChars, mName, mVer := parseJSONBundleBytes(cleanBytes)
						parsedSkills = append(parsedSkills, mSkills...)
						parsedChars = append(parsedChars, mChars...)
						if strings.TrimSpace(mName) != "" {
							bundleName = strings.TrimSpace(mName)
						}
						if strings.TrimSpace(mVer) != "" {
							bundleVersion = strings.TrimSpace(mVer)
						}
						continue
					}
					if sk, pErr := parseJSONSkillPackage(cleanBytes); pErr == nil {
						parsedSkills = append(parsedSkills, sk)
					} else {
						mSkills, mChars, _, _ := parseJSONBundleBytes(cleanBytes)
						parsedSkills = append(parsedSkills, mSkills...)
						parsedChars = append(parsedChars, mChars...)
					}
				} else {
					if sk, pErr := parseMarkdownSkillPackage(string(cleanBytes)); pErr == nil {
						if strings.TrimSpace(sk.Name) == "" {
							sk.Name = strings.TrimSuffix(path.Base(relPath), entryExt)
						}
						parsedSkills = append(parsedSkills, sk)
					}
				}
			}
		}
	} else {
		raw, rErr := os.ReadFile(filePath)
		if rErr != nil {
			return nil, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "读取安装包失败", nil)
		}
		cleanBytes := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
		if ext == ".json" || (len(cleanBytes) > 0 && (cleanBytes[0] == '{' || cleanBytes[0] == '[')) {
			mSkills, mChars, mName, mVer := parseJSONBundleBytes(cleanBytes)
			if len(mSkills) > 0 || len(mChars) > 0 {
				parsedSkills = append(parsedSkills, mSkills...)
				parsedChars = append(parsedChars, mChars...)
				if strings.TrimSpace(mName) != "" {
					bundleName = strings.TrimSpace(mName)
				}
				if strings.TrimSpace(mVer) != "" {
					bundleVersion = strings.TrimSpace(mVer)
				}
			} else if sk, pErr := parseJSONSkillPackage(cleanBytes); pErr == nil {
				parsedSkills = append(parsedSkills, sk)
			} else {
				return nil, pErr
			}
		} else {
			sk, pErr := parseMarkdownSkillPackage(string(cleanBytes))
			if pErr != nil {
				return nil, pErr
			}
			parsedSkills = append(parsedSkills, sk)
		}
	}

	if len(parsedSkills) == 0 && len(parsedChars) == 0 && len(assetFiles) == 0 {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "未在安装包中识别到有效的 Skill、角色卡或资产文件", nil)
	}

	installedSkills := make([]SkillItem, 0, len(parsedSkills))
	skillIDs := make([]string, 0, len(parsedSkills))
	for _, skIn := range parsedSkills {
		if strings.TrimSpace(skIn.Name) == "" {
			continue
		}
		if strings.TrimSpace(skIn.Purpose) == "" {
			skIn.Purpose = skIn.Name + "（由专用资产安装包导入）"
		}
		if strings.TrimSpace(skIn.UsageGuide) == "" {
			skIn.UsageGuide = "一键载入漫剧画布即可运行"
		}
		if strings.TrimSpace(skIn.Kind) == "" {
			skIn.Kind = KindSkill
		}
		if strings.TrimSpace(skIn.Category) == "" {
			skIn.Category = "通用工具"
		}
		created, cErr := s.CreateSkill(actor, skIn)
		if cErr == nil && created != nil {
			installedSkills = append(installedSkills, *created)
			skillIDs = append(skillIDs, created.ID)
		}
	}

	charCount := 0
	if len(parsedChars) > 0 && onChars != nil {
		n, _ := onChars(actor.UserID, parsedChars)
		charCount = n
	} else {
		charCount = len(parsedChars)
	}

	sort.Strings(assetFiles)
	rec := InstalledBundle{
		ID:             bundleID,
		Name:           bundleName,
		Version:        bundleVersion,
		SourceFilename: filepath.Base(sourceFilename),
		SizeBytes:      stat.Size(),
		InstalledBy:    actor.DisplayName(),
		SkillIDs:       skillIDs,
		SkillCount:     len(installedSkills),
		CharacterCount: charCount,
		AssetFileCount: len(assetFiles),
		AssetDir:       assetDir,
		AssetFiles:     assetFiles,
		InstalledAt:    s.now(),
	}

	s.mu.Lock()
	existing := s.loadBundlesLocked()
	existing = append(existing, rec)
	_ = s.saveBundlesLocked(existing)
	s.mu.Unlock()

	return &BundleInstallResult{
		Bundle:          rec,
		InstalledSkills: installedSkills,
		CharacterCount:  charCount,
		AssetFiles:      assetFiles,
	}, nil
}

func parseJSONBundleBytes(raw []byte) (skills []CreateSkillInput, chars []BundleCharacterAsset, name, version string) {
	if len(raw) == 0 {
		return nil, nil, "", ""
	}
	if raw[0] == '[' {
		var arr []CreateSkillInput
		if json.Unmarshal(raw, &arr) == nil {
			return arr, nil, "", ""
		}
		var charArr []BundleCharacterAsset
		if json.Unmarshal(raw, &charArr) == nil {
			return nil, charArr, "", ""
		}
		return nil, nil, "", ""
	}
	var env bundleManifestJSON
	if json.Unmarshal(raw, &env) != nil {
		return nil, nil, "", ""
	}
	if env.Skill != nil {
		skills = append(skills, *env.Skill)
	}
	skills = append(skills, env.Skills...)
	chars = append(chars, env.Characters...)
	return skills, chars, env.Name, env.Version
}

func (s *Service) handleInstallBundle(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST 方法安装专用资产包", nil))
		return
	}
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	r.Body = http.MaxBytesReader(w, r.Body, MaxBundlePackageBytes+(2<<20))

	tmpFile, err := os.CreateTemp("", "huahua-bundle-*")
	if err != nil {
		writeSkillErr(w, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "创建临时安装缓存失败", nil))
		return
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	var filename string
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
				writeSkillErr(w, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "安装包体积超过 512MB 上限", nil))
				return
			}
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("表单解析失败: %v", err), nil))
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			file, hdr, err = r.FormFile("package")
		}
		if err != nil {
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "请上传名为 file 的专用资产/Skill 安装包", nil))
			return
		}
		defer func() { _ = file.Close() }()
		filename = hdr.Filename
		if _, err := io.Copy(tmpFile, file); err != nil {
			writeSkillErr(w, newSkillError(http.StatusInternalServerError, ErrCodeInternal, "接收安装包失败", nil))
			return
		}
	} else {
		filename = firstNonEmpty(r.URL.Query().Get("filename"), r.Header.Get("X-Filename"), "bundle.zip")
		if _, err := io.Copy(tmpFile, r.Body); err != nil {
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "读取安装包数据失败", nil))
			return
		}
	}
	_ = tmpFile.Close()

	res, err := s.InstallBundleFromFile(actor, filename, tmpPath, opts.OnInstallCharacters)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": res,
	})
}

func (s *Service) handleListBundles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET", nil))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bundles": s.ListInstalledBundles(),
	})
}

func (s *Service) handleBundleAssetDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET", nil))
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/skills/bundles/assets/")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	bundleID := filepath.Base(parts[0])
	relPath, ok := cleanSafeRelZipPath(parts[1])
	baseDir := s.bundlesDir()
	if !ok || baseDir == "" || bundleID == "" || bundleID == "." || bundleID == ".." {
		http.NotFound(w, r)
		return
	}
	target := filepath.Join(baseDir, bundleID, "assets", filepath.FromSlash(relPath))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'")
	http.ServeFile(w, r, target)
}
