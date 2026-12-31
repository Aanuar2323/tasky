package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Aanuar2323/tasky/apps/api-go/internal/chat"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/project"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/providerapi"
	"strings"
	"sync"
	"testing"
)

func TestExperimentalStartup(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "cli.py")
	if err := os.WriteFile(cli, []byte("# test only"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	db := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/rest/v1/rpc/tasky_chat_archivos_listar" {
			t.Errorf("Unexpected DB call %s", r.URL.Path)
			http.Error(w, "unexpected", 500)
			return
		}
		if r.Header.Get("apikey") != "sb_secret_fixture" {
			t.Error("unexpected credentials")
		}
		io.WriteString(w, "[]")
	}))
	defer db.Close()
	cfg := settings{Experimental: true, StorageMode: "supabase", SupabaseURL: db.URL, SupabaseKey: "sb_secret_fixture", StorageRoot: root, CacheParent: root, CLIPath: cli, Bind: "127.0.0.1", Port: "8787"}
	cfg.Experimental = false
	if _, _, err := buildHandler(context.Background(), cfg, db.Client()); err == nil {
		t.Fatal("must require opt-in")
	}
	cfg.Experimental = true
	cfg.StorageMode = "local"
	if _, _, err := buildHandler(context.Background(), cfg, db.Client()); err == nil {
		t.Fatal("must reject local mode")
	}
	cfg.StorageMode = "supabase"
	if calls != 0 {
		t.Fatal("unexpected database access")
	}
	h, cleanup, err := buildHandler(context.Background(), cfg, db.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, tc := range []struct {
		method, path, body string
		code               int
	}{
		{"GET", "/health", "", 200},
		{"GET", "/api/provider", "", 200},
		{"POST", "/api/projects/bad.id/chat", "{}", 400},
		{"GET", "/api/projects/p/chatlog", "", 400},
		{"GET", "/unknown", "", 404},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8787"+tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("%s %s: status %d want %d (%s)", tc.method, tc.path, w.Code, tc.code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Errorf("DB calls %d", calls)
	}
}

func TestPilotLocalBrowserBoundary(t *testing.T) {
	h := localBoundary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), []string{"http://localhost:3000"})
	for _, tc := range []struct {
		host, origin string
		status       int
	}{
		{"localhost:8787", "http://localhost:3000", 204},
		{"127.0.0.1:8787", "", 204},
		{"[::1]:8787", "", 204},
		{"evil.example:8787", "", 403},
		{"127.0.0.1:8787", "https://evil.example", 403},
		{"127.0.0.1:8787", "null", 403},
	} {
		r := httptest.NewRequest("POST", "http://localhost:8787/api/provider", nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s = %d, want %d", tc.host, tc.origin, w.Code, tc.status)
		}
	}
}

