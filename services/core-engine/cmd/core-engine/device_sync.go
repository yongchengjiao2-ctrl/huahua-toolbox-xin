package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
)

// This is a bounded presence list, never an approval or billing signal.
type deviceReceipt struct {
	Device   string `json:"device"`
	Version  string `json:"version"`
	Revision int64  `json:"revision"`
	Client   string `json:"client"`
	Failure  string `json:"failure,omitempty"`
}
type deviceStatus struct {
	deviceReceipt
	owner       string
	Target      int64     `json:"target"`
	Seen        time.Time `json:"seen"`
	Applied     time.Time `json:"applied,omitempty"`
	LastFailure string    `json:"lastFailure,omitempty"`
	Online      bool      `json:"online"`
}
type syncPresence struct {
	mu      sync.Mutex
	devices map[string]deviceStatus
	sampled time.Time
	live    catalog.ReleaseEvent
}

func (p *syncPresence) record(uid string, d deviceReceipt, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := uid + "\x00" + d.Device
	row := p.devices[key]
	row.owner = uid
	if row.Seen.IsZero() && len(p.devices) >= 4096 {
		var oldest string
		for k, v := range p.devices {
			if oldest == "" || v.Seen.Before(p.devices[oldest].Seen) {
				oldest = k
			}
		}
		delete(p.devices, oldest)
	}
	row.Device, row.Client, row.Seen, row.Failure = d.Device, d.Client, now, d.Failure
	if d.Failure == "" {
		row.Applied, row.Version, row.Revision = now, d.Version, d.Revision
	} else {
		row.LastFailure = d.Failure
	}
	p.devices[key] = row
}
func (p *syncPresence) list(now time.Time) []deviceStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []deviceStatus{}
	for key, v := range p.devices {
		if now.Sub(v.Seen) > 24*time.Hour {
			delete(p.devices, key)
			continue
		}
		v.Online = now.Sub(v.Seen) < 45*time.Second
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seen.After(out[j].Seen) })
	return out
}

// Coalesce revision checks across waiting clients. Never put a plan, token or
// user id in the notification. Authorization is rechecked on the actual pull.
func (p *syncPresence) revision(reg *catalog.Registry, uid string) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.sampled) >= 300*time.Millisecond {
		live, err := reg.ReleaseState()
		if err != nil {
			return 0, err
		}
		p.live, p.sampled = live, time.Now()
	}
	if p.live.Legacy && !(p.live.Pilot() && p.live.Tester == uid) {
		return 0, nil
	}
	return p.live.Revision, nil
}
func registerDeviceSync(mux *http.ServeMux, svc configdraft.Service) {
	p := &syncPresence{devices: make(map[string]deviceStatus)}
	svc.Prices.Registry.PilotDevices = func(tester string, revision int64, version string) []catalog.PilotDevice {
		out := []catalog.PilotDevice{}
		for _, v := range p.list(time.Now().UTC()) {
			if v.owner != tester {
				continue
			}
			out = append(out, catalog.PilotDevice{Device: v.Device, Client: v.Client, Version: v.Version, Revision: v.Revision, Seen: v.Seen, Online: v.Online, Failure: v.Failure, Matched: v.Failure == "" && !v.Applied.IsZero() && v.Revision == revision && v.Version == version})
		}
		return out
	}
	registerDeviceList(mux, svc, p)
	mux.HandleFunc("/api/v1/cut/client-config/watch", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		u := currentPrincipal(r)
		if u == nil {
			writeErr(w, 401, "请登录")
			return
		}
		if r.Method != "GET" {
			writeErr(w, 405, "只支持读取")
			return
		}
		revision, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil || revision < 0 {
			writeErr(w, 400, "版本无效")
			return
		}
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		end := time.NewTimer(15 * time.Second)
		defer end.Stop()
		for {
			current, err := p.revision(svc.Prices.Registry, u.ID)
			if err != nil {
				writeErr(w, 503, "配置暂不可用")
				return
			}
			if current != revision {
				writeJSON(w, 200, map[string]bool{"changed": true})
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-end.C:
				w.WriteHeader(204)
				return
			case <-tick.C:
			}
		}
	})
	mux.HandleFunc("/api/v1/cut/client-config/receipt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		u := currentPrincipal(r)
		if u == nil {
			writeErr(w, 401, "请登录")
			return
		}
		if r.Method != "POST" {
			writeErr(w, 405, "只支持回执")
			return
		}
		var d deviceReceipt
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&d) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
			writeErr(w, 400, "回执格式错误")
			return
		}
		version, features := cut.ClientProfile()
		if _, err := hex.DecodeString(d.Device); err != nil || len(d.Device) != 32 || d.Client != version {
			writeErr(w, 400, "设备或版本无效")
			return
		}
		switch d.Failure {
		case "":
			view, err := svc.ForUser("cut", u.ID, configdraft.Client{Version: version, Schema: 1, Features: features})
			if err != nil {
				writeErr(w, 503, "配置暂不可用")
				return
			}
			if d.Version != view.Version || d.Revision != view.Revision {
				writeErr(w, 409, "请重新同步")
				return
			}
		case "network", "invalid", "server", "cache", "auth":
		default:
			writeErr(w, 400, "未知状态")
			return
		}
		p.record(u.ID, d, time.Now().UTC())
		w.WriteHeader(204)
	})
}

// registerDeviceList 是站长后台的设备同步列表，只读内存里的在线记录。
func registerDeviceList(mux *http.ServeMux, svc configdraft.Service, p *syncPresence) {
	mux.HandleFunc(adminaccess.SyncDevices, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != "GET" {
			writeErr(w, 405, "只支持读取")
			return
		}
		if r.URL.Query().Get("profile") == "1" {
			version, features := cut.ClientProfile()
			writeJSON(w, 200, map[string]any{"client": configdraft.Client{Schema: 1, Version: version, Features: features}})
			return
		}
		live, err := svc.Prices.Registry.ReleaseState()
		if err != nil {
			writeErr(w, 503, "配置暂不可用")
			return
		}
		items := p.list(time.Now().UTC())
		for i := range items {
			if !live.Legacy || live.Pilot() && live.Tester == items[i].owner {
				items[i].Target = live.Revision
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "readOnly": svc.Prices.Gateway.MCPOnly()})
	})
}
