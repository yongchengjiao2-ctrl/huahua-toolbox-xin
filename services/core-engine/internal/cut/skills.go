package cut

import (
	"bufio"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// 内置 Skill 随引擎分发，编程工具通过 MCP 的
// list_skills / get_skill 按需读取；用时解压到数据目录的隐藏文件夹，脚本可直接运行。
// 以后云端后台下发的内置 Skill 同样放进 skills/.builtin/cloud/<name>，规则相同。
// 用户自己的 Skill 放在 skills/user/<name>，界面可增删，编程工具同样可用。

//go:embed all:skillpack
var builtinSkills embed.FS

const (
	SkillBuiltin = "builtin"
	SkillUser    = "user"

	maxSkillBytes = 64 << 20
	maxSkillFiles = 2000
	maxSkillRead  = 512 << 10
)

var skillNameRe = regexp.MustCompile(`^[\p{Ll}\p{Lo}\p{N}][\p{Ll}\p{Lo}\p{N}-]{0,62}$`)

type SkillInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Source      string   `json:"source"` // builtin | user
	Dir         string   `json:"dir,omitempty"`
	Files       []string `json:"files,omitempty"`
}

type Skills struct {
	mu      sync.Mutex
	root    string
	builtin string // 解压后的内置目录（含版本哈希）
}

func newSkills(dataDir string) *Skills {
	return &Skills{root: filepath.Join(dataDir, "skills")}
}

func (s *Skills) userDir() string { return filepath.Join(s.root, "user") }

// builtinRoot 解压内置 Skill（内容哈希不变则复用），并清理旧版本。
func (s *Skills) builtinRoot() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.builtin != "" {
		if _, err := os.Stat(s.builtin); err == nil {
			return s.builtin, nil
		}
	}
	h := sha256.New()
	err := fs.WalkDir(builtinSkills, "skillpack", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := builtinSkills.ReadFile(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(b))
		h.Write(b)
		return nil
	})
	if err != nil {
		return "", err
	}
	base := filepath.Join(s.root, ".builtin")
	dst := filepath.Join(base, "pack-"+hex.EncodeToString(h.Sum(nil))[:12])
	if _, err := os.Stat(filepath.Join(dst, ".ok")); err != nil {
		tmp := dst + ".tmp"
		_ = os.RemoveAll(tmp)
		err := fs.WalkDir(builtinSkills, "skillpack", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(p, "skillpack"), "/")
			out := filepath.Join(tmp, filepath.FromSlash(rel))
			if d.IsDir() {
				return os.MkdirAll(out, 0o755)
			}
			b, err := builtinSkills.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(out, b, 0o644)
		})
		if err == nil {
			err = os.WriteFile(filepath.Join(tmp, ".ok"), nil, 0o644)
		}
		if err == nil {
			_ = os.RemoveAll(dst)
			err = os.Rename(tmp, dst)
		}
		if err != nil {
			_ = os.RemoveAll(tmp)
			return "", err
		}
		hideDir(base)
	}
	if ents, err := os.ReadDir(base); err == nil {
		for _, en := range ents {
			if p := filepath.Join(base, en.Name()); strings.HasPrefix(en.Name(), "pack-") && p != dst {
				_ = os.RemoveAll(p)
			}
		}
	}
	s.builtin = dst
	return dst, nil
}

// skillDirs 返回 source → 该来源下的 Skill 根目录列表。
func (s *Skills) skillDirs() map[string][]string {
	out := map[string][]string{SkillUser: {s.userDir()}}
	if b, err := s.builtinRoot(); err == nil {
		out[SkillBuiltin] = append(out[SkillBuiltin], b)
	}
	out[SkillBuiltin] = append(out[SkillBuiltin], filepath.Join(s.root, ".builtin", "cloud"))
	return out
}

