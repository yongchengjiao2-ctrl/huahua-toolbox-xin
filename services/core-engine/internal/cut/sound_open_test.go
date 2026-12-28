package cut

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 声音设计本来就开放：云端锁着时照样能报价、下单、放进时间线，结果和云端开放时一样；
// 同一个引擎的其他云端入口仍然拒绝，声音服务收到的只有声音设计的请求。
func TestSoundDesignIgnoresCloudLock(t *testing.T) {
	for _, open := range []bool{false, true} {
		f := newFakeSound(t)
		e, err := newEngine(t.TempDir(), "test", open)
		if err != nil {
			t.Fatal(err)
		}
		e.Sound.mu.Lock()
		e.Sound.poll, e.Sound.retry = 30*time.Millisecond, 100*time.Millisecond
		e.Sound.mu.Unlock()
		t.Cleanup(e.Sound.stop)
		if e.cloudLocked() == open {
			t.Fatal("开关不对")
		}
		p, clip := soundProject(t, e)
		f.login(e, "u1")
		h := NewServer(e, "", "").Handler()
		call := func(method, path string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, "/api/cut/"+path, strings.NewReader("{}")))
			return w
		}
		if w := call("GET", "sound/config"); w.Code != 200 {
			t.Fatal(open, w.Code, w.Body)
		}
		for _, path := range []string{"sound/quote", "sound/jobs", "sound/versions", "sound/relabel"} {
			if w := call("POST", path); strings.Contains(w.Body.String(), "mcp_only") {
				t.Errorf("云端开放=%v：%s 被云端锁定拦住了", open, path)
			}
		}
		if w := call("POST", "ai/write"); (w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), "mcp_only")) == open {
			t.Fatal("云端锁定不对", open, w.Code)
		}
		j := waitSound(t, e, order(t, e, p, "design", clip, "r1", "low", "fx", "music").JobID, isStep(soundDone))
		if j.ChargedMicros == 0 || f.made() != 1 || len(soundLayout(project(t, e, p.ID))) == 0 {
			t.Fatalf("云端开放=%v：%s", open, mustJSON(j))
		}
		f.set(func() {
			for _, hit := range f.hits {
				if !strings.Contains(hit, "/sound") {
					t.Error("声音服务收到了别的请求", hit)
				}
			}
		})
	}
}
