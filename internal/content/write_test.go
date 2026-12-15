package content

import (
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"
)

// canonical is a review exactly as Marshal writes it: rewriting it must change nothing.
const canonical = `---
title: "Full Game Review"
subtitle: "One line"
game: "Full Game"
platforms: [PC, PS5, "Xbox Series X|S"]
score: 7.5
verdict: "Good, not great."
pros:
  - "Pro one"
  - "Pro \"two\""
cons: []
hero: "/media/full-game/hero-0123456789-1920.webp"
youtube: "dQw4w9WgXcQ"
status: published
date: 2025-06-01
---

## Intro

Some **text**.
`

// TestMarshalCanonical: parse + marshal of a file in the written format is byte-identical.
func TestMarshalCanonical(t *testing.T) {
	r, err := ParseReview([]byte(canonical))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(r.Marshal()); got != canonical {
		t.Errorf("rewrite changed the file:\n--- got\n%s\n--- want\n%s", got, canonical)
	}
}

// TestMarshalHandWritten: the hand-written review comes back unchanged, apart from the final
// newline Marshal always adds.
func TestMarshalHandWritten(t *testing.T) {
	data, err := os.ReadFile("../../content/reviews/battlefield-3-campaign.md")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseReview(data)
	if err != nil {
		t.Fatal(err)
	}
	want := append(bytes.TrimRight(data, "\n"), '\n')
	if got := r.Marshal(); !bytes.Equal(got, want) {
		t.Errorf("hand-written review changed when rewritten:\n--- got\n%s\n--- want\n%s", got, want)
	}
}

// TestMarshalRoundTrip: awkward values survive write + read exactly.
func TestMarshalRoundTrip(t *testing.T) {
	want := Review{
		Title:     `He said "hi": C:\games # not a comment`,
		Subtitle:  "- starts like a list item, ends with a colon:",
		Game:      "Ünïcödé 🎮 & <b>tags</b>",
		Platforms: []string{"PC", "360", "true", "Switch: OLED", "a, b", "[x]", "Xbox Series X|S"},
		Score:     10,
		Verdict:   "Line one\nline two\ttabbed",
		Pros:      []string{"'single'", `back\slash`, "#hash"},
		Cons:      nil,
		Hero:      "",
		YouTube:   "dQw4w9WgXcQ",
		Status:    "draft",
		Date:      time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC),
		Body:      "\nText with a line\n---\nthat looks like frontmatter.\n",
	}
	got, err := ParseReview(want.Marshal())
	if err != nil {
		t.Fatalf("written file does not parse: %v\n%s", err, want.Marshal())
	}
	got.HTML = ""
	if len(got.Cons) == 0 {
		got.Cons = nil // "cons: []" reads back as an empty, non-nil slice
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip changed the review:\n got %#v\nwant %#v", got, want)
	}
}

// TestMarshalBodyNewlines: one blank line before the body, exactly one newline at the end.
func TestMarshalBodyNewlines(t *testing.T) {
	r := Review{Title: "T", Game: "G", Platforms: []string{"PC"}, Verdict: "v", Status: "draft",
		Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	for _, body := range []string{"Text", "\n\n\nText", "Text\n\n\n", "\nText  \n"} {
		r.Body = body
		if out := r.Marshal(); !bytes.HasSuffix(out, []byte("---\n\nText\n")) {
			t.Errorf("body %q written as ...%q", body, out[len(out)-12:])
		}
	}
	r.Body = ""
	if out := r.Marshal(); !bytes.HasSuffix(out, []byte("date: 2026-01-01\n---\n\n")) {
		t.Errorf("empty body written as ...%q", out[len(out)-24:])
	}
}
