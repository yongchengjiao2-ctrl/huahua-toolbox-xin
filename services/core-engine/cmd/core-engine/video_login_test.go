package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func accountsAPI(t *testing.T) (dir string, call func(method string, body any) (int, string)) {
	t.Helper()
	old := videoDataDir
	videoDataDir = t.TempDir()
	t.Cleanup(func() { videoDataDir = old })
	mux := http.NewServeMux()
	registerVideoAccountRoutes(mux, "local")
	return videoDataDir, func(method string, body any) (int, string) {
		data, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/creation/video/accounts", bytes.NewReader(data)))
		return rec.Code, rec.Body.String()
	}
}

func accountOf(t *testing.T, body, platform string) (loggedIn bool, state string) {
	t.Helper()
	var res struct {
		Accounts map[string]struct {
			LoggedIn bool   `json:"loggedIn"`
			State    string `json:"state"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	return res.Accounts[platform].LoggedIn, res.Accounts[platform].State
}

func writeOldRecord(t *testing.T, dir, platform, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "video-accounts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "video-accounts", platform+".cookies.txt"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// 旧版本留下的记录：打开页面就要认出访客 cookie 和过期登录。
func TestAccountStatusReadsOldRecords(t *testing.T) {
	const future, past = "4102444800", "1500000000"
	line := func(domain, exp, name, value string) string {
		return domain + "\tTRUE\t/\tTRUE\t" + exp + "\t" + name + "\t" + value + "\n"
	}
	for _, c := range []struct {
		platform, text, state string
		loggedIn              bool
	}{
		{"tiktok", line(".tiktok.com", future, "ttwid", "v") + line(".tiktok.com", future, "msToken", "v"), "guest", false},
		{"tiktok", line(".tiktok.com", past, "sessionid", "v") + line(".tiktok.com", future, "ttwid", "v"), "expired", false},
		{"tiktok", line(".tiktok.com", future, "sessionid", ""), "guest", false},
		{"tiktok", line(".tiktok.com", past, "sessionid", "v") + line(".tiktok.com", future, "sessionid_ss", "v"), "valid", true},
		{"tiktok", "#HttpOnly_" + line(".tiktok.com", future, "sessionid", "a%3Ab"), "valid", true},
		{"douyin", line(".douyin.com", future, "ttwid", "v"), "guest", false},
		{"douyin", line(".douyin.com", future, "sessionid", "v"), "valid", true},
		{"bilibili", line(".bilibili.com", future, "buvid3", "v"), "guest", false},
		{"bilibili", line(".bilibili.com", future, "SESSDATA", "v"), "valid", true},
		{"xiaohongshu", line(".xiaohongshu.com", future, "a1", "v"), "guest", false},
		{"xiaohongshu", line(".xiaohongshu.com", future, "web_session", "v"), "valid", true},
		{"hongguo", line(".hongguoduanju.com", future, "ttwid", "v"), "saved", false},
		{"hongguo", "", "none", false},
	} {
		dir, call := accountsAPI(t)
		writeOldRecord(t, dir, c.platform, c.text)
		code, body := call(http.MethodGet, nil)
		loggedIn, state := accountOf(t, body, c.platform)
		if code != 200 || loggedIn != c.loggedIn || state != c.state {
			t.Errorf("%s %q: loggedIn=%v state=%q, want %v %q", c.platform, c.text, loggedIn, state, c.loggedIn, c.state)
		}
	}
}

func TestAccountSaveRefusesInvalidLogin(t *testing.T) {
	_, call := accountsAPI(t)
	good := map[string]any{"name": "sessionid", "value": "keep-me", "domain": ".tiktok.com"}
	if code, body := call(http.MethodPost, map[string]any{"platform": "tiktok", "cookies": []any{good}}); code != 200 {
		t.Fatal(body)
	}
	for name, c := range map[string]struct {
		body map[string]any
		want string
	}{
		"guest window": {map[string]any{"cookies": []any{map[string]any{"name": "ttwid", "value": "secret-guest", "domain": ".tiktok.com"}}}, "sessionid"},
		"expired":      {map[string]any{"cookiesTxt": ".tiktok.com\tTRUE\t/\tTRUE\t1500000000\tsessionid\tsecret-old\n"}, "已过期"},
		"other site":   {map[string]any{"cookiesTxt": ".example.com\tTRUE\t/\tTRUE\t0\tsessionid\tsecret-x\n"}, "tiktok.com"},
		"not a file":   {map[string]any{"cookiesTxt": "sessionid=secret-x; a=b"}, "Netscape"},
	} {
		c.body["platform"] = "tiktok"
		code, body := call(http.MethodPost, c.body)
		if code != 400 || !strings.Contains(body, c.want) || strings.Contains(body, "secret") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// 失败的导入不能冲掉原来有效的登录
	if cs := loadVideoCookies("tiktok"); len(cs) != 1 || cs[0].Value != "keep-me" {
		t.Fatalf("valid login lost: %d", len(cs))
	}
}

// 「网页识别」要用访客 cookie，抖音和红果不能因为没登录就用不了。
func TestVisitorCookiesForWebScan(t *testing.T) {
	_, call := accountsAPI(t)
	guest := []any{map[string]any{"name": "ttwid", "value": "g", "domain": ".douyin.com"}}
	code, body := call(http.MethodPost, map[string]any{"platform": "douyin", "visitor": true, "cookies": guest})
	if loggedIn, state := accountOf(t, body, "douyin"); code != 200 || loggedIn || state != "guest" {
		t.Fatalf("visitor: %d %s", code, body)
	}
	if len(loadVideoCookies("douyin")) != 1 {
		t.Fatal("visitor cookies must reach the scanner")
	}
	call(http.MethodPost, map[string]any{"platform": "douyin", "cookies": []any{map[string]any{"name": "sessionid", "value": "s", "domain": ".douyin.com"}}})
	_, body = call(http.MethodPost, map[string]any{"platform": "douyin", "visitor": true, "cookies": guest})
	if loggedIn, _ := accountOf(t, body, "douyin"); !loggedIn {
		t.Fatal("visitor cookies replaced a valid login")
	}
}

func TestCookieFileKeepsHostOnly(t *testing.T) {
	_, call := accountsAPI(t)
	call(http.MethodPost, map[string]any{"platform": "tiktok", "cookies": []any{
		map[string]any{"name": "sessionid", "value": "a=b%7C\"c", "domain": ".tiktok.com", "secure": true, "httpOnly": true},
		map[string]any{"name": "__Host-x", "value": "v", "domain": "www.tiktok.com", "secure": true},
	}})
	cs := loadVideoCookies("tiktok")
	if len(cs) != 2 || cs[0].Domain != ".tiktok.com" || cs[0].Value != "a=b%7C\"c" || !cs[0].Secure || !cs[0].HTTPOnly || cs[1].Domain != "www.tiktok.com" {
		t.Fatalf("cookies: %+v", cs)
	}
	if cs := parseNetscapeCookies("tiktok.com\tTRUE\t/\tTRUE\t0\tsessionid\tv\n"); cs[0].Domain != ".tiktok.com" {
		t.Fatalf("domain flag: %+v", cs)
	}
	if exp := cs[0].Expires; exp < float64(time.Now().Unix()) {
		t.Fatal("session cookie must stay usable")
	}
}
