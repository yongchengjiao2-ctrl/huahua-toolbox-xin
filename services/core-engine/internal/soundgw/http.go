package soundgw

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	quoteLife = 5 * time.Minute
)

type httpError struct {
	status        int
	code, message string
}

func (e *httpError) Error() string { return e.message }

func fail(status int, code, message string) *httpError { return &httpError{status, code, message} }

var (
	errLogin      = fail(401, "unauthorized", "请先登录花花账号")
	errNoRoute    = fail(404, "not_found", "没有这个接口")
	errNoJob      = fail(404, "not_found", "没有这个任务")
	errPrice      = fail(409, "price_changed", "价格变了，请重新确认")
	errUsedQuote  = fail(409, "quote_used", "这个报价已经用过，请重新报价")
	errOldQuote   = fail(409, "quote_expired", "报价已过期，请重新报价")
	errConflict   = fail(409, "conflict", "同一个请求的内容变了，请重新生成")
	errNoCredits  = fail(402, "insufficient", "积分不足，请先充值")
	errTeam       = fail(409, "payer_unavailable", "账号设为只用小组积分，但小组现在不可用")
	errStoreDown  = fail(503, "unavailable", "服务暂时不可用，请稍后再试")
	errMedia      = fail(400, "media_invalid", "上传的内容和选区对不上，请重新生成")
	errBadRequest = fail(400, "invalid", "请求内容不对")
)

func reply(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-ServiceOptions", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// replyError 只返回本包写好的中文短句。其他错误可能带内部信息，一律换成通用提示。
func replyError(w http.ResponseWriter, err error) {
	var he *httpError
	switch {
	case errors.As(err, &he):
	case errors.Is(err, ErrRequote):
		he = errPrice
	case errors.Is(err, ErrInsufficient):
		he = errNoCredits
	case errors.Is(err, ErrNotFound):
		he = errNoJob
	case errors.Is(err, ErrConflict):
		he = errConflict
	case errors.Is(err, ErrInvalid):
		he = errMedia
	case errors.Is(err, ErrExpired):
		he = fail(410, "expired", "声音已过保存期")
	default:
		he = errStoreDown
	}
	reply(w, he.status, map[string]any{"error": map[string]string{"code": he.code, "message": he.message}})
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return errBadRequest
	}
	return nil
}

// Version 写出去是字符串，读进来字符串或数字都行。
type Version string

func (v *Version) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*v = Version(s)
		return nil
	}
	var n json.Number
	err := json.Unmarshal(b, &n)
	*v = Version(n)
	return err
}

func (s *Service) serveUser(w http.ResponseWriter, r *http.Request) {
	a, ok := s.opt.User(r)
	if !ok || a.ID == "" {
		replyError(w, errLogin)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, UserPrefix)
	job, tail, nested := strings.Cut(strings.TrimPrefix(p, "jobs/"), "/")
	var v any
	var err error
	switch {
	case r.Method == "GET" && p == "config":
		v = s.userConfig(a.ID)
	case r.Method == "POST" && p == "quotes":
		v, err = s.quote(w, r, a.ID)
	case r.Method == "POST" && p == "jobs":
		v, err = s.submit(w, r, a.ID)
	case r.Method == "GET" && p == "jobs":
		v, err = s.active(r, a.ID)
	case r.Method == "GET" && strings.HasPrefix(p, "requests/"):
		id := strings.TrimPrefix(p, "requests/")
		if s.jobs == nil || !safeID.MatchString(id) {
			err = errNoJob
			break
		}
		v, err = view(s.jobs.ByRequest(r.Context(), a.ID, id))
	case strings.HasPrefix(p, "jobs/"):
		if s.jobs == nil || !safeID.MatchString(job) {
			err = errNoJob
			break
		}
		kind, isTrack := strings.CutPrefix(tail, "tracks/")
		switch {
		case r.Method == "GET" && !nested:
			v, err = view(s.jobs.Get(r.Context(), a.ID, job))
		case r.Method == "POST" && tail == "ack":
			if err = s.jobs.Ack(r.Context(), a.ID, job); errors.Is(err, ErrConflict) {
				err = fail(409, "not_finished", "声音还没有全部做好")
			}
			v = map[string]bool{"ok": true}
		case (r.Method == "GET" || r.Method == "HEAD") && isTrack && kindNames[Kind(kind)] != "":
			if err = s.track(w, r, a.ID, job, Kind(kind)); err == nil {
				return
			}
		default:
			err = errNoRoute
		}
	default:
		err = errNoRoute
	}
	if err != nil {
		replyError(w, err)
		return
	}
	reply(w, 200, v)
}

