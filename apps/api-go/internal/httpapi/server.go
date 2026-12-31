// Package httpapi contains the transport layer. Business routes are registered
// explicitly; an unported route is never forwarded to the legacy server.
package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const maxJSONBytes = 10 * 1024 * 1024

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidID applies the existing project-ID contract.
func ValidID(id string) bool { return idRE.MatchString(id) }

type Config struct {
	Origins     []string
	RateLimit   int
	AIRateLimit int
}
type Server struct {
	mux      *http.ServeMux
	config   Config
	limits   *limiter
	aiLimits *limiter
}
type window struct {
	start time.Time
	count int
}
type limiter struct {
	mu        sync.Mutex
	entries   map[string]window
	lastSweep time.Time
	duration  time.Duration
	max       int
}

func newLimiter(max int, duration time.Duration) *limiter {
	return &limiter{entries: make(map[string]window), duration: duration, max: max}
}
func (l *limiter) check(ip string) (bool, int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.lastSweep.IsZero() || now.Sub(l.lastSweep) > l.duration {
		for k, v := range l.entries {
			if now.Sub(v.start) >= l.duration {
				delete(l.entries, k)
			}
		}
		l.lastSweep = now
	}
	v := l.entries[ip]
	if v.start.IsZero() || now.Sub(v.start) >= l.duration {
		v = window{start: now}
	}
	v.count++
	l.entries[ip] = v
	remaining := l.max - v.count
	if remaining < 0 {
		remaining = 0
	}
	reset := int(time.Until(v.start.Add(l.duration)).Seconds()) + 1
	return v.count <= l.max, remaining, reset
}
func New(cfg Config) *Server {
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = 600
	}
	if cfg.AIRateLimit <= 0 {
		cfg.AIRateLimit = 120
	}
	if len(cfg.Origins) == 0 {
		cfg.Origins = []string{"*"}
	}
	s := &Server{mux: http.NewServeMux(), config: cfg, limits: newLimiter(cfg.RateLimit, 15*time.Minute), aiLimits: newLimiter(cfg.AIRateLimit, time.Hour)}
	s.Handle("GET /health", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { WriteJSON(w, 200, map[string]bool{"ok": true}) }))
	return s
}

// Handle registers a Go 1.22+ ServeMux pattern before serving requests.
func (s *Server) Handle(pattern string, handler http.Handler) { s.mux.Handle(pattern, handler) }
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func errorJSON(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}
func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return h
	}
	return r.RemoteAddr
}
func security(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self';base-uri 'self';font-src 'self' https: data:;form-action 'self';frame-ancestors 'self';img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Set("Origin-Agent-Cluster", "?1")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-DNS-Prefetch-Control", "off")
	h.Set("X-Download-Options", "noopen")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Permitted-Cross-Domain-Policies", "none")
	h.Set("X-XSS-Protection", "0")
}
func (s *Server) cors(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	allowed := ""
	for _, o := range s.config.Origins {
		if o == "*" {
			allowed = "*"
			break
		}
		if o == origin && origin != "" {
			allowed = origin
			break
		}
	}
	if allowed != "" {
		w.Header().Set("Access-Control-Allow-Origin", allowed)
	}
	if len(s.config.Origins) != 1 || s.config.Origins[0] != "*" {
		w.Header().Add("Vary", "Origin")
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization,Accept")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
func setRateHeaders(w http.ResponseWriter, l *limiter, remaining, reset int) {
	w.Header().Set("RateLimit-Policy", fmt.Sprintf("%d;w=%d", l.max, int(l.duration.Seconds())))
	w.Header().Set("RateLimit", fmt.Sprintf("limit=%d, remaining=%d, reset=%d", l.max, remaining, reset))
}
func limit(w http.ResponseWriter, r *http.Request, l *limiter, msg string) bool {
	ok, left, reset := l.check(clientIP(r))
	setRateHeaders(w, l, left, reset)
	if !ok {
		w.Header().Set("Retry-After", fmt.Sprint(reset))
		errorJSON(w, 429, msg)
	}
	return ok
}
func parseJSON(w http.ResponseWriter, r *http.Request) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		return true
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBytes+1))
	if err != nil {
		errorJSON(w, 400, "JSON inválido")
		return false
	}
	if len(b) > maxJSONBytes {
		errorJSON(w, 413, "Archivo demasiado grande")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 {
		return true
	}
	if (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid(trimmed) {
		errorJSON(w, 400, "JSON inválido")
		return false
	}
	return true
}
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		security(w)
		if s.cors(w, r) {
			return
		}
		if !parseJSON(w, r) {
			return
		}
		if !limit(w, r, s.limits, "Demasiadas peticiones. Esperá unos minutos.") {
			return
		}
		const prefix = "/api/projects/"
		if strings.HasPrefix(r.URL.Path, prefix) {
			id := strings.SplitN(strings.TrimPrefix(r.URL.Path, prefix), "/", 2)[0]
			if !ValidID(id) {
				errorJSON(w, 400, "id de proyecto inválido")
				return
			}
		}
		if r.Method == "POST" && strings.HasPrefix(r.URL.Path, prefix) && strings.HasSuffix(r.URL.Path, "/chat") {
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, prefix), "/")
			if len(parts) == 2 && !limit(w, r, s.aiLimits, "Alcanzaste el límite de mensajes a la IA por esta hora.") {
				return
			}
		}
		s.mux.ServeHTTP(w, r)
	})
}
