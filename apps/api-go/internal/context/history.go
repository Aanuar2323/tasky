package context

import (
	"fmt"
	"strings"
)

type EntryFile struct{ Name, Filename, URL, Path, Type string }
type Attachment struct{ Name string }
type Entry struct {
	Role, Content string
	ID, TS        any
	Files         []EntryFile
	File          *EntryFile
	Attachments   []Attachment
}

func EntryFiles(e Entry) []EntryFile {
	files := e.Files
	if len(files) == 0 && e.File != nil {
		files = []EntryFile{*e.File}
	}
	out := []EntryFile{}
	for _, f := range files {
		if f.Name == "" {
			f.Name = f.Filename
		}
		if f.URL == "" {
			f.URL = f.Path
		}
		if f.Name != "" && f.URL != "" {
			out = append(out, f)
		}
	}
	return out
}
func EntriesToMessages(entries []Entry) []Message {
	out := []Message{}
	for _, e := range entries {
		if e.Role == "user" {
			content := e.Content
			names := []string{}
			for _, a := range e.Attachments {
				if a.Name != "" {
					names = append(names, a.Name)
				}
			}
			if len(names) > 0 {
				content += "\n\n[Adjuntos: " + strings.Join(names, ", ") + "]"
			}
			if strings.TrimSpace(content) != "" {
				out = append(out, Message{Role: "user", Content: content, ID: e.ID, TS: e.TS})
			}
			continue
		}
		notes := []string{}
		for _, f := range EntryFiles(e) {
			notes = append(notes, fmt.Sprintf("[Archivo generado: %s (%s) — %s]", f.Name, f.Type, f.URL))
		}
		if e.Role == "assistant" {
			parts := []string{}
			if s := strings.TrimSpace(e.Content); s != "" {
				parts = append(parts, s)
			}
			parts = append(parts, notes...)
			if len(parts) > 0 {
				out = append(out, Message{Role: "assistant", Content: strings.Join(parts, "\n\n"), ID: e.ID, TS: e.TS})
			}
		} else if e.Role == "system" && len(notes) > 0 {
			out = append(out, Message{Role: "assistant", Content: strings.Join(notes, "\n"), ID: e.ID, TS: e.TS})
		}
	}
	return out
}