type userKind struct {
	ID     Kind   `json:"id"`
	Name   string `json:"name"`
	Open   bool   `json:"open"`
	Micros *int64 `json:"micros"`
}

type userConfig struct {
	Version       string     `json:"version"`
	Mode          Mode       `json:"mode"`
	Open          bool       `json:"open"`
	Reason        string     `json:"reason"`
	MinDesignUs   int64      `json:"minDesignUs"`
	MinSplitUs    int64      `json:"minSplitUs"`
	MaxUs         int64      `json:"maxUs"`
	BaseMicros    *int64     `json:"baseMicros"`
	SplitMicros   *int64     `json:"splitMicros"`
	SplitOpen     bool       `json:"splitOpen"`
	Kinds         []userKind `json:"kinds"`
	DiscountPpm   int64      `json:"discountPpm"`
	BalanceMicros int64      `json:"balanceMicros"`
}

// userConfig 逐个字段挑出能给用户看的。没开放给这个账号时不带单价。
func (s *Service) userConfig(uid string) userConfig {
	c := s.conf.Load()
	// 用 1 微积分试算，得到这个账号平时会用哪个钱包。
	p := resolvePayer(s.opt.Members, uid, 1)
	out := userConfig{Version: c.version(), Mode: c.Mode, Reason: s.admit(c, uid), MinDesignUs: MinDesignUs, MinSplitUs: MinSplitUs, MaxUs: MaxUs, DiscountPpm: p.DiscountBps * 100, BalanceMicros: p.Balance}
	out.Open = out.Reason == ""
	if out.Open {
		out.BaseMicros, out.SplitMicros = c.BaseMicros, c.SplitMicros
		out.SplitOpen = c.SplitOpen && c.SplitMicros != nil
	}
	for _, k := range Kinds {
		v := userKind{ID: k, Name: kindNames[k]}
		if out.Open {
			v.Micros = c.Kinds[k].Micros
			v.Open = c.Kinds[k].Open && v.Micros != nil
		}
		out.Kinds = append(out.Kinds, v)
	}
	return out
}

type savedQuote struct {
	ID, UserID, TeamID, Version string
	Action                      Action
	Kinds                       []Kind
	DurationUs, Total, Payable  int64
	Lines                       []Line
	ExpiresMs                   int64
	RequestID                   sql.NullString
}

type quoteReply struct {
	QuoteID       string    `json:"quoteId"`
	Lines         []Line    `json:"lines"`
	TotalMicros   int64     `json:"totalMicros"`
	PayableMicros int64     `json:"payableMicros"`
	BalanceMicros int64     `json:"balanceMicros"`
	Tracks        int       `json:"tracks"`
	ExpiresAt     time.Time `json:"expiresAt"`
	ConfigVersion string    `json:"configVersion"`
}

