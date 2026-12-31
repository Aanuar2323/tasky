// Package llm implements OpenAI-compatible provider requests without storing credentials.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Target struct{ Provider, BaseURL, APIKey, Model string }
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Event struct {
	Type, Text, Name string
	Index            int
}
type Profile struct {
	Temperature     *bool
	Tools           *bool
	MaxOutput       int
	ReasoningLevels []string
	Reasoning       bool
}
type Request struct {
	Target          Target
	Messages        []map[string]any
	Tools           []map[string]any
	ToolChoice      any
	Stream          bool
	Temperature     *float64
	MaxTokens       int
	ReasoningEffort string
	Profile         Profile
	OnEvent         func(Event)
}
type Response struct {
	Content, Reasoning, FinishReason, Model, GenerationID string
	ToolCalls                                             []ToolCall
	Usage                                                 any
}
type Error struct {
	Kind       string
	Status     int
	Message    string
	Retriable  bool
	RetryAfter *time.Duration
}

func (e *Error) Error() string { return e.Message }

type Client struct {
	HTTP      *http.Client
	RetryBase time.Duration
	OAuth     *LocalOAuthManager
	Learn     func(context.Context, Target, Profile) error
}

func (c *Client) Complete(ctx context.Context, req Request) (Response, error) {
	t := req.Target
	if t.Provider == "chatgpt" {
		if t.Model == "" {
			return Response{}, &Error{Kind: "not_configured", Message: "Elegí un modelo de ChatGPT"}
		}
		if c.OAuth == nil {
			return Response{}, &Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión de ChatGPT requerida"}
		}
		return c.OAuth.Complete(ctx, req)
	}
	if t.Provider != "openrouter" && t.Provider != "nvidia" {
		return Response{}, &Error{Kind: "not_configured", Message: "Proveedor no compatible o no configurado"}
	}
	if strings.TrimSpace(t.APIKey) == "" || t.Model == "" || t.BaseURL == "" {
		return Response{}, &Error{Kind: "not_configured", Message: "Proveedor no configurado"}
	}
	max := req.MaxTokens
	if max == 0 {
		max = req.Profile.MaxOutput
	}
	if max == 0 {
		max = 4096
	}
	if max < 256 {
		max = 256
	}
	body := map[string]any{"model": t.Model, "messages": req.Messages, "max_tokens": max, "stream": req.Stream}
	if req.Profile.Temperature == nil || *req.Profile.Temperature {
		temp := 0.3
		if req.Temperature != nil {
			temp = *req.Temperature
		}
		body["temperature"] = temp
	}
	if len(req.Tools) > 0 && (req.Profile.Tools == nil || *req.Profile.Tools) {
		body["tools"] = req.Tools
		choice := req.ToolChoice
		if choice == nil {
			choice = "auto"
		}
		body["tool_choice"] = choice
	}
	if req.ReasoningEffort != "" {
		found := false
		for _, level := range req.Profile.ReasoningLevels {
			if level == req.ReasoningEffort {
				found = true
			}
		}
		if !found {
			return Response{}, &Error{Kind: "invalid_reasoning", Status: 400, Message: "Nivel de razonamiento no admitido"}
		}
		if t.Provider == "openrouter" {
			body["reasoning"] = map[string]string{"effort": req.ReasoningEffort}
		} else {
			body["reasoning_effort"] = req.ReasoningEffort
		}
	} else if t.Provider == "openrouter" && req.Profile.Reasoning {
		body["reasoning"] = map[string]string{"effort": "low"}
	}
	if req.Stream {
		if t.Provider == "openrouter" {
			body["usage"] = map[string]bool{"include": true}
		} else {
			body["stream_options"] = map[string]bool{"include_usage": true}
		}
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 120 * time.Second}
	}
	direct := *httpClient
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	httpClient = &direct
	var last error
	retries := 0
	for attempt := 0; attempt < 7; attempt++ {
		data, _ := json.Marshal(body)
		h, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
		if err != nil {
			return Response{}, err
		}
		h.Header.Set("Content-Type", "application/json")
		h.Header.Set("Accept", "text/event-stream, application/json")
		h.Header.Set("Authorization", "Bearer "+t.APIKey)
		if t.Provider == "openrouter" {
			h.Header.Set("HTTP-Referer", "http://localhost:3000")
			h.Header.Set("X-Title", "Tasky")
		}
		r, err := httpClient.Do(h)
		if err != nil {
			if ctx.Err() != nil {
				return Response{}, &Error{Kind: "aborted", Message: "Solicitud cancelada"}
			}
			last = &Error{Kind: "network", Message: "No se pudo conectar con el proveedor", Retriable: true}
		} else if r.StatusCode < 200 || r.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			r.Body.Close()
			kind := classify(r.StatusCode, string(raw))
			safeMessage := strings.ReplaceAll(string(raw), t.APIKey, "[redacted]")
			if len(safeMessage) > 500 {
				safeMessage = safeMessage[:500]
			}
			last = &Error{Kind: kind, Status: r.StatusCode, Message: fmt.Sprintf("[%d] %s", r.StatusCode, safeMessage), Retriable: retryable(kind)}
			msg := strings.ToLower(string(raw))
			learn := func(p Profile) {
				if c.Learn != nil && ctx.Err() == nil {
					_ = c.Learn(ctx, t, p)
				}
			}
			if _, ok := body["tools"]; ok && kind == "tools_unsupported" {
				no := false
				learn(Profile{Tools: &no})
				return Response{}, last
			}
			if (r.StatusCode == 400 || r.StatusCode == 422) && strings.Contains(msg, "temperature") {
				if _, ok := body["temperature"]; ok {
					delete(body, "temperature")
					no := false
					learn(Profile{Temperature: &no})
					continue
				}
			}
			if req.ReasoningEffort == "" && (r.StatusCode == 400 || r.StatusCode == 422) && strings.Contains(msg, "reasoning") {
				if _, ok := body["reasoning"]; ok {
					delete(body, "reasoning")
					continue
				}
			}
			if (r.StatusCode == 400 || r.StatusCode == 422) && (strings.Contains(msg, "stream_options") || strings.Contains(msg, "usage")) {
				_, a := body["usage"]
				_, b := body["stream_options"]
				if a || b {
					delete(body, "usage")
					delete(body, "stream_options")
					continue
				}
			}
			if r.StatusCode == 400 || r.StatusCode == 413 || r.StatusCode == 422 {
				if match(`max_tokens|max_completion_tokens|maximum.{0,20}tokens|context length|context window`, msg) {
					limit := parseTokenLimit(msg)
					current := body["max_tokens"].(int)
					if limit >= 256 && limit < current {
						body["max_tokens"] = limit
						if !strings.Contains(msg, "context length") {
							learn(Profile{MaxOutput: limit})
						}
						continue
					}
					if current/2 >= 1024 {
						body["max_tokens"] = current / 2
						learn(Profile{MaxOutput: current / 2})
						continue
					}
				}
			}
			if r.StatusCode == 402 {
				m := regexp.MustCompile(`can only afford ([0-9]+)`).FindStringSubmatch(msg)
				if len(m) > 1 {
					n, _ := strconv.Atoi(m[1])
					n -= 32
					if n >= 512 && n < body["max_tokens"].(int) {
						body["max_tokens"] = n
						continue
					}
				}
			}
			if !retryable(kind) {
				return Response{}, last
			}
			if retries >= 2 {
				return Response{}, last
			}
			if seconds, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && seconds >= 0 {
				retries++
				if seconds > 20 {
					seconds = 20
				}
				select {
				case <-ctx.Done():
					return Response{}, ctx.Err()
				case <-time.After(time.Duration(seconds) * time.Second):
				}
				continue
			}
		} else {
			defer r.Body.Close()
			if req.Stream && strings.Contains(r.Header.Get("Content-Type"), "text/event-stream") {
				out, err := readStream(r.Body, req.OnEvent, r.Header.Get("x-generation-id"))
				return out, redactError(err, t.APIKey)
			}
			out, err := readJSON(r.Body, req.OnEvent, req.Stream, r.Header.Get("x-generation-id"))
			return out, redactError(err, t.APIKey)
		}
		if retries < 2 {
			retries++
		} else if _, ok := last.(*Error); ok {
			return Response{}, last
		}
		if attempt < 6 {
			delay := c.RetryBase
			if delay == 0 {
				delay = 800 * time.Millisecond
			}
			delay *= time.Duration(1 << attempt)
			select {
			case <-ctx.Done():
				return Response{}, ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	return Response{}, last
}
func retryable(kind string) bool {
	return kind == "rate_limited" || kind == "server_error" || kind == "bad_gateway" || kind == "unavailable" || kind == "network" || kind == "timeout"
}
func classify(status int, body string) string {
	b := strings.ToLower(body)
	switch status {
	case 400, 422:
		if strings.Contains(b, "tool") || strings.Contains(b, "function calling") {
			return "tools_unsupported"
		}
		if strings.Contains(b, "context") || strings.Contains(b, "max_tokens") || strings.Contains(b, "too many tokens") {
			return "context_length"
		}
		if status == 400 {
			return "bad_request"
		}
		return "unprocessable"
	case 401:
		return "unauthorized"
	case 402:
		return "payment_required"
	case 403:
		if strings.Contains(b, "moderation") || strings.Contains(b, "flagged") {
			return "moderation"
		}
		return "forbidden"
	case 404:
		if strings.Contains(b, "data policy") || strings.Contains(b, "privacy") {
			return "data_policy"
		}
		if strings.Contains(b, "model") {
			return "model_not_found"
		}
		return "not_found"
	case 408:
		return "timeout"
	case 413:
		return "payload_too_large"
	case 429:
		return "rate_limited"
	case 500, 504:
		return "server_error"
	case 502:
		return "bad_gateway"
	case 503:
		return "unavailable"
	}
	return "unknown"
}

type wireFunction struct {
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments"`
	Parameters json.RawMessage `json:"parameters"`
}

func (f wireFunction) rawArgs() json.RawMessage {
	if len(f.Arguments) > 0 && string(f.Arguments) != "null" {
		return f.Arguments
	}
	return f.Parameters
}

type wireToolCall struct {
	Index    int          `json:"index"`
	ID       string       `json:"id"`
	Function wireFunction `json:"function"`
	wireFunction
}

func (t wireToolCall) fn() wireFunction {
	if t.Function.Name != "" || len(t.Function.Arguments) > 0 || len(t.Function.Parameters) > 0 {
		return t.Function
	}
	return t.wireFunction
}

type wireMessage struct {
	Content          json.RawMessage `json:"content"`
	Reasoning        string          `json:"reasoning"`
	ReasoningContent string          `json:"reasoning_content"`
	ToolCalls        []wireToolCall  `json:"tool_calls"`
	FunctionCall     wireFunction    `json:"function_call"`
}
type wire struct {
	Model string `json:"model"`
	ID    string `json:"id"`
	Usage any    `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
	Choices []struct {
		Message      wireMessage `json:"message"`
		Delta        wireMessage `json:"delta"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
}

func textContent(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			s += p.Text
		}
	}
	return s
}
func args(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if len(raw) > 0 && string(raw) != "null" {
		return string(raw)
	}
	return "{}"
}
func readJSON(r io.Reader, emit func(Event), streaming bool, generation string) (Response, error) {
	var w wire
	if err := json.NewDecoder(r).Decode(&w); err != nil {
		return Response{}, err
	}
	if w.Error != nil {
		return Response{}, &Error{Kind: "bad_gateway", Message: w.Error.Message}
	}
	out := Response{Model: w.Model, Usage: w.Usage, GenerationID: generation}
	if out.GenerationID == "" {
		out.GenerationID = w.ID
	}
	if len(w.Choices) == 0 {
		return out, nil
	}
	ch := w.Choices[0]
	f := thinkFilter{}
	out.Content, out.Reasoning = f.push(textContent(ch.Message.Content), true)
	out.Reasoning = ch.Message.Reasoning + ch.Message.ReasoningContent + out.Reasoning
	out.FinishReason = ch.FinishReason
	for i, tc := range ch.Message.ToolCalls {
		id := tc.ID
		if id == "" {
			id = fmt.Sprintf("call_%d", i)
		}
		fn := tc.fn()
		if fn.Name != "" {
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: fn.Name, Arguments: args(fn.rawArgs())})
		}
	}
	if len(out.ToolCalls) == 0 && ch.Message.FunctionCall.Name != "" {
		fn := ch.Message.FunctionCall
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: "call_0", Name: fn.Name, Arguments: args(fn.rawArgs())})
	}
	if streaming && emit != nil {
		if out.Reasoning != "" {
			emit(Event{Type: "reasoning", Text: out.Reasoning})
		}
		for i, tc := range out.ToolCalls {
			emit(Event{Type: "tool_call", Name: tc.Name, Index: i})
		}
		if out.Content != "" {
			emit(Event{Type: "delta", Text: out.Content})
		}
	}
	return out, nil
}
func readStream(r io.Reader, emit func(Event), generation string) (Response, error) {
	out := Response{GenerationID: generation}
	calls := map[int]*ToolCall{}
	finished := false
	f := thinkFilter{}
	push := func(text string, final bool) {
		visible, reason := f.push(text, final)
		out.Content += visible
		out.Reasoning += reason
		if emit != nil {
			if reason != "" {
				emit(Event{Type: "reasoning", Text: reason})
			}
			if visible != "" {
				emit(Event{Type: "delta", Text: visible})
			}
		}
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if line == "[DONE]" {
			finished = true
			continue
		}
		if line == "" {
			continue
		}
		var w wire
		if json.Unmarshal([]byte(line), &w) != nil {
			continue
		}
		if w.Error != nil {
			return out, &Error{Kind: "bad_gateway", Message: w.Error.Message}
		}
		if out.Model == "" {
			out.Model = w.Model
		}
		if w.Usage != nil {
			out.Usage = w.Usage
		}
		if len(w.Choices) == 0 {
			continue
		}
		ch := w.Choices[0]
		d := ch.Delta
		if ch.FinishReason != "" {
			out.FinishReason = ch.FinishReason
			finished = true
		}
		reason := d.Reasoning + d.ReasoningContent
		if reason != "" {
			out.Reasoning += reason
			if emit != nil {
				emit(Event{Type: "reasoning", Text: reason})
			}
		}
		content := textContent(d.Content)
		if content != "" {
			push(content, false)
		}
		if len(d.ToolCalls) == 0 && (d.FunctionCall.Name != "" || len(d.FunctionCall.rawArgs()) > 0) {
			d.ToolCalls = []wireToolCall{{Index: 0, Function: d.FunctionCall}}
		}
		for _, tc := range d.ToolCalls {
			fn := tc.fn()
			entry := calls[tc.Index]
			if entry == nil {
				entry = &ToolCall{}
				calls[tc.Index] = entry
			}
			if tc.ID != "" {
				entry.ID = tc.ID
			}
			if fn.Name != "" {
				if entry.Name == "" && emit != nil {
					emit(Event{Type: "tool_call", Name: fn.Name, Index: tc.Index})
				}
				if entry.Name != fn.Name {
					entry.Name += fn.Name
				}
			}
			if len(fn.rawArgs()) > 0 {
				raw := fn.rawArgs()
				var fragment string
				if json.Unmarshal(raw, &fragment) == nil {
					entry.Arguments += fragment
				} else if string(raw) != "null" {
					entry.Arguments = args(raw)
				}
			}
		}
	}
	push("", true)
	if err := scanner.Err(); err != nil {
		return out, &Error{Kind: "interrupted", Message: "Respuesta interrumpida"}
	}
	if !finished {
		return out, &Error{Kind: "interrupted", Message: "Respuesta interrumpida"}
	}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, i := range indexes {
		if tc := calls[i]; tc != nil && tc.Name != "" {
			if tc.ID == "" {
				tc.ID = fmt.Sprintf("call_%d", i)
			}
			if tc.Arguments == "" {
				tc.Arguments = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, *tc)
		}
	}
	return out, nil
}

