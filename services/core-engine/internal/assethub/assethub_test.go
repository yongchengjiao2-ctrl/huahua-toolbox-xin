package assethub

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetHubImageVoiceUploadVisibilityLocalVaultAndCanvasBridge(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	yingceDir := filepath.Join(dir, "mock-yingce-assets")
	svc.SetYingceAssetsDirs([]string{yingceDir})

	alice := Actor{UserID: "user_alice", Username: "Alice", Role: "member", LoggedIn: true}
	bob := Actor{UserID: "user_bob", Username: "Bob", Role: "member", LoggedIn: true}

	// 1. Seeded starter assets must exist (2 real PNG images + 2 real WAV voices)
	seeded := svc.ListAssets(alice, ListFilter{})
	if len(seeded) < 4 {
		t.Fatalf("expected >=4 seeded starter assets, got %d", len(seeded))
	}
	var seededImg, seededVoice int
	for _, a := range seeded {
		if a.Kind == KindImage {
			seededImg++
			if a.Width <= 0 || a.Height <= 0 {
				t.Fatalf("seeded image missing dimensions: %+v", a)
			}
		} else if a.Kind == KindVoice {
			seededVoice++
			if a.DurationSec <= 0 {
				t.Fatalf("seeded voice missing duration: %+v", a)
			}
		}
	}
	if seededImg < 2 || seededVoice < 2 {
		t.Fatalf("expected >=2 images & >=2 voices, got img=%d voice=%d", seededImg, seededVoice)
	}

	// 2. Upload a PRIVATE ("local") multi-image character asset by Alice -> Bob MUST NOT see it!
	pngA := generateStarterArtworkPNG("character", 640, 480)
	pngB := generateStarterArtworkPNG("scene", 640, 480)
	imgAsset, err := svc.CreateAssetFromUploads(alice, CreateAssetInput{
		Kind:        KindImage,
		Name:        "女主黑化造型三视图",
		Category:    "角色设定",
		Description: "用于第 8 集黑化桥段角色锁定",
		Prompt:      "黑红古风礼服，凌厉眼神，三视图",
		Tags:        []string{"角色三视图", "黑化"},
		Visibility:  VisibilityLocal,
	}, []UploadedMediaFile{
		{Filename: "front.png", MIMEType: "image/png", Data: pngA, RoleLabel: "正面"},
		{Filename: "side.png", MIMEType: "image/png", Data: pngB, RoleLabel: "侧面"},
	})
	if err != nil {
		t.Fatalf("CreateAssetFromUploads image failed: %v", err)
	}
	if imgAsset.Width != 640 || imgAsset.Height != 480 || len(imgAsset.Files) != 2 || !imgAsset.LocalSaved {
		t.Fatalf("unexpected created image asset: %+v", imgAsset)
	}
	if imgAsset.CanvasNodeKind != "character" {
		t.Fatalf("expected auto canvasNodeKind=character, got %q", imgAsset.CanvasNodeKind)
	}
	// Verify local vault auto-saved real files + asset.json for local asset
	if _, err := os.Stat(filepath.Join(imgAsset.LocalVaultPath, "front.png")); err != nil {
		t.Fatalf("expected front.png in local vault %s: %v", imgAsset.LocalVaultPath, err)
	}
	if _, err := os.Stat(filepath.Join(imgAsset.LocalVaultPath, "asset.json")); err != nil {
		t.Fatalf("expected asset.json in local vault: %v", err)
	}

	// Bob MUST NOT see Alice's local private asset
	if _, err := svc.GetAsset(bob, imgAsset.ID); err == nil {
		t.Fatalf("expected Bob to be forbidden from reading Alice's local asset")
	}
	bobList := svc.ListAssets(bob, ListFilter{Kind: KindImage})
	for _, it := range bobList {
		if it.ID == imgAsset.ID {
			t.Fatalf("Alice's local asset leaked into Bob's list")
		}
	}

	// 3. Alice flips her asset to "public" -> Bob can now see it AND save it to his own local vault!
	updated, err := svc.SetVisibility(alice, imgAsset.ID, VisibilityPublic)
	if err != nil || updated.Visibility != VisibilityPublic {
		t.Fatalf("SetVisibility public failed: updated=%+v err=%v", updated, err)
	}
	if _, err := svc.GetAsset(bob, imgAsset.ID); err != nil {
		t.Fatalf("expected Bob to access newly shared public asset: %v", err)
	}
	bobSaved, err := svc.SaveToLocalVault(bob, imgAsset.ID)
	if err != nil || len(bobSaved.SavedFiles) != 2 {
		t.Fatalf("Bob SaveToLocalVault failed: res=%+v err=%v", bobSaved, err)
	}

	// 4. Upload a Voice asset with WAV probing + sampleText
	wavBytes := generateStarterWAV("voice", 2.5)
	voiceAsset, err := svc.CreateAssetFromUploads(alice, CreateAssetInput{
		Kind:        KindVoice,
		Name:        "冷冽剑客男主干声",
		Category:    "克隆参考干声",
		Description: "24kHz 干净男声参考音频",
		Visibility:  VisibilityTeam,
		VoiceMeta: &VoiceMeta{
			Gender:     "男声",
			Style:      "冷冽古风",
			Emotion:    "克制",
			Language:   "中文",
			SampleText: "剑在人在，今夜谁也别想踏出这座城。",
		},
		Tags: []string{"男主", "古风"},
	}, []UploadedMediaFile{
		{Filename: "swordsman.wav", MIMEType: "audio/wav", Data: wavBytes},
	})
	if err != nil {
		t.Fatalf("CreateAssetFromUploads voice failed: %v", err)
	}
	if voiceAsset.DurationSec < 2.4 || voiceAsset.DurationSec > 2.6 || voiceAsset.VoiceMeta.SampleRate != 24000 {
		t.Fatalf("unexpected WAV probe meta: dur=%.2f sr=%d", voiceAsset.DurationSec, voiceAsset.VoiceMeta.SampleRate)
	}

	// 5. Import BOTH multi-image asset & voice asset into Canvas + verify Yingce disk sync!
	var capturedNodes []CanvasImportNode
	var capturedEdges []CanvasImportEdge
	onImport := func(roomID, userID string, nodes []CanvasImportNode, edges []CanvasImportEdge) error {
		capturedNodes = append(capturedNodes, nodes...)
		capturedEdges = append(capturedEdges, edges...)
		return nil
	}

	imgImp, err := svc.ImportAssetToCanvas(bob, CanvasImportRequest{
		AssetID:      imgAsset.ID,
		TargetRoomID: "room-main-studio",
		AnchorX:      200,
		AnchorY:      150,
	}, onImport)
	if err != nil {
		t.Fatalf("ImportAssetToCanvas image failed: %v", err)
	}
	if !imgImp.ImportedToRoom || !imgImp.SyncedToYingce || len(imgImp.Nodes) != 2 || len(imgImp.Edges) != 1 {
		t.Fatalf("unexpected image canvas import result: %+v", imgImp)
	}
	if _, err := os.Stat(imgImp.YingceAssetPath); err != nil {
		t.Fatalf("expected synced image in yingce dir %s: %v", imgImp.YingceAssetPath, err)
	}

	voiceImp, err := svc.ImportAssetToCanvas(bob, CanvasImportRequest{
		AssetID:      voiceAsset.ID,
		TargetRoomID: "room-main-studio",
	}, onImport)
	if err != nil {
		t.Fatalf("ImportAssetToCanvas voice failed: %v", err)
	}
	if len(voiceImp.Nodes) != 1 || voiceImp.Nodes[0].Kind != "audio" || !strings.Contains(voiceImp.Nodes[0].MediaURL, "/api/v1/assets/media/") {
		t.Fatalf("unexpected voice canvas import node: %+v", voiceImp.Nodes)
	}
	if len(capturedNodes) != 3 || len(capturedEdges) != 1 {
		t.Fatalf("expected 3 total imported canvas nodes & 1 edge, got %d / %d", len(capturedNodes), len(capturedEdges))
	}

	// 6. Save from Canvas node back into Asset Hub (data URI round-trip)
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngA)
	fromCanvas, err := svc.CreateAssetFromCanvas(bob, CreateAssetInput{
		Kind:       KindImage,
		Name:       "画布直存场景截图",
		Category:   "场景原画",
		Visibility: VisibilityLocal,
	}, dataURI, "canvas_shot.png")
	if err != nil || fromCanvas.Width != 640 || fromCanvas.Visibility != VisibilityLocal {
		t.Fatalf("CreateAssetFromCanvas failed: %+v err=%v", fromCanvas, err)
	}

	// 7. HTTP multipart upload + Range 206 streaming + ZIP download
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			return alice.UserID, alice.Username, alice.Role, true
		},
		OptionalAuth: func(r *http.Request) (string, string, string, bool) {
			return alice.UserID, alice.Username, alice.Role, true
		},
		OnImportToRoom: onImport,
	})

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", KindVoice)
	_ = mw.WriteField("name", "HTTP上传测试声音")
	_ = mw.WriteField("visibility", VisibilityPublic)
	_ = mw.WriteField("voiceGender", "女声")
	_ = mw.WriteField("voiceSampleText", "你好，欢迎使用花花声音库。")
	part, err := mw.CreateFormFile("files", "demo.wav")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write(wavBytes)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/assets/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload expected 201, got %d body=%s", rr.Code, rr.Body.String())
	}
	var upResp struct {
		OK    bool       `json:"ok"`
		Asset MediaAsset `json:"asset"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil || !upResp.OK || upResp.Asset.ID == "" {
		t.Fatalf("unexpected upload response: %s", rr.Body.String())
	}

	// Test HTTP 206 Partial Content streaming on uploaded WAV
	rangeReq := httptest.NewRequest(http.MethodGet, upResp.Asset.MediaURL, nil)
	rangeReq.Header.Set("Range", "bytes=0-127")
	rangeRR := httptest.NewRecorder()
	mux.ServeHTTP(rangeRR, rangeReq)
	if rangeRR.Code != http.StatusPartialContent || rangeRR.Body.Len() != 128 {
		t.Fatalf("expected 206 with 128 bytes, got status=%d len=%d", rangeRR.Code, rangeRR.Body.Len())
	}

	// Test multi-file ZIP download
	dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/assets/download?id="+imgAsset.ID, nil)
	dlRR := httptest.NewRecorder()
	mux.ServeHTTP(dlRR, dlReq)
	if dlRR.Code != http.StatusOK || dlRR.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("expected 200 application/zip, got %d %s", dlRR.Code, dlRR.Header().Get("Content-Type"))
	}
}
