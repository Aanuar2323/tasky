package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"strings"
	"time"
)

type Call struct{ ID, Name, Arguments string }
type Completion struct {
	Content, Reasoning             string
	Calls                          []Call
	PromptTokens, CompletionTokens int
}
type TurnRequest struct {
	Organization, User, Project, Area, Chat, Text, ReasoningEffort string
	Regenerate                                                     bool
	Uploads                                                        []Upload
}
type Upload struct {
	Name, MIME string
	Data       []byte
}
type Entry struct {
	ID       string   `json:"id"`
	TS       int64    `json:"ts"`
	Role     string   `json:"role"`
	Content  string   `json:"content"`
	File     Object   `json:"file"`
	Files    []Object `json:"files"`
	Meta     Object   `json:"meta,omitempty"`
	Stopped  bool     `json:"stopped,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Usage    Object   `json:"usage,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Model    string   `json:"model,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Error    Object   `json:"error,omitempty"`
}
type Prepared struct {
	User                    Entry
	Messages                []Object
	SystemText, SystemTools string
	MaxTokens               int
}
type ToolResult struct {
	OK, Fatal bool
	Content   string
	File      Object
}

// Dependencies must enforce membership, ownership and BL_estado at every operation.
type Dependencies interface {
	Validate(context.Context, TurnRequest) (provider, model string, tools bool, err error)
	Prepare(context.Context, TurnRequest) (Prepared, error)
	Complete(context.Context, []Object, string, bool, int, string, func(string, Object)) (Completion, error)
	Execute(context.Context, TurnRequest, string, Object) ToolResult
	Persist(context.Context, TurnRequest, Entry) error
}
type Service struct{ Deps Dependencies }

