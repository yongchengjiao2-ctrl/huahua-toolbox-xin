package cut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type sfxParams struct {
	ServiceID  string `json:"serviceId"`
	Mode       string `json:"mode"`
	Prompt     string `json:"prompt"`
	DurationUs int64  `json:"durationUs"`
	Tracks     int    `json:"tracks"`
}
type sfxInput struct {
	BatchSize     int    `json:"soundBatchSize,omitempty"`
	DesignVersion string `json:"designVersion,omitempty"`
	sfxParams
	ProjectID string `json:"projectId"`
	Rev       int64  `json:"rev"`
	StartUs   int64  `json:"startUs"`
	MediaID   string `json:"mediaId"`
	QuoteID   string `json:"quoteId"`
	RequestID string `json:"requestId"`
}
type sfxQuote struct {
	TeamID   string          `json:"teamId,omitempty"`
	ID       string          `json:"quoteId"`
	Max      int64           `json:"maxMicros"`
	Estimate int64           `json:"estimatedMicros"`
	Expires  json.RawMessage `json:"expiresAt"`
}
type sfxOutput struct {
	Name       string `json:"name"`
	MediaID    string `json:"mediaId"`
	DurationUs int64  `json:"durationUs"`
}
type sfxResult struct {
	ID      string      `json:"jobId"`
	Status  string      `json:"status"`
	Error   string      `json:"error,omitempty"`
	Settled int64       `json:"settledMicros"`
	Outputs []sfxOutput `json:"outputs"`
}
type sfxAudio struct {
	Name string `json:"name"`
	MIME string `json:"mime"`
	Data []byte `json:"dataBase64"`
}
type sfxRemote struct {
	sfxResult
	Audio []sfxAudio `json:"outputs"`
}

// 仅保存摘要、报价和本地引用。客户端重发同一请求时优先查原单。
type sfxRecord struct {
	Published                    *designBinding `json:",omitempty"`
	Digest, RequestID, MediaHash string
	Tracks                       int
	Quote                        sfxQuote
	Result                       sfxResult
}

func sfxHash(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func sfxWrite(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".sfx-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func (rec *sfxRecord) save(path string) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return sfxWrite(path, b)
}
func (rec *sfxRecord) load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, rec)
}

type sfxSession struct {
	base, token, owner string
	client             http.Client
}

