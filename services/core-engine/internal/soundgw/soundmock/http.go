package soundmock

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/soundgw"
)

// 最小 HTTP 层，接口照 docs/sound-design/约定.md。SD-02 的 HTTP 层做好后换掉。

const (
	userBase  = "/api/v1/cut/sound"
	adminBase = "/api/v1/cut/admin/sound"
)

var kindNames = map[soundgw.Kind]string{soundgw.FX: "特殊音效", soundgw.Foley: "拟音", soundgw.Music: "音乐", soundgw.Voice: "人声", soundgw.Ambience: "环境声"}

type kindPrice struct {
	Open   bool   `json:"open"`
	Micros *int64 `json:"micros"`
}

type config struct {
	Version     int                        `json:"-"`
	Mode        soundgw.Mode               `json:"mode"`
	TesterIDs   []string                   `json:"testerIds"`
	Model       string                     `json:"model"`
	Bucket      string                     `json:"-"`
	HasKey      bool                       `json:"-"`
	HasStorage  bool                       `json:"-"`
	BaseMicros  *int64                     `json:"baseMicros"`
	SplitMicros *int64                     `json:"splitMicros"`
	SplitOpen   bool                       `json:"splitOpen"`
	Kinds       map[soundgw.Kind]kindPrice `json:"kinds"`
	Cost        struct {
		Generate float64 `json:"generateYuanPerMin"`
		Split    float64 `json:"splitYuanPerMin"`
	} `json:"cost"`
}

type quote struct {
	order   soundgw.Order
	version string
	expires time.Time
	request string // 用掉它的请求
}

type Server struct {
	Provider *Provider
	Ledger   *Ledger
	jobs     soundgw.Jobs
	mu       sync.Mutex
	cfg      config
	quotes   map[string]*quote
}

// Options：Dir 里放任务库、声音和假账本；重启同一个目录就能测恢复。
type Options struct {
	Dir         string
	Faults      Faults
	Balance     int64
	DiscountPpm int64
	ClosedKinds []soundgw.Kind
}

func New(o Options) (*Server, error) {
	if !o.Faults.valid() || o.DiscountPpm < 0 || o.DiscountPpm > 1_000_000 || o.Balance < 0 {
		return nil, errors.New("模拟参数不对")
	}
	ledger, err := OpenLedger(filepath.Join(o.Dir, "mock-ledger.json"), o.Balance, o.DiscountPpm)
	if err != nil {
		return nil, err
	}
	s := &Server{Provider: NewProvider(o.Faults), Ledger: ledger, quotes: map[string]*quote{}}
	micros := func(v int64) *int64 { return &v }
	s.cfg = config{Version: 1, Mode: soundgw.ModeLive, TesterIDs: []string{}, Model: "mock-audio", Bucket: "mock-bucket", HasKey: true, HasStorage: true,
		BaseMicros: micros(600_000), SplitMicros: micros(200_000), SplitOpen: true, Kinds: map[soundgw.Kind]kindPrice{}}
	s.cfg.Cost.Generate, s.cfg.Cost.Split = 6, 0.35
	for i, k := range soundgw.Kinds {
		s.cfg.Kinds[k] = kindPrice{Open: !slices.Contains(o.ClosedKinds, k), Micros: micros([]int64{300_000, 300_000, 400_000, 300_000, 200_000}[i])}
	}
	key := sha256.Sum256([]byte("sound-mock"))
	s.jobs, err = soundgw.NewJobs(soundgw.Options{Dir: o.Dir, Key: key[:], Provider: s.Provider, Ledger: ledger, Drain: time.Second,
		ExpectGenerate: time.Duration(max(1, o.Faults.GenerateMs)) * time.Millisecond, ExpectSplit: time.Duration(max(1, o.Faults.SplitMs)) * time.Millisecond,
		Cost: func() soundgw.Cost {
			s.mu.Lock()
			defer s.mu.Unlock()
			return soundgw.Cost{GenerateE6: int64(s.cfg.Cost.Generate * 1e6), SplitE6: int64(s.cfg.Cost.Split * 1e6)}
		}})
	return s, err
}

