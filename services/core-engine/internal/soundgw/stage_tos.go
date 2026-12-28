package soundgw

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos/enum"
)

// 取自 deploy/sfx-stage/tos.go，对象名格式相同，两边可以共用一个桶。
const (
	stagePrefix = "hh-sfx/v1/"
	tosHost     = "tos-cn-beijing.volces.com"
)

var (
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	stageKey   = regexp.MustCompile(`^hh-sfx/v1/([0-9]{10})-[0-9a-f]{32}[.]mp4$`)
)

// storageError 的文字直接给站长看，不含地址、桶名和密钥。
type storageError string

func (e storageError) Error() string { return string(e) }

const errStorage = storageError("存储桶不可用")

// pinned 只允许访问配置的那一个桶；不走代理变量，不跟随跳转。
type pinned struct {
	host string
	next http.RoundTripper
}

func (p pinned) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != p.host || r.URL.User != nil || r.Host != "" && r.Host != p.host {
		return nil, errStorage
	}
	switch r.Method {
	case "PUT", "DELETE":
		if len(r.URL.Path) < 2 || !stageKey.MatchString(r.URL.Path[1:]) {
			return nil, errStorage
		}
	case "GET":
		if r.URL.Path != "/" && r.URL.Path != "" {
			return nil, errStorage
		}
	default:
		return nil, errStorage
	}
	return p.next.RoundTrip(r)
}

type objectStore interface {
	check(context.Context) error
	put(context.Context, string, []byte) error
	remove(context.Context, string) error
	list(context.Context, func(key string, deadline int64)) error
}

type tosStore struct {
	client *tos.ClientV2
	bucket string
}

func openTOS(c storageConfig) (objectStore, error) {
	return newTOS(c, &http.Transport{TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second, MaxConnsPerHost: 8})
}

func newTOS(c storageConfig, transport http.RoundTripper) (objectStore, error) {
	if !bucketName.MatchString(c.Bucket) {
		return nil, storageError("桶名格式不对，只填桶名，不要填地址")
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return nil, storageError("还没填访问密钥")
	}
	client, err := tos.NewClientV2("https://"+tosHost, tos.WithRegion("cn-beijing"),
		tos.WithCredentialsProvider(tos.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, "")),
		tos.WithHTTPTransport(pinned{c.Bucket + "." + tosHost, transport}), tos.WithFollowRedirectTimes(0), tos.WithMaxRetryCount(0))
	if err != nil {
		return nil, errStorage
	}
	return &tosStore{client, c.Bucket}, nil
}

// explain 把存储服务的错误换成站长能照做的话，原文不外传。
func explain(err error, action string) error {
	var s *tos.TosServerError
	if !errors.As(err, &s) {
		return storageError("连不上存储服务，请检查服务器网络")
	}
	switch s.StatusCode {
	case 403:
		return storageError("访问密钥不对，或没有" + action + "的权限")
	case 404:
		return storageError("找不到这个桶，请检查桶名，地域要选北京")
	}
	return storageError("存储服务拒绝了" + action)
}

func (s *tosStore) check(ctx context.Context) error {
	v, err := s.client.GetBucketVersioning(ctx, &tos.GetBucketVersioningInput{Bucket: s.bucket})
	if err != nil {
		return explain(err, "读取桶设置")
	}
	if v.Status != "" {
		return storageError("桶开启过版本控制，删除后仍会留下旧文件，请换一个没开过的桶")
	}
	a, err := s.client.GetBucketACL(ctx, &tos.GetBucketACLInput{Bucket: s.bucket})
	if err != nil {
		return explain(err, "读取桶权限")
	}
	private := a.Owner.ID != "" && len(a.Grants) > 0
	for _, g := range a.Grants {
		private = private && g.GranteeV2.Type == enum.GranteeUser && g.GranteeV2.ID == a.Owner.ID && g.GranteeV2.Canned == ""
	}
	if !private {
		return storageError("桶不是私有的，请把读写权限改成私有")
	}
	_, err = s.client.GetBucketPolicyV2(ctx, &tos.GetBucketPolicyV2Input{Bucket: s.bucket})
	if err == nil {
		return storageError("桶设置了授权策略，无法确认是否公开，请使用没有策略的专用桶")
	}
	var none *tos.TosServerError
	if !errors.As(err, &none) || none.StatusCode != 404 || none.Code != "NoSuchBucketPolicy" {
		return explain(err, "读取桶策略")
	}
	return nil
}

func (s *tosStore) put(ctx context.Context, key string, b []byte) error {
	if !stageKey.MatchString(key) {
		return errStorage
	}
	out, err := s.client.PutObjectV2(ctx, &tos.PutObjectV2Input{Content: bytes.NewReader(b), PutObjectBasicInput: tos.PutObjectBasicInput{
		Bucket: s.bucket, Key: key, ACL: enum.ACLPrivate, ContentType: "video/mp4", ContentLength: int64(len(b)),
		ContentSHA256: fmt.Sprintf("%x", sha256.Sum256(b)), CacheControl: "private, no-store",
		ForbidOverwrite: true, ObjectExpires: 1, // 我们没删成时，存储服务约 1 天后自己删
	}})
	if err != nil {
		return explain(err, "上传")
	}
	if out.VersionID != "" && out.VersionID != "null" {
		_, _ = s.client.DeleteObjectV2(ctx, &tos.DeleteObjectV2Input{Bucket: s.bucket, Key: key, VersionID: out.VersionID})
		return storageError("桶开启过版本控制，请换一个没开过的桶")
	}
	return nil
}

func (s *tosStore) remove(ctx context.Context, key string) error {
	if !stageKey.MatchString(key) {
		return errStorage
	}
	if _, err := s.client.DeleteObjectV2(ctx, &tos.DeleteObjectV2Input{Bucket: s.bucket, Key: key}); err != nil {
		return explain(err, "删除")
	}
	return nil
}

func (s *tosStore) list(ctx context.Context, add func(string, int64)) error {
	marker := ""
	for range 20 {
		out, err := s.client.ListObjectsV2(ctx, &tos.ListObjectsV2Input{Bucket: s.bucket, ListObjectsInput: tos.ListObjectsInput{Prefix: stagePrefix, Marker: marker, MaxKeys: 1000}})
		if err != nil {
			return explain(err, "列出文件")
		}
		for _, o := range out.Contents {
			if m := stageKey.FindStringSubmatch(o.Key); m != nil {
				at, _ := strconv.ParseInt(m[1], 10, 64)
				add(o.Key, at)
			}
		}
		if !out.IsTruncated {
			return nil
		}
		if out.NextMarker <= marker {
			return errStorage
		}
		marker = out.NextMarker
	}
	return storageError("临时文件积压太多，请检查删除权限")
}
