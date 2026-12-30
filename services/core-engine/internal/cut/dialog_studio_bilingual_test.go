package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutjob"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDialogBilingualBatchRecovery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    [][2]int // first cue, count
		failure string
	}{
		{"missingLanguage", [][2]int{{0, 12}, {3, 1}, {12, 12}}, ""},
		{"truncatedSecond", [][2]int{{0, 12}, {12, 12}, {12, 6}, {18, 6}}, ""},
		{"quota", [][2]int{{0, 12}}, "额度"},
		{"badLanguage", [][2]int{{0, 12}, {3, 1}}, "第 4 条"},
		{"cutOffTwice", [][2]int{{0, 12}, {0, 6}, {0, 3}, {3, 3}, {6, 3}, {9, 3}, {12, 12}}, ""},
		{"alwaysTruncated", [][2]int{{0, 12}, {0, 6}, {0, 3}, {0, 1}}, "第 1 至 1 条"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := twoDialogClips(t)
			cues := make([]CaptionCue, 24)
			for i := range cues {
				cues[i] = CaptionCue{StartUs: 7910000 + int64(i)*4300000, DurationUs: 2600000, Text: fmt.Sprintf("原字幕%d", i)}
			}
			var requests atomic.Int32
			studioGatewayWith(t, e, func(w http.ResponseWriter, r *http.Request) {
				var q cutjob.DialogTurn
				if json.NewDecoder(r.Body).Decode(&q) != nil || !q.Valid() || !q.Translate || q.Script != "" || len(q.Clips) != 0 || len(q.Sources) != 0 || r.Header.Get("Accept") != "text/event-stream" {
					t.Error("invalid request")
					w.WriteHeader(400)
					return
				}
				k := int(requests.Add(1)) - 1
				if k >= len(tc.want) {
					t.Errorf("extra retry %d", k)
					w.WriteHeader(429)
					return
				}
				start, n := tc.want[k][0], tc.want[k][1]
				if len(q.Lines) != n {
					t.Errorf("batch %d was %d expected %d", k, len(q.Lines), n)
					w.WriteHeader(400)
					return
				}
				if tc.name == "quota" {
					w.WriteHeader(429)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"seq\":1,\"type\":\"start\"}\n\n")
				if tc.name == "truncatedSecond" && k == 1 || tc.name == "cutOffTwice" && k < 2 || tc.name == "alwaysTruncated" {
					fmt.Fprint(w, "data: {\"seq\":2,\"type\":\"translation\",\"translated\":1}\n\n")
					return
				}
				var result cutjob.DialogResult
				for j, s := range q.Lines {
					i := start + j
					if s != cues[i].Text {
						t.Errorf("wrong row in batch %d", k)
					}
					row := cutjob.DialogLine{Index: j, EN: fmt.Sprintf("English %d", i), ZH: s}
					if i == 3 && (tc.name == "missingLanguage" && k == 0 || tc.name == "badLanguage") {
						row.EN = s
					}
					result.Lines = append(result.Lines, row)
				}
				raw, _ := json.Marshal(result)
				fmt.Fprintf(w, "data: {\"seq\":2,\"type\":\"done\",\"result\":%s}\n\n", raw)
			})
			login, err := e.AI.currentDialogLogin()
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.translateDialog(context.Background(), login, nil, cues, dialogPass)
			if n := int(requests.Load()); n != len(tc.want) {
				t.Fatalf("%d calls expected %d: %v", n, len(tc.want), err)
			}
			if tc.failure != "" {
				if err == nil || !strings.Contains(err.Error(), tc.failure) || len(got) > 0 {
					t.Fatalf("partial or incorrect result: %v %v", got, err)
				}
				if tc.name == "quota" && !errors.Is(err, errDialogQuota) {
					t.Fatal("lost quota error")
				}
				return
			}
			if err != nil || len(got) != len(cues) {
				t.Fatalf("missing lines: %v %v", len(got), err)
			}
			for i, v := range got {
				if v.StartUs != cues[i].StartUs || v.DurationUs != cues[i].DurationUs || v.ZH != cues[i].Text || v.EN != fmt.Sprintf("English %d", i) {
					t.Errorf("wrong timing or text on cue %d", i)
				}
			}
		})
	}
}

func TestDialogSpeechDoesNotStackOriginals(t *testing.T) {
	p := &Project{Tracks: []*Track{
		{Kind: TrackText, Name: "字幕", Clips: []*Clip{{Kind: "caption", StartUs: Second, DurationUs: Second, Text: "已有字幕"}}},
		{Kind: TrackText, Name: "标题", Clips: []*Clip{{Kind: "text", StartUs: 3 * Second, DurationUs: Second, Text: "剧名"}}},
		{Kind: TrackText, Name: "字幕", Hidden: true, Clips: []*Clip{{Kind: "caption", StartUs: 3 * Second, DurationUs: Second, Text: "已隐藏"}}},
	}}
	got := uncoveredDialogCues(p, []CaptionCue{
		{Text: "上一句", StartUs: 0, DurationUs: 1100000},
		{Text: "同句", StartUs: Second, DurationUs: Second},
		{Text: "补漏", StartUs: 1950000, DurationUs: 1050000},
		{Text: "标题期间", StartUs: 3000000, DurationUs: Second},
	})
	if len(got) != 3 || got[0].DurationUs != Second || got[1].StartUs != 2*Second || got[1].DurationUs != Second || got[2].Text != "标题期间" {
		t.Fatal(got)
	}
	if ops := captionOps(p, got); len(ops) != 2 || ops[0].Type != "add_track" {
		t.Fatal("new captions would be hidden")
	}
}
