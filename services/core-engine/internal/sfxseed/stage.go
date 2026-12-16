package sfxseed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The staging service is operator-owned, never supplied by a desktop request.
// It must enforce private ACLs and automatic deletion independently of this process.
func stageConfig() (string, string, string, bool) {
	ep, key, bucket := os.Getenv("CUT_SFX_STAGE_URL"), os.Getenv("CUT_SFX_STAGE_TOKEN"), os.Getenv("CUT_SFX_STAGE_BUCKET")
	u, err := url.Parse(ep)
	return ep, key, bucket, err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.TrimSpace(key) != "" && bucket != "" && !strings.ContainsAny(bucket, "/:.")
}
func VideoEnabled() bool { _, _, _, ok := stageConfig(); return ok }
func StageVideo(ctx context.Context, data []byte) (string, error) {
	ep, key, bucket, ok := stageConfig()
	if !ok || len(data) > 64<<20 || http.DetectContentType(data) != "video/mp4" {
		return "", errors.New("未配置视频暂存或选区视频无效")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", ep, bytes.NewReader(data))
	if err != nil {
		return "", errors.New("视频暂存地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "video/mp4")
	req.Header.Set("X-Expiry-Seconds", "900")
	cl := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	if err != nil {
		return "", errors.New("视频暂存服务不可用")
	}
	defer resp.Body.Close()
	var v struct {
		URI string `json:"uri"`
		TTL int    `json:"ttlSeconds"`
	}
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v) != nil || v.TTL <= 0 || v.TTL > 900 || !strings.HasPrefix(v.URI, "tos://"+bucket+"/") || !objectURI.MatchString(v.URI) {
		return "", errors.New("暂存未返回有效的私有视频引用或过期时间")
	}
	return v.URI, nil
}
