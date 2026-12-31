package context

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type officeZip map[string]*zip.File

func openOffice(data []byte) (officeZip, error) {
	zr, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, e
	}
	if len(zr.File) > 10000 {
		return nil, fmt.Errorf("too many zip entries")
	}
	z := officeZip{}
	var total uint64
	for _, f := range zr.File {
		n := f.Name
		if strings.Contains(n, "\\") || path.IsAbs(n) || strings.HasPrefix(path.Clean(n), "../") || path.Clean(n) == ".." {
			return nil, fmt.Errorf("unsafe zip path")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if _, ok := z[n]; ok {
			return nil, fmt.Errorf("duplicate zip entry")
		}
		if f.UncompressedSize64 > 64<<20 || total > 256<<20-f.UncompressedSize64 {
			return nil, fmt.Errorf("zip size limit")
		}
		total += f.UncompressedSize64
		z[n] = f
	}
	return z, nil
}
func (z officeZip) read(n string) ([]byte, error) {
	f := z[n]
	if f == nil {
		return nil, fmt.Errorf("missing %s", n)
	}
	r, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, 64<<20+1))
	if len(b) > 64<<20 {
		return nil, fmt.Errorf("entry too large")
	}
	return b, e
}

type docParagraph struct{ Text, Style string }

func docxParagraphs(z officeZip) ([]docParagraph, error) {
	b, e := z.read("word/document.xml")
	if e != nil {
		return nil, e
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	out := []docParagraph{}
	var p *docParagraph
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				p = &docParagraph{}
			case "pStyle":
				if p != nil {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							p.Style = a.Value
						}
					}
				}
			case "t":
				if p != nil {
					var v string
					if e = d.DecodeElement(&v, &t); e != nil {
						return nil, e
					}
					p.Text += v
				}
			case "tab":
				if p != nil {
					p.Text += "\t"
				}
			case "br", "cr":
				if p != nil {
					p.Text += "\n"
				}
			}
		case xml.EndElement:
			if t.Name.Local == "p" && p != nil {
				out = append(out, *p)
				p = nil
			}
		}
	}
	return out, nil
}

type Slide struct {
	Index int      `json:"index"`
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

var slideName = regexp.MustCompile(`^ppt/slides/slide([0-9]+)\.xml$`)

func pptxSlides(z officeZip) ([]Slide, error) {
	out := []Slide{}
	for n := range z {
		m := slideName.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		i, _ := strconv.Atoi(m[1])
		b, e := z.read(n)
		if e != nil {
			return nil, e
		}
		d := xml.NewDecoder(bytes.NewReader(b))
		lines := []string{}
		shapeLines := []string{}
		shape, chrome := false, false
		p := ""
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "sp":
					shape = true
					chrome = false
					shapeLines = nil
				case "ph":
					for _, a := range t.Attr {
						if a.Name.Local == "type" && (a.Value == "sldNum" || a.Value == "dt" || a.Value == "ftr") {
							chrome = true
						}
					}
				case "cNvPr":
					for _, a := range t.Attr {
						if a.Name.Local == "name" && (a.Value == "Tasky pie" || a.Value == "Tasky número de diapositiva") {
							chrome = true
						}
					}
				case "p":
					p = ""
				case "t":
					var v string
					if e = d.DecodeElement(&v, &t); e != nil {
						return nil, e
					}
					p += v
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "p":
					if s := strings.TrimSpace(p); s != "" {
						if shape {
							shapeLines = append(shapeLines, s)
						} else {
							lines = append(lines, s)
						}
					}
					p = ""
				case "sp":
					if !chrome {
						lines = append(lines, shapeLines...)
					}
					shape = false
				}
			}
		}
		s := Slide{Index: i, Lines: []string{}}
		if len(lines) > 0 {
			s.Title = lines[0]
			s.Lines = lines[1:]
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out, nil
}

func tidy(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = regexp.MustCompile(`[ \t]+\n`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`\n{3,}`).ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
func officeText(data []byte, kind string) (string, error) {
	z, e := openOffice(data)
	if e != nil {
		return "", e
	}
	switch kind {
	case "docx":
		ps, e := docxParagraphs(z)
		if e != nil {
			return "", e
		}
		lines := []string{}
		for _, p := range ps {
			lines = append(lines, p.Text)
		}
		return tidy(strings.Join(lines, "\n\n")), nil
	case "pptx":
		ss, e := pptxSlides(z)
		if e != nil {
			return "", e
		}
		lines := []string{}
		for _, s := range ss {
			lines = append(lines, fmt.Sprintf("[Slide %d]\n%s", s.Index, strings.Join(append([]string{s.Title}, s.Lines...), "\n")))
		}
		return tidy(strings.Join(lines, "\n\n")), nil
	}
	return "", fmt.Errorf("unsupported Office format")
}