func (s *Service) quote(w http.ResponseWriter, r *http.Request, uid string) (any, error) {
	var in struct {
		Action        Action  `json:"action"`
		Kinds         []Kind  `json:"kinds"`
		DurationUs    int64   `json:"durationUs"`
		ConfigVersion Version `json:"configVersion"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	c := s.conf.Load()
	if reason := s.admit(c, uid); reason != "" {
		return nil, fail(403, "closed", reason)
	}
	if string(in.ConfigVersion) != c.version() {
		return nil, errPrice
	}
	kinds, ok := orderKinds(in.Kinds)
	if !ok {
		return nil, fail(400, "invalid_kinds", "请至少选一类声音")
	}
	if in.Action != Design && in.Action != Split {
		return nil, errBadRequest
	}
	if !validDuration(in.Action, in.DurationUs) {
		if in.Action == Split {
			return nil, fail(400, "invalid_duration", "拆分声音需要 2 到 60 秒")
		}
		return nil, fail(400, "invalid_duration", "声音设计需要 4 到 60 秒")
	}
	lines, total, ok := c.price(in.Action, kinds, in.DurationUs)
	if !ok {
		return nil, fail(409, "kind_closed", "选的声音里有还没开放的")
	}
	p := resolvePayer(s.opt.Members, uid, total)
	if p.teamOnly && !p.teamUsable {
		return nil, errTeam
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	now := timeNow()
	q := savedQuote{ID: "q_" + hex.EncodeToString(id), UserID: uid, TeamID: p.Team, Version: c.version(), Action: in.Action, Kinds: kinds, DurationUs: in.DurationUs, Total: total, Payable: p.Payable, Lines: lines, ExpiresMs: now.Add(quoteLife).UnixMilli()}
	if err := s.store.addQuote(q, now); err != nil {
		return nil, err
	}
	return quoteReply{q.ID, lines, total, p.Payable, p.Balance, trackCount(in.Action, kinds), time.UnixMilli(q.ExpiresMs).UTC(), q.Version}, nil
}

func (s *store) addQuote(q savedQuote, now time.Time) error {
	// 没用过的报价过期就没用了；用过的要留着，冻结时核对金额。
	if _, err := s.db.Exec("DELETE FROM quotes WHERE order_id IS NULL AND expires_ms<?", now.UnixMilli()-int64(time.Hour/time.Millisecond)); err != nil {
		return err
	}
	kinds, _ := json.Marshal(q.Kinds)
	lines, _ := json.Marshal(q.Lines)
	_, err := s.db.Exec("INSERT INTO quotes(id,user_id,team_id,action,kinds,duration_us,lines,total,payable,version,expires_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?)", q.ID, q.UserID, q.TeamID, q.Action, string(kinds), q.DurationUs, string(lines), q.Total, q.Payable, q.Version, q.ExpiresMs)
	return err
}

func (s *store) readQuote(uid, id string) (q savedQuote, err error) {
	var kinds, lines string
	err = s.db.QueryRow("SELECT id,user_id,team_id,action,kinds,duration_us,lines,total,payable,version,expires_ms,request_id FROM quotes WHERE id=? AND user_id=?", id, uid).Scan(&q.ID, &q.UserID, &q.TeamID, &q.Action, &kinds, &q.DurationUs, &lines, &q.Total, &q.Payable, &q.Version, &q.ExpiresMs, &q.RequestID)
	if errors.Is(err, sql.ErrNoRows) {
		return q, errOldQuote
	}
	if err != nil {
		return q, err
	}
	return q, errors.Join(json.Unmarshal([]byte(kinds), &q.Kinds), json.Unmarshal([]byte(lines), &q.Lines))
}

// claimQuote 把报价绑到这个请求。同一请求重来仍然成功，换个请求就失败。
func (s *store) claimQuote(q savedQuote, requestID, orderID string) error {
	res, err := s.db.Exec("UPDATE OR IGNORE quotes SET request_id=?,order_id=? WHERE id=? AND (order_id IS NULL OR order_id=?)", requestID, orderID, q.ID, orderID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errUsedQuote
	}
	return nil
}

type jobMeta struct {
	QuoteID   string `json:"quoteId"`
	RequestID string `json:"requestId"`
	Prompt    string `json:"prompt"`
	SHA256    string `json:"sha256"`
}

// readUpload 读 multipart 的 meta 和 media，多余、重复或缺少的部分都拒绝。
func readUpload(w http.ResponseWriter, r *http.Request) (meta jobMeta, media []byte, err error) {
	kind, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" || params["boundary"] == "" {
		return meta, nil, errBadRequest
	}
	form := multipart.NewReader(http.MaxBytesReader(w, r.Body, maxMedia+(1<<20)), params["boundary"])
	seen := map[string]bool{}
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return meta, nil, uploadError(err)
		}
		name := part.FormName()
		if seen[name] || name != "meta" && name != "media" {
			return meta, nil, errBadRequest
		}
		seen[name] = true
		limit := int64(maxMedia)
		if name == "meta" {
			limit = 32 << 10
		}
		raw, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return meta, nil, uploadError(err)
		}
		if int64(len(raw)) > limit {
			return meta, nil, errTooLarge
		}
		if name == "media" {
			media = raw
			continue
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&meta) != nil || d.Decode(new(any)) != io.EOF {
			return meta, nil, errBadRequest
		}
	}
	if len(seen) != 2 || !safeID.MatchString(meta.RequestID) || !safeID.MatchString(meta.QuoteID) {
		return meta, nil, errBadRequest
	}
	if !utf8.ValidString(meta.Prompt) || utf8.RuneCountInString(strings.TrimSpace(meta.Prompt)) > maxPrompt {
		return meta, nil, fail(400, "prompt_too_long", "额外要求太长了，请写短一点")
	}
	sum := sha256.Sum256(media)
	if !strings.EqualFold(meta.SHA256, hex.EncodeToString(sum[:])) {
		return meta, nil, fail(400, "media_damaged", "上传的内容不完整，请重试")
	}
	return meta, media, nil
}

func uploadError(err error) error {
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return errTooLarge
	}
	return fail(400, "media_damaged", "上传中断，请重试")
}

func orderID(uid, requestID string) string {
	sum := sha256.Sum256([]byte(uid + "\x00" + requestID))
	return "snd_" + hex.EncodeToString(sum[:16])
}

func (s *Service) submit(w http.ResponseWriter, r *http.Request, uid string) (any, error) {
	if s.jobs == nil {
		return nil, fail(403, "closed", s.closedReason(uid))
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	case <-r.Context().Done():
		return nil, errStoreDown
	}
	meta, media, err := readUpload(w, r)
	if err != nil {
		return nil, err
	}
	// 持读锁到任务建好为止：后台一旦保存成功（关闭或改价），之后就不会再有按旧配置接下的单。
	s.gate.RLock()
	defer s.gate.RUnlock()
	q, err := s.store.readQuote(uid, meta.QuoteID)
	if err != nil {
		return nil, err
	}
	o := Order{ID: orderID(uid, meta.RequestID), RequestID: meta.RequestID, UserID: uid, TeamID: q.TeamID, ConfigVersion: q.Version, Action: q.Action, Kinds: q.Kinds, DurationUs: q.DurationUs, Lines: q.Lines, TotalMicros: q.Total}
	_, err = s.jobs.ByRequest(r.Context(), uid, meta.RequestID)
	switch {
	case err == nil:
		// 已经接下的单，重发只是取回它：不看开关、过期和余额，内容是否一致由任务库核对。
		if q.RequestID.String != meta.RequestID {
			return nil, errConflict
		}
	case errors.Is(err, ErrNotFound):
		if err = s.accept(q, o, meta.Prompt, media); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	// 从这里起不受客户端断开影响，否则可能单建了一半。
	return view(s.jobs.Create(context.WithoutCancel(r.Context()), o, meta.Prompt, media))
}

// accept 在建单前把能提前发现的问题都挡下，最后才占用报价，这样充值后还能用同一个报价。
func (s *Service) accept(q savedQuote, o Order, prompt string, media []byte) error {
	uid, requestID := o.UserID, o.RequestID
	c := s.conf.Load()
	if reason := s.admit(c, uid); reason != "" {
		return fail(403, "closed", reason)
	}
	if q.RequestID.Valid && q.RequestID.String != requestID {
		return errUsedQuote
	}
	if q.Version != c.version() {
		return errPrice
	}
	if q.ExpiresMs <= timeNow().UnixMilli() {
		return errOldQuote
	}
	if err := validate(o, strings.TrimSpace(prompt), media); err != nil {
		return err
	}
	p := resolvePayer(s.opt.Members, uid, q.Total)
	if p.teamOnly && !p.teamUsable {
		return errTeam
	}
	if p.Team != q.TeamID || p.Payable != q.Payable {
		return errPrice
	}
	if !p.enough() {
		return errNoCredits
	}
	return s.store.claimQuote(q, requestID, o.ID)
}

func (s *Service) closedReason(uid string) string {
	if reason := s.admit(s.conf.Load(), uid); reason != "" {
		return reason
	}
	return "声音设计暂时不可用，请稍后再试"
}

// view 把空列表写成 []，界面不用处理 null。
func view(j Job, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return tidy(j), nil
}

func tidy(j Job) Job {
	if j.Kinds == nil {
		j.Kinds = []Kind{}
	}
	if j.Tracks == nil {
		j.Tracks = []JobTrack{}
	}
	if j.Lines == nil {
		j.Lines = []Line{}
	}
	return j
}

func (s *Service) active(r *http.Request, uid string) (any, error) {
	if r.URL.Query().Get("state") != "active" {
		return nil, errBadRequest
	}
	items := []Job{}
	if s.jobs != nil {
		list, err := s.jobs.Active(r.Context(), uid)
		if err != nil {
			return nil, err
		}
		for _, j := range list {
			items = append(items, tidy(j))
		}
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) track(w http.ResponseWriter, r *http.Request, uid, job string, kind Kind) error {
	a, err := s.jobs.Track(r.Context(), uid, job, kind)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(a.Data)
	h := w.Header()
	h.Set("Content-Type", "audio/wav")
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-ServiceOptions", "nosniff")
	h.Set("X-Content-SHA256", hex.EncodeToString(sum[:]))
	h.Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(a.Data))
	return nil
}

func logf(what string) { log.Print("声音设计: " + what) }
