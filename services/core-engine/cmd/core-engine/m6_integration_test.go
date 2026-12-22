package main

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestM6_CloudToLocal_OfflineLease_EndToEnd(t *testing.T) {
	serverApp, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		PublicURL: "https://studio.huahua.example",
	})
	if err != nil {
		t.Fatalf("build server app: %v", err)
	}
	t.Cleanup(serverApp.Shutdown)
	cloudSrv := httptest.NewServer(serverApp.Handler)
	defer cloudSrv.Close()

	localApp, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("build local app: %v", err)
	}
	t.Cleanup(localApp.Shutdown)
	localSrv := httptest.NewServer(localApp.Handler)
	defer localSrv.Close()

	// 1. Unauthenticated GET /api/v1/membership/lease on server must return 401
	resUnauth, err := http.Get(cloudSrv.URL + "/api/v1/membership/lease")
	if err != nil {
		t.Fatalf("unauth lease request: %v", err)
	}
	resUnauth.Body.Close()
	if resUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated server lease, got %d", resUnauth.StatusCode)
	}

	// 2. Local mode must refuse to mint cloud leases on GET /api/v1/membership/lease
	resLocalMint, err := http.Get(localSrv.URL + "/api/v1/membership/lease")
	if err != nil {
		t.Fatalf("local mint request: %v", err)
	}
	resLocalMint.Body.Close()
	if resLocalMint.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when local mode attempts to mint lease, got %d", resLocalMint.StatusCode)
	}

	// 3. Bootstrap official admin + register traveler_pro on cloud server, activate Studio Flagship via admin redeem card
	adminTok, _ := bootstrapAdminHelper(t, serverApp, cloudSrv.URL, "cloud_root", "Password123!")

	// Pin official server Ed25519 trust root on local engine (P0-06: TOFU self-trust is strictly disabled!)
	if err := localApp.Membership.SetTrustedLeasePublicKey(serverApp.Membership.LeasePublicKeyHex()); err != nil {
		t.Fatalf("pin official lease public key on local engine: %v", err)
	}
	localMachineID := localApp.Licensing.HostIdentity().MachineID

	regUserBody := `{"username":"traveler_pro","password":"Password123!","displayName":"出差导演阿泽"}`
	respUser, err := http.Post(cloudSrv.URL+"/api/v1/auth/register", "application/json", strings.NewReader(regUserBody))
	if err != nil {
		t.Fatalf("register traveler: %v", err)
	}
	var userAuth struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(respUser.Body).Decode(&userAuth)
	respUser.Body.Close()

	// Admin generates Studio Flagship redeem code, user redeems it
	genReq, _ := http.NewRequest(http.MethodPost, cloudSrv.URL+"/api/v1/membership/redeem/generate",
		strings.NewReader(`{"points":500,"planId":"studio_flagship","note":"M6旗舰离线租约测试"}`))
	genReq.Header.Set("Authorization", "Bearer "+adminTok)
	genReq.Header.Set("Content-Type", "application/json")
	genResp, err := http.DefaultClient.Do(genReq)
	if err != nil {
		t.Fatalf("generate redeem code: %v", err)
	}
	var genOut struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(genResp.Body).Decode(&genOut)
	genResp.Body.Close()

	redReq, _ := http.NewRequest(http.MethodPost, cloudSrv.URL+"/api/v1/membership/redeem",
		strings.NewReader(`{"code":"`+genOut.Code+`"}`))
	redReq.Header.Set("Authorization", "Bearer "+userAuth.Token)
	redReq.Header.Set("Content-Type", "application/json")
	redResp, err := http.DefaultClient.Do(redReq)
	if err != nil || redResp.StatusCode != http.StatusOK {
		t.Fatalf("redeem studio plan failed: err=%v status=%d", err, redResp.StatusCode)
	}
	redResp.Body.Close()

	// 4. Authenticated traveler fetches machine-bound signed OfflineLease from cloud server
	leaseReq, _ := http.NewRequest(http.MethodGet, cloudSrv.URL+"/api/v1/membership/lease?machineId="+localMachineID, nil)
	leaseReq.Header.Set("Authorization", "Bearer "+userAuth.Token)
	leaseResp, err := http.DefaultClient.Do(leaseReq)
	if err != nil {
		t.Fatalf("fetch cloud lease: %v", err)
	}
	defer leaseResp.Body.Close()
	if leaseResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(leaseResp.Body)
		t.Fatalf("expected 200 on cloud lease, got %d: %s", leaseResp.StatusCode, string(raw))
	}
	var leaseData struct {
		OK        bool                          `json:"ok"`
		Lease     membership.SignedOfflineLease `json:"lease"`
		Token     string                        `json:"token"`
		PublicKey string                        `json:"publicKey"`
	}
	if err := json.NewDecoder(leaseResp.Body).Decode(&leaseData); err != nil {
		t.Fatalf("decode lease response: %v", err)
	}
	if leaseData.Lease.Tier != membership.TierStudioPro ||
		leaseData.Lease.Username != "traveler_pro" ||
		leaseData.Lease.DiscountBps != 7500 ||
		leaseData.Lease.MaxConcurrentTasks != 32 ||
		leaseData.Lease.MaxCollabEditors != 50 ||
		leaseData.Lease.ExpiresAt-leaseData.Lease.IssuedAt != 30*86400 {
		t.Fatalf("unexpected cloud lease payload: %+v", leaseData.Lease)
	}

	// 5. Attempt tampered import on local engine -> must reject with 403 Forbidden
	tampered := leaseData.Lease
	tampered.DiscountBps = 1000
	tamperBody, _ := json.Marshal(map[string]any{
		"lease":     tampered,
		"publicKey": leaseData.PublicKey,
	})
	tamperResp, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", bytes.NewReader(tamperBody))
	if err != nil {
		t.Fatalf("post tampered lease: %v", err)
	}
	tamperResp.Body.Close()
	if tamperResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on tampered lease import, got %d", tamperResp.StatusCode)
	}

	// 6. Import genuine cloud lease into local engine -> succeeds & activates offline Studio Flagship benefits!
	validBody, _ := json.Marshal(map[string]any{
		"lease":     leaseData.Lease,
		"publicKey": leaseData.PublicKey,
	})
	impResp, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", bytes.NewReader(validBody))
	if err != nil {
		t.Fatalf("post valid lease: %v", err)
	}
	defer impResp.Body.Close()
	if impResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(impResp.Body)
		t.Fatalf("expected 200 on valid lease import, got %d: %s", impResp.StatusCode, string(raw))
	}

	// Shut down cloud server completely to prove 100% offline operation!
	cloudSrv.Close()

	stateResp, err := http.Get(localSrv.URL + "/api/v1/membership/state")
	if err != nil {
		t.Fatalf("query offline local state: %v", err)
	}
	defer stateResp.Body.Close()
	var localState struct {
		Plan         membership.MembershipPlan      `json:"plan"`
		OfflineLease *membership.SignedOfflineLease `json:"offlineLease"`
	}
	if err := json.NewDecoder(stateResp.Body).Decode(&localState); err != nil {
		t.Fatalf("decode local state: %v", err)
	}
	if localState.Plan.ID != membership.TierStudioPro || localState.Plan.DiscountBps != 7500 || localState.Plan.MaxCollabEditors != 50 {
		t.Fatalf("offline studio plan not active on local engine: %+v", localState.Plan)
	}
	if localState.OfflineLease == nil || localState.OfflineLease.Username != "traveler_pro" {
		t.Fatalf("expected cached offlineLease for traveler_pro, got %+v", localState.OfflineLease)
	}

	// Verify local credit consumption enjoys 7.5折 Studio discount offline (10 base pts * 75% = 7.5 reserved pts = 7,500,000 micros)
	consumeResp, err := http.Post(localSrv.URL+"/api/v1/membership/consume-demo", "application/json",
		strings.NewReader(`{"scene":"canvas_ai_gen","simulateFail":false}`))
	if err != nil {
		t.Fatalf("offline consume demo: %v", err)
	}
	defer consumeResp.Body.Close()
	var consumeOut struct {
		Reservation membership.BillingReservation `json:"reservation"`
	}
	_ = json.NewDecoder(consumeResp.Body).Decode(&consumeOut)
	if consumeOut.Reservation.ReservedMicros != 7_500_000 {
		t.Fatalf("expected 7.5 pts (7500000 micros) reserved under Studio 7.5折 offline lease, got %d", consumeOut.Reservation.ReservedMicros)
	}
}

