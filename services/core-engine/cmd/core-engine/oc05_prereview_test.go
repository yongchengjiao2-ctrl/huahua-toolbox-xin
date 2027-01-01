package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
)

const oc05Prereview = "/api/v1/editing/reviews/ai-prereview"

func oc05Body(title string, extra string) string {
	return fmt.Sprintf(`{"dramaTitle":%q,"isLocalBlob":true,"durationMs":68000,"width":1080,"height":1920,"fps":30,"hasAudio":true%s}`, title, extra)
}

// 五种情况逐笔核对：成功、失败、重复提交、余额不足、首月免费；另核对网页改价无效。
func TestOC05PrereviewPriceRefundAndReplay(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	h := newHC28App(t, "server", t.TempDir(), false)
	_, root := h.member("oc05_root", auth.RoleAdmin)
	uid, tok := h.member("oc05_cutter", auth.RoleMember)
	left := func() int64 {
		t.Helper()
		u, _, _, _ := h.app.Membership.GetState(uid)
		if u.ReservedMicros != 0 {
			t.Fatalf("还有 %d 冻结着没处理", u.ReservedMicros)
		}
		return u.TotalAvailableMicros()
	}
	price := func(points int) {
		t.Helper()
		if code, out := h.call("PUT", "/api/v1/admin/membership/scene-pricing", root, fmt.Sprintf(`{"scene":"ai_video_prereview","points":%d}`, points)); code != 200 {
			t.Fatalf("改价 %d %v", code, out)
		}
	}
	// 每次都核对：状态码、扣了几分、返回里写的扣费数
	spend := func(name, body string, code, points int) map[string]any {
		t.Helper()
		before := left()
		got, out := h.call("POST", oc05Prereview, tok, body)
		paid := before - left()
		if got != code || paid != int64(points)*membership.MicrocreditScale {
			t.Fatalf("%s：状态 %d（应为 %d），扣 %d 微积分（应为 %d 积分）%v", name, got, code, paid, points, out)
		}
		if code == 200 && out["pointsDeducted"] != float64(points) {
			t.Fatalf("%s：返回写着扣 %v", name, out["pointsDeducted"])
		}
		return out
	}

	// 后台能看到并改这一项，没改过时是 20
	_, list := h.call("GET", "/api/v1/admin/membership/scene-pricing", root, "")
	if list["pricing"].(map[string]any)["ai_video_prereview"] != 20.0 {
		t.Fatalf("后台没有列出 AI 初审价格：%v", list["pricing"])
	}
	spend("默认价", oc05Body("默认", ""), 200, 20)
	price(7)
	for _, fake := range []string{"1", "0", "-5", "500"} {
		spend("网页传 "+fake, oc05Body("改价"+fake, `,"costPoints":`+fake), 200, 7)
	}

	// 失败：没有任何视频信息，退回且能重试
	for range 2 {
		spend("失败", `{"dramaTitle":"空","requestId":"same","isLocalBlob":true}`, http.StatusUnprocessableEntity, 0)
	}

	// 重复提交：同一编号只扣一次；不带编号的连点也只扣一次
	keyed := oc05Body("重复", `,"requestId":"r1"`)
	first := spend("首次", keyed, 200, 7)
	again := h
	before := left()
	if _, out := again.call("POST", oc05Prereview, tok, keyed); out["pointsDeducted"] != first["pointsDeducted"] || left() != before {
		t.Fatalf("同一编号重复扣费：%v", out)
	}
	before = left()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { h.call("POST", oc05Prereview, tok, oc05Body("连点", "")) })
	}
	wg.Wait()
	if paid := before - left(); paid != 7*membership.MicrocreditScale {
		t.Fatalf("连点 6 次扣了 %d", paid)
	}
	// 换了视频还用旧编号，不能白用
	spend("旧编号换视频", oc05Body("换片", `,"requestId":"r1"`), 200, 7)

	// 后台定为 0 就是免费，不会落回 5 或 20
	price(0)
	spend("定价为 0", oc05Body("零元", ""), 200, 0)

	// 余额不足
	price(5000)
	out := spend("余额不足", oc05Body("不够", `,"costPoints":1`), http.StatusPaymentRequired, 0)
	if msg := fmt.Sprint(out["error"]); !strings.Contains(msg, "积分余额不足") {
		t.Fatalf("提示不清楚：%s", msg)
	}

	// 首月免费
	h.app.Membership.SetFirstMonthFreeNoPoints(true)
	spend("首月免费", oc05Body("免费", ""), 200, 0)
}

// 服务重启后，用同一编号重发仍只扣一次。
func TestOC05PrereviewReplayAfterRestart(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	dir := t.TempDir()
	body := oc05Body("重启", `,"requestId":"restart"`)
	var want int64
	for i := range 2 {
		h := newHC28App(t, "local", dir, false)
		if code, out := h.call("POST", oc05Prereview, "", body); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		u, _, _, _ := h.app.Membership.GetState("local-admin")
		if i == 0 {
			want = u.TotalAvailableMicros()
		} else if got := u.TotalAvailableMicros(); got != want || u.ReservedMicros != 0 {
			t.Fatalf("重启后又扣了一次：%d → %d", want, got)
		}
		h.close()
	}
}
