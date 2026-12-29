package billingpolicy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openNotice(t *testing.T, dir string) *Notice {
	t.Helper()
	n, err := OpenNotice(dir)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNoticeAckPersistsUntilNextRaise(t *testing.T) {
	dir := t.TempDir()
	n := openNotice(t, dir)
	if !n.Allow("a", true) {
		t.Fatal("从没涨过价，不应拦")
	}
	if err := n.Raise(); err != nil {
		t.Fatal(err)
	}
	for range 3 { // 有确认按钮的客户端，重试多少次都不算确认
		if n.Allow("a", true) {
			t.Fatal("确认前必须拒绝")
		}
	}
	if err := n.Ack("a", 0); !errors.Is(err, ErrNoticeStale) {
		t.Fatal("拿着旧的一期不能确认", err)
	}
	if err := n.Ack("a", 1); err != nil {
		t.Fatal(err)
	}
	n = openNotice(t, dir)
	if !n.Allow("a", true) || n.Allow("b", true) {
		t.Fatal("重启后确认应保持，且只对本人有效")
	}
	if err := n.Raise(); err != nil || n.Allow("a", true) {
		t.Fatal("再次涨价要重新确认", err)
	}
}

// 旧客户端：第一次拒绝就是告知；同一批请求都拒绝，隔一会儿再点才放行。
func TestNoticeImplicitForOldClients(t *testing.T) {
	n := openNotice(t, t.TempDir())
	now := time.Now()
	n.now = func() time.Time { return now }
	_ = n.Raise()
	for range 5 {
		if n.Allow("old", false) {
			t.Fatal("同一批必须全部拒绝")
		}
		now = now.Add(3 * time.Second) // 间隔不够，重新计时
	}
	now = now.Add(implicitGap)
	if !n.Allow("old", false) || !n.Allow("old", true) {
		t.Fatal("用户隔一会儿再点应放行，并记为已知道")
	}
}

func TestNoticeNewAccountsAndRestartWithEnv(t *testing.T) {
	dir := t.TempDir()
	n := openNotice(t, dir)
	if err := n.Observe(true); err != nil { // 升级前就在收费：不打扰
		t.Fatal(err)
	}
	if e, _ := n.Status("a"); e != 0 {
		t.Fatalf("epoch %d", e)
	}
	_ = n.Observe(false)
	n = openNotice(t, dir)
	if err := n.Observe(true); err != nil { // 改环境变量后重启
		t.Fatal(err)
	}
	if n.Allow("a", true) {
		t.Fatal("改环境变量打开收费也要确认")
	}
	n.SetAccountCreated(func(uid string) time.Time {
		if uid == "new" {
			return time.Now().Add(time.Second)
		}
		return time.Time{}
	})
	if !n.Allow("new", true) || n.Allow("a", true) {
		t.Fatal("只有涨价后注册的账号不用确认")
	}
}

func TestNoticeDamagedFileAsksAgain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, NoticeFileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if openNotice(t, dir).Allow("a", true) {
		t.Fatal("读不出确认记录时应重新确认")
	}
}

func TestSwitchOnStartsNewNotice(t *testing.T) {
	dir := t.TempDir()
	s, _ := open(t, dir, false)
	n := openNotice(t, dir)
	if err := s.BindNotice(n); err != nil {
		t.Fatal(err)
	}
	for i, on := range []bool{true, true, false, true} {
		if _, _, err := s.Set(on, int64(i), "root"); err != nil {
			t.Fatal(err)
		}
	}
	if e, _ := n.Status("a"); e != 2 {
		t.Fatalf("两次从关到开应是两期，得到 %d", e)
	}
}
