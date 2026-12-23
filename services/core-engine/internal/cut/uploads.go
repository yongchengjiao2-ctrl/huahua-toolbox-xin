package cut

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// 在普通浏览器里打开剪辑端时，网页拿不到文件的本机路径：先把选中的文件存进数据目录，再按路径导入。
// 桌面版直接用原位置的文件，不走这里。

var uploadBatch = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newUploadBatch() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// uploadName 只留下能当文件名的部分；相对路径保留文件夹层级，用来还原素材库里的文件夹。
func uploadName(raw string) (string, error) {
	var out []string
	for _, part := range strings.Split(strings.ReplaceAll(raw, `\`, "/"), "/") {
		part = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, part)
		part = strings.TrimRight(strings.TrimSpace(part), ". ")
		if part != "" {
			out = append(out, part)
		}
	}
	name := path.Join(out...)
	if name == "" || len(name) > 900 || len(out) > 32 {
		return "", errors.New("文件名太长或无法使用，请改名后再选")
	}
	return name, nil
}

func (e *Engine) saveUpload(batch, name string, body io.Reader) (string, string, error) {
	if batch == "" {
		batch = newUploadBatch()
	} else if !uploadBatch.MatchString(batch) {
		return "", "", errors.New("导入批次不对，请重新选择文件")
	}
	rel, err := uploadName(name)
	if err != nil {
		return "", "", err
	}
	root := filepath.Join(e.DataDir, "uploads", batch)
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".part-*")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", "", errors.New("文件没有读完，可能是磁盘满了或传输中断，请重新选择")
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", "", err
	}
	return batch, dst, nil
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	batch, dst, err := s.E.saveUpload(q.Get("batch"), q.Get("name"), r.Body)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"batch": batch, "path": dst, "root": filepath.Join(s.E.DataDir, "uploads", batch)})
}
