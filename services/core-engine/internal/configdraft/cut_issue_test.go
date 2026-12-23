package configdraft

import (
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestCutIssue(t *testing.T) {
	bill := func(outcome string, charged, released int64) membership.CutSettlement {
		return membership.CutSettlement{LedgerID: "led", Outcome: outcome, Charged: charged, Released: released}
	}
	open := func(reasons ...string) (v []catalog.CutReview) {
		for _, r := range reasons {
			v = append(v, catalog.CutReview{Reason: r, Opened: 1})
		}
		return
	}
	const cost, broken, late = "模型调用没有交付结果，请核对费用", "结算或流水同步异常", "任务过期后剪辑端才确认应用，请核对扣费"
	refunded, charged := bill("cancelled", 0, 2), bill("applied", 2, 0)
	for _, c := range []struct {
		name string
		bill membership.CutSettlement
		rev  []catalog.CutReview
		want string
	}{
		{"正常扣费", charged, nil, ""},
		{"取消并退回，没调用过模型", refunded, nil, ""},
		{"还在进行", membership.CutSettlement{}, nil, ""},
		{"取消、停止、只回答", refunded, open(cost), CutIssueCost},
		{"部分完成后失败", bill("failed", 0, 2), open("部分完成，核对渠道成本"), CutIssueCost},
		{"超时", bill("timed_out", 0, 2), open("超时或中断，核对交付及渠道成本"), CutIssueCost},
		{"旧版说法", refunded, open("调用未交付，核对渠道回执", "终止后收到渠道回执或步骤更新失败"), CutIssueCost},
		{"积分没退足", bill("cancelled", 0, 1), open(cost), CutIssueAnomaly},
		{"没完成却扣了", bill("failed", 2, 0), nil, CutIssueAnomaly},
		{"扣得不对", bill("applied", 1, 0), nil, CutIssueAnomaly},
		{"没有退成", membership.CutSettlement{}, open(cost), CutIssueAnomaly},
		{"结算同步出错", refunded, open(broken), CutIssueAnomaly},
		{"费用和异常都有", refunded, open(cost, broken), CutIssueAnomaly},
		{"退回后又应用", bill("expired", 0, 2), open(late), CutIssueAnomaly},
		{"没见过的原因", refunded, open("新的原因"), CutIssueAnomaly},
		{"异常已核销", refunded, []catalog.CutReview{{Reason: broken, Opened: 1, Handled: 2}}, ""},
	} {
		if got := CutIssue(membership.CutTaskBinding{Final: 2, Settlement: c.bill}, c.rev); got != c.want {
			t.Errorf("%s：得到 %q，应为 %q", c.name, got, c.want)
		}
	}
}