// thinkFilter buffers partial tags across SSE events.
type thinkFilter struct{ buf, close string }

func (f *thinkFilter) push(s string, final bool) (string, string) {
	f.buf += s
	var content, reasoning string
	opens := []string{"<think>", "<thinking>", "<reasoning>"}
	for len(f.buf) > 0 {
		tags := opens
		if f.close != "" {
			tags = []string{f.close}
		}
		idx, tag := -1, ""
		for _, t := range tags {
			i := strings.Index(f.buf, t)
			if i >= 0 && (idx < 0 || i < idx) {
				idx, tag = i, t
			}
		}
		if idx >= 0 {
			if f.close == "" {
				content += f.buf[:idx]
				f.close = "</" + tag[1:]
			} else {
				reasoning += f.buf[:idx]
				f.close = ""
			}
			f.buf = f.buf[idx+len(tag):]
			continue
		}
		keep := 0
		if !final {
			for _, t := range tags {
				for k := 1; k < len(t) && k <= len(f.buf); k++ {
					if strings.HasSuffix(f.buf, t[:k]) && k > keep {
						keep = k
					}
				}
			}
		}
		part := f.buf[:len(f.buf)-keep]
		if f.close == "" {
			content += part
		} else {
			reasoning += part
		}
		f.buf = f.buf[len(f.buf)-keep:]
		break
	}
	return content, reasoning
}

func parseTokenLimit(s string) int {
	for _, pattern := range []string{`max_(?:completion_)?tokens[^0-9]{0,80}?(?:<=|less than or equal to|at most|maximum(?: value)?(?: is| of)?|up to|cannot exceed|must be ≤)\s*([0-9]+)`, `(?:maximum|max) (?:output|completion) tokens?(?: is| of)?\s*([0-9]+)`, `supports? (?:at most|up to) ([0-9]+) (?:output |completion )?tokens`} {
		m := regexp.MustCompile(pattern).FindStringSubmatch(s)
		if len(m) > 1 {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	m := regexp.MustCompile(`maximum context length is ([0-9]+).*?\(([0-9]+) in the messages`).FindStringSubmatch(s)
	if len(m) > 2 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return a - b - 64
	}
	return 0
}

func redactError(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	if e, ok := err.(*Error); ok {
		copy := *e
		copy.Message = strings.ReplaceAll(copy.Message, secret, "[redacted]")
		return &copy
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), secret, "[redacted]"))
}
