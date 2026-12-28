package soundgw

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// scripted 按剧本回应的供应商，只在测试里存在。
type scripted struct {
	generate, separate error
	silent             []Kind
}

func (p *scripted) Generate(_ context.Context, in GenerateInput) (Audio, error) {
	return Audio{Kind: Full, Data: wavFixture(in.DurationUs), DurationUs: in.DurationUs}, p.generate
}
func (p *scripted) Separate(_ context.Context, in SeparateInput) (out []Audio, _ error) {
	if p.separate != nil {
		return nil, p.separate
	}
	for i, k := range in.Kinds {
		b := wavFixture(in.DurationUs)
		b[44] = byte(i) // 各条不能完全相同
		if slices.Contains(p.silent, k) {
			clear(b[44:])
		}
		out = append(out, Audio{Kind: k, Data: b, DurationUs: in.DurationUs})
	}
	return out, nil
}

func lineOf(q obj, id string) int64 {
	for _, l := range q["lines"].([]any) {
		if l := l.(obj); l["id"] == id {
			return num(l["micros"])
		}
	}
	return 0
}

// 接上真的任务库和真的会员账本：各种结局的实扣、退回和余额都按约定第 5 条。
func TestRealPipelineSettles(t *testing.T) {
	r := newRig(t)
	p := &scripted{}
	r.opt.OpenJobs = func(d PipelineDeps) (Jobs, error) {
		if len(d.Key) != 32 {
			t.Fatal("密钥长度不对")
		}
		return NewJobs(Options{Dir: d.Dir, Key: d.Key, Ledger: d.Ledger, Provider: p, Cost: d.Cost, Drain: time.Second, retry: time.Millisecond})
	}
	r.s.Close()
	r.open()
	r.live()
	r.grant("alice", 1000)
	two, us := []Kind{FX, Music}, int64(9_960_000)
	for i, tc := range []struct {
		name               string
		action             Action
		kinds              []Kind
		generate, separate error
		status             Status
		share              func(q obj) int64
		review             bool
		silent             []Kind
	}{
		{"全部成功", Design, two, nil, nil, Ready, func(q obj) int64 { return num(q["payableMicros"]) }, false, nil},
		{"没拆开", Design, two, nil, ErrRejected, Partial, func(q obj) int64 { return num(q["lines"].([]any)[0].(obj)["micros"]) }, false, nil},
		{"拆分不确定", Design, two, nil, ErrUncertain, Partial, func(q obj) int64 { return num(q["lines"].([]any)[0].(obj)["micros"]) }, true, nil},
		{"生成不确定", Design, two, ErrUncertain, nil, Failed, func(obj) int64 { return 0 }, true, nil},
		{"只选一类", Design, two[:1], nil, errors.New("不该拆"), Ready, func(q obj) int64 { return num(q["payableMicros"]) }, false, nil},
		{"拆分声音", Split, two, nil, nil, Ready, func(q obj) int64 { return num(q["payableMicros"]) }, false, nil},
		{"设计一类静音", Design, two, nil, nil, Ready, func(q obj) int64 { return num(q["payableMicros"]) - lineOf(q, "music") }, false, []Kind{Music}},
		{"拆分三类一类静音", Split, []Kind{FX, Music, Voice}, nil, nil, Ready, func(q obj) int64 { return num(q["payableMicros"]) - lineOf(q, "music") }, false, []Kind{Music}},
		{"拆分全静音", Split, two, nil, nil, Failed, func(obj) int64 { return 0 }, true, two},
		{"拆分声音被拒", Split, two, nil, ErrRejected, Failed, func(obj) int64 { return 0 }, false, nil},
	} {
		p.generate, p.separate, p.silent = tc.generate, tc.separate, tc.silent
		before := r.balance("alice")
		q := r.quote("alice", tc.action, tc.kinds, us)
		id := r.submit("alice", q["quoteId"].(string), string(rune('a'+i)), mediaFor(tc.action, us), 200)["jobId"].(string)
		var j obj
		for range 500 {
			if j = r.call("alice", "GET", UserPrefix+"jobs/"+id, nil, 200); finished(Status(j["status"].(string))) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		want := tc.share(q)
		if j["status"] != string(tc.status) || num(j["chargedMicros"]) != want || r.balance("alice") != before-want {
			t.Fatalf("%s: %v，应为 %s 扣 %d，余额差 %d", tc.name, j, tc.status, want, before-r.balance("alice"))
		}
		if tc.status != Failed {
			n := len(j["tracks"].([]any))
			if tc.status == Ready && n != int(num(q["tracks"]))-len(tc.silent) || tc.status == Partial && n != 1 {
				t.Fatalf("%s: 交付 %d 条", tc.name, n)
			}
			if empty, _ := j["empty"].([]any); len(empty) != len(tc.silent) {
				t.Fatalf("%s: empty 是 %v", tc.name, empty)
			}
		}
		row := r.call("root", "GET", AdminPrefix+"orders?limit=1", nil, 200)["items"].([]any)[0].(obj)
		if row["jobId"] != id || row["needsReview"] != tc.review || tc.status == Ready && num(row["costYuanE6"]) == 0 {
			t.Fatalf("%s 后台订单: %v", tc.name, row)
		}
		t.Logf("| %s | %s | %d | %d | %d | %v |", tc.name, tc.status, num(j["reservedMicros"]), want, num(j["reservedMicros"])-want, tc.review)
		if v := leaked(r.do("alice", "GET", UserPrefix+"jobs/"+id, "", nil).Body.String()); v != "" {
			t.Fatalf("%s 用户看到了 %q", tc.name, v)
		}
	}
}
