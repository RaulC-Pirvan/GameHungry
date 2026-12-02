package content

import "testing"

// TestScoreLabel checks the boundaries of every band that matters.
func TestScoreLabel(t *testing.T) {
	cases := []struct {
		score float64
		want  string
	}{
		{0, "Disaster"},
		{0.9, "Disaster"},
		{1, "Unbearable"},
		{6.5, "Okay"},
		{6.9, "Okay"},
		{7, "Good"},
		{9.9, "Amazing"},
		{10, "Masterpiece"},
		{11, "Masterpiece"}, // clamped, no panic
		{-1, "Disaster"},    // clamped, no panic
	}
	for _, tc := range cases {
		if got := (Review{Score: tc.score}).ScoreLabel(); got != tc.want {
			t.Errorf("score %v: label = %q, want %q", tc.score, got, tc.want)
		}
	}
}

// TestScoreText checks decimals are shown only when needed.
func TestScoreText(t *testing.T) {
	cases := []struct {
		score float64
		want  string
	}{
		{7.5, "7.5"},
		{10, "10"},
		{7, "7"},
		{0, "0"},
		{9.9, "9.9"},
	}
	for _, tc := range cases {
		if got := (Review{Score: tc.score}).ScoreText(); got != tc.want {
			t.Errorf("score %v: text = %q, want %q", tc.score, got, tc.want)
		}
	}
}
