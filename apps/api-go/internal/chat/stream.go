package chat

import "strings"

type marker struct{ start, end, name string }

var markers = []marker{
	{"```tasky-file", "\n```", "tasky-file"}, {"```taskyfile", "\n```", "tasky-file"}, {"```tasky", "\n```", "tasky-file"}, {"```file", "\n```", "tasky-file"}, {"```archivo", "\n```", "tasky-file"}, {"```json", "\n```", "tasky-file"},
	{"<tool_call>", "</tool_call>", "tool_call"}, {"<｜tool▁calls▁begin｜>", "<｜tool▁calls▁end｜>", "tool_call"}, {"<｜tool▁call▁begin｜>", "<｜tool▁call▁end｜>", "tool_call"}, {"<|tool_calls_begin|>", "<|tool_calls_end|>", "tool_call"}, {"<|tool_call_begin|>", "<|tool_call_end|>", "tool_call"}, {"[TOOL_CALLS]", "", "tool_call"}, {"<|python_tag|>", "", "tool_call"}, {"<function=", "</function>", "tool_call"},
}

type markerFilter struct {
	buf           string
	active        *marker
	decided, hold bool
	onHidden      func(string)
}

func tail(s, p string) int {
	for n := min(len(s), len(p)-1); n > 0; n-- {
		if strings.HasSuffix(s, p[:n]) {
			return n
		}
	}
	return 0
}
func (f *markerFilter) push(s string) string {
	f.buf += s
	if !f.decided {
		trim := strings.TrimSpace(f.buf)
		if trim == "" {
			return ""
		}
		f.decided = true
		f.hold = trim[0] == '{'
	}
	if f.hold {
		return ""
	}
	return f.run(false)
}
func (f *markerFilter) flush() string {
	if f.hold {
		f.buf = ""
		return ""
	}
	return f.run(true)
}
func (f *markerFilter) run(final bool) string {
	var out strings.Builder
	for f.buf != "" {
		if f.active != nil {
			m := f.active
			if m.end == "" {
				f.buf = ""
				break
			}
			idx := strings.Index(f.buf, m.end)
			if idx < 0 {
				if final {
					f.buf = ""
				} else {
					f.buf = f.buf[len(f.buf)-tail(f.buf, m.end):]
				}
				break
			}
			f.buf = f.buf[idx+len(m.end):]
			f.active = nil
			continue
		}
		idx := -1
		var match *marker
		for i := range markers {
			m := &markers[i]
			n := strings.Index(f.buf, m.start)
			if n >= 0 && (idx < 0 || n < idx) {
				idx = n
				match = m
			}
		}
		// Hide unmarked JSON tool calls. Ordinary balanced JSON is replayed.
		if j := strings.IndexAny(f.buf, "{["); j >= 0 && (idx < 0 || j < idx) {
			suffix := f.buf[j:]
			if !final {
				for _, m := range markers {
					if len(suffix) < len(m.start) && strings.HasPrefix(m.start, suffix) {
						out.WriteString(f.buf[:j])
						f.buf = suffix
						return out.String()
					}
				}
			}
			isArray := suffix[0] == '['
			if isArray {
				after := strings.TrimSpace(suffix[1:])
				if after != "" && after[0] != '{' {
					out.WriteString(f.buf[:j+1])
					f.buf = f.buf[j+1:]
					continue
				}
				if after == "" && final {
					out.WriteString(f.buf)
					f.buf = ""
					break
				}
			}
			out.WriteString(f.buf[:j])
			f.buf = suffix
			b := balancedAt(f.buf, 0)
			if b == "" {
				if final {
					if !candidatePattern.MatchString(f.buf) {
						out.WriteString(f.buf)
					}
					f.buf = ""
				}
				break
			}
			recovered, _ := ExtractTextToolCalls(b)
			if len(recovered) == 0 && !looksFile(loose(b)) {
				out.WriteString(b)
			} else if f.onHidden != nil {
				f.onHidden("tool_call")
			}
			f.buf = f.buf[len(b):]
			continue
		}
		// A longer alias can be split at this point: hold the shorter prefix until disambiguated.
		if !final && idx >= 0 {
			suffix := f.buf[idx:]
			for _, m := range markers {
				if len(suffix) < len(m.start) && strings.HasPrefix(m.start, suffix) {
					out.WriteString(f.buf[:idx])
					f.buf = suffix
					return out.String()
				}
			}
		}
		if idx >= 0 {
			out.WriteString(f.buf[:idx])
			f.buf = f.buf[idx+len(match.start):]
			f.active = match
			if f.onHidden != nil {
				f.onHidden(match.name)
			}
			continue
		}
		keep := 0
		for _, m := range markers {
			keep = max(keep, tail(f.buf, m.start))
		}
		out.WriteString(f.buf[:len(f.buf)-keep])
		if final {
			f.buf = ""
		} else {
			f.buf = f.buf[len(f.buf)-keep:]
		}
		break
	}
	return out.String()
}
