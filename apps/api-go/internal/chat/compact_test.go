package chat

import (
	"context"
	"encoding/json"
	cx "github.com/Aanuar2323/tasky/apps/api-go/internal/context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
)

func TestCompactionPrefix(t *testing.T) {
	for _, tc := range []struct {
		name             string
		stale, cancelled bool
		want             int
	}{{"fresh", false, false, 1}, {"truncated", true, false, 0}, {"shutdown", false, true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			saves := 0
			providerCalls := 0
			entry := Object{"id": "old", "role": "user", "content": "old text", "ts": float64(1000)}
			db := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/rest/v1/rpc/leerCatalogoProyecto":
					io.WriteString(w, `{"areas":[{"id":"a","name":"Area","chats":[{"id":"c","name":"Chat"}]}],"activeAreaId":"a","projectName":"P"}`)
				case "/rest/v1/rpc/historialLeer":
					entries := []Object{entry}
					if tc.stale {
						entries = []Object{}
					}
					json.NewEncoder(w).Encode(Object{"entries": entries, "summary": nil})
				case "/rest/v1/rpc/historialGuardarResumen":
					saves++
					var raw Object
					_ = json.NewDecoder(r.Body).Decode(&raw)
					if obj(raw["p_summary"])["text"] != "Resumen sintético" {
						t.Error(raw)
					}
					io.WriteString(w, "true")
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					http.Error(w, "bad", 500)
				}
			}))
			defer db.Close()
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				providerCalls++
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"choices":[{"message":{"content":"Resumen sintético"},"finish_reason":"stop"}]}`)
			}))
			defer provider.Close()
			remote, e := storage.NewRemote(storage.Config{URL: db.URL, Key: "sb_secret_test", Client: db.Client(), OrganizationID: 1})
			if e != nil {
				t.Fatal(e)
			}
			ws, e := storage.NewWorkspace(testWS{})
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			var mu sync.Mutex
			h := &Handler{Remote: remote, Workspace: ws, Cache: t.TempDir(), Client: &llm.Client{HTTP: provider.Client()}, Lifecycle: ctx, Lock: func(id string) func() {
				if id != "p" {
					t.Error(id)
				}
				mu.Lock()
				return mu.Unlock
			}}
			d := legacyDeps{h: h, root: filepath.Join(h.Cache, "p"), dropped: []cx.Message{{Role: "user", Content: "old text", ID: "old", TS: float64(1000)}}, target: llm.Target{Provider: "openrouter", BaseURL: provider.URL, APIKey: "test", Model: "m"}}
			d.compact(TurnRequest{Project: "p", Area: "a", Chat: "c"})
			if saves != tc.want {
				t.Fatalf("saves=%d want %d", saves, tc.want)
			}
			if tc.cancelled && providerCalls != 0 {
				t.Fatal("provider called after cancellation")
			}
		})
	}
}
