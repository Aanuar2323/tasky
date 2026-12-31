package chat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type testWS struct{}

func (testWS) ListWorkspaces(context.Context) ([]storage.WorkspaceRecord, error) { return nil, nil }
func (testWS) Download(context.Context, string, string) ([]byte, error)          { return nil, nil }
func (testWS) Upload(context.Context, string, string, []byte) error              { return nil }
func (testWS) SaveWorkspace(context.Context, string, storage.WorkspaceManifest, storage.WorkspaceManifest, map[string]int64) (string, error) {
	return "saved", nil
}
func TestLegacyHTTP(t *testing.T) {
	entries := []Object{}
	calls := 0
	var lastPayload string
	db := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/rpc/leerCatalogoProyecto":
			io.WriteString(w, `{"areas":[{"id":"a","name":"Area","chats":[{"id":"c","name":"Chat"}]}],"activeAreaId":"a","projectName":"P"}`)
		case "/rest/v1/rpc/historialLeer":
			json.NewEncoder(w).Encode(Object{"entries": entries, "summary": nil})
		case "/rest/v1/rpc/historialTruncar":
			for i := len(entries) - 1; i >= 0; i-- {
				if str(entries[i]["role"]) == "user" {
					entries = entries[:i+1]
					json.NewEncoder(w).Encode(Object{"lastUser": entries[i], "removed": 1})
					return
				}
			}
			io.WriteString(w, `{"lastUser":null,"removed":0}`)
		case "/rest/v1/rpc/historialAnexar":
			var raw Object
			json.NewDecoder(r.Body).Decode(&raw)
			entries = append(entries, obj(raw["p_entry"]))
			io.WriteString(w, "true")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.Error(w, "unexpected", 500)
		}
	}))
	defer db.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, _ := io.ReadAll(r.Body)
		lastPayload = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls == 5 || calls == 6 {
			payload := Object{"choices": []Object{{"delta": Object{"tool_calls": []Object{{"index": 0, "id": "tool", "function": Object{"name": "generate_file", "arguments": `{"type":"docx","filename":"informe.docx","data":{"sections":[{"type":"paragraph","text":"Documento sintético"}]}}`}}}}, "finish_reason": "tool_calls"}}}
			if calls == 6 {
				payload = Object{"choices": []Object{{"delta": Object{"tool_calls": []Object{{"index": 0, "id": "edit", "function": Object{"name": "edit_file", "arguments": `{"path":"files/generated/informe.docx","changes":{"replace":[{"find":"Documento sintético","replace":"Documento editado"}]}}`}}}}, "finish_reason": "tool_calls"}}}
			}
			b, _ := json.Marshal(payload)
			io.WriteString(w, "data: "+string(b)+"\n\ndata: [DONE]\n\n")
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Respuesta\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	remote, e := storage.NewRemote(storage.Config{URL: db.URL, Key: "sb_secret_test", Client: db.Client(), OrganizationID: 1})
	if e != nil {
		t.Fatal(e)
	}
	ws, e := storage.NewWorkspace(testWS{})
	if e != nil {
		t.Fatal(e)
	}
	cli, _ := filepath.Abs("../../../api/docengine/cli.py")
	h := Handler{Remote: remote, Workspace: ws, Cache: t.TempDir(), Docs: docengine.Client{CLIPath: cli}, Client: &llm.Client{HTTP: provider.Client()}, Target: func(context.Context) (llm.Target, llm.Model, error) {
		return llm.Target{Provider: "openrouter", BaseURL: provider.URL, APIKey: "test", Model: "m"}, llm.Model{ContextLength: 32768, Vision: true}, nil
	}}
	mux := http.NewServeMux()
	h.Register(mux)
	r := httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(`{"areaId":"a","chatId":"c","message":"Hola"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Respuesta") || calls != 1 || len(entries) != 2 {
		t.Fatalf("status=%d body=%s calls=%d entries=%v", w.Code, w.Body.String(), calls, entries)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/projects/p/chatlog?areaId=a&chatId=c", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Respuesta") {
		t.Fatalf("GET %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(lastPayload, "Proyecto: P.") {
		t.Fatal("project name missing from prompt")
	}
	// Regeneration reuses the previous user and appends only a new assistant.
	r = httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(`{"areaId":"a","chatId":"c","regenerate":true}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || strings.Count(w.Body.String(), "event: delta") != 1 || !strings.Contains(w.Body.String(), "event: done") || calls != 2 || len(entries) != 2 {
		t.Fatalf("regen %d %s %d %v", w.Code, w.Body.String(), calls, entries)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("areaId", "a")
	_ = mw.WriteField("chatId", "c")
	_ = mw.WriteField("message", "Lee adjunto")
	file, e := mw.CreateFormFile("attachments", "test.txt")
	if e != nil {
		t.Fatal(e)
	}
	_, _ = io.WriteString(file, "contenido sintético")
	_ = mw.Close()
	r = httptest.NewRequest("POST", "/api/projects/p/chat", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || calls != 3 || len(entries) != 4 || entries[2]["attachments"] == nil {
		t.Fatalf("adjunto %d %s %d %v", w.Code, w.Body.String(), calls, entries)
	}
	if !strings.Contains(lastPayload, "contenido sintético") {
		t.Fatalf("adjunto no llegó al contexto: %s", lastPayload)
	}
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	_ = mw.WriteField("areaId", "a")
	_ = mw.WriteField("chatId", "c")
	_ = mw.WriteField("message", "Ver imagen")
	file, e = mw.CreateFormFile("attachments", "pixel.png")
	if e != nil {
		t.Fatal(e)
	}
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a5C8AAAAASUVORK5CYII=")
	_, _ = file.Write(png)
	_ = mw.Close()
	r = httptest.NewRequest("POST", "/api/projects/p/chat", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || calls != 4 || !strings.Contains(lastPayload, "data:image/png;base64,") {
		t.Fatalf("visión %d calls %d", w.Code, calls)
	}
	r = httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(`{"areaId":"a","chatId":"c","message":"Genera documento"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || calls != 5 || !strings.Contains(w.Body.String(), "event: file") || strings.Count(w.Body.String(), "event: done") != 1 || len(entries) != 8 {
		t.Fatalf("doc %d calls=%d entries=%d body=%s", w.Code, calls, len(entries), w.Body.String())
	}
	fileMeta := obj(entries[7]["file"])
	if fileMeta == nil {
		t.Fatal("missing file")
	}
	z, e := zip.OpenReader(filepath.Join(h.Cache, "p", str(fileMeta["url"])))
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	found := false
	for _, f := range z.File {
		if f.Name == "word/document.xml" {
			found = true
		}
	}
	if !found {
		t.Fatal("invalid OOXML")
	}
	side := docengine.ReadSourceSidecar(filepath.Join(h.Cache, "p", "files/generated"), str(fileMeta["name"]))
	if side["data"] == nil || str(side["areaId"]) != "a" || str(side["chatId"]) != "c" {
		t.Fatalf("sidecar %+v", side)
	}
	r = httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(`{"areaId":"a","chatId":"c","message":"Edita documento"}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || calls != 6 || len(entries) != 10 {
		t.Fatalf("edit %d calls=%d entries=%d body=%s", w.Code, calls, len(entries), w.Body.String())
	}
	edited := obj(entries[9]["file"])
	if edited == nil || str(edited["url"]) == str(fileMeta["url"]) {
		t.Fatalf("file edit %+v", edited)
	}
	readDoc := func(rel string) string {
		z, e := zip.OpenReader(filepath.Join(h.Cache, "p", rel))
		if e != nil {
			t.Fatal(e)
		}
		defer z.Close()
		for _, f := range z.File {
			if f.Name == "word/document.xml" {
				fd, e := f.Open()
				if e != nil {
					t.Fatal(e)
				}
				defer fd.Close()
				b, _ := io.ReadAll(fd)
				return string(b)
			}
		}
		return ""
	}
	if !strings.Contains(readDoc(str(edited["url"])), "Documento editado") || !strings.Contains(readDoc(str(fileMeta["url"])), "Documento sintético") {
		t.Fatal("edited/original content mismatch")
	}

}
func TestDecodeRejects(t *testing.T) {
	for _, body := range []string{`{"areaId":"..","chatId":"c","message":"x"}`, `{"areaId":"a","chatId":"c","message":""}`, `{"areaId":"a","chatId":"c","message":"x","reasoningEffort":"bad value"}`} {
		r := httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(body))
		r.SetPathValue("id", "p")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if _, ok := decodeTurn(w, r); ok || w.Code != 400 {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
}

func TestErrorContract(t *testing.T) {
	n, k, h := errorContract(&llm.Error{Kind: "rate_limited", Status: 429, Retriable: true})
	if n != 429 || k != "rate_limited" || h["title"] != "Límite de peticiones" || h["retriable"] != true {
		t.Fatalf("%d %s %v", n, k, h)
	}
}
func TestOversizedJSON(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/projects/p/chat", strings.NewReader(`{"areaId":"a","chatId":"c","message":"`+strings.Repeat("x", 10<<20)+`"}`))
	r.SetPathValue("id", "p")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	if _, ok := decodeTurn(w, r); ok || w.Code != 413 {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestChatGPTOptInFailClosed(t *testing.T) {
	for _, allow := range []bool{false, true} {
		h := &Handler{AllowChatGPT: allow, Client: &llm.Client{}, Target: func(context.Context) (llm.Target, llm.Model, error) {
			return llm.Target{Provider: "chatgpt", Model: "m"}, llm.Model{ID: "m"}, nil
		}}
		d := legacyDeps{h: h}
		_, _, _, e := d.Validate(context.Background(), TurnRequest{})
		if e == nil {
			t.Fatalf("unexpected access allow=%v", allow)
		}
	}
	h := &Handler{Client: &llm.Client{}, Target: func(context.Context) (llm.Target, llm.Model, error) {
		return llm.Target{}, llm.Model{}, &llm.Error{Kind: "rate_limited", Status: 429}
	}}
	d := legacyDeps{h: h}
	_, _, _, e := d.Validate(context.Background(), TurnRequest{})
	_, kind, _ := errorContract(e)
	if kind != "rate_limited" {
		t.Fatalf("lost typed error %v", e)
	}
}
