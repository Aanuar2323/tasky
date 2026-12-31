package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"path"
	"regexp"
	"strings"
)

type Object = map[string]any
type Structured struct {
	Content             string
	Meta, FileGenerated Object
	ParseError          string
	ParseWarnings       []string
}
type TextResult struct {
	Content  string
	Files    []Object
	Warnings []string
}

func obj(v any) Object        { m, _ := v.(map[string]any); return m }
func str(v any) string        { s, _ := v.(string); return s }
func validType(t string) bool { return t == "docx" || t == "xlsx" || t == "pptx" }
func ExtractBalancedJSON(s string) string {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return ""
	}
	depth := 0
	quoted, escaped := false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}
func parse(s string) (Object, bool) {
	var o Object
	err := json.Unmarshal([]byte(strings.TrimSpace(s)), &o)
	return o, err == nil && o != nil
}
func loose(s string) Object {
	if o, ok := parse(s); ok {
		return o
	}
	o, _ := parse(ExtractBalancedJSON(s))
	return o
}

var fence = regexp.MustCompile("(?is)```([\\w-]*)[^\\n]*\\n(.*?)\\n?```")
var jsonFence = regexp.MustCompile("(?is)```(?:json)?\\s*(.*?)```")
var strange = regexp.MustCompile(`<\][a-zA-Z0-9_-]*\[>|[\x00-\x08\x0b\x0c\x0e-\x1f]`)
var extraEsc = regexp.MustCompile(`\\+"`)
var fileGeneratedMarker = regexp.MustCompile(`"fileGenerated"\s*:\s*\{`)

func ParseStructuredResponse(raw string) Structured {
	r := Structured{ParseWarnings: []string{}}
	if strings.TrimSpace(raw) == "" {
		r.ParseError = "empty_response"
		return r
	}
	build := func(o Object, label string) Structured {
		if _, a := o["content"]; !a && !containsKey(o, "meta") && !containsKey(o, "fileGenerated") && validType(str(o["type"])) && (o["data"] != nil || o["filename"] != nil || o["editPath"] != nil) {
			if label != "" {
				r.ParseWarnings = append(r.ParseWarnings, label+"_sloss_wrapper")
			}
			r.FileGenerated = o
			return r
		}
		if label != "" {
			r.ParseWarnings = append(r.ParseWarnings, label)
		}
		r.Content = str(o["content"])
		r.Meta = obj(o["meta"])
		r.FileGenerated = obj(o["fileGenerated"])
		return r
	}
	if o, ok := parse(raw); ok {
		return build(o, "")
	}
	r.ParseWarnings = append(r.ParseWarnings, "step1_json_parse")
	if f := jsonFence.FindStringSubmatch(raw); len(f) > 1 {
		if o, ok := parse(f[1]); ok {
			return build(o, "step2_fenced_json_recovered")
		}
		r.ParseWarnings = append(r.ParseWarnings, "step2_fenced_parse")
	}
	if balanced := ExtractBalancedJSON(raw); balanced != "" {
		if o, ok := parse(balanced); ok {
			return build(o, "step3_balanced_json_recovered")
		}
		r.ParseWarnings = append(r.ParseWarnings, "step3_balanced_parse")
	}
	cleaned := strings.TrimSpace(extraEsc.ReplaceAllString(strange.ReplaceAllString(raw, ""), "\""))
	if cleaned != raw {
		if o := loose(cleaned); o != nil {
			return build(o, "step4_sanitized_recovered")
		}
		r.ParseWarnings = append(r.ParseWarnings, "step4_sanitized_parse")
	}
	// A corrupt outer wrapper must never cause reconstruction of missing file data.
	// Recover only a complete, independently parseable file object.
	for _, candidate := range []string{raw, cleaned} {
		for _, loc := range fileGeneratedMarker.FindAllStringIndex(candidate, -1) {
			if o, ok := parse(balancedAt(candidate, loc[1]-1)); ok {
				r.FileGenerated = o
				r.Content = raw
				r.ParseError = "partial_recovery"
				r.ParseWarnings = append(r.ParseWarnings, "step5_file_generated_best_effort")
				if text, meta, ok := legacyMeta(raw); ok {
					r.Content = text
					r.Meta = meta
				}
				return r
			}
		}
	}
	if i := strings.Index(cleaned, "<|tool_call_begin|>"); i >= 0 {
		body := cleaned[i+len("<|tool_call_begin|>"):]
		if i := strings.Index(body, "<|tool_call_end|>"); i >= 0 {
			body = body[:i]
		}
		if o := loose(body); o != nil && validType(str(o["type"])) {
			r.FileGenerated = o
			r.ParseError = "partial_recovery"
			r.ParseWarnings = append(r.ParseWarnings, "step5b_tool_call_recovered")
			return r
		}
	}
	if o := loose(cleaned); o != nil && validType(str(o["type"])) && (o["data"] != nil || o["filename"] != nil || o["editPath"] != nil) {
		r.FileGenerated = o
		r.ParseError = "partial_recovery"
		r.ParseWarnings = append(r.ParseWarnings, "step5c_sloss_wrapper_recovered")
		return r
	}
	r.Content = raw
	r.ParseError = "legacy_fallback"
	r.ParseWarnings = append(r.ParseWarnings, "step6_legacy_fallback")
	if i := strings.LastIndex(raw, "TASK_APP_META:"); i >= 0 {
		if o, ok := parse(raw[i+len("TASK_APP_META:"):]); ok {
			r.Meta = o
			r.Content = strings.TrimSpace(raw[:i])
		}
	}
	return r
}
func containsKey(o Object, k string) bool { _, ok := o[k]; return ok }
func legacyMeta(raw string) (string, Object, bool) {
	if i := strings.LastIndex(raw, "TASK_APP_META:"); i >= 0 {
		if o, ok := parse(raw[i+len("TASK_APP_META:"):]); ok {
			return strings.TrimSpace(raw[:i]), o, true
		}
	}
	return raw, nil, false
}
func looksFile(o Object) bool {
	if o == nil {
		return false
	}
	if !validType(str(o["type"])) && !validType(strings.TrimPrefix(strings.ToLower(path.Ext(str(o["filename"]))), ".")) {
		return false
	}
	for _, k := range []string{"data", "sections", "sheets", "slides", "markdown"} {
		if _, ok := o[k]; ok {
			return true
		}
	}
	return false
}

