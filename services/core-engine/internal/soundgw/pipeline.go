package soundgw

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"
)

const (
	codeInsufficient = "insufficient"
	codeRequote      = "price_changed"
	codeBilling      = "billing"
	codeRejected     = "rejected"
	codeUncertain    = "no_result"
	codeInternal     = "internal"
	codeSplitFailed  = "split_failed"
)

var messages = map[string]string{
	codeInsufficient: "积分不足",
	codeRequote:      "价格有变化，请重新确认",
	codeBilling:      "积分暂时无法冻结，请稍后再试",
	codeRejected:     "这次没能生成，积分已全部退回",
	codeUncertain:    "没有收到完整的结果，积分已全部退回",
	codeInternal:     "服务器没能保存声音，积分已全部退回",
	codeSplitFailed:  "完整音轨已生成，没能拆成分轨，只扣基础价",
}

func failure(code string) *JobError { return &JobError{Code: code, Message: messages[code]} }

// recover 处理上次没做完的任务。正在调用供应商的一律按不确定处理，绝不重发。
func (j *jobs) recover() error {
	rows, err := j.store.many("phase IN ('generating','splitting') ORDER BY seq")
	if err != nil {
		return err
	}
	for _, r := range rows {
		from := r.Phase
		j.uncertain(r)
		r.Prompt, r.Media = "", false // 文件由下面的清理删掉
		if err = j.store.save(r, from); err != nil {
			return err
		}
	}
	if err = j.store.sweep(0); err != nil {
		return err
	}
	if rows, err = j.store.many("phase IN ('reserve','settle','refund')"); err != nil {
		return err
	}
	for _, r := range rows {
		id := r.ID
		if r.Phase == pReserve {
			j.spawn(func() { j.reserveLater(id) })
		} else {
			j.spawn(func() { j.close(id) })
		}
	}
	return nil
}

// reserve 冻结积分。返回错误表示结果不明，要再试；明确的结果都写进 r。
func (j *jobs) reserve(ctx context.Context, r *record) error {
	j.opt.hook("reserve:before")
	id, micros, err := j.opt.Ledger.Reserve(ctx, r.Order)
	j.opt.hook("reserve:after")
	r.Reservation, r.ReservedMicros = id, micros
	switch {
	case err == nil:
		r.Phase, r.StartedMs = pFrozen, j.nowMs()
		return j.commit(r, pReserve)
	case errors.Is(err, ErrInsufficient):
		return j.deny(r, codeInsufficient)
	case errors.Is(err, ErrRequote):
		return j.deny(r, codeRequote)
	}
	return err // 不管有没有带回冻结号，都再问一次：同一订单幂等
}

func (j *jobs) deny(r *record, code string) error {
	id := r.Reservation
	r.Outcome, r.Fail, r.Phase = Failed, failure(code), pRefund
	if id == "" {
		r.Phase, r.ReservedMicros, r.FinishedMs = pDone, 0, j.nowMs()
	}
	if err := j.commit(r, pReserve); err != nil {
		return err
	}
	if id != "" {
		j.spawn(func() { j.close(r.ID) })
	}
	return nil
}

// reserveLater 在后台接着冻结。同一订单幂等，重复调用不会多冻结。
func (j *jobs) reserveLater(id string) {
	r, err := j.store.one("id=?", id)
	if err != nil {
		return
	}
	unlock := j.lockRequest(r.Order.UserID, r.RequestID)
	defer unlock()
	for try := 1; ; try++ {
		if r, err = j.store.one("id=?", id); err == nil {
			if r.Phase != pReserve {
				return
			}
			if err = j.reserve(j.ctx, r); err == nil {
				j.pump()
				return
			}
			if try >= 8 && r.Phase == pReserve {
				// 一直得不到明确答复：不生成，交给后台核对，免得用户的积分悬着没人知道。
				r.Review = true
				if err = j.deny(r, codeBilling); err == nil {
					log.Printf("声音设计：任务 %s 冻结积分一直失败，需要核对", id)
					return
				}
			}
		}
		if !j.pause(try) {
			return
		}
	}
}

// pause 按 1、2、4……60 秒等待。返回 false 表示正在关闭。
func (j *jobs) pause(try int) bool {
	d := min(j.opt.retry<<min(try-1, 6), time.Minute)
	select {
	case <-j.stop:
		return false
	case <-time.After(d):
		return true
	}
}

