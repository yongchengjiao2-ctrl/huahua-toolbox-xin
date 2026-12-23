package cut

import (
	"context"
	"strings"
	"testing"
)

func TestStoryboardDialoguePriority(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("台词", "9:16")
	for _, id := range []string{"wide", "near"} {
		_, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: id, Name: id + ".mp4", Kind: "video", Path: "/x/" + id + ".mp4", HasAudio: true, DurationUs: 8 * Second}})
		if err != nil {
			t.Fatal(err)
		}
		e.updateAnalysis(p.ID, id, func(a *MediaAnalysis) {
			desc := "街道远景"
			if id == "near" {
				desc = "眼睛特写"
			}
			a.Shots = []Shot{{0, 8 * Second, desc, nil}}
			a.Speech = []SpeechSeg{{StartUs: 0, EndUs: 2 * Second, Text: "快跑"}, {StartUs: 2 * Second, EndUs: 4 * Second, Text: "马上离开"}}
		})
	}
	o := BuildOptions{EditSkillID: "manju-single", SoundMode: "local", EditPrompt: "眼睛特写", Script: "快跑【眼睛特写】\n快跑！【眼睛特写】\n马上离开【眼睛特写】"}
	sb, err := e.BuildStoryboard(context.Background(), p.ID, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(sb.Rows) != 2 || sb.Rows[0].Pick.MediaID != "near" || sb.Rows[1].Pick.MediaID != "near" || sb.Rows[0].Pick.OutUs > sb.Rows[1].Pick.InUs {
		t.Fatalf("bad picks: %+v %+v", sb.Rows[0].Pick, sb.Rows[1].Pick)
	}
	next, err := e.GetStoryboard(p.ID)
	if err != nil || next.SoundMode != "local" || !strings.Contains(next.direction(), o.EditPrompt) || next.EditSkillID != o.EditSkillID {
		t.Fatal("missing edit choices", err)
	}
}
func TestStoryboardDistinctShotRanges(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 12)
	e.updateAnalysis(p.ID, "ma", func(a *MediaAnalysis) { a.Shots = []Shot{{0, 12 * Second, "走廊", nil}} })
	sb, err := e.BuildStoryboard(context.Background(), p.ID, BuildOptions{Script: "第一句【走廊】\n第二句【走廊】\n第三句【走廊】"})
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range sb.Rows {
		for _, prev := range sb.Rows[:i] {
			if prev.Pick.InUs < r.Pick.OutUs && prev.Pick.OutUs > r.Pick.InUs {
				t.Fatalf("duplicate shots %+v / %+v", r.Pick, prev.Pick)
			}
		}
	}
}

func TestTrialPacing(t *testing.T) {
	rows := compactDialogue(splitForTrial("快跑！快跑！停下。", "talk-clear"))
	if len(rows) != 2 || rows[1].Text != "停下。" {
		t.Fatal(rows)
	}
	if splitForTrial("【空镜】", "vlog-calm")[0].DurUs <= splitForTrial("【空镜】", "mix-beat")[0].DurUs {
		t.Fatal("same rhythm")
	}
}
