package runtimeconfig

import (
	"context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	ctx := context.Background()
	c, e := s.Load(ctx)
	if e != nil || c.Models == nil {
		t.Fatal(e, c.Models)
	}
	c.OpenRouterAPIKey = "synthetic-key"
	c.Provider = "openrouter"
	c.Models["openrouter"] = "test"
	if e = s.Save(ctx, c); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dir, "user-config.json"))
	if e != nil || !strings.Contains(string(b), "synthetic-key") {
		t.Fatal(e)
	}
	i, e := os.Stat(filepath.Join(dir, "user-config.json"))
	if e != nil || i.Mode().Perm() != 0600 {
		t.Fatal(i, e)
	}
	c, e = s.Load(ctx)
	if e != nil || c.OpenRouterAPIKey != "synthetic-key" {
		t.Fatal(e)
	}
}
func TestMergeUnknownAndCorruption(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "user-config.json")
	os.WriteFile(p, []byte(`{"openrouterApiKey":"a","models":{"nvidia":"old"},"future":{"value":1}}`), 0600)
	s := NewStore(dir)
	if e := s.Save(context.Background(), llm.ProviderConfig{NvidiaAPIKey: "b", Models: map[string]string{"openrouter": "new"}}); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "future") || !strings.Contains(string(b), "old") {
		t.Fatal(string(b))
	}
	os.WriteFile(p, []byte(`bad`), 0600)
	c, e := s.Load(context.Background())
	if e != nil || c.Models == nil {
		t.Fatal(e)
	}
	if s.Save(context.Background(), llm.ProviderConfig{}) == nil {
		t.Fatal("overwrote corrupt config")
	}
}
func TestSymlinkRejected(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, []byte(`{}`), 0600)
	os.Symlink(target, filepath.Join(dir, "user-config.json"))
	s := NewStore(dir)
	if _, e := s.Load(context.Background()); e == nil {
		t.Fatal("followed symlink")
	}
	if e := s.Save(context.Background(), llm.ProviderConfig{}); e == nil {
		t.Fatal("overwrote symlink")
	}
}
func TestConcurrentPartialUpdatesAndPrecedence(t *testing.T) {
	s := NewStore(t.TempDir())
	ctx := context.Background()
	done := make(chan error, 2)
	go func() {
		done <- s.Save(ctx, llm.ProviderConfig{OpenRouterAPIKey: "first", Models: map[string]string{"openrouter": "saved"}})
	}()
	go func() {
		done <- s.Save(ctx, llm.ProviderConfig{NvidiaAPIKey: "second", Models: map[string]string{"nvidia": "other"}})
	}()
	for i := 0; i < 2; i++ {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	target, e := s.Target(ctx, map[string]string{"OPENROUTER_API_KEY": "env", "OPENROUTER_MODEL": "env-model"})
	if e != nil || target.APIKey != "first" || target.Model != "saved" {
		t.Fatal(e)
	}
	c, e := s.Load(ctx)
	if e != nil || c.NvidiaAPIKey != "second" || c.Models["nvidia"] != "other" {
		t.Fatal(e)
	}
}
func TestRejectRootSymlink(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	p := filepath.Join(dir, "link")
	if e := os.Symlink(other, p); e != nil {
		t.Fatal(e)
	}
	s := NewStore(p)
	if _, e := s.Load(context.Background()); e == nil {
		t.Fatal("followed root symlink")
	}
	if e := s.Save(context.Background(), llm.ProviderConfig{}); e == nil {
		t.Fatal("wrote via root symlink")
	}
}
