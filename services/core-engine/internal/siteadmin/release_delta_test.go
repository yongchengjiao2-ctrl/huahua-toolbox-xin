package siteadmin

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"huahua-toolbox/core-engine/internal/releaseblocks"
)

func TestReleaseDeltaGate(t *testing.T) {
	h := newTestHarness(t)
	old := append([]byte("MZ"), bytes.Repeat([]byte("abcdefg"), 1<<15)...)
	next := bytes.Clone(old)
	next[22]++
	if err := os.WriteFile(h.installerFile, next, 0600); err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(next))
	saved := h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", map[string]any{
		"version": "6.0.0", "channel": ReleaseChannelStable, "fileName": "HuahuaToolbox-Setup-6.0.0-x64.exe",
		"downloadMode": DownloadModeLocalFile, "requireLoginToDownload": true, "isActive": true,
		"sha256": sha, "fileSizeBytes": len(next),
	}, nil)
	if saved.Code != 200 {
		t.Fatal(saved.Code)
	}
	var buf bytes.Buffer
	if err := releaseblocks.BuildPatch(old, next, &buf); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h.svc.store.dataDir, "release-deltas")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, releaseblocks.FileName("5.9.9", sha)), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/site/download/latest?blockmap=1&version=6.0.0&sha256=" + sha + "&deltaFrom="
	const ip = "203.0.113.43"
	if w := h.doReq("GET", path+"5.9.9", "", ip, nil, nil); w.Code != 401 {
		t.Fatal("ungated patch", w.Code)
	}
	w := h.doReq("GET", path+"5.9.9", h.memberToken, ip, nil, map[string]string{"Range": "bytes=17-"})
	if w.Code != 206 || w.Header().Get("X-Huahua-Delta-SHA256") != fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())) || !bytes.Equal(w.Body.Bytes(), buf.Bytes()[17:]) {
		t.Fatal("invalid patch range", w.Code, w.Body.Len())
	}
	for _, from := range []string{"", "../5.9.9", "5.9.8", "6.0.0"} {
		w = h.doReq("GET", path+from, h.memberToken, ip, nil, nil)
		if w.Code != 200 || w.Header().Get("X-Huahua-Delta-Size") != "" || !bytes.Contains(w.Body.Bytes(), []byte("blocks")) {
			t.Fatalf("older blockmap fallback %d", w.Code)
		}
	}
}
