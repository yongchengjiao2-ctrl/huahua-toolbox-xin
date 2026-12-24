package cut

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func openWith(t *testing.T, settings string) *Engine {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatalf("设置有问题时打不开：%v", err)
	}
	return e
}

func TestShortcutsKeptAfterRestart(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	st := e.GetSettings()
	st.Shortcuts = Shortcuts{"split": "Mod+k", "help": "", "以后的操作": "x"}
	e.UpdateSettings(st)
	again, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := again.GetSettings(); !reflect.DeepEqual(got, st) {
		t.Fatalf("重启后不一样：%+v，应为 %+v", got, st)
	}
	st.Shortcuts = nil // 全部恢复默认
	e.UpdateSettings(st)
	if again, _ = NewEngine(dir, "test"); again.GetSettings().Shortcuts != nil {
		t.Fatal("恢复默认后还留着旧快捷键")
	}
}

func TestDamagedShortcutsDoNotBreakSettings(t *testing.T) {
	for name, text := range map[string]string{"数组": `[1,2]`, "文字": `"x"`, "空": `null`, "数字": `7`} {
		e := openWith(t, `{"shortcuts":`+text+`,"cursors":7,"pace":5}`)
		if s := e.GetSettings(); s.Shortcuts != nil || s.Cursors != 7 || s.Pace != 5 {
			t.Errorf("%s：%+v", name, s)
		}
	}
	e := openWith(t, `{"shortcuts":{"split":"Mod+k","undo":5,"redo":null,"play":{}},"cursors":7}`)
	if s := e.GetSettings(); !reflect.DeepEqual(s.Shortcuts, Shortcuts{"split": "Mod+k"}) || s.Cursors != 7 {
		t.Errorf("坏条目应丢掉，好的留下：%+v", s)
	}
}

func TestDamagedSettingsFileFallsBackToDefaults(t *testing.T) {
	const half = `{"cursors":7,"shortcuts":{"spl`
	e := openWith(t, half)
	if s := e.GetSettings(); s.Cursors != 6 || s.Pace != 2 || s.ConfirmCost != 5 || !s.RequirePlanApproval || s.Shortcuts != nil {
		t.Fatalf("应回到默认：%+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(e.DataDir, "settings.broken.json")); string(b) != half {
		t.Fatal("坏文件没有留一份")
	}
}
