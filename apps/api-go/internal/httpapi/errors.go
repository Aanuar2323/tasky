package httpapi

import (
	"errors"
	"io/fs"
	"net/http"
)

var (
	ErrInvalidPath = errors.New("invalid path")
	ErrTooLarge    = errors.New("too large")
	ErrInvalidJSON = errors.New("invalid JSON")
)

// StorageUnavailable should contain only a user-safe message, never credentials.
type StorageUnavailable struct{ Message string }

func (e StorageUnavailable) Error() string { return e.Message }

// WriteError maps expected failures without exposing unexpected internal errors.
func WriteError(w http.ResponseWriter, err error) {
	var unavailable StorageUnavailable
	switch {
	case errors.As(err, &unavailable):
		errorJSON(w, http.StatusServiceUnavailable, unavailable.Message)
	case errors.Is(err, ErrInvalidPath):
		errorJSON(w, http.StatusBadRequest, "Ruta inválida")
	case errors.Is(err, fs.ErrNotExist):
		errorJSON(w, http.StatusNotFound, "No encontrado")
	case errors.Is(err, ErrTooLarge):
		errorJSON(w, http.StatusRequestEntityTooLarge, "Archivo demasiado grande")
	case errors.Is(err, ErrInvalidJSON):
		errorJSON(w, http.StatusBadRequest, "JSON inválido")
	default:
		errorJSON(w, http.StatusInternalServerError, "Error interno")
	}
}
