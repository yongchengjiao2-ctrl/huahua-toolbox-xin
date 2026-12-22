package cut

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// 订单上的用户动作（UI-03b 方案 A，等总控裁定）：只转发，不改计费和账本。
// 没有这两步，后台「核实到账」（要求用户已申报）和沙盒入账都无法从剪辑里走通。

// CloudOrderAction 转发订单上的用户动作：
// report / cancel → membership/order/manual（人工转账申报、取消）；
// confirm → membership/order/confirm（沙盒入账，云端只在测试支付开启时、且仅管理员可用）。
func (h *AIHub) CloudOrderAction(ctx context.Context, id, action string) (json.RawMessage, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少订单号")
	}
	var path string
	var in any
	switch action {
	case "report", "cancel":
		path, in = "/api/v1/membership/order/manual", map[string]string{"orderId": id, "action": action, "provider": "manual"}
	case "confirm":
		path, in = "/api/v1/membership/order/confirm", map[string]string{"orderId": id}
	default:
		return nil, errors.New("不支持的订单操作")
	}
	var out json.RawMessage
	if err := h.cloudJSON(ctx, http.MethodPost, path, in, &out, nil); err != nil {
		return nil, err
	}
	h.noteOrder(out)
	return out, nil
}

func (s *Server) registerCloudOrderActions(api func(string, http.HandlerFunc)) {
	api("POST /api/cut/cloud/orders/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.E.AI.CloudOrderAction(r.Context(), r.PathValue("id"), r.PathValue("action"))
		cloudReply(w, out, err)
	})
}