func TestM6_OfflineLease_AllThreeAdversarialVectorsReturn403(t *testing.T) {
	// Set up legitimate cloud server & fresh unpinned local client engine
	cloudApp, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		PublicURL: "https://official-cloud.huahua.pro",
	})
	if err != nil {
		t.Fatalf("build cloud app: %v", err)
	}
	t.Cleanup(cloudApp.Shutdown)
	cloudSrv := httptest.NewServer(cloudApp.Handler)
	defer cloudSrv.Close()

	localApp, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("build local app: %v", err)
	}
	t.Cleanup(localApp.Shutdown)
	localSrv := httptest.NewServer(localApp.Handler)
	defer localSrv.Close()

	// 0. Before TOFU: Attack Vector C1 (unpinned engine, no HUAHUA_LEASE_SECRET, attacker posts HMAC-SHA256 + sharedSecret in body) -> MUST return 403!
	now := time.Now().UTC()
	hmacPayload := membership.OfflineLeasePayload{
		LeaseID:            "lease_evil_hmac",
		Issuer:             "https://evil-hmac.attacker.io",
		Alg:                membership.LeaseAlgHMAC256,
		KeyID:              "hmac_evil",
		UserID:             "usr_evil",
		Username:           "evil_hacker",
		Tier:               membership.TierStudioPro,
		PlanName:           "团队旗舰工作室版",
		DiscountBps:        7500,
		MaxConcurrentTasks: 32,
		MaxCollabEditors:   50,
		IssuedAt:           now.Unix(),
		ExpiresAt:          now.Add(24 * time.Hour).Unix(),
		IssuedAtISO:        now.Format(time.RFC3339),
		ExpiresAtISO:       now.Add(24 * time.Hour).Format(time.RFC3339),
	}
	hmacBytes, _ := json.Marshal(hmacPayload)
	mac := hmac.New(sha256.New, []byte("attacker-injected-secret"))
	_, _ = mac.Write(hmacBytes)
	hmacSig := mac.Sum(nil)
	hmacToken := "HHL1." + base64.RawURLEncoding.EncodeToString(hmacBytes) + "." + base64.RawURLEncoding.EncodeToString(hmacSig)

	vecC1Body := `{"token":"` + hmacToken + `","sharedSecret":"attacker-injected-secret"}`
	respC1, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", strings.NewReader(vecC1Body))
	if err != nil {
		t.Fatalf("post vector C1: %v", err)
	}
	respC1.Body.Close()
	if respC1.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector C1 failed: expected 403 Forbidden on self-supplied sharedSecret HMAC lease, got %d", respC1.StatusCode)
	}

	// Perform legitimate import after configuring official trust root & binding local MachineID (P0-06)
	if err := localApp.Membership.SetTrustedLeasePublicKey(cloudApp.Membership.LeasePublicKeyHex()); err != nil {
		t.Fatalf("pin official lease public key on localApp: %v", err)
	}
	localMachineID := localApp.Licensing.HostIdentity().MachineID

	regResp, err := http.Post(cloudSrv.URL+"/api/v1/auth/register", "application/json",
		strings.NewReader(`{"username":"normal_user","password":"Password123!","displayName":"Normal"}`))
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	var authOut struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&authOut)
	regResp.Body.Close()

	leaseReq, _ := http.NewRequest(http.MethodGet, cloudSrv.URL+"/api/v1/membership/lease?machineId="+localMachineID, nil)
	leaseReq.Header.Set("Authorization", "Bearer "+authOut.Token)
	leaseResp, err := http.DefaultClient.Do(leaseReq)
	if err != nil {
		t.Fatalf("get legit lease: %v", err)
	}
	var legitLeaseResp struct {
		Lease     membership.SignedOfflineLease `json:"lease"`
		PublicKey string                        `json:"publicKey"`
	}
	_ = json.NewDecoder(leaseResp.Body).Decode(&legitLeaseResp)
	leaseResp.Body.Close()

	legitImportBytes, _ := json.Marshal(map[string]any{
		"lease":     legitLeaseResp.Lease,
		"publicKey": legitLeaseResp.PublicKey,
	})
	impOk, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", bytes.NewReader(legitImportBytes))
	if err != nil || impOk.StatusCode != http.StatusOK {
		t.Fatalf("legit pinned machine-bound import failed: err=%v status=%d", err, impOk.StatusCode)
	}
	impOk.Body.Close()

	// Mint rogue Ed25519 studio_flagship lease with attacker's own keypair and DIFFERENT issuer
	roguePub, roguePriv, _ := ed25519.GenerateKey(rand.Reader)
	rogueKeySum := sha256.Sum256(roguePub)
	roguePayload := hmacPayload
	roguePayload.Alg = membership.LeaseAlgEd25519
	roguePayload.Issuer = "https://brand-new-issuer.attacker.net"
	roguePayload.KeyID = hex.EncodeToString(rogueKeySum[:8])
	roguePayloadBytes, _ := json.Marshal(roguePayload)
	rogueSig := ed25519.Sign(roguePriv, roguePayloadBytes)
	rogueToken := "HHL1." + base64.RawURLEncoding.EncodeToString(roguePayloadBytes) + "." + base64.RawURLEncoding.EncodeToString(rogueSig)
	roguePubHex := hex.EncodeToString(roguePub)

	// 1. Attack Vector A: Change `issuer` after TOFU with rogue Ed25519 key -> MUST return 403 Forbidden!
	vecABody := `{"token":"` + rogueToken + `","publicKey":"` + roguePubHex + `"}`
	respA, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", strings.NewReader(vecABody))
	if err != nil {
		t.Fatalf("post vector A: %v", err)
	}
	respA.Body.Close()
	if respA.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector A failed: expected 403 Forbidden when changing issuer after TOFU, got %d", respA.StatusCode)
	}

	// 2. Attack Vector B1: Pass `"trustNewPublicKey": true` in `/lease/import` body -> MUST return 403 Forbidden!
	vecB1Body := `{"token":"` + rogueToken + `","publicKey":"` + roguePubHex + `","trustNewPublicKey":true}`
	respB1, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", strings.NewReader(vecB1Body))
	if err != nil {
		t.Fatalf("post vector B1: %v", err)
	}
	respB1.Body.Close()
	if respB1.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector B1 failed: expected 403 Forbidden when passing trustNewPublicKey:true in import, got %d", respB1.StatusCode)
	}

	// 3. Attack Vector C2: Pass HMAC-SHA256 lease when Ed25519 key is pinned -> MUST return 403 Forbidden!
	respC2, err := http.Post(localSrv.URL+"/api/v1/membership/lease/import", "application/json", strings.NewReader(vecC1Body))
	if err != nil {
		t.Fatalf("post vector C2: %v", err)
	}
	respC2.Body.Close()
	if respC2.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector C2 failed: expected 403 Forbidden on HMAC algorithm confusion after Ed25519 pin, got %d", respC2.StatusCode)
	}

	// 4. Attack Vector B2: When HUAHUA_LEASE_PUBLIC_KEY env var pins enterprise key, `/lease/config` MUST return 403 on overwrite or clear!
	t.Setenv("HUAHUA_LEASE_PUBLIC_KEY", legitLeaseResp.PublicKey)
	envPinnedApp, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("build env-pinned local app: %v", err)
	}
	t.Cleanup(envPinnedApp.Shutdown)
	envSrv := httptest.NewServer(envPinnedApp.Handler)
	defer envSrv.Close()

	respOverwrite, err := http.Post(envSrv.URL+"/api/v1/membership/lease/config", "application/json",
		strings.NewReader(`{"trustedPublicKey":"`+roguePubHex+`"}`))
	if err != nil {
		t.Fatalf("post config overwrite: %v", err)
	}
	respOverwrite.Body.Close()
	if respOverwrite.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector B2 overwrite failed: expected 403 Forbidden when HUAHUA_LEASE_PUBLIC_KEY is set, got %d", respOverwrite.StatusCode)
	}

	respClear, err := http.Post(envSrv.URL+"/api/v1/membership/lease/config", "application/json",
		strings.NewReader(`{"trustedPublicKey":""}`))
	if err != nil {
		t.Fatalf("post config clear: %v", err)
	}
	respClear.Body.Close()
	if respClear.StatusCode != http.StatusForbidden {
		t.Fatalf("Vector B2 clear failed: expected 403 Forbidden when clearing env-pinned key, got %d", respClear.StatusCode)
	}
}

