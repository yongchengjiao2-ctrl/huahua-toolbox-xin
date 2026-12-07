package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// ErrForbiddenOrigin is returned when a WebSocket handshake presents an untrusted Origin header (CSWSH defense).
var ErrForbiddenOrigin = errors.New("forbidden websocket origin")

// Conn implements a lightweight, thread-safe RFC 6455 WebSocket connection (server & client)
// using pure Go standard library so local builds never depend on external proxies.
type Conn struct {
	netConn  net.Conn
	rw       *bufio.ReadWriter
	writeMu  sync.Mutex
	isClient bool
	closed   bool
}

// CheckOrigin validates the WebSocket handshake Origin header against CSWSH attacks:
//   - If no Origin header is present (non-browser native/CLI client), handshake is permitted.
//   - If Origin is present, ONLY same-origin with r.Host, loopback (http(s)://127.0.0.1:*, http(s)://localhost:*, [::1]),
//     or exact matches in HUAHUA_ALLOWED_ORIGINS (comma-separated, wildcards rejected) are allowed.
func CheckOrigin(r *http.Request) bool {
	if r == nil {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	if len(origins) > 1 {
		return false
	}
	u, ok := parseStrictOrigin(origins[0])
	if !ok {
		return false
	}

	// 1. Loopback origins: http(s)://127.0.0.1[:port], http(s)://localhost[:port], http(s)://[::1][:port]
	hostname := strings.ToLower(u.Hostname())
	if hostname == "127.0.0.1" || hostname == "localhost" || hostname == "::1" {
		return true
	}

	// 2. Same-origin with current request Host (blocking TLS -> plain HTTP downgrade when r.TLS != nil)
	if r.Host != "" && (r.TLS == nil || strings.EqualFold(u.Scheme, "https")) {
		originHost := canonicalHostWithPort(u.Scheme, u.Host)
		reqHost := canonicalHostWithPort(u.Scheme, r.Host)
		if originHost != "" && reqHost != "" && strings.EqualFold(originHost, reqHost) {
			return true
		}
	}

	// 3. Explicit allowlist via HUAHUA_ALLOWED_ORIGINS env var (comma-separated, wildcard "*" strictly rejected)
	if allowedEnv := strings.TrimSpace(os.Getenv("HUAHUA_ALLOWED_ORIGINS")); allowedEnv != "" {
		normOrigin := canonicalOrigin(u)
		for _, rawEntry := range strings.Split(allowedEnv, ",") {
			entry := strings.TrimRight(strings.TrimSpace(rawEntry), "/")
			if entry == "" || entry == "*" {
				continue
			}
			allowedURL, valid := parseStrictOrigin(entry)
			if valid && canonicalOrigin(allowedURL) == normOrigin {
				return true
			}
		}
	}

	return false
}

func parseStrictOrigin(raw string) (*url.URL, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return nil, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return nil, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, false
	}
	if u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, false
	}
	if u.Hostname() == "" {
		return nil, false
	}
	if port := u.Port(); port != "" {
		p, pErr := strconv.Atoi(port)
		if pErr != nil || p < 1 || p > 65535 {
			return nil, false
		}
	}
	u.Scheme = scheme
	return u, true
}

func canonicalHostWithPort(scheme, rawHost string) string {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(h)
	if err != nil {
		// No explicit port (or IPv6 literal without port)
		if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
			host = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		} else if strings.Contains(h, ":") {
			return ""
		} else {
			host = h
		}
		if strings.EqualFold(scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	} else {
		p, pErr := strconv.Atoi(port)
		if pErr != nil || p < 1 || p > 65535 {
			return ""
		}
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return ""
	}
	return net.JoinHostPort(host, port)
}

func canonicalOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]"
	}
	return scheme + "://" + host
}

func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !CheckOrigin(r) {
		http.Error(w, ErrForbiddenOrigin.Error(), http.StatusForbidden)
		return nil, ErrForbiddenOrigin
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("missing websocket upgrade header")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("response writer does not support hijacking")
	}
	netConn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	return &Conn{netConn: netConn, rw: rw}, nil
}

