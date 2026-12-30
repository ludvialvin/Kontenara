// Package httpapi berisi server HTTP (halaman + API JSON) Kontenara.
package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kontenara/internal/config"
	"kontenara/internal/database"
	"kontenara/internal/generator"
	"kontenara/internal/i18n"
	"kontenara/internal/job"
	"kontenara/internal/secret"
	"kontenara/internal/ui"
)

// Server adalah handler HTTP utama.
type Server struct {
	store    *database.Store
	gen      *generator.Service
	queue    *job.Queue
	renderer *ui.Renderer
	secure   bool
	mux      *http.ServeMux
	limiter  *loginLimiter
	cfg      *config.Config
	box      *secret.Box
	metrics  *metrics
	apiLimit *rateLimiter
	started  time.Time
	// uploadMaxBytes adalah batas ukuran request (default dari config).
	uploadMaxBytes int64
}

// Options mengatur konstruksi server.
type Options struct {
	SecureCookies bool
	Config        *config.Config
	Box           *secret.Box
}

// New membuat server baru.
func New(store *database.Store, gen *generator.Service, queue *job.Queue, opts Options) (*Server, error) {
	r, err := ui.NewRenderer()
	if err != nil {
		return nil, err
	}
	maxBytes := int64(64 << 20)
	if opts.Config != nil && opts.Config.MaxUploadMB > 0 {
		maxBytes = int64(opts.Config.MaxUploadMB) << 20
	}
	s := &Server{
		store: store, gen: gen, queue: queue, renderer: r, secure: opts.SecureCookies,
		mux: http.NewServeMux(), limiter: newLoginLimiter(), cfg: opts.Config, box: opts.Box,
		metrics: newMetrics(), apiLimit: newRateLimiter(120, time.Minute), started: time.Now(),
		uploadMaxBytes: maxBytes,
	}
	s.routes()
	return s, nil
}

// Handler mengembalikan handler HTTP dengan middleware keamanan, metrik,
// pembatasan ukuran request, dan rate limit API.
func (s *Server) Handler() http.Handler {
	h := securityHeaders(s.mux)
	h = s.metricsMiddleware(h)
	h = s.limitBodyMiddleware(h)
	h = s.apiRateMiddleware(h)
	return h
}

