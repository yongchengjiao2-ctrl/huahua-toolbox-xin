package main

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

const prefix = "hh-sfx/v1/"
const endpoint = "tos-cn-beijing.volces.com"

var bucketPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")
var keyPattern = regexp.MustCompile("^hh-sfx/v1/([0-9]{10})-[0-9a-f]{32}[.]mp4$")
var errPolicy = errors.New("staging storage policy rejected")

// Outbound destinations are pinned independently of SDK endpoint handling.
// Never use environment proxies, caller headers, custom endpoints or redirects.
type pinned struct {
	host string
	next http.RoundTripper
}

func (p pinned) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != p.host || r.URL.User != nil || r.Host != "" && r.Host != p.host {
		return nil, errPolicy
	}
	switch r.Method {
	case "PUT", "DELETE":
		if len(r.URL.Path) < 2 || r.URL.Path[0] != '/' || !keyPattern.MatchString(r.URL.Path[1:]) {
			return nil, errPolicy
		}
	case "GET":
		if r.URL.Path != "/" && r.URL.Path != "" {
			return nil, errPolicy
		}
	default:
		return nil, errPolicy
	}
	return p.next.RoundTrip(r)
}

type bucketStore struct {
	client *tos.ClientV2
	bucket string
}

func newStore(bucket, ak, sk string, transport http.RoundTripper) (*bucketStore, error) {
	if !bucketPattern.MatchString(bucket) || ak == "" || sk == "" {
		return nil, errPolicy
	}
	client, err := tos.NewClientV2("https://"+endpoint, tos.WithRegion("cn-beijing"),
		tos.WithCredentialsProvider(tos.NewStaticCredentialsProvider(ak, sk, "")),
		tos.WithHTTPTransport(pinned{bucket + "." + endpoint, transport}), tos.WithFollowRedirectTimes(0), tos.WithMaxRetryCount(0))
	if err != nil {
		return nil, errPolicy
	}
	return &bucketStore{client, bucket}, nil
}

func (s *bucketStore) check(ctx context.Context) error {
	v, err := s.client.GetBucketVersioning(ctx, &tos.GetBucketVersioningInput{Bucket: s.bucket})
	if err != nil || v.Status != "" {
		return errPolicy
	}
	a, err := s.client.GetBucketACL(ctx, &tos.GetBucketACLInput{Bucket: s.bucket})
	if err != nil || a.Owner.ID == "" || len(a.Grants) == 0 {
		return errPolicy
	}
	for _, grant := range a.Grants {
		g := grant.GranteeV2
		if g.Type != enum.GranteeUser || g.ID != a.Owner.ID || g.Canned != "" {
			return errPolicy
		}
	}
	// Dedicated same-account bucket. Do not interpret arbitrary policy
	// conditions or allow a second route to anonymous read access.
	_, err = s.client.GetBucketPolicyV2(ctx, &tos.GetBucketPolicyV2Input{Bucket: s.bucket})
	var denied *tos.TosServerError
	if !errors.As(err, &denied) || denied.StatusCode != 404 || denied.Code != "NoSuchBucketPolicy" {
		return errPolicy
	}
	return nil
}

func (s *bucketStore) put(ctx context.Context, key string, b []byte) error {
	if !keyPattern.MatchString(key) {
		return errPolicy
	}
	out, err := s.client.PutObjectV2(ctx, &tos.PutObjectV2Input{Content: bytes.NewReader(b), PutObjectBasicInput: tos.PutObjectBasicInput{
		Bucket: s.bucket, Key: key, ACL: enum.ACLPrivate, ContentType: "video/mp4", ContentLength: int64(len(b)),
		ContentSHA256: fmt.Sprintf("%x", sha256.Sum256(b)), CacheControl: "private, no-store",
		ForbidOverwrite: true, ObjectExpires: 1,
	}})
	if err != nil {
		return err
	}
	if out.VersionID != "" && out.VersionID != "null" {
		_, _ = s.client.DeleteObjectV2(ctx, &tos.DeleteObjectV2Input{Bucket: s.bucket, Key: key, VersionID: out.VersionID})
		return errPolicy
	}
	return nil
}
func (s *bucketStore) remove(ctx context.Context, key string) error {
	if !keyPattern.MatchString(key) {
		return errPolicy
	}
	_, err := s.client.DeleteObjectV2(ctx, &tos.DeleteObjectV2Input{Bucket: s.bucket, Key: key})
	return err
}

func (s *bucketStore) list(ctx context.Context, add func(string, int64)) error {
	marker := ""
	for page := 0; page < 20; page++ {
		out, err := s.client.ListObjectsV2(ctx, &tos.ListObjectsV2Input{Bucket: s.bucket, ListObjectsInput: tos.ListObjectsInput{Prefix: prefix, Marker: marker, MaxKeys: 1000}})
		if err != nil {
			return err
		}
		for _, obj := range out.Contents {
			m := keyPattern.FindStringSubmatch(obj.Key)
			if len(m) == 0 {
				continue
			}
			expiry, _ := strconv.ParseInt(m[1], 10, 64)
			add(obj.Key, expiry)
		}
		if !out.IsTruncated {
			return nil
		}
		if out.NextMarker <= marker {
			return errPolicy
		}
		marker = out.NextMarker
	}
	return errPolicy
}

type objectStore interface {
	check(context.Context) error
	put(context.Context, string, []byte) error
	remove(context.Context, string) error
	list(context.Context, func(string, int64)) error
}

func storageTransport() http.RoundTripper {
	return &http.Transport{ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second, MaxConnsPerHost: 8}
}
