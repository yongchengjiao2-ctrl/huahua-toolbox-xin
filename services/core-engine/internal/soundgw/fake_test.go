package soundgw

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"crypto/sha256"
	"encoding/hex"
	"mime/multipart"

	"huahua-toolbox/core-engine/internal/membership"
)

// memJobs 只在测试里存在：建单时冻结，由测试决定结局。
type memJobs struct {
	mu     sync.Mutex
	ledger Ledger
	jobs   map[string]*memJob
	order  []string
}
type memJob struct {
	AdminJob
	o           Order
	reservation string
	digest      string
}

func (m *memJobs) Create(ctx context.Context, o Order, prompt string, media []byte) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, _ := json.Marshal(o)
	digest := string(raw) + prompt + string(media)
	if j := m.jobs[o.ID]; j != nil {
		if j.digest != digest {
			return Job{}, ErrConflict
		}
		return j.Job, nil
	}
	id, n, err := m.ledger.Reserve(ctx, o)
	if err != nil {
		return Job{}, err
	}
	j := &memJob{o: o, reservation: id, digest: digest, AdminJob: AdminJob{UserID: o.UserID, Job: Job{ID: o.ID, RequestID: o.RequestID, Action: o.Action, Kinds: o.Kinds, DurationUs: o.DurationUs, Status: Generating, Lines: o.Lines, ReservedMicros: n, CreatedMs: timeNow().UnixMilli()}}}
	m.jobs[o.ID] = j
	m.order = append(m.order, o.ID)
	return j.Job, nil
}
func (m *memJobs) Get(_ context.Context, uid, id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[id]; j != nil && j.UserID == uid {
		return j.Job, nil
	}
	return Job{}, ErrNotFound
}
func (m *memJobs) ByRequest(ctx context.Context, uid, req string) (Job, error) {
	return m.Get(ctx, uid, orderID(uid, req))
}
func (m *memJobs) Active(_ context.Context, uid string) (out []Job, _ error) {
	for _, j := range m.jobs {
		if j.UserID == uid && !finished(j.Status) {
			out = append(out, j.Job)
		}
	}
	return out, nil
}
func (m *memJobs) Track(ctx context.Context, uid, id string, k Kind) (Audio, error) {
	j, err := m.Get(ctx, uid, id)
	if err != nil || !finished(j.Status) {
		return Audio{}, ErrNotFound
	}
	return Audio{Kind: k, Data: wavFixture(j.DurationUs)}, nil
}
func (m *memJobs) Ack(ctx context.Context, uid, id string) error {
	_, err := m.Get(ctx, uid, id)
	return err
}
func (m *memJobs) Recent(_ context.Context, before, state string, limit int) (out []AdminJob, _ error) {
	on := before == ""
	for _, id := range slices.Backward(m.order) {
		j := m.jobs[id]
		if on && len(out) < limit && (state == "" || state == "failed" && j.Status == Failed || state == "review" && j.NeedsReview) {
			out = append(out, j.AdminJob)
		}
		on = on || id == before
	}
	return out, nil
}
func (m *memJobs) Close() error { return nil }

// finish 按约定第 5 条结算：delivered 为 nil 表示全退。
func (m *memJobs) finish(t *testing.T, id string, delivered []string) int64 {
	t.Helper()
	j := m.jobs[id]
	if delivered == nil {
		if err := m.ledger.Refund(t.Context(), j.reservation, "supplier https://secret.example"); err != nil {
			t.Fatal(err)
		}
		j.Status = Failed
		return 0
	}
	n, err := m.ledger.Settle(t.Context(), j.o, j.reservation, j.ReservedMicros, delivered)
	if err != nil {
		t.Fatal(err)
	}
	j.Status, j.ChargedMicros, j.CostYuanE6 = Ready, n, 1234567
	return n
}

type rig struct {
	t    *testing.T
	s    *Service
	m    *membership.Engine
	jobs *memJobs
	mux  *http.ServeMux
	opt  ServiceOptions
}

