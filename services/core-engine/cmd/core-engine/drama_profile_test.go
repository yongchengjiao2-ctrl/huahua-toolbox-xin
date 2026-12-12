package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestBuildDramaProfileFromHongguoPage(t *testing.T) {
	withFakeDramaPages(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><meta name="description" content="页面描述"></head><script>window._ROUTER_DATA = {"loaderData":{"detail_page":{"seriesDetail":{"series_id":"7714349585551854654","series_name":"契约新娘","series_intro":"被继母陷害的千金替嫁给落魄总裁，却发现他是隐藏的首富。","episode_cnt":80,"category_schema":[{"name":"豪门"},{"name":"逆袭"}]},"seriesSocialInfo":{"rating":9.12,"series_like_count":"2164000","series_favorite_count":"911000","rank_label":"热播榜第1名","hot_score_data":{"score":93641059,"text":"9364万热度"}}}}};</script></html>`))
	})
	p := buildDramaProfile(context.Background(), "契约新娘", "domestic", "7714349585551854654", "", "")
	if !strings.Contains(p.Synopsis, "替嫁") || p.SynopsisSrc != "红果短剧" {
		t.Fatalf("synopsis: %+v", p)
	}
	if p.Favorites == nil || *p.Favorites != 911000 || p.Rating != 9.1 || p.Episodes != 80 || len(p.Tags) != 2 || p.HeatText != "9364万热度" {
		t.Fatalf("data: %+v", p)
	}
	labels := []string{}
	for _, h := range p.Hooks {
		labels = append(labels, h.Label)
	}
	got := strings.Join(labels, ",")
	if !strings.Contains(got, "身份反转") || !strings.Contains(got, "豪门霸总") || !strings.Contains(got, "契约婚恋") {
		t.Fatalf("hooks: %s", got)
	}
}

func TestBuildDramaProfileFromSourceMeta(t *testing.T) {
	withFakeDramaPages(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<meta property="og:description" content="After her wedding is ruined, Luna discovers the Alpha who rejected her is her fated mate.">`))
	})
	p := buildDramaProfile(context.Background(), "Fated to the Alpha", "overseas", "", "https://www.reelshort.com/movie/x", "Werewolf")
	if !strings.Contains(p.Synopsis, "fated mate") || p.SynopsisSrc != "www.reelshort.com" {
		t.Fatalf("synopsis: %+v", p)
	}
	if len(p.Hooks) == 0 || p.Hooks[0].Label != "契约婚恋" && p.Hooks[0].Label != "狼人吸血鬼" {
		t.Fatalf("hooks: %+v", p.Hooks)
	}
	// 没有来源页：不编造简介
	p2 := buildDramaProfile(context.Background(), "Unknown", "overseas", "", "", "")
	if p2.Synopsis != "" {
		t.Fatalf("must not invent synopsis: %q", p2.Synopsis)
	}
}

func withFakeDramaPages(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	withFakeSites(t, h) // starts the server; reuse its address
	c := videoHTTPClient("x")
	old := dramaPageClient
	dramaPageClient = func() *http.Client { return c }
	t.Cleanup(func() { dramaPageClient = old })
}
