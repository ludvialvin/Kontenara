package i18n

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"en": "en", "EN-us": "en", "id": "id", "Indonesian": "en",
		"": "en", "fr": "en", "id-ID": "id",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEveryEnglishKeyHasIndonesian(t *testing.T) {
	for k := range enMessages {
		if _, ok := idMessages[k]; !ok {
			t.Errorf("missing Indonesian translation for key %q", k)
		}
	}
	for k := range idMessages {
		if _, ok := enMessages[k]; !ok {
			t.Errorf("missing English translation for key %q", k)
		}
	}
}

func TestT(t *testing.T) {
	if got := T("id", "nav.dashboard"); got != "Dasbor" {
		t.Fatalf("id translation: %q", got)
	}
	if got := T("xx", "nav.dashboard"); got != "Dashboard" {
		t.Fatalf("fallback translation: %q", got)
	}
	if got := T("en", "no.such.key"); got != "no.such.key" {
		t.Fatalf("unknown key should return key: %q", got)
	}
}
