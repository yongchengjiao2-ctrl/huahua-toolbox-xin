package huahua

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/service"
)

// HC-13：画布 Agent 的模型步与媒体生成在引擎内部建任务，不经过 POST /api/tasks，HC-06 的余额预检管不到。
// 这里把同一份花花报价交给引擎，用来检查「每轮积分上限」和余额。读不到账本时放行，由网关最终把关。

const agentQuoteTimeout = 4 * time.Second

func (b *Bridge) quoteAgentCharge(userID, prompt string, input map[string]any) (service.AgentChargeQuote, bool) {
	return b.quoteCharge(userID, "", prompt, input)
}

// quoteTeamCharge 给团队空间里的任务报价：扣该团队的积分池，可用额度受成员额度限制（HC-21）。
func (b *Bridge) quoteTeamCharge(userID, teamID, prompt string, input map[string]any) (service.AgentChargeQuote, bool) {
	huahuaTeam := b.HuahuaTeamIDOf(teamID)
	if huahuaTeam == "" {
		return service.AgentChargeQuote{}, false
	}
	return b.quoteCharge(userID, huahuaTeam, prompt, input)
}

func (b *Bridge) quoteCharge(userID, huahuaTeam, prompt string, input map[string]any) (service.AgentChargeQuote, bool) {
	raw, err := json.Marshal(map[string]any{"prompt": prompt, "input": input})
	if err != nil {
		return service.AgentChargeQuote{}, false
	}
	req, official := b.taskQuoteRequest(raw)
	if !official {
		return service.AgentChargeQuote{}, false
	}
	if req.Kind == "text" {
		// 网关按整份上下文的字数计价，不只是用户这句话。
		var body any
		_ = json.Unmarshal(raw, &body)
		var text strings.Builder
		collectMessageText(body, &text)
		if text.Len() > len(req.Prompt) {
			req.Prompt = text.String()
		}
	}
	l, ready := b.ledger()
	if !ready {
		return service.AgentChargeQuote{}, false
	}
	subject := b.subjectOf(userID)
	if subject == "" {
		return service.AgentChargeQuote{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), agentQuoteTimeout)
	defer cancel()
	var q LedgerQuote
	if err := l.doForTeam(ctx, http.MethodPost, "/huahua/quote", subject, huahuaTeam, req, &q); err != nil {
		return service.AgentChargeQuote{}, false
	}
	available := q.AvailableMicros
	if q.Sufficient && available < q.PayableMicros { // 小组积分池等由账本判定足够时，以账本结论为准
		available = q.PayableMicros
	}
	return service.AgentChargeQuote{PayableMicrocredits: q.PayableMicros, AvailableMicrocredits: available}, true
}

// collectMessageText 收集请求里 messages 的正文（字符串 content，或分段里的 text）。
func collectMessageText(value any, out *strings.Builder) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if s, ok := item.(string); ok {
				if key == "content" || key == "text" {
					out.WriteString(s)
				}
				continue
			}
			collectMessageText(item, out)
		}
	case []any:
		for _, item := range v {
			collectMessageText(item, out)
		}
	}
}