var openFence = regexp.MustCompile("(?i)```(?:tasky-file|taskyfile|tasky)\\b")
var extraNewlines = regexp.MustCompile(`\n{3,}`)
var trailing = regexp.MustCompile(`[ \t]+\n`)

func ExtractFileBlocks(text string) TextResult {
	r := TextResult{Content: text, Files: []Object{}, Warnings: []string{}}
	changed := false
	r.Content = fence.ReplaceAllStringFunc(text, func(s string) string {
		m := fence.FindStringSubmatch(s)
		l := strings.ToLower(m[1])
		o := loose(m[2])
		switch l {
		case "tasky-file", "taskyfile", "tasky", "file", "archivo":
			changed = true
			if o != nil {
				r.Files = append(r.Files, o)
			} else {
				r.Warnings = append(r.Warnings, "file_block_unparseable")
			}
			return ""
		case "json", "":
			if looksFile(o) {
				changed = true
				r.Files = append(r.Files, o)
				return ""
			}
		}
		return s
	})
	if loc := openFence.FindStringIndex(r.Content); loc != nil {
		changed = true
		tail := r.Content[loc[0]:]
		if i := strings.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		}
		if o := loose(tail); o != nil {
			r.Files = append(r.Files, o)
		} else {
			r.Warnings = append(r.Warnings, "file_block_truncated")
		}
		r.Content = r.Content[:loc[0]]
	}
	if changed {
		r.Content = strings.TrimSpace(extraNewlines.ReplaceAllString(trailing.ReplaceAllString(r.Content, "\n"), "\n\n"))
	}
	return r
}
func ParseTextModeResponse(raw string) TextResult {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "{") || strings.HasPrefix(strings.ToLower(s), "```json") || strings.Contains(s, "<|tool_call_begin|>") {
		p := ParseStructuredResponse(s)
		if p.ParseError == "" || p.FileGenerated != nil {
			r := ExtractFileBlocks(p.Content)
			if p.FileGenerated != nil {
				r.Files = append([]Object{p.FileGenerated}, r.Files...)
			}
			r.Warnings = append(p.ParseWarnings, r.Warnings...)
			return r
		}
	}
	return ExtractFileBlocks(raw)
}
func NormalizeFileGenerated(in Object) (Object, []string) {
	if in == nil {
		return nil, nil
	}
	out := Object{}
	for k, v := range in {
		out[k] = v
	}
	fixes := []string{}
	t := str(out["type"])
	if !validType(t) {
		p := str(out["filename"])
		if p == "" {
			p = str(out["editPath"])
		}
		t = strings.TrimPrefix(strings.ToLower(path.Ext(p)), ".")
		if validType(t) {
			out["type"] = t
			fixes = append(fixes, "type_inferred_from_extension:"+t)
		}
	}
	if !validType(t) {
		return nil, append(fixes, "invalid_type")
	}
	d := obj(out["data"])
	if s := str(out["data"]); s != "" {
		if parsed, ok := parse(s); ok {
			d = parsed
			fixes = append(fixes, "data_string_parsed_to_object")
		}
	}
	edit := str(out["editPath"]) != "" && out["editChanges"] != nil
	if !edit && d == nil {
		d = Object{}
		hasRootContent := false
		for _, k := range []string{"sections", "markdown", "sheets", "slides"} {
			hasRootContent = hasRootContent || containsKey(out, k)
		}
		if hasRootContent {
			meta := map[string]bool{"type": true, "filename": true, "summary": true, "editPath": true, "editChanges": true, "data": true, "path": true, "changes": true}
			for k, v := range out {
				if !meta[k] {
					d[k] = v
					delete(out, k)
				}
			}
		}
		if len(d) > 0 {
			fixes = append(fixes, "data_hoisted_from_top_level")
		} else {
			for _, k := range []string{"schema", "document", "payload", "body", "content"} {
				if v := obj(out[k]); v != nil {
					d = v
					delete(out, k)
					fixes = append(fixes, "data_from_"+k)
					break
				}
				if k == "content" && t == "docx" && str(out[k]) != "" {
					d = Object{"markdown": out[k]}
					delete(out, k)
					break
				}
			}
		}
	}
	if nested := obj(d["data"]); nested != nil && !containsKey(d, "sections") && !containsKey(d, "markdown") && !containsKey(d, "sheets") && !containsKey(d, "slides") {
		copyData := Object{}
		for k, v := range d {
			copyData[k] = v
		}
		d = copyData
		for k, v := range nested {
			d[k] = v
		}
		delete(d, "data")
		fixes = append(fixes, "data_unwrapped")
	}
	out["data"] = d
	name := str(out["filename"])
	if name == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		name = t + "-" + hex.EncodeToString(b) + "." + t
		fixes = append(fixes, "filename_generated")
	}
	if !strings.HasSuffix(strings.ToLower(name), "."+t) {
		name += "." + t
		fixes = append(fixes, "filename_extension_appended")
	}
	safe := docengine.SanitizeFilename(name, t)
	if safe != name {
		fixes = append(fixes, "filename_sanitized")
	}
	out["filename"] = safe
	if edit {
		if len(obj(out["editChanges"])) == 0 {
			return nil, append(fixes, "empty_edit_changes_skipped")
		}
		return out, fixes
	}
	keys := map[string][]string{"docx": {"sections", "markdown", "content", "body", "blocks"}, "xlsx": {"sheets", "rows", "headers", "worksheets"}, "pptx": {"slides", "pages", "content"}}
	for _, k := range keys[t] {
		switch v := d[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return out, fixes
			}
		case []any:
			if len(v) > 0 {
				return out, fixes
			}
		case Object:
			if len(v) > 0 {
				return out, fixes
			}
		}
	}
	if len(d) == 0 {
		return nil, append(fixes, "empty_data_skipped")
	}
	field := map[string]string{"docx": "sections", "xlsx": "sheets", "pptx": "slides"}[t]
	return nil, append(fixes, "empty_"+t+"_"+field+"_skipped")
}
func IsReadablePath(rel, area string) bool {
	if rel == "" || strings.ContainsRune(rel, 0) || strings.Contains(rel, "\\") || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return false
		}
	}
	p := path.Clean(rel)
	base := path.Base(p)
	if base == "rules(ajkwygebfickuvaulwakfjbscfa).md" || base == "summary(ajkwygebfickuvaulwakfjbscfa).md" {
		return false
	}
	return strings.HasPrefix(p, "ai/layer2/areas/"+area+"/") || strings.HasPrefix(p, "files/") || strings.HasPrefix(p, "history/areas/"+area+"/")
}
