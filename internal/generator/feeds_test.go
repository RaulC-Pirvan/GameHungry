package generator

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteFeeds checks all three files, and that drafts stay out of them.
func TestWriteFeeds(t *testing.T) {
	contentDir := t.TempDir()
	outDir := t.TempDir()

	review := "---\ntitle: T & Co\ngame: G\nplatforms: [PC]\nscore: 8\nverdict: ok\nstatus: %s\ndate: 2026-01-01\n---\nbody\n"
	writeFile(t, filepath.Join(contentDir, "reviews", "published-game.md"), sprintf(review, "published"))
	writeFile(t, filepath.Join(contentDir, "reviews", "draft-game.md"), sprintf(review, "draft"))

	if err := WriteFeeds(contentDir, outDir, "https://example.com/"); err != nil {
		t.Fatal(err)
	}

	// sitemap.xml must be valid XML: home + 1 review.
	var sm urlset
	data, err := os.ReadFile(filepath.Join(outDir, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(data, &sm); err != nil {
		t.Fatalf("sitemap is not valid XML: %v", err)
	}
	if len(sm.URLs) != 2 || sm.URLs[1].Loc != "https://example.com/reviews/published-game/" {
		t.Errorf("sitemap urls = %+v", sm.URLs)
	}

	// robots.txt points at the sitemap.
	robots, _ := os.ReadFile(filepath.Join(outDir, "robots.txt"))
	if !strings.Contains(string(robots), "Sitemap: https://example.com/sitemap.xml") {
		t.Errorf("robots.txt = %q", robots)
	}

	// feed.xml must be valid XML with exactly one item, and "&" escaped.
	var feed rss
	data, err = os.ReadFile(filepath.Join(outDir, "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		t.Fatalf("feed is not valid XML: %v", err)
	}
	if len(feed.Channel.Items) != 1 || feed.Channel.Items[0].Title != "T & Co" {
		t.Errorf("feed items = %+v", feed.Channel.Items)
	}
	if strings.Contains(string(data), "draft-game") {
		t.Errorf("feed mentions a draft")
	}
}

// TestWriteFeedsBadBaseURL rejects a base URL without scheme or host.
func TestWriteFeedsBadBaseURL(t *testing.T) {
	for _, base := range []string{"", "example.com", "/relative"} {
		if err := WriteFeeds(t.TempDir(), t.TempDir(), base); err == nil {
			t.Errorf("accepted bad base url %q", base)
		}
	}
}
