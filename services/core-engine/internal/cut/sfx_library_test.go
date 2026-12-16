package cut

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSFXLibraryBeforePagination(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	root := t.TempDir()
	var items []map[string]any
	for i := 0; i < 63; i++ {
		name := fmt.Sprintf("%02d-metal-door_close.wav", i)
		if i >= 60 {
			name = fmt.Sprintf("%02d-wood_door-door_close.wav", i)
		}
		items = append(items, map[string]any{"Name": name, "FullPath": filepath.Join(root, name), "SourceRoot": root, "RelativePath": name, "Extension": ".wav", "Kind": "音效", "DurationSeconds": 2})
	}
	index := filepath.Join(t.TempDir(), "index.json")
	blob, _ := json.Marshal(map[string]any{"RootPath": root, "Items": items})
	if err := os.WriteFile(index, blob, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", index)
	e := testEngine(t)
	res := e.Music.Search("重关 /金属", "音效", 2, 2)
	if res.Total != 3 || len(res.Items) != 1 {
		t.Fatalf("过滤、分页失败 %+v", res)
	}
	id := res.Items[0].ID
	if err := e.Music.setNote(id, sfxNote{Tags: []string{"古宅", "古宅"}, SyncUs: 321000}); err != nil {
		t.Fatal(err)
	}
	lib := newMusicLib(e)
	q := lib.Search("古宅 木门", "音效", 1, 40)
	if len(q.Items) != 1 || q.Items[0].SyncUs != 321000 || len(q.Items[0].Tags) != 1 {
		t.Fatalf("重开失败 %+v", q)
	}
	if err := lib.setNote(id, sfxNote{SyncUs: 2100000}); err == nil {
		t.Fatal("同步点超界")
	}
	if err := lib.setNote("missing", sfxNote{}); err == nil {
		t.Fatal("无效标识")
	}
	t.Setenv("HUAHUA_CUT_SFX_SHARED_NOTES", lib.noteFile())
	other := testEngine(t)
	if r := other.Music.Search("古宅", "音效", 1, 10); len(r.Items) != 1 || r.Items[0].SyncUs != 321000 {
		t.Fatal("共享标注读取失败")
	}
	original, _ := os.ReadFile(index)
	if string(original) != string(blob) {
		t.Fatal("原始索引被改动")
	}
}
func TestSFXLocalSuggestions(t *testing.T) {
	e := testEngine(t)
	p := &Project{ID: "p1", Markers: []*Marker{{AtUs: 13 * Second, Label: "音效：雷声"}}, Tracks: []*Track{
		{Kind: TrackText, Clips: []*Clip{{Kind: "caption", StartUs: 5 * Second, Text: "脚步声越来越近，脚步声"}}},
		{Kind: TrackAudio, Clips: []*Clip{{Kind: "audio", Text: "打雷"}}},
		{Kind: TrackText, Hidden: true, Clips: []*Clip{{Kind: "text", Text: "关门"}}}}}
	a := e.soundPlan(p)
	b := e.soundPlan(p)
	if len(a) != 2 || a[0].Query != "脚步" || a[1].Query != "雷声" || a[0].EventID != b[0].EventID {
		t.Fatalf("%+v", a)
	}
}

func TestSFXDamagedCopy(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("校验", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(e.DataDir, "music-cache", "test.wav")
	if err := os.MkdirAll(filepath.Dir(src), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	media := Media{Path: src, Kind: "audio"}
	if err := e.persistMusicCache(p.ID, &media); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(media.Path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	media.Path = src
	if err := e.persistMusicCache(p.ID, &media); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(media.Path); err != nil || string(data) != "original" {
		t.Fatal("复用了损坏的副本")
	}
}
