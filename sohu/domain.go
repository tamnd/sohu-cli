// Package sohu exposes the sohu kit Domain: a driver a multi-domain host enables
// with a blank import, and the logic the standalone sohu binary shares with it.
package sohu

import (
	"context"
	"fmt"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

func init() { kit.Register(Domain{}) }

// Domain is the Sohu driver. It carries no state; the per-run client is built
// by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, hosts, and identity for this domain.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "sohu",
		Hosts:  []string{Host, "www.sohu.com", "news.sohu.com", "search.sohu.com"},
		Identity: kit.Identity{
			Binary: "sohu",
			Short:  "Read public Sohu news and hot topics",
			Long: `sohu turns sohu.com into a fast, scriptable command line.

Read trending search topics and the latest news articles from the open public
Sohu APIs, no key required.

Quick start:
  sohu hot                      show today's top 10 hot search terms
  sohu hot -n 5                 show top 5 hot terms
  sohu news                     10 latest news articles
  sohu news --channel sport     latest sports news
  sohu news -n 20 -o json       20 articles as JSON`,
			Site: Host,
			Repo: "https://github.com/tamnd/sohu-cli",
		},
	}
}

// Register installs the client factory and the sohu operations onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "hot",
		Group:   "topics",
		Summary: "List trending search topics on Sohu",
	}, listHot)

	kit.Handle(app, kit.OpMeta{
		Name:    "news",
		Group:   "articles",
		Summary: "Fetch latest news articles from Sohu",
	}, listNews)
}

// newClient builds a Client from the resolved kit Config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.cfg.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.cfg.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.cfg.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.cfg.Timeout = cfg.Timeout
		c.http.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- input structs ---

type hotInput struct {
	Limit   int     `kit:"flag,inherit" help:"max terms to show" default:"10"`
	Channel string  `kit:"flag" help:"channel filter (accepted but unused)" default:""`
	Client  *Client `kit:"inject"`
}

type newsInput struct {
	Limit   int     `kit:"flag,inherit" help:"max articles to show" default:"10"`
	Channel string  `kit:"flag" help:"channel: news, sport, ent, tech" default:"news"`
	Client  *Client `kit:"inject"`
}

// --- handlers ---

func listHot(ctx context.Context, in hotInput, emit func(HotTerm) error) error {
	terms, err := in.Client.HotTerms(ctx, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, t := range terms {
		if err := emit(t); err != nil {
			return err
		}
	}
	return nil
}

func listNews(ctx context.Context, in newsInput, emit func(Article) error) error {
	if in.Channel != "" && !ValidChannels[in.Channel] {
		return errs.Usage("unknown channel %q; use one of: news, sport, ent, tech", in.Channel)
	}
	articles, err := in.Client.LatestNews(ctx, in.Channel, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, a := range articles {
		if err := emit(a); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver ---

// Classify turns any accepted input into the canonical (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	if input == "" {
		return "", "", errs.Usage("sohu: empty input")
	}
	return "page", input, nil
}

// Locate returns the canonical URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	if uriType != "page" {
		return "", errs.Usage("sohu has no resource type %q", uriType)
	}
	return fmt.Sprintf("https://www.sohu.com/%s", id), nil
}

// mapErr converts library errors to kit error types with appropriate exit codes.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if err == ErrNotFound {
		return errs.NotFound("%s", err.Error())
	}
	return err
}
