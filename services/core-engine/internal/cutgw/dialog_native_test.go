package cutgw

import (
	"huahua-toolbox/core-engine/internal/cutjob"
	"strings"
	"testing"
)

func nativeTestTurn(prompt string) cutjob.DialogTurn {
	return cutjob.DialogTurn{EditVersion: cutjob.DialogV2, Instruction: prompt,
		Clips: []cutjob.Clip{{ID: "a", Kind: "video", MediaID: "m1", Duration: 4000000}, {ID: "b", Kind: "video", MediaID: "m2", Start: 4000000, Duration: 4000000}},
		Main:  []string{"a", "b"}, Selected: []string{"b"}}
}

func TestNativeDialogContract(t *testing.T) {
	turn := nativeTestTurn("主轨全部视频调整为1.25倍速，自动分镜，听写对白，调色美颜，最后导出1080P成片")
	full := `{"actions":[{"kind":"speed","scope":"main","rate":1.25},{"kind":"scenes","scope":"main"},{"kind":"transcribe","scope":"main","language":"original"},{"kind":"grade","scope":"main"},{"kind":"beauty","clipId":"b","strength":0.35},{"kind":"export","resolution":"1080"}]}`
	result, err := ParseDialogResult(full, turn)
	if err != nil || len(result.Actions) != 6 {
		t.Fatalf("missing native actions: %+v %v", result, err)
	}
	legacy := turn
	legacy.EditVersion = 0
	legacy.Main = nil
	if !legacy.Valid() {
		t.Fatal("bad legacy fixture")
	}
	if _, err = ParseDialogResult(full, legacy); err == nil {
		t.Fatal("legacy version accepted new commands")
	}
	if _, err = ParseDialogResult(`{"actions":[{"kind":"volume","clipId":"a","volume":0.5,"rate":1.5}]}`, legacy); err == nil {
		t.Fatal("legacy action accepted native fields")
	}
	for _, row := range []string{
		`{"kind":"speed","clipId":"missing","rate":1.2}`, `{"kind":"speed","scope":"all","rate":2}`,
		`{"kind":"speed","scope":"selected","rate":0}`, `{"kind":"speed","scope":"main","rate":16.01}`,
		`{"kind":"speed","scope":"main","clipId":"a","rate":2}`,
		`{"kind":"beauty","scope":"main","strength":1.1}`, `{"kind":"grade","scope":"main","strength":-1}`,
		`{"kind":"grade","scope":"main","strength":null}`, `{"kind":"grade","scope":"main","scope":"selected"}`,
		`{"kind":"transcribe","language":"zh","scope":"main"}`, `{"kind":"transcribe","scope":"selected","language":"bilingual"}`,
		`{"kind":"assemble","scope":"all"}`, `{"kind":"scenes","scope":"main","path":"any.mp4"}`,
		`{"kind":"export","resolution":"8k"}`, `{"kind":"export","resolution":"source","path":"a.mp4"}`,
		`{"kind":"export"},{"kind":"grade","scope":"main"}`, `{"kind":"export"},{"kind":"export"}`,
		`{"kind":"delete","clipId":"a"},{"kind":"scenes","scope":"main"}`,
		`{"kind":"beauty","scope":"main","Kind":"scenes"}`, `{"kind":"set_clip","clipId":"b"}`,
	} {
		if _, err = ParseDialogResult(`{"actions":[`+row+`]}`, turn); err == nil {
			t.Errorf("accepted %s", row)
		}
	}
	empty := cutjob.DialogTurn{EditVersion: 2, Instruction: "自动排片，去掉重复对白，再识别镜头", Bin: []cutjob.Source{{ID: "x", Kind: "video", Duration: 4000000}}}
	if err := CheckDialogTurn(empty); err != nil {
		t.Fatal(err)
	}
	v, err := ParseDialogResult(`{"actions":[{"kind":"assemble","scope":"dedupe"},{"kind":"scenes","scope":"main"}]}`, empty)
	if err != nil || len(v.Actions) != 2 {
		t.Fatal(v, err)
	}
	if _, err = ParseDialogResult(`{"actions":[{"kind":"scenes","scope":"main"}]}`, empty); err == nil {
		t.Fatal("missing assemble accepted")
	}
	if _, err = ParseDialogResult(`{"actions":[{"kind":"caption","text":"fake","atUs":0,"durationUs":1000000}]}`, nativeTestTurn("自动识别真实对白并生成字幕")); err == nil {
		t.Fatal("accepted invented transcription")
	}
	if _, err = ParseDialogResult(`{"actions":[{"kind":"split","clipId":"a","atUs":2000000}]}`, nativeTestTurn("根据镜头变化自动分割")); err == nil {
		t.Fatal("accepted invented cut point")
	}
}

func TestNativeDialogNeedsExportIntent(t *testing.T) {
	for _, s := range []string{"将视频导出1080P", "整片不变，最后导出成片", "export this movie", "渲染成片", "前面不留空隙，导出720P"} {
		if !cutjob.AllowsExport(s) {
			t.Errorf("refused %s", s)
		}
	}
	for _, s := range []string{"不要导出", "能导出吗？", "怎么导出成片", "先不用导出", "上次导出的视频在哪里", "加字幕“导出成片”", "字幕内容是导出", "请别导出影片", "don't export", "none", "把第一段删除"} {
		if _, err := ParseDialogResult(`{"actions":[{"kind":"export"}]}`, nativeTestTurn(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestNativeDialogTranslatedRows(t *testing.T) {
	a := cutjob.DialogTurn{EditVersion: 2, Translate: true, Lines: []string{"Take care."}}
	if !a.Valid() {
		t.Fatal("invalid test transcript")
	}
	prompt, input := DialogMessages(a)
	if !strings.Contains(input, "Take care.") || strings.Contains(prompt, "Take care.") {
		t.Fatal("transcript escaped into instructions")
	}
	raw := `{"lines":[{"index":0,"en":"Take care.","zh":"保重。"}]}`
	if got, err := ParseDialogResult(raw, a); err != nil || len(got.Lines) != 1 {
		t.Fatal(got, err)
	}
	for _, s := range []string{raw + raw, `{"lines":[]}`, `{"lines":[{"index":0,"zh":"保重。"}]}`,
		strings.Replace(raw, `"index":0,`, "", 1), strings.Replace(raw, `"index":0`, `"index":0,"index":0`, 1),
		strings.Replace(raw, `"index":0`, `"index":1`, 1), strings.Replace(raw, `"index":0`, `"index":null`, 1),
		strings.Replace(raw, `"zh"`, `"zh":"hello","zh"`, 1), strings.Replace(raw, "Take care.", `hello\nworld`, 1),
	} {
		if _, err := ParseDialogResult(s, a); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, change := range []func(*cutjob.DialogTurn){
		func(d *cutjob.DialogTurn) { d.Translate = false }, func(d *cutjob.DialogTurn) { d.EditVersion = 0 },
		func(d *cutjob.DialogTurn) { d.Instruction = "导出" }, func(d *cutjob.DialogTurn) { d.Lines = []string{""} },
		func(d *cutjob.DialogTurn) { d.Lines = make([]string, 25) }, func(d *cutjob.DialogTurn) { d.Context = []string{"hello"} },
	} {
		b := a
		change(&b)
		if b.Valid() {
			t.Fatal("accepted cross-purpose translation")
		}
	}
}
