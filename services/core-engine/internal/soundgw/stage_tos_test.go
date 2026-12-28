package soundgw

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type wire func(*http.Request) (*http.Response, error)

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) { return w(r) }

// 用官方 SDK 真实签名，由内存传输检查发出的请求；不联网。
func TestOfficialSDK(t *testing.T) {
	ctx := t.Context()
	key := stagePrefix + "1800000000-" + strings.Repeat("a", 32) + ".mp4"
	policy, grant, version, deny := false, "CanonicalUser", "", 0
	puts, deletes, pages := 0, 0, 0
	s, err := newTOS(storageConfig{"fixture-bucket", "synthetic-access", "synthetic-secret"}, wire(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "fixture-bucket."+tosHost || !strings.HasPrefix(r.Header.Get("Authorization"), "TOS4-HMAC-SHA256 ") {
			t.Error("没有签名或地址不对")
		}
		q, code, raw := r.URL.Query(), 200, ""
		switch {
		case deny != 0:
			code, raw = deny, `{"Code":"X","Message":"synthetic-access"}`
		case q.Has("policy"):
			raw = `{"Statement":[]}`
			if !policy {
				code, raw = 404, `{"Code":"NoSuchBucketPolicy"}`
			}
		case q.Has("versioning"):
			raw = fmt.Sprintf(`{"Status":%q}`, version)
		case q.Has("acl"):
			raw = fmt.Sprintf(`{"Owner":{"ID":"owner"},"Grants":[{"Grantee":{"Type":%q,"ID":"owner"},"Permission":"FULL_CONTROL"}]}`, grant)
		case r.Method == "PUT":
			puts++
			b, _ := io.ReadAll(r.Body)
			if r.URL.Path != "/"+key || string(b) != "body" || r.Header.Get("X-Tos-Acl") != "private" || r.Header.Get("X-Tos-Object-Expires") != "1" || r.Header.Get("X-Tos-Forbid-Overwrite") != "true" {
				t.Error("上传参数不对")
			}
		case r.Method == "DELETE":
			deletes++
			code = 204
		default:
			pages++
			raw = fmt.Sprintf(`{"Contents":[{"Key":%q}]}`, key)
			if q.Get("marker") == "" {
				raw = `{"IsTruncated":true,"NextMarker":"next","Contents":[{"Key":"other/value.mp4"}]}`
			}
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw)), Request: r, ContentLength: int64(len(raw))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.check(ctx); err != nil {
		t.Fatal(err)
	}
	expect := func(want string) {
		t.Helper()
		if err := s.check(ctx); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "synthetic") {
			t.Errorf("应提到「%s」：%v", want, err)
		}
	}
	policy = true
	expect("策略")
	policy, grant = false, "Group"
	expect("私有")
	grant, version = "CanonicalUser", "Enabled"
	expect("版本控制")
	version, deny = "", 403
	expect("访问密钥")
	deny = 404
	expect("找不到这个桶")
	deny = 0
	if err = s.put(ctx, key, []byte("body")); err != nil {
		t.Fatal(err)
	}
	var found []string
	if err = s.list(ctx, func(k string, at int64) { found = append(found, fmt.Sprint(k, at)) }); err != nil || len(found) != 1 || found[0] != key+"1800000000" {
		t.Fatal(found, err)
	}
	if err = s.remove(ctx, key); err != nil {
		t.Fatal(err)
	}
	if s.remove(ctx, "../foreign") == nil || s.put(ctx, "foreign", nil) == nil || puts != 1 || deletes != 1 || pages != 2 {
		t.Fatal(puts, deletes, pages)
	}
	stop := pinned{"fixture-bucket." + tosHost, wire(func(*http.Request) (*http.Response, error) { t.Error("访问了别的地址"); return nil, nil })}
	for _, u := range []string{"https://foreign.invalid/" + key, "http://fixture-bucket." + tosHost + "/" + key, "https://fixture-bucket." + tosHost + "/other"} {
		r, _ := http.NewRequest("PUT", u, nil)
		if _, err := stop.RoundTrip(r); err == nil {
			t.Error("放行", u)
		}
	}
}
