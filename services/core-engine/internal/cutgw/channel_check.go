package cutgw

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type channelCheck struct {
	DirectoryIDs    []string     `json:"directoryIds,omitempty"`
	Endpoint        string       `json:"endpoint"`
	OK              bool         `json:"ok"`
	CheckedAt       time.Time    `json:"checkedAt"`
	Authenticated   bool         `json:"authenticated"`
	InferenceTested bool         `json:"inferenceTested"`
	Message         string       `json:"message"`
	Count           int          `json:"count"`
	Models          []priceCheck `json:"models"`
}
type priceCheck struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Previous string `json:"previous"`
	Current  string `json:"current"`
}

// Compare the provider's published units only. They are not account-specific
// invoices and must never be converted to money or user credits here.
func publishedPrice(row map[string]any, group *float64) string {
	n, ok := row["quota_type"].(float64)
	if !ok {
		return ""
	}
	parts := []string{}
	switch n {
	case 0:
		if row["model_ratio"] == nil || row["completion_ratio"] == nil {
			return ""
		}
	case 1:
		if row["model_price"] == nil {
			return ""
		}
	default:
		return ""
	}
	for _, f := range [][2]string{{"model_price", "按次标价"}, {"model_ratio", "模型倍率"}, {"completion_ratio", "输出倍率"}, {"cache_ratio", "缓存读取"}, {"create_cache_ratio", "缓存写入"}, {"image_ratio", "图像"}, {"audio_ratio", "音频"}, {"audio_completion_ratio", "音频输出"}} {
		if n == 0 && f[0] == "model_price" || n == 1 && f[0] != "model_price" {
			continue
		}
		if raw := row[f[0]]; raw != nil {
			v, ok := raw.(float64)
			if !ok || v < 0 {
				return ""
			}
			parts = append(parts, fmt.Sprintf("%s %g", f[1], v))
		}
	}
	if group != nil {
		parts = append(parts, fmt.Sprintf("默认分组 %g", *group))
	}
	for _, f := range [][2]string{{"long_context_pricing", "长上下文"}, {"video_spec_prices", "视频规格"}} {
		if raw := row[f[0]]; raw != nil {
			b, _ := json.Marshal(raw)
			if len(b) > 160 {
				b = []byte(fmt.Sprintf("版本 %.8x", sha256.Sum256(b)))
			}
			parts = append(parts, f[1]+" "+string(b))
		}
	}
	return strings.Join(parts, " · ")
}

