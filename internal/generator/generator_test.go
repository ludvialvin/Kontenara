package generator

import (
	"strings"
	"testing"

	"kontenara/internal/general"
)

func TestCountWords(t *testing.T) {
	if got := CountWords("satu dua tiga"); got != 3 {
		t.Fatalf("got %d", got)
	}
	if got := CountWords(""); got != 0 {
		t.Fatalf("empty got %d", got)
	}
}

func TestExtForMime(t *testing.T) {
	cases := []struct {
		kind, mime, want string
	}{
		{general.KindAudio, "audio/mpeg", ".mp3"},
		{general.KindAudio, "audio/mp4", ".m4a"},
		{general.KindVideo, "video/mp4", ".mp4"},
		{general.KindVideo, "video/webm", ".webm"},
		{general.KindAudio, "audio/wav", ".wav"},
	}
	for _, c := range cases {
		if got := extForMime(c.kind, c.mime); got != c.want {
			t.Errorf("extForMime(%s,%s) = %s, want %s", c.kind, c.mime, got, c.want)
		}
	}
}

func TestDeriveTitle(t *testing.T) {
	if got := deriveTitle("\n# Judul Artifisial\nIsi", "topik"); got != "Judul Artifisial" {
		t.Fatalf("deriveTitle = %q", got)
	}
	if got := deriveTitle("Isi tanpa judul", "topik"); got != "Isi tanpa judul" {
		t.Fatalf("deriveTitle fallback = %q", got)
	}
	if got := deriveTitle("", ""); got != "Untitled Content" {
		t.Fatalf("deriveTitle empty = %q", got)
	}
	if got := defaultTitle("video", "  "); !strings.Contains(got, "video") {
		t.Fatalf("defaultTitle = %q", got)
	}
}
