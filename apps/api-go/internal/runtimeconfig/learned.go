package runtimeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"os"
	"strings"
	"time"
)

const learnedFilename = "model-capabilities.json"

type learnedPatch struct {
	Tools       *bool  `json:"tools,omitempty"`
	Temperature *bool  `json:"temperature,omitempty"`
	MaxOutput   int    `json:"maxOutput,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// The original unscoped provider::model entries remain in the file for Node rollback.
// New observations cannot reliably be migrated without the original credential provenance.
func learnedKey(t llm.Target, model string) string {
	if t.APIKey == "" || t.BaseURL == "" || model == "" || (t.Provider != "openrouter" && t.Provider != "nvidia") {
		return ""
	}
	b, _ := json.Marshal([]string{t.Provider, strings.TrimRight(t.BaseURL, "/"), t.APIKey, model})
	h := sha256.Sum256(b)
	return "scoped:v1:" + hex.EncodeToString(h[:])
}
func (s *Store) Learn(ctx context.Context, t llm.Target, patch llm.Profile) error {
	key := learnedKey(t, t.Model)
	if key == "" {
		return nil
	}
	if patch.Tools == nil && patch.Temperature == nil && patch.MaxOutput == 0 {
		return nil
	}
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
	raw, e := readFile(r, learnedFilename)
	if e != nil {
		return e
	}
	var current learnedPatch
	_ = json.Unmarshal(raw[key], &current)
	if patch.Tools != nil && !*patch.Tools {
		x := false
		current.Tools = &x
	}
	if patch.Temperature != nil && !*patch.Temperature {
		x := false
		current.Temperature = &x
	}
	if patch.MaxOutput >= 256 && (current.MaxOutput == 0 || patch.MaxOutput < current.MaxOutput) {
		current.MaxOutput = patch.MaxOutput
	}
	current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw[key], _ = json.Marshal(current)
	return writeFile(ctx, r, learnedFilename, raw)
}
func (s *Store) ApplyLearned(ctx context.Context, t llm.Target, m llm.Model) (llm.Model, error) {
	models, e := s.ApplyLearnedModels(ctx, t, []llm.Model{m})
	return models[0], e
}
func (s *Store) ApplyLearnedModels(ctx context.Context, t llm.Target, models []llm.Model) ([]llm.Model, error) {
	out := append([]llm.Model(nil), models...)
	if len(models) == 0 || learnedKey(t, models[0].ID) == "" {
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return out, e
	}
	r, e := s.root(false)
	if errors.Is(e, os.ErrNotExist) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	defer r.Close()
	raw, e := readFile(r, learnedFilename)
	if errors.Is(e, errCorrupt) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	for i, m := range out {
		var patch learnedPatch
		if json.Unmarshal(raw[learnedKey(t, m.ID)], &patch) != nil {
			continue
		}
		if patch.Tools != nil && !*patch.Tools {
			x := false
			m.Profile.Tools = &x
		}
		if patch.Temperature != nil && !*patch.Temperature {
			x := false
			m.Profile.Temperature = &x
		}
		if patch.MaxOutput >= 256 && (m.Profile.MaxOutput == 0 || patch.MaxOutput < m.Profile.MaxOutput) {
			m.Profile.MaxOutput = patch.MaxOutput
		}
		out[i] = m
	}
	return out, nil
}
