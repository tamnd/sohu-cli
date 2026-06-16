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
	"strings"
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
	WWWBase    string // base URL for www.sohu.com (overridable for tests)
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
		WWWBase:    "https://www.sohu.com",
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

// SetBaseURLs overrides the search, v2, and www base URLs (used in tests).
func (c *Client) SetBaseURLs(searchBase, v2Base string) {
	c.cfg.SearchBase = searchBase
	c.cfg.V2Base = v2Base
}

// SetWWWBase overrides the www.sohu.com base URL (used in tests).
func (c *Client) SetWWWBase(wwwBase string) {
	c.cfg.WWWBase = wwwBase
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

// ArticleDetail is a fully fetched article with body content from www.sohu.com.
type ArticleDetail struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Source      string   `json:"source"`
	Author      string   `json:"author"`
	PublishedAt string   `json:"published_at"`
	Summary     string   `json:"summary"`
	Body        string   `json:"body"`
	Keywords    []string `json:"keywords"`
}

// Channel is one available content channel in sohu-cli.
type Channel struct {
	Name     string `json:"name"`
	APIParam string `json:"api_param"`
	NameCN   string `json:"name_cn"`
}

// SearchResult is one result from search.sohu.com search.
type SearchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Summary     string `json:"summary"`
	PublishedAt string `json:"published_at"`
}

