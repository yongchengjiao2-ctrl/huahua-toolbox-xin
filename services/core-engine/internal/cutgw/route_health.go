package cutgw

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

// The stored fingerprint and operator scope are never returned to a browser.
type healthRecord struct {
	Fingerprint string    `json:"fingerprint"`
	Operator    string    `json:"operator,omitempty"`
	Row         healthRow `json:"row"`
}
type healthRow struct {
	Configuration string   `json:"configuration"`
	Issues        []string `json:"issues"`
	References    []string `json:"references"`
	Enabled       bool     `json:"enabled"`
	Locked        bool     `json:"locked"`
	Credential    string   `json:"credential"`

	ID          string    `json:"id"`
	FeatureID   string    `json:"featureId"`
	Model       string    `json:"model"`
	Directory   string    `json:"directory"`
	Auth        string    `json:"auth"`
	Permission  string    `json:"permission"`
	Protocol    string    `json:"protocol"`
	TrialAt     string    `json:"trialAt,omitempty"`
	Trial       string    `json:"trial"`
	LastError   string    `json:"lastError"`
	CheckedAt   time.Time `json:"checkedAt"`
	MS          int64     `json:"ms"`
	Supported   bool      `json:"supported"`
	CanAuth     bool      `json:"canAuth"`
	TrialBlock  string    `json:"trialBlock"`
	PriceMicros int64     `json:"priceMicros"`
	Ticket      string    `json:"ticket,omitempty"`
}
type probeInput struct {
	ID          string `json:"routeId"`
	Level       string `json:"level"`
	Confirmed   bool   `json:"confirmed"`
	Ticket      string `json:"ticket"`
	PriceMicros int64  `json:"priceMicros"`
}

func probeHost(base string) bool {
	switch base {
	case a6Base, "https://api.a6api.vip/v1", seedURL, "https://api.openai.com/v1":
		return true
	}
	return false
}

func (g *Gateway) healthState(d channelFile, r Route, uid string) (healthRecord, string) {
	sealed := r.APIKey
	if r.UseChannelKey {
		c, ok := d.shared(r)
		r.Account = c.Account
		sealed = ""
		if ok {
			sealed = d.Keys[c.ID]
		}
	}
	validation := d.validatePublication(r)
	valid := validation == nil
	// A plain chat reply does not prove structured JSON or vision support.
	textTrial := r.Kind == KindChat && r.Capability != "vision" && r.Unit == UnitCall
	var configured *ChannelModel
	for _, ch := range d.Items {
		if ch.BaseURL != r.BaseURL || r.ChannelID != "" && ch.ID != r.ChannelID {
			continue
		}
		for i := range ch.Models {
			m := &ch.Models[i]
			if m.ID != r.Model {
				continue
			}
			configured = m
			if m.Protocol != "chat" {
				textTrial = false
			}
			if limit, ok := m.Ranges["max_tokens"]; ok && (limit.Min > 8 || limit.Max < 8) {
				textTrial = false
			}
		}
	}
	raw, _ := json.Marshal([]any{r, sealed, valid, configured, textTrial})
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(raw))
	record := d.Health[r.ID]
	if record.Fingerprint != fingerprint {
		record = healthRecord{Fingerprint: fingerprint, Row: healthRow{ID: r.ID, Model: r.Model, FeatureID: catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode), Directory: "未检测", Auth: "未检测", Permission: "未检测", Protocol: "未实测", Trial: "未试运行", PriceMicros: r.priceMicros()}}
	}
	row := &record.Row
	row.Supported = probeHost(r.BaseURL)
	row.CanAuth = row.Supported && sealed != "" && !g.legacyLocked() && !g.opt.Preview
	// Older snapshots conflated anonymous probe support with provider capability.
	if row.Auth == "锁定，未检测" || row.Auth == "缺少可用凭据" {
		row.Auth = "未检测"
	}
	row.Enabled = r.Enabled
	row.Locked = g.legacyLocked() || g.opt.Preview
	row.References = []string{}
	for _, wf := range d.Workflows {
		for _, step := range wf.Steps {
			role := ""
			if step.Primary.RouteID == r.ID {
				role = "主用"
			} else if step.Backup != nil && step.Backup.RouteID == r.ID {
				role = "备用"
			}
			if role != "" {
				row.References = append(row.References, wf.FeatureID+" / "+wf.PlanID+" · "+step.ID+" "+role)
			}
		}
	}
	row.Issues = []string{}
	u, err := url.Parse(r.BaseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || sensitiveHeader.MatchString(u.Path) {
		row.Issues = append(row.Issues, "请使用不含凭据、参数的 HTTPS 地址")
	}
	if strings.TrimSpace(r.Model) == "" {
		row.Issues = append(row.Issues, "未填写模型 ID")
	}
	if !validKind(r.Kind) || r.Kind == KindSFX && !validSFXRoute(r) {
		row.Issues = append(row.Issues, "请核对服务协议与模型地址")
	}
	if r.Kind == KindSFX && r.Mode == "video" && r.BaseURL == seedURL && !g.SoundVideoReady(r) {
		row.Issues = append(row.Issues, "视频配声需启用私有暂存，请核对地址、授权与存储桶")
	}
	if validation != nil {
		row.Issues = append(row.Issues, validation.Error())
	}
	if row.PriceMicros <= 0 {
		row.Issues = append(row.Issues, "请配置正数单价")
	}
	row.Credential = "已配置，未经本地验证"
	if sealed == "" {
		row.Credential = "未配置密钥"
		if r.UseChannelKey {
			c, _ := d.shared(r)
			switch {
			case c.ID == "":
				row.Credential = "引用渠道不存在或地址不匹配"
			case c.Disabled:
				row.Credential = "引用渠道已停用"
			default:
				row.Credential = "引用渠道未配置有效密钥"
			}
		}
		row.Issues = append(row.Issues, row.Credential)
	}
	row.Configuration = "本地配置检查通过，未验证调用"
	if len(row.Issues) > 0 {
		row.Configuration = "本地配置待完善"
	}
	if !row.Supported {
		row.Directory = "仅本地校验，未开放在线探测"
		row.Auth, row.Permission, row.Protocol = "未检测", "未检测", "未实测"
	}
	if record.Operator != uid || time.Since(row.CheckedAt) > 5*time.Minute {
		row.Ticket = ""
	}
	switch {
	case !r.Enabled:
		row.TrialBlock = "服务已停用，请核对配置后手动启用"
	case !row.Supported:
		row.TrialBlock = "该地址仅允许本地校验，未验证上游"
	case !textTrial:
		row.TrialBlock = "暂不支持此协议试运行"
	case g.legacyLocked() || g.opt.Preview:
		row.TrialBlock = "收费还没开放，或正处于预览模式"
	case len(row.Issues) > 0:
		row.TrialBlock = "请先完善本地配置"
	case g.opt.Billing == nil || row.PriceMicros <= 0:
		row.TrialBlock = "计费不可用"
	case row.Ticket == "":
		row.TrialBlock = "需先确认鉴权并匹配模型"
	default:
		row.TrialBlock = ""
	}
	return record, sealed
}

