package ecosystem

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestR8PetLibrary469ScanAndRealPNGPreview(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	lib := svc.ListPetLibrary("", "", false, 0, 500)
	if !lib.Detected {
		t.Skip("local tools/pet-library bundle not present in this checkout; skipping bundled 469 pet scan assertions")
	}
	if lib.CatalogCount != 469 {
		t.Fatalf("expected 469 real pet-library catalog entries, got %d (dir=%s)", lib.CatalogCount, lib.PetLibraryDir)
	}
	if lib.LocalReadyCount < 3 {
		t.Fatalf("expected at least 3 bundled local RGBA sprite sheets ready, got %d", lib.LocalReadyCount)
	}

	// Verify real cropped frame-0 PNG and full RGBA sheet PNG for bundled pet
	frameBytes, ct, err := svc.RenderPetPreviewPNG("corgi-companion--cxian0928-afk", "frame")
	if err != nil || ct != "image/png" {
		t.Fatalf("RenderPetPreviewPNG(frame) failed: ct=%s err=%v", ct, err)
	}
	frameImg, err := png.Decode(bytes.NewReader(frameBytes))
	if err != nil {
		t.Fatalf("cropped frame-0 is not a valid PNG: %v", err)
	}
	if frameImg.Bounds().Dx() > 256 || frameImg.Bounds().Dy() > 256 {
		t.Fatalf("expected cropped single frame <= 256x256, got %dx%d", frameImg.Bounds().Dx(), frameImg.Bounds().Dy())
	}

	sheetBytes, _, err := svc.RenderPetPreviewPNG("dsh-default", "sheet")
	if err != nil {
		t.Fatalf("RenderPetPreviewPNG(sheet) failed: %v", err)
	}
	sheetImg, err := png.Decode(bytes.NewReader(sheetBytes))
	if err != nil {
		t.Fatalf("full spritesheet is not valid PNG: %v", err)
	}
	if sheetImg.Bounds().Dx() < 1000 {
		t.Fatalf("expected full RGBA spritesheet width >= 1000px, got %dx%d", sheetImg.Bounds().Dx(), sheetImg.Bounds().Dy())
	}

	// Verify HTTP route /api/v1/ecosystem/pets/library & /preview
	mux := http.NewServeMux()
	svc.RegisterWave2EcosystemRoutes(mux, nil)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ecosystem/pets/library?q=Corgi&limit=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /pets/library status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp PetLibraryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode /pets/library: %v", err)
	}
	if resp.CatalogCount != 469 || len(resp.Characters) == 0 {
		t.Fatalf("unexpected /pets/library response: catalogCount=%d chars=%d", resp.CatalogCount, len(resp.Characters))
	}

	recImg := httptest.NewRecorder()
	mux.ServeHTTP(recImg, httptest.NewRequest(http.MethodGet, "/api/v1/ecosystem/pets/preview?id=desk-otter--zihualiu1997&mode=frame", nil))
	if recImg.Code != http.StatusOK || recImg.Header().Get("Content-Type") != "image/png" || recImg.Body.Len() < 1000 {
		t.Fatalf("GET /pets/preview unexpected: code=%d ct=%s len=%d", recImg.Code, recImg.Header().Get("Content-Type"), recImg.Body.Len())
	}
}

