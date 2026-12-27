package app

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// HC-13：花花模式下引擎内积分关闭、不建计费单，真实扣费在 core-engine 官方网关。上游 Agent 的「每轮积分上限」
// 与余额检查都只看计费单，于是全部失效。这里由花花对接层注入一个报价函数（与网关扣费同源）：
//   - 任务准入时按报价检查本轮剩余上限和花花余额，不够就不建任务；
//   - 报价记在 task.AuthorizedChargeMicrocredits，后续步骤据此累计本轮已用额度（失败、取消的任务网关会退回，不计）。
// 没有注入（上游原样运行）时行为不变。

// AgentChargeQuote 是一次模型调用的外部报价。
type AgentChargeQuote struct {
	PayableMicrocredits   int64
	AvailableMicrocredits int64
}

// AgentChargeQuoter 返回 ok=false 表示暂时报不了价或不归它计费：放行，由网关最终把关。
type AgentChargeQuoter func(userID, prompt string, input map[string]any) (quote AgentChargeQuote, ok bool)

// SetAgentChargeQuoter 在引擎启动时注入；只在开始服务前调用一次。
func (s *Service) SetAgentChargeQuoter(quoter AgentChargeQuoter) { s.agentChargeQuoter = quoter }

var errAgentBalance = errors.New("agent balance insufficient")

func agentPoints(micros int64) string {
	return strconv.FormatFloat(float64(micros)/float64(CreditScale), 'f', -1, 64)
}

// authorizeExternalAgentCharge 给没有计费单的 Agent 任务报价并检查上限与余额，返回授权金额。
func (s *Service) authorizeExternalAgentCharge(userID, prompt string, input map[string]any, maxCharge int64) (int64, error) {
	if s.agentChargeQuoter == nil {
		return 0, nil
	}
	quote, ok := s.agentChargeQuoter(userID, prompt, input)
	if !ok || quote.PayableMicrocredits <= 0 {
		return 0, nil
	}
	if quote.PayableMicrocredits > maxCharge {
		return 0, BadAuthRequest(fmt.Sprintf("本次调用需要 %s 积分，超过本轮 Agent 积分上限的剩余额度（%s 积分），尚未创建任务或扣费；可在「Agent 设置 → 预算」调高后重试", agentPoints(quote.PayableMicrocredits), agentPoints(max(maxCharge, 0))))
	}
	if quote.PayableMicrocredits > quote.AvailableMicrocredits {
		return 0, &AppError{Status: 402, Code: 402, Reason: "huahua_insufficient_credits", Cause: errAgentBalance,
			Message: fmt.Sprintf("花花积分不足：本次需要 %s 积分，当前可用 %s 积分。请到花花工具箱「充值中心」充值后再试", agentPoints(quote.PayableMicrocredits), agentPoints(quote.AvailableMicrocredits))}
	}
	return quote.PayableMicrocredits, nil
}

// unlimitedAgentCharge 用于批次逐条试算：只报价和查余额，本轮上限由批次合计统一判断。
func (s *Service) unlimitedAgentCharge() *int64 {
	limit := int64(math.MaxInt64)
	return &limit
}

// agentChargeLimit 是单个媒体生成试算时的本轮剩余额度，审批卡弹出之前就能拦下超限的生成。
func (s *Service) agentChargeLimit(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime) (*int64, error) {
	records, err := cloudAgentChargeRecords(repo, run.UserID, state.TaskIDs)
	if err != nil {
		return nil, err
	}
	remaining := int64(math.Floor(state.Request.Budget.MaxCredits * float64(CreditScale)))
	for _, record := range records {
		remaining -= record.AmountMicrocredits
	}
	return &remaining, nil
}

// cloudAgentChargeRecords 返回本轮任务的计费单；没有计费单但有外部授权金额的任务补一条等额记录，只用于累计额度。
func cloudAgentChargeRecords(repo *repository.Repository, userID string, taskIDs []string) (map[string]model.BillingOrder, error) {
	orders, err := repo.BillingOrdersByTaskIDs(userID, taskIDs)
	if err != nil || len(orders) >= len(taskIDs) {
		return orders, err
	}
	tasks, err := repo.TasksForUserIDs(userID, taskIDs)
	if err != nil {
		return nil, err
	}
	for id, task := range tasks {
		if _, billed := orders[id]; billed || task.AuthorizedChargeMicrocredits <= 0 || task.Status == model.TaskStatusFailed || task.Status == model.TaskStatusCancelled {
			continue
		}
		record := model.BillingOrder{TaskID: id, AmountMicrocredits: task.AuthorizedChargeMicrocredits}
		if task.Status == model.TaskStatusSucceeded {
			record.Status, record.ActualAmountMicrocredits = model.BillingStatusSettled, task.AuthorizedChargeMicrocredits
		}
		orders[id] = record
	}
	return orders, nil
}

// preparedAmount 是一次试算的金额：上游看计费单，花花看外部报价。
func (p *creationTaskPreparation) preparedAmount() int64 {
	if p.Order != nil {
		return p.Order.AmountMicrocredits
	}
	return p.ExternalCharge
}
