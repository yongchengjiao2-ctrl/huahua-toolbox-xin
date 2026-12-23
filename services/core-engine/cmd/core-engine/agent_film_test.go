package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// addSound 给「自动切点」（测试里开放全部工具）配上模拟的音效模型，并改成按素材每分钟 2 积分。
func (rig *agentRig) addSound() {
	rig.t.Helper()
	put := func(p string, b object) object {
		rig.t.Helper()
		return rig.config("PUT", "/api/v1/cut/admin"+p, b, 200)
	}
	put("/channels", object{"id": "sounds", "name": "火山方舟", "directory": "manual", "baseUrl": "https://ark.cn-beijing.volces.com/api/v3", "credential": "fixture-secret", "models": []object{
		{"id": "doubao-seed-audio", "kind": "audio", "protocol": "sfx", "mode": "text", "capability": "sfx", "basePrice": 1, "multiplier": 1}}})
	sound := put("/model-binding", object{"featureId": "cut.sfx.text", "channelId": "sounds", "modelId": "doubao-seed-audio"})["target"]
	v := rig.config("GET", "/api/v1/cut/admin/edit-skills", nil, 200)
	put("/edit-skills?draft=1", object{"rev": v["rev"], "skill": object{"skillId": "sound-lines", "featureId": "cut.sfx.text", "layer": "plan", "enabled": true, "selected": false, "category": "自由", "name": "生成音效", "prompt": "干净的音效"}})
	for _, x := range rig.config("GET", "/api/v1/cut/admin/workflows?featureId=cut.agent", nil, 200)["items"].([]any) {
		flow := x.(object)
		if flow["planId"] != skillAll {
			continue
		}
		steps := append([]any{object{"id": "sound", "featureId": "cut.sfx.text", "skillId": "sound-lines", "primary": sound, "onFailure": "stop"}}, flow["steps"].([]any)...)
		put("/workflows", object{"featureId": "cut.agent", "planId": skillAll, "revision": flow["revision"], "steps": steps})
	}
	rig.price(skillAll, perMinute("input"))
}

