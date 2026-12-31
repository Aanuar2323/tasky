package chat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	cx "github.com/Aanuar2323/tasky/apps/api-go/internal/context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type legacyDeps struct {
	dropped                     []cx.Message
	priorSummary                Object
	h                           *Handler
	root, areaName, projectName string
	target                      llm.Target
	model                       llm.Model
}

func (d *legacyDeps) scope(ctx context.Context, q TurnRequest) error {
	if d.h.Remote == nil || d.h.Workspace == nil || q.Organization != "" || q.User != "" {
		return storage.ErrStorageUnavailable
	}
	if !storage.ValidID(q.Project) || !storage.ValidID(q.Area) || !storage.ValidID(q.Chat) {
		return &llm.Error{Status: 400, Message: "Datos inválidos"}
	}
	d.root = filepath.Join(d.h.Cache, q.Project)
	if e := d.h.Workspace.AssertReadable(d.root); e != nil {
		return e
	}
	c, e := d.h.Remote.GetProjectCatalog(ctx, q.Project)
	if e != nil {
		return e
	}
	if c == nil {
		return &llm.Error{Status: 404, Message: "No encontrado"}
	}
	d.projectName = c.ProjectName
	for _, raw := range c.Areas {
		var a struct {
			ID, Name string
			Chats    []struct{ ID string }
		}
		if json.Unmarshal(raw, &a) == nil && a.ID == q.Area {
			for _, ch := range a.Chats {
				if ch.ID == q.Chat {
					d.areaName = a.Name
					return storage.EnsureProjectScaffold(d.root, *c)
				}
			}
		}
	}
	return &llm.Error{Status: 404, Message: "areaId/chatId not found"}
}
func (d *legacyDeps) Validate(ctx context.Context, q TurnRequest) (string, string, bool, error) {
	if d.target.Provider == "" {
		if d.h.Target == nil || d.h.Client == nil {
			return "", "", false, &llm.Error{Kind: "not_configured", Status: 503, Message: "Falta configurar la IA"}
		}
		t, m, e := d.h.Target(ctx)
		if e != nil {
			var typed *llm.Error
			if errors.As(e, &typed) {
				return "", "", false, typed
			}
			return "", "", false, &llm.Error{Kind: "not_configured", Status: 400, Message: "Falta configurar la IA"}
		}
		if t.Provider == "chatgpt" {
			if !d.h.AllowChatGPT || d.h.Client.OAuth == nil || !d.h.Client.OAuth.Ready() {
				return "", "", false, &llm.Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión de ChatGPT requerida"}
			}
			if t.Model == "" || m.ID != t.Model || t.APIKey != "" {
				return "", "", false, &llm.Error{Kind: "not_configured", Status: 400, Message: "Elegí un modelo de ChatGPT"}
			}
		} else if t.APIKey == "" || t.Provider != "openrouter" && t.Provider != "nvidia" {
			return "", "", false, &llm.Error{Kind: "not_configured", Status: 400, Message: "Falta configurar la IA"}
		}

		d.target, d.model = t, m
	}
	if q.ReasoningEffort != "" {
		found := false
		for _, l := range d.model.Profile.ReasoningLevels {
			found = found || l == q.ReasoningEffort
		}
		if !found {
			return "", "", false, &llm.Error{Kind: "invalid_reasoning", Status: 400, Message: "Nivel de razonamiento inválido"}
		}
	}
	return d.target.Provider, d.target.Model, d.model.Profile.Tools == nil || *d.model.Profile.Tools, nil
}
func (d *legacyDeps) Prepare(ctx context.Context, q TurnRequest) (Prepared, error) {
	p := Prepared{}
	user := Object{}
	if q.Regenerate {
		raw, e := d.h.Remote.Chat(ctx, "truncate", d.root, q.Area, &q.Chat, nil)
		if e != nil {
			return p, e
		}
		var response struct{ LastUser Object }
		if json.Unmarshal(raw, &response) != nil || response.LastUser == nil {
			return p, &llm.Error{Status: 400, Kind: "bad_request", Message: "No hay un mensaje para regenerar"}
		}
		user = response.LastUser
	} else {
		user = Object{"id": makeID(), "ts": time.Now().UnixMilli(), "role": "user", "content": q.Text}
		saved := []storage.UploadedFile{}
		for _, u := range q.Uploads {
			f, e := storage.SaveUploadedFile(d.root, "files/uploads/"+q.Area+"/"+q.Chat, u.Name, u.Data, u.MIME)
			if e != nil {
				return p, e
			}
			saved = append(saved, f)
		}
		if len(saved) > 0 {
			user["attachments"] = saved
			if e := d.h.Workspace.Sync(ctx, d.root); e != nil {
				return p, e
			}
		}
		if _, e := d.h.Remote.Chat(ctx, "append", d.root, q.Area, &q.Chat, Object{"p_entry": user}); e != nil {
			return p, e
		}
	}
	p.User = Entry{ID: str(user["id"]), Content: str(user["content"]), Role: "user"}
	raw, e := d.h.Remote.Chat(ctx, "read", d.root, q.Area, &q.Chat, nil)
	if e != nil {
		return p, e
	}
	var log struct {
		Entries []Object
		Summary Object
	}
	if json.Unmarshal(raw, &log) != nil || log.Entries == nil {
		return p, storage.ErrStorageUnavailable
	}
	entries := log.Entries
	areaDir := "ai/layer2/areas/" + q.Area + "/"
	read := func(rel string) string { s, _ := storage.ReadTextFile(d.root, rel); return s }
	project := ProjectPrompt{ProjectName: d.projectName, AreaName: d.areaName, Summary: cx.CleanSummary(read("ai/layer2/summary.md"), nil), Rules: cx.RenderActiveRules(read(areaDir+"rules(ajkwygebfickuvaulwakfjbscfa).md"), nil), AreaSummary: cx.CleanSummary(read(areaDir+"summary(ajkwygebfickuvaulwakfjbscfa).md"), nil)}
	if project.Rules == "" {
		project.Rules = cx.RenderActiveRules(read("rules.md"), nil)
	}
	for _, rel := range []string{"ai/layer1/00-role-and-flow.md", "ai/layer3/qa.md"} {
		if v := cx.CleanSummary(read(rel), nil); v != "" {
			if project.CustomInstructions != "" {
				project.CustomInstructions += "\n\n"
			}
			project.CustomInstructions += v
		}
	}

	now := time.Now()
	compact := d.model.ContextLength < 12000
	skeleton := ProjectPrompt{ProjectName: project.ProjectName, AreaName: project.AreaName}
	budget := cx.PlanBudget(d.model.ContextLength, d.model.Profile.MaxOutput, 0, cx.EstimateTokens(BuildSystemPrompt("tools", now, skeleton, PromptSections{}, compact)))
	p.MaxTokens = budget.Output
	project.Rules = cx.TruncateToTokens(project.Rules, budget.Sections.Rules/2)
	project.AreaSummary = cx.TruncateToTokens(project.AreaSummary, budget.Sections.Rules/8)
	project.Summary = cx.TruncateToTokens(project.Summary, budget.Sections.Rules/8)
	project.CustomInstructions = cx.TruncateToTokens(project.CustomInstructions, budget.Sections.Rules/4)
	history := []cx.Message{}
	recent := []string{}
	currentPaths := map[string]bool{}
	for _, v := range entries {
		if str(v["id"]) == p.User.ID {
			if a, ok := v["attachments"].([]any); ok {
				for _, item := range a {
					currentPaths[str(obj(item)["path"])] = true
				}
			}
			break
		}
		role := str(v["role"])
		if role == "user" || role == "assistant" {
			history = append(history, cx.Message{Role: role, Content: str(v["content"]), TS: v["ts"], ID: v["id"]})
			if role == "user" {
				recent = append(recent, str(v["content"]))
				if len(recent) > 2 {
					recent = recent[1:]
				}
			}
		}
	}
	query := strings.Join(append(recent, p.User.Content, p.User.Content), "\n")
	sections := d.contextFiles(q, budget, query, currentPaths)
	sections.ConversationSummary = cx.TruncateToTokens(str(log.Summary["text"]), 800)
	// The attachment metadata is reloaded from the canonical RPC entry, not client paths.
	text := p.User.Content
	images := []any{}
	for _, v := range entries {
		if str(v["id"]) != p.User.ID {
			continue
		}
		attachments, _ := v["attachments"].([]any)
		for _, a := range attachments {
			m := obj(a)
			rel := str(m["path"])
			if !strings.HasPrefix(rel, "files/uploads/"+q.Area+"/"+q.Chat+"/") || !IsReadablePath(rel, q.Area) {
				continue
			}
			abs, e := storage.CachePath(d.root, rel)
			if e != nil {
				continue
			}
			b, e := os.ReadFile(abs)
			if e != nil {
				continue
			}
			name := str(m["name"])
			if cx.KindOf(name) == "image" {
				mime := http.DetectContentType(b)
				if d.model.Vision && len(b) <= 8<<20 && strings.HasPrefix(mime, "image/") {
					images = append(images, Object{"type": "image_url", "image_url": Object{"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)}})
					text += "\n\n<adjunto nombre=\"" + name + "\">(imagen incluida)</adjunto>"
				} else {
					text += "\n\n<adjunto nombre=\"" + name + "\">(imagen: este modelo no puede verla; pedí al usuario que la describa o elegí un modelo con visión)</adjunto>"
				}
				continue
			}
			content := cx.ExtractTextFromBuffer(b, rel)
			if strings.TrimSpace(content) == "" {
				content = "(sin texto legible: puede ser un escaneo o un formato no soportado)"
			} else {
				content = cx.TruncateToTokens(content, budget.Sections.Attachments/max(1, len(attachments)))
			}
			text += "\n\n<adjunto nombre=\"" + name + "\">\n" + content + "\n</adjunto>"
		}
	}
	var content any = text
	if len(images) > 0 {
		content = append([]any{Object{"type": "text", "text": text}}, images...)
	}
	p.SystemTools = BuildSystemPrompt("tools", now, project, sections, compact)
	reserve := cx.EstimateMessagesTokens([]cx.Message{{Role: "user", Content: content}}) + 64
	fitted, dropped := cx.FitHistory(history, max(0, budget.Input-cx.EstimateTokens(p.SystemTools)-reserve))
	if dropped == 0 || log.Summary == nil {
		sections.ConversationSummary = ""
		p.SystemTools = BuildSystemPrompt("tools", now, project, sections, compact)
		fitted, dropped = cx.FitHistory(history, max(0, budget.Input-cx.EstimateTokens(p.SystemTools)-reserve))
	}
	p.SystemText = BuildSystemPrompt("text", now, project, sections, compact)
	if dropped > 0 {
		d.dropped = append([]cx.Message(nil), history[:dropped]...)
		d.priorSummary = log.Summary
	}
	for _, m := range fitted {
		p.Messages = append(p.Messages, Object{"role": m.Role, "content": m.Content})
	}
	p.Messages = append(p.Messages, Object{"role": "user", "content": content})
	return p, nil
}
func (d *legacyDeps) Complete(ctx context.Context, m []Object, mode string, last bool, max int, effort string, emit func(string, Object)) (Completion, error) {
	choice := "auto"
	if last {
		choice = "none"
	}
	var tools []map[string]any
	if mode == "tools" {
		tools = ToolDefinitions()
	}
	r, e := d.h.Client.Complete(ctx, llm.Request{Target: d.target, Profile: d.model.Profile, Messages: m, Tools: tools, ToolChoice: choice, MaxTokens: max, ReasoningEffort: effort, Stream: true, OnEvent: func(e llm.Event) { emit(e.Type, Object{"text": e.Text}) }})
	if e != nil {
		return Completion{}, e
	}
	out := Completion{Content: r.Content, Reasoning: r.Reasoning}
	if u := obj(r.Usage); u != nil {
		if n, ok := u["prompt_tokens"].(float64); ok {
			out.PromptTokens = int(n)
		}
		if n, ok := u["completion_tokens"].(float64); ok {
			out.CompletionTokens = int(n)
		}
	}
	for _, c := range r.ToolCalls {
		out.Calls = append(out.Calls, Call{c.ID, c.Name, c.Arguments})
	}
	return out, nil
}
func (d *legacyDeps) Execute(ctx context.Context, q TurnRequest, name string, a Object) ToolResult {
	fail := func(e error) ToolResult { return ToolResult{Content: "ERROR: " + e.Error()} }
	path := str(a["path"])
	if name == "read_file" {
		if !IsReadablePath(path, q.Area) {
			return fail(errors.New("ruta no permitida"))
		}
		abs, e := storage.CachePath(d.root, path)
		if e != nil {
			return fail(e)
		}
		b, e := os.ReadFile(abs)
		if e != nil {
			return fail(errors.New("archivo no encontrado"))
		}
		txt := []rune(cx.ExtractTextFromBuffer(b, path))
		offset, _ := a["offset"].(float64)
		start := max(0, min(int(offset), len(txt)))
		end := min(start+12000, len(txt))
		if len(txt) == 0 {
			return fail(errors.New("archivo no tiene texto legible"))
		}
		content := fmt.Sprintf("Contenido de %s (caracteres %d-%d de %d):\n%s", path, start+1, end, len(txt), string(txt[start:end]))
		if end < len(txt) {
			content += fmt.Sprintf("\n[Continúa: llamá read_file con offset=%d]", end)
		}
		if strings.HasPrefix(path, "files/generated/") {
			side := docengine.ReadSourceSidecar(filepath.Join(d.root, "files/generated"), filepath.Base(path))
			if side["data"] != nil {
				b, _ := json.Marshal(side["data"])
				content += "\n\nFuente para regenerar (data de generate_file, type=" + str(side["type"]) + "):\n" + string(b[:min(len(b), 20000)])
			}
		}
		return ToolResult{OK: true, Content: content}
	}
	dir, e := storage.CachePath(d.root, "files/generated")
	if e != nil {
		return fail(e)
	}
	typ := str(a["type"])
	summary := str(a["summary"])
	var r docengine.Result
	if name == "generate_file" {
		r, e = d.h.Docs.Generate(ctx, docengine.GenerateArgs{Type: typ, OutputDir: dir, Filename: str(a["filename"]), Data: a["data"], Source: &docengine.Source{Summary: &summary, AreaID: &q.Area, ChatID: &q.Chat}})
	} else if name == "edit_file" {
		if !IsReadablePath(path, q.Area) {
			return fail(errors.New("ruta no permitida"))
		}
		src, x := storage.CachePath(d.root, path)
		if x != nil {
			return fail(x)
		}
		typ = docengine.DetectFileType(path)
		if typ == "" || len(obj(a["changes"])) == 0 {
			return fail(errors.New("edit_file requiere un documento y cambios no vacíos"))
		}
		summary = "Edición de " + filepath.Base(path)
		r, e = d.h.Docs.Edit(ctx, docengine.EditArgs{Type: typ, InputPath: src, OutputDir: dir, Filename: str(a["filename"]), Changes: a["changes"]})
	} else {
		return fail(errors.New("herramienta no existe"))
	}
	if e != nil {
		return fail(errors.New("no se pudo generar el archivo"))
	}
	if name == "edit_file" {
		if stats := obj(r.Stats); len(stats) > 0 {
			changed := float64(0)
			for _, k := range []string{"replacements", "appended_blocks", "cells_updated", "rows_added", "sheets_created"} {
				n, _ := stats[k].(float64)
				changed += n
			}
			if changed == 0 {
				if e := os.Remove(r.FilePath); e != nil {
					return fail(errors.New("no se pudo descartar edición vacía"))
				}
				return fail(errors.New("no se encontró ninguno de los textos a reemplazar, así que el archivo quedaría igual"))
			}
		}
	}
	if e = d.h.Workspace.Sync(ctx, d.root); e != nil {
		return fail(errors.New("no se pudo guardar el archivo"))
	}
	var size int64
	if info, e := os.Stat(r.FilePath); e == nil {
		size = info.Size()
	}
	return ToolResult{OK: true, Content: "OK: archivo creado " + r.Filename, File: Object{"name": r.Filename, "url": "files/generated/" + r.Filename, "type": typ, "meta": strings.ToUpper(typ), "summary": summary, "size": size}}
}
func (d *legacyDeps) Persist(ctx context.Context, q TurnRequest, r Entry) error {
	if e := d.h.Workspace.Sync(ctx, d.root); e != nil {
		return e
	}
	_, e := d.h.Remote.Chat(ctx, "append", d.root, q.Area, &q.Chat, Object{"p_entry": r})
	if e == nil && !r.Stopped && r.Error == nil && len(d.dropped) > 0 && os.Getenv("TASKY_DISABLE_COMPACTION") != "1" {
		if d.h.Lifecycle != nil && d.h.Lifecycle.Err() == nil {
			d.h.compactions.Add(1)
			go func() { defer d.h.compactions.Done(); d.compact(q) }()
		}
	}
	return e
}

func (d *legacyDeps) contextFiles(q TurnRequest, budget cx.Budget, query string, currentPaths map[string]bool) PromptSections {
	var sections PromptSections
	docs := []cx.Document{}
	indexes := []string{}
	for _, base := range []string{"ai/layer2/areas/" + q.Area, "files/uploads/" + q.Area + "/" + q.Chat} {
		root, e := storage.CachePath(d.root, base)
		if e != nil {
			continue
		}
		_ = filepath.WalkDir(root, func(abs string, entry os.DirEntry, e error) error {
			if e != nil {
				return nil
			}
			if abs == root {
				return nil
			}
			if strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			if len(indexes) >= 80 {
				return nil
			}
			rel, e := filepath.Rel(d.root, abs)
			if e != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if currentPaths[rel] || !IsReadablePath(rel, q.Area) {
				return nil
			}
			if _, e = storage.CachePath(d.root, rel); e != nil {
				return nil
			}
			info, e := entry.Info()
			if e != nil || !info.Mode().IsRegular() {
				return nil
			}
			kind := cx.KindOf(rel)
			if kind == "binary" {
				return nil
			}
			indexes = append(indexes, fmt.Sprintf("- %s (%s, %d KB)", rel, kind, max(1, info.Size()/1024)))
			if info.Size() <= 20<<20 && budget.Sections.Retrieval > 150 {
				if b, e := os.ReadFile(abs); e == nil {
					txt := cx.ExtractTextFromBuffer(b, rel)
					if strings.TrimSpace(txt) != "" {
						boost := 1.0
						if strings.HasPrefix(base, "files/uploads/") {
							boost = 1.3
						}
						docs = append(docs, cx.Document{ID: rel, Path: rel, Text: txt, Boost: boost})
					}
				}
			}
			return nil
		})
	}
	if len(indexes) > 60 {
		indexes = append(indexes[:60], fmt.Sprintf("- … y %d archivos más", len(indexes)-60))
	}
	sections.FileIndex = strings.Join(indexes, "\n")
	pieces := []string{}
	total := 0
	for _, d := range docs {
		total += cx.EstimateTokens(d.Text)
	}
	if total <= budget.Sections.Retrieval*9/10 {
		for _, d := range docs {
			pieces = append(pieces, "<fragmento archivo=\""+d.Path+"\">\n"+d.Text+"\n</fragmento>")
		}
	} else {
		for _, r := range cx.Search(cx.BuildIndex(docs, 1200, 200), query, 16, 4) {
			pieces = append(pieces, "<fragmento archivo=\""+r.Path+"\">\n"+r.Text+"\n</fragmento>")
		}
	}
	sections.Snippets = cx.TruncateToTokens(strings.Join(pieces, "\n\n"), budget.Sections.Retrieval)
	dir := filepath.Join(d.root, "files/generated/.tasky")
	entries, _ := os.ReadDir(dir)
	type generatedRef struct{ line, date string }
	generated := []generatedRef{}
	for _, entry := range entries {

		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		side := docengine.ReadSourceSidecar(filepath.Dir(dir), strings.TrimSuffix(entry.Name(), ".json"))
		if str(side["areaId"]) != q.Area {
			continue
		}
		name := str(side["filename"])
		if name == "" || filepath.Base(name) != name {
			continue
		}
		rel := "files/generated/" + name
		abs, e := storage.CachePath(d.root, rel)
		if e != nil {
			continue
		}
		if _, e = os.Stat(abs); e != nil {
			continue
		}
		summary := str(side["summary"])
		if summary == "" {
			summary = strings.ToUpper(str(side["type"]))
		}
		date := str(side["createdAt"])
		line := "- " + rel + " — " + summary
		if dt, e := time.Parse(time.RFC3339Nano, date); e == nil {
			line += " (" + dt.Format("02/01") + ")"
		}
		generated = append(generated, generatedRef{line: line, date: date})
	}
	sort.SliceStable(generated, func(i, j int) bool { return generated[i].date > generated[j].date })
	lines := []string{}
	for i := 0; i < min(len(generated), 25); i++ {
		lines = append(lines, generated[i].line)
	}
	sections.Generated = cx.TruncateToTokens(strings.Join(lines, "\n"), budget.Sections.Generated)
	return sections
}

func (d *legacyDeps) compact(q TurnRequest) {
	if d.h.Lifecycle == nil {
		return
	}
	ctx, cancel := context.WithTimeout(d.h.Lifecycle, 90*time.Second)
	defer cancel()
	latest, _ := d.dropped[len(d.dropped)-1].TS.(float64)
	previous, _ := d.priorSummary["uptoTs"].(float64)
	if latest <= previous || latest == 0 {
		return
	}
	// Run without the project lock; take lock on save and verify the canonical history still matches.
	lines := []string{}
	for _, m := range d.dropped {
		ts, _ := m.TS.(float64)
		if ts <= previous {
			continue
		}
		role := "Asistente"
		if m.Role == "user" {
			role = "Usuario"
		}
		lines = append(lines, role+": "+str(m.Content))
	}
	if len(lines) == 0 {
		return
	}
	text := "Conversación a resumir:\n" + cx.TruncateToTokens(strings.Join(lines, "\n\n"), 12000)
	if prior := str(d.priorSummary["text"]); prior != "" {
		text = "Resumen previo:\n" + prior + "\n\n" + text
	}
	temp := 0.2
	r, e := d.h.Client.Complete(ctx, llm.Request{Target: d.target, Profile: d.model.Profile, MaxTokens: 700, Temperature: &temp, Messages: []Object{{"role": "system", "content": "Resumí la conversación para que un asistente pueda continuarla sin leerla. Conservá decisiones, datos concretos (cifras, fechas, nombres), archivos generados con su ruta y pedidos pendientes. Máximo 12 viñetas, en español."}, {"role": "user", "content": text}}})
	if e != nil || strings.TrimSpace(r.Content) == "" {
		return
	}
	if ctx.Err() != nil {
		return
	}
	if d.h.Lock != nil {
		defer d.h.Lock(q.Project)()
	}
	if ctx.Err() != nil {
		return
	}
	fresh := &legacyDeps{h: d.h}
	if fresh.scope(ctx, q) != nil {
		return
	}
	raw, e := d.h.Remote.Chat(ctx, "read", d.root, q.Area, &q.Chat, nil)
	if e != nil {
		return
	}
	var log struct {
		Entries []Object
		Summary Object
	}
	if json.Unmarshal(raw, &log) != nil {
		return
	}
	current, _ := log.Summary["uptoTs"].(float64)
	if current != previous {
		return
	}
	// If regeneration/deletion changed the prefix, do not save a stale summary.
	if len(log.Entries) < len(d.dropped) {
		return
	}
	for i, m := range d.dropped {
		if str(log.Entries[i]["id"]) != str(m.ID) || str(log.Entries[i]["content"]) != str(m.Content) {
			return
		}
	}
	_, _ = d.h.Remote.Chat(ctx, "summary", d.root, q.Area, &q.Chat, Object{"p_summary": Object{"uptoTs": latest, "text": strings.TrimSpace(r.Content), "updatedAt": time.Now().UTC().Format(time.RFC3339Nano)}})
}
