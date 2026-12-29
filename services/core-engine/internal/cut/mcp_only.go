package cut

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
)

// A release policy, never an environment, cached catalog or account setting.
const mcpOnlyRelease = true

// cloudLocked 是所有云端入口的唯一判断。cloudFixture 只有 _test.go 会置真，
// 正式代码里没有赋值的地方，由 TestCloudLockCannotBeOpened 把守。
func (e *Engine) cloudLocked() bool { return mcpOnlyRelease && (e == nil || !e.cloudFixture) }

var errMCPOnly = errors.New("此版本仅开放本机 MCP 剪辑，不支持云端 AI 和扣费")

type disabledCutTransport struct{}

func (disabledCutTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, errMCPOnly }

// Match the registered pattern after authentication, not the incoming escaped URL.
// Old workspaces still request catalog and queue snapshots during startup.
func (s *Server) localReleaseRoute(pattern string, w http.ResponseWriter) bool {
	switch pattern {
	case "GET /api/cut/ai/catalog":
		out := lockedCatalog()
		for _, cap := range s.E.AI.localCatalog().Capabilities {
			if cap.ID != "scenes" {
				continue
			}
			for _, svc := range cap.Services {
				if svc.ID == "scenes.local" && svc.Local && !svc.Cloud {
					cap.Services = []AIService{svc}
					out.Capabilities = append(out.Capabilities, cap)
				}
			}
		}
		writeJSON(w, 200, out)
		return true
	case "GET /api/cut/ai/tasks", "GET /api/cut/ai/tasks/{id}", "POST /api/cut/ai/tasks":
		return false
	case "GET /api/cut/agent/runs":
		writeJSON(w, 200, map[string]any{"runs": []any{}})
		return true
	case "GET /api/cut/cloud":
		writeJSON(w, 200, s.E.AI.toolboxIdentity())
		return true
	}
	_, path, _ := strings.Cut(pattern, " /api/cut/")
	for _, prefix := range []string{"cloud/", "agent/", "ai/", "task-", "sfx/jobs", "sfx/requests/", "sfx/quote", "sfx/vision-quote", "sfx/design/quote"} {
		if strings.HasPrefix(path, prefix) {
			return denyCutRequest(w)
		}
	}
	switch pattern {
	case "POST /api/cut/projects/{id}/chat", "POST /api/cut/projects/{id}/local-edit":
		return denyCutRequest(w)
	}
	return false
}

func denyCutRequest(w http.ResponseWriter) bool {
	writeJSON(w, http.StatusForbidden, map[string]string{"code": "mcp_only", "error": errMCPOnly.Error()})
	return true
}

func lockedCatalog() *AICatalog {
	return &AICatalog{Version: "builtin", Source: "builtin", RuntimeMode: "off", BillingLocked: true, Offline: true, Groups: []AIGroup{}, Capabilities: []AICapability{}}
}
func (h *AIHub) localCatalog() *AICatalog {
	out := lockedCatalog()
	base := BuiltinCatalog()
	out.Groups = base.Groups
	for _, c := range base.Capabilities {
		keep := c.Services[:0]
		for _, svc := range c.Services {
			if svc.Local && !svc.Cloud && svc.Skill == "" {
				keep = append(keep, svc)
			}
		}
		if len(keep) > 0 {
			c.Services = keep
			out.Capabilities = append(out.Capabilities, c)
		}
	}
	return h.decorate(out)
}

// Consume the existing one-shot desktop handoff. The sound design link
// and the independent dialog client each accept a verified handoff only for their own endpoints.
// The toolbox remains the only authority for login, logout and account state.
func (h *AIHub) toolboxIdentity() CloudState {
	h.mu.Lock()
	defer h.mu.Unlock()
	path := h.toolboxSessionPath()
	if _, err := os.Lstat(path); err == nil && !ownFile(path) {
		h.dialogSession = soundSession{}
		_ = os.Remove(path)
	} else if raw, err := os.ReadFile(path); err == nil {
		h.dialogSession = parseToolboxLogin(raw)
		if h.e.Sound != nil {
			h.e.Sound.link.handoff(raw)
		}
		_ = os.Remove(path)
		var info struct {
			User *struct{ Username, DisplayName string }
		}
		h.synced = true
		h.toolboxUser = nil
		if json.Unmarshal(raw, &info) == nil && info.User != nil && info.User.Username != "" {
			h.toolboxUser = &CloudUser{Username: info.User.Username, DisplayName: info.User.DisplayName}
		}
	}
	return CloudState{Toolbox: h.synced, ToolboxUser: h.toolboxUser}
}

func localSceneRequest(capability, service string, input json.RawMessage) bool {
	if capability != "scenes" || service != "scenes.local" {
		return false
	}
	if len(input) == 0 {
		return true
	}
	var args struct {
		ClipIDs   []string `json:"clipIds"`
		Threshold float64  `json:"threshold"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(input)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&args) == nil && args.Threshold >= 0 && args.Threshold <= 1
}