func (s *Server) Close() error { return s.jobs.Close() }

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func refuse(w http.ResponseWriter, code int, id, msg string) {
	reply(w, code, map[string]any{"error": map[string]string{"code": id, "message": msg}})
}

func fault(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, soundgw.ErrInsufficient):
		refuse(w, 402, "insufficient", "积分不足")
	case errors.Is(err, soundgw.ErrRequote):
		refuse(w, 409, "price_changed", "价格有变化，请重新确认")
	case errors.Is(err, soundgw.ErrNotFound):
		refuse(w, 404, "not_found", "没有这个任务")
	case errors.Is(err, soundgw.ErrConflict):
		refuse(w, 409, "conflict", "同一个请求的内容变了")
	case errors.Is(err, soundgw.ErrExpired):
		refuse(w, 410, "expired", "声音已过保存期")
	case errors.Is(err, soundgw.ErrInvalid):
		refuse(w, 400, "invalid", "提交的内容不对：画面要是无声的 H.264 MP4，时长要和报价一致")
	default:
		refuse(w, 500, "internal", "服务器出错了，请稍后再试")
	}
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
	// 任何非空的 Bearer 都算登录，值就是账号；expired 用来测登录过期。
	user := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	path := r.URL.Path
	switch {
	case path == "/mock":
		s.control(w, r)
	case user == "expired":
		refuse(w, 401, "unauthorized", "登录已过期，请重新登录")
	case strings.HasPrefix(path, adminBase+"/"):
		s.admin(w, r, strings.TrimPrefix(path, adminBase))
	case strings.HasPrefix(path, userBase+"/"):
		if user == "" {
			refuse(w, 401, "unauthorized", "请先登录")
			return
		}
		s.user(w, r, user, strings.TrimPrefix(path, userBase))
	default:
		refuse(w, 404, "not_found", "没有这个接口")
	}
}

type controlBody struct {
	Faults
	User          string          `json:"user"` // 改谁的余额，默认 demo
	BalanceMicros *int64          `json:"balanceMicros"`
	DiscountPpm   *int64          `json:"discountPpm"`
	ClosedKinds   *[]soundgw.Kind `json:"closedKinds"`
	Mode          soundgw.Mode    `json:"mode"`
}

// control：GET 看当前设置，POST 改（没写的保持原样）。
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	in := controlBody{Faults: s.Provider.Faults(), User: "demo"}
	if r.Method == "POST" {
		if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || in.Mode != "" && in.Mode != soundgw.ModeOff && in.Mode != soundgw.ModeTest && in.Mode != soundgw.ModeLive ||
			in.DiscountPpm != nil && (*in.DiscountPpm < 0 || *in.DiscountPpm > 1_000_000) || in.BalanceMicros != nil && *in.BalanceMicros < 0 || s.Provider.Set(in.Faults) != nil {
			refuse(w, 400, "invalid", "模拟参数不对")
			return
		}
		if in.BalanceMicros != nil {
			if err := s.Ledger.SetBalance(in.User, *in.BalanceMicros); err != nil {
				fault(w, err)
				return
			}
		}
		if in.DiscountPpm != nil {
			s.Ledger.SetDiscount(*in.DiscountPpm)
		}
		s.mu.Lock()
		if in.ClosedKinds != nil {
			for _, k := range soundgw.Kinds {
				p := s.cfg.Kinds[k]
				p.Open = !slices.Contains(*in.ClosedKinds, k)
				s.cfg.Kinds[k] = p
			}
		}
		if in.Mode != "" {
			s.cfg.Mode = in.Mode
		}
		if in.ClosedKinds != nil || in.Mode != "" || in.DiscountPpm != nil {
			s.cfg.Version++
		}
		s.mu.Unlock()
	}
	g, sp := s.Provider.Calls()
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, map[string]any{"faults": s.Provider.Faults(), "mode": s.cfg.Mode, "discountPpm": s.Ledger.DiscountPpm(), "user": in.User,
		"balanceMicros": s.Ledger.Balance(in.User), "calls": map[string]int{"generate": g, "split": sp}, "ledger": s.Ledger.Entries()})
}

