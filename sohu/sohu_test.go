package sohu_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/sohu-cli/sohu"
)

func newTestClient(t *testing.T, mux *http.ServeMux) *sohu.Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := sohu.DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	cfg.Timeout = 5 * time.Second
	c := sohu.NewClientFromConfig(cfg)
	c.SetBaseURLs(srv.URL, srv.URL)
	return c
}

func newTestClientFull(t *testing.T, mux *http.ServeMux) *sohu.Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := sohu.DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	cfg.Timeout = 5 * time.Second
	c := sohu.NewClientFromConfig(cfg)
	c.SetBaseURLs(srv.URL, srv.URL)
	c.SetWWWBase(srv.URL)
	return c
}

func TestHotTerms(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  1,
			"message": "success",
			"data":    []string{"百花奖入围名单", "伊朗2比2新西兰", "世界杯 天台挤不下了"},
		})
	})

	c := newTestClient(t, mux)
	terms, err := c.HotTerms(context.Background(), 10)
	if err != nil {
		t.Fatalf("HotTerms: %v", err)
	}
	if len(terms) != 3 {
		t.Fatalf("want 3 terms, got %d", len(terms))
	}
	if terms[0].Rank != 1 {
		t.Errorf("want rank 1, got %d", terms[0].Rank)
	}
	if terms[0].Term != "百花奖入围名单" {
		t.Errorf("want %q, got %q", "百花奖入围名单", terms[0].Term)
	}
	if terms[2].Rank != 3 {
		t.Errorf("want rank 3, got %d", terms[2].Rank)
	}
}

func TestHotTermsLimit(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": 1,
			"data":   []string{"A", "B", "C", "D", "E"},
		})
	})

	c := newTestClient(t, mux)
	terms, err := c.HotTerms(context.Background(), 3)
	if err != nil {
		t.Fatalf("HotTerms: %v", err)
	}
	if len(terms) != 3 {
		t.Fatalf("want 3 terms after limit, got %d", len(terms))
	}
}

func TestHotTermsEmpty(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": 1,
			"data":   []string{},
		})
	})

	c := newTestClient(t, mux)
	terms, err := c.HotTerms(context.Background(), 10)
	if err != nil {
		t.Fatalf("HotTerms: %v", err)
	}
	if len(terms) != 0 {
		t.Fatalf("want 0 terms, got %d", len(terms))
	}
}

func TestHotTermsServerError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})

	c := newTestClient(t, mux)
	_, err := c.HotTerms(context.Background(), 10)
	if err == nil {
		t.Fatal("want error on 500, got nil")
	}
}

func TestHotTermsContextCancelled(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Second)
		w.WriteHeader(http.StatusOK)
	})

	c := newTestClient(t, mux)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.HotTerms(ctx, 10)
	if err == nil {
		t.Fatal("want error on cancelled context, got nil")
	}
}

func TestLatestNewsArray(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"articleId":    "a_001",
				"title":        "世界杯第一张神图诞生",
				"canonicalUrl": "https://www.sohu.com/a/123456_100001",
				"source":       "搜狐体育",
				"publishTime":  "2026-06-15T09:30:00Z",
				"description":  "世界杯首轮比赛引发热议",
			},
		})
	})

	c := newTestClient(t, mux)
	articles, err := c.LatestNews(context.Background(), "news", 10)
	if err != nil {
		t.Fatalf("LatestNews: %v", err)
	}
	if len(articles) != 1 {
		t.Fatalf("want 1 article, got %d", len(articles))
	}
	a := articles[0]
	if a.ID != "a_001" {
		t.Errorf("want id a_001, got %q", a.ID)
	}
	if a.Title != "世界杯第一张神图诞生" {
		t.Errorf("want title, got %q", a.Title)
	}
	if a.URL != "https://www.sohu.com/a/123456_100001" {
		t.Errorf("want url, got %q", a.URL)
	}
	if a.Source != "搜狐体育" {
		t.Errorf("want source, got %q", a.Source)
	}
	if a.PublishedAt != "2026-06-15T09:30:00Z" {
		t.Errorf("want published_at, got %q", a.PublishedAt)
	}
	if a.Summary != "世界杯首轮比赛引发热议" {
		t.Errorf("want summary, got %q", a.Summary)
	}
}

func TestLatestNewsEmpty(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})

	c := newTestClient(t, mux)
	articles, err := c.LatestNews(context.Background(), "news", 10)
	if err != nil {
		t.Fatalf("LatestNews: %v", err)
	}
	if len(articles) != 0 {
		t.Fatalf("want 0 articles, got %d", len(articles))
	}
}

