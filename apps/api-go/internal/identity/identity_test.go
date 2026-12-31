package identity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mock struct {
	calls  []string
	status int
	data   any
}

func (m *mock) Verify(_ context.Context, _ string) (bool, error) { return true, nil }
func (m *mock) RPC(_ context.Context, name, auth string, p map[string]any) (any, int, error) {
	m.calls = append(m.calls, name)
	if m.status != 0 {
		return nil, m.status, nil
	}
	return m.data, 0, nil
}
func (m *mock) Download(_ context.Context, key string) (io.ReadCloser, error) {
	m.calls = append(m.calls, "storage:"+key)
	return io.NopCloser(strings.NewReader("ok")), nil
}
func TestPrivateDownloadAlwaysResolves(t *testing.T) {
	m := &mock{data: []any{map[string]any{"ID_archivo": "file"}}}
	h := NewHandler(m)
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("GET", "/laboratorio/espacio/descarga/1/p/file", nil)
		r.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if strings.Join(m.calls, ",") != "resolverArchivoV2,storage:organizaciones/1/proyectos/p/archivos/file,resolverArchivoV2,storage:organizaciones/1/proyectos/p/archivos/file" {
		t.Fatal(m.calls)
	}
}
func TestNoStorageWhenDenied(t *testing.T) {
	m := &mock{status: 404}
	h := NewHandler(m)
	r := httptest.NewRequest("GET", "/laboratorio/espacio/descarga/1/p/file", nil)
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 || len(m.calls) != 1 {
		t.Fatal(w.Code, m.calls)
	}
}
func TestAuthAndPrivateChatProjection(t *testing.T) {
	m := &mock{data: []any{map[string]any{"ID_chat": "c", "DS_nombre": "test", "secret": "no"}}}
	h := NewHandler(m)
	r := httptest.NewRequest("GET", "/laboratorio/espacio/1/proyectos/p/areas/a/chats/c", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || len(m.calls) > 0 {
		t.Fatal(w.Code)
	}
	r.Header.Set("Authorization", "Bearer valid")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var obj map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &obj)
	if w.Code != 200 || obj["secret"] != nil {
		t.Fatal(w.Code, w.Body.String())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSupabaseCredentialsAndNoRedirect(t *testing.T) {
	var calls []string
	c := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.Header.Get("apikey") != "sb_publishable_test" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal(r.Header)
		}
		b := `{"id":"00000000-0000-0000-0000-000000000001"}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b)), Header: make(http.Header)}, nil
	})}
	s, e := NewSupabase("https://example.com", "sb_publishable_test", "server", c)
	if e != nil {
		t.Fatal(e)
	}
	ok, e := s.Verify(context.Background(), "test")
	if !ok || e != nil || len(calls) != 1 {
		t.Fatal(ok, e, calls)
	}
	if _, e = NewSupabase("http://example.com", "sb_publishable_test", "server", c); e == nil {
		t.Fatal("accepted non-HTTPS")
	}
}
func TestInvitationHashesToken(t *testing.T) {
	m := &invMock{}
	h := NewHandler(m)
	r := httptest.NewRequest("POST", "/laboratorio/invitaciones/canjear", strings.NewReader(`{"token":"`+strings.Repeat("a", 64)+`"}`))
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || m.proof == strings.Repeat("a", 64) || len(m.proof) != 64 {
		t.Fatal(w.Code, m.proof)
	}
}

type invMock struct{ proof string }

func (*invMock) Verify(context.Context, string) (bool, error) { return true, nil }
func (m *invMock) RPC(_ context.Context, _ string, _ string, p map[string]any) (any, int, error) {
	m.proof, _ = p["prueba"].(string)
	return 1, 0, nil
}
func (*invMock) Download(context.Context, string) (io.ReadCloser, error) { panic("unexpected") }
func TestWorkspaceRejectsInvalidAndProjectsRows(t *testing.T) {
	m := &mock{data: []any{map[string]any{"ID_mensaje": "m", "NU_orden": 1, "CD_rol": "user", "DS_contenido": "hi", "secret": "x"}}}
	h := NewHandler(m)
	for _, u := range []string{"/laboratorio/espacio/0/catalogo", "/laboratorio/espacio/1/proyectos/p/areas/a/chats?limite=101", "/laboratorio/espacio/1/proyectos/p/areas/a/chats/c/mensajes?despues=-2"} {
		r := httptest.NewRequest("GET", u, nil)
		r.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s: %d", u, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/laboratorio/espacio/1/proyectos/p/areas/a/chats/c/mensajes", nil)
	r.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestSessionFailureDenies(t *testing.T) {
	s, _ := NewSupabase("https://example.com", "sb_publishable_x", "server", &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
	})})
	h := NewHandler(s)
	r := httptest.NewRequest("GET", "/laboratorio/espacio/1/catalogo", nil)
	r.Header.Set("Authorization", "Bearer invalid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
func TestBoundaryPathQueryAndBody(t *testing.T) {
	m := &mock{data: []any{}}
	h := NewHandler(m)
	for _, u := range []string{"/laboratorio/espacio/descarga/2/p/%2F", "/laboratorio/espacio/1/proyectos/p/areas/a/chats?limite=1&limite=2", "/laboratorio/espacio/1/proyectos/p/areas/a/chats?limite=", "/laboratorio/espacio/1/proyectos/p/areas/a/chats/c/mensajes?despues="} {
		r := httptest.NewRequest("GET", u, nil)
		r.Header.Set("Authorization", "Bearer x")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Errorf("%s got %d", u, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/laboratorio/espacio/1/proyectos", strings.NewReader(`{"nombre":"x"}`+strings.Repeat(" ", 70*1024)))
	r.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal(w.Code)
	}
}
func TestRPCErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		pg   string
		want int
		err  bool
	}{{"misOrganizaciones", 403, "42501", 401, false}, {"crearOrganizacion", 400, "P0001", 400, false}, {"canjearInvitacion", 400, "P0001", 400, false}, {"canjearInvitacion", 401, "", 0, true}, {"listarChatsV2", 403, "PGRST301", 401, false}, {"listarChatsV2", 403, "42501", 404, false}, {"listarChatsV2", 400, "P0001", 404, false}, {"listarChatsV2", 400, "22023", 400, false}, {"resolverArchivoV2", 400, "P0001", 0, true}, {"resolverArchivoV2", 403, "42501", 404, false}} {
		t.Run(tc.name+tc.pg, func(t *testing.T) {
			s, _ := NewSupabase("https://example.com", "sb_publishable_x", "server", &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(`{"code":"` + tc.pg + `"}`)), Header: make(http.Header)}, nil
			})})
			_, status, e := s.RPC(context.Background(), tc.name, "Bearer x", nil)
			if status != tc.want || (e != nil) != tc.err {
				t.Fatal(status, e)
			}
		})
	}
}
func TestResolverAuthorizationRevocation(t *testing.T) {
	revoked := false
	calls := []string{}
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer user" {
			t.Fatal("unexpected credentials", r.Header)
		}
		if r.URL.Path == "/auth/v1/user" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"00000000-0000-4000-8000-000000000001"}`)), Header: make(http.Header)}, nil
		}
		if revoked {
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(`{"code":"42501"}`)), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[ {"ID_archivo":"f"} ]`)), Header: make(http.Header)}, nil
	})
	s, e := NewSupabase("https://example.com", "sb_publishable_x", "server", &http.Client{Transport: transport})
	if e != nil {
		t.Fatal(e)
	} // Denial after active identity must not read Storage.
	revoked = true
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/laboratorio/espacio/descarga/2/p/f", nil)
	r.Header.Set("Authorization", "Bearer user")
	NewHandler(s).ServeHTTP(w, r)
	if w.Code != 404 || len(calls) != 2 {
		t.Fatal(w.Code, calls)
	}
}