// List 列出 Skill。includeBuiltin=false 时只给用户自己的（界面用）。
func (s *Skills) List(includeBuiltin bool) []SkillInfo {
	res := []SkillInfo{}
	seen := map[string]bool{}
	dirs := s.skillDirs()
	for _, src := range []string{SkillBuiltin, SkillUser} {
		if src == SkillBuiltin && !includeBuiltin {
			continue
		}
		for _, root := range dirs[src] {
			ents, _ := os.ReadDir(root)
			for _, en := range ents {
				if !en.IsDir() || seen[en.Name()] {
					continue
				}
				dir := filepath.Join(root, en.Name())
				_, desc, err := readSkillMeta(filepath.Join(dir, "SKILL.md"))
				if err != nil {
					continue
				}
				seen[en.Name()] = true
				res = append(res, SkillInfo{Name: en.Name(), Description: desc, Source: src})
			}
		}
	}
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].Source != res[j].Source {
			return res[i].Source == SkillBuiltin
		}
		return res[i].Name < res[j].Name
	})
	return res
}

func (s *Skills) find(name string) (string, string, error) {
	if !skillNameRe.MatchString(name) {
		return "", "", fmt.Errorf("Skill 名称无效：%s", name)
	}
	dirs := s.skillDirs()
	for _, src := range []string{SkillBuiltin, SkillUser} {
		for _, root := range dirs[src] {
			dir := filepath.Join(root, name)
			if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
				return dir, src, nil
			}
		}
	}
	return "", "", fmt.Errorf("没有这个 Skill：%s", name)
}

// Get 读取 Skill 里的一个文本文件（默认 SKILL.md），同时返回目录（运行脚本用）和文件清单。
func (s *Skills) Get(name, file string) (*SkillInfo, string, error) {
	dir, src, err := s.find(name)
	if err != nil {
		return nil, "", err
	}
	if file == "" {
		file = "SKILL.md"
	}
	clean := filepath.Clean(filepath.FromSlash(file))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, "", errors.New("文件路径无效")
	}
	b, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil {
		return nil, "", fmt.Errorf("读取 %s 失败：%w", file, err)
	}
	if len(b) > maxSkillRead {
		b = b[:maxSkillRead]
	}
	_, desc, _ := readSkillMeta(filepath.Join(dir, "SKILL.md"))
	info := &SkillInfo{Name: name, Description: desc, Source: src, Dir: dir}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || len(info.Files) >= 300 {
			return nil
		}
		if rel, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(filepath.Base(p), ".") {
			info.Files = append(info.Files, filepath.ToSlash(rel))
		}
		return nil
	})
	return info, string(b), nil
}

// ImportDir 把本机一个含 SKILL.md 的文件夹复制为用户 Skill。
func (s *Skills) ImportDir(src string) (*SkillInfo, error) {
	src = filepath.Clean(src)
	md := filepath.Join(src, "SKILL.md")
	name, desc, err := readSkillMeta(md)
	if err != nil {
		return nil, errors.New("文件夹里没有 SKILL.md")
	}
	name = skillSlug(name, filepath.Base(src))
	if err := s.checkUserName(name); err != nil {
		return nil, err
	}
	var total int64
	var n int
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != src && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "__pycache__") {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !d.IsDir() {
			fi, err := d.Info()
			if err != nil {
				return err
			}
			total += fi.Size()
			n++
			if total > maxSkillBytes || n > maxSkillFiles {
				return errors.New("Skill 文件夹过大（上限 64 MB / 2000 个文件，node_modules 不计）")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dst := filepath.Join(s.userDir(), name)
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		return nil, errors.New("此 Skill 已存在，请更改 name 或编辑本地版本")
	}
	tmp := dst + ".importing"
	_ = os.RemoveAll(tmp)
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != src && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "__pycache__") {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		return copyFile(p, out)
	})
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return &SkillInfo{Name: name, Description: desc, Source: SkillUser}, nil
}

// Create 用一段 SKILL.md 文本新建用户 Skill。
func (s *Skills) Create(content string) (*SkillInfo, error) {
	if len(content) > maxSkillRead {
		return nil, errors.New("SKILL.md 过长")
	}
	name, desc := parseSkillMeta(content)
	if name == "" {
		return nil, errors.New("SKILL.md 开头需要 name 和 description（YAML 前置信息）")
	}
	name = skillSlug(name, "")
	if err := s.checkUserName(name); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.userDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		if os.IsExist(err) {
			return nil, errors.New("已存在同名 Skill，请修改 name 后另存")
		}
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	return &SkillInfo{Name: name, Description: desc, Source: SkillUser}, nil
}

