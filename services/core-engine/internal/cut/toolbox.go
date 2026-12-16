package cut

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 从花花工具箱同步账号：花花剪辑自己不提供登录界面。
//
// 工具箱打开花花剪辑时，把当前登录信息写到花花剪辑数据目录下的 toolbox-session.json，
// 再启动（或唤起已打开的）HuahuaCut.exe。引擎启动时、以及每次界面查询账号状态时读取这个文件，
// 用里面的令牌登录云端（与工具箱同一个账号、同一份积分），读完即删除，令牌只保存在 cloud-session.json。
//
//	{"mode":"remote","url":"https://…","token":"…","user":{"username":"…","displayName":"…"}}
//
// mode=local（工具箱连的是本机微内核，没有云端账号）时只记下用户名，用于显示；云端 AI 不可用。
// 单独打开花花剪辑（不经过工具箱）时没有这个文件，账号保持上次同步的状态。
type toolboxSession struct {
	Mode  string     `json:"mode"`
	URL   string     `json:"url"`
	Token string     `json:"token"`
	User  *CloudUser `json:"user,omitempty"`
}

func (h *AIHub) toolboxSessionPath() string {
	return filepath.Join(h.e.DataDir, "toolbox-session.json")
}

// syncToolboxSession 读取并消费工具箱写的登录信息；没有文件时什么都不做。
func (h *AIHub) syncToolboxSession(ctx context.Context) {
	path := h.toolboxSessionPath()
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)
	var s toolboxSession
	if json.Unmarshal(b, &s) != nil {
		return
	}
	s.URL, s.Token = strings.TrimSpace(s.URL), strings.TrimSpace(s.Token)
	h.mu.Lock()
	h.synced = true
	h.syncErr = ""
	h.toolboxUser = s.User
	h.mu.Unlock()
	if s.Mode == "local" || s.Token == "" {
		// 工具箱没有云端账号（本机模式或未登录）：之前同步的云端令牌也不再沿用，避免串号
		if h.loggedIn() {
			_ = h.CloudLogout()
		}
		h.e.Hub.Publish(Event{Type: "cloud.changed"})
		return
	}
	if _, err := h.CloudUseToken(ctx, s.URL, s.Token); err != nil {
		_ = h.CloudLogout()
		h.mu.Lock()
		h.syncErr = "同步花花工具箱账号失败：" + err.Error()
		h.mu.Unlock()
	} else {
		h.mu.Lock()
		h.syncErr = ""
		h.mu.Unlock()
	}
	h.e.Hub.Publish(Event{Type: "cloud.changed"})
}
