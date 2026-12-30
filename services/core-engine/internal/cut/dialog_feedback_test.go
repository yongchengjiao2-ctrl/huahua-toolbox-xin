package cut

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestDialogSelectedIntervalsPreserveGapsAndTitles(t *testing.T) {
	video := &Track{Kind: TrackVideo, Main: true}
	titles := &Track{Kind: TrackText, Name: "开头标题", Clips: []*Clip{{ID: "title", Kind: "text", Text: "标题!", DurationUs: 3 * Second}}}
	speech := &Track{Kind: TrackText, Name: "字幕1"}
	for i := range 3 {
		start := int64(i) * Second
		video.Clips = append(video.Clips, &Clip{ID: fmt.Sprintf("clip%d", i), Kind: "video", StartUs: start, DurationUs: Second})
		speech.Clips = append(speech.Clips, &Clip{ID: fmt.Sprintf("cue%d", i), Kind: "caption", StartUs: start, DurationUs: Second})
	}
	d := &dialogDraft{p: &Project{Tracks: []*Track{video, titles, speech}}}
	cmd := parseStudio("字幕去标点")
	get := func(ids ...string) ([]string, error) { return cmd.targets(d, cutjob.DialogTurn{Selected: ids}, "text") }
	check := func(want []string, ids ...string) {
		t.Helper()
		got, err := get(ids...)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%q got %q want %q, err %v", ids, got, want, err)
		}
	}
	check([]string{"cue0", "cue2"}, "clip2", "clip0")
	check([]string{"cue1"}, "clip0", "cue1", "clip2")
	check([]string{"title"}, "title", "clip2")
	if _, err := get("missing"); err == nil {
		t.Error("stale selection was broadened")
	}
	speech.Locked = true
	if _, err := get("clip0"); err == nil || !strings.Contains(err.Error(), "锁定") {
		t.Fatal("locked track was edited")
	}
	speech.Locked = false
	speech.Hidden = true
	if _, err := get("clip2"); err == nil {
		t.Error("hidden subtitle selected")
	}
}

func TestDialogPictureMargins(t *testing.T) {
	p := &Project{Width: 1920, Height: 1080, Media: []*Media{{ID: "wide", Width: 1280, Height: 720}}}
	c := &Clip{Kind: "video", MediaID: "wide"}
	tf := map[string]any{"scale": 1.06, "x": 0.1, "y": -0.05}
	args := map[string]any{"transform": tf}
	fixed, note := boundedPictureTransform(p, c, args)
	if fixed["x"] != 0.06 || fixed["y"] != -0.05 || tf["x"] != 0.10 || !strings.Contains(note, "位置 X 6") {
		t.Fatalf("bad bounds: %v, %s", fixed, note)
	}
	c.Transform.Rotation = 90
	if a, _ := boundedPictureTransform(p, c, args); a != nil {
		t.Fatal("rotated transform changed")
	}
	c.Transform.Rotation = 0
	delete(tf, "scale")
	if a, _ := boundedPictureTransform(p, c, args); a != nil {
		t.Fatal("position-only transform changed")
	}
	cmd := parseStudio("画面缩放106%，位置X 10，位置Y -5，允许露边")
	if cmd == nil || !cmd.allowBorders || len(cmd.coalesce()) != 1 {
		t.Fatal("explicit position was not retained")
	}
}

func TestDialogTranslationCheckpoint(t *testing.T) {
	for _, change := range []string{"same", "account", "project", "rev", "text", "time", "expired"} {
		t.Run(change, func(t *testing.T) {
			e, p := twoDialogClips(t)
			var calls atomic.Int32
			var submitted atomic.Int32
			var cues []CaptionCue
			for i := range 16 {
				cues = append(cues, CaptionCue{StartUs: int64(i) * Second, DurationUs: Second, Text: fmt.Sprintf("原文%d", i)})
			}
			studioGatewayWith(t, e, func(w http.ResponseWriter, r *http.Request) {
				var q cutjob.DialogTurn
				if json.NewDecoder(r.Body).Decode(&q) != nil || !q.Valid() || !q.Translate {
					t.Error("bad request")
					w.WriteHeader(400)
					return
				}
				if calls.Add(1) == 2 {
					w.WriteHeader(429)
					return
				}
				submitted.Add(int32(len(q.Lines)))
				var result cutjob.DialogResult
				for i, v := range q.Lines {
					result.Lines = append(result.Lines, cutjob.DialogLine{Index: i, EN: fmt.Sprintf("Text %d", i), ZH: v})
				}
				w.Header().Set("Content-Type", "text/event-stream")
				raw, _ := json.Marshal(result)
				fmt.Fprintf(w, "data: {\"seq\":1,\"type\":\"start\"}\n\ndata: {\"seq\":2,\"type\":\"done\",\"result\":%s}\n\n", raw)
			})
			login, err := e.AI.currentDialogLogin()
			if err != nil {
				t.Fatal(err)
			}
			run := func() ([]BilingualCue, error) {
				return e.translateDialog(context.Background(), login, p, cues, func(string) {})
			}
			if rows, err := run(); err == nil || rows != nil || calls.Load() != 2 || submitted.Load() != 12 {
				t.Fatalf("quota not respected %d %v", calls.Load(), err)
			}
			switch change {
			case "account":
				raw, _ := json.Marshal(map[string]any{"mode": "remote", "url": login.Base, "token": login.Token, "user": map[string]string{"username": "another-studio"}})
				if err := os.WriteFile(e.AI.toolboxSessionPath(), raw, 0600); err != nil {
					t.Fatal(err)
				}
				updated, err := e.AI.currentDialogLogin()
				if err != nil || updated == login {
					t.Fatal("could not switch test account")
				}
				login = updated
			case "project":
				copy := *p
				copy.ID += "-different"
				p = &copy
			case "rev":
				copy := *p
				copy.Rev++
				p = &copy
			case "text":
				cues[0].Text = "已修正"
			case "time":
				cues[1].DurationUs--
			case "expired":
				e.captionResume.until = time.Now().Add(-time.Minute)
			}
			submitted.Store(0)
			rows, err := run()
			want := int32(16)
			if change == "same" {
				want = 4
			}
			if err != nil || len(rows) != 16 || submitted.Load() != want || e.captionResume.lines != nil {
				t.Fatalf("submitted %d want %d, rows %d, %v", submitted.Load(), want, len(rows), err)
			}
			for i, row := range rows {
				if row.ZH != cues[i].Text || row.StartUs != cues[i].StartUs || row.DurationUs != cues[i].DurationUs {
					t.Fatal("stale transcript")
				}
			}
		})
	}
}
