package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthAndUnported(t *testing.T) {
	s := New(Config{})
	for _, tc := range []struct {
		path string
		code int
	}{{"/health", 200}, {"/api/provider", 404}} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.code {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal("missing security headers")
		}
	}
}
func TestCORS(t *testing.T) {
	s := New(Config{Origins: []string{"https://example.test"}})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("OPTIONS", "/health", nil)
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("Access-Control-Request-Method", "GET")
	s.Handler().ServeHTTP(w, r)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://example.test" {
		t.Fatalf("preflight: %d %v", w.Code, w.Header())
	}
}
func TestLimitsAndValidation(t *testing.T) {
	s := New(Config{RateLimit: 1})
	r := httptest.NewRequest("GET", "/health", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatalf("rate: %d", w.Code)
	}
	if ValidID("../x") || ValidID(strings.Repeat("a", 65)) || !ValidID("X_2-a") {
		t.Fatal("id validation")
	}
	s = New(Config{})
	s.Handle("POST /test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/test", strings.NewReader("{"))
	r.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("json: %d", w.Code)
	}
}

func TestBodyLimitAndProjectValidation(t *testing.T) {
	s := New(Config{})
	s.Handle("POST /echo", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		path, body string
		status     int
	}{{"/echo", strings.Repeat("x", maxJSONBytes+1), 413}, {"/api/projects/bad.id/chat", "{}", 400}, {"/echo", "[1,2]", 204}, {"/echo", "true", 400}} {
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: got %d want %d", tc.path, w.Code, tc.status)
		}
	}
}
func TestAIRateLimitOnlyForChat(t *testing.T) {
	s := New(Config{AIRateLimit: 1})
	s.Handle("POST /api/projects/{id}/chat", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	s.Handle("POST /other", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		path   string
		status int
	}{{"/api/projects/a/chat", 204}, {"/other", 204}, {"/api/projects/a/chat", 429}} {
		r := httptest.NewRequest("POST", tc.path, nil)
		r.RemoteAddr = "192.0.2.5:123"
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
}
