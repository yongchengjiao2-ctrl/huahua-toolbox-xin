package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func dialogFixture(t *testing.T) (*Engine, *Project) {
	t.Helper()
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", "")
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	e := testEngine(t)
	p, err := e.CreateProject("synthetic", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	p.Tracks = []*Track{{ID: "v", Kind: TrackVideo, Clips: []*Clip{{ID: "a", Kind: "video", MediaID: "v1", DurationUs: 4 * Second, Speed: 1}}}}
	p.Media = []*Media{{ID: "v1", Kind: "video", DurationUs: 4 * Second}}
	return e, p
}

func TestDialogAudioPersonal(t *testing.T) {
	e, p := dialogFixture(t)
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("音效_转场_%d.wav", i)
		if i == 5 {
			name = "背景音乐_温馨.wav"
		}
		if err := os.WriteFile(filepath.Join(dir, name), testWAV(.45+.1*float64(i)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e.Music.loadPersonal()
	if _, err := e.Music.bindPersonal(dir, true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before, _ := json.Marshal(p)
	// 为我增加 5 条音效 从本地音效库中
	items, msg, err := e.matchDialogAudio(ctx, p, "sfx", 5, "", 0, 0, nil, true)
	if err != nil || len(items) != 5 || !strings.Contains(msg, "均匀分布") || strings.Contains(msg, "镜头") {
		t.Fatal(items, msg, err)
	}
	seen := map[string]bool{}
	scratch := &Project{ID: "fixture"}
	for i, it := range items {
		if !strings.HasPrefix(it.LibraryID, "local_") || seen[it.LibraryID] || it.AtUs != int64(i)*800000 || it.DurationUs <= 0 || it.DurationUs > 800000 {
			t.Fatal(it)
		}
		seen[it.LibraryID] = true
		m, err := e.stageDialogAudio(ctx, scratch, it, "sfx")
		if err != nil || m.DurationUs <= 0 || m.Kind != "audio" {
			t.Fatal(m, err)
		}
	}
	// 为我增加一个背景音乐
	bgm, _, err := e.matchDialogAudio(ctx, p, "music", 1, "温馨", 0, 0, nil, false)
	if err != nil || len(bgm) != 1 || bgm[0].LibraryID == "" {
		t.Fatal(bgm, err)
	}
	if _, err = e.stageDialogAudio(ctx, scratch, bgm[0], "music"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.matchDialogAudio(ctx, p, "sfx", 6, "转场", 0, 0, nil, true); err == nil || !strings.Contains(err.Error(), "5 条") || !strings.Contains(err.Error(), "音频 → 本机库") || strings.Contains(err.Error(), dir) {
		t.Fatal(err)
	}
	if _, _, err = e.matchDialogAudio(ctx, p, "sfx", 1, "不存在", 0, 0, nil, true); err == nil {
		t.Fatal("no match")
	}
	if err = os.Remove(scratch.Media[0].Path); err != nil {
		t.Fatal(err)
	}
	if _, err = e.stageDialogAudio(ctx, scratch, items[0], "sfx"); err == nil {
		t.Fatal("deleted file")
	}
	after, _ := json.Marshal(p)
	if !bytes.Equal(before, after) {
		t.Fatal("preview mutated project")
	}
}

func TestDialogAudioOfflinePresets(t *testing.T) {
	e, p := dialogFixture(t)
	ctx := context.Background()
	if _, _, err := e.matchDialogAudio(ctx, p, "sfx", 5, "", 0, 0, nil, true); err == nil || !strings.Contains(err.Error(), "0 条") {
		t.Fatal("strict request substituted", err)
	}
	for _, kind := range []string{"music", "sfx"} {
		count := 5
		if kind == "music" {
			count = 1
			p.Tracks[0].Clips[0].DurationUs = 31 * Second
		} else {
			p.Tracks[0].Clips[0].DurationUs = 4 * Second
		}
		items, msg, err := e.matchDialogAudio(ctx, p, kind, count, "", 0, 0, nil, false)
		if err != nil || len(items) != count || !strings.Contains(msg, "内置") {
			t.Fatal(msg, err)
		}
		unique := map[string]bool{}
		for _, item := range items {
			if item.LibraryID != "" || !strings.HasPrefix(item.Name, "内置") {
				t.Fatal(item)
			}
			a, err := dialogRender(ctx, item, kind)
			if err != nil {
				t.Fatal(err)
			}
			b, err := dialogRender(ctx, item, kind)
			if err != nil || !bytes.Equal(a, b) || len(a) < 45 || bytes.Equal(a[44:], make([]byte, len(a)-44)) || unique[string(a)] {
				t.Fatal("non-repeatable or silent preset")
			}
			unique[string(a)] = true
			m, err := e.stageDialogAudio(ctx, &Project{ID: "staging"}, item, kind)
			if err != nil {
				t.Fatal(err)
			}
			probed, err := e.probe(ctx, m.Path)
			if err != nil || probed.Kind != "audio" || probed.DurationUs != item.DurationUs {
				t.Fatal(probed, item, err)
			}
		}
	}
}

func TestDialogAudioIndex(t *testing.T) {
	e, p := dialogFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "fx.wav")
	if err := os.WriteFile(path, testWAV(.4), 0600); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	for _, f := range []string{filepath.Join(root, "missing.wav"), path, path} {
		items = append(items, map[string]any{"FullPath": f, "SourceRoot": root, "Name": "脚步", "Kind": "音效", "DurationSeconds": .4})
	}
	b, _ := json.Marshal(map[string]any{"RootPath": root, "Items": items})
	file := filepath.Join(root, "index.json")
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", file)
	found, _, err := e.matchDialogAudio(ctx, p, "sfx", 1, "脚步", 0, 0, nil, true)
	if err != nil || len(found) != 1 || found[0].LibraryID != "idx_00002" || found[0].DurationUs != 400000 {
		t.Fatal(found, err)
	}
	if _, err = e.stageDialogAudio(ctx, &Project{ID: "stage"}, found[0], "sfx"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.matchDialogAudio(ctx, p, "sfx", 2, "", 0, 0, nil, true); err == nil {
		t.Fatal("duplicated source")
	}
}

func TestDialogAudioRanges(t *testing.T) {
	e, p := dialogFixture(t)
	tr := p.Tracks[0]
	tr.Clips = append(tr.Clips, &Clip{ID: "b", Kind: "video", StartUs: 6 * Second, DurationUs: 3 * Second})
	ctx := context.Background()
	items, _, err := e.matchDialogAudio(ctx, p, "sfx", 5, "", Second, 7*Second, []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.AtUs < Second || it.AtUs+it.DurationUs > 8*Second || it.AtUs < 6*Second && it.AtUs+it.DurationUs > 4*Second {
			t.Fatal("scope", it)
		}
	}
	for _, args := range []struct {
		n        int
		start, d int64
		ids      []string
	}{{0, 0, 0, nil}, {21, 0, 0, nil}, {1, -1, 0, nil}, {5, 0, 200000, nil}, {1, 0, 1 << 62, nil}, {1, 0, 0, []string{"missing"}}, {1, 5 * Second, Second, []string{"a"}}} {
		if _, err := dialogSlots(p, args.n, args.start, args.d, args.ids); !errors.Is(err, errDialogAudioInvalid) {
			t.Fatal(args, err)
		}
	}
	tr.Locked = true
	if _, err = dialogSlots(p, 1, 0, 0, []string{"a"}); !errors.Is(err, errDialogAudioLocked) {
		t.Fatal(err)
	}
	if _, _, err = e.matchDialogAudio(ctx, p, "music", 1, "../file", 0, 0, nil); !errors.Is(err, errDialogAudioInvalid) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err = e.matchDialogAudio(canceled, p, "sfx", 1, "", 0, 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDialogAudioDetectedCut(t *testing.T) {
	e, p := dialogFixture(t)
	src := filepath.Join(t.TempDir(), "cut.mp4")
	cmd := exec.Command(e.FFmpeg.FFmpegPath, "-loglevel", "error", "-f", "lavfi", "-i", "color=black:s=160x120:r=25:d=1", "-f", "lavfi", "-i", "color=white:s=160x120:r=25:d=3", "-filter_complex", "concat=n=2:v=1:a=0", "-c:v", "libx264", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	p.Media[0].Path = src
	items, msg, err := e.matchDialogAudio(context.Background(), p, "sfx", 5, "", 0, 0, nil)
	if err != nil || len(items) != 5 || !strings.Contains(msg, "镜头切点") || items[1].AtUs < 960000 || items[1].AtUs > 1040000 {
		t.Fatal(items, msg, err)
	}
}

func TestDialogAudioDamagedAndPinned(t *testing.T) {
	e, p := dialogFixture(t)
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		data := testWAV(.4 + float64(i)/20)
		if i == 0 {
			data = []byte("corrupt WAV")
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("音效_%d.wav", i)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	e.Music.loadPersonal()
	if _, err := e.Music.bindPersonal(dir, true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	out, _, err := e.matchDialogAudio(ctx, p, "sfx", 5, "", 0, 0, nil, true)
	if err != nil || len(out) != 5 {
		t.Fatal(out, err)
	}
	for _, item := range out {
		if item.Name == "音效_0" || item.LibraryID == "" {
			t.Fatal("not a valid replacement", item)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, out[0].Name+".wav"), []byte("corrupt WAV"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.stageDialogAudio(ctx, &Project{ID: "stage"}, out[0], "sfx"); err == nil {
		t.Fatal("must not substitute after preview")
	}
	if _, _, err = e.matchDialogAudio(ctx, p, "sfx", 5, "", 0, 0, nil, true); err == nil || !strings.Contains(err.Error(), "4 条") || !strings.Contains(err.Error(), "5 条") || !strings.Contains(err.Error(), "音频 → 本机库") {
		t.Fatal(err)
	}
	mixed, msg, err := e.matchDialogAudio(ctx, p, "sfx", 5, "", 0, 0, nil, false)
	if err != nil || len(mixed) != 5 || mixed[4].LibraryID != "" || !strings.Contains(msg, "内置本机合成 1 条") {
		t.Fatal(mixed, msg, err)
	}
}

func TestDialogAudioBeatAndEdge(t *testing.T) {
	e, p := dialogFixture(t)
	a := e.an()
	a.mu.Lock()
	e.paLocked(p.ID).items["v1"] = &MediaAnalysis{MediaID: "v1", Beats: []int64{450000}}
	a.mu.Unlock()
	p.Tracks[0].Clips = append(p.Tracks[0].Clips, &Clip{ID: "b", Kind: "image", StartUs: 4 * Second, DurationUs: 2 * Second})
	out, msg, err := e.matchDialogAudio(context.Background(), p, "sfx", 2, "", 0, 0, nil, false)
	if err != nil || len(out) != 2 || out[0].AtUs != 450000 || out[1].AtUs != 4*Second || !strings.Contains(msg, "已有节拍") || !strings.Contains(msg, "片段边界") || strings.Contains(msg, "镜头切点") {
		t.Fatal(out, msg, err)
	}
}
