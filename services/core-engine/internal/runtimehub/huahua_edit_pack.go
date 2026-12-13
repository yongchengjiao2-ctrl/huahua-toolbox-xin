package runtimehub

import (
	"os"
	"path/filepath"
	"strings"
)

// detectHuahuaEdit probes local installation paths for 花花剪辑 (Huahua Edit / Codex Edit runtime).
func (m *Manager) detectHuahuaEdit(root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, "huahua-edit")
	st := &ComponentStatus{
		Component:          ComponentHuahuaEdit,
		DisplayName:        "花花剪辑 (AI 剪辑工作台引擎)",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentHuahuaEdit),
	}

	candidates := []struct {
		path   string
		source string
	}{}
	if strings.TrimSpace(linked.Path) != "" {
		candidates = append(candidates, struct{ path, source string }{linked.Path, SourceLinked})
	}
	candidates = append(candidates, struct{ path, source string }{managedDir, SourceManagedRoot})
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_EDIT_DIR")); envDir != "" {
		candidates = append(candidates, struct{ path, source string }{envDir, SourceCommonDir})
	}
	if !m.disableCommonDirs {
		if legacy := legacySetupPack(ComponentHuahuaEdit); legacy != "" {
			candidates = append(candidates, struct{ path, source string }{legacy, SourceCommonDir})
		}
		// Built-in core-engine editing engine is always available when FFmpeg is ready,
		// and standalone HuahuaEdit / FunASR / CodexEdit packs may live in tools/huahua-edit or tools/codex-edit.
		for _, rel := range []string{
			filepath.Join("tools", "huahua-edit"),
			filepath.Join("tools", "codex-edit"),
			filepath.Join("..", "tools", "huahua-edit"),
		} {
			if abs, err := filepath.Abs(rel); err == nil {
				candidates = append(candidates, struct{ path, source string }{abs, SourceCommonDir})
			}
		}
	}

	seen := map[string]bool{}
	for _, c := range candidates {
		clean := filepath.Clean(c.path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if fi, err := os.Stat(clean); err == nil {
			if fi.IsDir() {
				entries, _ := os.ReadDir(clean)
				if len(entries) == 0 {
					continue
				}
			}
			st.DetectedCandidates = append(st.DetectedCandidates, DetectedCandidate{
				Path:     clean,
				Source:   c.source,
				Complete: true,
				Notes:    "已检测到花花剪辑扩展运行包",
			})
			if st.ActivePath == "" || (checkPackFiles(st.ActivePath, ComponentHuahuaEdit) != nil && checkPackFiles(clean, ComponentHuahuaEdit) == nil) {
				st.ActivePath = clean
				st.Source = c.source
				if c.source == SourceLinked {
					st.Status = StatusLinkedExisting
				} else {
					st.Status = StatusReady
				}
				st.Message = "花花剪辑引擎已就绪：" + clean
			}
		}
	}

	if st.ActivePath == "" {
		// Note: core FFmpeg rough-cut/split engine works built-in; standalone AI clip pack can be downloaded/linked
		st.Message = "花花剪辑内置引擎可用；如需 AI 语音对齐/去字幕增强包，可一键下载或手动链接目录"
		st.ActionHint = "点击「一键下载」或「关联已有目录」挂载花花剪辑完整增强包"
	}
	return st
}

// detectPackDir probes optional companion packs such as pet-library (桌宠资源包) or arcade (单机游戏包).
func (m *Manager) detectPackDir(comp, displayName, folderName, markerFile string, root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, folderName)
	st := &ComponentStatus{
		Component:          comp,
		DisplayName:        displayName,
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(comp),
	}

	probes := []struct{ path, source string }{}
	if strings.TrimSpace(linked.Path) != "" {
		probes = append(probes, struct{ path, source string }{linked.Path, SourceLinked})
	}
	probes = append(probes, struct{ path, source string }{managedDir, SourceManagedRoot})
	if !m.disableCommonDirs {
		if legacy := legacySetupPack(comp); legacy != "" {
			probes = append(probes, struct{ path, source string }{legacy, SourceCommonDir})
		}
		for _, rel := range []string{
			filepath.Join("tools", folderName),
			filepath.Join("..", "tools", folderName),
			filepath.Join("..", "..", "tools", folderName),
		} {
			if abs, err := filepath.Abs(rel); err == nil {
				probes = append(probes, struct{ path, source string }{abs, SourceCommonDir})
			}
		}
	}

	seen := map[string]bool{}
	for _, p := range probes {
		clean := filepath.Clean(p.path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		fi, err := os.Stat(clean)
		if err != nil || !fi.IsDir() {
			continue
		}
		if markerFile != "" {
			if _, mErr := os.Stat(filepath.Join(clean, markerFile)); mErr != nil {
				continue
			}
		}
		st.DetectedCandidates = append(st.DetectedCandidates, DetectedCandidate{
			Path:     clean,
			Source:   p.source,
			Complete: true,
		})
		if st.ActivePath == "" || (comp == ComponentRoughcut && checkPackFiles(st.ActivePath, comp) != nil && checkPackFiles(clean, comp) == nil) {
			st.ActivePath = clean
			st.Source = p.source
			if p.source == SourceLinked {
				st.Status = StatusLinkedExisting
			} else {
				st.Status = StatusReady
			}
			st.Message = displayName + "已就绪：" + clean
		}
	}
	if st.ActivePath == "" {
		st.Message = "未检测到本地" + displayName + "，支持按需在线加载或一键下载离线包"
		st.ActionHint = "可点击一键下载离线资源包或手动链接已有目录"
	}
	return st
}

// Older desktop installers kept these packs below the application directory.
// Accept only complete packs from known locations, never an arbitrary folder
// containing a similarly named entry script.
func legacySetupPack(comp string) string {
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) || (comp != ComponentHuahuaEdit && comp != ComponentRoughcut) {
		return ""
	}
	for _, app := range []string{"花花的工具箱", "HuahuaToolboxV6", "HuahuaToolbox"} {
		dir := filepath.Join(base, app, "tools", comp)
		if checkPackFiles(dir, comp) == nil {
			return dir
		}
	}
	return ""
}
