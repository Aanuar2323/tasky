package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func valueText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, p := range x {
			if s, ok := p.(string); ok {
				b.WriteString(s)
			} else if m, ok := p.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}
func responsesCallID(v any) string {
	s := fmt.Sprint(v)
	if regexp.MustCompile(`^[\w-]{1,64}$`).MatchString(s) {
		return s
	}
	h := sha256.Sum256([]byte(s))
	return "call_" + hex.EncodeToString(h[:16])
}
func mapValue(v any) map[string]any { m, _ := v.(map[string]any); return m }
func userResponseContent(v any) any {
	a, ok := v.([]any)
	if !ok {
		return valueText(v)
	}
	out := make([]map[string]any, 0, len(a))
	for _, p := range a {
		if s, ok := p.(string); ok {
			out = append(out, map[string]any{"type": "input_text", "text": s})
			continue
		}
		m := mapValue(p)
		if m["type"] == "image_url" {
			u, _ := m["image_url"].(string)
			if u == "" {
				u, _ = mapValue(m["image_url"])["url"].(string)
			}
			if u != "" {
				out = append(out, map[string]any{"type": "input_image", "image_url": u})
			}
		} else if text, ok := m["text"].(string); ok {
			out = append(out, map[string]any{"type": "input_text", "text": text})
		}
	}
	return out
}

