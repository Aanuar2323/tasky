package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenRouterCatalogProfiles(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer fake" {
			t.Errorf("bad request")
		}
		w.Write([]byte(`{"data":[{"id":"test/free:free","name":"Test","context_length":32768,"top_provider":{"max_completion_tokens":4096},"supported_parameters":["tools","reasoning"],"architecture":{"input_modalities":["text","image"]}}]}`))
	}))
	defer s.Close()
	models, err := ListModels(context.Background(), s.Client(), Target{Provider: "openrouter", BaseURL: s.URL, APIKey: "fake"})
	if err != nil || len(models) != 1 {
		t.Fatalf("models=%+v err=%v", models, err)
	}
	m := models[0]
	if m.ID != "test/free:free" || !m.Vision || !m.IsFree || m.Profile.MaxOutput != 4096 || m.Profile.Temperature == nil || *m.Profile.Temperature || len(m.Profile.ReasoningLevels) != 3 {
		t.Fatalf("model=%+v", m)
	}
}
