package webmaster

import (
	"encoding/json"
	"sync"

	"huahua-toolbox/core-engine/internal/ws"
)

type wsClient struct {
	conn      *ws.Conn
	isAdmin   bool
	adminID   string
	sessionID string
	ownerKey  string
}

type SupportHub struct {
	mu      sync.RWMutex
	clients map[*wsClient]struct{}
}

func newSupportHub() *SupportHub {
	return &SupportHub{
		clients: make(map[*wsClient]struct{}),
	}
}

func (h *SupportHub) register(c *wsClient) (adminCount int, sessionOnline bool) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	adminCount, sessionOnline = h.countsLocked(c.sessionID)
	h.mu.Unlock()
	return adminCount, sessionOnline
}

func (h *SupportHub) unregister(c *wsClient) (adminCount int, sessionOnline bool) {
	h.mu.Lock()
	delete(h.clients, c)
	adminCount, sessionOnline = h.countsLocked(c.sessionID)
	h.mu.Unlock()
	_ = c.conn.Close()
	return adminCount, sessionOnline
}

func (h *SupportHub) countsLocked(sessionID string) (adminCount int, sessionOnline bool) {
	for cl := range h.clients {
		if cl.isAdmin {
			adminCount++
		} else if sessionID != "" && cl.sessionID == sessionID {
			sessionOnline = true
		}
	}
	return adminCount, sessionOnline
}

func (h *SupportHub) Stats() (adminCount int, onlineSessions map[string]bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	onlineSessions = make(map[string]bool)
	for cl := range h.clients {
		if cl.isAdmin {
			adminCount++
		} else if cl.sessionID != "" {
			onlineSessions[cl.sessionID] = true
		}
	}
	return adminCount, onlineSessions
}

func (h *SupportHub) IsAdminOnline() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for cl := range h.clients {
		if cl.isAdmin {
			return true
		}
	}
	return false
}

func (h *SupportHub) BroadcastToAdmins(event map[string]any) {
	raw, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.RLock()
	targets := make([]*wsClient, 0, len(h.clients))
	for cl := range h.clients {
		if cl.isAdmin {
			targets = append(targets, cl)
		}
	}
	h.mu.RUnlock()
	for _, cl := range targets {
		_ = cl.conn.WriteText(raw)
	}
}

func (h *SupportHub) BroadcastToSession(sessionID string, event map[string]any) {
	if sessionID == "" {
		return
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.RLock()
	targets := make([]*wsClient, 0, 4)
	for cl := range h.clients {
		if cl.isAdmin || cl.sessionID == sessionID {
			targets = append(targets, cl)
		}
	}
	h.mu.RUnlock()
	for _, cl := range targets {
		_ = cl.conn.WriteText(raw)
	}
}

func (h *SupportHub) BroadcastAll(event map[string]any) {
	raw, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.RLock()
	targets := make([]*wsClient, 0, len(h.clients))
	for cl := range h.clients {
		targets = append(targets, cl)
	}
	h.mu.RUnlock()
	for _, cl := range targets {
		_ = cl.conn.WriteText(raw)
	}
}

func (h *SupportHub) CloseAll() {
	h.mu.Lock()
	targets := make([]*wsClient, 0, len(h.clients))
	for cl := range h.clients {
		targets = append(targets, cl)
	}
	h.clients = make(map[*wsClient]struct{})
	h.mu.Unlock()
	for _, cl := range targets {
		_ = cl.conn.Close()
	}
}
