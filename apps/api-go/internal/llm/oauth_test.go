package llm

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifyIDTokenRequiresSignatureNonceAndAudience(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	header := enc([]byte(`{"alg":"RS256","kid":"k1"}`))
	payload, _ := json.Marshal(map[string]any{"iss": "https://auth.openai.com", "aud": "client", "nonce": "nonce", "exp": time.Now().Add(time.Minute).Unix(), "sub": "user"})
	signed := header + "." + enc(payload)
	hash := sha256.Sum256([]byte(signed))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	token := signed + "." + enc(sig)
	if _, err := VerifyIDToken(token, &key.PublicKey, "https://auth.openai.com", "client", "nonce", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyIDToken(token, &key.PublicKey, "https://auth.openai.com", "client", "wrong", time.Now()); err == nil {
		t.Fatal("accepted wrong nonce")
	}
	parts := strings.Split(token, ".")
	parts[1] = enc([]byte(`{"iss":"https://auth.openai.com","aud":"client","nonce":"nonce","exp":9999999999}`))
	if _, err := VerifyIDToken(strings.Join(parts, "."), &key.PublicKey, "https://auth.openai.com", "client", "nonce", time.Now()); err == nil {
		t.Fatal("accepted altered payload")
	}
}
func TestPKCEGeneratesIndependentSecureChallenges(t *testing.T) {
	a, err := NewOAuthAttempt()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewOAuthAttempt()
	if err != nil {
		t.Fatal(err)
	}
	if a.State == b.State || a.Nonce == b.Nonce || a.Verifier == b.Verifier || len(a.Verifier) < 43 {
		t.Fatal("weak or reused OAuth attempt")
	}
	sum := sha256.Sum256([]byte(a.Verifier))
	if a.Challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("invalid S256 challenge")
	}
}
func TestDiscoveryRejectsUntrustedJWKS(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"issuer":"https://auth.openai.com","jwks_uri":"https://evil.example/jwks","token_endpoint":"https://auth.openai.com/api/accounts/oauth/token"}`)
	}))
	defer s.Close()
	_, err := FetchOAuthMetadata(context.Background(), s.Client(), s.URL, "https://auth.openai.com")
	if err == nil {
		t.Fatal("accepted untrusted jwks")
	}
}
func TestJWKSSelectsMatchingSigningKey(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	enc := base64.RawURLEncoding.EncodeToString
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "good", "alg": "RS256", "use": "sig", "n": enc(key.N.Bytes()), "e": enc(big.NewInt(int64(key.E)).Bytes())}}})
	}))
	defer s.Close()
	pub, err := FetchJWKSKey(context.Background(), s.Client(), s.URL, "good", "RS256", true)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := pub.(*rsa.PublicKey)
	if !ok || got.N.Cmp(key.N) != 0 {
		t.Fatalf("bad key %+v", pub)
	}
	if _, err = FetchJWKSKey(context.Background(), s.Client(), s.URL, "wrong", "RS256", true); err == nil {
		t.Fatal("accepted wrong kid")
	}
}
func TestTokenExchangeDoesNotFollowRedirectAndValidatesResponse(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code_verifier") != "verifier" || r.Form.Get("grant_type") != "authorization_code" {
			t.Error("invalid form")
		}
		fmt.Fprint(w, `{"access_token":"fake-access","refresh_token":"fake-refresh","id_token":"fake-id","token_type":"Bearer","expires_in":3600}`)
	}))
	defer s.Close()
	tok, err := ExchangeOAuthToken(context.Background(), s.Client(), s.URL, url.Values{"grant_type": {"authorization_code"}, "code_verifier": {"verifier"}}, true)
	if err != nil || tok.AccessToken != "fake-access" {
		t.Fatalf("%+v %v", tok, err)
	}
	if _, err := ExchangeOAuthToken(context.Background(), s.Client(), "https://evil.example", nil, false); err == nil {
		t.Fatal("untrusted endpoint")
	}
}
func TestLoopbackCallbackRejectsWrongStateWithoutConsuming(t *testing.T) {
	attempt, _ := NewOAuthAttempt()
	receiver, err := StartLoopbackCallback(attempt.State)
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	res, err := http.Get(receiver.URL() + "?state=wrong&code=fake")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("status=%d", res.StatusCode)
	}
	res, err = http.Get(receiver.URL() + "?state=" + url.QueryEscape(attempt.State) + "&code=fake&client_id=real-client")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status=%d", res.StatusCode)
	}
	select {
	case v := <-receiver.Result:
		if v.Code != "fake" || v.ClientID != "real-client" {
			t.Fatal(v)
		}
	case <-time.After(time.Second):
		t.Fatal("callback not delivered")
	}
}
func TestRefreshMayRetainExistingRefreshToken(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old" {
			t.Error("bad form")
		}
		fmt.Fprint(w, `{"access_token":"new","token_type":"Bearer","expires_in":3600}`)
	}))
	defer s.Close()
	out, err := RefreshOAuthToken(context.Background(), s.Client(), s.URL, "client", "old", true)
	if err != nil || out.AccessToken != "new" || out.RefreshToken != "old" {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestRevokeSendsRefreshTokenOnlyToTrustedEndpoint(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("token") != "old" || r.Form.Get("client_id") != "client" || r.Form.Get("token_type_hint") != "refresh_token" {
			t.Error("bad form")
		}
		w.WriteHeader(200)
	}))
	defer s.Close()
	if err := RevokeOAuthToken(context.Background(), s.Client(), s.URL, "client", "old", true); err != nil {
		t.Fatal(err)
	}
	if err := RevokeOAuthToken(context.Background(), s.Client(), "https://evil.example", "client", "old", false); err == nil {
		t.Fatal("accepted untrusted endpoint")
	}
}
func TestRefreshIDTokenMustMatchSubject(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	enc := base64.RawURLEncoding.EncodeToString
	payload, _ := json.Marshal(map[string]any{"iss": "https://auth.openai.com", "aud": "client", "exp": time.Now().Add(time.Minute).Unix(), "sub": "original"})
	message := enc([]byte(`{"alg":"RS256"}`)) + "." + enc(payload)
	hash := sha256.Sum256([]byte(message))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	token := message + "." + enc(sig)
	if _, err := VerifyRefreshIDToken(token, &key.PublicKey, "https://auth.openai.com", "client", "original", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRefreshIDToken(token, &key.PublicKey, "https://auth.openai.com", "client", "other", time.Now()); err == nil {
		t.Fatal("accepted wrong subject")
	}
}
func TestOAuthManagerBlocksLoginInContainer(t *testing.T) {
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), Containerized: true})
	if err != nil {
		t.Fatal(err)
	}
	if m.Ready() {
		t.Fatal("unexpected ready")
	}
	_, err = m.Login(context.Background(), nil)
	if err == nil {
		t.Fatal("container login allowed")
	}
	status := m.Status().(map[string]any)
	if status["available"] != false || status["unavailableReason"] != "container" {
		t.Fatal(status)
	}
}
func TestOAuthStatusDoesNotExposeCredentials(t *testing.T) {
	dir := privateTestDir(t)
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	record := OAuthRecord{ClientID: "fake-client", Subject: "person", Email: "test@example.com", AccessToken: "secret-access", RefreshToken: "secret-refresh", Scopes: []string{"chatgpt.tokens.use.direct"}}
	if err = m.saveRecord(record, true); err != nil {
		t.Fatal(err)
	}
	if !m.Ready() {
		t.Fatal("valid session not ready")
	}
	status, _ := json.Marshal(m.Status())
	if strings.Contains(string(status), "secret-") {
		t.Fatalf("credentials leaked %s", status)
	}
	m.Close()
	m2, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir})
	if err != nil || !m2.Ready() {
		t.Fatalf("reload %v %v", m2, err)
	}
}
func TestLocalOAuthLoginWithSyntheticIssuer(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	enc := base64.RawURLEncoding.EncodeToString
	nonce := ""
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discovery":
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": server.URL + "/jwks", "token_endpoint": server.URL + "/token"})
		case "/jwks":
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kid": "k", "kty": "RSA", "alg": "RS256", "n": enc(key.N.Bytes()), "e": enc(big.NewInt(int64(key.E)).Bytes())}}})
		case "/token":
			r.ParseForm()
			if r.Form.Get("code") != "fake-code" || r.Form.Get("client_id") != "fake-client" || r.Form.Get("code_verifier") == "" {
				t.Error("bad exchange")
			}
			h := enc([]byte(`{"alg":"RS256","kid":"k"}`))
			p, _ := json.Marshal(map[string]any{"iss": "https://auth.openai.com", "aud": "fake-client", "sub": "subject", "nonce": nonce, "exp": time.Now().Add(time.Minute).Unix(), "email": "test@example.com"})
			signing := h + "." + enc(p)
			hash := sha256.Sum256([]byte(signing))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
			json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "refresh_token": "refresh", "id_token": signing + "." + enc(sig), "token_type": "Bearer", "expires_in": 3600, "scope": "chatgpt.tokens.use.direct"})
		}
	}))
	defer server.Close()
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: server.Client(), DiscoveryURL: server.URL + "/discovery", AllowLoopback: true})
	if err != nil {
		t.Fatal(err)
	}
	ret, err := m.Login(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := url.Parse(ret.(map[string]any)["authorizeUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	nonce = auth.Query().Get("nonce")
	callback := auth.Query().Get("redirect_uri")
	resp, err := http.Get(callback + "?state=" + url.QueryEscape(auth.Query().Get("state")) + "&client_id=fake-client&code=fake-code")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	deadline := time.Now().Add(time.Second * 3)
	for !m.Ready() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond * 10)
	}
	if !m.Ready() {
		t.Fatalf("status %v", m.Status())
	}
	b, _ := json.Marshal(m.Status())
	if strings.Contains(string(b), "access") || strings.Contains(string(b), "refresh") {
		t.Fatalf("leak %s", b)
	}
}
func TestCallbackCloseSignalsCompletion(t *testing.T) {
	cb, err := StartLoopbackCallback("state")
	if err != nil {
		t.Fatal(err)
	}
	cb.Close()
	select {
	case <-cb.Done():
	case <-time.After(time.Second):
		t.Fatal("close did not notify")
	}
}
func TestOAuthManagerRefreshSerializesConcurrentRequests(t *testing.T) {
	var count atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/discovery" {
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token"})
			return
		}
		count.Add(1)
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(w, `{"access_token":"new","token_type":"Bearer","expires_in":3600}`)
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", AllowLoopback: true})
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "person", AccessToken: "old", RefreshToken: "refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Add(-time.Hour).Format(time.RFC3339Nano), ExpiresIn: 300}, true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := m.AccessToken(context.Background())
			if err != nil || v != "new" {
				t.Errorf("token=%q err=%v", v, err)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatalf("refresh calls %d", count.Load())
	}
}
func TestLogoutClearsStoredTokensEvenIfRevocationFails(t *testing.T) {
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/discovery" {
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token", "revocation_endpoint": s.URL + "/revoke"})
			return
		}
		w.WriteHeader(503)
	}))
	defer s.Close()
	dir := privateTestDir(t)
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir, HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", AllowLoopback: true})
	m.saveRecord(OAuthRecord{ClientID: "client", AccessToken: "secret", RefreshToken: "refresh", IDToken: "id", Scopes: []string{"chatgpt.tokens.use.direct"}}, true)
	revoked, err := m.Logout(context.Background())
	if err != nil || revoked || m.Ready() {
		t.Fatalf("%v %v", revoked, err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "accounts", recordName("client")))
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), `"refresh_token":"refresh"`) {
		t.Fatalf("token remained %s", raw)
	}
}
func TestChatGPTCatalogFiltersVisibilityAndLevels(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer fake" {
			t.Error("bad request")
		}
		fmt.Fprint(w, `{"models":[{"slug":"shown","display_name":"Shown","visibility":"list","input_modalities":["text","image"],"context_window":100000,"supported_reasoning_levels":[{"effort":"low"},"high","low"],"default_reasoning_level":"high"},{"slug":"hidden","visibility":"hide"}]}`)
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), APIBaseURL: s.URL})
	m.saveRecord(OAuthRecord{ClientID: "client", AccessToken: "fake", Scopes: []string{"chatgpt.tokens.use.direct"}, ExpiresIn: 3600, SavedAt: time.Now().Format(time.RFC3339Nano)}, true)
	models, err := m.Models(context.Background())
	if err != nil || len(models) != 1 || models[0].ID != "shown" || models[0].Name != "Shown" || !models[0].Vision || len(models[0].Profile.ReasoningLevels) != 2 || models[0].DefaultReasoningLevel != "high" {
		t.Fatalf("%+v %v", models, err)
	}
}
func TestOAuthForceRefreshOnlyStaleToken(t *testing.T) {
	var count atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/discovery" {
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token"})
			return
		}
		count.Add(1)
		fmt.Fprint(w, `{"access_token":"new","token_type":"Bearer","expires_in":3600}`)
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", AllowLoopback: true})
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "s", AccessToken: "old", RefreshToken: "refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	v, err := m.AccessTokenAfter401(context.Background(), "old")
	if err != nil || v != "new" {
		t.Fatalf("%s %v", v, err)
	}
	v, err = m.AccessTokenAfter401(context.Background(), "old")
	if err != nil || v != "new" || count.Load() != 1 {
		t.Fatalf("%s %v count %d", v, err, count.Load())
	}
}
func TestOAuthResponsesRetryOnceAfterUnauthorized(t *testing.T) {
	var requests atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discovery":
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token"})
		case "/token":
			fmt.Fprint(w, `{"access_token":"new","token_type":"Bearer","expires_in":3600}`)
		case "/responses":
			requests.Add(1)
			if r.Header.Get("Authorization") == "Bearer old" {
				w.WriteHeader(401)
				return
			}
			if r.Header.Get("Authorization") != "Bearer new" {
				t.Error("wrong bearer")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")
		}
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", APIBaseURL: s.URL, AllowLoopback: true})
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "s", AccessToken: "old", RefreshToken: "refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	out, err := m.Complete(context.Background(), Request{Target: Target{Model: "m"}})
	if err != nil || out.Content != "ok" || requests.Load() != 2 {
		t.Fatalf("%+v %v %d", out, err, requests.Load())
	}
}

func TestOAuthManagerExclusiveDirectory(t *testing.T) {
	dir := privateTestDir(t)
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewLocalOAuthManager(LocalOAuthOptions{Directory: dir}); err == nil {
		t.Fatal("second manager accepted")
	}
	m.Close()
	m2, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	m2.Close()
}
func TestClosedManagerCannotUseCredentials(t *testing.T) {
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t)})
	m.saveRecord(OAuthRecord{ClientID: "client", AccessToken: "fake", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	m.Close()
	if m.Ready() {
		t.Fatal("closed manager reported ready")
	}
	if _, err := m.AccessToken(context.Background()); err == nil {
		t.Fatal("closed manager used credentials")
	}
}
func TestOAuthHostIDPersistsAcrossLogins(t *testing.T) {
	dir := privateTestDir(t)
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: dir, AllowLoopback: true})
	a, err := m.Login(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(a.(map[string]any)["authorizeUrl"].(string))
	host := u.Query().Get("ext_agent_host_id")
	m.Cancel()
	b, err := m.Login(context.Background(), map[string]any{"newAccount": true})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := url.Parse(b.(map[string]any)["authorizeUrl"].(string))
	if host == "" || host != v.Query().Get("ext_agent_host_id") {
		t.Fatal("host id not persisted")
	}
	m.Close()
}
func TestOAuthRejectsSymlinkCredentialsAndPublicDirectory(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: link}); err == nil {
		t.Fatal("accepted symlink dir")
	}
	public := filepath.Join(root, "public")
	os.Mkdir(public, 0755)
	if _, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: public}); err == nil {
		t.Fatal("accepted public directory")
	}
	info, _ := os.Stat(public)
	if info.Mode().Perm() != 0755 {
		t.Fatal("modified existing permissions")
	}
	secretDir := filepath.Join(root, "secret")
	os.Mkdir(secretDir, 0700)
	os.Symlink(filepath.Join(root, "outside"), filepath.Join(secretDir, "active.json"))
	if _, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: secretDir}); err == nil {
		t.Fatal("accepted symlink active")
	}
}

func privateTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestChatGPTCatalogRetriesUnauthorizedOnce(t *testing.T) {
	var n atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discovery":
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token"})
		case "/token":
			fmt.Fprint(w, `{"access_token":"new","token_type":"Bearer","expires_in":3600}`)
		case "/models":
			n.Add(1)
			if r.Header.Get("Authorization") == "Bearer old" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"models":[]}`)
		}
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", APIBaseURL: s.URL, AllowLoopback: true})
	defer m.Close()
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "s", AccessToken: "old", RefreshToken: "refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	_, err := m.Models(context.Background())
	if err != nil || n.Load() != 2 {
		t.Fatalf("%v calls=%d", err, n.Load())
	}
}
func TestOAuthAutoDetectsDocker(t *testing.T) {
	t.Setenv("TASKY_IN_DOCKER", "1")
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err = m.Login(context.Background(), nil); err == nil {
		t.Fatal("docker login allowed")
	}
}
func TestOAuthExplicitContainerOverride(t *testing.T) {
	t.Setenv("TASKY_IN_DOCKER", "1")
	t.Setenv("TASKY_CHATGPT_ALLOW_CONTAINER", "1")
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	out, err := m.Login(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	value := out.(map[string]any)
	if value["status"] != "pending" || value["opened"] != false || value["authorizeUrl"] == nil {
		t.Fatal(value)
	}
	state := m.Status().(map[string]any)["login"].(map[string]any)["state"]
	if state != "pending" {
		t.Fatal(state)
	}
}
func TestOAuthFailureStatusIncludesSafeMessage(t *testing.T) {
	m, err := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), AllowLoopback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ret, err := m.Login(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(ret.(map[string]any)["authorizeUrl"].(string))
	resp, err := http.Get(u.Query().Get("redirect_uri") + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&error=access_denied")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		login := m.Status().(map[string]any)["login"].(map[string]any)
		if login["state"] == "error" {
			if login["message"] == nil || login["code"] == nil {
				t.Fatalf("status %v", login)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no error status")
}
func TestRefreshCannotOverwriteNewerLogin(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/discovery" {
			json.NewEncoder(w).Encode(map[string]any{"issuer": "https://auth.openai.com", "jwks_uri": s.URL + "/jwks", "token_endpoint": s.URL + "/token"})
			return
		}
		close(started)
		<-release
		fmt.Fprint(w, `{"access_token":"old-refresh-result","token_type":"Bearer","expires_in":3600}`)
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), DiscoveryURL: s.URL + "/discovery", AllowLoopback: true})
	defer m.Close()
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "s", AccessToken: "old", RefreshToken: "old-refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Add(-time.Hour).Format(time.RFC3339Nano), ExpiresIn: 300}, true)
	done := make(chan error, 1)
	go func() { _, err := m.AccessToken(context.Background()); done <- err }()
	<-started
	m.saveRecord(OAuthRecord{ClientID: "client", Subject: "s", AccessToken: "newer-login", RefreshToken: "new-refresh", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	close(release)
	<-done
	token, err := m.AccessToken(context.Background())
	if err != nil || token != "newer-login" {
		t.Fatalf("%s %v", token, err)
	}
}
func TestResponsesRetriesBeforeEventsOnly(t *testing.T) {
	t.Setenv("TASKY_RETRY_BASE_MS", "0")
	for _, partial := range []bool{false, true} {
		var n atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) == 1 {
				if partial {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
					return
				}
				w.WriteHeader(503)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
		}))
		m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), APIBaseURL: s.URL})
		m.saveRecord(OAuthRecord{ClientID: "client", AccessToken: "fake", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
		_, err := m.Complete(context.Background(), Request{Target: Target{Model: "m"}})
		if partial && (err == nil || n.Load() != 1) || !partial && (err != nil || n.Load() != 2) {
			t.Errorf("partial=%v err=%v count=%v", partial, err, n.Load())
		}
		m.Close()
		s.Close()
	}
}
func TestChatGPTCatalogCacheClearsOnAccountSwitch(t *testing.T) {
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		slug := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		fmt.Fprintf(w, `{"models":[{"slug":%q,"visibility":"list"}]}`, slug)
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), APIBaseURL: s.URL})
	defer m.Close()
	for _, id := range []string{"one", "two"} {
		m.saveRecord(OAuthRecord{ClientID: id, AccessToken: id, Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	}
	for i := 0; i < 2; i++ {
		ms, e := m.Models(context.Background())
		if e != nil || len(ms) != 1 || ms[0].ID != "two" {
			t.Fatalf("%v %v", ms, e)
		}
	}
	if n.Load() != 1 {
		t.Fatalf("calls=%d", n.Load())
	}
	if e := m.Select(context.Background(), accountID("one")); e != nil {
		t.Fatal(e)
	}
	ms, e := m.Models(context.Background())
	if e != nil || ms[0].ID != "one" || n.Load() != 2 {
		t.Fatalf("%v %v %d", ms, e, n.Load())
	}
	m.ClearCatalog()
	m.Models(context.Background())
	if n.Load() != 3 {
		t.Fatal(n.Load())
	}
}
