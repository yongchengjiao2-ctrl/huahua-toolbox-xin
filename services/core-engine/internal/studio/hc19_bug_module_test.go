package studio

import "testing"

// 反馈分类改名：旧反馈库里不动，读出来显示新名；旧客户端提交的旧名按新名入库。
func TestHC19LegacyBugModule(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatal(err)
	}
	admin := Actor{UserID: "usr_admin", IsAdmin: true}
	alice := Actor{UserID: "usr_alice", Username: "alice"}
	rep, err := svc.SubmitBugReport(alice, SubmitBugReportInput{Title: "旧客户端", Module: legacyCanvasBugModule, Steps: "x"})
	if err != nil || rep.Module != canvasBugModule {
		t.Fatalf("submit: %+v %v", rep, err)
	}
	svc.mu.Lock()
	svc.data.BugReports[rep.ID].Module = legacyCanvasBugModule // 改名前存下的反馈
	_ = svc.saveLocked()
	svc.mu.Unlock()

	if svc, err = NewService(Config{DataDir: dir, Mode: "server"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []Actor{admin, alice} {
		list, _, err := svc.ListBugReports(a)
		if err != nil || len(list) != 1 || list[0].Module != canvasBugModule {
			t.Fatalf("list: %+v %v", list, err)
		}
	}
	replied, err := svc.ReplyBugReport(admin, ReplyBugReportInput{ReportID: rep.ID, Status: "fixed", Reply: "好了"})
	if err != nil || replied.Module != canvasBugModule {
		t.Fatalf("reply: %+v %v", replied, err)
	}
	if got := svc.data.BugReports[rep.ID].Module; got != legacyCanvasBugModule {
		t.Fatalf("库里的旧值被改成 %q", got)
	}
}
