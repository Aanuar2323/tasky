package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type WorkspaceRemote interface {
	ListWorkspaces(context.Context) ([]WorkspaceRecord, error)
	SaveWorkspace(context.Context, string, WorkspaceManifest, WorkspaceManifest, map[string]int64) (string, error)
	Upload(context.Context, string, string, []byte) error
	Download(context.Context, string, string) ([]byte, error)
}
type Workspace struct {
	remote          WorkspaceRemote
	mu              sync.Mutex
	lifecycle       sync.RWMutex
	hydrationFailed bool
	manifests       map[string]WorkspaceManifest
	unavailable     map[string]bool
	locks           map[string]*sync.Mutex
}

func NewWorkspace(r WorkspaceRemote) (*Workspace, error) {
	if r == nil {
		return nil, errors.New("Supabase requerido")
	}
	return &Workspace{remote: r, manifests: map[string]WorkspaceManifest{}, unavailable: map[string]bool{}, locks: map[string]*sync.Mutex{}}, nil
}
func allowed(rel string) bool {
	if strings.ContainsAny(rel, "\\\x00") || rel == "info/areas.json" || rel == "info/name.txt" {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	switch parts[0] {
	case "info", "ai", "files", "tasks", "history":
		return true
	}
	return rel == "rules.md" || rel == "chat/history.jsonl"
}
func SafeJoin(root, rel string) (string, error) {
	if filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", ErrInvalidPath
	}
	root, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	target := filepath.Join(root, rel)
	within, e := filepath.Rel(root, target)
	if e != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return target, nil
}
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func validateManifest(m WorkspaceManifest) error {
	if m == nil {
		return errors.New("Índice de Tasky inválido.")
	}
	for rel, sha := range m {
		if !allowed(rel) || (rel != "rules.md" && !strings.Contains(rel, "/")) || !shaRE.MatchString(sha) {
			return errors.New("Índice de Tasky inválido.")
		}
	}
	return nil
}
func (w *Workspace) lock(id string) func() {
	w.mu.Lock()
	l := w.locks[id]
	if l == nil {
		l = &sync.Mutex{}
		w.locks[id] = l
	}
	w.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// rejectSymlinks prevents following existing symlink components. Workspace caches
// must also be private to this process, preventing concurrent hostile mutation.
func rejectSymlinks(p string) error {
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(abs, current), current) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrInvalidPath
		}
	}
	return nil
}

// Hydrate must populate a fresh disposable cache; Supabase remains authoritative.
func (w *Workspace) Hydrate(ctx context.Context, cache string) (resultErr error) {
	w.lifecycle.Lock()
	defer w.lifecycle.Unlock()
	w.mu.Lock()
	w.hydrationFailed = true
	w.mu.Unlock()
	// Only remove directories created by this specific hydration attempt.
	var created []string
	defer func() {
		if resultErr != nil {
			for _, dir := range created {
				_ = os.RemoveAll(dir)
			}
		}
	}()
	staged := map[string]WorkspaceManifest{}
	if e := rejectSymlinks(cache); e != nil {
		return e
	}
	info, e := os.Stat(cache)
	if e != nil {
		return e
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("El caché debe ser un directorio privado nuevo.")
	}
	entries, e := os.ReadDir(cache)
	if e != nil {
		return e
	}
	if len(entries) != 0 {
		return errors.New("El caché debe estar vacío.")
	}
	records, e := w.remote.ListWorkspaces(ctx)
	if e != nil {
		return e
	}
	for _, record := range records {
		if !ValidID(record.ProjectID) {
			return errors.New("Proyecto de Tasky inválido.")
		}
		if e = validateManifest(record.Manifest); e != nil {
			return e
		}
		root, e := SafeJoin(cache, record.ProjectID)
		if e != nil {
			return e
		}
		if e = os.Mkdir(root, 0700); e != nil {
			return e
		}
		created = append(created, root)
		for rel, sha := range record.Manifest {
			b, e := w.remote.Download(ctx, record.ProjectID, sha)
			if e != nil {
				return e
			}
			if digest(b) != sha {
				return errors.New("Supabase devolvió un archivo que no coincide con su huella.")
			}
			target, e := SafeJoin(root, filepath.FromSlash(rel))
			if e != nil {
				return e
			}
			if e = rejectSymlinks(filepath.Dir(target)); e != nil {
				return e
			}
			if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
				return e
			}
			if e = rejectSymlinks(target); e != nil {
				return e
			}
			if e = os.WriteFile(target, b, 0600); e != nil {
				return e
			}
		}
		staged[record.ProjectID] = record.Manifest
	}
	w.mu.Lock()
	w.manifests = staged
	w.unavailable = map[string]bool{}
	w.hydrationFailed = false
	w.mu.Unlock()
	return nil
}

