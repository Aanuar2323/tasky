package chat

import (
	"strings"
	"testing"
)

func TestTextToolCallsLegacy(t *testing.T) {
	for _, tc := range []struct{ raw, path string }{
		{`Ok. <tool_call>{"name":"read_file","arguments":{"path":"a.md"}}</tool_call>`, "a.md"},
		{`<tool_call>{"name":"read_file","arguments":"{\"path\":\"a.md\"}"}</tool_call>`, "a.md"},
		{`[TOOL_CALLS] [{"name":"read_file","arguments":{"path":"x.md"}}]`, "x.md"},
		{`[TOOL_CALLS]read_file[ARGS]{"path":"y.md"}`, "y.md"},
		{"Leo.<｜tool▁calls▁begin｜><｜tool▁call▁begin｜>function<｜tool▁sep｜>read_file\n```json\n{\"path\":\"a.md\"}\n```<｜tool▁call▁end｜><｜tool▁calls▁end｜>", "a.md"},
		{`<|tool_calls_begin|><|tool_call_begin|>read_file<|tool_sep|>{"path":"b.md"}<|tool_call_end|><|tool_calls_end|>`, "b.md"},
		{`<|python_tag|>{"name":"read_file","parameters":{"path":"c.md"}}`, "c.md"},
		{`<function=read_file>{"path":"d.md"}</function>`, "d.md"},
		{`{"name":"read_file","parameters":{"path":"x"}}`, "x"},
		{`{"type":"function","function":{"name":"read_file","arguments":"{\"path\":\"z\"}"}}`, "z"},
	} {
		calls, text := ExtractTextToolCalls(tc.raw)
		if len(calls) != 1 || calls[0].Name != "read_file" || str(ParseToolArguments(calls[0].Arguments)["path"]) != tc.path || strings.Contains(text, "read_file") {
			t.Fatalf("%q => %+v %q", tc.raw, calls, text)
		}
	}
	for _, text := range []string{`{"name":"otro","parameters":{}}`, `Usá la función {"a":1} en tu código.`} {
		calls, got := ExtractTextToolCalls(text)
		if len(calls) != 0 || got != text {
			t.Fatalf("%q", got)
		}
	}
}
func TestToolArgumentsLegacy(t *testing.T) {
	for _, raw := range []string{`{"a":1}`, "```json\n{\"a\":1}\n```", `"{\"a\":1}"`, `{"a":1,}`, `texto {"a":1} más`} {
		if v := ParseToolArguments(raw); v == nil || v["a"] != float64(1) {
			t.Fatalf("%q: %+v", raw, v)
		}
	}
	if ParseToolArguments(`{"a":`) != nil {
		t.Fatal("accepted truncated")
	}
}
