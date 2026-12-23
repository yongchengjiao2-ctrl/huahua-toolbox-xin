package cutgw

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A probe really asks the model, with the stored key: can it see, can it call
// tools, does it stream. It costs the operator three tiny requests and never
// touches a user's points. The console says so before it starts.

type probeResult struct {
	OK     bool   `json:"ok"`
	Known  bool   `json:"known"` // false: could not be decided, for example no connection
	Detail string `json:"detail"`
}

type modelProbe struct {
	Model     string      `json:"model"`
	CheckedAt time.Time   `json:"checkedAt"`
	Vision    probeResult `json:"vision"`
	Tools     probeResult `json:"tools"`
	Stream    probeResult `json:"stream"`
	// A changed address or key makes the result worthless.
	BaseURL           string `json:"baseUrl"`
	CredentialVersion int64  `json:"credentialVersion"`
}

func probeKey(channel, model string) string { return channel + "/" + model }

// probeOf returns a result which still belongs to the current address and key.
func (d channelFile) probeOf(channel, model string) (modelProbe, bool) {
	p, ok := d.Probes[probeKey(channel, model)]
	if !ok {
		return p, false
	}
	for _, c := range d.Items {
		if c.ID == channel {
			return p, c.BaseURL == p.BaseURL && c.CredentialVersion == p.CredentialVersion
		}
	}
	return p, false
}

// blindModel explains why a tested model may not serve a Skill that looks at
// pictures. Models never tested are allowed.
func (d channelFile) blindModel(channel, model string) error {
	p, ok := d.probeOf(channel, model)
	if !ok || !p.Vision.Known || p.Vision.OK {
		return nil
	}
	name := model
	for _, c := range d.Items {
		for _, m := range c.Models {
			if c.ID == channel && m.ID == model && m.DisplayName != "" {
				name = m.DisplayName
			}
		}
	}
	return fmt.Errorf("「%s」测过不能看图（%s），这个 Skill 要看画面，请换一个能看图的模型", name, p.Vision.Detail)
}

var probeColors = []struct {
	c     color.RGBA
	words []string
}{
	{color.RGBA{220, 30, 30, 255}, []string{"红", "red"}},
	{color.RGBA{30, 170, 60, 255}, []string{"绿", "green"}},
	{color.RGBA{30, 70, 220, 255}, []string{"蓝", "blue"}},
	{color.RGBA{250, 215, 20, 255}, []string{"黄", "yellow"}},
}