// KnownChannels lists all channels the CLI supports.
var KnownChannels = []Channel{
	{Name: "news", APIParam: "news", NameCN: "新闻"},
	{Name: "sport", APIParam: "sport", NameCN: "体育"},
	{Name: "ent", APIParam: "ent", NameCN: "娱乐"},
	{Name: "tech", APIParam: "it", NameCN: "科技"},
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

// Channels returns the static list of known sohu-cli channels.
func (c *Client) Channels(_ context.Context) ([]Channel, error) {
	return KnownChannels, nil
}

// ldJSON is the subset of NewsArticle LD+JSON fields we care about.
type ldJSON struct {
	Headline      string `json:"headline"`
	Description   string `json:"description"`
	DatePublished string `json:"datePublished"`
	Author        struct {
		Name string `json:"name"`
	} `json:"author"`
	Publisher struct {
		Name string `json:"name"`
	} `json:"publisher"`
}

// ArticleByID fetches the full article page for a given article ID from www.sohu.com.
// The id parameter may be:
//   - a bare numeric ID ("123456789")
//   - the full article URL path suffix ("123456789_456789")
//   - a full sohu.com URL
func (c *Client) ArticleByID(ctx context.Context, id string) (*ArticleDetail, error) {
	// Build article URL.
	fetchURL := buildArticleURL(c.cfg.WWWBase, id)

	body, err := c.get(ctx, fetchURL)
	if err != nil {
		return nil, err
	}
	return parseArticlePage(id, fetchURL, body)
}

// buildArticleURL constructs a www.sohu.com article URL from an ID or URL.
func buildArticleURL(wwwBase, id string) string {
	if strings.HasPrefix(id, "http://") || strings.HasPrefix(id, "https://") {
		return id
	}
	// Strip leading /a/ if included.
	id = strings.TrimPrefix(id, "/a/")
	// Strip trailing .shtml if included.
	id = strings.TrimSuffix(id, ".shtml")
	return wwwBase + "/a/" + id + ".shtml"
}

// parseArticlePage extracts article fields from Sohu HTML.
// It tries LD+JSON first, then falls back to meta tags and HTML selectors.
func parseArticlePage(id, fetchURL string, body []byte) (*ArticleDetail, error) {
	s := string(body)

	d := &ArticleDetail{
		ID:  extractIDFromURL(fetchURL, id),
		URL: fetchURL,
	}

	// Try LD+JSON block.
	if ld := extractLDJSON(s); ld != nil {
		d.Title = ld.Headline
		d.Summary = ld.Description
		d.PublishedAt = normalizeTime(ld.DatePublished)
		d.Author = ld.Author.Name
		d.Source = ld.Publisher.Name
	}

	// Fill gaps from meta tags.
	if d.Title == "" {
		d.Title = extractMeta(s, "og:title")
	}
	if d.Title == "" {
		d.Title = extractMeta(s, "twitter:title")
	}
	if d.Summary == "" {
		d.Summary = extractMeta(s, "description")
	}
	if d.Author == "" {
		d.Author = extractMeta(s, "author")
	}
	if d.PublishedAt == "" {
		d.PublishedAt = normalizeTime(extractMeta(s, "article:published_time"))
	}

	// Keywords.
	if kw := extractMeta(s, "keywords"); kw != "" {
		d.Keywords = splitKeywords(kw)
	}

	// Body text from article element.
	d.Body = extractArticleBody(s)

	return d, nil
}

// extractIDFromURL derives the article ID from the URL or falls back to the
// user-supplied id string.
func extractIDFromURL(fetchURL, fallback string) string {
	// URL form: https://www.sohu.com/a/123456_78901.shtml
	for _, part := range strings.Split(fetchURL, "/") {
		part = strings.TrimSuffix(part, ".shtml")
		if len(part) > 0 && strings.ContainsAny(part[:1], "0123456789") {
			return part
		}
	}
	return fallback
}

// extractLDJSON pulls the first application/ld+json block from the HTML and
// tries to decode it as a NewsArticle.
func extractLDJSON(s string) *ldJSON {
	const open = `<script type="application/ld+json">`
	const close = `</script>`
	start := strings.Index(s, open)
	if start < 0 {
		return nil
	}
	start += len(open)
	end := strings.Index(s[start:], close)
	if end < 0 {
		return nil
	}
	raw := s[start : start+end]
	var ld ldJSON
	if err := json.Unmarshal([]byte(raw), &ld); err != nil {
		return nil
	}
	if ld.Headline == "" {
		return nil
	}
	return &ld
}

// extractMeta returns the content of a <meta property/name="key"> tag.
func extractMeta(s, key string) string {
	for _, attr := range []string{`property="` + key + `"`, `name="` + key + `"`} {
		idx := strings.Index(s, attr)
		if idx < 0 {
			continue
		}
		sub := s[idx:]
		ci := strings.Index(sub, `content="`)
		if ci < 0 {
			continue
		}
		ci += len(`content="`)
		end := strings.Index(sub[ci:], `"`)
		if end < 0 {
			continue
		}
		return sub[ci : ci+end]
	}
	return ""
}

// extractArticleBody extracts plain text from the article body element.
func extractArticleBody(s string) string {
	// Try <article class="article"> first, then <div class="article-text">.
	for _, open := range []string{`<article class="article">`, `<div class="article-text">`} {
		start := strings.Index(s, open)
		if start < 0 {
			continue
		}
		end := strings.Index(s[start:], "</article>")
		if end < 0 {
			end = strings.Index(s[start:], "</div>")
		}
		if end < 0 {
			continue
		}
		fragment := s[start : start+end]
		return stripTags(fragment)
	}
	return ""
}

// stripTags removes HTML tags and collapses whitespace.
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			b.WriteRune(' ')
		case !inTag:
			b.WriteRune(r)
		}
	}
	// Collapse whitespace.
	parts := strings.Fields(b.String())
	return strings.Join(parts, " ")
}

