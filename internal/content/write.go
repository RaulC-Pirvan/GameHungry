package content

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// plainFlowItem is a list item that needs no quotes inside [ ]: PC, PS5, Xbox Series X.
var plainFlowItem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .+/]*[A-Za-z0-9+]$|^[A-Za-z0-9]$`)

// quote writes s as a YAML double-quoted string. Go's escapes (\" \\ \n \t \xNN \uNNNN) are
// all valid YAML escapes, so strconv.Quote gives exactly what YAML reads back.
func quote(s string) string { return strconv.Quote(s) }

// Marshal writes the review as a file in the same layout as the hand-written ones
// (docs/content-format.md): every field in the documented order, strings in double quotes,
// platforms inline, pros and cons one per line, a blank line, then the Markdown body ending
// with exactly one newline. The slug is the file name, not part of the file.
func (r Review) Marshal() []byte {
	var b bytes.Buffer
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", quote(r.Title))
	fmt.Fprintf(&b, "subtitle: %s\n", quote(r.Subtitle))
	fmt.Fprintf(&b, "game: %s\n", quote(r.Game))
	fmt.Fprintf(&b, "platforms: [%s]\n", flowList(r.Platforms))
	fmt.Fprintf(&b, "score: %s\n", r.ScoreText())
	fmt.Fprintf(&b, "verdict: %s\n", quote(r.Verdict))
	writeBlockList(&b, "pros", r.Pros)
	writeBlockList(&b, "cons", r.Cons)
	fmt.Fprintf(&b, "hero: %s\n", quote(r.Hero))
	fmt.Fprintf(&b, "youtube: %s\n", quote(r.YouTube))
	fmt.Fprintf(&b, "status: %s\n", r.Status) // draft | published, validated before writing
	fmt.Fprintf(&b, "date: %s\n", r.Date.Format("2006-01-02"))
	b.WriteString("---\n")

	// One blank line after the frontmatter, then the body with a single final newline.
	body := strings.TrimRight(strings.TrimLeft(r.Body, "\n"), " \t\n")
	b.WriteString("\n")
	if body != "" {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.Bytes()
}

// flowList writes "PC, PS5": plain where safe, quoted otherwise (commas, colons, brackets...).
func flowList(items []string) string {
	out := make([]string, len(items))
	for i, it := range items {
		if plainFlowItem.MatchString(it) && !reservedWord(it) {
			out[i] = it
		} else {
			out[i] = quote(it)
		}
	}
	return strings.Join(out, ", ")
}

// reservedWord: plain scalars YAML would read as something other than a string.
func reservedWord(s string) bool {
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no", "on", "off", "null", "y", "n":
		return true
	}
	_, err := strconv.ParseFloat(s, 64) // "360" would come back as a number
	return err == nil
}

// writeBlockList writes "key:" with one quoted "  - item" per line, or "key: []" when empty.
func writeBlockList(b *bytes.Buffer, key string, items []string) {
	if len(items) == 0 {
		fmt.Fprintf(b, "%s: []\n", key)
		return
	}
	fmt.Fprintf(b, "%s:\n", key)
	for _, it := range items {
		fmt.Fprintf(b, "  - %s\n", quote(it))
	}
}
