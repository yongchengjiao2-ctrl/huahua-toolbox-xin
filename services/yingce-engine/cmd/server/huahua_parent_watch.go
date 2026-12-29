package main

// 花花画布：sidecar 模式下随父进程（core-engine）退出。
//
// core-engine 拉起本程序后不会在自己退出时结束它（Linux 和 Windows 都没有做进程组/作业对象），
// 工具箱关闭后会留下孤儿 yingce-engine。这里在本程序内兜底：检测到父进程已经退出，就自行停止。
//   - 只在 sidecar 模式启用：环境变量 HUAHUA_YINGCE_SSO_SECRET 非空（只有 core-engine 会设置）。
//   - HUAHUA_YINGCE_EXIT_WITH_PARENT=0 可关闭；=1 可在非 sidecar 模式强制开启。
//   - Unix：父进程退出后本进程被过继（getppid 改变），给自己发 SIGTERM，走 main 里原有的优雅停机流程。
//   - Windows：启动时打开父进程句柄并等待其结束，随后退出（见 huahua_parent_watch_windows.go）。

import (
	"log"
	"os"
	"strings"
)

func init() {
	if !huahuaExitWithParentEnabled(os.Getenv) {
		return
	}
	if err := startParentWatch(); err != nil {
		log.Printf("[huahua] 无法监视父进程，父进程退出后本进程不会自动退出：%v", err)
	}
}

func huahuaExitWithParentEnabled(getenv func(string) string) bool {
	switch strings.TrimSpace(getenv("HUAHUA_YINGCE_EXIT_WITH_PARENT")) {
	case "0", "false", "no":
		return false
	case "1", "true", "yes":
		return true
	}
	return strings.TrimSpace(getenv("HUAHUA_YINGCE_SSO_SECRET")) != ""
}
