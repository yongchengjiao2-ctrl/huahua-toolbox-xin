package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
)

// TestAgentBrowser drives the built client through the real chain of
// newAgentRig: only the provider's transport is a local script. Its text
// refers to what the engine really returned. Any three videos of 6 s or more
// will do: the canvas follows them and times come from the clips.
// Run it with landscape and with portrait material.
//
//	HH_AGENT_UI=<dist> HH_AGENT_MEDIA=<videos> HH_AGENT_SHOTS=<out> go test -run TestAgentBrowser ./cmd/core-engine
func TestAgentBrowser(t *testing.T) {
	dist, media, shots := os.Getenv("HH_AGENT_UI"), os.Getenv("HH_AGENT_MEDIA"), os.Getenv("HH_AGENT_SHOTS")
	if dist == "" || media == "" {
		t.Skip("设置 HH_AGENT_UI 和 HH_AGENT_MEDIA 后运行")
	}
	rig := newAgentRig(t)
	files, _ := filepath.Glob(filepath.Join(media, "*.mp4"))
	slices.Sort(files)
	if len(files) < 3 {
		t.Fatal("素材不足")
	}
	p, err := rig.engine.CreateProject("海边一天", cut.RatioOriginal)
	if err != nil {
		t.Fatal(err)
	}
	_, list, _, err := rig.engine.ImportPaths(context.Background(), p.ID, cut.Actor{Kind: "ui"}, files)
	if err != nil {
		t.Fatal(err)
	}
	rig.project, rig.media = p.ID, nil
	for _, m := range list {
		rig.media = append(rig.media, m.ID)
	}
	rig.edit("add_clip", object{"mediaId": rig.media[0]})
	rig.edit("add_clip", object{"mediaId": rig.media[1]})
	rig.engine.Settings.Pace = 1
	if err := rig.engine.SetActive(p.ID); err != nil {
		t.Fatal(err)
	}

	// A step waits until the browser has seen what it came for.
	gate := make(chan struct{}, 16)
	hold := func() {
		select {
		case <-gate:
		case <-time.After(20 * time.Second):
			t.Error("浏览器没有放行")
		}
	}
	first := func() (a, b *cut.Clip) {
		c := rig.draft().MainTrack().Clips
		return c[0], c[1]
	}
	edit := func(r modelRequest) modelReply {
		a, b := first()
		hold()
		switch r.Turn {
		case 1:
			return modelReply{Text: "我先看看三段素材的画面，", Calls: []modelCall{{"get_project", object{}},
				{"look_at_media", object{"mediaId": rig.media[0], "frames": 3}}, {"look_at_media", object{"mediaId": rig.media[1], "frames": 2}}, {"look_at_media", object{"mediaId": rig.media[2], "frames": 2}}}}
		case 2:
			return modelReply{Text: "第一段开头两秒画面没有变化，可以剪短，", Calls: []modelCall{{"split_clip", object{"clipId": a.ID, "at": 2}}, {"trim_clip", object{"clipId": b.ID, "end": float64(b.StartUs+b.DurationUs/2) / 1e6}}}}
		case 3:
			return modelReply{Text: "接上第三段，再加标题，", Calls: []modelCall{{"delete_clips", object{"clipIds": []string{a.ID}, "ripple": true}},
				{"add_clip", object{"mediaId": rig.media[2], "duration": 3}}, {"add_title", object{"text": "海边一天", "duration": 2}}, {"get_frame", object{"at": 1}}}}
		}
		return modelReply{Text: "第一段剪掉开头两秒，第二段收短，最后接上第三段并加了标题。请确认。", Calls: []modelCall{{"submit_plan", object{"title": "剪短并接上第三段", "summary": "剪掉开头两秒，接上第三段，开头加标题"}}}}
	}
	scripts := map[string]func(modelRequest) modelReply{
		"edit": edit,
		"wait": func(r modelRequest) modelReply {
			if r.Turn == 1 {
				return modelReply{Text: "我先看看第一段，", Calls: []modelCall{{"look_at_media", object{"mediaId": rig.media[0], "frames": 3}}}}
			}
			return modelReply{Wait: true}
		},
		"cut": func(r modelRequest) modelReply {
			if r.Turn == 1 {
				return modelReply{Text: "我先看看第一段，", Calls: []modelCall{{"look_at_media", object{"mediaId": rig.media[0], "frames": 3}}}}
			}
			return modelReply{Text: "准备切开，", Cut: true}
		},
		"stuck": func(r modelRequest) modelReply {
			if r.Turn == 4 {
				return modelReply{Wait: true}
			}
			return modelReply{Text: "我把第一段切开，", Calls: []modelCall{{"split_clip", object{"clipId": "nothing", "at": 2}}}}
		},
		"answer": func(r modelRequest) modelReply {
			return modelReply{Text: "时间线上有两段画面，这次没有需要改动的地方。"}
		},
		"fail": func(r modelRequest) modelReply {
			return modelReply{Status: 400, Body: `{"error":{"message":"bad"}}`}
		},
		"submit": func(r modelRequest) modelReply {
			a, _ := first()
			if r.Turn == 1 {
				return modelReply{Calls: []modelCall{{"split_clip", object{"clipId": a.ID, "at": 1}}}}
			}
			return submit()
		},
	}
	cut.SetAgentRetry(20 * time.Millisecond)
	start := rig.balance()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/fixture/") {
		case "script":
			rig.model.reset(scripts[r.URL.Query().Get("name")])
		case "next":
			gate <- struct{}{}
		case "restart":
			rig.open()
			rig.engine.Settings.Pace = 1
		case "state":
			clips := 0
			for _, tr := range rig.draft().Tracks {
				clips += len(tr.Clips)
			}
			_ = json.NewEncoder(w).Encode(object{"spent": start - rig.balance(), "calls": rig.model.count(), "clips": clips, "shape": rig.shape()})
		default:
			if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
				rig.ui.ServeHTTP(w, r)
				return
			}
			cut.NewServer(rig.engine, "", dist).Handler().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	cmd := exec.CommandContext(ctx, "node", "testdata/agent-browser.cjs", srv.URL, p.ID, shots)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

// TestAgentAdminBrowser needs the built admin site and HH_AGENT_ADMIN=1.
func TestAgentAdminBrowser(t *testing.T) {
	if os.Getenv("HH_AGENT_ADMIN") == "" {
		t.Skip("构建后台并设置 HH_AGENT_ADMIN 后运行")
	}
	rig := newAgentRig(t)
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	cmd := exec.CommandContext(ctx, "node", "testdata/agent-admin.cjs", rig.cloud.URL, os.Getenv("HH_AGENT_SHOTS"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
