package ws

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestP0_01_CheckOrigin_CSWSHMatrix(t *testing.T) {
	t.Setenv("HUAHUA_ALLOWED_ORIGINS", "https://portal.huahua.pro, https://admin.huahua.pro:8443/, *")

	cases := []struct {
		name    string
		host    string
		origins []string
		tlsOn   bool
		wantOK  bool
	}{
		// Allowed cases
		{name: "no origin header (native client)", host: "127.0.0.1:18660", origins: nil, wantOK: true},
		{name: "loopback http 127.0.0.1 with port", host: "127.0.0.1:18660", origins: []string{"http://127.0.0.1:18660"}, wantOK: true},
		{name: "loopback http localhost different port", host: "127.0.0.1:18660", origins: []string{"http://localhost:5173"}, wantOK: true},
		{name: "loopback https 127.0.0.1", host: "127.0.0.1:18660", origins: []string{"https://127.0.0.1:8443"}, wantOK: true},
		{name: "loopback https localhost", host: "127.0.0.1:18660", origins: []string{"https://localhost"}, wantOK: true},
		{name: "loopback ipv6 ::1", host: "127.0.0.1:18660", origins: []string{"http://[::1]:18660"}, wantOK: true},
		{name: "same-origin custom domain explicit port", host: "studio.example.com:18660", origins: []string{"http://studio.example.com:18660"}, wantOK: true},
		{name: "same-origin https default port", host: "studio.example.com", origins: []string{"https://studio.example.com"}, tlsOn: true, wantOK: true},
		{name: "env allowlist exact match", host: "127.0.0.1:18660", origins: []string{"https://portal.huahua.pro"}, wantOK: true},
		{name: "env allowlist with port match", host: "127.0.0.1:18660", origins: []string{"https://admin.huahua.pro:8443"}, wantOK: true},

		// Blocked CSWSH attack vectors
		{name: "third-party malicious website", host: "127.0.0.1:18660", origins: []string{"https://evil.attacker.com"}, wantOK: false},
		{name: "wildcard in env must NOT allow arbitrary origin", host: "127.0.0.1:18660", origins: []string{"http://random-evil.org"}, wantOK: false},
		{name: "subdomain spoof 127.0.0.1.evil.com", host: "127.0.0.1:18660", origins: []string{"http://127.0.0.1.evil.com:18660"}, wantOK: false},
		{name: "subdomain spoof localhost.evil.com", host: "127.0.0.1:18660", origins: []string{"http://localhost.evil.com:18660"}, wantOK: false},
		{name: "userinfo parser confusion localhost@evil.com", host: "127.0.0.1:18660", origins: []string{"http://localhost@evil.com"}, wantOK: false},
		{name: "origin null (sandboxed iframe / file://)", host: "127.0.0.1:18660", origins: []string{"null"}, wantOK: false},
		{name: "empty origin header", host: "127.0.0.1:18660", origins: []string{""}, wantOK: false},
		{name: "non-http scheme file://", host: "127.0.0.1:18660", origins: []string{"file://localhost"}, wantOK: false},
		{name: "non-http scheme javascript:", host: "127.0.0.1:18660", origins: []string{"javascript://localhost"}, wantOK: false},
		{name: "same host different port rejected", host: "studio.example.com:18660", origins: []string{"http://studio.example.com:9999"}, wantOK: false},
		{name: "allowlist host wrong scheme", host: "127.0.0.1:18660", origins: []string{"http://portal.huahua.pro"}, wantOK: false},
		{name: "allowlist host wrong port", host: "127.0.0.1:18660", origins: []string{"https://admin.huahua.pro:9443"}, wantOK: false},
		{name: "TLS endpoint rejects plain http same-host origin", host: "studio.example.com", origins: []string{"http://studio.example.com"}, tlsOn: true, wantOK: false},
		{name: "duplicate origin headers rejected", host: "127.0.0.1:18660", origins: []string{"http://127.0.0.1:18660", "https://evil.com"}, wantOK: false},
		{name: "origin with path rejected", host: "127.0.0.1:18660", origins: []string{"http://127.0.0.1:18660/evil"}, wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/ws/collab", nil)
			req.Host = tc.host
			if tc.tlsOn {
				req.TLS = &tls.ConnectionState{}
			}
			for _, o := range tc.origins {
				req.Header.Add("Origin", o)
			}
			got := CheckOrigin(req)
			if got != tc.wantOK {
				t.Fatalf("CheckOrigin(%v, host=%q) = %v, want %v", tc.origins, tc.host, got, tc.wantOK)
			}
		})
	}
}

func TestP0_01_UpgradeHandshake_LiveCSWSHRejectionAndValidUpgrade(t *testing.T) {
	t.Setenv("HUAHUA_ALLOWED_ORIGINS", "https://trusted-studio.huahua.pro")

	var lastUpgradeErr error
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		lastUpgradeErr = err
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteText([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dialRawHandshake := func(origin string) (statusLine string, conn net.Conn, reader *bufio.Reader) {
		t.Helper()
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatalf("dial ws server: %v", err)
		}
		req := fmt.Sprintf("GET /ws/test HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n", srv.Listener.Addr().String())
		if origin != "<OMIT>" {
			req += "Origin: " + origin + "\r\n"
		}
		req += "\r\n"
		if _, err := c.Write([]byte(req)); err != nil {
			t.Fatalf("write upgrade request: %v", err)
		}
		br := bufio.NewReader(c)
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read status line: %v", err)
		}
		return strings.TrimSpace(line), c, br
	}

	// 1. Malicious third-party origin MUST be rejected with HTTP 403 Forbidden (never 101!)
	statusEvil, cEvil, _ := dialRawHandshake("https://malicious-site.example")
	_ = cEvil.Close()
	if !strings.Contains(statusEvil, "403") {
		t.Fatalf("P0-01 CSWSH FAILURE! Expected HTTP 403 for malicious origin, got %q", statusEvil)
	}
	if !errors.Is(lastUpgradeErr, ErrForbiddenOrigin) {
		t.Fatalf("expected ErrForbiddenOrigin, got %v", lastUpgradeErr)
	}

	// 2. Origin: null MUST be rejected with HTTP 403 Forbidden
	statusNull, cNull, _ := dialRawHandshake("null")
	_ = cNull.Close()
	if !strings.Contains(statusNull, "403") {
		t.Fatalf("P0-01 CSWSH FAILURE! Expected HTTP 403 for null origin, got %q", statusNull)
	}

	// 3. Loopback origin http://127.0.0.1:18660 MUST succeed with 101 Switching Protocols
	statusLocal, cLocal, _ := dialRawHandshake("http://127.0.0.1:18660")
	_ = cLocal.Close()
	if !strings.Contains(statusLocal, "101") {
		t.Fatalf("expected HTTP 101 for loopback origin, got %q", statusLocal)
	}

	// 4. Env allowlisted origin https://trusted-studio.huahua.pro MUST succeed with 101 Switching Protocols
	statusAllowed, cAllowed, _ := dialRawHandshake("https://trusted-studio.huahua.pro")
	_ = cAllowed.Close()
	if !strings.Contains(statusAllowed, "101") {
		t.Fatalf("expected HTTP 101 for allowlisted origin, got %q", statusAllowed)
	}

	// 5. Native client with no Origin header MUST succeed with 101 Switching Protocols
	statusNative, cNative, _ := dialRawHandshake("<OMIT>")
	_ = cNative.Close()
	if !strings.Contains(statusNative, "101") {
		t.Fatalf("expected HTTP 101 for native client without Origin, got %q", statusNative)
	}
}