func (g *Gateway) probeModel(w http.ResponseWriter, r *http.Request, id string) {
	var in struct {
		Model string `json:"model"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		apiError(w, 400, "invalid", "请选择模型")
		return
	}
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	channelMu.Lock()
	d, err := readChannels(path)
	channelMu.Unlock()
	if err != nil {
		apiError(w, 500, "channel_error", "无法读取渠道")
		return
	}
	i := slices.IndexFunc(d.Items, func(c Channel) bool { return c.ID == id })
	if i < 0 {
		apiError(w, 404, "channel_missing", "渠道不存在，请先保存")
		return
	}
	c := d.Items[i]
	k := slices.IndexFunc(c.Models, func(m ChannelModel) bool { return m.ID == in.Model })
	switch {
	case k < 0:
		apiError(w, 404, "model_missing", "请先保存渠道，再测试这个模型")
		return
	case c.Models[k].Kind != "text":
		apiError(w, 400, "model_kind", "只有对话模型需要测试看图和工具调用")
		return
	case c.Disabled:
		apiError(w, 409, "channel_disabled", "渠道已停用")
		return
	case d.Keys[id] == "":
		apiError(w, 409, "channel_key", "请先填写并保存密钥")
		return
	}
	key, err := g.store.open(d.Keys[id])
	if err != nil || key == "" {
		apiError(w, 409, "channel_key", "密钥无法读取，请重新填写")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	route := Route{BaseURL: c.BaseURL, Model: in.Model, Kind: KindChat}
	out := modelProbe{Model: in.Model, CheckedAt: time.Now().UTC(), BaseURL: c.BaseURL, CredentialVersion: c.CredentialVersion}
	// Independent questions, asked side by side.
	done := make(chan struct{}, 3)
	for _, f := range []func(){
		func() { out.Vision = g.probeVision(ctx, route, key) },
		func() { out.Tools = g.probeTools(ctx, route, key) },
		func() { out.Stream = g.probeStream(ctx, route, key) },
	} {
		go func() { f(); done <- struct{}{} }()
	}
	for range 3 {
		<-done
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	if d, err = readChannels(path); err != nil {
		apiError(w, 500, "channel_error", "无法读取渠道")
		return
	}
	if d.Probes == nil {
		d.Probes = map[string]modelProbe{}
	}
	d.Probes[probeKey(id, in.Model)] = out
	if saveChannels(path, d) != nil {
		apiError(w, 500, "channel_error", "测试做完了，但结果没有保存下来")
		return
	}
	writeJSON(w, 200, out)
}

func (g *Gateway) ask(ctx context.Context, rt Route, key string, body map[string]any) (status int, ctype string, data []byte, err error) {
	body["model"] = rt.Model
	raw, _ := json.Marshal(body)
	resp, err := g.upstream(ctx, rt, key, "/chat/completions", "application/json", raw)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, resp.Header.Get("Content-Type"), data, err
}

// refusal names a failure without quoting the provider, whose text may carry
// addresses or keys. known is false when it says nothing about the model.
func probeRefusal(status int, err error) (string, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "等了三分钟没有回答", false
	case err != nil:
		return "连不上接口，请检查地址", false
	case status == 401 || status == 403:
		return "密钥无效，或没有这个模型的权限", false
	case status == 402:
		return "供应商账户余额不足", false
	case status == 404:
		return "接口或模型名称不对", false
	case status == 429:
		return "请求太频繁，请稍后再测", false
	case status >= 500:
		return "模型服务暂时用不了，请稍后再测", false
	}
	return fmt.Sprintf("接口拒绝了请求（HTTP %d）", status), true
}

func probeText(data []byte) (string, []agentToolDelta) {
	var v agentChunk
	if json.Unmarshal(data, &v) != nil || len(v.Choices) == 0 {
		return "", nil
	}
	return looseText(v.Choices[0].Message.Content), v.Choices[0].Message.Calls
}

func (g *Gateway) probeVision(ctx context.Context, rt Route, key string) probeResult {
	want := probeColors[rand.IntN(len(probeColors))]
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	draw.Draw(img, img.Bounds(), image.NewUniform(want.c), image.Point{}, draw.Src)
	var pic bytes.Buffer
	_ = jpeg.Encode(&pic, img, nil)
	status, _, data, err := g.ask(ctx, rt, key, map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "这张图是什么颜色？从红、绿、蓝、黄里选一个，只回答颜色。看不到图就回答「看不到」。"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())}},
	}}}})
	if err != nil || status/100 != 2 {
		text, known := probeRefusal(status, err)
		if known {
			text = "不接受图片，" + text
		}
		return probeResult{Known: known, Detail: text}
	}
	text, _ := probeText(data)
	low := strings.ToLower(text)
	hit := func(words []string) bool {
		return slices.ContainsFunc(words, func(s string) bool { return strings.Contains(low, s) })
	}
	others := 0
	for _, c := range probeColors {
		if hit(c.words) {
			others++
		}
	}
	switch {
	case strings.TrimSpace(text) == "":
		return probeResult{Detail: "收下了图片，但没有回答，请再测一次"}
	case hit(want.words) && others == 1:
		return probeResult{OK: true, Known: true, Detail: "看图说对了颜色"}
	}
	return probeResult{Known: true, Detail: "收下了图片，但说不出是什么颜色，应该没有真的看图"}
}

func (g *Gateway) probeTools(ctx context.Context, rt Route, key string) probeResult {
	status, _, data, err := g.ask(ctx, rt, key, map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "请调用工具 report_length，把 seconds 填成 7。不要直接回答。"}},
		"tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "report_length", "description": "报告时长",
			"parameters": map[string]any{"type": "object", "properties": map[string]any{"seconds": map[string]any{"type": "number"}}, "required": []string{"seconds"}}}}},
		"tool_choice": "auto",
	})
	const instead = "。仍可用于 Skill，会改用文字方式下达剪辑步骤，但不如支持工具调用的模型稳"
	if err != nil || status/100 != 2 {
		text, known := probeRefusal(status, err)
		if known {
			text = "不接受工具定义" + instead
		}
		return probeResult{Known: known, Detail: text}
	}
	if _, calls := probeText(data); len(calls) > 0 && calls[0].Function.Name == "report_length" {
		return probeResult{OK: true, Known: true, Detail: "按要求调用了工具"}
	}
	return probeResult{Known: true, Detail: "没有调用工具，只回了文字" + instead}
}

func (g *Gateway) probeStream(ctx context.Context, rt Route, key string) probeResult {
	status, ctype, data, err := g.ask(ctx, rt, key, map[string]any{"stream": true, "messages": []any{map[string]any{"role": "user", "content": "从 1 数到 10，用空格隔开。"}}})
	const instead = "。仍可使用，只是回答要等全部写完才显示"
	if err != nil || status/100 != 2 {
		text, known := probeRefusal(status, err)
		if known {
			text = "不接受流式请求" + instead
		}
		return probeResult{Known: known, Detail: text}
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ctype)), "text/event-stream") && bytes.Contains(data, []byte("data:")) {
		return probeResult{OK: true, Known: true, Detail: "边写边返回"}
	}
	return probeResult{Known: true, Detail: "没有边写边返回" + instead}
}