func (c *Conn) ReadMessage() ([]byte, error) {
	var fragBuf []byte
	var inFragment bool
	for {
		header := make([]byte, 2)
		if _, err := io.ReadFull(c.rw, header); err != nil {
			return nil, err
		}
		fin := (header[0] & 0x80) != 0
		opcode := header[0] & 0x0F
		masked := (header[1] & 0x80) != 0
		payloadLen := int64(header[1] & 0x7F)

		switch payloadLen {
		case 126:
			ext := make([]byte, 2)
			if _, err := io.ReadFull(c.rw, ext); err != nil {
				return nil, err
			}
			payloadLen = int64(binary.BigEndian.Uint16(ext))
		case 127:
			ext := make([]byte, 8)
			if _, err := io.ReadFull(c.rw, ext); err != nil {
				return nil, err
			}
			payloadLen = int64(binary.BigEndian.Uint64(ext))
		}

		if payloadLen < 0 || payloadLen > 16*1024*1024 {
			return nil, errors.New("frame exceeds max allowed payload")
		}

		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(c.rw, maskKey[:]); err != nil {
				return nil, err
			}
		}

		payload := make([]byte, payloadLen)
		if _, err := io.ReadFull(c.rw, payload); err != nil {
			return nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}

		switch opcode {
		case 0x1, 0x2: // Text or Binary
			if fin && !inFragment {
				return payload, nil
			}
			inFragment = true
			fragBuf = append(fragBuf[:0], payload...)
			if fin {
				out := make([]byte, len(fragBuf))
				copy(out, fragBuf)
				fragBuf = nil
				inFragment = false
				return out, nil
			}
		case 0x0: // Continuation frame
			if !inFragment {
				return nil, errors.New("unexpected continuation frame")
			}
			if int64(len(fragBuf))+int64(len(payload)) > 16*1024*1024 {
				return nil, errors.New("reassembled message exceeds max allowed payload")
			}
			fragBuf = append(fragBuf, payload...)
			if fin {
				out := make([]byte, len(fragBuf))
				copy(out, fragBuf)
				fragBuf = nil
				inFragment = false
				return out, nil
			}
		case 0x8: // Close
			_ = c.Close()
			return nil, io.EOF
		case 0x9: // Ping -> Pong
			_ = c.writeFrame(0xA, payload)
		case 0xA: // Pong
			continue
		}
	}
}

func (c *Conn) WriteText(data []byte) error {
	return c.writeFrame(0x1, data)
}

func (c *Conn) WriteBinary(data []byte) error {
	return c.writeFrame(0x2, data)
}

func (c *Conn) WritePing(data []byte) error {
	return c.writeFrame(0x9, data)
}

func (c *Conn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}

	var header []byte
	header = append(header, 0x80|opcode)
	n := len(payload)
	var maskBit byte
	if c.isClient {
		maskBit = 0x80
	}
	switch {
	case n < 126:
		header = append(header, maskBit|byte(n))
	case n <= 65535:
		header = append(header, maskBit|126, byte(n>>8), byte(n))
	default:
		header = append(header, maskBit|127,
			byte(n>>56), byte(n>>48), byte(n>>40), byte(n>>32),
			byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}

	if c.isClient {
		var maskKey [4]byte
		_, _ = rand.Read(maskKey[:])
		header = append(header, maskKey[:]...)
		if _, err := c.rw.Write(header); err != nil {
			return err
		}
		masked := make([]byte, len(payload))
		for i := range payload {
			masked[i] = payload[i] ^ maskKey[i%4]
		}
		if _, err := c.rw.Write(masked); err != nil {
			return err
		}
		return c.rw.Flush()
	}

	if _, err := c.rw.Write(header); err != nil {
		return err
	}
	if _, err := c.rw.Write(payload); err != nil {
		return err
	}
	return c.rw.Flush()
}

func (c *Conn) Close() error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.netConn.Close()
}
