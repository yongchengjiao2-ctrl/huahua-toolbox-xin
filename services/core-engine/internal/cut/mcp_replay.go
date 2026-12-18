package cut

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"time"
)

// HTTP and the stdio bridge both carry the negotiated Mcp-Session-Id.
// Only deduplicate modifying requests. Polling reads must remain fresh.
type mcpReplay struct {
	done   chan struct{}
	at     time.Time
	result *rpcResp
}

func (s *MCPServer) handleSession(ctx context.Context, sid, client string, req rpcReq) *rpcResp {
	var p struct{ Name string }
	if req.Method != "tools/call" || len(req.ID) == 0 || string(req.ID) == "null" || json.Unmarshal(req.Params, &p) != nil || !(p.Name == "batch_edit" || p.Name == "submit_edit_plan" || p.Name == "undo" || p.Name == "redo" || slices.Contains(OpTypes, p.Name)) {
		return s.Handle(ctx, client, req)
	}
	raw, _ := json.Marshal([]any{sid, req.ID, req.Params})
	key := sha256.Sum256(raw)
	s.mu.Lock()
	if s.replays == nil {
		s.replays = map[[32]byte]*mcpReplay{}
	}
	var oldest [32]byte
	var at time.Time
	for k, r := range s.replays {
		if r.at.IsZero() {
			continue
		}
		if time.Since(r.at) > 10*time.Minute {
			delete(s.replays, k)
			continue
		}
		if at.IsZero() || r.at.Before(at) {
			oldest, at = k, r.at
		}
	}
	if r := s.replays[key]; r != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-r.done:
			return r.result
		}
	}
	if len(s.replays) >= 256 {
		if at.IsZero() {
			s.mu.Unlock()
			return &rpcResp{JSONRPC: "2.0", ID: req.ID, Error: &rpcErr{-32000, "等待已有操作完成"}}
		}
		delete(s.replays, oldest)
	}
	r := &mcpReplay{done: make(chan struct{})}
	s.replays[key] = r
	s.mu.Unlock()
	defer func() { s.mu.Lock(); r.at = time.Now(); close(r.done); s.mu.Unlock() }()
	r.result = s.Handle(ctx, client, req)
	return r.result
}
