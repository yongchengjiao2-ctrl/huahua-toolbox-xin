package cut

import (
	"os"
	"testing"
)

// 改任务途中崩溃，锁也要放开：不然之后所有声音任务和报价都会一直等着。
func TestSoundSaveReleasesLock(t *testing.T) {
	e := &Engine{DataDir: t.TempDir(), Hub: NewHub()}
	s := &SoundStudio{e: e}
	j := &soundJob{LocalJob: LocalJob{JobID: "sj_lock"}}
	if err := os.MkdirAll(s.dir(j.JobID), 0o755); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("应该把崩溃原样抛出来")
			}
		}()
		_ = s.save(j, func() { panic("模拟崩溃") })
	}()
	if !s.mu.TryLock() {
		t.Fatal("锁没有放开")
	}
	s.mu.Unlock()
	if err := s.save(j, func() { j.Paused = true }); err != nil {
		t.Fatal("之后还要能照常存：", err)
	}
}
