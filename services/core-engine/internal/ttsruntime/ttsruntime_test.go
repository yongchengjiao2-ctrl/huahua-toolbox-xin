package ttsruntime

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

func makeValidTestWAV(sampleRate int, samples int) []byte {
	dataSize := uint32(samples * 2)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	for i := 0; i < samples; i++ {
		_ = binary.Write(&buf, binary.LittleEndian, int16((i%64)*200))
	}
	return buf.Bytes()
}

func seedCompleteTTS1Bundle(t *testing.T, root string) {
	t.Helper()
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	mustWrite(filepath.Join("tts-runtime", "venv", "python.exe"), []byte("PY"))
	mustWrite(filepath.Join("tts-runtime", "webui.py"), []byte("# old unpatched webui"))
	mustWrite(filepath.Join("tts-models", "gpt.pth"), []byte("GPT_MODEL"))
	mustWrite(filepath.Join("tts-models", "s2mel.pth"), []byte("S2MEL_MODEL"))
	mustWrite(filepath.Join("tts-models", "qwen0.6bemo4-merge", "model.safetensors"), []byte("QWEN_MODEL"))
	mustWrite(filepath.Join("tts-models", "bpe.model"), []byte("BPE_MODEL"))
	mustWrite(filepath.Join("tts-models", "config.yaml"), []byte("model: indextts2"))
	mustWrite(filepath.Join("tts-models", "wav2vec2bert_stats.pt"), []byte("STATS"))
	for _, repo := range []string{
		"models--amphion--MaskGCT",
		"models--facebook--w2v-bert-2.0",
		"models--funasr--campplus",
		"models--nvidia--bigvgan_v2_22khz_80band_256x",
	} {
		mustWrite(filepath.Join("tts-hf-cache", repo, "snapshots", "main", "config.json"), []byte("{}"))
	}
	mustWrite(filepath.Join("wetext-fsts", "zh", "norm.fst"), []byte("FST"))
}

func seedCompleteTTS2Bundle(t *testing.T, root string) {
	t.Helper()
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	mustWrite(filepath.Join("python", "python.exe"), []byte("PY"))
	mustWrite(filepath.Join("packages", "voxcpm_pkg.py"), []byte("PKG"))
	mustWrite(filepath.Join("VoxCPM", "app.py"), []byte("# VoxCPM2 app"))
	mustWrite(filepath.Join("models", "VoxCPM2", "model.safetensors"), []byte("VOX_MODEL"))
	mustWrite(filepath.Join("models", "VoxCPM2", "audiovae.pth"), []byte("VOX_VAE"))
	mustWrite(filepath.Join("models", "VoxCPM2", "config.json"), []byte(`{"arch":"voxcpm2"}`))
}

