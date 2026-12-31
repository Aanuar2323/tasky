// Package providerapi implements provider configuration HTTP contracts. Persistence is injected.
package providerapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

type Dependencies struct {
	Load    func(context.Context) (llm.ProviderConfig, error)
	Save    func(context.Context, llm.ProviderConfig) error
	Env     map[string]string
	HTTP    *http.Client
	List    func(context.Context, llm.Target) ([]llm.Model, error)
	Profile func(context.Context, llm.Target) (llm.Model, error)
	OAuth   OAuth
	Catalog *Catalog
}

// OAuth must supply only sanitized public status and responses (never credentials).
type OAuth interface {
	Ready() bool
	Status() any
	Login(context.Context, map[string]any) (any, error)
	Cancel()
	Logout(context.Context) (bool, error)
	Select(context.Context, string) error
	ClearCatalog()
	Models(context.Context) ([]llm.Model, error)
}
type handler struct {
	d       Dependencies
	mu      sync.Mutex
	catalog *Catalog
}

func newHandler(d Dependencies) *handler {
	catalog := d.Catalog
	if catalog == nil {
		catalog = NewCatalog(d.HTTP, d.List)
	}
	return &handler{d: d, catalog: catalog}
}
func New(d Dependencies) http.Handler { return newHandler(d) }
func (h *handler) Register(m interface{ Handle(string, http.Handler) }) {
	for _, p := range []string{"GET /api/provider", "POST /api/provider", "POST /api/provider/keys", "GET /api/models", "GET /api/status", "POST /api/setup", "PATCH /api/model", "GET /api/chatgpt/status", "POST /api/chatgpt/login", "POST /api/chatgpt/login/cancel", "POST /api/chatgpt/logout", "POST /api/chatgpt/account"} {
		m.Handle(p, h)
	}
}
func Register(m interface{ Handle(string, http.Handler) }, d Dependencies) {
	newHandler(d).Register(m)
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func errOut(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]any{"error": msg})
}
func valid(p string) bool       { return p == "openrouter" || p == "nvidia" || p == "chatgpt" }
func keyProvider(p string) bool { return p == "openrouter" || p == "nvidia" }

var labels = map[string]string{"openrouter": "OpenRouter", "nvidia": "NVIDIA NIM", "chatgpt": "ChatGPT", "none": "Sin proveedor"}

func available(p llm.Providers) map[string]any {
	m := map[string]any{}
	for _, id := range []string{"openrouter", "nvidia", "chatgpt"} {
		m[id] = map[string]any{"label": labels[id], "model": p.Targets[id].Model, "configured": p.Configured[id]}
	}
	return m
}
func (h *handler) ready() bool { return h.d.OAuth != nil && h.d.OAuth.Ready() }
func local(r *http.Request, env map[string]string) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	cfg := []string{}
	star := false
	for _, s := range strings.Split(env["CORS_ORIGIN"], ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			cfg = append(cfg, s)
		}
		star = star || s == "*"
	}
	if len(cfg) > 0 && !star {
		for _, s := range cfg {
			if s == o {
				return true
			}
		}
		return false
	}
	u, e := url.Parse(o)
	return e == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}
