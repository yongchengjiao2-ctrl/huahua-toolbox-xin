package cut

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// 在普通浏览器里打开剪辑端时，网页拿不到文件的本机路径：先把选中的文件存进数据目录，再按路径导入。
// 桌面版直接用原位置的文件，不走这里。

var uploadBatch = regexp.MustCompile(`^[0-9a-f]{16}$`)

// uploadMu 保护两件事：同一批里的同名文件各存一份；刚读入、还没导入的批次不被清理。
var uploadMu sync.Mutex

const uploadHold = 24 * time.Hour // 选完文件却没有导入（关了页面）的，过一天才允许清理

func (e *Engine) uploadRoot() string { return filepath.Join(e.DataDir, "uploads") }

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
	root := filepath.Join(e.uploadRoot(), batch)
	uploadMu.Lock()
	if e.uploadHeld == nil {
		e.uploadHeld = map[string]time.Time{}
	}
	e.uploadHeld[batch] = time.Now()
	uploadMu.Unlock()
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", "", uploadError(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".part-*")
	if err != nil {
		return "", "", uploadError(err)
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", "", uploadError(err)
	}
	uploadMu.Lock()
	defer uploadMu.Unlock()
	ext := filepath.Ext(dst)
	base := strings.TrimSuffix(dst, ext)
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return "", "", uploadError(err)
		}
		dst = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", "", uploadError(err)
	}
	return batch, dst, nil
}

func uploadError(err error) error {
	full := errors.Is(err, syscall.ENOSPC)
	if runtime.GOOS == "windows" { // ERROR_HANDLE_DISK_FULL、ERROR_DISK_FULL
		full = full || errors.Is(err, syscall.Errno(39)) || errors.Is(err, syscall.Errno(112))
	}
	switch {
	case full:
		return errors.New("磁盘空间不够，这个文件没有存下。请先清出空间，再重新选择")
	case errors.Is(err, os.ErrPermission):
		return errors.New("数据文件夹不能写入，这个文件没有存下。请检查文件夹权限")
	}
	return errors.New("文件没有读完，请重新选择")
}

// uploadRel 返回文件在 uploads 里的相对路径（批次/…）；不在里面的返回空。用户自己的文件永远走不到删除。
func (e *Engine) uploadRel(p string) string {
	rel, err := filepath.Rel(e.uploadRoot(), filepath.Clean(p))
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return ""
	}
	if !uploadBatch.MatchString(strings.Split(filepath.ToSlash(rel), "/")[0]) {
		return ""
	}
	return rel
}

// uploadRefs 汇总所有草稿（内存里的、撤销记录里的、磁盘上的）的内容，用来判断文件是否还在用。
// 有一个草稿读不出来就报错，宁可不清理。已删除的草稿在回收目录，不算在内。
func (e *Engine) uploadRefs() ([][]byte, error) {
	var refs [][]byte
	e.mu.Lock()
	for _, p := range e.projects {
		b, err := json.Marshal(p)
		if err != nil {
			e.mu.Unlock()
			return nil, err
		}
		refs = append(refs, b)
	}
	for _, h := range e.hist {
		refs = append(append(refs, h.undo...), h.redo...)
	}
	e.mu.Unlock()
	err := filepath.WalkDir(filepath.Join(e.DataDir, "projects"), func(p string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".json") {
			return err
		}
		b, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		refs = append(refs, b)
		return err
	})
	return refs, err
}

func uploadUsed(refs [][]byte, rel string) bool {
	for _, html := range []bool{true, false} {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(html)
		_ = enc.Encode(rel)
		needle := bytes.Trim(bytes.TrimSpace(b.Bytes()), `"`)
		if slices.ContainsFunc(refs, func(r []byte) bool { return bytes.Contains(r, needle) }) {
			return true
		}
	}
	return false
}

// removeUploads 删掉没有草稿引用的文件，再收走空文件夹。
func (e *Engine) removeUploads(files []string) (int64, error) {
	if len(files) == 0 {
		return 0, nil
	}
	refs, err := e.uploadRefs()
	if err != nil {
		return 0, errors.New("有草稿读不出来，没有清理，请重启花花剪辑后再试")
	}
	var freed int64
	var failed error
	for _, f := range files {
		rel := e.uploadRel(f)
		if rel == "" || uploadUsed(refs, rel) {
			continue
		}
		st, err := os.Lstat(f)
		if err != nil {
			continue
		}
		if err := os.Remove(f); err != nil {
			failed = errors.New("有文件正在使用，没有全部清理，请稍后再试")
			continue
		}
		freed += st.Size()
		for dir := filepath.Dir(f); e.uploadRel(dir) != ""; dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil { // 还有别的文件
				break
			}
		}
	}
	return freed, failed
}

func uploadFiles(root string) (files []string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	return
}

// DiscardUploads 用在导入之后、或者用户放弃导入时：没有进草稿的那几个立刻删掉。
func (e *Engine) DiscardUploads(paths []string) error {
	var files []string
	for _, p := range paths {
		if e.uploadRel(p) != "" {
			files = append(files, uploadFiles(filepath.Clean(p))...)
		}
	}
	_, err := e.removeUploads(files)
	return err
}

// uploadsImported：导入做完了。没进草稿的立刻删，这一批以后也能由用户清理。
func (e *Engine) uploadsImported(paths []string) {
	_ = e.DiscardUploads(paths)
	uploadMu.Lock()
	defer uploadMu.Unlock()
	for _, p := range paths {
		if rel := e.uploadRel(p); rel != "" {
			delete(e.uploadHeld, strings.Split(filepath.ToSlash(rel), "/")[0])
		}
	}
}

// unusedUploads 列出可以清理的文件；刚读入、可能还在选的批次跳过。
func (e *Engine) unusedUploads() ([]string, error) {
	var files []string
	for _, f := range uploadFiles(e.uploadRoot()) {
		rel := e.uploadRel(f)
		if rel == "" {
			continue
		}
		uploadMu.Lock()
		at, held := e.uploadHeld[strings.Split(filepath.ToSlash(rel), "/")[0]]
		uploadMu.Unlock()
		if !held || time.Since(at) > uploadHold {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	refs, err := e.uploadRefs()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(f string) bool { return uploadUsed(refs, e.uploadRel(f)) }), nil
}

// CleanUploads 是「设置 → 存储」里的手动清理。
func (e *Engine) CleanUploads() (int64, error) {
	files, err := e.unusedUploads()
	if err != nil {
		return 0, errors.New("有草稿读不出来，没有清理，请重启花花剪辑后再试")
	}
	return e.removeUploads(files)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	batch, dst, err := s.E.saveUpload(q.Get("batch"), q.Get("name"), r.Body)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"batch": batch, "path": dst, "root": filepath.Join(s.E.uploadRoot(), batch)})
}
