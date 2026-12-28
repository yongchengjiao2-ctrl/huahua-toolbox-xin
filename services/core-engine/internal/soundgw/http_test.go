package soundgw

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func clock(t *testing.T, at *time.Time) {
	old := timeNow
	timeNow = func() time.Time { return *at }
	t.Cleanup(func() { timeNow = old })
}

func TestQuoteLifecycle(t *testing.T) {
	r := newRig(t)
	now := time.Now()
	clock(t, &now)
	r.live()
	r.grant("alice", 100)
	r.grant("bob", 100)
	us := int64(4_000_000)
	media := mp4Fixture(us)
	get := func() string { return r.quote("alice", Design, []Kind{FX, Music}, us)["quoteId"].(string) }
	expect := func(v obj, code string) {
		t.Helper()
		if errCode(v) != code {
			t.Fatalf("得到 %v，应为 %s", v, code)
		}
	}

	q := get()
	expect(r.submit("bob", q, "x", media, 409), "quote_expired") // 别人的报价当作不存在
	now = now.Add(quoteLife)
	expect(r.submit("alice", q, "x", media, 409), "quote_expired")

	q = get()
	first := r.submit("alice", q, "one", media, 200)
	held := r.balance("alice")
	expect(r.submit("alice", q, "two", media, 409), "quote_used")
	// 重发取回同一单，不受过期和关闭影响；内容不同则拒绝。
	now = now.Add(time.Hour)
	r.put(obj{"mode": "off"}, 200)
	if again := r.submit("alice", q, "one", media, 200); again["jobId"] != first["jobId"] || r.balance("alice") != held {
		t.Fatal("重发多扣了", again)
	}
	expect(r.submit("alice", q, "one", mp4Fixture(us+10), 409), "conflict")
	expect(r.submit("alice", q, "new", media, 403), "closed")
	// 关闭后，已接的单照常结算。
	if n := r.jobs.finish(t, first["jobId"].(string), []string{"base", "fx", "music"}); n != num(first["reservedMicros"]) {
		t.Fatal(n)
	}

	r.put(obj{"mode": "live", "confirmLive": true}, 200)
	q = get()
	old := r.version()
	r.put(obj{"baseMicros": 600000}, 200)
	expect(r.submit("alice", q, "three", media, 409), "price_changed")
	expect(r.call("alice", "POST", UserPrefix+"quotes", obj{"action": "design", "kinds": []Kind{FX}, "durationUs": us, "configVersion": old}, 409), "price_changed")
	if r.balance("alice") != held {
		t.Fatal("被拒绝的请求动了余额")
	}
}

func TestConcurrentSameRequest(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 100)
	q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	ct, body := upload(q["quoteId"].(string), "same", "", mp4Fixture(4_000_000))
	ids := make([]string, 20)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			var v obj
			_ = json.Unmarshal(r.do("alice", "POST", UserPrefix+"jobs", ct, body).Body.Bytes(), &v)
			ids[i], _ = v["jobId"].(string)
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatal(ids)
		}
	}
	if len(r.jobs.order) != 1 || r.balance("alice") != 100_000_000-num(q["payableMicros"]) {
		t.Fatal("建了多单或多扣了")
	}
}

func TestBadInput(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 100)
	for _, in := range []obj{
		{"action": "design", "kinds": []Kind{}, "durationUs": 4e6}, {"action": "design", "kinds": []Kind{FX, FX}, "durationUs": 4e6},
		{"action": "design", "kinds": []Kind{Full}, "durationUs": 4e6}, {"action": "design", "kinds": []Kind{FX}, "durationUs": 3_999_999},
		{"action": "design", "kinds": []Kind{FX}, "durationUs": 60_000_001}, {"action": "split", "kinds": []Kind{FX}, "durationUs": 1_999_999},
		{"action": "other", "kinds": []Kind{FX}, "durationUs": 4e6}, {"action": "design", "kinds": []Kind{FX}, "durationUs": 4e6, "totalMicros": 1},
	} {
		in["configVersion"] = r.version()
		r.call("alice", "POST", UserPrefix+"quotes", in, 400)
	}
	us := int64(4_000_000)
	q := r.quote("alice", Design, []Kind{FX}, us)["quoteId"].(string)
	withSound := mp4Fixture(us, box("trak", []byte("sound...")))
	for name, media := range map[string][]byte{"时长不符": mp4Fixture(60_000_000), "带声音": withSound, "不是视频": wavFixture(us), "空": {}} {
		if v := r.submit("alice", q, "a", media, 400); errCode(v) != "media_invalid" {
			t.Fatal(name, v)
		}
	}
	if v := r.submit("alice", q, "a", make([]byte, maxMedia+1), 413); errCode(v) != "media_too_large" {
		t.Fatal(v)
	}
	ct, body := upload(q, "a", "", mp4Fixture(us))
	body = bytes.Replace(body, []byte("isommp41"), []byte("isommp42"), 1)
	if v := r.want(r.do("alice", "POST", UserPrefix+"jobs", ct, body), 400); errCode(v) != "media_damaged" {
		t.Fatal(v)
	}
	s := r.quote("alice", Split, []Kind{Voice, Music}, 2_000_000)["quoteId"].(string)
	r.submit("alice", s, "s", wavFixture(3_000_000), 400)
	r.submit("alice", s, "s", wavFixture(2_000_000)[:1000], 400)
	r.submit("alice", s, "s", wavFixture(2_000_000), 200)
	// 前面那些失败都没占用报价。
	r.submit("alice", q, "a", mp4Fixture(us), 200)
}

