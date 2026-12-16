package runtimehub

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfflineReleasePacks(t *testing.T) {
	src := os.Getenv("HH_PACK_TEST")
	if src == "" {
		t.Skip("set HH_PACK_TEST to the local release asset directory")
	}
	server := httptest.NewServer(http.FileServer(http.Dir(src)))
	defer server.Close()
	root := t.TempDir()
	mgr, err := NewManager(ManagerOptions{RuntimeRoot: root, StateDir: t.TempDir(), DisableCommonDirs: true, DisableSystemPathLookup: true, DisableLocalPortProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, comp := range strings.Fields(os.Getenv("HH_PACK_KEYS")) {
		t.Run(comp, func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(src, comp+".json")); err != nil {
				t.Fatal(err)
			}
			task, err := mgr.StartDownloadAndInstall(comp, server.URL+"/"+comp+".json")
			if err != nil {
				t.Fatal(err)
			}
			fin := waitForTaskTerminal(t, mgr, task.TaskID, 45*time.Minute)
			if fin.Stage != StageReady {
				t.Fatal(fin.ErrorMessage)
			}
			if fin.ActualSHA256 != officialPackSHA[comp] {
				t.Fatal("archive checksum mismatch")
			}
			st := mgr.ScanAndDetect().Components[comp]
			if err := checkInstalled(st, comp); err != nil {
				t.Fatal(err)
			}
			t.Log(comp, fin.DownloadedBytes, st.Status)
			var py, code string
			switch comp {
			case ComponentTTS1:
				py = "tts-runtime/venv/python.exe"
				code = "import torch, transformers, soundfile;print(torch.__version__)"
			case ComponentTTS2:
				py = "python/python.exe"
				code = "import sys;sys.path.insert(0,'packages');import torch, transformers, soundfile;print(torch.__version__)"
			case ComponentRoughcut:
				py = "runtime/python.exe"
				code = "import sys;sys.path[:0]=['vendor','funasr_vendor'];import onnxruntime, faster_whisper;print(onnxruntime.__version__)"
			}
			if py != "" {
				cmd := exec.Command(filepath.Join(task.TargetDir, py), "-s", "-c", code)
				cmd.Dir = task.TargetDir
				out, err := cmd.CombinedOutput()
				t.Log(string(out))
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
}
