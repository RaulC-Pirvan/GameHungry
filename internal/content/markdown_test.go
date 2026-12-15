package content

import (
	"strings"
	"testing"
)

// TestRenderMarkdown checks the GFM features we rely on, plus raw HTML being dropped.
func TestRenderMarkdown(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    string // must appear in the output
		notWant string // must NOT appear (empty = skip)
	}{
		{"heading with id", "## Gameplay", `<h2 id="gameplay">`, ""},
		{"bold", "**loud**", "<strong>loud</strong>", ""},
		{"table", "| a | b |\n|---|---|\n| 1 | 2 |", "<table>", ""},
		{"task list", "- [x] done", `type="checkbox"`, ""},
		{"strikethrough", "~~old~~", "<del>old</del>", ""},
		{"autolink", "see https://example.com", `<a href="https://example.com">`, ""},
		{"raw html dropped", "<script>alert(1)</script>", "", "<script>"},
		{"uploaded image gets srcset",
			"![shot](/media/g/shot-0123456789-960.webp)",
			`srcset="/media/g/shot-0123456789-480.webp 480w, /media/g/shot-0123456789-960.webp 960w" sizes="(max-width: 760px) 100vw, 760px"`,
			""},
		{"any image is lazy", "![x](https://example.com/x.png)", `loading="lazy" decoding="async"`, ""},
		{"other image has no srcset", "![x](https://example.com/x-0123456789-960.webp)", "<img", "srcset"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RenderMarkdown(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			html := string(got)
			if tc.want != "" && !strings.Contains(html, tc.want) {
				t.Errorf("output %q does not contain %q", html, tc.want)
			}
			if tc.notWant != "" && strings.Contains(html, tc.notWant) {
				t.Errorf("output %q must not contain %q", html, tc.notWant)
			}
		})
	}
}