type PublishOptions struct{ ImportOnly, DryRun bool }
type PublishResult struct{ Files int }

func (w *Workspace) Publish(ctx context.Context, root string, opts PublishOptions) (PublishResult, error) {
	w.lifecycle.RLock()
	defer w.lifecycle.RUnlock()
	if e := w.AssertReadable(root); e != nil {
		return PublishResult{}, e
	}
	id := filepath.Base(filepath.Clean(root))
	if !ValidID(id) {
		return PublishResult{}, errors.New("Proyecto de Tasky inválido.")
	}
	unlock := w.lock(id)
	defer unlock()
	return w.publishLocked(ctx, root, id, opts)
}
func (w *Workspace) publishLocked(ctx context.Context, root, id string, opts PublishOptions) (PublishResult, error) {
	if e := rejectSymlinks(root); e != nil {
		return PublishResult{}, e
	}
	w.mu.Lock()
	prior := w.manifests[id]
	w.mu.Unlock()
	current := WorkspaceManifest{}
	sizes := map[string]int64{}
	available := map[string]bool{}
	for _, sha := range prior {
		available[sha] = true
	}
	var files []string
	e := filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == root {
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			return ErrInvalidPath
		}
		if d.IsDir() {
			if !allowed(rel) && rel != "chat" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && allowed(rel) {
			if rel != "rules.md" && !strings.Contains(rel, "/") {
				return ErrInvalidPath
			}
			files = append(files, rel)
		}
		return nil
	})
	if e != nil {
		return PublishResult{}, e
	}
	sort.Strings(files)
	for _, rel := range files {
		p, e := SafeJoin(root, filepath.FromSlash(rel))
		if e != nil {
			return PublishResult{}, e
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return PublishResult{}, e
		}
		sha := digest(b)
		current[rel] = sha
		sizes[rel] = int64(len(b))
		if !available[sha] && !opts.DryRun {
			if e = w.remote.Upload(ctx, id, sha, b); e != nil {
				return PublishResult{}, e
			}
			available[sha] = true
		}
	}
	if !opts.DryRun && !reflect.DeepEqual(current, prior) {
		expected := prior
		if opts.ImportOnly {
			expected = nil
		}
		status, e := w.remote.SaveWorkspace(ctx, id, expected, current, sizes)
		if e != nil {
			return PublishResult{}, e
		}
		if status == "conflict" {
			return PublishResult{}, fmt.Errorf("El proyecto %s ya tiene cambios remotos; no se sobrescribieron.", id)
		}
		if status != "saved" && status != "unchanged" {
			return PublishResult{}, ErrStorageUnavailable
		}
		w.mu.Lock()
		w.manifests[id] = current
		w.mu.Unlock()
	}
	return PublishResult{len(current)}, nil
}
func (w *Workspace) AssertReadable(root string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hydrationFailed || w.unavailable[filepath.Base(filepath.Clean(root))] {
		return ErrStorageUnavailable
	}
	return nil
}
func (w *Workspace) Sync(ctx context.Context, root string) error {
	w.lifecycle.RLock()
	defer w.lifecycle.RUnlock()
	id := filepath.Base(filepath.Clean(root))
	if !ValidID(id) {
		return ErrInvalidPath
	}
	unlock := w.lock(id)
	defer unlock()
	if e := w.AssertReadable(root); e != nil {
		return e
	}
	_, e := w.publishLocked(ctx, root, id, PublishOptions{})
	if e != nil {
		w.mu.Lock()
		w.unavailable[id] = true
		w.mu.Unlock()
		return ErrStorageUnavailable
	}
	return nil
}
