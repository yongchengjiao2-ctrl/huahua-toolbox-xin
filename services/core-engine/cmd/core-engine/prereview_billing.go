package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// AI 初审的价格只在后台「价格中心」改，网页传来的任何价格都不看。
const (
	prereviewScene  = "ai_video_prereview"
	prereviewPoints = 20 // 站长没改过价格时用的默认值
)

// prereviewMicros 是交给会员账本的基准积分。站长定过价就返回 0，
// 由账本在同一把锁里读取（定为 0 就是免费）；没定过才用默认价。
func prereviewMicros(e *membership.Engine) int64 {
	if _, ok := e.GetScenePricingMap()[prereviewScene]; ok {
		return 0
	}
	return prereviewPoints * membership.MicrocreditScale
}

// scenePricing 把 AI 初审补进按次价格表。它不在账本的内置清单里，
// 不补的话站长看不到、也就改不了这一项。
func scenePricing(e *membership.Engine) ([]membership.ScenePricingItem, map[string]int64) {
	items, prices := e.GetScenePricingList(), e.GetScenePricingMap()
	points, set := prices[prereviewScene]
	if !set {
		points = prereviewPoints
		prices[prereviewScene] = points
	}
	row := membership.ScenePricingItem{
		Scene: prereviewScene, Label: "AI 初审", Category: "审片交付",
		Points: points, Micros: points * membership.MicrocreditScale, DefaultPoints: prereviewPoints,
		Description: "审片交付页每次初审，失败自动退回",
	}
	for i := range items {
		if items[i].Scene == prereviewScene {
			items[i] = row
			return items, prices
		}
	}
	return append(items, row), prices
}

type prereviewError struct {
	code int
	msg  string
}

func (e *prereviewError) Error() string { return e.msg }

// prereviewReplay 是刚做完的初审结果保留多久。没带编号的请求只在这段时间内
// 把内容完全相同的当成重复点击。
const (
	prereviewReplay      = 10 * time.Second
	prereviewKeyedReplay = 10 * time.Minute
)

type prereviewRun struct {
	done    chan struct{}
	out     map[string]any
	err     error
	expires time.Time
}

// prereviewDesk 保证同一次请求只做一遍、只扣一次。
type prereviewDesk struct {
	members *membership.Engine
	mu      sync.Mutex
	runs    map[string]*prereviewRun
}

// prereviewKey 由账号、请求编号和送审内容算出。内容也算进去，
// 换一条视频却沿用旧编号时照常收费，不能拿一个编号反复白用。
func prereviewKey(uid, requestID string, content any) string {
	raw, _ := json.Marshal([]any{uid, strings.TrimSpace(requestID), content})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (d *prereviewDesk) do(ctx context.Context, uid, requestID string, content any, check func(context.Context) (map[string]any, error)) (map[string]any, error) {
	key := prereviewKey(uid, requestID, content)
	d.mu.Lock()
	now := time.Now()
	for k, r := range d.runs {
		if !r.expires.IsZero() && now.After(r.expires) {
			delete(d.runs, k)
		}
	}
	if r := d.runs[key]; r != nil {
		d.mu.Unlock()
		select {
		case <-r.done:
			return r.out, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r := &prereviewRun{done: make(chan struct{}), err: errors.New("初审中断，积分已退回，请重试")}
	d.runs[key] = r
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if r.err != nil {
			delete(d.runs, key) // 失败不留，用户可以马上重试
		} else if strings.TrimSpace(requestID) == "" {
			r.expires = time.Now().Add(prereviewReplay)
		} else {
			r.expires = time.Now().Add(prereviewKeyedReplay)
		}
		d.mu.Unlock()
		close(r.done)
	}()
	ledgerKey := ""
	if strings.TrimSpace(requestID) != "" {
		ledgerKey = key // 服务重启后同一编号仍只扣一次
	}
	r.out, r.err = d.charge(ctx, uid, ledgerKey, check)
	return r.out, r.err
}

// charge 先冻结，做完才扣；中间任何一步失败都退回。
func (d *prereviewDesk) charge(ctx context.Context, uid, ledgerKey string, check func(context.Context) (map[string]any, error)) (map[string]any, error) {
	if d.members == nil {
		out, err := check(ctx)
		if err == nil {
			out["pointsDeducted"], out["remainingPoints"] = 0, 0
		}
		return out, err
	}
	res, err := d.reserve(uid, ledgerKey)
	if err != nil {
		return nil, &prereviewError{http.StatusPaymentRequired, err.Error()}
	}
	// 已经扣成功的退不了，这里只会退还没扣的。程序崩溃（panic）也会走到。
	defer func() {
		_, _, _ = d.members.RefundReservation(res.ID, "AI 初审没有完成，原路退回")
	}()
	out, err := check(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	settled, user, err := d.members.SettleReservationWithContext(ctx, res.ID, res.ReservedMicros)
	if err != nil {
		return nil, &prereviewError{http.StatusInternalServerError, "AI 初审积分结算失败，积分已退回，请重试"}
	}
	points := func(micros int64) float64 { return float64(micros) / float64(membership.MicrocreditScale) }
	out["pointsDeducted"] = points(settled.SettledMicros) // 首月免费时为 0
	out["remainingPoints"] = points(user.TotalAvailableMicros())
	return out, nil
}

func (d *prereviewDesk) reserve(uid, ledgerKey string) (*membership.BillingReservation, error) {
	for try := 1; ; try++ {
		key := fmt.Sprintf("ai_prereview_%s_%d", uid, time.Now().UnixNano())
		if ledgerKey != "" {
			key = fmt.Sprintf("ai_prereview_%s_%d", ledgerKey, try)
		}
		res, err := d.members.ReserveCredits(uid, prereviewScene, key, prereviewMicros(d.members))
		// 上次失败退回过的编号不能再扣，换下一个序号重新冻结。
		if err != nil || res.Status != membership.ReservationRefunded {
			return res, err
		}
	}
}

func writePrereviewErr(w http.ResponseWriter, err error) {
	var known *prereviewError
	if errors.As(err, &known) {
		writeErr(w, known.code, known.msg)
		return
	}
	writeErr(w, http.StatusServiceUnavailable, "初审中断，积分已退回，请重试")
}
