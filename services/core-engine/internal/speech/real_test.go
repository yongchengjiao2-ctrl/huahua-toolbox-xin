package speech

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 用真的模型识别。需要 HUAHUA_SPEECH_REAL 指向装好本机识别的数据目录（cut-engine speech install --data DIR），
// HUAHUA_SPEECH_FILM 指向 docs/agent-edit/reports/ae07-scripts/speech-media.py 的输出目录。
func realManager(t *testing.T) (*Manager, string) {
	t.Helper()
	dir := os.Getenv("HUAHUA_SPEECH_REAL")
	if dir == "" {
		t.Skip("设置 HUAHUA_SPEECH_REAL 后用真模型运行")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	m := New(filepath.Join(dir, "speech"))
	if !m.Ready() {
		t.Fatal(m.Status())
	}
	return m, ffmpeg
}

func TestRealTakes(t *testing.T) {
	m, ffmpeg := realManager(t)
	film := os.Getenv("HUAHUA_SPEECH_FILM")
	raw, err := os.ReadFile(filepath.Join(film, "truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(film, "第1集剧本.md"))
	if err != nil {
		t.Fatal(err)
	}
	var truth map[string]struct {
		Start, End float64
		Text       string
	}
	if err := json.Unmarshal(raw, &truth); err != nil {
		t.Fatal(err)
	}
	lines := ParseScript(string(script))
	for name, want := range truth {
		got, err := m.Recognize(context.Background(), Input{FFmpeg: ffmpeg, Path: filepath.Join(film, name+".mp4")})
		if err != nil {
			t.Fatal(err)
		}
		match := Match(lines, got.Lines)
		if len(match) != 1 {
			t.Fatalf("%s %+v", name, match)
		}
		v := match[0]
		if a, b := float64(v.S)/1e6-want.Start, float64(v.E)/1e6-want.End; math.Abs(a) > 0.2 || math.Abs(b) > 0.2 {
			t.Errorf("%s 时间差 %.3f %.3f", name, a, b)
		}
		if good := strings.HasSuffix(name, "第2条"); good != (v.Issue() == "") {
			t.Errorf("%s 说的是 %q，问题 %q", name, want.Text, v.Issue())
		}
	}
}

// 静音、噪音、纯音乐不能编出台词。
func TestRealNoSpeech(t *testing.T) {
	m, ffmpeg := realManager(t)
	for name, src := range map[string]string{
		"静音":   "anullsrc=r=16000:cl=mono",
		"粉噪":   "anoisesrc=c=pink:a=0.3:seed=1",
		"白噪":   "anoisesrc=c=white:a=0.1:seed=2",
		"和弦":   "aevalsrc='0.2*sin(2*PI*220*t)*(0.6+0.4*sin(2*PI*1*t))+0.2*sin(2*PI*277*t)+0.2*sin(2*PI*330*t)*(0.5+0.5*sin(2*PI*2*t))':s=16000",
		"鼓点":   "aevalsrc='0.8*sin(2*PI*60*t)*exp(-12*mod(t,0.5))+0.2*(random(0)-0.5)*exp(-30*mod(t+0.25,0.5))':s=16000",
		"旋律滑音": "aevalsrc='0.4*sin(2*PI*(300+80*sin(2*PI*0.7*t))*t)*(0.5+0.5*sin(2*PI*3*t))':s=16000",
	} {
		wav := filepath.Join(t.TempDir(), "a.wav")
		if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", src, "-t", "60", wav).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		got, err := m.Recognize(context.Background(), Input{FFmpeg: ffmpeg, Path: wav, DurationUs: 60e6})
		if err != nil {
			t.Fatal(name, err)
		}
		for _, l := range got.Lines {
			t.Errorf("%s 编出了台词：%s", name, l.Text())
		}
	}
}
