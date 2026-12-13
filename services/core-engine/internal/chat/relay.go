package chat

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 中转模式（服务器默认开启）：
// 服务器只负责把消息转发给在线成员，并在内存里为离线成员保留最多 RelayRetention 的未读消息；
// 聊天文字永不写入服务器磁盘。图片/语音等附件为了能让对方下载，会临时落盘，到期自动删除。
// 好友关系、群成员和资料卡属于账号关系数据，照常保存。
const (
	RelayRetention     = 72 * time.Hour
	relayMaxPerChannel = 2000
	relayJanitorEvery  = 10 * time.Minute
)

// RelayOnly 报告服务器是否只中转、不保存聊天内容。
func (s *Service) RelayOnly() bool { return s.relayOnly }

func relayPersistsOp(op string) bool {
	switch op {
	case "group", "profile":
		return true
	}
	return false
}

// initRelayMode 在启动时清除服务器上已有的聊天内容，并启动定期清理。
func (s *Service) initRelayMode() {
	s.mu.Lock()
	s.byChannel = make(map[string][]Message)
	s.msgIndex = make(map[string]msgLoc)
	s.clientMsgIndex = make(map[string]string)
	s.media = make(map[string]*MediaMeta)
	s.diceOverrides = make(map[string]*DiceOverride)
	// 序号跨重启保持递增：内存里不再保留旧消息，用时间作为下限。
	if floor := time.Now().UnixMilli() * 1000; s.nextSeq < floor {
		s.nextSeq = floor
	}
	s.mu.Unlock()

	_ = os.Remove(s.legacyFile)
	s.removeAllRelayMediaFiles()
	_ = s.compactSnapshot()

	go func() {
		t := time.NewTicker(relayJanitorEvery)
		defer t.Stop()
		for range t.C {
			s.pruneRelay(time.Now())
		}
	}()
}

func (s *Service) removeAllRelayMediaFiles() {
	entries, err := os.ReadDir(s.mediaDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "med_") {
			continue
		}
		_ = os.Remove(filepath.Join(s.mediaDir, e.Name()))
	}
}

// pruneRelay 删除超过保留时间的内存消息与临时附件。
func (s *Service) pruneRelay(now time.Time) {
	if !s.relayOnly {
		return
	}
	cutoff := now.Add(-RelayRetention)
	var expiredFiles []string

	s.mu.Lock()
	changed := false
	for ch, msgs := range s.byChannel {
		start := 0
		for start < len(msgs) && msgs[start].CreatedAt.Before(cutoff) {
			start++
		}
		if len(msgs)-start > relayMaxPerChannel {
			start = len(msgs) - relayMaxPerChannel
		}
		if start == 0 {
			continue
		}
		changed = true
		if start >= len(msgs) {
			delete(s.byChannel, ch)
			continue
		}
		kept := make([]Message, len(msgs)-start)
		copy(kept, msgs[start:])
		s.byChannel[ch] = kept
	}
	if changed {
		s.rebuildMessageIndexesLocked()
	}
	for id, meta := range s.media {
		if meta == nil || meta.CreatedAt.Before(cutoff) {
			delete(s.media, id)
			expiredFiles = append(expiredFiles, id)
		}
	}
	s.mu.Unlock()

	for _, id := range expiredFiles {
		if safe, err := ValidateSafeMediaFileID(id); err == nil {
			_ = os.Remove(filepath.Join(s.mediaDir, safe))
		}
	}
}

func (s *Service) rebuildMessageIndexesLocked() {
	s.msgIndex = make(map[string]msgLoc)
	s.clientMsgIndex = make(map[string]string)
	for ch, msgs := range s.byChannel {
		for i, m := range msgs {
			s.msgIndex[m.ID] = msgLoc{channelID: ch, idx: i}
			if m.ClientMsgID != "" && m.SenderID != "" {
				s.clientMsgIndex[idempKey(m.SenderID, ch, m.ClientMsgID)] = m.ID
			}
		}
	}
}
