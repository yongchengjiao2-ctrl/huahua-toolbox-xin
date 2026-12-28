package cutgw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// 单独识别字幕：上游分段 → 网关结果 → 剪辑端逐句字幕，走真实的 HTTP 应用接口。
func TestASRSegmentsReachTimeline(t *testing.T) {
	gw := newEnv(t)
	reply := `{"text":"三年了。我回来了","segments":[{"id":0,"start":1.0,"end":2.0,"text":" 三年了。"},{"start":3,"end":3,"text":"坏段"},{"start":4.5,"end":9.5,"text":"我回来了"}]}`
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, reply) }))
	defer up.Close()
	gw.gw.client = up.Client()
	route, err := gw.gw.store.Upsert(Route{ID: "listen", Kind: KindTranscription, Capability: "asr", BaseURL: up.URL, Model: "m", Unit: UnitMinute, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: "cut.asr", Primary: FrozenTarget{Protocol: "transcriptions", Route: route}, Prompt: "内部提示词"}
	run := func(in cutjob.Input) (cutjob.Result, error) {
		return gw.gw.InvokeFrozen(context.Background(), "task", step, step.Primary, in, nil, &catalog.Attempt{})
	}

	var out cutjob.Output
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/task-result"):
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(r.URL.Path, "/task-applied"):
			_, _ = io.WriteString(w, `{"applied":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer cloud.Close()
	t.Setenv("HUAHUA_CUT_CLOUD_URL", cloud.URL)
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "fixture")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", t.TempDir())
	e, err := openCutEngine(t.TempDir(), "test", true)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := e.CreateProject("识别", "16:9")
	if _, err = e.AddMedia(p.ID, cut.Actor{Kind: "ui"}, []*cut.Media{{ID: "v", Name: "v", Path: filepath.Join(t.TempDir(), "v.mp4"), Kind: "video", DurationUs: 9 * cut.Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"mediaId": "v"})
	p, _, err = e.Do(p.ID, cut.Actor{Kind: "ui"}, "", []cut.Op{{Type: "add_clip", Args: args}})
	if err != nil {
		t.Fatal(err)
	}
	in := cutjob.Input{Project: p.ID, Rev: p.Rev, Audio: []byte("wav"), Clips: []cutjob.Clip{{ID: "c", MediaID: "v", Duration: 9 * cut.Second}}}
	res, err := run(in)
	if err != nil || res.Text != "三年了。我回来了" || len(res.Segments) != 2 || res.Segments[1].End != 9*cut.Second {
		t.Fatalf("%+v %v", res, err)
	}
	out = cutjob.Output{Task: "task", Project: p.ID, Rev: p.Rev, Result: res}
	body, _ := json.Marshal(map[string]string{"taskId": "task", "projectId": p.ID, "digest": cutjob.Hash(out)})
	w := httptest.NewRecorder()
	cut.NewServer(e, "", "").Handler().ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/task-apply", strings.NewReader(string(body))))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	now, _ := e.GetProject(p.ID)
	var got []string
	for _, tr := range now.Tracks {
		for _, c := range tr.Clips {
			if c.Kind == "caption" {
				b, _ := json.Marshal([]any{c.StartUs, c.EndUs(), c.Text})
				got = append(got, string(b))
			}
		}
	}
	if strings.Join(got, "") != `[1000000,2000000,"三年了。"][4500000,9000000,"我回来了"]` || e.HistoryInfo(p.ID)["undoLabel"] != "识别字幕" {
		t.Fatal(got, e.HistoryInfo(p.ID))
	}

	// 粗剪里的识别步骤保持原样：时间写在文字里，不带 segments
	rough := in
	rough.Sources = []cutjob.Source{{ID: "v", Kind: "video", Duration: 9 * cut.Second}}
	rough.Frames, rough.FrameRefs = [][]byte{{1}}, []cutjob.FrameRef{{MediaID: "v", End: cut.Second}}
	reply = `{"text":"三年了","segments":[{"start":1,"end":2,"text":"三年了"}]}`
	if res, err = run(rough); err != nil || res.Segments != nil || res.Text != `{"transcript":"三年了","segmentsSeconds":[{"start":1,"end":2,"text":"三年了"}]}` {
		t.Fatalf("粗剪行为变了 %+v %v", res, err)
	}
	// 上游没给分段：照旧只有文字；分段里带出提示词：拒绝
	reply = `{"text":"三年了"}`
	if res, err = run(in); err != nil || res.Text != "三年了" || res.Segments != nil {
		t.Fatalf("%+v %v", res, err)
	}
	reply = `{"text":"三年了","segments":[{"start":0,"end":1,"text":"内部提示词"}]}`
	if _, err = run(in); err == nil {
		t.Fatal("提示词不能写进字幕")
	}
}
