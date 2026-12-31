//go:build linux

package llm

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// openPrivateDir walks from root using directory FDs and O_NOFOLLOW, so a
// replaced path component cannot redirect a credential read/write.
func openPrivateDir(path string) (int, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return -1, err
	}
	fd, err := syscall.Open("/", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(abs, "/"), "/") {
		if part == "" {
			continue
		}
		next, e := syscall.Openat(fd, part, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		syscall.Close(fd)
		if e != nil {
			return -1, e
		}
		fd = next
	}
	var st syscall.Stat_t
	if err = syscall.Fstat(fd, &st); err != nil || st.Mode&0777 != 0700 || int(st.Uid) != os.Geteuid() {
		syscall.Close(fd)
		return -1, errors.New("directorio de credenciales no es privado")
	}
	return fd, nil
}
func openCredentialFile(dir int, name string, flags int, mode uint32) (*os.File, error) {
	fd, err := syscall.Openat(dir, name, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, mode)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		f.Close()
		return nil, errors.New("archivo de credenciales no es privado")
	}
	var st syscall.Stat_t
	if err = syscall.Fstat(fd, &st); err != nil || int(st.Uid) != os.Geteuid() {
		f.Close()
		return nil, errors.New("propietario de credenciales inválido")
	}
	return f, nil
}
func lockCredentialDirectory(path string) (*os.File, error) {
	dir, err := openPrivateDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer syscall.Close(dir)
	f, err := openCredentialFile(dir, filepath.Base(path), syscall.O_CREAT|syscall.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func unlockCredentialDirectory(f *os.File) error {
	if f == nil {
		return nil
	}
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}
func secureReadPrivate(path string) ([]byte, error) {
	dir, err := openPrivateDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer syscall.Close(dir)
	f, err := openCredentialFile(dir, filepath.Base(path), syscall.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 1<<20))
}
func secureWritePrivate(path string, data []byte) error {
	dir, err := openPrivateDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer syscall.Close(dir)
	base := filepath.Base(path)
	existing, err := openCredentialFile(dir, base, syscall.O_RDONLY, 0)
	if err == nil {
		existing.Close()
	} else if !errors.Is(err, syscall.ENOENT) {
		return err
	}
	var b [16]byte
	if _, err = rand.Read(b[:]); err != nil {
		return err
	}
	temp := ".tasky-" + hex.EncodeToString(b[:])
	f, err := openCredentialFile(dir, temp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer syscall.Unlinkat(dir, temp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return syscall.Renameat(dir, temp, dir, base)
}
