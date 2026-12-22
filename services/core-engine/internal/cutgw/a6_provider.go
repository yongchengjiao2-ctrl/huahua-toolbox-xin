package cutgw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"
)

const a6Base = "https://a6api.vip/v1"

type a6Config struct{ Key string }

var a6Name = regexp.MustCompile(`^[a-zA-Z0-9_./:+@-]{1,160}$`)

func a6Client() http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if u := a6Proxy(); u != nil && os.Getenv("HTTPS_PROXY") == "" && os.Getenv("https_proxy") == "" {
		tr.Proxy = http.ProxyURL(u)
	}
	tr.DisableKeepAlives = true
	return http.Client{Transport: tr, Timeout: 100 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func a6Status(code int) error {
	msg := map[int]string{401: "密钥无效或未授权", 403: "账号或模型无权限", 402: "余额不足", 404: "模型或接口不存在，请检查 A6 模型 ID", 429: "额度不足或请求过于频繁"}[code]
	if msg == "" {
		msg = "接口异常，请核对请求记录"
	}
	return fmt.Errorf("A6 HTTP %d · %s", code, msg)
}
func a6Call(ctx context.Context, client http.Client, key, path string, body, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://a6api.vip"+path, nil)
	if err != nil {
		return err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return errors.New("A6 连接失败，请检查网络与系统代理。已提交的请求请先核账")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return a6Status(res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out) != nil {
		return errors.New("A6 返回格式异常")
	}
	return nil
}
func a6Models(ctx context.Context, client http.Client, c a6Config) (any, error) {
	var list struct {
		Data []struct {
			ID   string
			Name string `json:"model_name"`
		}
	}
	path := "/api/pricing"
	msg := "A6 公开价目表已连接，未验证密钥"
	if c.Key != "" {
		path = "/v1/models"
		msg = "A6 密钥验证成功，已读取账号模型列表"
	}
	if err := a6Call(ctx, client, c.Key, path, nil, &list); err != nil {
		return nil, err
	}
	names := []string{}
	for _, v := range list.Data {
		id := v.ID
		if c.Key == "" {
			id = v.Name
		}
		if a6Name.MatchString(id) {
			names = append(names, id)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("A6 未返回可识别的模型列表")
	}
	return map[string]any{"ok": true, "authenticated": c.Key != "", "models": names, "message": msg}, nil
}
