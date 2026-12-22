package cutgw

import (
	"sync"
	"testing"
)

func TestMode18Persistence(t *testing.T) {
	dir := t.TempDir()
	open := func(managed, locked bool) *Gateway {
		g := &Gateway{opt: RouteOptions{Locked: locked, Billing: MembershipBilling{}}}
		if e := g.initRuntime(dir, nil, managed); e != nil {
			t.Fatal(e)
		}
		g.BindRuntime(func(id string) bool { return id == "one" || id == "two" }, nil)
		return g
	}
	g := open(true, false)
	if _, ok := g.RuntimeFor("one"); ok || g.TaskBillingEnabled() {
		t.Fatal("new deployment live")
	}
	if err := g.runtime.save("test", "one", "root"); err != nil {
		t.Fatal(err)
	}
	g.Close()
	g = open(true, false)
	detached, allowed, done := g.PinRuntime("one")
	if !allowed || detached.Rev != 1 || detached.Mode != "test" {
		t.Fatal(detached)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		g.runtime.Lock()
		defer g.runtime.Unlock()
		if err := g.runtime.save("test", "two", "root"); err != nil {
			t.Error(err)
		}
	}()
	done()
	wg.Wait()
	if s, ok := g.RuntimeFor("one"); ok || s == detached {
		t.Fatal("prior account authorized")
	}
	if s, ok := g.RuntimeFor("two"); !ok || s.Rev != 2 {
		t.Fatal("new account denied")
	}
	g.Close()
	g = open(false, false)
	if !g.runtime.state.HardLocked || !g.legacyLocked() {
		t.Fatal("management removal enabled legacy")
	}
	g.Close()
	g = open(true, false)
	if s, ok := g.RuntimeFor("two"); ok || s.Mode != "off" || s.Rev != 3 {
		t.Fatal("access resurrected", s)
	}
	if err := g.runtime.save("live", "", "root"); err != nil {
		t.Fatal(err)
	}
	g.Close()
	g = open(true, true)
	defer g.Close()
	if s, ok := g.RuntimeFor("one"); ok || s.Mode != "off" || g.runtime.state.Rev != 5 {
		t.Fatal("hard lock failed")
	}
}