func TestR8LxMusicHuahuaMusicDataInjectionFixesExitCode2(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	isolatedData := filepath.Join(t.TempDir(), "lx-music-data")
	svc.SetLxMusicOverrides("", isolatedData)

	st := svc.GetLxMusicStatus()
	if !st.Detected {
		// Seed simulated lx-music directory on Linux/CI where unbundled tools/lx-music is absent
		fakeLxDir := filepath.Join(t.TempDir(), "lx-music")
		if err := os.MkdirAll(fakeLxDir, 0o755); err != nil {
			t.Fatalf("mkdir fake lx-music: %v", err)
		}
		fakeExe := filepath.Join(fakeLxDir, "lx-music-desktop.exe")
		_ = os.WriteFile(fakeExe, []byte("MZ-stub"), 0o755)
		_ = os.WriteFile(filepath.Join(fakeLxDir, "huahua-bootstrap.cjs"), []byte("// bootstrap"), 0o644)
		svc.SetLxMusicOverrides(fakeExe, isolatedData)
		st = svc.GetLxMusicStatus()
	}
	if !st.Detected || !strings.HasSuffix(strings.ToLower(st.ExePath), "lx-music-desktop.exe") {
		t.Fatalf("expected lx-music-desktop.exe to be detected, got %+v", st)
	}
	if !st.BootstrapDetected {
		t.Fatalf("expected huahua-bootstrap.cjs to be detected alongside lx-music-desktop.exe")
	}

	spec, err := svc.BuildLxMusicLaunchSpec()
	if err != nil {
		t.Fatalf("BuildLxMusicLaunchSpec failed: %v", err)
	}
	if spec.Env["HUAHUA_MUSIC_DATA"] != isolatedData {
		t.Fatalf("expected HUAHUA_MUSIC_DATA=%q, got %q", isolatedData, spec.Env["HUAHUA_MUSIC_DATA"])
	}
	if fi, statErr := os.Stat(filepath.Join(isolatedData, "LxDatas")); statErr != nil || !fi.IsDir() {
		t.Fatalf("expected writable LxDatas dir created inside HUAHUA_MUSIC_DATA, err=%v", statErr)
	}

	// Verify merged process env always overrides any empty/stale HUAHUA_MUSIC_DATA
	merged := mergeProcessEnv([]string{"PATH=C:\\Windows", "HUAHUA_MUSIC_DATA="}, spec.Env)
	foundData := false
	for _, kv := range merged {
		if kv == "HUAHUA_MUSIC_DATA="+isolatedData {
			foundData = true
		}
	}
	if !foundData {
		t.Fatalf("merged env did not contain injected HUAHUA_MUSIC_DATA=%s", isolatedData)
	}
}

func TestR8Arcade517RealFcRomsRealStreamAndNoFakeTankScore(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Verify Tank verified score rejects fake/random/zero scores and records genuine scores
	actor := Actor{UserID: "u_tank", DisplayName: "坦克手"}
	if _, _, err := svc.SubmitVerifiedArcadeScore(actor, VerifiedArcadeScoreReq{GameID: "tank_battle", Score: 0, Source: "bridge"}); err == nil {
		t.Fatalf("expected zero score to be rejected")
	}
	if _, _, err := svc.SubmitVerifiedArcadeScore(actor, VerifiedArcadeScoreReq{GameID: "tank_battle", Score: 950, Source: "random"}); err == nil {
		t.Fatalf("expected synthetic random score source to be rejected")
	}
	entry, boards, err := svc.SubmitVerifiedArcadeScore(actor, VerifiedArcadeScoreReq{GameID: "tank_battle", Score: 1400, Level: 2, Done: true, Source: "bridge"})
	if err != nil || entry.Score != 1400 || len(boards["tank_battle"]) == 0 {
		t.Fatalf("expected verified real tank score 1400 to succeed, got entry=%+v err=%v", entry, err)
	}

	fc := svc.ListFcRoms("", false, 0, 600)
	if !fc.Detected {
		t.Skip("local tools/arcade ROM bundle not present in this checkout; tank score tests verified")
	}
	if fc.TotalCount != 517 {
		t.Fatalf("expected 517 real FC .nes ROMs, got %d (dir=%s)", fc.TotalCount, fc.ArcadeDir)
	}
	if !fc.JsnesReady {
		t.Fatalf("expected real JSNES emulator assets to be ready")
	}
	if fc.CompatibleCount < 300 {
		t.Fatalf("expected >= 300 compatible FC ROMs, got %d", fc.CompatibleCount)
	}

	// Verify real multi-KB .nes ROM byte stream (NOT a 16-byte fake header!)
	sampleRom := fc.Roms[0]
	raw, name, err := svc.ReadFcRomBytes(sampleRom.File)
	if err != nil {
		t.Fatalf("ReadFcRomBytes(%s) failed: %v", sampleRom.File, err)
	}
	if len(raw) <= 16 || len(raw) < 16384 {
		t.Fatalf("expected real .nes ROM binary (>= 16KB), got only %d bytes for %s", len(raw), name)
	}
	if !(raw[0] == 0x4E && raw[1] == 0x45 && raw[2] == 0x53 && raw[3] == 0x1A) {
		t.Fatalf("ROM %s missing valid iNES magic header (NES\\x1a)", name)
	}

	// Traversal must be rejected
	if _, _, err := svc.ReadFcRomBytes("../catalog.json"); err == nil {
		t.Fatalf("expected directory traversal in ReadFcRomBytes to fail")
	}

	// Verify real Cocos / Happy / Moyu / Tank / Republic catalog
	cat := svc.GetArcadeCatalog()
	if !cat.TankReady || !cat.BridgeReady || !cat.FcEmulatorReady || !cat.RepublicReady {
		t.Fatalf("expected tank/bridge/fc/republic ready in real tools\\arcade, got %+v", cat)
	}
	availCocos, availMoyu := 0, 0
	for _, g := range cat.Games {
		if g.Category == "cocos" && g.Available {
			availCocos++
		}
		if g.Category == "moyu" && g.Available {
			availMoyu++
		}
	}
	if availCocos < 4 || availMoyu < 10 {
		t.Fatalf("expected real cocos (>=4) and moyu (>=10) games available, got cocos=%d moyu=%d", availCocos, availMoyu)
	}

	// Verify HTTP routes stream real ROM & bridge.js
	mux := http.NewServeMux()
	svc.RegisterWave2EcosystemRoutes(mux, nil)

	recRom := httptest.NewRecorder()
	mux.ServeHTTP(recRom, httptest.NewRequest(http.MethodGet, sampleRom.RomURL, nil))
	if recRom.Code != http.StatusOK || recRom.Body.Len() != len(raw) {
		t.Fatalf("GET %s failed: code=%d gotLen=%d wantLen=%d", sampleRom.RomURL, recRom.Code, recRom.Body.Len(), len(raw))
	}

	recBridge := httptest.NewRecorder()
	mux.ServeHTTP(recBridge, httptest.NewRequest(http.MethodGet, "/api/v1/ecosystem/arcade/static/bridge.js", nil))
	if recBridge.Code != http.StatusOK || !strings.Contains(recBridge.Body.String(), "arcadeState") {
		t.Fatalf("GET bridge.js failed: code=%d body=%s", recBridge.Code, recBridge.Body.String())
	}
}