func TestOwnership(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 100)
	q := r.quote("alice", Split, []Kind{FX}, 2_000_000)
	id := r.submit("alice", q["quoteId"].(string), "mine", wavFixture(2_000_000), 200)["jobId"].(string)
	r.jobs.finish(t, id, []string{"fx"})
	paths := []string{"jobs/" + id, "requests/mine", "jobs/" + id + "/tracks/fx"}
	for _, p := range paths {
		if w := r.do("alice", "GET", UserPrefix+p, "", nil); w.Code != 200 {
			t.Fatal(p, w.Code, w.Body)
		}
		r.call("bob", "GET", UserPrefix+p, nil, 404)
		r.call("root", "GET", UserPrefix+p, nil, 404)
		r.call("", "GET", UserPrefix+p, nil, 401)
	}
	r.call("bob", "POST", UserPrefix+"jobs/"+id+"/ack", nil, 404)
	r.call("alice", "POST", UserPrefix+"jobs/"+id+"/ack", nil, 200)
	r.call("alice", "GET", UserPrefix+"jobs/"+id+"/tracks/other", nil, 404)
	if v := r.call("bob", "GET", UserPrefix+"jobs?state=active", nil, 200); len(v["items"].([]any)) != 0 {
		t.Fatal(v)
	}
	for _, p := range []string{"config", "orders", "usage", "users"} {
		r.call("alice", "GET", AdminPrefix+p, nil, 403)
		r.call("", "GET", AdminPrefix+p, nil, 401)
	}
	r.call("alice", "PUT", AdminPrefix+"config", obj{}, 403)
	if w := r.do("alice", "GET", UserPrefix+"jobs/"+id, "", nil); w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Header())
	}

	q2 := httptest.NewRequest("GET", UserPrefix+"jobs/"+id+"/tracks/fx", nil)
	q2.Header.Set("X-Test-User", "alice")
	q2.Header.Set("Range", "bytes=0-3")
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, q2)
	if w.Code != 206 || w.Body.String() != "RIFF" || len(w.Header().Get("X-Content-SHA256")) != 64 || w.Header().Get("Content-Type") != "audio/wav" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(w.Code, w.Header())
	}
}

func TestModes(t *testing.T) {
	r := newRig(t)
	r.grant("alice", 100)
	r.grant("bob", 100)
	ask := func(user string, code int) {
		t.Helper()
		r.call(user, "POST", UserPrefix+"quotes", obj{"action": "design", "kinds": []Kind{FX}, "durationUs": 4e6, "configVersion": r.version()}, code)
	}
	if v := r.call("alice", "GET", UserPrefix+"config", nil, 200); v["mode"] != "off" || v["open"] != false || v["reason"] == "" {
		t.Fatal("默认没有关闭", v)
	}
	ask("alice", 403)
	// 缺一样就不能开。
	steps := []obj{{"apiKey": testAPIKey}, {"model": testModel}, {"storage": obj{"bucket": testBucket, "accessKey": testAccess}}, {"storage": obj{"secretKey": testSecret}}, {"baseMicros": 500000}}
	for _, step := range steps {
		for _, m := range []string{"test", "live"} {
			if v := r.put(obj{"mode": m, "confirmLive": true, "testerIds": []string{"alice"}}, 409); errCode(v) != "not_ready" {
				t.Fatal(v)
			}
		}
		r.put(step, 200)
	}
	r.put(obj{"kinds": obj{"fx": obj{"open": true, "micros": 1}, "music": obj{"open": true, "micros": nil}, "voice": obj{"open": false, "micros": 5}}}, 200)
	r.put(obj{"mode": "test"}, 409) // 没选测试账号
	r.put(obj{"testerIds": []string{"nobody"}}, 400)
	r.put(obj{"mode": "test", "testerIds": []string{"alice"}}, 200)
	ask("alice", 200)
	ask("bob", 403)
	ask("root", 403)
	if v := r.call("bob", "GET", UserPrefix+"config", nil, 200); v["open"] != false || v["baseMicros"] != nil {
		t.Fatal("没开放的账号看到了单价", v)
	}
	for _, k := range r.call("alice", "GET", UserPrefix+"config", nil, 200)["kinds"].([]any) {
		if k := k.(obj); k["open"] != (k["id"] == "fx") {
			t.Fatal(k)
		}
	}
	if v := r.put(obj{"mode": "live"}, 400); errCode(v) != "confirm_live" {
		t.Fatal(v)
	}
	r.put(obj{"mode": "live", "confirmLive": true}, 200)
	ask("bob", 200)
	r.put(obj{"baseMicros": nil}, 409) // 开放时不能清掉基础价
	r.put(obj{"mode": "off"}, 200)
	ask("alice", 403)
	var n int
	if err := r.s.store.db.QueryRow("SELECT count(*) FROM settings_history WHERE mode_before<>mode_after AND actor='root'").Scan(&n); err != nil || n != 3 {
		t.Fatal("切换没留审计", n, err)
	}

	r.opt.OpenJobs = nil
	r.s.Close()
	r.open()
	if v := r.put(obj{"mode": "live", "confirmLive": true}, 409); errCode(v) != "not_ready" {
		t.Fatal("生成服务没接入也能开放")
	}
	r.call("alice", "GET", UserPrefix+"jobs/x", nil, 404)
	r.submit("alice", "q", "r", nil, 403)
}