func (s *Skills) Update(name, content string) (*SkillInfo, error) {
	dir, source, err := s.find(name)
	if err != nil || source != SkillUser {
		return nil, errors.New("内置方法请另存副本")
	}
	n, desc := parseSkillMeta(content)
	if n == "" || skillSlug(n, "") != name || desc == "" || len(content) > maxSkillRead {
		return nil, errors.New("请保留原 name 与有效 description，修改名称时请另存")
	}
	tmp, err := os.CreateTemp(dir, ".skill-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(content)
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, "SKILL.md")); err != nil {
		return nil, err
	}
	return &SkillInfo{Name: name, Description: desc, Source: SkillUser}, nil
}

func (s *Skills) Delete(name string) error {
	if !skillNameRe.MatchString(name) {
		return errors.New("Skill 名称无效")
	}
	dir := filepath.Join(s.userDir(), name)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("没有这个 Skill：%s", name)
	}
	return os.RemoveAll(dir)
}

func (s *Skills) checkUserName(name string) error {
	if !skillNameRe.MatchString(name) {
		return fmt.Errorf("Skill 名称只能用文字、数字和连字符：%s", name)
	}
	for _, root := range s.skillDirs()[SkillBuiltin] {
		if _, err := os.Stat(filepath.Join(root, name, "SKILL.md")); err == nil {
			return fmt.Errorf("「%s」与内置 Skill 重名，请改个名字", name)
		}
	}
	return os.MkdirAll(s.userDir(), 0o755)
}

func skillSlug(name, fallback string) string {
	slug := func(v string) string {
		v = strings.ToLower(strings.TrimSpace(v))
		var b strings.Builder
		dash := false
		for _, r := range v {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r):
				b.WriteRune(r)
				dash = false
			case !dash && b.Len() > 0:
				b.WriteByte('-')
				dash = true
			}
		}
		out := strings.Trim(b.String(), "-")
		if rs := []rune(out); len(rs) > 63 {
			out = strings.Trim(string(rs[:63]), "-")
		}
		return out
	}
	if v := slug(name); v != "" {
		return v
	}
	if v := slug(fallback); v != "" {
		return v
	}
	return "skill-" + newID("s")[1:]
}

func readSkillMeta(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return "", "", err
	}
	name, desc := parseSkillMeta(string(b))
	return name, desc, nil
}

// parseSkillMeta 读 YAML 前置信息里的 name / description（单行或 >、| 折叠块）。
func parseSkillMeta(md string) (name, desc string) {
	md = strings.TrimPrefix(md, "\ufeff")
	sc := bufio.NewScanner(strings.NewReader(md))
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "---" {
		return "", ""
	}
	var cur string
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" {
			break
		}
		if cur != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			if v := strings.TrimSpace(line); v != "" {
				if cur == "name" {
					name = strings.TrimSpace(name + " " + v)
				} else {
					desc = strings.TrimSpace(desc + " " + v)
				}
			}
			continue
		}
		cur = ""
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if v == ">" || v == "|" || v == ">-" || v == "|-" {
			v = ""
		}
		switch strings.TrimSpace(k) {
		case "name":
			name, cur = v, "name"
		case "description":
			desc, cur = v, "description"
		}
	}
	return name, desc
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Methods hides the shared script bundle while leaving it available through get_skill.
func (s *Skills) Methods() []SkillInfo {
	list := s.List(true)
	out := list[:0]
	for _, v := range list {
		if v.Name != "huahua-cut" {
			out = append(out, v)
		}
	}
	return out
}
func (e *Engine) EditingMethod() string {
	n := e.GetSettings().EditingSkill
	if n != "" {
		for _, v := range e.Skills.Methods() {
			if v.Name == n {
				return n
			}
		}
	}
	return ""
}
