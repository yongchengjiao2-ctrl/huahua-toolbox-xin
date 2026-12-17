package cutgw

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/sfxseed"
)

var ErrFrozenUnavailable = errors.New("快照账户或服务不可用")
var ErrFrozenRejected = errors.New("供应商拒绝请求")
var ErrFrozenResponse = errors.New("供应商响应无效或结果未确认")

// Resolve credentials only. Model selection, protocol, endpoint and parameters
// remain those from compilation, even if the route now names another model.
func (g *Gateway) frozenKey(r Route) (string, error) {
	u, err := url.Parse(r.BaseURL)
	if !g.TaskBillingEnabled() || err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" || r.BaseURL != r.SupplierID || !r.Enabled || r.CredentialVersion < 1 {
		return "", ErrFrozenUnavailable
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	d := g.store.accountData()
	for _, cur := range g.store.routes {
		if cur.ID != r.ID {
			continue
		}
		if !cur.Enabled || cur.CredentialBlocked || cur.BaseURL != r.BaseURL || cur.ChannelID != r.ChannelID || cur.UseChannelKey != r.UseChannelKey || cur.Provider != r.Provider || cur.Kind != r.Kind || cur.Capability != r.Capability || cur.Mode != r.Mode {
			return "", ErrFrozenUnavailable
		}
		sealed := cur.APIKey
		if cur.UseChannelKey {
			c, ok := d.shared(cur)
			if !ok {
				return "", ErrFrozenUnavailable
			}
			cur.Account = c.Account
			sealed = d.Keys[cur.ChannelID]
		}
		for _, ch := range d.Items {
			if ch.ID == r.ChannelID && (ch.Disabled || ch.BaseURL != r.BaseURL) {
				return "", ErrFrozenUnavailable
			}
		}
		if cur.Account != r.Account || !strings.HasPrefix(sealed, "enc:") || d.validatePublication(r) != nil {
			return "", ErrFrozenUnavailable
		}
		key, err := g.store.open(sealed)
		if err != nil || key == "" {
			return "", ErrFrozenUnavailable
		}
		return key, nil
	}
	return "", ErrFrozenUnavailable
}

func frozenChat(step FrozenStep, target FrozenTarget, in cutjob.Input, prior []string) []byte {
	system := step.Prompt
	switch step.FeatureID {
	case "cut.copywrite":
		system += "\n只返回粗剪 JSON 格式 {\"cuts\":[{\"mediaId\":\"素材ID\",\"inUs\":0,\"durationUs\":1000000}]}，按成片顺序排列，不要代码围栏。"
	case "cut.agent":
		system += "\n按剧本中的指令调整现有片段右边界。只返回 JSON {\"clipId\":\"片段ID\",\"toUs\":时间线微秒整数}。"
	}
	data, _ := json.Marshal(map[string]any{"script": in.Script, "sources": in.Sources, "clips": in.Clips, "prior": prior})
	var content any = string(data)
	if step.FeatureID == "cut.vision" {
		parts := []any{map[string]any{"type": "text", "text": string(data)}}
		for _, b := range in.Frames {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)}})
		}
		content = parts
	}
	obj := map[string]any{"model": target.Route.Model, "messages": []any{map[string]any{"role": "system", "content": system}, map[string]any{"role": "user", "content": content}}}
	if target.Protocol == "json" {
		obj["response_format"] = map[string]string{"type": "json_object"}
	}
	for k, v := range target.Parameters {
		if k == "temperature" || k == "max_tokens" {
			obj[k] = v
		}
	}
	b, _ := json.Marshal(obj)
	return b
}

