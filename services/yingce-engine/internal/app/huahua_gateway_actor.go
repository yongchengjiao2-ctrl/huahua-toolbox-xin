package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// HC-21：按真实操作者计费。引擎调花花官方网关用的是同一把网关 Key，网关本身分不清是谁在生成，
// 所以每个出网请求都要带上任务所属用户（团队任务另带团队）。
//   - 归属在任务开始执行时写进 context（withProviderAnalytics），模型调用、轮询、取消、恢复、Agent 每一步都走同一条路；
//   - 真正写请求头的是花花对接层注入的签名函数，它只给官方网关地址加头，不会把用户信息发给其他渠道；
//   - 取不到归属时不加头，网关会直接拒绝，不会记到别人账上。
// 没有注入（上游原样运行）时行为不变。

// GatewayActor 是一次模型调用的归属：引擎内的用户 ID，以及团队任务的团队 ID。
type GatewayActor struct {
	UserID string
	TeamID string
	// MaxCharge 是用户提交时看到的价格，网关实际要扣的更多就拒绝；nil 表示这次没有逐次报价（HC-28）。
	MaxCharge *int64
}

// GatewayActorSigner 给发往官方网关的请求写上归属头；不是官方网关的请求原样返回 nil。
type GatewayActorSigner func(req *http.Request, actor GatewayActor) error

// TeamChargeQuoter 按团队积分池给团队任务报价。
type TeamChargeQuoter func(userID, teamID, prompt string, input map[string]any) (AgentChargeQuote, bool)

// SetGatewayActorSigner、SetTeamChargeQuoter 在引擎启动时注入；只在开始服务前调用一次。
func (s *Service) SetGatewayActorSigner(signer GatewayActorSigner) { s.gatewayActorSigner = signer }
func (s *Service) SetTeamChargeQuoter(quoter TeamChargeQuoter)     { s.teamChargeQuoter = quoter }

type gatewayActorKey struct{}

type gatewayActorContext struct {
	signer GatewayActorSigner
	actor  GatewayActor
}

func (s *Service) withGatewayActor(ctx context.Context, actor GatewayActor) context.Context {
	if s == nil || s.gatewayActorSigner == nil {
		return ctx
	}
	return context.WithValue(ctx, gatewayActorKey{}, gatewayActorContext{signer: s.gatewayActorSigner, actor: actor})
}

// withTaskGatewayActor 用任务归属覆盖 context 里原有的归属；归属读不出来时清空，让网关拒绝。
func (s *Service) withTaskGatewayActor(ctx context.Context, task *model.Task) context.Context {
	if s == nil || s.gatewayActorSigner == nil {
		return ctx
	}
	actor := GatewayActor{}
	if userID, err := s.taskModelActor(task); err == nil {
		actor.UserID = userID
		if teamID, team := model.TeamIDFromContentKey(task.UserID); team {
			actor.TeamID = teamID
		}
		actor.MaxCharge = taskMaxCharge(task)
	}
	return s.withGatewayActor(ctx, actor)
}

// TaskMaxChargeField 是任务输入里记录「用户看到的价格」的字段，由花花对接层在提交时写入。
const TaskMaxChargeField = "huahuaMaxCharge"

func taskMaxCharge(task *model.Task) *int64 {
	var input struct {
		Max *int64 `json:"huahuaMaxCharge"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) != nil || input.Max == nil || *input.Max < 0 {
		return nil
	}
	return input.Max
}

func applyGatewayActor(req *http.Request) error {
	value, ok := req.Context().Value(gatewayActorKey{}).(gatewayActorContext)
	if !ok || value.signer == nil {
		return nil
	}
	return value.signer(req, value.actor)
}

// ApplyGatewayActor 给系统代理（浏览器经引擎直连渠道）的请求写归属头。
func (s *Service) ApplyGatewayActor(req *http.Request, userID string) error {
	if s.gatewayActorSigner == nil {
		return nil
	}
	return s.gatewayActorSigner(req, GatewayActor{UserID: userID})
}

// ---- 团队任务 ----
//
// 上游的团队任务靠引擎内计费单记录「谁提交的、扣哪个团队」。花花模式引擎内积分关闭、没有计费单，
// 归属改记在任务输入的 huahuaActorId 里：团队任务的输入由服务端重新拼装，客户端写不进这个字段。

const externalTaskActorField = "huahuaActorId"

func (s *Service) externalTeamBilling() bool { return s.teamChargeQuoter != nil }

func externalTaskActor(task *model.Task) (string, error) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return "", err
	}
	var actor string
	if raw := input[externalTaskActorField]; raw != nil {
		if err := json.Unmarshal(raw, &actor); err != nil {
			return "", err
		}
	}
	if actor == "" {
		return "", repository.ErrTeamWalletForbidden
	}
	return actor, nil
}

// quoteExternalTeamTask 返回这次团队任务最多扣多少团队积分；报不了价或额度不足时返回错误，不建任务。
func (s *Service) quoteExternalTeamTask(actorID, teamID string, task *model.Task) (int64, error) {
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return 0, err
	}
	quote, ok := s.teamChargeQuoter(actorID, teamID, task.Prompt, input)
	if !ok {
		return 0, &AppError{Status: http.StatusServiceUnavailable, Code: http.StatusServiceUnavailable, Reason: "huahua_ledger_unavailable",
			Message: "暂时读不到团队积分池，请稍后再试", Cause: errors.New("team ledger unavailable")}
	}
	if quote.PayableMicrocredits > quote.AvailableMicrocredits {
		return 0, &AppError{Status: http.StatusPaymentRequired, Code: http.StatusPaymentRequired, Reason: "huahua_team_insufficient_credits", Cause: errAgentBalance,
			Message: fmt.Sprintf("团队积分不足：本次需要 %s 积分，你当前可用的团队积分为 %s。请联系团队负责人充值或调整成员额度", agentPoints(quote.PayableMicrocredits), agentPoints(quote.AvailableMicrocredits))}
	}
	return quote.PayableMicrocredits, nil
}
