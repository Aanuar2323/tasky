// Package runtimeconfig persists only legacy local provider credentials and preferences.
// Business data remains in Supabase. No environment variables or secrets are logged.
package runtimeconfig

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const filename = "user-config.json"

var errUnavailable = errors.New("provider configuration unavailable")
var errCorrupt = errors.New("provider configuration is invalid")

type Store struct {
	dir string
	mu  sync.Mutex
}

func NewStore(dir string) *Store { return &Store{dir: dir} }
func empty() llm.ProviderConfig  { return llm.ProviderConfig{Models: map[string]string{}} }

// StorageRoot resolves the legacy Node default relative to the supplied API working directory.
func StorageRoot(configured, apiWorkingDir string) (string, error) {
	if configured != "" {
		return filepath.Abs(configured)
	}
	return filepath.Abs(filepath.Join(apiWorkingDir, "..", "..", "storage"))
}
func (s *Store) root(create bool) (*os.Root, error) {
	if s.dir == "" {
		return nil, errUnavailable
	}
	abs, e := filepath.Abs(s.dir)
	if e != nil {
		return nil, errUnavailable
	}
	vol := filepath.VolumeName(abs)
	rest := strings.TrimPrefix(abs, vol)
	parts := strings.Split(strings.Trim(rest, string(filepath.Separator)), string(filepath.Separator))
	p := vol + string(filepath.Separator)
	for _, segment := range parts {
		if segment == "" {
			continue
		}
		p = filepath.Join(p, segment)
		info, e := os.Lstat(p)
		if os.IsNotExist(e) && create {
			if e = os.Mkdir(p, 0700); e != nil && !os.IsExist(e) {
				return nil, errUnavailable
			}
			info, e = os.Lstat(p)
		}
		if e != nil {
			if os.IsNotExist(e) {
				return nil, os.ErrNotExist
			}
			return nil, errUnavailable
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errUnavailable
		}
	}
	r, e := os.OpenRoot(abs)
	if e != nil {
		return nil, errUnavailable
	}
	return r, nil
}
func read(r *os.Root) (map[string]json.RawMessage, error) { return readFile(r, filename) }
func readFile(r *os.Root, name string) (map[string]json.RawMessage, error) {
	i, e := r.Lstat(name)
	if os.IsNotExist(e) {
		return map[string]json.RawMessage{}, nil
	}
	if e != nil || !i.Mode().IsRegular() {
		return nil, errUnavailable
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, errUnavailable
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || !fi.Mode().IsRegular() || !os.SameFile(i, fi) {
		return nil, errUnavailable
	}
	b, e := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if e != nil {
		return nil, errUnavailable
	}
	if len(b) > 4<<20 {
		return nil, errCorrupt
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil || raw == nil {
		return nil, errCorrupt
	}
	return raw, nil
}
func str(raw map[string]json.RawMessage, key string) string {
	var v string
	_ = json.Unmarshal(raw[key], &v)
	return v
}
func config(raw map[string]json.RawMessage) llm.ProviderConfig {
	c := empty()
	c.OpenRouterAPIKey = str(raw, "openrouterApiKey")
	c.NvidiaAPIKey = str(raw, "nvidiaApiKey")
	c.Provider = str(raw, "provider")
	c.LegacyModel = str(raw, "model")
	var models map[string]json.RawMessage
	_ = json.Unmarshal(raw["models"], &models)
	for k, v := range models {
		var x string
		if json.Unmarshal(v, &x) == nil && x != "" {
			c.Models[k] = x
		}
	}
	return c
}
func (s *Store) Load(ctx context.Context) (llm.ProviderConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return empty(), e
	}
	r, e := s.root(false)
	if errors.Is(e, os.ErrNotExist) {
		return empty(), nil
	}
	if e != nil {
		return empty(), e
	}
	defer r.Close()
	raw, e := read(r)
	if errors.Is(e, errCorrupt) {
		return empty(), nil
	}
	if e != nil {
		return empty(), e
	}
	return config(raw), nil
}

// Save merges a configuration snapshot with persisted unknown fields and models.
// A nonempty field updates it; absent/empty fields leave stored values untouched.
// Invalid existing JSON is not overwritten, to avoid losing credential information.
func (s *Store) Save(ctx context.Context, c llm.ProviderConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return e
	}
	r, e := s.root(true)
	if e != nil {
		return e
	}
	defer r.Close()
	raw, e := read(r)
	if e != nil {
		return e
	}
	for k, v := range map[string]string{"openrouterApiKey": c.OpenRouterAPIKey, "nvidiaApiKey": c.NvidiaAPIKey, "provider": c.Provider, "model": c.LegacyModel} {
		if v != "" {
			raw[k], _ = json.Marshal(v)
		} else if _, ok := raw[k]; !ok {
			raw[k] = json.RawMessage("null")
		}
	}
	models := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw["models"], &models)
	if models == nil {
		models = map[string]json.RawMessage{}
	}
	for k, v := range c.Models {
		if v != "" {
			models[k], _ = json.Marshal(v)
		}
	}
	raw["models"], _ = json.Marshal(models)
	return writeFile(ctx, r, filename, raw)
}
func writeFile(ctx context.Context, r *os.Root, name string, raw map[string]json.RawMessage) error {
	b, e := json.MarshalIndent(raw, "", "  ")
	if e != nil {
		return errUnavailable
	}
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return errUnavailable
	}
	tmp := ".runtime-config-" + hex.EncodeToString(nonce[:])
	f, e := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return errUnavailable
	}
	defer r.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		return errUnavailable
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	i, e := r.Lstat(name)
	if e == nil && !i.Mode().IsRegular() {
		return errUnavailable
	}
	if e != nil && !os.IsNotExist(e) {
		return errUnavailable
	}
	if e = r.Rename(tmp, name); e != nil {
		return errUnavailable
	}
	return nil
}

// Environment selects only provider variables; caller's config fields precede these via llm.ResolveProviders.
func Environment(getenv func(string) string) map[string]string {
	m := map[string]string{}
	for _, k := range []string{"OPENROUTER_API_KEY", "NVIDIA_API_KEY", "OPENROUTER_MODEL", "NVIDIA_MODEL", "MODEL", "OPENROUTER_BASE_URL", "NVIDIA_BASE_URL", "CORS_ORIGIN"} {
		m[k] = getenv(k)
	}
	return m
}
func (s *Store) Target(ctx context.Context, env map[string]string) (llm.Target, error) {
	cfg, e := s.Load(ctx)
	if e != nil {
		return llm.Target{}, e
	}
	p := llm.ResolveProviders(cfg, env, false)
	if p.Active == "none" {
		return llm.Target{}, errors.New("provider not configured")
	}
	return p.Targets[p.Active], nil
}
