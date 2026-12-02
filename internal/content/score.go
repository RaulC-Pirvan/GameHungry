package content

import (
	"math"
	"strconv"
)

// scoreLabels[i] is the label for scores in [i, i+1); index 10 is a perfect 10.
var scoreLabels = [11]string{
	"Disaster",    // 0–0.9
	"Unbearable",  // 1–1.9
	"Painful",     // 2–2.9
	"Awful",       // 3–3.9
	"Bad",         // 4–4.9
	"Mediocre",    // 5–5.9
	"Okay",        // 6–6.9
	"Good",        // 7–7.9
	"Great",       // 8–8.9
	"Amazing",     // 9–9.9
	"Masterpiece", // 10
}

// ScoreLabel returns the word for the score, e.g. 9.2 -> "Amazing".
func (r Review) ScoreLabel() string {
	// Small epsilon so a float like 6.9999999 still counts as 7.
	i := int(math.Floor(r.Score + 1e-9))
	// Clamp, so an out-of-range score can never panic (validation should catch it first).
	i = max(0, min(i, 10))
	return scoreLabels[i]
}

// ScoreText formats the score with the fewest digits needed: 7.5, 10, 7.
func (r Review) ScoreText() string {
	return strconv.FormatFloat(r.Score, 'f', -1, 64)
}