func TestIntegratedChatLifecycle(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "cli.py")
	if e := os.WriteFile(cli, []byte("# synthetic"), 0600); e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	var entries []map[string]any
	var providerCalls, catalogCalls int
	db := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/rest/v1/rpc/tasky_chat_archivos_listar":
			io.WriteString(w, `[{"projectId":"p","manifest":{}}]`)
		case "/rest/v1/rpc/leerCatalogoProyecto":
			io.WriteString(w, `{"areas":[{"id":"a","name":"Area","chats":[{"id":"c","name":"Chat"}]}],"activeAreaId":"a","projectName":"P"}`)
		case "/rest/v1/rpc/historialLeer":
			if entries == nil {
				io.WriteString(w, `{"entries":[],"summary":null}`)
			} else {
				json.NewEncoder(w).Encode(map[string]any{"entries": entries, "summary": nil})
			}
		case "/rest/v1/rpc/historialAnexar":
			var input struct {
				Entry map[string]any `json:"p_entry"`
			}
			if e := json.NewDecoder(r.Body).Decode(&input); e != nil {
				t.Error(e)
			}
			entries = append(entries, input.Entry)
			io.WriteString(w, "true")
		case "/rest/v1/rpc/tasky_chat_archivos_guardar":
			io.WriteString(w, `"saved"`)
		default:
			if strings.HasPrefix(r.URL.Path, "/storage/v1/object/tasky-private-workspace/p/") {
				io.WriteString(w, `{}`)
			} else {
				t.Errorf("Unexpected mock route: %s", r.URL.Path)
				http.Error(w, "unexpected", 500)
			}
		}
	}))
	defer db.Close()
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer synthetic-key" {
			t.Error("wrong provider auth")
		}
		switch r.URL.Path {
		case "/models":
			catalogCalls++
			io.WriteString(w, `{"data":[{"id":"m","name":"Synthetic","context_length":32768}]}`)
		case "/chat/completions":
			providerCalls++
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Respuesta\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			t.Errorf("unexpected provider route %s", r.URL.Path)
			http.Error(w, "unexpected", 500)
		}
	}))
	defer ai.Close()
	cfg := settings{Experimental: true, StorageMode: "supabase", SupabaseURL: db.URL, SupabaseKey: "sb_secret_fixture", StorageRoot: root, CacheParent: root, CLIPath: cli, Bind: "127.0.0.1", Port: "8787", Origins: []string{"http://localhost:3000"}, Env: map[string]string{"OPENROUTER_API_KEY": "synthetic-key", "OPENROUTER_MODEL": "m", "OPENROUTER_BASE_URL": ai.URL}}
	h, cleanup, e := buildHandler(context.Background(), cfg, db.Client())
	if e != nil {
		t.Fatal(e)
	}
	defer cleanup()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:8787"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://localhost:3000")
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := request("GET", "/api/status", "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
	w = request("POST", "/api/projects/p/chat", `{"areaId":"a","chatId":"c","message":"Hola"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Respuesta") {
		t.Fatalf("chat %d %s", w.Code, w.Body.String())
	}
	w = request("GET", "/api/projects/p/chatlog?areaId=a&chatId=c", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Respuesta") {
		t.Fatalf("chatlog %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(entries) != 2 || providerCalls != 1 || catalogCalls != 1 {
		t.Fatalf("entries=%d provider=%d catalog=%d", len(entries), providerCalls, catalogCalls)
	}
}

func TestOAuthPilotExplicit(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "cli.py")
	if e := os.WriteFile(cli, []byte("# synthetic"), 0600); e != nil {
		t.Fatal(e)
	}
	db := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/v1/rpc/tasky_chat_archivos_listar" {
			t.Error("unexpected fixture call")
		}
		io.WriteString(w, "[]")
	}))
	defer db.Close()
	cfg := settings{Experimental: true, StorageMode: "supabase", SupabaseURL: db.URL, SupabaseKey: "sb_secret_fixture", StorageRoot: root, CacheParent: root, CLIPath: cli, Bind: "127.0.0.1", Port: "8787", OAuthDirectory: filepath.Join(root, "oauth-go")}
	for _, enabled := range []bool{false, true} {
		cfg.OAuthExperimental = enabled
		h, cleanup, e := buildHandler(context.Background(), cfg, db.Client())
		if e != nil {
			t.Fatal(e)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost:8787/api/chatgpt/status", nil))
		cleanup()
		if !enabled {
			if w.Code != 503 {
				t.Fatalf("disabled=%d", w.Code)
			}
			if _, e := os.Stat(cfg.OAuthDirectory); !os.IsNotExist(e) {
				t.Fatal("disabled created credentials")
			}
			continue
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"signedIn":false`) || strings.Contains(w.Body.String(), "access_token") {
			t.Fatalf("enabled %d %s", w.Code, w.Body.String())
		}
	}
}

type routeRecorder map[string]bool

func (r routeRecorder) Handle(pattern string, _ http.Handler) { r[pattern] = true }
func TestLegacyRouteInventory(t *testing.T) {
	source, e := os.ReadFile("../../../api/src/index.js")
	if e != nil {
		t.Fatal(e)
	}
	node := regexp.MustCompile(`app\.(get|post|put|patch|delete)\('([^']+)'`)
	actual := routeRecorder{"GET /health": true}
	(&project.Handler{}).Register(actual)
	providerapi.Register(actual, providerapi.Dependencies{})
	(&chat.Handler{}).Register(actual)
	expected := map[string]bool{}
	for _, m := range node.FindAllStringSubmatch(string(source), -1) {
		p := strings.ReplaceAll(m[2], ":id", "{id}")
		expected[strings.ToUpper(m[1])+" "+p] = true
	}
	if len(expected) < 30 {
		t.Fatal("invalid reference route inventory")
	}
	for p := range expected {
		if !actual[p] {
			t.Errorf("missing Go route %s", p)
		}
	}
	for p := range actual {
		if !expected[p] {
			t.Errorf("unexpected Go route %s", p)
		}
	}
	t.Logf("registered %d legacy method/path pairs", len(expected))
}