func (s *Server) open(user string) (bool, string) {
	switch {
	case s.cfg.Mode == soundgw.ModeOff:
		return false, "声音设计暂未开放"
	case s.cfg.Mode == soundgw.ModeTest && !slices.Contains(s.cfg.TesterIDs, user):
		return false, "声音设计正在测试，暂未对你开放"
	}
	return true, ""
}

func (s *Server) kinds() []map[string]any {
	out := []map[string]any{}
	for _, k := range soundgw.Kinds {
		p := s.cfg.Kinds[k]
		out = append(out, map[string]any{"id": k, "name": kindNames[k], "open": p.Open && p.Micros != nil, "micros": p.Micros})
	}
	return out
}

func (s *Server) user(w http.ResponseWriter, r *http.Request, user, path string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	route := r.Method + " " + parts[0]
	switch {
	case path == "/config" && r.Method == "GET":
		s.mu.Lock()
		defer s.mu.Unlock()
		ok, reason := s.open(user)
		reply(w, 200, map[string]any{"version": strconv.Itoa(s.cfg.Version), "mode": s.cfg.Mode, "open": ok, "reason": reason,
			"minDesignUs": soundgw.MinDesignUs, "minSplitUs": soundgw.MinSplitUs, "maxUs": soundgw.MaxUs, "baseMicros": s.cfg.BaseMicros,
			"splitMicros": s.cfg.SplitMicros, "splitOpen": s.cfg.SplitOpen && s.cfg.SplitMicros != nil, "kinds": s.kinds(),
			"discountPpm": s.Ledger.DiscountPpm(), "balanceMicros": s.Ledger.Balance(user)})
	case path == "/quotes" && r.Method == "POST":
		s.quote(w, r, user)
	case path == "/jobs" && r.Method == "POST":
		s.create(w, r, user)
	case path == "/jobs" && r.Method == "GET":
		list, err := s.jobs.Active(r.Context(), user)
		if err != nil {
			fault(w, err)
			return
		}
		reply(w, 200, map[string]any{"items": list})
	case route == "GET requests" && len(parts) == 2:
		s.job(w)(s.jobs.ByRequest(r.Context(), user, parts[1]))
	case route == "GET jobs" && len(parts) == 2:
		s.job(w)(s.jobs.Get(r.Context(), user, parts[1]))
	case route == "GET jobs" && len(parts) == 4 && parts[2] == "tracks":
		a, err := s.jobs.Track(r.Context(), user, parts[1], soundgw.Kind(parts[3]))
		if err != nil {
			fault(w, err)
			return
		}
		sum := sha256.Sum256(a.Data)
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("X-Content-SHA256", hex.EncodeToString(sum[:]))
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(a.Data))
	case route == "POST jobs" && len(parts) == 3 && parts[2] == "ack":
		if err := s.jobs.Ack(r.Context(), user, parts[1]); err != nil {
			fault(w, err)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	default:
		refuse(w, 404, "not_found", "没有这个接口")
	}
}

func (s *Server) job(w http.ResponseWriter) func(soundgw.Job, error) {
	return func(j soundgw.Job, err error) {
		if err != nil {
			fault(w, err)
			return
		}
		reply(w, 200, j)
	}
}

