package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRelayOnlyServerNeverWritesMessageText(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{DataDir: dir, Mode: "server", RelayOnly: true}
	svc, err := NewServiceWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	actor := Actor{UserID: "usr_a", Username: "a", DisplayName: "A"}
	const secret = "绝不落盘的聊天内容-7f3a"
	msg, err := svc.SendRich(actor, SendInput{ChannelID: "group:all", Text: secret, ClientMsgID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	// 在线/离线成员仍能从内存拿到消息
	hist, err := svc.QueryHistoryAuthorized(actor, "group:all", 0, 50, "")
	if err != nil || len(hist) == 0 || hist[len(hist)-1].ID != msg.ID {
		t.Fatalf("relay history missing: %v %d", err, len(hist))
	}
	_ = svc.compactSnapshot()
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		raw, _ := os.ReadFile(p)
		if strings.Contains(string(raw), secret) {
			t.Fatalf("message text written to disk: %s", p)
		}
		return nil
	})

	// 重启后服务器上不再有任何旧消息，序号仍然递增
	re, err := NewServiceWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	hist2, _ := re.QueryHistoryAuthorized(actor, "group:all", 0, 50, "")
	if len(hist2) != 0 {
		t.Fatalf("relay server kept %d messages across restart", len(hist2))
	}
	m2, err := re.SendRich(actor, SendInput{ChannelID: "group:all", Text: "next", ClientMsgID: "c2"})
	if err != nil || m2.SeqID <= msg.SeqID {
		t.Fatalf("seq not monotonic: %v %d <= %d", err, m2.SeqID, msg.SeqID)
	}

	// 超过保留时间的消息从内存清除
	re.pruneRelay(time.Now().Add(RelayRetention + time.Minute))
	hist3, _ := re.QueryHistoryAuthorized(actor, "group:all", 0, 50, "")
	if len(hist3) != 0 {
		t.Fatalf("expired relay messages kept: %d", len(hist3))
	}
}