func TestCleanLocalNetworkEnvAndVRAMCooperation(t *testing.T) {
	dirty := []string{
		"PATH=C:\\Windows\\System32",
		"HTTP_PROXY=http://127.0.0.1:7890",
		"http_proxy=http://127.0.0.1:7890",
		"HTTPS_PROXY=http://127.0.0.1:7890",
		"https_proxy=http://127.0.0.1:7890",
		"ALL_PROXY=socks5://127.0.0.1:7891",
		"all_proxy=socks5://127.0.0.1:7891",
		"NO_PROXY=example.com",
		"GRADIO_ANALYTICS_ENABLED=True",
	}
	cleaned := CleanLocalNetworkEnv(dirty)
	envMap := make(map[string]string)
	for _, kv := range cleaned {
		idx := strings.IndexByte(kv, '=')
		if idx > 0 {
			k := kv[:idx]
			v := kv[idx+1:]
			upper := strings.ToUpper(k)
			if upper == "HTTP_PROXY" || upper == "HTTPS_PROXY" || upper == "ALL_PROXY" {
				t.Fatalf("proxy variable leaked through CleanLocalNetworkEnv: %s", kv)
			}
			envMap[k] = v
		}
	}
	if envMap["NO_PROXY"] != "127.0.0.1,localhost,::1" || envMap["no_proxy"] != "127.0.0.1,localhost,::1" {
		t.Fatalf("expected loopback NO_PROXY, got %+v", envMap)
	}
	if envMap["GRADIO_ANALYTICS_ENABLED"] != "False" {
		t.Fatalf("expected GRADIO_ANALYTICS_ENABLED=False, got %q", envMap["GRADIO_ANALYTICS_ENABLED"])
	}

	// VRAM cooperation matrix (12GB RTX 3060 vs 24GB RTX 4090)
	rtx3060 := GPUInfo{Available: true, Name: "NVIDIA GeForce RTX 3060", TotalMiB: 12288, FreeMiB: 7600, TotalGB: 12.0, FreeGB: 7.4, LowVRAM: true}
	dev, stop1, _ := ResolveTTS2Device(rtx3060, true, PolicyAuto)
	if dev != "cpu" || stop1 {
		t.Fatalf("RTX 3060 auto + TTS1 running must use cpu without stopping TTS1, got dev=%s stop1=%v", dev, stop1)
	}
	dev, stop1, _ = ResolveTTS2Device(rtx3060, true, PolicyForceGPU)
	if dev != "cuda" || !stop1 {
		t.Fatalf("RTX 3060 force_gpu + TTS1 running must stop TTS1 first and run cuda, got dev=%s stop1=%v", dev, stop1)
	}
	dev, stop1, _ = ResolveTTS2Device(rtx3060, false, PolicyForceCPU)
	if dev != "cpu" || stop1 {
		t.Fatalf("force_cpu must always return cpu, got dev=%s stop1=%v", dev, stop1)
	}
	rtx4090 := GPUInfo{Available: true, Name: "NVIDIA GeForce RTX 4090", TotalMiB: 24576, FreeMiB: 18000, TotalGB: 24.0, FreeGB: 17.6, LowVRAM: false}
	dev, stop1, _ = ResolveTTS2Device(rtx4090, true, PolicyAuto)
	if dev != "auto" || stop1 {
		t.Fatalf("RTX 4090 auto + TTS1 running should allow GPU auto without stopping TTS1, got dev=%s stop1=%v", dev, stop1)
	}
}

