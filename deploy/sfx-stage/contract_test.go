package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the exact client without editing its sources or importing the
// frozen application module. The isolated process uses only a loopback CA.
func TestDesktopContract(t *testing.T) {
	client := filepath.Join("..", "..", "services", "core-engine", "internal", "sfxseed", "stage.go")
	code, err := os.ReadFile(client)
	if os.IsNotExist(err) {
		t.Skip("standalone distribution without desktop source")
	}
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	code = bytes.Replace(code, []byte("package sfxseed"), []byte("package main"), 1)
	data := sample(t, "5", false)
	s, f, _ := fixture(t)
	server := httptest.NewTLSServer(s)
	defer server.Close()
	for name, b := range map[string][]byte{"stage.go": code, "fixture.mp4": data, "contract.go": []byte(`package main
import("context";"crypto/x509";"crypto/tls";"net/http";"os";"regexp";"strings")
var objectURI=regexp.MustCompile("^tos://[a-z0-9-]{3,63}/[a-zA-Z0-9_/-]+[.]mp4$")
func main(){
 ca:=x509.NewCertPool()
 der,_:=os.ReadFile("ca.der");cert,err:=x509.ParseCertificate(der);if err!=nil{panic(err)}
 ca.AddCert(cert)
 http.DefaultTransport=&http.Transport{TLSClientConfig:&tls.Config{RootCAs:ca}}
 b,_:=os.ReadFile("fixture.mp4")
 result,err:=StageVideo(context.Background(),b)
 if err!=nil||!strings.HasPrefix(result,"tos://fixture-bucket/hh-sfx/v1/"){panic("client contract")}
}`), "ca.der": server.Certificate().Raw} {
		if err = os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "go", "run", "stage.go", "contract.go")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GO111MODULE=off", "GOWORK=off", "GOPROXY=off", "CUT_SFX_STAGE_BUCKET="+sampleBucket, "CUT_SFX_STAGE_TOKEN="+sampleToken, "CUT_SFX_STAGE_URL="+server.URL+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	server.Close()
	if len(f.keys) != 1 {
		t.Fatal("wrong number of uploads")
	}
}
func TestRejectDestinations(t *testing.T) {
	for _, target := range []string{"https://foreign.invalid/", "http://fixture-bucket." + endpoint + "/", "https://fixture-bucket." + endpoint + "/other", "https://127.0.0.1/"} {
		tr := pinned{sampleBucket + "." + endpoint, roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected dial"); return nil, nil })}
		req, _ := http.NewRequestWithContext(context.Background(), "PUT", target, strings.NewReader("test"))
		if _, err := tr.RoundTrip(req); err == nil {
			t.Fatal("accepted foreign destination")
		}
	}
}
