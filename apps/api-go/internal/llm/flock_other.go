//go:build !linux

package llm

import (
	"errors"
	"os"
)

func lockCredentialDirectory(path string) (*os.File, error) {
	return nil, errors.New("OAuth local no disponible: falta bloqueo seguro")
}
func unlockCredentialDirectory(f *os.File) error { return nil }
func secureReadPrivate(path string) ([]byte, error) {
	return nil, errors.New("OAuth local no disponible")
}
func secureWritePrivate(path string, data []byte) error {
	return errors.New("OAuth local no disponible")
}
