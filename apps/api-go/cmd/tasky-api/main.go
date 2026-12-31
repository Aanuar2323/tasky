// Tasky Go is an opt-in legacy backend pilot. Do not expose its unauthenticated
// routes publicly or connect it to production data before parity review.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Aanuar2323/tasky/apps/api-go/internal/chat"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/httpapi"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/project"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/providerapi"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/runtimeconfig"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
)

type settings struct {
	Experimental, OAuthExperimental                                                              bool
	OAuthDirectory                                                                               string
	StorageMode, SupabaseURL, SupabaseKey, StorageRoot, CacheParent, CLIPath, Python, Bind, Port string
	Origins                                                                                      []string
	RateLimit, AIRateLimit                                                                       int
	DocTimeout                                                                                   time.Duration
	Env                                                                                          map[string]string
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func number(key string, fallback int) int {
	n, e := strconv.Atoi(os.Getenv(key))
	if e != nil || n <= 0 {
		return fallback
	}
	return n
}
func environment() (settings, error) {
	wd, e := os.Getwd()
	if e != nil {
		return settings{}, e
	}
	// Local developer command runs from apps/api-go.
	root, e := runtimeconfig.StorageRoot(os.Getenv("STORAGE_ROOT"), wd)
	if e != nil {
		return settings{}, e
	}
	origins := envOr("CORS_ORIGIN", "")
	if origins == "" {
		if os.Getenv("NODE_ENV") == "production" {
			origins = "https://midominio.com"
		} else {
			origins = "http://localhost:3000,http://127.0.0.1:3000"
		}
	}
	var allowed []string
	for _, o := range strings.Split(origins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			allowed = append(allowed, o)
		}
	}
	if len(allowed) == 0 {
		return settings{}, errors.New("CORS_ORIGIN inválido")
	}
	return settings{Experimental: os.Getenv("TASKY_GO_EXPERIMENTAL") == "1", OAuthExperimental: os.Getenv("TASKY_GO_CHATGPT_EXPERIMENTAL") == "1", OAuthDirectory: os.Getenv("TASKY_GO_CHATGPT_CREDENTIALS_DIR"), StorageMode: os.Getenv("TASKY_CHAT_STORAGE"), SupabaseURL: os.Getenv("TASKY_SUPABASE_URL"), SupabaseKey: os.Getenv("TASKY_SUPABASE_SECRET_KEY"), StorageRoot: root, CacheParent: os.Getenv("TASKY_WORKSPACE_CACHE"), CLIPath: envOr("TASKY_DOCENGINE_CLI", filepath.Join(wd, "..", "api", "docengine", "cli.py")), Python: envOr("PYTHON_BIN", "python3"), Bind: envOr("TASKY_API_BIND_HOST", "127.0.0.1"), Port: envOr("PORT", "8787"), Origins: allowed, RateLimit: number("RATE_LIMIT_MAX", 600), AIRateLimit: number("AI_RATE_LIMIT_MAX", 120), DocTimeout: time.Duration(number("DOCENGINE_TIMEOUT_MS", 90000)) * time.Millisecond, Env: runtimeconfig.Environment(os.Getenv)}, nil
}

