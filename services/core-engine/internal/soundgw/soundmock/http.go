package soundmock

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/soundgw"
)

// Server 用的是正式的接口、报价、账本、会员积分和任务库，只有供应商、存储桶和登录是模拟的。
type Server struct {
	Provider *Provider
	service  *soundgw.Service
	members  *membership.Engine
	mux      *http.ServeMux
	balance  int64

	mu    sync.Mutex
	users map[string]bool
}

// Options：Dir 里放全部数据；用同一个目录重启就能测恢复。
type Options struct {
	Dir         string
	Faults      Faults
	Balance     int64 // 每个账号第一次出现时的余额，微积分
	Member      bool  // 新账号是会员，九折
	ClosedKinds []soundgw.Kind
}

func New(o Options) (*Server, error) {
	if !o.Faults.valid() || o.Balance < 0 {
		return nil, errors.New("模拟参数不对")
	}
	// 数据放在单独的子目录，不会和正式程序的数据混在一起。
	members, err := membership.NewEngine(filepath.Join(o.Dir, "mock-members"))
	if err != nil {
		return nil, err
	}
	members.SetFirstMonthFreeNoPoints(false)
	s := &Server{Provider: NewProvider(o.Faults), members: members, mux: http.NewServeMux(), balance: o.Balance, users: map[string]bool{}}
	usersFile := filepath.Join(o.Dir, "mock-users.json")
	if b, err := os.ReadFile(usersFile); err == nil {
		if err = json.Unmarshal(b, &s.users); err != nil {
			return nil, err
		}
	}
	s.service, err = soundgw.New(soundgw.ServiceOptions{
		Dir: filepath.Join(o.Dir, "mock-sound"), MasterKey: "sound-mock", Members: members,
		User: func(r *http.Request) (soundgw.Account, bool) {
			if strings.HasPrefix(r.URL.Path, soundgw.AdminPrefix) {
				return soundgw.Account{ID: "admin", Super: true}, true
			}
			id := account(r)
			if id == "" || id == "expired" {
				return soundgw.Account{}, false
			}
			return soundgw.Account{ID: id}, s.enroll(id, usersFile, o.Member) == nil
		},
		FindUser:  func(id string) (soundgw.User, bool) { return named(id), id != "" },
		ListUsers: s.list,
		OpenJobs: func(d soundgw.PipelineDeps) (soundgw.Jobs, error) {
			return soundgw.NewJobs(soundgw.Options{Dir: d.Dir, Key: d.Key, Provider: s.Provider, Ledger: d.Ledger, Cost: d.Cost, Drain: time.Second,
				ExpectGenerate: time.Duration(max(1, o.Faults.GenerateMs)) * time.Millisecond, ExpectSplit: time.Duration(max(1, o.Faults.SplitMs)) * time.Millisecond})
		},
		CheckStorage: func(context.Context, soundgw.ProviderConfig) soundgw.CheckResult {
			return soundgw.CheckResult{OK: true, Checked: []string{"桶是私有的", "可以上传", "可以删除"}, Skipped: []string{"生成服务能否读取这个桶"}, Message: "模拟的存储桶，可以使用"}
		},
	})
	if err != nil {
		return nil, err
	}
	s.service.Register(s.mux)
	if err = s.setup(o.ClosedKinds); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) Close() error { return s.service.Close() }

func account(r *http.Request) string {
	return strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
}

func named(id string) soundgw.User {
	return soundgw.User{ID: id, Username: id, DisplayName: "测试 " + id}
}

