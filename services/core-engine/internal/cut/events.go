package cut

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event 通过 SSE 推给界面。界面据此刷新时间线，并为 mcp / agent 的操作播放光标动画。
type Event struct {
	Type      string      `json:"type"`
	ProjectID string      `json:"projectId,omitempty"`
	Rev       int64       `json:"rev,omitempty"`
	Actor     *Actor      `json:"actor,omitempty"`
	Label     string      `json:"label,omitempty"`
	Ops       []Op        `json:"ops,omitempty"`
	Results   []*OpResult `json:"results,omitempty"`
	Data      any         `json:"data,omitempty"`
	At        int64       `json:"at"`
}

type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
	left time.Time // 最后一个界面断开的时刻
}

// uiGrace：界面断开后这么久之内当作正在重连，执行照原来的节奏继续；再久就是关掉了，直接写完。
const uiGrace = 5 * time.Second

func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

func (h *Hub) Publish(ev Event) {
	ev.At = time.Now().UnixMilli()
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- b:
		default: // 慢订阅者丢弃，界面收到 rev 跳变会整体刷新
		}
	}
}

func (h *Hub) Subscribe() (chan []byte, func()) {
	ch := make(chan []byte, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		if len(h.subs) == 0 {
			h.left = time.Now()
		}
		h.mu.Unlock()
	}
}

// Watched：有界面连着，或者刚断开、多半马上会重新连上。
func (h *Hub) Watched() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) > 0 || !h.left.IsZero() && time.Since(h.left) < uiGrace
}

func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// ServeSSE 输出 text/event-stream。missed 在订阅以后才调用，返回要补发的事件，中间不会再漏。
func (h *Hub) ServeSSE(w http.ResponseWriter, r *http.Request, missed func() []Event) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch, cancel := h.Subscribe()
	defer cancel()
	fmt.Fprintf(w, "retry: 1000\nevent: hello\ndata: {\"at\":%d}\n\n", time.Now().UnixMilli())
	for _, ev := range missed() {
		if b, err := json.Marshal(ev); err == nil {
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
	}
	fl.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
