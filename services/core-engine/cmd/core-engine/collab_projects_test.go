package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCollabProjectEpisodeAccountSyncAndBundleInstall(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	dir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		PublicURL: "https://studio.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	defer app.Shutdown()

	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	aliceTok, aliceID := registerHelper(t, srv.URL, "alice_director", "AlicePass#2026", "导演Alice")
	bobTok, bobID := registerHelper(t, srv.URL, "bob_artist", "BobPass#2026", "分镜Bob")
	eveTok, _ := registerHelper(t, srv.URL, "eve_outsider", "EvePass#2026", "访客Eve")

	doJSON := func(method, path, tok string, payload any) (int, []byte) {
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s error: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	// 1. Alice creates a project
	code, raw := doJSON(http.MethodPost, "/api/v1/collab/projects", aliceTok, map[string]any{
		"title":         "雪夜破局",
		"totalEpisodes": 10,
		"aspectRatio":   "9:16",
	})
	if code != http.StatusOK {
		t.Fatalf("create project failed: %d %s", code, string(raw))
	}
	var createRes struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	_ = json.Unmarshal(raw, &createRes)
	projID := createRes.Project.ID
	if !strings.HasPrefix(projID, "proj_") {
		t.Fatalf("unexpected project id: %q", projID)
	}

	// 2. Outsider Eve cannot open Alice's project episode (403)
	codeEve, _ := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/open", eveTok, map[string]any{
		"projectId": projID,
		"episodeNo": 2,
	})
	if codeEve != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member opening episode, got %d", codeEve)
	}

	// 3. Alice adds Bob by username (account-based, no invite code!)
	codeAdd, rawAdd := doJSON(http.MethodPost, "/api/v1/collab/projects/members", aliceTok, map[string]any{
		"projectId": projID,
		"username":  "bob_artist",
		"role":      "editor",
	})
	if codeAdd != http.StatusOK {
		t.Fatalf("add project member failed: %d %s", codeAdd, string(rawAdd))
	}

	// 4. Both Alice & Bob open episode 2 and get the exact same roomId & member permissions
	codeOpenA, rawOpenA := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/open", aliceTok, map[string]any{
		"projectId": projID,
		"episodeNo": 2,
	})
	if codeOpenA != http.StatusOK {
		t.Fatalf("alice open episode 2 failed: %d %s", codeOpenA, string(rawOpenA))
	}
	var openResA struct {
		RoomID string `json:"roomId"`
		Room   struct {
			Members map[string]any `json:"members"`
		} `json:"room"`
	}
	_ = json.Unmarshal(rawOpenA, &openResA)

	codeOpenB, rawOpenB := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/open", bobTok, map[string]any{
		"projectId": projID,
		"episodeNo": 2,
	})
	if codeOpenB != http.StatusOK {
		t.Fatalf("bob open episode 2 failed: %d %s", codeOpenB, string(rawOpenB))
	}
	var openResB struct {
		RoomID string `json:"roomId"`
	}
	_ = json.Unmarshal(rawOpenB, &openResB)
	if openResA.RoomID == "" || openResA.RoomID != openResB.RoomID {
		t.Fatalf("expected shared episode roomId, got alice=%q bob=%q", openResA.RoomID, openResB.RoomID)
	}
	if _, ok := openResA.Room.Members[aliceID]; !ok {
		t.Fatalf("expected alice in episode room members")
	}
	if _, ok := openResA.Room.Members[bobID]; !ok {
		t.Fatalf("expected bob in episode room members")
	}

	// 5. Bob runs novel->original adaptation, novel->script adaptation, and pushes script nodes to episode 2 canvas
	codeOrig, rawOrig := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/script", bobTok, map[string]any{
		"projectId": projID,
		"episodeNo": 2,
		"mode":      "adapt_original",
		"novelText": "风雪交加的夜晚，林风推开破庙大门，迎面而来的是十名黑衣刺客。",
	})
	if codeOrig != http.StatusOK {
		t.Fatalf("adapt_original failed: %d %s", codeOrig, string(rawOrig))
	}
	var origRes struct {
		GeneratedText string `json:"generatedText"`
	}
	_ = json.Unmarshal(rawOrig, &origRes)
	if !strings.Contains(origRes.GeneratedText, "原创改编") {
		t.Fatalf("unexpected adapt_original output: %q", origRes.GeneratedText)
	}

	codeScr, rawScr := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/script", bobTok, map[string]any{
		"projectId":    projID,
		"episodeNo":    2,
		"mode":         "adapt_script",
		"originalText": origRes.GeneratedText,
	})
	if codeScr != http.StatusOK {
		t.Fatalf("adapt_script failed: %d %s", codeScr, string(rawScr))
	}
	var scrRes struct {
		GeneratedText string `json:"generatedText"`
	}
	_ = json.Unmarshal(rawScr, &scrRes)
	if !strings.Contains(scrRes.GeneratedText, "场次：") {
		t.Fatalf("expected episode script markers, got %q", scrRes.GeneratedText)
	}

	codePush, rawPush := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/script", bobTok, map[string]any{
		"projectId":  projID,
		"episodeNo":  2,
		"mode":       "push_canvas",
		"scriptText": scrRes.GeneratedText,
	})
	if codePush != http.StatusOK {
		t.Fatalf("push_canvas failed: %d %s", codePush, string(rawPush))
	}

	// Alice reloads episode 2 and verifies Bob's pushed nodes are present in shared episode canvas!
	codeCheck, rawCheck := doJSON(http.MethodPost, "/api/v1/collab/projects/episodes/open", aliceTok, map[string]any{
		"projectId": projID,
		"episodeNo": 2,
	})
	if codeCheck != http.StatusOK {
		t.Fatalf("alice re-open episode 2 failed: %d %s", codeCheck, string(rawCheck))
	}
	var checkRes struct {
		Room struct {
			Nodes map[string]any `json:"nodes"`
		} `json:"room"`
	}
	_ = json.Unmarshal(rawCheck, &checkRes)
	if len(checkRes.Room.Nodes) == 0 {
		t.Fatalf("expected pushed script nodes in shared episode 2 room")
	}

	// 6. Test dedicated asset & skill bundle installer (POST /api/v1/skills/install-bundle)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	manifestRaw, _ := json.Marshal(map[string]any{
		"name":    "花花漫剧专用资产包",
		"version": "2.0.0",
		"skills": []map[string]any{
			{
				"name":           "专用小说改剧本工作流",
				"kind":           "skill",
				"category":       "分镜剧本",
				"purpose":        "从原著小说直接拆出漫剧分镜剧本",
				"usageGuide":     "一键载入当前集画布即可使用",
				"promptTemplate": "输出场次、角色、画面词与台词",
			},
		},
		"characters": []map[string]any{
			{
				"name":         "专包女主·苏清霜",
				"materialTag":  "@material[su_qingshuang]",
				"hair":         "银白长发",
				"eyes":         "冰蓝瞳孔",
				"outfit":       "玄青云纹斗篷",
				"weaponOrProp": "霜华佩剑",
			},
		},
	})
	fw, _ := zw.Create("manifest.json")
	_, _ = fw.Write(manifestRaw)
	imgW, _ := zw.Create("characters/su_qingshuang.png")
	_, _ = imgW.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	part, _ := mw.CreateFormFile("file", "huahua-special-assets.zip")
	_, _ = part.Write(zipBuf.Bytes())
	_ = mw.Close()

	reqBun, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/skills/install-bundle", &mp)
	reqBun.Header.Set("Authorization", "Bearer "+aliceTok)
	reqBun.Header.Set("Content-Type", mw.FormDataContentType())
	respBun, err := http.DefaultClient.Do(reqBun)
	if err != nil {
		t.Fatalf("install-bundle HTTP error: %v", err)
	}
	bunRaw, _ := io.ReadAll(respBun.Body)
	_ = respBun.Body.Close()
	if respBun.StatusCode != http.StatusOK {
		t.Fatalf("install-bundle failed: %d %s", respBun.StatusCode, string(bunRaw))
	}
	var bunRes struct {
		OK     bool `json:"ok"`
		Result struct {
			CharacterCount  int      `json:"characterCount"`
			AssetFiles      []string `json:"assetFiles"`
			InstalledSkills []struct {
				Name string `json:"name"`
			} `json:"installedSkills"`
		} `json:"result"`
	}
	_ = json.Unmarshal(bunRaw, &bunRes)
	if !bunRes.OK || len(bunRes.Result.InstalledSkills) != 1 || bunRes.Result.CharacterCount != 1 || len(bunRes.Result.AssetFiles) != 1 {
		t.Fatalf("unexpected bundle install result: %s", string(bunRaw))
	}
}
