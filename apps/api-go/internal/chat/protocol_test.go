package chat

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTextMode(t *testing.T) {
	r := ParseTextModeResponse("Listo.\n```tasky-file\n{\"type\":\"docx\",\"filename\":\"test.docx\",\"data\":{\"markdown\":\"Hi\"}}\n```")
	if r.Content != "Listo." || len(r.Files) != 1 {
		t.Fatalf("%+v", r)
	}
}
func TestBalanced(t *testing.T) {
	if v := ExtractBalancedJSON(`xx {"a":"}","b":{"c":1}} zz`); v != `{"a":"}","b":{"c":1}}` {
		t.Fatal(v)
	}
}
func TestSSE(t *testing.T) {
	w := httptest.NewRecorder()
	s := NewSSE(w)
	s.Send("delta", map[string]string{"text": "hi"})
	s.Close()
	if !strings.Contains(w.Body.String(), "event: delta\ndata: {\"text\":\"hi\"}\n\n") {
		t.Fatal(w.Body.String())
	}
}
func TestPath(t *testing.T) {
	for _, p := range []string{"../files/a", "ai/layer2/areas/b/x", "files/.hidden/a", "history/areas/a/../../b"} {
		if IsReadablePath(p, "a") {
			t.Fatal(p)
		}
	}
	if !IsReadablePath("files/generated/a.docx", "a") {
		t.Fatal("not allowed")
	}
}

// Fixtures match apps/api/tests/protocol.test.js observable content/file contract.
func TestLegacyParserFixtures(t *testing.T) {
	const xlsx = `{"type":"xlsx","filename":"a.xlsx","data":{"sheets":[{"name":"S","headers":["A"],"rows":[[1]]}]}}`
	for _, tc := range []struct {
		name, raw, content string
		files              int
		warning            string
	}{
		{"markdown", "Te dejo el archivo.\n```tasky-file\n{\"type\":\"docx\",\"filename\":\"a.docx\",\"data\":{\"markdown\":\"# Hola\"}}\n```\nSaludos", "Te dejo el archivo.\n\nSaludos", 1, ""},
		{"json file", "Acá está:\n```json\n" + xlsx + "\n```", "Acá está:", 1, ""},
		{"ordinary json", "Ejemplo:\n```json\n{\"a\":1}\n```", "Ejemplo:\n```json\n{\"a\":1}\n```", 0, ""},
		{"invalid", "Hola\n```tasky-file\n{\"type\":\"docx\",\n```", "Hola", 0, "file_block_unparseable"},
		{"truncated", "Hola\n```tasky-file\n{\"type\":\"docx\",\"data\":{\"markdown\":\"x\"", "Hola", 0, "file_block_truncated"},
		{"wrapper", `{"content":"Hecho","meta":{"complete":true},"fileGenerated":` + xlsx + `}`, "Hecho", 1, ""},
		{"loose", xlsx, "", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ParseTextModeResponse(tc.raw)
			if r.Content != tc.content || len(r.Files) != tc.files {
				t.Fatalf("%+v", r)
			}
			if tc.warning != "" && !strings.Contains(strings.Join(r.Warnings, ","), tc.warning) {
				t.Fatalf("%+v", r.Warnings)
			}
		})
	}
}

func TestDefensiveParserFixtures(t *testing.T) {
	for _, tc := range []struct {
		raw, content, warn string
		file               bool
	}{
		{"```json\n{\"content\":\"dentro de fence\",\"fileGenerated\":{\"type\":\"xlsx\",\"filename\":\"x.xlsx\",\"data\":{}}}\n```", "dentro de fence", "step2_", true},
		{"Locura preambulo\n{\"content\":\"texto real\",\"fileGenerated\":{\"type\":\"docx\",\"data\":{}}}", "texto real", "step3_", true},
		{"{\"content\":\"hola\",\"fileGenerated\":{\"type\":\"docx\",\"data\":{}}}\x01\x02", "hola", "step3_", true},
		{"```\n<|tool_call_begin|>{\"type\":\"docx\",\"filename\":\"t.docx\",\"data\":{\"markdown\":\"Hola\"}}", "", "sloss_wrapper", true},
		{"{\"content\": INVALID,\"fileGenerated\":{\"type\":\"docx\",\"data\":{\"markdown\":\"He said \\\"hola\\\"\"}},BROKEN", "", "step5_file_generated_best_effort", true},
		{"**Markdown**\n- Texto", "**Markdown**\n- Texto", "step6_", false},
	} {
		r := ParseStructuredResponse(tc.raw)
		if (r.FileGenerated != nil) != tc.file || tc.content != "" && r.Content != tc.content || !strings.Contains(strings.Join(r.ParseWarnings, ","), tc.warn) {
			t.Fatalf("%q => %+v", tc.raw, r)
		}
		if strings.Contains(tc.raw, "INVALID") && str(obj(r.FileGenerated["data"])["markdown"]) != "He said \"hola\"" {
			t.Fatalf("corrupted nested string %+v", r)
		}
	}
}
func TestNormalizeEmptyWarnings(t *testing.T) {
	for _, tc := range []struct{ typ, key, warn string }{{"docx", "sections", "empty_docx_sections_skipped"}, {"xlsx", "sheets", "empty_xlsx_sheets_skipped"}, {"pptx", "slides", "empty_pptx_slides_skipped"}} {
		out, fix := NormalizeFileGenerated(Object{"type": tc.typ, "filename": "a." + tc.typ, "data": Object{tc.key: []any{}}})
		if out != nil || !strings.Contains(strings.Join(fix, ","), tc.warn) {
			t.Fatalf("%+v, %v", out, fix)
		}
	}
}
