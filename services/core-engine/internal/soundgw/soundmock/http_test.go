package soundmock

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/soundgw"
)

func call(t *testing.T, method, url, user string, body io.Reader, kind string) (int, map[string]any, http.Header, []byte) {
	t.Helper()
	r, _ := http.NewRequest(method, url, body)
	if user != "" {
		r.Header.Set("Authorization", "Bearer "+user)
	}
	r.Header.Set("Content-Type", kind)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var v map[string]any
	_ = json.Unmarshal(b, &v)
	return resp.StatusCode, v, resp.Header, b
}

func TestHTTPFlow(t *testing.T) {
	s, err := New(Options{Dir: t.TempDir(), Balance: 100_000_000, DiscountPpm: 850_000, Faults: Faults{Generate: "ok", Split: "ok"}, ClosedKinds: []soundgw.Kind{soundgw.Voice}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := httptest.NewServer(s)
	defer srv.Close()
	u := srv.URL + userBase
	for user, want := range map[string]int{"": 401, "expired": 401, "demo": 200} {
		if code, _, _, _ := call(t, "GET", u+"/config", user, nil, ""); code != want {
			t.Fatal(user, code)
		}
	}
	// 拆分 2 秒的声音：报价、下单、下载、确认。
	media := wav(stem(soundgw.Music, 2_000_000), rate, 2)
	sum := sha256.Sum256(media)
	quote := func(action, kinds string) (int, map[string]any) {
		code, v, _, _ := call(t, "POST", u+"/quotes", "demo", bytes.NewBufferString(fmt.Sprintf(`{"action":%q,"kinds":%s,"durationUs":4000000,"configVersion":"1"}`, action, kinds)), "application/json")
		return code, v
	}
	if code, _ := quote("design", `["voice"]`); code != 403 {
		t.Fatal("没开放的类能报价", code)
	}
	_, q := quote("split", `["fx","music"]`)
	if q["totalMicros"].(float64) != 1_600_000 || q["payableMicros"].(float64) != 1_360_000 {
		t.Fatal(q)
	}
	media = wav(stem(soundgw.Music, 4_000_000), rate, 2)
	sum = sha256.Sum256(media)
	send := func(request string) (int, map[string]any) {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField("meta", fmt.Sprintf(`{"quoteId":%q,"requestId":%q,"prompt":"","sha256":%q}`, q["quoteId"], request, hex.EncodeToString(sum[:])))
		f, _ := m.CreateFormFile("media", "media")
		_, _ = f.Write(media)
		m.Close()
		code, v, _, _ := call(t, "POST", u+"/jobs", "demo", &b, m.FormDataContentType())
		return code, v
	}
	code, j := send("r1")
	if code != 200 {
		t.Fatal(code, j)
	}
	if code, again := send("r1"); code != 200 || again["jobId"] != j["jobId"] {
		t.Fatal("重复提交", code)
	}
	if code, _ := send("r2"); code != 409 {
		t.Fatal("报价用了两次", code)
	}
	id := j["jobId"].(string)
	for end := time.Now().Add(10 * time.Second); j["status"] != "ready"; time.Sleep(5 * time.Millisecond) {
		if _, j, _, _ = call(t, "GET", u+"/jobs/"+id, "demo", nil, ""); time.Now().After(end) {
			t.Fatal(j)
		}
	}
	code, _, h, b := call(t, "GET", u+"/jobs/"+id+"/tracks/music", "demo", nil, "")
	sum = sha256.Sum256(b)
	if code != 200 || h.Get("X-Content-SHA256") != hex.EncodeToString(sum[:]) || h.Get("Content-Type") != "audio/wav" {
		t.Fatal(code, h)
	}
	if code, _, _, _ = call(t, "GET", u+"/jobs/"+id, "other", nil, ""); code != 404 {
		t.Fatal("越权", code)
	}
	if code, _, _, _ = call(t, "POST", u+"/jobs/"+id+"/ack", "demo", nil, ""); code != 200 {
		t.Fatal(code)
	}
	if code, _, _, _ = call(t, "GET", u+"/jobs/"+id+"/tracks/music", "demo", nil, ""); code != 410 {
		t.Fatal(code)
	}
	if s.Ledger.Balance("demo") != 100_000_000-1_360_000 {
		t.Fatal(s.Ledger.Balance("demo"))
	}
}

// 五类两两不同，完整音轨等于它们逐采样相加，不削波。
func TestStems(t *testing.T) {
	sum := make([]int32, frames(9_960_000)*2)
	seen := map[string]bool{}
	for _, k := range soundgw.Kinds {
		one := stem(k, 9_960_000)
		seen[string(wav(one, rate, 2))] = true
		for i, v := range one {
			sum[i] += int32(v)
		}
	}
	for i, v := range mix(soundgw.Kinds, 9_960_000) {
		if int32(v) != sum[i] {
			t.Fatal("混合不一致")
		}
	}
	if len(seen) != 5 {
		t.Fatal(len(seen))
	}
}

func TestRejectedConfigChangesNothing(t *testing.T) {
	s, err := New(Options{Dir: t.TempDir(), Balance: 1, DiscountPpm: 1_000_000, Faults: Faults{Generate: "ok", Split: "ok"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.cfg.TesterIDs = []string{"demo", "editor"}
	srv := httptest.NewServer(s)
	defer srv.Close()
	u := srv.URL + adminBase + "/config"
	_, _, _, before := call(t, "GET", u, "admin", nil, "")
	change := `"mode":"live","testerIds":["x"],"baseMicros":1,"splitMicros":2,"model":"y","kinds":{"fx":{"open":false,"micros":3}},"cost":{"generateYuanPerMin":9}`
	for body, want := range map[string]int{`{"version":"99",` + change + `}`: 409, `{"version":"1",` + change + `,"kinds":{"fx":{"open":true,"micros":-1}}}`: 400, `{` + change + `,"splitOpen":"bad"}`: 400} {
		if code, _, _, _ := call(t, "PUT", u, "admin", bytes.NewBufferString(body), "application/json"); code != want {
			t.Fatal(code, want)
		}
		if _, _, _, after := call(t, "GET", u, "admin", nil, ""); !bytes.Equal(before, after) {
			t.Fatalf("被拒绝后配置变了：%s", after)
		}
	}
	if code, v, _, _ := call(t, "PUT", u, "admin", bytes.NewBufferString(`{"version":"1",`+change+`}`), "application/json"); code != 200 || v["baseMicros"].(float64) != 1 {
		t.Fatal(code, v)
	}
}
