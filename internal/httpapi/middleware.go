package httpapi

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------- metrik

// metrics mengumpulkan counter ringan untuk /metrics (format Prometheus).
type metrics struct {
	mu         sync.Mutex
	requests   map[string]int64 // key: method + " " + route + " " + status
	durations  map[string]float64
	inFlight   int64
	total      int64
	instanceUp time.Time
}

func newMetrics() *metrics {
	return &metrics{requests: map[string]int64{}, durations: map[string]float64{}, instanceUp: time.Now()}
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// Flush meneruskan flush untuk SSE.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func routeKey(r *http.Request) string {
	// Gunakan pola rute yang cocok agar label tidak meledak karena ID.
	if pattern := r.Pattern; pattern != "" {
		return pattern
	}
	return r.URL.Path
}

func (s *Server) metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		atomic.AddInt64(&s.metrics.inFlight, 1)
		defer atomic.AddInt64(&s.metrics.inFlight, -1)
		next.ServeHTTP(sw, r)
		elapsed := time.Since(start).Seconds()
		status := sw.status
		if status == 0 {
			status = 200
		}
		key := r.Method + "|" + routeKey(r) + "|" + fmt.Sprint(status)
		m := s.metrics
		m.mu.Lock()
		m.requests[key]++
		m.durations[key] += elapsed
		m.total++
		m.mu.Unlock()
	})
}

func (m *metrics) render(store tableCounter) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	w("# HELP kontenara_up Whether the application process is up.")
	w("# TYPE kontenara_up gauge")
	w("kontenara_up 1")
	w("# HELP kontenara_uptime_seconds Process uptime in seconds.")
	w("# TYPE kontenara_uptime_seconds gauge")
	w("kontenara_uptime_seconds %.0f", time.Since(m.instanceUp).Seconds())
	w("# HELP kontenara_http_requests_total Total HTTP requests by method, route and status.")
	w("# TYPE kontenara_http_requests_total counter")
	m.mu.Lock()
	keys := make([]string, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) != 3 {
			continue
		}
		w(`kontenara_http_requests_total{method="%s",route="%s",status="%s"} %d`, parts[0], parts[1], parts[2], m.requests[k])
	}
	w("# HELP kontenara_http_request_duration_seconds_sum Total request duration in seconds.")
	w("# TYPE kontenara_http_request_duration_seconds_sum counter")
	for _, k := range keys {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) != 3 {
			continue
		}
		w(`kontenara_http_request_duration_seconds_sum{method="%s",route="%s",status="%s"} %.6f`, parts[0], parts[1], parts[2], m.durations[k])
	}
	total := m.total
	m.mu.Unlock()
	w("# HELP kontenara_http_requests_totals_total Sum of all HTTP requests.")
	w("# TYPE kontenara_http_requests_totals_total counter")
	w("kontenara_http_requests_totals_total %d", total)
	w("# HELP kontenara_http_requests_in_flight Current in-flight requests.")
	w("# TYPE kontenara_http_requests_in_flight gauge")
	w("kontenara_http_requests_in_flight %d", atomic.LoadInt64(&m.inFlight))
	if store != nil {
		if counts, err := store.TableCounts(context.Background()); err == nil {
			w("# HELP kontenara_rows Number of rows in main tables.")
			w("# TYPE kontenara_rows gauge")
			names := make([]string, 0, len(counts))
			for k := range counts {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				w(`kontenara_rows{table="%s"} %d`, k, counts[k])
			}
		}
	}
	return b.String()
}

// tableCounter abstraksi agar metrik mudah diuji (menerima context).
type tableCounter interface {
	TableCounts(ctx context.Context) (map[string]int64, error)
}

// ---------------------------------------------------------------- rate limiter

// rateLimiter adalah token bucket sederhana per kunci.
type rateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*bucket
	capacity int
	period   time.Duration
}

type bucket struct {
	count int
	until time.Time
}

func newRateLimiter(limit int, period time.Duration) *rateLimiter {
	return &rateLimiter{buckets: map[string]*bucket{}, capacity: limit, period: period}
}

// allow mengembalikan true bila permintaan masih dalam batas.
func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, ok := l.buckets[key]
	if !ok || now.After(b.until) {
		l.buckets[key] = &bucket{count: 1, until: now.Add(l.period)}
		return true
	}
	if b.count >= l.capacity {
		return false
	}
	b.count++
	return true
}

// RetryAfter mengembalikan sisa detik hingga bucket reset.
func (l *rateLimiter) retryAfter(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		d := int(time.Until(b.until).Seconds())
		if d < 1 {
			return 1
		}
		return d
	}
	return 1
}

// apiRateMiddleware membatasi panggilan AI (/api/generate*) per pengguna.
// Batas dapat diatur lewat settings "rate_limit_generate" (default 30/menit).
func (s *Server) apiRateMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/generate/content" || r.URL.Path == "/api/generate/video" ||
			r.URL.Path == "/api/generate/audio" || r.URL.Path == "/api/generate/stream" ||
			r.URL.Path == "/api/generate/refine" {
			key := clientIP(r)
			if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
				key = "s:" + c.Value[:16]
			}
			if !s.apiLimit.allow(key) {
				w.Header().Set("Retry-After", fmt.Sprint(s.apiLimit.retryAfter(key)))
				s.writeErr(w, http.StatusTooManyRequests, "terlalu banyak permintaan generate, coba lagi nanti")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// limitBodyMiddleware membatasi ukuran body request sesuai MaxUploadMB.
func (s *Server) limitBodyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && s.uploadMaxBytes > 0 {
			r.Body = http.MaxBytesReader(w, r.Body, s.uploadMaxBytes)
		}
		next.ServeHTTP(w, r)
	})
}

// Hijack diteruskan bila diperlukan.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, fmt.Errorf("hijacking not supported")
}
