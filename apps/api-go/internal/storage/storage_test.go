package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRemoteContracts(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("apikey") != "sb_secret_test" || r.Header.Get("Authorization") != "" {
			t.Error("incorrect credentials")
		}
		switch r.URL.Path {
		case "/rest/v1/proyectos":
			if r.URL.Query().Get("BL_estado") != "eq.true" || r.URL.Query().Get("ID_organizacion") != "eq.1" {
				t.Error("missing filters")
			}
			if strings.HasPrefix(r.URL.Query().Get("ID_proyecto"), "gt.") {
				io.WriteString(w, `[]`)
			} else {
				io.WriteString(w, `[{"ID_proyecto":"p1"}]`)
			}
		case "/rest/v1/rpc/leerCatalogoProyecto":
			io.WriteString(w, `{"areas":[],"activeAreaId":"a","projectName":"P"}`)
		case "/rest/v1/rpc/historialAnexar":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if b["p_project"] != "p1" || b["p_area"] != "a" || b["p_chat"] != "c" {
				t.Error(b)
			}
			io.WriteString(w, `true`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.Error(w, "unexpected", 500)
		}
	}))
	defer s.Close()
	r, e := NewRemote(Config{URL: s.URL, Key: "sb_secret_test", Client: s.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	p, e := r.ListProjects(ctx)
	if e != nil || len(p) != 1 || p[0].ID != "p1" {
		t.Fatal(p, e)
	}
	c, e := r.GetAreas(ctx, "p1")
	if e != nil || c.ActiveAreaID != "a" {
		t.Fatal(c, e)
	}
	id := "c"
	if _, e = r.Chat(ctx, "append", "/tmp/p1", "a", &id, map[string]any{"p_entry": map[string]any{"text": "x"}}); e != nil {
		t.Fatal(e)
	}
	if _, e = r.Chat(ctx, "read", "/tmp/p1", "../a", &id, nil); e == nil {
		t.Fatal("traversal")
	}
	if len(calls) != 4 {
		t.Fatal(calls)
	}
}
func TestConfigAndRedirect(t *testing.T) {
	for _, v := range []Config{{URL: "http://example.com", Key: "secret", OrganizationID: 1}, {URL: "https://example.com/x", Key: "secret", OrganizationID: 1}, {URL: "https://example.com", Key: "sb_publishable_x", OrganizationID: 1}, {URL: "https://example.com", Key: "secret"}} {
		if _, e := NewRemote(v); e == nil {
			t.Fatal(v)
		}
	}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "https://example.com/", 302) }))
	defer s.Close()
	r, e := NewRemote(Config{URL: s.URL, Key: "key", Client: s.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.ListProjects(context.Background()); e != ErrCatalogUnavailable {
		t.Fatal(e)
	}
}

type fakeWorkspace struct {
	records        []WorkspaceRecord
	objects        map[string][]byte
	status         string
	uploads, saves int
}

func (f *fakeWorkspace) ListWorkspaces(context.Context) ([]WorkspaceRecord, error) {
	return f.records, nil
}
func (f *fakeWorkspace) Download(_ context.Context, _ string, sha string) ([]byte, error) {
	return f.objects[sha], nil
}
func (f *fakeWorkspace) Upload(_ context.Context, _, sha string, b []byte) error {
	f.uploads++
	f.objects[sha] = b
	return nil
}
func (f *fakeWorkspace) SaveWorkspace(_ context.Context, _ string, _, _ WorkspaceManifest, _ map[string]int64) (string, error) {
	f.saves++
	return f.status, nil
}
func TestWorkspaceHydratePublishAndFailure(t *testing.T) {
	ctx := context.Background()
	b := []byte("hello")
	sha := digest(b)
	f := &fakeWorkspace{objects: map[string][]byte{sha: b}, status: "saved", records: []WorkspaceRecord{{ProjectID: "p1", Manifest: WorkspaceManifest{"files/a.txt": sha}}}}
	w, _ := NewWorkspace(f)
	base := t.TempDir()
	os.Chmod(base, 0700)
	if e := w.Hydrate(ctx, base); e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "p1")
	got, e := os.ReadFile(filepath.Join(root, "files/a.txt"))
	if e != nil || string(got) != "hello" {
		t.Fatal(string(got), e)
	}
	if e = w.Sync(ctx, root); e != nil || f.saves != 0 {
		t.Fatal(e, f.saves)
	}
	if e = os.WriteFile(filepath.Join(root, "files/b.txt"), []byte("new"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = w.Sync(ctx, root); e != nil || f.uploads != 1 || f.saves != 1 {
		t.Fatal(e, f.uploads, f.saves)
	}
	f.status = "conflict"
	os.WriteFile(filepath.Join(root, "rules.md"), []byte("x"), 0600)
	if e = w.Sync(ctx, root); e != ErrStorageUnavailable {
		t.Fatal(e)
	}
	if e = w.AssertReadable(root); e != ErrStorageUnavailable {
		t.Fatal(e)
	}
}
func TestWorkspaceRejectsBadManifestAndSymlinks(t *testing.T) {
	f := &fakeWorkspace{records: []WorkspaceRecord{{ProjectID: "p", Manifest: WorkspaceManifest{"../bad": strings.Repeat("a", 64)}}}}
	w, _ := NewWorkspace(f)
	if e := w.Hydrate(context.Background(), t.TempDir()); e == nil {
		t.Fatal("unsafe manifest")
	}
	root := filepath.Join(t.TempDir(), "p")
	os.MkdirAll(root, 0700)
	os.Symlink(t.TempDir(), filepath.Join(root, "files"))
	if _, e := w.Publish(context.Background(), root, PublishOptions{}); e == nil {
		t.Fatal("symlink")
	}
	if _, e := SafeJoin(root, "../bad"); e == nil {
		t.Fatal("traversal")
	}
}

func TestWorkspaceRejectsSymlinkEscape(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	outside := t.TempDir()
	os.Symlink(outside, filepath.Join(base, "p"))
	f := &fakeWorkspace{records: []WorkspaceRecord{{ProjectID: "p", Manifest: WorkspaceManifest{"files/a": digest([]byte("x"))}}}, objects: map[string][]byte{}}
	w, _ := NewWorkspace(f)
	if e := w.Hydrate(ctx, base); e == nil {
		t.Fatal("hydrate accepted preexisting symlink")
	}
	if _, e := w.Publish(ctx, filepath.Join(base, "p"), PublishOptions{}); e == nil {
		t.Fatal("publish accepted symlink root")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatal("wrote outside cache")
	}
}
