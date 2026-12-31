package project

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const rulesFile = storage.AreaRulesFile

type Handler struct {
	Remote       *storage.Remote
	Workspace    *storage.Workspace
	Cache        string
	Docs         docengine.Client
	mu           sync.Mutex
	lockMu       sync.Mutex
	projectLocks map[string]*projectLock
}
type area struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Pinned       *bool  `json:"pinned,omitempty"`
	Chats        []chat `json:"chats"`
	ActiveChatID string `json:"activeChatId"`
}
type chat struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Pinned *bool  `json:"pinned,omitempty"`
}

func areas(c *storage.Catalog) []area {
	out := []area{}
	for _, raw := range c.Areas {
		var a area
		if json.Unmarshal(raw, &a) == nil && storage.ValidID(a.ID) {
			out = append(out, a)
		}
	}
	return out
}
func hasArea(c *storage.Catalog, id string) bool {
	for _, a := range areas(c) {
		if a.ID == id {
			return true
		}
	}
	return false
}
func setAreas(c *storage.Catalog, a []area) {
	c.Areas = []json.RawMessage{}
	for _, v := range a {
		b, _ := json.Marshal(v)
		c.Areas = append(c.Areas, b)
	}
}
func validCatalog(c *storage.Catalog) bool {
	if c.Areas == nil || c.ActiveAreaID == "" {
		return false
	}
	aa := areas(c)
	if len(aa) != len(c.Areas) {
		return false
	}
	for _, a := range aa {
		if a.Name == "" || len([]rune(a.Name)) > 120 || a.ActiveChatID == "" || a.Chats == nil {
			return false
		}
		for _, ch := range a.Chats {
			if !storage.ValidID(ch.ID) || ch.Name == "" || len([]rune(ch.Name)) > 120 {
				return false
			}
		}
	}
	return true
}
func uid(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}
func jsonOut(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func errOut(w http.ResponseWriter, status int, msg string) {
	jsonOut(w, status, map[string]any{"error": msg})
}
func fail(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, storage.ErrCatalogUnavailable), errors.Is(e, storage.ErrStorageUnavailable):
		errOut(w, 503, e.Error())
	case errors.Is(e, storage.ErrInvalidPath):
		errOut(w, 400, "Ruta inválida")
	case errors.Is(e, os.ErrNotExist):
		errOut(w, 404, "No encontrado")
	default:
		errOut(w, 500, "Error interno")
	}
}
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	e := d.Decode(v)
	if e != nil && e != io.EOF {
		errOut(w, 400, "JSON inválido")
		return false
	}
	return true
}
func ok(w http.ResponseWriter)  { jsonOut(w, 200, map[string]any{"ok": true}) }
func (h *Handler) Lock() func() { h.mu.Lock(); return h.mu.Unlock }

type projectLock struct {
	mu   sync.Mutex
	refs int
}

