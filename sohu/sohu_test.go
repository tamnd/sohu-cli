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