func TestLatestNewsLimit(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		items := make([]map[string]any, 5)
		for i := range items {
			items[i] = map[string]any{
				"articleId": fmt.Sprintf("id_%d", i),
				"title":     fmt.Sprintf("Article %d", i),
			}
		}
		_ = json.NewEncoder(w).Encode(items)
	})

	c := newTestClient(t, mux)
	articles, err := c.LatestNews(context.Background(), "news", 3)
	if err != nil {
		t.Fatalf("LatestNews: %v", err)
	}
	if len(articles) != 3 {
		t.Fatalf("want 3 articles after limit, got %d", len(articles))
	}
}

func TestChannels(t *testing.T) {
	mux := http.NewServeMux()
	c := newTestClient(t, mux)
	channels, err := c.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	if len(channels) == 0 {
		t.Fatal("want at least one channel, got 0")
	}
	// news must be present.
	found := false
	for _, ch := range channels {
		if ch.Name == "news" {
			found = true
			if ch.APIParam == "" {
				t.Errorf("news channel: empty api_param")
			}
			if ch.NameCN == "" {
				t.Errorf("news channel: empty name_cn")
			}
		}
	}
	if !found {
		t.Error("channels: news not found in list")
	}
}

func TestChannelsKnownList(t *testing.T) {
	mux := http.NewServeMux()
	c := newTestClient(t, mux)
	channels, err := c.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	// All four CLI channels must be present.
	names := map[string]bool{}
	for _, ch := range channels {
		names[ch.Name] = true
	}
	for _, want := range []string{"news", "sport", "ent", "tech"} {
		if !names[want] {
			t.Errorf("channels: %q missing from list", want)
		}
	}
}

func TestChannelAPIParam(t *testing.T) {
	mux := http.NewServeMux()
	c := newTestClient(t, mux)
	channels, err := c.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	for _, ch := range channels {
		if ch.Name == "tech" && ch.APIParam != "it" {
			t.Errorf("tech channel: api_param = %q, want %q", ch.APIParam, "it")
		}
	}
}

func TestArticleByID(t *testing.T) {
	const articleHTML = `<!DOCTYPE html><html><head>
<script type="application/ld+json">
{"@type":"NewsArticle","headline":"北京迎来首场雨","description":"今日北京大雨","datePublished":"2026-06-14T08:00:00+08:00","author":{"name":"搜狐记者"},"publisher":{"name":"搜狐新闻"}}
</script>
<meta name="keywords" content="北京,雨,天气">
</head><body>
<article class="article"><p>今日北京地区普降大雨</p></article>
</body></html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/a/123456_789.shtml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleHTML))
	})

	c := newTestClientFull(t, mux)
	detail, err := c.ArticleByID(context.Background(), "123456_789")
	if err != nil {
		t.Fatalf("ArticleByID: %v", err)
	}
	if detail == nil {
		t.Fatal("ArticleByID: nil detail")
	}
	if detail.Title != "北京迎来首场雨" {
		t.Errorf("title = %q, want %q", detail.Title, "北京迎来首场雨")
	}
	if detail.Summary != "今日北京大雨" {
		t.Errorf("summary = %q, want %q", detail.Summary, "今日北京大雨")
	}
	if detail.Author != "搜狐记者" {
		t.Errorf("author = %q, want %q", detail.Author, "搜狐记者")
	}
	if detail.Source != "搜狐新闻" {
		t.Errorf("source = %q, want %q", detail.Source, "搜狐新闻")
	}
	if detail.PublishedAt == "" {
		t.Error("published_at is empty")
	}
	if len(detail.Keywords) == 0 {
		t.Error("keywords is empty")
	}
	if detail.Body == "" {
		t.Error("body is empty")
	}
}

func TestArticleByIDFullURL(t *testing.T) {
	const articleHTML = `<!DOCTYPE html><html><head>
<meta property="og:title" content="科技新闻标题">
<meta name="description" content="科技描述">
</head><body>
<article class="article"><p>科技内容</p></article>
</body></html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/a/999000_111.shtml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleHTML))
	})

	c := newTestClientFull(t, mux)
	// Pass just the ID_ACCOUNT suffix.
	detail, err := c.ArticleByID(context.Background(), "999000_111")
	if err != nil {
		t.Fatalf("ArticleByID: %v", err)
	}
	if detail.Title != "科技新闻标题" {
		t.Errorf("title = %q, want %q", detail.Title, "科技新闻标题")
	}
	if detail.Summary != "科技描述" {
		t.Errorf("summary = %q, want %q", detail.Summary, "科技描述")
	}
}

func TestArticleByID404(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a/notfound.shtml", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	c := newTestClientFull(t, mux)
	_, err := c.ArticleByID(context.Background(), "notfound")
	if err == nil {
		t.Fatal("want error on 404, got nil")
	}
}

