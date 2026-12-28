package soundmock

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"slices"
	"sync"

	"huahua-toolbox/core-engine/internal/soundgw"
)

// Entry 是一笔冻结和它的结局。
type Entry struct {
	Order    string `json:"order"`
	User     string `json:"user"`
	Reserved int64  `json:"reserved"`
	Charged  int64  `json:"charged"`
	State    string `json:"state"` // active / settled / refunded
}

type book struct {
	Balances map[string]int64  `json:"balances"`
	Entries  map[string]*Entry `json:"entries"`
}

// Ledger 是存在一个 JSON 文件里的假积分账本，每笔都落盘，杀进程后还能对账。
type Ledger struct {
	mu    sync.Mutex
	path  string
	start int64 // 新账号的余额
	ppm   int64 // 会员折扣，百万分比
	data  book
}

func OpenLedger(path string, start, discountPpm int64) (*Ledger, error) {
	l := &Ledger{path: path, start: start, ppm: discountPpm, data: book{Balances: map[string]int64{}, Entries: map[string]*Entry{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &l.data)
	}
	return l, err
}

func (l *Ledger) save() error {
	b, err := json.Marshal(l.data)
	if err == nil {
		if err = os.WriteFile(l.path+".tmp", b, 0o600); err == nil {
			err = os.Rename(l.path+".tmp", l.path)
		}
	}
	return err
}

func (l *Ledger) balance(user string) int64 {
	if v, ok := l.data.Balances[user]; ok {
		return v
	}
	return l.start
}
func (l *Ledger) Balance(user string) int64 { l.mu.Lock(); defer l.mu.Unlock(); return l.balance(user) }
func (l *Ledger) SetBalance(user string, micros int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.data.Balances[user] = micros
	return l.save()
}
func (l *Ledger) DiscountPpm() int64 { l.mu.Lock(); defer l.mu.Unlock(); return l.ppm }
func (l *Ledger) SetDiscount(ppm int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ppm = ppm
}
func (l *Ledger) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Entry{}
	for _, e := range l.data.Entries {
		out = append(out, *e)
	}
	return out
}

// Payable 是打完折扣实际要冻结的数。
func (l *Ledger) Payable(total int64) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return ratio(total, l.ppm, 1_000_000)
}

// ratio = ceil(a × b / c)，中间结果不会溢出。
func ratio(a, b, c int64) int64 {
	x := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	x.Add(x, big.NewInt(c-1))
	return x.Div(x, big.NewInt(c)).Int64()
}

func (l *Ledger) Reserve(_ context.Context, o soundgw.Order) (string, int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := "res_" + o.ID
	if e := l.data.Entries[id]; e != nil {
		return id, e.Reserved, nil
	}
	need := ratio(o.TotalMicros, l.ppm, 1_000_000)
	if l.balance(o.UserID) < need {
		return "", 0, soundgw.ErrInsufficient
	}
	l.data.Balances[o.UserID] = l.balance(o.UserID) - need
	l.data.Entries[id] = &Entry{Order: o.ID, User: o.UserID, Reserved: need, State: "active"}
	return id, need, l.save()
}

func (l *Ledger) Settle(_ context.Context, o soundgw.Order, id string, _ int64, delivered []string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.data.Entries[id]
	if e == nil || e.State == "refunded" {
		return 0, errors.New("没有这笔冻结")
	}
	if e.State == "settled" {
		return e.Charged, nil
	}
	var part int64
	for _, line := range o.Lines {
		if slices.Contains(delivered, line.ID) {
			part += line.Micros
		}
	}
	if o.TotalMicros > 0 {
		e.Charged = min(e.Reserved, ratio(e.Reserved, part, o.TotalMicros))
	}
	e.State = "settled"
	l.data.Balances[e.User] += e.Reserved - e.Charged
	return e.Charged, l.save()
}

func (l *Ledger) Refund(_ context.Context, id, _ string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.data.Entries[id]
	if e == nil || e.State == "settled" {
		return errors.New("没有这笔冻结")
	}
	if e.State == "refunded" {
		return nil
	}
	e.State = "refunded"
	l.data.Balances[e.User] += e.Reserved
	return l.save()
}
