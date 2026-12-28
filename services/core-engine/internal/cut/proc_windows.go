//go:build windows

package cut

import (
	"os/exec"
	"syscall"
)

// startQuiet 后台慢慢做的：优先级低一档，不和播放抢。
func startQuiet(cmd *exec.Cmd) error {
	cmd.SysProcAttr.CreationFlags |= 0x00004000 // BELOW_NORMAL_PRIORITY_CLASS
	return cmd.Start()
}

// hideWindow 防止 ffmpeg 弹出黑色控制台窗口。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
