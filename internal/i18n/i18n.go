// Package i18n menyediakan terjemahan dua bahasa (EN bawaan, ID) untuk UI.
package i18n

import (
	"strings"
)

// Kode bahasa yang didukung.
const (
	EN = "en"
	ID = "id"
)

// Default adalah bahasa utama aplikasi.
const Default = EN

var supported = []string{EN, ID}

// Languages mengembalikan daftar kode bahasa.
func Languages() []string { return append([]string(nil), supported...) }

// IsSupported melaporkan apakah bahasa didukung.
func IsSupported(lang string) bool {
	for _, l := range supported {
		if l == lang {
			return true
		}
	}
	return false
}

// Normalize memetakan kode bahasa apa pun ke bahasa yang didukung.
func Normalize(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case strings.HasPrefix(l, "id"):
		return ID
	case strings.HasPrefix(l, "en"):
		return EN
	}
	return Default
}

// Label mengembalikan nama bahasa asli.
func Label(lang string) string {
	switch Normalize(lang) {
	case ID:
		return "Bahasa Indonesia"
	}
	return "English"
}

var messages = map[string]map[string]string{
	EN: enMessages,
	ID: idMessages,
}

// T mengambil terjemahan; fallback ke bahasa Inggris lalu ke kunci.
func T(lang, key string) string {
	lang = Normalize(lang)
	if v, ok := messages[lang][key]; ok {
		return v
	}
	if v, ok := messages[EN][key]; ok {
		return v
	}
	return key
}

// Func mengembalikan fungsi terjemahan yang terikat ke bahasa.
func Func(lang string) func(string) string {
	return func(key string) string { return T(lang, key) }
}
