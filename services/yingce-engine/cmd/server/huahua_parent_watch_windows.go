//go:build windows

package main

import (
	"log"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func startParentWatch() error {
	parent := os.Getppid()
	// 父进程此刻一定还在（它在等本进程就绪），先拿到句柄，避免之后 PID 被复用。
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(parent))
	if err != nil {
		return err
	}
	go func() {
		defer windows.CloseHandle(handle)
		if _, err := windows.WaitForSingleObject(handle, windows.INFINITE); err != nil {
			log.Printf("[huahua] 等待父进程失败：%v", err)
			return
		}
		// Windows 上没有可以发给自己的 SIGTERM；SQLite 使用 WAL，直接退出不会损坏数据库。
		log.Printf("[huahua] 父进程 %d 已退出，本进程退出", parent)
		time.Sleep(200 * time.Millisecond)
		os.Exit(0)
	}()
	return nil
}