func read(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	b, e := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024+1))
	if e != nil {
		errOut(w, 400, "JSON inválido")
		return nil, false
	}
	if len(b) > 10*1024*1024 {
		errOut(w, 413, "Archivo demasiado grande")
		return nil, false
	}
	m := map[string]any{}
	if len(b) > 0 {
		if e = json.Unmarshal(b, &m); e != nil {
			errOut(w, 400, "JSON inválido")
			return nil, false
		}
	}
	return m, true
}
func invalid(w http.ResponseWriter, issues ...string) {
	reply(w, 400, map[string]any{"error": "Datos inválidos", "issues": issues})
}
func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func typed(m map[string]any, k string) bool { _, ok := m[k].(string); return ok }
func profile(m llm.Model) map[string]any {
	levels := make([]map[string]any, 0, len(m.Profile.ReasoningLevels))
	for _, effort := range m.Profile.ReasoningLevels {
		levels = append(levels, map[string]any{"effort": effort})
	}
	var def any
	if m.DefaultReasoningLevel != "" {
		def = m.DefaultReasoningLevel
	}
	return map[string]any{"contextLength": m.ContextLength, "maxOutput": m.Profile.MaxOutput, "tools": m.Profile.Tools, "vision": m.Vision, "reasoning": m.Profile.Reasoning, "reasoningLevels": levels, "defaultReasoningLevel": def}
}
func (h *handler) list(ctx context.Context, p llm.Target) ([]llm.Model, error) {
	if p.Provider == "chatgpt" {
		if h.d.OAuth == nil {
			return nil, &llm.Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión de ChatGPT requerida"}
		}
		return h.d.OAuth.Models(ctx)
	}
	if p.APIKey == "" {
		return nil, &llm.Error{Kind: "unauthorized", Status: 401, Message: "Provider " + p.Provider + " no configurado"}
	}
	return h.catalog.List(ctx, p)
}
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/chatgpt/") {
		h.oauth(w, r)
		return
	}
	if h.d.Load == nil {
		errOut(w, 503, "Configuración no disponible")
		return
	}
	h.mu.Lock()
	locked := true
	defer func() {
		if locked {
			h.mu.Unlock()
		}
	}()
	cfg, e := h.d.Load(r.Context())
	if e != nil {
		errOut(w, 503, "Configuración no disponible")
		return
	}
	p := llm.ResolveProviders(cfg, h.d.Env, h.ready())
	if r.Method == "GET" {
		h.mu.Unlock()
		locked = false
	}
	active := p.Active
	path := r.URL.Path
	switch {
	case path == "/api/provider" && r.Method == "GET":
		reply(w, 200, map[string]any{"providers": available(p), "activeProvider": active})
		return
	case path == "/api/status" && r.Method == "GET":
		var caps any
		target := p.Targets[active]
		if active != "none" && p.Configured[active] {
			m := llm.HeuristicModel(active, target.Model)
			if h.d.Profile != nil {
				if found, e := h.d.Profile(r.Context(), target); e == nil {
					m = found
				}
			} else if active == "openrouter" || active == "nvidia" {
				m, _ = h.catalog.Profile(r.Context(), target)
			} else if active == "chatgpt" && target.Model != "" {
				if list, e := h.list(r.Context(), target); e == nil {
					for _, found := range list {
						if found.ID == target.Model {
							m = found
							break
						}
					}
				}
			}
			caps = profile(m)
		}
		reply(w, 200, map[string]any{"ok": true, "configured": p.Configured[active], "provider": labels[active], "model": target.Model, "providerId": active, "availableProviders": available(p), "openrouterConfigured": p.Configured["openrouter"], "nvidiaConfigured": p.Configured["nvidia"], "chatgptConfigured": p.Configured["chatgpt"], "capabilities": caps})
		return
	case path == "/api/models" && r.Method == "GET":
		id := r.URL.Query().Get("provider")
		if id == "" {
			id = active
		}
		if len(r.URL.Query()["provider"]) > 1 || !valid(id) {
			errOut(w, 400, "Provider inválido o no especificado. Usá ?provider=openrouter|nvidia|chatgpt")
			return
		}
		ms, e := h.list(r.Context(), p.Targets[id])
		if e != nil {
			providerError(w, e, false, id)
			return
		}
		if id != "chatgpt" {
			ms = append([]llm.Model(nil), ms...)
			sort.SliceStable(ms, func(i, j int) bool {
				if ms[i].IsFree != ms[j].IsFree {
					return ms[i].IsFree
				}
				return ms[i].ID < ms[j].ID
			})
		}
		out := make([]any, 0, len(ms))
		for _, m := range ms {
			x := profile(m)
			x["id"] = m.ID
			x["name"] = m.Name
			x["isFree"] = m.IsFree
			if id == "chatgpt" {
				delete(x, "maxOutput")
			}
			out = append(out, x)
		}
		reply(w, 200, map[string]any{"models": out})
		return
	case path == "/api/provider" && r.Method == "POST", path == "/api/provider/keys" && r.Method == "POST", path == "/api/setup" && r.Method == "POST", path == "/api/model" && r.Method == "PATCH":
	default:
		errOut(w, 404, "No encontrado")
		return
	}
	body, ok := read(w, r)
	if !ok {
		return
	}
	id := str(body, "provider")
	key := str(body, "apiKey")
	model := str(body, "model")
	_, provided := body["provider"]
	if issues := validateConfig(path, body); len(issues) > 0 {
		invalid(w, issues...)
		return
	}
	if path == "/api/provider" {
		if !p.Configured[id] {
			msg := "Provider " + id + " no configurado"
			if id == "chatgpt" {
				msg = "Iniciá sesión con ChatGPT antes de usarlo"
			}
			errOut(w, 400, msg)
			return
		}
		cfg.Provider = id
	} else {
		target := id
		if target == "" {
			target = active
		}
		if target == "none" && key != "" {
			target = "openrouter"
		}
		if !valid(target) || target == "chatgpt" && key != "" {
			errOut(w, 500, "Error interno")
			return
		}
		key = strings.TrimSpace(key)
		if key != "" {
			if target == "openrouter" {
				cfg.OpenRouterAPIKey = key
			} else {
				cfg.NvidiaAPIKey = key
			}
		}
		if model != "" && path != "/api/provider/keys" {
			cloned := map[string]string{}
			for k, v := range cfg.Models {
				cloned[k] = v
			}
			cfg.Models = cloned
			cfg.Models[target] = model
		}
		next := llm.ResolveProviders(cfg, h.d.Env, h.ready())
		if active == "none" && next.Configured[target] || path == "/api/setup" && provided && next.Configured[target] {
			cfg.Provider = target
		}
	}
	if h.d.Save == nil || h.d.Save(r.Context(), cfg) != nil {
		errOut(w, 503, "Configuración no disponible")
		return
	}
	out := map[string]any{"ok": true}
	if path == "/api/setup" {
		out["configured"] = true
	}
	if path == "/api/model" {
		out["model"] = model
	}
	reply(w, 200, out)
}
func (h *handler) oauth(w http.ResponseWriter, r *http.Request) {
	if !local(r, h.d.Env) {
		errOut(w, 403, "Origen no permitido")
		return
	}
	if h.d.OAuth == nil {
		errOut(w, 503, "ChatGPT no disponible: OAuth no migrado")
		return
	}
	o := h.d.OAuth
	switch r.Method + " " + r.URL.Path {
	case "GET /api/chatgpt/status":
		reply(w, 200, o.Status())
	case "POST /api/chatgpt/login":
		body, ok := read(w, r)
		if !ok {
			return
		}
		for k, v := range body {
			_, yes := v.(bool)
			if !yes || (k != "newAccount" && k != "reconsent") {
				invalid(w, "Datos de login inválidos")
				return
			}
		}
		o.ClearCatalog()
		v, e := o.Login(r.Context(), body)
		if e != nil {
			providerError(w, e, true, "chatgpt")
			return
		}
		reply(w, 200, v)
	case "POST /api/chatgpt/login/cancel":
		o.Cancel()
		reply(w, 200, map[string]any{"ok": true})
	case "POST /api/chatgpt/logout":
		v, e := o.Logout(r.Context())
		if e != nil {
			providerError(w, e, true, "chatgpt")
			return
		}
		o.ClearCatalog()
		reply(w, 200, map[string]any{"ok": true, "revoked": v})
	case "POST /api/chatgpt/account":
		body, ok := read(w, r)
		if !ok {
			return
		}
		id := str(body, "id")
		if len(body) != 1 || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
			invalid(w, "id: Cuenta inválida")
			return
		}
		if e := o.Select(r.Context(), id); e != nil {
			providerError(w, e, true, "chatgpt")
			return
		}
		o.ClearCatalog()
		reply(w, 200, map[string]any{"ok": true})
	default:
		errOut(w, 404, "No encontrado")
	}
}
func providerError(w http.ResponseWriter, e error, oauth bool, id string) {
	var x *llm.Error
	kind := "unknown"
	msg := "Error al obtener modelos"
	status := 502
	codes := []int{}
	retry := true
	if errors.As(e, &x) {
		kind = x.Kind
		msg = x.Message
		if x.Status != 0 {
			status = x.Status
			codes = append(codes, x.Status)
		}
		retry = x.Retriable
	}
	label, ok := errorLabels[kind]
	if !ok {
		label = errorLabels["unknown"]
	}
	human := map[string]any{"title": label.title, "hint": label.hint, "codes": codes, "retriable": retry || retriableKind(kind)}
	if label.action != "" {
		human["action"] = label.action
	}
	if id == "chatgpt" {
		status = map[string]int{"unauthorized": 401, "payment_required": 402, "forbidden": 403, "moderation": 403, "model_not_found": 404, "not_found": 404, "data_policy": 404, "rate_limited": 429, "payload_too_large": 413, "context_length": 413, "unavailable": 503, "bad_gateway": 503, "server_error": 503, "network": 504, "timeout": 504, "not_configured": 400, "invalid_reasoning": 400, "chatgpt_not_signed_in": 401, "chatgpt_reauth_required": 401, "chatgpt_plan_disabled": 403, "chatgpt_unauthorized": 401, "chatgpt_forbidden": 403, "chatgpt_not_eligible": 403, "chatgpt_usage_limit": 429, "chatgpt_unsupported": 400, "chatgpt_route": 403, "chatgpt_denied": 403, "chatgpt_invalid_client": 502, "interrupted": 502}[kind]
		if status == 0 {
			status = 502
		}
	}
	var publicKind any = kind
	if kind == "unknown" && !oauth {
		publicKind = nil
	}
	out := map[string]any{"error": msg, "kind": publicKind, "errorHuman": human}
	if oauth {
		out["code"] = nil
	}
	reply(w, status, out)
}

