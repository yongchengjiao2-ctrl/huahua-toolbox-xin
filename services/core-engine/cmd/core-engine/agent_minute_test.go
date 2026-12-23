package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// price 改一个 Skill 的收费方式并发布给所有人。
func (rig *agentRig) price(skill string, p object) {
	rig.t.Helper()
	const path = "/api/v1/cut/admin/edit-skills"
	v := rig.config("GET", path, nil, 200)
	for _, x := range v["skills"].([]any) {
		if s := x.(object); s["id"] == skill {
			s["pricing"] = p
			rig.config("PUT", path+"?draft=1", object{"rev": v["rev"], "skill": s}, 200)
		}
	}
	for _, step := range []string{"preview", "pilot", "", "pass", "full"} {
		if step == "" {
			rig.pilot()
			continue
		}
		rig.act(step)
	}
	version, features := cut.ClientProfile()
	cfg := rig.config("GET", "/api/v1/cut/client-config?appId=cut&schema=1&version="+version+"&feature="+strings.Join(features, "&feature="), nil, 200)
	for _, x := range cfg["plans"].([]any) {
		rig.hash[x.(object)["planId"].(string)] = x.(object)["hash"].(string)
	}
	rig.api("GET", "/api/cut/ai/catalog?refresh=1", nil, 200)
	rig.until("同步新价格", func() bool {
		return strings.Contains(string(rig.api("GET", "/api/cut/ai/catalog", nil, 200)), rig.hash[skill])
	})
}

func perMinute(basis string) object {
	return object{"unit": "minute", "points": 2, "basis": basis, "rounding": "ceil"}
}

// quoted 只报价，不冻结。
func (rig *agentRig) quoted(skill string, want int) (micros int64, text string) {
	rig.t.Helper()
	p := rig.draft()
	agent := object{"instruction": "加标题", "hash": rig.hash[skill], "owner": rig.memberID, "projectId": p.ID, "revision": p.Rev, "multi": true}
	b := rig.api("POST", "/api/cut/task-quotes", object{"projectId": p.ID, "hash": rig.hash[skill], "agent": agent}, want)
	var q struct{ FinalMicros int64 }
	_ = json.Unmarshal(b, &q)
	return q.FinalMicros, string(b)
}