// commit 落库，并删掉不再需要的提示词和画面。磁盘暂时写不进时一直重试，
// 因为内存里的结果是唯一的；关闭时放弃，下次启动按落库的阶段恢复。
func (j *jobs) commit(r *record, from string) error {
	drop := r.Media && r.Phase != pReserve && r.Phase != pFrozen && r.Phase != pGenerating && !(r.Action == Split && r.Phase == pSplitting)
	if drop {
		r.Prompt, r.Media = "", false
	}
	for try := 1; ; try++ {
		err := j.store.save(r, from)
		if err == nil {
			break
		}
		if errors.Is(err, errStale) || !j.pause(try) {
			return err
		}
		log.Printf("声音设计：任务 %s 暂时存不进去，继续重试", r.ID)
	}
	if drop && j.store.removeFile(r.ID, mediaName) != nil {
		log.Printf("声音设计：任务 %s 的上传内容暂时删不掉，稍后再清理", r.ID)
	}
	return nil
}

// pump 把排队的任务按先后放进空闲的名额。
func (j *jobs) pump() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || len(j.running) >= maxRunning {
		return
	}
	rows, err := j.store.refs("phase IN ('frozen','generated') ORDER BY seq")
	if err != nil {
		log.Print("声音设计：读取排队的任务失败")
		return
	}
	for _, r := range rows {
		if len(j.running) >= maxRunning {
			return
		}
		if _, busy := j.running[r.id]; busy || j.perUser[r.user] >= maxPerUser {
			continue
		}
		j.running[r.id] = r.user
		j.perUser[r.user]++
		j.wg.Add(1)
		go func() {
			defer j.wg.Done()
			if err := j.run(r.id); err != nil {
				log.Printf("声音设计：任务 %s 中断，稍后再试", r.id)
				j.pause(3)
			}
			j.mu.Lock()
			delete(j.running, r.id)
			if j.perUser[r.user]--; j.perUser[r.user] == 0 {
				delete(j.perUser, r.user)
			}
			j.mu.Unlock()
			j.pump()
		}()
	}
}

func (j *jobs) run(id string) error {
	r, err := j.store.one("id=?", id)
	if err != nil {
		return err
	}
	if r.Phase == pFrozen && r.Action == Design {
		if err = j.generate(r); err != nil {
			return err
		}
	}
	if r.Phase == pFrozen || r.Phase == pGenerated {
		if err = j.separate(r); err != nil {
			return err
		}
	}
	if r.Phase == pSettle || r.Phase == pRefund {
		// 结算不占供应商名额。
		j.spawn(func() { j.close(id) })
	}
	return nil
}

func (j *jobs) callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(j.ctx, callTimeout)
}

func (j *jobs) generate(r *record) error {
	media, err := j.store.readFile(r.ID, mediaName)
	if err != nil {
		return j.fail(r, codeInternal, pFrozen)
	}
	cost := j.opt.Cost().GenerateE6 * r.DurationUs / 60_000_000
	r.Phase, r.StartedMs, r.ExpectedMs = pGenerating, j.nowMs(), j.expected("generate", j.opt.ExpectGenerate)
	r.CostE6 += cost // 先记上；明确拒绝再减掉
	if err = j.commit(r, pFrozen); err != nil {
		return err
	}
	j.opt.hook("generate:before")
	ctx, cancel := j.callCtx()
	a, err := j.opt.Provider.Generate(ctx, GenerateInput{RequestID: r.ID, Prompt: r.Prompt, Kinds: r.Kinds, Video: media, DurationUs: r.DurationUs})
	cancel()
	j.opt.hook("generate:after")
	if errors.Is(err, ErrRejected) {
		r.CostE6 -= cost
		return j.fail(r, codeRejected, pGenerating)
	}
	if p, bad := parseWAV(a.Data); err != nil || bad != nil || p.silent() {
		j.uncertain(r)
		return j.commit(r, pGenerating)
	}
	j.store.addTiming("generate", j.nowMs()-r.StartedMs)
	a.Kind = Full
	if len(r.Kinds) == 1 {
		a.Kind = r.Kinds[0]
	}
	if err = j.keep(r, []Audio{a}); err != nil {
		return j.fail(r, codeInternal, pGenerating)
	}
	j.opt.hook("generate:saved")
	if len(r.Kinds) == 1 {
		r.Phase, r.Outcome = pSettle, Ready
	} else {
		r.Phase, r.StartedMs, r.ExpectedMs = pGenerated, j.nowMs(), j.expected("split", j.opt.ExpectSplit)
	}
	if err = j.commit(r, pGenerating); err == nil {
		j.opt.hook("generate:committed")
	}
	return err
}

