package cutgw

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/sfxseed"
)

const mockURL = "https://mock.invalid"
const seedURL = "https://ark.cn-beijing.volces.com/api/v3"

func validSFXRoute(r Route) bool {
	return r.Kind == KindSFX && r.Capability == "sfx" && r.Unit == UnitMinute && r.Price <= 1000000 && r.priceMicros() > 0 &&
		(r.Mode == "text" || r.Mode == "video" || r.Mode == "separate") &&
		((r.BaseURL == seedURL && strings.TrimSpace(r.Model) != "") || (r.BaseURL == mockURL && r.Model == "mock-sfx"))
}

type sfxSpec struct {
	ServiceID  string `json:"serviceId"`
	Mode       string `json:"mode"`
	Prompt     string `json:"prompt"`
	DurationUs int64  `json:"durationUs"`
	Tracks     int    `json:"tracks"`
}
type sfxRequest struct {
	sfxSpec
	QuoteID     string `json:"quoteId"`
	RequestID   string `json:"requestId"`
	MediaBase64 string `json:"mediaBase64"`
	MIME        string `json:"mime"`
}
type sfxQuote struct {
	Owner, Spec, Version, PayerTeam string
	Max, Expires                    int64
}

func digest(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (g *Gateway) availableSFX(r Route) bool {
	if r.BaseURL == mockURL && !g.opt.AllowMockSFX {
		return false
	}
	return validSFXRoute(r) && (r.Mode != "video" || r.BaseURL != seedURL || sfxseed.VideoEnabled())
}
func (s sfxSpec) valid() bool {
	if s.DurationUs < 100000 || s.DurationUs > 60000000 || len(s.Prompt) > 4096 || s.ServiceID == "" {
		return false
	}
	switch s.Mode {
	case "text":
		return s.Tracks == 1 && strings.TrimSpace(s.Prompt) != ""
	case "video":
		return s.Tracks == 1
	case "separate":
		return s.Tracks >= 1 && s.Tracks <= 6
	}
	return false
}
func (a sfxRequest) mediaOK() bool {
	if a.Mode == "text" {
		return a.MediaBase64 == "" && a.MIME == ""
	}
	b, err := base64.StdEncoding.Strict().DecodeString(a.MediaBase64)
	if err != nil || len(b) < 12 {
		return false
	}
	if a.Mode == "video" {
		return a.MIME == "video/mp4" && videoProxy(b, a.DurationUs)
	}
	us := wavDuration(b)
	return a.MIME == "audio/wav" && us > 0 && us <= a.DurationUs+50000 && us >= a.DurationUs-50000
}
func ceilRatio(x, n, d int64) int64 {
	hi, lo := bits.Mul64(uint64(x), uint64(n))
	q, r := bits.Div64(hi, lo, uint64(d))
	if r != 0 {
		q++
	}
	return int64(q)
}
func (g *Gateway) quoteFor(s sfxSpec, owner string) (sfxQuote, bool) {
	rt, k, e := g.store.Resolve(KindSFX, s.ServiceID)
	if e != nil || k == "" || rt.ID != s.ServiceID || rt.Mode != s.Mode || !g.availableSFX(rt) {
		return sfxQuote{}, false
	}
	// Charge per output track-minute, rounded up once to a whole microcredit.
	if rt.BaseURL == seedURL && (strings.TrimSpace(s.Prompt) == "" || s.Mode == "video" && s.DurationUs < 4000000 || s.Mode == "separate" && s.DurationUs < 2000000) {
		return sfxQuote{}, false
	}
	m := ceilRatio(rt.priceMicros(), s.DurationUs*int64(s.Tracks), 60000000)
	return sfxQuote{owner, digest(s), digest(rt), "", m, time.Now().Add(5 * time.Minute).Unix()}, true
}
func canonicalQuote(token string) bool {
	if len(token) > 2048 || !strings.HasPrefix(token, "enc:") {
		return false
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(token[4:])
	return e == nil && base64.StdEncoding.EncodeToString(raw) == token[4:]
}
func sfxJobID(owner, requestID string) string { return digest([]string{owner, requestID}) }
func (g *Gateway) serveSFX(w http.ResponseWriter, r *http.Request, p, uid, team string) {
	w.Header().Set("Cache-Control", "no-store")
	owner := digest([]string{uid, team})
	fail := func(code int, msg string) { apiError(w, code, "sfx", msg) }
	if r.Method == "GET" && (strings.HasPrefix(p, "/sfx/jobs/") || strings.HasPrefix(p, "/sfx/requests/")) {
		id := strings.TrimPrefix(p, "/sfx/jobs/")
		if req, ok := strings.CutPrefix(p, "/sfx/requests/"); ok {
			if len(req) > 128 || strings.TrimSpace(req) == "" {
				fail(404, "任务不存在")
				return
			}
			id = sfxJobID(owner, req)
		}
		j, e := g.readJob(id)
		if errors.Is(e, sql.ErrNoRows) || e == nil && j.Owner != owner {
			fail(404, "任务不存在")
			return
		}
		if e != nil {
			fail(503, "任务读取失败")
			return
		}
		g.replyJob(w, j)
		return
	}
	if r.Method != "POST" || (p != "/sfx/jobs" && p != "/sfx/quotes") {
		fail(404, "没有这个接口")
		return
	}
	var a sfxRequest
	var dst any = &a
	limit := int64(48 << 20)
	if p == "/sfx/quotes" {
		dst = &a.sfxSpec
		limit = 32 << 10
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF || !a.valid() {
		fail(400, "音效参数无效")
		return
	}
	if _, ok := g.opt.Billing.(stableBilling); !ok {
		fail(503, "未配置幂等账本")
		return
	}
	quote := func() (sfxQuote, bool) {
		q, ok := g.quoteFor(a.sfxSpec, owner)
		q.PayerTeam = team
		if b, supported := g.opt.Billing.(interface {
			sfxTeam(string, string) (string, error)
		}); ok && supported {
			var err error
			q.PayerTeam, err = b.sfxTeam(uid, team)
			ok = err == nil
		}
		return q, ok
	}
	if p == "/sfx/quotes" {
		q, ok := quote()
		if !ok {
			fail(422, "音效服务或模式不可用")
			return
		}
		b, _ := json.Marshal(q)
		writeJSON(w, 200, map[string]any{"quoteId": g.store.seal("quote:" + string(b)), "maxMicros": q.Max, "estimatedMicros": q.Max, "expiresAt": time.Unix(q.Expires, 0).UTC(), "priceVersion": q.Version, "teamId": q.PayerTeam})
		return
	}
	if strings.TrimSpace(a.RequestID) == "" || len(a.RequestID) > 128 || len(a.QuoteID) > 2048 || !a.mediaOK() {
		fail(400, "请求标识或素材无效")
		return
	}
	id := sfxJobID(owner, a.RequestID)
	hash := digest(a)
	g.sfx.mu.Lock()
	defer g.sfx.mu.Unlock()
	j, e := g.readJob(id)
	if errors.Is(e, sql.ErrNoRows) {
		if !canonicalQuote(a.QuoteID) {
			fail(409, "无效报价")
			return
		}
		var q sfxQuote
		raw, err := g.store.open(a.QuoteID)
		current, ok := quote()
		if !ok || err != nil || !strings.HasPrefix(raw, "quote:") || json.Unmarshal([]byte(raw[6:]), &q) != nil || q.Expires <= time.Now().Unix() {
			fail(409, "请重新报价")
			return
		}
		current.Expires = q.Expires
		if current != q {
			fail(409, "报价与当前请求不符")
			return
		}

		rt, _, err := g.store.Resolve(KindSFX, a.ServiceID)
		if err != nil || digest(rt) != q.Version {
			fail(409, "路由已变更，请重新报价")
			return
		}
		j = &sfxJob{Usage: sfxUsageSnapshot{Model: rt.Model, Channel: rt.ChannelID, Provider: rt.Provider, Price: rt.Price, Preview: g.opt.Preview}, Mock: rt.BaseURL == mockURL, ID: id, User: uid, Team: team, Hash: hash, Input: a, Phase: "reserve", sfxQuote: q}
		e = g.insertJob(j)
		if errors.Is(e, errUsed) {
			fail(409, "报价已使用")
			return
		}
	}
	if e != nil {
		fail(503, "任务存储不可用")
		return
	}
	if j.Hash != hash {
		fail(409, "同一请求标识的内容已变更")
		return
	}
	if j.Phase == "reserve" && g.freeze(j) != nil {
		fail(503, "预占状态待核实")
		return
	}
	if j.Phase == "frozen" {
		g.schedule(j.ID)
	}
	g.replyJob(w, j)
}
