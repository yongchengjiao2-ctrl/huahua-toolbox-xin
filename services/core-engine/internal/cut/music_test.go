package cut

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"testing"
)

// 工具箱音乐音效库（索引文件）和洛雪音乐下载目录：搜索、导入
func TestMusicLibrary(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	e := testEngine(t)
	root := t.TempDir()
	song := filepath.Join(root, "欢快鼓点 120bpm.wav")
	sfx := filepath.Join(root, "转场 嗖.wav")
	synth(t, e, song, "-f", "lavfi", "-i", "sine=frequency=440:duration=20:sample_rate=48000")
	synth(t, e, sfx, "-f", "lavfi", "-i", "sine=frequency=880:duration=1:sample_rate=48000")
	idx := map[string]any{"RootPath": root, "Items": []map[string]any{
		{"Name": "欢快鼓点 120bpm.wav", "FullPath": song, "SourceRoot": root, "RelativePath": "欢快鼓点 120bpm.wav", "Extension": ".wav", "Kind": "音乐", "DurationSeconds": 20},
		{"Name": "转场 嗖.wav", "FullPath": sfx, "SourceRoot": root, "RelativePath": "转场 嗖.wav", "Extension": ".wav", "Kind": "音效", "DurationSeconds": 1},
	}}
	b, _ := json.Marshal(idx)
	ip := filepath.Join(t.TempDir(), "index.json")
	if err := os.WriteFile(ip, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", ip)

	r := e.Music.Search("鼓点", "音乐", 1, 10)
	if len(r.Items) != 1 || r.Items[0].Source != "library" {
		t.Fatalf("搜音乐: %+v", r)
	}
	if r2 := e.Music.Search("嗖", "音效", 1, 10); len(r2.Items) != 1 {
		t.Fatalf("搜音效: %+v", r2)
	}
	p, _ := e.CreateProject("配乐", "16:9")
	m, err := e.Music.Import(context.Background(), p.ID, Actor{Kind: "ui"}, r.Items[0].ID)
	if err != nil || m.Kind != "audio" || m.DurationUs < 19*Second || filepath.Dir(m.Path) != filepath.Join(e.ProjectDir(p.ID), "audio") {
		t.Fatalf("导入: %v %+v", err, m)
	}

	// 洛雪下载目录：读它配置里的 download.savePath
	dl := t.TempDir()
	cfg := filepath.Join(os.Getenv("APPDATA"), "lx-music-desktop", "LxDatas")
	_ = os.MkdirAll(cfg, 0o755)
	cb, _ := json.Marshal(map[string]any{"setting": map[string]any{"download.savePath": dl}})
	_ = os.WriteFile(filepath.Join(cfg, "config_v2.json"), cb, 0o644)
	synth(t, e, filepath.Join(dl, "晴天 - 周杰伦.mp3"), "-f", "lavfi", "-i", "sine=frequency=330:duration=3")
	lx := e.Music.Search("晴天", "lx", 1, 10)
	if len(lx.Items) != 1 || lx.Items[0].Source != "lx" {
		t.Fatalf("洛雪下载: %+v", lx)
	}
	if m, err := e.Music.Import(context.Background(), p.ID, Actor{Kind: "ui"}, lx.Items[0].ID); err != nil || m.Kind != "audio" {
		t.Fatalf("导入洛雪: %v %+v", err, m)
	}
}

func TestCutSkipsSharedAudio(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", "")
	path := filepath.Join(dir, "HuahuaToolbox", "音乐音效索引只读缓存.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"Items":[{"FullPath":"//share/audio.wav","Kind":"音乐"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	e := testEngine(t)
	if page := e.Music.Search("", "音乐", 1, 10); len(page.Items) > 0 || e.Music.lib != nil {
		t.Fatal("implicit library")
	}
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", path)
	if page := newMusicLib(e).Search("", "音乐", 1, 10); len(page.Items) > 0 {
		t.Fatal("shared item")
	}
}