// LockProject serializes all cache and remote workspace mutations of one project,
// allowing unrelated projects to proceed during long-running chat requests.
func (h *Handler) LockProject(id string) func() {
	h.lockMu.Lock()
	if h.projectLocks == nil {
		h.projectLocks = map[string]*projectLock{}
	}
	entry := h.projectLocks[id]
	if entry == nil {
		entry = &projectLock{}
		h.projectLocks[id] = entry
	}
	entry.refs++
	h.lockMu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		h.lockMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(h.projectLocks, id)
		}
		h.lockMu.Unlock()
	}
}
func write(root, rel string, b []byte) error         { return storage.WriteTextFile(root, rel, string(b)) }
func safe(root, rel string) (string, error)          { return storage.CachePath(root, rel) }
func scaffold(root string, c *storage.Catalog) error { return storage.EnsureProjectScaffold(root, *c) }
func (h *Handler) Register(mux interface{ Handle(string, http.Handler) }) {
	mux.Handle("GET /api/projects", http.HandlerFunc(h.projects))
	mux.Handle("POST /api/projects", http.HandlerFunc(h.projects))
	for op, methods := range map[string][]string{"areas": {"GET", "PUT"}, "area": {"DELETE"}, "chat": {"DELETE"}, "rules": {"GET", "PUT"}, "tree": {"GET"}, "file": {"GET", "POST", "DELETE"}, "upload": {"POST"}, "download": {"GET"}, "tasks": {"POST"}, "complete": {"POST"}, "generate": {"POST"}, "preview": {"GET"}, "generated": {"GET"}, "generated-history": {"GET"}, "add-to-history": {"POST"}} {
		for _, method := range methods {
			op := op
			mux.Handle(method+" /api/projects/{id}/"+op, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.route(w, r, op) }))
		}
	}
}
func (h *Handler) projects(w http.ResponseWriter, r *http.Request) {
	unlock := h.Lock()
	defer unlock()
	if r.Method == "GET" {
		p, e := h.Remote.ListProjects(r.Context())
		if e != nil {
			fail(w, e)
			return
		}
		jsonOut(w, 200, map[string]any{"projects": p})
		return
	}
	if !validate(w, r, "projects") {
		return
	}
	var b struct {
		Name *string `json:"name"`
	}
	if !readBody(w, r, &b) {
		return
	}
	name := ""
	if b.Name != nil {
		name = *b.Name
		if name == "" || len([]rune(name)) > 80 {
			errOut(w, 400, "Datos inválidos")
			return
		}
	}
	id := uid(10)
	unlockProject := h.LockProject(id)
	defer unlockProject()
	c := storage.InitialProjectCatalog()
	_, e := h.Remote.CreateProject(r.Context(), id, name, c)
	if e == nil {
		root := filepath.Join(h.Cache, id)
		e = scaffold(root, &c)
		if e == nil {
			e = h.Workspace.Sync(r.Context(), root)
		}
	}
	if e != nil {
		fail(w, e)
		return
	}
	jsonOut(w, 200, map[string]string{"id": id})
}
func (h *Handler) route(w http.ResponseWriter, r *http.Request, op string) {
	id := r.PathValue("id")
	if !storage.ValidID(id) {
		errOut(w, 400, "id de proyecto inválido")
		return
	}
	if !validate(w, r, op) {
		return
	}
	unlock := h.LockProject(id)
	defer unlock()
	root := filepath.Join(h.Cache, id)
	if e := h.Workspace.AssertReadable(root); e != nil {
		fail(w, e)
		return
	}
	c, e := h.Remote.GetAreas(r.Context(), id)
	if e != nil {
		fail(w, e)
		return
	}
	if c == nil {
		fail(w, os.ErrNotExist)
		return
	}
	// Catalog is authoritative; stale workspace data from deactivated areas must not be served.
	if a := r.URL.Query().Get("areaId"); a != "" && storage.ValidID(a) && !hasArea(c, a) {
		errOut(w, 404, "area not found")
		return
	}
	if rel := r.URL.Query().Get("path"); rel != "" && !accessiblePath(root, c, rel) {
		errOut(w, 404, "area not found")
		return
	}
	if e = scaffold(root, c); e != nil {
		fail(w, e)
		return
	}
	sync := func() bool {
		if e := h.Workspace.Sync(r.Context(), root); e != nil {
			fail(w, e)
			return false
		}
		return true
	}
	save := func() {
		if e := h.Remote.SaveAreas(r.Context(), id, *c); e != nil {
			fail(w, e)
			return
		}
		if e := scaffold(root, c); e != nil {
			fail(w, e)
			return
		}
		if sync() {
			ok(w)
		}
	}
	q := r.URL.Query()
	switch op {
	case "areas":
		if r.Method == "GET" {
			jsonOut(w, 200, c)
			return
		}
		var v storage.Catalog
		if !readBody(w, r, &v) {
			return
		}
		if !validCatalog(&v) {
			errOut(w, 400, "Datos inválidos")
			return
		}
		setAreas(&v, areas(&v))
		c = &v
		save()
	case "chat", "area":
		var b struct {
			AreaID string `json:"areaId"`
			ChatID string `json:"chatId"`
		}
		if !readBody(w, r, &b) {
			return
		}
		if !storage.ValidID(b.AreaID) || (op == "chat" && !storage.ValidID(b.ChatID)) {
			errOut(w, 400, "Datos inválidos")
			return
		}
		aa := areas(c)
		out := []area{}
		for _, a := range aa {
			if a.ID == b.AreaID {
				if op == "area" {
					continue
				}
				ch := []chat{}
				for _, v := range a.Chats {
					if v.ID != b.ChatID {
						ch = append(ch, v)
					}
				}
				a.Chats = ch
				if a.ActiveChatID == b.ChatID {
					a.ActiveChatID = "c1"
					if len(ch) > 0 {
						a.ActiveChatID = ch[0].ID
					}
				}
			}
			out = append(out, a)
		}
		if op == "area" && c.ActiveAreaID == b.AreaID {
			c.ActiveAreaID = "a1"
			if len(out) > 0 {
				c.ActiveAreaID = out[0].ID
			}
		}
		setAreas(c, out)
		save()
	case "rules":
		a := q.Get("areaId")
		var b struct {
			Markdown *string `json:"markdown"`
			AreaID   string  `json:"areaId"`
		}
		if r.Method == "PUT" {
			if !readBody(w, r, &b) {
				return
			}
			a = b.AreaID
			if b.Markdown == nil || len([]rune(*b.Markdown)) > 200000 {
				errOut(w, 400, "Datos inválidos")
				return
			}
		}
		if a != "" && !storage.ValidID(a) {
			errOut(w, 400, "areaId inválido")
			return
		}
		if a != "" && !hasArea(c, a) {
			errOut(w, 404, "area not found")
			return
		}
		rel := "rules.md"
		if a != "" {
			rel = "ai/layer2/areas/" + a + "/" + rulesFile
		}
		if r.Method == "GET" {
			p, _ := safe(root, rel)
			raw, _ := os.ReadFile(p)
			jsonOut(w, 200, map[string]string{"content": string(raw)})
			return
		}
		if e := write(root, rel, []byte(*b.Markdown)); e != nil {
			fail(w, e)
			return
		}
		if sync() {
			ok(w)
		}
	case "file":
		var b struct {
			Path    string  `json:"path"`
			Content *string `json:"content"`
		}
		if r.Method == "GET" {
			b.Path = q.Get("path")
		} else if !readBody(w, r, &b) {
			return
		}
		if !accessiblePath(root, c, b.Path) {
			errOut(w, 404, "area not found")
			return
		}
		p, e := safe(root, b.Path)
		if e != nil {
			fail(w, e)
			return
		}
		rel, _ := filepath.Rel(root, p)
		catalog := rel == "info/areas.json" || rel == "info/name.txt"
		if catalog {
			if r.Method != "GET" {
				errOut(w, 409, "Usa el catálogo de proyectos o áreas para cambiar estos datos.")
				return
			}
			if rel == "info/areas.json" {
				raw, _ := json.MarshalIndent(c, "", "  ")
				jsonOut(w, 200, map[string]string{"content": string(raw)})
				return
			}
			v, e := h.Remote.GetProjectName(r.Context(), id)
			if e != nil {
				fail(w, e)
				return
			}
			jsonOut(w, 200, map[string]any{"content": v})
			return
		}
		if r.Method == "GET" {
			raw, e := storage.ReadTextFile(root, rel)
			if e != nil {
				fail(w, e)
				return
			}
			jsonOut(w, 200, map[string]string{"content": string(raw)})
			return
		}
		if rel == "." || rel == "info" || rel == "chat" || !allowedWrite(rel) || rel == "files/generated/.tasky" || strings.HasPrefix(rel, "files/generated/.tasky/") {
			fail(w, storage.ErrInvalidPath)
			return
		}
		if r.Method == "POST" {
			if b.Content == nil {
				errOut(w, 400, "Datos inválidos")
				return
			}
			e = write(root, rel, []byte(*b.Content))
		} else {
			e = storage.DeletePath(root, rel)
		}
		if e != nil {
			fail(w, e)
			return
		}
		if sync() {
			ok(w)
		}
	case "tree":
		rel := q.Get("path")
		a := q.Get("areaId")
		if a != "" {
			if !storage.ValidID(a) {
				errOut(w, 400, "areaId inválido")
				return
			}
			if !hasArea(c, a) {
				errOut(w, 404, "area not found")
				return
			}
			if rel != "" {
				if _, e := storage.CachePath(filepath.Join(root, "ai/layer2/areas", a), rel); e != nil {
					fail(w, e)
					return
				}
			}
			rel = path.Join("ai/layer2/areas", a, rel)
		}
		entries, e := storage.ListDir(root, rel)
		if e != nil {
			fail(w, e)
			return
		}
		out := []storage.Entry{}
		for _, entry := range entries {
			if accessiblePath(root, c, entry.Path) {
				out = append(out, entry)
			}
		}
		jsonOut(w, 200, map[string]any{"entries": out})
	case "download":
		rel := q.Get("path")
		if rel == "" {
			errOut(w, 400, "path required")
			return
		}
		p, e := safe(root, rel)
		if e != nil {
			fail(w, e)
			return
		}
		f, e := os.Open(p)
		if e != nil {
			fail(w, e)
			return
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || st.IsDir() {
			fail(w, os.ErrNotExist)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(p)))
		http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
	case "preview", "generated", "generated-history", "add-to-history":
		h.history(w, r, op, root, c, sync)
	default:
		h.mutation(w, r, op, root, c, sync)
	}
}
func allowedWrite(rel string) bool {
	return rel == "rules.md" || rel == "chat/history.jsonl" || strings.HasPrefix(rel, "info/") || strings.HasPrefix(rel, "ai/") || strings.HasPrefix(rel, "files/") || strings.HasPrefix(rel, "tasks/") || strings.HasPrefix(rel, "history/")
}

