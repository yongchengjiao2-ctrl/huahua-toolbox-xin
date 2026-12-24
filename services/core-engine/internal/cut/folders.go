package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 素材面板的文件夹：只是草稿里的分组，不会移动磁盘上的文件。
// 路径用「/」分隔，如「外景/第一天」；空字符串 = 最外层。

func cleanFolder(f string) string {
	f = strings.ReplaceAll(strings.TrimSpace(f), "\\", "/")
	var parts []string
	for _, s := range strings.Split(f, "/") {
		s = strings.TrimSpace(s)
		if s == "" || s == "." || s == ".." {
			continue
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "/")
}

// ensureFolder 登记文件夹及它的所有上级。
func ensureFolder(p *Project, f string) {
	f = cleanFolder(f)
	for f != "" {
		found := false
		for _, x := range p.Folders {
			if x == f {
				found = true
				break
			}
		}
		if !found {
			p.Folders = append(p.Folders, f)
		}
		f = parentFolder(f)
	}
	sort.Strings(p.Folders)
}

func parentFolder(f string) string {
	if i := strings.LastIndex(f, "/"); i >= 0 {
		return f[:i]
	}
	return ""
}

func inFolder(f, root string) bool { return f == root || strings.HasPrefix(f, root+"/") }

func opCreateFolder(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	name := cleanFolder(a.Name)
	if name == "" || strings.Contains(name, "/") {
		return nil, errors.New("文件夹名不能为空，也不能含 / \\")
	}
	parent := cleanFolder(a.Parent)
	full := name
	if parent != "" {
		full = parent + "/" + name
	}
	base := full
	for i := 2; contains(p.Folders, full); i++ {
		full = fmt.Sprintf("%s %d", base, i)
	}
	ensureFolder(p, full)
	return &OpResult{Info: full}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func opRenameFolder(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	old := cleanFolder(a.Path)
	name := cleanFolder(a.Name)
	if old == "" || !contains(p.Folders, old) {
		return nil, errors.New("文件夹不存在")
	}
	if name == "" || strings.Contains(name, "/") {
		return nil, errors.New("文件夹名不能为空，也不能含 / \\")
	}
	nw := name
	if par := parentFolder(old); par != "" {
		nw = par + "/" + name
	}
	if nw == old {
		return &OpResult{Info: nw}, nil
	}
	if contains(p.Folders, nw) {
		return nil, errors.New("已经有同名文件夹")
	}
	for i, f := range p.Folders {
		if inFolder(f, old) {
			p.Folders[i] = nw + strings.TrimPrefix(f, old)
		}
	}
	for _, m := range p.Media {
		if inFolder(m.Folder, old) {
			m.Folder = nw + strings.TrimPrefix(m.Folder, old)
		}
	}
	sort.Strings(p.Folders)
	return &OpResult{Info: nw}, nil
}

// delete_folder：删掉文件夹（含子文件夹），里面的素材移到上一级；withMedia 则连同素材一起从草稿移除。都不碰磁盘文件。
func opDeleteFolder(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Path        string `json:"path"`
		WithMedia   bool   `json:"withMedia"`
		RemoveClips bool   `json:"removeClips"`
	}](raw)
	if err != nil {
		return nil, err
	}
	f := cleanFolder(a.Path)
	if f == "" || !contains(p.Folders, f) {
		return nil, errors.New("文件夹不存在")
	}
	res := &OpResult{}
	var inside []string
	for _, m := range p.Media {
		if a.WithMedia && inFolder(m.Folder, f) {
			inside = append(inside, m.ID)
		}
	}
	if len(inside) > 0 {
		if res, err = removeMedia(p, inside, a.RemoveClips); err != nil {
			return nil, err
		}
	}
	par := parentFolder(f)
	keep := p.Folders[:0]
	for _, x := range p.Folders {
		if !inFolder(x, f) {
			keep = append(keep, x)
		}
	}
	p.Folders = keep
	n := 0
	for _, m := range p.Media {
		if inFolder(m.Folder, f) {
			m.Folder = par
			n++
		}
	}
	if res.Info == "" {
		res.Info = fmt.Sprintf("%d 个素材移到上一级", n)
	}
	return res, nil
}

// move_media：把素材（和文件夹）移到 folder 里，空 = 最外层。文件夹连同子文件夹一起搬，重名时加序号。
func opMoveMedia(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaIDs []string `json:"mediaIds"`
		Folders  []string `json:"folders"`
		Folder   string   `json:"folder"`
	}](raw)
	if err != nil {
		return nil, err
	}
	f := cleanFolder(a.Folder)
	n := 0
	var trees []string
	for _, x := range a.Folders {
		old := cleanFolder(x)
		if old == "" || !contains(p.Folders, old) {
			return nil, errors.New("文件夹不存在")
		}
		if f == old || inFolder(f, old) {
			return nil, errors.New("不能把文件夹移到它自己里面")
		}
		trees = append(trees, old)
	}
	if f != "" {
		ensureFolder(p, f)
	}
	for _, old := range trees {
		if parentFolder(old) != f {
			moveFolder(p, old, f)
		}
		n++
	}
	for _, id := range a.MediaIDs {
		if m := p.FindMedia(id); m != nil {
			m.Folder = f
			n++
		}
	}
	if n == 0 {
		return nil, errors.New("没有要移动的素材")
	}
	return &OpResult{Info: f}, nil
}

func moveFolder(p *Project, old, parent string) {
	base := strings.TrimPrefix(old, parentFolder(old)+"/")
	if parent != "" {
		base = parent + "/" + base
	}
	nw := base
	for i := 2; contains(p.Folders, nw); i++ {
		nw = fmt.Sprintf("%s %d", base, i)
	}
	for i, x := range p.Folders {
		if inFolder(x, old) {
			p.Folders[i] = nw + strings.TrimPrefix(x, old)
		}
	}
	for _, m := range p.Media {
		if inFolder(m.Folder, old) {
			m.Folder = nw + strings.TrimPrefix(m.Folder, old)
		}
	}
	sort.Strings(p.Folders)
}

// ---------- 素材保存位置 ----------

// DefaultMediaDir：选了「导入时复制一份」时的默认位置。
func DefaultMediaDir() string { return filepath.Join(DefaultExportDir(), "素材") }

func (e *Engine) mediaCopyDir(projectName string) string {
	d := strings.TrimSpace(e.GetSettings().MediaDir)
	if d == "" {
		d = DefaultMediaDir()
	}
	return filepath.Join(d, safeName(projectName))
}

// copyInto 把 src 复制到 dir/rel；同名同大小的文件已经在就直接用，同名不同文件就加序号。
func copyInto(src, dir, rel string) (string, error) {
	dst := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	si, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(dst)
	stem := strings.TrimSuffix(dst, ext)
	for i := 2; ; i++ {
		di, err := os.Stat(dst)
		if err != nil {
			break
		}
		if di.Size() == si.Size() {
			return dst, nil
		}
		dst = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return "", fmt.Errorf("复制素材失败：%v", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, os.Rename(tmp, dst)
}
