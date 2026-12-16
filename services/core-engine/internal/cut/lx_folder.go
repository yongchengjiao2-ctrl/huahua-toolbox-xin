package cut

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *MusicLib) lxFolderFile() string { return filepath.Join(m.e.DataDir, "lx-download-folder.txt") }
func (m *MusicLib) lxFolder() string {
	b, _ := os.ReadFile(m.lxFolderFile())
	return strings.TrimSpace(string(b))
}
func (m *MusicLib) setLXFolder(path string) error {
	if path != "" {
		if !filepath.IsAbs(path) {
			return errors.New("请选择完整的下载路径")
		}
		path = filepath.Clean(path)
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
			return errors.New("下载目录无法访问")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := sfxWrite(m.lxFolderFile(), []byte(path)); err != nil {
		return err
	}
	m.lx = map[string]string{}
	m.lxItems = nil
	m.lxScan = time.Time{}
	return nil
}
func (s *Server) registerLXFolder(api func(string, http.HandlerFunc)) {
	api("POST /api/cut/music/lx-folder", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Path *string }
		if !readJSON(w, r, &a) {
			return
		}
		if a.Path == nil {
			fail(w, 400, errors.New("缺少下载位置"))
			return
		}
		err := s.E.Music.setLXFolder(*a.Path)
		reply(w, map[string]bool{"ok": err == nil}, err)
	})
}
