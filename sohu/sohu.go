// Package sohu is the library behind the sohu command line:
// the HTTP client, pacing, and the typed data models for public Sohu APIs.
//
// The Client talks to two open endpoints on sohu.com and search.sohu.com.
// No API key or authentication is required. The client paces requests, retries
// transient failures (429 and 5xx), and returns typed Go structs the domain
// operations emit.
package sohu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// DefaultUserAgent identifies the client to Sohu servers.
const DefaultUserAgent = "sohu/dev (+https://github.com/tamnd/sohu-cli)"

// Host is the primary hostname the URI driver in domain.go claims.
const Host = "sohu.com"

// BaseURL is the root URL for sohu.com.
const BaseURL = "https://" + Host

// ErrNotFound is returned when the API returns an empty or null result.
var ErrNotFound = errors.New("not found")

// Channel constants map CLI channel names to API channel values.
const (
	ChannelNews  = "news"
	ChannelSport = "sport"
	ChannelEnt   = "ent"
	ChannelTech  = "tech"
)

// ValidChannels lists channels accepted by --channel.
var ValidChannels = map[string]bool{
	ChannelNews: true, ChannelSport: true,
	ChannelEnt: true, ChannelTech: true,
}

// Config holds HTTP client parameters.
type Config struct {
	UserAgent  string
	Rate       time.Duration
	Retries    int
	Timeout    time.Duration
	SearchBase string // base URL for search.sohu.com (overridable for tests)
	V2Base     string // base URL for v2.sohu.com (overridable for tests)
}

// DefaultConfig returns sensible defaults for Sohu APIs.
func DefaultConfig() Config {
	return Config{
		UserAgent:  DefaultUserAgent,
		Rate:       200 * time.Millisecond,
		Retries:    3,
		Timeout:    30 * time.Second,
		SearchBase: "https://search.sohu.com",
		V2Base:     "https://v2.sohu.com",
	}
}

// Client is a rate-limited HTTP client for Sohu public APIs.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// NewClientFromConfig returns a Client configured with cfg.
func NewClientFromConfig(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// SetBaseURLs overrides the search and v2 base URLs (used in tests).
func (c *Client) SetBaseURLs(searchBase, v2Base string) {
	c.cfg.SearchBase = searchBase
	c.cfg.V2Base = v2Base
}

// pace waits until the minimum interval since the last request has elapsed.
func (c *Client) pace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Rate > 0 {
		if elapsed := time.Since(c.last); elapsed < c.cfg.Rate {
			time.Sleep(c.cfg.Rate - elapsed)
		}
	}
	c.last = time.Now()
}

// HotTerm is one trending search topic from search.sohu.com/search/hot.
type HotTerm struct {
	Rank int    `json:"rank"`
	Term string `json:"term"`
}

// Article is one news item from the Sohu public feeds.
type Article struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Source      string `json:"source"`
	PublishedAt string `json:"published_at"`
	Summary     string `json:"summary"`
}

// hotResponse is the JSON envelope from search.sohu.com/search/hot.
type hotResponse struct {
	Status  int      `json:"status"`
	Message string   `json:"message"`
	Data    []string `json:"data"`
}

// v2Article is one article from v2.sohu.com/public-api/articles.
type v2Article struct {
	ArticleID    interface{} `json:"articleId"`
	ID           interface{} `json:"id"`
	Title        string      `json:"title"`
	CanonicalURL string      `json:"canonicalUrl"`
	URL          string      `json:"url"`
	AuthorName   string      `json:"authorName"`
	Source       string      `json:"source"`
	PublicTime   interface{} `json:"publicTime"`
	PublishTime  string      `json:"publishTime"`
	Description  string      `json:"description"`
	Summary      string      `json:"summary"`
}

// channelParam maps the CLI channel name to the v2 API param value.
func channelParam(ch string) string {
	switch ch {
	case ChannelSport:
		return "sport"
	case ChannelEnt:
		return "ent"
	case ChannelTech:
		return "it"
	default:
		return "news"
	}
}

