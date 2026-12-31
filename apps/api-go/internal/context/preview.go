package context

import (
	"path/filepath"
	"strings"
	"unicode/utf16"
)

type Preview struct {
	Kind      string  `json:"kind"`
	Text      string  `json:"text,omitempty"`
	Markdown  string  `json:"markdown,omitempty"`
	Truncated *bool   `json:"truncated,omitempty"`
	Sheets    []Sheet `json:"sheets,omitempty"`
	Slides    []Slide `json:"slides,omitempty"`
}

func textPreview(s, kind string) Preview {
	u := utf16.Encode([]rune(s))
	truncated := len(u) > 200000
	if truncated {
		s = string(utf16.Decode(u[:200000]))
	}
	p := Preview{Kind: kind, Truncated: &truncated}
	if kind == "markdown" {
		p.Markdown = s
	} else {
		p.Text = s
	}
	return p
}
func BuildPreviewFromBuffer(data []byte, name string) Preview {
	kind := KindOf(name)
	switch kind {
	case "image":
		return Preview{Kind: "image"}
	case "binary":
		return Preview{Kind: "none"}
	case "docx", "pptx", "xlsx":
		z, e := openOffice(data)
		if e != nil {
			return Preview{Kind: "none"}
		}
		switch kind {
		case "docx":
			md, e := docxMarkdown(z)
			if e != nil {
				return Preview{Kind: "none"}
			}
			return textPreview(md, "markdown")
		case "pptx":
			slides, e := pptxSlides(z)
			if e != nil {
				return Preview{Kind: "none"}
			}
			return Preview{Kind: "slides", Slides: slides}
		case "xlsx":
			sheets, e := xlsxSheets(z, 200, 30, true)
			if e != nil {
				return Preview{Kind: "none"}
			}
			if len(sheets) > 8 {
				sheets = sheets[:8]
			}
			for i := range sheets {
				w := 0
				for _, r := range sheets[i].Rows {
					w = max(w, len(r))
				}
				for j, r := range sheets[i].Rows {
					for len(r) < w {
						r = append(r, "")
					}
					sheets[i].Rows[j] = r
				}
			}
			return Preview{Kind: "sheets", Sheets: sheets}
		}
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".md" || ext == ".markdown" {
		return textPreview(ExtractTextFromBuffer(data, name), "markdown")
	}
	return textPreview(ExtractTextFromBuffer(data, name), "text")
}
