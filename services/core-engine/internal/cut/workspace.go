package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// 界面自己的状态：版面怎么排、打开过哪几份草稿。内容由界面定义，这里只负责存取。
// 单独一个文件，不进 settings.json：存得勤，也不会和同时保存的设置互相覆盖。
// 不放浏览器缓存：默认端口被占用时引擎会换端口，换了端口就读不到原来的缓存。

const workspaceMax = 64 << 10

var workspaceFile sync.Mutex

func (e *Engine) workspacePath() string { return filepath.Join(e.DataDir, "workspace.json") }

// Workspace 读回界面状态；没有、写坏了都当没有保存过。
func (e *Engine) Workspace() json.RawMessage {
	workspaceFile.Lock()
	defer workspaceFile.Unlock()
	b, err := os.ReadFile(e.workspacePath())
	if err != nil || !isObject(b) {
		return json.RawMessage("{}")
	}
	return b
}

func (e *Engine) SaveWorkspace(b json.RawMessage) error {
	if len(b) > workspaceMax || !isObject(b) {
		return errors.New("界面布局格式不对")
	}
	workspaceFile.Lock()
	defer workspaceFile.Unlock()
	tmp := e.workspacePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, e.workspacePath())
}

func isObject(b []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) && json.Valid(b)
}
