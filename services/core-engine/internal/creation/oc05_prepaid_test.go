package creation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

// 服务端标明已付款的配音不再扣；网页在请求里写 prepaid 不起作用。
func TestOC05PrepaidIsServerOnly(t *testing.T) {
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	mem.EnsureUserAccount("u", "用户")
	wav := synthesizeTestFixtureWAV(24000, 14400)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	defer up.Close()
	svc, err := NewService(Config{DataDir: dir, Mode: "server", Membership: mem, PlatformVoxCPMEndpoint: up.URL})
	if err != nil {
		t.Fatal(err)
	}
	var web TTSSynthesizeRequest
	if err := json.Unmarshal([]byte(`{"prepaid":true,"Prepaid":true,"lines":[{"text":"你好"}]}`), &web); err != nil || web.Prepaid {
		t.Fatalf("网页能把自己标成已付款：%v", err)
	}
	for _, prepaid := range []bool{false, true} {
		web.Prepaid = prepaid
		before, _, _, _ := mem.GetState("u")
		res, err := svc.SynthesizeTTSBatch(context.Background(), "u", web)
		after, _, _, _ := mem.GetState("u")
		paid := before.TotalAvailableMicros() - after.TotalAvailableMicros()
		if err != nil || (paid == 0) != prepaid || res.ChargedMicros != paid {
			t.Fatalf("prepaid=%v 扣了 %d：%v", prepaid, paid, err)
		}
	}
}
