package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type hgRewrite struct{ target *url.URL }

func (t hgRewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host = t.target.Scheme, t.target.Host
	return http.DefaultTransport.RoundTrip(r2)
}

// 粘贴红果分享口令：分享页只有今日热度，累计收藏要从详情页补齐。
func TestFetchHongguoMetricsFillsFavoritesFromDetailPage(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/detail") {
			w.Write([]byte(`<script>window._ROUTER_DATA = {"loaderData":{"detail_page":{"seriesDetail":{"series_id":"7714349585551854654","series_name":"契约新娘"},"seriesSocialInfo":{"series_favorite_count":"911000"}}}};</script>`))
			return
		}
		w.Write([]byte(`<script>window._ROUTER_DATA = {"loaderData":{"video-detail-share_page":{"pageData":{"series_data":{"title":"契约新娘","series_id":"7714349585551854654","popularity":3200000}}}}};</script>`))
	}))
	defer ts.Close()
	target, _ := url.Parse(ts.URL)
	orig := hongguoTestHTTPClient
	hongguoTestHTTPClient = &http.Client{Transport: hgRewrite{target}}
	defer func() { hongguoTestHTTPClient = orig }()

	res, saved, err := svc.Reports("local-admin").FetchHongguoMetrics(context.Background(), HongguoFetchRequest{
		ShareURL:     "https://novelquickapp.com/s/abcdef",
		SaveSnapshot: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Heat == nil || *res.Heat != 3200000 || res.Favorites == nil || *res.Favorites != 911000 {
		t.Fatalf("want heat+favorites, got %+v", res)
	}
	if saved == nil || len(saved.Snapshots) != 1 || saved.Snapshots[0].Favorites == nil || *saved.Snapshots[0].Favorites != 911000 {
		t.Fatalf("snapshot not saved with favorites: %+v", saved)
	}
}