const (
	testAPIKey = "sk-FIXTURE-api-key-0001"
	testAccess = "AK-FIXTURE-access-0002"
	testSecret = "SK-FIXTURE-secret-0003"
	testBucket = "fixture-private-bucket"
	testModel  = "fixture-model-name"
)

func newRig(t *testing.T) *rig {
	t.Helper()
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	m, err := membership.NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.SetFirstMonthFreeNoPoints(false)
	r := &rig{t: t, m: m, jobs: &memJobs{jobs: map[string]*memJob{}}}
	users := map[string]User{"root": {"root", "root", "站长"}, "alice": {"alice", "alice", "甲"}, "bob": {"bob", "bob", "乙"}}
	r.opt = ServiceOptions{
		Dir: t.TempDir(), Members: m,
		User: func(q *http.Request) (Account, bool) {
			id := q.Header.Get("X-Test-User")
			return Account{ID: id, Admin: id == "root" || id == "staff", Super: id == "root"}, id != ""
		},
		FindUser:  func(id string) (User, bool) { u, ok := users[id]; return u, ok },
		ListUsers: func() []User { return []User{users["alice"], users["bob"], users["root"]} },
		OpenJobs: func(d PipelineDeps) (Jobs, error) {
			r.jobs.ledger = d.Ledger
			return r.jobs, nil
		},
	}
	r.open()
	return r
}
func (r *rig) open() {
	r.t.Helper()
	s, err := New(r.opt)
	if err != nil {
		r.t.Fatal(err)
	}
	r.s, r.mux = s, http.NewServeMux()
	s.Register(r.mux)
	r.t.Cleanup(func() { s.Close() })
}

type obj = map[string]any

func (r *rig) do(user, method, path, ctype string, body []byte) *httptest.ResponseRecorder {
	q := httptest.NewRequest(method, path, bytes.NewReader(body))
	q.Header.Set("X-Test-User", user)
	q.Header.Set("Content-Type", ctype)
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, q)
	return w
}
func (r *rig) call(user, method, path string, in any, code int) obj {
	r.t.Helper()
	raw, _ := json.Marshal(in)
	return r.want(r.do(user, method, path, "application/json", raw), code)
}
func (r *rig) want(w *httptest.ResponseRecorder, code int) obj {
	r.t.Helper()
	var v obj
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	if w.Code != code {
		r.t.Fatalf("得到 %d，应为 %d：%s", w.Code, code, w.Body)
	}
	return v
}
func errCode(v obj) string { e, _ := v["error"].(obj); c, _ := e["code"].(string); return c }

func (r *rig) version() string { return r.s.conf.Load().version() }
func (r *rig) put(patch obj, code int) obj {
	r.t.Helper()
	if patch["version"] == nil {
		patch["version"] = r.version()
	}
	return r.call("root", "PUT", AdminPrefix+"config", patch, code)
}

