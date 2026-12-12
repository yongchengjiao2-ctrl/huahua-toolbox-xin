package webmaster

import (
	"strings"
	"time"
)

// ClientVersionSeen 记录某个账号最近一次上报的桌面客户端版本（来自客户端检查更新请求）。
type ClientVersionSeen struct {
	UserID    string    `json:"userId"`
	Username  string    `json:"username,omitempty"`
	Version   string    `json:"version"`
	MachineID string    `json:"machineId,omitempty"`
	IP        string    `json:"ip,omitempty"`
	SeenAt    time.Time `json:"seenAt"`
}

// RecordClientVersion 记录账号当前使用的客户端版本。版本变化立即落盘，否则最多每 10 分钟落盘一次。
func (s *Service) RecordClientVersion(userID, username, version, machineID, ip string) {
	userID = strings.TrimSpace(userID)
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if s == nil || userID == "" || version == "" || len(version) > 40 {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.ClientVersions == nil {
		s.state.ClientVersions = map[string]*ClientVersionSeen{}
	}
	prev := s.state.ClientVersions[userID]
	rec := &ClientVersionSeen{
		UserID:    userID,
		Username:  strings.TrimSpace(username),
		Version:   version,
		MachineID: strings.TrimSpace(machineID),
		IP:        strings.TrimSpace(ip),
		SeenAt:    now,
	}
	if prev != nil && rec.MachineID == "" {
		rec.MachineID = prev.MachineID
	}
	s.state.ClientVersions[userID] = rec
	if prev == nil || prev.Version != rec.Version || now.Sub(prev.SeenAt) > 10*time.Minute {
		_ = s.saveLocked()
	}
}

// ClientVersions 返回全部账号最近一次上报的客户端版本（按 userID 索引）。
func (s *Service) ClientVersions() map[string]ClientVersionSeen {
	out := map[string]ClientVersionSeen{}
	if s == nil {
		return out
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k, v := range s.state.ClientVersions {
		if v != nil {
			out[k] = *v
		}
	}
	return out
}
