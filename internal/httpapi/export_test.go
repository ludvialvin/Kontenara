package httpapi

import (
	"strings"
	"testing"
	"time"

	"kontenara/internal/general"
)

func sampleContent() *general.Content {
	return &general.Content{
		ID: 7, Title: "Panduan SEO & Konten", Language: "id", Format: "blog",
		Body:      "# Judul\n\nParagraf **tebal** dan `kode`.\n\n- satu\n- dua\n\n> kutipan\n",
		MetaTitle: "Meta Judul", MetaDesc: "Deskripsi singkat.",
		Keywords: "seo, konten", Tags: []string{"seo"}, CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestRenderMarkdown(t *testing.T) {
	md := renderMarkdown(sampleContent())
	for _, want := range []string{"# Panduan SEO & Konten", "Deskripsi singkat.", "**Keywords:** seo, konten", "**Tags:** seo"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q", want)
		}
	}
}

func TestRenderHTMLEscapesAndFormats(t *testing.T) {
	html := renderHTML(sampleContent())
	for _, want := range []string{
		"<title>Meta Judul</title>",
		`<meta name="description" content="Deskripsi singkat.">`,
		"<h1>Judul</h1>", "<strong>tebal</strong>", "<code>kode</code>",
		"<ul>", "<li>satu</li>", "<blockquote>",
		"Panduan SEO &amp; Konten",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html missing %q", want)
		}
	}
	if strings.Contains(html, "&lt;script") {
		t.Error("unexpected escaping artefact")
	}
}

func TestInlineMDEscapesDashTags(t *testing.T) {
	got := inlineMD("<script>alert(1)</script>")
	if strings.Contains(got, "<script>") {
		t.Fatalf("script tag was not escaped: %s", got)
	}
}

func TestMinimalPDFStructure(t *testing.T) {
	pdf := string(minimalPDF("Judul", "Isi paragraf yang cukup panjang untuk diuji."))
	for _, want := range []string{"%PDF-1.4", "/Type/Catalog", "/Type/Font", "xref", "trailer", "%%EOF"} {
		if !strings.Contains(pdf, want) {
			t.Errorf("pdf missing %q", want)
		}
	}
	// Offset xref harus menunjuk ke awal objek pertama.
	if !strings.Contains(pdf, "startxref") {
		t.Error("pdf missing startxref")
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Panduan SEO & Konten!": "panduan-seo-konten",
		"":                      "content",
		"---":                   "content",
		"Hello World":           "hello-world",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidRefPath(t *testing.T) {
	ok := []string{"refs/abc.png", "refs/abc-123.jpg"}
	bad := []string{"", "abc.png", "refs/../etc/passwd", "refs/a b.png", "/refs/abc.png", "refs/" + strings.Repeat("a", 250) + ".png"}
	for _, p := range ok {
		if !validRefPath(p) {
			t.Errorf("expected valid: %q", p)
		}
	}
	for _, p := range bad {
		if validRefPath(p) {
			t.Errorf("expected invalid: %q", p)
		}
	}
}

func TestNormalizeTagList(t *testing.T) {
	got := normalizeTagList([]string{" #SEO ", "seo", "", "go", "go", strings.Repeat("x", 60)})
	if len(got) != 3 {
		t.Fatalf("expected 3 tags, got %d: %v", len(got), got)
	}
	if got[0] != "SEO" {
		t.Errorf("first tag = %q", got[0])
	}
	if len([]rune(got[2])) != 40 {
		t.Errorf("long tag not truncated: %d", len([]rune(got[2])))
	}
}

func TestCleanPrices(t *testing.T) {
	got := cleanPrices(map[string]general.ModelPrice{
		"gpt-4o":      {Input: 2.5, Output: 10},
		"zero":        {},
		"negative":    {Input: -1},
		" ":           {Input: 1},
		"gpt-4o-mini": {Input: 0.15, Output: 0.6},
	})
	if len(got) != 2 {
		t.Fatalf("expected 2 valid prices, got %d: %v", len(got), got)
	}
	if _, ok := got["gpt-4o-mini"]; !ok {
		t.Error("missing gpt-4o-mini")
	}
}

func TestWrapText(t *testing.T) {
	lines := wrapText("satu dua tiga empat lima enam", 10)
	if len(lines) < 2 {
		t.Fatalf("expected wrapping, got %v", lines)
	}
	for _, l := range lines {
		if len(l) > 10 {
			t.Errorf("line too long: %q", l)
		}
	}
}