func TestManagerStartPatchHotOutputDirHealthyReuseAndHTTPRoutes(t *testing.T) {
	baseTmp := t.TempDir()
	tts1Root := filepath.Join(baseTmp, "tts1_bundle")
	tts2Root := filepath.Join(baseTmp, "tts2_bundle")
	seedCompleteTTS1Bundle(t, tts1Root)
	seedCompleteTTS2Bundle(t, tts2Root)

	// Prepare synthetic official patch
	patchesDir := filepath.Join(baseTmp, "tools", "tts-patches")
	if err := os.MkdirAll(patchesDir, 0o755); err != nil {
		t.Fatalf("mkdir patches: %v", err)
	}
	patchContent := strings.Repeat("# HUAHUA_OFFICIAL_PATCH_WEBUI_PY\n", 40)
	if err := os.WriteFile(filepath.Join(patchesDir, "webui.py"), []byte(patchContent), 0o644); err != nil {
		t.Fatalf("write patch: %v", err)
	}

	rtMgr, err := runtimehub.NewManager(runtimehub.ManagerOptions{
		RuntimeRoot:             filepath.Join(baseTmp, "runtimes"),
		StateDir:                filepath.Join(baseTmp, "rt_state"),
		ExtraTTSDirs:            []string{tts1Root, tts2Root},
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
	})
	if err != nil {
		t.Fatalf("runtimehub.NewManager: %v", err)
	}

	alivePorts := map[string]bool{}
	var launchedCmds []*exec.Cmd
	outCfgPath := filepath.Join(baseTmp, "cfg", "tts-output-dir.txt")
	cacheCfgPath := filepath.Join(baseTmp, "cfg", "tts-cache-root.txt")

	mgr := NewManager(Options{
		RuntimeMgr:          rtMgr,
		DataDir:             filepath.Join(baseTmp, "tts_data"),
		PatchesDir:          patchesDir,
		OutputConfigPath:    outCfgPath,
		CacheRootConfigPath: cacheCfgPath,
		GPUProbeFn: func(ctx context.Context) GPUInfo {
			return GPUInfo{Available: true, Name: "RTX 3060 Test", TotalMiB: 12288, UsedMiB: 4500, FreeMiB: 7788, TotalGB: 12, FreeGB: 7.6, LowVRAM: true, RecommendedTTS2: "cpu"}
		},
		PortProbeFn: func(ep string) bool {
			return alivePorts[ep]
		},
		DrivesProbeFn: func() []runtimehub.DriveSpaceInfo {
			return []runtimehub.DriveSpaceInfo{
				{Root: filepath.Join(baseTmp, "fakeD") + string(os.PathSeparator), Drive: "D:", FreeBytes: 120 * 1024 * 1024 * 1024, TotalBytes: 500 * 1024 * 1024 * 1024, FreeGB: 120, TotalGB: 500},
			}
		},
		ProcessLauncherFn: func(ctx context.Context, engine string, cmd *exec.Cmd, logBuf *ringLogBuffer, logFile string) (int, error) {
			launchedCmds = append(launchedCmds, cmd)
			logBuf.Append("mock launched " + engine)
			if engine == EngineTTS1 {
				alivePorts["http://127.0.0.1:7860"] = true
				return 41001, nil
			}
			alivePorts["http://127.0.0.1:8808"] = true
			return 42002, nil
		},
	})

	// Mount HTTP routes and verify full REST API
	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, nil)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Hot-switch output dir -> creates & atomically writes tts-output-dir.txt
	newOutDir := filepath.Join(baseTmp, "my_dub_outputs")
	outResp, err := http.Post(srv.URL+"/api/v1/tts/tts1/output-dir", "application/json", strings.NewReader(fmt.Sprintf(`{"outputDir":%q}`, newOutDir)))
	if err != nil || outResp.StatusCode != http.StatusOK {
		t.Fatalf("POST output-dir failed: err=%v resp=%v", err, outResp)
	}
	_ = outResp.Body.Close()
	cfgBytes, err := os.ReadFile(outCfgPath)
	if err != nil || strings.TrimSpace(string(cfgBytes)) != newOutDir {
		t.Fatalf("expected atomic output config=%q, got %q err=%v", newOutDir, string(cfgBytes), err)
	}

	// 2. Start TTS1 -> verifies patch injection + clean env + HUAHUA_TTS_OUTPUT_CONFIG
	start1Resp, err := http.Post(srv.URL+"/api/v1/tts/tts1/start", "application/json", strings.NewReader(`{}`))
	if err != nil || start1Resp.StatusCode != http.StatusOK {
		t.Fatalf("POST tts1/start failed: err=%v resp=%v", err, start1Resp)
	}
	_ = start1Resp.Body.Close()
	if len(launchedCmds) != 1 {
		t.Fatalf("expected 1 launched cmd, got %d", len(launchedCmds))
	}
	patchedTarget, _ := os.ReadFile(filepath.Join(tts1Root, "tts-runtime", "webui.py"))
	if string(patchedTarget) != patchContent {
		t.Fatalf("expected official webui.py patch applied before TTS1 launch")
	}
	cmd1Env := strings.Join(launchedCmds[0].Env, "\n")
	if !strings.Contains(cmd1Env, "HF_HUB_OFFLINE=1") || !strings.Contains(cmd1Env, "HUAHUA_TTS_OUTPUT_CONFIG="+outCfgPath) || !strings.Contains(cmd1Env, "NO_PROXY=127.0.0.1,localhost,::1") {
		t.Fatalf("missing required TTS1 offline/output/no_proxy env vars")
	}

	// 3. Calling Start TTS1 again while port 7860 is healthy MUST reuse without launching a 2nd process!
	reuseRes, err := mgr.StartEngine(context.Background(), EngineTTS1, StartRequest{})
	if err != nil || !reuseRes.Reused || len(launchedCmds) != 1 {
		t.Fatalf("expected healthy reuse on second start, got res=%+v err=%v launches=%d", reuseRes, err, len(launchedCmds))
	}

	// 4. Start TTS2 in auto policy while RTX 3060 + TTS1 is running -> MUST pass --device cpu!
	start2Res, err := mgr.StartEngine(context.Background(), EngineTTS2, StartRequest{DevicePolicy: PolicyAuto})
	if err != nil || start2Res.Reused || len(launchedCmds) != 2 {
		t.Fatalf("expected TTS2 launch, got res=%+v err=%v launches=%d", start2Res, err, len(launchedCmds))
	}
	args2 := strings.Join(launchedCmds[1].Args, " ")
	if !strings.Contains(args2, "--port 8808") || !strings.Contains(args2, "--device cpu") {
		t.Fatalf("expected VoxCPM2 args to contain --port 8808 --device cpu on 12GB GPU with TTS1 alive, got: %s", args2)
	}

	// 5. GET /api/v1/tts/status and GET /api/v1/tts/tts1/logs
	stResp, err := http.Get(srv.URL + "/api/v1/tts/status")
	if err != nil || stResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/tts/status failed: err=%v resp=%v", err, stResp)
	}
	var stBody struct {
		OK     bool           `json:"ok"`
		Status StatusSnapshot `json:"status"`
	}
	_ = json.NewDecoder(stResp.Body).Decode(&stBody)
	_ = stResp.Body.Close()
	if !stBody.OK || stBody.Status.TTS1.State != StateRunning || stBody.Status.TTS2.State != StateRunning {
		t.Fatalf("unexpected status snapshot: %+v", stBody.Status)
	}

	logResp, err := http.Get(srv.URL + "/api/v1/tts/tts1/logs")
	if err != nil || logResp.StatusCode != http.StatusOK {
		t.Fatalf("GET logs failed: err=%v resp=%v", err, logResp)
	}
	var logBody LogResponse
	_ = json.NewDecoder(logResp.Body).Decode(&logBody)
	_ = logResp.Body.Close()
	if !logBody.OK || len(logBody.Lines) == 0 {
		t.Fatalf("expected non-empty TTS1 logs, got %+v", logBody)
	}

	// 6. Sync share must refuse system drive C: and succeed syncing onto fake data drive!
	if _, err := mgr.StartSyncFromShare(context.Background(), EngineTTS2, SyncShareRequest{
		SourcePath:  tts2Root,
		TargetDrive: "C:",
	}); err == nil {
		t.Fatalf("SECURITY/DISK RULE FAILURE: sync-share must NEVER allow writing 15GB+ model onto system drive C:")
	}

	syncJob, err := mgr.StartSyncFromShare(context.Background(), EngineTTS2, SyncShareRequest{
		SourcePath: tts2Root,
	})
	if err != nil || syncJob.Status != SyncRunning {
		t.Fatalf("StartSyncFromShare failed: job=%+v err=%v", syncJob, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := mgr.GetSyncStatus(EngineTTS2)
		if cur.Status == SyncCompleted {
			break
		}
		if cur.Status == SyncFailed {
			t.Fatalf("sync job failed unexpectedly: %+v", cur)
		}
		time.Sleep(30 * time.Millisecond)
	}
	finalSync, _ := mgr.GetSyncStatus(EngineTTS2)
	if finalSync.Status != SyncCompleted || finalSync.Percent != 100 {
		t.Fatalf("expected sync completed 100%%, got %+v", finalSync)
	}
}