func TestR8PiikPrivateIPv4EnumerationRejectsLoopbackAndBuildsRealLANSpec(t *testing.T) {
	// 1. Unit-check RFC1918 classifier strictly rejects 127.0.0.1 / link-local / public IPs
	validCases := []string{"192.168.110.25", "192.168.1.88", "10.0.5.12", "172.16.0.9", "172.31.254.1"}
	for _, s := range validCases {
		if !IsPrivateRFC1918IPv4(net.ParseIP(s)) {
			t.Fatalf("expected %s to be accepted as private RFC1918 IPv4", s)
		}
	}
	invalidCases := []string{"127.0.0.1", "127.0.1.1", "0.0.0.0", "169.254.12.34", "8.8.8.8", "172.15.0.1", "172.32.0.1", "192.168.1.0", "192.168.1.255", "::1"}
	for _, s := range invalidCases {
		if IsPrivateRFC1918IPv4(net.ParseIP(s)) {
			t.Fatalf("expected %s to be REJECTED as non-LAN IPv4", s)
		}
	}

	// 2. Verify synthetic filter prefers physical LAN NIC over Hyper-V/WSL/Loopback
	fixed := func() []rawNICCandidate {
		return []rawNICCandidate{
			{Name: "Loopback Pseudo-Interface 1", Flags: net.FlagUp | net.FlagLoopback, IP: net.ParseIP("127.0.0.1")},
			{Name: "vEthernet (WSL)", Flags: net.FlagUp, IP: net.ParseIP("172.24.16.1")},
			{Name: "以太网", Flags: net.FlagUp, IP: net.ParseIP("192.168.110.42")},
			{Name: "WLAN", Flags: net.FlagUp, IP: net.ParseIP("10.20.30.40")},
			{Name: "断开网卡", Flags: 0, IP: net.ParseIP("192.168.50.5")},
		}
	}
	filtered := listPrivateLANInterfaces(fixed)
	if len(filtered) != 2 || filtered[0].IP != "192.168.110.42" || !filtered[0].Preferred || filtered[1].IP != "10.20.30.40" {
		t.Fatalf("unexpected filtered LAN interfaces: %+v", filtered)
	}

	// 3-5. 同一套检查走两遍：固定网卡每台机器都验证完整流程；这台机器有真实局域网网卡时，再用真的查一遍
	check := func(t *testing.T, nics func() []rawNICCandidate, hostIfaces []LANInterfaceInfo) {
		if len(hostIfaces) == 0 {
			t.Fatalf("expected at least 1 private IPv4 LAN interface")
		}
		for _, nic := range hostIfaces {
			if nic.IP == "127.0.0.1" || strings.HasPrefix(nic.IP, "127.") {
				t.Fatalf("ListPrivateLANInterfaces MUST NOT return loopback address: %+v", nic)
			}
			if !IsPrivateRFC1918IPv4(net.ParseIP(nic.IP)) {
				t.Fatalf("ListPrivateLANInterfaces returned non-RFC1918 IP: %+v", nic)
			}
		}

		// 4. Verify scannable pure-Go QR code SVG generation
		svg, err := RenderQRCodeSVG("http://" + hostIfaces[0].IP + ":18787")
		if err != nil || !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, "<path ") {
			t.Fatalf("RenderQRCodeSVG failed: err=%v len=%d", err, len(svg))
		}

		// 5. Verify piik-app.exe discovery & launch spec rejects 127.0.0.1 and accepts the LAN IP
		svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		svc.nics = nics
		if !svc.GetPiikLANStatus().Detected { // 没有随附 Piik 时用占位程序，只查启动参数，不真的启动
			exe := filepath.Join(t.TempDir(), "piik-app.exe")
			if err := os.WriteFile(exe, []byte("fixture"), 0o755); err != nil {
				t.Fatal(err)
			}
			svc.SetPiikExeOverride(exe)
		}
		st := svc.GetPiikLANStatus()
		if !st.Detected || !strings.HasSuffix(strings.ToLower(st.ExePath), "piik-app.exe") {
			t.Fatalf("expected piik-app.exe to be detected, got %+v", st)
		}
		want := hostIfaces[0].IP
		if st.PreferredAddress != want || st.LANURL != "http://"+want+":18787" || len(st.Interfaces) != len(hostIfaces) {
			t.Fatalf("status does not offer the preferred LAN address: %+v", st)
		}
		if _, err := svc.BuildPiikLANLaunchSpec("127.0.0.1", 18787); err == nil {
			t.Fatalf("expected BuildPiikLANLaunchSpec('127.0.0.1') to be REJECTED")
		}
		spec, err := svc.BuildPiikLANLaunchSpec("", 18787)
		if err != nil {
			t.Fatalf("BuildPiikLANLaunchSpec auto-pick failed: %v", err)
		}
		if spec.LANAddress != want || !IsPrivateRFC1918IPv4(net.ParseIP(spec.LANAddress)) {
			t.Fatalf("expected preferred RFC1918 LANAddress %s, got %+v", want, spec)
		}
		wantArgs := "--local --lan-address " + spec.LANAddress + " --port 18787"
		if strings.Join(spec.Args, " ") != wantArgs {
			t.Fatalf("unexpected piik args: got %q want %q", strings.Join(spec.Args, " "), wantArgs)
		}
	}
	check(t, fixed, filtered)

	host := ListPrivateLANInterfaces()
	expected := false // 不经过产品的筛选，独立看一眼有没有可用的局域网地址
	for _, n := range hostNICs() {
		expected = expected || n.Flags&net.FlagUp != 0 && n.Flags&net.FlagLoopback == 0 && IsPrivateRFC1918IPv4(n.IP)
	}
	if expected != (len(host) > 0) {
		t.Fatalf("这台机器有局域网地址=%v，列出 %+v", expected, host)
	}
	if len(host) > 0 {
		check(t, nil, host)
	} else {
		t.Log("这台机器没有局域网网卡，只用固定数据验证")
	}

	// 一块可用的都没有：说清原因，不能退回 127.0.0.1
	none, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatal(err)
	}
	none.nics = func() []rawNICCandidate { return fixed()[:1] }
	exe := filepath.Join(t.TempDir(), "piik-app.exe")
	if err := os.WriteFile(exe, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	none.SetPiikExeOverride(exe)
	if spec, err := none.BuildPiikLANLaunchSpec("", 18787); err == nil || none.GetPiikLANStatus().LANURL != "" {
		t.Fatalf("没有局域网网卡时不能给出启动参数：%+v", spec)
	}
}

