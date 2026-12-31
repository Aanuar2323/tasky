package context

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func simplePDF(pageCount int) []byte {
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	stream := "BT /F1 12 Tf 10 10 Td (Hello PDF) Tj ET"
	objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	kids := []string{}
	for i := 0; i < pageCount; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", len(objects)+1))
		objects = append(objects, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /Font << /F1 3 0 R >> >> /Contents 4 0 R >>")
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pageCount)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, o := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return b.Bytes()
}
func TestExtractPDF(t *testing.T) {
	s, n, e := ExtractPDF(simplePDF(301))
	if e != nil || n != 301 || strings.Count(s, "Hello PDF") != 300 {
		t.Fatalf("pages %d, matches %d, error %v", n, strings.Count(s, "Hello PDF"), e)
	}
	if _, _, e := ExtractPDF([]byte("bad")); e == nil {
		t.Fatal("invalid PDF accepted")
	}
	if _, _, e := ExtractPDF(make([]byte, maxPDFBytes+1)); e == nil {
		t.Fatal("oversize PDF accepted")
	}
}
func TestUnicodeNormalization(t *testing.T) {
	s := Tokenize("cancio\u0301n canción")
	if len(s) != 2 || s[0] != s[1] {
		t.Fatalf("%v", s)
	}
}