func checkPublicDirectory(ctx context.Context, client http.Client, c Channel, last channelCheck) (channelCheck, error) {
	result := channelCheck{OK: true, Message: "A6 公开目录已连接，未验证渠道密钥或推理，公开报价仅供参考", Models: []priceCheck{}}
	var catalog struct {
		Success *bool            `json:"success"`
		Data    []map[string]any `json:"data"`
		Group   struct {
			Default *float64 `json:"default"`
		} `json:"group_ratio"`
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := a6Call(ctx, client, "", "/api/pricing", nil, &catalog); err != nil {
		return channelCheck{}, err
	}
	quotes := map[string]string{}
	for _, row := range catalog.Data {
		id, _ := row["model_name"].(string)
		if !a6Name.MatchString(id) {
			continue
		}
		price := publishedPrice(row, catalog.Group.Default)
		if old, exists := quotes[id]; exists && old != price {
			price = ""
		}
		quotes[id] = price
	}
	if len(quotes) == 0 || catalog.Success != nil && !*catalog.Success {
		return channelCheck{}, errors.New("A6 未返回有效的公开目录")
	}
	result.Count = len(quotes)
	for id := range quotes {
		result.DirectoryIDs = append(result.DirectoryIDs, id)
	}
	slices.Sort(result.DirectoryIDs)
	baseline := map[string]string{}
	for _, m := range last.Models {
		baseline[m.ID] = m.Previous
	}
	for _, m := range c.Models {
		now, found := quotes[m.ID]
		check := priceCheck{ID: m.ID, Previous: baseline[m.ID], Current: now}
		switch {
		case !found:
			check.Status = "missing"
		case now == "":
			check.Status = "unknown"
		case check.Previous == "":
			check.Status = "baseline"
			check.Previous = now
		case check.Previous == now:
			check.Status = "stable"
		default:
			check.Status = "changed"
		}
		result.Models = append(result.Models, check)
	}
	result.CheckedAt = time.Now().UTC()
	return result, nil
}

func (g *Gateway) testChannel(w http.ResponseWriter, r *http.Request, id string, client http.Client) {
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	channelMu.Lock()
	data, err := readChannels(path)
	channelMu.Unlock()
	if err != nil {
		apiError(w, 500, "channel_error", "无法读取渠道")
		return
	}
	matches := func(c Channel) bool { return c.ID == id }
	i := slices.IndexFunc(data.Items, matches)
	if i < 0 {
		apiError(w, 404, "channel_missing", "渠道不存在")
		return
	}
	c, last := data.Items[i], data.Checks[id]
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	result := channelCheck{CheckedAt: time.Now().UTC(), Count: len(c.Models), Models: []priceCheck{}, Message: "已校验手动渠道的本地配置，未验证鉴权或推理", Endpoint: "未开放在线探测，未发送请求"}
	if c.Directory != "manual" {
		if providerDirectory(c) != "" {
			result, err = anonymousDirectory(ctx, client, c)
		} else {
			result, err = checkPublicDirectory(ctx, client, c, last)
		}
		if err != nil {
			apiError(w, 502, "catalog_error", err.Error())
			return
		}
	}
	if providerDirectory(c) == "" && probeHost(c.BaseURL) {
		result.Endpoint = "模型接口未连通"
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client.Jar = nil
		req, _ := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/models", nil)
		if resp, e := client.Do(req); e == nil {
			resp.Body.Close()
			result.Endpoint = fmt.Sprintf("匿名目录 HTTP %d", resp.StatusCode)
			switch resp.StatusCode {
			case 401:
				result.Endpoint += " · 需鉴权，本次未发送密钥"
			case 403:
				result.Endpoint += " · 匿名访问受限，未验证账号权限"
			case 200:
				result.Endpoint += " · 未验证模型权限或推理"
			default:
				result.Endpoint += " · 请核对目录地址与访问限制"
			}
		}
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	data, err = readChannels(path)
	if err != nil {
		apiError(w, 500, "channel_error", "无法读取渠道")
		return
	}
	i = slices.IndexFunc(data.Items, matches)
	if i < 0 || c.Rev != data.Items[i].Rev || !last.CheckedAt.Equal(data.Checks[id].CheckedAt) {
		apiError(w, 409, "channel_changed", "渠道或检测结果已更新，请刷新后重试")
		return
	}
	if data.Checks == nil {
		data.Checks = map[string]channelCheck{}
	}
	data.Checks[id] = result
	if c.Directory != "manual" {
		data.Items[i].applyDirectory(result)
	}
	if saveChannels(path, data) != nil {
		apiError(w, 500, "channel_error", "无法保存检测结果")
		return
	}
	writeJSON(w, 200, result)
}

// Only probe fixed public model directories. Never send keys or follow redirects.
func testModelEndpoint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL string `json:"baseUrl"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
		apiError(w, 400, "invalid", "请检查服务地址")
		return
	}
	if !probeHost(in.BaseURL) {
		apiError(w, 400, "unsupported", "该自定义地址暂不支持在线检测，未发送请求")
		return
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, in.BaseURL+"/models", nil)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		apiError(w, 502, "offline", "无法连接模型目录，请检查地址或稍后重试")
		return
	}
	resp.Body.Close()
	writeJSON(w, 200, map[string]any{"status": resp.StatusCode, "ms": time.Since(start).Milliseconds()})
}