// BuildResponsesBody transforms Tasky's chat message/tool format into the ChatGPT Responses contract.
func BuildResponsesBody(model string, messages, tools []map[string]any, effort string, choice any) map[string]any {
	functions := make([]map[string]any, 0, len(tools))
	names := map[string]bool{}
	for _, tool := range tools {
		fn := mapValue(tool["function"])
		if fn == nil {
			fn = tool
		}
		name, _ := fn["name"].(string)
		if name == "" {
			continue
		}
		names[name] = true
		description, _ := fn["description"].(string)
		parameters := fn["parameters"]
		if parameters == nil {
			parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		functions = append(functions, map[string]any{"type": "function", "name": name, "description": description, "parameters": parameters, "strict": false})
	}
	input := make([]map[string]any, 0, len(messages))
	instructions := []string{}
	for _, m := range messages {
		switch m["role"] {
		case "system", "developer":
			text := valueText(m["content"])
			if text == "" {
				continue
			}
			if len(input) == 0 {
				instructions = append(instructions, text)
			} else {
				input = append(input, map[string]any{"role": "developer", "content": text})
			}
		case "user":
			input = append(input, map[string]any{"role": "user", "content": userResponseContent(m["content"])})
		case "assistant":
			if text := valueText(m["content"]); text != "" {
				input = append(input, map[string]any{"role": "assistant", "content": text})
			}
			var calls []map[string]any
			switch c := m["tool_calls"].(type) {
			case []map[string]any:
				calls = c
			case []any:
				for _, v := range c {
					if item := mapValue(v); item != nil {
						calls = append(calls, item)
					}
				}
			}
			for _, tc := range calls {
				fn := mapValue(tc["function"])
				if fn == nil {
					fn = tc
				}
				name, _ := fn["name"].(string)
				if name == "" {
					continue
				}
				arg := fn["arguments"]
				if arg == nil {
					arg = "{}"
				}
				arguments, ok := arg.(string)
				if !ok {
					raw, _ := json.Marshal(arg)
					arguments = string(raw)
				}
				item := map[string]any{"type": "function_call", "call_id": responsesCallID(tc["id"]), "name": name, "arguments": arguments}
				if names[name] {
					item["namespace"] = "tasky"
				}
				input = append(input, item)
			}
		case "tool":
			input = append(input, map[string]any{"type": "function_call_output", "call_id": responsesCallID(m["tool_call_id"]), "output": valueText(m["content"])})
		}
	}
	body := map[string]any{"model": model, "input": input, "store": false, "stream": true}
	if len(instructions) > 0 {
		body["instructions"] = strings.Join(instructions, "\n\n")
	}
	if effort != "" {
		body["reasoning"] = map[string]string{"effort": effort}
	}
	if len(functions) > 0 {
		body["tools"] = []map[string]any{{"type": "namespace", "name": "tasky", "description": "Herramientas de Tasky para crear, editar y leer archivos del proyecto.", "tools": functions}}
		if s, ok := choice.(string); ok && s != "" && s != "auto" {
			body["tool_choice"] = s
		} else if c := mapValue(choice); c != nil {
			name, _ := mapValue(c["function"])["name"].(string)
			if name == "" {
				name, _ = c["name"].(string)
			}
			if name != "" {
				body["tool_choice"] = map[string]any{"type": "function", "name": name, "namespace": "tasky"}
			}
		}
	}
	return body
}

// ReadResponsesStream requires a terminal response.completed event, never treating
// a truncated stream or an incomplete response as a successful answer.
func ReadResponsesStream(r io.Reader, emit func(Event)) (Response, error) {
	return readResponsesStreamWithTools(r, emit, nil)
}
func readResponsesStreamWithTools(r io.Reader, emit func(Event), toolNames []string) (Response, error) {
	resolveName := func(name string) string {
		if name == "" || len(toolNames) == 0 || contains(toolNames, name) {
			return name
		}
		for _, prefix := range []string{"tasky.", "tasky__", "tasky/"} {
			if strings.HasPrefix(name, prefix) {
				trimmed := strings.TrimPrefix(name, prefix)
				if contains(toolNames, trimmed) {
					return trimmed
				}
			}
		}
		return name
	}
	type item struct {
		Type, ID, Name, Arguments string
		CallID                    string                        `json:"call_id"`
		Content                   []struct{ Type, Text string } `json:"content"`
	}
	type event struct {
		Type, Delta, Arguments string
		ItemID                 string                         `json:"item_id"`
		OutputIndex            *int                           `json:"output_index"`
		Item                   item                           `json:"item"`
		Error                  struct{ Code, Message string } `json:"error"`
		Response               struct {
			Model      string
			Usage      map[string]any
			Output     []item
			Error      struct{ Code, Message string } `json:"error"`
			Incomplete struct{ Reason string }        `json:"incomplete_details"`
		} `json:"response"`
	}
	type tracked struct {
		call   ToolCall
		itemID string
	}
	calls := map[int]*tracked{}
	out := Response{}
	complete := false
	refusal := ""
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 4<<20)
	data := []string{}
	feed := func(raw string) error {
		var ev event
		if raw == "" || raw == "[DONE]" || json.Unmarshal([]byte(raw), &ev) != nil {
			return nil
		}
		index := len(calls)
		if ev.OutputIndex != nil {
			index = *ev.OutputIndex
		} else if ev.ItemID != "" {
			for i, c := range calls {
				if c.itemID == ev.ItemID {
					index = i
					break
				}
			}
		}
		get := func() *tracked {
			c := calls[index]
			if c == nil {
				c = &tracked{}
				calls[index] = c
			}
			return c
		}
		set := func(c *tracked, it item) {
			if it.ID != "" {
				c.itemID = it.ID
			}
			if it.CallID != "" {
				c.call.ID = it.CallID
			}
			if it.Name != "" {
				c.call.Name = resolveName(it.Name)
			}
			if it.Arguments != "" {
				c.call.Arguments = it.Arguments
			}
		}
		switch ev.Type {
		case "response.output_text.delta":
			out.Content += ev.Delta
			if emit != nil && ev.Delta != "" {
				emit(Event{Type: "delta", Text: ev.Delta})
			}
		case "response.refusal.delta":
			refusal += ev.Delta
		case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
			out.Reasoning += ev.Delta
			if emit != nil && ev.Delta != "" {
				emit(Event{Type: "reasoning", Text: ev.Delta})
			}
		case "response.output_item.added":
			if ev.Item.Type == "function_call" {
				c := get()
				set(c, ev.Item)
				if emit != nil {
					emit(Event{Type: "tool_call", Name: c.call.Name, Index: index})
				}
			}
		case "response.function_call_arguments.delta":
			if c := calls[index]; c != nil {
				c.call.Arguments += ev.Delta
			}
		case "response.function_call_arguments.done":
			if c := calls[index]; c != nil {
				c.call.Arguments = ev.Arguments
			}
		case "response.output_item.done":
			if ev.Item.Type == "function_call" {
				set(get(), ev.Item)
			}
		case "response.completed":
			complete = true
			out.Model = ev.Response.Model
			if ev.Response.Usage != nil {
				u := ev.Response.Usage
				u["prompt_tokens"] = u["input_tokens"]
				u["completion_tokens"] = u["output_tokens"]
				out.Usage = u
			}
			fallbackCalls := len(calls) == 0
			for i, it := range ev.Response.Output {
				if it.Type == "function_call" && fallbackCalls {
					calls[i] = &tracked{call: ToolCall{ID: it.CallID, Name: resolveName(it.Name), Arguments: it.Arguments}}
				}
				if it.Type == "message" && out.Content == "" {
					for _, p := range it.Content {
						if p.Type == "output_text" {
							out.Content += p.Text
							if emit != nil {
								emit(Event{Type: "delta", Text: p.Text})
							}
						}
					}
				}
			}
		case "response.incomplete":
			return &Error{Kind: "chatgpt_incomplete", Message: "Respuesta incompleta (" + ev.Response.Incomplete.Reason + ")"}
		case "response.failed", "error":
			code := ev.Response.Error.Code
			msg := ev.Response.Error.Message
			if code == "" {
				code = ev.Error.Code
			}
			if msg == "" {
				msg = ev.Error.Message
			}
			kind := responsesErrorKind(code)
			status := responseCodeStatus(code)
			if kind == "unknown" {
				kind = "bad_gateway"
			}
			return &Error{Kind: kind, Status: status, Message: msg, Retriable: retryable(kind)}
		}
		return nil
	}
	for s.Scan() {
		line := strings.TrimSuffix(s.Text(), "\r")
		if line == "" {
			if err := feed(strings.Join(data, "\n")); err != nil {
				return out, err
			}
			data = nil
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := s.Err(); err != nil {
		return out, &Error{Kind: "interrupted", Retriable: true, Message: "Respuesta interrumpida"}
	}
	if len(data) > 0 {
		if err := feed(strings.Join(data, "\n")); err != nil {
			return out, err
		}
	}
	if !complete {
		return out, &Error{Kind: "interrupted", Retriable: true, Message: "Respuesta sin response.completed"}
	}
	if out.Content == "" && refusal != "" {
		out.Content = refusal
		if emit != nil {
			emit(Event{Type: "delta", Text: refusal})
		}
	}
	keys := make([]int, 0, len(calls))
	for i := range calls {
		keys = append(keys, i)
	}
	sort.Ints(keys)
	for _, i := range keys {
		c := calls[i].call
		if c.Name == "" {
			continue
		}
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d", len(out.ToolCalls))
		}
		if c.Arguments == "" {
			c.Arguments = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, c)
	}
	return out, nil
}
func responsesErrorKind(code string) string {
	switch code {
	case "subscription_sharing_user_not_eligible":
		return "chatgpt_not_eligible"
	case "subscription_sharing_usage_limit_exceeded":
		return "chatgpt_usage_limit"
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		return "unavailable"
	case "subscription_sharing_unsupported_capability":
		return "chatgpt_unsupported"
	case "subscription_sharing_route_not_supported":
		return "chatgpt_route"
	case "subscription_sharing_invalid_user":
		return "chatgpt_unauthorized"
	case "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		return "chatgpt_denied"
	}
	return "unknown"
}

// ResponsesCompletion accepts only OpenAI's fixed resource or an explicit HTTP
// loopback endpoint for synthetic tests. Credentials are never placed in a URL.
func ResponsesCompletion(ctx context.Context, client *http.Client, baseURL, token string, req Request, emit func(Event)) (Response, error) {
	idle := 120 * time.Second
	if n, e := strconv.Atoi(os.Getenv("TASKY_LLM_IDLE_MS")); e == nil && n > 0 {
		idle = time.Duration(n) * time.Millisecond
	}
	return responsesAttempt(ctx, client, baseURL, token, req, emit, idle)
}

type activityReader struct {
	io.Reader
	touch func()
}

func (r activityReader) Read(p []byte) (int, error) {
	n, e := r.Reader.Read(p)
	if n > 0 {
		r.touch()
	}
	return n, e
}
func responsesAttempt(parent context.Context, client *http.Client, baseURL, token string, req Request, emit func(Event), idle time.Duration) (out Response, err error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var timedOut atomic.Bool
	var mu sync.Mutex
	last := time.Now()
	var timer *time.Timer
	stopped := false
	mu.Lock()
	timer = time.AfterFunc(idle, func() {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return
		}
		if remaining := idle - time.Since(last); remaining > 0 {
			timer.Reset(remaining)
			return
		}
		timedOut.Store(true)
		cancel()
	})
	mu.Unlock()
	defer func() {
		mu.Lock()
		stopped = true
		timer.Stop()
		mu.Unlock()
		if parent.Err() != nil {
			err = &Error{Kind: "aborted", Message: "Solicitud cancelada"}
		} else if timedOut.Load() {
			err = &Error{Kind: "timeout", Message: "El modelo dejó de responder", Retriable: true}
		}
	}()
	touch := func() { mu.Lock(); last = time.Now(); timer.Reset(idle); mu.Unlock() }

	if token == "" {
		return Response{}, &Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión de ChatGPT requerida"}
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	if !trustedResponsesURL(baseURL) {
		return Response{}, &Error{Kind: "chatgpt_route", Message: "Ruta no permitida"}
	}
	if client == nil {
		client = &http.Client{}
	}
	payload, err := json.Marshal(BuildResponsesBody(req.Target.Model, req.Messages, req.Tools, req.ReasoningEffort, req.ToolChoice))
	if err != nil {
		return Response{}, err
	}
	h, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/responses", bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	h.Header.Set("Authorization", "Bearer "+token)
	h.Header.Set("Content-Type", "application/json")
	h.Header.Set("Accept", "text/event-stream")
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := safeClient.Do(h)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, &Error{Kind: "aborted", Message: "Solicitud cancelada"}
		}
		return Response{}, &Error{Kind: "network", Message: "No se pudo contactar ChatGPT", Retriable: true}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		var value struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		json.Unmarshal(raw, &value)
		kind := responsesErrorKind(value.Error.Code)
		if kind == "unknown" {
			switch res.StatusCode {
			case 401:
				kind = "chatgpt_unauthorized"
			case 403:
				kind = "chatgpt_forbidden"
			default:
				kind = classify(res.StatusCode, string(raw))
			}
		}
		message := strings.ReplaceAll(value.Error.Message, token, "[redacted]")
		if message == "" {
			message = fmt.Sprintf("ChatGPT rechazó la solicitud (%d)", res.StatusCode)
		}
		var retryAfter *time.Duration
		if val := res.Header.Get("Retry-After"); val != "" {
			if seconds, e := strconv.ParseFloat(val, 64); e == nil && seconds >= 0 {
				d := time.Duration(min(seconds, 20) * float64(time.Second))
				retryAfter = &d
			}
		}
		return Response{}, &Error{Kind: kind, Status: res.StatusCode, Message: message, Retriable: retryable(kind), RetryAfter: retryAfter}
	}
	contentType := strings.ToLower(res.Header.Get("Content-Type"))
	if contentType != "" && !strings.Contains(contentType, "text/event-stream") {
		return Response{}, &Error{Kind: "bad_gateway", Status: res.StatusCode, Message: "ChatGPT no respondió con un stream de eventos"}
	}
	toolNames := []string{}
	for _, tool := range req.Tools {
		fn := mapValue(tool["function"])
		if fn == nil {
			fn = tool
		}
		if name, ok := fn["name"].(string); ok && name != "" {
			toolNames = append(toolNames, name)
		}
	}
	out, err = readResponsesStreamWithTools(activityReader{res.Body, touch}, emit, toolNames)
	if err == nil {
		out.FinishReason = "stop"
		if len(out.ToolCalls) > 0 {
			out.FinishReason = "tool_calls"
		}
		out.GenerationID = res.Header.Get("x-request-id")
		if out.GenerationID == "" {
			out.GenerationID = res.Header.Get("openai-request-id")
		}
	}
	return out, redactError(err, token)
}

func trustedResponsesURL(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && u.User == nil && u.RawQuery == "" && u.Fragment == "" && ((u.Scheme == "https" && u.Host == "api.openai.com" && u.Path == "/v1") || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")))
}

func responseCodeStatus(code string) int {
	switch responsesErrorKind(code) {
	case "chatgpt_not_eligible", "chatgpt_route", "chatgpt_denied":
		return 403
	case "chatgpt_usage_limit":
		return 429
	case "unavailable":
		return 503
	case "chatgpt_unsupported":
		return 400
	case "chatgpt_unauthorized":
		return 401
	}
	return 502
}
