package creation

import "testing"

func TestRoughCutSpokenOnly(t *testing.T) {
	lines := RoughCutDialogues(`**场次**：18-01
**时间**：深夜
一辆马车驶过
索菲亚（转身向前看）：Thank you, my lady. My name is Sophia. My father is Fred.
中文对照：谢谢您，小姐。
中文对照：我是索菲亚，父亲是弗雷德。
奥菲莉亚_出行斗篷（轻声）：Why are you here?
中文对照：你为什么在这？`, "overseas")
	if len(lines) != 3 || lines[0].TextZh != "谢谢您，小姐。" || lines[2].TextEn != "Why are you here?" {
		t.Fatalf("%+v", lines)
	}
}

func TestRoughCutNestedDirections(t *testing.T) {
	lines := RoughCutDialogues(`△画面：大门
索菲亚（背景【车厢：深色】）（低声）：Thank you. My name is Sophia.
中文对照：谢谢您。我叫索菲亚。
奥菲莉亚_出行斗篷（正前方是索菲亚，背景【车厢】）（小心翼翼）：Why are you here?
中文对照：你为什么会出现在这里？
△转场：车轮`, "overseas")
	if len(lines) != 3 || lines[2].Speaker != "奥菲莉亚" || lines[2].TextEn != "Why are you here?" || lines[1].TextZh != "我叫索菲亚。" {
		t.Fatalf("%+v", lines)
	}
}
