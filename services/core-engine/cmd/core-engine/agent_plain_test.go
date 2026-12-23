package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// 模型一次只收一张图、还嫌大：自动拼图、缩小后接着做，任务不失败，用户只付一次。
func TestAgentPictureLimits(t *testing.T) {
	rig := newAgentRig(t)
	start := rig.balance()
	refused, most := 0, 0
	rig.model.reset(func(r modelRequest) modelReply {
		if n := r.images(); n > 1 {
			refused++
			return modelReply{Status: 400, Body: `{"error":{"message":"At most 1 image(s) may be provided in one request."}}`}
		}
		most = max(most, len(r.Raw))
		if refused < 5 && r.images() == 1 && len(r.last()) > 1 {
			refused++
			return modelReply{Status: 413, Body: `payload too large`}
		}
		switch {
		case !strings.Contains(r.Raw, `"role":"tool"`):
			return modelReply{Calls: []modelCall{{"look_at_media", object{"mediaId": rig.media[0]}}, {"look_at_media", object{"mediaId": rig.media[1]}}}}
		case !strings.Contains(r.Raw, "add_title\\\"") && !strings.Contains(r.Raw, `"name":"add_title","arguments"`) && !strings.Contains(r.Raw, "海边一天"):
			return modelReply{Calls: []modelCall{{"add_title", object{"text": "海边一天", "duration": 2}}}}
		}
		return submit()
	})
	run := rig.begin(skillAll, "加个标题")
	got := rig.wait(run.ID, "waiting")
	if refused < 3 || got.Error != "" {
		t.Fatal("没有触发限制", refused, got.Error)
	}
	if held := start - rig.balance(); held != 3000000 {
		t.Fatal("重试时多冻结了", held)
	}
	rig.approve(run.ID)
	rig.billing(run.ID, "charged")
	if paid := start - rig.balance(); paid != 3000000 {
		t.Fatal("重复扣费", paid)
	}
}

// 不支持工具调用的模型：改用文字写工具、JSON 回答，照样排计划、执行、结算一次。
func TestAgentWithoutTools(t *testing.T) {
	rig := newAgentRig(t)
	start, asked := rig.balance(), 0
	rig.model.reset(func(r modelRequest) modelReply {
		if len(r.Tools) > 0 {
			asked++
			return modelReply{Status: 400, Body: `{"error":{"message":"tools is not supported by this model"}}`}
		}
		say := func(calls ...object) modelReply {
			raw, _ := json.Marshal(object{"say": "正在排", "calls": calls})
			return modelReply{Text: string(raw)}
		}
		switch {
		case !strings.Contains(r.Raw, "工具结果"):
			return say(object{"name": "get_project", "args": object{}}, object{"name": "look_at_media", "args": object{"mediaId": rig.media[1]}})
		case !strings.Contains(r.Raw, "海边一天"):
			return say(object{"name": "add_title", "args": object{"text": "海边一天", "duration": 2}})
		}
		return say(object{"name": "submit_plan", "args": object{"title": "加标题", "summary": "加了一个标题"}})
	})
	run := rig.begin(skillAll, "加个标题")
	got := rig.wait(run.ID, "waiting")
	if asked != 1 {
		t.Fatal("同一个任务里每一轮都先试一次工具定义", asked)
	}
	for _, a := range got.Activity {
		if strings.Contains(a.Text, `"calls"`) {
			t.Fatal("把 JSON 显示给用户了", a.Text)
		}
	}
	rig.approve(run.ID)
	rig.billing(run.ID, "charged")
	if paid := start - rig.balance(); paid != 3000000 {
		t.Fatal(paid)
	}
}

func (rig *agentRig) approve(id string) {
	rig.t.Helper()
	rig.api("POST", "/api/cut/plans/"+rig.run(id).PlanID+"/approve", object{"still": true}, 200)
	rig.wait(id, "done")
}