func (j *jobs) separate(r *record) error {
	from, name := r.Phase, mediaName
	if r.Action == Design {
		name = string(Full)
	}
	wav, err := j.store.readFile(r.ID, name)
	if err != nil {
		return j.splitFailed(r, codeInternal, from)
	}
	cost := j.opt.Cost().SplitE6 * r.DurationUs * int64(len(r.Kinds)) / 60_000_000
	for {
		r.Phase, r.StartedMs, r.ExpectedMs = pSplitting, j.nowMs(), j.expected("split", j.opt.ExpectSplit)
		r.SplitTries++
		r.CostE6 += cost
		if err = j.commit(r, from); err != nil {
			return err
		}
		from = pSplitting
		j.opt.hook(fmt.Sprintf("split%d:before", r.SplitTries))
		ctx, cancel := j.callCtx()
		tracks, err := j.opt.Provider.Separate(ctx, SeparateInput{RequestID: fmt.Sprintf("%s-%d", r.ID, r.SplitTries), Kinds: r.Kinds, WAV: wav, DurationUs: r.DurationUs})
		cancel()
		j.opt.hook(fmt.Sprintf("split%d:after", r.SplitTries))
		if errors.Is(err, ErrRejected) {
			r.CostE6 -= cost
			if r.SplitTries < 2 {
				continue // 明确拒绝没有产生费用，再试一次
			}
			return j.splitFailed(r, codeRejected, from)
		}
		var heard []Audio
		var empty []Kind
		if err == nil {
			heard, empty, err = hear(tracks, r.Kinds)
		}
		if err != nil {
			j.uncertain(r)
			return j.commit(r, from)
		}
		j.store.addTiming("split", j.nowMs()-r.StartedMs)
		if err = j.keep(r, heard); err != nil {
			return j.splitFailed(r, codeInternal, from)
		}
		r.Empty = empty
		j.opt.hook("split:saved")
		r.Phase, r.Outcome = pSettle, Ready
		if err = j.commit(r, from); err == nil {
			j.opt.hook("split:committed")
		}
		return err
	}
}

// hear 核对条数和顺序，把全静音的分出来：那几条不交付、不收费。全部静音当作没有结果。
func hear(tracks []Audio, kinds []Kind) (heard []Audio, empty []Kind, err error) {
	if len(tracks) != len(kinds) {
		return nil, nil, ErrUncertain
	}
	for i, t := range tracks {
		p, err := parseWAV(t.Data)
		if err != nil || t.Kind != kinds[i] {
			return nil, nil, ErrUncertain
		}
		if p.silent() {
			empty = append(empty, t.Kind)
		} else {
			heard = append(heard, t)
		}
	}
	if len(heard) == 0 {
		return nil, nil, ErrUncertain
	}
	return heard, empty, nil
}

// keep 把声音落盘并记到任务里。失败时不留下只写了一半的记录。
func (j *jobs) keep(r *record, list []Audio) error {
	var added []JobTrack
	for _, a := range list {
		if err := j.store.writeFile(r.ID, string(a.Kind), a.Data); err != nil {
			for _, t := range list {
				_ = j.store.removeFile(r.ID, string(t.Kind))
			}
			return err
		}
		added = append(added, JobTrack{Kind: a.Kind, DurationUs: a.DurationUs, Bytes: int64(len(a.Data)), SHA256: mediaDigest(a.Data)})
	}
	r.Tracks = append(r.Tracks, added...)
	return nil
}

// uncertain 只改内存：结果不确定，标待核对。有完整音轨就按拆分失败交付。
func (j *jobs) uncertain(r *record) {
	r.Review = true
	log.Printf("声音设计：任务 %s 的供应商结果不确定，需要和账单核对", r.ID)
	j.end(r, codeUncertain)
}

func (j *jobs) end(r *record, code string) {
	if r.Action == Design && len(r.Tracks) > 0 {
		r.Phase, r.Outcome, r.Fail = pSettle, Partial, failure(codeSplitFailed)
		return
	}
	r.Phase, r.Outcome, r.Fail = pRefund, Failed, failure(code)
}

