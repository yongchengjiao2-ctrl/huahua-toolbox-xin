package cut

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Only reuse a known directory from this draft or the explicitly bound music
// folder. Do not crawl drives, infer a server address, or follow a directory link.
func movedMediaCandidate(root, old string) string {
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) || !filepath.IsAbs(old) || filepath.Dir(root) == root {
		return ""
	}
	dir := filepath.Dir(old)
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if !strings.EqualFold(filepath.Base(root), filepath.Base(dir)) {
			continue
		}
		rel, err := filepath.Rel(dir, old)
		if err != nil || !filepath.IsLocal(rel) {
			return ""
		}
		full := filepath.Join(root, rel)
		if strings.EqualFold(full, old) {
			return ""
		}
		return full
	}
	return ""
}

type recoveredFile struct{ path, stamp string }
type relinkResult struct {
	Count   int `json:"count"`
	Missing int `json:"missing"`
}

func verifiedMovedFile(ctx context.Context, root, path string, m *Media, tcProbe func(context.Context, string) (*Media, error)) (recoveredFile, bool) {
	var zero recoveredFile
	if ctx.Err() != nil || path == "" || !strings.EqualFold(filepath.Base(path), filepath.Base(m.Path)) {
		return zero, false
	}
	if rel, err := filepath.Rel(root, path); err != nil || !filepath.IsLocal(rel) {
		return zero, false
	}
	for d := filepath.Dir(path); d != root; d = filepath.Dir(d) {
		if filepath.Dir(d) == d {
			return zero, false
		}
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() || musicLink(fi) {
			return zero, false
		}
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || musicLink(fi) || fi.Size() == 0 {
		return zero, false
	}
	stamp := fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixMilli())
	if m.Stamp != "" && strings.SplitN(m.Stamp, ":", 2)[0] != fmt.Sprint(fi.Size()) {
		return zero, false
	}
	if m.Kind != "video" && m.Kind != "audio" || m.DurationUs <= 0 {
		return zero, false
	}
	one, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	other, err := tcProbe(one, path)
	if err != nil || other == nil || other.Kind != m.Kind || other.Width != m.Width || other.Height != m.Height || other.HasAudio != m.HasAudio {
		return zero, false
	}
	if diff := other.DurationUs - m.DurationUs; diff > 25000 || diff < -25000 {
		return zero, false
	}
	return recoveredFile{path, stamp}, true
}

// RecoverMedia never changes clip placement. Probe outside the engine lock,
// then commit one reversible, revision-guarded path update for the whole draft.
func (e *Engine) RecoverMedia(ctx context.Context, id string, rev int64) (relinkResult, error) {
	var result relinkResult
	p, err := e.GetProject(id)
	if err != nil {
		return result, err
	}
	if p.Rev != rev {
		return result, &RevisionConflict{Rev: p.Rev}
	}
	lib := ""
	if e.Music != nil {
		if b, err := os.ReadFile(e.Music.personalConfig()); err == nil {
			lib = strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
		}
	}
	roots := map[string]map[string]bool{}
	offline := make(map[string]bool)
	missing := []*Media{}
	for _, m := range p.Media {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if m.Path == "" || !filepath.IsAbs(m.Path) || (m.Kind != "video" && m.Kind != "audio") {
			continue
		}
		if m.Kind == "audio" && lib == "" {
			continue
		}
		// A disconnected Windows share can block Stat for tens of seconds.
		// Do not even contact an old host without a matching, opted-in root.
		if networkPath(m.Path) {
			if m.Kind != "audio" || movedMediaCandidate(lib, m.Path) == "" {
				continue
			}
			volume := strings.ToLower(filepath.VolumeName(m.Path))
			if !offline[volume] {
				check := make(chan error, 1)
				go func(path string) { _, err := os.Stat(path); check <- err }(m.Path)
				select {
				case err := <-check:
					if err == nil || os.IsPermission(err) {
						continue
					}
				case <-time.After(1200 * time.Millisecond):
					offline[volume] = true
				case <-ctx.Done():
					return result, ctx.Err()
				}
			}
			missing = append(missing, m)
			continue
		}
		info, err := os.Stat(m.Path)
		if err != nil {
			if os.IsNotExist(err) {
				missing = append(missing, m)
			}
			continue
		}
		if !info.Mode().IsRegular() || m.Kind != "video" {
			continue
		}
		parent := filepath.Dir(m.Path)
		key := strings.ToLower(filepath.Base(parent))
		if roots[key] == nil {
			roots[key] = map[string]bool{}
		}
		roots[key][parent] = true
	}
	result.Missing = len(missing)
	changes := map[string]recoveredFile{}
	for _, m := range missing {
		var root string
		if m.Kind == "audio" {
			root = lib
		} else {
			dirs := roots[strings.ToLower(filepath.Base(filepath.Dir(m.Path)))]
			if len(dirs) != 1 {
				continue
			}
			for d := range dirs {
				root = d
			}
		}
		candidate := movedMediaCandidate(root, m.Path)
		if candidate == "" {
			continue
		}
		found, ok := verifiedMovedFile(ctx, root, candidate, m, e.probe)
		if ok {
			changes[m.ID] = found
		}
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if len(changes) == 0 {
		return result, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	current := e.projects[id]
	if current == nil {
		return result, errors.New("工程已关闭")
	}
	if current.Rev != rev {
		return result, &RevisionConflict{Rev: current.Rev}
	}
	actor := Actor{Kind: "ui"}
	if err = e.guardEditLocked(id, actor); err != nil {
		return result, err
	}
	work := cloneProject(current)
	for _, m := range work.Media {
		if f, ok := changes[m.ID]; ok {
			m.Path = f.path
			m.Stamp = f.stamp
			m.Edition++
		}
	}
	_, _, err = e.commitOperations(current, work, snapshot(current), actor, "重新连接已移动的素材", nil, nil, true)
	if err == nil {
		result.Count = len(changes)
		result.Missing -= result.Count
	}
	return result, err
}