func (s *Server) routes() {
	m := s.mux
	m.Handle("GET /static/", s.staticHandler())
	m.Handle("GET /metrics", http.HandlerFunc(s.handleMetrics))

	// Autentikasi & akun
	m.HandleFunc("GET /login", s.pageLogin)
	m.HandleFunc("POST /login", s.handleLogin)
	m.HandleFunc("POST /login/2fa", s.handleLogin2FA)
	m.HandleFunc("GET /register", s.pageRegister)
	m.HandleFunc("POST /register", s.handleRegister)
	m.HandleFunc("GET /forgot-password", s.pageForgotPassword)
	m.HandleFunc("POST /forgot-password", s.handleForgotPassword)
	m.HandleFunc("GET /reset-password", s.pageResetPassword)
	m.HandleFunc("POST /reset-password", s.handleResetPassword)
	m.HandleFunc("POST /logout", s.handleLogout)
	m.HandleFunc("POST /lang", s.handleLang)

	// Halaman terautentikasi
	m.Handle("GET /{$}", s.auth(http.HandlerFunc(s.pageDashboard)))
	m.Handle("GET /content", s.auth(http.HandlerFunc(s.pageContent)))
	m.Handle("POST /content", s.auth(http.HandlerFunc(s.handleContentCreate)))
	m.Handle("GET /content/{id}", s.auth(http.HandlerFunc(s.pageContentDetail)))
	m.Handle("POST /content/{id}", s.auth(http.HandlerFunc(s.handleContentUpdate)))
	m.Handle("GET /content/{id}/export", s.auth(http.HandlerFunc(s.handleContentExport)))
	m.Handle("GET /video", s.auth(http.HandlerFunc(s.pageVideo)))
	m.Handle("POST /video", s.auth(http.HandlerFunc(s.handleVideoCreate)))
	m.Handle("GET /audio", s.auth(http.HandlerFunc(s.pageAudio)))
	m.Handle("POST /audio", s.auth(http.HandlerFunc(s.handleAudioCreate)))
	m.Handle("GET /providers", s.authAdmin(http.HandlerFunc(s.pageProviders)))
	m.Handle("GET /settings", s.auth(http.HandlerFunc(s.pageSettings)))
	m.Handle("POST /settings", s.authAdmin(http.HandlerFunc(s.handleSettingsSave)))
	m.Handle("GET /audit", s.auth(http.HandlerFunc(s.pageAudit)))
	m.Handle("GET /users", s.authAdmin(http.HandlerFunc(s.pageUsers)))
	m.Handle("GET /schedules", s.auth(http.HandlerFunc(s.pageSchedules)))
	m.Handle("GET /media/{id}", s.auth(http.HandlerFunc(s.serveMedia)))
	m.Handle("GET /media/{id}/thumb", s.auth(http.HandlerFunc(s.serveMedia)))

	// API JSON
	m.Handle("GET /api/stats", s.auth(http.HandlerFunc(s.apiStats)))
	m.Handle("GET /api/contents", s.auth(http.HandlerFunc(s.apiContents)))
	m.Handle("PUT /api/contents/{id}", s.auth(http.HandlerFunc(s.apiContentUpdate)))
	m.Handle("DELETE /api/contents/{id}", s.auth(http.HandlerFunc(s.apiContentDelete)))
	m.Handle("POST /api/contents/{id}/seo", s.auth(http.HandlerFunc(s.apiContentSEO)))
	m.Handle("POST /api/contents/{id}/refine", s.auth(http.HandlerFunc(s.apiContentRefine)))
	m.Handle("GET /api/providers", s.auth(http.HandlerFunc(s.apiProviders)))
	m.Handle("POST /api/providers", s.authAdmin(http.HandlerFunc(s.apiProviderCreate)))
	m.Handle("PUT /api/providers/{id}", s.authAdmin(http.HandlerFunc(s.apiProviderUpdate)))
	m.Handle("DELETE /api/providers/{id}", s.authAdmin(http.HandlerFunc(s.apiProviderDelete)))
	m.Handle("POST /api/providers/{id}/toggle", s.authAdmin(http.HandlerFunc(s.apiProviderToggle)))
	m.Handle("POST /api/providers/{id}/test", s.authAdmin(http.HandlerFunc(s.apiProviderTest)))
	m.Handle("POST /api/generate/content", s.auth(http.HandlerFunc(s.apiGenerateContent)))
	m.Handle("POST /api/generate/video", s.auth(http.HandlerFunc(s.apiGenerateVideo)))
	m.Handle("POST /api/generate/audio", s.auth(http.HandlerFunc(s.apiGenerateAudio)))
	m.Handle("GET /api/generate/stream", s.auth(http.HandlerFunc(s.apiGenerateStream)))
	m.Handle("DELETE /api/assets/{id}", s.auth(http.HandlerFunc(s.apiAssetDelete)))
	m.Handle("PUT /api/assets/{id}", s.auth(http.HandlerFunc(s.apiAssetUpdate)))
	m.Handle("GET /api/jobs", s.auth(http.HandlerFunc(s.apiJobs)))
	m.Handle("GET /api/jobs/{id}", s.auth(http.HandlerFunc(s.apiJobGet)))
	m.Handle("POST /api/jobs/{id}/retry", s.auth(http.HandlerFunc(s.apiJobRetry)))
	// Pengguna & akun
	m.Handle("GET /api/users", s.authAdmin(http.HandlerFunc(s.apiUsers)))
	m.Handle("POST /api/users", s.authAdmin(http.HandlerFunc(s.apiUserCreate)))
	m.Handle("PUT /api/users/{id}", s.authAdmin(http.HandlerFunc(s.apiUserUpdate)))
	m.Handle("DELETE /api/users/{id}", s.authAdmin(http.HandlerFunc(s.apiUserDelete)))
	m.Handle("POST /api/account/password", s.auth(http.HandlerFunc(s.apiChangePassword)))
	m.Handle("POST /api/account/2fa/setup", s.auth(http.HandlerFunc(s.api2FASetup)))
	m.Handle("POST /api/account/2fa/enable", s.auth(http.HandlerFunc(s.api2FAEnable)))
	m.Handle("POST /api/account/2fa/disable", s.auth(http.HandlerFunc(s.api2FADisable)))
	// Publikasi terjadwal
	m.Handle("GET /api/schedules", s.auth(http.HandlerFunc(s.apiSchedules)))
	m.Handle("POST /api/schedules", s.auth(http.HandlerFunc(s.apiScheduleCreate)))
	m.Handle("DELETE /api/schedules/{id}", s.auth(http.HandlerFunc(s.apiScheduleDelete)))
	m.Handle("GET /api/published", s.auth(http.HandlerFunc(s.apiPublished)))
	// Template & SEO
	m.Handle("GET /api/templates", s.auth(http.HandlerFunc(s.apiTemplates)))
	m.Handle("GET /api/seo/suggest", s.auth(http.HandlerFunc(s.apiSEOSuggest)))
	// Usage & audit
	m.Handle("GET /api/usage", s.auth(http.HandlerFunc(s.apiUsage)))
	m.Handle("GET /api/audit", s.authAdmin(http.HandlerFunc(s.apiAudit)))
	// Upload gambar referensi
	m.Handle("POST /api/uploads/image", s.auth(http.HandlerFunc(s.apiUploadImage)))
	m.HandleFunc("/", s.notFound)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; font-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- helpers

type ctxKey int

const (
	ctxAdmin ctxKey = iota
	ctxCSRF
)

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) langFrom(r *http.Request) string {
	if c, err := r.Cookie("cg_lang"); err == nil {
		return i18n.Normalize(c.Value)
	}
	if a := r.Header.Get("Accept-Language"); a != "" {
		return i18n.Normalize(a)
	}
	return i18n.Default
}