func TestConfigVersionsAndKeys(t *testing.T) {
	r := newRig(t)
	r.live()
	v := r.version()
	r.put(obj{"version": v, "baseMicros": 7}, 200)
	if e := r.put(obj{"version": v, "baseMicros": 8}, 409); errCode(e) != "version_conflict" {
		t.Fatal(e)
	}
	for _, bad := range []obj{{"baseMicros": -1}, {"baseMicros": maxUnitMicros + 1}, {"baseMicros": 1.5}, {"kinds": obj{"full": obj{"open": true, "micros": 1}}}, {"apiKey": "带中文的密钥值"}, {"apiKey": "has space in it"}, {"storage": obj{"bucket": "Bad_Bucket"}}, {"mode": "on"}, {"baseMicro": 1}} {
		r.put(bad, 400)
	}
	// 界面把 GET 的整份配置改一项发回来，能保存，密钥不丢。
	whole := r.call("root", "GET", AdminPrefix+"config", nil, 200)
	whole["baseMicros"] = 7
	r.put(whole, 200)
	// 留空保留原来的；换主密钥后解不开，按没有密钥处理，不接新单。
	r.put(obj{"apiKey": "", "storage": obj{"bucket": testBucket}}, 200)
	if c := r.s.ProviderConfig(); c.APIKey != testAPIKey || c.Storage.SecretKey != testSecret {
		t.Fatal("空密钥把旧的盖掉了")
	}
	r.s.Close()
	r.open()
	if c := r.s.ProviderConfig(); c.APIKey != testAPIKey || *r.s.conf.Load().BaseMicros != 7 {
		t.Fatal("重启后丢了配置")
	}
	files, _ := filepath.Glob(filepath.Join(r.opt.Dir, "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, s := range []string{testAPIKey, testAccess, testSecret} {
			if bytes.Contains(b, []byte(s)) {
				t.Fatal("明文密钥写进了", filepath.Base(f))
			}
		}
	}
	r.s.Close()
	r.opt.MasterKey = "changed"
	r.open()
	if v := r.call("root", "GET", AdminPrefix+"config", nil, 200); v["hasKey"] != false || len(v["warnings"].([]any)) != 1 {
		t.Fatal(v)
	}
	if v := r.call("alice", "GET", UserPrefix+"config", nil, 200); v["open"] != false {
		t.Fatal("密钥失效仍然开放")
	}
}