func TestGradioProtocolAdapterEndToEnd_IndexTTS2AndVoxCPM2(t *testing.T) {
	refWav := makeValidTestWAV(24000, 2400)
	outWav := makeValidTestWAV(24000, 12000) // 0.5s real PCM16 WAV

	var gotTTS1DataLen int
	var gotTTS2DataLen int
	var uploadedReceived bool

	mockGradio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/gradio_api/upload" && r.Method == http.MethodPost:
			if err := r.ParseMultipartForm(10 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("files")
			if err != nil {
				http.Error(w, "missing files", http.StatusBadRequest)
				return
			}
			raw, _ := io.ReadAll(f)
			_ = f.Close()
			if len(raw) > 44 && bytes.Equal(raw[:4], []byte("RIFF")) {
				uploadedReceived = true
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`["/tmp/gradio/ref_norm.wav"]`))

		case r.URL.Path == "/gradio_api/call/gen_single" && r.Method == http.MethodPost:
			var body struct {
				Data []any `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotTTS1DataLen = len(body.Data)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"event_id":"ev_tts1_ok"}`))

		case r.URL.Path == "/gradio_api/call/gen_single/ev_tts1_ok" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: complete\ndata: [{\"path\":\"/tmp/out1.wav\",\"url\":\"/gradio_api/file=/tmp/out1.wav\",\"orig_name\":\"tts1_gen.wav\"}]\n\n")

		case r.URL.Path == "/gradio_api/call/generate" && r.Method == http.MethodPost:
			var body struct {
				Data []any `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotTTS2DataLen = len(body.Data)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"event_id":"ev_tts2_ok"}`))

		case r.URL.Path == "/gradio_api/call/generate/ev_tts2_ok" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: complete\ndata: [{\"path\":\"/tmp/out2.wav\",\"url\":\"/gradio_api/file=/tmp/out2.wav\",\"orig_name\":\"voxcpm2_gen.wav\"}, 42]\n\n")

		case strings.HasPrefix(r.URL.Path, "/gradio_api/file="):
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(outWav)

		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGradio.Close()

	workDir := t.TempDir()

	// 1. Index-TTS2 (tts1): requires reference audio, sends exact 24 inputs to gen_single
	res1, err := SynthesizeGradio(context.Background(), GradioSynthRequest{
		Engine:             EngineTTS1,
		Endpoint:           mockGradio.URL,
		Text:               "风雪夜归人，此剑当斩妖邪。",
		ReferenceAudioData: refWav,
		ReferenceAudioName: "voice_ref.wav",
		EmotionControlMode: 0,
		EmotionWeight:      0.65,
	}, workDir)
	if err != nil {
		t.Fatalf("SynthesizeGradio(tts1) failed: %v", err)
	}
	if !uploadedReceived || gotTTS1DataLen != 24 {
		t.Fatalf("expected upload + 24 gen_single args, got upload=%v len=%d", uploadedReceived, gotTTS1DataLen)
	}
	if len(res1.AudioBytes) != len(outWav) || res1.SampleRate != 24000 || len(res1.Peaks) != 72 {
		t.Fatalf("unexpected tts1 audio result: len=%d sr=%d peaks=%d", len(res1.AudioBytes), res1.SampleRate, len(res1.Peaks))
	}

	// 2. VoxCPM2 (tts2): supports zero-ref voice design with ControlInstruction, sends exact 10 inputs to generate
	res2, err := SynthesizeGradio(context.Background(), GradioSynthRequest{
		Engine:             EngineTTS2,
		Endpoint:           mockGradio.URL,
		Text:               "三年之期已到，满城风雨皆为今日一剑！",
		ControlInstruction: "沉稳大气的男声旁白，语速略快",
		CFGValue:           2.0,
		DiTSteps:           10,
	}, workDir)
	if err != nil {
		t.Fatalf("SynthesizeGradio(tts2) failed: %v", err)
	}
	if gotTTS2DataLen != 10 || len(res2.AudioBytes) != len(outWav) {
		t.Fatalf("expected 10 generate args and valid wav, got len=%d bytes=%d", gotTTS2DataLen, len(res2.AudioBytes))
	}
}

func TestReadOnlyHostProbe_GPUAndLivePort7860(t *testing.T) {
	// Strictly read-only host check: never starts/stops any running process on the workstation!
	gpu := ProbeGPU(context.Background())
	t.Logf("Real host GPU: available=%v name=%q total=%dMiB used=%dMiB free=%dMiB lowVram=%v recTts2=%s",
		gpu.Available, gpu.Name, gpu.TotalMiB, gpu.UsedMiB, gpu.FreeMiB, gpu.LowVRAM, gpu.RecommendedTTS2)

	alive7860 := ProbeLocalHTTPEndpoint("http://127.0.0.1:7860")
	alive8808 := ProbeLocalHTTPEndpoint("http://127.0.0.1:8808")
	t.Logf("Real host read-only liveness probe: 7860(Index-TTS2)=%v, 8808(VoxCPM2)=%v", alive7860, alive8808)

	// Verify official patch is resolvable in this workspace
	mgr := NewManager(Options{DataDir: t.TempDir()})
	patch := mgr.ResolveWebUIPatchPath()
	t.Logf("Resolved workspace tools/tts-patches/webui.py: %q", patch)
	if patch == "" {
		t.Fatalf("expected tools/tts-patches/webui.py to be resolved from workspace")
	}
}
