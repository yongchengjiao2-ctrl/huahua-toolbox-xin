package cut

import "testing"

func TestMCPMethodConfirmation(t *testing.T) {
	e := testEngine(t)

	h := NewServer(e, "tok", "").Handler()
	_, sid := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"client-1"}}}`, "")
	check := func(want string, pending bool) {
		t.Helper()
		v, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_skills","arguments":{}}}`, sid)
		r := v["result"].(map[string]any)["structuredContent"].(map[string]any)
		if r["choicePending"] != pending || r["soundMode"] != want || !pending && r["selectedSkill"] != "manju-single" {
			t.Fatalf("unexpected method %#v", r)
		}
	}
	check("", true)
	e.UpdateSettings(e.GetSettings())
	check("", true)
	e.UpdateSettings(Settings{EditingSkill: "manju-single", SoundMode: "cloud", ConfirmMethod: true})
	check("", true)
	for _, mode := range []string{"local", "lx"} {
		got := e.UpdateSettings(Settings{EditingSkill: "manju-single", SoundMode: mode, ConfirmMethod: true})
		if got.ConfirmMethod {
			t.Fatal("transient confirmation leaked")
		}
		check(mode, false)
	}
	_, _ = rpc(t, h, "tok", `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"clientInfo":{"name":"client-2"}}}`, "")
	check("lx", false)
	e.loadSettings()
	check("lx", false)
	if e.UpdateSettings(Settings{SoundMode: "unknown"}).SoundMode != "" {
		t.Fatal("unknown mode kept")
	}
}
