package runtimehub

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// InstallerQueueFile is written by the setup wizard (SaveRuntimeInstallQueue) into the engine data
// directory (%LOCALAPPDATA%\HuahuaToolboxV6\data) and lists the companion components the user ticked.
const InstallerQueueFile = "runtime-install-queue.json"

type installerQueue struct {
	Components []string `json:"components"`
}

// ConsumeInstallerQueue starts background downloads for the components chosen in the installer.
// Components that are already installed, already downloading, or have no download source are skipped.
// Each queue file is handled once: its modification time is remembered under the runtime root.
func (m *Manager) ConsumeInstallerQueue(queuePath string) (started []string, skipped map[string]string) {
	skipped = map[string]string{}
	fi, err := os.Stat(queuePath)
	if err != nil || fi.IsDir() {
		return nil, skipped
	}
	m.mu.RLock()
	root := m.runtimeRoot
	m.mu.RUnlock()
	stamp := fi.ModTime().UTC().Format("2006-01-02T15:04:05.000000000Z") + fmt.Sprintf("|%d", fi.Size())
	markerPath := filepath.Join(root, ".installer-queue-consumed")
	if prev, rErr := os.ReadFile(markerPath); rErr == nil && strings.TrimSpace(string(prev)) == stamp {
		return nil, skipped
	}
	raw, err := os.ReadFile(queuePath)
	if err != nil {
		return nil, skipped
	}
	var q installerQueue
	if json.Unmarshal(raw, &q) != nil {
		return nil, skipped
	}

	snap := m.ScanAndDetect()
	busy := map[string]bool{}
	for _, t := range snap.ActiveTasks {
		if t != nil {
			busy[t.Component] = true
		}
	}
	seen := map[string]bool{}
	for _, rawKey := range q.Components {
		comp, ok := normalizeComponent(rawKey)
		if !ok || seen[comp] {
			continue
		}
		seen[comp] = true
		if st := snap.Components[comp]; st != nil && (st.Status == StatusReady || st.Status == StatusLinkedExisting) {
			skipped[comp] = "已安装"
			continue
		}
		if busy[comp] {
			skipped[comp] = "正在下载"
			continue
		}
		m.mu.RLock()
		mirror := m.mirrorFor(comp)
		m.mu.RUnlock()
		if strings.TrimSpace(mirror) == "" {
			skipped[comp] = "没有下载地址"
			continue
		}
		if _, dErr := m.StartDownloadAndInstall(comp, mirror); dErr != nil {
			skipped[comp] = dErr.Error()
			continue
		}
		started = append(started, comp)
	}
	if mkErr := os.MkdirAll(root, 0o755); mkErr == nil {
		_ = os.WriteFile(markerPath, []byte(stamp), 0o644)
	}
	log.Printf("[runtimehub] installer queue: started=%v skipped=%v", started, skipped)
	return started, skipped
}
