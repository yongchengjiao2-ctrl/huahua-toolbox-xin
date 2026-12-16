package cut

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// 在登记素材时持久化，撤销落轨也不会使媒体库重新依赖可清理的缓存。
func (e *Engine) persistMusicCache(id string, m *Media) error {
	if m.Kind != "audio" {
		return nil
	}
	rel, err := filepath.Rel(filepath.Join(e.DataDir, "music-cache"), m.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	f, err := os.Open(m.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	name := fmt.Sprintf("%x%s", sum.Sum(nil), filepath.Ext(m.Path))
	dir := filepath.Join(e.ProjectDir(id), "audio")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	dst := filepath.Join(dir, name)
	if old, err := os.Open(dst); err == nil {
		check := sha256.New()
		_, readErr := io.Copy(check, old)
		old.Close()
		if readErr != nil {
			return readErr
		}
		if bytes.Equal(check.Sum(nil), sum.Sum(nil)) {
			m.Path = dst
			return nil
		}
		// Leave the existing copy untouched for any other clips using it.
		dst = filepath.Join(dir, newID("recovered")+"-"+name)
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sfx-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	check := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, check), f)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if !bytes.Equal(check.Sum(nil), sum.Sum(nil)) {
		return fmt.Errorf("音频缓存已变化，请重新导入")
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	m.Path = dst
	return nil
}
