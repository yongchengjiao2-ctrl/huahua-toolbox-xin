package cut

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 就地充值（UI-03b）：花花剪辑界面拿不到云端令牌，这里只做转发。
// 不加任何计费逻辑：价格、渠道、订单状态、入账全部以云端返回为准。

// cloudMembership 透传云端 membership/state 里购买需要的字段。
type cloudMembership struct {
	Products         json.RawMessage `json:"products"`
	Providers        json.RawMessage `json:"providers"`
	RechargeSettings json.RawMessage `json:"rechargeSettings"`
	SandboxEnabled   bool            `json:"sandboxEnabled"`
	Scale            json.RawMessage `json:"scale,omitempty"`
}

func (h *AIHub) CloudMembership(ctx context.Context) (*cloudMembership, error) {
	var out cloudMembership
	if err := h.cloudJSON(ctx, http.MethodGet, "/api/v1/membership/state", nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

// cloudOrderInput 是下单请求；userId 不转发，由云端按令牌确定。
type cloudOrderInput struct {
	ProductID  string `json:"productId"`
	Provider   string `json:"provider"`
	SubPayType string `json:"subPayType,omitempty"`
	RequestID  string `json:"requestId,omitempty"`
}

func (h *AIHub) CloudCreateOrder(ctx context.Context, in cloudOrderInput) (json.RawMessage, error) {
	in.ProductID, in.Provider = strings.TrimSpace(in.ProductID), strings.TrimSpace(in.Provider)
	if in.ProductID == "" || in.Provider == "" {
		return nil, errors.New("请选择套餐和收款方式")
	}
	var out json.RawMessage
	if err := h.cloudJSON(ctx, http.MethodPost, "/api/v1/membership/order/create", in, &out, nil); err != nil {
		return nil, err
	}
	h.noteOrder(out)
	return out, nil
}

// CloudOrder 查订单；sync 为真时让云端主动向渠道查单（POST …/sync）。
func (h *AIHub) CloudOrder(ctx context.Context, id string, sync bool) (json.RawMessage, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少订单号")
	}
	path := "/api/v1/payment/orders/" + url.PathEscape(id)
	method := http.MethodGet
	var in any
	if sync {
		path, method, in = path+"/sync", http.MethodPost, map[string]any{}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out json.RawMessage
	if err := h.cloudJSON(ctx, method, path, in, &out, nil); err != nil {
		return nil, err
	}
	h.noteOrder(out)
	return out, nil
}

// noteOrder：订单已到账时通知界面刷新顶栏积分（余额仍以云端 balance 为准）。
func (h *AIHub) noteOrder(raw json.RawMessage) {
	var o struct {
		Order struct {
			Status string `json:"status"`
		} `json:"order"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Order.Status == "credited" {
		h.invalidateBalance()
	}
}

// cloudFail：没有登录云端（或令牌失效）时返回 401；云端的 4xx 拒绝（如 403 无权）原样带回状态码和原因；其余 400。
func cloudFail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNeedLogin) {
		writeJSON(w, 401, map[string]string{"error": err.Error()})
		return
	}
	var up *cloudStatusError
	if errors.As(err, &up) && up.Status >= 400 && up.Status < 500 {
		writeJSON(w, up.Status, map[string]string{"error": up.Msg})
		return
	}
	fail(w, 400, err)
}

func cloudReply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		cloudFail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) registerCloudRecharge(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/cloud/membership", func(w http.ResponseWriter, r *http.Request) {
		m, err := s.E.AI.CloudMembership(r.Context())
		cloudReply(w, m, err)
	})
	api("GET /api/cut/cloud/wallet", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.E.AI.CloudWallet(r.Context())
		cloudReply(w, v, err)
	})
	api("POST /api/cut/cloud/orders", func(w http.ResponseWriter, r *http.Request) {
		var in cloudOrderInput
		if !readJSON(w, r, &in) {
			return
		}
		out, err := s.E.AI.CloudCreateOrder(r.Context(), in)
		cloudReply(w, out, err)
	})
	api("GET /api/cut/cloud/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("sync")
		out, err := s.E.AI.CloudOrder(r.Context(), r.PathValue("id"), q == "1" || strings.EqualFold(q, "true"))
		cloudReply(w, out, err)
	})
}