// 报价 = 冻结 = 扣除 = 用户明细 = 账本；取消、停止、失败全部退回。
func TestAgentMinutePrice(t *testing.T) {
	rig := newAgentRigMode(t, true)
	rig.price(skillAll, perMinute("output"))
	clips := func() (ids []string) {
		for _, tr := range rig.draft().Tracks {
			for _, c := range tr.Clips {
				ids = append(ids, c.ID)
			}
		}
		return
	}
	wipe := func() {
		if ids := clips(); len(ids) > 0 {
			rig.edit("delete_clips", object{"clipIds": ids})
		}
	}
	length := func(seconds int) {
		wipe()
		rig.edit("add_text", object{"text": "占位", "startUs": 0, "durationUs": seconds * 1000000})
	}
	title := func(r modelRequest) modelReply {
		if r.Turn == 1 {
			return modelReply{Calls: []modelCall{{"add_title", object{"text": "标题", "duration": 1}}}}
		}
		return submit()
	}
	type bill struct{ held, charged, receipt int64 }
	spent := int64(0) // 之前每一笔的合计
	outcome := func(id string) (v bill) {
		t.Helper()
		var list struct{ Items []struct{ Micros int64 } }
		if err := json.Unmarshal(rig.api("GET", "/api/cut/cloud/receipts", nil, 200), &list); err != nil {
			t.Fatal(err)
		}
		for _, r := range list.Items {
			v.receipt += r.Micros
		}
		for _, o := range rig.svc.Prices.Members.CutOrders(rig.memberID, "") {
			if o.Task == id {
				v.held, v.charged = o.Price, o.Bill.Charged
			}
		}
		return
	}
	for _, v := range []struct {
		name          string
		seconds, want int
		end           string
	}{
		{"0:59", 59, 2, "done"}, {"1:00", 60, 2, "done"}, {"1:01", 61, 4, "done"}, {"3:20", 200, 8, "done"},
		{"3:20 取消", 200, 8, "discard"}, {"1:01 规划中停止", 61, 4, "stop"}, {"1:01 模型拒绝", 61, 4, "fail"}, {"1:01 只回答", 61, 4, "answer"},
	} {
		t.Run(v.name, func(t *testing.T) {
			length(v.seconds)
			want, before := int64(v.want)*1000000, rig.balance()
			if got, text := rig.quoted(skillAll, 200); got != want {
				t.Fatal("报价", got, text)
			}
			rig.model.reset(title)
			switch v.end {
			case "stop":
				rig.model.reset(func(modelRequest) modelReply { return modelReply{Wait: true} })
			case "fail":
				rig.model.reset(func(modelRequest) modelReply { return modelReply{Status: 400, Body: `{"error":"tools unsupported"}`} })
			case "answer":
				rig.model.reset(func(modelRequest) modelReply { return modelReply{Text: "不用改。"} })
			}
			task, agent := rig.hold(skillAll, "加标题")
			if before-rig.balance() != want {
				t.Fatal("冻结", before-rig.balance())
			}
			rig.api("POST", "/api/cut/agent/runs", object{"taskId": task, "agent": agent}, 200)
			charged := int64(0)
			switch v.end {
			case "done":
				rig.api("POST", "/api/cut/plans/"+rig.wait(task, "waiting").PlanID+"/approve", object{"still": true}, 200)
				rig.billing(task, "charged")
				charged = want
			case "discard":
				rig.api("POST", "/api/cut/plans/"+rig.wait(task, "waiting").PlanID+"/discard", nil, 200)
				rig.billing(task, "returned")
			case "stop":
				rig.api("POST", "/api/cut/agent/runs/"+task+"/stop", nil, 200)
				rig.billing(task, "returned")
			default:
				rig.billing(task, "returned")
			}
			if got := before - rig.balance(); got != charged {
				t.Fatal("扣除", got)
			}
			spent += charged
			if b := outcome(task); b != (bill{want, charged, spent}) {
				t.Fatalf("账本和明细 %+v", b)
			}
		})
	}

	t.Run("空时间线不冻结", func(t *testing.T) {
		wipe()
		before := rig.balance()
		if _, text := rig.quoted(skillAll, 400); !strings.Contains(text, "先把素材放到时间线") {
			t.Fatal(text)
		}
		if rig.balance() != before {
			t.Fatal("冻结了积分")
		}
	})
	t.Run("改过时间线再发送要重新报价", func(t *testing.T) {
		length(59)
		p := rig.draft()
		agent := object{"instruction": "加标题", "hash": rig.hash[skillAll], "owner": rig.memberID, "projectId": p.ID, "revision": p.Rev, "multi": true}
		var q struct {
			QuoteID, RequestDigest string
			FinalMicros            int64
		}
		_ = json.Unmarshal(rig.api("POST", "/api/cut/task-quotes", object{"projectId": p.ID, "hash": rig.hash[skillAll], "agent": agent}, 200), &q)
		length(200)
		before := rig.balance()
		out := string(rig.api("POST", "/api/cut/task-confirmations", object{"agent": agent, "quoteId": q.QuoteID, "requestId": "request_" + q.QuoteID, "requestDigest": q.RequestDigest, "acceptedMicros": q.FinalMicros}, 409))
		if !strings.Contains(out, "重新报价") || rig.balance() != before {
			t.Fatal(out)
		}
		if got, _ := rig.quoted(skillAll, 200); got != 8000000 {
			t.Fatal(got)
		}
	})
	t.Run("进行中的任务照旧价做完", func(t *testing.T) {
		length(61)
		before := rig.balance()
		rig.model.reset(title)
		run := rig.begin(skillAll, "加标题")
		got := rig.wait(run.ID, "waiting")
		dear := perMinute("output")
		dear["points"] = 9
		rig.price(skillAll, dear)
		if v, _ := rig.quoted(skillAll, 200); v != 18000000 {
			t.Fatal("新报价", v)
		}
		rig.api("POST", "/api/cut/plans/"+got.PlanID+"/approve", object{"still": true}, 200)
		rig.billing(run.ID, "charged")
		if before-rig.balance() != 4000000 {
			t.Fatal(before - rig.balance())
		}
	})
	t.Run("按次和免费", func(t *testing.T) {
		length(200)
		if v, _ := rig.quoted(skillCaptions, 200); v != 4000000 {
			t.Fatal("按次", v)
		}
		rig.price(skillAll, object{"unit": "free", "points": 0, "basis": "input", "rounding": "ceil"})
		before := rig.balance()
		rig.model.reset(title)
		run := rig.begin(skillAll, "加标题")
		rig.api("POST", "/api/cut/plans/"+rig.wait(run.ID, "waiting").PlanID+"/approve", object{"still": true}, 200)
		rig.billing(run.ID, "charged")
		if rig.balance() != before {
			t.Fatal("免费的扣了积分")
		}
	})
}

