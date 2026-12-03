package generator

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

// WriteFeeds writes sitemap.xml, robots.txt and feed.xml for the published reviews.
// baseURL is the public site address, e.g. https://gamehungry.example.
func WriteFeeds(contentDir, outDir, baseURL string) error {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("base url %q must be absolute, e.g. https://example.com", baseURL)
	}
	baseURL = strings.TrimSuffix(baseURL, "/") // so we can always add "/path"

	all, err := content.LoadReviews(filepath.Join(contentDir, "reviews"))
	if err != nil {
		return err
	}
	// Same rule as the HTML pages: drafts never go public.
	var published []content.Review
	for _, r := range all {
		if r.Status == "published" {
			published = append(published, r)
		}
	}

	if err := writeSitemap(outDir, baseURL, published); err != nil {
		return err
	}
	if err := writeRobots(outDir, baseURL); err != nil {
		return err
	}
	return writeRSS(outDir, baseURL, published)
}

// ---------- sitemap.xml ----------

// urlset is the root element of a sitemap (sitemaps.org protocol).
type urlset struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"` // YYYY-MM-DD
}

func writeSitemap(outDir, baseURL string, reviews []content.Review) error {
	sm := urlset{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}

	// Home page: last changed when the newest review was published (list is newest first).
	home := sitemapURL{Loc: baseURL + "/"}
	if len(reviews) > 0 {
		home.LastMod = reviews[0].Date.Format("2006-01-02")
	}
	sm.URLs = append(sm.URLs, home)

	for _, r := range reviews {
		sm.URLs = append(sm.URLs, sitemapURL{
			Loc:     baseURL + "/reviews/" + r.Slug + "/",
			LastMod: r.Date.Format("2006-01-02"),
		})
	}
	return writeXML(filepath.Join(outDir, "sitemap.xml"), sm)
}

// ---------- robots.txt ----------

func writeRobots(outDir, baseURL string) error {
	body := "User-agent: *\nAllow: /\n\nSitemap: " + baseURL + "/sitemap.xml\n"
	return os.WriteFile(filepath.Join(outDir, "robots.txt"), []byte(body), 0o644)
}

// ---------- feed.xml (RSS 2.0) ----------

type rss struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	LastBuildDate string    `xml:"lastBuildDate,omitempty"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"` // unique id; the URL never changes, so it works
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

func writeRSS(outDir, baseURL string, reviews []content.Review) error {
	feed := rss{
		Version: "2.0",
		Channel: rssChannel{
			Title:       "GameHungry",
			Link:        baseURL + "/",
			Description: "Written versions of my YouTube game reviews.",
		},
	}
	if len(reviews) > 0 {
		feed.Channel.LastBuildDate = reviews[0].Date.Format(time.RFC1123Z) // RSS date format
	}

	for _, r := range reviews {
		link := baseURL + "/reviews/" + r.Slug + "/"
		feed.Channel.Items = append(feed.Channel.Items, rssItem{
			Title:       r.Title,
			Link:        link,
			GUID:        link,
			PubDate:     r.Date.Format(time.RFC1123Z),
			Description: fmt.Sprintf("%s/10 (%s). %s", r.ScoreText(), r.ScoreLabel(), r.Verdict),
		})
	}
	return writeXML(filepath.Join(outDir, "feed.xml"), feed)
}

// writeXML marshals v as indented XML with the standard <?xml ...?> header.
func writeXML(path string, v any) error {
	data, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append([]byte(xml.Header), data...)
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
