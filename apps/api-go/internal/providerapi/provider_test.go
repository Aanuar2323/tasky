package providerapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/runtimeconfig"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStatusAndMutations(t *testing.T) {
	cfg := llm.ProviderConfig{}
	h := New(Dependencies{Load: func(context.Context) (llm.ProviderConfig, error) { return cfg, nil }, Save: func(_ context.Context, c llm.ProviderConfig) error { cfg = c; return nil }})
	r := httptest.NewRequest("POST", "/api/setup", strings.NewReader(`{"apiKey":"synthetic-key","provider":"nvidia","model":"test"}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || cfg.Provider != "nvidia" || cfg.NvidiaAPIKey != "synthetic-key" {
		t.Fatal(w.Code, cfg)
	}
	r = httptest.NewRequest("GET", "/api/provider", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "synthetic-key") || !strings.Contains(w.Body.String(), `"activeProvider":"nvidia"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestOAuthFailClosed(t *testing.T) {
	h := New(Dependencies{})
	for _, origin := range []string{"https://evil.invalid", "http://localhost:3000"} {
		r := httptest.NewRequest("POST", "/api/chatgpt/login", strings.NewReader(`{}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 503
		if strings.Contains(origin, "evil") {
			want = 403
		}
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestProviderCatalogAndOrigin(t *testing.T) {
	cfg := llm.ProviderConfig{OpenRouterAPIKey: "synthetic-key"}
	h := New(Dependencies{Load: func(context.Context) (llm.ProviderConfig, error) { return cfg, nil }, List: func(_ context.Context, target llm.Target) ([]llm.Model, error) {
		if target.APIKey != "synthetic-key" {
			t.Fatal("bad target")
		}
		return []llm.Model{llm.HeuristicModel("openrouter", "test")}, nil
	}})
	for _, tc := range []struct {
		path   string
		status int
	}{{"/api/models?provider=openrouter", 200}, {"/api/models?provider=nvidia&provider=openrouter", 400}, {"/api/models?provider=invalid", 400}, {"/api/status", 200}} {
		r := httptest.NewRequest("GET", tc.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "synthetic-key") {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "/api/chatgpt/status", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestDifferentialNodeFixture(t *testing.T) {
	raw, e := os.ReadFile("testdata/node-fixture.json")
	if e != nil {
		t.Fatal(e)
	}
	var fixture map[string]any
	if e = json.Unmarshal(raw, &fixture); e != nil {
		t.Fatal(e)
	}
	cfg := llm.ProviderConfig{}
	count := 0
	client := &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.Header.Get("Authorization") != "Bearer synthetic-openrouter" {
			t.Fatal("unexpected credentials")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"synthetic/model:free","name":"Synthetic","context_length":64000,"supported_parameters":["tools","reasoning"],"top_provider":{"max_completion_tokens":4000},"architecture":{"input_modalities":["image"]},"pricing":{"prompt":"0","completion":"0"}}]}`))}, nil
	})}
	h := New(Dependencies{Load: func(context.Context) (llm.ProviderConfig, error) { return cfg, nil }, Save: func(_ context.Context, c llm.ProviderConfig) error { cfg = c; return nil }, HTTP: client})
	call := func(method, path, body string) map[string]any {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		var out map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	check := func(name string, got any) {
		if !reflect.DeepEqual(fixture[name], got) {
			t.Fatalf("%s: got %#v want %#v", name, got, fixture[name])
		}
	}
	check("start", call("GET", "/api/provider", ""))
	call("POST", "/api/setup", `{"provider":"nvidia","apiKey":"synthetic-nvidia","model":"openai/gpt-oss-120b"}`)
	check("afterKey", call("GET", "/api/provider", ""))
	call("POST", "/api/provider/keys", `{"provider":"openrouter","apiKey":"synthetic-openrouter"}`)
	call("PATCH", "/api/model", `{"provider":"openrouter","model":"synthetic/model:free"}`)
	check("afterSecond", call("GET", "/api/provider", ""))
	call("POST", "/api/provider", `{"provider":"openrouter"}`)
	check("switched", call("GET", "/api/provider", ""))
	check("models", call("GET", "/api/models?provider=openrouter", "")["models"])
	check("capabilities", call("GET", "/api/status", "")["capabilities"])
	if count != 1 {
		t.Fatal("expected shared catalog", count)
	}
}
func TestCatalogCacheIsScopedByCredential(t *testing.T) {
	calls := 0
	c := NewCatalog(nil, func(context.Context, llm.Target) ([]llm.Model, error) { calls++; return []llm.Model{{ID: "m"}}, nil })
	a := llm.Target{Provider: "openrouter", APIKey: "a", Model: "m"}
	b := a
	b.APIKey = "b"
	c.List(context.Background(), a)
	c.Profile(context.Background(), a)
	c.List(context.Background(), b)
	if calls != 2 {
		t.Fatal(calls)
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCacheStaleAndRedirect(t *testing.T) {
	fail := false
	c := NewCatalog(nil, func(context.Context, llm.Target) ([]llm.Model, error) {
		if fail {
			return nil, errors.New("down")
		}
		return []llm.Model{{ID: "m", ContextLength: 90000}}, nil
	})
	target := llm.Target{Provider: "openrouter", Model: "m", APIKey: "a"}
	c.List(context.Background(), target)
	c.mu.Lock()
	entry := c.entries[cacheKey(target)]
	entry.expires = time.Now().Add(-time.Second)
	c.entries[cacheKey(target)] = entry
	c.mu.Unlock()
	fail = true
	profile, e := c.Profile(context.Background(), target)
	if e != nil || profile.ContextLength != 90000 {
		t.Fatal(profile, e)
	}
	calls := 0
	client := &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://elsewhere.invalid"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	target.BaseURL = "https://fixture.invalid"
	if _, e = NewCatalog(client, nil).List(context.Background(), target); e == nil || calls != 1 {
		t.Fatal(e, calls)
	}
}
func TestLearnedFeedbackDifferential(t *testing.T) {
	raw, e := os.ReadFile("testdata/node-fixture.json")
	if e != nil {
		t.Fatal(e)
	}
	var fixture map[string]any
	if e = json.Unmarshal(raw, &fixture); e != nil {
		t.Fatal(e)
	}
	target := llm.Target{Provider: "openrouter", BaseURL: "https://synthetic.invalid", APIKey: "synthetic-key", Model: "synthetic/model:free"}
	s := runtimeconfig.NewStore(t.TempDir())
	tools := true
	model := llm.Model{ID: target.Model, Name: "Synthetic", Provider: target.Provider, Source: "catalog", ContextLength: 64000, Profile: llm.Profile{MaxOutput: 4000, Tools: &tools, Reasoning: true, ReasoningLevels: []string{"low", "medium", "high"}}, Vision: true, IsFree: true}
	catalog := NewCatalog(nil, func(context.Context, llm.Target) ([]llm.Model, error) { return []llm.Model{model}, nil })
	catalog.SetLearned(s.ApplyLearnedModels)
	ctx := context.Background()
	if _, e = catalog.Profile(ctx, target); e != nil {
		t.Fatal(e)
	}
	attempt := 0
	client := llm.Client{Learn: s.Learn, HTTP: &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		attempt++
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		status := 400
		msg := `{"error":{"message":"temperature not supported"}}`
		switch attempt {
		case 1:
			if _, ok := b["temperature"]; !ok {
				t.Fatal("temperature missing")
			}
		case 2:
			if _, ok := b["temperature"]; ok {
				t.Fatal("temperature not removed")
			}
			msg = `{"error":{"message":"max_tokens must be at most 1500"}}`
		case 3:
			if b["max_tokens"] != float64(1500) {
				t.Fatal(b)
			}
			msg = `{"error":{"message":"tool use not supported"}}`
		default:
			t.Fatal("unexpected retry")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(msg)), Header: make(http.Header)}, nil
	})}}
	_, e = client.Complete(ctx, llm.Request{Target: target, Profile: model.Profile, Tools: []map[string]any{{"name": "test"}}})
	if e == nil || attempt != 3 {
		t.Fatal(e, attempt)
	}
	got, e := catalog.Profile(ctx, target)
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(profile(got))
	var decoded any
	_ = json.Unmarshal(encoded, &decoded)
	if !reflect.DeepEqual(decoded, fixture["learnedCapabilities"]) {
		t.Fatal(decoded, fixture["learnedCapabilities"])
	}
	if got.Profile.Temperature == nil || *got.Profile.Temperature {
		t.Fatal("temperature not learned")
	}
	other := target
	other.APIKey = "different"
	got, e = catalog.Profile(ctx, other)
	if e != nil || got.Profile.MaxOutput != 4000 || got.Profile.Tools == nil || !*got.Profile.Tools {
		t.Fatal(got, e)
	}
}
func TestNoLearningFromUnauthorizedOrRedirect(t *testing.T) {
	for _, status := range []int{401, 302} {
		learned := 0
		calls := 0
		client := llm.Client{Learn: func(context.Context, llm.Target, llm.Profile) error { learned++; return nil }, HTTP: &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"temperature not supported; max_tokens must be at most 1500"}}`))}, nil
		})}}
		_, e := client.Complete(context.Background(), llm.Request{Target: llm.Target{Provider: "openrouter", APIKey: "synthetic", Model: "m", BaseURL: "https://synthetic.invalid"}})
		if e == nil || learned != 0 || calls != 1 {
			t.Fatal(status, e, learned, calls)
		}
	}
}
