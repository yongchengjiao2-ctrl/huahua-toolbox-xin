package cut

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillsBuiltinHiddenAndUserSkills(t *testing.T) {
	dir := t.TempDir()
	s := newSkills(dir)

	if got := s.List(false); len(got) != 0 {
		t.Fatalf("界面列表不应包含内置 Skill：%+v", got)
	}
	all := s.List(true)
	if len(all) == 0 || all[0].Name != "huahua-cut" || all[0].Source != SkillBuiltin {
		t.Fatalf("MCP 列表应包含内置 huahua-cut：%+v", all)
	}
	info, content, err := s.Get("huahua-cut", "")
	if err != nil || !strings.Contains(content, "name: huahua-cut") {
		t.Fatalf("读取内置 Skill 失败：%v", err)
	}
	if !strings.Contains(info.Dir, ".builtin") {
		t.Fatalf("内置 Skill 应解压到隐藏目录：%s", info.Dir)
	}
	for _, f := range []string{"modules/auto-cut/scripts/suggest-cuts.mjs", "modules/LICENSE", "brands/example.json", "huahua/align.py"} {
		if _, err := os.Stat(filepath.Join(info.Dir, filepath.FromSlash(f))); err != nil {
			t.Fatalf("缺少 %s：%v", f, err)
		}
	}
	if _, _, err := s.Get("huahua-cut", "../../../etc/passwd"); err == nil {
		t.Fatal("应拒绝越界路径")
	}
	if _, sub, err := s.Get("huahua-cut", "modules/captions/SKILL.md"); err != nil || !strings.Contains(sub, "name: captions") {
		t.Fatalf("读取模块文件失败：%v", err)
	}
	// 二次调用复用同一目录
	again := newSkills(dir)
	info2, _, _ := again.Get("huahua-cut", "")
	if info2.Dir != info.Dir {
		t.Fatalf("内容未变时应复用解压目录：%s vs %s", info2.Dir, info.Dir)
	}

	// 用户 Skill：新建、导入文件夹、重名保护、删除
	if _, err := s.Create("---\nname: huahua-cut\ndescription: x\n---\n"); err == nil {
		t.Fatal("不应允许与内置 Skill 重名")
	}
	u, err := s.Create("---\nname: My Vlog Cut\ndescription: >\n  vlog 剪辑\n  三段式\n---\n# hi\n")
	if err != nil || u.Name != "my-vlog-cut" || u.Description != "vlog 剪辑 三段式" {
		t.Fatalf("新建用户 Skill：%+v %v", u, err)
	}
	src := filepath.Join(t.TempDir(), "travel")
	os.MkdirAll(filepath.Join(src, "scripts"), 0o755)
	os.MkdirAll(filepath.Join(src, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: travel-edit\ndescription: 旅行片\n---\n"), 0o644)
	os.WriteFile(filepath.Join(src, "scripts", "a.py"), []byte("print(1)"), 0o644)
	os.WriteFile(filepath.Join(src, "node_modules", "x", "big.js"), []byte("x"), 0o644)
	if _, err := s.ImportDir(src); err != nil {
		t.Fatal(err)
	}
	user := s.List(false)
	if len(user) != 2 || user[0].Name != "my-vlog-cut" || user[1].Name != "travel-edit" {
		t.Fatalf("用户列表：%+v", user)
	}
	ti, _, err := s.Get("travel-edit", "")
	if err != nil || ti.Source != SkillUser || len(ti.Files) != 2 {
		t.Fatalf("导入的 Skill：%+v %v", ti, err)
	}
	if c, err := s.Create("---\nname: Vlog 三段式\ndescription: 中文名\n---\n"); err != nil || c.Name != "vlog-三段式" {
		t.Fatalf("中文名：%+v %v", c, err)
	}
	if err := s.Delete("vlog-三段式"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("../x"); err == nil {
		t.Fatal("应拒绝非法名称")
	}
	if err := s.Delete("travel-edit"); err != nil || len(s.List(false)) != 1 {
		t.Fatalf("删除失败：%v", err)
	}
	if err := s.Delete("huahua-cut"); err == nil {
		t.Fatal("不应能删除内置 Skill")
	}
}
