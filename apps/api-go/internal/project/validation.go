package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"net/http"
	"strings"
	"unicode/utf16"
)

type validator struct{ issues []string }

func (v *validator) issue(field, msg string) { v.issues = append(v.issues, field+": "+msg) }
func valueType(x any, exists bool) string {
	if !exists {
		return "undefined"
	}
	switch x.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64, json.Number:
		return "number"
	case []any:
		return "array"
	default:
		return "object"
	}
}
func (v *validator) str(obj map[string]any, key, prefix string, optional bool, min, max int, id bool) {
	x, exists := obj[key]
	if !exists && optional {
		return
	}
	field := prefix + key
	s, ok := x.(string)
	if !ok {
		v.issue(field, "Invalid input: expected string, received "+valueType(x, exists))
		return
	}
	n := len(utf16.Encode([]rune(s)))
	if min > 0 && n < min {
		v.issue(field, fmt.Sprintf("Too small: expected string to have >=%d characters", min))
	}
	if max > 0 && n > max {
		v.issue(field, fmt.Sprintf("Too big: expected string to have <=%d characters", max))
	}
	if id && !storage.ValidID(s) {
		v.issue(field, "id inválido")
	}
}
func (v *validator) bool(obj map[string]any, key, prefix string) {
	if x, ok := obj[key]; ok {
		if _, ok := x.(bool); !ok {
			v.issue(prefix+key, "Invalid input: expected boolean, received "+valueType(x, true))
		}
	}
}
func (v *validator) arr(obj map[string]any, key, prefix string) []any {
	x, exists := obj[key]
	a, ok := x.([]any)
	if !ok {
		v.issue(prefix+key, "Invalid input: expected array, received "+valueType(x, exists))
		return nil
	}
	return a
}
func (v *validator) object(x any, field string) map[string]any {
	o, ok := x.(map[string]any)
	if !ok {
		v.issue(field, "Invalid input: expected object, received "+valueType(x, true))
		return nil
	}
	return o
}
func validate(w http.ResponseWriter, r *http.Request, op string) bool {
	if r.Method == "GET" || op == "upload" {
		return true
	}
	raw, e := io.ReadAll(io.LimitReader(r.Body, 10<<20+1))
	if e != nil {
		errOut(w, 400, "JSON inválido")
		return false
	}
	if len(raw) > 10<<20 {
		errOut(w, 413, "Archivo demasiado grande")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var x any
	if len(bytes.TrimSpace(raw)) > 0 {
		if json.Unmarshal(raw, &x) != nil {
			errOut(w, 400, "JSON inválido")
			return false
		}
	}
	if x == nil {
		x = map[string]any{}
	}
	v := &validator{issues: []string{}}
	o := v.object(x, "")
	if o == nil {
		jsonOut(w, 400, map[string]any{"error": "Datos inválidos", "issues": v.issues})
		return false
	}
	str := func(k string, opt bool, min, max int) { v.str(o, k, "", opt, min, max, false) }
	id := func(k string, opt bool) { v.str(o, k, "", opt, 0, 0, true) }
	switch op {
	case "projects":
		str("name", true, 1, 80)
	case "areas":
		for i, x := range v.arr(o, "areas", "") {
			pref := fmt.Sprintf("areas.%d.", i)
			a := v.object(x, strings.TrimSuffix(pref, "."))
			if a == nil {
				continue
			}
			v.str(a, "id", pref, false, 0, 0, true)
			v.str(a, "name", pref, false, 1, 120, false)
			v.bool(a, "pinned", pref)
			for j, x := range v.arr(a, "chats", pref) {
				p := fmt.Sprintf("%schats.%d.", pref, j)
				ch := v.object(x, strings.TrimSuffix(p, "."))
				if ch == nil {
					continue
				}
				v.str(ch, "id", p, false, 0, 0, true)
				v.str(ch, "name", p, false, 1, 120, false)
				v.bool(ch, "pinned", p)
			}
			v.str(a, "activeChatId", pref, false, 1, 0, false)
		}
		str("activeAreaId", false, 1, 0)
	case "file":
		str("path", false, 1, 0)
		if r.Method == "POST" {
			str("content", false, 0, 0)
		}
	case "area":
		id("areaId", false)
	case "chat":
		id("areaId", false)
		id("chatId", false)
	case "rules":
		str("markdown", false, 0, 200000)
		id("areaId", true)
	case "generate":
		switch o["type"] {
		case "xlsx", "docx", "pptx":
		default:
			v.issue("type", `Invalid option: expected one of "xlsx"|"docx"|"pptx"`)
		}
		str("filename", true, 1, 120)
		id("areaId", false)
		id("chatId", false)
		str("editPath", true, 0, 0)
	case "add-to-history":
		str("filePath", false, 1, 0)
		id("areaId", false)
		str("filename", true, 1, 120)
		str("summary", true, 0, 500)
	case "tasks":
		str("title", false, 1, 120)
		str("body", true, 0, 0)
	case "complete":
		str("taskPath", false, 1, 0)
		str("note", true, 0, 0)
	}
	if len(v.issues) > 0 {
		jsonOut(w, 400, map[string]any{"error": "Datos inválidos", "issues": v.issues})
		return false
	}
	return true
}
