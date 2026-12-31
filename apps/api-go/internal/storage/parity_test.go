package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLegacyRPCWireParity(t *testing.T) {
	type request struct {
		Path string
		Body map[string]any
	}
	var calls []request
	sha := digest([]byte("x"))
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer legacy-key" || r.Header.Get("apikey") != "legacy-key" {
			t.Error("legacy auth")
		}
		if r.URL.Path == "/storage/v1/object/tasky-private-workspace/p/"+sha {
			if r.Method != "POST" || r.Header.Get("x-upsert") != "true" || r.Header.Get("Content-Type") != "application/octet-stream" {
				t.Error("upload contract")
			}
			b, _ := io.ReadAll(r.Body)
			if string(b) != "x" {
				t.Error("bytes")
			}
			io.WriteString(w, `{}`)
			return
		}
		if r.URL.Path == "/storage/v1/object/authenticated/tasky-private-workspace/p/"+sha {
			if r.Method != "GET" {
				t.Error("download method")
			}
			io.WriteString(w, "x")
			return
		}
		if r.Method != "POST" {
			t.Error("RPC must post")
		}
		var b map[string]any
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
		}
		calls = append(calls, request{r.URL.Path, b})
		if r.URL.Path == "/rest/v1/rpc/tasky_chat_archivos_guardar" {
			io.WriteString(w, `"unchanged"`)
		} else if r.URL.Path == "/rest/v1/rpc/tasky_chat_archivos_listar" {
			io.WriteString(w, `[]`)
		} else {
			io.WriteString(w, `null`)
		}
	}))
	defer s.Close()
	r, e := NewRemote(Config{URL: s.URL, Key: "legacy-key", Client: s.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e := NewRemote(Config{URL: s.URL, Key: "legacy-key", Client: s.Client(), OrganizationID: 2}); e == nil {
		t.Fatal("legacy org escape")
	}
	ctx := context.Background()
	id := "c"
	base := map[string]any{"p_project": "p", "p_area": "a", "p_chat": "c"}
	for _, tc := range []struct {
		a, name string
		chat    *string
		extra   map[string]any
	}{{"read", "historialLeer", &id, nil}, {"append", "historialAnexar", &id, map[string]any{"p_entry": map[string]any{"role": "user"}}}, {"truncate", "historialTruncar", &id, nil}, {"summary", "historialGuardarResumen", &id, map[string]any{"p_summary": nil}}, {"list", "historialListar", nil, nil}, {"remove", "historialEliminar", nil, nil}, {"remove", "historialEliminar", &id, nil}, {"import", "historialImportar", &id, map[string]any{"p_entries": []any{}, "p_summary": nil}}} {
		if _, e = r.Chat(ctx, tc.a, "/tmp/p", "a", tc.chat, tc.extra); e != nil {
			t.Fatal(tc.a, e)
		}
		want := map[string]any{}
		for k, v := range base {
			want[k] = v
		}
		if tc.chat == nil {
			delete(want, "p_chat")
			if tc.a == "remove" {
				want["p_chat"] = nil
			}
		}
		for k, v := range tc.extra {
			want[k] = v
		}
		got := calls[len(calls)-1]
		if got.Path != "/rest/v1/rpc/"+tc.name || !reflect.DeepEqual(got.Body, want) {
			t.Fatal(got, want)
		}
	}
	if _, e := r.ListWorkspaces(ctx); e != nil {
		t.Fatal(e)
	}
	manifest := WorkspaceManifest{"files/a": sha}
	status, e := r.SaveWorkspace(ctx, "p", nil, manifest, map[string]int64{"files/a": 1})
	if e != nil || status != "unchanged" {
		t.Fatal(status, e)
	}
	b := calls[len(calls)-1].Body
	if b["p_esperado"] != nil || b["p_proyecto"] != "p" {
		t.Fatal(b)
	}
	if e = r.Upload(ctx, "p", sha, []byte("x")); e != nil {
		t.Fatal(e)
	}
	if b, e := r.Download(ctx, "p", sha); e != nil || string(b) != "x" {
		t.Fatal(string(b), e)
	}
}

type faultWorkspace struct {
	fakeWorkspace
	failDownload bool
	failUpload   bool
	failSave     bool
}

func (f *faultWorkspace) Download(c context.Context, p, s string) ([]byte, error) {
	if f.failDownload {
		return nil, errors.New("fail")
	}
	return f.fakeWorkspace.Download(c, p, s)
}
func (f *faultWorkspace) Upload(c context.Context, p, s string, b []byte) error {
	if f.failUpload {
		return errors.New("fail")
	}
	return f.fakeWorkspace.Upload(c, p, s, b)
}
func (f *faultWorkspace) SaveWorkspace(c context.Context, p string, prior, current WorkspaceManifest, sizes map[string]int64) (string, error) {
	if f.failSave {
		return "", errors.New("fail")
	}
	return f.fakeWorkspace.SaveWorkspace(c, p, prior, current, sizes)
}
func TestHydrationAndSyncFailureInjection(t *testing.T) {
	ctx := context.Background()
	sha := digest([]byte("x"))
	f := &faultWorkspace{fakeWorkspace: fakeWorkspace{records: []WorkspaceRecord{{ProjectID: "p", Manifest: WorkspaceManifest{"files/a": sha}}}, objects: map[string][]byte{sha: []byte("bad")}, status: "saved"}}
	w, _ := NewWorkspace(f)
	base := t.TempDir()
	os.Chmod(base, 0700)
	root := filepath.Join(base, "p")
	if e := w.Hydrate(ctx, base); e == nil {
		t.Fatal("corrupt object accepted")
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("partial cache leaked")
	}
	if e := w.AssertReadable(root); e == nil {
		t.Fatal("failed hydration not fail-closed")
	}
	f.objects[sha] = []byte("x")
	if e := w.Hydrate(ctx, base); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(root, "files/a"), []byte("new"), 0600)
	f.failUpload = true
	if e := w.Sync(ctx, root); e != ErrStorageUnavailable {
		t.Fatal(e)
	}
	if f.saves != 0 {
		t.Fatal("manifest saved despite failed upload")
	}
	f.failUpload = false
	if e := w.Sync(ctx, root); e != ErrStorageUnavailable {
		t.Fatal("unsafe replay", e)
	}
	if f.uploads != 0 {
		t.Fatal("replayed dirty cache")
	}
}
