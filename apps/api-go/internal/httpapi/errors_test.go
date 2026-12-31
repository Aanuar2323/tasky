package httpapi

import (
	"errors"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteError(t *testing.T) {
	cases := []struct {
		err     error
		status  int
		message string
	}{{ErrInvalidPath, 400, "Ruta inválida"}, {fs.ErrNotExist, 404, "No encontrado"}, {ErrTooLarge, 413, "Archivo demasiado grande"}, {ErrInvalidJSON, 400, "JSON inválido"}, {errors.New("private detail"), 500, "Error interno"}, {StorageUnavailable{Message: "sin conexión"}, 503, "sin conexión"}}
	for _, c := range cases {
		w := httptest.NewRecorder()
		WriteError(w, c.err)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.message) || strings.Contains(w.Body.String(), "private detail") {
			t.Fatalf("%v: %d %s", c.err, w.Code, w.Body.String())
		}
	}
}
