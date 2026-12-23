package cut

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

const cutClientVersion = "6.9.21"

var clientQuery = func() string {
	q := url.Values{"appId": {"cut"}, "schema": {"1"}, "version": {cutClientVersion}}
	for _, f := range catalog.Features(catalog.FeatureQuery{AppID: "cut"}, false) {
		if f.Category == "ai" && hasRunner(f.Capability) {
			q.Add("feature", f.ID)
		}
	}
	return q.Encode()
}()

// ClientProfile shares the installed runner list with the release compatibility check.
func ClientProfile() (string, []string) {
	q, _ := url.ParseQuery(clientQuery)
	return cutClientVersion, q["feature"]
}

type releaseCache struct {
	path              string
	data              *catalog.ClientRelease
	offline           bool
	fetching          bool
	protocol, sending bool
	acked             string
	lastAck           time.Time
	cacheError        bool
	gatewayReady      bool // current session has fetched the live billing lock
	gatewayOffline    bool // distinguish a failed lock read from an explicit billing lock
}

func (c *releaseCache) managed() bool {
	return c != nil && c.data != nil
}

func validRelease(v *catalog.ClientRelease) bool {
	if v == nil || v.Schema != 1 || v.AppID != "cut" || v.Revision < 0 || v.Plans == nil ||
		(len(v.Plans) > 0 && (v.Restricted || v.Revision == 0)) || v.Version != v.Digest() {
		return false
	}
	seen := make(map[[2]string]bool)
	for _, p := range v.Plans {
		if p.Selected != nil && !*p.Selected || p.Inputs.Validate() != nil || p.Pricing.Validate() != nil {
			return false
		}
		if p.SkillID != "" && p.SkillID != p.PlanID {
			return false
		}
		if p.PlanID != "" {
			key := [2]string{p.FeatureID, p.PlanID}
			if seen[key] {
				return false
			}
			seen[key] = true
		}
	}
	return true
}

// Called under h.mu. Session and capability changes cannot reuse another view.
func (h *AIHub) releaseLocked() *releaseCache {
	if h.CloudURL == "" || h.CloudTok == "" {
		h.release = nil
		return nil
	}
	key := sha256.Sum256([]byte(h.CloudURL + "\x00" + h.CloudTok + "\x00" + clientQuery))
	path := filepath.Join(h.e.DataDir, fmt.Sprintf("client-config-%x.json", key))
	if h.release == nil || h.release.path != path {
		c := &releaseCache{path: path}
		var v catalog.ClientRelease
		if b, e := os.ReadFile(path); e == nil && json.Unmarshal(b, &v) == nil && validRelease(&v) {
			c.data = &v
			c.offline = true
		}
		h.release = c
	}
	return h.release
}

func (h *AIHub) refreshRelease() {
	h.mu.Lock()
	c := h.releaseLocked()
	if c == nil || c.fetching {
		h.mu.Unlock()
		return
	}
	c.fetching = true
	base, token, prev := h.CloudURL, h.CloudTok, c.data
	h.mu.Unlock()
	go func() {
		next, protocol, failure := fetchRelease(base, token, prev)
		h.mu.Lock()
		defer h.mu.Unlock()
		c.fetching = false
		if h.release != c || h.CloudURL != base || h.CloudTok != token {
			return
		}
		c.protocol = protocol || (c.protocol && failure != "")
		offline := next == nil
		reconnected := c.offline && !offline
		changed := (prev != nil || h.requireRelease) && offline != c.offline
		c.offline = offline
		if next != nil && (prev == nil || next.Version != prev.Version) {
			c.data = next
			changed = true
		}
		if next != nil && (changed || c.cacheError) {
			c.cacheError = true
			if b, err := json.Marshal(next); err == nil {
				temp := c.path + ".tmp"
				if os.WriteFile(temp, b, 0600) == nil {
					c.cacheError = os.Rename(temp, c.path) != nil
				}
			}
		}
		if failure == "" && c.cacheError {
			failure = "cache"
		}
		h.receiptLocked(c, failure)
		// Do not wait for the slower gateway poll after publishing or
		// reconnecting. Recheck service availability and the billing lock.
		if changed && next != nil && prev != nil && h.requireRelease {
			if reconnected && h.catalog != nil && h.catalog.RuntimeMode != "" {
				c.gatewayReady = false
			}
			go h.refreshAsync(true)
		}
		if changed && h.e.Hub != nil {
			h.e.Hub.Publish(Event{Type: "ai.catalog"})
		}
	}()
}

