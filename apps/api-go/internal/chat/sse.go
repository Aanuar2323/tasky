package chat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type SSE struct {
	w      http.ResponseWriter
	mu     sync.Mutex
	done   chan struct{}
	closed bool
}

func NewSSE(w http.ResponseWriter) *SSE {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	s := &SSE{w: w, done: make(chan struct{})}
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-t.C:
				s.write(": ping\n\n")
			}
		}
	}()
	return s
}
func (s *SSE) write(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if _, err := fmt.Fprint(s.w, text); err != nil {
		s.closed = true
		close(s.done)
		return
	}
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}
func (s *SSE) Send(event string, data any) {
	if strings.ContainsAny(event, "\n\r") {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	b, err := json.Marshal(data)
	if err == nil {
		s.write("event: " + event + "\ndata: " + string(b) + "\n\n")
	}
}
func (s *SSE) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.done)
	}
}