// healthAccess serializes configuration snapshots and consumes the one-use
// trial confirmation before any network I/O. Commit only to the original route.
func (g *Gateway) healthAccess(w http.ResponseWriter, uid string, in probeInput, commit *healthRecord) (Route, healthRecord, string, bool) {
	channelMu.Lock()
	defer channelMu.Unlock()
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	d, err := readChannels(path)
	fail := func(code int, msg string) (Route, healthRecord, string, bool) {
		apiError(w, code, "health", msg)
		return Route{}, healthRecord{}, "", false
	}
	if err != nil {
		return fail(500, "检测记录读取失败")
	}
	if in.ID == "" {
		rows := []healthRow{}
		for _, r := range g.store.routes {
			record, _ := g.healthState(d, r, uid)
			rows = append(rows, record.Row)
		}
		writeJSON(w, 200, map[string]any{"items": rows, "readOnly": g.MCPOnly()})
		return Route{}, healthRecord{}, "", false
	}
	i := slices.IndexFunc(g.store.routes, func(r Route) bool { return r.ID == in.ID })
	if i < 0 {
		return fail(404, "服务不存在")
	}
	rt := g.store.routes[i]
	record, sealed := g.healthState(d, rt, uid)
	rt.APIKey = ""
	save := func(v healthRecord) bool {
		if d.Health == nil {
			d.Health = map[string]healthRecord{}
		}
		d.Health[in.ID] = v
		return saveChannels(path, d) == nil
	}
	if commit != nil {
		if record.Fingerprint != commit.Fingerprint || record.Row.CheckedAt.After(commit.Row.CheckedAt) {
			return fail(409, "配置或记录已更新，结果未覆盖，请核对操作记录")
		}
		if !save(*commit) {
			return fail(500, "检测记录保存失败，请核对操作记录")
		}
		final, _ := g.healthState(d, g.store.routes[i], uid)
		writeJSON(w, 200, final.Row)
		return Route{}, healthRecord{}, "", false
	}
	if in.Level == "local" {
		// Read-only validation must never decrypt credentials, mutate trial tickets or call a provider.
		writeJSON(w, 200, record.Row)
		return Route{}, healthRecord{}, "", false
	}
	if !record.Row.Supported {
		return fail(400, "该地址未开放在线探测，请使用本地校验")
	}
	var key string
	if in.Level != "directory" {
		if !in.Confirmed || !record.Row.CanAuth {
			return fail(403, "需要明确授权、有效凭据且计费未锁定")
		}
		key, err = g.store.open(sealed)
		if err != nil || key == "" {
			return fail(400, "凭据不可用")
		}
	}
	if in.Level == "trial" {
		if record.Row.TrialBlock != "" || record.Row.Ticket == "" || in.Ticket != record.Row.Ticket || in.PriceMicros != record.Row.PriceMicros {
			return fail(409, "试运行未确认、资格过期或价格变更，请重新鉴权")
		}
		record.Row.Ticket = ""
		if !save(record) {
			return fail(500, "无法登记试运行，未发送请求")
		}
	}
	return rt, record, key, true
}

