package cut

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 素材文件夹：导入文件夹保留结构；新建 / 重命名 / 移动 / 删除；复制模式把文件复制到素材目录
func TestMediaFoldersAndCopy(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	src := t.TempDir()
	shoot := filepath.Join(src, "外景")
	if err := os.MkdirAll(filepath.Join(shoot, "第一天"), 0o755); err != nil {
		t.Fatal(err)
	}
	mk := func(p string) {
		if out, err := exec.Command(e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=25:duration=1", "-c:v", "libx264", "-preset", "ultrafast", "-y", p).CombinedOutput(); err != nil {
			t.Skipf("cannot synth: %v %s", err, out)
		}
	}
	a, b := filepath.Join(shoot, "a.mp4"), filepath.Join(shoot, "第一天", "b.mp4")
	mk(a)
	mk(b)
	p, _ := e.CreateProject("文件夹", "16:9")
	do := func(ops ...Op) {
		t.Helper()
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops); err != nil {
			t.Fatal(err)
		}
	}
	p2, added, _, err := e.ImportPathsTo(context.Background(), p.ID, Actor{Kind: "ui"}, []string{shoot}, "")
	if err != nil || len(added) != 2 {
		t.Fatalf("导入: %v %d", err, len(added))
	}
	folderOf := map[string]string{}
	for _, m := range p2.Media {
		folderOf[filepath.Base(m.Path)] = m.Folder
		if m.Path != a && m.Path != b {
			t.Fatalf("默认应引用原位置: %s", m.Path)
		}
	}
	if folderOf["a.mp4"] != "外景" || folderOf["b.mp4"] != "外景/第一天" {
		t.Fatalf("文件夹结构不对: %v / %v", folderOf, p2.Folders)
	}
	do(op("create_folder", map[string]any{"parent": "外景", "name": "空镜"}))
	do(op("move_media", map[string]any{"mediaIds": []string{added[0].ID}, "folder": "外景/空镜"}))
	do(op("rename_folder", map[string]any{"path": "外景", "name": "外拍"}))
	cur, _ := e.GetProject(p.ID)
	if !contains(cur.Folders, "外拍/空镜") || !contains(cur.Folders, "外拍/第一天") || contains(cur.Folders, "外景") {
		t.Fatalf("重命名后文件夹: %v", cur.Folders)
	}
	if cur.FindMedia(added[0].ID).Folder != "外拍/空镜" {
		t.Fatalf("移动后: %s", cur.FindMedia(added[0].ID).Folder)
	}
	do(op("delete_folder", map[string]any{"path": "外拍"}))
	cur, _ = e.GetProject(p.ID)
	if len(cur.Folders) != 0 || len(cur.Media) != 2 || cur.Media[0].Folder != "" {
		t.Fatalf("删除文件夹应保留素材并移到最外层: %v", cur.Folders)
	}

	// 复制模式
	st := e.GetSettings()
	st.MediaCopy, st.MediaDir = true, t.TempDir()
	e.UpdateSettings(st)
	p3, _ := e.CreateProject("复制", "16:9")
	p4, added, _, err := e.ImportPathsTo(context.Background(), p3.ID, Actor{Kind: "ui"}, []string{shoot}, "收进来")
	if err != nil || len(added) != 2 {
		t.Fatalf("复制导入: %v", err)
	}
	for _, m := range p4.Media {
		if !strings.HasPrefix(m.Path, filepath.Join(st.MediaDir, "复制")) {
			t.Fatalf("应复制到素材目录: %s", m.Path)
		}
		if _, err := os.Stat(m.Path); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(m.Folder, "收进来/外景") {
			t.Fatalf("文件夹: %s", m.Folder)
		}
	}
	if _, err := os.Stat(a); err != nil {
		t.Fatal("原文件不能被移动")
	}
}
