package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHH14FeatureBindings(t *testing.T) {
	seen := map[string]bool{}
	routes := map[string]string{}
	sources := map[string]Entry{}
	kinds := map[string]bool{}
	for _, f := range Features(FeatureQuery{AppID: "cut"}, false) {
		if seen[f.ID] || len(f.Entries) == 0 {
			t.Fatal(f.ID)
		}
		seen[f.ID] = true
		kinds[f.Category] = true
		if f.Billing == "gateway" {
			key := f.Capability + "/" + f.Mode
			if routes[key] != "" || f.Category != "ai" || CutFeatureID(f.Capability, f.Mode) != f.ID {
				t.Fatal("duplicate or invalid route", key)
			}
			routes[key] = f.ID
		} else if f.Billing == "sound" { // 收积分，但不走剪辑网关；只有这两个
			if f.ID != "cut.sound.design" && f.ID != "cut.sound.split" || f.Category != "resource" || f.Capability != "" {
				t.Fatal("unexpected charge", f.ID)
			}
		} else if f.Capability != "" || f.Category != "member" && f.Billing != "free" {
			t.Fatal("unexpected charge", f.ID)
		}
		for _, e := range f.Entries {
			if prior, ok := sources[e.ID]; ok && prior != e {
				t.Fatal("entry collision", e.ID)
			}
			sources[e.ID] = e
			src, err := os.ReadFile(filepath.Join("..", "..", "..", "..", e.Source))
			if err != nil {
				t.Fatal(err)
			}
			text := string(src)
			prefix, _, _ := strings.Cut(e.ID, ".")
			if prefix != e.Area || !strings.Contains(text, "data-cut-entry=") {
				t.Fatal(e)
			}
			if !strings.Contains(text, `data-cut-entry="`+e.ID+`"`) {
				pos := strings.LastIndex(e.ID, ".") + 1
				if strings.HasPrefix(e.ID, "right.rc.") {
					pos = len("right.")
				}
				if !strings.Contains(text, `"`+e.ID[:pos]+`"`) {
					t.Fatal("missing dynamic entry", e)
				}
			}
		}
	}
	for id, feature := range map[string]string{"left.music.design": "cut.sound.design", "left.sound.design": "cut.sound.design", "timeline.menu.sound": "cut.sound.design",
		"left.music.split": "cut.sound.split", "left.sound.split": "cut.sound.split"} {
		if got := Features(FeatureQuery{AppID: "cut", EntryID: id}, false); len(got) != 1 || got[0].ID != feature {
			t.Fatal("sound entry", id, got)
		}
	}
	if len(routes) != 11 || len(kinds) != 4 {
		t.Fatal(routes, kinds)
	}
	for _, key := range []string{"copywrite/", "agent/", "vision/", "asr/", "tts/", "sfx/text", "sfx/video", "sfx/separate", "title/", "translate/", "cover/"} {
		if routes[key] == "" {
			t.Fatal("missing route", key)
		}
	}
	if CutFeatureID("sfx", "") != "" || CutFeatureID("sfx", "unknown") != "" {
		t.Fatal("unrecognized mode must not choose a paid service")
	}
	t.Logf("%d features, %d controls, %d cloud bindings", len(seen), len(sources), len(routes))
}
