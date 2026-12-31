package context

import (
	"encoding/xml"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Sheet struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	TotalRows int        `json:"totalRows"`
	Truncated bool       `json:"truncated"`
}
type workbookXML struct {
	Sheets []struct {
		Name    string `xml:"name,attr"`
		State   string `xml:"state,attr"`
		ID      string `xml:"id,attr"`
		SheetID string `xml:"sheetId,attr"`
	} `xml:"sheets>sheet"`
}
type richText struct {
	Text string `xml:"t"`
	Runs []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (r richText) value() string {
	s := r.Text
	for _, x := range r.Runs {
		s += x.Text
	}
	return s
}

type worksheetXML struct {
	Rows []struct {
		Cells []struct {
			Ref     string   `xml:"r,attr"`
			Type    string   `xml:"t,attr"`
			Style   int      `xml:"s,attr"`
			Value   string   `xml:"v"`
			Formula string   `xml:"f"`
			Inline  richText `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func colIndex(s string) int {
	n := 0
	for _, r := range strings.ToUpper(s) {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
		if n > 16384 {
			return 16384
		}
	}
	return max(0, n-1)
}
func readXML(z officeZip, n string, out any) error {
	b, e := z.read(n)
	if e != nil {
		return e
	}
	return xml.Unmarshal(b, out)
}
func xlsxSheets(z officeZip, maxRows, maxCols int, display bool) ([]Sheet, error) {
	var wb workbookXML
	if e := readXML(z, "xl/workbook.xml", &wb); e != nil {
		return nil, e
	}
	var rel struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	_ = readXML(z, "xl/_rels/workbook.xml.rels", &rel)
	targets := map[string]string{}
	for _, r := range rel.Items {
		if r.Mode == "External" {
			continue
		}
		t := strings.ReplaceAll(r.Target, "\\", "/")
		if strings.HasPrefix(t, "/") {
			t = strings.TrimPrefix(t, "/")
		} else {
			t = path.Join("xl", t)
		}
		if strings.HasPrefix(t, "xl/") {
			targets[r.ID] = t
		}
	}
	var shared struct {
		Items []richText `xml:"si"`
	}
	_ = readXML(z, "xl/sharedStrings.xml", &shared)
	var styles struct {
		Formats []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		XFs []struct {
			ID int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	_ = readXML(z, "xl/styles.xml", &styles)
	codes := map[int]string{}
	for _, f := range styles.Formats {
		codes[f.ID] = f.Code
	}
	out := []Sheet{}
	for _, ws := range wb.Sheets {
		if ws.State != "" && ws.State != "visible" {
			continue
		}
		target := targets[ws.ID]
		if target == "" {
			target = "xl/worksheets/sheet" + ws.SheetID + ".xml"
		}
		if z[target] == nil {
			continue
		}
		var data worksheetXML
		if e := readXML(z, target, &data); e != nil {
			return nil, e
		}
		s := Sheet{Name: ws.Name, Rows: [][]string{}}
		type rawCell struct{ value, formula, kind string }
		refs := map[string]rawCell{}
		visiting := map[string]bool{}
		computed := map[string]float64{}
		if display {
			for _, row := range data.Rows {
				for _, c := range row.Cells {
					refs[strings.ToUpper(strings.ReplaceAll(c.Ref, "$", ""))] = rawCell{c.Value, c.Formula, c.Type}
				}
			}
		}
		var valueOf lookup
		valueOf = func(ref string) (float64, bool, bool) {
			c, exists := refs[ref]
			if !exists {
				return 0, false, true
			}
			if c.kind == "s" || c.kind == "inlineStr" || c.kind == "str" || c.kind == "e" || c.kind == "b" {
				return 0, false, true
			}
			if c.value != "" {
				n, e := strconv.ParseFloat(c.value, 64)
				return n, e == nil, e == nil
			}
			if c.formula == "" {
				return 0, false, true
			}
			if n, ok := computed[ref]; ok {
				return n, true, true
			}
			if visiting[ref] || len(visiting) > 100 {
				return 0, false, false
			}
			visiting[ref] = true
			n, ok := evaluateFormula(c.formula, valueOf)
			delete(visiting, ref)
			if ok {
				computed[ref] = n
			}
			return n, ok, ok
		}
		for _, r := range data.Rows {
			row := []string{}
			for i, c := range r.Cells {
				col := i
				if c.Ref != "" {
					col = colIndex(c.Ref)
				}
				if col >= maxCols {
					continue
				}
				for len(row) <= col {
					row = append(row, "")
				}
				v := c.Value
				switch c.Type {
				case "s":
					j, e := strconv.Atoi(v)
					v = ""
					if e == nil && j >= 0 && j < len(shared.Items) {
						v = shared.Items[j].value()
					}
				case "inlineStr":
					v = c.Inline.value()
				case "b":
					if v == "1" {
						v = "TRUE"
					} else {
						v = "FALSE"
					}
				case "str", "e":
					if v == "" && c.Formula != "" {
						v = "=" + c.Formula
					}
				default:
					if v == "" && c.Formula != "" {
						v = "=" + c.Formula
					} else if n, e := strconv.ParseFloat(v, 64); e == nil {
						style := 0
						if c.Style >= 0 && c.Style < len(styles.XFs) {
							style = styles.XFs[c.Style].ID
						}
						v = formatCell(n, style, codes[style], display)
					}
				}
				if display && c.Value == "" && c.Formula != "" {
					if n, num, valid := valueOf(strings.ToUpper(strings.ReplaceAll(c.Ref, "$", ""))); num && valid {
						style := 0
						if c.Style >= 0 && c.Style < len(styles.XFs) {
							style = styles.XFs[c.Style].ID
						}
						v = formatCell(n, style, codes[style], true)
					}
				}
				row[col] = v
			}
			for len(row) > 0 && row[len(row)-1] == "" {
				row = row[:len(row)-1]
			}
			if len(row) == 0 {
				continue
			}
			s.TotalRows++
			if len(s.Rows) < maxRows {
				s.Rows = append(s.Rows, row)
			}
		}
		s.Truncated = s.TotalRows > len(s.Rows)
		out = append(out, s)
	}
	return out, nil
}
func formatCell(n float64, id int, code string, display bool) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return ""
	}
	date := id >= 14 && id <= 22 || id >= 45 && id <= 47
	code = strings.ToLower(code)
	if !date {
		date = strings.ContainsAny(code, "dy")
	}
	if date && math.Abs(n) < 1e6 {
		d := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(math.Trunc(n))).Add(time.Duration(math.Round((n-math.Trunc(n))*86400)) * time.Second)
		layout := "2006-01-02"
		if display {
			layout = "02/01/2006"
		}
		if n != math.Trunc(n) {
			layout += " 15:04"
		}
		return d.Format(layout)
	}
	pct := id == 9 || id == 10 || strings.Contains(code, "%")
	if pct {
		n *= 100
	}
	v := strconv.FormatFloat(n, 'f', -1, 64)
	if display {
		section := strings.Split(code, ";")[0]
		if section == "" {
			section = map[int]string{1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 9: "0%", 10: "0.00%", 37: "#,##0", 38: "#,##0", 39: "#,##0.00", 40: "#,##0.00"}[id]
		}
		numberPattern := regexp.MustCompile(`[#0?]+(?:[.,][#0?]+)*`)
		literalPattern := regexp.MustCompile(`"[^"]*"|\\.|\[[^\]]*\]`)
		numeric := literalPattern.ReplaceAllString(section, "")
		match := numberPattern.FindString(numeric)
		digits := -1
		if match != "" {
			digits = 0
			if k := strings.Index(match, "."); k >= 0 {
				digits = len(match) - k - 1
			}
			digits = min(20, digits)
		}
		if digits >= 0 {
			v = strconv.FormatFloat(math.Abs(n), 'f', digits, 64)
		} else {
			v = strconv.FormatFloat(math.Abs(n), 'f', -1, 64)
		}
		parts := strings.SplitN(v, ".", 2)
		whole := parts[0]
		if strings.Contains(match, ",") {
			for j := len(whole) - 3; j > 0; j -= 3 {
				whole = whole[:j] + "." + whole[j:]
			}
		}
		v = whole
		if len(parts) > 1 {
			v += "," + parts[1]
		}
		prefix, suffix := "", ""
		if loc := numberPattern.FindStringIndex(section); loc != nil {
			clean := func(s string) string {
				return strings.TrimSpace(strings.NewReplacer("\"", "", "%", "", "\\", "").Replace(s))
			}
			prefix = clean(section[:loc[0]])
			suffix = clean(section[loc[1]:])
		}
		v = prefix + v + suffix
		if n < 0 {
			v = "-" + v
		}
	}
	if pct {
		v += "%"
	}
	return v
}
func xlsxText(data []byte) (string, error) {
	z, e := openOffice(data)
	if e != nil {
		return "", e
	}
	sheets, e := xlsxSheets(z, 1000, 50, false)
	if e != nil {
		return "", e
	}
	parts := []string{}
	for _, s := range sheets {
		lines := []string{"[Hoja: " + s.Name + "]"}
		for _, row := range s.Rows {
			lines = append(lines, strings.Join(row, "\t"))
		}
		if s.Truncated {
			lines = append(lines, fmt.Sprintf("… (%d filas más)", s.TotalRows-len(s.Rows)))
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return tidy(strings.Join(parts, "\n\n")), nil
}
