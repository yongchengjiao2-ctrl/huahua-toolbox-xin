package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestDialogStudioGrammar(t *testing.T) {
	tests := map[string]string{
		"帮我自动剪辑视频":              "auto",
		"帮我剪辑这个文件的视频":           "auto",
		"把无用镜头为我去掉 节奏需要快速":      "tighten",
		"按导入顺序自动排片，智能分割镜头":      "assemble,scenes",
		"智能排片，跳过重复对白的素材":        "assemble",
		"把已有中文字幕改成中英双语字幕":       "transcribe",
		"帮我加上双语字幕":              "transcribe",
		"帮我将选中的视频分离原声，原生音量统一为8": "detach_audio,patch",
		"帮我将所选的视频整体速度调整到1.5":    "speed",
		"帮我把所有的视频整体速度调到1.5":     "speed",
		"视频切换之间不要空隙":            "close",
		"变速1.5倍，不要空隙":           "speed",
		"整体调倍速1.5倍，保留位置":        "speed",
		"补齐空隙":                  "close", "开启主轨联动": "linkage",
		"帮我加上中英双语字幕":                          "transcribe",
		"帮我批量删除选中的转场":                         "removeTransitions",
		"删除所有转场":                              "removeTransitions",
		"字幕 去标点":                              "clean",
		"帮我加上字幕 再去标点":                         "clean,transcribe",
		"缩放106 音量50 曝光10 饱和度20":               "patch,patch,patch,patch",
		"帮我 分离音频 画面缩放106":                     "detach_audio,patch",
		"智能分割镜头和分离音频":                         "scenes,detach_audio",
		"字幕标点符号都去掉，只保留中文":                     "clean,zh",
		"帮我把所选视频智能分割再分离音频":                    "scenes,detach_audio",
		"字幕去掉标点 只保留纯英文版本":                     "clean,en",
		"让AI选用音乐直接添加进去音乐":                     "music",
		"分离音频，画面缩放106，不要导出":                   "detach_audio,patch",
		"分离音频画面缩放106":                         "detach_audio,patch",
		"先预览，缩放106，不要写入":                      "patch",
		"帮我加上字幕，不要标点符号":                       "clean,transcribe",
		"字幕没有变电符号":                            "clean",
		"字幕去除所有标点符号":                          "clean",
		"字幕没有标点符号 纯中文或者英文版本":                  "clean,ask",
		"字幕需要没有标点符号 纯中文或者英文版本":                "clean,ask",
		"字幕不要有标点，纯中文":                         "clean,zh",
		"字幕去标点，保留纯英文":                         "clean,en",
		"帮我智能分割镜头，分离音频，":                      "scenes,detach_audio",
		"帮我把所选内容智能分割":                         "scenes",
		"帮我分离音频，画面缩放设置为106":                   "detach_audio,patch",
		"帮我调用本地音乐音效库给视频加上背景音乐和音效":             "music,sfx",
		"帮我添加本机音乐音效":                          "music,sfx",
		"为我增加 5 条音效 从本地音效库中":                  "sfx",
		"请从本地库添加一首悬疑的背景音乐":                    "music",
		"AI帮我选择本地音乐直接添加进去":                    "music",
		"帮我加上字幕":                              "transcribe",
		"帮我把选中的视频缩放到106%":                     "patch",
		"画布改成9:16，帧率30，背景填充模糊50%":             "set_project,set_project,patch",
		"画面水平翻转，位置X 10，位置Y -10，旋转90度，不透明度80%": "patch,patch,patch,patch,patch",
		"字幕全部居中，字幕加粗，字幕改成金字，字幕字号42，字间距5，行间距1.2": "patch,patch,patch,patch,patch,patch",
		"字幕用微软雅黑，字幕颜色改成黄色，字幕描边黑色":               "patch,patch,patch",
		"选中字幕改为“这是字幕，保留大小写 ABC”":                "setText",
		"把字幕里的“你好”替换成“再见”":                      "replaceText",
		"添加文字“开场”": "add_text",
		"音量-6dB，音频淡入0.2秒，淡出0.4秒，降噪，人声增强，变声机器人":       "patch,patch,patch,patch,patch,patch",
		"自动调色，柔肤38，曝光+15，对比度10，饱和度-10，锐化20，暗角8":      "grade,patch,patch,patch,patch,patch,patch",
		"速度1.2倍，添加马赛克特效强度30%，胶片滤镜70%":                "speed,add_effect,patch",
		"曲线变速英雄时刻，添加圆形蒙版，羽化25，入场动画渐显0.3秒，出场动画渐隐0.2秒": "ramp,patch,patch,patch,patch",
		"开头缩放关键帧100，结尾缩放关键帧125缓出":                    "add_keyframe,add_keyframe",
		"添加叠化转场0.4秒，左右各裁5，混合模式正片叠底":                  "transition,patch,patch",
		"检查本地音效库": "library",
	}
	for raw, want := range tests {
		t.Run(raw, func(t *testing.T) {
			s := parseStudio(raw)
			if s == nil || s.problem != "" {
				t.Fatalf("unhandled: %+v", s)
			}
			var got []string
			if s.clean {
				got = append(got, "clean")
			}
			if s.language != "" {
				got = append(got, s.language)
			}
			for _, a := range s.edits {
				got = append(got, a.kind)
			}
			for _, v := range s.audio {
				got = append(got, v.kind)
			}
			if strings.Join(got, ",") != want {
				t.Fatalf("got %v want %s", got, want)
			}
		})
	}
	for _, raw := range []string{"别分离音频", "不要分离音频", "可以分离音频吗？", "如何缩放106？", "不要去掉字幕标点", "不要加音乐和音效", "字幕保留标点", "缩放106，别动音频", "先不加背景音乐", "我想问问如何绑定音效库", "请不要调整缩放", "放大，取消", "音量不要改", "删除字幕标点后再随便剪一下", "给我朗读字幕"} {
		if s := parseStudio(raw); s != nil && s.problem == "" {
			t.Errorf("unsafe match: %s -> %+v", raw, s)
		}
	}
}

