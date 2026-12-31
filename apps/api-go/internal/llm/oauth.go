package llm

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// VerifyIDToken verifies an ID token against a caller-supplied trusted issuer key.
// It does not retrieve or trust a JWK supplied by the token itself.
func VerifyIDToken(token string, key crypto.PublicKey, issuer, clientID, nonce string, now time.Time) (map[string]any, error) {
	if nonce == "" {
		return nil, errors.New("invalid ID token")
	}
	return verifyToken(token, key, issuer, clientID, nonce, "", now)
}
func VerifyRefreshIDToken(token string, key crypto.PublicKey, issuer, clientID, subject string, now time.Time) (map[string]any, error) {
	if subject == "" {
		return nil, errors.New("invalid ID token")
	}
	return verifyToken(token, key, issuer, clientID, "", subject, now)
}
func verifyToken(token string, key crypto.PublicKey, issuer, clientID, nonce, subject string, now time.Time) (map[string]any, error) {
	bad := errors.New("invalid ID token")
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 65536 || issuer == "" || clientID == "" {
		return nil, bad
	}
	decode := base64.RawURLEncoding.DecodeString
	headerBytes, e := decode(parts[0])
	if e != nil {
		return nil, bad
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(headerBytes, &header) != nil {
		return nil, bad
	}
	signature, e := decode(parts[2])
	if e != nil {
		return nil, bad
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	switch k := key.(type) {
	case *rsa.PublicKey:
		if header.Alg != "RS256" || rsa.VerifyPKCS1v15(k, crypto.SHA256, hash[:], signature) != nil {
			return nil, bad
		}
	case *ecdsa.PublicKey:
		if header.Alg != "ES256" || k.Curve != elliptic.P256() || len(signature) != 64 || !ecdsa.Verify(k, hash[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
			return nil, bad
		}
	default:
		return nil, bad
	}
	payload, e := decode(parts[1])
	if e != nil {
		return nil, bad
	}
	var c map[string]any
	if json.Unmarshal(payload, &c) != nil {
		return nil, bad
	}
	iss, _ := c["iss"].(string)
	sub, _ := c["sub"].(string)
	n, _ := c["nonce"].(string)
	if iss != issuer || sub == "" || (nonce != "" && subtle.ConstantTimeCompare([]byte(n), []byte(nonce)) != 1) || (subject != "" && sub != subject) {
		return nil, bad
	}
	audOK := false
	switch aud := c["aud"].(type) {
	case string:
		audOK = aud == clientID
	case []any:
		for _, a := range aud {
			if a == clientID {
				audOK = true
			}
		}
		if len(aud) > 1 {
			if azp, ok := c["azp"].(string); ok && azp != clientID {
				return nil, bad
			}
		}
	}
	if !audOK {
		return nil, bad
	}
	exp, ok := c["exp"].(float64)
	if !ok || exp+60 < float64(now.Unix()) {
		return nil, bad
	}
	if nbf, ok := c["nbf"].(float64); ok && nbf-60 > float64(now.Unix()) {
		return nil, bad
	}
	if iat, ok := c["iat"].(float64); ok && iat-300 > float64(now.Unix()) {
		return nil, bad
	}
	return c, nil
}

// OAuthAttempt contains transient PKCE state and must never be logged or exposed to other users.
type OAuthAttempt struct{ State, Nonce, Verifier, Challenge string }

func NewOAuthAttempt() (OAuthAttempt, error) {
	var a OAuthAttempt
	generate := func() (string, error) {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		return base64.RawURLEncoding.EncodeToString(b[:]), nil
	}
	var err error
	if a.State, err = generate(); err != nil {
		return a, err
	}
	if a.Nonce, err = generate(); err != nil {
		return a, err
	}
	if a.Verifier, err = generate(); err != nil {
		return a, err
	}
	h := sha256.Sum256([]byte(a.Verifier))
	a.Challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return a, nil
}

type OAuthMetadata struct {
	Issuer             string `json:"issuer"`
	JWKSURI            string `json:"jwks_uri"`
	TokenEndpoint      string `json:"token_endpoint"`
	RevocationEndpoint string `json:"revocation_endpoint"`
}

func trustedOAuthURL(raw string, allowLoopback bool) bool {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return false
	}
	if u.Scheme == "https" && (u.Hostname() == "openai.com" || strings.HasSuffix(u.Hostname(), ".openai.com")) && (u.Port() == "" || u.Port() == "443") {
		return true
	}
	return allowLoopback && u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
}

// FetchOAuthMetadata validates every published endpoint before it can receive credentials.
// Loopback is only accepted when discovery itself is an explicit loopback test endpoint.
func FetchOAuthMetadata(ctx context.Context, client *http.Client, discovery, issuer string) (OAuthMetadata, error) {
	var meta OAuthMetadata
	if issuer != "https://auth.openai.com" {
		return meta, errors.New("invalid issuer")
	}
	u, err := url.Parse(discovery)
	if err != nil {
		return meta, errors.New("invalid discovery URL")
	}
	loop := u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
	if !trustedOAuthURL(discovery, loop) {
		return meta, errors.New("invalid discovery URL")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, "GET", discovery, nil)
	if err != nil {
		return meta, err
	}
	res, err := safe.Do(req)
	if err != nil {
		return meta, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return meta, errors.New("discovery unavailable")
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&meta); err != nil {
		return meta, errors.New("invalid discovery")
	}
	if meta.Issuer != issuer || !trustedOAuthURL(meta.JWKSURI, loop) || !trustedOAuthURL(meta.TokenEndpoint, loop) || (meta.RevocationEndpoint != "" && !trustedOAuthURL(meta.RevocationEndpoint, loop)) {
		return OAuthMetadata{}, errors.New("untrusted discovery endpoints")
	}
	return meta, nil
}

// FetchJWKSKey retrieves only a public signing key whose type, algorithm and key ID match.
func FetchJWKSKey(ctx context.Context, client *http.Client, endpoint, kid, alg string, allowLoopback bool) (crypto.PublicKey, error) {
	bad := errors.New("invalid JWKS key")
	if kid == "" || !trustedOAuthURL(endpoint, allowLoopback) || (alg != "RS256" && alg != "ES256") {
		return nil, bad
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, bad
	}
	res, err := safe.Do(req)
	if err != nil {
		return nil, bad
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, bad
	}
	var doc struct {
		Keys []struct{ Kty, Kid, Alg, Use, N, E, Crv, X, Y string } `json:"keys"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc) != nil {
		return nil, bad
	}
	var found crypto.PublicKey
	for _, k := range doc.Keys {
		if k.Kid != kid || (k.Alg != "" && k.Alg != alg) || (k.Use != "" && k.Use != "sig") {
			continue
		}
		var candidate crypto.PublicKey
		switch {
		case alg == "RS256" && k.Kty == "RSA":
			n, e := base64.RawURLEncoding.DecodeString(k.N)
			if e != nil {
				continue
			}
			ex, e := base64.RawURLEncoding.DecodeString(k.E)
			if e != nil || len(ex) > 4 {
				continue
			}
			exponent := new(big.Int).SetBytes(ex)
			mod := new(big.Int).SetBytes(n)
			if !exponent.IsInt64() || exponent.Int64() < 3 || mod.BitLen() < 2048 {
				continue
			}
			candidate = &rsa.PublicKey{N: mod, E: int(exponent.Int64())}
		case alg == "ES256" && k.Kty == "EC" && k.Crv == "P-256":
			x, e := base64.RawURLEncoding.DecodeString(k.X)
			if e != nil {
				continue
			}
			y, e := base64.RawURLEncoding.DecodeString(k.Y)
			if e != nil {
				continue
			}
			xx, yy := new(big.Int).SetBytes(x), new(big.Int).SetBytes(y)
			curve := elliptic.P256()
			if !curve.IsOnCurve(xx, yy) {
				continue
			}
			candidate = &ecdsa.PublicKey{Curve: curve, X: xx, Y: yy}
		}
		if candidate != nil {
			if found != nil {
				return nil, bad
			}
			found = candidate
		}
	}
	if found == nil {
		return nil, bad
	}
	return found, nil
}

type OAuthTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}

// ExchangeOAuthToken performs an OAuth form exchange; callers must validate the
// ID token and granted scope before storing or using these untrusted tokens.
func ExchangeOAuthToken(ctx context.Context, client *http.Client, endpoint string, form url.Values, allowLoopback bool) (OAuthTokens, error) {
	var tokens OAuthTokens
	if !trustedOAuthURL(endpoint, allowLoopback) {
		return tokens, errors.New("untrusted token endpoint")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokens, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := safe.Do(req)
	if err != nil {
		return tokens, errors.New("token exchange failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return tokens, fmt.Errorf("token exchange failed (%d)", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tokens) != nil || !strings.EqualFold(tokens.TokenType, "bearer") || tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.IDToken == "" {
		return OAuthTokens{}, errors.New("invalid token response")
	}
	return tokens, nil
}

type OAuthCallbackResult struct{ Code, ClientID, Scope, Error string }
type OAuthCallback struct {
	Result   <-chan OAuthCallbackResult
	server   *http.Server
	listener net.Listener
	redirect string
	done     chan struct{}
	once     sync.Once
}

func (c *OAuthCallback) URL() string { return c.redirect }
func (c *OAuthCallback) Close() error {
	c.once.Do(func() { close(c.done) })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return c.server.Shutdown(ctx)
}
func (c *OAuthCallback) Done() <-chan struct{} { return c.done }

// StartLoopbackCallback never binds outside 127.0.0.1 and validates the exact
// Host, callback path, and one-time state before consuming the attempt.
func StartLoopbackCallback(state string) (*OAuthCallback, error) {
	if state == "" {
		return nil, errors.New("missing OAuth state")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	result := make(chan OAuthCallbackResult, 1)
	var mu sync.Mutex
	consumed := false
	cb := &OAuthCallback{Result: result, listener: ln, done: make(chan struct{}), redirect: "http://" + ln.Addr().String() + "/auth/callback"}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != ln.Addr().String() {
			http.Error(w, "Solicitud no válida", 400)
			return
		}
		if r.Method != "GET" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		if r.URL.Path != "/auth/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Estado no válido", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if consumed {
			http.Error(w, "Intento finalizado", 410)
			return
		}
		consumed = true
		result <- OAuthCallbackResult{Code: q.Get("code"), ClientID: q.Get("client_id"), Scope: q.Get("scope"), Error: q.Get("error")}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "Ya puedes volver a Tasky.")
	})
	cb.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go cb.server.Serve(ln)
	return cb, nil
}

// RefreshOAuthToken leaves optional ID token validation and atomic storage to the caller.
func RefreshOAuthToken(ctx context.Context, client *http.Client, endpoint, clientID, refreshToken string, allowLoopback bool) (OAuthTokens, error) {
	var t OAuthTokens
	if !trustedOAuthURL(endpoint, allowLoopback) || clientID == "" || refreshToken == "" {
		return t, errors.New("invalid refresh request")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refreshToken}, "resource": {"https://api.openai.com/v1"}}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := safe.Do(req)
	if err != nil {
		return t, &Error{Kind: "unavailable", Message: "No se pudo renovar la sesión", Retriable: true}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var body struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
		kind := "chatgpt_unauthorized"
		switch body.Error {
		case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused":
			kind = "chatgpt_reauth_required"
		case "invalid_client":
			kind = "chatgpt_invalid_client"
		}
		if res.StatusCode == 429 || res.StatusCode >= 500 {
			kind = "unavailable"
		}
		return t, &Error{Kind: kind, Status: res.StatusCode, Message: "No se pudo renovar la sesión", Retriable: kind == "unavailable"}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil || t.AccessToken == "" || (t.TokenType != "" && !strings.EqualFold(t.TokenType, "bearer")) {
		return OAuthTokens{}, &Error{Kind: "bad_gateway", Message: "Respuesta de renovación inválida"}
	}
	if t.RefreshToken == "" {
		t.RefreshToken = refreshToken
	}
	return t, nil
}

func RevokeOAuthToken(ctx context.Context, client *http.Client, endpoint, clientID, refreshToken string, allowLoopback bool) error {
	if !trustedOAuthURL(endpoint, allowLoopback) || clientID == "" || refreshToken == "" {
		return errors.New("invalid revocation request")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	form := url.Values{"token": {refreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {clientID}}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := safe.Do(req)
	if err != nil {
		return &Error{Kind: "network", Message: "revocation unavailable", Retriable: true}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &Error{Kind: classify(res.StatusCode, ""), Status: res.StatusCode, Message: "revocation failed", Retriable: res.StatusCode >= 500}
	}
	return nil
}
