package updater

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

type loopback07 string

func (origin loopback07) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != string(origin) {
		return nil, fmt.Errorf("non-fixture origin")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestR1707Installer(t *testing.T) {
	path := os.Getenv("HH07_PACKAGE")
	if path == "" {
		t.Skip("scripts/r17_07_engine.ps1")
	}
	if _, newer := reflect.TypeOf(UpdateStatus{}).FieldByName("Transfer"); newer {
		t.Fatal("wrong updater revision")
	}
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	digest := func(p string) string {
		f, err := os.Open(p)
		check(err)
		defer f.Close()
		h := sha256.New()
		_, err = io.Copy(h, f)
		check(err)
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	expected := strings.ToLower(os.Getenv("HH07_SHA"))
	if digest(path) != expected {
		t.Fatal("source digest mismatch")
	}
	a, err := auth.NewService(dir, "server")
	check(err)
	_, err = a.EnsureBootstrapAdmin("probe07", "Local#Probe1707!")
	check(err)
	_, token, err := a.Login("probe07", "Local#Probe1707!")
	check(err)
	site, err := siteadmin.NewService(siteadmin.Config{DataDir: dir})
	check(err)
	mux := http.NewServeMux()
	site.RegisterRoutes(mux, siteadmin.RouteOptions{
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			u, err := a.AuthenticateRequest(r)
			if err != nil || u == nil || u.Role != auth.RoleAdmin {
				w.WriteHeader(401)
				return "", "", false
			}
			return u.ID, u.Username, true
		},
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			u, err := a.AuthenticateRequest(r)
			if err != nil || u == nil {
				w.WriteHeader(401)
				return "", "", "", false
			}
			return u.ID, u.Username, string(u.Role), true
		},
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &http.Client{Transport: loopback07(srv.URL)}
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	ct := mw.FormDataContentType()
	go func() {
		defer pw.Close()
		w, err := mw.CreateFormFile("file", "HuahuaToolbox-Setup-6.9.17-x64.exe")
		if err == nil {
			_, err = io.Copy(w, f)
		}
		if err != nil {
			pw.CloseWithError(err)
			return
		}
		for k, v := range map[string]string{"version": "6.9.17", "channel": "stable", "releaseNotes": "R17 loopback", "requireLoginToDownload": "false"} {
			if err = mw.WriteField(k, v); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		if err = mw.Close(); err != nil {
			pw.CloseWithError(err)
		}
	}()
	req, err := http.NewRequest("POST", srv.URL+"/api/v1/site-admin/releases/upload", pr)
	check(err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", ct)
	resp, err := client.Do(req)
	check(err)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		t.Fatal(resp.StatusCode, string(b))
	}
	data := t.TempDir()
	mgr, err := NewManager(ManagerOptions{Mode: "local", DataDir: data, CurrentVersion: "6.9.16", HTTPClient: client})
	check(err)
	_, err = mgr.UpdateConfig(ConfigUpdateRequest{ServerURL: &srv.URL})
	check(err)
	cfg := filepath.Join(data, "updater", "config.json")
	state, err := mgr.Check(context.Background(), CheckRequest{})
	check(err)
	if !state.HasUpdate || state.Release == nil || state.Release.Version != "6.9.17" || state.Release.SHA256 != expected || state.EffectiveServerURL != srv.URL {
		t.Fatal("unexpected manifest", state.State)
	}
	_, err = mgr.StartDownload(context.Background(), DownloadRequest{})
	check(err)
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		state = mgr.GetStatus()
		if state.State == StateReadyToInstall || state.State == StateError {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if state.State != StateReadyToInstall || state.VerifiedSHA256 != expected || digest(state.LocalFilePath) != expected {
		t.Fatal(state.State, state.ErrorMessage)
	}
	t.Log("6.9.16 ->", state.Release.Version, state.State, state.DownloadedBytes, expected, "origin", srv.URL)
	before := digest(cfg)
	for _, mode := range []string{"fresh", "upgrade"} {
		temp := t.TempDir()
		cmd := exec.Command(os.Getenv("HH07_PROBE"), state.LocalFilePath, expected, mode)
		cmd.Env = append(os.Environ(), "TEMP="+temp, "TMP="+temp, "HUAHUA_DATA_DIR="+data)
		cmd.Dir = temp
		raw, err := cmd.CombinedOutput()
		t.Log(string(raw))
		check(err)
		if digest(cfg) != before {
			t.Fatal("update source changed")
		}
		restored, err := NewManager(ManagerOptions{Mode: "local", DataDir: data, CurrentVersion: "6.9.17", HTTPClient: client})
		check(err)
		if restored.GetConfig().ServerURL != srv.URL {
			t.Fatal("lost loopback update source")
		}
		again, err := restored.Check(context.Background(), CheckRequest{})
		check(err)
		if again.HasUpdate || again.State != StateUpToDate {
			t.Fatal("post-install version check", again.State)
		}
		t.Log(mode, "update config preserved", again.State)
	}
}