func unique(dir, name string, b []byte) (string, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 500; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		f, e := os.OpenFile(filepath.Join(dir, n), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(e, os.ErrExist) {
			continue
		}
		if e != nil {
			return "", e
		}
		_, e = f.Write(b)
		f.Close()
		return n, e
	}
	return "", errors.New("No se pudo guardar")
}
func appendLog(root string, v any) error {
	p, e := safe(root, "chat/history.jsonl")
	if e != nil {
		return e
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(v)
}
func (h *Handler) mutation(w http.ResponseWriter, r *http.Request, op, root string, c *storage.Catalog, sync func() bool) {
	switch op {
	case "tasks":
		var b struct{ Title, Body string }
		if !readBody(w, r, &b) {
			return
		}
		if b.Title == "" || len([]rune(b.Title)) > 120 {
			errOut(w, 400, "Datos inválidos")
			return
		}
		s := regexp.MustCompile(`[^a-zA-Z0-9_ -]`).ReplaceAllString(b.Title, "")
		s = strings.Join(strings.Fields(s), "_")
		if s == "" {
			s = "task"
		}
		rel := fmt.Sprintf("tasks/inbox/%d_%s.md", time.Now().UnixMilli(), s)
		if e := write(root, rel, []byte("# "+b.Title+"\n\n"+b.Body+"\n")); e != nil {
			fail(w, e)
			return
		}
		if sync() {
			jsonOut(w, 200, map[string]string{"taskPath": rel})
		}
	case "complete":
		var b struct {
			TaskPath string `json:"taskPath"`
			Note     *string
		}
		if !readBody(w, r, &b) {
			return
		}
		if !strings.HasPrefix(path.Clean(b.TaskPath), "tasks/inbox/") {
			errOut(w, 400, "taskPath must be under tasks/inbox/")
			return
		}
		dest := "tasks/history/" + path.Base(b.TaskPath)
		e := storage.MovePath(root, b.TaskPath, dest)
		if e == nil {
			e = appendLog(root, map[string]any{"ts": time.Now().UnixMilli(), "action": "complete", "from": b.TaskPath, "to": dest, "note": b.Note})
		}
		if e != nil {
			fail(w, e)
			return
		}
		if sync() {
			jsonOut(w, 200, map[string]any{"ok": true, "movedTo": dest})
		}
	case "upload":
		if e := r.ParseMultipartForm(8 << 20); e != nil {
			errOut(w, 400, "file required")
			return
		}
		defer r.MultipartForm.RemoveAll()
		f, head, e := r.FormFile("file")
		if e != nil {
			errOut(w, 400, "file required")
			return
		}
		defer f.Close()
		rel, e := storage.AllowedUploadDir(r.FormValue("path"))
		if e != nil {
			errOut(w, 400, "Carpeta de destino no permitida")
			return
		}
		if !activePath(c, rel) {
			errOut(w, 404, "area not found")
			return
		}
		raw, e := io.ReadAll(io.LimitReader(f, 50<<20+1))
		if e != nil {
			fail(w, e)
			return
		}
		if len(raw) > 50<<20 {
			errOut(w, 413, "Archivo demasiado grande")
			return
		}
		saved, e := storage.SaveUploadedFile(root, rel, head.Filename, raw, head.Header.Get("Content-Type"))
		if e != nil {
			fail(w, e)
			return
		}
		if sync() {
			jsonOut(w, 200, map[string]any{"ok": true, "path": saved.Path, "name": saved.Name})
		}
	case "generate":
		var b struct {
			Type, Filename, AreaID, ChatID, EditPath string
			Data, EditChanges                        any
		}
		if !readBody(w, r, &b) {
			return
		}
		if docengine.DetectFileType("x."+b.Type) != b.Type || b.Type == "" || !storage.ValidID(b.AreaID) || !storage.ValidID(b.ChatID) {
			errOut(w, 400, "Datos inválidos")
			return
		}
		if !hasChat(c, b.AreaID, b.ChatID) || !accessiblePath(root, c, b.EditPath) {
			errOut(w, 404, "area not found")
			return
		}
		dir := filepath.Join(root, "files/generated")
		var res docengine.Result
		var e error
		if b.EditPath != "" && b.EditChanges != nil {
			if docengine.DetectFileType(b.EditPath) != b.Type {
				errOut(w, 400, "editPath type does not match type parameter")
				return
			}
			p, err := safe(root, b.EditPath)
			if err != nil {
				fail(w, err)
				return
			}
			res, e = h.Docs.Edit(r.Context(), docengine.EditArgs{Type: b.Type, InputPath: p, OutputDir: dir, Changes: b.EditChanges, Filename: b.Filename})
		} else {
			if b.Data == nil {
				errOut(w, 400, "data is required for generation")
				return
			}
			res, e = h.Docs.Generate(r.Context(), docengine.GenerateArgs{Type: b.Type, OutputDir: dir, Data: b.Data, Filename: b.Filename, Source: &docengine.Source{AreaID: &b.AreaID, ChatID: &b.ChatID}})
		}
		if e != nil {
			status := 500
			detail := e.Error()
			var de *docengine.Error
			if errors.As(e, &de) {
				if de.Kind == "schema_error" {
					status = 422
				}
				if de.Detail != "" {
					detail = de.Detail
				}
			}
			errOut(w, status, "Generation failed: "+detail)
			return
		}
		if b.EditPath != "" && b.EditChanges != nil {
			if e = docengine.WriteSourceSidecar(dir, res.Filename, map[string]any{"type": b.Type, "filename": res.Filename, "summary": nil, "areaId": b.AreaID, "chatId": b.ChatID, "createdAt": time.Now().UTC().Format(time.RFC3339Nano), "data": nil}); e != nil {
				fail(w, e)
				return
			}
		}
		rel, _ := filepath.Rel(root, res.FilePath)
		file := map[string]any{"path": filepath.ToSlash(rel), "filename": res.Filename, "type": b.Type}
		if !sync() {
			return
		}
		_, e = h.Remote.Chat(r.Context(), "append", root, b.AreaID, &b.ChatID, map[string]any{"p_entry": map[string]any{"id": uid(12), "ts": time.Now().UnixMilli(), "role": "system", "type": "file_generated", "content": "Archivo generado: " + res.Filename, "file": file, "areaId": b.AreaID}})
		if e != nil {
			fail(w, e)
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true, "file": file})
	}
}

