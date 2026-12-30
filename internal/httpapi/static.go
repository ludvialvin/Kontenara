package httpapi

import (
	"bytes"
	"net/http"
	"time"

	"kontenara/internal/ui"
)

// staticHandler menyajikan aset yang di-embed (CSS, JS, ikon).
func (s *Server) staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len("/static/"):]
		if name == "" || name == ".." {
			http.NotFound(w, r)
			return
		}
		data, err := ui.Asset(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ctype := "application/octet-stream"
		switch {
		case hasSuffix(name, ".css"):
			ctype = "text/css; charset=utf-8"
		case hasSuffix(name, ".js"):
			ctype = "application/javascript; charset=utf-8"
		case hasSuffix(name, ".svg"):
			ctype = "image/svg+xml"
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, name, time.Now(), bytes.NewReader(data))
	})
}

func hasSuffix(s, suf string) bool {
	return len(s) >= len(suf) && s[len(s)-len(suf):] == suf
}
