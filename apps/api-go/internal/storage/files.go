package storage

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// cachePath guards access to a managed, private disposable workspace.
func cachePath(root, rel string, allowRoot bool) (string, error) {
	if rel == "" {
		if !allowRoot {
			return "", ErrInvalidPath
		}
	} else {
		if strings.ContainsAny(rel, "\\\x00") || path.IsAbs(rel) {
			return "", ErrInvalidPath
		}
		for _, p := range strings.Split(rel, "/") {
			if p == "" || p == "." || p == ".." {
				return "", ErrInvalidPath
			}
		}
	}
	target, e := SafeJoin(root, filepath.FromSlash(rel))
	if e != nil {
		return "", e
	}
	if e = rejectSymlinks(target); e != nil {
		return "", e
	}
	return target, nil
}
func CachePath(root, rel string) (string, error) { return cachePath(root, rel, false) }

type Entry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

func ListDir(root, rel string) ([]Entry, error) {
	p, e := cachePath(root, rel, true)
	if e != nil {
		return nil, e
	}
	ds, e := os.ReadDir(p)
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for _, d := range ds {
		if d.Type()&os.ModeSymlink != 0 {
			continue
		}
		typ := "file"
		if d.IsDir() {
			typ = "dir"
		}
		out = append(out, Entry{d.Name(), typ, path.Join(rel, d.Name())})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type == "dir"
		}
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].Name > out[j].Name
		}
		return a < b
	})
	return out, nil
}
func ReadTextFile(root, rel string) (string, error) {
	p, e := cachePath(root, rel, false)
	if e != nil {
		return "", e
	}
	b, e := os.ReadFile(p)
	return strings.ToValidUTF8(string(b), "�"), e
}
func mutablePath(root, rel string) (string, error) {
	if !allowed(rel) {
		return "", ErrInvalidPath
	}
	return cachePath(root, rel, false)
}
func WriteTextFile(root, rel, content string) error {
	p, e := mutablePath(root, rel)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	return os.WriteFile(p, []byte(content), 0600)
}

// DeletePath deletes only disposable cache bytes. Sync persists logical deletion
// via the existing manifest RPC. It never calls Storage DELETE.
func DeletePath(root, rel string) error {
	p, e := mutablePath(root, rel)
	if e != nil {
		return e
	}
	return os.RemoveAll(p)
}
func MovePath(root, from, to string) error {
	p, e := mutablePath(root, from)
	if e != nil {
		return e
	}
	q, e := mutablePath(root, to)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(q), 0700); e != nil {
		return e
	}
	return os.Rename(p, q)
}
func truncateUTF16(s string, n int) string {
	v := utf16.Encode([]rune(s))
	if len(v) <= n {
		return s
	}
	return string(utf16.Decode(v[:n]))
}
func SanitizeName(name, fallback string) string {
	if fallback == "" {
		fallback = "archivo"
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if strings.HasSuffix(name, "/") || strings.HasSuffix(name, "\\") {
		base = ""
	}
	base = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, base)
	base = strings.Join(strings.FieldsFunc(base, unicode.IsSpace), " ")
	base = strings.Trim(base, ". ")
	if base == "" {
		return fallback
	}
	if len(utf16.Encode([]rune(base))) > 120 {
		ext := truncateUTF16(path.Ext(base), 12)
		base = truncateUTF16(base, 120-len(utf16.Encode([]rune(ext)))) + ext
	}
	return base
}
func AllowedUploadDir(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	rel = strings.TrimPrefix(rel, "./")
	rel = strings.TrimLeft(rel, "/")
	if rel == "" || rel == "." {
		return "files/uploads", nil
	}
	for _, s := range strings.Split(rel, "/") {
		if strings.HasPrefix(s, ".") || s == "" {
			return "", ErrInvalidPath
		}
	}
	if strings.HasPrefix(rel, "ai/layer2/areas/") || strings.HasPrefix(rel, "files/") {
		return rel, nil
	}
	return "", ErrInvalidPath
}

type UploadedFile struct {
	Name string  `json:"name"`
	Path string  `json:"path"`
	Size int     `json:"size"`
	Type *string `json:"type"`
}

func SaveUploadedFile(root, relDir, name string, data []byte, mime string) (UploadedFile, error) {
	dir, e := AllowedUploadDir(relDir)
	if e != nil {
		return UploadedFile{}, e
	}
	p, e := cachePath(root, dir, false)
	if e != nil {
		return UploadedFile{}, e
	}
	if e = os.MkdirAll(p, 0700); e != nil {
		return UploadedFile{}, e
	}
	clean := SanitizeName(name, "archivo")
	ext := path.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	for n := 1; n < 500; n++ {
		candidate := clean
		if n > 1 {
			candidate = stem + "-" + strconv.Itoa(n) + ext
		}
		target := filepath.Join(p, candidate)
		f, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(e, fs.ErrExist) {
			continue
		}
		if e != nil {
			return UploadedFile{}, e
		}
		_, e = f.Write(data)
		closeErr := f.Close()
		if e != nil {
			return UploadedFile{}, e
		}
		if closeErr != nil {
			return UploadedFile{}, closeErr
		}
		var typ *string
		if mime != "" {
			typ = &mime
		}
		return UploadedFile{candidate, path.Join(dir, candidate), len(data), typ}, nil
	}
	return UploadedFile{}, errors.New("No se pudo guardar " + clean)
}
