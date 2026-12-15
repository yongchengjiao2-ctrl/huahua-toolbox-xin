// cut-control starts a loopback-only management and billing preview. The
// production routes are hosted in core-engine and use MembershipBilling.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"huahua-toolbox/core-engine/internal/cutgw"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type previewLedger struct {
	sync.Mutex
	remaining int64
	pending   map[string]int64
}

func token() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func (l *previewLedger) Reserve(_, _, _ string, m int64) (string, int64, error) {
	l.Lock()
	defer l.Unlock()
	if m < 0 || m > l.remaining {
		return "", 0, errors.New("测试积分不足")
	}
	l.remaining -= m
	id := token()
	l.pending[id] = m
	return id, m, nil
}
func (l *previewLedger) Settle(id string, m int64) error {
	l.Lock()
	defer l.Unlock()
	n, ok := l.pending[id]
	if !ok || m < 0 || m > n {
		return errors.New("测试订单无效")
	}
	l.remaining += n - m
	delete(l.pending, id)
	return nil
}
func (l *previewLedger) Refund(id, _ string) error { return l.Settle(id, 0) }
func (l *previewLedger) Balance(string) (int64, error) {
	l.Lock()
	defer l.Unlock()
	return l.remaining, nil
}
func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	data := flag.String("data", "", "isolated server data")
	watch := flag.Bool("watch-stdin", false, "stop on stdin close")
	flag.Parse()
	if *data == "" {
		log.Fatal("--data required")
	}
	st, err := cutgw.NewStore(*data, "")
	check(err)
	if _, err := os.Stat(filepath.Join(*data, "cut-gateway", "routes.json")); os.IsNotExist(err) {
		for _, v := range []struct {
			cap, name, unit string
			price           float64
		}{{"vision", "模拟 · 画面分析", "张", .1}, {"copywrite", "模拟 · 文案", "次", .2}} {
			_, err := st.Upsert(cutgw.Route{ID: "a6." + v.cap, Name: v.name, Unit: v.unit, BasePrice: v.price, Multiplier: 1.5, Provider: "a6", Capability: v.cap, Kind: cutgw.KindChat, BaseURL: "https://a6api.vip/v1", Model: "gpt-4o-mini", Enabled: true, Default: true, Tags: []string{"模拟"}})
			check(err)
		}
	}
	user, admin := token(), token()
	mux := http.NewServeMux()
	gw := cutgw.New(st, cutgw.RouteOptions{Preview: true, Billing: &previewLedger{remaining: 100 * cutgw.Scale, pending: map[string]int64{}}, ResolveUser: func(r *http.Request) (string, bool, bool) {
		switch r.Header.Get("Authorization") {
		case "Bearer " + admin:
			return "admin", true, true
		case "Bearer " + user:
			return "preview", false, true
		}
		return "", false, false
	}})
	gw.RegisterRoutes(mux)
	mux.HandleFunc("GET /admin-ui/", cutgw.Console)
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+user {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"id": "preview", "username": "preview", "displayName": "模拟账户"}})
	})
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	check(err)
	state := map[string]any{"url": "http://" + ln.Addr().String(), "user": user, "admin": admin, "pid": os.Getpid()}
	if *watch {
		check(json.NewEncoder(os.Stdout).Encode(state))
		go func() { io.Copy(io.Discard, os.Stdin); ln.Close() }()
	} else {
		f, err := os.OpenFile(filepath.Join(*data, "control.json"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		check(err)
		check(json.NewEncoder(f).Encode(state))
		check(f.Close())
	}
	srv := http.Server{ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != ln.Addr().String() || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != state["url"] {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.URL.Path != "/admin-ui/" && r.URL.Path != "/api/v1/auth/me" && r.URL.Path != "/api/v1/cut/ai/catalog" && r.URL.Path != "/api/v1/cut/v1/balance" && r.URL.Path != "/api/v1/cut/v1/chat/completions" && r.URL.Path != "/api/v1/cut/v1/models" && !strings.HasPrefix(r.URL.Path, "/api/v1/cut/admin/connectors") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})}
	if err := srv.Serve(ln); !errors.Is(err, net.ErrClosed) {
		check(err)
	}
}
