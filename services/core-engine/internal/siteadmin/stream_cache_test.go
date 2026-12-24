package siteadmin

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestStreamCacheIntegrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.exe")
	raw := []byte("trusted")
	rel := &SoftwareRelease{SizeBytes: int64(len(raw)), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}
	var cache streamCache
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(valid bool) {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = cache.verify(f, rel); (err == nil) != valid {
			t.Fatalf("valid=%v err=%v", valid, err)
		}
		if pos, err := f.Seek(0, 1); valid && (err != nil || pos != 0) {
			t.Fatal("not rewound")
		}
	}
	write(raw)
	check(true)
	expiry := cache.until
	check(true)
	if runtime.GOOS == "linux" && (expiry.IsZero() || cache.until != expiry) {
		t.Fatal("unchanged file not reused")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	write([]byte("changed"))
	if err = os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	check(false)
	write(raw)
	check(true)
	if err = os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	write([]byte("changed"))
	if err = os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	check(false)
}
