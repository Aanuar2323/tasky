package context

import (
	"bytes"
	"fmt"
	"github.com/ledongthuc/pdf"
	"strings"
)

const maxPDFBytes = 64 << 20
const maxPDFPages = 300
const maxPDFText = 5_000_000

// ExtractPDF limits page processing and output; malformed documents return an error.
func ExtractPDF(data []byte) (result string, pages int, err error) {
	defer func() {
		if recover() != nil {
			result = ""
			pages = 0
			err = fmt.Errorf("malformed PDF")
		}
	}()
	if len(data) > maxPDFBytes {
		return "", 0, fmt.Errorf("PDF exceeds size limit")
	}
	reader, e := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return "", 0, e
	}
	pages = reader.NumPage()
	if pages < 0 {
		return "", 0, fmt.Errorf("invalid PDF page count")
	}
	parts := []string{}
	size := 0
	for i := 1; i <= min(pages, maxPDFPages); i++ {
		s, e := reader.Page(i).GetPlainText(nil)
		if e != nil {
			return "", pages, e
		}
		if len(s) > maxPDFText-size {
			return tidy(strings.Join(parts, "\n\n")), pages, nil
		}
		size += len(s)
		parts = append(parts, s)
	}
	return tidy(strings.Join(parts, "\n\n")), pages, nil
}
