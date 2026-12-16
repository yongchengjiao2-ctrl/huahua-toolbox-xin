package runtimehub

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const packBase = "https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/runtime-packs/"

var requiredFiles = map[string][]string{
	ComponentTTS1:       {"tts-runtime/webui.py", "tts-runtime/venv/python.exe", "tts-models/gpt.pth", "tts-models/s2mel.pth", "tts-runtime/venv/Lib/site-packages/certifi/cacert.pem"},
	ComponentTTS2:       {"VoxCPM/app.py", "python/python.exe", "models/VoxCPM2/model.safetensors", "packages/certifi/cacert.pem"},
	ComponentHuahuaEdit: {"花花剪辑.exe", "WeftCut/WeftCut.exe", "bridge.py"},
	ComponentRoughcut:   {"roughcut.py", "runtime/python.exe", "models/funasr-paraformer-zh/model.onnx", "models/whisper-small/model.bin", "models/whisper-medium/model.bin"},
}

func checkPackFiles(root, comp string) error {
	for _, rel := range requiredFiles[comp] {
		st, e := os.Stat(filepath.Join(root, rel))
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return fmt.Errorf("%s 缺少 %s", comp, rel)
		}
	}
	if comp == ComponentTTS1 || comp == ComponentTTS2 {
		if rep := InspectTTSPreflight(comp, root); rep == nil || !rep.Complete {
			if rep != nil {
				return fmt.Errorf("%s", rep.Summary)
			}
			return fmt.Errorf("%s 模型校验失败", comp)
		}
	}
	return nil
}

func checkInstalled(st *ComponentStatus, comp string) error {
	if st == nil {
		return fmt.Errorf("无法识别组件 %s", comp)
	}
	if st.Status != StatusReady && st.Status != StatusLinkedExisting {
		return fmt.Errorf("%s 未就绪 %s", comp, st.Message)
	}
	switch comp {
	case ComponentTTS1, ComponentTTS2:
		// An external distribution can use a different layout. Require the
		// model-specific preflight, not a matching folder name or an open port.
		if st.Source != SourceManagedRoot && st.Preflight != nil && st.Preflight.Complete && st.Preflight.IntegrityVerified && isRegularFile(st.Preflight.PythonPath) {
			return nil
		}
	case ComponentLxMusic:
		if !isRegularFile(filepath.Join(filepath.Dir(st.ActivePath), "resources", "app.asar")) {
			return fmt.Errorf("洛雪音乐资源不完整")
		}
	case ComponentLibVLC:
		if !isRegularFile(filepath.Join(st.ActivePath, "libvlccore.dll")) || !isDirNonEmpty(filepath.Join(st.ActivePath, "plugins")) {
			return fmt.Errorf("影视解码插件不完整")
		}
	}
	return checkPackFiles(st.ActivePath, comp)
}

// PrepareSelected runs in the installer's child process. Success is acknowledged only
// after the manager can rediscover every selected component on disk.
func PrepareSelected(dataDir, preferredRoot string) error {
	path := filepath.Join(dataDir, InstallerQueueFile)
	raw, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	var q installerQueue
	if e = json.Unmarshal(raw, &q); e != nil {
		return e
	}
	m, snap, e := setupManager(dataDir, preferredRoot)
	if e != nil {
		return e
	}
	if err := os.MkdirAll(snap.RuntimeRoot, 0755); err != nil {
		return err
	}
	for i, key := range q.Components {
		comp, ok := normalizeComponent(key)
		if !ok {
			return fmt.Errorf("未知组件 %s", key)
		}
		if checkInstalled(snap.Components[comp], comp) == nil {
			continue
		}
		if err := checkSpace(snap.RuntimeRoot, comp); err != nil {
			return err
		}
		task, err := m.StartDownloadAndInstall(comp, "")
		if err != nil {
			return err
		}
		for {
			t, err := m.GetTask(task.TaskID)
			if err != nil {
				return err
			}
			stage := map[string]string{StageDownloading: "下载", StageVerifyingSHA256: "校验", StageExtracting: "解压安装", StageReady: "完成"}[t.Stage]
			fmt.Printf("%d|%d/%d %s %s  %d / %d MB\n", 25+(i*74+int(t.Percent*0.74))/len(q.Components), i+1, len(q.Components), comp, stage, t.DownloadedBytes>>20, t.TotalBytes>>20)
			if t.Stage == StageReady {
				break
			}
			if t.Stage == StageFailed || t.Stage == StageCancelled {
				return fmt.Errorf("%s %s", comp, t.ErrorMessage)
			}
			time.Sleep(800 * time.Millisecond)
		}
		snap = m.ScanAndDetect()
		if err := checkInstalled(snap.Components[comp], comp); err != nil {
			return err
		}
	}
	for _, key := range q.Components {
		comp, _ := normalizeComponent(strings.TrimSpace(key))
		if err := checkInstalled(snap.Components[comp], comp); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

// Pin the joined archives independently of the remote manifests.
var officialPackSHA = map[string]string{
	"drama-roughcut": "08123397c6288c4796f9410155b40a3c4630410a3dc37708ac5c5ed0b41c7edc",
	"ffmpeg":         "0f53b7035d7082064deb5e4f6e077d4630438b2c8da8adc3387ce7a9d52e37bb",
	"huahua-edit":    "4d4c1a07d3c960bf2c1afe005a4cce5507e094fc122f725042adfe8bfbed369b",
	"libvlc":         "c5d39eff4c5e182bd20bb8faa3291e49135db769962da34921d24a75f2e8a395",
	"lx-music":       "59c30e37e59aaec00eb7230df99eb54b1300c78cc8d5970cd0ebff643634489c",
	"tts1":           "4d87adf3f6f53c88ed62c04849c58fb0005f6e691ddc9e38670290797d0e3404",
	"tts2":           "a5a3edb4ecb171230da0284ac11bd8491dc8f4933f2f4217af61412b2a07c44b",
}

func setupManager(dataDir, preferredRoot string) (*Manager, *RuntimeStatusSnapshot, error) {
	m, e := NewManager(ManagerOptions{DataDir: dataDir})
	if e != nil {
		return nil, nil, e
	}
	snap := m.GetStatus()
	if _, err := os.Stat(snap.ConfigFile); os.IsNotExist(err) && preferredRoot != "" && os.Getenv("HUAHUA_RUNTIME_ROOT") == "" {
		if snap, e = m.SetRuntimeRoot(preferredRoot); e != nil {
			return nil, nil, e
		}
	}

	return m, snap, nil
}

func InspectSetup(dataDir, preferredRoot string) error {
	// Inspection must not switch the configured runtime root or create model directories.
	opts := ManagerOptions{DataDir: dataDir}
	if os.Getenv("HUAHUA_RUNTIME_ROOT") == "" && preferredRoot != "" {
		opts.RuntimeRoot = preferredRoot
	}
	m, err := NewManager(opts)
	if err != nil {
		return err
	}
	snap := m.GetStatus()
	for _, key := range []string{ComponentFFmpeg, ComponentRoughcut, ComponentTTS1, ComponentTTS2, ComponentHuahuaEdit, ComponentLxMusic, ComponentLibVLC} {
		st := snap.Components[key]
		state, location := "missing", ""
		if st != nil {
			location = st.ActivePath
			if checkInstalled(st, key) == nil {
				state = "ready"
			} else if location != "" || st.Status == StatusError {
				state = "repair"
			}
		}
		fmt.Printf("SCAN|%s|%s|%s\n", key, state, strings.NewReplacer("\r", " ", "\n", " ").Replace(location))
	}
	return nil
}
