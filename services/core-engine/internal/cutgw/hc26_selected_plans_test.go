package cutgw

import (
	"testing"
)

// 本机模式不建剪辑网关，站长后台首页仍会查每个功能勾选了哪些方案：应返回空，不能 panic。
func TestHC26SelectedPlansWithoutWorkflows(t *testing.T) {
	var missing *Gateway
	if ids, err := missing.SelectedPlans("cut.agent"); err != nil || len(ids) != 0 {
		t.Fatalf("没有网关：ids=%v err=%v", ids, err)
	}

	store, err := NewStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := New(store, RouteOptions{}).SelectedPlans("cut.nope"); err != nil || len(ids) != 0 {
		t.Fatalf("没有绑定流程的功能：ids=%v err=%v", ids, err)
	}
}
