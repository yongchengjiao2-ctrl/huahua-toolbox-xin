package cutgw

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
)

// No endpoint, credential, price or inferred provider is accepted from the picker.
type modelBinding struct {
	FeatureID  string  `json:"featureId"`
	RouteID    string  `json:"routeId"`
	ChannelID  string  `json:"channelId"`
	ChannelRev *int64  `json:"channelRev"`
	ModelID    string  `json:"modelId"`
	Name       string  `json:"name"`
	Voice      *string `json:"voice"`
	Enabled    *bool   `json:"enabled"`
}

func (g *Gateway) bindModel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPut {
		apiError(w, 405, "method", "仅支持 PUT")
		return
	}
	var req modelBinding
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		apiError(w, 400, "binding", "请只提交功能、模型和服务标识")
		return
	}
	route, err := g.store.bindModel(req)
	if err != nil {
		code := 400
		if errors.Is(err, catalog.ErrConflict) {
			code = 409
		}
		apiError(w, code, "binding", err.Error())
		return
	}
	if route.Enabled {
		adminaccess.StateDiff(r, "active")
	} else {
		adminaccess.StateDiff(r, "inactive")
	}
	target := StepTarget{RouteID: route.ID, AccountID: route.AccountID, SupplierID: route.SupplierID, Model: route.Model}
	view := struct {
		Route
		FeatureID string `json:"featureId"`
	}{route, req.FeatureID}
	writeJSON(w, 200, map[string]any{"featureId": req.FeatureID, "route": view, "target": target, "locked": g.opt.Locked, "notice": catalog.PublishIssue(req.FeatureID)})
}

func (s *Store) bindModel(req modelBinding) (Route, error) {
	fail := func(msg string) (Route, error) { return Route{}, errors.New(msg) }
	req.Name = strings.TrimSpace(req.Name)
	voice := ""
	if req.Voice != nil {
		voice = strings.TrimSpace(*req.Voice)
		if req.FeatureID != "cut.tts" || voice != "" && !a6Name.MatchString(voice) {
			return fail("请检查配音功能和音色 ID")
		}
	}
	matchesVoice := func(r Route) bool {
		return req.FeatureID != "cut.tts" || defaultStr(r.Voice, "alloy") == defaultStr(voice, "alloy")
	}
	if !workflowFeature(req.FeatureID) || len(req.Name) > 160 || strings.ContainsAny(req.Name, "\r\n") ||
		(req.ChannelID == "") != (req.ModelID == "") || req.RouteID == "" && req.ChannelID == "" || req.ChannelID == "" && req.ChannelRev != nil {
		return fail("请选择有效的功能、渠道和模型，或指定原服务")
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	routes := s.Routes()
	sameFeature := func(rt Route) bool {
		return catalog.CutFeatureID(defaultStr(rt.Capability, defaultCap(rt.Kind)), rt.Mode) == req.FeatureID
	}
	var rt Route
	if req.RouteID != "" {
		i := slices.IndexFunc(routes, func(r Route) bool { return r.ID == req.RouteID })
		if i < 0 || !sameFeature(routes[i]) {
			return fail("原服务不存在或不属于当前功能")
		}
		rt = routes[i]
		if req.Voice != nil && !matchesVoice(rt) {
			return fail("不同音色请单独创建绑定")
		}
		if req.Voice == nil {
			voice = rt.Voice
		}
	}
	if req.ChannelID != "" {
		d, err := readChannels(filepath.Join(filepath.Dir(s.path), "channels.json"))
		if err != nil {
			return fail("无法读取渠道配置")
		}
		i := slices.IndexFunc(d.Items, func(c Channel) bool { return c.ID == req.ChannelID })
		if i < 0 {
			return fail("渠道不存在")
		}
		ch := d.Items[i]
		if req.ChannelRev != nil && ch.Rev != *req.ChannelRev {
			return Route{}, catalog.ErrConflict
		}
		j := slices.IndexFunc(ch.Models, func(m ChannelModel) bool { return m.ID == req.ModelID })
		if j < 0 {
			return fail("模型不在所选渠道目录中")
		}
		m := ch.Models[j]
		if req.RouteID == "" {
			for _, v := range routes {
				if v.UseChannelKey && v.ChannelID == ch.ID && v.BaseURL == ch.BaseURL && v.Model == m.ID && sameFeature(v) && matchesVoice(v) {
					rt = v
					break
				}
			}
		}
		if rt.ID == "" {
			rt.ID = "bind." + digest([]string{req.FeatureID, ch.ID, m.ID, voice})[:32]
			rt.ManagedBinding = true
			// An earlier explicit rebind can leave the original ID in use.
			occupied := make(map[string]bool, len(routes))
			for _, r := range routes {
				occupied[r.ID] = true
			}
			for occupied[rt.ID] || s.archived[rt.ID] {
				rt.ID = "bind." + digest([]string{rt.ID})[:32]
			}
			rt.Name = defaultStr(m.DisplayName, m.ID)
		}
		changed := !rt.UseChannelKey || rt.ChannelID != ch.ID || rt.BaseURL != ch.BaseURL || rt.Model != m.ID
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: req.FeatureID}, false)[0]
		rt.ChannelID, rt.BaseURL, rt.Model, rt.UseChannelKey = ch.ID, ch.BaseURL, m.ID, true
		rt.Capability, rt.Mode = f.Capability, f.Mode
		switch f.Capability {
		case "copywrite", "agent", "translate", "title":
			rt.Kind, rt.Unit = KindChat, UnitCall
		case "vision":
			rt.Kind, rt.Unit = KindChat, UnitImage
		case "cover":
			rt.Kind, rt.Unit = KindImage, UnitImage
		case "tts":
			rt.Kind, rt.Unit = KindSpeech, UnitKChars
		case "asr":
			rt.Kind, rt.Unit = KindTranscription, UnitMinute
		case "sfx":
			rt.Kind, rt.Unit = KindSFX, UnitMinute
		default:
			return fail("此功能暂无可调用的协议")
		}
		if !m.matchesRoute(rt) {
			return fail("模型已停用、目录失效或协议与此功能不兼容")
		}
		if changed {
			rt.BasePrice, rt.Multiplier, rt.Price = m.BasePrice, m.Multiplier, m.BasePrice*m.Multiplier
			rt.Voice = voice
		}
		if rt.Provider == "a6" && ch.BaseURL != a6Base {
			return fail("专用 A6 连接不能改绑至其他地址，请新建功能绑定")
		}
		if rt.Provider == "" && rt.Kind == KindChat && ch.BaseURL == a6Base && req.RouteID == "" && changed {
			rt.Provider = "a6"
		}
	}
	if req.Name != "" {
		rt.Name = req.Name
	}
	rt.Enabled = req.Enabled == nil || *req.Enabled
	if rt.Kind == KindSpeech && req.Voice != nil {
		rt.Voice = voice
	}
	if rt.Enabled && (!externalChannel(rt.BaseURL) || rt.Price <= 0 || !a6Name.MatchString(rt.Model)) {
		return fail("启用服务需要有效的 HTTPS 地址、模型和单价")
	}
	return s.saveRouteLocked(rt, true)
}
