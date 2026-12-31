package context

import (
	"archive/zip"
	"bytes"
	"testing"
)

func fixture(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for k, v := range entries {
		w, e := z.Create(k)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(v)); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestOfficeExtraction(t *testing.T) {
	doc := fixture(t, map[string]string{"word/document.xml": `<w:document xmlns:w="word"><w:body><w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t>Hola &amp; adiós</w:t></w:r></w:p><w:p><w:r><w:t>Texto</w:t></w:r></w:p></w:body></w:document>`})
	if got := ExtractTextFromBuffer(doc, "a.docx"); got != "Hola & adiós\n\nTexto" {
		t.Fatal(got)
	}
	if p := BuildPreviewFromBuffer(doc, "a.docx"); p.Markdown != "# Hola & adiós\n\nTexto" {
		t.Fatal(p)
	}
	ppt := fixture(t, map[string]string{"ppt/slides/slide2.xml": `<p:sld xmlns:p="ppt" xmlns:a="draw"><p:sp><p:ph type="ftr"/><a:p><a:r><a:t>oculto</a:t></a:r></a:p></p:sp><p:sp><a:p><a:r><a:t>Título</a:t></a:r></a:p><a:p><a:r><a:t>Línea</a:t></a:r></a:p></p:sp></p:sld>`})
	if got := ExtractTextFromBuffer(ppt, "a.pptx"); got != "[Slide 2]\nTítulo\nLínea" {
		t.Fatal(got)
	}
	xlsx := fixture(t, map[string]string{"xl/workbook.xml": `<workbook xmlns:r="rel"><sheets><sheet name="Datos" sheetId="1" r:id="rId1"/><sheet name="Oculta" state="hidden" sheetId="2"/></sheets></workbook>`, "xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="/xl/worksheets/sheet1.xml"/></Relationships>`, "xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c r="A1" t="inlineStr"><is><t>Ventas</t></is></c><c r="C1"><v>10</v></c></row><row><c r="B2"><f>SUM(C1:C1)</f></c></row></sheetData></worksheet>`})
	if got := ExtractTextFromBuffer(xlsx, "a.xlsx"); got != "[Hoja: Datos]\nVentas\t\t10\n\t=SUM(C1:C1)" {
		t.Fatalf("%q", got)
	}
	if p := BuildPreviewFromBuffer(xlsx, "a.xlsx"); len(p.Sheets) != 1 || len(p.Sheets[0].Rows[1]) != 3 {
		t.Fatal(p)
	}
	if got := BuildPreviewFromBuffer([]byte("bad"), "a.xlsx"); got.Kind != "none" {
		t.Fatal(got)
	}
	if _, e := openOffice(fixture(t, map[string]string{"../bad": "x"})); e == nil {
		t.Fatal("unsafe path accepted")
	}
}

func TestFormulaPreview(t *testing.T) {
	data := fixture(t, map[string]string{"xl/workbook.xml": `<workbook><sheets><sheet name="Datos" sheetId="1"/></sheets></workbook>`, "xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c r="A1"><v>10</v></c><c r="B1"><v>20</v></c><c r="C1"><f>SUM(A1:B1)</f></c><c r="D1"><f>ROUND(C1/7,2)</f></c><c r="E1"><f>E1</f></c></row></sheetData></worksheet>`})
	p := BuildPreviewFromBuffer(data, "a.xlsx")
	if p.Kind != "sheets" {
		t.Fatal(p)
	}
	r := p.Sheets[0].Rows[0]
	if r[2] != "30" || r[3] != "4,29" || r[4] != "=E1" {
		t.Fatal(r)
	}
}