func TestAdminReports(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 1000)
	for i, d := range [][]string{{"base", "fx"}, nil, {"base", "fx"}} {
		q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
		id := r.submit("alice", q["quoteId"].(string), string(rune('a'+i)), mp4Fixture(4_000_000), 200)["jobId"].(string)
		r.jobs.finish(t, id, d)
		r.jobs.jobs[id].NeedsReview = i == 1
	}
	page := r.call("root", "GET", AdminPrefix+"orders?limit=2", nil, 200)["items"].([]any)
	last := page[1].(obj)
	if len(page) != 2 || last["username"] != "alice" || last["refundedMicros"] != last["reservedMicros"] || last["needsReview"] != true {
		t.Fatal(page)
	}
	if rest := r.call("root", "GET", AdminPrefix+"orders?limit=2&before="+last["jobId"].(string), nil, 200)["items"].([]any); len(rest) != 1 {
		t.Fatal(rest)
	}
	if v := r.call("root", "GET", AdminPrefix+"orders?state=failed", nil, 200)["items"].([]any); len(v) != 1 {
		t.Fatal(v)
	}
	r.call("root", "GET", AdminPrefix+"orders?state=x", nil, 400)
	u := r.call("root", "GET", AdminPrefix+"usage?days=7", nil, 200)
	if num(u["days"]) != 7 || num(u["orders"]) != 3 || num(u["ready"]) != 2 || num(u["failed"]) != 1 || num(u["review"]) != 1 || num(u["chargedMicros"]) != 6_400_000 || num(u["refundedMicros"]) != 3_200_000 || num(u["costYuanE6"]) != 2*1234567 {
		t.Fatal(u)
	}
	if v := r.call("root", "GET", AdminPrefix+"users?q=ALI", nil, 200)["items"].([]any); len(v) != 1 || v[0].(obj)["displayName"] != "甲" {
		t.Fatal(v)
	}
	seed := r.call("root", "POST", AdminPrefix+"check", obj{"target": "seed"}, 200)
	if seed["ok"] != true || !strings.Contains(seed["message"].(string), "只检查了格式") || len(seed["skipped"].([]any)) == 0 {
		t.Fatal(seed)
	}
}

// 约定第 11 条：走遍用户侧所有接口（成功和失败）、积分明细、用户账本和日志，不能出现密钥、模型、存储、成本等。
func TestUserSideNeverLeaks(t *testing.T) {
	r := newRig(t)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	r.live()
	r.grant("alice", 100)
	var out []string
	hit := func(method, path, ct string, body []byte) string {
		w := r.do("alice", method, UserPrefix+path, ct, body)
		h, _ := json.Marshal(w.Header())
		text := w.Body.String()
		if strings.HasPrefix(w.Header().Get("Content-Type"), "audio/") {
			text = ""
		}
		out = append(out, method+" "+path+" "+text+string(h))
		return w.Body.String()
	}
	hit("GET", "config", "", nil)
	var ids []string
	for i, d := range [][]string{{"base", "fx", "music"}, {"base"}, nil} {
		in, _ := json.Marshal(obj{"action": "design", "kinds": []Kind{FX, Music}, "durationUs": 9_960_000, "configVersion": r.version()})
		var q, j obj
		_ = json.Unmarshal([]byte(hit("POST", "quotes", "application/json", in)), &q)
		ct, body := upload(q["quoteId"].(string), string(rune('a'+i)), "机密提示词", mp4Fixture(9_960_000))
		_ = json.Unmarshal([]byte(hit("POST", "jobs", ct, body)), &j)
		id := j["jobId"].(string)
		r.jobs.finish(t, id, d)
		ids = append(ids, id)
	}
	for _, id := range ids {
		hit("GET", "jobs/"+id, "", nil)
		hit("GET", "jobs/"+id+"/tracks/full", "", nil)
		hit("POST", "jobs/"+id+"/ack", "", nil)
	}
	for _, p := range []string{"jobs?state=active", "jobs", "requests/a", "requests/zz", "jobs/zz", "nothing"} {
		hit("GET", p, "", nil)
	}
	hit("POST", "quotes", "application/json", []byte("{bad"))
	hit("POST", "jobs", "text/plain", []byte("bad"))
	// 底层出错时也只给通用提示。
	w := httptest.NewRecorder()
	replyError(w, io.ErrUnexpectedEOF)
	out = append(out, w.Body.String())
	for _, row := range r.s.Receipts("alice") {
		out = append(out, string(row))
	}
	_, _, entries, _ := r.m.GetState("alice")
	book, _ := json.Marshal(entries)
	if !strings.Contains(string(book), "声音设计 · 9.96 秒") {
		t.Fatal("积分账本里看不懂这笔钱", string(book))
	}
	out = append(out, string(book), logs.String())
	for _, s := range out {
		if v := leaked(s); v != "" || strings.Contains(s, "机密提示词") {
			t.Errorf("用户侧出现了 %q：%.300s", v, s)
		}
	}
	// 后台也看不到密钥原文。
	for _, p := range []string{"config", "orders", "usage"} {
		s := r.do("root", "GET", AdminPrefix+p, "", nil).Body.String()
		for _, k := range []string{testAPIKey, testAccess, testSecret} {
			if strings.Contains(s, k) {
				t.Errorf("后台 %s 返回了密钥原文", p)
			}
		}
	}
	if s := fmt.Sprintf("%v %+v %#v %v", r.s.ProviderConfig(), r.s.ProviderConfig(), r.s.ProviderConfig(), r.s.ProviderConfig().Storage); leaked(s) != "" {
		t.Error("打印配置会带出密钥")
	}
}