func (s *Server) list() []soundgw.User {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := []string{"demo", "editor", "tester"}
	for id := range s.users {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	var out []soundgw.User
	for _, id := range ids {
		out = append(out, named(id))
	}
	return out
}

// enroll 在账号第一次出现时给它初始余额。
func (s *Server) enroll(id, file string, member bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users[id] {
		return nil
	}
	if err := s.setBalance(id, s.balance); err != nil {
		return err
	}
	if member {
		if _, err := s.members.AdminGiftMonth(id, "联调", "sound-mock", time.Now().AddDate(-1, 0, 0)); err != nil {
			return err
		}
	}
	s.users[id] = true
	b, err := json.Marshal(s.users)
	if err == nil {
		err = os.WriteFile(file, b, 0o600)
	}
	return err
}

func (s *Server) Balance(id string) int64 {
	st, _, _, _ := s.members.GetState(id)
	return st.TotalAvailableMicros()
}

func (s *Server) setBalance(id string, micros int64) error {
	delta := micros - s.Balance(id)
	if delta == 0 {
		return nil
	}
	op := make([]byte, 12)
	_, _ = rand.Read(op)
	_, _, err := s.members.ChangeWallet("sound-mock", membership.WalletChange{RequestID: "mock-" + hex.EncodeToString(op), UserID: id, Kind: "adjustment", Micros: delta, Note: "联调设置余额"})
	return err
}

// admin 走真正的后台接口，配置的校验、版本和写法都和正式一致。
func (s *Server) admin(method string, in map[string]any) (map[string]any, error) {
	b, _ := json.Marshal(in)
	r := httptest.NewRequest(method, soundgw.AdminPrefix+"config", bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		return nil, errors.New("模拟配置没有保存：" + w.Body.String())
	}
	return out, nil
}

// setup 第一次启动时填好一份能直接用的配置；用旧目录重启时保留上次改过的。
func (s *Server) setup(closed []soundgw.Kind) error {
	now, err := s.admin("GET", nil)
	if err != nil {
		return err
	}
	if now["hasKey"] != true {
		kinds := map[soundgw.Kind]any{}
		for i, k := range soundgw.Kinds {
			kinds[k] = map[string]any{"open": true, "micros": []int{300_000, 300_000, 400_000, 300_000, 200_000}[i]}
		}
		if _, err = s.admin("PUT", map[string]any{"version": now["version"], "mode": soundgw.ModeLive, "confirmLive": true, "model": "mock-audio", "apiKey": "mock-key-not-a-real-one",
			"storage":    map[string]string{"bucket": "mock-bucket", "accessKey": "mock-access", "secretKey": "mock-secret"},
			"baseMicros": 600_000, "splitMicros": 200_000, "splitOpen": true, "kinds": kinds}); err != nil {
			return err
		}
	}
	if len(closed) > 0 {
		return s.change("", &closed)
	}
	return nil
}

// change 改模式和开放的类。
func (s *Server) change(mode soundgw.Mode, closed *[]soundgw.Kind) error {
	now, err := s.admin("GET", nil)
	if err != nil {
		return err
	}
	in := map[string]any{"version": now["version"], "confirmLive": true}
	if mode != "" {
		in["mode"] = mode
	}
	if closed != nil {
		kinds := now["kinds"].(map[string]any)
		for _, k := range *closed {
			if !slices.Contains(soundgw.Kinds, k) {
				return errors.New("没有这一类：" + string(k))
			}
		}
		for _, k := range soundgw.Kinds {
			if v, ok := kinds[string(k)].(map[string]any); ok {
				v["open"] = !slices.Contains(*closed, k)
			}
		}
		in["kinds"] = kinds
	}
	_, err = s.admin("PUT", in)
	return err
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func refuse(w http.ResponseWriter, code int, id, msg string) {
	reply(w, code, map[string]any{"error": map[string]string{"code": id, "message": msg}})
}

func loopback(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		if !loopback(o) {
			refuse(w, 403, "forbidden", "只能在本机使用")
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", o)
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range")
		h.Set("Access-Control-Expose-Headers", "X-Content-SHA256, Content-Range")
		h.Set("Vary", "Origin")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
	}
	if r.URL.Path == "/mock" {
		s.control(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

type controlBody struct {
	Faults
	User          string          `json:"user"` // 改谁的余额，默认 demo
	BalanceMicros *int64          `json:"balanceMicros"`
	Member        bool            `json:"member"` // 送 30 天会员，之后九折
	ClosedKinds   *[]soundgw.Kind `json:"closedKinds"`
	Mode          soundgw.Mode    `json:"mode"`
}

// control：GET 看当前设置，POST 改（没写的保持原样）。
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	in := controlBody{Faults: s.Provider.Faults(), User: "demo"}
	in.Silent = slices.Clone(in.Silent)
	if q := r.URL.Query().Get("user"); q != "" {
		in.User = q
	}
	if r.Method == "POST" {
		d := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
		d.DisallowUnknownFields() // 写错的字段要报错，免得以为已经生效
		err := d.Decode(&in)
		if err == nil && (in.User == "" || in.BalanceMicros != nil && *in.BalanceMicros < 0) {
			err = errors.New("账号或余额不对")
		}
		if err == nil {
			err = s.Provider.Set(in.Faults)
		}
		if err == nil && (in.ClosedKinds != nil || in.Mode != "") {
			err = s.change(in.Mode, in.ClosedKinds)
		}
		if err == nil && (in.BalanceMicros != nil || in.Member) {
			err = s.edit(in)
		}
		if err != nil {
			refuse(w, 400, "invalid", "模拟参数不对："+err.Error())
			return
		}
	}
	now, err := s.admin("GET", nil)
	if err != nil {
		refuse(w, 500, "internal", err.Error())
		return
	}
	g, sp := s.Provider.Calls()
	reply(w, 200, map[string]any{"faults": s.Provider.Faults(), "mode": now["mode"], "kinds": now["kinds"], "user": in.User,
		"balanceMicros": s.Balance(in.User), "calls": map[string]int{"generate": g, "split": sp}, "ledger": s.service.Receipts(in.User)})
}

func (s *Server) edit(in controlBody) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Member {
		if _, err := s.members.AdminGiftMonth(in.User, "联调", "sound-mock", time.Now().AddDate(-1, 0, 0)); err != nil {
			return err
		}
	}
	if in.BalanceMicros != nil {
		return s.setBalance(in.User, *in.BalanceMicros)
	}
	return nil
}
