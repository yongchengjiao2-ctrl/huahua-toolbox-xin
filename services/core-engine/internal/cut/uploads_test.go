package cut

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/iotest"
)

func TestUploadStaysInDataDir(t *testing.T) {
	e := &Engine{DataDir: t.TempDir()}
	batch, first, err := e.saveUpload("", "第1集/镜头 01.mp4", strings.NewReader("video"))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(e.DataDir, "uploads", batch)
	if first != filepath.Join(root, "第1集", "镜头 01.mp4") {
		t.Fatal(first)
	}
	if b, _ := os.ReadFile(first); string(b) != "video" {
		t.Fatal(string(b))
	}
	for _, name := range []string{"../../../escape.mp4", `..\..\escape.mp4`, "/etc/escape.mp4", "a/../../escape.mp4"} {
		_, dst, err := e.saveUpload(batch, name, strings.NewReader("x"))
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, dst); err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("%s 写到了 %s", name, dst)
		}
	}
	for _, bad := range []string{"..", "../x", "ABCDEF0123456789", "0123"} {
		if _, _, err := e.saveUpload(bad, "a.mp4", strings.NewReader("x")); err == nil {
			t.Fatal("接受了批次", bad)
		}
	}
	if _, _, err := e.saveUpload(batch, " / .. ", strings.NewReader("x")); err == nil {
		t.Fatal("接受了空文件名")
	}
}

func putUpload(t *testing.T, e *Engine, batch, name, body string) string {
	t.Helper()
	_, p, err := e.saveUpload(batch, name, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func onDiskFile(p string) bool { _, err := os.Stat(p); return err == nil }

// 同一批里的同名文件各存一份，同时到达也一样。
func TestUploadSameNameKeepsBoth(t *testing.T) {
	e := &Engine{DataDir: t.TempDir()}
	batch := newUploadBatch()
	var wg sync.WaitGroup
	paths := make([]string, 12)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, paths[i], _ = e.saveUpload(batch, "镜头.mp4", strings.NewReader(fmt.Sprint("内容", i)))
		}()
	}
	wg.Wait()
	for i, p := range paths {
		if b, _ := os.ReadFile(p); string(b) != fmt.Sprint("内容", i) {
			t.Fatalf("%d 被覆盖：%s 里是 %q", i, p, b)
		}
	}
}

func TestUploadErrors(t *testing.T) {
	for err, want := range map[error]string{&os.PathError{Op: "write", Err: syscall.ENOSPC}: "磁盘空间不够", os.ErrPermission: "不能写入", io.ErrUnexpectedEOF: "没有读完"} {
		if got := uploadError(err); !strings.Contains(got.Error(), want) {
			t.Fatal(err, got)
		}
	}
	e := &Engine{DataDir: t.TempDir()}
	batch := newUploadBatch()
	if _, _, err := e.saveUpload(batch, "断了.mp4", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(io.ErrUnexpectedEOF))); err == nil {
		t.Fatal("读到一半断了却算成功")
	}
	if left := uploadFiles(e.uploadRoot()); len(left) != 0 {
		t.Fatal("留下了半个文件", left)
	}
}

// 只删没有草稿在用的读入文件；草稿、撤销记录、磁盘上的草稿都算在用；用户自己的文件永远不动。
func TestUploadCleanup(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("清理", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	batch := newUploadBatch()
	used := putUpload(t, e, batch, `第1集/A&B <1>.mp4`, "used")
	bad := putUpload(t, e, batch, "第1集/坏文件.mp4", "bad")
	own := filepath.Join(t.TempDir(), "原文件.mp4")
	if err := os.WriteFile(own, []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.CleanUploads(); n != 0 || !onDiskFile(used) || !onDiskFile(bad) {
		t.Fatal("还在选的批次被清理了")
	}
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "m_used", Name: "A", Path: used, Kind: "video", DurationUs: Second}}); err != nil {
		t.Fatal(err)
	}
	// 导入做完：失败的那个立刻删，成功的留下；混进来的外部路径和越界路径不碰
	e.uploadsImported([]string{filepath.Join(e.uploadRoot(), batch, "第1集"), own, filepath.Join(e.uploadRoot(), "..", "projects"), e.uploadRoot()})
	if onDiskFile(bad) || !onDiskFile(used) || !onDiskFile(own) || !onDiskFile(e.ProjectDir(p.ID)) {
		t.Fatal(onDiskFile(bad), onDiskFile(used), onDiskFile(own))
	}
	if n, err := e.CleanUploads(); n != 0 || err != nil || !onDiskFile(used) {
		t.Fatal("清掉了在用的素材", n, err)
	}
	// 选了又放弃
	drop := putUpload(t, e, newUploadBatch(), "不要了.mp4", "drop")
	if err := e.DiscardUploads([]string{drop}); err != nil || onDiskFile(drop) || onDiskFile(filepath.Dir(drop)) {
		t.Fatal("放弃的素材还在", err)
	}
	// 磁盘上有草稿读不出来：不清理
	lost := filepath.Join(e.DataDir, "projects", "p_other", "project.json")
	if err := os.MkdirAll(lost, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lost); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"path": used})
	if err := os.WriteFile(lost, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.CleanUploads(); n != 0 || !onDiskFile(used) {
		t.Fatal("没载入的草稿在用，却被清掉了")
	}
	if err := os.Remove(lost); err != nil {
		t.Fatal(err)
	}
	if st := e.StorageInfo(); st.UnusedBytes != 4 || st.UploadBytes != 4 {
		t.Fatal(st)
	}
	if n, err := e.CleanUploads(); n != 4 || err != nil || onDiskFile(used) || !onDiskFile(own) {
		t.Fatal("没清干净", n, err)
	}
}

// 登录表单只在指定了自己的服务器时出现；桌面版仍跟随花花工具箱。
func TestSignInOnlyForOwnServer(t *testing.T) {
	for url, want := range map[string]bool{"": false, "  ": false, "http://127.0.0.1:9": true} {
		t.Setenv("HUAHUA_CUT_CLOUD_URL", url)
		if got := ownServer(); got != want {
			t.Fatalf("%q %v", url, got)
		}
	}
}
