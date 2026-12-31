package context

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

type mdRun struct {
	Text  []string `xml:"t"`
	Props struct {
		Bold *struct {
			Val string `xml:"val,attr"`
		} `xml:"b"`
		Italic *struct {
			Val string `xml:"val,attr"`
		} `xml:"i"`
	} `xml:"rPr"`
}
type mdPara struct {
	Runs  []mdRun `xml:"r"`
	Props struct {
		Style struct {
			Val string `xml:"val,attr"`
		} `xml:"pStyle"`
		Align struct {
			Val string `xml:"val,attr"`
		} `xml:"jc"`
		Number *struct {
			Level struct {
				Val int `xml:"val,attr"`
			} `xml:"ilvl"`
			ID struct {
				Val int `xml:"val,attr"`
			} `xml:"numId"`
		} `xml:"numPr"`
	} `xml:"pPr"`
}

func (p mdPara) render(plain bool) string {
	s := ""
	for _, r := range p.Runs {
		v := strings.Join(r.Text, "")
		if !plain && strings.TrimSpace(v) != "" {
			spaceStart := v[:len(v)-len(strings.TrimLeft(v, " \t"))]
			spaceEnd := v[len(strings.TrimRight(v, " \t")):]
			v = strings.TrimSpace(v)
			if r.Props.Italic != nil && r.Props.Italic.Val != "0" && r.Props.Italic.Val != "false" {
				v = "*" + v + "*"
			}
			if r.Props.Bold != nil && r.Props.Bold.Val != "0" && r.Props.Bold.Val != "false" {
				v = "**" + v + "**"
			}
			v = spaceStart + v + spaceEnd
		}
		s += v
	}
	return strings.TrimSpace(s)
}

type mdTable struct {
	Rows []struct {
		Cells []struct {
			Paras []mdPara `xml:"p"`
		} `xml:"tc"`
	} `xml:"tr"`
}

func (t mdTable) render() string {
	rows := []string{}
	width := 0
	for _, r := range t.Rows {
		width = max(width, len(r.Cells))
	}
	if width == 0 {
		return ""
	}
	for i, r := range t.Rows {
		cells := []string{}
		aligns := []string{}
		for _, c := range r.Cells {
			ps := []string{}
			a := "---"
			for _, p := range c.Paras {
				ps = append(ps, strings.ReplaceAll(p.render(i == 0), "|", "\\|"))
				switch p.Props.Align.Val {
				case "right":
					a = "---:"
				case "center":
					a = ":---:"
				}
			}
			cells = append(cells, strings.Join(ps, "<br>"))
			aligns = append(aligns, a)
		}
		for len(cells) < width {
			cells = append(cells, "")
			aligns = append(aligns, "---")
		}
		rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			rows = append(rows, "| "+strings.Join(aligns, " | ")+" |")
		}
	}
	return strings.Join(rows, "\n")
}
func docxMarkdown(z officeZip) (string, error) {
	b, e := z.read("word/document.xml")
	if e != nil {
		return "", e
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	parts := []string{}
	var list []string
	flush := func() {
		if len(list) > 0 {
			parts = append(parts, strings.Join(list, "\n"))
			list = nil
		}
	}
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
		t, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch t.Name.Local {
		case "p":
			var p mdPara
			if e = d.DecodeElement(&p, &t); e != nil {
				return "", e
			}
			style := strings.ToLower(p.Props.Style.Val)
			heading := 0
			switch style {
			case "title", "título":
				heading = 1
			case "subtitle", "subtítulo":
				heading = 2
			default:
				if strings.HasPrefix(style, "heading") {
					heading, _ = strconv.Atoi(strings.TrimPrefix(style, "heading"))
				}
			}
			s := p.render(heading > 0)
			if s == "" {
				flush()
				continue
			}
			if heading > 0 && heading <= 6 {
				flush()
				parts = append(parts, strings.Repeat("#", heading)+" "+s)
			} else if strings.HasPrefix(style, "listbullet") || strings.HasPrefix(style, "listnumber") || p.Props.Number != nil {
				prefix := "- "
				if strings.HasPrefix(style, "listnumber") {
					prefix = "1. "
				}
				level := 0
				if p.Props.Number != nil {
					level = min(8, max(0, p.Props.Number.Level.Val))
				}
				list = append(list, strings.Repeat("  ", level)+prefix+s)
			} else {
				flush()
				parts = append(parts, s)
			}
		case "tbl":
			flush()
			var table mdTable
			if e = d.DecodeElement(&table, &t); e != nil {
				return "", e
			}
			if s := table.render(); s != "" {
				parts = append(parts, s)
			}
		}
	}
	flush()
	return tidy(strings.Join(parts, "\n\n")), nil
}
