package billingpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Notice 记录「涨价以后，哪些用户已经知道」（HC-28 收尾）。
//
// 打开积分收费或上调画布价格时进入新的一期（epoch）。没有带报价上限的扣费请求（助手、短剧流水线、排队中的任务、
// 旧客户端）在本人确认这一期之前一律不冻结、不生成，避免用户看着「免扣」却被扣钱。
type Notice struct {
	mu        sync.Mutex
	file      string
	data      noticeData
	refused   map[string]time.Time
	createdAt func(uid string) time.Time
	now       func() time.Time
}

type noticeData struct {
	Epoch    int64            `json:"epoch"`
	RaisedAt time.Time        `json:"raisedAt"`
	Enabled  *bool            `json:"enabled"` // 上次运行时是否收费，用来发现「改环境变量后重启」的打开
	Acks     map[string]int64 `json:"acks"`
}

const (
	NoticeFileName = "price_notice.json"
	// implicitGap：旧客户端没有确认按钮，第一次拒绝本身就是告知；同一批请求都要拒绝，所以隔一小段时间才算「用户再点了一次」。
	implicitGap = 10 * time.Second
)

var ErrNoticeStale = errors.New("价格又有更新，请重新查看后再确认")

func OpenNotice(dataDir string) (*Notice, error) {
	n := &Notice{file: filepath.Join(dataDir, NoticeFileName), refused: map[string]time.Time{}, now: time.Now}
	raw, err := os.ReadFile(n.file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read price notice: %w", err)
	}
	if err == nil && (json.Unmarshal(raw, &n.data) != nil || n.data.Epoch < 0) {
		// 读不出来：当作刚涨过价，让每个人再确认一次，不会少告知。期号取时间，保证比以前的都大。
		log.Printf("价格确认记录 %s 已损坏，将请用户重新确认", NoticeFileName)
		n.data = noticeData{Epoch: n.now().Unix(), RaisedAt: n.now().UTC()}
	}
	if n.data.Acks == nil {
		n.data.Acks = map[string]int64{}
	}
	return n, nil
}

// SetAccountCreated 提供账号创建时间：涨价以后才注册的账号看到的一直是新价格，不需要确认。
func (n *Notice) SetAccountCreated(fn func(uid string) time.Time) {
	n.mu.Lock()
	n.createdAt = fn
	n.mu.Unlock()
}

// Observe 在启动时记录当前是否收费；上次运行不收费、这次收费，算一次涨价。
func (n *Notice) Observe(enabled bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.data.Enabled != nil && *n.data.Enabled == enabled {
		return nil
	}
	if enabled && n.data.Enabled != nil {
		return n.raiseLocked(&enabled)
	}
	next := n.data
	next.Enabled = &enabled
	return n.commitLocked(next)
}

// Raise 进入新的一期，以前的确认作废。
func (n *Notice) Raise() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.raiseLocked(n.data.Enabled)
}

func (n *Notice) raiseLocked(enabled *bool) error {
	return n.commitLocked(noticeData{Epoch: n.data.Epoch + 1, RaisedAt: n.now().UTC(), Enabled: enabled, Acks: map[string]int64{}})
}

func (n *Notice) commitLocked(next noticeData) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = writeFile(n.file, raw); err != nil {
		return err
	}
	if next.Epoch != n.data.Epoch {
		n.refused = map[string]time.Time{}
	}
	n.data = next
	return nil
}

func (n *Notice) ackedLocked(uid string) bool {
	if n.data.Epoch == 0 || n.data.Acks[uid] == n.data.Epoch {
		return true
	}
	if n.createdAt == nil {
		return false
	}
	at := n.createdAt(uid)
	return !at.IsZero() && at.After(n.data.RaisedAt)
}

// Status 返回当前这一期，以及该用户是否已经知道。
func (n *Notice) Status(uid string) (epoch int64, acked bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.data.Epoch, n.ackedLocked(uid)
}

// Ack 记录用户点了确认。epoch 是用户看到的那一期。
func (n *Notice) Ack(uid string, epoch int64) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if epoch != n.data.Epoch {
		return ErrNoticeStale
	}
	return n.ackLocked(uid)
}

func (n *Notice) ackLocked(uid string) error {
	if n.ackedLocked(uid) {
		return nil
	}
	n.data.Acks[uid] = n.data.Epoch
	raw, err := json.Marshal(n.data)
	if err == nil {
		err = writeFile(n.file, raw)
	}
	if err != nil {
		delete(n.data.Acks, uid)
	}
	return err
}

// Allow 判断没有报价上限的扣费请求能不能继续。explicit 表示客户端有确认按钮，必须等用户点。
func (n *Notice) Allow(uid string, explicit bool) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ackedLocked(uid) {
		return true
	}
	if explicit {
		return false
	}
	last, told := n.refused[uid]
	if told && n.now().Sub(last) >= implicitGap {
		delete(n.refused, uid)
		if err := n.ackLocked(uid); err == nil {
			return true
		}
	}
	n.refused[uid] = n.now()
	return false
}
