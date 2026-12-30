package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateLimiterAllowsUpToCapacity(t *testing.T) {
	l := newRateLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.allow("k") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.allow("k") {
		t.Fatal("4th request should be blocked")
	}
	if l.retryAfter("k") < 1 {
		t.Fatal("retryAfter should be positive")
	}
	// Kunci lain tidak terpengaruh.
	if !l.allow("other") {
		t.Fatal("independent key should be allowed")
	}
}

func TestRateLimiterResetsAfterPeriod(t *testing.T) {
	l := newRateLimiter(1, 20*time.Millisecond)
	if !l.allow("k") {
		t.Fatal("first should pass")
	}
	if l.allow("k") {
		t.Fatal("second should be blocked")
	}
	time.Sleep(30 * time.Millisecond)
	if !l.allow("k") {
		t.Fatal("should be allowed after the window")
	}
}

func TestGenerateEndpointRateLimited(t *testing.T) {
	s := &Server{apiLimit: newRateLimiter(2, time.Minute), metrics: newMetrics()}
	h := s.apiRateMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/generate/content", strings.NewReader("{}"))
		req.RemoteAddr = "10.0.0.9:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if call() != 200 || call() != 200 {
		t.Fatal("first two requests should pass")
	}
	if got := call(); got != http.StatusTooManyRequests {
		t.Fatalf("third request should be 429, got %d", got)
	}
}

func TestLimitBodyMiddleware(t *testing.T) {
	s := &Server{uploadMaxBytes: 10}
	h := s.limitBodyMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 64)
		_, err := r.Body.Read(buf)
		if err != nil && err.Error() != "EOF" {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(200)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/generate/content", strings.NewReader(strings.Repeat("a", 100)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body should be rejected, got %d", rec.Code)
	}
}

func TestMetricsRender(t *testing.T) {
	m := newMetrics()
	m.requests["POST|/api/x|200"] = 2
	m.durations["POST|/api/x|200"] = 0.5
	out := m.render(nil)
	for _, want := range []string{"kontenara_up 1", "kontenara_http_requests_total", `method="POST"`, "kontenara_http_requests_totals_total 0"} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}
}
