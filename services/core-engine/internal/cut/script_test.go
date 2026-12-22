package cut

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestExtractScript(t *testing.T) {
	gbk, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("第一段旁白\r\n第二段"))
	if s, err := ExtractScript("a.txt", gbk); err != nil || s != "第一段旁白\n第二段" {
		t.Fatalf("GBK txt: %q %v", s, err)
	}
	srt := "1\n00:00:01,000 --> 00:00:02,000\n大家好\n\n2\n00:00:02,500 --> 00:00:04,000\n欢迎\n"
	if s, _ := ExtractScript("a.srt", []byte(srt)); s != "大家好\n欢迎" {
		t.Fatalf("srt: %q", s)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>开头钩子</w:t></w:r><w:r><w:tab/><w:t>【街景】</w:t></w:r></w:p><w:p><w:r><w:t>第二段</w:t></w:r></w:p></w:body></w:document>`))
	_ = zw.Close()
	if s, err := ExtractScript("剧本.docx", buf.Bytes()); err != nil || s != "开头钩子\t【街景】\n第二段" {
		t.Fatalf("docx: %q %v", s, err)
	}
	if _, err := ExtractScript("a.docx", []byte("not zip")); err == nil {
		t.Fatal("坏 docx 应报错")
	}
}

func TestCreateProjectWithOptions(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProjectWith(ProjectOptions{Name: "向导", Ratio: "16:9", ShortSide: 720, FPS: 60, Script: " 旁白 ", Template: "vlog"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 1280 || p.Height != 720 || p.FPS != 60 || p.Script != "旁白" || p.Template != "vlog" {
		t.Fatalf("%+v", p)
	}
	p, _ = e.CreateProjectWith(ProjectOptions{Ratio: "9:16", ShortSide: 2160, Template: "bogus"})
	if p.Width != 2160 || p.Height != 3840 || p.Template != "" || p.FPS != 25 {
		t.Fatalf("%+v", p)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_project", map[string]any{"shortSide": 1080, "script": "新剧本", "template": "sell"})})
	if err != nil || p.Width != 1080 || p.Script != "新剧本" || p.Template != "sell" {
		t.Fatalf("set_project: %v %+v", err, p)
	}
	// 画幅「原始」：第一个画面素材决定画布，导出时再选分辨率
	o, _ := e.CreateProjectWith(ProjectOptions{Ratio: RatioOriginal})
	if !o.AutoCanvas || o.FPS != 25 {
		t.Fatalf("原始画幅: %+v", o)
	}
	o, err = e.AddMedia(o.ID, Actor{Kind: "ui"}, []*Media{{ID: newID("m"), Path: "/a.wav", Kind: "audio"}, {ID: newID("m"), Path: "/b.mp4", Kind: "video", Width: 1279, Height: 720}, {ID: newID("m"), Path: "/c.jpg", Kind: "image", Width: 500, Height: 500}})
	if err != nil || o.Width != 1280 || o.Height != 720 || o.AutoCanvas || o.Ratio != RatioOriginal {
		t.Fatalf("原始画幅跟随素材: %v %+v", err, o)
	}
	o, _, err = e.Do(o.ID, Actor{Kind: "ui"}, "", []Op{op("set_project", map[string]any{"ratio": "1:1"})})
	if err != nil || o.Width != 720 || o.Height != 720 { // 保持当前短边
		t.Fatalf("改成 1:1: %v %+v", err, o)
	}
	o, _, err = e.Do(o.ID, Actor{Kind: "ui"}, "", []Op{op("set_project", map[string]any{"ratio": RatioOriginal})})
	if err != nil || o.Width != 1280 || o.Height != 720 || o.Ratio != RatioOriginal {
		t.Fatalf("改回原始: %v %+v", err, o)
	}
	if s := e.GetSettings(); s.ImageDurUs != 3*Second || s.TransitionDurUs != Second/2 {
		t.Fatalf("默认设置: %+v", s)
	}
}

func TestMediaInDirRecursive(t *testing.T) {
	d := t.TempDir()
	for _, f := range []string{"a.MP4", "sub/b.jpg", "sub/deep/c.wav", "notes.txt", ".hidden/x.mp4", "sub/.y.mp4"} {
		p := filepath.Join(d, f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("x"), 0o644)
	}
	got := mediaInDir(d)
	if len(got) != 3 {
		t.Fatalf("应找到 3 个素材: %v", got)
	}
}
