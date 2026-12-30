package provider

import (
	"strings"
	"testing"
)

func TestTemplatesUniqueAndResolvable(t *testing.T) {
	seen := map[string]bool{}
	for _, tpl := range Templates() {
		if tpl.Key == "" || tpl.NameEN == "" || tpl.NameID == "" || tpl.Prompt == "" {
			t.Errorf("incomplete template: %+v", tpl)
		}
		if seen[tpl.Key] {
			t.Errorf("duplicate template key %q", tpl.Key)
		}
		seen[tpl.Key] = true
		if _, ok := FindTemplate(tpl.Key); !ok {
			t.Errorf("FindTemplate failed for %q", tpl.Key)
		}
	}
	if _, ok := FindTemplate("does-not-exist"); ok {
		t.Error("unknown template should not resolve")
	}
}

func TestSuggestSEO(t *testing.T) {
	body := "# Panduan Lengkap Optimasi SEO\n\nSEO adalah proses mengoptimalkan konten. Konten yang baik membantu peringkat pencarian.\n\n## Langkah\n- riset kata kunci\n- tulis konten berkualitas\n"
	seo := SuggestSEO("", body)
	if seo.MetaTitle == "" || len([]rune(seo.MetaTitle)) > 61 {
		t.Fatalf("meta title invalid: %q", seo.MetaTitle)
	}
	if seo.MetaDesc == "" || len([]rune(seo.MetaDesc)) > 156 {
		t.Fatalf("meta description invalid (%d chars): %q", len([]rune(seo.MetaDesc)), seo.MetaDesc)
	}
	if len(seo.Keywords) == 0 {
		t.Fatal("expected keywords")
	}
	if !containsStr(seo.Keywords, "konten") {
		t.Errorf("keywords should include frequent word 'konten': %v", seo.Keywords)
	}
	for _, k := range seo.Keywords {
		if k == "yang" || k == "the" || k == "dan" {
			t.Errorf("stopword leaked into keywords: %q", k)
		}
	}
	if strings.Contains(seo.MetaDesc, "#") {
		t.Errorf("markdown leaked into description: %q", seo.MetaDesc)
	}
}

func TestSuggestSEOUsesExplicitTitle(t *testing.T) {
	seo := SuggestSEO("Judul Pilihan Saya", "Isi konten biasa.")
	if seo.MetaTitle != "Judul Pilihan Saya" {
		t.Fatalf("meta title = %q", seo.MetaTitle)
	}
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
