package llm

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LocalOAuthManager is restricted to the legacy single-user local instance.
// It MUST NOT be shared by Tasky's multi-user V2 runtime.
type LocalOAuthOptions struct {
	Directory     string
	Containerized bool
	HTTP          *http.Client
	DiscoveryURL  string
	AllowLoopback bool
	APIBaseURL    string
}
type LocalOAuthManager struct {
	mu         sync.Mutex
	refreshMu  sync.Mutex
	opts       LocalOAuthOptions
	callback   *OAuthCallback
	status     string
	records    map[string]OAuthRecord
	active     string
	lockFile   *os.File
	closeOnce  sync.Once
	closed     bool
	catalogKey string
	catalogAt  time.Time
	catalog    []Model
}

func NewLocalOAuthManager(o LocalOAuthOptions) (*LocalOAuthManager, error) {
	if o.Directory == "" {
		return nil, errors.New("credential directory required")
	}
	if os.Getenv("TASKY_IN_DOCKER") == "1" {
		o.Containerized = true
	} else if !o.AllowLoopback {
		if _, err := os.Stat("/.dockerenv"); err == nil {
			o.Containerized = true
		} else if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
			c := strings.ToLower(string(data))
			if strings.Contains(c, "docker") || strings.Contains(c, "kubepods") || strings.Contains(c, "containerd") || strings.Contains(c, "libpod") {
				o.Containerized = true
			}
		}
	}
	// Operator opt-in is only intended for a local container using host networking.
	if os.Getenv("TASKY_CHATGPT_ALLOW_CONTAINER") == "1" {
		o.Containerized = false
	}
	if err := privateDirectory(o.Directory, true); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(o.Directory, "manager.lock")
	if err := privateFile(lockPath, true); err != nil {
		return nil, err
	}
	lock, err := lockCredentialDirectory(lockPath)
	if err != nil {
		return nil, errors.New("otro proceso usa las credenciales de ChatGPT")
	}
	m := &LocalOAuthManager{opts: o, status: "idle", records: map[string]OAuthRecord{}, lockFile: lock}
	accountsPath := filepath.Join(o.Directory, "accounts")
	if err := checkNoLinks(accountsPath); err != nil {
		unlockCredentialDirectory(lock)
		return nil, err
	}
	if _, err := os.Lstat(accountsPath); err == nil {
		if err := privateDirectory(accountsPath, false); err != nil {
			unlockCredentialDirectory(lock)
			return nil, err
		}
	}
	entries, err := os.ReadDir(accountsPath)
	if err != nil && !os.IsNotExist(err) {
		unlockCredentialDirectory(lock)
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(o.Directory, "accounts", entry.Name())
		if err := privateFile(path, false); err != nil {
			unlockCredentialDirectory(lock)
			return nil, err
		}
		raw, err := secureReadPrivate(path)
		if err != nil {
			continue
		}
		var rec OAuthRecord
		if json.Unmarshal(raw, &rec) == nil && rec.ClientID != "" && entry.Name() == recordName(rec.ClientID) {
			m.records[rec.ClientID] = rec
		}
	}
	activePath := filepath.Join(o.Directory, "active.json")
	if err := privateFile(activePath, true); err != nil {
		unlockCredentialDirectory(lock)
		return nil, err
	}
	raw, err := secureReadPrivate(activePath)
	if err == nil {
		var active struct {
			ClientID string `json:"client_id"`
		}
		if json.Unmarshal(raw, &active) == nil {
			if _, ok := m.records[active.ClientID]; ok {
				m.active = active.ClientID
			}
		}
	}
	return m, nil
}
func (m *LocalOAuthManager) Ready() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	r := m.records[m.active]
	return r.AccessToken != "" && !r.ReauthRequired && contains(r.Scopes, "chatgpt.tokens.use.direct")
}
func (m *LocalOAuthManager) Status() any {
	m.mu.Lock()
	defer m.mu.Unlock()
	var reason any
	if m.opts.Containerized {
		reason = "container"
	}
	rec, has := m.records[m.active]
	signed := has && rec.AccessToken != "" && !rec.ReauthRequired
	var email, id any
	if has {
		email = rec.Email
		id = accountID(rec.ClientID)
	}
	accounts := make([]any, 0, len(m.records))
	keys := make([]string, 0, len(m.records))
	for k := range m.records {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := m.records[k]
		accounts = append(accounts, map[string]any{"id": accountID(k), "label": r.Email, "email": r.Email, "active": k == m.active, "signedIn": r.AccessToken != "" && !r.ReauthRequired})
	}
	login := map[string]any{"state": m.status}
	if m.status == "error" {
		login["code"] = "login_failed"
		login["message"] = "No se pudo iniciar sesión. Intentá de nuevo."
	}
	if m.status == "success" {
		login["planUsage"] = signed && contains(rec.Scopes, "chatgpt.tokens.use.direct")
	}
	return map[string]any{"available": !m.opts.Containerized, "unavailableReason": reason, "signedIn": signed, "planUsage": signed && contains(rec.Scopes, "chatgpt.tokens.use.direct"), "reauthRequired": rec.ReauthRequired, "email": email, "accountId": id, "accounts": accounts, "login": login}
}
func (m *LocalOAuthManager) Login(ctx context.Context, options map[string]any) (any, error) {
	if m.opts.Containerized {
		return nil, &Error{Kind: "chatgpt_forbidden", Status: 409, Message: "Iniciar sesión requiere ejecutar Tasky fuera de Docker"}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.Cancel()
	attempt, err := NewOAuthAttempt()
	if err != nil {
		return nil, err
	}
	cb, err := StartLoopbackCallback(attempt.State)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cb.Close()
		return nil, errors.New("gestor cerrado")
	}
	var saved OAuthRecord
	if options == nil || options["newAccount"] != true {
		saved = m.records[m.active]
	}
	var hostRecord struct {
		HostID string `json:"ext_agent_host_id"`
	}
	hostPath := filepath.Join(m.opts.Directory, "host.json")
	if err := privateFile(hostPath, true); err != nil {
		m.mu.Unlock()
		cb.Close()
		return nil, err
	}
	raw, _ := secureReadPrivate(hostPath)
	_ = json.Unmarshal(raw, &hostRecord)
	host := hostRecord.HostID
	if host == "" {
		host = saved.HostID
		if host == "" {
			host = attempt.State
		}
		if err := atomicJSON(filepath.Join(m.opts.Directory, "host.json"), map[string]string{"ext_agent_host_id": host}); err != nil {
			m.mu.Unlock()
			cb.Close()
			return nil, err
		}
	}
	m.callback = cb
	m.status = "pending"
	m.mu.Unlock()
	params := url.Values{"response_type": {"code"}, "redirect_uri": {cb.URL()}, "scope": {"openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"}, "resource": {"https://api.openai.com/v1"}, "state": {attempt.State}, "nonce": {attempt.Nonce}, "code_challenge_method": {"S256"}, "code_challenge": {attempt.Challenge}, "ext_agent_host_id": {host}}
	if saved.ClientID == "" {
		params.Set("client_id", "dynamic_agent_client")
		params.Set("agent_name_hint", "Tasky")
	} else {
		params.Set("client_id", saved.ClientID)
		if saved.Email != "" {
			params.Set("login_hint", saved.Email)
		}
		if options["reconsent"] == true {
			params.Set("prompt", "consent")
		}
	}
	go m.completeLogin(cb, attempt, saved, host)
	return map[string]any{"status": "pending", "opened": false, "authorizeUrl": "https://auth.openai.com/api/accounts/authorize?" + params.Encode()}, nil
}
func (m *LocalOAuthManager) completeLogin(cb *OAuthCallback, attempt OAuthAttempt, saved OAuthRecord, host string) {
	defer cb.Close()
	var result OAuthCallbackResult
	select {
	case result = <-cb.Result:
	case <-cb.Done():
		return
	case <-time.After(10 * time.Minute):
		m.failLogin(cb)
		return
	}
	if result.Error != "" || result.Code == "" {
		m.failLogin(cb)
		return
	}
	clientID := result.ClientID
	if saved.ClientID != "" {
		if clientID != "" && clientID != saved.ClientID {
			m.failLogin(cb)
			return
		}
		clientID = saved.ClientID
	}
	if clientID == "dynamic_agent_client" || !regexp.MustCompile(`^[A-Za-z0-9._-]{3,128}$`).MatchString(clientID) {
		m.failLogin(cb)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	discovery := m.opts.DiscoveryURL
	if discovery == "" {
		discovery = "https://auth.openai.com/.well-known/openid-configuration"
	}
	meta, err := FetchOAuthMetadata(ctx, m.opts.HTTP, discovery, "https://auth.openai.com")
	if err != nil {
		m.failLogin(cb)
		return
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {result.Code}, "code_verifier": {attempt.Verifier}, "redirect_uri": {cb.URL()}, "resource": {"https://api.openai.com/v1"}}
	tokens, err := ExchangeOAuthToken(ctx, m.opts.HTTP, meta.TokenEndpoint, form, m.opts.AllowLoopback)
	if err != nil {
		m.failLogin(cb)
		return
	}
	parts := strings.Split(tokens.IDToken, ".")
	if len(parts) != 3 {
		m.failLogin(cb)
		return
	}
	h, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		m.failLogin(cb)
		return
	}
	var header struct{ Alg, Kid string }
	if json.Unmarshal(h, &header) != nil {
		m.failLogin(cb)
		return
	}
	key, err := FetchJWKSKey(ctx, m.opts.HTTP, meta.JWKSURI, header.Kid, header.Alg, m.opts.AllowLoopback)
	if err != nil {
		m.failLogin(cb)
		return
	}
	claims, err := VerifyIDToken(tokens.IDToken, key, "https://auth.openai.com", clientID, attempt.Nonce, time.Now())
	if err != nil {
		m.failLogin(cb)
		return
	}
	subject, _ := claims["sub"].(string)
	if saved.Subject != "" && saved.Subject != subject {
		m.failLogin(cb)
		return
	}
	scopes := strings.Fields(strings.ReplaceAll(tokens.Scope, "+", " "))
	if len(scopes) == 0 {
		scopes = strings.Fields(strings.ReplaceAll(result.Scope, "+", " "))
	}
	email, _ := claims["email"].(string)
	expiry := tokens.ExpiresIn
	if expiry <= 0 {
		expiry = 3600
	}
	rec := OAuthRecord{ClientID: clientID, HostID: host, Subject: subject, Email: email, AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken, IDToken: tokens.IDToken, Scopes: scopes, ExpiresIn: expiry, SavedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.callback != cb {
		return
	}
	if err = atomicJSON(filepath.Join(m.opts.Directory, "accounts", recordName(clientID)), rec); err != nil {
		m.status = "error"
		m.callback = nil
		return
	}
	if err = atomicJSON(filepath.Join(m.opts.Directory, "active.json"), map[string]string{"client_id": clientID}); err != nil {
		m.status = "error"
		m.callback = nil
		return
	}
	m.records[clientID] = rec
	m.active = clientID
	m.catalog = nil
	m.callback = nil
	m.status = "success"
}
func (m *LocalOAuthManager) failLogin(cb *OAuthCallback) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.callback == cb {
		m.status = "error"
		m.callback = nil
	}
}
func (m *LocalOAuthManager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.callback != nil {
		m.callback.Close()
		m.callback = nil
	}
	m.status = "idle"
}
func (m *LocalOAuthManager) Logout(ctx context.Context) (bool, error) {
	m.Cancel()
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.mu.Lock()
	rec, ok := m.records[m.active]
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return false, errors.New("gestor cerrado")
	}
	if !ok {
		return false, nil
	}
	revoked := false
	if rec.RefreshToken != "" {
		discovery := m.opts.DiscoveryURL
		if discovery == "" {
			discovery = "https://auth.openai.com/.well-known/openid-configuration"
		}
		if meta, err := FetchOAuthMetadata(ctx, m.opts.HTTP, discovery, "https://auth.openai.com"); err == nil && meta.RevocationEndpoint != "" {
			for attempt := 0; attempt < 3; attempt++ {
				e := RevokeOAuthToken(ctx, m.opts.HTTP, meta.RevocationEndpoint, rec.ClientID, rec.RefreshToken, m.opts.AllowLoopback)
				if e == nil {
					revoked = true
					break
				}
				typed, ok := e.(*Error)
				if !ok || !typed.Retriable || attempt == 2 {
					break
				}
				if retryWait(ctx, attempt, 500) != nil {
					break
				}
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.records[rec.ClientID]
	current.AccessToken = ""
	current.RefreshToken = ""
	current.IDToken = ""
	current.ReauthRequired = false
	if err := atomicJSON(filepath.Join(m.opts.Directory, "accounts", recordName(rec.ClientID)), current); err != nil {
		return revoked, err
	}
	m.records[rec.ClientID] = current
	m.catalog = nil
	return revoked, nil
}
func (m *LocalOAuthManager) Select(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("gestor cerrado")
	}
	for key := range m.records {
		if accountID(key) == id {
			if err := atomicJSON(filepath.Join(m.opts.Directory, "active.json"), map[string]string{"client_id": key}); err != nil {
				return err
			}
			m.active = key
			m.catalog = nil
			return nil
		}
	}
	return errors.New("cuenta no disponible")
}
func (m *LocalOAuthManager) ClearCatalog() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.catalogKey = ""
	m.catalog = nil
	m.catalogAt = time.Time{}
}
func (m *LocalOAuthManager) Models(ctx context.Context) ([]Model, error) {
	m.mu.Lock()
	key := m.active
	m.mu.Unlock()
	token, err := m.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.active != key {
		m.mu.Unlock()
		return nil, &Error{Kind: "chatgpt_not_signed_in", Message: "Cuenta cambió"}
	}
	if m.catalogKey == key && time.Since(m.catalogAt) < time.Hour && m.catalog != nil {
		out := cloneModels(m.catalog)
		m.mu.Unlock()
		return out, nil
	}
	m.mu.Unlock()
	models, err := m.modelsWithToken(ctx, token, true)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != key {
		return nil, &Error{Kind: "chatgpt_not_signed_in", Message: "Cuenta cambió"}
	}
	m.catalogKey = key
	m.catalogAt = time.Now()
	m.catalog = cloneModels(models)
	return models, nil
}
func (m *LocalOAuthManager) modelsWithToken(ctx context.Context, token string, retry bool) ([]Model, error) {
	base := m.opts.APIBaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if !trustedResponsesURL(base) {
		return nil, &Error{Kind: "chatgpt_route", Message: "Ruta no permitida"}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := m.opts.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := safe.Do(req)
	if err != nil {
		return nil, &Error{Kind: "network", Message: "No se pudo obtener catálogo", Retriable: true}
	}
	defer res.Body.Close()
	if res.StatusCode == 401 && retry {
		newToken, e := m.AccessTokenAfter401(ctx, token)
		if e != nil {
			return nil, e
		}
		return m.modelsWithToken(ctx, newToken, false)
	}
	if res.StatusCode != 200 {
		return nil, &Error{Kind: classify(res.StatusCode, ""), Status: res.StatusCode, Message: "No se pudo obtener catálogo"}
	}
	var doc struct {
		Models []struct {
			Slug            string
			DisplayName     string `json:"display_name"`
			Visibility      string
			InputModalities []string `json:"input_modalities"`
			ContextWindow   int      `json:"context_window"`
			MaxContext      int      `json:"max_context_window"`
			Levels          []any    `json:"supported_reasoning_levels"`
			Default         string   `json:"default_reasoning_level"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc) != nil || doc.Models == nil {
		return nil, &Error{Kind: "bad_gateway", Message: "Catálogo inválido"}
	}
	out := []Model{}
	for _, v := range doc.Models {
		if v.Slug == "" || v.Visibility != "list" {
			continue
		}
		name := v.DisplayName
		if name == "" {
			name = v.Slug
		}
		levels := []string{}
		for _, raw := range v.Levels {
			var effort string
			switch item := raw.(type) {
			case string:
				effort = item
			case map[string]any:
				effort, _ = item["effort"].(string)
			}
			if regexp.MustCompile(`^[\w-]{1,32}$`).MatchString(effort) && !contains(levels, effort) {
				levels = append(levels, effort)
			}
		}
		def := v.Default
		if !contains(levels, def) {
			def = ""
		}
		contextLength := v.ContextWindow
		if contextLength <= 0 {
			contextLength = v.MaxContext
		}
		out = append(out, Model{ID: v.Slug, Name: name, Provider: "chatgpt", Source: "catalog", ContextLength: contextLength, Vision: contains(v.InputModalities, "image"), Profile: Profile{Tools: boolp(true), Temperature: boolp(false), Reasoning: len(levels) > 0, ReasoningLevels: levels}, DefaultReasoningLevel: def})
	}
	return out, nil
}

type OAuthRecord struct {
	ClientID       string   `json:"client_id"`
	HostID         string   `json:"ext_agent_host_id"`
	Subject        string   `json:"subject"`
	Email          string   `json:"email"`
	AccessToken    string   `json:"access_token"`
	RefreshToken   string   `json:"refresh_token"`
	IDToken        string   `json:"id_token"`
	Scopes         []string `json:"scopes"`
	ExpiresIn      int64    `json:"expires_in"`
	SavedAt        string   `json:"saved_at"`
	ReauthRequired bool     `json:"reauth_required"`
}

func recordName(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:16]) + ".json"
}
func accountID(id string) string { h := sha256.Sum256([]byte(id)); return hex.EncodeToString(h[:8]) }
func atomicJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = privateDirectory(dir, true); err != nil {
		return err
	}
	return secureWritePrivate(path, b)
}
func (m *LocalOAuthManager) saveRecord(rec OAuthRecord, active bool) error {
	if rec.ClientID == "" {
		return errors.New("client ID requerido")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := atomicJSON(filepath.Join(m.opts.Directory, "accounts", recordName(rec.ClientID)), rec); err != nil {
		return err
	}
	m.records[rec.ClientID] = rec
	if active {
		if err := atomicJSON(filepath.Join(m.opts.Directory, "active.json"), map[string]string{"client_id": rec.ClientID}); err != nil {
			return err
		}
		m.active = rec.ClientID
	}
	return nil
}

// AccessToken serializes refresh within this local manager. It must not be used in multi-user mode.
func (m *LocalOAuthManager) AccessToken(ctx context.Context) (string, error) {
	return m.accessToken(ctx, "")
}
func (m *LocalOAuthManager) AccessTokenAfter401(ctx context.Context, stale string) (string, error) {
	if stale == "" {
		return "", errors.New("missing stale token")
	}
	return m.accessToken(ctx, stale)
}
func (m *LocalOAuthManager) accessToken(ctx context.Context, stale string) (string, error) {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.mu.Lock()
	rec, ok := m.records[m.active]
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return "", errors.New("gestor cerrado")
	}
	if !ok || rec.AccessToken == "" {
		return "", &Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión de ChatGPT requerida"}
	}
	if !contains(rec.Scopes, "chatgpt.tokens.use.direct") {
		return "", &Error{Kind: "chatgpt_plan_disabled", Status: 403, Message: "Uso de plan no autorizado"}
	}
	if stale != "" && rec.AccessToken != stale {
		return rec.AccessToken, nil
	}
	saved, err := time.Parse(time.RFC3339Nano, rec.SavedAt)
	if stale == "" && err == nil && time.Now().Before(saved.Add(time.Duration(rec.ExpiresIn)*time.Second-120*time.Second)) {
		return rec.AccessToken, nil
	}
	discovery := m.opts.DiscoveryURL
	if discovery == "" {
		discovery = "https://auth.openai.com/.well-known/openid-configuration"
	}
	meta, err := FetchOAuthMetadata(ctx, m.opts.HTTP, discovery, "https://auth.openai.com")
	if err != nil {
		return "", err
	}
	previousAccess, previousRefresh := rec.AccessToken, rec.RefreshToken
	fresh, err := RefreshOAuthToken(ctx, m.opts.HTTP, meta.TokenEndpoint, rec.ClientID, rec.RefreshToken, m.opts.AllowLoopback)
	if err != nil {
		if e, ok := err.(*Error); ok && e.Kind == "chatgpt_reauth_required" {
			m.mu.Lock()
			current := m.records[rec.ClientID]
			if current.RefreshToken == rec.RefreshToken && current.AccessToken == rec.AccessToken {
				current.AccessToken = ""
				current.RefreshToken = ""
				current.ReauthRequired = true
				if atomicJSON(filepath.Join(m.opts.Directory, "accounts", recordName(rec.ClientID)), current) == nil {
					m.records[rec.ClientID] = current
				}
			}
			m.mu.Unlock()
		}
		return "", err
	}
	if fresh.IDToken != "" {
		parts := strings.Split(fresh.IDToken, ".")
		if len(parts) != 3 {
			return "", errors.New("invalid refreshed ID token")
		}
		headerBytes, e := base64.RawURLEncoding.DecodeString(parts[0])
		if e != nil {
			return "", errors.New("invalid refreshed ID token")
		}
		var h struct{ Alg, Kid string }
		if json.Unmarshal(headerBytes, &h) != nil {
			return "", errors.New("invalid refreshed ID token")
		}
		key, e := FetchJWKSKey(ctx, m.opts.HTTP, meta.JWKSURI, h.Kid, h.Alg, m.opts.AllowLoopback)
		if e != nil {
			return "", e
		}
		if _, e = VerifyRefreshIDToken(fresh.IDToken, key, "https://auth.openai.com", rec.ClientID, rec.Subject, time.Now()); e != nil {
			return "", e
		}
		rec.IDToken = fresh.IDToken
	}
	if fresh.Scope != "" {
		rec.Scopes = strings.Fields(strings.ReplaceAll(fresh.Scope, "+", " "))
	}
	rec.AccessToken = fresh.AccessToken
	rec.RefreshToken = fresh.RefreshToken
	if fresh.ExpiresIn > 0 {
		rec.ExpiresIn = fresh.ExpiresIn
	}
	rec.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.records[rec.ClientID]
	if m.closed || m.active != rec.ClientID || current.AccessToken == "" || current.ReauthRequired {
		return "", &Error{Kind: "chatgpt_not_signed_in", Message: "Sesión cerrada"}
	}
	if current.AccessToken != previousAccess || current.RefreshToken != previousRefresh {
		if contains(current.Scopes, "chatgpt.tokens.use.direct") {
			return current.AccessToken, nil
		}
		return "", &Error{Kind: "chatgpt_plan_disabled", Status: 403, Message: "Uso de plan no autorizado"}
	}
	if err := atomicJSON(filepath.Join(m.opts.Directory, "accounts", recordName(rec.ClientID)), rec); err != nil {
		return "", err
	}
	m.records[rec.ClientID] = rec
	if !contains(rec.Scopes, "chatgpt.tokens.use.direct") {
		return "", &Error{Kind: "chatgpt_plan_disabled", Status: 403, Message: "Uso de plan no autorizado"}
	}
	return rec.AccessToken, nil
}

// Complete sends ChatGPT subscription inference for the local account only.
// A 401 forces at most one token refresh before retrying; streamed data is never replayed.
func (m *LocalOAuthManager) Complete(ctx context.Context, req Request) (Response, error) {
	if req.ReasoningEffort != "" {
		allowed := false
		for _, level := range req.Profile.ReasoningLevels {
			if level == req.ReasoningEffort {
				allowed = true
			}
		}
		if !allowed {
			return Response{}, &Error{Kind: "invalid_reasoning", Status: 400, Message: "Nivel de razonamiento no admitido"}
		}
	}
	token, err := m.AccessToken(ctx)
	if err != nil {
		return Response{}, err
	}
	emitted := false
	emit := func(e Event) {
		emitted = true
		if req.OnEvent != nil {
			req.OnEvent(e)
		}
	}
	refreshed := false
	retries := 0
	for {
		out, err := ResponsesCompletion(ctx, m.opts.HTTP, m.opts.APIBaseURL, token, req, emit)
		if err == nil {
			return out, nil
		}
		if emitted {
			return out, err
		}
		e, ok := err.(*Error)
		if !ok || e.Kind == "aborted" {
			return out, err
		}
		if e.Status == 401 && !refreshed && e.Kind != "chatgpt_reauth_required" {
			refreshed = true
			token, err = m.AccessTokenAfter401(ctx, token)
			if err != nil {
				return out, err
			}
			continue
		}
		if !e.Retriable || retries >= 2 {
			return out, err
		}
		if e.RetryAfter != nil {
			select {
			case <-ctx.Done():
				return out, &Error{Kind: "aborted", Message: "Solicitud cancelada"}
			case <-time.After(*e.RetryAfter):
			}
		} else if err = retryWait(ctx, retries, 800); err != nil {
			return out, err
		}
		retries++
	}
}

func (m *LocalOAuthManager) Close() error {
	var err error
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		m.mu.Unlock()
		m.Cancel()
		m.refreshMu.Lock()
		defer m.refreshMu.Unlock()
		err = unlockCredentialDirectory(m.lockFile)
	})
	return err
}

// checkNoLinks checks each path component, rejecting existing symlinks.
func checkNoLinks(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	current := string(os.PathSeparator)
	for _, part := range strings.Split(strings.TrimPrefix(abs, string(os.PathSeparator)), string(os.PathSeparator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		st, e := os.Lstat(current)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return errors.New("ruta de credenciales contiene enlace simbólico")
		}
	}
	return nil
}
func privateDirectory(path string, create bool) error {
	if err := checkNoLinks(path); err != nil {
		return err
	}
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode().Perm() != 0700 {
		return errors.New("directorio de credenciales debe ser privado (0700)")
	}
	return nil
}
func privateFile(path string, allowMissing bool) error {
	if err := checkNoLinks(path); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) && allowMissing {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return errors.New("archivo de credenciales debe ser privado (0600)")
	}
	return nil
}

func retryWait(ctx context.Context, attempt, defaultMS int) error {
	if n, e := strconv.Atoi(os.Getenv("TASKY_RETRY_BASE_MS")); e == nil && n >= 0 {
		defaultMS = n
	}
	delay := time.Duration(defaultMS) * time.Millisecond * time.Duration(1<<attempt)
	if delay > 8*time.Second {
		delay = 8 * time.Second
	}
	select {
	case <-ctx.Done():
		return &Error{Kind: "aborted", Message: "Solicitud cancelada"}
	case <-time.After(delay):
		return nil
	}
}

func cloneModels(in []Model) []Model {
	out := append([]Model{}, in...)
	for i := range out {
		p := &out[i].Profile
		p.ReasoningLevels = append([]string(nil), p.ReasoningLevels...)
		if p.Tools != nil {
			p.Tools = boolp(*p.Tools)
		}
		if p.Temperature != nil {
			p.Temperature = boolp(*p.Temperature)
		}
	}
	return out
}
