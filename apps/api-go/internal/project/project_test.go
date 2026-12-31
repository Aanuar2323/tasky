package project

import (
	"bytes"
	"encoding/json"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMockProjectContracts(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/proyectos":
			if r.URL.Query().Get("BL_estado") != "eq.true" || r.URL.Query().Get("ID_organizacion") != "eq.1" {
				t.Error("missing filters")
			}
			if r.URL.Query().Get("ID_proyecto") == "" {
				io.WriteString(w, `[{"ID_proyecto":"p1"}]`)
			} else {
				io.WriteString(w, `[]`)
			}
		case "/rest/v1/rpc/leerCatalogoProyecto":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			if b["p_proyecto"] == "p1" {
				c := storage.InitialProjectCatalog()
				c.ProjectName = "Test"
				json.NewEncoder(w).Encode(c)
			} else {
				io.WriteString(w, "null")
			}
		default:
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer s.Close()
	r, e := storage.NewRemote(storage.Config{URL: s.URL, Key: "sb_secret_test", Client: s.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	ws, e := storage.NewWorkspace(r)
	if e != nil {
		t.Fatal(e)
	}
	cache := t.TempDir()
	h := Handler{Remote: r, Workspace: ws, Cache: cache}
	mux := http.NewServeMux()
	h.Register(mux)
	for _, tt := range []struct {
		method, path, body string
		status             int
		contains           string
	}{{"GET", "/api/projects", "", 200, `"id":"p1"`}, {"GET", "/api/projects/p1/areas", "", 200, `"activeAreaId":"a1"`}, {"GET", "/api/projects/p1/rules?areaId=a1", "", 200, "Reglas del área"}, {"GET", "/api/projects/p1/rules?areaId=a4", "", 404, "area not found"}, {"GET", "/api/projects/missing/areas", "", 404, "No encontrado"}, {"POST", "/api/projects/p1/file", `{"path":"info/areas.json","content":"x"}`, 409, "catálogo"}, {"GET", "/api/projects/p1/file?path=../../outside", "", 400, "Ruta inválida"}, {"GET", "/api/projects/p1/preview?path=rules.md", "", 403, "Vista previa"}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
		mux.ServeHTTP(w, req)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.contains) {
			t.Errorf("%s %s: %d %s", tt.method, tt.path, w.Code, w.Body.String())
		}
	}
	if _, e = os.Stat(filepath.Join(cache, "p1", "rules.md")); e != nil {
		t.Fatal(e)
	}
}

func TestMutationsWithRemoteAndPython(t *testing.T) {
	var mu sync.Mutex
	catalogs := map[string]storage.Catalog{}
	c := storage.InitialProjectCatalog()
	c.ProjectName = "Test"
	catalogs["p1"] = c
	manifests := map[string]storage.WorkspaceManifest{}
	objects := map[string][]byte{}
	logs := []map[string]any{}
	failSync := false
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "DELETE" {
			t.Error("remote physical deletion")
			w.WriteHeader(500)
			return
		}
		switch r.URL.Path {
		case "/rest/v1/rpc/leerCatalogoProyecto":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			if c, ok := catalogs[b["p_proyecto"]]; ok {
				json.NewEncoder(w).Encode(c)
			} else {
				io.WriteString(w, "null")
			}
		case "/rest/v1/rpc/guardarCatalogoProyecto":
			var b struct {
				ID      string          `json:"p_proyecto"`
				Name    *string         `json:"p_nombre"`
				Catalog storage.Catalog `json:"p_catalogo"`
			}
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
				t.Error(e)
			}
			b.Catalog.ProjectName = catalogs[b.ID].ProjectName
			if b.Name != nil {
				b.Catalog.ProjectName = *b.Name
			}
			catalogs[b.ID] = b.Catalog
			io.WriteString(w, `true`)
		case "/rest/v1/rpc/tasky_chat_archivos_guardar":
			var b struct {
				ID       string                    `json:"p_proyecto"`
				Expected storage.WorkspaceManifest `json:"p_esperado"`
				Index    storage.WorkspaceManifest `json:"p_indice"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			if failSync {
				w.WriteHeader(500)
				return
			}
			if !reflect.DeepEqual(manifests[b.ID], b.Expected) {
				t.Errorf("manifest conflict: %v %v", manifests[b.ID], b.Expected)
				io.WriteString(w, `"conflict"`)
				return
			}
			manifests[b.ID] = b.Index
			io.WriteString(w, `"saved"`)
		case "/rest/v1/rpc/historialAnexar":
			var b struct {
				Project string         `json:"p_project"`
				Area    string         `json:"p_area"`
				Chat    string         `json:"p_chat"`
				Entry   map[string]any `json:"p_entry"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			if b.Project != "p1" || b.Area != "a1" || b.Chat != "c1" {
				t.Error(b)
			}
			logs = append(logs, b.Entry)
			io.WriteString(w, `true`)
		case "/rest/v1/rpc/historialListar":
			json.NewEncoder(w).Encode([]any{map[string]any{"chatId": "c1", "entries": logs}})
		default:
			if strings.HasPrefix(r.URL.Path, "/storage/v1/object/tasky-private-workspace/") && r.Method == "POST" {
				b, _ := io.ReadAll(r.Body)
				objects[r.URL.Path] = b
				io.WriteString(w, `{}`)
			} else {
				t.Error("unexpected request", r.URL.Path)
				w.WriteHeader(500)
			}
		}
	}))
	defer s.Close()
	remote, e := storage.NewRemote(storage.Config{URL: s.URL, Key: "sb_secret_test", Client: s.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	workspace, _ := storage.NewWorkspace(remote)
	cli, _ := filepath.Abs("../../../api/docengine/cli.py")
	h := Handler{Remote: remote, Workspace: workspace, Cache: t.TempDir(), Docs: docengine.Client{CLIPath: cli}}
	mux := http.NewServeMux()
	h.Register(mux)
	call := func(method, endpoint, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, endpoint, strings.NewReader(body))
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: expected %d got %d %s", method, endpoint, status, w.Code, w.Body.String())
		}
		return w
	}
	base := "/api/projects/p1/"
	p := call("POST", "/api/projects", `{"name":"Nuevo"}`, 200)
	var created map[string]string
	json.Unmarshal(p.Body.Bytes(), &created)
	if created["id"] == "" {
		t.Fatal("missing id")
	}
	call("PUT", base+"rules", `{"areaId":"a1","markdown":"regla"}`, 200)
	if w := call("GET", base+"rules?areaId=a1", "", 200); !strings.Contains(w.Body.String(), "regla") {
		t.Fatal(w.Body.String())
	}
	call("POST", base+"file", `{"path":"files/test.txt","content":"hola"}`, 200)
	if w := call("GET", base+"file?path=files/test.txt", "", 200); !strings.Contains(w.Body.String(), "hola") {
		t.Fatal(w.Body.String())
	}
	mu.Lock()
	oldHash := manifests["p1"]["files/test.txt"]
	mu.Unlock()
	call("DELETE", base+"file", `{"path":"files/test.txt"}`, 200)
	call("GET", base+"file?path=files/test.txt", "", 404)
	mu.Lock()
	if manifests["p1"]["files/test.txt"] != "" || objects["/storage/v1/object/tasky-private-workspace/p1/"+oldHash] == nil {
		t.Error("expected logical manifest removal only")
	}
	mu.Unlock()
	var multipartBody bytes.Buffer
	mp := multipart.NewWriter(&multipartBody)
	f, _ := mp.CreateFormFile("file", "texto.md")
	io.WriteString(f, "# ejemplo")
	mp.WriteField("path", "files/uploads")
	mp.Close()
	req := httptest.NewRequest("POST", base+"upload", &multipartBody)
	req.Header.Set("Content-Type", mp.FormDataContentType())
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("GET", base+"preview?path=files/uploads/texto.md", "", 200); !strings.Contains(w.Body.String(), "markdown") {
		t.Fatal(w.Body.String())
	}
	if w := call("GET", base+"download?path=files/uploads/texto.md", "", 200); w.Body.String() != "# ejemplo" {
		t.Fatal(w.Body.String())
	}
	call("POST", base+"generate", `{"type":"docx","areaId":"a1","chatId":"c1","filename":"informe","data":{}}`, 422)
	call("POST", base+"generate", `{"type":"docx","areaId":"a1","chatId":"old","data":{}}`, 404)
	call("POST", base+"generate", `{"type":"docx","areaId":"a1","chatId":"c1","filename":"informe","data":{"sections":[{"type":"paragraph","text":"Hola"}]}}`, 200)
	if w := call("GET", base+"download?path=files/generated/informe.docx", "", 200); !bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
		t.Fatal("not OOXML")
	}
	if w := call("GET", base+"generated?areaId=a1", "", 200); !strings.Contains(w.Body.String(), "informe.docx") {
		t.Fatal(w.Body.String())
	}
	call("POST", base+"add-to-history", `{"filePath":"files/generated/informe.docx","areaId":"a1","summary":"sintético"}`, 200)
	if w := call("GET", base+"generated-history?areaId=a1", "", 200); !strings.Contains(w.Body.String(), "sintético") {
		t.Fatal(w.Body.String())
	}
	call("GET", "/api/projects/"+created["id"]+"/download?path=files/generated/informe.docx", "", 404)
	w = call("POST", base+"tasks", `{"title":"prueba","body":"todo"}`, 200)
	var task map[string]string
	json.Unmarshal(w.Body.Bytes(), &task)
	b, _ := json.Marshal(map[string]string{"taskPath": task["taskPath"]})
	call("POST", base+"complete", string(b), 200)
	call("DELETE", base+"chat", `{"areaId":"a1","chatId":"c1"}`, 200)
	call("GET", base+"download?path=files/generated/informe.docx", "", 404)
	if w := call("GET", base+"generated?areaId=a1", "", 200); strings.Contains(w.Body.String(), "informe.docx") {
		t.Fatal("inactive chat file exposed")
	}
	call("DELETE", base+"area", `{"areaId":"a1"}`, 200)
	call("GET", base+"generated-history?areaId=a1", "", 404)
	mu.Lock()
	failSync = true
	mu.Unlock()
	call("POST", base+"file", `{"path":"files/fail.txt","content":"not committed"}`, 503)
	call("GET", base+"file?path=files/fail.txt", "", 503)
}

