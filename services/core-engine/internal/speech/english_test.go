package speech

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestEnglishPackageCompatibility(t *testing.T) {
	var current Pack
	for _, p := range models {
		if p.ID == packEnglish {
			current = p
		}
	}
	if current.ID == "" || current.SHA256 == previousEnglish.SHA256 {
		t.Fatal("missing updated package")
	}
	for _, p := range []Pack{previousEnglish, current} {
		if got, ok := packBySum(p.SHA256); !ok || got.Size != p.Size {
			t.Fatal("offline package not recognized")
		}
	}
	// Keep the fixture small while exercising the exact file layout.
	old := previousEnglish
	t.Cleanup(func() { previousEnglish = old })
	previousEnglish.Files = []packFile{{"encoder.int8.onnx", 18}, {"tokens.txt", 2}}
	current.Files = []packFile{{"encoder.int8.onnx", 5}, {"encoder.int8.weights", 13}, {"tokens.txt", 2}}
	root := t.TempDir()
	dir := packDir(root, current)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	makeFile := func(name string, size int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeFile("tokens.txt", 2)
	makeFile("encoder.int8.onnx", 18)
	if check(root, current) != StateReady || installedPack(root, current).SHA256 != old.SHA256 {
		t.Fatal("forced a legacy reinstall")
	}
	makeFile("encoder.int8.onnx", 5)
	if check(root, current) != StateBroken {
		t.Fatal("missing split weights accepted")
	}
	makeFile("encoder.int8.weights", 13)
	if check(root, current) != StateReady || installedPack(root, current).SHA256 != current.SHA256 {
		t.Fatal("new split package not recognized")
	}
}

func TestSpeechDownloadRepeatedInvalidRangeFallsBack(t *testing.T) {
	oldUnit := retryUnit
	retryUnit = time.Millisecond
	t.Cleanup(func() { retryUnit = oldUnit })
	m := New(t.TempDir())
	raw := []byte("valid finished package")
	p := Pack{ID: packEnglish, Path: "models/en.bin", Size: int64(len(raw)), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}
	var broken, good atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models/en.bin" {
			broken.Add(1)
			if r.Header.Get("Range") != "" {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Write(raw[:3])
			return
		}
		good.Add(1)
		w.Write(raw)
	}))
	defer s.Close()
	m.Mirror = func() string { return s.URL }
	if err := os.MkdirAll(filepath.Dir(m.partFile(p)), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.download(ctx, p); err != nil {
		t.Fatal(err)
	}
	if n := broken.Load(); n < 2 || n > 6 || good.Load() != 1 {
		t.Fatalf("stuck in a failed restart cycle: %d, fallback: %d", n, good.Load())
	}
	if err := verify(ctx, m.partFile(p), p); err != nil {
		t.Fatal(err)
	}
}
