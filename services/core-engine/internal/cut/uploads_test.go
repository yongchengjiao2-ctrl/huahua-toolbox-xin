package cut

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