func themeFrom(r *http.Request) (pref, resolved string) {
	pref = "system"
	if c, err := r.Cookie("cg_theme"); err == nil {
		switch c.Value {
		case "system", "dark", "light":
			pref = c.Value
		}
	}
	resolved = "light"
	switch pref {
	case "dark":
		resolved = "dark"
	case "system":
		if r.Header.Get("Sec-CH-Prefers-Color-Scheme") == "dark" {
			resolved = "dark"
		} else if c, err := r.Cookie("cg_system_theme"); err == nil && c.Value == "dark" {
			resolved = "dark"
		}
	}
	return pref, resolved
}

func (s *Server) baseData(r *http.Request) ui.PageData {
	pref, resolved := themeFrom(r)
	lang := s.langFrom(r)
	d := ui.PageData{
		Lang:        lang,
		ThemePref:   pref,
		Theme:       resolved,
		CSRF:        csrfFrom(r),
		JSStrings:   ui.JSStrings(lang),
		CurrentYear: time.Now().Year(),
		SiteName:    "Kontenara",
	}
	if d.CSRF == "" {
		if c, err := r.Cookie("cg_csrf"); err == nil {
			d.CSRF = c.Value
		}
	}
	if u := currentUser(r); u != nil {
		d.Username = u.Username
		d.Role = u.Role
		d.User = u
		d.TwoFAEnabled = u.TwoFAEnabled
	}
	if st, err := s.store.GetSettings(r.Context()); err == nil && st.SiteName != "" {
		d.SiteName = st.SiteName
	}
	return d
}

func csrfFrom(r *http.Request) string {
	if v, ok := r.Context().Value(ctxCSRF).(string); ok {
		return v
	}
	return ""
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeErr(w http.ResponseWriter, status int, msg string) {
	s.writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (s *Server) renderPage(w http.ResponseWriter, r *http.Request, active string, data ui.PageData) {
	if data.CSRF == "" {
		data.CSRF = csrfFrom(r)
	}
	if data.SiteName == "" {
		if st, err := s.store.GetSettings(r.Context()); err == nil && st.SiteName != "" {
			data.SiteName = st.SiteName
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.Render(active, data)
	if err != nil {
		log.Printf("render %s: %v", active, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func parseInt(s string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return v
}

func errStatus(err error) (int, string) {
	switch {
	case errors.Is(err, database.ErrNotFound):
		return http.StatusNotFound, "data tidak ditemukan"
	case errors.Is(err, generator.ErrNoProvider):
		return http.StatusBadRequest, err.Error()
	default:
		return http.StatusBadRequest, err.Error()
	}
}

// ---------------------------------------------------------------- limiter

type loginLimiter struct {
	mu   sync.Mutex
	hits map[string]*hitEntry
}

type hitEntry struct {
	count int
	until time.Time
}

func newLoginLimiter() *loginLimiter { return &loginLimiter{hits: map[string]*hitEntry{}} }

func (l *loginLimiter) allow(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	e, ok := l.hits[key]
	if !ok || now.After(e.until) {
		l.hits[key] = &hitEntry{count: 1, until: now.Add(window)}
		return true
	}
	if e.count >= limit {
		return false
	}
	e.count++
	return true
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}

func (l *loginLimiter) blocked(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.hits[key]
	if !ok {
		return false
	}
	if time.Now().After(e.until) {
		delete(l.hits, key)
		return false
	}
	return e.count >= limit
}
