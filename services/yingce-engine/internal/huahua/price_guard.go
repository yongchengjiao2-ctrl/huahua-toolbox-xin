package huahua

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// HC-28 收尾 · 不扣用户没看到的价格。
//
// 浏览器在提交生成时带上页面显示过的报价（HeaderSeenQuotes：报价标识:金额,…）。这里用任务本身算出同一个标识：
//   - 找得到：比实际要扣的低就拒绝，不建任务；否则把看到的金额写进任务，网关冻结前再核对一次（排队期间涨价也拦得住）；
//   - 找不到（文本、助手、短剧等没有逐次报价的）：涨价后本人确认之前，网关一律拒绝。能提前判断的入口在这里先拦下。

const (
	HeaderSeenQuotes   = "X-Huahua-Seen-Quotes"
	headerMaxCharge    = "X-Huahua-Max-Charge"
	headerPriceConfirm = "X-Huahua-Price-Confirm"

	ReasonPriceChanged = "huahua_price_changed"
)

// quoteKey 标识「同一个用户、同一个模型、同一组影响价格的参数」。提示词只影响文本价格，文本不用它。
func quoteKey(userID string, q QuoteRequest) string {
	count := max(q.ImageCount, 1)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s\x00%s\x00%d\x00%t\x00%d",
		userID, q.Kind, strings.ToLower(q.Model), q.Duration, strings.ToLower(q.Resolution), strings.ToLower(q.Quality), count, q.GenerateAudio, len(q.Images))))
	return hex.EncodeToString(sum[:8])
}

func seenQuote(h http.Header, key string) (int64, bool) {
	for _, item := range strings.Split(h.Get(HeaderSeenQuotes), ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(item), ":")
		if !ok || k != key {
			continue
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			return n, true
		}
	}
	return 0, false
}

func abortPriceChanged(c *gin.Context, required int64, key string) {
	msg := "积分收费或价格已更新，请先确认。没有开始生成，也没有扣费"
	if required > 0 {
		msg = fmt.Sprintf("价格已更新，这次要用 %s 积分。没有开始生成，也没有扣费；请确认后再点一次生成", formatPoints(required))
	}
	// 422：助手面板把它当作「明确拒绝」，输入保留、可以重发或改发别的；409 会被当成结果不确定。
	c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
		"code": http.StatusUnprocessableEntity, "msg": msg, "reason": ReasonPriceChanged,
		"data": gin.H{"requiredMicrocredits": required, "quoteKey": key},
	})
}

// checkSeenPrice 核对一次有报价的提交。返回 true 表示已经拒绝；cap 是要写进任务的上限（nil = 没有对应报价）。
func (b *Bridge) checkSeenPrice(c *gin.Context, userID string, req QuoteRequest, q LedgerQuote) (cap *int64, rejected bool) {
	key := ""
	if req.Kind != "text" { // 文本按字数计价，页面上的只是预估
		key = quoteKey(userID, req)
		if seen, ok := seenQuote(c.Request.Header, key); ok {
			if q.PayableMicros > seen {
				abortPriceChanged(c, q.PayableMicros, key)
				return nil, true
			}
			return &seen, false
		}
	}
	if q.PayableMicros > 0 && q.PriceAcked != nil && !*q.PriceAcked {
		abortPriceChanged(c, q.PayableMicros, key)
		return nil, true
	}
	return nil, false
}

// withMaxCharge 把上限写进任务输入；没有上限时去掉旧的。只改这一个字段，其余原样保留。
func withMaxCharge(rawInput json.RawMessage, cap *int64) (json.RawMessage, error) {
	input := map[string]json.RawMessage{}
	if err := json.Unmarshal(rawInput, &input); err != nil {
		return nil, err
	}
	delete(input, service.TaskMaxChargeField)
	if cap != nil {
		input[service.TaskMaxChargeField] = json.RawMessage(strconv.FormatInt(*cap, 10))
	}
	return json.Marshal(input)
}

