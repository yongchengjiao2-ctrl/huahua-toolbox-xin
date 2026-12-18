package cut

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Stored outside the catalog. No hardware fingerprint or login information is sent.
func (h *AIHub) deviceLocked() string {
	if h.deviceNonce == "" {
		file := filepath.Join(h.e.DataDir, "sync-device.bin")
		seed, err := os.ReadFile(file)
		if err != nil || len(seed) != 16 {
			seed = make([]byte, 16)
			if _, err := rand.Read(seed); err != nil {
				return ""
			}
			_ = os.WriteFile(file, seed, 0600)
		}
		h.deviceNonce = string(seed)
	}
	owner := h.CloudTok
	if h.cloudUser != nil && h.cloudUser.ID != "" {
		owner = h.cloudUser.ID
	}
	d := sha256.Sum256([]byte(h.deviceNonce + "\x00" + h.CloudURL + "\x00" + owner))
	return fmt.Sprintf("%x", d[:16])
}
func syncRequest(ctx context.Context, method, base, token, path string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, base+gwPrefix+"/client-config/"+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}

// Called only after the same-session view is installed. A heartbeat never
// confirms an unverified version or the contents of an offline disk cache.
func (h *AIHub) receiptLocked(c *releaseCache, failure string) {
	if !c.protocol || c.sending {
		return
	}
	version := ""
	var revision int64
	if c.data != nil {
		version, revision = c.data.Version, c.data.Revision
	}
	if failure == "" && (c.offline || version == "") {
		return
	}
	signature := failure + ":" + version
	if c.acked == signature && time.Since(c.lastAck) < 15*time.Second {
		return
	}
	device := h.deviceLocked()
	if device == "" {
		return
	}
	payload, _ := json.Marshal(map[string]any{"device": device, "version": version, "revision": revision, "client": cutClientVersion, "failure": failure})
	base, token := h.CloudURL, h.CloudTok
	c.sending = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		status, _ := syncRequest(ctx, "POST", base, token, "receipt", payload)
		h.mu.Lock()
		defer h.mu.Unlock()
		c.sending = false
		if status == 204 {
			c.acked = signature
			c.lastAck = time.Now()
		}
	}()
}

// Long polling works through the existing reverse proxy without stream buffering.
// The regular ETag poll remains active for changed rights and older servers.
func (h *AIHub) watchRevisions(ctx context.Context) {
	var delay time.Duration
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		h.mu.Lock()
		c := h.releaseLocked()
		if !c.managed() || !c.protocol || c.offline {
			h.mu.Unlock()
			delay = 500 * time.Millisecond
			continue
		}
		base, token, rev := h.CloudURL, h.CloudTok, c.data.Revision
		h.mu.Unlock()
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		status, _ := syncRequest(reqCtx, "GET", base, token, "watch?revision="+strconv.FormatInt(rev, 10), nil)
		cancel()
		if ctx.Err() != nil {
			return
		}
		delay = 3 * time.Second
		switch status {
		case 204:
			delay = 100 * time.Millisecond
		case 200:
			h.mu.Lock()
			same := h.release == c && h.CloudURL == base && h.CloudTok == token && c.data.Revision == rev
			h.mu.Unlock()
			if same {
				h.refreshRelease()
			}
			delay = 500 * time.Millisecond
		}
	}
}