// 音效在规划时生成，确认前能试听；总长不超过报价时长；没配模型或失败时任务继续。
func TestAgentMakesSound(t *testing.T) {
	rig := newAgentRig(t)
	start := rig.balance()

	t.Run("没有音效模型", func(t *testing.T) {
		rig.model.reset(func(r modelRequest) modelReply {
			switch r.Turn {
			case 1:
				return modelReply{Calls: []modelCall{{"make_sound", object{"text": "推门声", "duration": 2}}, {"add_title", object{"text": "标题"}}}}
			case 2:
				if s := fmt.Sprint(r.last()[0]); !strings.Contains(s, "没有配置生成音效的模型") || !strings.Contains(s, "缺的音效") {
					t.Error(s)
				}
			}
			return submit()
		})
		run := rig.begin(skillAll, "加音效")
		got := rig.wait(run.ID, "waiting")
		rig.api("POST", "/api/cut/plans/"+got.PlanID+"/discard", nil, 200)
		rig.billing(run.ID, "returned")
	})

	rig.addSound()
	t.Run("生成、试听、放置", func(t *testing.T) {
		before := rig.shape()
		rig.model.reset(func(r modelRequest) modelReply {
			switch r.Turn {
			case 1:
				return modelReply{Calls: []modelCall{{"make_sound", object{"text": "推门声", "duration": 2}}, {"make_sound", object{"text": "这个会失败", "duration": 1}}}}
			case 2:
				last := r.last()
				if last[0]["ok"] != true || last[1]["ok"] != false {
					t.Error(last)
				}
				return modelReply{Calls: []modelCall{{"place_sound", object{"mediaId": last[0]["mediaId"], "at": 1.5}}}}
			}
			return modelReply{Calls: []modelCall{{"submit_plan", object{"title": "配音效", "summary": "加了推门声，用了 " + rig.media[0], "notes": []object{{"title": "第 1 场", "text": "用 " + rig.media[0] + "，弃掉 " + rig.media[1] + "：虚焦"}, {"title": "缺的音效", "text": "脚步声"}}}}}}
		})
		run := rig.begin(skillAll, "加音效")
		got := rig.wait(run.ID, "waiting")
		plan, err := rig.engine.GetPlan(got.PlanID)
		if err != nil || len(plan.Notes) != 2 || plan.Notes[0].Text != "用 口播，弃掉 海边：虚焦" || strings.Contains(plan.Summary, rig.media[0]) {
			t.Fatalf("%+v %v", plan, err)
		}
		n := slices.IndexFunc(plan.Steps, func(s *cut.PlanStep) bool { return s.Op.Type == "add_media" })
		if wav := rig.api("GET", fmt.Sprintf("/api/cut/plans/%s/sounds/%d", plan.ID, n), nil, 200); cutjob.WAVDuration(wav) != 2000000 {
			t.Fatal("试听")
		}
		rig.api("GET", fmt.Sprintf("/api/cut/plans/%s/sounds/%d", plan.ID, n+1), nil, 404)
		if rig.shape() != before {
			t.Fatal("确认前时间线变了")
		}
		rig.api("POST", "/api/cut/plans/"+plan.ID+"/approve", object{"still": true}, 200)
		rig.wait(run.ID, "done")
		rig.billing(run.ID, "charged")
		found := false
		for _, tr := range rig.draft().Tracks {
			found = found || tr.AudioRole == "sfx" && len(tr.Clips) == 1 && tr.Clips[0].StartUs == 1500000 && tr.Clips[0].DurationUs == 2000000
		}
		if start-rig.balance() != 2000000 || !found {
			t.Fatal("没有放到音效轨，或扣费不对", start-rig.balance())
		}
		rig.api("POST", "/api/cut/plans/"+plan.ID+"/undo", nil, 200)
		if rig.shape() != before {
			t.Fatal("撤销整组")
		}
	})

	t.Run("总长不超过报价", func(t *testing.T) {
		rig.model.reset(func(modelRequest) modelReply { return modelReply{Text: "半句，", Cut: true} })
		cut.SetAgentRetry(20 * time.Millisecond)
		run := rig.begin(skillAll, "加音效")
		rig.wait(run.ID, "interrupted")
		send := func(who, text string, us int64, want int) string {
			t.Helper()
			raw, _ := json.Marshal(cutjob.AgentSound{Task: run.ID, Text: text, Duration: us})
			r, _ := http.NewRequest("POST", rig.cloud.URL+"/api/v1/cut/agent-sound", bytes.NewReader(raw))
			r.Header.Set("Authorization", "Bearer "+who)
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			if res.StatusCode != want {
				t.Fatalf("got %d want %d %.200s", res.StatusCode, want, b)
			}
			return string(b)
		}
		// 素材 6 + 4 秒，报价时长就是 10 秒
		send(rig.other, "雨声", 6000000, 409)
		send(rig.member, "雨声", 0, 400)
		send(rig.member, "雨声", 6000000, 200)
		send(rig.member, "雨声", 6000000, 200) // 同一个只生成一次
		if n := len(rig.attempts(run.ID)); n == 0 {
			t.Fatal(n)
		}
		calls := len(rig.attempts(run.ID))
		if out := send(rig.member, "雷声", 5000000, 409); !strings.Contains(out, "agent_sound_limit") || len(rig.attempts(run.ID)) != calls {
			t.Fatal("超出后仍然调用了上游", out)
		}
		send(rig.member, "雷声", 4000000, 200)
		rig.api("POST", "/api/cut/agent/runs/"+run.ID+"/stop", nil, 200)
		rig.billing(run.ID, "returned")
		send(rig.member, "风声", 500000, 409)
	})
}

