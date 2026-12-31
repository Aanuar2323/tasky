package runtimeconfig

import (
	"context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLearnedScopesAndPersistence(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	ctx := context.Background()
	a := llm.Target{Provider: "openrouter", BaseURL: "https://example.invalid", APIKey: "synthetic-key-a", Model: "m"}
	b := a
	b.APIKey = "synthetic-key-b"
	m := llm.HeuristicModel("openrouter", "m")
	no := false
	if e := s.Learn(ctx, a, llm.Profile{Tools: &no, MaxOutput: 2048}); e != nil {
		t.Fatal(e)
	}
	s = NewStore(dir)
	got, e := s.ApplyLearned(ctx, a, m)
	if e != nil || got.Profile.Tools == nil || *got.Profile.Tools || got.Profile.MaxOutput != 2048 {
		t.Fatal(got, e)
	}
	other, e := s.ApplyLearned(ctx, b, m)
	if e != nil || other.Profile.MaxOutput != m.Profile.MaxOutput || other.Profile.Tools != m.Profile.Tools {
		t.Fatal(other, e)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "model-capabilities.json"))
	if e != nil || strings.Contains(string(raw), a.APIKey) || strings.Contains(string(raw), b.APIKey) {
		t.Fatal("secret leaked", e)
	}
}
func TestLegacyPreservedAndDifferentModel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "model-capabilities.json")
	legacy := `{"openrouter::m":{"tools":false,"maxOutput":256}}`
	if e := os.WriteFile(p, []byte(legacy), 0600); e != nil {
		t.Fatal(e)
	}
	s := NewStore(dir)
	ctx := context.Background()
	a := llm.Target{Provider: "openrouter", BaseURL: "https://example.invalid", APIKey: "synthetic-key", Model: "m"}
	m := llm.HeuristicModel("openrouter", "m")
	got, e := s.ApplyLearned(ctx, a, m)
	if e != nil || got.Profile.MaxOutput != m.Profile.MaxOutput {
		t.Fatal(got, e)
	}
	if e = s.Learn(ctx, a, llm.Profile{MaxOutput: 2048}); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(p)
	if e != nil || !strings.Contains(string(raw), "openrouter::m") {
		t.Fatal(e)
	}
	other := llm.HeuristicModel("openrouter", "another")
	got, e = s.ApplyLearned(ctx, a, other)
	if e != nil || got.Profile.MaxOutput != other.Profile.MaxOutput {
		t.Fatal(got, e)
	}
}
