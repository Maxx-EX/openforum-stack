package handler

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// RSS handles GET /rss.xml: the newest public posts, so a self-hosted forum can
// be followed from any feed reader without an account.
func (h *Handler) RSS(c *gin.Context) {
	ctx := c.Request.Context()
	base := strings.TrimRight(h.Cfg.App.BaseURL, "/")
	site := h.Svc.SettingPublic(ctx, "site.name", "OpenForum")
	tagline := h.Svc.SettingPublic(ctx, "site.tagline", "Open, self-hosted community")

	items, _, err := h.Svc.ListPosts(ctx, 0, service.PostQuery{Sort: "new", Page: 1, Size: 30,
		Statuses: []string{model.PostPublished}})
	if err != nil {
		c.String(500, "feed unavailable")
		return
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">` + "\n<channel>\n")
	fmt.Fprintf(&b, "<title>%s</title>\n<link>%s/</link>\n<description>%s</description>\n",
		html.EscapeString(site), html.EscapeString(base), html.EscapeString(tagline))
	fmt.Fprintf(&b, "<language>zh-CN</language>\n<lastBuildDate>%s</lastBuildDate>\n",
		time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, `<atom:link href="%s/rss.xml" rel="self" type="application/rss+xml"/>`+"\n", html.EscapeString(base))
	for _, p := range items {
		link := fmt.Sprintf("%s/p/%s", base, p.PublicID)
		desc := strings.TrimSpace(p.Summary)
		if desc == "" {
			desc = truncateRunes(p.ContentText, 240)
		}
		fmt.Fprintf(&b, "<item>\n<title>%s</title>\n<link>%s</link>\n<guid isPermaLink=\"true\">%s</guid>\n",
			html.EscapeString(p.Title), html.EscapeString(link), html.EscapeString(link))
		if p.PublishedAt != nil {
			fmt.Fprintf(&b, "<pubDate>%s</pubDate>\n", p.PublishedAt.UTC().Format(time.RFC1123Z))
		}
		fmt.Fprintf(&b, "<description>%s</description>\n", html.EscapeString(desc))
		for _, t := range p.TagList {
			fmt.Fprintf(&b, "<category>%s</category>\n", html.EscapeString(t))
		}
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")

	c.Header("Cache-Control", "public, max-age=300")
	c.Data(200, "application/rss+xml; charset=utf-8", []byte(b.String()))
}

// CollectionFeed handles GET /collections/:id/feed.xml (:id is the slug), so a
// series can be followed outside the site — useful when the community is also
// used as a changelog or a newsletter archive.
func (h *Handler) CollectionFeed(c *gin.Context) {
	ctx := c.Request.Context()
	base := strings.TrimRight(h.Cfg.App.BaseURL, "/")
	slug := c.Param("id")
	view, err := h.Svc.CollectionDetail(ctx, 0, "", slug)
	if err != nil {
		c.String(404, "collection not found")
		return
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">` + "\n<channel>\n")
	fmt.Fprintf(&b, "<title>%s</title>\n<link>%s/collections/%s</link>\n<description>%s</description>\n",
		html.EscapeString(view.Title), html.EscapeString(base), html.EscapeString(view.Slug),
		html.EscapeString(truncateRunes(view.Summary, 240)))
	fmt.Fprintf(&b, "<language>zh-CN</language>\n<lastBuildDate>%s</lastBuildDate>\n",
		time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, `<atom:link href="%s/collections/%s/feed.xml" rel="self" type="application/rss+xml"/>`+"\n",
		html.EscapeString(base), html.EscapeString(view.Slug))
	items := view.Items
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i] // newest entry first
	}
	for _, p := range items {
		link := fmt.Sprintf("%s/p/%s", base, p.PublicID)
		desc := strings.TrimSpace(p.Summary)
		if desc == "" {
			desc = truncateRunes(p.ContentText, 240)
		}
		fmt.Fprintf(&b, "<item>\n<title>%s</title>\n<link>%s</link>\n<guid isPermaLink=\"true\">%s</guid>\n",
			html.EscapeString(p.Title), html.EscapeString(link), html.EscapeString(link))
		if p.PublishedAt != nil {
			fmt.Fprintf(&b, "<pubDate>%s</pubDate>\n", p.PublishedAt.UTC().Format(time.RFC1123Z))
		}
		fmt.Fprintf(&b, "<description>%s</description>\n", html.EscapeString(desc))
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")

	c.Header("Cache-Control", "public, max-age=300")
	c.Data(200, "application/rss+xml; charset=utf-8", []byte(b.String()))
}

// Sitemap handles GET /sitemap.xml for search engines: home, channels, tags and
// the latest posts and member profiles.
func (h *Handler) Sitemap(c *gin.Context) {
	ctx := c.Request.Context()
	base := strings.TrimRight(h.Cfg.App.BaseURL, "/")

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	add := func(loc, freq string, prio string) {
		fmt.Fprintf(&b, "<url><loc>%s</loc><changefreq>%s</changefreq><priority>%s</priority></url>\n",
			html.EscapeString(loc), freq, prio)
	}
	add(base+"/", "hourly", "1.0")
	add(base+"/channels", "daily", "0.7")
	add(base+"/videos", "daily", "0.7")
	add(base+"/market", "daily", "0.6")

	posts, _, err := h.Svc.ListPosts(ctx, 0, service.PostQuery{Sort: "new", Page: 1, Size: 100,
		Statuses: []string{model.PostPublished}})
	if err == nil {
		for _, p := range posts {
			add(fmt.Sprintf("%s/p/%s", base, p.PublicID), "weekly", "0.8")
		}
	}
	if cols, _, err := h.Svc.ListCollections(ctx, 0, 0, 1, 100); err == nil {
		for _, col := range cols {
			add(base+"/collections/"+col.Slug, "weekly", "0.6")
		}
	}
	if tags, err := h.Svc.TrendingTags(ctx, 50); err == nil {
		for _, t := range tags {
			add(base+"/tag/"+t.Name, "weekly", "0.5")
		}
	}
	b.WriteString("</urlset>\n")

	c.Header("Cache-Control", "public, max-age=300")
	c.Data(200, "application/xml; charset=utf-8", []byte(b.String()))
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
