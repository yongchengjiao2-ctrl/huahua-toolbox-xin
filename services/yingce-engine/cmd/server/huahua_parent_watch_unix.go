//go:build !windows

package main

import (
	"errors"
	"log"
	"os"
	"syscall"
	"time"
)

func startParentWatch() error {
	parent := os.Getppid()
	if parent <= 1 {
		return errors.New("启动时已没有父进程")
	}
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if os.Getppid() != parent {
				log.Printf("[huahua] 父进程 %d 已退出，开始停机", parent)
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				return
			}
		}
	}()
	return nil
}