type catalogCacheEntry struct {
	models  []llm.Model
	stale   []llm.Model
	err     error
	expires time.Time
}
type Catalog struct {
	mu      sync.Mutex
	entries map[[32]byte]catalogCacheEntry
	fetch   func(context.Context, llm.Target) ([]llm.Model, error)
	learned func(context.Context, llm.Target, []llm.Model) ([]llm.Model, error)
}

// NewCatalog shares bounded credential-scoped catalog metadata between HTTP and chat.
func NewCatalog(client *http.Client, fetch func(context.Context, llm.Target) ([]llm.Model, error)) *Catalog {
	if fetch == nil {
		if client == nil {
			client = http.DefaultClient
		}
		c := *client
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		fetch = func(ctx context.Context, target llm.Target) ([]llm.Model, error) {
			return llm.ListModels(ctx, &c, target)
		}
	}
	return &Catalog{entries: map[[32]byte]catalogCacheEntry{}, fetch: fetch}
}
func cacheKey(target llm.Target) [32]byte {
	return sha256.Sum256([]byte(target.Provider + "\x00" + target.BaseURL + "\x00" + target.APIKey))
}

// SetLearned installs an optional technical profile store; raw cache remains unchanged.
func (c *Catalog) SetLearned(fn func(context.Context, llm.Target, []llm.Model) ([]llm.Model, error)) {
	c.mu.Lock()
	c.learned = fn
	c.mu.Unlock()
}
func (c *Catalog) applyLearned(ctx context.Context, t llm.Target, models []llm.Model) []llm.Model {
	c.mu.Lock()
	fn := c.learned
	c.mu.Unlock()
	if fn != nil && len(models) > 0 {
		if patched, e := fn(ctx, t, models); e == nil && len(patched) == len(models) {
			return patched
		}
	}
	return models
}
func (c *Catalog) List(ctx context.Context, target llm.Target) ([]llm.Model, error) {
	models, e := c.rawList(ctx, target)
	if e == nil {
		models = c.applyLearned(ctx, target, models)
	}
	return models, e
}
func (c *Catalog) rawList(ctx context.Context, target llm.Target) ([]llm.Model, error) {
	key := cacheKey(target)
	c.mu.Lock()
	old := c.entries[key]
	if time.Now().Before(old.expires) {
		c.mu.Unlock()
		return cloneModels(old.models), old.err
	}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	models, err := c.fetch(ctx, target)
	if ctx.Err() != nil {
		return models, err
	}
	ttl := time.Hour
	stale := models
	if err != nil {
		ttl = 2 * time.Minute
		stale = old.stale
	} // Limit retained model count and cache entries; never cache enormous catalogs.
	if len(models) > 10000 {
		return models, err
	}
	c.mu.Lock()
	if len(c.entries) >= 32 {
		for k := range c.entries {
			if k != key {
				delete(c.entries, k)
				break
			}
		}
	}
	c.entries[key] = catalogCacheEntry{models: cloneModels(models), stale: cloneModels(stale), err: err, expires: time.Now().Add(ttl)}
	c.mu.Unlock()
	return models, err
}
func cloneModels(in []llm.Model) []llm.Model {
	out := append([]llm.Model(nil), in...)
	for i := range out {
		out[i].Profile.ReasoningLevels = append([]string(nil), out[i].Profile.ReasoningLevels...)
		if out[i].Profile.Tools != nil {
			x := *out[i].Profile.Tools
			out[i].Profile.Tools = &x
		}
		if out[i].Profile.Temperature != nil {
			x := *out[i].Profile.Temperature
			out[i].Profile.Temperature = &x
		}
	}
	return out
}