// InvokeFrozen bypasses the gateway's independently billed HTTP handlers.
// The sole payment authorization is the caller's verified HH-26 reservation.
func (g *Gateway) InvokeFrozen(ctx context.Context, task string, step FrozenStep, t FrozenTarget, in cutjob.Input, prior []string, a *catalog.Attempt) (cutjob.Result, error) {
	r := t.Route
	out := cutjob.Result{Feature: step.FeatureID}
	key, err := g.frozenKey(r)
	if err != nil {
		return out, err
	}
	path, ct := "", "application/json"
	var body []byte
	switch t.Protocol {
	case "chat", "json":
		if r.Kind != KindChat {
			return out, ErrFrozenUnavailable
		}
		path = "/chat/completions"
		body = frozenChat(step, t, in, prior)
	case "transcriptions":
		if r.Kind != KindTranscription {
			return out, ErrFrozenUnavailable
		}
		path = "/audio/transcriptions"
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		_ = m.WriteField("model", r.Model)
		_ = m.WriteField("prompt", step.Prompt)
		_ = m.WriteField("response_format", "json")
		part, err := m.CreateFormFile("file", "project.wav")
		if err != nil {
			return out, ErrFrozenUnavailable
		}
		_, _ = part.Write(in.Audio)
		_ = m.Close()
		ct = m.FormDataContentType()
		body = buf.Bytes()
	case "speech":
		if r.Kind != KindSpeech {
			return out, ErrFrozenUnavailable
		}
		path = "/audio/speech"
		body, _ = json.Marshal(map[string]any{"model": r.Model, "voice": defaultStr(r.Voice, "alloy"), "input": in.Script, "instructions": step.Prompt, "response_format": "wav"})
	case "sfx":
		if !g.availableSFX(r) || r.Mode != "text" {
			return out, ErrFrozenUnavailable
		}
		spec := sfxseed.Input{BaseURL: r.BaseURL, APIKey: key, Model: r.Model, RequestID: fmt.Sprintf("%s_%d", task, a.Number), Mode: "text", Prompt: step.Prompt + "\n" + in.Script, DurationUs: in.Duration(), Tracks: 1}
		var res sfxseed.Result
		if r.BaseURL == mockURL && g.opt.AllowMockSFX {
			res = mockAudio(spec)
		} else {
			res, err = sfxseed.Submit(ctx, spec)
		}
		a.ProviderID = res.JobID
		a.ResponseDigest = cutjob.Hash(res)
		if err != nil || res.Status != "ready" || len(res.Outputs) != 1 {
			return out, ErrFrozenResponse
		}
		out.Audio, err = base64.StdEncoding.DecodeString(res.Outputs[0].DataBase64)
		if err != nil || wavDuration(out.Audio) <= 0 || wavDuration(out.Audio) > 60000000 {
			return out, ErrFrozenResponse
		}
		return out, nil
	default:
		return out, ErrFrozenUnavailable
	}
	resp, err := g.upstream(ctx, r, key, path, ct, body)
	if err != nil {
		return out, ErrFrozenResponse
	}
	defer resp.Body.Close()
	a.HTTP = resp.StatusCode
	a.ProviderID = resp.Header.Get("X-Request-ID")
	b, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	a.ResponseDigest = fmt.Sprintf("%x", sha256.Sum256(b))
	if err != nil || len(b) > 16<<20 {
		return out, ErrFrozenResponse
	}
	switch a.HTTP {
	case 400, 401, 403, 404, 429:
		return out, ErrFrozenRejected
	}
	if a.HTTP/100 != 2 {
		return out, ErrFrozenResponse
	}
	if r.Kind == KindSpeech {
		if wavDuration(b) <= 0 {
			return out, ErrFrozenResponse
		}
		out.Audio = b
		return out, nil
	}
	var parsed struct {
		ID, Model, Text string
		Choices         []struct{ Message struct{ Content string } }
	}
	if json.Unmarshal(b, &parsed) != nil {
		return out, ErrFrozenResponse
	}
	a.ReportedModel = parsed.Model
	if parsed.ID != "" {
		a.ProviderID = parsed.ID
	}
	if r.Kind == KindChat {
		if len(parsed.Choices) == 0 {
			return out, ErrFrozenResponse
		}
		parsed.Text = parsed.Choices[0].Message.Content
	}
	text := strings.TrimSpace(parsed.Text)
	if text == "" || len(text) > 65536 || strings.Contains(text, key) || strings.Contains(text, step.Prompt) {
		return out, ErrFrozenResponse
	}
	if step.FeatureID == "cut.copywrite" || step.FeatureID == "cut.agent" {
		var edit cutjob.Edit
		if json.Unmarshal([]byte(text), &edit) != nil || !edit.Valid(in, step.FeatureID) {
			return out, ErrFrozenResponse
		}
		out.Edit = &edit
	} else {
		out.Text = text
	}
	return out, nil
}