func (j *jobs) fail(r *record, code, from string) error {
	r.Phase, r.Outcome, r.Fail = pRefund, Failed, failure(code)
	r.Tracks = nil
	return j.commit(r, from)
}
func (j *jobs) splitFailed(r *record, code, from string) error {
	j.end(r, code)
	return j.commit(r, from)
}

// close 结算或退款，一直重试到成功。两个方法对同一订单幂等，重启后可以再调一次。
func (j *jobs) close(id string) {
	for try := 1; ; try++ {
		if done := j.closeOnce(id); done {
			return
		}
		if try == 5 {
			log.Printf("声音设计：任务 %s 结算或退款多次失败，继续重试", id)
		}
		if !j.pause(try) {
			return
		}
	}
}

func (j *jobs) closeOnce(id string) bool {
	r, err := j.store.one("id=?", id)
	if err != nil {
		return false
	}
	from := r.Phase
	ctx, cancel := context.WithTimeout(j.ctx, time.Minute)
	defer cancel()
	j.opt.hook(from + ":before")
	switch from {
	case pSettle:
		o, delivered := bill(r)
		charged, err := j.opt.Ledger.Settle(ctx, o, r.Reservation, r.ReservedMicros, delivered)
		if err != nil {
			return false
		}
		if charged > r.ReservedMicros {
			r.Review = true
			log.Printf("声音设计：任务 %s 实扣超过冻结，需要核对", id)
		}
		r.ChargedMicros = charged
	case pRefund:
		// 免费订单没有冻结记录，不需要退。
		if r.Reservation != "" {
			if err := j.opt.Ledger.Refund(ctx, r.Reservation, "sound_"+r.Fail.Code); err != nil {
				return false
			}
		}
	default:
		return true
	}
	j.opt.hook(from + ":after")
	r.Phase, r.FinishedMs, r.ExpectedMs = pDone, j.nowMs(), 0
	return j.store.save(r, from) == nil
}

// bill 给出这次要收费的明细：没拆成只收基础价，全静音的类不收。
func bill(r *record) (Order, []string) {
	o := r.Order
	var delivered []string
	if r.Action == Split && len(r.Empty) > 0 {
		// 拆分声音只有一行总价，按条数分成「有声音」和「静音」两行，合计不变。
		n := int64(len(r.Kinds))
		part := ceilRatio(o.TotalMicros, n-int64(len(r.Empty)), n)
		o.Lines = []Line{{ID: lineSplit, Micros: part}, {ID: "empty", Micros: o.TotalMicros - part}}
		return o, []string{lineSplit}
	}
	for _, l := range r.Lines {
		if l.ID == lineBase || r.Outcome == Ready && !slices.Contains(r.Empty, Kind(l.ID)) {
			delivered = append(delivered, l.ID)
		}
	}
	return o, delivered
}

func (j *jobs) expected(stage string, def time.Duration) int64 {
	if ms := j.store.timing(stage); ms > 0 {
		return ms
	}
	return def.Milliseconds()
}

// housekeep 每 10 分钟删掉过了 24 小时的声音和没人要的文件。
func (j *jobs) housekeep() {
	for {
		j.expire()
		select {
		case <-j.stop:
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

func (j *jobs) expire() {
	rows, err := j.store.many("audio=1 AND finished<=?", j.nowMs()-keepAudioMs)
	if err != nil {
		log.Print("声音设计：检查过期声音失败")
		return
	}
	for _, r := range rows {
		_ = j.dropAudio(r)
	}
	// 只清一小时以前的，避开正在写入的文件。
	if j.store.sweep(time.Hour) != nil {
		log.Print("声音设计：清理多余文件失败，稍后再试")
	}
}

// OpenPipeline 接好内置暂存、供应商和任务库，给 ServiceOptions.OpenJobs 用。
func OpenPipeline(d PipelineDeps) (Jobs, error) {
	stage := NewStage(d.Provider)
	j, err := NewJobs(Options{Dir: d.Dir, Key: d.Key, Provider: NewProvider(d.Provider, stage), Ledger: d.Ledger, Cost: d.Cost})
	if err != nil {
		stage.Close()
		return nil, err
	}
	return &pipeline{j, stage}, nil
}

type pipeline struct {
	Jobs
	stage *Stage
}

// Close 先停任务，再停暂存，最后用完的画面才来得及删。
func (p *pipeline) Close() error { return errors.Join(p.Jobs.Close(), p.stage.Close()) }
