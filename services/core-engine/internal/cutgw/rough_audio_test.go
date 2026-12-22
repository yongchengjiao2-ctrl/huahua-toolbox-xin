package cutgw

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/sfxseed"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestR17RoughSoundWorkflow(t *testing.T) {
	e := newEnv(t)
	opt := e.gw.opt
	opt.AllowMockSFX = true
	e.gw = New(e.gw.store, opt)
	defer e.gw.Close()
	before := e.balance()
	voice := mockAudio(sfxseed.Input{DurationUs: 500000, Tracks: 1})
	wav, _ := base64.StdEncoding.DecodeString(voice.Outputs[0].DataBase64)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct{ Input string }
		if r.URL.Path != "/audio/speech" || json.NewDecoder(r.Body).Decode(&v) != nil || v.Input != "对白" {
			t.Error("unexpected speech input")
		}
		w.Write(wav)
	}))
	defer srv.Close()
	e.gw.client = srv.Client()
	mk := func(id, kind, cap, unit, model, base, mode string) StepTarget {
		r, err := e.gw.store.Upsert(Route{ID: id, Kind: kind, Capability: cap, Unit: unit, Model: model, BaseURL: base, Mode: mode, Price: 1, Enabled: true, APIKey: "fixture-only"})
		if err != nil {
			t.Fatal(err)
		}
		return StepTarget{r.ID, r.AccountID, r.Model, r.BaseURL}
	}
	e.scopedSkill(0, "tts-rule", "cut.tts", layerSoftware)
	e.scopedSkill(1, "fx-rule", "cut.sfx.text", layerSoftware)
	flow := Workflow{FeatureID: "cut.copywrite", PlanID: "talk-clear", Steps: []WorkflowStep{
		{ID: "plan", FeatureID: "cut.copywrite", SkillID: "talk-clear", Primary: mk("write", KindChat, "copywrite", UnitCall, "test", srv.URL, ""), OnFailure: "stop"},
		{ID: "speech", FeatureID: "cut.tts", SkillID: "tts-rule", Primary: mk("voice", KindSpeech, "tts", UnitKChars, "test", srv.URL, ""), OnFailure: "stop"},
		{ID: "noise", FeatureID: "cut.sfx.text", SkillID: "fx-rule", Primary: mk("effects", KindSFX, "sfx", UnitMinute, "mock-sfx", mockURL, "text"), OnFailure: "stop"},
	}}
	e.admin("PUT", "/admin/workflows", flow, 200)
	snap, err := e.gw.FreezeWorkflow(flow.FeatureID, flow.PlanID)
	if err != nil || len(snap.Steps) != 3 || snap.MinClientVersion != "6.9.17" {
		t.Fatal("freeze", err)
	}
	in := cutjob.Input{Script: `{"已保存剧本":"对白","本轮粗剪建议":"不应朗读"}`, Sources: []cutjob.Source{{ID: "a", Kind: "video", Duration: 2000000}}}
	out := cutjob.Result{Feature: "cut.copywrite", Edit: &cutjob.Edit{Cuts: []cutjob.Cut{{MediaID: "a", Duration: 1000000}, {MediaID: "a", In: 1000000, Duration: 1000000, Sound: "开门"}}}}
	for i, s := range snap.Steps[1:] {
		v, start, ok := out.RoughSoundInput(in, s.FeatureID)
		if !ok || start != int64(i)*1000000 || i == 1 && v.Script != "开门" {
			t.Fatal("cue", v, start)
		}
		res, err := e.gw.InvokeFrozen(context.Background(), "fixture", s, s.Primary, v, nil, &catalog.Attempt{Number: i + 2})
		if err != nil || !out.AddRoughSound(res, start) {
			t.Fatal(s.FeatureID, err)
		}
	}
	if len(out.AudioTracks) != 2 || out.AudioTracks[0].Duration != 500000 || out.AudioTracks[1].Duration != 1000000 || before != e.balance() {
		t.Fatal("audio or fixture balance")
	}
}