func (g *Gateway) routeHealth(w http.ResponseWriter, r *http.Request, uid string) {
	w.Header().Set("Cache-Control", "no-store")
	var in probeInput
	if r.Method == "GET" {
		g.healthAccess(w, uid, in, nil)
		return
	}
	if r.Method != "POST" {
		apiError(w, 405, "method", "不支持此操作")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.ID == "" {
		apiError(w, 400, "input", "请指定已保存的服务")
		return
	}
	if in.Level == "" {
		in.Level = "directory"
	}
	if !slices.Contains([]string{"local", "directory", "permission", "trial"}, in.Level) {
		apiError(w, 400, "level", "检测级别无效")
		return
	}
	rt, state, key, ok := g.healthAccess(w, uid, in, nil)
	if !ok {
		return
	}
	row := &state.Row
	row.Ticket = ""
	state.Operator = ""
	var c *charge
	if in.Level == "trial" {
		c, ok = g.reserve(w, uid, "", rt, 1)
		if !ok {
			return
		}
	}
	start := time.Now()
	row.CheckedAt = start.UTC()
	msg := g.probe(r.Context(), rt, key, in.Level, row)
	row.MS = time.Since(start).Milliseconds()
	row.LastError = msg
	if c != nil {
		if msg != "" {
			c.refund("管理员试运行失败")
		} else {
			c.settle(1)
		}
		row.TrialAt = start.UTC().Format(time.RFC3339)
		row.Trial += " · " + c.status
		if c.billing == "pending" {
			row.LastError += " 请核对账单"
		}
	}
	if in.Level == "permission" && msg == "" {
		state.Operator = uid
		row.Ticket = randHex(16)
	}
	g.healthAccess(w, uid, in, &state)
}

// Only these fixed paths and this fixed small text request can leave the
// gateway. Never echo provider messages, generated text or transport errors.
func (g *Gateway) probe(ctx context.Context, r Route, key, level string, row *healthRow) string {
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if g.opt.Client != nil {
		client.Transport = g.opt.Client.Transport
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", r.BaseURL+"/models", nil)
	trial := level == "trial"
	if trial {
		payload, _ := json.Marshal(map[string]any{"model": r.Model, "messages": []map[string]string{{"role": "user", "content": "Reply OK"}}, "max_tokens": 8})
		req, _ = http.NewRequestWithContext(ctx, "POST", r.BaseURL+"/chat/completions", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		row.Trial = "失败"
		row.Protocol = "未验证"
	} else {
		if level == "directory" && row.Auth == "需鉴权" {
			row.Auth = "未检测"
		}
		row.Directory = "未连通"
		if level == "permission" {
			row.Auth = "未验证"
			row.Permission = "未验证"
		}
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := client.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return "请求超时"
		}
		return "连接失败"
	}
	defer res.Body.Close()
	status := fmt.Sprintf("HTTP %d", res.StatusCode)
	if !trial {
		row.Directory = status
	}
	if res.StatusCode != 200 {
		switch res.StatusCode {
		case 401, 403:
			if key == "" {
				row.Auth = "需鉴权"
				if res.StatusCode == 403 {
					return status + " · 匿名访问受限，未验证模型权限"
				}
				return status + " · 目录需要鉴权，本次未发送密钥"
			}
			if res.StatusCode == 403 {
				row.Auth = "未确认"
				row.Permission = "访问被拒绝"
				return status + " · 请核对账号与接口权限"
			}
			row.Auth = "拒绝"
			row.Permission = "未确认"
			return status + " · 凭据未被接受，请核对密钥及有效期"
		case 404:
			return status + " · 接口或模型不存在"
		default:
			return status + " · 请求未成功"
		}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "响应读取失败"
	}
	if trial {
		var reply struct {
			Model   string
			Choices []struct{ Message struct{ Content string } }
		}
		if json.Unmarshal(b, &reply) != nil || len(reply.Choices) == 0 || strings.TrimSpace(reply.Choices[0].Message.Content) == "" {
			row.Protocol = "响应不匹配"
			return "未返回有效的对话结果"
		}
		if reply.Model != "" && reply.Model != r.Model {
			row.Protocol = "模型不匹配"
			return "响应模型不匹配"
		}
		row.Protocol = "对话响应通过"
		row.Trial = "生成成功"
		row.Auth = "已通过"
		row.Permission = "调用通过"
		return ""
	}
	var list struct{ Data []struct{ ID string } }
	if json.Unmarshal(b, &list) != nil || list.Data == nil {
		return "目录响应格式不匹配"
	}
	row.Directory = "可达 · HTTP 200"
	if key != "" {
		row.Auth = "凭据请求成功"
	}
	if !slices.ContainsFunc(list.Data, func(v struct{ ID string }) bool { return v.ID == r.Model }) {
		if key != "" {
			row.Permission = "模型不匹配"
		}
		return "目录未列出所选模型"
	}
	if key != "" {
		row.Permission = "账号目录已列出"
	}
	return ""
}
