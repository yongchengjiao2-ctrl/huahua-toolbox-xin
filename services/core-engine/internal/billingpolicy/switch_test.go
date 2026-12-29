package billingpolicy

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func open(t *testing.T, dir string, env bool) (*Switch, *Flag) {
	t.Helper()
	f := new(Flag)
	s, err := Open(dir, env, f.SetFree)
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

func TestEnvDecidesUntilAdminSets(t *testing.T) {
	dir := t.TempDir()
	for _, env := range []bool{false, true} {
		s, f := open(t, dir, env)
		if st := s.State(); st.Enabled != env || st.Source != SourceEnv || st.Rev != 0 || f.Free() == env {
			t.Fatalf("env=%v: %+v free=%v", env, st, f.Free())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatal("读取不应写文件")
	}
	s, f := open(t, dir, true)
	if _, _, err := s.Set(false, 0, "root"); err != nil || !f.Free() {
		t.Fatal(err, f.Free())
	}
	// 重启：后台设置优先，环境变量无论是什么都不再生效
	for _, env := range []bool{false, true} {
		s, f = open(t, dir, env)
		if st := s.State(); st.Enabled || st.Source != SourceAdmin || st.Rev != 1 || st.UpdatedBy != "root" || st.UpdatedAt == nil || !f.Free() {
			t.Fatalf("restart env=%v: %+v", env, st)
		}
	}
}

func TestConflictAndWriteFailureKeepState(t *testing.T) {
	dir := t.TempDir()
	s, f := open(t, dir, false)
	if _, _, err := s.Set(true, 7, "root"); !errors.Is(err, ErrConflict) || !f.Free() {
		t.Fatal(err)
	}
	if _, _, err := s.Set(true, 0, " "); !errors.Is(err, ErrActor) || !f.Free() {
		t.Fatal(err)
	}
	// 写不进去（临时文件位置被目录占住）：不能出现「已生效但没保存」
	if err := os.Mkdir(filepath.Join(dir, FileName+".tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, after, err := s.Set(true, 0, "root"); err == nil || after.Enabled || !f.Free() || s.State().Enabled {
		t.Fatalf("err=%v after=%+v free=%v", err, after, f.Free())
	}
}

func TestDamagedFileNeverCharges(t *testing.T) {
	for _, raw := range []string{"", "{", `{"rev":1}`, `{"enabled":true}`, `{"enabled":true,"rev":1}x`} {
		dir := t.TempDir()
		file := filepath.Join(dir, FileName)
		if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		s, f := open(t, dir, true)
		if st := s.State(); st.Enabled || st.Source != SourceDamaged || !f.Free() {
			t.Fatalf("%q: %+v", raw, st)
		}
		if _, _, err := s.Set(true, 0, "root"); err != nil || f.Free() {
			t.Fatal(err)
		}
		if old, err := os.ReadFile(file + ".damaged"); err != nil || string(old) != raw {
			t.Fatalf("损坏的文件应留底: %q %v", old, err)
		}
		if s, _ = open(t, dir, false); !s.State().Enabled {
			t.Fatal("重新设置后应保持")
		}
	}
}

func TestConcurrentSetOneWinner(t *testing.T) {
	s, f := open(t, t.TempDir(), false)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, _, err := s.Set(true, 0, "root"); err == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || s.State().Rev != 1 || f.Free() {
		t.Fatalf("ok=%d %+v", ok.Load(), s.State())
	}
}