func setTaskMaxCharge(c *gin.Context, raw []byte, cap *int64) error {
	body := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	input, err := withMaxCharge(body["input"], cap)
	if err != nil {
		return err
	}
	body["input"] = input
	if raw, err = json.Marshal(body); err != nil {
		return err
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	c.Request.ContentLength = int64(len(raw))
	return nil
}

var taskRetryPath = regexp.MustCompile(`^/api/tasks/([^/]+)/retry$`)

// precheckRetry：重试沿用旧任务的输入，里面的上限是上次看到的价格，这里按这次重新核对。
func (b *Bridge) precheckRetry(c *gin.Context, ident Identity, taskID string) bool {
	user, _ := c.Value("huahua.user").(*model.User)
	if user == nil {
		return false
	}
	var task model.Task
	if b.db.Where("id = ? AND user_id = ?", taskID, user.ID).First(&task).Error != nil {
		return false
	}
	raw, err := json.Marshal(map[string]any{"prompt": task.Prompt, "model": task.Model, "input": json.RawMessage(task.InputJSON)})
	if err != nil {
		return false
	}
	req, official := b.taskQuoteRequest(raw)
	l, ready := b.ledger()
	if !official || !ready {
		return false
	}
	var q LedgerQuote
	if l.do(c.Request.Context(), http.MethodPost, "/huahua/quote", ident.UserID, req, &q) != nil {
		return false
	}
	cap, rejected := b.checkSeenPrice(c, ident.UserID, req, q)
	if rejected {
		return true
	}
	input, err := withMaxCharge(json.RawMessage(task.InputJSON), cap)
	if err == nil {
		err = b.db.Model(&model.Task{}).Where("id = ? AND user_id = ? AND status IN ?", task.ID, user.ID, []string{string(model.TaskStatusFailed), string(model.TaskStatusCancelled)}).
			UpdateColumn("input_json", string(input)).Error
	}
	if err != nil {
		slog.Warn("huahua retry price cap not updated", "task", task.ID, "error", err) // 旧上限仍在，网关会按它拦
	}
	return false
}

// 由引擎自己建任务、页面上没有逐次报价的入口：涨价后先让用户确认，不等到第一步失败才提示。
var generationStartPaths = []*regexp.Regexp{
	regexp.MustCompile(`^/api/agent/runs(/[^/]+/(messages|approvals/[^/]+/decision))?$`),
	regexp.MustCompile(`^/api/agent/(analyze|recommend|help-write|generate|generate/stream|memories/compact|conversations/[^/]+/compact)$`),
	regexp.MustCompile(`^/api/workbench/tasks$`),
	regexp.MustCompile(`^/api/creation-runs/[^/]+/(execute|submissions/approve)$`),
	regexp.MustCompile(`^/api/dramas/[^/]+/(start|retry-failed(/[^/]+)?|media/release|chapters/produce|cast/regenerate-all|cast/[^/]+/(regenerate|image-prompt)|episodes/[^/]+/(approve|rescript|rewrite|segments/(generate|prompts|[^/]+/reprocess)))$`),
	regexp.MustCompile(`^/api/ecommerce/(projects/[^/]+/tasks|creative-directions)$`),
}

func isGenerationStart(path string) bool {
	for _, re := range generationStartPaths {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

type priceState struct {
	BillingEnabled bool   `json:"billingEnabled"`
	Epoch          int64  `json:"epoch"`
	Acked          bool   `json:"acked"`
	Version        string `json:"version"`
}

func (b *Bridge) readPriceState(c *gin.Context, ident Identity) (priceState, error) {
	l, ready := b.ledger()
	if !ready {
		return priceState{}, fmt.Errorf("ledger not ready")
	}
	var s priceState
	err := l.do(c.Request.Context(), http.MethodGet, "/huahua/price-state", ident.UserID, nil, &s)
	return s, err
}

// precheckStart 读不到状态时放行，由网关最终把关。
func (b *Bridge) precheckStart(c *gin.Context, ident Identity) bool {
	s, err := b.readPriceState(c, ident)
	if err != nil || !s.BillingEnabled || s.Acked {
		return false
	}
	abortPriceChanged(c, 0, "")
	return true
}

func (b *Bridge) servePriceState(c *gin.Context, ident Identity) {
	s, err := b.readPriceState(c, ident)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": http.StatusServiceUnavailable, "data": nil, "msg": "暂时读不到价格状态", "reason": ReasonLedgerUnavailable})
		return
	}
	ok(c, s)
}

func (b *Bridge) servePriceAck(c *gin.Context, ident Identity) {
	var in struct {
		Epoch int64 `json:"epoch"`
	}
	l, ready := b.ledger()
	if _, parsed := readJSONBody(c, &in); !parsed || !ready {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "data": nil, "msg": "确认没有成功，请重试"})
		return
	}
	var s priceState
	if err := l.do(c.Request.Context(), http.MethodPost, "/huahua/price-ack", ident.UserID, gin.H{"epoch": in.Epoch}, &s); err != nil {
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"code": http.StatusConflict, "data": nil, "msg": "确认没有成功：" + err.Error()})
		return
	}
	ok(c, s)
}
