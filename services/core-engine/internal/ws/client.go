package ws

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Dial connects to an upstream RFC 6455 WebSocket endpoint (ws:// or wss://)
// using 100% Go standard library. Outgoing frames on the returned *Conn are masked per RFC 6455 §5.3.
func Dial(ctx context.Context, rawURL string, headers http.Header) (*Conn, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return nil, fmt.Errorf("invalid websocket url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		scheme = "wss"
	case "http":
		scheme = "ws"
	}
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("unsupported websocket scheme %q (expected ws or wss)", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("websocket url missing hostname")
	}
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(host, port)

	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var netConn net.Conn
	if scheme == "wss" {
		tlsCfg := &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		}
		if ctxDeadline, ok := ctx.Deadline(); ok {
			dialer.Deadline = ctxDeadline
		}
		rawTCP, dErr := dialer.DialContext(ctx, "tcp", addr)
		if dErr != nil {
			return nil, dErr
		}
		tlsConn := tls.Client(rawTCP, tlsCfg)
		if hErr := tlsConn.HandshakeContext(ctx); hErr != nil {
			_ = rawTCP.Close()
			return nil, hErr
		}
		netConn = tlsConn
	} else {
		var dErr error
		netConn, dErr = dialer.DialContext(ctx, "tcp", addr)
		if dErr != nil {
			return nil, dErr
		}
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(nonce[:])

	reqURI := u.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}
	hostHdr := u.Host
	if hostHdr == "" {
		hostHdr = addr
	}

	var reqBuf strings.Builder
	reqBuf.WriteString("GET " + reqURI + " HTTP/1.1\r\n")
	reqBuf.WriteString("Host: " + hostHdr + "\r\n")
	reqBuf.WriteString("Upgrade: websocket\r\n")
	reqBuf.WriteString("Connection: Upgrade\r\n")
	reqBuf.WriteString("Sec-WebSocket-Version: 13\r\n")
	reqBuf.WriteString("Sec-WebSocket-Key: " + secKey + "\r\n")
	for k, vals := range headers {
		ck := http.CanonicalHeaderKey(strings.TrimSpace(k))
		switch strings.ToLower(ck) {
		case "", "host", "upgrade", "connection", "sec-websocket-version", "sec-websocket-key":
			continue
		}
		for _, v := range vals {
			cleanVal := strings.ReplaceAll(strings.ReplaceAll(v, "\r", ""), "\n", "")
			reqBuf.WriteString(ck + ": " + cleanVal + "\r\n")
		}
	}
	reqBuf.WriteString("\r\n")

	rw := bufio.NewReadWriter(bufio.NewReaderSize(netConn, 64*1024), bufio.NewWriterSize(netConn, 64*1024))
	if _, err := rw.WriteString(reqBuf.String()); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = netConn.Close()
		return nil, err
	}

	resp, err := http.ReadResponse(rw.Reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = netConn.Close()
		return nil, fmt.Errorf("websocket handshake read failed: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		_ = netConn.Close()
		msg := strings.TrimSpace(string(bodySnippet))
		if msg != "" {
			return nil, fmt.Errorf("websocket handshake rejected (%d): %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("websocket handshake rejected (%s)", resp.Status)
	}

	sum := sha1.Sum([]byte(secKey + wsGUID))
	expectedAccept := base64.StdEncoding.EncodeToString(sum[:])
	if gotAccept := strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")); gotAccept != expectedAccept {
		_ = netConn.Close()
		return nil, errors.New("websocket Sec-WebSocket-Accept mismatch")
	}

	return &Conn{
		netConn:  netConn,
		rw:       rw,
		isClient: true,
	}, nil
}
