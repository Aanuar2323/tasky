package chat

import (
	"encoding/json"
	"regexp"
	"strings"
)

func balancedAt(s string, start int) string {
	if start < 0 || start >= len(s) || (s[start] != '{' && s[start] != '[') {
		return ""
	}
	depth := 0
	inString, esc := false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}
func removeTrailingCommas(s string) string {
	var out strings.Builder
	quoted, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quoted {
			out.WriteByte(c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '"' {
			quoted = true
		}
		if c == ',' {
			j := i + 1
			for j < len(s) && strings.ContainsRune(" \r\n\t", rune(s[j])) {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}
func argumentValue(raw any) any {
	if v, ok := raw.(Object); ok {
		return v
	}
	if v, ok := raw.([]any); ok {
		return v
	}
	s, ok := raw.(string)
	if !ok {
		return nil
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "```"), "```"))
		if strings.HasPrefix(strings.ToLower(s), "json") {
			s = strings.TrimSpace(s[4:])
		}
	}
	parse := func(s string) any {
		var v any
		if json.Unmarshal([]byte(s), &v) != nil {
			return nil
		}
		return v
	}
	valid := func(v any) bool {
		switch v.(type) {
		case Object, []any:
			return true
		}
		return false
	}
	v := parse(s)
	if inner, ok := v.(string); ok {
		v = parse(strings.TrimSpace(inner))
	}
	if valid(v) {
		return v
	}
	v = parse(removeTrailingCommas(s))
	if valid(v) {
		return v
	}
	b := balancedAt(s, strings.IndexAny(s, "{["))
	if b != "" {
		v = parse(b)
		if !valid(v) {
			v = parse(removeTrailingCommas(b))
		}
		if valid(v) {
			return v
		}
	}
	return nil
}
func ParseToolArguments(raw any) Object { return obj(argumentValue(raw)) }
func toTextCall(v any) (Call, bool) {
	o := obj(v)
	if o == nil {
		return Call{}, false
	}
	fn := obj(o["function"])
	name := str(o["name"])
	for _, v := range []string{str(fn["name"]), str(o["tool"]), str(o["tool_name"])} {
		if name == "" {
			name = v
		}
	}
	if name != "generate_file" && name != "edit_file" && name != "read_file" {
		return Call{}, false
	}
	var raw any
	for _, v := range []any{o["arguments"], o["parameters"], o["args"], o["input"], fn["arguments"], fn["parameters"]} {
		if v != nil {
			raw = v
			break
		}
	}
	if raw == nil {
		raw = Object{}
	}
	args := str(raw)
	if parsed := argumentValue(raw); parsed != nil {
		b, _ := json.Marshal(parsed)
		args = string(b)
	} else if args == "" {
		b, _ := json.Marshal(raw)
		args = string(b)
	}
	return Call{ID: "call_txt_" + makeID(), Name: name, Arguments: args}, true
}

var hermesPattern = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*(?:</tool_call>|$)`)
var functionPattern = regexp.MustCompile(`(?s)<function=([A-Za-z0-9_.-]+)>(.*?)(?:</function>|$)`)
var mistralPattern = regexp.MustCompile(`([A-Za-z0-9_.-]+)\[ARGS\]`)
var candidatePattern = regexp.MustCompile(`\[\s*\{\s*"(?:name|type|function|tool)"|\{\s*"(?:name|type|function|tool)"`)
var emptyFence = regexp.MustCompile("(?is)```(?:json)?\\s*```")

func ExtractTextToolCalls(text string) ([]Call, string) {
	calls := []Call{}
	rest := text
	add := func(v any) {
		if a, ok := v.([]any); ok {
			for _, item := range a {
				if c, ok := toTextCall(item); ok {
					calls = append(calls, c)
				}
			}
		} else if c, ok := toTextCall(v); ok {
			calls = append(calls, c)
		}
	}
	rest = hermesPattern.ReplaceAllStringFunc(rest, func(s string) string { m := hermesPattern.FindStringSubmatch(s); add(argumentValue(m[1])); return "" })
	// DeepSeek marker spellings are normalized only in markup, not in arguments.
	for _, kind := range []string{"call_begin", "call_end", "calls_begin", "calls_end", "sep"} {
		ascii := "<|tool_" + kind + "|>"
		full := "<｜tool▁" + strings.ReplaceAll(kind, "_", "▁") + "｜>"
		rest = strings.ReplaceAll(rest, full, ascii)
	}
	const begin = "<|tool_call_begin|>"
	const end = "<|tool_call_end|>"
	const sep = "<|tool_sep|>"
	for {
		i := strings.Index(rest, begin)
		if i < 0 {
			break
		}
		suffix := rest[i+len(begin):]
		j := strings.Index(suffix, end)
		if j < 0 {
			j = len(suffix)
		}
		body := suffix[:j]
		if k := strings.Index(body, sep); k >= 0 {
			head, tail := strings.TrimSpace(body[:k]), strings.TrimSpace(body[k+len(sep):])
			name := head
			if head == "" || head == "function" {
				name, tail, _ = strings.Cut(tail, "\n")
				name = strings.TrimSpace(name)
			}
			if tail == "" {
				tail = "{}"
			}
			add(Object{"name": name, "arguments": tail})
		} else {
			add(argumentValue(body))
		}
		n := i + len(begin) + j
		if j < len(suffix) {
			n += len(end)
		}
		rest = rest[:i] + rest[n:]
	}
	rest = strings.ReplaceAll(strings.ReplaceAll(rest, "<|tool_calls_begin|>", ""), "<|tool_calls_end|>", "")
	if i := strings.Index(rest, "[TOOL_CALLS]"); i >= 0 {
		body := strings.TrimSpace(rest[i+len("[TOOL_CALLS]"):])
		if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
			add(argumentValue(body))
		} else {
			for _, loc := range mistralPattern.FindAllStringSubmatchIndex(body, -1) {
				name := body[loc[2]:loc[3]]
				start := strings.IndexByte(body[loc[1]:], '{')
				arg := "{}"
				if start >= 0 {
					if b := balancedAt(body, loc[1]+start); b != "" {
						arg = b
					}
				}
				add(Object{"name": name, "arguments": arg})
			}
		}
		rest = rest[:i]
	}
	if i := strings.Index(rest, "<|python_tag|>"); i >= 0 {
		body := rest[i+len("<|python_tag|>"):]
		for {
			j := strings.IndexByte(body, '{')
			if j < 0 {
				break
			}
			b := balancedAt(body, j)
			if b == "" {
				break
			}
			add(argumentValue(b))
			body = body[j+len(b):]
		}
		rest = rest[:i]
	}
	rest = functionPattern.ReplaceAllStringFunc(rest, func(s string) string {
		m := functionPattern.FindStringSubmatch(s)
		arg := strings.TrimSpace(m[2])
		if arg == "" {
			arg = "{}"
		}
		add(Object{"name": m[1], "arguments": arg})
		return ""
	})
	// Scan balanced candidates and remove only recognized calls. Unknown JSON is left alone.
	for offset := 0; offset < len(rest); {
		loc := candidatePattern.FindStringIndex(rest[offset:])
		if loc == nil {
			break
		}
		start := offset + loc[0]
		b := balancedAt(rest, start)
		if b == "" {
			offset = start + 1
			continue
		}
		var v any
		before := len(calls)
		if json.Unmarshal([]byte(b), &v) == nil {
			add(v)
		}
		if len(calls) > before {
			rest = rest[:start] + rest[start+len(b):]
			offset = start
		} else {
			offset = start + len(b)
		}
	}
	if len(calls) == 0 {
		return calls, text
	}
	return calls, strings.TrimSpace(emptyFence.ReplaceAllString(rest, ""))
}
