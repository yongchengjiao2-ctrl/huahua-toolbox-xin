package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// HC-17：引擎的 huahua-sync 即使个别模型没写进去也返回 HTTP 200，失败项放在 data.failed 里
// （每条是「modelKey：原因」）。这里把它解析出来，站长后台和画布运维据此显示失败数量和原因。

// canvasSyncFailure 是一个没有同步成功的模型。
type canvasSyncFailure struct {
	ModelKey string `json:"modelKey"`
	Reason   string `json:"reason"`
}

const (
	canvasSyncResponseLimit = 1 << 20
	canvasSyncMaxFailures   = 200
)

// parseCanvasSyncFailures 从引擎返回体里取失败列表；总数单独返回（列表最多保留 200 条）。
// 引擎返回 200 但内容读不懂时报错，不能当作成功。
func parseCanvasSyncFailures(body []byte) ([]canvasSyncFailure, int, error) {
	var parsed struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Failed []string `json:"failed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, 0, fmt.Errorf("画布引擎的同步结果读不懂：%w", err)
	}
	if parsed.Code != nil && *parsed.Code != 0 {
		return nil, 0, fmt.Errorf("画布引擎返回错误 %d：%s", *parsed.Code, parsed.Msg)
	}
	out := make([]canvasSyncFailure, 0, len(parsed.Data.Failed))
	for _, line := range parsed.Data.Failed {
		if len(out) >= canvasSyncMaxFailures {
			break
		}
		key, reason, found := strings.Cut(line, "：")
		if !found {
			key, reason = "", line
		}
		out = append(out, canvasSyncFailure{ModelKey: strings.TrimSpace(key), Reason: strings.TrimSpace(reason)})
	}
	return out, len(parsed.Data.Failed), nil
}

// clampBytes 截断过长的引擎错误原文（按字节，去掉截断处的半个字符）。
func clampBytes(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return strings.ToValidUTF8(value[:max], "")
}

// canvasSyncDoneMessage 是「立即同步」成功送达后的提示：有失败项时说清楚数量。
func canvasSyncDoneMessage() string {
	if mgr := currentYingceSidecar(); mgr != nil {
		if st, _ := mgr.SyncStatus(); st.LastFailedCount > 0 {
			return fmt.Sprintf("已同步给画布引擎，但有 %d 个模型没有同步成功", st.LastFailedCount)
		}
	}
	return "已同步给画布引擎"
}

// serveCanvasOpsSync 给画布里的「画布运维」用的同步状态与立即同步（GET 状态 / POST 同步）。
// 由 core-engine 直接回答，不进引擎；调用方必须已确认 isAdmin。返回 true 表示请求已处理。
func (m *yingceSidecarManager) serveCanvasOpsSync(w http.ResponseWriter, r *http.Request, apiSub string) bool {
	if apiSub != "/admin/huahua-sync" {
		return false
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "msg": "ok", "data": canvasSyncStatusPayload()})
	case http.MethodPost:
		err := m.TriggerSync(resolveCoreLoopbackOrigin(r), "manual")
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, map[string]any{"code": 0, "msg": canvasSyncDoneMessage(), "data": canvasSyncStatusPayload()})
		case errors.Is(err, errCanvasEngineNotRunning):
			writeJSON(w, http.StatusOK, map[string]any{"code": 0, "msg": err.Error(), "data": canvasSyncStatusPayload()})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]any{"code": http.StatusBadGateway, "msg": "同步失败：" + err.Error(), "data": canvasSyncStatusPayload()})
		}
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"code": http.StatusMethodNotAllowed, "msg": "只支持 GET / POST", "data": nil})
	}
	return true
}
