package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeadersMiddleware(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("unexpected X-Content-Type-Options: %q", got)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("missing CSP: %q", csp)
	}
}

func TestValidateProvider(t *testing.T) {
	ok := &providerPayload{Name: "OpenAI", Kind: "text", Mode: "cloud", BaseURL: "https://api.openai.com/v1"}
	if err := validateProvider(ok); err != nil {
		t.Fatalf("valid provider rejected: %v", err)
	}
	noName := &providerPayload{Kind: "text", BaseURL: "https://x"}
	if err := validateProvider(noName); err == nil {
		t.Fatal("missing name should be rejected")
	}
	badKind := &providerPayload{Name: "x", Kind: "image", BaseURL: "https://x"}
	if err := validateProvider(badKind); err == nil {
		t.Fatal("unknown kind should be rejected")
	}
	badURL := &providerPayload{Name: "x", Kind: "text", BaseURL: "ftp://x"}
	if err := validateProvider(badURL); err == nil {
		t.Fatal("non-http URL should be rejected")
	}
	defaulted := &providerPayload{Name: "x", Kind: "audio", BaseURL: "http://x"}
	if err := validateProvider(defaulted); err != nil || defaulted.Mode != "cloud" {
		t.Fatalf("mode should default to cloud: %+v err=%v", defaulted, err)
	}
}

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < 3; i++ {
		if !l.allow("ip", 3, 60000000000) {
			t.Fatalf("attempt %d should be allowed", i)
		}
	}
	if l.allow("ip", 3, 60000000000) {
		t.Fatal("limit should block after 3 attempts")
	}
	if l.blocked("ip", 3, 60000000000) != true {
		t.Fatal("blocked should be true")
	}
	l.reset("ip")
	if l.blocked("ip", 3, 60000000000) {
		t.Fatal("reset should unblock")
	}
}