// live 填好全部配置并正式开放，单价和效果图一致。
func (r *rig) live() {
	r.t.Helper()
	r.put(obj{"mode": "live", "confirmLive": true, "model": testModel, "apiKey": testAPIKey, "storage": obj{"bucket": testBucket, "accessKey": testAccess, "secretKey": testSecret},
		"baseMicros": 500000, "splitMicros": 200000, "splitOpen": true, "kinds": obj{"fx": obj{"open": true, "micros": 300000}, "foley": obj{"open": true, "micros": 300001}, "music": obj{"open": true, "micros": 400000}, "voice": obj{"open": true, "micros": 400000}, "ambience": obj{"open": true, "micros": 200000}}}, 200)
}
func (r *rig) grant(user string, points int64) {
	r.t.Helper()
	if _, err := r.m.AdminGrantUserCredits(user, points, 0, "test", "test"); err != nil {
		r.t.Fatal(err)
	}
}
func (r *rig) quote(user string, a Action, kinds []Kind, us int64) obj {
	r.t.Helper()
	return r.call(user, "POST", UserPrefix+"quotes", obj{"action": a, "kinds": kinds, "durationUs": us, "configVersion": r.version()}, 200)
}
func mediaFor(a Action, us int64) []byte {
	if a == Split {
		return wavFixture(us)
	}
	return mp4Fixture(us)
}
func upload(quote, request, prompt string, media []byte) (string, []byte) {
	sum := sha256.Sum256(media)
	var b bytes.Buffer
	f := multipart.NewWriter(&b)
	meta, _ := json.Marshal(obj{"quoteId": quote, "requestId": request, "prompt": prompt, "sha256": hex.EncodeToString(sum[:])})
	_ = f.WriteField("meta", string(meta))
	p, _ := f.CreateFormFile("media", "media")
	_, _ = p.Write(media)
	f.Close()
	return f.FormDataContentType(), b.Bytes()
}
func (r *rig) submit(user, quote, request string, media []byte, code int) obj {
	r.t.Helper()
	ct, body := upload(quote, request, "雨声", media)
	return r.want(r.do(user, "POST", UserPrefix+"jobs", ct, body), code)
}
func (r *rig) balance(user string) int64 {
	st, _, _, _ := r.m.ExistingState(user)
	if st == nil {
		return 0
	}
	return st.TotalAvailableMicros()
}
func num(v any) int64 { f, _ := v.(float64); return int64(f) }

func box(kind string, data ...[]byte) []byte {
	body := bytes.Join(data, nil)
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8))
	return append(append(b, kind...), body...)
}

// mp4Fixture 只有结构，没有真画面；第二条轨用来模拟带原声的文件。
func mp4Fixture(us int64, extra ...[]byte) []byte {
	mdhd := make([]byte, 24)
	binary.BigEndian.PutUint32(mdhd[12:], 1_000_000)
	binary.BigEndian.PutUint32(mdhd[16:], uint32(us))
	hdlr := append(make([]byte, 8), []byte("vide\x00\x00\x00\x00")...)
	avc := make([]byte, 78)
	binary.BigEndian.PutUint16(avc[24:], 1280)
	binary.BigEndian.PutUint16(avc[26:], 720)
	stsd := append([]byte{0, 0, 0, 0, 0, 0, 0, 1}, box("avc1", avc)...)
	times := []uint32{uint32(us / 40_000), 40_000}
	if rest := us % 40_000; rest > 0 {
		times = append(times, 1, uint32(rest))
	}
	stts := binary.BigEndian.AppendUint32(make([]byte, 4), uint32(len(times)/2))
	for _, v := range times {
		stts = binary.BigEndian.AppendUint32(stts, v)
	}
	trak := box("trak", box("mdia", box("hdlr", hdlr), box("mdhd", mdhd), box("minf", box("stbl", box("stsd", stsd), box("stts", stts)))))
	return bytes.Join([][]byte{box("ftyp", []byte("isom\x00\x00\x02\x00isommp41")), box("moov", append([][]byte{trak}, extra...)...), box("mdat", make([]byte, 64))}, nil)
}
func wavFixture(us int64) []byte {
	n := us * 8000 / 1_000_000 * 2
	b := make([]byte, 44+n)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], 8000)
	le.PutUint32(b[28:], 16000)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
	for i := 44; i < len(b); i += 2 {
		b[i+1] = 8
	}
	return b
}

var leaks = []string{testAPIKey, testAccess, testSecret, testBucket, testModel, "FIXTURE", "apiKey", "accessKey", "secretKey", "bucket", "hasKey", "model", "cost", "Yuan", "yuan", "needsReview", "seed", "volces", "https://", "供应商"}

func leaked(s string) string {
	for _, v := range leaks {
		if strings.Contains(strings.ToLower(s), strings.ToLower(v)) {
			return v
		}
	}
	return ""
}
