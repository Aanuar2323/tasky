package chat

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"unicode/utf16"
)

type Handler struct {
	Remote       *storage.Remote
	Workspace    *storage.Workspace
	Cache        string
	Docs         docengine.Client
	Client       *llm.Client
	Target       func(context.Context) (llm.Target, llm.Model, error)
	Lock         func(string) func()
	Lifecycle    context.Context
	AllowChatGPT bool
	compactions  sync.WaitGroup
}

// WaitCompactions waits after the HTTP server has stopped accepting requests.
func (h *Handler) WaitCompactions() { h.compactions.Wait() }
func (h *Handler) Register(m interface{ Handle(string, http.Handler) }) {
	m.Handle("GET /api/projects/{id}/chatlog", http.HandlerFunc(h.get))
	m.Handle("POST /api/projects/{id}/chat", http.HandlerFunc(h.post))
}
func respond(w http.ResponseWriter, n int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(n)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, n int, msg string) { respond(w, n, Object{"error": msg}) }
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	q := TurnRequest{Project: r.PathValue("id"), Area: r.URL.Query().Get("areaId"), Chat: r.URL.Query().Get("chatId")}
	if !storage.ValidID(q.Project) {
		failure(w, 400, "id de proyecto inválido")
		return
	}
	if h.Lock != nil {
		defer h.Lock(q.Project)()
	}
	d := &legacyDeps{h: h}
	if e := d.scope(r.Context(), q); e != nil {
		writeLegacyError(w, e)
		return
	}
	raw, e := h.Remote.Chat(r.Context(), "read", d.root, q.Area, &q.Chat, nil)
	if e != nil {
		writeLegacyError(w, e)
		return
	}
	var log struct{ Entries []Object }
	if json.Unmarshal(raw, &log) != nil || log.Entries == nil {
		writeLegacyError(w, storage.ErrStorageUnavailable)
		return
	}
	respond(w, 200, Object{"entries": log.Entries})
}

var reasonRE = regexp.MustCompile(`^[\w-]{1,32}$`)

func decodeTurn(w http.ResponseWriter, r *http.Request) (TurnRequest, bool) {
	q := TurnRequest{Project: r.PathValue("id")}
	raw := Object{}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media == "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, 511<<20)
		mr, e := r.MultipartReader()
		if e != nil {
			failure(w, 400, "Datos inválidos")
			return q, false
		}
		for {
			p, e := mr.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				failure(w, 413, "Archivo demasiado grande")
				return q, false
			}
			if p.FileName() != "" {
				if p.FormName() != "attachments" || len(q.Uploads) >= 10 {
					p.Close()
					failure(w, 400, "Datos inválidos")
					return q, false
				}
				b, e := io.ReadAll(io.LimitReader(p, (50<<20)+1))
				p.Close()
				if e != nil || len(b) > 50<<20 {
					failure(w, 413, "Archivo demasiado grande")
					return q, false
				}
				q.Uploads = append(q.Uploads, Upload{Name: p.FileName(), MIME: p.Header.Get("Content-Type"), Data: b})
			} else {
				b, e := io.ReadAll(io.LimitReader(p, (10<<20)+1))
				p.Close()
				if e != nil || len(b) > 10<<20 {
					failure(w, 413, "Archivo demasiado grande")
					return q, false
				}
				raw[p.FormName()] = string(b)
			}
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		e := json.NewDecoder(r.Body).Decode(&raw)
		if e != nil {
			var max *http.MaxBytesError
			if errors.As(e, &max) {
				failure(w, 413, "Archivo demasiado grande")
			} else {
				failure(w, 400, "JSON inválido")
			}
			return q, false
		}
	}
	q.Area = str(raw["areaId"])
	q.Chat = str(raw["chatId"])
	q.Text = str(raw["message"])
	q.ReasoningEffort = str(raw["reasoningEffort"])
	q.Regenerate = raw["regenerate"] == true || raw["regenerate"] == "true"
	if raw["message"] == nil {
		a, _ := raw["messages"].([]any)
		if s := str(raw["messages"]); s != "" {
			_ = json.Unmarshal([]byte(s), &a)
		}
		for i := len(a) - 1; i >= 0; i-- {
			m := obj(a[i])
			if str(m["role"]) == "user" {
				q.Text = str(m["content"])
				break
			}
		}
	}
	if !storage.ValidID(q.Project) || !storage.ValidID(q.Area) || !storage.ValidID(q.Chat) || len(utf16.Encode([]rune(q.Text))) > 200000 || (raw["reasoningEffort"] != nil && !reasonRE.MatchString(q.ReasoningEffort)) {
		failure(w, 400, "Datos inválidos")
		return q, false
	}
	if !q.Regenerate && strings.TrimSpace(q.Text) == "" && len(q.Uploads) == 0 {
		failure(w, 400, "El mensaje está vacío")
		return q, false
	}
	return q, true
}
func (h *Handler) post(w http.ResponseWriter, r *http.Request) {
	q, ok := decodeTurn(w, r)
	if !ok {
		return
	}
	if h.Lock != nil {
		defer h.Lock(q.Project)()
	}
	d := &legacyDeps{h: h}
	if e := d.scope(r.Context(), q); e != nil {
		writeLegacyError(w, e)
		return
	}
	// Validate target before starting SSE or writing user input.
	if _, _, _, e := d.Validate(r.Context(), q); e != nil {
		writeLegacyError(w, e)
		return
	}
	service := Service{Deps: d}
	if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		s := NewSSE(w)
		defer s.Close()
		errorSent := false
		_, e := service.Run(r.Context(), q, func(event string, data Object) {
			if event == "error" {
				errorSent = true
			}
			s.Send(event, data)
		})
		if e != nil && r.Context().Err() == nil && !errorSent {
			_, kind, human := errorContract(e)
			s.Send("error", Object{"kind": kind, "retriable": human["retriable"], "error": human})
		}
		return
	}
	entry, e := service.Run(r.Context(), q, nil)
	if e != nil {
		writeLegacyError(w, e)
		return
	}
	respond(w, 200, Object{"id": entry.ID, "content": entry.Content, "meta": entry.Meta, "file": entry.File, "files": entry.Files})
}
func writeLegacyError(w http.ResponseWriter, e error) {
	var err *llm.Error
	switch {
	case errors.Is(e, storage.ErrStorageUnavailable), errors.Is(e, storage.ErrCatalogUnavailable):
		failure(w, 503, e.Error())
	case errors.As(e, &err):
		if err.Kind == "" && err.Status >= 400 && err.Status <= 499 {
			failure(w, err.Status, err.Message)
			return
		}
		n, kind, human := errorContract(e)
		respond(w, n, Object{"error": err.Message, "kind": kind, "retriable": human["retriable"], "errorHuman": human, "retryAfter": nil, "provider": nil, "upstreamStatus": func() any {
			if err.Status > 0 {
				return err.Status
			}
			return nil
		}()})

	default:
		failure(w, 500, "Error interno")
	}
}