func (h *AIHub) sfxSession() sfxSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	user := "token:" + h.CloudTok
	if h.cloudUser != nil && h.cloudUser.ID != "" {
		user = "user:" + h.cloudUser.ID
	}
	c := *h.cloudClient
	// 307/308 不得将用户确认的媒体转发到其它地址。
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return sfxSession{h.CloudURL, h.CloudTok, sfxHash([]string{h.CloudURL, user}), c}
}
func (ss *sfxSession) matches(h *AIHub) bool {
	now := h.sfxSession()
	return ss.token == now.token && ss.owner == now.owner
}
func (ss *sfxSession) call(ctx context.Context, method, path string, in, out any) error {
	return ss.postPath(ctx, method, "/v1/sfx/"+path, in, out)
}
func (ss *sfxSession) postPath(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, ss.base+gwPrefix+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+ss.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ss.client.Do(req)
	if err != nil {
		return fmt.Errorf("云端音效请求未完成，请核对原请求：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 && method == "GET" && strings.HasPrefix(path, "/v1/sfx/requests/") {
		return errSFXUnknown
	}
	if resp.StatusCode == 401 {
		return ErrNeedLogin
	}
	if resp.StatusCode == http.StatusPaymentRequired {
		// Only an authenticated, terminal denial for this job releases the local budget.
		dest, ok := out.(*sfxRemote)
		var receipt struct {
			JobID   string `json:"jobId"`
			Billing string `json:"billingStatus"`
			Status  string `json:"status"`
			Settled *int64 `json:"settledMicros"`
		}
		if ok && json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&receipt) == nil && receipt.JobID != "" && receipt.Billing == "denied" && receipt.Status == "failed" && receipt.Settled != nil && *receipt.Settled == 0 {
			dest.sfxResult = sfxResult{ID: receipt.JobID, Status: "failed", Error: "余额或权限不足，未扣费"}
			return nil
		}
		return errors.New("请核实账户余额与订单状态")
	}
	if resp.StatusCode/100 != 2 {
		var problem struct {
			Error any `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&problem)
		return errors.New(errText(problem.Error, resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil || json.Unmarshal(b, out) != nil {
		return errors.New("音效响应不完整，请恢复原订单")
	}
	return nil
}
func (s *Server) registerSFXCloud(api func(string, http.HandlerFunc)) {
	s.registerSFXDesign(api)
	handle := func(w http.ResponseWriter, r *http.Request) {
		var a sfxInput
		if r.Method == http.MethodGet {
			a.ProjectID = r.URL.Query().Get("projectId")
		} else {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
			d.DisallowUnknownFields()
			if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF {
				fail(w, 400, errors.New("音效请求格式错误"))
				return
			}
		}
		out, err := s.E.sfxDispatch(r.Context(), a, r.PathValue("jobId"), r.URL.Path == "/api/cut/sfx/quote", r.PathValue("requestId"))
		if errors.Is(err, errSFXUnknown) {
			fail(w, 404, err)
			return
		}
		reply(w, out, err)
	}
	api("POST /api/cut/sfx/quote", handle)
	api("POST /api/cut/sfx/jobs", handle)
	api("GET /api/cut/sfx/jobs/{jobId}", handle)
	api("GET /api/cut/sfx/requests/{requestId}", handle)
}

var sfxLocks [64]sync.Mutex

func (e *Engine) sfxRun(ctx context.Context, a sfxInput, id string, quote bool) (any, error) {
	return e.sfxDispatch(ctx, a, id, quote, "")
}

var errSFXUnknown = errors.New("当前账号和草稿下未查到该请求，请稍后核对")
var sfxIndexMu sync.Mutex

// 云端请求键按账号唯一。跨草稿复用同一键会把原订单误认成另一个草稿的结果。
type sfxRequestIndex struct{ ProjectID, QuoteID string }

func (i sfxRequestIndex) bind(path string) error {
	sfxIndexMu.Lock()
	defer sfxIndexMu.Unlock()
	b, err := os.ReadFile(path)
	if err == nil {
		var old sfxRequestIndex
		if json.Unmarshal(b, &old) != nil || old != i {
			return errors.New("请求号已绑定其他草稿或报价")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return sfxWrite(path, mustJSON(i))
}

func validSFXKey(key string) bool {
	return len(key) <= 128 && strings.TrimSpace(key) != "" && key != "." && key != ".." && !strings.ContainsAny(key, "/\\")
}

func (e *Engine) sfxDispatch(ctx context.Context, a sfxInput, id string, quote bool, lookup string) (any, error) {
	if e.cloudLocked() {
		return nil, errMCPOnly
	}
	ss := e.AI.sfxSession()
	if (quote || (id == "" && lookup == "")) && e.AI.Catalog(false).BillingLocked {
		return nil, errors.New("站长还没有开放收费功能，未提交生成，未扣费")
	}
	if ss.token == "" {
		return nil, ErrNeedLogin
	}
	if a.ProjectID == "" {
		return nil, errors.New("缺少草稿编号")
	}
	p, err := e.GetProject(a.ProjectID)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(e.ProjectDir(p.ID), "sfx", ss.owner)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if quote {
		if err = a.validate(p); err != nil {
			return nil, err
		}
		cat := e.AI.Catalog(false)
		if err = a.checkDesign(cat); err != nil {
			return nil, err
		}
		if plan, ok := a.soundPlan(cat); ok {
			return e.publishedSoundQuote(ctx, ss, p, a, plan, dir)
		}
		var q sfxQuote
		if err = ss.call(ctx, "POST", "quotes", a.sfxParams, &q); err != nil {
			return nil, err
		}
		if q.ID == "" || q.Max < 0 || q.Estimate < 0 || q.Estimate > q.Max || !q.valid() {
			return nil, errors.New("音效报价无效或已过期")
		}
		a.QuoteID = q.ID
		a.RequestID = ""
		rec := sfxRecord{Digest: sfxHash(a), Tracks: a.Tracks, Quote: q}
		path := filepath.Join(dir, "quote-"+sfxHash(q.ID)+".json")
		if _, err = os.Stat(path); errors.Is(err, os.ErrNotExist) {
			err = rec.save(path)
		}
		return q, err
	}
	requestPath := func(key string) string {
		return filepath.Join(e.DataDir, "sfx-requests", ss.owner, sfxHash(key)+".json")
	}
	if lookup != "" {
		if !validSFXKey(lookup) {
			return nil, errSFXUnknown
		}
		b, err := os.ReadFile(requestPath(lookup))
		var index sfxRequestIndex
		if err != nil || json.Unmarshal(b, &index) != nil || index.ProjectID != p.ID || index.QuoteID == "" {
			return nil, errSFXUnknown
		}
		a.QuoteID = index.QuoteID
	}
	jobPath := func(key string) string { return filepath.Join(dir, "job-"+sfxHash(key)+".json") }
	if id != "" {
		var index sfxRecord
		if err = index.load(jobPath(id)); err != nil || index.Result.ID != id {
			return nil, errors.New("当前账号和草稿下未找到此订单")
		}
		a.QuoteID = index.Quote.ID
	}
	if a.QuoteID == "" {
		return nil, errors.New("请先确认报价")
	}
	path := filepath.Join(dir, "quote-"+sfxHash(a.QuoteID)+".json")
	lock := &sfxLocks[sha256.Sum256([]byte(path))[0]%64]
	lock.Lock()
	defer lock.Unlock()
	var rec sfxRecord
	if err = rec.load(path); err != nil || rec.Quote.ID != a.QuoteID {
		return nil, errors.New("请在原账号和草稿中重新报价")
	}
	if !ss.matches(e.AI) {
		return nil, ErrNeedLogin
	}
	if lookup != "" {
		if rec.RequestID != lookup {
			return nil, errSFXUnknown
		}
		id = rec.Result.ID
	} else if id == "" {
		key := a.RequestID
		a.RequestID = ""
		if !validSFXKey(key) || sfxHash(a) != rec.Digest || (rec.RequestID != "" && key != rec.RequestID) {
			return nil, errors.New("请求与原报价不匹配")
		}
		if rec.RequestID != "" && rec.Result.ID == "" {
			index := sfxRequestIndex{p.ID, rec.Quote.ID}
			if err = index.bind(requestPath(key)); err != nil {
				return nil, err
			}
			lookup = key
		}
		rec.RequestID = key
		id = rec.Result.ID
	}
	created := id == "" && lookup == ""
	if rec.Published != nil {
		if !created && lookup == "" && a.ServiceID != "" && rec.Result.ID != "" {
			return rec.Result, nil
		}
		return e.publishedSoundRun(ctx, ss, p, a, &rec, created, dir, path, requestPath(rec.RequestID), jobPath)
	}
	var remote sfxRemote
	if created {
		p, err = e.GetProject(a.ProjectID)
		if err != nil {
			return nil, err
		}
		if err = a.validate(p); err != nil {
			return nil, err
		}
		if !rec.Quote.valid() {
			return nil, errors.New("报价已过期")
		}
		in := struct {
			sfxParams
			QuoteID   string `json:"quoteId"`
			RequestID string `json:"requestId"`
			Media     []byte `json:"mediaBase64,omitempty"`
			MIME      string `json:"mime,omitempty"`
		}{a.sfxParams, a.QuoteID, rec.RequestID, nil, ""}
		in.Media, in.MIME, err = e.sfxInputMedia(ctx, p, a)
		if err != nil {
			return nil, err
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(in.Media))
		if rec.MediaHash != "" && rec.MediaHash != sum {
			return nil, errors.New("原请求参考素材已变化，请核对原订单")
		}
		rec.MediaHash = sum
		now, err := e.GetProject(p.ID)
		if err != nil || now.Rev != a.Rev || !ss.matches(e.AI) || !rec.Quote.valid() {
			return nil, errors.New("草稿、登录或报价已变化，请重新确认")
		}
		index := sfxRequestIndex{p.ID, rec.Quote.ID}
		if err = index.bind(requestPath(rec.RequestID)); err != nil {
			return nil, err
		}
		if err = rec.save(path); err != nil {
			return nil, err
		}
		if err = a.checkDesign(e.AI.Catalog(false)); err != nil {
			return nil, err
		}
		if err = ss.call(ctx, "POST", "jobs", in, &remote); err != nil {
			return nil, err
		}
	} else if id == "" {
		// 丢响应后只查原单。即使报价已过期、草稿已修改或网关返回 404，也不再上传。
		if err = ss.call(ctx, "GET", "requests/"+url.PathEscape(lookup), nil, &remote); err != nil {
			return nil, err
		}
	}
	if id == "" {
		id = remote.ID
		if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
			return nil, errors.New("无效云端订单号")
		}
		rec.Result = sfxResult{ID: id, Status: "pending", Outputs: []sfxOutput{}}
		if err = rec.save(path); err != nil {
			return nil, err
		}
		if err = rec.save(jobPath(id)); err != nil {
			return nil, err
		}
	} else {
		if rec.Result.ID != id {
			return nil, errors.New("订单不匹配")
		}
		p, err = e.GetProject(a.ProjectID)
		if err != nil {
			return nil, err
		}
		if rec.Result.Status == "failed" || rec.complete(p) {
			return rec.Result, nil
		}
		if err = ss.call(ctx, "GET", "jobs/"+url.PathEscape(id), nil, &remote); err != nil {
			return nil, err
		}
	}
	if remote.ID != id || remote.Settled < 0 || remote.Settled > rec.Quote.Max {
		return nil, errors.New("云端订单号或金额异常")
	}
	if ss.owner != e.AI.sfxSession().owner {
		return nil, ErrNeedLogin
	}
	result := remote.sfxResult
	result.Outputs = []sfxOutput{}
	switch result.Status {
	case "ready":
		if len(remote.Audio) != rec.Tracks {
			return nil, errors.New("音轨数量不符，请恢复原订单")
		}
		result.Outputs, err = e.sfxImport(ctx, p.ID, dir, id, remote.Audio)
		if err != nil {
			if created {
				return rec.Result, nil
			} // 首次提交先返回订单号，允许后续查单重新下载。
			return nil, err
		}
	case "pending", "failed":
	default:
		return nil, errors.New("未知音效订单状态")
	}
	rec.Result = result
	return result, rec.save(path)
}
func (rec *sfxRecord) complete(p *Project) bool {
	if rec.Result.Status != "ready" || len(rec.Result.Outputs) != rec.Tracks {
		return false
	}
	for _, o := range rec.Result.Outputs {
		m := p.FindMedia(o.MediaID)
		if m == nil {
			return false
		}
		if st, err := os.Stat(m.Path); err != nil || st.Size() == 0 {
			return false
		}
	}
	return true
}
func (q sfxQuote) valid() bool {
	var t time.Time
	if json.Unmarshal(q.Expires, &t) == nil {
		return time.Now().Before(t)
	}
	var n int64
	if json.Unmarshal(q.Expires, &n) != nil {
		return false
	}
	if n < 1e11 {
		return time.Now().Unix() < n
	}
	return time.Now().UnixMilli() < n
}
func (a sfxInput) validate(p *Project) error {
	if a.Rev != p.Rev || a.StartUs < 0 || a.DurationUs < 100000 || a.DurationUs > 60*Second || len(a.Prompt) > 4096 || strings.TrimSpace(a.ServiceID) == "" || a.Tracks < 1 || a.Tracks > 6 || (a.Mode != "separate" && a.Tracks != 1) {
		return errors.New("请检查草稿版本、音效服务、时长和轨数")
	}
	switch a.Mode {
	case "text":
		if strings.TrimSpace(a.Prompt) == "" {
			return errors.New("请输入音效描述")
		}
	case "video":
		if a.MediaID != "" || a.StartUs > p.DurationUs()-a.DurationUs {
			return errors.New("视频选区越界")
		}
	case "separate":
		m := p.FindMedia(a.MediaID)
		if m == nil || m.Kind != "audio" || a.DurationUs > m.DurationUs {
			return errors.New("请选择有效的分轨音频")
		}
	default:
		return errors.New("不支持的音效模式")
	}
	return nil
}