// 按素材收费：只算视频，识别台词的上限不因此变小。
func TestAgentMaterialPrice(t *testing.T) {
	rig := newAgentRig(t)
	rig.price(skillCaptions, perMinute("input"))
	if v, _ := rig.quoted(skillCaptions, 200); v != 2000000 { // 6 + 4 秒视频
		t.Fatal(v)
	}
	dir := t.TempDir()
	add := func(name, src string, codec ...string) string {
		path := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", append([]string{"-loglevel", "error", "-f", "lavfi", "-i", src}, append(codec, path)...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		_, media, _, err := rig.engine.ImportPaths(context.Background(), rig.project, cut.Actor{Kind: "ui"}, []string{path})
		if err != nil {
			t.Fatal(err)
		}
		return media[0].ID
	}
	add("录音.wav", "sine=frequency=300:sample_rate=16000:duration=130")
	add("图.jpg", "color=c=red:size=320x180", "-frames:v", "1")
	if v, _ := rig.quoted(skillCaptions, 200); v != 2000000 {
		t.Fatal("图片和声音不该收费", v)
	}
	clip := add("长镜头.mp4", "color=c=green:size=320x180:rate=5:duration=60", "-pix_fmt", "yuv420p")
	rig.edit("add_clip", object{"mediaId": clip})
	rig.edit("add_clip", object{"mediaId": clip})
	if v, _ := rig.quoted(skillCaptions, 200); v != 4000000 { // 70 秒，用两次也只算一次
		t.Fatal(v)
	}
	// 音频素材没有计费，但仍然能识别
	sound := ""
	for _, m := range rig.draft().Media {
		if m.Kind == "audio" {
			sound = m.ID
		}
	}
	rig.model.reset(func(r modelRequest) modelReply {
		switch r.Turn {
		case 1:
			return modelReply{Calls: []modelCall{{"get_transcript", object{"mediaId": sound}}}}
		case 2:
			if s := fmt.Sprint(r.last()); !strings.Contains(s, "大家好") {
				t.Error("音频素材读不到台词", s)
			}
		}
		return modelReply{Text: "听完了。"}
	})
	before := rig.balance()
	run := rig.begin(skillCaptions, "说了什么")
	rig.billing(run.ID, "returned")
	if rig.balance() != before {
		t.Fatal("没有退回")
	}
}

// 报假时长：云端用实际提交的内容再算一遍，对不上就不调用模型；升级前确认的任务照旧做完。
func TestAgentForgedMinutes(t *testing.T) {
	rig := newAgentRig(t)
	rig.model.reset(func(modelRequest) modelReply { return modelReply{Text: "好的。"} })
	version, features := cut.ClientProfile()
	p := rig.draft()
	const s = 1000000
	in := cutjob.Input{Project: p.ID, Rev: p.Rev, Script: `{"已保存剧本":"","本轮改片指令":"加字幕"}`,
		Sources: []cutjob.Source{{ID: "m", Kind: "video", Duration: 200 * s}, {ID: "a", Kind: "audio", Duration: 100 * s}}, Clips: []cutjob.Clip{{ID: "c", MediaID: "m", Kind: "video", Duration: 200 * s}}}
	try := func(basis string, sources, timeline, want int64, ok bool) {
		t.Helper()
		before := rig.balance()
		q, err := rig.svc.Quote(rig.memberID, configdraft.TaskInput{ProjectID: p.ID, ProjectRev: p.Rev, InputHash: cutjob.Hash(in), Hash: rig.hash[skillAll], DurationUs: in.Duration(), SourceDurationUs: sources, TimelineDurationUs: timeline,
			Characters: int64(len([]rune(in.Script))), Client: configdraft.Client{Schema: 1, Version: version, Features: features}})
		if err != nil || q.Final != want*s {
			t.Fatal(basis, q.Final, err)
		}
		task, err := rig.svc.Confirm(rig.memberID, configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final})
		if err != nil {
			t.Fatal(err)
		}
		calls := rig.model.count()
		_, err = rig.svc.AgentTurn(context.Background(), rig.memberID, cutjob.AgentRequest{Task: task.TaskID, Seq: 1, Input: in, Tools: cutjob.AgentToolNames()}, func(cutjob.AgentDelta) {})
		if ok != (err == nil) || ok != (rig.model.count() == calls+1) {
			t.Fatal(basis, sources, timeline, err, rig.model.count()-calls)
		}
		raw, _ := json.Marshal(object{"taskId": task.TaskID})
		r, _ := http.NewRequest("POST", rig.cloud.URL+"/api/v1/cut/task-cancel", bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+rig.member)
		res, err := http.DefaultClient.Do(r)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(res, err)
		}
		res.Body.Close()
		if rig.balance() != before {
			t.Fatal("没有退回")
		}
	}
	rig.price(skillAll, perMinute("output"))
	try("output", 200*s, 10*s, 2, false)
	try("output", 200*s, 200*s, 8, true)
	rig.price(skillAll, perMinute("input"))
	try("input", 10*s, 200*s, 2, false)
	try("input", 200*s, 200*s, 8, true)
	try("input", 300*s, 200*s, 10, true) // 升级前的算法：全部素材相加
}