func TestM6_WatchStdin_SubprocessExitsWhenParentPipeCloses(t *testing.T) {
	binName := "core-engine-watch-test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	dataDir := filepath.Join(t.TempDir(), "data")

	goExe := strings.TrimSpace(os.Getenv("HUAHUA_GO_EXE"))
	if goExe == "" {
		if p, err := exec.LookPath("go"); err == nil {
			goExe = p
		} else {
			goBinName := "go"
			if runtime.GOOS == "windows" {
				goBinName = "go.exe"
			}
			candidate := filepath.Join(runtime.GOROOT(), "bin", goBinName)
			if _, statErr := os.Stat(candidate); statErr == nil {
				goExe = candidate
			} else {
				t.Skip("go compiler not found for subprocess build test")
			}
		}
	}

	buildCmd := exec.Command(goExe, "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build core-engine test binary failed: %v\n%s", err, string(out))
	}

	child := exec.Command(binPath, "--mode", "local", "--watch-stdin", "--addr", "127.0.0.1:0", "--data-dir", dataDir)
	stdinPipe, err := child.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdoutPipe, err := child.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("start child core-engine: %v", err)
	}
	defer func() {
		if child.Process != nil {
			_ = child.Process.Kill()
		}
	}()

	// Read JSON handshake line
	lineCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdoutPipe)
		if sc.Scan() {
			lineCh <- sc.Text()
		}
	}()

	var handshakeLine string
	select {
	case handshakeLine = <-lineCh:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for core-engine handshake")
	}

	var hs struct {
		Origin string `json:"origin"`
	}
	if err := json.Unmarshal([]byte(handshakeLine), &hs); err != nil || hs.Origin == "" {
		t.Fatalf("invalid handshake JSON %q: %v", handshakeLine, err)
	}

	// Verify health & perform a state write before closing stdin
	hResp, err := http.Get(hs.Origin + "/api/v1/health")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("child health check failed: err=%v", err)
	}
	hResp.Body.Close()

	byokForbiddenResp, err := http.Post(hs.Origin+"/api/v1/membership/byok", "application/json", strings.NewReader(`{"enabled":true}`))
	if err != nil || byokForbiddenResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when enabling byok on child, got err=%v", err)
	}
	byokForbiddenResp.Body.Close()

	byokResp, err := http.Post(hs.Origin+"/api/v1/membership/byok", "application/json", strings.NewReader(`{"enabled":false}`))
	if err != nil || byokResp.StatusCode != http.StatusOK {
		t.Fatalf("set byok=false on child failed: err=%v", err)
	}
	byokResp.Body.Close()

	// Simulate Desktop Shell closing or being terminated by Task Manager -> close stdin pipe!
	_ = stdinPipe.Close()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- child.Wait()
	}()

	select {
	case waitErr := <-waitCh:
		if waitErr != nil {
			t.Fatalf("expected clean exit code 0 when stdin closed, got error: %v", waitErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("core-engine failed to auto-exit within 4s after parent stdin pipe closed (orphan zombie risk!)")
	}

	// Verify ledger persisted cleanly with zero leftover .tmp file
	ledgerFile := filepath.Join(dataDir, "membership_ledger_v6.json")
	if _, err := os.Stat(ledgerFile); err != nil {
		t.Fatalf("expected persisted membership_ledger_v6.json after graceful exit: %v", err)
	}
	if _, err := os.Stat(ledgerFile + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("unexpected .tmp residue left after graceful exit")
	}
}