// HotTerms fetches the current trending search terms from Sohu.
func (c *Client) HotTerms(ctx context.Context, limit int) ([]HotTerm, error) {
	body, err := c.get(ctx, c.cfg.SearchBase+"/search/hot")
	if err != nil {
		return nil, err
	}
	var resp hotResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse hot response: %w", err)
	}
	terms := resp.Data
	if limit > 0 && limit < len(terms) {
		terms = terms[:limit]
	}
	out := make([]HotTerm, len(terms))
	for i, t := range terms {
		out[i] = HotTerm{Rank: i + 1, Term: t}
	}
	return out, nil
}

// LatestNews fetches the latest news articles for the given channel.
func (c *Client) LatestNews(ctx context.Context, channel string, limit int) ([]Article, error) {
	if channel == "" {
		channel = ChannelNews
	}
	ch := channelParam(channel)
	n := limit
	if n < 1 {
		n = 10
	}
	u := fmt.Sprintf("%s/public-api/articles?size=%d&channel=%s",
		c.cfg.V2Base, n, url.QueryEscape(ch))

	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var articles []Article
	if len(body) > 0 && body[0] == '[' {
		var raw []v2Article
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("parse articles: %w", err)
		}
		articles = convertV2Articles(raw)
	} else {
		// Try wrapped object format
		var wrapped struct {
			List []v2Article `json:"list"`
			Data []v2Article `json:"data"`
		}
		if err := json.Unmarshal(body, &wrapped); err != nil {
			return nil, nil
		}
		items := wrapped.List
		if len(items) == 0 {
			items = wrapped.Data
		}
		articles = convertV2Articles(items)
	}

	if limit > 0 && limit < len(articles) {
		articles = articles[:limit]
	}
	return articles, nil
}

// convertV2Articles maps raw v2 API article structs to typed Articles.
func convertV2Articles(raw []v2Article) []Article {
	out := make([]Article, 0, len(raw))
	for _, r := range raw {
		a := Article{
			Title:   r.Title,
			Summary: r.Description,
		}
		if a.Summary == "" {
			a.Summary = r.Summary
		}
		// ID
		switch v := r.ArticleID.(type) {
		case string:
			a.ID = v
		case float64:
			a.ID = strconv.FormatInt(int64(v), 10)
		}
		if a.ID == "" {
			switch v := r.ID.(type) {
			case string:
				a.ID = v
			case float64:
				a.ID = strconv.FormatInt(int64(v), 10)
			}
		}
		// URL
		a.URL = r.CanonicalURL
		if a.URL == "" {
			a.URL = r.URL
		}
		if a.URL != "" && !hasScheme(a.URL) {
			a.URL = "https://www.sohu.com" + a.URL
		}
		if a.URL == "" && a.ID != "" {
			a.URL = "https://www.sohu.com/a/" + a.ID
		}
		// Source
		a.Source = r.Source
		if a.Source == "" {
			a.Source = r.AuthorName
		}
		// PublishedAt
		a.PublishedAt = r.PublishTime
		if a.PublishedAt == "" {
			switch v := r.PublicTime.(type) {
			case string:
				a.PublishedAt = v
			case float64:
				a.PublishedAt = time.Unix(int64(v)/1000, 0).UTC().Format(time.RFC3339)
			}
		}
		out = append(out, a)
	}
	return out
}

func hasScheme(u string) bool {
	return len(u) > 4 && (u[:5] == "https" || u[:4] == "http")
}

// get fetches a URL with retries on transient errors.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	return c.request(ctx, http.MethodGet, rawURL, nil)
}

// post sends a JSON body and returns the response bytes.
func (c *Client) post(ctx context.Context, rawURL string, payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.request(ctx, http.MethodPost, rawURL, b)
}

func (c *Client) request(ctx context.Context, method, rawURL string, body []byte) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * 500 * time.Millisecond
			if wait > 5*time.Second {
				wait = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		b, retry, err := c.do(ctx, method, rawURL, body)
		if err == nil {
			return b, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%s %s: %w", method, rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, method, rawURL string, body []byte) ([]byte, bool, error) {
	c.pace()
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Referer", "https://www.sohu.com/")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}