func (s *Server) quote(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Action        soundgw.Action `json:"action"`
		Kinds         []soundgw.Kind `json:"kinds"`
		DurationUs    int64          `json:"durationUs"`
		ConfigVersion string         `json:"configVersion"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		refuse(w, 400, "invalid", "请求内容不对")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok, reason := s.open(user); !ok {
		refuse(w, 403, "closed", reason)
		return
	}
	if in.ConfigVersion != strconv.Itoa(s.cfg.Version) {
		refuse(w, 409, "price_changed", "价格有变化，请重新确认")
		return
	}
	minUs := soundgw.MinDesignUs
	if in.Action == soundgw.Split {
		minUs = soundgw.MinSplitUs
	}
	if in.Action != soundgw.Design && in.Action != soundgw.Split || in.DurationUs < minUs || in.DurationUs > soundgw.MaxUs {
		refuse(w, 400, "invalid", "时长不在可用范围内")
		return
	}
	var kinds []soundgw.Kind
	for _, k := range soundgw.Kinds {
		if slices.Contains(in.Kinds, k) {
			kinds = append(kinds, k)
			if p := s.cfg.Kinds[k]; in.Action == soundgw.Design && (!p.Open || p.Micros == nil) {
				refuse(w, 403, "closed", kindNames[k]+"暂未开放")
				return
			}
		}
	}
	if len(kinds) == 0 || len(kinds) != len(in.Kinds) {
		refuse(w, 400, "invalid", "请至少选一类声音")
		return
	}
	line := func(id string, micros int64) soundgw.Line {
		return soundgw.Line{ID: id, Micros: ratio(micros, in.DurationUs, 1_000_000)}
	}
	var lines []soundgw.Line
	if in.Action == soundgw.Design {
		if s.cfg.BaseMicros == nil {
			refuse(w, 403, "closed", "声音设计暂未开放")
			return
		}
		lines = append(lines, line("base", *s.cfg.BaseMicros))
		for _, k := range kinds {
			lines = append(lines, line(string(k), *s.cfg.Kinds[k].Micros))
		}
	} else {
		if !s.cfg.SplitOpen || s.cfg.SplitMicros == nil {
			refuse(w, 403, "closed", "拆分声音暂未开放")
			return
		}
		for _, k := range kinds {
			lines = append(lines, line(string(k), *s.cfg.SplitMicros))
		}
	}
	var total int64
	for _, l := range lines {
		total += l.Micros
	}
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	qid := hex.EncodeToString(id)
	q := &quote{version: in.ConfigVersion, expires: time.Now().Add(5 * time.Minute),
		order: soundgw.Order{ID: "sd_" + qid, UserID: user, ConfigVersion: in.ConfigVersion, Action: in.Action, Kinds: kinds, DurationUs: in.DurationUs, Lines: lines, TotalMicros: total}}
	s.quotes[qid] = q
	tracks := []soundgw.Kind{}
	if in.Action == soundgw.Design && len(kinds) > 1 {
		tracks = append(tracks, soundgw.Full)
	}
	reply(w, 200, map[string]any{"quoteId": qid, "lines": lines, "totalMicros": total, "payableMicros": s.Ledger.Payable(total), "balanceMicros": s.Ledger.Balance(user),
		"tracks": append(tracks, kinds...), "expiresAt": q.expires.UTC().Format(time.RFC3339), "configVersion": in.ConfigVersion})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, user string) {
	r.Body = http.MaxBytesReader(w, r.Body, 34<<20)
	if err := r.ParseMultipartForm(34 << 20); err != nil {
		refuse(w, 400, "invalid", "上传的内容不完整或太大")
		return
	}
	defer r.MultipartForm.RemoveAll()
	var meta struct{ QuoteID, RequestID, Prompt, SHA256 string }
	raw := r.FormValue("meta")
	if raw == "" { // 允许把 meta 当成一个文件部分传
		if f, _, err := r.FormFile("meta"); err == nil {
			b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
			f.Close()
			raw = string(b)
		}
	}
	f, _, err := r.FormFile("media")
	if json.Unmarshal([]byte(raw), &meta) != nil || err != nil || meta.RequestID == "" {
		refuse(w, 400, "invalid", "缺少 meta 或 media")
		return
	}
	media, err := io.ReadAll(f)
	f.Close()
	sum := sha256.Sum256(media)
	if err != nil || !strings.EqualFold(meta.SHA256, hex.EncodeToString(sum[:])) {
		refuse(w, 400, "invalid", "上传的内容校验不对，请重试")
		return
	}
	s.mu.Lock()
	q := s.quotes[meta.QuoteID]
	_, existing := s.jobs.ByRequest(r.Context(), user, meta.RequestID)
	if q != nil && q.order.UserID == user && errors.Is(existing, soundgw.ErrNotFound) && q.request == "" {
		ok, reason := s.open(user)
		if !ok {
			s.mu.Unlock()
			refuse(w, 403, "closed", reason)
			return
		}
		if time.Now().After(q.expires) || q.version != strconv.Itoa(s.cfg.Version) {
			s.mu.Unlock()
			refuse(w, 409, "price_changed", "报价已经失效，请重新确认")
			return
		}
		q.request = meta.RequestID
	}
	if q == nil || q.order.UserID != user || q.request != meta.RequestID {
		s.mu.Unlock()
		if existing == nil { // 重启后报价已经没了，但任务还在：把原任务还给它
			s.job(w)(s.jobs.ByRequest(r.Context(), user, meta.RequestID))
			return
		}
		refuse(w, 409, "quote_used", "报价已经用过或不存在，请重新确认")
		return
	}
	o := q.order
	s.mu.Unlock()
	o.RequestID = meta.RequestID
	s.job(w)(s.jobs.Create(r.Context(), o, meta.Prompt, media))
}

func clone(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *Server) adminConfig() map[string]any {
	c := s.cfg
	testers := []map[string]string{}
	for _, id := range c.TesterIDs {
		testers = append(testers, map[string]string{"id": id, "username": id})
	}
	missing := []map[string]string{}
	need := func(ok bool, code, msg string) {
		if !ok {
			missing = append(missing, map[string]string{"code": code, "message": msg})
		}
	}
	need(c.HasKey, "key", "还没填 API 密钥")
	need(c.Model != "", "model", "还没填模型名")
	need(c.HasStorage && c.Bucket != "", "storage", "还没配好存储桶")
	need(c.BaseMicros != nil, "base", "还没填基础价")
	return map[string]any{"version": strconv.Itoa(c.Version), "mode": c.Mode, "testers": testers, "missing": missing, "model": c.Model, "hasKey": c.HasKey,
		"storage":    map[string]any{"bucket": c.Bucket, "hasKey": c.HasStorage},
		"baseMicros": c.BaseMicros, "splitMicros": c.SplitMicros, "splitOpen": c.SplitOpen, "kinds": c.Kinds, "cost": c.Cost}
}

func (s *Server) admin(w http.ResponseWriter, r *http.Request, path string) {
	switch r.Method + " " + path {
	case "GET /config":
		s.mu.Lock()
		defer s.mu.Unlock()
		reply(w, 200, s.adminConfig())
	case "PUT /config":
		s.mu.Lock()
		defer s.mu.Unlock()
		// 解码会写进指针和切片指向的内存，先全部复制，被拒绝时原配置才不会变。
		next := s.cfg
		next.TesterIDs = slices.Clone(next.TesterIDs)
		next.BaseMicros, next.SplitMicros = clone(next.BaseMicros), clone(next.SplitMicros)
		next.Kinds = map[soundgw.Kind]kindPrice{}
		for k, v := range s.cfg.Kinds {
			next.Kinds[k] = kindPrice{Open: v.Open, Micros: clone(v.Micros)}
		}
		in := struct {
			*config
			Version     any    `json:"version"`
			APIKey      string `json:"apiKey"`
			ConfirmLive bool   `json:"confirmLive"`
			Storage     struct {
				Bucket    *string `json:"bucket"`
				AccessKey string  `json:"accessKey"`
				SecretKey string  `json:"secretKey"`
			} `json:"storage"`
		}{config: &next}
		if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in) != nil {
			refuse(w, 400, "invalid", "配置内容不对")
			return
		}
		var got string
		switch v := in.Version.(type) {
		case string:
			got = v
		case float64:
			got = strconv.Itoa(int(v))
		}
		if got != strconv.Itoa(s.cfg.Version) {
			refuse(w, 409, "version_conflict", "配置已被别人改过，请刷新后再改")
			return
		}
		bad := next.Mode != soundgw.ModeOff && next.Mode != soundgw.ModeTest && next.Mode != soundgw.ModeLive || next.BaseMicros != nil && *next.BaseMicros < 0 || next.SplitMicros != nil && *next.SplitMicros < 0 || next.Cost.Generate < 0 || next.Cost.Split < 0
		for k, v := range next.Kinds {
			bad = bad || !slices.Contains(soundgw.Kinds, k) || v.Micros != nil && *v.Micros < 0
		}
		if bad {
			refuse(w, 400, "invalid", "配置内容不对")
			return
		}
		if next.Mode == soundgw.ModeLive && s.cfg.Mode != soundgw.ModeLive && !in.ConfirmLive {
			refuse(w, 400, "confirm_live", "切到正式运营需要再次确认")
			return
		}
		// 只记住「填过了」，模拟服务不保存密钥。
		next.HasKey = next.HasKey || in.APIKey != ""
		next.HasStorage = next.HasStorage || in.Storage.AccessKey != "" && in.Storage.SecretKey != ""
		if in.Storage.Bucket != nil {
			next.Bucket = *in.Storage.Bucket
		}
		next.Version++
		s.cfg = next
		reply(w, 200, s.adminConfig())
	case "POST /check":
		var in struct{ Target string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		switch in.Target {
		case "seed":
			reply(w, 200, map[string]any{"ok": true, "checked": []string{"密钥格式"}, "skipped": []string{"没有调用生成接口"}, "message": "只检查了密钥格式，没有调用生成接口"})
		case "storage":
			reply(w, 200, map[string]any{"ok": true, "checked": []string{"私有权限", "写入", "删除"}, "skipped": []string{}, "message": "存储桶可以写入和删除，权限为私有"})
		default:
			refuse(w, 400, "invalid", "检测目标不对")
		}
	case "GET /orders":
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		list, err := s.jobs.Recent(r.Context(), q.Get("before"), q.Get("state"), limit)
		if err != nil {
			fault(w, err)
			return
		}
		for i := range list {
			list[i].Username = list[i].UserID
		}
		reply(w, 200, map[string]any{"items": list})
	case "GET /users":
		out := []map[string]string{}
		for _, u := range []string{"demo", "editor", "tester"} {
			if strings.Contains(u, strings.ToLower(r.URL.Query().Get("q"))) {
				out = append(out, map[string]string{"id": u, "username": u, "displayName": "测试 " + u})
			}
		}
		reply(w, 200, map[string]any{"items": out})
	case "GET /usage":
		s.usage(w, r)
	default:
		refuse(w, 404, "not_found", "没有这个接口")
	}
}

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 366 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days).UnixMilli()
	var count, ready, failed, partial, review int
	var charged, refunded, cost int64
	before := ""
	for {
		list, err := s.jobs.Recent(r.Context(), before, "", 200)
		if err != nil {
			fault(w, err)
			return
		}
		for _, j := range list {
			if j.CreatedMs < since {
				continue
			}
			count++
			charged += j.ChargedMicros
			cost += j.CostYuanE6
			switch j.Status {
			case soundgw.Ready:
				ready++
			case soundgw.Failed:
				failed++
			case soundgw.Partial:
				partial++
			}
			if j.Status == soundgw.Ready || j.Status == soundgw.Partial || j.Status == soundgw.Failed {
				refunded += j.ReservedMicros - j.ChargedMicros
			}
			if j.NeedsReview {
				review++
			}
		}
		if len(list) < 200 {
			break
		}
		before = list[len(list)-1].ID
	}
	reply(w, 200, map[string]any{"days": days, "orders": count, "ready": ready, "partial": partial, "failed": failed, "review": review,
		"chargedMicros": charged, "refundedMicros": refunded, "costYuanE6": cost})
}