// 几十条素材也能跑完：看图分批，模型说内容太长时自动收缩，前面排好的不丢。
func TestAgentFilmManyTakes(t *testing.T) {
	rig := newAgentRig(t)
	cut.SetAgentRetry(20 * time.Millisecond)
	dir := t.TempDir()
	const n = 40
	src, err := os.ReadFile(rig.draft().Media[1].Path)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := range n {
		path := filepath.Join(dir, fmt.Sprintf("第%d场_第%d条.mp4", i/2+1, i%2+1))
		if err := os.WriteFile(path, src, 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	p, err := rig.engine.CreateProject("长片", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	// 剧本超出一次请求能带的长度，要靠读剧本的工具分段读完
	script := strings.Repeat("第一场 内 夜 客厅。她推门进来，说了一句很长的台词。\n", 1500) + "结尾暗号：蓝色的伞"
	raw, _ := json.Marshal(object{"script": script})
	if _, _, err := rig.engine.Do(p.ID, cut.Actor{Kind: "ui"}, "剧本", []cut.Op{{Type: "set_project", Args: raw}}); err != nil {
		t.Fatal(err)
	}
	_, media, _, err := rig.engine.ImportPaths(context.Background(), p.ID, cut.Actor{Kind: "ui"}, paths)
	if err != nil || len(media) != n {
		t.Fatal(len(media), err)
	}
	rig.project = p.ID
	before := rig.shape()
	read, looked, long, step := 0, 0, 0, "read"
	var clips []string
	rig.model.reset(func(r modelRequest) modelReply {
		if r.images() > 9 {
			t.Errorf("一次带了 %d 张图", r.images())
		}
		if looked == 24 && long < 2 { // 中途说放不下，剪辑端要自己收缩再发
			long++
			return modelReply{Status: 400, Body: `{"error":{"message":"maximum context length exceeded"}}`}
		}
		switch step {
		case "read":
			if last := r.last(); len(last) > 0 {
				if strings.Contains(fmt.Sprint(last[0]["text"]), "蓝色的伞") {
					step = "takes"
					return modelReply{Calls: []modelCall{{"review_takes", object{}}}}
				}
				read = int(last[0]["next"].(float64))
			}
			return modelReply{Calls: []modelCall{{"read_script", object{"from": read}}}}
		case "takes":
			if got := len(r.last()[0]["takes"].([]any)); got != n {
				t.Errorf("只检查了 %d 条", got)
			}
			step = "look"
			fallthrough
		case "look":
			var calls []modelCall
			for ; looked < n && len(calls) < 8; looked++ {
				calls = append(calls, modelCall{"look_at_media", object{"mediaId": media[looked].ID, "frames": 2}}, modelCall{"note_media", object{"mediaId": media[looked].ID, "text": "清楚"}})
			}
			if len(calls) > 0 {
				return modelReply{Calls: calls}
			}
			step = "cues"
			for i := 0; i < n; i += 2 {
				calls = append(calls, modelCall{"add_clip", object{"mediaId": media[i].ID, "duration": 3}})
			}
			return modelReply{Calls: calls}
		case "cues":
			for _, v := range r.last() {
				clips = append(clips, id0(v, 0))
			}
			var cues []object
			for i := range clips {
				cues = append(cues, object{"start": float64(i)*3 + .2, "end": float64(i)*3 + 2.8, "en": "This is a line that goes on for quite a while, isn't it?", "zh": "这是一句挺长的台词，对不对？"})
			}
			step = "submit"
			return modelReply{Calls: []modelCall{{"set_bilingual_captions", object{"cues": cues}}, {"compose_score", object{}}}}
		}
		for _, v := range r.last() {
			if v["ok"] != true {
				t.Error(v)
			}
		}
		return submit()
	})
	run := rig.begin(skillAll, "按剧本剪成片")
	got := rig.waitFor(run.ID, "waiting", 3*time.Minute) // 几十轮，机器忙时要等很久
	plan, err := rig.engine.GetPlan(got.PlanID)
	if err != nil || !plan.OfferExport || looked != n || long != 2 || len(clips) != n/2 {
		t.Fatal(err, looked, long, len(clips))
	}
	rig.api("POST", "/api/cut/plans/"+plan.ID+"/approve", object{"still": true}, 200)
	rig.waitFor(run.ID, "done", 3*time.Minute)
	rig.billing(run.ID, "charged")
	p = rig.draft()
	if p.DurationUs() != n/2*3000000 || p.Tracks[0].Name != "English" || len(p.Tracks[0].Clips) != len(p.Tracks[1].Clips) || len(p.Tracks[0].Clips) < n/2 {
		t.Fatal(p.DurationUs(), len(p.Tracks[0].Clips))
	}
	rig.api("POST", "/api/cut/plans/"+plan.ID+"/undo", nil, 200)
	if rig.shape() != before {
		t.Fatal("撤销整组")
	}
}