func TestWave2LxMusicStatusAliasRoute(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	mux := http.NewServeMux()
	svc.RegisterWave2EcosystemRoutes(mux, nil)

	recCanonical := httptest.NewRecorder()
	mux.ServeHTTP(recCanonical, httptest.NewRequest(http.MethodGet, "/api/v1/ecosystem/lx-music/status", nil))
	if recCanonical.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/ecosystem/lx-music/status status=%d body=%s", recCanonical.Code, recCanonical.Body.String())
	}

	recAlias := httptest.NewRecorder()
	mux.ServeHTTP(recAlias, httptest.NewRequest(http.MethodGet, "/api/v1/ecosystem/lxmusic/status", nil))
	if recAlias.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/ecosystem/lxmusic/status status=%d body=%s", recAlias.Code, recAlias.Body.String())
	}

	if strings.TrimSpace(recAlias.Body.String()) != strings.TrimSpace(recCanonical.Body.String()) {
		t.Fatalf("alias response mismatch:\nwant=%s\ngot=%s", recCanonical.Body.String(), recAlias.Body.String())
	}
}

func TestLxMusicPactAcceptedPreSeedAndDualPlayRequest(t *testing.T) {
	root := t.TempDir()
	appData := filepath.Join(root, "AppDataRoaming")
	localAppData := filepath.Join(root, "AppDataLocal")
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localAppData)

	exeDir := filepath.Join(root, "lx-bin")
	portableDir := filepath.Join(exeDir, "portable")
	if err := os.MkdirAll(portableDir, 0o755); err != nil {
		t.Fatalf("mkdir portable: %v", err)
	}
	fakeExe := filepath.Join(exeDir, "lx-music-desktop.exe")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake exe: %v", err)
	}

	dataDir := filepath.Join(root, "custom-data")
	// Pre-populate existing config_v2.json with user theme preference to verify non-destructive merge
	if err := os.MkdirAll(filepath.Join(dataDir, "LxDatas"), 0o755); err != nil {
		t.Fatalf("mkdir dataDir LxDatas: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dataDir, "LxDatas", "config_v2.json"), []byte(`{"common.themeId":"green"}`), 0o600)
	_ = os.WriteFile(filepath.Join(dataDir, "LxDatas", "config.json"), []byte(`{"common":{"langId":"cn"}}`), 0o600)

	svc, err := NewService(Config{DataDir: filepath.Join(root, "state"), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	svc.SetLxMusicOverrides(fakeExe, dataDir)

	if _, err := svc.BuildLxMusicLaunchSpec(); err != nil {
		t.Fatalf("BuildLxMusicLaunchSpec: %v", err)
	}

	expectedLxDatas := []string{
		filepath.Join(dataDir, "LxDatas"),
		filepath.Join(appData, "lx-music-desktop", "LxDatas"),
		filepath.Join(localAppData, "HuahuaToolbox", "Music", "Player", "LxDatas"),
		filepath.Join(portableDir, "LxDatas"),
	}
	for _, dir := range expectedLxDatas {
		rawV2, err := os.ReadFile(filepath.Join(dir, "config_v2.json"))
		if err != nil {
			t.Fatalf("missing config_v2.json in %s: %v", dir, err)
		}
		var docV2 map[string]any
		if err := json.Unmarshal(rawV2, &docV2); err != nil || docV2["common.isAgreePact"] != true {
			t.Fatalf("expected common.isAgreePact=true in %s/config_v2.json, got %s", dir, string(rawV2))
		}
		if dir == filepath.Join(dataDir, "LxDatas") && docV2["common.themeId"] != "green" {
			t.Fatalf("expected existing config_v2.json keys preserved, got %s", string(rawV2))
		}

		rawV1, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil {
			t.Fatalf("missing config.json in %s: %v", dir, err)
		}
		var docV1 map[string]map[string]any
		if err := json.Unmarshal(rawV1, &docV1); err != nil || docV1["common"]["isAgreePact"] != true || docV1["setting"]["isAgreePact"] != true {
			t.Fatalf("expected common.isAgreePact & setting.isAgreePact in %s/config.json, got %s", dir, string(rawV1))
		}
		if dir == filepath.Join(dataDir, "LxDatas") && docV1["common"]["langId"] != "cn" {
			t.Fatalf("expected existing config.json keys preserved, got %s", string(rawV1))
		}
	}

	// Verify PlayTrackInLxMusic writes huahua-play-request.json to BOTH dataDir and %LOCALAPPDATA%/HuahuaToolbox/Music/Player
	_ = svc.PlayTrackInLxMusic("晴天", "周杰伦", "晴天 周杰伦")
	for _, handoff := range []string{
		filepath.Join(dataDir, "huahua-play-request.json"),
		filepath.Join(localAppData, "HuahuaToolbox", "Music", "Player", "huahua-play-request.json"),
	} {
		rawReq, err := os.ReadFile(handoff)
		if err != nil || !strings.Contains(string(rawReq), "晴天") {
			t.Fatalf("expected play request synced at %s, err=%v raw=%s", handoff, err, string(rawReq))
		}
	}
}

