package cutgw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Deliberately separate from inference/auth allowlists. A new provider
// directory must not silently become a credential destination.
func providerDirectory(c Channel) string {
	switch {
	case c.Directory == "openai" && c.BaseURL == "https://api.openai.com/v1":
		return "https://api.openai.com/v1/models"
	case c.Directory == "gemini" && c.BaseURL == "https://generativelanguage.googleapis.com/v1beta":
		return "https://generativelanguage.googleapis.com/v1beta/models"
	}
	return ""
}

func anonymousDirectory(ctx context.Context, client http.Client, c Channel) (channelCheck, error) {
	var result channelCheck
	target := providerDirectory(c)
	if target == "" {
		return result, errors.New("请使用已登记的目录地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return result, errors.New("目录地址异常")
	}
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return result, errors.New("模型目录连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return result, fmt.Errorf("匿名目录 HTTP %d，未发送密钥，未确认账号权限", resp.StatusCode)
	}
	var body struct {
		Data          []struct{ ID string }
		Models        []struct{ Name string }
		NextPageToken string
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || json.Unmarshal(raw, &body) != nil || body.NextPageToken != "" {
		return result, errors.New("目录不完整，保留原列表")
	}
	add := func(id string) {
		if a6Name.MatchString(id) {
			result.DirectoryIDs = append(result.DirectoryIDs, id)
		}
	}
	if c.Directory == "openai" {
		for _, row := range body.Data {
			add(row.ID)
		}
	} else {
		for _, row := range body.Models {
			add(strings.TrimPrefix(row.Name, "models/"))
		}
	}
	slices.Sort(result.DirectoryIDs)
	result.DirectoryIDs = slices.Compact(result.DirectoryIDs)
	if len(result.DirectoryIDs) == 0 {
		return result, errors.New("未读取到有效模型，保留原列表")
	}
	result.Count = len(result.DirectoryIDs)
	result.CheckedAt = time.Now().UTC()
	result.Endpoint = "匿名目录 HTTP 200"
	result.Message = "已读取目录，未验证密钥、模型权限或推理"
	result.OK = true
	result.Models = []priceCheck{}
	for _, m := range c.Models {
		status := "unknown"
		if _, ok := slices.BinarySearch(result.DirectoryIDs, m.ID); !ok {
			status = "missing"
		}
		result.Models = append(result.Models, priceCheck{ID: m.ID, Status: status})
	}
	return result, nil
}
