package configdraft

import (
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

const (
	CutIssueAnomaly = "anomaly" // 积分退不回、扣不上或对不上账，要人处理
	CutIssueCost    = "cost"    // 积分已经结清，只是模型费用由站长承担
)

// costReasons 只涉及模型费用的核对原因。后四条是旧版写进数据库的说法。
// 不在这里的一律算异常，新加的原因不会被悄悄忽略。
var costReasons = map[string]bool{
	"超时或中断，核对交付及渠道成本":     true,
	"部分完成，核对渠道成本":         true,
	"模型调用没有交付结果，请核对费用":    true,
	"任务结束后又收到模型的结果，请核对费用": true,
	"调用未交付，核对渠道回执":        true,
	"终止后收到渠道回执或步骤更新失败":    true,
}

// CutIssue 只读地判断一个剪辑任务要不要站长处理，不改结算，也不改核对记录。
func CutIssue(t membership.CutTaskBinding, reviews []catalog.CutReview) string {
	b := t.Settlement
	settled := b.LedgerID != ""
	balanced := settled && b.Charged >= 0 && b.Released >= 0 && b.Charged+b.Released == t.Final && (b.Outcome == "applied" || b.Charged == 0)
	open, cost := false, true
	for _, v := range reviews {
		if v.Handled == 0 {
			open = true
			cost = cost && costReasons[v.Reason]
		}
	}
	switch {
	case settled && !balanced && (open || len(reviews) == 0):
		return CutIssueAnomaly // 账目不平，就算没有登记过也要报；核销过的不再报
	case !open:
		return ""
	case balanced && cost:
		return CutIssueCost
	}
	return CutIssueAnomaly
}