// normalizeTime tries to parse common Sohu time formats and return RFC3339 UTC.
func normalizeTime(s string) string {
	if s == "" {
		return ""
	}
	formats := []string{
		time.RFC3339,
		"2006-01-02T15:04:05-07:00",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	for _, f := range formats {
		if t, err := time.ParseInLocation(f, s, loc); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}

// splitKeywords splits a comma-separated keyword string into a slice.
func splitKeywords(s string) []string {
	raw := strings.Split(s, ",")
	out := make([]string, 0, len(raw))
	for _, k := range raw {
		k = strings.TrimSpace(k)
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

// searchResponse is the JSON envelope from search.sohu.com search (if available).
// Sohu search actually returns HTML; this struct is a placeholder for any
// structured endpoint that may be available.
type searchResponse struct {
	Status int             `json:"status"`
	Data   []searchArticle `json:"data"`
}

type searchArticle struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Desc  string `json:"desc"`
	Date  string `json:"date"`
}

// Search fetches search results from Sohu search for the given query.
// It parses the HTML result page and returns a slice of SearchResult.
func (c *Client) Search(ctx context.Context, query string, page, limit int) ([]SearchResult, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	u := fmt.Sprintf("%s/?query=%s&page=%d&num=%d",
		c.cfg.SearchBase, url.QueryEscape(query), page, limit)

	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	results := parseSearchHTML(string(body))
	if limit > 0 && limit < len(results) {
		results = results[:limit]
	}
	return results, nil
}

// parseSearchHTML extracts search results from the Sohu search HTML page.
func parseSearchHTML(s string) []SearchResult {
	var results []SearchResult
	// Each result is wrapped in a <li class="result-item"> or similar.
	const itemOpen = `class="result-item"`
	remaining := s
	for {
		idx := strings.Index(remaining, itemOpen)
		if idx < 0 {
			break
		}
		remaining = remaining[idx+len(itemOpen):]

		// Find the next result boundary or end of list.
		nextIdx := strings.Index(remaining, itemOpen)
		var chunk string
		if nextIdx < 0 {
			chunk = remaining
		} else {
			chunk = remaining[:nextIdx]
		}

		r := parseSearchItem(chunk)
		if r.Title != "" || r.URL != "" {
			results = append(results, r)
		}

		if nextIdx < 0 {
			break
		}
	}
	return results
}

// parseSearchItem extracts title, URL, summary, and date from one search result chunk.
func parseSearchItem(chunk string) SearchResult {
	var r SearchResult
	// Title and URL from <h3><a href="...">...</a></h3>.
	if href, text, ok := extractAnchor(chunk, "<h3>"); ok {
		r.URL = href
		r.Title = text
	}
	// Summary from class="result-desc".
	r.Summary = extractClassContent(chunk, "result-desc")
	// Date from class="time".
	r.PublishedAt = normalizeTime(extractClassContent(chunk, "time"))
	return r
}

// extractAnchor finds the first <a> tag after needle and returns (href, text, true).
func extractAnchor(s, needle string) (href, text string, ok bool) {
	idx := strings.Index(s, needle)
	if idx < 0 {
		return "", "", false
	}
	s = s[idx:]
	aStart := strings.Index(s, "<a ")
	if aStart < 0 {
		return "", "", false
	}
	s = s[aStart:]
	hrefIdx := strings.Index(s, `href="`)
	if hrefIdx < 0 {
		return "", "", false
	}
	hrefIdx += len(`href="`)
	hrefEnd := strings.Index(s[hrefIdx:], `"`)
	if hrefEnd < 0 {
		return "", "", false
	}
	href = s[hrefIdx : hrefIdx+hrefEnd]

	closeTag := strings.Index(s, ">")
	if closeTag < 0 {
		return href, "", true
	}
	s = s[closeTag+1:]
	closeA := strings.Index(s, "</a>")
	if closeA < 0 {
		return href, "", true
	}
	text = stripTags(s[:closeA])
	return href, text, true
}

// extractClassContent returns the text content of the first element with the given class.
func extractClassContent(s, class string) string {
	needle := `class="` + class + `"`
	idx := strings.Index(s, needle)
	if idx < 0 {
		return ""
	}
	s = s[idx:]
	closeTag := strings.Index(s, ">")
	if closeTag < 0 {
		return ""
	}
	s = s[closeTag+1:]
	end := strings.Index(s, "<")
	if end < 0 {
		return strings.TrimSpace(stripTags(s))
	}
	return strings.TrimSpace(stripTags(s[:end]))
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