func TestSearch(t *testing.T) {
	const searchHTML = `<!DOCTYPE html><html><body>
<ul class="search-result-list">
<li class="result-item">
<h3><a href="https://www.sohu.com/a/001_100">世界杯精彩进球</a></h3>
<p class="result-desc">本届世界杯精彩进球回顾</p>
<span class="time">2026-06-14</span>
</li>
<li class="result-item">
<h3><a href="https://www.sohu.com/a/002_100">世界杯半决赛结果</a></h3>
<p class="result-desc">半决赛精彩对决</p>
<span class="time">2026-06-13</span>
</li>
</ul>
</body></html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(searchHTML))
	})

	c := newTestClient(t, mux)
	results, err := c.Search(context.Background(), "世界杯", 1, 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %d", len(results))
	}
	r := results[0]
	if r.Title != "世界杯精彩进球" {
		t.Errorf("result[0].title = %q, want %q", r.Title, "世界杯精彩进球")
	}
	if r.URL != "https://www.sohu.com/a/001_100" {
		t.Errorf("result[0].url = %q, want canonical URL", r.URL)
	}
	if r.Summary != "本届世界杯精彩进球回顾" {
		t.Errorf("result[0].summary = %q", r.Summary)
	}
}

func TestSearchEmpty(t *testing.T) {
	const searchHTML = `<!DOCTYPE html><html><body><p>无结果</p></body></html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(searchHTML))
	})

	c := newTestClient(t, mux)
	results, err := c.Search(context.Background(), "xyznotfound", 1, 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("want 0 results, got %d", len(results))
	}
}

func TestSearchLimit(t *testing.T) {
	const searchHTML = `<!DOCTYPE html><html><body>
<ul class="search-result-list">
<li class="result-item"><h3><a href="https://www.sohu.com/1">A</a></h3><p class="result-desc">d</p></li>
<li class="result-item"><h3><a href="https://www.sohu.com/2">B</a></h3><p class="result-desc">d</p></li>
<li class="result-item"><h3><a href="https://www.sohu.com/3">C</a></h3><p class="result-desc">d</p></li>
</ul></body></html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(searchHTML))
	})

	c := newTestClient(t, mux)
	results, err := c.Search(context.Background(), "test", 1, 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results after limit, got %d", len(results))
	}
}

func TestSearchQueryParam(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		if q != "北京" {
			http.Error(w, "bad query param", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`<html><body></body></html>`))
	})

	c := newTestClient(t, mux)
	_, err := c.Search(context.Background(), "北京", 1, 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
}

func TestUserAgentHeader(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/hot", func(w http.ResponseWriter, r *http.Request) {
		ua := r.Header.Get("User-Agent")
		if ua == "" {
			http.Error(w, "missing User-Agent", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": 1, "data": []string{"test"}})
	})

	c := newTestClient(t, mux)
	_, err := c.HotTerms(context.Background(), 10)
	if err != nil {
		t.Fatalf("HotTerms (UA check): %v", err)
	}
}

func TestRefererHeader(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		ref := r.Header.Get("Referer")
		if ref == "" {
			http.Error(w, "missing Referer", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})

	c := newTestClient(t, mux)
	_, err := c.LatestNews(context.Background(), "news", 10)
	if err != nil {
		t.Fatalf("LatestNews (Referer check): %v", err)
	}
}

func TestLatestNewsTechChannelParam(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		ch := r.URL.Query().Get("channel")
		if ch != "it" {
			http.Error(w, fmt.Sprintf("bad channel param: %q, want %q", ch, "it"), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})

	c := newTestClient(t, mux)
	_, err := c.LatestNews(context.Background(), "tech", 10)
	if err != nil {
		t.Fatalf("LatestNews tech->it param: %v", err)
	}
}

func TestLatestNewsWrappedFormat(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/public-api/articles", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"list": []map[string]any{
				{
					"articleId":    "wrap_001",
					"title":        "包装格式文章",
					"canonicalUrl": "https://www.sohu.com/a/wrap_001.shtml",
					"source":       "搜狐财经",
					"publishTime":  "2026-06-14T10:00:00Z",
					"description":  "测试wrapped格式",
				},
			},
		})
	})

	c := newTestClient(t, mux)
	articles, err := c.LatestNews(context.Background(), "news", 10)
	if err != nil {
		t.Fatalf("LatestNews wrapped: %v", err)
	}
	if len(articles) != 1 {
		t.Fatalf("want 1 article, got %d", len(articles))
	}
	if articles[0].ID != "wrap_001" {
		t.Errorf("id = %q, want %q", articles[0].ID, "wrap_001")
	}
}