func studioGateway(t *testing.T, e *Engine) *atomic.Bool {
	return studioGatewayWith(t, e, nil)
}

func studioGatewayWith(t *testing.T, e *Engine, post http.HandlerFunc) *atomic.Bool {
	t.Helper()
	var allowed atomic.Bool
	allowed.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer stub-studio" || r.URL.Path != "/api/v1/cut/dialog" {
			t.Error("unexpected request")
			w.WriteHeader(403)
			return
		}
		if r.Method != http.MethodGet {
			if post != nil && r.Method == http.MethodPost && allowed.Load() {
				post(w, r)
				return
			}
			t.Error("local edit sent to inference")
			w.WriteHeader(429)
			return
		}
		if !allowed.Load() {
			io.WriteString(w, `{"ready":false}`)
			return
		}
		io.WriteString(w, `{"ready":true,"model":"fixture"}`)
	}))
	t.Cleanup(srv.Close)
	raw, _ := json.Marshal(map[string]any{"mode": "remote", "url": srv.URL, "token": "stub-studio", "user": map[string]string{"username": "studio"}})
	if err := os.WriteFile(e.AI.toolboxSessionPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return &allowed
}
func studioTurn(t *testing.T, e *Engine, p *Project, text string, ids ...string) *ChatMsg {
	t.Helper()
	if _, err := e.SendDialog(p.ID, p.Rev, text, ChatContext{Selection: ids}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(25 * time.Second); time.Now().Before(deadline); {
		st, _ := e.GetChat(p.ID)
		if st != nil && !st.Busy && len(st.Messages) > 0 {
			got := st.Messages[len(st.Messages)-1]
			if !got.Local {
				t.Fatalf("not local: %+v", got)
			}
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
	return nil
}
func studioApply(t *testing.T, e *Engine, p *Project, msg *ChatMsg) *Project {
	t.Helper()
	if msg.Error != "" || msg.PlanID == "" {
		t.Fatalf("no plan: %+v", msg)
	}
	plan, err := e.GetPlan(msg.PlanID)
	if err != nil || !plan.Manual || !plan.NeedsApproval || plan.Status != "pending" {
		t.Fatal("preview required", err)
	}
	if current, _ := e.GetProject(p.ID); !bytes.Equal(snapshot(current), snapshot(p)) {
		t.Fatal("preview mutated project")
	}
	if err := e.approvePlan(plan.ID, 4, 5, true); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	after, err := e.GetProject(p.ID)
	if err != nil || after.Rev <= p.Rev {
		t.Fatal("revision not advanced", err)
	}
	return after
}
func studioUndo(t *testing.T, e *Engine, p *Project, msg *ChatMsg) {
	t.Helper()
	if err := e.UndoPlan(msg.PlanID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.GetProject(p.ID)
	if timelineHash(p) != timelineHash(after) {
		t.Error("undo did not restore original timeline")
	}
}
func TestDialogStudioFilmDuration(t *testing.T) {
	p := &Project{Tracks: []*Track{
		{Main: true, Clips: []*Clip{
			{ID: "a", DurationUs: 4_700_000, Speed: 1.5},
			{ID: "b", StartUs: 20_000_000, DurationUs: 6_300_000},
			{ID: "c", StartUs: 35_000_000, DurationUs: 4_500_000},
		}},
		{Clips: []*Clip{{ID: "bgm", DurationUs: 60_000_000}}},
	}}
	for _, tc := range []struct {
		selected []string
		want     int64
	}{
		{nil, 15_500_000}, {[]string{"c", "a"}, 9_200_000},
		{[]string{"c", "a", "c"}, 9_200_000}, {[]string{"a"}, 4_700_000},
		{[]string{"bgm"}, 0}, {[]string{"removed"}, 0},
	} {
		if got := filmInputDuration(p, cutjob.DialogTurn{Selected: tc.selected}); got != tc.want {
			t.Fatalf("%v got %d, want %d", tc.selected, got, tc.want)
		}
	}
}

func TestDialogStudioFilmQuote(t *testing.T) {
	p := &Project{Tracks: []*Track{{Main: true, Clips: []*Clip{{ID: "a", DurationUs: 5_000_000}, {ID: "b", DurationUs: 7_000_000}}}}}
	s := parseDialogSkill("电商一键成片")
	s.fees = &cutjob.DialogFees{Commerce: cutjob.DialogFee{PointsPerMinute: 20}}
	turn := cutjob.DialogTurn{Selected: []string{"b"}}
	q := &filmQuote{Skill: "commerce", DurationUs: 7_000_000, PointsPerMinute: 20}
	if err := s.checkFilmQuote(q, p, turn); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*filmQuote{nil, {Skill: "comic", DurationUs: q.DurationUs, PointsPerMinute: 20}, {Skill: q.Skill, DurationUs: 5_000_000, PointsPerMinute: 20}, {Skill: q.Skill, DurationUs: q.DurationUs, PointsPerMinute: 21}} {
		if err := s.checkFilmQuote(bad, p, turn); err == nil {
			t.Error("stale or missing quote accepted")
		}
	}
	s.fees = nil
	if err := s.checkFilmQuote(q, p, turn); err == nil {
		t.Error("cleared rate accepted stale quote")
	}
}

func TestDialogStudioSelectedAudioScale(t *testing.T) {
	e, p := twoDialogClips(t)
	allow := studioGateway(t, e)
	clip := p.MainTrack().Clips[1].ID
	request := "帮我分离音频，画面缩放设置为106"
	allow.Store(false)
	if msg := studioTurn(t, e, p, request, clip); msg.Error == "" || msg.PlanID != "" {
		t.Fatal("denied account got plan")
	}
	allow.Store(true)
	msg := studioTurn(t, e, p, request, clip)
	allow.Store(false)
	if err := e.ApprovePlan(msg.PlanID, 1, 1); err == nil {
		t.Fatal("permission not rechecked")
	}
	allow.Store(true)
	after := studioApply(t, e, p, msg)
	want := after.MainTrack().Clips[1]
	if want.Transform.Scale != 1.06 || want.Volume != 0 || after.MainTrack().Clips[0].Volume != 1 || after.MainTrack().Clips[0].Transform.Scale != 1 {
		t.Fatalf("bad selection %+v", want)
	}
	voices := dialogueTracks(after)
	if len(voices) != 1 || len(voices[0].Clips) != 1 || voices[0].Clips[0].StartUs != want.StartUs {
		t.Fatal("lost original sound")
	}
	studioUndo(t, e, p, msg)
}
func TestDialogStudioFortySubtitles(t *testing.T) {
	e, p := twoDialogClips(t)
	studioGateway(t, e)
	var ops []Op
	for _, name := range []string{"English · 上", "中文 · 下"} {
		ops = append(ops, op("add_track", map[string]any{"kind": "text", "name": name}))
	}
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "tracks", ops)
	if err != nil {
		t.Fatal(err)
	}
	ops = nil
	for j, tr := range res {
		for i := 0; i < 20; i++ {
			text := []string{"I’m here...Wait!\nHi, Bob.", "好，我来了！\n你好。"}[j]
			ops = append(ops, op("add_text", map[string]any{"trackId": tr.TrackID, "text": text, "startUs": int64(i) * 500000, "durationUs": 450000}))
		}
	}
	p, clips, err := e.Do(p.ID, Actor{Kind: "ui"}, "subtitles", ops)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range clips {
		ids = append(ids, r.ClipIDs[0])
	}
	q := studioTurn(t, e, p, "字幕需要没有标点符号 纯中文或者英文版本", ids...)
	if q.PlanID != "" || len(q.Choices) != 3 {
		t.Fatalf("must clarify: %+v", q)
	}
	msg := studioTurn(t, e, p, "纯英文")
	after := studioApply(t, e, p, msg)
	for i, tr := range res {
		track := after.FindTrack(tr.TrackID)
		if len(track.Clips) != 20 || track.Hidden != (i == 1) {
			t.Fatal("wrong language or track deleted")
		}
		for n, c := range track.Clips {
			_, _, orig := p.FindClip(c.ID)
			if orig == nil || orig.StartUs != c.StartUs || orig.DurationUs != c.DurationUs || i == 1 && orig.Text != c.Text {
				t.Fatal("timing/hidden text changed")
			}
			if i == 0 && c.Text != "Im here Wait\nHi Bob" {
				t.Fatalf("line %d: %q", n, c.Text)
			}
		}
	}
	studioUndo(t, e, p, msg)
	p, _ = e.GetProject(p.ID)
	msg = studioTurn(t, e, p, "字幕没有变电符号", ids...)
	after = studioApply(t, e, p, msg)
	for _, id := range ids {
		_, _, c := after.FindClip(id)
		if c == nil || strings.IndexFunc(c.Text, unicode.IsPunct) >= 0 {
			t.Fatal("punctuation left")
		}
	}
	studioUndo(t, e, p, msg)
}
func TestDialogStudioControlsAreReplayable(t *testing.T) {
	e, p := twoDialogClips(t)
	p.MainTrack().Free = true
	cases := []string{"画面缩放106，水平翻转，位置X10，曝光15，音量-6db，人声增强，降噪", "画布9:16，帧率30，调色提亮，胶片滤镜60%，变速1.25倍", "添加马赛克特效30%，添加圆形蒙版，羽化15，入场动画渐显0.2秒，出场动画渐隐0.2秒", "开头缩放关键帧100，结尾缩放关键帧125缓出", "左右各裁5，混合模式正片叠底，叠化转场0.3秒", "曲线变速英雄时刻"}
	for _, raw := range cases {
		s := parseStudio(raw)
		if s == nil || s.problem != "" {
			t.Fatalf("not recognized: %s", raw)
		}
		turn := cutjob.DialogTurn{Instruction: raw, Selected: []string{p.MainTrack().Clips[1].ID}}
		steps, note, _, err := e.planStudio(context.Background(), soundSession{}, p, turn, s, nil, &ChatMsg{}, dialogPass)
		if err != nil || len(steps) == 0 {
			t.Errorf("%s: %v (%s)", raw, err, note)
			continue
		}
		work := cloneProject(p)
		if _, err := dryRun(work, steps); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
func TestDialogStudioMusicAndEffects(t *testing.T) {
	e, p, _, root := audioFixture03(t, 2)
	studioGateway(t, e)
	msg := studioTurn(t, e, p, "画面缩放106，帮我调用本地音乐音效库给视频加上背景音乐和音效", p.MainTrack().Clips[0].ID)
	plan, _ := e.GetPlan(msg.PlanID)
	b, _ := json.Marshal([]any{msg, plan})
	if bytes.Contains(b, []byte(filepath.Base(root))) {
		t.Fatal("folder leaked to chat")
	}
	after := studioApply(t, e, p, msg)
	seen := map[string]int64{}
	for _, tr := range after.Tracks {
		if tr.AudioRole == "music" || tr.AudioRole == "sfx" {
			for _, c := range tr.Clips {
				if c.EndUs() > p.DurationUs() {
					t.Fatal("audio exceeds selection")
				}
				m := after.FindMedia(c.MediaID)
				if m == nil || !strings.HasPrefix(m.Path, e.ProjectDir(p.ID)) || m.Source != "library" {
					t.Fatal("not from approved library")
				}
				if _, err := os.Stat(m.Path); err != nil {
					t.Fatal(err)
				}
				seen[tr.AudioRole] += c.DurationUs
			}
		}
	}
	if after.MainTrack().Clips[0].Transform.Scale != 1.06 || seen["music"] != p.DurationUs() || seen["sfx"] == 0 {
		t.Errorf("combined audio incomplete: %+v", seen)
	}
	studioUndo(t, e, p, msg)
}
func TestDialogStudioSeparateLibrary(t *testing.T) {
	e := testEngine(t)
	m := e.Music
	root := t.TempDir()
	fx := filepath.Join(root, "short")
	if err := os.Mkdir(fx, 0700); err != nil {
		t.Fatal(err)
	}
	for i, d := range []string{root, fx} {
		if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("music%d.wav", i)), testWAV(.4), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.bindPersonal(root, true); err != nil {
		t.Fatal(err)
	}
	b, err := m.bindFolder(fx, true, true)
	if err != nil || b.Count != 2 || b.Music != 1 || b.SFX != 1 {
		t.Fatal(b, err)
	}
	fresh := newMusicLib(e)
	fresh.loadPersonal()
	if !reflect.DeepEqual(fresh.personal.binding, b) {
		t.Fatal("lost binding on restart")
	}
	if _, err := m.bindFolder("", true, true); err != nil {
		t.Fatal(err)
	}
	if m.personal.binding.Music != 2 || m.personal.binding.SFX != 0 {
		t.Fatal("separate clear failed")
	}
}

func TestDialogStudioGuide(t *testing.T) {
	data, err := os.ReadFile("../../../../apps/huahua-cut-ui/src/editor/DialogGuide.tsx")
	if os.IsNotExist(err) {
		t.Skip("standalone engine source")
	}
	if err != nil {
		t.Fatal(err)
	}
	items := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), `["`) {
			continue
		}
		matches := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(line, -1)
		for i, m := range matches {
			if i == 0 {
				continue
			}
			items++
			if cmd := parseStudio(m[1]); cmd == nil || cmd.problem != "" {
				t.Errorf("guide example unrecognized %q", m[1])
			}
		}
	}
	if items < 45 {
		t.Errorf("expected a usable catalog, got %d examples", items)
	}
}

func TestDialogStudioBoundedVotes(t *testing.T) {
	pool := []studioCandidate{{"M1", "music", "local_123", "紧张", 20 * Second}, {"S1", "sfx", "local_456", "风声", Second}, {"M2", "music", "local_789", "未分类", 8 * Second}}
	if v := studioVotes(pool, "**M1、s1**。用 M1 铺底。"); v["music"] != "local_123" || v["sfx"] != "local_456" {
		t.Fatal(v)
	}
	for _, reply := range []string{"M1", "M1 M2 S1", "M1 S3", "M1 S1 M99", "不推荐M1和S1", "M01/S1", "M1，S1？", "M1 S1 or none", "S1，不能确定 M1"} {
		if v := studioVotes(pool, reply); v != nil {
			t.Errorf("ambiguous %q: %+v", reply, v)
		}
	}
	sample := "M1 + S1：M1 是唯一的背景音乐候选，可截取一段覆盖全片，但仅凭标签无法判断它是否贴合氛围；S1 可用于一处转场。"
	if v, review := studioRecommendation(pool, sample); !review || v["music"] != "local_123" || v["sfx"] != "local_456" {
		t.Fatal("clear recommendation should be available for audition", v, review)
	}
	if v, review := studioRecommendation(pool, "M1 + S1\n鼓点配合转场。"); review || len(v) != 2 {
		t.Fatal(v, review)
	}
	for _, reply := range []string{sample + " 不推荐M1", sample + " 也可以M2", sample + " 换S5", "M1：仅凭标签无法判断是否合适，S1", "M1 + S1：无法判断选谁", "S1+M1：没有合适的。", "M1+S1：无法确认是否合拍？"} {
		if v, review := studioRecommendation(pool, reply); v != nil || review {
			t.Fatalf("unexpected suggestion for %q: %v", reply, v)
		}
	}
	q := studioQuestionForSound(pool, "紧张", 8*Second, 4)
	wire, _ := json.Marshal(q)
	if !q.Valid() || len(q.Clips) != 1 || bytes.Contains(wire, []byte("local_")) {
		t.Fatal(string(wire))
	}
	if studioTag(dialogSource{terms: "本机私人目录/风声/alice.wav"}) != "风声" {
		t.Fatal("non-vocabulary data in label")
	}
}

func TestDialogStudioFailedRecommendationRequiresPreview(t *testing.T) {
	e, p, _, root := audioFixture03(t, 2)
	e.UpdateSettings(Settings{DialogAutoApply: true})
	var posts atomic.Int32
	studioGatewayWith(t, e, func(w http.ResponseWriter, r *http.Request) {
		wire, _ := io.ReadAll(r.Body)
		for _, term := range []string{p.ID, p.MainTrack().Clips[0].ID, filepath.Base(root), "声音1", "旧字幕", "local_", "音效库", "原指令"} {
			if bytes.Contains(wire, []byte(term)) {
				t.Error("unexpected data in recommendation request", term)
			}
		}
		var q cutjob.DialogTurn
		if json.Unmarshal(wire, &q) != nil || !q.Valid() || len(q.Clips) != 1 || r.Header.Get("Accept") != "text/event-stream" || !strings.Contains(q.Instruction, "S2") {
			t.Error("invalid recommendation envelope")
		}
		n := posts.Add(1)
		if n == 1 {
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"seq\":1,\"type\":\"start\"}\n\ndata: {\"seq\":2,\"type\":\"delta\",\"delta\":\"S1、S2\"}\n\n")
		if n == 3 {
			fmt.Fprint(w, "data: {\"seq\":3,\"type\":\"done\",\"result\":{\"reply\":\"S1、S2\"}}\n\n")
		}
	})
	for _, why := range []string{"限流", "中断", "选配"} {
		msg := studioTurn(t, e, p, "让AI从本地音效库选一条音效", p.MainTrack().Clips[0].ID)
		plan, err := e.GetPlan(msg.PlanID)
		if err != nil || plan.DialogDirect || !plan.NeedsApproval || plan.Status != "pending" || !strings.Contains(plan.Notice, "本机备选") || !strings.Contains(plan.Notice, why) {
			t.Fatalf("%s: %v %+v %+v", why, err, msg, plan)
		}
		if got, _ := e.GetProject(p.ID); got.Rev != p.Rev {
			t.Fatal("wrote fallback without confirmation")
		}
		if err := e.DiscardPlan(plan.ID); err != nil {
			t.Fatal(err)
		}
	}
	if posts.Load() != 3 {
		t.Fatal(posts.Load())
	}
}

func TestDialogStudioRecommendationCaveatRequiresAudition(t *testing.T) {
	e, p, _, _ := audioFixture03(t, 2)
	e.UpdateSettings(Settings{DialogAutoApply: true})
	studioGatewayWith(t, e, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		const reply = "S2：仅凭标签无法判断是否合拍。"
		fmt.Fprintf(w, "data: {\"seq\":1,\"type\":\"start\"}\n\ndata: {\"seq\":2,\"type\":\"delta\",\"delta\":%q}\n\ndata: {\"seq\":3,\"type\":\"done\",\"result\":{\"reply\":%q}}\n\n", reply, reply)
	})
	msg := studioTurn(t, e, p, "让AI从本地音效库选一条音效", p.MainTrack().Clips[0].ID)
	plan, err := e.GetPlan(msg.PlanID)
	if err != nil || plan.DialogDirect || !plan.NeedsApproval || plan.Status != "pending" || !strings.Contains(plan.Notice, "模型建议 S2") || !strings.Contains(plan.Notice, "试听后手动确认") {
		t.Fatalf("audition: %v %+v %+v", err, msg, plan)
	}
	if got, _ := e.GetProject(p.ID); got.Rev != p.Rev {
		t.Fatal("applied without approval")
	}
}
func TestDialogStudioDisjointSpans(t *testing.T) {
	e, p := twoDialogClips(t)
	_ = e
	a, b := p.MainTrack().Clips[0], p.MainTrack().Clips[1]
	a.DurationUs = 20 * Second
	b.StartUs = 30 * Second
	b.DurationUs = Second
	slots, err := dialogSlots(p, 2, 0, 0, []string{a.ID, b.ID})
	if err != nil || len(slots) != 2 || slots[0].end != a.EndUs() || slots[1].start != b.StartUs || slots[1].end != b.EndUs() {
		t.Fatalf("%+v %v", slots, err)
	}
}

func TestDialogStudioEffectBars(t *testing.T) {
	e, p := twoDialogClips(t)
	studioGateway(t, e)
	id := p.MainTrack().Clips[0].ID
	p = studioApply(t, e, p, studioTurn(t, e, p, "添加马赛克特效30%，添加光晕特效", id))
	fx := p.MainTrack().Clips[0].FX
	if len(fx) != 2 {
		t.Fatal("expected two attached effects")
	}
	pick := fx[1].ID
	for _, ids := range [][]string{{pick}, {pick, id}} {
		msg := studioTurn(t, e, p, "删除", ids...)
		if msg.PlanID != "" || !strings.Contains(msg.Text, "特效条") {
			t.Fatalf("unsafe effect selection %+v", msg)
		}
	}
	p = studioApply(t, e, p, studioTurn(t, e, p, "特效强度42%", pick))
	v := p.MainTrack().Clips[0]
	if len(v.FX) != 2 || fxLevel(v.FX[1]) != .42 || fxLevel(v.FX[0]) != .30 {
		t.Fatal("wrong effect changed")
	}
	msg := studioTurn(t, e, p, "删除选中的特效", pick)
	next := studioApply(t, e, p, msg)
	v = next.MainTrack().Clips[0]
	if len(next.MainTrack().Clips) != 2 || len(v.FX) != 1 || v.FX[0].ID != fx[0].ID || v.ID != id {
		t.Fatal("deleted host or another effect")
	}
	studioUndo(t, e, p, msg)
}

func TestDialogStudioBatchCorrections(t *testing.T) {
	e, p := twoDialogClips(t)
	studioGateway(t, e)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "字幕", []Op{mustOp("set_captions", map[string]any{"cues": []CaptionCue{
		{StartUs: 0, DurationUs: Second, Text: "所有字幕，第一词"},
		{StartUs: Second, DurationUs: Second, Text: "所有字幕，第一词"},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	var tr *Track
	for _, v := range p.Tracks {
		if v.Kind == TrackText && len(v.Clips) == 2 {
			tr = v
		}
	}
	if tr == nil {
		t.Fatal("no caption fixture")
	}
	id := tr.Clips[0].ID
	request := "把字幕里的“所有字幕，第一词”替换成“全片，原词”。\n再把“原词”改成“新词×2，90％”"
	if cmd := parseStudio(request); cmd == nil || cmd.all || len(cmd.edits) != 2 {
		t.Fatalf("scope inside quote was parsed %+v", cmd)
	}
	msg := studioTurn(t, e, p, request, id)
	after := studioApply(t, e, p, msg)
	group, _, c := after.FindClip(id)
	if c.Text != "全片，新词×2，90％" || group.Clips[1].Text != "所有字幕，第一词" {
		t.Fatal("unexpected selection or punctuation change", c.Text)
	}
	studioUndo(t, e, p, msg)
	now, _ := e.GetProject(p.ID)
	invalid := studioTurn(t, e, now, request+"\n把“没有找到”替换成“别改”", id)
	if invalid.PlanID != "" {
		t.Fatal("partial correction plan published")
	}
}
