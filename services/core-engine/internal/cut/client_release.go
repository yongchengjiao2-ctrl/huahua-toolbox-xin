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

const cutClientVersion = "0.1.0"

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
	path     string
	data     *catalog.ClientRelease
	offline  bool
	fetching bool
}

func (c *releaseCache) managed() bool {
	return c != nil && c.data != nil && (c.data.Revision > 0 || c.data.Restricted)
}

func validRelease(v *catalog.ClientRelease) bool {
	return v != nil && v.Schema == 1 && v.AppID == "cut" && v.Revision >= 0 && v.Plans != nil && v.Version == v.Digest()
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
		next := fetchRelease(base, token, prev)
		h.mu.Lock()
		defer h.mu.Unlock()
		c.fetching = false
		if h.release != c || h.CloudURL != base || h.CloudTok != token {
			return
		}
		offline := next == nil
		changed := prev != nil && offline != c.offline
		c.offline = offline
		if next != nil && (prev == nil || next.Version != prev.Version) {
			c.data = next
			changed = true
			if b, err := json.Marshal(next); err == nil {
				temp := c.path + ".tmp"
				if os.WriteFile(temp, b, 0600) == nil {
					_ = os.Rename(temp, c.path)
				}
			}
		}
		if changed && h.e.Hub != nil {
			h.e.Hub.Publish(Event{Type: "ai.catalog"})
		}
	}()
}

func fetchRelease(base, token string, prev *catalog.ClientRelease) *catalog.ClientRelease {
	req, err := http.NewRequest("GET", base+gwPrefix+"/client-config?"+clientQuery, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if prev != nil {
		req.Header.Set("If-None-Match", `"`+prev.Version+`"`)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 304:
		return prev
	case 401, 403:
		v := &catalog.ClientRelease{AppID: "cut", Schema: 1, Restricted: true, Plans: []catalog.ClientPlan{}}
		v.Version = v.Digest()
		return v
	case 200:
		b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		var v catalog.ClientRelease
		if err == nil && json.Unmarshal(b, &v) == nil && validRelease(&v) {
			return &v
		}
	}
	return nil
}

// Apply only to the detached local view, never to the shared legacy disk catalog.
func (h *AIHub) applyRelease(out *AICatalog) {
	c := h.releaseLocked()
	if !c.managed() {
		return
	}
	out.Release = c.data
	out.Offline = c.offline
	out.Version += ":" + c.data.Version
	allowed := map[string]string{}
	rank := map[string]int{}
	for i, p := range c.data.Plans {
		if _, ok := rank[p.FeatureID]; !ok {
			rank[p.FeatureID] = i
		}
		allowed[p.FeatureID] = p.Name
	}
	caps := out.Capabilities[:0]
	for _, cap := range out.Capabilities {
		services := cap.Services[:0]
		for _, s := range cap.Services {
			if !s.Local && s.Skill == "" && hasRunner(cap.ID) {
				name, ok := allowed[s.FeatureID]
				if !ok {
					continue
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
		return len(c.data.Plans)
	}
	sort.SliceStable(caps, func(i, j int) bool { return position(caps[i]) < position(caps[j]) })
	out.Capabilities = caps
}