func activePath(c *storage.Catalog, rel string) bool {
	clean := path.Clean(rel)
	for _, prefix := range []string{"ai/layer2/areas/", "history/areas/", "chat/areas/"} {
		if strings.HasPrefix(clean, prefix) {
			id := strings.Split(strings.TrimPrefix(clean, prefix), "/")[0]
			if !hasArea(c, id) {
				return false
			}
			if prefix == "chat/areas/" {
				parts := strings.Split(strings.TrimPrefix(clean, prefix), "/")
				if len(parts) > 1 {
					chatID := strings.TrimSuffix(strings.TrimSuffix(parts[1], ".jsonl"), ".summary.json")
					return hasChat(c, id, chatID)
				}
			}
			return true
		}
	}
	return true
}

func hasChat(c *storage.Catalog, areaID, chatID string) bool {
	for _, a := range areas(c) {
		if a.ID == areaID {
			for _, v := range a.Chats {
				if v.ID == chatID {
					return true
				}
			}
		}
	}
	return false
}

// Old legacy uploads do not all have a source sidecar; generated files with known metadata must respect current area/chat catalog.
func accessiblePath(root string, c *storage.Catalog, rel string) bool {
	if !activePath(c, rel) {
		return false
	}
	if !strings.HasPrefix(rel, "files/generated/") {
		return true
	}
	name := strings.TrimPrefix(rel, "files/generated/")
	if strings.HasPrefix(name, ".tasky/") {
		name = strings.TrimSuffix(strings.TrimPrefix(name, ".tasky/"), ".json")
	}
	if name == "" || strings.Contains(name, "/") {
		return true
	}
	m := docengine.ReadSourceSidecar(filepath.Join(root, "files/generated"), name)
	if m == nil {
		return true
	}
	a, _ := m["areaId"].(string)
	ch, _ := m["chatId"].(string)
	if a == "" {
		return true
	}
	if ch == "" {
		return hasArea(c, a)
	}
	return hasChat(c, a, ch)
}
