package generator

import (
	"testing"

	"kontenara/internal/general"
)

func TestEstimateCostText(t *testing.T) {
	price := general.ModelPrice{Input: 1.0, Output: 2.0}
	// 1M input + 1M output = 1.0 + 2.0
	if got := EstimateCost(general.KindText, "m", 1_000_000, 1_000_000, 0, price); got != 3.0 {
		t.Fatalf("text cost = %v, want 3.0", got)
	}
	// Tanpa token = 0
	if got := EstimateCost(general.KindText, "m", 0, 0, 0, price); got != 0 {
		t.Fatalf("empty cost = %v, want 0", got)
	}
}

func TestEstimateCostVideoAudio(t *testing.T) {
	price := general.ModelPrice{PerVideo: 0.5, PerSecond: 0.1}
	if got := EstimateCost(general.KindVideo, "m", 0, 0, 10, price); got != 1.5 {
		t.Fatalf("video cost = %v, want 1.5", got)
	}
	if got := EstimateCost(general.KindAudio, "m", 0, 0, 20, price); got != 2.0 {
		t.Fatalf("audio cost = %v, want 2.0", got)
	}
	if got := EstimateCost(general.KindAudio, "m", 0, 0, 0, general.ModelPrice{}); got != 0 {
		t.Fatalf("no price should be 0, got %v", got)
	}
}

func TestParseTags(t *testing.T) {
	got := ParseTags("seo, Tutorial;#ai,, seo \n go")
	if len(got) != 4 {
		t.Fatalf("expected 4 unique tags, got %d: %v", len(got), got)
	}
	if got[0] != "seo" && got[0] != "SEO" {
		t.Errorf("unexpected first tag: %q", got[0])
	}
}
