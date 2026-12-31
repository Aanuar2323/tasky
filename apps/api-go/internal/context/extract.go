package context

import (
	"path/filepath"
	"strings"
)

var textExt = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields("md markdown txt json jsonl csv tsv xml yaml yml html htm css js mjs ts jsx tsx py java go rs c cpp h hpp cs php rb kt swift sh bash sql ini toml env log rtf") {
		m[s] = true
	}
	return m
}()

func KindOf(name string) string {
	e := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	switch e {
	case "pdf":
		return "pdf"
	case "docx":
		return "docx"
	case "pptx", "ppt":
		return "pptx"
	case "xlsx", "xls", "xlsm":
		return "xlsx"
	case "png", "jpg", "jpeg", "gif", "webp", "bmp", "svg":
		return "image"
	}
	if textExt[e] {
		return "text"
	}
	return "binary"
}

// ExtractTextFromBuffer extracts bounded text and returns an empty string for invalid formats.
func ExtractTextFromBuffer(data []byte, name string) string {
	kind := KindOf(name)
	if kind == "pdf" {
		text, _, _ := ExtractPDF(data)
		return text
	}
	if kind == "docx" || kind == "pptx" {
		text, _ := officeText(data, kind)
		return text
	}
	if kind == "xlsx" {
		text, _ := xlsxText(data)
		return text
	}
	if kind != "text" {
		return ""
	}
	if len(data) > 4*1024*1024 {
		data = data[:4*1024*1024]
	}
	return strings.TrimPrefix(strings.ToValidUTF8(string(data), "\uFFFD"), "\uFEFF")
}