func makeID() string { b := make([]byte, 6); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (s Service) Run(ctx context.Context, req TurnRequest, emit func(string, Object)) (Entry, error) {
	if emit == nil {
		emit = func(string, Object) {}
	}
	if s.Deps == nil {
		return Entry{}, errors.New("chat unavailable")
	}
	provider, model, tools, err := s.Deps.Validate(ctx, req)
	if err != nil {
		return Entry{}, err
	}
	p, err := s.Deps.Prepare(ctx, req)
	if err != nil {
		return Entry{}, err
	}
	mode := "tools"
	if !tools {
		mode = "text"
	}
	r := Entry{ID: makeID(), TS: time.Now().UnixMilli(), Role: "assistant", Files: []Object{}, Provider: provider, Model: model}
	emit("start", Object{"messageId": r.ID, "userMessageId": p.User.ID, "provider": provider, "model": model, "mode": mode})
	emit("status", Object{"phase": "thinking", "label": "Preparando contexto"})
	build := func() []Object {
		system := p.SystemTools
		if mode == "text" {
			system = p.SystemText
		}
		m := []Object{{"role": "system", "content": system}}
		return append(m, p.Messages...)
	}
	messages := build()
	parts := []string{}
	reasoning := ""
	switched, nudged := false, false
	prompt, completion := 0, 0
	stopped := func(partial string) (Entry, error) {
		r.Content = strings.TrimSpace(strings.Join(append(parts, partial), "\n\n"))
		if r.Content == "" && len(r.Files) == 0 {
			return Entry{}, ctx.Err()
		}
		r.Stopped = true
		if len(r.Files) > 0 {
			r.File = r.Files[0]
		}
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if e := s.Deps.Persist(persistCtx, req, r); e != nil {
			return Entry{}, e
		}
		emit("done", Object{"message": r})
		return r, nil
	}

	for step := 0; step < 5; step++ {
		if err = ctx.Err(); err != nil {
			return stopped("")
		}
		label := "Pensando"
		if step > 0 {
			label = "Revisando resultados"
		}
		emit("status", Object{"phase": "thinking", "label": label})
		// Buffer model deltas until parsing so tool payloads cannot leak as visible chat.
		var partial strings.Builder
		filter := markerFilter{onHidden: func(name string) {
			label := "Usando herramientas"
			if name == "tasky-file" {
				label = "Preparando archivo"
			}
			emit("status", Object{"phase": "generating", "label": label})
		}}
		streamed := false
		push := func(text string) {
			if text == "" {
				return
			}
			if !streamed && len(parts) > 0 {
				text = "\n\n" + text
			}
			streamed = true
			partial.WriteString(text)
			emit("delta", Object{"text": text})
		}
		result, e := s.Deps.Complete(ctx, messages, mode, step == 4, p.MaxTokens, req.ReasoningEffort, func(kind string, data Object) {
			if kind == "delta" {
				push(filter.push(str(data["text"])))
			}
			if kind == "reasoning" || kind == "status" {
				emit(kind, data)
			}
		})
		if e != nil {
			if ctx.Err() != nil { /* Never persist hidden file/tool payloads. */
				return stopped(partial.String())
			}
			var le *llm.Error
			if !switched && mode == "tools" && (e.Error() == "tools_unsupported" || errors.As(e, &le) && le.Kind == "tools_unsupported") {
				switched = true
				mode = "text"
				r.Warnings = append(r.Warnings, "switched_to_text_mode")
				messages = build()
				step--
				emit("status", Object{"phase": "retrying", "label": "Adaptando al modelo"})
				continue
			}
			_, kind, human := errorContract(e)
			r.Content = strings.TrimSpace(strings.Join(append(parts, partial.String()), "\n\n"))
			r.Error = human
			if len(r.Files) > 0 {
				r.File = r.Files[0]
			}
			if ctx.Err() == nil {
				_ = s.Deps.Persist(ctx, req, r)
			}
			emit("error", Object{"kind": kind, "retriable": human["retriable"], "error": human, "message": r})
			return Entry{}, e
		}
		push(filter.flush())
		prompt += result.PromptTokens
		completion += result.CompletionTokens
		reasoning += result.Reasoning
		text := strings.TrimSpace(result.Content)
		calls := result.Calls
		if len(calls) == 0 {
			if recovered, visible := ExtractTextToolCalls(text); len(recovered) > 0 {
				calls = recovered
				text = visible
				r.Warnings = append(r.Warnings, "text_tool_calls")
			}
		}
		execute := func(name string, args Object) ToolResult {
			if name == "generate_file" {
				normalized, _ := NormalizeFileGenerated(args)
				if normalized == nil {
					return ToolResult{Content: "ERROR: el archivo no tiene contenido utilizable."}
				}
				args = normalized
				if str(args["editPath"]) != "" {
					name = "edit_file"
					args = Object{"path": args["editPath"], "changes": args["editChanges"], "filename": args["filename"]}
				}
			}
			if name == "edit_file" || name == "read_file" {
				if !IsReadablePath(str(args["path"]), req.Area) {
					return ToolResult{Content: "ERROR: ruta no permitida."}
				}
			} else if name != "generate_file" {
				return ToolResult{Content: "ERROR: herramienta no existe."}
			}
			res := s.Deps.Execute(ctx, req, name, args)
			if res.File != nil {
				r.Files = append(r.Files, res.File)
				emit("file", Object{"file": res.File})
			}
			return res
		}
		if mode == "text" {
			parsed := ParseTextModeResponse(text)
			r.Warnings = append(r.Warnings, parsed.Warnings...)
			for _, c := range calls {
				if c.Name == "generate_file" {
					if o := ParseToolArguments(c.Arguments); o != nil {
						parsed.Files = append(parsed.Files, o)
					}
				}
			}
			failed := false
			for _, f := range parsed.Files {
				if res := execute("generate_file", f); res.File == nil {
					failed = true
				}
			}
			if parsed.Content != "" {
				parts = append(parts, parsed.Content)
				if !streamed {
					emit("delta", Object{"text": parsed.Content})
				}
			}
			if failed {
				r.Warnings = append(r.Warnings, "file_generation_failed")
				parts = append(parts, "No pude crear el archivo porque su contenido llegó con errores de formato. Probá de nuevo o elegí un modelo con herramientas en el selector.")
			}
			break
		}
		if len(calls) == 0 && text == "" && !nudged && step < 4 {
			nudged = true
			r.Warnings = append(r.Warnings, "empty_answer_nudged")
			messages = append(messages, Object{"role": "user", "content": "Escribí ahora tu respuesta final para el usuario."})
			continue
		}
		if text != "" {
			parts = append(parts, text)
			if !streamed {
				emit("delta", Object{"text": text})
			}
		}
		if len(calls) == 0 || step == 4 {
			break
		}
		replay := []Object{}
		responses := []Object{}
		follow, fatal := false, false
		for _, c := range calls {
			args := ParseToolArguments(c.Arguments)
			res := ToolResult{Content: "ERROR: los argumentos no son un JSON válido."}
			if args != nil {
				res = execute(c.Name, args)
			}
			if c.Name == "generate_file" && args != nil && args["data"] != nil {
				b, _ := json.Marshal(args["data"])
				args["data"] = fmt.Sprintf("[contenido omitido: %d caracteres]", len(b))
			}
			b, _ := json.Marshal(args)
			replay = append(replay, Object{"id": c.ID, "type": "function", "function": Object{"name": c.Name, "arguments": string(b)}})
			responses = append(responses, Object{"role": "tool", "tool_call_id": c.ID, "name": c.Name, "content": res.Content})
			follow = follow || !res.OK || c.Name == "read_file"
			fatal = fatal || res.Fatal
		}
		messages = append(messages, Object{"role": "assistant", "content": text, "tool_calls": replay})
		messages = append(messages, responses...)
		if fatal || !follow {
			break
		}
	}
	if ctx.Err() != nil {
		return stopped("")
	}
	r.Content = strings.TrimSpace(strings.Join(parts, "\n\n"))
	if len(r.Files) > 0 {
		r.File = r.Files[0]
		if r.Content == "" {
			r.Content = "Listo: generé **" + str(r.File["name"]) + "**."
		}
	}
	if r.Content == "" {
		r.Content = strings.TrimSpace(reasoning)
		if r.Content == "" {
			return Entry{}, errors.New("El modelo no devolvió texto")
		}
		r.Warnings = append(r.Warnings, "content_from_reasoning")
	}
	r.Mode = mode
	r.Usage = Object{"prompt_tokens": prompt, "completion_tokens": completion}
	r.Meta = Object{"complete": len(r.Files) > 0, "taskPath": nil, "summary": nil}
	if r.File != nil {
		r.Meta["summary"] = r.File["summary"]
	}
	if err = s.Deps.Persist(ctx, req, r); err != nil {
		return Entry{}, err
	}
	emit("done", Object{"message": r})
	return r, nil
}