func TestDifferentialNodeContract(t *testing.T) {
	if _, e := os.Stat("../../../../node_modules/zod/package.json"); e != nil {
		t.Skip("historical Node dependencies unavailable")
	}
	node, e := exec.LookPath("node")
	if e != nil {
		t.Skip("Node unavailable")
	}
	cmd := exec.Command(node, "node_contract.mjs")
	cmd.Env = append(os.Environ(), "NODE_TEST_CONTEXT=child-v8", "TASKY_CHAT_STORAGE=local", "STORAGE_ROOT="+t.TempDir(), "PORT=0", "TASKY_API_BIND_HOST=127.0.0.1", "RATE_LIMIT_MAX=1000")
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("Node fixture: %v %s", e, out)
	}
	var expected map[string]struct {
		Status int
		Body   any
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "CONTRACT_JSON ") {
			if e = json.Unmarshal([]byte(strings.TrimPrefix(line, "CONTRACT_JSON ")), &expected); e != nil {
				t.Fatal(e)
			}
		}
	}
	if len(expected) == 0 {
		t.Fatalf("no fixture output: %s", out)
	}
	c := storage.InitialProjectCatalog()
	c.ProjectName = "Test"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/rpc/leerCatalogoProyecto":
			json.NewEncoder(w).Encode(c)
		case "/rest/v1/rpc/guardarCatalogoProyecto":
			var b struct {
				Catalog storage.Catalog `json:"p_catalogo"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			c = b.Catalog
			c.ProjectName = "Test"
			io.WriteString(w, `true`)
		case "/rest/v1/rpc/tasky_chat_archivos_guardar":
			io.WriteString(w, `"saved"`)
		case "/rest/v1/rpc/historialAnexar":
			io.WriteString(w, `true`)
		default:
			if strings.HasPrefix(r.URL.Path, "/storage/v1/object/tasky-private-workspace/") {
				io.WriteString(w, `{}`)
			} else {
				t.Errorf("unexpected request %s", r.URL.Path)
				w.WriteHeader(500)
			}
		}
	}))
	defer server.Close()
	remote, e := storage.NewRemote(storage.Config{URL: server.URL, Key: "sb_secret_test", Client: server.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	ws, _ := storage.NewWorkspace(remote)
	cli, _ := filepath.Abs("../../../api/docengine/cli.py")
	h := Handler{Remote: remote, Workspace: ws, Cache: t.TempDir(), Docs: docengine.Client{CLIPath: cli}}
	mux := http.NewServeMux()
	h.Register(mux)
	p := "/api/projects/p1"
	tests := []struct{ key, method, path, body string }{{"createEmpty", "POST", "/api/projects", `{"name":""}`}, {"createType", "POST", "/api/projects", `{"name":123}`}, {"invalidId", "GET", "/api/projects/bad%20id/areas", ""}, {"areasEmpty", "PUT", p + "/areas", `{}`}, {"fileMissing", "POST", p + "/file", `{}`}, {"rulesMissing", "PUT", p + "/rules", `{}`}, {"tasksMissing", "POST", p + "/tasks", `{}`}, {"completeMissing", "POST", p + "/complete", `{}`}, {"generateMissing", "POST", p + "/generate", `{}`}, {"historyMissing", "POST", p + "/add-to-history", `{}`}, {"chatMissing", "DELETE", p + "/chat", `{}`}, {"areaMissing", "DELETE", p + "/area", `{}`}, {"downloadMissing", "GET", p + "/download", ""}, {"previewForbidden", "GET", p + "/preview?path=rules.md", ""}, {"generatedInvalid", "GET", p + "/generated", ""}, {"historyInvalid", "GET", p + "/generated-history", ""}, {"rulesUnknown", "GET", p + "/rules?areaId=a99", ""}, {"rulesInvalid", "GET", p + "/rules?areaId=bad%20id", ""}, {"areasOK", "GET", p + "/areas", ""}, {"ruleOK", "GET", p + "/rules?areaId=a1", ""}, {"treeOK", "GET", p + "/tree?areaId=a1", ""}, {"fileOK", "GET", p + "/file?path=rules.md", ""}, {"nestedIssues", "PUT", p + "/areas", `{"areas":[{"id":"bad space","name":"","pinned":1,"chats":[{"id":"","name":5}],"activeChatId":""}],"activeAreaId":""}`}, {"filenameTooLong", "POST", p + "/generate", `{"type":"docx","areaId":"a1","chatId":"c1","filename":"` + strings.Repeat("x", 121) + `"}`}, {"wrongType", "POST", p + "/generate", `{"type":{},"areaId":1,"chatId":null}`}}
	tests = append(tests, []struct{ key, method, path, body string }{
		{"writeOK", "POST", p + "/file", `{"path":"files/p.txt","content":"hola"}`}, {"readOK", "GET", p + "/file?path=files/p.txt", ""}, {"deleteOK", "DELETE", p + "/file", `{"path":"files/p.txt"}`}, {"deletedMissing", "GET", p + "/file?path=files/p.txt", ""}, {"rulePut", "PUT", p + "/rules", `{"areaId":"a1","markdown":"regla"}`}, {"ruleRead", "GET", p + "/rules?areaId=a1", ""}, {"generateOK", "POST", p + "/generate", `{"type":"docx","areaId":"a1","chatId":"c1","filename":"prueba","data":{"sections":[{"type":"paragraph","text":"Hola mundo"}]}}`}, {"editOK", "POST", p + "/generate", `{"type":"docx","areaId":"a1","chatId":"c1","editPath":"files/generated/prueba.docx","editChanges":{"replace":[{"find":"mundo","replace":"equipo"}]}}`}, {"saveHistory", "POST", p + "/add-to-history", `{"filePath":"files/generated/prueba.docx","areaId":"a1","summary":"test"}`}, {"deleteChat", "DELETE", p + "/chat", `{"areaId":"a1","chatId":"c1"}`}, {"areasAfterChat", "GET", p + "/areas", ""}, {"deleteArea", "DELETE", p + "/area", `{"areaId":"a1"}`}, {"areasAfterArea", "GET", p + "/areas", ""},
	}...)
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
			var actual any
			if e = json.Unmarshal(w.Body.Bytes(), &actual); e != nil {
				t.Fatal(e)
			}
			want, ok := expected[tt.key]
			if !ok {
				t.Fatal("missing Node fixture")
			}
			if w.Code != want.Status || !reflect.DeepEqual(actual, want.Body) {
				t.Errorf("Node=%d %+v\nGo=%d %+v", want.Status, want.Body, w.Code, actual)
			}
		})
	}
}

func TestIndependentProjectLocks(t *testing.T) {
	h := &Handler{}
	unlock := h.LockProject("p1")
	acquired := make(chan struct{})
	done := make(chan struct{})
	go func() { close(acquired); release := h.LockProject("p1"); defer release(); close(done) }()
	<-acquired
	independent := make(chan struct{})
	go func() { release := h.LockProject("p2"); defer release(); close(independent) }()
	select {
	case <-independent:
	case <-time.After(time.Second):
		t.Fatal("unrelated project blocked")
	}
	select {
	case <-done:
		t.Fatal("same project was not serialized")
	default:
	}
	unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("queued project did not acquire lock")
	}
	deadline := time.Now().Add(time.Second)
	for {
		h.lockMu.Lock()
		n := len(h.projectLocks)
		h.lockMu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lock entries leaked")
		}
		time.Sleep(time.Millisecond)
	}
}
