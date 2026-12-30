package cutgw

import (
	"huahua-toolbox/core-engine/internal/cutjob"
	"strings"
	"testing"
)

func TestTightenNegotiation(t *testing.T) {
	for _, cmd := range []string{"把无用镜头为我去掉 节奏需要快速", "把无用镜头为我去掉 加走需要快速", "请删除选中的无用镜头，剪掉停顿，让节奏紧凑，保留对白，不要导出。", "剪掉多余镜头"} {
		for _, scope := range []string{"selected", "main"} {
			turn := nativeTestTurn(cmd)
			if scope == "main" {
				turn.Selected = nil
			}
			turn.Tighten = true
			if !turn.Valid() || CheckDialogTurn(turn) != nil {
				t.Fatalf("%q failed", cmd)
			}
			guide, metadata := DialogMessages(turn)
			if !strings.Contains(guide, `"kind":"tighten","scope":"`+scope+`"`) || strings.Contains(metadata, "mediaId") {
				t.Fatal("must use a scoped, minimal prompt")
			}
			v := `{"summary":"检查空白和静音停顿。","actions":[{"kind":"tighten","scope":"` + scope + `"}]}`
			res, err := ParseDialogResult(v, turn)
			if err != nil || len(res.Actions) != 1 {
				t.Fatal(res, err)
			}
			for _, bad := range []string{
				`{"kind":"delete","clipId":"b"}`,
				`{"kind":"tighten","scope":"` + scope + `"},{"kind":"delete","clipId":"b"}`,
				`{"kind":"tighten","scope":"` + scope + `"},{"kind":"export"}`,
				`{"kind":"tighten","scope":"` + scope + `","clipId":"b"}`,
				`{"kind":"tighten","scope":"all"}`,
			} {
				if _, err := ParseDialogResult(`{"actions":[`+bad+`]}`, turn); err == nil {
					t.Fatal("unsafe action", bad)
				}
			}
			turn.Tighten = false
			if _, err := ParseDialogResult(v, turn); err == nil {
				t.Fatal("old client cannot accept tighten")
			}
		}
	}
	for _, cmd := range []string{"别去掉无用镜头", "不要删除停顿", "请问怎么去掉无用镜头", "添加字幕“去掉无用镜头”", "把第一段删除", "只把节奏变成 1.25 倍速", "把所有镜头删掉", "只调整配乐节奏，加快节奏", "只回答问题，节奏能紧凑一点吗", "节奏太快了，帮我放慢", "音乐节奏快一点", "把字幕节奏加快", "片子节奏偏快，保留停顿", "给我一段快剪文案"} {
		if cutjob.WantsTighten(cmd) {
			t.Fatal(cmd)
		}
		turn := nativeTestTurn(cmd)
		turn.Tighten = true
		if turn.Valid() {
			t.Fatal(cmd)
		}
	}
}