func fetchRelease(base, token string, prev *catalog.ClientRelease) (*catalog.ClientRelease, bool, string) {
	req, err := http.NewRequest("GET", base+gwPrefix+"/client-config?"+clientQuery, nil)
	if err != nil {
		return nil, false, "network"
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if prev != nil {
		req.Header.Set("If-None-Match", `"`+prev.Version+`"`)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, false, "network"
	}
	defer res.Body.Close()
	supported := res.Header.Get("X-HH-Config-Sync") == "1"
	switch res.StatusCode {
	case 304:
		if prev == nil {
			return nil, supported, "invalid"
		}
		return prev, supported, ""
	case 401, 403:
		v := &catalog.ClientRelease{AppID: "cut", Schema: 1, Restricted: true, Plans: []catalog.ClientPlan{}}
		v.Version = v.Digest()
		return v, supported, "auth"
	case 200:
		b, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		var v catalog.ClientRelease
		if err == nil && len(b) <= 4<<20 && json.Unmarshal(b, &v) == nil && validRelease(&v) {
			return &v, supported, ""
		}
		return nil, supported, "invalid"
	}
	return nil, supported, "server"
}

// Apply only to the detached local view, never to the shared legacy disk catalog.
func (h *AIHub) applyRelease(out *AICatalog) {
	c := h.releaseLocked()
	// A valid empty manifest (including revision zero) is authoritative. Once
	// the desktop subscribes, never use the public catalog as a fallback.
	if !c.managed() && !h.requireRelease {
		return
	}
	if c != nil && h.cloudUser != nil {
		out.ConfigOwner = h.cloudUser.ID
	}
	if c.managed() {
		out.Release = c.data
		out.Offline = c.offline
	} else {
		out.Release = &catalog.ClientRelease{AppID: "cut", Schema: 1, Restricted: c == nil, Plans: []catalog.ClientPlan{}}
		out.Offline = c != nil && c.offline
	}
	out.Offline = out.Offline || (c != nil && c.gatewayOffline)
	out.BillingLocked = out.BillingLocked || out.Offline || out.Release.Restricted ||
		(h.requireRelease && (!c.managed() || !c.gatewayReady))
	if out.BillingLocked {
		out.TestAccess = false
	}
	out.Version += ":" + out.Release.Version
	allowed := map[string]string{}
	rank := map[string]int{}
	for i, p := range out.Release.Plans {
		if _, ok := rank[p.FeatureID]; !ok {
			rank[p.FeatureID] = i
		}
		allowed[p.FeatureID] = p.Name
	}
	caps := out.Capabilities[:0]
	for _, cap := range out.Capabilities {
		services := cap.Services[:0]
		for _, s := range cap.Services {
			if !s.Local && s.Skill == "" {
				name, ok := allowed[s.FeatureID]
				if !ok || !hasRunner(cap.ID) || (h.requireRelease && (c == nil || !c.gatewayReady)) {
					continue
				}
				if out.BillingLocked {
					s.Available, s.Reason = false, "断网，或站长还没有开放收费功能"
				}
				if cap.ID != "sfx" {
					cap.Name = name
				}
			}
			services = append(services, s)
		}
		cap.Services = services
		if len(services) > 0 {
			caps = append(caps, cap)
		}
	}
	position := func(cap AICapability) int {
		for _, s := range cap.Services {
			if i, ok := rank[s.FeatureID]; ok {
				return i
			}
		}
		return len(out.Release.Plans)
	}
	sort.SliceStable(caps, func(i, j int) bool { return position(caps[i]) < position(caps[j]) })
	out.Capabilities = caps
}
