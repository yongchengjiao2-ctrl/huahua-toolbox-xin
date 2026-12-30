package cut

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolboxCollectionApprovalAndRefresh(t *testing.T) {
	root, live := t.TempDir(), t.TempDir()
	sfx := filepath.Join("音乐音效", "转场音效", "飞过.wav")
	song := filepath.Join("音效库", "01我的BGM", "悬疑.mp3")
	ambiguous := filepath.Join("音乐音效", "样本.wav")
	missing := filepath.Join("音效库", "脚步.wav")
	cache := filepath.Join(t.TempDir(), "audio.json")
	add := func(rel string) {
		path := filepath.Join(live, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries := []toolboxAudioItem{}
	for _, rel := range []string{sfx, song, ambiguous, missing} {
		entries = append(entries, toolboxAudioItem{SourceRoot: root, RelativePath: rel, FullPath: filepath.Join(root, rel), Kind: "待识别"})
		if rel != missing {
			add(rel)
		}
	}
	entries = append(entries,
		toolboxAudioItem{SourceRoot: live, RelativePath: sfx, Kind: "音效"},
		toolboxAudioItem{SourceRoot: root, RelativePath: sfx, FullPath: filepath.Join(live, sfx), Kind: "音效"},
		toolboxAudioItem{SourceRoot: root, RelativePath: filepath.Join("..", "别的音乐.wav"), Kind: "音效"},
		toolboxAudioItem{SourceRoot: root, RelativePath: "other.mp3:extra.wav", Kind: "音效"},
		toolboxAudioItem{SourceRoot: root, RelativePath: filepath.Join("temp. ", "file.wav"), Kind: "音效"},
		toolboxAudioItem{SourceRoot: root, RelativePath: "video.mp4", Kind: "音效"},
	)
	data, _ := json.Marshal(toolboxAudioIndex{RootPaths: []string{root}, Items: entries})
	if err := os.WriteFile(cache, append([]byte("\ufeff"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := readToolboxAudio(cache)
	if err != nil || len(idx.Items) != 4 {
		t.Fatal("untrusted index accepted", err)
	}
	ctx := context.Background()
	if _, files, err := collectToolbox(ctx, idx, nil, true); err != nil || len(files) != 0 {
		t.Fatal("loaded without explicit binding", err)
	}
	bindings := []toolboxApproval{{Source: root, Path: live}}
	info, files, err := collectToolbox(ctx, idx, bindings, true)
	if err != nil || len(info) != 1 || info[0].Count != 3 || info[0].Missing != 1 || len(files) != 3 || len(bindings[0].Missing) != 1 {
		t.Fatalf("count or missing file %+v %d: %v", info, len(files), err)
	}
	for i, want := range []string{"音效", "音乐", "待识别"} {
		if files[i].item.Kind != want || !strings.HasPrefix(files[i].path, live+string(filepath.Separator)) {
			t.Errorf("wrong classification/path %d %s", i, files[i].item.Kind)
		}
	}
	add(missing)
	_, files, _ = collectToolbox(ctx, idx, bindings, false)
	if len(files) != 3 {
		t.Fatal("ignored saved absence")
	}
	info, files, err = collectToolbox(ctx, idx, bindings, true)
	if err != nil || len(files) != 4 || info[0].Missing != 0 || len(bindings[0].Missing) != 0 {
		t.Fatalf("rescan failed %+v %v", info, err)
	}
	if checkPersonalParent(live, filepath.Join(root, sfx), map[string]bool{}) {
		t.Fatal("accepted a path outside the binding")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, files, err := collectToolbox(canceled, idx, bindings, true); err == nil || len(files) > 0 {
		t.Fatal("incomplete scan published")
	}
}

func TestToolboxCollectionRejectsLinks(t *testing.T) {
	root, external := t.TempDir(), t.TempDir()
	file := filepath.Join(external, "voice.wav")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(root, "alias")); err != nil {
		t.Skip("directory symlink not available on this host")
	}
	if checkPersonalParent(root, filepath.Join(root, "alias", "voice.wav"), map[string]bool{}) {
		t.Fatal("followed directory alias")
	}
}

func TestDialogStudioMusicDurationFromAssetAndGap(t *testing.T) {
	e, p, _, _ := audioFixture03(t, 1)
	e.Music.personal.mu.Lock()
	for i, f := range e.Music.personal.files {
		if f.item.Kind == "音乐" {
			e.Music.personal.files[i].item.DurationSec = .45
		}
	}
	e.Music.personal.mu.Unlock()
	e.DisableLinkage()
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "新增有间隔的片段", []Op{mustOp("add_clip", map[string]any{"mediaId": "ma", "startUs": 5 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	studioGateway(t, e)
	sel := []string{p.MainTrack().Clips[0].ID, p.MainTrack().Clips[1].ID}
	plan := studioTurn(t, e, p, "帮我用本地库添加背景音乐", sel...)
	after := studioApply(t, e, p, plan)
	var total int64
	for _, tr := range after.Tracks {
		if tr.AudioRole != "music" {
			continue
		}
		for _, c := range tr.Clips {
			if c.StartUs < 5*Second && c.EndUs() > 4*Second || c.EndUs() > 9*Second {
				t.Fatal("filled an unselected range")
			}
			total += c.DurationUs
		}
	}
	if total != 8*Second {
		t.Fatalf("short file did not fill the intended slots: %d", total)
	}
	studioUndo(t, e, p, plan)
	now, _ := e.GetProject(p.ID)
	if m := studioTurn(t, e, now, "添加两首背景音乐", sel...); m.PlanID != "" {
		t.Fatal("silently repeated when multiple songs explicitly requested")
	}
}
