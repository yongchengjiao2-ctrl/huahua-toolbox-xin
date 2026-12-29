package yingce

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// HC-28 · 画布的报价、余额提示、扣费跟着积分收费开关立即变。
func TestHC28CanvasFollowsSwitch(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc28_user"
	env.mem.EnsureUserAccount(uid, uid)
	body := map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "橘猫"}
	for i, billing := range []bool{true, false, true} {
		env.mem.SetFirstMonthFreeNoPoints(!billing)
		before, _ := env.balance(uid)
		quote := env.quote(uid, body)
		if (quote > 0) != billing {
			t.Fatalf("#%d 开关 %v，报价 %d", i, billing, quote)
		}
		if w := HuahuaWalletFor(env.mem, uid, 1, ""); w.BillingEnabled != billing {
			t.Fatalf("#%d 余额提示没跟上", i)
		}
		if code, _, raw := env.call(http.MethodPost, "/v1/images/generations", uid, body); code != http.StatusOK {
			t.Fatalf("HTTP %d %s", code, raw)
		}
		after, frozen := env.balance(uid)
		if before-after != quote || frozen != 0 {
			t.Fatalf("#%d 扣 %d，报价 %d，冻结 %d", i, before-after, quote, frozen)
		}
	}
}

// 视频异步生成途中切换开关：失败时退回当时冻结的全额；免费时开始的不会补扣。
func TestHC28ToggleDuringVideo(t *testing.T) {
	for _, billing := range []bool{true, false} {
		env := newHC06Env(t, "")
		uid := "hc28_video"
		env.mem.EnsureUserAccount(uid, uid)
		start, _ := env.balance(uid)
		env.mem.SetFirstMonthFreeNoPoints(!billing)
		task, err := env.tm.Submit(t.Context(), SubmitTaskInput{UserID: uid, NodeKind: "image", SelectedModel: "gpt-image-1", Prompt: "猫"})
		if err != nil {
			t.Fatal(err)
		}
		if (task.SettledMicros > 0) != billing {
			t.Fatalf("billing=%v settled=%d", billing, task.SettledMicros)
		}
		video, err := env.tm.Submit(t.Context(), SubmitTaskInput{UserID: uid, NodeKind: "video", ProviderID: "a6api-seedance-video", Prompt: "猫", Duration: 5, Async: true})
		if err != nil {
			t.Fatal(err)
		}
		if (video.ReservedMicros > 0) != billing {
			t.Fatalf("billing=%v reserved=%d", billing, video.ReservedMicros)
		}
		env.mem.SetFirstMonthFreeNoPoints(billing) // 途中切换
		final := env.tm.cloneTask(video.ID)
		for deadline := time.Now().Add(10 * time.Second); final.CompletedAt == nil && time.Now().Before(deadline); final = env.tm.cloneTask(video.ID) {
			time.Sleep(10 * time.Millisecond)
		}
		if final.Status != "failed" || final.RefundedMicros != video.ReservedMicros {
			t.Fatalf("%+v", final)
		}
		if avail, frozen := env.balance(uid); avail != start-task.SettledMicros || frozen != 0 {
			t.Fatalf("可用 %d，初始 %d，图片 %d，冻结 %d", avail, start, task.SettledMicros, frozen)
		}
	}
}

// 服务重启时还在生成的任务标为失败，冻结的积分要退回，再重启一次也不会重复退。
func TestHC28RestartRefundsInterrupted(t *testing.T) {
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	uid := "hc28_restart"
	mem.EnsureUserAccount(uid, uid)
	st, _, _, _ := mem.GetState(uid)
	start := st.TotalAvailableMicros()
	hold, err := mem.ReserveCredits(uid, "831_video_gen", "a", 9*membership.MicrocreditScale)
	if err != nil {
		t.Fatal(err)
	}
	// 已结算、只差保存任务状态的那种，不能再退
	paid, _ := mem.ReserveCredits(uid, "831_video_gen", "b", 7*membership.MicrocreditScale)
	if _, _, err = mem.SettleReservation(paid.ID, paid.ReservedMicros); err != nil {
		t.Fatal(err)
	}
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})
	ch, _ := NewChannelStore(dir, reg)
	tm := &TaskManager{tasksFile: filepath.Join(dir, "yingce_tasks_v6.json"), tasks: map[string]*GenerationTask{
		"t1": {ID: "t1", UserID: uid, Status: "generating", ReservationID: hold.ID, ReservedMicros: hold.ReservedMicros},
		"t2": {ID: "t2", UserID: uid, Status: "generating", ReservationID: paid.ID, ReservedMicros: paid.ReservedMicros},
	}}
	tm.saveTasksLocked()
	for range 2 {
		if mem, err = membership.NewEngine(dir); err != nil {
			t.Fatal(err)
		}
		mem.SetFirstMonthFreeNoPoints(true) // 重启后开关已关，仍按原冻结额退
		next, err := NewTaskManager(dir, reg, ch, mem, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := next.cloneTask("t1"); got.Status != "failed" || got.RefundedMicros != hold.ReservedMicros {
			t.Fatalf("%+v", got)
		}
		st, _, _, _ = mem.GetState(uid)
		if st.TotalAvailableMicros() != start-paid.ReservedMicros || st.ReservedMicros != 0 {
			t.Fatalf("可用 %d，初始 %d，冻结 %d", st.TotalAvailableMicros(), start, st.ReservedMicros)
		}
	}
}
