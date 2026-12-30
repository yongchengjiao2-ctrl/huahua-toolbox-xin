package cut

import (
	"strings"
	"testing"
)

func TestDialogStudioDirectSkills(t *testing.T) {
	for name, kind := range map[string]string{"电商一键成片": "auto", "漫剧一键成片": "auto", "自动切点": "auto", "字幕制作": "captions", "音频整理": "polish", "成片质检": "quality", "漫剧成片·中英双语": "auto", "请帮我自动切点": "auto", "帮我做成片质检": "quality"} {
		c := parseStudio(name)
		if c == nil || c.problem != "" || len(c.edits) == 0 || c.edits[0].kind != kind {
			t.Errorf("cannot dispatch %q: %#v", name, c)
			continue
		}
		if strings.Contains(name, "漫剧") && (!c.manualOnly || !c.filmPreset || len(c.audio) != 2) {
			t.Fatal(c)
		}
	}
	for _, name := range []string{"不要自动切点", "音频整理不要分离", "标题“成片质检”", "自动切点吗？"} {
		if c := parseDialogSkill(name); c != nil {
			t.Errorf("unrequested skill %q: %#v", name, c)
		}
	}
}
