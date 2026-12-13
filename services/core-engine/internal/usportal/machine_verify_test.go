package usportal

import "testing"

func TestMachineCodeCannotReplaceEmail(t *testing.T) {
	h := newTestHarness(t, nil)
	for _, route := range []string{"machine-code/issue", "auth/register-machine"} {
		if rec, _ := h.doJSON("POST", "/api/v1/portal/"+route, map[string]string{"machineId": "HHM-5555-6666-7777-8888"}, ""); rec.Code != 410 {
			t.Fatal(route, rec.Code)
		}
	}
}