func buildHandler(ctx context.Context, c settings, dbClient *http.Client) (http.Handler, func(), error) {
	fail := func(e error) (http.Handler, func(), error) { return nil, nil, e }
	if !c.Experimental {
		return fail(errors.New("Tasky Go experimental: activar explícitamente TASKY_GO_EXPERIMENTAL=1 en un entorno desechable"))
	}
	if c.StorageMode != "supabase" {
		return fail(errors.New("TASKY_CHAT_STORAGE=supabase es obligatorio"))
	}
	if c.Bind != "127.0.0.1" && c.Bind != "::1" {
		return fail(errors.New("El piloto Go sin autenticación sólo permite loopback"))
	}
	if st, e := os.Stat(c.CLIPath); e != nil || !st.Mode().IsRegular() {
		return fail(errors.New("Motor Python no disponible"))
	}
	if c.CacheParent != "" {
		// Never reuse or delete a user-supplied directory. Create a private child.
		st, e := os.Lstat(c.CacheParent)
		if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fail(errors.New("Directorio padre de caché inválido"))
		}
	}
	r, e := storage.NewRemote(storage.Config{URL: c.SupabaseURL, Key: c.SupabaseKey, Client: dbClient, OrganizationID: 1})
	if e != nil {
		return fail(e)
	}
	workspace, e := storage.NewWorkspace(r)
	if e != nil {
		return fail(e)
	}
	cache, e := os.MkdirTemp(c.CacheParent, "tasky-go-")
	if e != nil {
		return fail(errors.New("No se pudo crear caché privado"))
	}
	cleanup := func() { _ = os.RemoveAll(cache) }
	if e = workspace.Hydrate(ctx, cache); e != nil {
		cleanup()
		return fail(errors.New("No se pudo inicializar el workspace remoto"))
	}
	store := runtimeconfig.NewStore(c.StorageRoot)
	docs := docengine.Client{Python: c.Python, CLIPath: c.CLIPath, Timeout: c.DocTimeout}
	server := httpapi.New(httpapi.Config{Origins: c.Origins, RateLimit: c.RateLimit, AIRateLimit: c.AIRateLimit})
	p := &project.Handler{Remote: r, Workspace: workspace, Cache: cache, Docs: docs}
	p.Register(server)
	catalog := providerapi.NewCatalog(nil, nil)
	catalog.SetLearned(store.ApplyLearnedModels)
	var manager *llm.LocalOAuthManager
	var oauth providerapi.OAuth
	if c.OAuthExperimental {
		// Deliberately separate from Node credentials. Never use the identity V2 handlers.
		dir := c.OAuthDirectory
		if dir == "" {
			dir = filepath.Join(c.StorageRoot, "credentials", "chatgpt-go-pilot")
		}
		manager, e = llm.NewLocalOAuthManager(llm.LocalOAuthOptions{Directory: dir})
		if e != nil {
			cleanup()
			return fail(errors.New("No se pudo inicializar OAuth experimental"))
		}
		oauth = manager
	}
	client := &llm.Client{OAuth: manager, Learn: store.Learn}
	profile := func(ctx context.Context, t llm.Target) (llm.Model, error) {
		if t.Provider == "chatgpt" {
			return client.ProfileFor(ctx, t)
		}
		return catalog.Profile(ctx, t)
	}
	providerapi.Register(server, providerapi.Dependencies{Load: store.Load, Save: store.Save, Env: c.Env, Catalog: catalog, OAuth: oauth, Profile: profile})
	lifecycle, stop := context.WithCancel(ctx)
	chatHandler := &chat.Handler{Remote: r, Workspace: workspace, Cache: cache, Docs: docs, Client: client, Lock: p.LockProject, Lifecycle: lifecycle, AllowChatGPT: c.OAuthExperimental, Target: func(ctx context.Context) (llm.Target, llm.Model, error) {
		cfg, e := store.Load(ctx)
		if e != nil {
			return llm.Target{}, llm.Model{}, e
		}
		providers := llm.ResolveProviders(cfg, c.Env, manager != nil && manager.Ready())
		if providers.Active == "none" {
			return llm.Target{}, llm.Model{}, errors.New("provider not configured")
		}
		target := providers.Targets[providers.Active]
		model, e := profile(ctx, target)
		return target, model, e
	}}

	chatHandler.Register(server)
	return localBoundary(server.Handler(), c.Origins), func() {
		stop()
		chatHandler.WaitCompactions()
		if manager != nil {
			_ = manager.Close()
		}
		cleanup()
	}, nil
}

// Restrict browser-origin access and DNS rebinding in the unauthenticated lab.
// Native local clients without an Origin retain the legacy API contract.
func localBoundary(next http.Handler, origins []string) http.Handler {
	allowed := map[string]bool{}
	for _, o := range origins {
		u, e := url.Parse(o)
		if e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && localHost(u.Hostname()) {
			allowed[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, e := net.SplitHostPort(host); e == nil {
			host = h
		}
		origin := r.Header.Get("Origin")
		if !localHost(host) || (origin != "" && !allowed[origin]) {
			httpapi.WriteJSON(w, 403, map[string]string{"error": "Origen local requerido"})
			return
		}
		next.ServeHTTP(w, r)
	})
}
func localHost(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "::1" }

func run() error {
	c, e := environment()
	if e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	h, cleanup, e := buildHandler(ctx, c, nil)
	if e != nil {
		return e
	}
	defer cleanup()
	s := &http.Server{Addr: net.JoinHostPort(c.Bind, c.Port), Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe() }()
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if e := s.Shutdown(shutdown); e != nil {
			_ = s.Close()
			return e
		}
		return nil
	}
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
