package app

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestHC13FreeCanvasProfileIsValid(t *testing.T) {
	layer := AgentProfileLayer{Scope: model.AgentProfileScopeCanvas, CanvasID: "free", Content: "先给结论", Revision: 1, Hash: agentProfileHash("先给结论")}
	snapshot := cloudAgentProfileSnapshot{Layers: []AgentProfileLayer{layer}}
	snapshot.Revision, snapshot.Hash = agentProfileRevision(snapshot.Layers), agentProfileHash(agentProfileText(snapshot.Layers))
	policy := cloudAgentPolicySnapshot{ProfileRevision: snapshot.Revision, ProfileHash: snapshot.Hash}
	if err := validateCloudAgentProfileSnapshot(snapshot, policy); err != nil {
		t.Fatalf("自由画布的画布级偏好应可用于运行：%v", err)
	}
	snapshot.Layers[0].CanvasID = ""
	if err := validateCloudAgentProfileSnapshot(snapshot, policy); err == nil || !strings.Contains(err.Error(), "scope is invalid") {
		t.Fatal("缺少画布 ID 的画布级偏好仍应拒绝")
	}
}

func TestHC13ExternalAgentCharge(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	if charge, err := s.authorizeExternalAgentCharge("user", "p", nil, 0); err != nil || charge != 0 {
		t.Fatalf("没有注入报价时应原样放行：%d %v", charge, err)
	}
	quote := AgentChargeQuote{PayableMicrocredits: 6 * CreditScale, AvailableMicrocredits: 100 * CreditScale}
	known := true
	s.SetAgentChargeQuoter(func(string, string, map[string]any) (AgentChargeQuote, bool) { return quote, known })

	if charge, err := s.authorizeExternalAgentCharge("user", "p", nil, 6*CreditScale); err != nil || charge != 6*CreditScale {
		t.Fatalf("额度刚好够应放行：%d %v", charge, err)
	}
	if _, err := s.authorizeExternalAgentCharge("user", "p", nil, 5*CreditScale); err == nil || !strings.Contains(err.Error(), "超过本轮 Agent 积分上限") {
		t.Fatalf("超过本轮上限应拒绝：%v", err)
	}
	quote.AvailableMicrocredits = 5 * CreditScale
	_, err := s.authorizeExternalAgentCharge("user", "p", nil, 200*CreditScale)
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 402 || !strings.Contains(appErr.Message, "充值中心") || cloudAgentSafeToolError(err) != appErr.Message {
		t.Fatalf("余额不足应给出可直接展示的充值提示：%v", err)
	}
	known = false
	if _, err := s.authorizeExternalAgentCharge("user", "p", nil, 0); err != nil {
		t.Fatalf("报不了价时放行，由网关把关：%v", err)
	}

	for id, status := range map[string]model.TaskStatus{"ok": model.TaskStatusSucceeded, "run": model.TaskStatusRunning, "bad": model.TaskStatusFailed} {
		if err := db.Create(&model.Task{ID: id, UserID: "user", Status: status, AuthorizedChargeMicrocredits: 2 * CreditScale}).Error; err != nil {
			t.Fatal(err)
		}
	}
	records, err := cloudAgentChargeRecords(s.repo, "user", []string{"ok", "run", "bad"})
	if err != nil || len(records) != 2 {
		t.Fatalf("成功与进行中的计入额度，失败的由网关退回不计：%v %v", records, err)
	}
	if records["ok"].Status != model.BillingStatusSettled || records["run"].Status == model.BillingStatusSettled {
		t.Fatalf("只有成功的算已花费：%+v", records)
	}
}