// Profile returns current catalog metadata where known, then stale metadata on transient errors, otherwise a heuristic. NVIDIA uses heuristic as in Node.
func (c *Catalog) Profile(ctx context.Context, target llm.Target) (llm.Model, error) {
	if target.Provider == "openrouter" {
		ms, e := c.List(ctx, target)
		if e != nil {
			c.mu.Lock()
			ms = cloneModels(c.entries[cacheKey(target)].stale)
			c.mu.Unlock()
			ms = c.applyLearned(ctx, target, ms)
		}
		for _, m := range ms {
			if m.ID == target.Model {
				return m, nil
			}
		}
	}
	return c.applyLearned(ctx, target, []llm.Model{llm.HeuristicModel(target.Provider, target.Model)})[0], nil
}

func validateConfig(path string, body map[string]any) []string {
	out := []string{}
	checkString := func(key string, min int, msg string, required bool) {
		v, present := body[key]
		if !present && !required {
			return
		}
		s, ok := v.(string)
		if !ok {
			typ := "undefined"
			if present {
				switch v.(type) {
				case nil:
					typ = "null"
				case bool:
					typ = "boolean"
				case float64:
					typ = "number"
				case []any:
					typ = "array"
				default:
					typ = "object"
				}
			}
			out = append(out, key+": Invalid input: expected string, received "+typ)
			return
		}
		if len(utf16.Encode([]rune(s))) < min {
			out = append(out, key+": "+msg)
		}
	}
	checkProvider := func(required, allowChatGPT bool) {
		v, present := body["provider"]
		if !present && !required {
			return
		}
		id, _ := v.(string)
		if (allowChatGPT && valid(id)) || (!allowChatGPT && keyProvider(id)) {
			return
		}
		msg := `provider: Invalid option: expected one of "openrouter"|"nvidia"`
		if allowChatGPT {
			msg += `|"chatgpt"`
		}
		out = append(out, msg)
	}
	switch path {
	case "/api/provider":
		checkProvider(true, true)
	case "/api/provider/keys":
		checkProvider(true, false)
		checkString("apiKey", 1, "API key requerida", true)
	case "/api/setup":
		checkString("apiKey", 10, "API key demasiado corta", true)
		checkString("model", 0, "", false)
		checkProvider(false, false)
	case "/api/model":
		checkString("model", 1, "Modelo requerido", true)
		checkProvider(false, true)
	}
	return out
}
