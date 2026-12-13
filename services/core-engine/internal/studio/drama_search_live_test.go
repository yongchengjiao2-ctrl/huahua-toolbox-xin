package studio

import (
	"context"
	"testing"
	"time"
)

func TestParseHongguoDetailPageHTMLAndLiveSearchCollect(t *testing.T) {
	// 1. Deterministic parser test for Hongguo detail SSR _ROUTER_DATA (seriesDetail + seriesSocialInfo)
	sampleHTML := `<html><head></head><body><script>window._ROUTER_DATA = {"loaderData":{"detail_page":{"seriesDetail":{"series_id":"7714349585551854654","series_name":"废土黑作坊：从造一级弹开始第三季","episode_cnt":119,"series_cover":"https://example.com/c.jpg"},"seriesSocialInfo":{"rating":9.1,"series_like_count":"2164000","series_favorite_count":"911000","rank_label":"红果热播榜第1名","hot_score_data":{"score":93641059,"text":"9364万热度"}}}}};</script></body></html>`
	parsed, err := ParseHongguoDetailPageHTML(sampleHTML, "https://www.hongguoduanju.com/detail?series_id=7714349585551854654")
	if err != nil {
		t.Fatalf("ParseHongguoDetailPageHTML failed: %v", err)
	}
	if parsed.Heat == nil || *parsed.Heat != 93641059 {
		t.Fatalf("expected heat 93641059, got %v", parsed.Heat)
	}
	if parsed.Favorites == nil || *parsed.Favorites != 911000 {
		t.Fatalf("expected favorites 911000, got %v", parsed.Favorites)
	}
	if parsed.Likes == nil || *parsed.Likes != 2164000 {
		t.Fatalf("expected likes 2164000, got %v", parsed.Likes)
	}
	if parsed.RankLabel != "红果热播榜第1名" {
		t.Fatalf("unexpected rankLabel: %q", parsed.RankLabel)
	}

	// 2. Real Live Network Test: fetch live Hongguo hot rankings + collect a drama WITHOUT any share link!
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	hot, err := FetchHongguoHotRankings(ctx, true)
	if err != nil {
		t.Logf("Skipping live Hongguo network verification (network unavailable): %v", err)
		return
	}
	if len(hot.AllItems) == 0 {
		t.Fatalf("expected live Hongguo hot dramas, got 0")
	}
	firstDrama := hot.AllItems[0]
	t.Logf("Live Hongguo #1: %s (series_id=%s, heat=%v, rank=%s)", firstDrama.Title, firstDrama.SeriesID, firstDrama.Heat, firstDrama.RankLabel)

	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	// Register a drama in DramaRegistry with NO share link at all!
	_, err = svc.UpsertDramaRegistry(Actor{UserID: "local-admin", DisplayName: "测试导演", IsAdmin: true}, DramaRegistryItem{
		Title:         firstDrama.Title,
		Season:        1,
		TotalEpisodes: 80,
		Stage:         "released",
	})
	if err != nil {
		t.Fatalf("UpsertDramaRegistry failed: %v", err)
	}

	// Also register a famous drama NOT necessarily in today's top 36 to test Sogou playCount extraction!
	_, _ = svc.UpsertDramaRegistry(Actor{UserID: "local-admin", DisplayName: "测试导演", IsAdmin: true}, DramaRegistryItem{
		Title:         "好一个乖乖女",
		Season:        1,
		TotalEpisodes: 88,
		Stage:         "released",
	})

	results, matched := svc.Reports("local-admin").CollectAllRegisteredDramas(ctx)
	t.Logf("CollectAllRegisteredDramas: total=%d matched=%d", len(results), matched)
	for _, r := range results {
		var h, p, f int64
		if r.Heat != nil {
			h = *r.Heat
		}
		if r.PlayCount != nil {
			p = *r.PlayCount
		}
		if r.Favorites != nil {
			f = *r.Favorites
		}
		t.Logf("  -> %s | found=%v | platform=%s | heat=%d | playCount=%d | favs=%d | rank=%s",
			r.Title, r.Found, r.SourcePlatform, h, p, f, r.RankLabel)
	}
	if matched < 1 {
		t.Fatalf("expected at least 1 drama matched from live Hongguo/web scraping without link")
	}

	dash := svc.BuildHomeDashboard(Actor{UserID: "local-admin", IsAdmin: true})
	cards, _ := dash["myDramas"].([]HomeDramaCard)
	if len(cards) < 2 {
		t.Fatalf("expected merged myDramas >= 2 on Home dashboard, got %d", len(cards))
	}
}
