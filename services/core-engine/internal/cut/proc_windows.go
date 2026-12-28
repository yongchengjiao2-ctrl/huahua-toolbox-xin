//go:build windows

package cut

import (
	"os/exec"
	"syscall"
)

// quietProcess 后台慢慢做的：优先级低一档，不和播放抢。
func quietProcess(cmd *exec.Cmd) { cmd.SysProcAttr.CreationFlags |= 0x00004000 }

// hideWindow 防止 ffmpeg 弹出黑色控制台窗口。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
