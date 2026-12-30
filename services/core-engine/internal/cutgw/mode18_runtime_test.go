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

func TestDialogRuntimePersistence(t *testing.T) {
	dir := t.TempDir()
	open := func(managed bool) *Gateway {
		g := &Gateway{dialogOnly: managed, opt: RouteOptions{Locked: true, Billing: MembershipBilling{}}}
		if err := g.initRuntime(dir, nil, managed); err != nil {
			t.Fatal(err)
		}
		g.BindRuntime(func(id string) bool { return id == "member" }, nil)
		if g.TaskBillingEnabled() || !g.legacyLocked() {
			t.Fatal("provider billing unlocked")
		}
		return g
	}
	g := open(true)
	if _, ok := g.DialogRuntime("member"); ok {
		t.Fatal("new deployment was live")
	}
	if err := g.runtime.save("live", "", "root"); err != nil {
		t.Fatal(err)
	}
	g.Close()
	g = open(true)
	if s, ok := g.DialogRuntime("member"); !ok || s.Mode != "live" || s.Rev != 1 {
		t.Fatal("lost live mode", s)
	}
	if _, ok := g.DialogRuntime("denied"); ok {
		t.Fatal("missing entitlement check")
	}
	if _, ok := g.RuntimeFor("member"); ok {
		t.Fatal("legacy runtime opened")
	}
	if err := g.runtime.save("test", "member", "root"); err != nil {
		t.Fatal(err)
	}
	g.Close()
	g = open(true)
	if s, ok := g.DialogRuntime("member"); !ok || s.Mode != "test" || s.Rev != 2 {
		t.Fatal("lost selection", s)
	}
	g.Close()
	g = open(false)
	if _, ok := g.DialogRuntime("member"); ok {
		t.Fatal("disabled deployment remained active")
	}
	g.Close()
	g = open(true)
	defer g.Close()
	if s, ok := g.DialogRuntime("member"); ok || s.Mode != "off" || s.Rev != 3 {
		t.Fatal("access resurrected", s)
	}
}

func TestDialogRuntimeMultipleTesters(t *testing.T) {
	dir := t.TempDir()
	disabled := ""
	open := func() *Gateway {
		g := &Gateway{dialogOnly: true, opt: RouteOptions{Locked: true, Billing: MembershipBilling{}}}
		if err := g.initRuntime(dir, nil, true); err != nil {
			t.Fatal(err)
		}
		g.BindRuntime(func(id string) bool { return id != "" && id != disabled }, nil)
		return g
	}
	g := open()
	// Seed precisely the original single-member schema, without any row
	// in the new auxiliary table.
	if _, err := g.runtime.db.Exec("DROP TABLE runtime_extra_testers"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.runtime.db.Exec("INSERT INTO runtime_audit VALUES(1,'test','one','owner',0)"); err != nil {
		t.Fatal(err)
	}
	g.Close()
	g = open()
	if s, ok := g.DialogRuntime("one"); !ok || s.Rev != 1 {
		t.Fatal("legacy tester not preserved")
	}
	users := []string{"one", "two", "three"}
	if err := g.runtime.saveTesters("test", users, "owner"); err != nil {
		t.Fatal(err)
	}
	users[1] = "uninvited"
	g.Close()
	g = open()
	defer g.Close()
	for _, id := range []string{"one", "two", "three"} {
		if s, ok := g.DialogRuntime(id); !ok || s.Rev != 2 {
			t.Fatal("lost tester", id)
		}
		if _, ok := g.RuntimeFor(id); ok {
			t.Fatal("legacy paid task enabled")
		}
	}
	if _, ok := g.DialogRuntime("uninvited"); ok {
		t.Fatal("uninvited tester authorized")
	}
	disabled = "two"
	if _, ok := g.DialogRuntime("two"); ok {
		t.Fatal("eligibility not rechecked")
	}
	if _, err := g.runtime.db.Exec("CREATE TRIGGER reject_append BEFORE INSERT ON runtime_extra_testers BEGIN SELECT RAISE(ABORT, 'fixture'); END;"); err != nil {
		t.Fatal(err)
	}
	if err := g.runtime.saveTesters("test", []string{"one", "uninvited"}, "owner"); err == nil {
		t.Fatal("storage failure accepted")
	}
	var rev int64
	if err := g.runtime.db.QueryRow("SELECT MAX(rev) FROM runtime_audit").Scan(&rev); err != nil || rev != 2 || g.runtime.state.Rev != 2 {
		t.Fatal("partial save")
	}
	if s, ok := g.DialogRuntime("three"); !ok || s.Rev != 2 {
		t.Fatal("lost active tester after failed update")
	}
	if err := g.runtime.save("test", "one", "owner"); err != nil {
		t.Fatal(err)
	}
	if s, ok := g.DialogRuntime("three"); ok || s.Rev != 3 {
		t.Fatal("removed tester authorized")
	}
}
